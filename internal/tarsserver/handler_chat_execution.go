package tarsserver

import (
	"context"
	"strings"
	"time"

	"github.com/devlikebear/tars/internal/agent"
	"github.com/devlikebear/tars/internal/apptool"
	"github.com/devlikebear/tars/internal/llm"
	"github.com/devlikebear/tars/internal/session"
	"github.com/devlikebear/tars/internal/tool"
	"github.com/devlikebear/tars/internal/usage"
	"github.com/devlikebear/tars/pkg/agentloop"
	"github.com/rs/zerolog"
)

func executeChatLoop(
	ctx context.Context,
	deps chatHandlerDeps,
	state chatRunState,
	stream *chatStreamWriter,
) (llm.ChatResponse, bool, []ToolCallRecord, error) {
	if state.llmResolution.Tier != "" {
		ctx = llm.WithSelectionMetadata(ctx, llm.SelectionMetadata{
			Role:      llm.RoleChatMain,
			Tier:      state.llmResolution.Tier,
			Provider:  state.llmResolution.Provider,
			Model:     state.llmResolution.Model,
			Source:    state.llmResolution.Source,
			SessionID: state.sessionID,
		})
	}
	streamingAnnounced := false
	deltaSent := false
	var accumulated strings.Builder
	chatClient := state.llmClient
	if chatClient == nil {
		var err error
		chatClient, _, err = deps.resolveChatClient()
		if err != nil {
			return llm.ChatResponse{}, false, nil, err
		}
	}
	ctx = usage.WithCallMeta(ctx, usage.CallMeta{
		Source: "chat", SessionID: state.sessionID, CapabilityVersionIDs: state.capabilityVersionIDs,
	})
	afterToolHook := func(_ context.Context, evt agent.Event) {
		for _, change := range evt.ToolFileChanges {
			stream.fileChange(evt.ToolCallID, change)
		}
		if evt.ToolName != "tasks" {
			return
		}
		// The console keeps the chat pulse-bar Tasks badge in sync via this
		// event; failing to read tasks is non-fatal — the panel falls back
		// to its own poll on toggle.
		tasks, err := state.store.GetTasks(state.sessionID)
		if err != nil {
			deps.logger.Debug().Err(err).Str("session_id", state.sessionID).Msg("tasks_changed: read failed")
			return
		}
		stream.tasksChanged(tasks)
	}
	loop, toolCallRecords := setupChatAgentLoop(chatClient, state.registry, state.sessionID, len(state.history), deps.tooling.UsageTracker, deps.logger, stream.status, afterToolHook, state.turnText)
	ctx = apptool.WithCurrentSessionInfo(ctx, state.sessionID, state.sessionKind)
	ctx = tool.WithLineEmitter(ctx, stream)

	// A CLI provider never sees TARS tool schemas; serve them to it over MCP.
	bridge := openChatToolBridge(ctx, deps, state, state.injectedSchemas, afterToolHook)
	defer bridge.close()

	deps.logger.Debug().Str("session_id", state.sessionID).Int("messages", len(state.llmMessages)).Msg("llm chat call start")
	state.turnToolCalls = toolCallRecords
	onTurnEnd := buildChatTurnEndHook(deps, state, stream)

	// The session's own permission mode, its deny rules and its extra
	// folders, from .tars/settings*.json and the session record (falling
	// back to the global config value). Which upstream session to resume was
	// settled while the turn was prepared (chat_upstream_session.go).
	permissionMode := strings.TrimSpace(deps.tooling.ClaudeCodeCLIPermissionMode)
	gateMode := chatPermissionModeManual
	var permissionDeny []string
	var addDirs []string
	if state.store != nil {
		if priorSess, lookupErr := state.store.Get(state.sessionID); lookupErr == nil {
			// The session's own mode (#970) wins over the .tars override and
			// the configured default.
			permissionMode = chatPermissionModeResolver{overrides: deps.tooling.OverrideService, configFlag: permissionMode}.claudeCodeFlag(priorSess)
			gateMode = gateModeFor(priorSess)
			permissionDeny = effectiveClaudeCodePermissionDeny(deps.tooling.OverrideService, priorSess)
			// A focus pipeline (or any session) given more than one folder
			// registers them all as WorkDirs; everything but the active cwd
			// goes to the provider as extra --add-dir reach.
			for _, dir := range priorSess.WorkDirs {
				if dir != "" && dir != state.cwd {
					addDirs = append(addDirs, dir)
				}
			}
		}
	}
	permissionDeny = easyPublishDeny(permissionDeny, state.store, deps.logger, state.cwd, state.sessionID)
	// A focus pipeline in goal mode with critical stops: irreversible
	// commands are refused and git pushes go through TARS's hook.
	guard := deps.tooling.Focus.irreversibleGuard(ctx, state.sessionID, state.cwd)
	permissionDeny = append(permissionDeny, guard.deny...)

	runOptions := agent.RunOptions{
		MaxIterations:   deps.maxIters,
		Tools:           state.injectedSchemas,
		BlockedTools:    state.blockedTools,
		OnTurnEnd:       onTurnEnd,
		ResumeSessionID: state.resumeID,
		CacheKey:        state.conversationID(),
		// The session resumes this upstream session next turn, so the first
		// call must save it; and the CLI works in the session's directory.
		PersistUpstreamSession:   true,
		WorkDir:                  state.cwd,
		AddDirs:                  addDirs,
		ClaudeCodeMCPServers:     bridge.servers,
		ClaudeCodeTurnHold:       bridge.hold,
		ClaudeCodePermissionMode: permissionMode,
		ClaudeCodeSkills:         state.claudeCodeSkills,
		ClaudeCodePermissionDeny: permissionDeny,
		// "TARS asks Claude Code to turn its auto-memory off for this run."
		ClaudeCodeDisableAutoMemory: state.privateMemory,
		OnDelta: func(text string) {
			if text == "" {
				return
			}
			accumulated.WriteString(text)
			state.turnText.write(text)
			if !streamingAnnounced {
				streamingAnnounced = true
				stream.status("llm_stream", "streaming response", "", "", "", "")
			}
			deltaSent = true
			deps.logger.Debug().Str("session_id", state.sessionID).Int("delta_len", len(text)).Msg("llm delta")
			stream.delta(text)
		},
		OnReasoningDelta: func(text string) {
			if text == "" {
				return
			}
			if !streamingAnnounced {
				streamingAnnounced = true
				stream.status("llm_stream", "streaming response", "", "", "", "")
			}
			deps.logger.Debug().Str("session_id", state.sessionID).Int("delta_len", len(text)).Msg("llm reasoning delta")
			stream.reasoning(text)
		},
		ClaudeCodePermissionHandler: chatPermissionHandlerFor(deps, state, stream),
		ClaudeCodePermissionAllow:   chatClaudeCodeAlwaysRules(deps, state),
		ToolAuthorizer:              chatToolGateFor(deps, state, stream, gateMode),
	}
	// What the turn's CLI starts (a dev server, a test runner) is stopped
	// when the turn ends: bridge.close above.
	bridge.applyScope(&runOptions.ClaudeCodeEnv, &runOptions.OnProcessStart)
	if state.unattendedSource != "" {
		// No console answers this turn's prompts: like a cron turn, the
		// session's mode decides and questions wait in the ops queue.
		deps.tooling.Unattended.focusOptions(state.sessionID, state.cwd, state.unattendedSource).apply(&runOptions)
	}
	// After both handlers above: a read action of a TARS tool on the bridge
	// (a memory search, a cron list) is not asked about, in the console or
	// the ops queue.
	bridge.allowReadOnlyCalls(&runOptions)
	chatResp, err := loop.Run(ctx, state.llmMessages, runOptions)
	if err != nil {
		// A CLI provider can fail (timeout, cancel, crash) after saving the
		// upstream session it started; keep it so the next turn resumes
		// with the context this one built instead of starting over.
		rememberUpstreamSession(deps, state, llm.UpstreamSessionIDFromError(err), false)
		if ctx.Err() == context.Canceled {
			// Return partial content on cancellation
			partial := accumulated.String()
			deps.logger.Debug().Str("session_id", state.sessionID).Int("partial_len", len(partial)).Msg("chat cancelled, returning partial")
			return llm.ChatResponse{Message: llm.ChatMessage{Content: partial}}, deltaSent, *toolCallRecords, err
		}
		deps.logger.Debug().Str("session_id", state.sessionID).Err(err).Msg("llm chat call failed")
		// The tools that ran before the failure (a CLI provider's timeout,
		// say) stay on record so the reopened session still shows them.
		return llm.ChatResponse{}, false, *toolCallRecords, err
	}
	rememberUpstreamSession(deps, state, chatResp.SessionID, true)

	deps.logger.Debug().
		Str("session_id", state.sessionID).
		Int("assistant_len", len(chatResp.Message.Content)).
		Int("input_tokens", chatResp.Usage.InputTokens).
		Int("output_tokens", chatResp.Usage.OutputTokens).
		Str("stop_reason", chatResp.StopReason).
		Msg("llm chat call complete")

	return chatResp, deltaSent, *toolCallRecords, nil
}

// persistInterruptedTurn saves what a failed or cancelled turn got done. A
// partial reply is saved with every tool call, as before. Without one, the
// tool calls are saved on their own: a turn can run for minutes of tool work
// before a timeout, a cancel or a loop guard ends it, and that work is on
// disk. This used to keep only the tools an upstream CLI provider ran, so a
// native-provider turn that ended in an error left nothing but the user's
// message: dozens of exec and edit calls with no trace in the session.
// Tool messages with no assistant reply after them never reach the model
// again (buildLLMMessageHistory drops them), so they only feed the console.
func persistInterruptedTurn(state chatRunState, userMessage string, chatResp llm.ChatResponse, toolCalls []ToolCallRecord, logger zerolog.Logger) {
	toolCalls = markInterruptedProviderTools(toolCalls)
	if chatResp.Message.Content != "" {
		persistChatResult(state, userMessage, chatResp, toolCalls, logger)
		return
	}
	persistToolCallRecords(state, toolCalls, time.Now().UTC(), logger)
}

func persistToolCallRecords(state chatRunState, toolCalls []ToolCallRecord, now time.Time, logger zerolog.Logger) {
	for _, tc := range toolCalls {
		if err := session.AppendMessage(state.transcriptPath, toolCallMessage(tc, now)); err != nil {
			logger.Error().Err(err).Str("tool", tc.ToolName).Msg("append tool message failed")
		}
	}
}

func persistChatResult(state chatRunState, userMessage string, chatResp llm.ChatResponse, toolCalls []ToolCallRecord, logger zerolog.Logger) {
	now := time.Now().UTC()
	// The turn's text and tools in the order they streamed; the reply last.
	messages := chatTurnMessages(chatResp, toolCalls, state.turnText.take(), now)
	assistantMsg := messages[len(messages)-1]
	for _, msg := range messages[:len(messages)-1] {
		if err := session.AppendMessage(state.transcriptPath, msg); err != nil {
			logger.Error().Err(err).Str("role", msg.Role).Str("tool", msg.ToolName).Msg("append turn message failed")
		}
	}
	if err := session.AppendMessage(state.transcriptPath, assistantMsg); err != nil {
		logger.Error().Err(err).Msg("append assistant message failed")
	} else if err := state.store.Touch(state.sessionID, assistantMsg.Timestamp); err != nil {
		logger.Error().Err(err).Str("session_id", state.sessionID).Msg("touch session updated_at failed")
	}
	if err := state.touchConversation(now); err != nil {
		logger.Error().Err(err).Str("session_id", state.sessionID).Msg("touch the bot's conversation failed")
	}
	if state.noMemoryWrites {
		return // No daily log, "remember" or experience.
	}
	if err := applyPostChatMemoryHooks(chatMemoryHookInput{
		WorkspaceDir:     state.requestWorkspaceDir,
		SessionID:        state.sessionID,
		UserMessage:      userMessage,
		AssistantMessage: chatResp.Message.Content,
		AssistantTime:    assistantMsg.Timestamp,
		LLMClient:        state.llmClient,
		Semantic:         state.memorySemantic,
	}); err != nil {
		logger.Error().Err(err).Str("session_id", state.sessionID).Msg("write chat memory failed")
	}
}

// chatPermissionHandlerFor returns the handler that routes Claude Code's
// permission prompts to the console, or nil when the client cannot answer
// them: then the provider keeps its one-shot path, where the CLI settles
// prompts by its own permission mode.
func chatPermissionHandlerFor(deps chatHandlerDeps, state chatRunState, stream *chatStreamWriter) llm.ClaudeCodePermissionHandler {
	if !state.interactivePermissions || deps.permissions == nil {
		return nil
	}
	return newChatPermissionHandler(deps.permissions, state.sessionID, state.cwd, stream, sessionModeSwitch(state.store, state.sessionID))
}

// chatToolGateFor returns the gate that asks the console before a native
// provider's turn runs a high-risk tool, or nil when the client cannot
// answer. CLI providers run their own tools and never reach it.
func chatToolGateFor(deps chatHandlerDeps, state chatRunState, stream *chatStreamWriter, mode string) agentloop.ToolAuthorizer {
	if !state.interactivePermissions || deps.permissions == nil {
		return nil
	}
	return newChatToolGate(deps.permissions, state.sessionID, state.cwd, stream, mode)
}

// chatClaudeCodeAlwaysRules are the Claude Code rules the person chose to
// always allow in this turn's folder. They apply to every turn there, asked
// interactively or not; they come only from TARS' own store.
func chatClaudeCodeAlwaysRules(deps chatHandlerDeps, state chatRunState) []string {
	if deps.permissions == nil {
		return nil
	}
	return claudeCodeAlwaysRules(deps.permissions.always, state.cwd)
}

// claudeCodeAlwaysRules lists the Claude Code rules always allowed in cwd.
func claudeCodeAlwaysRules(store *chatAlwaysRuleStore, cwd string) []string {
	if store == nil {
		return nil
	}
	var rules []string
	for _, rule := range store.list(cwd) {
		if rule.Provider == chatRuleProviderClaudeCode {
			rules = append(rules, rule.Display())
		}
	}
	return rules
}

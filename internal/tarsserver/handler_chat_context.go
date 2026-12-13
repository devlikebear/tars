package tarsserver

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/extensions"
	"github.com/devlikebear/tars/internal/llm"
	"github.com/devlikebear/tars/internal/memory"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/devlikebear/tars/internal/session"
	"github.com/devlikebear/tars/internal/skill"
	"github.com/devlikebear/tars/internal/tool"
	"github.com/devlikebear/tars/internal/workstore"
)

type chatRunState struct {
	// turnToolCalls points at the running turn's tool call records, for
	// the goal judge.
	turnToolCalls       *[]ToolCallRecord
	requestWorkspaceDir string
	memorySemantic      memory.SemanticConfig
	workspaceID         string
	store               *session.Store
	sessionID           string
	sessionKind         string
	// privateMemory is set for a turn in a focus_private session: no
	// recall, cache, prefetch, memory writes or memory and session tools,
	// and Claude Code is asked to turn its auto-memory off for the run.
	// Decided from the saved session before the turn is built.
	privateMemory bool
	// noMemoryWrites is set for privateMemory and for a bot pipeline's own
	// session (or one TARS cannot tell about): no daily log, "remember",
	// experience or task note.
	noMemoryWrites bool
	// conversation is the bot conversation the turn runs in, nil for an
	// ordinary turn (focus_bot_conversation.go).
	conversation          *botConversation
	invokedSkill          *skill.Definition
	invokedSkillReason    string
	invokedCommand        *skill.Definition
	invokedCommandReason  string
	availableSkillNames   []string
	capabilityVersionIDs  []string
	availableCommandNames []string
	transcriptPath        string
	history               []session.Message
	registry              *tool.Registry
	llmMessages           []llm.ChatMessage
	injectedSchemas       []llm.ToolSchema
	blockedTools          map[string]tool.BlockedToolError
	compaction            chatCompactionInfo
	mentionedPaths        []string
	mentionedSubagents    []chatSubagentMention
	relevantMemoryCount   int
	relevantMemoryTokens  int
	llmClient             llm.Client
	llmResolution         llm.TierResolution
	// resumeID is the upstream session this turn resumes; empty starts a
	// fresh one from the transcript (chat_upstream_session.go).
	resumeID string
	// instructions is the system prompt in named sections, with their
	// fingerprints, and instructionPlan what a resumed session must still be
	// told of it (chat_instructions.go).
	instructions       []instructionSection
	instructionPrints  map[string]string
	instructionPlan    instructionPlan
	tierRecommendation chatTierRecommendationState
	sessionStyle       sessionStyleValues
	sessionGoal        *session.SessionGoal
	sessionCritic      *session.SessionCritic
	// claudeCodeMCPServers is the session-effective MCP server list (global
	// extensions ∪ session-scoped extras, filtered by session tool config)
	// converted into the provider-agnostic shape consumed by
	// claude-code-cli's --mcp-config injection. nil when no servers apply.
	claudeCodeMCPServers []llm.ClaudeCodeMCPServer
	// claudeCodeSkills is the session-effective skill catalog (same snapshot
	// pipeline as the chat prompt) converted for claude-code-cli's
	// --plugin-dir materialization. nil when no skills apply.
	claudeCodeSkills []llm.ClaudeCodeSkill
	// cwd is the directory the turn works in: the session's current
	// directory, the same primary directory TARS's own file tools resolve
	// against. CLI providers run there.
	cwd string
	// turnID is the ID of the user message that starts the turn. It keys
	// the turn's checkpoint and is sent to the console before and after.
	turnID string

	// interactivePermissions: the client answers permission_request events.
	interactivePermissions bool
	// unattendedSource is set for a turn the server started ("focus"): its
	// tool prompts go to the ops queue under the session's mode.
	unattendedSource string

	// turnText collects the text the turn streams between its tool calls,
	// so persistChatResult saves them in stream order. nil saves the old
	// layout: every tool, then the reply.
	turnText *chatTurnText
	// focusMark is set when focus guidance was added to this turn; only
	// such a turn feeds the session's pipeline (focus_pipeline.go).
	focusMark *focusTurnMark
}

func decodeChatRequestPayload(w http.ResponseWriter, r *http.Request) (chatRequestPayload, bool) {
	var req chatRequestPayload
	if !decodeJSONBody(w, r, &req) {
		return chatRequestPayload{}, false
	}
	if strings.TrimSpace(req.Message) == "" {
		writeError(w, http.StatusBadRequest, "", "message is required")
		return chatRequestPayload{}, false
	}
	return req, true
}

func buildSessionChatRunState(
	requestWorkspaceDir string,
	workspaceID string,
	reqStore *session.Store,
	sessionID string,
	userMessage string,
	contentBlocks []llm.ContentBlock,
	subagentMentions []chatSubagentMention,
	tierInput *chatTierRecommendationPayload,
	autoRecommendTier bool,
	authRole string,
	deps chatHandlerDeps,
) (chatRunState, error) {
	return buildSessionChatRunStateIn(nil, requestWorkspaceDir, workspaceID, reqStore, sessionID, userMessage, contentBlocks, subagentMentions, tierInput, autoRecommendTier, authRole, deps)
}

// buildSessionChatRunStateIn is buildSessionChatRunState for a turn that
// runs in a bot's conversation (focus_bot_conversation.go): its history is
// the conversation's, and it keeps no shared memory.
func buildSessionChatRunStateIn(
	conv *botConversation,
	requestWorkspaceDir string,
	workspaceID string,
	reqStore *session.Store,
	sessionID string,
	userMessage string,
	contentBlocks []llm.ContentBlock,
	subagentMentions []chatSubagentMention,
	tierInput *chatTierRecommendationPayload,
	autoRecommendTier bool,
	authRole string,
	deps chatHandlerDeps,
) (chatRunState, error) {
	transcriptID := sessionID
	if conv != nil {
		transcriptID = conv.id
	}
	transcriptPath := reqStore.TranscriptPath(transcriptID)
	historySnapshot, err := loadSessionHistorySnapshot(transcriptPath, chatHistoryMaxTokens)
	if err != nil {
		return chatRunState{}, err
	}
	history := historySnapshot.Messages

	// Fetch session early for WorkDirs and the pinned tier
	sess, sessErr := reqStore.Get(sessionID)

	tierRecommendation, err := resolveChatTierRecommendation(tierInput, userMessage, len(history) == 0 && autoRecommendTier, sessionTierPin(sess, sessErr))
	if deps.turnEngine != "" {
		// The turn runs on its engine: no tier is recommended or reported.
		tierRecommendation, err = chatTierRecommendationState{}, nil
	}
	if err != nil {
		return chatRunState{}, err
	}
	requestedTier := ""
	if tierRecommendation.enabled() {
		requestedTier = tierRecommendation.ChosenTier.String()
	}
	chatClient, llmResolution, err := deps.resolveChatClientForTier(requestedTier)
	if err != nil {
		return chatRunState{}, err
	}
	if sessErr == nil {
		if err := pinChatTierIfAsked(reqStore, &sess, tierInput, tierRecommendation); err != nil {
			return chatRunState{}, err
		}
	}

	// Session artifacts directory — always available, isolated per session
	artifactsDir := filepath.Join(requestWorkspaceDir, "artifacts", sessionID)
	_ = os.MkdirAll(artifactsDir, 0o755)

	var sessionWorkDirs []string
	var sessionCurrentDir string
	if sessErr == nil && len(sess.WorkDirs) > 0 {
		sessionWorkDirs = append(sessionWorkDirs, sess.WorkDirs...)
		sessionCurrentDir = sess.CurrentDir
	} else {
		sessionWorkDirs = []string{artifactsDir}
	}
	policy := tool.NewPathPolicy(requestWorkspaceDir, sessionWorkDirs, sessionCurrentDir)
	privateMemory := conv != nil || (sessErr == nil && sess.IsPrivate())
	// A bot pipeline's own session reads memory as before, but writes none.
	noMemoryWrites := privateMemory || noSharedMemory(reqStore, sessionID)

	registry := buildChatToolRegistry(
		reqStore,
		workspaceID,
		sessionID,
		requestWorkspaceDir,
		policy,
		history,
		deps,
	)
	if privateMemory {
		registry = withoutPrivateTurnTools(registry)
	}
	extSnapshot := extensions.Snapshot{}
	if deps.tooling.Extensions != nil {
		extSnapshot = deps.tooling.Extensions.Snapshot()
	}
	if sessErr == nil {
		extSnapshot = augmentSnapshotWithCwdSkills(extSnapshot, sess.CurrentDir)
	}
	var sessionCommands []skill.Definition
	if sessErr == nil {
		var commandDiags []string
		sessionCommands, commandDiags = loadSessionCwdCommands(sess.CurrentDir)
		extSnapshot.Diagnostics = append(extSnapshot.Diagnostics, commandDiags...)
	}
	var sessionToolConfigs []session.SessionToolConfig
	effectivePromptOverride := ""
	if sessErr == nil {
		effTC, effPrompt, present := effectiveSessionView(deps.tooling.OverrideService, sess)
		if present {
			sessionToolConfigs = append(sessionToolConfigs, effTC)
		}
		effectivePromptOverride = effPrompt
	}
	extSnapshot = filterExtensionsSnapshotForSession(extSnapshot, sessionToolConfigs...)
	if len(sessionToolConfigs) > 0 {
		sessionCommands = applySessionCommandConfig(sessionCommands, sessionToolConfigs[0])
	}
	resolvedCommand := resolveCommandSelectionFromDefinitions(userMessage, sessionCommands, sessionToolConfigs...)
	resolvedSkill := skillSelection{}
	if resolvedCommand.Definition == nil {
		resolvedSkill = resolveSkillSelectionFromSnapshot(userMessage, extSnapshot, requestWorkspaceDir, sessionID, sessionToolConfigs...)
	}
	invokedSkill := resolvedSkill.Definition
	memoryCache := deps.tooling.MemoryCache
	if privateMemory {
		memoryCache = noRecall
	}
	contextDetails, err := prepareChatContextDetailsWithCache(requestWorkspaceDir, sessionID, userMessage, extSnapshot, invokedSkill, memoryCache, deps.tooling.MemorySemanticConfig, sessionWorkDirs, sessionCurrentDir, deps.tooling.PlanClarifyMode)
	if err != nil {
		return chatRunState{}, err
	}
	instructions := contextDetails.Instructions
	systemPrompt := contextDetails.SystemPrompt
	deps.logger.Debug().
		Str("session_id", sessionID).
		Int("history_messages", len(history)).
		Int("history_tokens", historySnapshot.Tokens).
		Bool("compaction_used", historySnapshot.CompactionUsed).
		Int("relevant_memory_count", contextDetails.RelevantMemoryCount).
		Int("relevant_memory_tokens", contextDetails.RelevantMemoryTokens).
		Int("system_prompt_len", len(systemPrompt)).
		Int("system_prompt_tokens", promptTokenEstimate(systemPrompt)).
		Int("context_window", llmResolution.ContextWindow).
		Msg("chat context assembled")

	// Pre-flight: report a projected overrun here, where the numbers are
	// still ours, rather than letting it come back as a provider error with
	// no indication of which part of the assembly was too big.
	if overrun := config.ContextWindowOverrun(
		llmResolution.ContextWindow,
		historySnapshot.Tokens,
		promptTokenEstimate(systemPrompt)+contextDetails.RelevantMemoryTokens,
		llmResolution.MaxTokens,
		llmResolution.ThinkingBudget,
	); overrun > 0 {
		deps.logger.Warn().
			Str("session_id", sessionID).
			Str("model", llmResolution.Model).
			Int("context_window", llmResolution.ContextWindow).
			Int("history_tokens", historySnapshot.Tokens).
			Int("system_prompt_tokens", promptTokenEstimate(systemPrompt)).
			Int("relevant_memory_tokens", contextDetails.RelevantMemoryTokens).
			Int("max_tokens", llmResolution.MaxTokens).
			Int("overrun_tokens", overrun).
			Msg("assembled request is projected to exceed the model's context window")
	}

	if sessErr == nil && strings.TrimSpace(effectivePromptOverride) != "" {
		instructions = append(instructions, instructionSection{
			name: instructionOverride, text: "\n\n## Session Prompt Override\n" + strings.TrimSpace(effectivePromptOverride) + "\n",
		})
	}
	sessionStyle := effectiveSessionStyle(deps.tooling.StyleDefaults, nil)
	if sessErr == nil {
		sessionStyle = effectiveSessionStyle(deps.tooling.StyleDefaults, sess.StyleControl)
		instructions = append(instructions, instructionSection{
			name: instructionStyle, text: formatSessionStylePrompt(sessionStyle, sess.AutomationConsent),
		})
		if sess.AutomationConsent.AllowsAutonomousMutation() {
			instructions = append(instructions, instructionSection{
				name: instructionMutationConsent, text: "granted", inStyle: true,
			})
		}
	}
	var sessionGoal *session.SessionGoal
	if sessErr == nil && sess.Goal.IsActive() {
		sessionGoal = sess.Goal
		instructions = append(instructions, instructionSection{name: instructionGoal, text: formatSessionGoalPrompt(sessionGoal)})
	}
	var sessionCritic *session.SessionCritic
	if sessErr == nil && sess.Critic.IsEnabled() {
		sessionCritic = sess.Critic
		instructions = append(instructions, instructionSection{name: instructionCritic, text: formatSessionCriticPrompt(sessionCritic)})
	}
	if conv != nil && conv.role != "" {
		instructions = append(instructions, botRoleSection(conv.role))
	}
	systemPrompt = instructionsPrompt(instructions)
	// Drain any pending critic feedback queued by the async reviewer on a
	// previous turn into this turn's context.
	criticFeedback := ""
	if sessionCritic.IsEnabled() {
		if pending, perr := reqStore.TakePendingCriticFeedback(sessionID); perr == nil && strings.TrimSpace(pending.Feedback) != "" {
			criticFeedback = pending.Feedback
			deps.logger.Debug().
				Str("session_id", sessionID).
				Str("critic_trigger", pending.Trigger).
				Int("critic_round", pending.Round).
				Msg("drained pending critic feedback into next turn")
		} else if perr != nil {
			deps.logger.Debug().Err(perr).Str("session_id", sessionID).Msg("drain pending critic feedback failed")
		}
	}

	// The system prompt holds only what stays the same from turn to turn of
	// the session (skills, override, style, goal, critic), so every provider
	// can reuse it and the history behind it as a cached prefix. What only
	// this turn has — the invoked command, mentioned subagents, the goal's
	// remaining budget, critic feedback, recall and clock — rides on the user
	// turn, after the history, and is not saved in the transcript.
	turnContext := joinTurnContext(
		formatInvokedCommandPrompt(requestWorkspaceDir, resolvedCommand.Definition),
		formatChatSubagentMentionHint(subagentMentions),
		formatSessionGoalBudget(sessionGoal),
		criticFeedback,
		contextDetails.SystemPromptTail,
		// CASE's Bridge: the TARS snapshot its question is answered from,
		// only on a turn of CASE's own session (case_bridge.go).
		deps.tooling.Case.turnContext(sessionID),
		// A bot's turn: what the team recorded so far (focus_bot_handoff.go).
		focusBotHandoff(conv, reqStore, sessionID, sessionCurrentDir),
		// The second engine's first turn: what it takes over
		// (focus_engine_switch.go).
		focusEngineHandoff(conv, reqStore, sessionID, len(history) == 0),
		// A first turn: the developer's confirmed memory of the repository
		// (dev_memory_turn.go), "" unless dev_memory.enabled is on.
		deps.tooling.DevMemory.turnContext(conv, reqStore, sessionID, sessionCurrentDir, deps.tooling.DevMemory.firstTurn(transcriptPath)),
	)
	llmMessages := buildLLMMessagesWithTail(systemPrompt, turnContext, history, userMessage, contentBlocks)
	resolvedTools := resolveInjectedToolPolicyFor(registry, authRole, deps.tooling.ToolsAllowHighRiskUser, deps.tooling.WorkScheduler != nil, sessionToolConfigs...)
	injectedSchemas := resolvedTools.Schemas
	deps.logger.Debug().
		Str("session_id", sessionID).
		Int("tool_count_injected", len(injectedSchemas)).
		Strs("injected_tools", toolNamesFromSchemas(injectedSchemas)).
		Msg("tool injection result")

	return chatRunState{
		cwd:                   policy.PrimaryDir,
		instructions:          instructions,
		requestWorkspaceDir:   requestWorkspaceDir,
		memorySemantic:        deps.tooling.MemorySemanticConfig,
		workspaceID:           workspaceID,
		store:                 reqStore,
		sessionID:             sessionID,
		sessionKind:           strings.TrimSpace(sess.Kind),
		privateMemory:         privateMemory,
		conversation:          conv,
		noMemoryWrites:        noMemoryWrites,
		invokedSkill:          invokedSkill,
		invokedSkillReason:    resolvedSkill.Reason,
		invokedCommand:        resolvedCommand.Definition,
		invokedCommandReason:  resolvedCommand.Reason,
		availableSkillNames:   skillNamesFromDefinitions(extSnapshot.Skills),
		availableCommandNames: skillNamesFromDefinitions(sessionCommands),
		transcriptPath:        transcriptPath,
		history:               history,
		registry:              registry,
		llmMessages:           llmMessages,
		injectedSchemas:       injectedSchemas,
		blockedTools:          resolvedTools.Blocked,
		mentionedSubagents:    subagentMentions,
		relevantMemoryCount:   contextDetails.RelevantMemoryCount,
		relevantMemoryTokens:  contextDetails.RelevantMemoryTokens,
		llmClient:             chatClient,
		llmResolution:         llmResolution,
		tierRecommendation:    tierRecommendation,
		sessionStyle:          sessionStyle,
		sessionGoal:           sessionGoal,
		sessionCritic:         sessionCritic,
		claudeCodeMCPServers:  toClaudeCodeMCPServers(extSnapshot.MCPServers),
		claudeCodeSkills:      toClaudeCodeSkills(extSnapshot.Skills),
	}, nil
}

// formatSessionGoalPrompt produces the system-prompt section that surfaces
// the active session goal to the LLM. Returns an empty string when goal is
// nil so callers can use it unconditionally. It holds nothing that changes
// while the goal is active; the remaining budget is formatSessionGoalBudget.
func formatSessionGoalPrompt(goal *session.SessionGoal) string {
	if !goal.IsActive() {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\n## Active Session Goal\n")
	b.WriteString(strings.TrimSpace(goal.Description))
	b.WriteString("\n\nKeep working toward this goal across turns without waiting for the user. ")
	b.WriteString("Once you are confident it is satisfied, say so plainly in your final reply — an independent judge will verify and clear the goal. ")
	b.WriteString("If the goal is not yet satisfied, continue making concrete progress on the next step rather than asking for confirmation.\n")
	b.WriteString("Setting this goal pre-approved your plans: when you draft a plan with the `tasks` tool, do not stop at plan_propose — approve it and start executing in the same turn.\n")
	return b.String()
}

// formatSessionGoalBudget reports the goal's remaining auto-continues. Every
// auto-continue spends one, so it goes in the turn context, not the system
// prompt.
func formatSessionGoalBudget(goal *session.SessionGoal) string {
	if !goal.IsActive() {
		return ""
	}
	budget := max(goal.MaxAutoContinues-goal.AutoContinueCount, 0)
	return "Active Session Goal — auto-continue budget remaining: " + strconv.Itoa(budget) + "/" + strconv.Itoa(goal.MaxAutoContinues)
}

func prepareChatRunState(r *http.Request, req chatRequestPayload, deps chatHandlerDeps, origin chatTurnOrigin) (chatRunState, int, string, error) {
	reqStore, requestWorkspaceDir, workspaceID, err := resolveSessionStoreForRequest(deps.workspaceDir, deps.store, r)
	if err != nil {
		deps.logger.Error().Err(err).Msg("resolve workspace session store failed")
		return chatRunState{}, http.StatusInternalServerError, "resolve workspace failed", err
	}

	// beginTurn may have taken a while, and an unreadable folder would look
	// like a missing session below.
	if err := checkChatTurn(r.Context(), reqStore, chatClaimKey(req.SessionID, deps.mainSessionID)); err != nil {
		return chatRunState{}, http.StatusServiceUnavailable, err.Error(), err
	}
	sessionID, err := resolveChatSession(reqStore, req.SessionID, deps.mainSessionID)
	if err != nil {
		if strings.TrimSpace(req.SessionID) == "" {
			deps.logger.Error().Err(err).Msg("create session failed")
			return chatRunState{}, http.StatusInternalServerError, "create session failed", err
		}
		return chatRunState{}, http.StatusNotFound, "session not found", err
	}

	// A bot's turn keeps its transcript and provider session in its own
	// conversation; everything else is the pipeline's.
	conv, err := turnConversation(r.Context(), reqStore, sessionID)
	if err != nil {
		return chatRunState{}, http.StatusServiceUnavailable, err.Error(), err
	}
	conversationID := sessionID
	if conv != nil {
		conversationID = conv.id
	}
	transcriptPath := reqStore.TranscriptPath(conversationID)
	deps.logger.Debug().Str("session_id", sessionID).Str("transcript_path", transcriptPath).Msg("chat session resolved")
	// Size history against the model that will serve this turn, not against
	// a global constant that cannot know whether the tier is on a 200k or a
	// 1M window.
	//
	// The tier is resolved again inside buildSessionChatRunState, which may
	// additionally apply an auto-recommendation. That path only engages on a
	// session's first message, where there is no history to compact, so the
	// explicit, pinned, or default tier is the right one to size against here.
	compactionOpts := deps.tooling.Compaction
	priorSess, priorSessErr := reqStore.Get(sessionID)
	pinnedTier := sessionTierPin(priorSess, priorSessErr)
	if deps.turnEngine, err = chatTurnEngine(reqStore, sessionID, conv, req, pinnedTier); err != nil {
		return chatRunState{}, http.StatusServiceUnavailable, err.Error(), err
	}
	// Its resumed provider session is the conversation's.
	upstreamSess := priorSess
	if conv != nil {
		if upstreamSess, err = reqStore.Get(conv.id); err != nil {
			return chatRunState{}, http.StatusServiceUnavailable, errBotConversation.Error(), errBotConversation
		}
	}
	// A bot's turn runs as that bot: its instructions and its tier, on an
	// engine it can still use (focus_bot_identity.go).
	botTurn := conv != nil && upstreamSess.PrivatePurpose == session.PrivateBot
	if botTurn {
		identity, err := focusBotIdentity(reqStore, sessionID, upstreamSess.BotID)
		if err != nil {
			return chatRunState{}, http.StatusServiceUnavailable, err.Error(), err
		}
		conv.bot, conv.role = upstreamSess.BotID, identity.instructions
		if identity.tier != "" {
			req.TierRecommendation = botTierRequest(identity.tier)
		}
		if err := checkBotTurnEngine(deps, chatRequestedTier(req, pinnedTier)); err != nil {
			return chatRunState{}, http.StatusServiceUnavailable, err.Error(), err
		}
	}
	var turnProviderKind string
	if _, sizing, resolveErr := deps.resolveChatClientForTier(chatRequestedTier(req, pinnedTier)); resolveErr == nil {
		compactionOpts = applyTierContextWindow(compactionOpts, sizing, deps.logger)
		turnProviderKind = sizing.Provider
	}
	compactionInfo, err := maybeAutoCompactSession(requestWorkspaceDir, transcriptPath, sessionID, reqStore, deps.router, deps.logger, compactionOpts, deps.tooling.MemorySemanticConfig)
	if err != nil {
		deps.logger.Error().Err(err).Str("session_id", sessionID).Msg("auto compaction failed")
		return chatRunState{}, http.StatusInternalServerError, "auto compaction failed", err
	}
	contentBlocks := attachmentsToContentBlocks(req.Attachments)
	mentionBlocks, mentionedPaths, err := chatMentionsToContentBlocks(reqStore, requestWorkspaceDir, sessionID, req.Mentions)
	if err != nil {
		return chatRunState{}, http.StatusBadRequest, err.Error(), err
	}
	contentBlocks = append(contentBlocks, mentionBlocks...)
	subagentMentions, err := normalizeChatSubagentMentions(deps.tooling.AgentRuntime, req.SubagentMentions)
	if err != nil {
		return chatRunState{}, http.StatusBadRequest, err.Error(), err
	}
	req.Message = appendConsoleContext(req.Message, req.ConsoleContext)
	// A resuming CLI provider (claude-code-cli/antigravity-cli) never
	// replays the transcript, so an initiative-authored message it never
	// generated itself needs to ride along on the next user turn once,
	// the same way console context/review notes do (tars#1220).
	resumeID := resumableUpstreamSession(upstreamSess, turnProviderKind, transcriptPath, deps.tooling.UsageTracker, deps.logger)
	initiativeNote := ""
	if noted := maybeAppendInitiativeContext(req.Message, transcriptPath, turnProviderKind, resumeID, deps.logger); noted != req.Message {
		initiativeNote = strings.TrimPrefix(noted, strings.TrimRight(req.Message, "\n"))
		req.Message = noted
	}
	// Read again: compaction can call a model, and the pipeline may have
	// moved on or become unreadable meanwhile. Nothing of this turn is saved
	// yet, but a worktree, its lease and a compaction stay.
	pipeline, hasPipeline, err := readTurnPipeline(reqStore, sessionID)
	if err != nil {
		return chatRunState{}, http.StatusServiceUnavailable, err.Error(), err
	}
	var focusMark *focusTurnMark
	if hasPipeline {
		req.Message, focusMark = appendFocusGuidanceTo(pipeline, req.Message, reqStore, sessionID, focusQuestionGateFrom(r.Context()), deps.logger)
	}
	req.Message, err = appendReviewNotes(r.Context(), deps.tooling.Checkpoints, sessionID, req.Message, req.ReviewNotes)
	if err != nil {
		return chatRunState{}, http.StatusBadRequest, err.Error(), err
	}
	authRole := strings.TrimSpace(serverauth.RoleFromRequest(r))
	state, err := buildSessionChatRunStateIn(
		conv,
		requestWorkspaceDir,
		workspaceID,
		reqStore,
		sessionID,
		req.Message,
		contentBlocks,
		subagentMentions,
		req.TierRecommendation,
		// A bot runs on its own tier or the usual one, never on a first
		// message's guess, which the engine check above did not see.
		!botTurn,
		authRole,
		deps,
	)
	if err != nil {
		deps.logger.Error().Err(err).Msg("build chat run state failed")
		return chatRunState{}, http.StatusInternalServerError, "prepare chat context failed", err
	}
	if state.llmResolution.Provider != turnProviderKind {
		resumeID = resumableUpstreamSession(upstreamSess, state.llmResolution.Provider, transcriptPath, deps.tooling.UsageTracker, deps.logger)
	}
	if providerResumesUpstream(state.llmResolution.Provider) {
		state.instructionPrints = instructionFingerprints(instructionKey(requestWorkspaceDir, deps.logger), state.instructions)
	}
	if resumeID != "" {
		state.instructionPlan = planInstructions(upstreamSess.UpstreamInstructions, state.instructions, state.instructionPrints)
		if state.instructionPlan.fresh {
			deps.logger.Info().Str("session_id", sessionID).
				Msg("instructions that must not linger changed; starting a fresh upstream session")
			resumeID = ""
		}
	}
	// On disk before the turn is: a server that dies while another kind's
	// turn runs must not resume past it, and instructions on their way to
	// the upstream session are neither delivered nor the ones it had.
	state.resumeID, err = settleUpstreamSession(state.upstream(), conversationID, upstreamSess.UpstreamSessionID, state.llmResolution.Provider, resumeID, state.instructionPlan.pending)
	if err != nil {
		deps.logger.Error().Err(err).Str("session_id", sessionID).Msg("save upstream session failed")
		return chatRunState{}, http.StatusInternalServerError, "save session failed", err
	}
	lastMessage := &state.llmMessages[len(state.llmMessages)-1]
	if state.resumeID == "" {
		// The whole prompt and transcript go out: nothing to add to them.
		state.instructionPlan = instructionPlan{}
		if initiativeNote != "" {
			req.Message = strings.Replace(req.Message, initiativeNote, "", 1)
			lastMessage.Content = strings.Replace(lastMessage.Content, initiativeNote, "", 1)
		}
	}
	lastMessage.Content = appendToTurnContext(lastMessage.Content, state.instructionPlan.block)
	state.compaction = compactionInfo
	state.focusMark = focusMark
	state.mentionedPaths = mentionedPaths
	state.mentionedSubagents = subagentMentions
	state.capabilityVersionIDs, err = resolvePromotedCapabilityVersionIDs(r.Context(), deps.tooling.WorkLedger, workspaceID, state.invokedSkill)
	if err != nil {
		deps.logger.Warn().Err(err).Str("workspace_id", workspaceID).Str("skill", skillNameOrEmpty(state.invokedSkill)).Msg("resolve promoted capability attribution failed")
		state.capabilityVersionIDs = nil
	}
	if compactionInfo.Applied && strings.TrimSpace(compactionInfo.Mode) != "" {
		setMode := func() error { return reqStore.SetLastCompactionMode(sessionID, compactionInfo.Mode) }
		if conv != nil {
			setMode = func() error { return reqStore.SetPrivateLastCompactionMode(conv.access, conv.id, compactionInfo.Mode) }
		}
		if setErr := setMode(); setErr != nil {
			deps.logger.Warn().Err(setErr).Str("session_id", sessionID).Msg("persist last compaction mode failed")
		}
	}

	userMsg := session.Message{
		Role:      "user",
		Content:   req.Message,
		Timestamp: time.Now().UTC(),
		// Origin marks a turn the server started on its own, not typed by a
		// person (tars#1249) — the initiative observer's activity reader
		// (readSessionActivity) excludes it from LastUserAt/Busy/RecentUser.
		Origin: origin.messageOrigin(),
	}
	// Known before saving, so the turn's checkpoint and the console can
	// refer to this message.
	if id, idErr := session.NewMessageID(userMsg.Timestamp); idErr == nil {
		userMsg.ID = id
	}
	if err := session.AppendMessage(transcriptPath, userMsg); err != nil {
		deps.logger.Error().Err(err).Msg("append user message failed")
		return chatRunState{}, http.StatusInternalServerError, "save message failed", err
	}
	state.turnID = userMsg.ID

	return state, 0, "", nil
}

func resolvePromotedCapabilityVersionIDs(ctx context.Context, ledger *workstore.Store, workspaceID string, invokedSkill *skill.Definition) ([]string, error) {
	if ledger == nil || invokedSkill == nil || strings.TrimSpace(invokedSkill.Name) == "" {
		return nil, nil
	}
	versions, err := ledger.ListCapabilityVersions(ctx, workstore.ListCapabilityVersionsFilter{
		WorkspaceID: workspaceID, CapabilityName: strings.TrimSpace(invokedSkill.Name),
		States: []workstore.CapabilityState{workstore.CapabilityStatePromoted}, Limit: 1000,
	})
	if err != nil {
		return nil, err
	}
	if len(versions) == 0 {
		return nil, nil
	}
	latest := versions[0]
	for _, version := range versions[1:] {
		if version.Version > latest.Version {
			latest = version
		}
	}
	return []string{latest.ID}, nil
}

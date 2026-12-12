package agentloop

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/devlikebear/tars/internal/llm"
	"github.com/devlikebear/tars/internal/secrets"
	"github.com/devlikebear/tars/internal/tool"
)

type EventType string

const (
	EventLoopStart  EventType = "loop_start"
	EventBeforeLLM  EventType = "before_llm"
	EventAfterLLM   EventType = "after_llm"
	EventBeforeTool EventType = "before_tool_call"
	EventAfterTool  EventType = "after_tool_call"
	// EventProviderTool fires once for each tool the upstream provider
	// already executed internally (currently only claude-code-cli). It
	// surfaces audit data — ToolName, ToolCallID, ToolArgs — without
	// triggering local execution. Observers (console, ops) treat it as a
	// read-only signal of what the upstream agent did.
	EventProviderTool EventType = "provider_tool"
	// EventProviderToolResult fires when a provider that reports tools live
	// (llm.ChatOptions.OnProviderTool) gets a tool's result back: ToolResult
	// and ToolIsError are set. Like EventProviderTool it is observation only.
	EventProviderToolResult EventType = "provider_tool_result"
	EventLoopEnd            EventType = "loop_end"
	EventLoopError          EventType = "error"
	// DefaultMaxLoopIters is a runaway backstop, not a work budget: a turn
	// that is making progress should never reach it. Stuck turns are caught
	// earlier by the repeated-call and consecutive-error checks.
	DefaultMaxLoopIters   = 200
	repeatedToolCallLimit = 3
	// consecutiveToolErrorLimit ends the tool phase of a turn after this many
	// tool calls in a row came back as errors (failures and denials alike).
	// One success resets the count.
	consecutiveToolErrorLimit = 8
	autoExecCommandFallback   = "pwd"
)

type Event struct {
	Type                       EventType
	Iteration                  int
	MessageCount               int
	ToolName                   string
	ToolCallID                 string
	ToolArgs                   string
	ToolResult                 string
	ToolIsError                bool
	ToolEffectClass            string
	ToolIdempotencyKeyArgument string
	ToolReplayed               bool
	ToolReceiptID              string
	// ToolFileChanges lists the files a tool call changed (#1032), from
	// Result.FileChanges. Replayed and denied calls carry none.
	ToolFileChanges []tool.FileChange
	SessionID       string
	Err             error
}

type Hook interface {
	OnEvent(ctx context.Context, evt Event)
}

type HookFunc func(ctx context.Context, evt Event)

func (f HookFunc) OnEvent(ctx context.Context, evt Event) {
	f(ctx, evt)
}

type Loop struct {
	client   llm.Client
	registry *tool.Registry
	hooks    []Hook
}

func NewLoop(client llm.Client, registry *tool.Registry, hooks ...Hook) *Loop {
	return &Loop{
		client:   client,
		registry: registry,
		hooks:    hooks,
	}
}

// toolChoiceForIteration applies a choice that forces a tool call (required,
// or one named tool) to the first LLM call only. Forced on every call, the
// model can never answer in text: it keeps calling tools until a loop guard
// ends the turn with an error. Auto and none hold for the whole run.
func toolChoiceForIteration(choice *llm.ToolChoice, iteration int) *llm.ToolChoice {
	if choice == nil || iteration == 0 {
		return choice
	}
	switch choice.Mode {
	case llm.ToolChoiceModeRequired, llm.ToolChoiceModeSpecific:
		return nil
	}
	return choice
}

type RunOptions struct {
	MaxIterations    int
	OnDelta          func(text string)
	OnReasoningDelta func(text string)
	Tools            []llm.ToolSchema
	BlockedTools     map[string]tool.BlockedToolError
	// ToolChoice that forces a call (required/specific) holds for the first
	// LLM call only; see toolChoiceForIteration.
	ToolChoice     *llm.ToolChoice
	ResponseFormat *llm.ResponseFormat
	AutoExpandOnce bool
	// OnTurnEnd is invoked when the LLM produces a turn with zero tool calls
	// (i.e. the natural stopping point). It can request another iteration by
	// returning a non-empty `injectInput` string, which will be appended as a
	// user-role message and the loop will continue. Returning an empty
	// `injectInput` lets the loop terminate as usual. Returning an error
	// aborts the loop.
	OnTurnEnd        func(ctx context.Context, lastResp llm.ChatResponse) (injectInput string, err error)
	BeforeTool       func(ctx context.Context, event Event) error
	AfterTool        func(ctx context.Context, event Event) error
	AfterLLM         func(ctx context.Context, event Event) error
	ProviderTool     func(ctx context.Context, event Event) error
	ReplayToolResult func(ctx context.Context, request ToolReplayRequest) (ToolReplayResult, bool)
	// ResumeSessionID seeds the first iteration's ChatOptions.ResumeSessionID
	// so resumable providers (claude-code-cli and antigravity-cli) continue an
	// existing upstream session rather than starting a new one. Subsequent iterations
	// auto-update from the previous response's SessionID so the whole loop
	// stays attached to the same upstream session.
	ResumeSessionID string
	// PersistUpstreamSession asks a resumable provider to save the session a
	// fresh first iteration starts, so later iterations and later turns can
	// resume it (see llm.ChatOptions.PersistSession).
	PersistUpstreamSession bool
	// WorkDir is forwarded to ChatOptions on every iteration: the directory
	// a CLI-backed provider runs in, such as a chat session's cwd.
	WorkDir string
	// AddDirs is forwarded to ChatOptions.AddDirs on every iteration: more
	// folders a CLI-backed provider should be able to reach besides WorkDir,
	// such as a chat session's other registered work dirs.
	AddDirs []string
	// CacheKey is forwarded to ChatOptions.CacheKey on every call the loop
	// makes, the final tool-suppressed answer included, so all of a turn's
	// requests share one prompt-cache routing key (see llm.ChatOptions).
	CacheKey string
	// ClaudeCodeMCPServers is forwarded to ChatOptions on every iteration so
	// the claude-code-cli provider can inject the same MCP server set per
	// turn. Other providers ignore it.
	ClaudeCodeMCPServers []llm.ClaudeCodeMCPServer
	// ClaudeCodePermissionMode selects --permission-mode for the
	// claude-code-cli provider. Forwarded as-is; invalid values fall back to
	// "auto" inside the provider.
	ClaudeCodePermissionMode string
	// ClaudeCodeSkills is forwarded to ChatOptions on every iteration so the
	// claude-code-cli provider materializes the same session skill catalog
	// as a --plugin-dir per turn. Other providers ignore it.
	ClaudeCodeSkills []llm.ClaudeCodeSkill
	// ClaudeCodePermissionDeny is forwarded to ChatOptions on every iteration
	// so the claude-code-cli provider materializes the same session-scoped
	// permission deny rules as a --settings file per turn. Other providers
	// ignore it.
	ClaudeCodePermissionDeny []string
	// ClaudeCodeDisableAutoMemory is forwarded to ChatOptions on every
	// iteration (see llm.ChatOptions.ClaudeCodeDisableAutoMemory).
	ClaudeCodeDisableAutoMemory bool
	// ClaudeCodePermissionHandler is forwarded to ChatOptions on every
	// iteration so the claude-code-cli provider hands its permission prompts
	// to the caller (see llm.ChatOptions.ClaudeCodePermissionHandler). Nil
	// leaves the provider on its one-shot path. Other providers ignore it.
	ClaudeCodePermissionHandler llm.ClaudeCodePermissionHandler
	// ClaudeCodePermissionAllow is forwarded to ChatOptions on every
	// iteration: Claude Code rules allowed without asking. Take them only
	// from the person's own "always allow" choices (see
	// llm.ChatOptions.ClaudeCodePermissionAllow). Other providers ignore it.
	ClaudeCodePermissionAllow []string
	// ClaudeCodeEnv is forwarded to ChatOptions on every iteration (see
	// llm.ChatOptions.ClaudeCodeEnv). Other providers ignore it.
	ClaudeCodeEnv []string
	// OnProcessStart is forwarded to ChatOptions on every iteration (see
	// llm.ChatOptions.OnProcessStart).
	OnProcessStart func(pid int)
	// ClaudeCodeTurnHold is forwarded to ChatOptions on every iteration (see
	// llm.ChatOptions.ClaudeCodeTurnHold). Other providers ignore it.
	ClaudeCodeTurnHold *llm.TurnHold
	// ToolAuthorizer, when set, is asked before each tool call runs and may
	// deny it (see ToolAuthorizer). Nil runs every allowed call.
	ToolAuthorizer ToolAuthorizer
}

type ToolReplayRequest struct {
	ToolName               string
	ToolCallID             string
	ToolArgs               string
	EffectClass            string
	IdempotencyKeyArgument string
}

type ToolReplayResult struct {
	Result    string
	IsError   bool
	ReceiptID string
}

func (l *Loop) Run(ctx context.Context, initial []llm.ChatMessage, opts RunOptions) (llm.ChatResponse, error) {
	maxIters := opts.MaxIterations
	if maxIters <= 0 {
		maxIters = DefaultMaxLoopIters
	}

	messages := append([]llm.ChatMessage(nil), initial...)
	allowedTools := allowedToolSetFromSchemas(opts.Tools)
	llmTools := append([]llm.ToolSchema(nil), opts.Tools...)
	autoExpanded := false
	lastToolOutcomeSig := ""
	repeatedToolOutcomeCount := 0
	repeatedInvalidExecCount := 0
	consecutiveToolErrors := 0
	// stopNotice is what the model is told when the loop takes its tools
	// away; the default is the iteration limit.
	stopNotice := iterationLimitNotice(maxIters)
	execAutoCorrectUsed := false
	l.emit(ctx, Event{Type: EventLoopStart, MessageCount: len(messages)})

	// activeResumeID threads the upstream session handle through each
	// iteration. Starts from caller intent, then follows whatever the
	// provider returns so we stay attached to the same session even when the
	// provider mints a fresh ID on the first (fresh) call.
	seededResumeID := strings.TrimSpace(opts.ResumeSessionID)
	activeResumeID := seededResumeID

toolPhase:
	for i := 0; i < maxIters; i++ {
		l.emit(ctx, Event{Type: EventBeforeLLM, Iteration: i + 1, MessageCount: len(messages)})
		live := &providerToolRelay{loop: l, ctx: ctx, iteration: i + 1}
		resp, err := l.client.Chat(ctx, messages, llm.ChatOptions{
			OnDelta:                  opts.OnDelta,
			OnReasoningDelta:         opts.OnReasoningDelta,
			OnProviderTool:           live.report,
			Tools:                    llmTools,
			ToolChoice:               toolChoiceForIteration(opts.ToolChoice, i),
			ResponseFormat:           opts.ResponseFormat,
			ResumeSessionID:          activeResumeID,
			PersistSession:           opts.PersistUpstreamSession,
			WorkDir:                  opts.WorkDir,
			AddDirs:                  opts.AddDirs,
			CacheKey:                 opts.CacheKey,
			ClaudeCodeMCPServers:     opts.ClaudeCodeMCPServers,
			ClaudeCodePermissionMode: opts.ClaudeCodePermissionMode,
			ClaudeCodeSkills:         opts.ClaudeCodeSkills,
			ClaudeCodePermissionDeny: opts.ClaudeCodePermissionDeny,
			// Set after the aligned block: gofmt would widen every key above.
			ClaudeCodePermissionHandler: opts.ClaudeCodePermissionHandler,
			ClaudeCodePermissionAllow:   opts.ClaudeCodePermissionAllow,
			ClaudeCodeTurnHold:          opts.ClaudeCodeTurnHold,
			ClaudeCodeDisableAutoMemory: opts.ClaudeCodeDisableAutoMemory,
			ClaudeCodeEnv:               opts.ClaudeCodeEnv,
			OnProcessStart:              opts.OnProcessStart,
		})
		if err != nil {
			// A session an earlier iteration saved (or the caller resumed)
			// is still there after this call failed; say so unless the
			// provider already named the session it used.
			if activeResumeID != "" && (opts.PersistUpstreamSession || seededResumeID != "") && llm.UpstreamSessionIDFromError(err) == "" {
				err = &llm.UpstreamSessionError{SessionID: activeResumeID, Err: err}
			}
			l.emit(ctx, Event{Type: EventLoopError, Iteration: i + 1, Err: err})
			return llm.ChatResponse{}, err
		}
		afterLLMEvent := Event{Type: EventAfterLLM, Iteration: i + 1, MessageCount: len(messages), SessionID: strings.TrimSpace(resp.SessionID)}
		if opts.AfterLLM != nil {
			if hookErr := opts.AfterLLM(ctx, afterLLMEvent); hookErr != nil {
				l.emit(ctx, Event{Type: EventLoopError, Iteration: i + 1, Err: hookErr})
				return llm.ChatResponse{}, hookErr
			}
		}
		l.emit(ctx, afterLLMEvent)

		// Surface tools the upstream provider already executed (CLI-backed
		// providers run tools inside their own subprocesses and report them
		// via stream-json tool_use blocks). These do NOT enter the tool
		// execution branch below; they're observation-only audit signals.
		// Calls the provider already reported live are not emitted again,
		// but the caller's ProviderTool hook still sees every call here.
		for _, ptc := range resp.ProviderExecutedTools {
			providerEvent := providerToolEvent(i+1, ptc)
			if opts.ProviderTool != nil {
				if hookErr := opts.ProviderTool(ctx, providerEvent); hookErr != nil {
					l.emit(ctx, Event{Type: EventLoopError, Iteration: i + 1, ToolName: ptc.Name, ToolCallID: ptc.ID, Err: hookErr})
					return llm.ChatResponse{}, hookErr
				}
			}
			if !live.reported(ptc.ID) {
				l.emit(ctx, providerEvent)
			}
		}

		if sid := strings.TrimSpace(resp.SessionID); sid != "" {
			activeResumeID = sid
		}

		messages = append(messages, resp.Message)
		if len(resp.Message.ToolCalls) == 0 {
			if opts.OnTurnEnd != nil {
				injectInput, hookErr := opts.OnTurnEnd(ctx, resp)
				if hookErr != nil {
					l.emit(ctx, Event{Type: EventLoopError, Iteration: i + 1, Err: hookErr})
					return llm.ChatResponse{}, hookErr
				}
				if strings.TrimSpace(injectInput) != "" {
					messages = append(messages, llm.ChatMessage{
						Role:    "user",
						Content: injectInput,
					})
					continue
				}
			}
			l.emit(ctx, Event{Type: EventLoopEnd, Iteration: i + 1, MessageCount: len(messages)})
			return resp, nil
		}

		if l.registry == nil {
			err := fmt.Errorf("tool registry is not configured")
			l.emit(ctx, Event{Type: EventLoopError, Iteration: i + 1, Err: err})
			return llm.ChatResponse{}, err
		}

		for _, call := range resp.Message.ToolCalls {
			callName := normalizeToolName(call.Name)
			isExecCall := tool.IsExecToolName(callName)
			effectiveArgs := call.Arguments
			if isExecCall {
				correctedArgs, corrected := autoCorrectExecArguments(effectiveArgs, !execAutoCorrectUsed)
				if corrected {
					effectiveArgs = correctedArgs
					execAutoCorrectUsed = true
				}
			}
			if _, ok := allowedTools[callName]; !ok {
				blockedErr := blockedToolErrorForName(opts.BlockedTools, call.Name, callName)
				if !opts.AutoExpandOnce || autoExpanded {
					err := blockedErr
					if err.Tool == "" {
						err = tool.BlockedToolError{Tool: callNameOrOriginal(callName, call.Name), Rule: "tool_allow", Source: "request"}
					}
					l.emit(ctx, Event{
						Type:       EventLoopError,
						Iteration:  i + 1,
						ToolName:   call.Name,
						ToolCallID: call.ID,
						Err:        err,
					})
					return llm.ChatResponse{}, err
				}
				extra := l.registry.SchemasForNames([]string{call.Name, callName})
				if len(extra) == 0 {
					err := blockedErr
					if err.Tool == "" {
						err = tool.BlockedToolError{Tool: callNameOrOriginal(callName, call.Name), Rule: "tool_allow", Source: "request"}
					}
					l.emit(ctx, Event{
						Type:       EventLoopError,
						Iteration:  i + 1,
						ToolName:   call.Name,
						ToolCallID: call.ID,
						Err:        err,
					})
					return llm.ChatResponse{}, err
				}
				llmTools = appendToolSchemas(llmTools, extra...)
				allowedTools[callName] = struct{}{}
				autoExpanded = true
			}

			tl, ok := l.registry.Get(call.Name)
			if !ok {
				tl, ok = l.registry.Get(callName)
			}
			if !ok {
				err := fmt.Errorf("tool not found: %s", call.Name)
				l.emit(ctx, Event{
					Type:       EventLoopError,
					Iteration:  i + 1,
					ToolName:   call.Name,
					ToolCallID: call.ID,
					Err:        err,
				})
				return llm.ChatResponse{}, err
			}
			recoveryPolicy := tool.RecoveryPolicyForTool(tl)
			beforeToolEvent := Event{
				Type:                       EventBeforeTool,
				Iteration:                  i + 1,
				ToolName:                   call.Name,
				ToolCallID:                 call.ID,
				ToolArgs:                   effectiveArgs,
				ToolEffectClass:            string(recoveryPolicy.EffectClass),
				ToolIdempotencyKeyArgument: recoveryPolicy.IdempotencyKeyArgument,
			}

			params := json.RawMessage(effectiveArgs)
			if len(params) == 0 {
				params = json.RawMessage(`{}`)
			}
			var replay ToolReplayResult
			replayed := false
			if opts.ReplayToolResult != nil {
				replay, replayed = opts.ReplayToolResult(ctx, ToolReplayRequest{
					ToolName:               call.Name,
					ToolCallID:             call.ID,
					ToolArgs:               effectiveArgs,
					EffectClass:            string(recoveryPolicy.EffectClass),
					IdempotencyKeyArgument: recoveryPolicy.IdempotencyKeyArgument,
				})
			}
			beforeToolEvent.ToolReplayed = replayed
			beforeToolEvent.ToolReceiptID = strings.TrimSpace(replay.ReceiptID)
			denied := false
			var denial ToolDecision
			if !replayed && opts.ToolAuthorizer != nil {
				decision, gateErr := opts.ToolAuthorizer.Authorize(ctx, ToolCallRequest{
					ToolName:    call.Name,
					ToolCallID:  call.ID,
					ToolArgs:    effectiveArgs,
					EffectClass: string(recoveryPolicy.EffectClass),
					Iteration:   i + 1,
				})
				if gateErr != nil {
					l.emit(ctx, Event{Type: EventLoopError, Iteration: i + 1, ToolName: call.Name, ToolCallID: call.ID, Err: gateErr})
					return llm.ChatResponse{}, gateErr
				}
				denied, denial = !decision.Allow, decision
			}
			if !replayed && !denied && opts.BeforeTool != nil {
				if hookErr := opts.BeforeTool(ctx, beforeToolEvent); hookErr != nil {
					l.emit(ctx, Event{Type: EventLoopError, Iteration: i + 1, ToolName: call.Name, ToolCallID: call.ID, Err: hookErr})
					return llm.ChatResponse{}, hookErr
				}
			}
			l.emit(ctx, beforeToolEvent)

			var result tool.Result
			switch {
			case replayed:
				result = tool.Result{
					Content: []tool.ContentBlock{{Type: "text", Text: replay.Result}},
					IsError: replay.IsError,
				}
			case denied:
				result = tool.Result{
					Content: []tool.ContentBlock{{Type: "text", Text: toolDenialResult(denial)}},
					IsError: true,
				}
			default:
				callCtx := ctx
				if emitter := tool.LineEmitterFromContext(ctx); emitter != nil {
					if streamer := tool.BindLineEmitter(emitter, call.ID); streamer != nil {
						callCtx = tool.WithToolOutputStreamer(ctx, streamer)
					}
				}
				result, err = tl.Execute(callCtx, params)
				if err != nil {
					l.emit(ctx, Event{
						Type:       EventLoopError,
						Iteration:  i + 1,
						ToolName:   call.Name,
						ToolCallID: call.ID,
						Err:        err,
					})
					return llm.ChatResponse{}, err
				}
			}
			redactedResult := secrets.RedactText(result.Text())
			afterToolEvent := Event{
				Type:                       EventAfterTool,
				Iteration:                  i + 1,
				ToolName:                   call.Name,
				ToolCallID:                 call.ID,
				ToolArgs:                   effectiveArgs,
				ToolResult:                 redactedResult,
				ToolIsError:                result.IsError,
				ToolEffectClass:            string(recoveryPolicy.EffectClass),
				ToolIdempotencyKeyArgument: recoveryPolicy.IdempotencyKeyArgument,
				ToolReplayed:               replayed,
				ToolReceiptID:              strings.TrimSpace(replay.ReceiptID),
				ToolFileChanges:            result.FileChanges,
			}
			if opts.AfterTool != nil {
				if hookErr := opts.AfterTool(ctx, afterToolEvent); hookErr != nil {
					l.emit(ctx, Event{Type: EventLoopError, Iteration: i + 1, ToolName: call.Name, ToolCallID: call.ID, Err: hookErr})
					return llm.ChatResponse{}, hookErr
				}
			}
			l.emit(ctx, afterToolEvent)

			if isExecCall && isMissingCommandExecResult(effectiveArgs, redactedResult) {
				repeatedInvalidExecCount++
			} else {
				repeatedInvalidExecCount = 0
			}
			if repeatedInvalidExecCount >= 2 {
				err := fmt.Errorf(`agent loop blocked repeated invalid exec call: missing "command" argument`)
				l.emit(ctx, Event{
					Type:       EventLoopError,
					Iteration:  i + 1,
					ToolName:   call.Name,
					ToolCallID: call.ID,
					Err:        err,
				})
				return llm.ChatResponse{}, err
			}

			outcomeSig := callName + "\n" + effectiveArgs + "\n" + redactedResult
			if outcomeSig == lastToolOutcomeSig {
				repeatedToolOutcomeCount++
			} else {
				lastToolOutcomeSig = outcomeSig
				repeatedToolOutcomeCount = 1
			}
			if repeatedToolOutcomeCount >= repeatedToolCallLimit {
				err := fmt.Errorf("agent loop detected repeated tool call pattern: tool=%s args=%s", call.Name, effectiveArgs)
				l.emit(ctx, Event{
					Type:       EventLoopError,
					Iteration:  i + 1,
					ToolName:   call.Name,
					ToolCallID: call.ID,
					Err:        err,
				})
				return llm.ChatResponse{}, err
			}

			messages = append(messages, llm.ChatMessage{
				Role:       "tool",
				Content:    redactedResult,
				ToolCallID: call.ID,
			})
			if result.IsError {
				consecutiveToolErrors++
			} else {
				consecutiveToolErrors = 0
			}
		}
		// Checked once every call of this response has its result: a tool
		// call left unanswered would make the transcript invalid.
		if consecutiveToolErrors >= consecutiveToolErrorLimit {
			stopNotice = consecutiveErrorNotice(consecutiveToolErrors)
			break toolPhase
		}
	}

	// The final call below runs with tools suppressed. Say why, or the model
	// reports the missing tools as an outage instead of a limit it can
	// continue past. The notice goes to this call only, not the transcript.
	messages = append(messages, llm.ChatMessage{Role: "user", Content: stopNotice})

	finalIter := maxIters + 1
	l.emit(ctx, Event{Type: EventBeforeLLM, Iteration: finalIter, MessageCount: len(messages)})
	finalResp, finalErr := l.client.Chat(ctx, messages, llm.ChatOptions{
		OnDelta:          opts.OnDelta,
		OnReasoningDelta: opts.OnReasoningDelta,
		// Keep the tool list and suppress it with tool_choice=none rather than
		// dropping it. Providers render tools ahead of messages into one
		// prefix-matched cache key, so a tools-absent request lands in a
		// different cache lineage than the loop iterations it follows: it
		// cannot read the prefix they just wrote, and pays its own write
		// premium for an entry those iterations can never read back.
		//
		// This is also the first time ToolChoiceNone reaches the wire. Every
		// provider emits tool_choice only inside `if len(tools) > 0`, so with
		// Tools=nil the "none" was silently dropped and suppression relied
		// entirely on there being no tools to call.
		Tools:      llmTools,
		ToolChoice: llm.ToolChoiceNone(),
		CacheKey:   opts.CacheKey,
	})
	// Dropping the tools is what used to make a text answer structural rather
	// than a request the provider might ignore. Keep that guarantee as a
	// fallback: if the provider honored neither tool_choice=none nor the
	// implicit "answer now", retry the way this call used to be made. Costs an
	// extra round trip only when a provider misbehaves, and without it that
	// case degrades to the max-iterations error instead of an answer.
	if finalErr == nil && len(finalResp.Message.ToolCalls) > 0 && strings.TrimSpace(finalResp.Message.Content) == "" {
		l.emit(ctx, Event{Type: EventBeforeLLM, Iteration: finalIter, MessageCount: len(messages)})
		finalResp, finalErr = l.client.Chat(ctx, messages, llm.ChatOptions{
			OnDelta:          opts.OnDelta,
			OnReasoningDelta: opts.OnReasoningDelta,
			Tools:            nil,
			ToolChoice:       llm.ToolChoiceNone(),
			CacheKey:         opts.CacheKey,
		})
	}
	if finalErr == nil {
		afterLLMEvent := Event{Type: EventAfterLLM, Iteration: finalIter, MessageCount: len(messages), SessionID: strings.TrimSpace(finalResp.SessionID)}
		if opts.AfterLLM != nil {
			if hookErr := opts.AfterLLM(ctx, afterLLMEvent); hookErr != nil {
				l.emit(ctx, Event{Type: EventLoopError, Iteration: finalIter, Err: hookErr})
				return llm.ChatResponse{}, hookErr
			}
		}
		l.emit(ctx, afterLLMEvent)
		if strings.TrimSpace(finalResp.Message.Content) != "" || len(finalResp.Message.ToolCalls) == 0 {
			messages = append(messages, finalResp.Message)
			l.emit(ctx, Event{Type: EventLoopEnd, Iteration: finalIter, MessageCount: len(messages)})
			return finalResp, nil
		}
	}

	err := fmt.Errorf("agent loop exceeded max iterations: %d", maxIters)
	if finalErr != nil {
		err = fmt.Errorf("agent loop exceeded max iterations: %d (finalization failed: %v)", maxIters, finalErr)
	}
	l.emit(ctx, Event{Type: EventLoopError, Iteration: maxIters, Err: err})
	return llm.ChatResponse{}, err
}

func blockedToolErrorForName(blocked map[string]tool.BlockedToolError, rawName, canonical string) tool.BlockedToolError {
	if len(blocked) == 0 {
		return tool.BlockedToolError{}
	}
	if err, ok := blocked[canonical]; ok {
		return err
	}
	if err, ok := blocked[normalizeToolName(rawName)]; ok {
		return err
	}
	return tool.BlockedToolError{}
}

func callNameOrOriginal(canonical, raw string) string {
	if strings.TrimSpace(canonical) != "" {
		return strings.TrimSpace(canonical)
	}
	return strings.TrimSpace(raw)
}

func providerToolEvent(iteration int, call llm.ToolCall) Event {
	return Event{
		Type:            EventProviderTool,
		Iteration:       iteration,
		ToolName:        call.Name,
		ToolCallID:      call.ID,
		ToolArgs:        call.Arguments,
		ToolEffectClass: string(tool.RecoveryPolicyForTool(tool.Tool{Name: call.Name}).EffectClass),
	}
}

// providerToolRelay turns one LLM call's live provider tool reports into
// loop events as they arrive, and remembers which calls it surfaced so the
// after-the-call pass over ProviderExecutedTools does not repeat them.
type providerToolRelay struct {
	loop      *Loop
	ctx       context.Context
	iteration int

	mu   sync.Mutex
	seen map[string]struct{}
}

func (r *providerToolRelay) report(pte llm.ProviderToolEvent) {
	evt := providerToolEvent(r.iteration, pte.Call)
	if pte.Finished {
		evt.Type = EventProviderToolResult
		evt.ToolResult = pte.Result
		evt.ToolIsError = pte.IsError
	}
	if id := strings.TrimSpace(pte.Call.ID); id != "" {
		r.mu.Lock()
		if r.seen == nil {
			r.seen = map[string]struct{}{}
		}
		r.seen[id] = struct{}{}
		r.mu.Unlock()
	}
	r.loop.emit(r.ctx, evt)
}

func (r *providerToolRelay) reported(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.seen[strings.TrimSpace(id)]
	return ok
}

func (l *Loop) emit(ctx context.Context, evt Event) {
	for _, h := range l.hooks {
		h.OnEvent(ctx, evt)
	}
}

func allowedToolSetFromSchemas(schemas []llm.ToolSchema) map[string]struct{} {
	out := map[string]struct{}{}
	for _, schema := range schemas {
		name := normalizeToolName(schema.Function.Name)
		if name == "" {
			continue
		}
		out[name] = struct{}{}
	}
	return out
}

func normalizeToolName(name string) string {
	return tool.CanonicalToolName(name)
}

func appendToolSchemas(existing []llm.ToolSchema, extras ...llm.ToolSchema) []llm.ToolSchema {
	if len(extras) == 0 {
		return existing
	}
	seen := allowedToolSetFromSchemas(existing)
	for _, schema := range extras {
		name := normalizeToolName(schema.Function.Name)
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		existing = append(existing, schema)
	}
	return existing
}

func isMissingCommandExecResult(args string, resultText string) bool {
	if hasExecCommandArgument(args) {
		return false
	}
	return strings.Contains(strings.ToLower(strings.TrimSpace(resultText)), "command is required")
}

func autoCorrectExecArguments(rawArgs string, allow bool) (string, bool) {
	if !allow || hasExecCommandArgument(rawArgs) {
		return rawArgs, false
	}
	payload := map[string]any{}
	trimmed := strings.TrimSpace(rawArgs)
	if trimmed != "" && trimmed != "null" {
		var parsed map[string]any
		if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil && parsed != nil {
			payload = parsed
		}
	}
	payload["command"] = autoExecCommandFallback
	normalized, err := json.Marshal(payload)
	if err != nil {
		return rawArgs, false
	}
	return string(normalized), true
}

func hasExecCommandArgument(rawArgs string) bool {
	v := strings.TrimSpace(rawArgs)
	if v == "" || v == "{}" || v == "null" {
		return false
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal([]byte(v), &payload); err != nil {
		return false
	}
	for _, key := range []string{"command", "cmd"} {
		raw, ok := payload[key]
		if !ok {
			continue
		}
		var cmd string
		if err := json.Unmarshal(raw, &cmd); err != nil {
			continue
		}
		if strings.TrimSpace(cmd) != "" {
			return true
		}
	}
	return false
}

const stopNoticeTail = "Tools are off for the rest of this turn only; nothing is broken. Do not call tools. " +
	"Reply to the user now: what is done, what is left, and that they can reply to continue from here."

func iterationLimitNotice(maxIters int) string {
	return fmt.Sprintf("[system notice] This turn reached its limit of %d tool rounds. ", maxIters) + stopNoticeTail
}

func consecutiveErrorNotice(count int) string {
	return fmt.Sprintf("[system notice] The last %d tool calls in a row failed, so this turn stops here. ", count) +
		stopNoticeTail + " Say what kept failing and why, if you can tell."
}

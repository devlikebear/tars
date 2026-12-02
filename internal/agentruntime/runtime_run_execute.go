package agentruntime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/devlikebear/tars/internal/llm"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/devlikebear/tars/internal/session"
	"github.com/devlikebear/tars/internal/usage"
)

type blockedToolDiagnostic struct {
	Tool   string
	Rule   string
	Group  string
	Source string
}

func (r *Runtime) executeRun(ctx context.Context, runID string) {
	state, ok := r.getRunState(runID)
	if !ok {
		return
	}
	if err := r.acquireExecutionSlot(ctx); err != nil {
		r.mu.Lock()
		if state.run.Status != RunStatusCanceled {
			r.finalizeRunLocked(state, "", PromptExecutionMetadata{}, err, nil)
		}
		r.mu.Unlock()
		r.persistSnapshot()
		return
	}
	defer r.releaseExecutionSlot()

	// Again after the wait for a slot, before the prompt is saved.
	if err := r.checkSessions(state.req.WorkspaceID, state.sessions...); err != nil {
		r.mu.Lock()
		refused := state.run.Status != RunStatusCanceled
		if refused {
			r.finalizeRunLocked(state, "", PromptExecutionMetadata{}, err, nil)
		}
		r.mu.Unlock()
		if refused {
			r.persistSnapshot()
			return
		}
	}

	executor, runSnapshot, ok := r.startRunExecution(state)
	if !ok {
		return
	}

	executionRoot := r.executionRoot(runSnapshot)
	diffBefore, diffBeforeOK := captureGitDiffSnapshot(executionRoot)
	resp, metadata, err := r.executeRunPrompt(ctx, state, runSnapshot, executor)
	diffAfter, diffAfterOK := captureGitDiffSnapshot(executionRoot)

	r.mu.Lock()
	var diffEntry *DiffTimelineEntry
	if diffBeforeOK && diffAfterOK {
		diffEntry = buildDiffTimelineEntry(diffBefore, diffAfter, state.run)
	}
	if state.run.Status == RunStatusCanceled {
		r.appendDiffTimelineEntryLocked(state, diffEntry)
		r.closeRunDoneLocked(state)
		r.trimRunHistoryLocked()
		r.stateVersion++
		r.publishRunEvent(state.run.ID, RunEvent{Type: "run_finished", RunID: state.run.ID, Agent: state.run.Agent, Status: string(state.run.Status)})
		r.mu.Unlock()
		r.persistSnapshot()
		return
	}
	r.finalizeRunLocked(state, resp, metadata, err, diffEntry)
	r.mu.Unlock()
	r.persistSnapshot()
}

func (r *Runtime) startRunExecution(state *runState) (AgentExecutor, Run, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if state.run.Status == RunStatusCanceled {
		r.closeRunDoneLocked(state)
		return nil, Run{}, false
	}
	executor := state.executor
	now := r.nowFn().UTC().Format(time.RFC3339)
	state.run.Status = RunStatusRunning
	state.run.StartedAt = now
	state.run.UpdatedAt = now
	checkpoint := r.appendRunCheckpointLocked(state, "prompt", "Prompt dispatch", "", resolveRunAllowedTools(
		r.opts.WorkspaceDir,
		agentRuntimeAgentInfo(executor).ToolsAllow,
	))
	r.stateVersion++
	r.publishRunEvent(state.run.ID, RunEvent{Type: "run_started", RunID: state.run.ID, Timestamp: now, Agent: state.run.Agent, Status: string(state.run.Status), Tier: state.run.Tier})
	r.publishRunEvent(state.run.ID, RunEvent{Type: "run_checkpoint", RunID: state.run.ID, Timestamp: checkpoint.CreatedAt, Agent: state.run.Agent, Status: string(state.run.Status), CheckpointID: checkpoint.ID, CheckpointKind: checkpoint.Kind})
	return executor, state.run, true
}

func (r *Runtime) executeRunPrompt(ctx context.Context, state *runState, run Run, executor AgentExecutor) (string, PromptExecutionMetadata, error) {
	_ = r.appendSessionMessage(run.WorkspaceID, run.SessionID, "user", run.Prompt, r.nowFn().UTC())
	if strings.EqualFold(strings.TrimSpace(state.req.Mode), "consensus") || state.req.Consensus != nil {
		resp, err := r.runConsensus(ctx, state, executor)
		return resp, PromptExecutionMetadata{}, err
	}
	if err := r.subagentPool.Acquire(ctx); err != nil {
		return "", PromptExecutionMetadata{}, err
	}
	defer r.subagentPool.Release()
	if executor == nil {
		return "", PromptExecutionMetadata{}, fmt.Errorf("agent executor is not configured")
	}

	allowedTools := resolveRunAllowedTools(
		r.opts.WorkspaceDir,
		agentRuntimeAgentInfo(executor).ToolsAllow,
	)
	execCtx := serverauth.WithWorkspaceID(ctx, run.WorkspaceID)
	execCtx = WithExecutionRoot(execCtx, r.executionRoot(run))
	execCtx = WithParentSession(execCtx, run.ParentSessionID)
	execCtx = usage.WithCallMeta(execCtx, usage.CallMeta{
		Source:    "agent_run",
		SessionID: run.SessionID,
		RunID:     run.ID,
	})
	execCtx = llm.WithSelectionMetadata(execCtx, llm.SelectionMetadata{
		SessionID: run.SessionID,
		RunID:     run.ID,
		AgentName: run.Agent,
		FlowID:    run.FlowID,
		StepID:    run.StepID,
	})
	execCtx = WithRuntimeToolCallRecorder(execCtx, func(call RuntimeToolCall) {
		_ = r.recordRuntimeToolCall(run.ID, call)
	})
	execCtx = WithRuntimeExecutionRecorder(execCtx, func(call RuntimeToolCall) error {
		return r.recordRuntimeToolCall(run.ID, call)
	})
	metadata := PromptExecutionMetadata{}
	resp, err := executor.Execute(execCtx, ExecuteRequest{
		RunID:              run.ID,
		WorkspaceID:        run.WorkspaceID,
		SessionID:          run.SessionID,
		ExecutionRoot:      r.executionRoot(run),
		Prompt:             run.Prompt,
		SystemPromptAppend: state.req.SystemPromptAppend,
		AllowedTools:       allowedTools,
		Tier:               run.Tier,
		ProviderOverride:   CloneProviderOverride(run.ProviderOverride),
		Metadata:           &metadata,
		RecoveryPlan:       cloneRecoveryExecutionPlan(state.req.RecoveryPlan),
	})
	if err == nil && ctx.Err() == nil {
		assistant := strings.TrimSpace(resp)
		if assistant != "" {
			_ = r.appendSessionMessage(run.WorkspaceID, run.SessionID, "assistant", assistant, r.nowFn().UTC())
		}
	}
	return resp, metadata, err
}

func (r *Runtime) executionRoot(run Run) string {
	if root := strings.TrimSpace(run.ExecutionRoot); root != "" {
		return root
	}
	return strings.TrimSpace(r.opts.WorkspaceDir)
}

// finalizeRunLocked is the single termination path for a agent runtime run.
// It writes resolved provider metadata, dispatches to the failure or
// success branch to populate state.run, and then commits the result via
// commitRunFinalization (history trim + state version bump + run summary
// append + single publish).
//
// The caller must already hold the runtime mutex. The two branch helpers
// only mutate state.run; they don't touch runtime-wide state.
func (r *Runtime) finalizeRunLocked(state *runState, resp string, metadata PromptExecutionMetadata, err error, diffEntry *DiffTimelineEntry) {
	finishedAt := r.nowFn().UTC().Format(time.RFC3339)
	state.run.CompletedAt = finishedAt
	state.run.UpdatedAt = finishedAt
	state.run.ResolvedAlias = strings.TrimSpace(metadata.ResolvedAlias)
	state.run.ResolvedKind = strings.TrimSpace(metadata.ResolvedKind)
	state.run.ResolvedModel = strings.TrimSpace(metadata.ResolvedModel)
	state.run.OverrideSource = strings.TrimSpace(metadata.OverrideSource)
	r.appendDiffTimelineEntryLocked(state, diffEntry)

	if err != nil {
		event := r.applyFailedFinalState(state, err, finishedAt)
		r.commitRunFinalization(state, "", event)
		return
	}
	event := r.applyCompletedFinalState(state, resp, finishedAt)
	r.commitRunFinalization(state, state.run.Response, event)
}

// applyFailedFinalState mutates state.run with failure status, error
// classification, and (if applicable) policy-blocked tool diagnostics.
// Returns the run_failed RunEvent the caller will publish.
func (r *Runtime) applyFailedFinalState(state *runState, err error, finishedAt string) RunEvent {
	state.run.Status = RunStatusFailed
	state.run.Error = strings.TrimSpace(err.Error())
	checkpoint := r.appendRunCheckpointLocked(state, "failure", "Failure snapshot", state.run.Error, resolveRunAllowedTools(
		r.opts.WorkspaceDir,
		agentRuntimeAgentInfo(state.executor).ToolsAllow,
	))
	state.run.DiagnosticCode, state.run.DiagnosticReason = classifyRunDiagnostic(err)
	if state.run.DiagnosticCode == "policy_tool_blocked" {
		info := agentRuntimeAgentInfo(state.executor)
		state.run.PolicyBlockedTool = blockedToolNameFromReason(state.run.DiagnosticReason)
		if blocked, ok := blockedToolErrorFromReason(state.run.DiagnosticReason); ok {
			state.run.PolicyBlockedTool = blocked.Tool
			state.run.PolicyBlockedRule = blocked.Rule
			state.run.PolicyBlockedGroup = blocked.Group
			state.run.PolicyBlockedSource = blocked.Source
		}
		if len(info.ToolsAllow) > 0 {
			state.run.PolicyAllowedTools = append([]string(nil), info.ToolsAllow...)
		}
		if len(info.ToolsDeny) > 0 {
			state.run.PolicyDeniedTools = append([]string(nil), info.ToolsDeny...)
		}
		if strings.TrimSpace(info.ToolsRiskMax) != "" {
			state.run.PolicyRiskMax = strings.TrimSpace(info.ToolsRiskMax)
		}
	}
	return RunEvent{
		Type:           "run_failed",
		RunID:          state.run.ID,
		Timestamp:      finishedAt,
		Agent:          state.run.Agent,
		Status:         string(state.run.Status),
		ResolvedAlias:  state.run.ResolvedAlias,
		ResolvedKind:   state.run.ResolvedKind,
		ResolvedModel:  state.run.ResolvedModel,
		Error:          state.run.Error,
		CheckpointID:   checkpoint.ID,
		CheckpointKind: checkpoint.Kind,
	}
}

// applyCompletedFinalState mutates state.run with success status and
// the trimmed response. Returns the run_finished RunEvent the caller
// will publish.
func (r *Runtime) applyCompletedFinalState(state *runState, resp string, finishedAt string) RunEvent {
	state.run.Status = RunStatusCompleted
	state.run.Response = strings.TrimSpace(resp)
	return RunEvent{
		Type:          "run_finished",
		RunID:         state.run.ID,
		Timestamp:     finishedAt,
		Agent:         state.run.Agent,
		Status:        string(state.run.Status),
		ResolvedAlias: state.run.ResolvedAlias,
		ResolvedKind:  state.run.ResolvedKind,
		ResolvedModel: state.run.ResolvedModel,
		Response:      state.run.Response,
		Message:       trimAgentRuntimeSummary(state.run.Response, 220),
	}
}

// commitRunFinalization is the shared tail of failed and completed
// runs: drop the running entry, trim run history, bump state version,
// append a run summary line to the main session transcript, and emit
// exactly one terminal event. Both branches of finalizeRunLocked go
// through this so any future concurrency invariant change happens in
// one place.
func (r *Runtime) commitRunFinalization(state *runState, summaryBody string, event RunEvent) {
	awaited := state.waiters > 0
	r.closeRunDoneLocked(state)
	r.trimRunHistoryLocked()
	r.stateVersion++
	r.appendRunSummaryToMain(state.run, summaryBody, awaited)
	r.publishRunEvent(state.run.ID, event)
}

func (r *Runtime) appendDiffTimelineEntryLocked(state *runState, diffEntry *DiffTimelineEntry) {
	if state == nil || diffEntry == nil || len(diffEntry.Files) == 0 {
		return
	}
	if strings.TrimSpace(diffEntry.StartedAt) == "" {
		diffEntry.StartedAt = state.run.StartedAt
	}
	if strings.TrimSpace(diffEntry.CompletedAt) == "" {
		diffEntry.CompletedAt = state.run.CompletedAt
	}
	state.run.DiffTimeline = append(state.run.DiffTimeline, *diffEntry)
}

func blockedToolNameFromReason(reason string) string {
	if blocked, ok := blockedToolErrorFromReason(reason); ok {
		return strings.TrimSpace(blocked.Tool)
	}
	trimmed := strings.TrimSpace(reason)
	if trimmed == "" {
		return ""
	}
	const prefix = "tool not injected for this request:"
	lower := strings.ToLower(trimmed)
	idx := strings.Index(lower, prefix)
	if idx == -1 {
		return ""
	}
	toolName := strings.TrimSpace(trimmed[idx+len(prefix):])
	if toolName == "" {
		return ""
	}
	return toolName
}

func blockedToolErrorFromReason(reason string) (blockedToolDiagnostic, bool) {
	trimmed := strings.TrimSpace(reason)
	if trimmed == "" {
		return blockedToolDiagnostic{}, false
	}
	const prefix = "tool not injected for this request:"
	if !strings.Contains(strings.ToLower(trimmed), prefix) {
		return blockedToolDiagnostic{}, false
	}
	toolName := blockedToolNameFromReasonFallback(trimmed)
	if toolName == "" {
		return blockedToolDiagnostic{}, false
	}
	blocked := blockedToolDiagnostic{Tool: toolName}
	if idx := strings.Index(trimmed, "["); idx >= 0 && strings.HasSuffix(trimmed, "]") {
		meta := strings.TrimSpace(strings.TrimSuffix(trimmed[idx+1:], "]"))
		for _, part := range strings.Fields(meta) {
			key, value, ok := strings.Cut(part, "=")
			if !ok {
				continue
			}
			switch strings.TrimSpace(key) {
			case "rule":
				blocked.Rule = strings.TrimSpace(value)
			case "group":
				blocked.Group = strings.TrimSpace(value)
			case "source":
				blocked.Source = strings.TrimSpace(value)
			}
		}
	}
	return blocked, true
}

func blockedToolNameFromReasonFallback(reason string) string {
	trimmed := strings.TrimSpace(reason)
	if trimmed == "" {
		return ""
	}
	const prefix = "tool not injected for this request:"
	lower := strings.ToLower(trimmed)
	idx := strings.Index(lower, prefix)
	if idx == -1 {
		return ""
	}
	toolName := strings.TrimSpace(trimmed[idx+len(prefix):])
	if marker := strings.Index(toolName, "["); marker >= 0 {
		toolName = strings.TrimSpace(toolName[:marker])
	}
	return toolName
}

func (r *Runtime) acquireExecutionSlot(ctx context.Context) error {
	if r == nil || r.executionSem == nil {
		return nil
	}
	return r.executionSem.Acquire(ctx)
}

func (r *Runtime) releaseExecutionSlot() {
	if r == nil || r.executionSem == nil {
		return
	}
	r.executionSem.Release()
}

func resolveRunAllowedTools(_ string, executorAllowed []string) []string {
	return sanitizeStringList(executorAllowed)
}

func (r *Runtime) appendSessionMessage(workspaceID, sessionID, role, content string, ts time.Time) error {
	sessionStore := r.sessionStoreForWorkspace(workspaceID)
	if r == nil || sessionStore == nil {
		return nil
	}
	if strings.TrimSpace(sessionID) == "" || strings.TrimSpace(content) == "" {
		return nil
	}
	path := sessionStore.TranscriptPath(sessionID)
	msg := session.Message{Role: role, Content: content, Timestamp: ts.UTC()}
	if role == "user" {
		// Origin "agent_run" (tars#1249): this is the run's own prompt, not
		// something a person typed. Most runs land in a hidden/worker
		// session the initiative observer never scans (spawned by the
		// local_agent/local_workflow chat tools, always SessionHidden:
		// true) — but a "fixed" session-routing agent, or a caller that
		// passes an existing session id with no hidden flag (embodiment's
		// Cognition.Trigger defaults to the main session,
		// internal/embodiment/cognition.go), writes this straight into a
		// visible session, where it would otherwise look like the user
		// typing.
		msg.Origin = "agent_run"
	}
	if role == "user" || role == "assistant" {
		// The run works outside the session's upstream session, so a chat
		// turn that resumed it would not know about this one. A session
		// missing from the index has no upstream session to leave.
		if err := sessionStore.SetUpstreamSession(sessionID, "", "", nil); err != nil && !errors.Is(err, session.ErrSessionNotFound) {
			return err
		}
	}
	if err := session.AppendMessage(path, msg); err != nil {
		return err
	}
	return sessionStore.Touch(sessionID, ts.UTC())
}

func (r *Runtime) appendRunSummaryToMain(run Run, response string, awaited bool) {
	if r == nil {
		return
	}
	sessionStore := r.sessionStoreForWorkspace(run.WorkspaceID)
	if sessionStore == nil || strings.TrimSpace(run.SessionID) == "" {
		return
	}
	targetSessionID := runSummaryTarget(sessionStore, run)
	summary := buildRunSummaryMessage(run, response)
	if r.resultRouter != nil {
		note := ""
		if targetSessionID != "" && !run.SessionRefused() {
			note = summary
		}
		if r.resultRouter(FinishedRun{Run: run, Awaited: awaited, NoteSessionID: targetSessionID, Note: note}) {
			return
		}
	}
	if targetSessionID == "" {
		return
	}
	// A refused run leaves nothing in a session: it may be that one. The
	// run's own record and event say why.
	if run.SessionRefused() {
		return
	}
	_ = r.appendSessionMessage(run.WorkspaceID, targetSessionID, "system", summary, r.nowFn().UTC())
}

// runSummaryTarget is the session a finished run's [RUN SUMMARY] note goes
// to: the parent session, or the main session for a hidden worker run with
// no parent. Empty when the run writes no note (its own session already
// holds the answer).
func runSummaryTarget(sessionStore *session.Store, run Run) string {
	targetSessionID := strings.TrimSpace(run.ParentSessionID)
	if targetSessionID == "" {
		targetSession, err := sessionStore.Get(run.SessionID)
		if err != nil || !targetSession.Hidden || !strings.EqualFold(strings.TrimSpace(targetSession.Kind), "worker") {
			return ""
		}
		mainSession, err := sessionStore.EnsureMain()
		if err != nil || strings.TrimSpace(mainSession.ID) == "" || strings.TrimSpace(mainSession.ID) == strings.TrimSpace(run.SessionID) {
			return ""
		}
		targetSessionID = mainSession.ID
	}
	if targetSessionID == strings.TrimSpace(run.SessionID) {
		return ""
	}
	return targetSessionID
}

func buildRunSummaryMessage(run Run, response string) string {
	detail := trimAgentRuntimeSummary(response, 220)
	if strings.TrimSpace(detail) == "" {
		detail = trimAgentRuntimeSummary(run.Error, 220)
	}
	return fmt.Sprintf(
		"[RUN SUMMARY]\nagent: %s\nstatus: %s\nresult: %s",
		strings.TrimSpace(run.Agent),
		strings.TrimSpace(string(run.Status)),
		detail,
	)
}

func trimAgentRuntimeSummary(text string, max int) string {
	value := strings.TrimSpace(text)
	if max <= 0 || len(value) <= max {
		return value
	}
	if max <= 3 {
		return value[:max]
	}
	return value[:max-3] + "..."
}

package agentruntime

import (
	"context"
	"errors"
	"strings"

	"github.com/devlikebear/tars/internal/usage"
)

// ErrSessionRefused marks a run that did not start because a session it would
// use, or works for, may not run one. Trying again by itself does not help.
var ErrSessionRefused = errors.New("the session may not run an agent")

// sessionRefusedCode is the DiagnosticCode of a run refused after it waited.
const sessionRefusedCode = "session_refused"

type sessionRefusedError struct{ cause error }

func (e *sessionRefusedError) Error() string   { return e.cause.Error() }
func (e *sessionRefusedError) Unwrap() []error { return []error{ErrSessionRefused, e.cause} }

// CheckSpawn reports whether Spawn would refuse req for its sessions. It
// changes nothing, so a caller can ask before its own changes.
func (r *Runtime) CheckSpawn(ctx context.Context, req SpawnRequest) error {
	selectedAgent, executor, err := r.resolveExecutor(req.Agent)
	if err != nil {
		return err
	}
	routedID, err := routedSessionID(req, agentRuntimeAgentInfo(executor), selectedAgent)
	if err != nil {
		return err
	}
	return r.checkSessions(req.WorkspaceID, r.spawnSessions(ctx, req, routedID)...)
}

// spawnSessions lists the sessions a run uses or works for: the one it runs
// in, its parent's, its caller's, and those of every run that led to it. A
// run's tools know only their run, so a session is often found only that way.
func (r *Runtime) spawnSessions(ctx context.Context, req SpawnRequest, routedID string) []string {
	caller := usage.CallMetaFromContext(ctx)
	ids := []string{routedID, req.ParentSessionID, caller.SessionID}
	workspaceID := normalizeWorkspaceID(req.WorkspaceID)
	seen := map[string]bool{}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, runID := range []string{req.ParentRunID, caller.RunID} {
		for runID = strings.TrimSpace(runID); runID != "" && !seen[runID]; {
			seen[runID] = true
			state := r.runs[runID]
			if state == nil || normalizeWorkspaceID(state.run.WorkspaceID) != workspaceID {
				break
			}
			ids = append(ids, state.run.SessionID, state.run.ParentSessionID)
			ids = append(ids, state.sessions...)
			runID = strings.TrimSpace(state.run.ParentRunID)
		}
	}
	return ids
}

// checkSessions reports why no run may use the sessions, nil when one may.
// Empty ids are left out. With no check configured every run is refused, as
// a runtime that forgot it would run in sessions it must not.
func (r *Runtime) checkSessions(workspaceID string, sessionIDs ...string) error {
	if r == nil || r.opts.CheckSession == nil {
		return &sessionRefusedError{errors.New("agent runs are unavailable: the session check is not set up")}
	}
	store := r.sessionStoreForWorkspace(workspaceID)
	seen := map[string]bool{"": true}
	for _, id := range sessionIDs {
		if id = strings.TrimSpace(id); seen[id] {
			continue
		}
		seen[id] = true
		if err := r.opts.CheckSession(store, id); err != nil {
			return &sessionRefusedError{err}
		}
	}
	return nil
}

// SessionRefused reports a run that was accepted and then refused for a
// session, before it called a model.
func (r Run) SessionRefused() bool { return r.DiagnosticCode == sessionRefusedCode }

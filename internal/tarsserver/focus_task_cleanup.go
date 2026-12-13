package tarsserver

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/devlikebear/tars/internal/focuschat"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/focusprobe"
	"github.com/devlikebear/tars/internal/ops"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/devlikebear/tars/internal/sessionworktree"
	"github.com/devlikebear/tars/pkg/session"
	"github.com/rs/zerolog"
)

// Archiving and deleting a focus task, with what it left behind
// (focuspipeline/cleanup.go decides, this file acts):
//
//	GET  /v1/focus/pipelines/{id}/cleanup-plan?action=archive|delete → {plan}
//	POST /v1/focus/pipelines/{id}/archive   {token, force?, leave_out?} → {pipeline, results}
//	POST /v1/focus/pipelines/{id}/unarchive                            → {pipeline}
//	POST /v1/focus/pipelines/{id}/delete    {token, force?, leave_out?} → {deleted, results}
//
// The plan lists the worktree, the task's local branches, its PR's remote
// branch, its temporary folders and its artifacts, with warnings (still
// working, uncommitted changes, unpushed commits, open PR). Acting needs
// the plan's token — a plan that changed since it was shown is refused with
// the new one (409 plan_changed) — and force when the task still works,
// which stops it first. Every item is the server's own path or name, read
// again when acting; a request names only items to leave out. Admin only,
// never in focusEndpointRules (a phone neither archives nor deletes). The
// focus_tasks chat tool (apptool) goes through the same functions.

// focusCleanupActRequest is the archive and delete body.
type focusCleanupActRequest struct {
	Token    string   `json:"token"`
	Force    bool     `json:"force,omitempty"`
	LeaveOut []string `json:"leave_out,omitempty"`
}

// focusCleanupResult is what happened to one item.
type focusCleanupResult struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Target string `json:"target"`
	Status string `json:"status"` // done, failed
	Error  string `json:"error,omitempty"`
}

// focusCleanupOutcome is what archiving or deleting did.
type focusCleanupOutcome struct {
	Pipeline *focuspipeline.Pipeline `json:"pipeline,omitempty"`
	Deleted  bool                    `json:"deleted,omitempty"`
	Results  []focusCleanupResult    `json:"results"`
}

var (
	errCleanupNotFound    = errors.New("focus task not found")
	errCleanupPlanChanged = errors.New("the cleanup plan changed since it was shown; review the new plan")
	errCleanupNeedsForce  = errors.New("the task is still working; confirm with force to stop it first")
	errCleanupBadAction   = errors.New(`action must be "archive" or "delete"`)
	errCleanupTurnRunning = errors.New("the running turn did not end in time; nothing was changed, try again")
	errCleanupArchived    = errors.New("the task is already archived")
	errCleanupNotArchived = errors.New("the task is not archived")
)

// focusCleanupPlanError carries the current plan with a refusal.
type focusCleanupPlanError struct {
	err  error
	plan focuspipeline.CleanupPlan
}

func (e *focusCleanupPlanError) Error() string { return e.err.Error() }
func (e *focusCleanupPlanError) Unwrap() error { return e.err }

func requireFocusCleanupAdmin(w http.ResponseWriter, r *http.Request) bool {
	if serverauth.RoleFromRequest(r) != serverauth.RoleAdmin {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "archiving or deleting a focus task needs the admin token"})
		return false
	}
	return true
}

func (a *focusAPI) cleanupPlanRoute(w http.ResponseWriter, r *http.Request) {
	if !requireFocusCleanupAdmin(w, r) {
		return
	}
	plan, _, err := a.taskCleanupPlan(r.Context(), r.PathValue("id"), r.URL.Query().Get("action"))
	if err != nil {
		writeFocusCleanupError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"plan": plan})
}

func (a *focusAPI) archiveRoute(w http.ResponseWriter, r *http.Request) {
	a.cleanupActRoute(w, r, focuspipeline.CleanupArchive)
}

func (a *focusAPI) deleteRoute(w http.ResponseWriter, r *http.Request) {
	a.cleanupActRoute(w, r, focuspipeline.CleanupDelete)
}

func (a *focusAPI) cleanupActRoute(w http.ResponseWriter, r *http.Request, action string) {
	if !requireFocusCleanupAdmin(w, r) {
		return
	}
	var req focusCleanupActRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	out, err := a.taskCleanup(context.WithoutCancel(r.Context()), r.PathValue("id"), action, req, "console")
	if err != nil {
		writeFocusCleanupError(w, err)
		return
	}
	resp := map[string]any{"results": out.Results, "deleted": out.Deleted}
	if out.Pipeline != nil {
		resp["pipeline"] = focusView(*out.Pipeline)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (a *focusAPI) unarchiveRoute(w http.ResponseWriter, r *http.Request) {
	if !requireFocusCleanupAdmin(w, r) {
		return
	}
	p, err := a.taskUnarchive(r.PathValue("id"), "console")
	if err != nil {
		writeFocusCleanupError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pipeline": focusView(p)})
}

func writeFocusCleanupError(w http.ResponseWriter, err error) {
	var planErr *focusCleanupPlanError
	switch {
	case errors.Is(err, errCleanupNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
	case errors.Is(err, errCleanupBadAction):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	case errors.As(err, &planErr):
		code := "plan_changed"
		if errors.Is(err, errCleanupNeedsForce) {
			code = "needs_force"
		}
		writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "code": code, "plan": planErr.plan})
	case errors.Is(err, errCleanupTurnRunning):
		writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "code": "turn_still_running"})
	case errors.Is(err, errCleanupArchived), errors.Is(err, errCleanupNotArchived):
		writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error()})
	default:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
}

// taskCleanupPlan reads the facts and makes the plan.
func (a *focusAPI) taskCleanupPlan(ctx context.Context, id, action string) (focuspipeline.CleanupPlan, focuspipeline.CleanupFacts, error) {
	none := focuspipeline.CleanupFacts{}
	if action != focuspipeline.CleanupArchive && action != focuspipeline.CleanupDelete {
		return focuspipeline.CleanupPlan{}, none, errCleanupBadAction
	}
	p, sess, err := a.cleanupLoad(id)
	if err != nil {
		return focuspipeline.CleanupPlan{}, none, err
	}
	if action == focuspipeline.CleanupArchive && p.Archived() {
		return focuspipeline.CleanupPlan{}, none, errCleanupArchived
	}
	facts := a.cleanupFacts(ctx, p, sess, action)
	return focuspipeline.PlanCleanup(facts), facts, nil
}

func (a *focusAPI) cleanupLoad(id string) (focuspipeline.Pipeline, session.Session, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return focuspipeline.Pipeline{}, session.Session{}, errCleanupNotFound
	}
	sess, err := a.sessions.Get(id)
	if err != nil {
		return focuspipeline.Pipeline{}, session.Session{}, errCleanupNotFound
	}
	p, ok, err := a.store().Get(id)
	if err != nil {
		return focuspipeline.Pipeline{}, session.Session{}, err
	}
	if !ok {
		return focuspipeline.Pipeline{}, session.Session{}, errCleanupNotFound
	}
	return p, sess, nil
}

// cleanupFacts reads what the task left: git, folders, other tasks.
func (a *focusAPI) cleanupFacts(ctx context.Context, p focuspipeline.Pipeline, sess session.Session, action string) focuspipeline.CleanupFacts {
	f := focuspipeline.CleanupFacts{
		Action:      action,
		Phase:       focusListPhase(p),
		TurnRunning: a.driver.turnRunning(p.SessionID),
		GoalMode:    p.GoalActive(),
	}
	if p.Archived() && f.Phase != "finished" {
		f.Phase = "stopped" // nothing runs for an archived task
	}
	if p.PR != nil {
		f.PRNumber, f.PRState = p.PR.Number, p.PR.State
	}
	ownWorktree := ""
	if wt := sess.Worktree; wt != nil {
		f.Repo = wt.RepoRoot
		f.WorktreeBranch = wt.Branch
		if _, err := os.Stat(wt.Path); err == nil {
			ownWorktree = wt.Path
			f.Worktree = &focuspipeline.CleanupDirFact{Kind: focuspipeline.CleanupWorktree, Path: wt.Path}
			f.Dirty = max(focusprobe.DirtyFiles(ctx, wt.Path), 0)
		}
	}
	if f.Repo == "" {
		for _, dir := range append([]string{sess.CurrentDir}, sess.WorkDirs...) {
			if strings.TrimSpace(dir) == "" {
				continue
			}
			if repo := focusprobe.MainCheckout(ctx, dir); repo != "" {
				f.Repo = repo
				break
			}
		}
	}
	if f.Repo != "" {
		f.DefaultBranch = focusprobe.DefaultBranch(ctx, f.Repo)
		names := []string{sessionworktree.BranchPrefix + p.SessionID}
		if f.WorktreeBranch != "" {
			names = append(names, f.WorktreeBranch)
		}
		if p.PR != nil && strings.TrimSpace(p.PR.HeadRef) != "" {
			names = append(names, strings.TrimSpace(p.PR.HeadRef))
		}
		for _, name := range names {
			if !focusprobe.IsBranchName(name) {
				continue
			}
			fact := focuspipeline.CleanupBranchFact{Name: name, Exists: focusprobe.BranchExists(ctx, f.Repo, name)}
			if fact.Exists {
				// The worktree's own checkout goes with the worktree.
				fact.CheckedOut = focusprobe.BranchCheckedOutElsewhere(ctx, f.Repo, name, ownWorktree)
				fact.Unpushed = max(focusprobe.UnpushedCommits(ctx, f.Repo, name), 0)
			}
			f.Branches = append(f.Branches, fact)
		}
		if p.PR != nil && focusprobe.IsBranchName(strings.TrimSpace(p.PR.HeadRef)) {
			name := strings.TrimSpace(p.PR.HeadRef)
			exists, known := focusprobe.RemoteBranchExists(ctx, f.Repo, "origin", name)
			f.Remote = &focuspipeline.CleanupRemoteFact{Remote: "origin", Name: name, Known: known, Exists: exists}
		}
		f.SharedBranches = a.branchesOfOtherTasks(p.SessionID)
	}
	for _, dir := range a.taskTempDirs(p.SessionID) {
		if dir == "" {
			continue
		}
		if files, bytes, ok := focusprobe.DirUsage(dir); ok {
			f.Dirs = append(f.Dirs, focuspipeline.CleanupDirFact{Kind: focuspipeline.CleanupTempDir, Path: dir, Files: files, Bytes: bytes})
		}
	}
	if art := a.artifactsDir(p.SessionID); art != "" {
		if files, bytes, ok := focusprobe.DirUsage(art); ok {
			f.Dirs = append(f.Dirs, focuspipeline.CleanupDirFact{Kind: focuspipeline.CleanupArtifacts, Path: art, Files: files, Bytes: bytes})
		}
	}
	return f
}

// taskTempDirs are the session's TARS hook scripts and push marks
// (focus_irreversible.go).
func (a *focusAPI) taskTempDirs(sessionID string) []string {
	if a.driver == nil || a.driver.sessions == nil {
		return nil
	}
	return []string{a.driver.sessionHooksDir(sessionID), a.driver.pushMarksDir(sessionID)}
}

// artifactsDir is the session's artifacts folder, only for an id that is a
// plain path element.
func (a *focusAPI) artifactsDir(sessionID string) string {
	if a.sessions == nil || sessionID == "" || sessionID != filepath.Base(sessionID) || strings.HasPrefix(sessionID, ".") {
		return ""
	}
	return filepath.Join(a.sessions.WorkspaceDir(), "artifacts", sessionID)
}

// branchesOfOtherTasks are the branch names a live (not archived) task
// other than self owns: its session branch and its PR head.
func (a *focusAPI) branchesOfOtherTasks(self string) []string {
	list, err := a.store().List()
	if err != nil {
		return nil
	}
	var out []string
	for _, other := range list {
		if other.SessionID == self || other.Archived() {
			continue
		}
		out = append(out, sessionworktree.BranchPrefix+other.SessionID)
		if other.PR != nil && strings.TrimSpace(other.PR.HeadRef) != "" {
			out = append(out, strings.TrimSpace(other.PR.HeadRef))
		}
	}
	return out
}

// taskCleanup archives or deletes the task after checking the token, and
// removes what the plan lists (minus leave_out).
func (a *focusAPI) taskCleanup(ctx context.Context, id, action string, req focusCleanupActRequest, actor string) (focusCleanupOutcome, error) {
	plan, facts, err := a.taskCleanupPlan(ctx, id, action)
	if err != nil {
		return focusCleanupOutcome{}, err
	}
	if strings.TrimSpace(req.Token) != plan.Token {
		return focusCleanupOutcome{}, &focusCleanupPlanError{err: errCleanupPlanChanged, plan: plan}
	}
	if plan.NeedsForce && !req.Force {
		return focusCleanupOutcome{}, &focusCleanupPlanError{err: errCleanupNeedsForce, plan: plan}
	}
	if err := a.stopForCleanup(id); err != nil {
		return focusCleanupOutcome{}, err
	}
	out := focusCleanupOutcome{Results: []focusCleanupResult{}}
	repo := facts.Repo
	for _, item := range focuspipeline.CleanupSelected(plan, req.LeaveOut) {
		out.Results = append(out.Results, a.removeCleanupItem(ctx, id, repo, item))
	}

	switch action {
	case focuspipeline.CleanupArchive:
		p, _, err := a.store().Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
			return focuspipeline.Archive(p, a.now()), nil
		})
		if err != nil {
			return out, err
		}
		if _, err := a.sessions.SetArchived(id, true); err != nil {
			a.logger.Warn().Err(err).Str("session_id", id).Msg("focus: archive the task's session failed")
		}
		out.Pipeline = &p
	case focuspipeline.CleanupDelete:
		latest, _ := a.sessions.Get(id)
		p, _, _ := a.cleanupLoad(id)
		if err := a.sessions.Delete(id); err != nil && !isSessionNotFound(err) {
			return out, err
		}
		// The session delete hook removes the pipeline and the sessions it
		// owns where the server wires it; make sure of the pipeline here.
		if _, ok, _ := a.store().Get(id); ok {
			if err := a.store().Delete(id); err != nil {
				a.logger.Warn().Err(err).Str("session_id", id).Msg("focus: delete the task's pipeline failed")
			}
			deleteFocusOwnedSessions(a.sessions, id, focusHiddenSessions(p), a.logger)
		}
		// A worktree the request left out is kept on its branch, as any
		// deleted session's is.
		if latest.Worktree != nil {
			a.worktrees.retire(ctx, latest)
		}
		out.Deleted = true
	}
	a.auditCleanup(id, action, actor, plan, out.Results)
	return out, nil
}

// stopForCleanup ends the driver's run and any turn, then stops the
// pipeline if it is still active or waits at a gate.
func (a *focusAPI) stopForCleanup(id string) error {
	a.driver.cancel(id)
	if a.driver.turnRunning(id) && !a.driver.endTurn(id) {
		return errCleanupTurnRunning
	}
	_, _, err := a.store().Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		next, _, err := focuspipeline.Apply(p, focuspipeline.Event{Kind: focuspipeline.EventStop}, a.now())
		if errors.Is(err, focuspipeline.ErrNotActive) {
			return p, nil
		}
		return next, err
	})
	return err
}

// removeCleanupItem removes one item of the plan. Every target is the
// server's own: a path it computed or a branch name it checked.
func (a *focusAPI) removeCleanupItem(ctx context.Context, id, repo string, item focuspipeline.CleanupItem) focusCleanupResult {
	res := focusCleanupResult{ID: item.ID, Kind: item.Kind, Target: item.Target, Status: "done"}
	fail := func(err error) focusCleanupResult {
		res.Status, res.Error = "failed", err.Error()
		return res
	}
	switch item.Kind {
	case focuspipeline.CleanupWorktree:
		if a.worktrees == nil {
			return fail(errors.New("session worktrees are unavailable"))
		}
		if _, err := a.worktrees.finish(ctx, id, worktreeEndDiscard); err != nil && !errors.Is(err, errWorktreeMissing) {
			return fail(err)
		}
	case focuspipeline.CleanupLocalBranch:
		if repo == "" {
			return fail(errors.New("repository unknown"))
		}
		// Discarding the worktree may have deleted it already.
		if focusprobe.BranchExists(ctx, repo, item.Target) {
			if err := focusprobe.DeleteLocalBranch(ctx, repo, item.Target); err != nil {
				return fail(err)
			}
		}
	case focuspipeline.CleanupRemoteBranch:
		remote, name, ok := strings.Cut(item.Target, "/")
		if !ok || repo == "" {
			return fail(errors.New("remote branch unknown"))
		}
		if err := focusprobe.DeleteRemoteBranch(ctx, repo, remote, name); err != nil {
			return fail(err)
		}
	case focuspipeline.CleanupTempDir, focuspipeline.CleanupArtifacts:
		if !a.ownCleanupDir(id, item.Target) {
			return fail(errors.New("not one of the task's folders"))
		}
		if err := os.RemoveAll(item.Target); err != nil {
			return fail(err)
		}
	default:
		return fail(errors.New("unknown item"))
	}
	return res
}

// ownCleanupDir re-checks that path is one of the folders the server
// lists for the task.
func (a *focusAPI) ownCleanupDir(id, path string) bool {
	for _, dir := range append(a.taskTempDirs(id), a.artifactsDir(id)) {
		if dir != "" && filepath.Clean(dir) == filepath.Clean(path) {
			return true
		}
	}
	return false
}

// taskUnarchive puts an archived task back on the board. Its worktree and
// branches stay gone; it stays stopped.
func (a *focusAPI) taskUnarchive(id, actor string) (focuspipeline.Pipeline, error) {
	p, _, err := a.cleanupLoad(id)
	if err != nil {
		return focuspipeline.Pipeline{}, err
	}
	if !p.Archived() {
		return focuspipeline.Pipeline{}, errCleanupNotArchived
	}
	next, _, err := a.store().Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		return focuspipeline.Unarchive(p, a.now()), nil
	})
	if err != nil {
		return focuspipeline.Pipeline{}, err
	}
	if _, err := a.sessions.SetArchived(id, false); err != nil {
		a.logger.Warn().Err(err).Str("session_id", id).Msg("focus: unarchive the task's session failed")
	}
	a.audit(ops.AutomationAuditEntry{Actor: actor, Action: "focus_task_cleanup", SessionID: id, Result: "unarchived"})
	return next, nil
}

func (a *focusAPI) auditCleanup(id, action, actor string, plan focuspipeline.CleanupPlan, results []focusCleanupResult) {
	failed := 0
	for _, r := range results {
		if r.Status != "done" {
			failed++
		}
	}
	result := action + "d"
	if failed > 0 {
		result += "_partly"
	}
	a.audit(ops.AutomationAuditEntry{Actor: actor, Action: "focus_task_cleanup", SessionID: id, Result: result, Details: map[string]any{
		"removed": len(results) - failed, "failed": failed, "forced": plan.NeedsForce, "at": time.Now().UTC().Format(time.RFC3339),
	}})
}

func (a *focusAPI) audit(entry ops.AutomationAuditEntry) {
	if a.driver != nil && a.driver.audit != nil {
		a.driver.audit(entry)
	}
}

// focusTaskTool is the focus_tasks chat tool's way into this file
// (apptool.FocusTaskManager). The tool is registered only on the main
// session and focus chats (focusTasksToolWanted), so no other chat — and
// never a pipeline's own session — carries its schema.
type focusTaskTool struct{ api *focusAPI }

// focusTaskToolItem is one task as the tool lists it.
type focusTaskToolItem struct {
	SessionID  string     `json:"session_id"`
	Title      string     `json:"title"`
	Phase      string     `json:"phase"`
	Stage      string     `json:"stage"`
	PR         int        `json:"pr,omitempty"`
	UpdatedAt  time.Time  `json:"updated_at"`
	ArchivedAt *time.Time `json:"archived_at,omitempty"`
}

func (t focusTaskTool) List(_ context.Context, archived bool) (any, error) {
	list, err := t.api.store().List()
	if err != nil {
		return nil, err
	}
	out := []focusTaskToolItem{}
	for _, p := range list {
		if p.Archived() != archived {
			continue
		}
		sess, err := t.api.sessions.Get(p.SessionID)
		if err != nil {
			continue
		}
		item := focusTaskToolItem{SessionID: p.SessionID, Title: sess.Title, Phase: focusListPhase(p), Stage: string(p.Current), UpdatedAt: p.UpdatedAt, ArchivedAt: p.ArchivedAt}
		if p.PR != nil {
			item.PR = p.PR.Number
		}
		out = append(out, item)
	}
	return map[string]any{"tasks": out}, nil
}

func (t focusTaskTool) Plan(ctx context.Context, id, action string) (any, error) {
	plan, _, err := t.api.taskCleanupPlan(ctx, id, action)
	if err != nil {
		return nil, err
	}
	return map[string]any{"plan": plan}, nil
}

func (t focusTaskTool) Act(ctx context.Context, id, action, token string, force bool, leaveOut []string) (any, error) {
	out, err := t.api.taskCleanup(context.WithoutCancel(ctx), id, action, focusCleanupActRequest{Token: token, Force: force, LeaveOut: leaveOut}, "focus_tasks")
	var planErr *focusCleanupPlanError
	if errors.As(err, &planErr) {
		return map[string]any{"plan": planErr.plan}, err
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"deleted": out.Deleted, "archived": action == focuspipeline.CleanupArchive, "results": out.Results}, nil
}

func (t focusTaskTool) Unarchive(_ context.Context, id string) (any, error) {
	p, err := t.api.taskUnarchive(id, "focus_tasks")
	if err != nil {
		return nil, err
	}
	return map[string]any{"session_id": p.SessionID, "archived": false}, nil
}

// focusTasksToolWanted says the focus_tasks tool belongs on this session:
// the main session and focus chats, where a person manages their tasks.
func focusTasksToolWanted(sessions *session.Store, sessionID string) bool {
	if sessions == nil || strings.TrimSpace(sessionID) == "" {
		return false
	}
	if _, ok, _ := focusStoreFor(sessions).Get(sessionID); ok {
		return false // a pipeline never manages tasks from its own turns
	}
	sess, err := sessions.Get(sessionID)
	if err != nil {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(sess.Kind), "main") {
		return true
	}
	_, ok, err := focuschat.New(sessions.WorkspaceDir()).Get(sessionID)
	return err == nil && ok
}

func newFocusTaskTool(sessions *session.Store, worktrees *chatWorktrees, driver *focusDriver, logger zerolog.Logger) focusTaskTool {
	return focusTaskTool{api: &focusAPI{sessions: sessions, worktrees: worktrees, driver: driver, logger: logger, now: time.Now}}
}

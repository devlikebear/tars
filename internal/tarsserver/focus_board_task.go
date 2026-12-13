package tarsserver

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/devlikebear/tars/internal/apihandlers"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/serverauth"
)

// A task proposed from the focus board's input (Focus v3 phase 4, the D5
// exception in docs/decisions/focus-first-autonomy.md): the person writes a
// request on the board, opens the drafted task in the new-task sheet and
// presses Start, which posts here instead of to /v1/focus/pipelines. Such a
// task never writes before a person approves its plan:
//
//   - the server forces goal_mode_after_plan and critical_stops, whatever
//     the request says (goal mode never approves this plan in the person's
//     place, and POST …/goal refuses while the plan is held);
//   - its session sits in the plan permission mode from creation until the
//     plan gate is approved (focuspipeline.PlanHold); the approval releases
//     the hold in the same update and goal mode takes over before the build
//     turn starts. A mode a person picked meanwhile is left alone;
//   - Claude Code's own plan approval (ExitPlanMode) is refused while held;
//   - an engine the plan mode cannot hold (antigravity, anything unknown)
//     and a bot template (its turns run in the bots' own conversations) are
//     refused before anything is made.
//
// request_id makes a double click one task: the same id answers with the
// task (or queue entry) the first request made. Admin only, never in
// focusEndpointRules. Both routes exist only while focus.main_enabled is on.
//
//	POST /v1/focus/board/tasks {…create request, request_id} → 201 like POST
//	  /v1/focus/pipelines (or 202 queued like POST /v1/focus/queue); 200 with
//	  repeated: true for a request_id already answered

// focusBoardRequestTTL is how long a request_id is remembered.
const focusBoardRequestTTL = time.Hour

// focusBoardRequestsMax bounds the remembered request ids.
const focusBoardRequestsMax = 256

// focusBoardRequestID is the shape a request id must have.
var focusBoardRequestID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// focusPlanHoldMessage answers Claude Code's ExitPlanMode while a board
// task's plan is held.
const focusPlanHoldMessage = "This task's plan is approved at its plan gate in TARS, not here. Finish the plan in your reply (the <focus-plan> block) and stop; the developer approves it from the board."

// focusPlanModeKinds are the provider kinds whose turns the session's plan
// permission mode keeps from writing: Claude Code's --permission-mode plan,
// Codex's read-only sandbox, and the native tool gate. Antigravity's mode
// is the CLI's own setting, and a kind not listed here is not known to.
var focusPlanModeKinds = map[string]bool{
	"claude-code-cli": true,
	"codex-cli":       true,
	"anthropic":       true,
	"openai":          true,
	"openai-codex":    true,
	"gemini":          true,
	"gemini-native":   true,
}

type focusBoardTaskRequest struct {
	focusCreateRequest
	RequestID string `json:"request_id"`
}

type focusBoardAnswer struct {
	status int
	body   map[string]any
	at     time.Time
}

// focusBoardRequests remembers the answers to board task requests.
type focusBoardRequests struct {
	// mu makes one board create at a time, so a second click waits for the
	// first and gets its answer.
	mu      sync.Mutex
	answers map[string]focusBoardAnswer
	// chatMu makes one board chat at a time (focus_board_chat.go).
	chatMu sync.Mutex
}

func (b *focusBoardRequests) lookup(id string, now time.Time) (focusBoardAnswer, bool) {
	for key, a := range b.answers {
		if now.Sub(a.at) > focusBoardRequestTTL {
			delete(b.answers, key)
		}
	}
	a, ok := b.answers[id]
	return a, ok
}

func (b *focusBoardRequests) remember(id string, a focusBoardAnswer) {
	if b.answers == nil {
		b.answers = map[string]focusBoardAnswer{}
	}
	if len(b.answers) >= focusBoardRequestsMax {
		oldest, at := "", time.Time{}
		for key, x := range b.answers {
			if oldest == "" || x.at.Before(at) {
				oldest, at = key, x.at
			}
		}
		delete(b.answers, oldest)
	}
	b.answers[id] = a
}

// board answers whether the board input is on (focus.main_enabled) and,
// when it is, the registered folders a draft may preselect. Off, it says
// only that: the board is the board it was.
//
//	GET /v1/focus/board → {enabled, folders?: [{path, name, exists}]}
func (a *focusAPI) boardState(w http.ResponseWriter, _ *http.Request) {
	if !a.driver.boardEnabled() {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false})
		return
	}
	folders := []apihandlers.DeviceFolderView{}
	if store := focusDeviceStore(a.sessions); store != nil {
		if views, err := apihandlers.DeviceFolderViews(store); err == nil {
			folders = views
		} else {
			a.logger.Warn().Err(err).Msg("focus: read registered folders for the board")
		}
	}
	state := map[string]any{"enabled": true, "folders": folders}
	if id := a.liveBoardChat(); id != "" {
		state["chat_id"] = id
	}
	writeJSON(w, http.StatusOK, state)
}

// boardEnabled reports whether the board input is on.
func (d *focusDriver) boardEnabled() bool { return d != nil && d.mainEnabled }

func (a *focusAPI) boardTask(w http.ResponseWriter, r *http.Request) {
	if !a.driver.boardEnabled() {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "the board input is off (focus.main_enabled)"})
		return
	}
	if serverauth.RoleFromRequest(r) != serverauth.RoleAdmin {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "proposing a task from the board needs the admin token"})
		return
	}
	var body focusBoardTaskRequest
	if !decodeJSONBody(w, r, &body) {
		return
	}
	id := strings.TrimSpace(body.RequestID)
	if !focusBoardRequestID.MatchString(id) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "request_id is required (1-64 letters, digits, - or _)"})
		return
	}
	req := body.focusCreateRequest
	if refuseFocusTier(w, r, req) || refuseFocusE2EWindow(w, r, req) {
		return
	}
	a.board.mu.Lock()
	defer a.board.mu.Unlock()
	if prev, ok := a.board.lookup(id, a.now()); ok {
		resp := map[string]any{"repeated": true}
		for k, v := range prev.body {
			resp[k] = v
		}
		if sid, _ := prev.body["session_id"].(string); sid != "" {
			if p, ok, err := a.store().Get(sid); err == nil && ok {
				resp["pipeline"] = focusView(p)
			}
		}
		writeJSON(w, http.StatusOK, resp)
		return
	}
	if status, err := a.checkBoardTask(req); err != nil {
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	req.GoalMode, req.GoalMaxPushes = false, 0
	req.GoalModeAfterPlan, req.CriticalStops = true, true
	req.boardProposed = true
	req.atDesk = focusBotsAtDesk(r) == nil

	var status int
	var resp map[string]any
	if q := a.driver.queueOrNil(); q != nil {
		// Through the desk's task queue, as the new-task sheet does: it
		// starts now when a slot is free, else waits its turn.
		if _, err := resolveChatFolder(r.Context(), req.Cwd); err != nil {
			writeJSON(w, folderErrorStatus(err), map[string]string{"error": err.Error()})
			return
		}
		status, resp = q.add(r.Context(), req, serverauth.RoleAdmin)
	} else {
		status, resp = a.open(r.Context(), req, serverauth.RoleAdmin)
	}
	if status == http.StatusCreated || status == http.StatusAccepted {
		remembered := map[string]any{}
		for _, k := range []string{"session_id", "queue_id", "queued", "started"} {
			if v, ok := resp[k]; ok {
				remembered[k] = v
			}
		}
		a.board.remember(id, focusBoardAnswer{status: status, body: remembered, at: a.now()})
	}
	writeJSON(w, status, resp)
}

// checkBoardTask refuses what a board task cannot be: a release, a bot
// template, or an engine (chosen, the development default, or the chat
// tier's) the plan mode cannot hold — before anything is made or queued. The rest is
// checked by the create itself.
func (a *focusAPI) checkBoardTask(req focusCreateRequest) (int, error) {
	if strings.TrimSpace(req.Goal) == "" {
		return http.StatusBadRequest, errors.New("goal is required")
	}
	if strings.TrimSpace(req.Kind) != "" {
		return http.StatusBadRequest, errors.New("a task from the board is a feature task")
	}
	tpl, ok := focuspipeline.FindTemplate(focusTemplateDir(a.sessions), req.Template)
	if !ok {
		return http.StatusBadRequest, errors.New("unknown focus template")
	}
	if tpl.NamesBots() {
		return http.StatusBadRequest, errors.New("a task from the board cannot run a bot template: its plan could not be held in plan mode")
	}
	if a.driver == nil || a.driver.tierKind == nil {
		return http.StatusServiceUnavailable, errors.New("the task's engine is unknown")
	}
	// The engine the task runs on — the one asked for or the development
	// default — when it has one, else the chat tier's.
	choice, status, err := a.driver.checkTaskEngine(req, false)
	if err != nil {
		return status, err
	}
	kind := ""
	if choice != nil && a.driver.engineReg != nil {
		if e, ok := a.driver.engineReg.Get(choice.Ref); ok {
			kind = e.Kind
		}
	}
	if kind == "" {
		if kind, err = a.driver.tierKind(strings.ToLower(strings.TrimSpace(req.Tier))); err != nil {
			return http.StatusBadRequest, err
		}
	}
	if !focusPlanModeKinds[kind] {
		return http.StatusBadRequest, errors.New("a task from the board needs an engine that can be held in plan mode until its plan is approved; " + kind + " cannot")
	}
	return 0, nil
}

// queueOrNil is the desk's task queue, nil without one.
func (d *focusDriver) queueOrNil() *focusQueue {
	if d == nil {
		return nil
	}
	return d.queue
}

// holdBoardPlan puts a new board task's session in the plan permission
// mode and returns the mode it had, for the hold to put back.
func (a *focusAPI) holdBoardPlan(sessionID string) (string, error) {
	sess, err := a.sessions.Get(sessionID)
	if err != nil {
		return "", err
	}
	if err := a.sessions.SetPermissionMode(sessionID, chatPermissionModePlan); err != nil {
		return "", err
	}
	return sess.PermissionMode, nil
}

// releasePlanHold gives a board task's session back the mode it had before
// its hold, once the plan is approved — unless a person changed the mode
// meanwhile. Goal mode, which starts right after, then takes over from it.
func (d *focusDriver) releasePlanHold(sessionID string, p focuspipeline.Pipeline) {
	if d == nil || d.sessions == nil || p.PlanHold == nil {
		return
	}
	sess, err := d.sessions.Get(sessionID)
	if err != nil || sess.PermissionMode != chatPermissionModePlan {
		return
	}
	if err := d.sessions.SetPermissionMode(sessionID, p.PlanHold.Restore); err != nil {
		d.logger.Warn().Err(err).Str("session_id", sessionID).Msg("focus: release the plan hold's permission mode")
	}
}

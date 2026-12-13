package tarsserver

import (
	"errors"
	"net/http"
	"strings"

	"github.com/devlikebear/tars/internal/apihandlers"
	"github.com/devlikebear/tars/internal/consoleauth"
	"github.com/devlikebear/tars/internal/session"
)

// A paired phone (role focus, docs/decisions/mobile-remote.md §4) may start
// a focus pipeline, but only in a folder the desktop's admin registered for
// phones, and only with the options that do not reach past that pipeline.
// It may start it in goal mode (focus-first D10): the folders are ones the
// owner chose for this, and create forces critical stops on, so the task
// holds and says so at anything that needs a person. Turning goal mode on
// later (POST …/goal) stays admin-only, and so does goal mode after the
// plan. Still refused: a release, computer use on the desktop's screen,
// follow-up pipelines or sandbox runs opened by the server on its own,
// pinned check commands, and the options that spend more model calls than
// the owner chose at the desk (a session tier, an execution tier, a second
// opinion).

var errDeviceCreateOption = errors.New("this option needs the admin token")

// focusDeviceStore is the auth store that holds the registered folders.
func focusDeviceStore(sessions *session.Store) *consoleauth.Store {
	if sessions == nil {
		return nil
	}
	return consoleauth.NewStore(sessions.WorkspaceDir())
}

// checkDeviceCreate reports why a focus device may not create req, with the
// HTTP status to answer; 0 means it may. It does not change req.
func checkDeviceCreate(store *consoleauth.Store, req focusCreateRequest) (int, string) {
	switch {
	case strings.TrimSpace(req.Kind) != "":
		return http.StatusForbidden, "a phone cannot start a release"
	case req.GoalModeAfterPlan:
		return http.StatusForbidden, "goal mode after the plan needs the admin token"
	case req.Isolate != nil && !*req.Isolate:
		// A phone starts a task while the person is away from the desk,
		// mostly in goal mode: working in the desk's own checkout would put
		// its edits beside whatever is open there and push from that
		// branch. Only the desk may choose that; a phone leaves isolate out
		// (the server decides) or asks for true.
		return http.StatusForbidden, "a phone cannot turn worktree isolation off"
	case req.HandedOff != nil:
		return http.StatusForbidden, errDeviceCreateOption.Error()
	case req.e2eAsked(), strings.TrimSpace(req.E2EWindow) != "", req.HarnessProposal, req.VerifyPromotion, req.Checks != nil, strings.TrimSpace(req.Tier) != "",
		strings.TrimSpace(req.ExecTier) != "", strings.TrimSpace(req.Engine) != "", req.SecondOpinion != nil:
		return http.StatusForbidden, errDeviceCreateOption.Error()
	}
	if store == nil {
		return http.StatusServiceUnavailable, "registered folders are unavailable"
	}
	for _, dir := range append([]string{req.Cwd}, req.ExtraDirs...) {
		allowed, err := store.DeviceFolderAllowed(dir)
		if err != nil {
			return http.StatusInternalServerError, "failed to read registered folders"
		}
		if !allowed {
			return http.StatusForbidden, "folder is not registered for phones"
		}
	}
	return 0, ""
}

// folders lists the folders a phone may start a pipeline in, for the phone
// to pick from (GET /v1/focus/folders). Admin and user callers see the same
// list, in the same shape as the desk's GET /v1/admin/devices/folders.
func (a *focusAPI) folders(w http.ResponseWriter, _ *http.Request) {
	store := focusDeviceStore(a.sessions)
	if store == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "registered folders are unavailable"})
		return
	}
	views, err := apihandlers.DeviceFolderViews(store)
	if err != nil {
		a.logger.Error().Err(err).Msg("focus: read registered folders")
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to read registered folders"})
		return
	}
	// goal_mode says this desk takes goal mode from a phone's create (D10):
	// a phone shows its switch only when the field is there, since an older
	// desk refuses it. visual_plan says the same for a visual plan: an older
	// desk would take the task and draw nothing.
	writeJSON(w, http.StatusOK, map[string]any{"folders": views, "goal_mode": true, "visual_plan": true})
}

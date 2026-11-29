package tarsserver

import (
	"context"
	"net/http"
	"time"

	"github.com/devlikebear/tars/internal/easyproject"
	"github.com/devlikebear/tars/internal/httpapi"
	"github.com/devlikebear/tars/internal/serverauth"
)

// POST /v1/easy/sign-in-window (vibe-coder-identity.md phase 4): the Start
// screen's "open the sign-in window" button. It opens a window on this
// computer's own screen that runs Claude Code's `claude auth login`
// (easyproject.OpenSignInWindow) and nothing more: the request carries no
// input and TARS takes no part in the sign-in. The screen learns that it
// worked from the readiness check.
//
// Only someone at this computer may open it, whatever the auth mode and
// whatever their token allows (serverauth.IsDeskRequest), and only from the
// console's own page (serverauth.IsSameOriginRequest). Never put the route
// in focusEndpointRules.
//
//	200 {retry_after}  — opened; another may be opened after that many seconds
//	403 desk_only      — not at this computer, or a paired phone
//	403 cross_origin   — another page in the same browser
//	409 not_needed     — a fresh check says signing in to Claude Code is not the next step
//	409 just_opened    — one was opened a moment ago
//	500 open_failed    — this computer could not open it
//	501 unsupported    — no window can be opened on this system

// signInWindowWait is how long after opening a window another may be
// opened, so repeated presses open one and a closed window can be opened
// again soon.
const signInWindowWait = 15 * time.Second

// atDesk reports whether r may open the window: someone at this computer,
// never a paired phone.
func atDesk(r *http.Request) bool {
	switch serverauth.RoleFromRequest(r) {
	case "", serverauth.RoleUser, serverauth.RoleAdmin:
		return serverauth.IsDeskRequest(r)
	default:
		return false
	}
}

func signInIsNext(r easyproject.Readiness) bool {
	return r.Next == easyproject.NextSignIn && r.EngineKind == "claude-code-cli"
}

// offersSignInWindow is what the readiness answer tells this caller's
// screen: whether the button would work for it.
func (h *easyReadiness) offersSignInWindow(r *http.Request, answer easyproject.Readiness) bool {
	return signInIsNext(answer) && h.window.Ready() == nil && atDesk(r)
}

func (h *easyReadiness) openSignInWindow(w http.ResponseWriter, r *http.Request) {
	if !atDesk(r) {
		httpapi.WriteError(w, http.StatusForbidden, "desk_only", "the sign-in window opens only for someone at this computer")
		return
	}
	if !serverauth.IsSameOriginRequest(r) {
		httpapi.WriteError(w, http.StatusForbidden, "cross_origin", "only the console's own page can open the sign-in window")
		return
	}
	if h.window.Ready() != nil {
		httpapi.WriteError(w, http.StatusNotImplemented, "unsupported", "the sign-in window cannot be opened on this system")
		return
	}

	// One press at a time, so two together open one window.
	h.windowMu.Lock()
	defer h.windowMu.Unlock()
	if !h.windowAt.IsZero() && h.now().Sub(h.windowAt) < signInWindowWait {
		httpapi.WriteError(w, http.StatusConflict, "just_opened", "the sign-in window was opened a moment ago")
		return
	}
	// Never the kept answer: the person may have signed in since.
	answer, claude := h.read(r.Context())
	if !signInIsNext(answer) {
		h.keep(&answer)
		httpapi.WriteError(w, http.StatusConflict, "not_needed", "signing in is not the next step")
		return
	}
	// A page that goes away must not leave the window half opened. The
	// opener's own error may hold paths, so it is not passed on.
	if err := easyproject.OpenSignInWindow(context.WithoutCancel(r.Context()), h.window, claude); err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, "open_failed", "the sign-in window could not be opened")
		return
	}
	h.windowAt = h.now()
	h.keep(nil)
	writeJSON(w, http.StatusOK, map[string]any{"retry_after": int(signInWindowWait.Seconds())})
}

// keep replaces the kept readiness answer; nil drops it, so the next read
// checks again.
func (h *easyReadiness) keep(answer *easyproject.Readiness) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.cached, h.at = answer, h.now()
}

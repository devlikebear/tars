package tarsserver

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/ops"
)

// Aside's window for delegated end-to-end checks (focus_e2e_delegated.go).
// The default is a private (incognito) window: an unattended agent must not
// act in a browser signed in to the developer's real accounts (#1500).
// A person at the desk may opt one pipeline in to the profile's regular
// window (e2e_window: regular) — Aside then runs without --incognito and
// sees the signed-in state. The opt-in comes only from a create request:
// never from .tars, a repository file or config, so a cloned repository
// cannot widen what an unattended agent touches. Every check run that way
// is recorded in the automation audit and on its result (Window).

// errFocusE2EWindowNotAtDesk refuses a regular window from anyone but an
// admin at the desk.
var errFocusE2EWindowNotAtDesk = errors.New("a regular Aside window can only be chosen at this computer, with the admin token")

// errFocusE2EWindowNeedsDelegated refuses a regular window on a pipeline
// whose end-to-end checks do not go to a delegated checker.
var errFocusE2EWindowNeedsDelegated = errors.New(`e2e_window: regular needs "e2e": "auto" (delegated end-to-end checks)`)

// checkE2EWindow reads the request's e2e_window: "" (incognito) or
// focuspipeline.E2EWindowRegular, which needs "e2e": "auto".
func (r focusCreateRequest) checkE2EWindow() (string, error) {
	window, ok := focuspipeline.CleanE2EWindow(r.E2EWindow)
	if !ok {
		return "", errors.New("unknown e2e_window (incognito or regular)")
	}
	if window == "" {
		return "", nil
	}
	probe := r
	if err := probe.readE2E(); err != nil {
		return "", err
	}
	if !probe.e2eAuto {
		return "", errFocusE2EWindowNeedsDelegated
	}
	return window, nil
}

// refuseFocusE2EWindow writes the error and returns true when req's
// e2e_window is not one r may send: unknown or without delegated checks
// (400), or a regular window from anyone but an admin at the desk (403).
func refuseFocusE2EWindow(w http.ResponseWriter, r *http.Request, req focusCreateRequest) bool {
	window, err := req.checkE2EWindow()
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return true
	}
	if window == "" || focusTierAllowed(r) {
		return false
	}
	writeJSON(w, http.StatusForbidden, map[string]string{"error": errFocusE2EWindowNotAtDesk.Error()})
	return true
}

// e2eWindowKey carries a pipeline's window mode from the driver to the
// Aside checker through the run's context.
type e2eWindowKey struct{}

// withRegularE2EWindow marks ctx as running delegated checks in Aside's
// regular window.
func withRegularE2EWindow(ctx context.Context) context.Context {
	return context.WithValue(ctx, e2eWindowKey{}, true)
}

// regularE2EWindow reports whether ctx asks for Aside's regular window.
func regularE2EWindow(ctx context.Context) bool {
	v, _ := ctx.Value(e2eWindowKey{}).(bool)
	return v
}

// e2eRunContext is the context a pipeline's end-to-end goal runs with.
func e2eRunContext(ctx context.Context, p focuspipeline.Pipeline) context.Context {
	if p.RegularE2EWindow() {
		return withRegularE2EWindow(ctx)
	}
	return ctx
}

// auditRegularWindowCheck records a delegated check Aside ran in the
// profile's regular, signed-in window.
func (d *focusDriver) auditRegularWindowCheck(sessionID string, result focuspipeline.VerificationResult) {
	if d.audit == nil || result.Window != focuspipeline.E2EWindowRegular {
		return
	}
	outcome := "failed"
	switch {
	case result.Passed:
		outcome = "passed"
	case result.Incomplete:
		outcome = "incomplete"
	}
	d.audit(ops.AutomationAuditEntry{
		Actor: "focus_e2e", Action: "focus_e2e_regular_window", SessionID: sessionID, Result: outcome,
		Details: map[string]any{"goal": strings.TrimSpace(result.Command), "checker": result.Checker},
	})
}

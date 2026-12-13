package tarsserver

import (
	"errors"
	"net/http"
	"strings"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/serverauth"
)

// Taking a decision back (focuspipeline/reopen.go,
// docs/decisions/focus-first-autonomy.md phase 1b).
//
// POST /v1/focus/pipelines/{id}/cards/{card}/reopen {note?} reopens a
// decided card when focuspipeline.CanReopen allows it, else 409 with the
// reason code (and the pipeline, so the screen can say why and offer what
// can be done instead). A plan approval taken back stops the running turn
// first — without ending goal mode — and sends the plan stage again; a
// finding's new decision joins its round; a question needs the developer's
// answer (400 note_required without one), which rides on the next turn.

type focusReopenRequest struct {
	Note string `json:"note,omitempty"`
}

func (a *focusAPI) reopen(w http.ResponseWriter, r *http.Request) {
	id, cardID := r.PathValue("id"), r.PathValue("card")
	current, ok := a.load(w, id)
	if !ok {
		return
	}
	var req focusReopenRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if ok, reason := focuspipeline.CanReopen(current, cardID); !ok {
		writeReopenRefusal(w, reason, current)
		return
	}
	reopensPlan := focusReopensPlan(current, cardID)
	if reopensPlan {
		a.driver.cutTurn(id)
	}
	// A task proposed from the board is held in the plan mode again until
	// its new plan is approved; the next approval puts back the mode the
	// session has now.
	mode := ""
	if reopensPlan && current.PlanHold != nil {
		if sess, err := a.sessions.Get(id); err == nil {
			mode = sess.PermissionMode
		}
	}
	act := focuspipeline.Action{Kind: focuspipeline.ActionNone}
	reheld := false
	p, _, err := a.store().Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		next, action, err := focuspipeline.Apply(p, focuspipeline.Event{
			Kind: focuspipeline.EventReopen, CardID: cardID, Note: req.Note, By: focusAnswerSource(r),
		}, a.now())
		act = action
		if err == nil && reopensPlan {
			next, reheld = focuspipeline.ReholdPlan(next, mode, a.now())
		}
		return next, err
	})
	var refused *focuspipeline.ReopenError
	switch {
	case errors.As(err, &refused):
		writeReopenRefusal(w, refused.Reason, p)
		return
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if reheld {
		if err := a.sessions.SetPermissionMode(id, chatPermissionModePlan); err != nil {
			a.logger.Warn().Err(err).Str("session_id", id).Msg("focus: hold the reopened plan in the plan mode")
		}
	}
	role := serverauth.RoleFromRequest(r)
	if act.Kind == focuspipeline.ActionNone {
		a.driver.flushNotes(id, role)
	} else {
		a.driver.start(id, act, role)
	}
	writeJSON(w, http.StatusOK, focusActionResponse(p, act))
}

func writeReopenRefusal(w http.ResponseWriter, reason string, p focuspipeline.Pipeline) {
	status := http.StatusConflict
	switch reason {
	case focuspipeline.ReopenNotFound:
		status = http.StatusNotFound
	case focuspipeline.ReopenNeedsNote:
		status = http.StatusBadRequest
	}
	writeJSON(w, status, map[string]any{"error": "the card cannot be reopened", "reason": reason, "pipeline": focusView(p)})
}

// focusReopensPlan reports whether the card is a plan approval: taking it
// back stops the work it let start.
func focusReopensPlan(p focuspipeline.Pipeline, cardID string) bool {
	for _, c := range p.Cards {
		if c.ID == cardID {
			return c.Kind == focuspipeline.CardGate && c.Stage == focuspipeline.StagePlan && strings.TrimSpace(c.Decision) == focuspipeline.GateApprove
		}
	}
	return false
}

// focusPipelineView is a pipeline as the screens read it: with, for every
// decided card, whether it can be taken back now ("" yes, else the
// CanReopen reason). It is computed on each read, never stored, so the
// screen never decides it and a stored pipeline never carries a stale one.
type focusPipelineView struct {
	focuspipeline.Pipeline
	Reopen map[string]string `json:"reopen,omitempty"`
}

func focusView(p focuspipeline.Pipeline) focusPipelineView {
	view := focusPipelineView{Pipeline: p}
	for _, c := range p.Cards {
		if c.State != focuspipeline.CardDecided || c.Reversed() {
			continue
		}
		switch c.Kind {
		case focuspipeline.CardGate, focuspipeline.CardFinding, focuspipeline.CardDecision:
		default:
			continue
		}
		ok, reason := focuspipeline.CanReopen(p, c.ID)
		if !ok && reason == focuspipeline.ReopenNoDecision {
			continue // nothing to take back: stop, superseded, request changes
		}
		if view.Reopen == nil {
			view.Reopen = map[string]string{}
		}
		view.Reopen[c.ID] = reason
	}
	return view
}

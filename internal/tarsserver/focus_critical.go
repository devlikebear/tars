package tarsserver

import (
	"errors"
	"net/http"
	"strings"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/serverauth"
)

// Critical stops, server side (focuspipeline/critical.go,
// docs/decisions/focus-first-autonomy.md phase 1a).
//
// On a pipeline that opted in, the goal watcher holds where it used to end
// goal mode on something only a person can settle (holdGoal). The stop is
// answered at POST /v1/focus/pipelines/{id}/critical {action, note?} with
// one of the answers it lists; the answer is applied through the same
// functions the console's buttons call (the blocked gate's retry or
// instruct, a question card's decision, the pipeline's stop), and goal
// mode goes on as it was. Answering the gate or the card by hand does the
// same: the watcher sees the stop is gone and releases it.

// focusHeldCritical is the critical stop p is held at, or nil.
func focusHeldCritical(p focuspipeline.Pipeline) *focuspipeline.Critical {
	if !p.GoalHeld() {
		return nil
	}
	return p.Critical
}

// holdGoal holds a session's goal mode at c. The session keeps goal mode's
// permission mode: nothing runs while it is held, and the answer resumes
// the same run.
func (d *focusDriver) holdGoal(sessionID string, c focuspipeline.Critical) (focuspipeline.Pipeline, bool) {
	store := focusStoreFor(d.sessions)
	if store == nil {
		return focuspipeline.Pipeline{}, false
	}
	// The task's name for the stop's first line: the session's title, or
	// the goal. Read before the update, whose lock is the folder's.
	title := ""
	if sess, err := d.sessions.Get(sessionID); err == nil {
		title = sess.Title
	}
	held := false
	p, found, err := store.Update(sessionID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		if !p.GoalActive() || p.GoalMode.Held {
			return p, nil
		}
		held = true
		if strings.TrimSpace(title) == "" {
			title = p.Goal
		}
		text := focuspipeline.CriticalTextOf(c, title)
		c.Text = &text
		return focuspipeline.HoldGoal(p, c, d.now()), nil
	})
	if err != nil || !found || !held {
		return p, false
	}
	d.logger.Info().Str("session_id", sessionID).Str("kind", c.Kind).Str("reason", c.Reason).Msg("focus goal: held at a critical stop")
	d.auditGoal(sessionID, "held", map[string]any{"kind": c.Kind, "reason": c.Reason, "pushes": c.Count})
	return p, true
}

// releaseCritical clears a session's critical stop; how says why (the
// person's answer, or "gone" when what it stood on went away).
func (d *focusDriver) releaseCritical(sessionID, how string) (focuspipeline.Pipeline, bool) {
	store := focusStoreFor(d.sessions)
	if store == nil {
		return focuspipeline.Pipeline{}, false
	}
	var was *focuspipeline.Critical
	p, found, err := store.Update(sessionID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		was = p.Critical
		return focuspipeline.ReleaseCritical(p, d.now()), nil
	})
	if err != nil || !found || was == nil {
		return p, false
	}
	d.logger.Info().Str("session_id", sessionID).Str("kind", was.Kind).Str("how", how).Msg("focus goal: critical stop released")
	d.auditGoal(sessionID, "released", map[string]any{"kind": was.Kind, "reason": was.Reason, "answer": how})
	return p, true
}

type focusCriticalRequest struct {
	Action string `json:"action"`
	Note   string `json:"note,omitempty"`
}

// critical answers the critical stop a pipeline is held at.
func (a *focusAPI) critical(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	p, ok := a.load(w, id)
	if !ok {
		return
	}
	var req focusCriticalRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	c := focusHeldCritical(p)
	if c == nil {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "the pipeline is not held at a critical stop", "pipeline": focusView(p)})
		return
	}
	action, note := strings.TrimSpace(req.Action), strings.TrimSpace(req.Note)
	if !c.CriticalTakes(action) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "this stop does not take that answer", "actions": c.Actions})
		return
	}
	if action == focuspipeline.CriticalInstruct && note == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "instruct needs a note"})
		return
	}
	if a.driver.turnRunning(id) {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "a turn is running on the session", "pipeline": focusView(p)})
		return
	}
	if action == focuspipeline.CriticalStop {
		// The person's stop. The hold is released after it, never before:
		// a released pipeline that is not stopped yet is one the watcher
		// would push on.
		a.stop(w, r)
		if now, ok, err := a.store().Get(id); err == nil && ok && now.Critical != nil && focuspipeline.CriticalStale(now) {
			a.driver.releaseCritical(id, action)
		}
		return
	}
	by, role := focusAnswerSource(r), serverauth.RoleFromRequest(r)
	act := focuspipeline.Action{Kind: focuspipeline.ActionNone}
	var err error
	if secretStopTakes(c, action) {
		// A secret on its way out: remove it, or the person says it is
		// none (focus_secret.go).
		p, act, err = a.driver.secretAnswer(r.Context(), id, *c, p, action, role, by)
		if err != nil {
			writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "pipeline": focusView(p)})
			return
		}
		a.driver.watchGoal(id)
		writeJSON(w, http.StatusOK, focusActionResponse(p, act))
		return
	}
	if c.Kind == focuspipeline.CriticalIrreversible && c.CardID == "" && p.OpenGate == focuspipeline.GateNone &&
		(action == focuspipeline.CriticalAllowOnce || action == focuspipeline.CriticalRetry) {
		// An irreversible action: the person allows it once or says go on
		// without it; either way a turn tells the agent.
		p, act, err = a.driver.irreversibleAnswer(id, *c, action, role)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		a.driver.watchGoal(id)
		writeJSON(w, http.StatusOK, focusActionResponse(p, act))
		return
	}
	switch {
	case action == focuspipeline.CriticalApprove:
		// The one approval goal mode leaves to a person: the gate the
		// stop stands on, as its own button would approve it.
		gate := focusGateRequest{Action: focuspipeline.GateApprove, CardID: c.CardID, By: by}
		p, act, _, err = focusApplyGate(r.Context(), a.sessions, a.driver, a.logger, a.now, id, p.OpenGate, gate, role)
	case p.OpenGate == focuspipeline.GateBlocked:
		gate := focusGateRequest{Action: focuspipeline.GateRetry, CardID: c.CardID, By: by}
		if action == focuspipeline.CriticalInstruct {
			gate.Action, gate.Note = focuspipeline.GateInstruct, note
		}
		if action == focuspipeline.CriticalSkipCheck {
			gate.Action = focuspipeline.GateSkipCheck
		}
		// A bot whose conversation is gone starts a new one only when a
		// person asks: this answer is that.
		gate.FreshConversation = gate.Action == focuspipeline.GateRetry && c.Reason == focuspipeline.GoalEndBotSessionMissing
		p, act, _, err = focusApplyGate(r.Context(), a.sessions, a.driver, a.logger, a.now, id, focuspipeline.GateBlocked, gate, role)
	case action == focuspipeline.CriticalInstruct && c.CardID != "":
		// The question goal mode would not answer twice: the person's
		// words are its answer.
		card := focusCardRequest{State: focuspipeline.CardDecided, Decision: note, By: by}
		p, act, err = focusDecideCard(a.sessions, a.driver, a.now, id, c.CardID, card, role)
	case action == focuspipeline.CriticalInstruct:
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "this stop has nothing to send words to"})
		return
	}
	switch {
	case errors.Is(err, errFocusGateUnchecked):
		return // the request ended while the head was checked: nothing applied
	case errors.Is(err, focuspipeline.ErrGateNotOpen), errors.Is(err, focuspipeline.ErrHeadMoved), errors.Is(err, focuspipeline.ErrCardDecided), errors.Is(err, focuspipeline.ErrCardNotFound):
		// Answered by hand meanwhile: the watcher releases the stop.
		writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "pipeline": focusView(p)})
		return
	case errors.Is(err, focuspipeline.ErrInvalidAction), errors.Is(err, focuspipeline.ErrInvalidCardState):
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error(), "pipeline": focusView(p)})
		return
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if released, ok := a.driver.releaseCritical(id, action); ok {
		p = released
	}
	a.driver.watchGoal(id)
	writeJSON(w, http.StatusOK, focusActionResponse(p, act))
}

// alertCritical tells the person about the stop a session is held at: one
// desk notification and one Telegram message with the stop's three lines
// (focuspipeline.CriticalTextOf). The stop is marked first, so it is never
// announced twice — not on the next tick, not after a restart; a send that
// fails is not retried. Unlike the phone's waiting alerts
// (focus_mobile_alert.go) this needs no paired phone and goes out in goal
// mode: it is the one thing goal mode calls a person for.
func (d *focusDriver) alertCritical(sessionID string) {
	store := focusStoreFor(d.sessions)
	if store == nil {
		return
	}
	due := false
	p, found, err := store.Update(sessionID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		if due = focuspipeline.CriticalAlertDue(p); !due {
			return p, nil
		}
		return focuspipeline.MarkCriticalNotified(p, d.now()), nil
	})
	if err != nil || !found || !due || p.Critical == nil || p.Critical.Text == nil {
		return
	}
	lines := p.Critical.Text.In(focuspipeline.CriticalLocale(p.Goal))
	channels := []string{}
	if d.notify != nil {
		evt := newNotificationEvent(focusNotifyCategory, "warning", lines.What, lines.Why+"\n"+lines.Buttons())
		evt.SessionID = sessionID
		evt.OpenPath = "/console/focus/" + sessionID
		d.notify(d.ctx, evt)
		channels = append(channels, "desk")
	}
	if d.criticalTelegram != nil {
		if err := d.criticalTelegram(d.ctx, sessionID, lines.Text()); err != nil {
			// The reason only: never the message, a chat id or a token.
			d.logger.Info().Str("session_id", sessionID).Str("reason", focusCriticalSendReason(err)).Msg("focus goal: critical stop not sent to telegram")
		} else {
			channels = append(channels, "telegram")
		}
	}
	d.auditGoal(sessionID, "alerted", map[string]any{"kind": p.Critical.Kind, "reason": p.Critical.Reason, "channels": channels})
}

func focusCriticalSendReason(err error) string {
	switch {
	case errors.Is(err, errFocusAlertNoTelegram):
		return "telegram_off"
	case errors.Is(err, errFocusAlertNoChat):
		return "no_single_chat"
	}
	return "send_failed"
}

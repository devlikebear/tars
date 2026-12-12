package tarsserver

import (
	"net/http"
	"strings"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/serverauth"
)

// Instructions while a turn runs (focuspipeline/notes.go,
// docs/decisions/focus-first-autonomy.md phase 1b).
//
// POST /v1/focus/pipelines/{id}/instruct {note, when, card_id?} keeps the
// developer's words in Pipeline.QueuedNotes. "after_turn" (the default)
// leaves the running turn alone; "now" cuts it first — without ending goal
// mode, unlike POST /v1/chat/cancel, which is the person's stop. Either
// way the notes go out with the next turn the pipeline sends, or as a turn
// of their own once nothing is owed. Nothing runs while a gate is open: the
// notes wait for it, and the screen shows them. A note that names a card
// (404 when there is none) is also kept on the card (Card.Notes).

type focusInstructRequest struct {
	Note   string `json:"note"`
	When   string `json:"when,omitempty"`
	CardID string `json:"card_id,omitempty"`
}

// focusInstructCutWait bounds how long "now" waits for the cut turn to let
// go of the session.
var focusInstructCutWait = chatCancelWait

func (a *focusAPI) instruct(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	current, ok := a.load(w, id)
	if !ok {
		return
	}
	var req focusInstructRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	note := strings.TrimSpace(req.Note)
	when := strings.TrimSpace(req.When)
	if when == "" {
		when = focuspipeline.NoteAfterTurn
	}
	switch {
	case note == "":
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "note is required"})
		return
	case when != focuspipeline.NoteAfterTurn && when != focuspipeline.NoteNow:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "when is after_turn or now"})
		return
	case focuspipeline.Finished(current):
		writeJSON(w, http.StatusConflict, map[string]any{"error": "the pipeline is finished", "pipeline": focusView(current)})
		return
	}
	cardID := strings.TrimSpace(req.CardID)
	if cardID != "" {
		if _, found := focuspipeline.NoteOnCard(current, cardID, note, "", a.now()); !found {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such card"})
			return
		}
	}
	cut := false
	if when == focuspipeline.NoteNow {
		cut = a.driver.cutTurn(id)
	}
	queued := focuspipeline.QueuedNote{Note: note, CardID: cardID, By: focusAnswerSource(r), Cut: cut}
	full := false
	p, _, err := a.store().Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		next, ok := focuspipeline.QueueNote(p, queued, a.now())
		full = !ok
		if ok && cardID != "" {
			next, _ = focuspipeline.NoteOnCard(next, cardID, note, queued.By, a.now())
		}
		return next, nil
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if full {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "too many instructions are waiting", "pipeline": focusView(p)})
		return
	}
	sent := a.driver.flushNotes(id, serverauth.RoleFromRequest(r))
	writeJSON(w, http.StatusOK, map[string]any{"pipeline": focusView(p), "cut": cut, "sent": sent})
}

// cutTurn stops the turn running on a session and the driver run behind
// it, and waits (bounded) for the session to be free. Goal mode stays on:
// the developer's note goes next. It reports whether anything was cut.
func (d *focusDriver) cutTurn(sessionID string) bool {
	if d == nil {
		return false
	}
	ended, turnCut := d.claims().Cancel(sessionID)
	runCut := d.cancel(sessionID)
	if turnCut {
		timer := time.NewTimer(focusInstructCutWait)
		defer timer.Stop()
		select {
		case <-ended:
		case <-timer.C:
		}
	}
	return turnCut || runCut
}

// flushNotes starts a run for the waiting notes when the pipeline may take
// a turn: the run waits for the session to be free, then sends them, ahead
// of whatever it owes (withQueuedNotes). With a gate open they wait. It
// reports whether they go out now, with no turn ahead of them.
func (d *focusDriver) flushNotes(sessionID, role string) bool {
	if d == nil {
		return false
	}
	p, ok, err := readTurnPipeline(d.sessions, sessionID)
	if err != nil || !ok || len(p.QueuedNotes) == 0 {
		return false
	}
	if allowed, err := d.stepAllowed(sessionID, focuspipeline.Action{Kind: focuspipeline.ActionSendTurn}); err != nil || !allowed {
		return false
	}
	busy := d.turnRunning(sessionID)
	d.start(sessionID, focuspipeline.Action{Kind: focuspipeline.ActionSendTurn}, role)
	return !busy
}

// withQueuedNotes takes the notes waiting on a session and puts them ahead
// of the turn's own prompt.
func (d *focusDriver) withQueuedNotes(sessionID, prompt string) string {
	store := focusStoreFor(d.sessions)
	if store == nil {
		return prompt
	}
	var notes []focuspipeline.QueuedNote
	updated, _, err := store.Update(sessionID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		next, taken := focuspipeline.TakeNotes(p, d.now())
		notes = taken
		return next, nil
	})
	if err != nil || len(notes) == 0 {
		return prompt
	}
	return updated.WithNotes(prompt, notes)
}

// notesWaiting reports whether notes wait on a session.
func (d *focusDriver) notesWaiting(sessionID string) bool {
	p, ok, err := readTurnPipeline(d.sessions, sessionID)
	return err == nil && ok && len(p.QueuedNotes) > 0
}

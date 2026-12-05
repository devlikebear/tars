package tarsserver

import (
	"errors"
	"net/http"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
)

// A driver step whose pipeline file could not be read or saved is never
// dropped silently: the driver holds it here, in memory, with why. It is
// never run by itself once the file can be read again, since the pipeline
// may have changed meanwhile. A person brings it back (POST …/recover),
// which raises the interrupted gate on the owed step, as a restart would.
// A restart forgets the hold, but the file still owes the step, and the
// start-up check raises the same gate.

// focusHeldStep is a step the driver could not take.
type focusHeldStep struct {
	Kind string `json:"kind"`
	// Code says why: the pipeline file could not be read, or TARS could not
	// tell. Never the file's text.
	Code string    `json:"code"`
	At   time.Time `json:"at"`
}

// hold keeps act for sessionID, with the reason err gives.
func (d *focusDriver) hold(sessionID string, act focuspipeline.Action, err error) {
	code := focusPipelineUnknown
	var refused *sessionTurnError
	if errors.As(err, &refused) {
		code = refused.code
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.held == nil {
		d.held = map[string]focusHeldStep{}
	}
	d.held[sessionID] = focusHeldStep{Kind: act.Kind, Code: code, At: d.now().UTC()}
}

// heldStep is the step held for sessionID, if any.
func (d *focusDriver) heldStep(sessionID string) (focusHeldStep, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	h, ok := d.held[sessionID]
	return h, ok
}

func (d *focusDriver) release(sessionID string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.held, sessionID)
}

// held is GET /v1/focus/pipelines/{id}/held: the step the driver holds,
// or null. It answers while the pipeline file cannot be read.
func (a *focusAPI) held(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := a.sessions.Get(id); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "pipeline not found"})
		return
	}
	if h, ok := a.driver.heldStep(id); ok {
		writeJSON(w, http.StatusOK, map[string]any{"held": h})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"held": nil})
}

// recover is POST /v1/focus/pipelines/{id}/recover: once the file can be
// read again, the held step becomes the interrupted gate on what the
// pipeline still owes, for the person to retry; nothing runs. With nothing
// owed any more, the hold just ends.
func (a *focusAPI) recover(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, held := a.driver.heldStep(id); !held {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "no step is held for this pipeline", "code": "nothing_held"})
		return
	}
	if _, ok := a.load(w, id); !ok {
		return
	}
	if a.driver.turnRunning(id) {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "a turn is running on the session", "code": "turn_running"})
		return
	}
	p, _, err := a.store().Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		next, _ := focuspipeline.Interrupt(p, a.now())
		return next, nil
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	a.driver.release(id)
	writeJSON(w, http.StatusOK, map[string]any{"pipeline": focusView(p)})
}

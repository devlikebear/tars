package tarsserver

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/rs/zerolog"
)

// The end criterion: cutting a goal-mode turn to send an instruction keeps
// goal mode on, and the next turn carries the instruction with a warning
// about the cut.
func TestFocusInstructNowKeepsGoalMode(t *testing.T) {
	d, turns, store, id := goalDriver(t, stageReply, &fakeVerifier{result: passAll})
	h := newFocusPipelineHandler(store, nil, d, zerolog.Nop())
	var blocked atomic.Bool
	turns.block = func(n int) bool {
		// The first build turn hangs until it is cut.
		if n == 2 && !blocked.Load() {
			blocked.Store(true)
			return true
		}
		return false
	}
	startGoal(t, d, store, id, 0)
	waitFor(t, "the build turn to hang", func() bool { return len(turns.seen()) >= 2 && blocked.Load() })

	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+id+"/instruct", `{"note":"use the v2 cookie name","when":"now"}`, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("instruct = %d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Cut bool `json:"cut"`
	}
	decodeInto(t, rec, &resp)
	if !resp.Cut {
		t.Fatal("nothing was cut")
	}
	if p := pipelineOf(t, store, id); !p.GoalActive() {
		t.Fatalf("goal mode ended: %+v", p.GoalMode)
	}
	waitFor(t, "the instruction turn", func() bool {
		for _, prompt := range turns.seen()[2:] {
			if strings.Contains(prompt, "use the v2 cookie name") && strings.Contains(prompt, "check the working tree") {
				return true
			}
		}
		return false
	})
	waitFor(t, "goal mode to finish", func() bool { return !pipelineOf(t, store, id).GoalActive() })
	if p := pipelineOf(t, store, id); p.GoalMode.EndReason != focuspipeline.GoalEndFinished || len(p.QueuedNotes) != 0 {
		t.Fatalf("goal = %+v notes = %+v", p.GoalMode, p.QueuedNotes)
	}
}

// "After this turn": the running turn goes on, and the next turn carries
// the note.
func TestFocusInstructAfterTurnRidesOnTheNextTurn(t *testing.T) {
	// The first build turn is not done yet, so a next turn follows it.
	reply := func(p focuspipeline.Pipeline, n int, prompt string) string {
		if n == 2 {
			return focusReport("partway", false)
		}
		return stageReply(p, n, prompt)
	}
	d, turns, store, id := goalDriver(t, reply, &fakeVerifier{result: passAll})
	h := newFocusPipelineHandler(store, nil, d, zerolog.Nop())
	turns.gate = make(chan struct{})
	turns.block = func(n int) bool { return n == 2 }
	startGoal(t, d, store, id, 0)
	waitFor(t, "the build turn to start", func() bool { return len(turns.seen()) >= 2 })

	path := "/v1/focus/pipelines/" + id + "/instruct"
	for _, body := range []string{`{"note":"  "}`, `{"note":"x","when":"later"}`} {
		if rec := focusRequest(t, h, http.MethodPost, path, body, false); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s = %d", body, rec.Code)
		}
	}
	rec := focusRequest(t, h, http.MethodPost, path, `{"note":"also update the README"}`, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("instruct = %d %s", rec.Code, rec.Body.String())
	}
	if p := pipelineOf(t, store, id); len(p.QueuedNotes) != 1 || p.QueuedNotes[0].By != focuspipeline.AnswerDesk || p.QueuedNotes[0].Cut {
		t.Fatalf("queued = %+v", p.QueuedNotes)
	}
	close(turns.gate)
	defer func() {
		if t.Failed() {
			for i, p := range turns.seen() {
				t.Logf("turn %d: %.300q", i+1, p)
			}
			t.Logf("pipeline: %+v goal=%+v", pipelineOf(t, store, id).QueuedNotes, pipelineOf(t, store, id).GoalMode)
		}
	}()
	waitFor(t, "the note to go out", func() bool {
		for _, prompt := range turns.seen()[2:] {
			if strings.Contains(prompt, "While the last turn ran") && strings.Contains(prompt, "also update the README") {
				return true
			}
		}
		return false
	})
	waitFor(t, "goal mode to finish", func() bool { return !pipelineOf(t, store, id).GoalActive() })
	if p := pipelineOf(t, store, id); len(p.QueuedNotes) != 0 {
		t.Fatalf("notes left: %+v", p.QueuedNotes)
	}
	if rec := focusRequest(t, h, http.MethodPost, path, `{"note":"late"}`, false); rec.Code != http.StatusConflict {
		t.Fatalf("a finished pipeline = %d", rec.Code)
	}
}

// With a gate open the note waits, and the screen shows it waiting.
func TestFocusInstructWaitsForAnOpenGate(t *testing.T) {
	d, turns, store, _ := testFocusDriver(t, func(int, string) string { return focusReport("done", true) }, &fakeVerifier{result: passAll})
	h := newFocusPipelineHandler(store, nil, d, zerolog.Nop())
	id := plannedFocusSession(t, store).ID
	if p := pipelineOf(t, store, id); p.OpenGate != focuspipeline.GatePlan {
		t.Fatalf("gate = %q", p.OpenGate)
	}
	before := len(turns.seen())
	path := "/v1/focus/pipelines/" + id + "/instruct"
	if rec := focusRequest(t, h, http.MethodPost, path, `{"note":"wait for me","card_id":"nope"}`, false); rec.Code != http.StatusNotFound {
		t.Fatalf("an unknown card = %d", rec.Code)
	}
	gate := pipelineOf(t, store, id).Cards[0].ID
	rec := focusRequest(t, h, http.MethodPost, path, `{"note":"wait for me","card_id":"`+gate+`"}`, false)
	var resp struct {
		Sent bool `json:"sent"`
	}
	decodeInto(t, rec, &resp)
	if rec.Code != http.StatusOK || resp.Sent {
		t.Fatalf("instruct = %d sent=%v", rec.Code, resp.Sent)
	}
	waitDriverIdle(t, d, id)
	p := pipelineOf(t, store, id)
	if len(turns.seen()) != before || len(p.QueuedNotes) != 1 {
		t.Fatalf("turns=%d notes=%+v", len(turns.seen())-before, p.QueuedNotes)
	}
	// The note goes with the card's title, and the card keeps it.
	if got := p.NoteText(p.QueuedNotes[0]); !strings.HasSuffix(got, ": wait for me") || !strings.HasPrefix(got, "About ") {
		t.Fatalf("note = %q", got)
	}
	if notes := p.Cards[0].Notes; len(notes) != 1 || notes[0].Note != "wait for me" || notes[0].By != focuspipeline.AnswerDesk {
		t.Fatalf("card notes = %+v", notes)
	}
}

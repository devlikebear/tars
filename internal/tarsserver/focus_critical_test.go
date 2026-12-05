package tarsserver

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/session"
	"github.com/rs/zerolog"
)

// startCriticalGoal starts goal mode on a pipeline that opted in to
// critical stops.
func startCriticalGoal(t *testing.T, d *focusDriver, store *session.Store, id string, maxPushes int) {
	t.Helper()
	p, _, err := focusStoreFor(store).Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		p.CriticalStops = true
		return focuspipeline.StartGoal(p, maxPushes, time.Now()), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	d.goalStarted(id, p)
}

// failUntil is a verifier whose checks fail until pass is set.
type failUntil struct {
	mu   sync.Mutex
	pass bool
}

func (f *failUntil) set() {
	f.mu.Lock()
	f.pass = true
	f.mu.Unlock()
}

func (f *failUntil) result(_ int, command string) focuspipeline.VerificationResult {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.pass {
		return focuspipeline.VerificationResult{Command: command, Passed: true}
	}
	return focuspipeline.VerificationResult{Command: command, ExitCode: 1, Excerpt: "boom"}
}

func heldPipeline(t *testing.T, store *session.Store, id string) focuspipeline.Pipeline {
	t.Helper()
	waitFor(t, "goal mode to hold", func() bool { return pipelineOf(t, store, id).GoalHeld() })
	return pipelineOf(t, store, id)
}

// The budget spent on a pipeline with critical stops: goal mode holds
// instead of ending, and one answer lets it finish.
func TestFocusGoalHoldsAtACriticalStopAndGoesOn(t *testing.T) {
	checks := &failUntil{}
	d, _, store, id := goalDriver(t, stageReply, &fakeVerifier{result: checks.result})
	h := newFocusPipelineHandler(store, nil, d, zerolog.Nop())
	startCriticalGoal(t, d, store, id, 2)

	p := heldPipeline(t, store, id)
	waitDriverIdle(t, d, id)
	c := p.Critical
	if c.Kind != focuspipeline.CriticalRepetition || c.Reason != focuspipeline.GoalEndExhausted || c.Command != "make test" || c.ExitCode != 1 || c.Count != 2 {
		t.Fatalf("critical = %+v", c)
	}
	if !p.GoalActive() || p.GoalMode.EndReason != "" || p.OpenGate != focuspipeline.GateBlocked {
		t.Fatalf("goal = %+v gate = %q", p.GoalMode, p.OpenGate)
	}
	if sess, _ := store.Get(id); sess.PermissionMode != chatPermissionModeAuto {
		t.Fatalf("permission mode while held = %q", sess.PermissionMode)
	}
	var list []focusListItem
	decodeInto(t, focusRequest(t, h, http.MethodGet, "/v1/focus/pipelines", "", false), &list)
	if len(list) != 1 || list[0].Critical == nil || list[0].Critical.Kind != focuspipeline.CriticalRepetition {
		t.Fatalf("list = %+v", list)
	}

	path := "/v1/focus/pipelines/" + id + "/critical"
	if rec := focusRequest(t, h, http.MethodPost, path, `{"action":"approve"}`, false); rec.Code != http.StatusBadRequest {
		t.Fatalf("an answer the stop does not take = %d %s", rec.Code, rec.Body.String())
	}
	if rec := focusRequest(t, h, http.MethodPost, path, `{"action":"instruct"}`, false); rec.Code != http.StatusBadRequest {
		t.Fatalf("instruct without words = %d", rec.Code)
	}

	checks.set()
	rec := focusRequest(t, h, http.MethodPost, path, `{"action":"instruct","note":"the cookie is named auth_v2"}`, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("answer = %d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Pipeline   focuspipeline.Pipeline `json:"pipeline"`
		NextPrompt string                 `json:"next_prompt"`
	}
	decodeInto(t, rec, &resp)
	if resp.Pipeline.Critical != nil || resp.Pipeline.GoalMode.Held || resp.Pipeline.GoalMode.Pushes != 0 || resp.NextPrompt != "the cookie is named auth_v2" {
		t.Fatalf("after the answer: goal=%+v critical=%+v next=%q", resp.Pipeline.GoalMode, resp.Pipeline.Critical, resp.NextPrompt)
	}
	waitFor(t, "the pipeline to finish", func() bool { return focuspipeline.Finished(pipelineOf(t, store, id)) })
	waitFor(t, "goal mode to end", func() bool { return !pipelineOf(t, store, id).GoalActive() })
	p = pipelineOf(t, store, id)
	if p.GoalMode.EndReason != focuspipeline.GoalEndFinished || p.Critical != nil {
		t.Fatalf("goal = %+v critical = %+v", p.GoalMode, p.Critical)
	}
	if rec := focusRequest(t, h, http.MethodPost, path, `{"action":"retry"}`, false); rec.Code != http.StatusConflict {
		t.Fatalf("answer with nothing held = %d", rec.Code)
	}
}

// Answering the gate itself, as before, releases the stop too.
func TestFocusCriticalStopReleasedByTheGate(t *testing.T) {
	checks := &failUntil{}
	d, _, store, id := goalDriver(t, stageReply, &fakeVerifier{result: checks.result})
	h := newFocusPipelineHandler(store, nil, d, zerolog.Nop())
	startCriticalGoal(t, d, store, id, 1)
	heldPipeline(t, store, id)
	waitDriverIdle(t, d, id)

	checks.set()
	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+id+"/gates/blocked", `{"action":"retry"}`, false); rec.Code != http.StatusOK {
		t.Fatalf("gate retry = %d %s", rec.Code, rec.Body.String())
	}
	waitFor(t, "the pipeline to finish", func() bool { return focuspipeline.Finished(pipelineOf(t, store, id)) })
	waitFor(t, "goal mode to end", func() bool { return !pipelineOf(t, store, id).GoalActive() })
	if p := pipelineOf(t, store, id); p.Critical != nil || p.GoalMode.EndReason != focuspipeline.GoalEndFinished {
		t.Fatalf("goal = %+v critical = %+v", p.GoalMode, p.Critical)
	}
}

func TestFocusCriticalStopAnsweredWithStop(t *testing.T) {
	verifier := &fakeVerifier{result: func(_ int, command string) focuspipeline.VerificationResult {
		return focuspipeline.VerificationResult{Command: command, ExitCode: 1, Excerpt: "boom"}
	}}
	d, _, store, id := goalDriver(t, stageReply, verifier)
	var mu sync.Mutex
	var titles []string
	d.notify = func(_ context.Context, e notificationEvent) {
		mu.Lock()
		titles = append(titles, e.Title)
		mu.Unlock()
	}
	h := newFocusPipelineHandler(store, nil, d, zerolog.Nop())
	startCriticalGoal(t, d, store, id, 1)
	heldPipeline(t, store, id)
	waitDriverIdle(t, d, id)

	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+id+"/critical", `{"action":"stop"}`, false); rec.Code != http.StatusOK {
		t.Fatalf("stop = %d %s", rec.Code, rec.Body.String())
	}
	waitFor(t, "goal mode to end", func() bool { return !pipelineOf(t, store, id).GoalActive() })
	p := pipelineOf(t, store, id)
	if p.GoalMode.EndReason != focuspipeline.GoalEndStopped || p.Critical != nil || p.Active() || p.OpenGate != focuspipeline.GateNone {
		t.Fatalf("goal = %+v critical = %+v gate = %q", p.GoalMode, p.Critical, p.OpenGate)
	}
	if sess, _ := store.Get(id); sess.PermissionMode != "" {
		t.Fatalf("permission mode after the stop = %q", sess.PermissionMode)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, title := range titles {
		if title == "Goal mode stopped" {
			t.Fatalf("a person's stop was announced: %v", titles)
		}
	}
}

func TestFocusCreateRefusesCriticalStopsWithoutGoalMode(t *testing.T) {
	d, _, store, _ := goalDriver(t, stageReply, &fakeVerifier{result: passAll})
	h := newFocusPipelineHandler(store, nil, d, zerolog.Nop())
	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":"g","cwd":"`+t.TempDir()+`","critical_stops":true}`, true)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
}

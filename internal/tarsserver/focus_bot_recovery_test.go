package tarsserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/rs/zerolog"
)

// A bot that has worked and whose conversation is gone runs no turn: a
// typed message and the driver are refused, the driver stops at the gate
// naming the bot, and only a person's retry with a fresh conversation lets
// a new one be made. A bot that never worked gets its first conversation.
func TestRealServer_ABotsUsedConversationThatIsGoneIsNotMadeAgain(t *testing.T) {
	s := teamServer(t)
	p := pipelineOf(t, s.store, s.task)
	p.UsedBots, p.Worker, p.PendingTurn = []string{"planner"}, "planner", "plan it"
	saveFocus(t, s.store, p)

	before := filesUnder(t, s.root)
	wantTurnRefused(t, s.chatIn(t, s.task, "hello", nil), errBotSessionMissing.code)
	wantUnchanged(t, s.root, before)
	err := s.api.focusDriver.runTurn(context.Background(), s.task, "plan it")
	if !errors.Is(err, errBotSessionMissing) || s.modelCalls() != 0 {
		t.Fatalf("driver turn = %v, %d model calls", err, s.modelCalls())
	}
	s.api.focusDriver.turnFailed(s.task, err, zerolog.Nop())
	p = pipelineOf(t, s.store, s.task)
	if p.OpenGate != focuspipeline.GateBlocked || privateFor(t, s, "bot") != "" {
		t.Fatalf("gate %q", p.OpenGate)
	}

	// A person asks for a fresh conversation on the retry.
	rec := s.post("/v1/focus/pipelines/"+s.task+"/gates/blocked", map[string]any{"action": "retry", "fresh_conversation": true})
	if rec.Code != http.StatusOK {
		t.Fatalf("fresh retry = %d %s", rec.Code, rec.Body)
	}
	waitFor(t, "the planner's new conversation to answer", func() bool {
		conv, err := focusPrivateConversation(s.store, s.task, "bot", "planner", false)
		return err == nil && strings.Contains(transcriptOf(t, s.store, conv.id), "done")
	})
	s.api.focusDriver.Close(t.Context())
	if p = pipelineOf(t, s.store, s.task); p.FreshAllowed("planner") {
		t.Fatal("the fresh allowance outlived the bot's turn")
	}
}

// Stopping a bot pipeline ends its turn first; a turn that does not end in
// time leaves the pipeline as it was, with 409. A plain pipeline stops as
// before.
func TestRealServer_StopWaitsForABotPipelinesTurn(t *testing.T) {
	s := teamServer(t)
	s.api.focusDriver.stopWait = 50 * time.Millisecond
	_, release, ok := s.api.focusDriver.cancels.Claim(s.task)
	if !ok {
		t.Fatal("claim")
	}
	rec := s.post("/v1/focus/pipelines/"+s.task+"/stop", nil)
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != http.StatusConflict || body["code"] != "turn_still_running" || pipelineOf(t, s.store, s.task).Stopped() {
		t.Fatalf("stop with a turn running = %d %s", rec.Code, rec.Body)
	}
	release()
	if rec := s.post("/v1/focus/pipelines/"+s.task+"/stop", nil); rec.Code != http.StatusOK || !pipelineOf(t, s.store, s.task).Stopped() {
		t.Fatalf("stop = %d %s", rec.Code, rec.Body)
	}

	plain := newRealServer(t)
	plain.api.focusDriver.stopWait = 50 * time.Millisecond
	_, releasePlain, _ := plain.api.focusDriver.cancels.Claim(plain.task)
	defer releasePlain()
	if rec := plain.post("/v1/focus/pipelines/"+plain.task+"/stop", nil); rec.Code != http.StatusOK {
		t.Fatalf("a plain pipeline's stop = %d %s", rec.Code, rec.Body)
	}
}

// A driver step whose pipeline file cannot be read is held, with why, and
// not run when the file can be read again: a person recovers it, which
// raises the interrupted gate on what the pipeline still owes.
func TestRealServer_AStepTheDriverCannotReadIsHeld(t *testing.T) {
	s := newRealServer(t)
	p := pipelineOf(t, s.store, s.task)
	p.PendingTurn = "plan it"
	saveFocus(t, s.store, p)
	if rec := s.post("/v1/focus/pipelines/"+s.task+"/recover", nil); rec.Code != http.StatusConflict {
		t.Fatalf("recover with nothing held = %d %s", rec.Code, rec.Body)
	}
	fix := breakPipelineFile(t, s.store, s.task, "{")
	s.api.focusDriver.start(s.task, focuspipeline.Action{Kind: focuspipeline.ActionSendTurn, Prompt: "plan it"}, "admin")
	waitFor(t, "the step to be held", func() bool { _, held := s.api.focusDriver.heldStep(s.task); return held })
	rec := s.send(http.MethodGet, "/v1/focus/pipelines/"+s.task+"/held", nil)
	if !strings.Contains(rec.Body.String(), `"kind":"send_turn"`) || !strings.Contains(rec.Body.String(), focusPipelineUnreadable) {
		t.Fatalf("held = %d %s", rec.Code, rec.Body)
	}
	if rec := s.post("/v1/focus/pipelines/"+s.task+"/recover", nil); rec.Code == http.StatusOK {
		t.Fatal("recovered while the file is unreadable")
	}
	fix()
	time.Sleep(300 * time.Millisecond)
	if s.modelCalls() != 0 {
		t.Fatal("the held step ran by itself")
	}
	rec = s.post("/v1/focus/pipelines/"+s.task+"/recover", nil)
	if rec.Code != http.StatusOK || pipelineOf(t, s.store, s.task).OpenGate != focuspipeline.GateBlocked {
		t.Fatalf("recover = %d %s", rec.Code, rec.Body)
	}
	if rec := s.send(http.MethodGet, "/v1/focus/pipelines/"+s.task+"/held", nil); !strings.Contains(rec.Body.String(), `"held":null`) {
		t.Fatalf("held after recover = %s", rec.Body)
	}

	// A failed turn whose gate cannot be saved is held too.
	s.api.focusDriver.turnFailed(s.task, errors.New("boom"), zerolog.Nop())
	if _, held := s.api.focusDriver.heldStep(s.task); held {
		t.Fatal("a saved gate was held")
	}
	breakPipelineFile(t, s.store, s.task, "{")
	s.api.focusDriver.turnFailed(s.task, errors.New("boom"), zerolog.Nop())
	if h, held := s.api.focusDriver.heldStep(s.task); !held || h.Code != focusPipelineUnreadable {
		t.Fatalf("held = %+v %v", h, held)
	}
}

package tarsserver

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/session"
	"github.com/rs/zerolog"
)

// After a handoff one engine writes at a time: a person's message in the
// task goes where the driver's turns go, never to the engine the task
// left.

// handedOffFixture is a task on claude:opus at the build stage, handed to
// each of refs in turn.
func handedOffFixture(t *testing.T, refs ...string) (*turnCheckFixture, map[string]*standInProvider) {
	t.Helper()
	return engineTurnFixture(t, func(p *focuspipeline.Pipeline) {
		next, _, err := focuspipeline.Apply(*p, focuspipeline.Event{
			Kind: focuspipeline.EventTurnCompleted, Turn: 1,
			Blocks: focuspipeline.Blocks{Plan: &focuspipeline.Plan{Goal: "g", Tasks: []focuspipeline.PlanTask{{Title: "keep the API", Done: "tests pass"}}, Stages: []focuspipeline.StageID{focuspipeline.StagePlan, focuspipeline.StageBuild}, Verify: []string{"go test ./..."}}},
		}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		next, _, err = focuspipeline.Apply(next, focuspipeline.Event{Kind: focuspipeline.EventGate, Gate: focuspipeline.GatePlan, Action: focuspipeline.GateApprove}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		next.Engine = focuspipeline.NewEngineChoice("claude:opus", focuspipeline.EngineSourceTask, time.Now())
		from := "claude:opus"
		for i, ref := range refs {
			next, _, err = focuspipeline.ReserveEngine(next, "w"+ref, i, ref, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			next = focuspipeline.ApplyHandoff(next, from, focuspipeline.HandoffFacts{}, time.Now())
			next = focuspipeline.ConfirmHandoff(next, i+1, time.Now())
			from = ref
		}
		*p = next
	})
}

func TestTypedTurnAfterAHandoffGoesToTheCurrentGeneration(t *testing.T) {
	f, stands := handedOffFixture(t, "codex:gpt-5.5")
	if err := session.AppendMessage(f.store.TranscriptPath(f.sess.ID), session.Message{Role: "user", Content: "secret plan from before", Timestamp: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if rec := f.post(f.sess.ID, "rename the flag too"); rec.Code != http.StatusOK {
		t.Fatalf("typed turn: %d %s", rec.Code, rec.Body.String())
	}
	codex := stands["codex:gpt-5.5"]
	if codex == nil || len(codex.calls) != 1 {
		t.Fatalf("current generation calls: %+v", stands)
	}
	if stands["claude:opus"] != nil || len(f.provider.calls) != 0 {
		t.Fatalf("the engine the task left ran: %+v, tier calls %d", stands, len(f.provider.calls))
	}
	sent := codex.calls[0].transcript
	if !strings.Contains(sent, "rename the flag too") || !strings.Contains(sent, "<focus-engine-handoff>") {
		t.Fatalf("the generation's first turn was not told what it takes over:\n%s", sent)
	}
	if strings.Contains(sent, "secret plan from before") || codex.calls[0].resumeID != "" {
		t.Fatalf("the new engine saw the old conversation: %+v", codex.calls[0])
	}
	conv, err := focusPrivateConversation(f.store, f.sess.ID, session.PrivateEngine, engineGenKey(1), false)
	if err != nil {
		t.Fatalf("no generation conversation: %v", err)
	}
	msgs, _ := session.ReadMessages(f.store.TranscriptPath(conv.id))
	if len(msgs) < 2 || msgs[0].Content == "" {
		t.Fatalf("the message was not kept in the generation's conversation: %+v", msgs)
	}

	// The driver's next turn is the same conversation's: no second handoff
	// block, and it sees what the person said.
	d := newFocusDriver(zerolog.Nop())
	t.Cleanup(func() { d.Close(context.Background()) })
	d.bind(f.deps)
	if err := d.runTurn(context.Background(), f.sess.ID, "carry on"); err != nil {
		t.Fatal(err)
	}
	if len(codex.calls) != 2 || strings.Contains(codex.calls[1].transcript, "<focus-engine-handoff>") || !strings.Contains(codex.calls[1].transcript, "rename the flag too") {
		t.Fatalf("driver turn after the typed one: %+v", codex.calls)
	}
}

func TestNoWriteFromAnEarlierGenerationAfterAHandoff(t *testing.T) {
	f, stands := handedOffFixture(t, "codex:gpt-5.5", "claude:sonnet")
	for _, msg := range []string{"one", "two"} {
		if rec := f.post(f.sess.ID, msg); rec.Code != http.StatusOK {
			t.Fatalf("typed turn: %d %s", rec.Code, rec.Body.String())
		}
	}
	if s := stands["claude:sonnet"]; s == nil || len(s.calls) != 2 {
		t.Fatalf("generation 2 calls: %+v", stands)
	}
	if stands["claude:opus"] != nil || stands["codex:gpt-5.5"] != nil || len(f.provider.calls) != 0 {
		t.Fatalf("an earlier engine ran: %+v, tier calls %d", stands, len(f.provider.calls))
	}
	if _, err := focusPrivateConversation(f.store, f.sess.ID, session.PrivateEngine, engineGenKey(1), false); err == nil {
		t.Fatal("generation 1's conversation was used")
	}
	// The task's own session got nothing: its engine no longer writes.
	if msgs, _ := session.ReadMessages(f.store.TranscriptPath(f.sess.ID)); len(msgs) != 0 {
		t.Fatalf("the task's session was written: %+v", msgs)
	}
}

func TestTypedTurnBeforeTheHandoffAppliesStaysOnTheTasksEngine(t *testing.T) {
	f, stands := engineTurnFixture(t, func(p *focuspipeline.Pipeline) {
		p.Engine = focuspipeline.NewEngineChoice("claude:opus", focuspipeline.EngineSourceTask, time.Now())
		next, _, err := focuspipeline.ReserveEngine(*p, "w1", 0, "codex:gpt-5.5", time.Now())
		if err != nil {
			t.Fatal(err)
		}
		*p = next
	})
	if rec := f.post(f.sess.ID, "a question"); rec.Code != http.StatusOK {
		t.Fatalf("typed turn: %d %s", rec.Code, rec.Body.String())
	}
	if opus := stands["claude:opus"]; opus == nil || len(opus.calls) != 1 || stands["codex:gpt-5.5"] != nil {
		t.Fatalf("a reservation moved the typed turn: %+v", stands)
	}
}

func TestTypedTurnWhileTheSecondEngineWorksGoesToIt(t *testing.T) {
	f, stands := engineTurnFixture(t, func(p *focuspipeline.Pipeline) {
		next, _, err := focuspipeline.Apply(*p, focuspipeline.Event{
			Kind: focuspipeline.EventTurnCompleted, Turn: 1,
			Blocks: focuspipeline.Blocks{Plan: &focuspipeline.Plan{Goal: "g", Tasks: []focuspipeline.PlanTask{{Title: "t", Done: "d"}}, Stages: []focuspipeline.StageID{focuspipeline.StagePlan, focuspipeline.StageBuild}}},
		}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		next, _, err = focuspipeline.Apply(next, focuspipeline.Event{Kind: focuspipeline.EventGate, Gate: focuspipeline.GatePlan, Action: focuspipeline.GateApprove}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		next.Engine = focuspipeline.NewEngineChoice("claude:opus", focuspipeline.EngineSourceTask, time.Now())
		next.EngineSwitched = &focuspipeline.EngineSwitch{At: time.Now(), Stage: next.Current, Reason: "repeated", Kind: focuspipeline.EngineSwitchStuck, FromRef: "claude:opus", ToRef: "codex:gpt-5.5"}
		*p = next
	})
	if rec := f.post(f.sess.ID, "try the other test"); rec.Code != http.StatusOK {
		t.Fatalf("typed turn: %d %s", rec.Code, rec.Body.String())
	}
	if codex := stands["codex:gpt-5.5"]; codex == nil || len(codex.calls) != 1 || stands["claude:opus"] != nil {
		t.Fatalf("typed turn during the switch: %+v", stands)
	}
	if _, err := focusPrivateConversation(f.store, f.sess.ID, session.PrivateEngine, "", false); err != nil {
		t.Fatalf("not the second engine's conversation: %v", err)
	}
}

// A person's message that is the new generation's first turn completes the
// handoff, as the driver's first turn would.
func TestTypedFirstTurnOfAGenerationConfirmsTheHandoff(t *testing.T) {
	f, stands := engineTurnFixture(t, func(p *focuspipeline.Pipeline) {
		p.Engine = focuspipeline.NewEngineChoice("claude:opus", focuspipeline.EngineSourceTask, time.Now())
		next, _, err := focuspipeline.ReserveEngine(*p, "w1", 0, "codex:gpt-5.5", time.Now())
		if err != nil {
			t.Fatal(err)
		}
		*p = focuspipeline.ApplyHandoff(next, "claude:opus", focuspipeline.HandoffFacts{}, time.Now())
	})
	d := newFocusDriver(zerolog.Nop())
	t.Cleanup(func() { d.Close(context.Background()) })
	f.deps.tooling.Focus = d
	d.bind(f.deps)
	if r := pipelineOf(t, f.store, f.sess.ID).EngineReservation; r == nil || r.State != focuspipeline.ReservationApplying {
		t.Fatalf("fixture reservation = %+v", r)
	}
	if rec := f.post(f.sess.ID, "look at the failing test first"); rec.Code != http.StatusOK {
		t.Fatalf("typed turn: %d %s", rec.Code, rec.Body.String())
	}
	if codex := stands["codex:gpt-5.5"]; codex == nil || len(codex.calls) != 1 || !strings.Contains(codex.calls[0].transcript, "<focus-engine-handoff>") {
		t.Fatalf("first turn of the generation: %+v", stands)
	}
	if r := pipelineOf(t, f.store, f.sess.ID).EngineReservation; r.State != focuspipeline.ReservationApplied || r.Gen != 1 {
		t.Fatalf("after the person's first turn: %+v", r)
	}
}

package focuspipeline

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func onEngine(p Pipeline, ref string) Pipeline {
	p.Engine = NewEngineChoice(ref, EngineSourceTask, t0)
	return p
}

func TestReserveEngineAtThePlanGate(t *testing.T) {
	p := onEngine(planned(t, StagePlan, StageBuild), "claude:opus")
	next, same, err := ReserveEngine(p, "r1", 0, "codex:gpt-5.5", t0.Add(time.Minute))
	if err != nil || same {
		t.Fatalf("reserve: %v %v", same, err)
	}
	r := next.EngineReservation
	if r == nil || !r.Pending() || r.Stage != StagePlan || r.GateCard == "" || r.To != "codex:gpt-5.5" {
		t.Fatalf("reservation = %+v", r)
	}
	if p.EngineReservation != nil {
		t.Fatal("ReserveEngine changed its input")
	}
	// The same request again is the same reservation; other content under
	// its id, a second window, an old generation, the same engine: refused.
	if again, same, err := ReserveEngine(next, "r1", 0, "codex:gpt-5.5", t0.Add(2*time.Minute)); err != nil || !same || !again.EngineReservation.At.Equal(r.At) {
		t.Fatalf("same request: %v %v", same, err)
	}
	for _, tc := range []struct {
		id, to string
		gen    int
		want   error
	}{
		{"r1", "claude:sonnet", 0, ErrReserveConflict},
		{"r2", "claude:sonnet", 0, ErrReserveBusy},
		{"r2", "claude:sonnet", 1, ErrReserveStale},
	} {
		if _, _, err := ReserveEngine(next, tc.id, tc.gen, tc.to, t0); !errors.Is(err, tc.want) {
			t.Fatalf("%+v: %v", tc, err)
		}
	}
	if _, _, err := ReserveEngine(p, "r3", 0, "claude:opus", t0); !errors.Is(err, ErrReserveSame) {
		t.Fatalf("same engine: %v", err)
	}
	// Not due while the plan gate is open; due once it is answered.
	if HandoffDue(next) {
		t.Fatal("due before the boundary")
	}
	approved, _, err := Apply(next, Event{Kind: EventGate, Gate: GatePlan, Action: GateApprove}, t0.Add(3*time.Minute))
	if err != nil || !HandoffDue(approved) {
		t.Fatalf("after the plan gate: due=%v %v", HandoffDue(approved), err)
	}
}

func TestCancelReservation(t *testing.T) {
	p, _, _ := ReserveEngine(planned(t, StagePlan, StageBuild), "r1", 0, "codex:gpt-5.5", t0)
	if _, err := CancelReservation(p, "other", t0); !errors.Is(err, ErrReserveConflict) {
		t.Fatalf("other window: %v", err)
	}
	cancelled, err := CancelReservation(p, "r1", t0.Add(time.Minute))
	if err != nil || cancelled.EngineReservation.State != ReservationCancelled || cancelled.EngineReservation.DoneAt == nil || HandoffDue(cancelled) {
		t.Fatalf("cancel: %+v %v", cancelled.EngineReservation, err)
	}
	if _, err := CancelReservation(cancelled, "r1", t0); !errors.Is(err, ErrReserveNotPending) {
		t.Fatalf("cancel twice: %v", err)
	}
	// A settled reservation makes room for a new one.
	if _, _, err := ReserveEngine(cancelled, "r2", 0, "claude:opus", t0); err != nil {
		t.Fatalf("after cancel: %v", err)
	}
}

func TestHandoffDueAtTheStageEndOrABlockedGate(t *testing.T) {
	p := goalBuilding(t, StagePlan, StageBuild)
	p, _, _ = ReserveEngine(p, "r1", 0, "codex:gpt-5.5", t0.Add(-time.Minute))
	if HandoffDue(p) {
		t.Fatal("due in the middle of the stage")
	}
	// The stage stops at a blocked gate after the reservation: its retry
	// is the boundary.
	fail := &Verification{Results: []VerificationResult{{Command: "make test", ExitCode: 1}}}
	for turn := 2; turn <= 3; turn++ {
		p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: turn, Blocks: Blocks{Report: &Report{Summary: "done", TasksDone: true}}}, t0)
		p, _, _ = Apply(p, Event{Kind: EventVerification, Turn: turn, Verification: fail}, t0)
	}
	if p.OpenGate != GateBlocked || !HandoffDue(p) {
		t.Fatalf("gate %q due %v", p.OpenGate, HandoffDue(p))
	}
	// The person's handoff comes before the automatic switch.
	p.CriticalStops, p.SecondEngine = true, SecondEngineAuto
	if got := EngineSwitchTrigger(p, retryStep(p)); got != "" {
		t.Fatalf("automatic switch over a reservation: %q", got)
	}
	// A finished task: never due; the reservation ends.
	done := p.clone()
	for i := range done.Stages {
		done.Stages[i].Status = StatusDone
	}
	if HandoffDue(done) || EndReservation(done, t0).EngineReservation.State != ReservationEnded {
		t.Fatal("a finished task's reservation")
	}
	if EndReservation(p, t0).EngineReservation.State != ReservationReserved {
		t.Fatal("ended before the task finished")
	}
	if _, _, err := ReserveEngine(done, "r9", 0, "claude:opus", t0); !errors.Is(err, ErrReserveFinished) {
		t.Fatalf("reserve on a finished task: %v", err)
	}
}

func TestApplyHandoffStartsTheNextGeneration(t *testing.T) {
	p := onEngine(planned(t, StagePlan, StageBuild), "claude:opus")
	p.Said = []SaidNote{{Kind: "gate", Stage: StagePlan, Gate: GatePlan, Action: GateApprove, Note: "keep the public API unchanged", At: t0}}
	p, _, _ = ReserveEngine(p, "r1", 0, "codex:gpt-5.5", t0)
	p, _, _ = Apply(p, Event{Kind: EventGate, Gate: GatePlan, Action: GateApprove}, t0)
	p.LastFailure = &FailureFact{Command: "go test ./...", ExitCode: 1, Results: []VerificationResult{
		{Command: "make lint", Passed: true},
		{Command: "go test ./...", ExitCode: 1},
		{Command: "make e2e", NotRun: true},
	}}
	p.Plan.Verify = []string{"make lint", "go test ./...", "make e2e", "make docs"}
	at := t0.Add(time.Hour)
	next := ApplyHandoff(p, "claude:opus", HandoffFacts{Head: "abc123", Uncommitted: 2, Files: []string{"api.go"}}, at)
	e := next.Engine
	if e.Ref != "codex:gpt-5.5" || e.SessionRef != "claude:opus" || e.Gen != 1 {
		t.Fatalf("engine = %+v", e)
	}
	if ref, own := next.TurnEngine(); ref != "codex:gpt-5.5" || !own {
		t.Fatalf("turn engine %q %v", ref, own)
	}
	sw := next.EngineLog[len(next.EngineLog)-1]
	if sw.Kind != EngineSwitchManual || sw.FromRef != "claude:opus" || sw.ToRef != "codex:gpt-5.5" || sw.Gen != 1 || sw.Stage != StageBuild || !sw.At.Equal(at) {
		t.Fatalf("log = %+v", sw)
	}
	if r := next.EngineReservation; r.State != ReservationApplying || r.Gen != 1 {
		t.Fatalf("reservation = %+v", r)
	}
	last := next.Cards[len(next.Cards)-1]
	var payload map[string]any
	_ = json.Unmarshal(last.Payload, &payload)
	if last.Title != NoticeEngineHandedOver || payload["kind"] != EngineSwitchManual || payload["to_ref"] != "codex:gpt-5.5" {
		t.Fatalf("card = %+v %v", last, payload)
	}
	// Applied twice: nothing more.
	if again := ApplyHandoff(next, "x", HandoffFacts{}, at); again.Engine.Gen != 1 {
		t.Fatal("applied twice")
	}

	text := ManualHandoffText(next)
	for _, want := range []string{
		"<focus-engine-handoff>", "at the build stage", "Goal:\ngoal",
		"- t1 (done when: d1)", `"keep the public API unchanged" — plan, plan, approve`,
		"- go test ./...\n- make e2e\n- make docs\n- make lint (passed last time)",
		"HEAD abc123", "2 uncommitted change(s)", "changed files: api.go", "</focus-engine-handoff>",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("handoff text lacks %q:\n%s", want, text)
		}
	}
	if ManualHandoffText(p) != "" {
		t.Fatal("a generation without a handoff is told one")
	}

	// A turn of another generation is stale; the new one's first turn
	// confirms it.
	if ConfirmHandoff(next, 0, at).EngineReservation.State != ReservationApplying {
		t.Fatal("a stale turn confirmed the handoff")
	}
	confirmed := ConfirmHandoff(next, 1, at.Add(time.Minute))
	if confirmed.EngineReservation.State != ReservationApplied || confirmed.EngineReservation.DoneAt == nil {
		t.Fatalf("confirm = %+v", confirmed.EngineReservation)
	}
}

func TestApplyHandoffToATaskOnAuto(t *testing.T) {
	p := planned(t, StagePlan, StageBuild)
	p, _, _ = ReserveEngine(p, "r1", 0, "codex:gpt-5.5", t0)
	next := ApplyHandoff(p, "claude:sonnet", HandoffFacts{}, t0)
	if e := next.Engine; e == nil || e.Ref != "codex:gpt-5.5" || e.SessionRef != "" || e.Gen != 1 || next.SessionEngine() != "" {
		t.Fatalf("engine = %+v", e)
	}
}

func TestFailHandoffKeepsTheEngine(t *testing.T) {
	p := onEngine(planned(t, StagePlan, StageBuild), "claude:opus")
	p, _, _ = ReserveEngine(p, "r1", 0, "codex:gpt-5.5", t0)
	failed := FailHandoff(p, "engine_unavailable", t0)
	if failed.Engine.Ref != "claude:opus" || failed.EngineReservation.State != ReservationFailed || failed.EngineReservation.Reason != "engine_unavailable" {
		t.Fatalf("failed = %+v %+v", failed.Engine, failed.EngineReservation)
	}
	if last := failed.Cards[len(failed.Cards)-1]; last.Title != NoticeEngineHandoffEnded {
		t.Fatalf("card = %+v", last)
	}
	if FailHandoff(failed, "x", t0).EngineReservation.Reason != "engine_unavailable" {
		t.Fatal("failed twice")
	}
}

func TestReserveRefusesABotTask(t *testing.T) {
	p := planned(t, StagePlan, StageBuild)
	p.Stages[1].Bot = "maker"
	if _, _, err := ReserveEngine(p, "r1", 0, "codex:gpt-5.5", t0); !errors.Is(err, ErrReserveBots) {
		t.Fatalf("bots: %v", err)
	}
}

// A subscription's usage limit stops the stage at a blocked gate, but that
// is no boundary: the person's reservation waits for the stage to end and
// is not brought forward by the limit (phase 2).
func TestHandoffNotDueAtAUsageLimitStop(t *testing.T) {
	p := goalBuilding(t, StagePlan, StageBuild)
	p, _, _ = ReserveEngine(p, "r1", 0, "codex:gpt-5.5", t0.Add(-time.Minute))
	limited, failed := FailTurn(p, "Claude AI usage limit reached · resets 2:40pm (Asia/Seoul)", t0.Add(time.Minute))
	if !failed || limited.UsageLimitStop() == nil {
		t.Fatalf("not a usage limit stop: gate %q", limited.OpenGate)
	}
	if HandoffDue(limited) {
		t.Fatal("the usage limit brought the reservation forward")
	}
	// Retried after the reset and stopped again on a check: that one is.
	retried, _, err := Apply(limited, Event{Kind: EventGate, Gate: GateBlocked, Action: GateRetry}, t0.Add(2*time.Minute))
	if err != nil || HandoffDue(retried) {
		t.Fatalf("after the retry: due=%v %v", HandoffDue(retried), err)
	}
}

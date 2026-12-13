package focuspipeline

import (
	"testing"
	"time"
)

// Focus v3 baseline (ADR focus-first-autonomy §11, V4/V6): these tests pin
// what the pipeline does today, before the engine handover and limit
// handover change anything. A Focus v3 change that alters one of them must
// say so in its pull request instead of editing the expectation.

// The second engine, switched to for a stalled stage, hits its own usage
// limit on that stage: the task rests until that engine's reset, never
// switches again, and the retry after the reset still runs on the second
// engine — it does not fall back to the first one by itself.
func TestBaselineUsageLimitOnTheSecondEngineRestsOnIt(t *testing.T) {
	switchedAt := t0.Add(time.Minute)
	p := SwitchEngine(switchable(t), EngineSwitch{Reason: BlockedRepeated, From: "claude-code-cli", To: "codex-cli", ToTier: "codex"}, switchedAt)
	p, _, err := Apply(p, Event{Kind: EventGate, Gate: GateBlocked, Action: GateRetry}, t0.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if p.PendingTurn == "" {
		t.Fatal("the retry owes no turn")
	}
	failedAt := t0.Add(3 * time.Minute)
	p, ok := FailTurn(p, "You've hit your usage limit · resets 2:40pm (UTC)", failedAt)
	if !ok || p.OpenGate != GateBlocked || p.UsageLimitStop() == nil {
		t.Fatalf("fail turn = %v, gate %q", ok, p.OpenGate)
	}
	if !p.EngineActive() {
		t.Fatal("the second engine stopped being the stage's engine on a usage limit")
	}
	until, ok := GoalLimitResume(p)
	if !ok || !until.After(failedAt) {
		t.Fatalf("resume = %v %v", until, ok)
	}

	before := NextGoalStep(p, until.Add(-time.Minute))
	if before.Kind != GoalWait || !before.LimitWait {
		t.Fatalf("before the reset: %+v", before)
	}
	if got := EngineSwitchStep(p, before); got != before {
		t.Fatalf("a usage limit on the second engine became %+v", got)
	}
	if EngineSwitchDue(p, before) {
		t.Fatal("a usage limit switches engines")
	}
	if _, held := HoldFor(p, before); held {
		t.Fatal("a usage limit on the second engine is a critical stop")
	}

	after := NextGoalStep(p, until)
	if after.Kind != GoalGate || after.Gate != GateBlocked || after.Action != GateRetry || !after.LimitRetry || after.Push {
		t.Fatalf("after the reset: %+v", after)
	}
	if got := EngineSwitchStep(p, after); got != after {
		t.Fatalf("the retry after the reset became %+v", got)
	}
	retried, _, err := Apply(GoalApplied(p, after, until), Event{Kind: EventGate, Gate: GateBlocked, Action: GateRetry}, until)
	if err != nil {
		t.Fatal(err)
	}
	if !retried.EngineActive() || retried.EngineSwitched == nil || !retried.EngineSwitched.At.Equal(switchedAt) || retried.EngineSwitched.To != "codex-cli" {
		t.Fatalf("after the retry: active %v, switch %+v", retried.EngineActive(), retried.EngineSwitched)
	}
}

// The usage limit on the first engine never triggers the engine switch,
// even with the switch opted in and unspent: it rests (1a), and the switch
// is kept for a stalled stage.
func TestBaselineUsageLimitOnTheFirstEngineNeverSwitches(t *testing.T) {
	p := limitStopped(t, BlockedFact{Error: "You've hit your usage limit"})
	p.SecondEngine = SecondEngineAuto
	until, ok := GoalLimitResume(p)
	if !ok {
		t.Fatal("no resume time")
	}
	for _, at := range []time.Time{until.Add(-time.Minute), until} {
		step := NextGoalStep(p, at)
		if EngineSwitchDue(p, step) {
			t.Fatalf("at %v: a usage limit switches engines (%+v)", at, step)
		}
	}
	if p.EngineSwitched != nil {
		t.Fatal("the switch was spent")
	}
}

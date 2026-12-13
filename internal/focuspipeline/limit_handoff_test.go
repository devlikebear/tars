package focuspipeline

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func limitedNow(t *testing.T) Pipeline {
	t.Helper()
	at := t0.Add(3 * time.Hour)
	return limitStopped(t, BlockedFact{Error: "Claude AI usage limit reached", ResetsAt: &at})
}

func TestLimitHandoffBlockOrder(t *testing.T) {
	p := limitedNow(t)
	if got := LimitHandoffBlock(p, LimitHandoffFacts{}); got != "" {
		t.Fatalf("an Auto task at a usage limit: %q", got)
	}
	// Not a subscription's limit: TARS's own spend limit, or no limit at all.
	spend := limitStopped(t, BlockedFact{Error: "usage limit exceeded (12.00 USD)"})
	if got := LimitHandoffBlock(spend, LimitHandoffFacts{}); got != LimitHandoffNotLimit {
		t.Fatalf("spend limit: %q", got)
	}
	if got := LimitHandoffBlock(blockedInGoal(t), LimitHandoffFacts{}); got != LimitHandoffNotLimit {
		t.Fatalf("a check failure: %q", got)
	}
	noCritical := p.clone()
	noCritical.CriticalStops = false
	if got := LimitHandoffBlock(noCritical, LimitHandoffFacts{}); got != LimitHandoffNotLimit {
		t.Fatalf("without critical stops goal mode ends on the limit: %q", got)
	}

	pinned := onEngine(p, "claude:opus")
	tiered := p.clone()
	tiered.ExecTier = &ExecTier{Tier: "heavy"}
	reserved, _, _ := ReserveEngine(p, "r1", 0, "codex:gpt-5.5", t0)
	used := p.clone()
	used.EngineSwitched = &EngineSwitch{Kind: EngineSwitchStuck, Stage: StageBuild, At: t0}
	cases := []struct {
		name string
		p    Pipeline
		f    LimitHandoffFacts
		want string
	}{
		{"budget spent", used, LimitHandoffFacts{Running: true}, LimitHandoffUsed},
		{"engine chosen", pinned, LimitHandoffFacts{}, LimitHandoffPinned},
		{"execution tier", tiered, LimitHandoffFacts{}, LimitHandoffPinned},
		{"session tier pin", p, LimitHandoffFacts{Pinned: true}, LimitHandoffPinned},
		{"manual reservation", reserved, LimitHandoffFacts{Running: true}, LimitHandoffReservation},
		{"turn running", p, LimitHandoffFacts{Running: true, Approval: true}, LimitHandoffRunning},
		{"approval", p, LimitHandoffFacts{Approval: true, Unconfirmed: true}, LimitHandoffApproval},
		{"unconfirmed action", p, LimitHandoffFacts{Unconfirmed: true}, LimitHandoffUnconfirmed},
	}
	for _, tc := range cases {
		if got := LimitHandoffBlock(tc.p, tc.f); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestPickLimitEngine(t *testing.T) {
	cands := []LimitCandidate{
		{Ref: "claude:sonnet", Kind: "claude-code-cli", Vendor: "anthropic", Subscription: true, Ready: true, Allowed: true},
		{Ref: "api:gpt-5.5", Kind: "openai", Vendor: "openai", Ready: true, Allowed: true},
		{Ref: "codex:gpt-5.4", Kind: "codex-cli", Vendor: "openai", Subscription: true, Ready: false, Allowed: true},
		{Ref: "codex:gpt-5.5", Kind: "codex-cli", Vendor: "openai", Subscription: true, Ready: true, Allowed: false},
		{Ref: "codex:gpt-5.6", Kind: "codex-cli", Vendor: "openai", Subscription: true, Ready: true, Allowed: true},
	}
	// The same pool (kind), separate billing, not ready, not allowed: skipped.
	if got := PickLimitEngine(cands, "claude-code-cli"); got != "codex:gpt-5.6" {
		t.Fatalf("picked %q", got)
	}
	if got := PickLimitEngine(cands[:4], "claude-code-cli"); got != "" {
		t.Fatalf("no candidate: %q", got)
	}
}

func TestHandOverOnLimit(t *testing.T) {
	p := limitedNow(t)
	p = SetGoalResume(p, t0.Add(3*time.Hour))
	p.GoalMode.LimitRetries = 2
	facts := HandoffFacts{Head: "abc123", Uncommitted: 1, Files: []string{"a.go"}}
	next, err := HandOverOnLimit(p, "claude:sonnet", "codex:gpt-5.5", facts, t0.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if e := next.Engine; e == nil || e.Ref != "codex:gpt-5.5" || e.Gen != 1 || e.SessionRef != "" {
		t.Fatalf("engine = %+v", e)
	}
	last := next.EngineLog[len(next.EngineLog)-1]
	if last.Kind != EngineSwitchLimit || last.FromRef != "claude:sonnet" || last.ToRef != "codex:gpt-5.5" || last.Gen != 1 || last.Reason != LimitHandoffReason {
		t.Fatalf("log = %+v", last)
	}
	if r := next.EngineReservation; r == nil || r.State != ReservationApplying || r.Gen != 1 || r.Reason != LimitHandoffReason {
		t.Fatalf("reservation = %+v", r)
	}
	// The rest it replaces is gone; the gate is still open for the retry.
	if g := next.GoalMode; g.ResumeAt != nil || g.LimitRetries != 0 || next.OpenGate != GateBlocked {
		t.Fatalf("goal = %+v gate %q", g, next.OpenGate)
	}
	if !next.AutoSwitchUsed() || p.AutoSwitchUsed() {
		t.Fatal("budget")
	}
	if next.HandoffFacts == nil || next.HandoffFacts.Head != "abc123" {
		t.Fatalf("facts = %+v", next.HandoffFacts)
	}
	if p.Engine != nil || p.GoalMode.ResumeAt == nil {
		t.Fatal("HandOverOnLimit changed its input")
	}
	// A second limit: never handed over again, and the stuck switch is spent too.
	if _, err := HandOverOnLimit(next, "codex:gpt-5.5", "claude:sonnet", facts, t0); !errors.Is(err, ErrLimitHandoffUsed) {
		t.Fatalf("second: %v", err)
	}
	next.SecondEngine = SecondEngineAuto
	if got := EngineSwitchTrigger(next, retryStep(next)); got != "" {
		t.Fatalf("stuck after a limit handoff: %q", got)
	}
	if got := LimitHandoffBlock(next, LimitHandoffFacts{}); got != LimitHandoffUsed {
		t.Fatalf("block after: %q", got)
	}
	// The next engine starts from the facts, and confirming keeps it.
	if text := ManualHandoffText(next); !strings.Contains(text, "usage limit") || !strings.Contains(text, "abc123") {
		t.Fatalf("handoff text = %q", text)
	}
	if ConfirmHandoff(next, 1, t0).EngineReservation.State != ReservationApplied {
		t.Fatal("confirm")
	}
	if _, err := HandOverOnLimit(blockedInGoal(t), "a:b", "c:d", facts, t0); !errors.Is(err, ErrLimitHandoffNotDue) {
		t.Fatalf("not at a limit: %v", err)
	}
}

// The stuck switch's engine hitting the limit in its stage: the budget is
// spent, the task rests until that engine resets and does not go back by
// itself; the wait says why.
func TestStuckThenLimitRestsWithTheReason(t *testing.T) {
	p := switchable(t)
	p = SwitchEngine(p, EngineSwitch{Reason: "repeated", ToTier: "codex"}, t0)
	if !p.AutoSwitchUsed() {
		t.Fatal("stuck switch not counted")
	}
	at := t0.Add(2 * time.Hour)
	p = limitStopped(t, BlockedFact{Error: "You've hit your usage limit", ResetsAt: &at})
	p.EngineSwitched = &EngineSwitch{Kind: EngineSwitchStuck, Stage: p.Current, At: t0}
	if got := LimitHandoffBlock(p, LimitHandoffFacts{}); got != LimitHandoffUsed {
		t.Fatalf("block = %q", got)
	}
	step := NextGoalStep(p, t0.Add(time.Hour))
	if step.Kind != GoalWait || !step.LimitWait {
		t.Fatalf("step = %+v", step)
	}
	noted := SetLimitNote(p, LimitHandoffUsed)
	if noted.GoalMode.LimitNote != LimitHandoffUsed || !noted.UpdatedAt.Equal(p.UpdatedAt) {
		t.Fatalf("note = %q", noted.GoalMode.LimitNote)
	}
	if again := SetLimitNote(noted, LimitHandoffUsed); again.GoalMode != noted.GoalMode {
		t.Fatal("the same note was written again")
	}
	// The retry after the reset clears the note.
	retried := GoalApplied(noted, NextGoalStep(noted, at.Add(time.Hour)), at.Add(time.Hour))
	if retried.GoalMode.LimitNote != "" {
		t.Fatalf("note after the retry: %q", retried.GoalMode.LimitNote)
	}
}

// The rest's timer retried the gate first: the handoff finds no limit stop
// and does nothing, so one turn goes out and no switch is spent. And the
// stuck switch right after a handoff finds the budget spent.
func TestLimitHandoffRaces(t *testing.T) {
	p := limitedNow(t)
	timer := NextGoalStep(p, t0.Add(4*time.Hour))
	if !timer.LimitRetry {
		t.Fatalf("timer step = %+v", timer)
	}
	retried, _, err := Apply(p, Event{Kind: EventGate, Gate: GateBlocked, Action: GateRetry, CardID: timer.CardID}, t0.Add(4*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := HandOverOnLimit(retried, "claude:sonnet", "codex:gpt-5.5", HandoffFacts{}, t0); !errors.Is(err, ErrLimitHandoffNotDue) {
		t.Fatalf("after the timer's retry: %v", err)
	}
	if retried.AutoSwitchUsed() {
		t.Fatal("budget spent without a switch")
	}
	// The handoff first: its retry leaves no limit stop for the timer.
	handed, err := HandOverOnLimit(p, "claude:sonnet", "codex:gpt-5.5", HandoffFacts{}, t0)
	if err != nil {
		t.Fatal(err)
	}
	after, _, err := Apply(handed, Event{Kind: EventGate, Gate: GateBlocked, Action: GateRetry}, t0)
	if err != nil {
		t.Fatal(err)
	}
	if step := NextGoalStep(after, t0.Add(5*time.Hour)); step.LimitRetry || step.LimitWait {
		t.Fatalf("the timer still fires: %+v", step)
	}
	if _, _, err := Apply(after, Event{Kind: EventGate, Gate: GateBlocked, Action: GateRetry}, t0); err == nil {
		t.Fatal("a second retry of the same gate")
	}
}

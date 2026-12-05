package focuspipeline

import (
	"encoding/json"
	"testing"
	"time"
)

func TestResetsClock(t *testing.T) {
	seoul, err := time.LoadLocation("Asia/Seoul")
	if err != nil {
		t.Skip("no time zone data")
	}
	from := time.Date(2026, 12, 5, 13, 10, 0, 0, seoul)
	cases := []struct {
		words string
		want  time.Time
	}{
		{"2:40pm (Asia/Seoul)", time.Date(2026, 12, 5, 14, 40, 0, 0, seoul)},
		{"2pm (Asia/Seoul)", time.Date(2026, 12, 5, 14, 0, 0, 0, seoul)},
		{"1:00pm (Asia/Seoul)", time.Date(2026, 12, 6, 13, 0, 0, 0, seoul)}, // already past today
		{"12am (Asia/Seoul)", time.Date(2026, 12, 6, 0, 0, 0, 0, seoul)},
		{"12:30pm (Asia/Seoul)", time.Date(2026, 12, 6, 12, 30, 0, 0, seoul)},
		{"14:40", time.Date(2026, 12, 5, 14, 40, 0, 0, seoul)},
		{"5am (UTC)", time.Date(2026, 12, 5, 5, 0, 0, 0, time.UTC)},
	}
	for _, tc := range cases {
		got, ok := ResetsClock(tc.words, from)
		if !ok || !got.Equal(tc.want) {
			t.Errorf("%q: %v %v, want %v", tc.words, got, ok, tc.want)
		}
	}
	for _, words := range []string{"", "soon", "in 3 hours", "25:00", "2:99pm", "2pm (Not/AZone)", "7"} {
		if got, ok := ResetsClock(words, from); ok {
			t.Errorf("%q read as %v", words, got)
		}
	}
}

func limitStopped(t *testing.T, fact BlockedFact) Pipeline {
	t.Helper()
	fact.Reason, fact.UsageLimit = BlockedTurnFailed, true
	raw, _ := json.Marshal(fact)
	p := withBlockedFact(blockedInGoal(t), string(raw))
	p.CriticalStops = true
	return p
}

// A subscription's limit is waited out and the turn retried by goal mode
// itself, without the budget; goal mode never ends on it.
func TestGoalWaitsOutTheUsageLimit(t *testing.T) {
	at := t0.Add(3 * time.Hour)
	p := limitStopped(t, BlockedFact{Error: "Claude AI usage limit reached|1731600000", ResetsAt: &at})
	until, ok := GoalLimitResume(p)
	if !ok || !until.Equal(at.Add(goalLimitMargin)) {
		t.Fatalf("resume = %v %v", until, ok)
	}
	step := NextGoalStep(p, t0.Add(2*time.Hour))
	if step.Kind != GoalWait || !step.LimitWait || !step.Until.Equal(until) {
		t.Fatalf("before the reset: %+v", step)
	}
	if _, held := HoldFor(p, step); held {
		t.Fatal("a usage limit is a critical stop")
	}
	waiting := SetGoalResume(p, step.Until)
	if waiting.GoalMode.ResumeAt == nil || !waiting.GoalMode.ResumeAt.Equal(until) || !waiting.UpdatedAt.Equal(p.UpdatedAt) || p.GoalMode.ResumeAt != nil {
		t.Fatalf("resume_at = %v", waiting.GoalMode.ResumeAt)
	}
	if again := SetGoalResume(waiting, until); again.GoalMode.ResumeAt != waiting.GoalMode.ResumeAt {
		t.Fatal("the same time was written again")
	}

	step = NextGoalStep(waiting, until)
	if step.Kind != GoalGate || step.Gate != GateBlocked || step.Action != GateRetry || step.Push || !step.LimitRetry || step.CardID == "" {
		t.Fatalf("after the reset: %+v", step)
	}
	applied := GoalApplied(waiting, step, until)
	if applied.GoalMode.Pushes != waiting.GoalMode.Pushes || applied.GoalMode.LimitRetries != 1 || applied.GoalMode.ResumeAt != nil {
		t.Fatalf("applied = %+v", applied.GoalMode)
	}
	// The spent budget does not stop the wait: the limit is not a retry
	// the team used up.
	spent := waiting.clone()
	spent.GoalMode.Pushes = spent.GoalMode.MaxPushes
	if step := NextGoalStep(spent, until); step.Kind != GoalGate || !step.LimitRetry {
		t.Fatalf("with the budget spent: %+v", step)
	}
	// A turn that completes ends the run of limit retries.
	applied.Cards[applied.openGateCard()].State = CardDecided
	applied.OpenGate = GateNone
	applied.stageRef(applied.Current).Status = StatusActive
	done, _, err := Apply(applied, Event{Kind: EventTurnCompleted, Turn: 9, Blocks: Blocks{Report: &Report{Summary: "ok"}}}, until)
	if err != nil || done.GoalMode.LimitRetries != 0 {
		t.Fatalf("after a completed turn: %v %+v", err, done.GoalMode)
	}
	// Ending goal mode drops the time.
	ended, _ := EndGoal(waiting, GoalEndDisabled, until)
	if ended.GoalMode.ResumeAt != nil {
		t.Fatal("resume_at kept after goal mode ended")
	}
	if got := SetGoalResume(ended, until); got.GoalMode.ResumeAt != nil {
		t.Fatal("resume_at set with goal mode off")
	}
}

func TestGoalLimitResumeReadsTheProvidersWordsOrBacksOff(t *testing.T) {
	p := limitStopped(t, BlockedFact{Error: "You've hit your session limit", Resets: "2:40pm (UTC)"})
	failed := p.Cards[p.openGateCard()].CreatedAt
	want, ok := ResetsClock("2:40pm (UTC)", failed)
	if !ok {
		t.Fatal("clock not read")
	}
	if until, _ := GoalLimitResume(p); !until.Equal(want.Add(goalLimitMargin)) {
		t.Fatalf("resume = %v, want %v", until, want)
	}

	// Nothing readable: thirty minutes, doubled per retry that hit the
	// limit again, up to the cap.
	blind := limitStopped(t, BlockedFact{Error: "You've hit your usage limit"})
	for retries, want := range map[int]time.Duration{0: 30 * time.Minute, 1: time.Hour, 2: 2 * time.Hour, 3: goalLimitMax, 9: goalLimitMax} {
		blind.GoalMode.LimitRetries = retries
		if until, _ := GoalLimitResume(blind); !until.Equal(failed.Add(want)) {
			t.Errorf("after %d retries: wait %v, want %v", retries, until.Sub(failed), want)
		}
	}

	// Not a usage limit, or TARS's own spend limit: nothing to wait for.
	if _, ok := GoalLimitResume(blockedInGoal(t)); ok {
		t.Fatal("a failing check waits for a limit")
	}
	if _, ok := GoalLimitResume(limitStopped(t, BlockedFact{Error: "usage limit exceeded (daily: 2.000000 >= 1.000000 USD)"})); ok {
		t.Fatal("the spend limit waits for a reset")
	}
}

// Without the opt-in goal mode ends on the limit, as easy mode expects.
func TestUsageLimitEndsGoalModeWithoutTheOptIn(t *testing.T) {
	p := limitStopped(t, BlockedFact{Error: "You've hit your session limit · resets 2:40pm"})
	p.CriticalStops = false
	if step := NextGoalStep(p, t0); step.Kind != GoalEnd || step.Reason != GoalEndUsageLimit {
		t.Fatalf("step = %+v", step)
	}
}

// A pull request no check ran on: goal mode leaves that one approval to a
// person, and merges checked ones itself.
func TestUncheckedMergeNeedsOneTap(t *testing.T) {
	p := StartGoal(inMerge(t), 0, t0)
	if p.OpenGate != GateMerge {
		t.Fatalf("gate = %q", p.OpenGate)
	}
	gate := p.Cards[p.openGateCard()].ID
	p.CriticalStops = true
	p.PR.NoCI = false
	if step := NextGoalStep(p, t0); step.Kind != GoalGate || step.Gate != GateMerge || step.Action != GateApprove {
		t.Fatalf("checked PR: %+v", step)
	}
	p.PR.NoCI = true
	step := NextGoalStep(p, t0)
	c, ok := HoldFor(p, step)
	if step.Reason != GoalEndUncheckedMerge || !ok || c.Kind != CriticalUncheckedMerge || c.CardID != gate || c.PR != p.PR.Number {
		t.Fatalf("step = %+v critical = %+v", step, c)
	}
	if c.Actions[0] != CriticalApprove || c.Actions[1] != CriticalStop || len(c.Actions) != 2 {
		t.Fatalf("actions = %v", c.Actions)
	}
	text := CriticalTextOf(c, "Refresh the release table")
	if text.EN.Buttons() != "Merge · Stop" || text.KO.Buttons() != "머지 · 중지" || text.EN.Why == "" {
		t.Fatalf("lines = %+v", text.EN)
	}
	held := HoldGoal(p, c, t0)
	if CriticalStale(held) {
		t.Fatal("stale while the gate waits")
	}
	// Without the opt-in goal mode merges it as before.
	p.CriticalStops = false
	if step := NextGoalStep(p, t0); step.Kind != GoalGate || step.Action != GateApprove {
		t.Fatalf("without the opt-in: %+v", step)
	}
}

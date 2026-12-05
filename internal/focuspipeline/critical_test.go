package focuspipeline

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// blockedInGoal is a pipeline in goal mode whose build stage is blocked on
// a failing check.
func blockedInGoal(t *testing.T) Pipeline {
	t.Helper()
	p := goalBuilding(t, StagePlan, StageBuild)
	fail := &Verification{Results: []VerificationResult{{Command: "make test", ExitCode: 1, Excerpt: "boom"}}}
	for turn := 2; turn <= 3; turn++ {
		p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: turn, Blocks: Blocks{Report: &Report{Summary: "done", TasksDone: true}}}, t0)
		p, _, _ = Apply(p, Event{Kind: EventVerification, Turn: turn, Verification: fail}, t0)
	}
	if p.OpenGate != GateBlocked {
		t.Fatalf("gate = %q", p.OpenGate)
	}
	return p
}

func withBlockedFact(p Pipeline, fact string) Pipeline {
	next := p.clone()
	next.Cards[next.openGateCard()].Payload = []byte(fact)
	return next
}

func TestCriticalOfClassifiesEveryGoalEnd(t *testing.T) {
	blocked := blockedInGoal(t)
	blocked.GoalMode.Pushes = 7
	blocked.PR = &PRInfo{Number: 1481}
	cases := []struct {
		reason  string
		kind    string // "" = not critical
		actions []string
	}{
		{GoalEndFinished, "", nil},
		{GoalEndStopped, "", nil},
		{GoalEndCancelled, "", nil},
		{GoalEndDisabled, "", nil},
		{GoalEndUsageLimit, "", nil},
		{GoalEndExhausted, CriticalRepetition, []string{CriticalInstruct, CriticalRetry, CriticalStop}},
		{GoalEndNoProgress, CriticalRepetition, []string{CriticalInstruct, CriticalRetry, CriticalStop}},
		{GoalEndE2EFailed, CriticalRepetition, []string{CriticalInstruct, CriticalRetry, CriticalStop}},
		{GoalEndRepeatedQuestion, CriticalRepetition, []string{CriticalInstruct, CriticalStop}},
		{GoalEndPRClosed, CriticalPRClosed, []string{CriticalRetry, CriticalStop}},
		{GoalEndSpendLimit, CriticalSpendLimit, []string{CriticalRetry, CriticalStop}},
		{GoalEndBotUnavailable, CriticalNoMeans, []string{CriticalRetry, CriticalStop}},
		{GoalEndBotSessionMissing, CriticalNoMeans, []string{CriticalRetry, CriticalStop}},
		{GoalEndGHUnavailable, CriticalNoMeans, []string{CriticalRetry, CriticalStop}},
		{"something new", "", nil},
	}
	for _, tc := range cases {
		c := CriticalOf(blocked, tc.reason)
		if tc.kind == "" {
			if c != nil {
				t.Errorf("%s: critical = %+v, want none", tc.reason, c)
			}
			continue
		}
		if c == nil || c.Kind != tc.kind || c.Reason != tc.reason || !slices.Equal(c.Actions, tc.actions) {
			t.Errorf("%s: critical = %+v", tc.reason, c)
			continue
		}
		if c.Count != 7 || c.PR != 1481 || c.Command != "make test" || c.ExitCode != 1 {
			t.Errorf("%s: facts = %+v", tc.reason, c)
		}
	}
	// The kinds of later phases have names and nothing raises them.
	for _, tc := range cases {
		if slices.Contains([]string{CriticalIrreversible, CriticalSecret, CriticalChecker}, tc.kind) {
			t.Errorf("%s raises %s before its phase", tc.reason, tc.kind)
		}
	}
}

func TestCriticalOfStandsOnTheCardThatStoppedIt(t *testing.T) {
	blocked := blockedInGoal(t)
	gate := blocked.Cards[blocked.openGateCard()].ID
	if c := CriticalOf(blocked, GoalEndNoProgress); c.CardID != gate {
		t.Fatalf("card = %q, want the blocked gate %q", c.CardID, gate)
	}
	if c := CriticalOf(blocked, GoalEndGHUnavailable); c.CardID != "" {
		t.Fatalf("gh stop stands on card %q", c.CardID)
	}

	// A question asked again: the stop stands on the question, and quotes it.
	asking := goalBuilding(t, StagePlan, StageBuild)
	long := strings.Repeat("Should the migration run now or later ", 8)
	asking, _, _ = Apply(asking, Event{Kind: EventTurnCompleted, Turn: 2, Blocks: Blocks{Report: &Report{
		Summary: "asking", Decisions: []Decision{{ID: "d1", Question: long, Options: []string{"now", "later"}}},
	}}}, t0)
	c := CriticalOf(asking, GoalEndRepeatedQuestion)
	i := asking.openQuestion()
	if i < 0 || c.CardID != asking.Cards[i].ID {
		t.Fatalf("critical = %+v", c)
	}
	if n := len([]rune(c.Detail)); n == 0 || n > maxCriticalDetail || !strings.HasSuffix(c.Detail, "…") {
		t.Fatalf("detail = %d runes: %q", n, c.Detail)
	}
	// The budget spent with no gate open takes no words: there is nowhere
	// to send them.
	if c := CriticalOf(asking, GoalEndExhausted); !slices.Equal(c.Actions, []string{CriticalRetry, CriticalStop}) || c.CardID != asking.Cards[i].ID {
		t.Fatalf("exhausted without a gate = %+v", c)
	}
}

func TestSpendLimitError(t *testing.T) {
	if !SpendLimitError("llm: usage limit exceeded (daily: 12.400000 >= 10.000000 USD)") {
		t.Fatal("TARS's own spend limit not recognized")
	}
	for _, text := range []string{
		"You've hit your session limit · resets 2:40pm (Asia/Seoul)",
		"Claude AI usage limit reached|1731600000",
		"exit status 1",
	} {
		if SpendLimitError(text) {
			t.Errorf("%q read as a spend limit", text)
		}
	}
}

// A pipeline that did not opt in ends goal mode exactly as before.
func TestHoldForNeedsTheOptIn(t *testing.T) {
	p := blockedInGoal(t)
	p.GoalMode.Pushes = p.GoalMode.MaxPushes
	step := NextGoalStep(p, t0)
	if step.Kind != GoalEnd || step.Reason != GoalEndExhausted {
		t.Fatalf("step = %+v", step)
	}
	if _, ok := HoldFor(p, step); ok {
		t.Fatal("a pipeline without critical_stops holds")
	}
	p.CriticalStops = true
	c, ok := HoldFor(p, step)
	if !ok || c.Kind != CriticalRepetition {
		t.Fatalf("hold = %+v %v", c, ok)
	}
	// Not critical: goal mode ends on an opted-in pipeline too.
	if _, ok := HoldFor(p, GoalStep{Kind: GoalEnd, Reason: GoalEndFinished}); ok {
		t.Fatal("a finished pipeline holds")
	}
	if _, ok := HoldFor(p, GoalStep{Kind: GoalGate}); ok {
		t.Fatal("a gate step holds")
	}
}

func TestHeldGoalWaitsUntilReleased(t *testing.T) {
	p := blockedInGoal(t)
	p.CriticalStops = true
	p.GoalMode.Pushes = p.GoalMode.MaxPushes
	c, _ := HoldFor(p, NextGoalStep(p, t0))
	held := HoldGoal(p, c, t0)
	if !held.GoalHeld() || !held.GoalActive() || held.Critical.At.IsZero() {
		t.Fatalf("held = %+v %+v", held.GoalMode, held.Critical)
	}
	if p.Critical != nil || p.GoalMode.Held {
		t.Fatal("HoldGoal changed its input")
	}
	if step := NextGoalStep(held, later); step.Kind != GoalWait {
		t.Fatalf("held step = %+v", step)
	}

	// Released with the budget fresh: the retry goes out again.
	released := ReleaseCritical(held, t0)
	if released.Critical != nil || released.GoalMode.Held || released.GoalMode.Pushes != 0 {
		t.Fatalf("released = %+v %+v", released.GoalMode, released.Critical)
	}
	if step := NextGoalStep(released, later); step.Kind != GoalGate || step.Action != GateRetry {
		t.Fatalf("step after release = %+v", step)
	}

	// The gate answered by hand: the stop is gone.
	byHand, _, err := Apply(held, Event{Kind: EventGate, Gate: GateBlocked, Action: GateRetry, By: AnswerDesk}, t0)
	if err != nil {
		t.Fatal(err)
	}
	if !CriticalStale(byHand) {
		t.Fatal("a stop whose gate was answered is not stale")
	}
	if step := NextGoalStep(byHand, t0); step.Kind != GoalRelease {
		t.Fatalf("step = %+v", step)
	}

	// Stopped by a person: released, and then goal mode ends as stopped.
	stopped, _, err := Apply(held, Event{Kind: EventStop}, t0)
	if err != nil {
		t.Fatal(err)
	}
	if step := NextGoalStep(stopped, later); step.Kind != GoalRelease {
		t.Fatalf("stopped step = %+v", step)
	}
	if step := NextGoalStep(ReleaseCritical(stopped, t0), later); step.Kind != GoalEnd || step.Reason != GoalEndStopped {
		t.Fatalf("step after the stop's release = %+v", step)
	}

	// Ending goal mode any other way drops the stop with it.
	ended, ok := EndGoal(held, GoalEndDisabled, t0)
	if !ok || ended.Critical != nil || ended.GoalMode.Held {
		t.Fatalf("ended = %+v %+v", ended.GoalMode, ended.Critical)
	}
}

func TestReleaseStartsTheEmptyRetryRunOver(t *testing.T) {
	p := blockedInGoal(t)
	p.CriticalStops = true
	p.GoalMode.LastRetry, p.GoalMode.EmptyRetries = &GoalRetryMark{Failure: "f", Tree: "t", Since: t0}, 2
	c, ok := HoldFor(p, GoalStep{Kind: GoalEnd, Reason: GoalEndNoProgress})
	if !ok {
		t.Fatal("no hold")
	}
	released := ReleaseCritical(HoldGoal(p, c, t0), t0)
	if released.GoalMode.LastRetry != nil || released.GoalMode.EmptyRetries != 0 {
		t.Fatalf("goal = %+v", released.GoalMode)
	}
	if got := ReleaseCritical(p, t0); got.UpdatedAt != p.UpdatedAt {
		t.Fatal("releasing a pipeline that is not held changed it")
	}
}

func TestSpendLimitHoldsOnlyWithTheOptIn(t *testing.T) {
	fact, _ := json.Marshal(BlockedFact{Reason: BlockedTurnFailed, Error: "usage limit exceeded (daily: 12.400000 >= 10.000000 USD)", UsageLimit: true})
	p := withBlockedFact(blockedInGoal(t), string(fact))
	if step := NextGoalStep(p, later); step.Kind != GoalEnd || step.Reason != GoalEndUsageLimit {
		t.Fatalf("without the opt-in: %+v", step)
	}
	p.CriticalStops = true
	step := NextGoalStep(p, later)
	if step.Kind != GoalEnd || step.Reason != GoalEndSpendLimit {
		t.Fatalf("with the opt-in: %+v", step)
	}
	c, ok := HoldFor(p, step)
	if !ok || c.Kind != CriticalSpendLimit || !strings.Contains(c.Detail, "usage limit exceeded") {
		t.Fatalf("hold = %+v", c)
	}
	// A subscription's limit is not a spend limit.
	sub, _ := json.Marshal(BlockedFact{Reason: BlockedTurnFailed, Error: "You've hit your session limit · resets 2:40pm", UsageLimit: true})
	if step := NextGoalStep(withBlockedFact(p, string(sub)), t0); step.Kind != GoalWait || !step.LimitWait {
		t.Fatalf("subscription limit: %+v", step)
	}
}

func TestGHUnavailableHoldsAfterThreeProbes(t *testing.T) {
	p := StartGoal(opening(t), 0, t0)
	p.CriticalStops = true
	down := PRProbe{Status: ProbeUnavailable, Error: "gh: not logged in"}
	for i := 1; i <= CriticalGHProbes; i++ {
		if step := NextGoalStep(p, later); step.Kind != GoalWait {
			t.Fatalf("after %d failed probes: %+v", i-1, step)
		}
		p, _, _ = Apply(p, Event{Kind: EventPRProbe, Probe: &down}, t0)
		if p.PRUnavailableRun != i {
			t.Fatalf("run = %d after %d probes", p.PRUnavailableRun, i)
		}
	}
	step := NextGoalStep(p, later)
	c, ok := HoldFor(p, step)
	if step.Reason != GoalEndGHUnavailable || !ok || c.Kind != CriticalNoMeans || c.CardID != "" {
		t.Fatalf("step = %+v critical = %+v", step, c)
	}
	held := HoldGoal(p, c, t0)
	if CriticalStale(held) {
		t.Fatal("stale while gh is still down")
	}
	// gh runs again: the stop is gone by itself.
	back, _, _ := Apply(held, Event{Kind: EventPRProbe, Probe: &PRProbe{Status: ProbeNone}}, t0)
	if back.PRUnavailableRun != 0 || !CriticalStale(back) {
		t.Fatalf("run = %d stale = %v", back.PRUnavailableRun, CriticalStale(back))
	}
	// "Check again" starts the count over.
	if again := ReleaseCritical(held, t0); again.PRUnavailableRun != 0 {
		t.Fatalf("run after release = %d", again.PRUnavailableRun)
	}

	// Without the opt-in nothing is counted and goal mode keeps waiting.
	plain := StartGoal(opening(t), 0, t0)
	for range 5 {
		plain, _, _ = Apply(plain, Event{Kind: EventPRProbe, Probe: &down}, t0)
	}
	if plain.PRUnavailableRun != 0 || NextGoalStep(plain, later).Kind != GoalWait {
		t.Fatalf("plain run = %d step = %+v", plain.PRUnavailableRun, NextGoalStep(plain, later))
	}
}

func TestClip(t *testing.T) {
	if got := clip("  a\n b  ", 10); got != "a b" {
		t.Fatalf("clip = %q", got)
	}
	if got := clip("한글로 쓴 긴 문장입니다", 6); len([]rune(got)) != 6 || !strings.HasSuffix(got, "…") {
		t.Fatalf("clip = %q", got)
	}
}

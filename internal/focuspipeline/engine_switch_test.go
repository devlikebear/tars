package focuspipeline

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// switchable is a pipeline blocked on the same failure twice, in goal mode
// with critical stops and the engine switch opted in.
func switchable(t *testing.T) Pipeline {
	t.Helper()
	p := blockedInGoal(t)
	p.CriticalStops = true
	p.SecondEngine = SecondEngineAuto
	return p
}

func retryStep(p Pipeline) GoalStep {
	return NextGoalStep(p, t0.Add(time.Hour))
}

func TestEngineSwitchTriggerNeedsTheOptIn(t *testing.T) {
	base := switchable(t)
	step := retryStep(base)
	if step.Kind != GoalGate || step.Gate != GateBlocked || step.Action != GateRetry {
		t.Fatalf("step = %+v", step)
	}
	if got := EngineSwitchTrigger(base, step); got != BlockedRepeated {
		t.Fatalf("trigger = %q, want %q", got, BlockedRepeated)
	}
	cases := map[string]func(p *Pipeline){
		"no opt-in":     func(p *Pipeline) { p.SecondEngine = "" },
		"no stops":      func(p *Pipeline) { p.CriticalStops = false },
		"held":          func(p *Pipeline) { p.GoalMode.Held = true },
		"switched":      func(p *Pipeline) { p.EngineSwitched = &EngineSwitch{Stage: StageBuild} },
		"goal mode off": func(p *Pipeline) { p.GoalMode.Enabled = false },
		"usage limit":   func(p *Pipeline) { *p = withBlockedFact(*p, `{"reason":"turn_failed","usage_limit":true}`) },
		"turn failed":   func(p *Pipeline) { *p = withBlockedFact(*p, `{"reason":"turn_failed","error":"timeout"}`) },
		"interrupted":   func(p *Pipeline) { *p = withBlockedFact(*p, `{"reason":"interrupted"}`) },
		"end-to-end": func(p *Pipeline) {
			*p = withBlockedFact(*p, `{"reason":"repeated","failure":{"command":"@Notes x","e2e":true}}`)
		},
		"bot":             func(p *Pipeline) { p.Bots = []PipelineBot{{ID: "maker"}} },
		"no blocked gate": func(p *Pipeline) { p.OpenGate = GateNone },
	}
	for name, change := range cases {
		p := base.clone()
		g := *base.GoalMode
		p.GoalMode = &g
		change(&p)
		if got := EngineSwitchTrigger(p, step); got != "" {
			t.Errorf("%s: trigger = %q", name, got)
		}
	}
}

func TestEngineSwitchTriggerReasons(t *testing.T) {
	p := switchable(t)
	for _, reason := range []string{BlockedRepeated, BlockedLimit, BlockedPRFixLimit, BlockedNoProgress} {
		q := withBlockedFact(p, `{"reason":"`+reason+`"}`)
		if got := EngineSwitchTrigger(q, retryStep(q)); got != reason {
			t.Errorf("blocked %s: trigger = %q", reason, got)
		}
	}
	for _, end := range []string{GoalEndNoProgress, GoalEndExhausted} {
		if got := EngineSwitchTrigger(p, GoalStep{Kind: GoalEnd, Reason: end}); got != end {
			t.Errorf("end %s: trigger = %q", end, got)
		}
	}
	for _, end := range []string{GoalEndPRClosed, GoalEndRepeatedQuestion, GoalEndFinished} {
		if got := EngineSwitchTrigger(p, GoalStep{Kind: GoalEnd, Reason: end}); got != "" {
			t.Errorf("end %s: trigger = %q", end, got)
		}
	}
	if !EngineSwitchDue(p, retryStep(p)) {
		t.Error("EngineSwitchDue disagrees with the trigger")
	}
}

func TestSwitchEngineRecordsOnceAndGivesRoom(t *testing.T) {
	p := switchable(t)
	p.GoalMode.Pushes = p.GoalMode.MaxPushes
	p.GoalMode.EmptyRetries = 1
	p.GoalMode.LastRetry = &GoalRetryMark{Failure: "f", Tree: "t"}
	at := t0.Add(2 * time.Hour)
	next := SwitchEngine(p, EngineSwitch{Reason: GoalEndExhausted, From: "claude-code-cli", To: "codex-cli", ToTier: "codex"}, at)
	sw := next.EngineSwitched
	if sw == nil || sw.Stage != StageBuild || !sw.At.Equal(at) || sw.Retries != p.GoalMode.MaxPushes || sw.Command != "make test" || sw.ExitCode != 1 {
		t.Fatalf("switch = %+v", sw)
	}
	if g := next.GoalMode; g.Pushes != g.MaxPushes-EngineSwitchPushes || g.EmptyRetries != 0 || g.LastRetry != nil {
		t.Fatalf("goal mode = %+v", g)
	}
	last := next.Cards[len(next.Cards)-1]
	if last.Kind != CardNotice || last.Title != NoticeEngineSwitched {
		t.Fatalf("last card = %+v", last)
	}
	var payload map[string]any
	_ = json.Unmarshal(last.Payload, &payload)
	if payload["to"] != "codex-cli" || payload["new_conversation"] != true || payload["reason"] != GoalEndExhausted {
		t.Fatalf("payload = %v", payload)
	}
	if !next.EngineActive() {
		t.Fatal("the second engine is not active on the stage it switched for")
	}
	// The original pipeline is untouched, and a second switch is refused.
	if p.EngineSwitched != nil || p.GoalMode.Pushes != p.GoalMode.MaxPushes {
		t.Fatal("SwitchEngine changed its input")
	}
	again := SwitchEngine(next, EngineSwitch{Reason: BlockedRepeated}, at.Add(time.Hour))
	if len(again.Cards) != len(next.Cards) || !again.EngineSwitched.At.Equal(at) {
		t.Fatal("a pipeline switched twice")
	}
	// A budget not yet spent keeps what it spent.
	p.GoalMode.Pushes = 3
	if got := SwitchEngine(p, EngineSwitch{Reason: BlockedRepeated}, at).GoalMode.Pushes; got != 3 {
		t.Fatalf("pushes = %d", got)
	}
}

func TestEngineSwitchStepHoldsWhenTheSecondEngineFailsToo(t *testing.T) {
	p := SwitchEngine(switchable(t), EngineSwitch{Reason: BlockedRepeated, To: "codex-cli"}, t0.Add(time.Minute))
	// The gate the switch was made for: its retry is the second engine's.
	step := retryStep(p)
	if got := EngineSwitchStep(p, step); got.Kind != GoalGate || got.Action != GateRetry {
		t.Fatalf("first retry after the switch = %+v", got)
	}
	// The retry, then the same failure twice more on the second engine.
	p, _, err := Apply(p, Event{Kind: EventGate, Gate: GateBlocked, Action: GateRetry}, t0.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	fail := &Verification{Results: []VerificationResult{{Command: "make test", ExitCode: 1, Excerpt: "boom"}}}
	for turn := 4; turn <= 5; turn++ {
		p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: turn, Blocks: Blocks{Report: &Report{Summary: "done", TasksDone: true}}}, t0.Add(3*time.Minute))
		p, _, _ = Apply(p, Event{Kind: EventVerification, Turn: turn, Verification: fail}, t0.Add(3*time.Minute))
	}
	if p.OpenGate != GateBlocked {
		t.Fatalf("gate = %q", p.OpenGate)
	}
	step = EngineSwitchStep(p, retryStep(p))
	if step.Kind != GoalEnd || step.Reason != GoalEndSecondEngineFailed {
		t.Fatalf("step = %+v", step)
	}
	if EngineSwitchDue(p, retryStep(p)) {
		t.Fatal("a pipeline switches twice")
	}
	c, ok := HoldFor(p, step)
	if !ok || c.Kind != CriticalRepetition || c.Reason != GoalEndSecondEngineFailed || c.Command != "make test" {
		t.Fatalf("hold = %+v, %v", c, ok)
	}
	held := HoldGoal(p, c, t0.Add(4*time.Minute))
	held.GoalMode.EmptyRetries = 2
	if got := ReleaseCritical(held, t0.Add(5*time.Minute)); got.GoalMode.EmptyRetries != 0 || got.Critical != nil {
		t.Fatalf("release = %+v", got.GoalMode)
	}
}

func TestEngineSwitchStepLeavesOtherPipelinesAlone(t *testing.T) {
	p := switchable(t)
	step := retryStep(p)
	if got := EngineSwitchStep(p, step); got != step {
		t.Fatalf("a pipeline that never switched: %+v", got)
	}
}

func TestOriginalEngineTakesTheNextStageBack(t *testing.T) {
	p := SwitchEngine(switchable(t), EngineSwitch{Reason: BlockedRepeated}, t0.Add(time.Minute))
	next := p.clone()
	next.Current = StageReview
	if next.EngineActive() || EngineHandoff(next) != "" {
		t.Fatal("the second engine works past the stage it switched for")
	}
	if (Pipeline{}).EngineActive() {
		t.Fatal("a pipeline that never switched is on a second engine")
	}
}

func TestEngineHandoffCarriesTheFacts(t *testing.T) {
	p := switchable(t)
	p.Plan.Verify = []string{"make test"}
	p.Plan.Tasks = []PlanTask{{Title: "Fix the parser", Done: "tests pass"}}
	p = SwitchEngine(p, EngineSwitch{Reason: BlockedRepeated, To: "codex-cli"}, t0.Add(time.Minute))
	got := EngineHandoff(p)
	for _, want := range []string{
		"<focus-engine-switch>", "new conversation", "the same failure came back",
		p.Plan.Goal, "Fix the parser", "done when: tests pass", "- make test",
		"command: make test (exit 1)", "boom", "</focus-engine-switch>",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("handoff misses %q:\n%s", want, got)
		}
	}
	if strings.Count(got, "<focus-engine-switch>") != 1 {
		t.Fatal("handoff block repeated")
	}
}

func TestEngineSwitchReasonText(t *testing.T) {
	for reason, want := range map[string]string{
		BlockedLimit: "limit", BlockedPRFixLimit: "limit", BlockedNoProgress: "changed nothing",
		GoalEndExhausted: "budget", "other": "other",
	} {
		if got := engineSwitchReasonText(reason); !strings.Contains(got, want) {
			t.Errorf("%s: %q", reason, got)
		}
	}
	if got := clipTail("abcdef", 3); got != "…def" {
		t.Fatalf("clipTail = %q", got)
	}
}

func TestEngineSwitchFieldsAreLeftOutWithoutTheOptIn(t *testing.T) {
	raw, err := json.Marshal(blockedInGoal(t))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "second_engine") || strings.Contains(string(raw), "engine_switched") {
		t.Fatalf("fields written without the opt-in: %s", raw)
	}
}

func TestTemplateEvidenceRecordsTheSwitchLast(t *testing.T) {
	p := SwitchEngine(switchable(t), EngineSwitch{Reason: BlockedRepeated, From: "claude-code-cli", To: "codex-cli", ToTier: "codex"}, t0.Add(time.Minute))
	p, _, _ = Apply(p, Event{Kind: EventStop}, t0.Add(2*time.Minute))
	ev, ok := CollectTemplateEvidence(p)
	if !ok || len(ev.Items) == 0 {
		t.Fatalf("evidence = %+v, %v", ev, ok)
	}
	last := ev.Items[len(ev.Items)-1]
	if last.Kind != TemplateEvidenceEngineSwitch || last.Reason != BlockedRepeated || last.Command != "make test" || last.Title != "claude-code-cli → codex-cli (codex)" {
		t.Fatalf("last item = %+v", last)
	}
	for _, sw := range []EngineSwitch{{Fresh: true}, {To: "codex-cli"}} {
		if engineSwitchLabel(sw) == "" {
			t.Errorf("no label for %+v", sw)
		}
	}
}

package focuspipeline

import (
	"encoding/json"
	"strings"
	"testing"
)

const browserGoal = "@Browser http://127.0.0.1:5199/ the list shows three items"

func TestCleanE2EWindow(t *testing.T) {
	for raw, want := range map[string]string{"": "", "incognito": "", " Regular ": E2EWindowRegular} {
		if got, ok := CleanE2EWindow(raw); !ok || got != want {
			t.Fatalf("CleanE2EWindow(%q) = %q, %v", raw, got, ok)
		}
	}
	if _, ok := CleanE2EWindow("private"); ok {
		t.Fatal("an unknown window was accepted")
	}
}

func TestRegularE2EWindowNeedsDelegatedChecks(t *testing.T) {
	p := Pipeline{E2E: true, E2EChecker: CheckerAside, E2EWindow: E2EWindowRegular}
	if !p.RegularE2EWindow() {
		t.Fatal("regular window not reported")
	}
	p.E2EChecker = ""
	if p.RegularE2EWindow() {
		t.Fatal("regular window without a delegated checker")
	}
	data, err := json.Marshal(Pipeline{})
	if err != nil || strings.Contains(string(data), "e2e_window") {
		t.Fatalf("an empty window is written: %s, %v", data, err)
	}
}

// inDelegatedReview is a pipeline with delegated checks, in review after a
// review turn with no findings: verification is owed.
func inDelegatedReview(t *testing.T) Pipeline {
	t.Helper()
	plan := testPlan(StagePlan, StageBuild, StagePR) // leaves review out
	plan.E2E = []string{browserGoal}
	fresh := New("s1", "goal", t0)
	fresh.E2E, fresh.E2EChecker = true, CheckerAside
	p, _, err := Apply(fresh, Event{Kind: EventTurnCompleted, Turn: 1, Blocks: Blocks{Plan: plan}}, t0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(stageIDs(p.Plan.Stages), ","), "review") {
		t.Fatalf("a plan with delegated checks dropped its review stage: %v", p.Plan.Stages)
	}
	if p, _, err = Apply(p, Event{Kind: EventGate, Gate: GatePlan, Action: GateApprove}, t0); err != nil {
		t.Fatal(err)
	}
	p, _ = turn(p, t, &Report{Summary: "built", TasksDone: true})
	p, _ = verify(p, t, passed())
	p, act := reviewTurn(t, p, []Finding{})
	if p.Current != StageReview || act.Kind != ActionRunVerification {
		t.Fatalf("not verifying in review: %s %+v", p.Current, act)
	}
	return p
}

func stageIDs(ids []StageID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = string(id)
	}
	return out
}

func e2eResult(r VerificationResult) *Verification {
	r.Command, r.E2E = browserGoal, true
	return &Verification{Passed: r.Passed, Results: []VerificationResult{{Command: "make test", Passed: true}, r}}
}

func TestDelegatedFailBecomesAFinding(t *testing.T) {
	p := inDelegatedReview(t)
	p, act := verify(p, t, e2eResult(VerificationResult{ExitCode: -1, Checker: CheckerAside, Reason: "home: expected three items, saw none", Excerpt: "Steps:\nopened the page"}))
	cards := findingCards(p)
	if len(cards) != 1 || p.OpenGate != GateTriage || act.Kind != ActionNone {
		t.Fatalf("cards = %+v gate = %s act = %+v", cards, p.OpenGate, act)
	}
	var f Finding
	_ = json.Unmarshal(cards[0].Payload, &f)
	if f.Source != FindingSourceE2E || f.Severity != "high" || cards[0].Title != E2EFindingTitlePrefix+browserGoal ||
		!strings.Contains(f.Scenario, "expected three items") || !strings.Contains(f.Scenario, "opened the page") {
		t.Fatalf("finding = %+v title = %q", f, cards[0].Title)
	}
	if strings.Contains(string(cards[0].Payload), "VERDICT") {
		t.Fatal("unexpected verdict text")
	}
	// Fixing it sends the fix turn with the checker's report.
	p, act = decide(t, p, cards[0].ID, DecisionFix)
	if act.Kind != ActionSendTurn || !strings.Contains(act.Prompt, "expected three items") || !p.Review.Fixing {
		t.Fatalf("fix act = %+v", act)
	}
	// The fix passes: a new review round.
	p, _ = turn(p, t, &Report{Summary: "fixed"})
	p, act = verify(p, t, e2eResult(VerificationResult{Passed: true, Checker: CheckerAside, Excerpt: "Steps:\nclicked\nAnswer:\nVERDICT: PASS"}))
	if act.Kind != ActionSendTurn || stageOf(p, StageReview).Iteration != 2 {
		t.Fatalf("after the fix: %+v", act)
	}
	last := p.Cards[len(p.Cards)-2] // the card after it says no script was left
	if last.Title != NoticeE2EPassed || !strings.Contains(string(last.Payload), `"checker":"aside"`) || !strings.Contains(string(last.Payload), "clicked") {
		t.Fatalf("passed notice = %+v %s", last, last.Payload)
	}
}

func TestDelegatedDismissedFailDoesNotHoldTheStage(t *testing.T) {
	p := inDelegatedReview(t)
	fail := e2eResult(VerificationResult{ExitCode: -1, Checker: CheckerAside, Reason: "looks off"})
	p, _ = verify(p, t, fail)
	p, act := decide(t, p, findingCards(p)[0].ID, DecisionDismiss)
	if act.Kind != ActionRunVerification {
		t.Fatalf("dismiss: %+v", act)
	}
	p, act = verify(p, t, fail)
	if act.Kind != ActionSendTurn || p.CurrentKind() != StagePR {
		t.Fatalf("a dismissed check held the stage: %s %+v", p.Current, act)
	}
}

func TestDelegatedFailsBeyondTheLimitBlock(t *testing.T) {
	p := inDelegatedReview(t)
	fail := e2eResult(VerificationResult{ExitCode: -1, Checker: CheckerAside, Reason: "nope"})
	for i := 0; i < 2; i++ {
		p, _ = verify(p, t, fail)
		p, _ = decide(t, p, findingCards(p)[len(findingCards(p))-1].ID, DecisionFix)
		p, _ = turn(p, t, &Report{Summary: "fixed"})
	}
	p, _ = verify(p, t, fail)
	if p.OpenGate != GateBlocked || p.openBlockedFact().Reason != BlockedLimit {
		t.Fatalf("gate = %s fact = %+v", p.OpenGate, p.openBlockedFact())
	}
	// Goal mode retries it, as any other repeated failure; it is not the
	// computer_use goals' end.
	p = StartGoal(p, 20, t0)
	if step := NextGoalStep(p, t0); step.Kind != GoalGate || step.Action != GateRetry {
		t.Fatalf("goal step = %+v", step)
	}
}

func TestDelegatedNoVerdictStops(t *testing.T) {
	incomplete := e2eResult(VerificationResult{ExitCode: -1, Incomplete: true, Checker: CheckerClaudeChrome, Reason: "the checker stopped on an error: Error 429, 3 times"})
	p, act := verify(inDelegatedReview(t), t, incomplete)
	fact := p.openBlockedFact()
	if p.OpenGate != GateBlocked || fact.Reason != BlockedCheckerIncomplete || !fact.Verify || act.Kind != ActionNone || len(findingCards(p)) != 0 {
		t.Fatalf("gate = %s fact = %+v act = %+v", p.OpenGate, fact, act)
	}

	t.Run("retry checks again", func(t *testing.T) {
		_, act, err := Apply(p, Event{Kind: EventGate, Gate: GateBlocked, Action: GateRetry}, t0)
		if err != nil || act.Kind != ActionRunVerification {
			t.Fatalf("act = %+v err = %v", act, err)
		}
	})
	t.Run("skip goes on and never runs them again here", func(t *testing.T) {
		next, act, err := Apply(p, Event{Kind: EventGate, Gate: GateBlocked, Action: GateSkipCheck}, t0)
		if err != nil || act.Kind != ActionSendTurn || next.CurrentKind() != StagePR {
			t.Fatalf("act = %+v err = %v stage = %s", act, err, next.Current)
		}
		if len(next.E2ESkipped) != 1 || next.E2ESkipped[0] != StageReview {
			t.Fatalf("skipped = %v", next.E2ESkipped)
		}
	})
	t.Run("skip is only for a check without a verdict", func(t *testing.T) {
		q, _ := verify(inReview(t), t, failed("make test", "x"))
		q, _ = turn(q, t, &Report{Summary: "fixed"})
		q, _ = verify(q, t, failed("make test", "x"))
		if _, _, err := Apply(q, Event{Kind: EventGate, Gate: GateBlocked, Action: GateSkipCheck}, t0); err == nil {
			t.Fatal("skip_check on another blocked gate was accepted")
		}
		if _, _, err := Apply(inReview(t), Event{Kind: EventGate, Gate: GatePlan, Action: GateSkipCheck}, t0); err == nil {
			t.Fatal("skip_check outside the blocked gate was accepted")
		}
	})
	t.Run("goal mode holds at C6", func(t *testing.T) {
		g := StartGoal(p, 20, t0)
		step := NextGoalStep(g, t0)
		if step.Kind != GoalEnd || step.Reason != GoalEndCheckerIncomplete {
			t.Fatalf("step = %+v", step)
		}
		c := CriticalOf(g, step.Reason)
		if c == nil || c.Kind != CriticalChecker || strings.Join(c.Actions, ",") != "retry,skip_check,stop" || !strings.Contains(c.Detail, "Error 429") {
			t.Fatalf("critical = %+v", c)
		}
		text := CriticalTextOf(*c, "Fix the list")
		if !strings.Contains(text.EN.Why, "No checker") || !strings.Contains(text.KO.Buttons(), "검사 없이 계속") {
			t.Fatalf("text = %+v", text)
		}
		if EngineSwitchDue(g, step) {
			t.Fatal("a check with no verdict switched engines")
		}
	})
}

func TestComputerUseGoalFailureStillEndsGoalMode(t *testing.T) {
	p := inReview(t)
	p, _ = reviewTurn(t, p, []Finding{})
	fail := &Verification{Results: []VerificationResult{{Command: "make test", Passed: true}, {Command: "@App check", E2E: true, ExitCode: -1, Excerpt: "stuck"}}}
	for i := 0; i < 3 && p.OpenGate != GateBlocked; i++ {
		p, _ = verify(p, t, fail)
		if p.OpenGate != GateBlocked {
			p, _ = turn(p, t, &Report{Summary: "fixed"})
		}
	}
	if len(findingCards(p)) != 0 {
		t.Fatal("a computer_use goal became a finding")
	}
	if step := NextGoalStep(StartGoal(p, 20, t0), t0); step.Reason != GoalEndE2EFailed {
		t.Fatalf("step = %+v", step)
	}
}

func TestDelegatedGuidance(t *testing.T) {
	fresh := New("s1", "goal", t0)
	fresh.E2E, fresh.E2EChecker = true, CheckerAside
	g := Guidance(fresh)
	if !strings.Contains(g, "@Browser <URL> <goal>") || !strings.Contains(g, "private window") || strings.Contains(g, "computer_use") {
		t.Fatalf("plan guidance:\n%s", g)
	}
	p := inDelegatedReview(t)
	if g := Guidance(p); !strings.Contains(g, "fix the app, not the check") {
		t.Fatalf("review guidance:\n%s", g)
	}
}

func TestTemplateTakesDelegatedChecks(t *testing.T) {
	for _, tc := range []struct {
		id   string
		want bool
	}{{DevTemplateID, true}, {"webapp", true}, {"writing", false}} {
		tpl, ok := FindTemplate(t.TempDir(), tc.id)
		if !ok {
			t.Fatalf("no template %s", tc.id)
		}
		if got := TemplateTakesDelegatedChecks(tpl); got != tc.want {
			t.Fatalf("%s: %v", tc.id, got)
		}
	}
}

func TestDelegatedEvidence(t *testing.T) {
	p := inDelegatedReview(t)
	p, _ = verify(p, t, e2eResult(VerificationResult{ExitCode: -1, Checker: CheckerAside, Reason: "nope"}))
	p, _ = decide(t, p, findingCards(p)[0].ID, DecisionFix)
	p, _ = turn(p, t, &Report{Summary: "fixed"})
	p, _ = verify(p, t, e2eResult(VerificationResult{ExitCode: -1, Incomplete: true, Checker: CheckerAside, Reason: "timeout"}))
	p, _, _ = Apply(p, Event{Kind: EventGate, Gate: GateBlocked, Action: GateStop}, t0)
	ev, ok := CollectTemplateEvidence(p)
	if !ok {
		t.Fatal("no evidence for a stopped pipeline")
	}
	n := len(ev.Items)
	if n < 2 || ev.Items[n-2].Kind != TemplateEvidenceE2EFinding || ev.Items[n-2].Title != browserGoal || ev.Items[n-1].Kind != TemplateEvidenceE2ENoVerdict {
		t.Fatalf("items = %+v", ev.Items)
	}
	for _, it := range ev.Items[:n-2] {
		if it.Kind == TemplateEvidenceVerifyFailure && it.Command == browserGoal {
			t.Fatalf("a check with no verdict counted as a failed check: %+v", it)
		}
	}
}

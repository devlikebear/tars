package focuspipeline

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// goalBuilding is a pipeline in goal mode whose build stage is running.
func goalBuilding(t *testing.T, stages ...StageID) Pipeline {
	t.Helper()
	p := StartGoal(planned(t, stages...), 0, t0)
	p, _, err := Apply(p, Event{Kind: EventGate, Gate: GatePlan, Action: GateApprove}, t0)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

var later = t0.Add(time.Hour)

func TestStartAndEndGoal(t *testing.T) {
	p := StartGoal(New("s1", "g", t0), 0, t0)
	if !p.GoalActive() || p.GoalMode.MaxPushes != DefaultGoalPushes || p.GoalMode.Pushes != 0 {
		t.Fatalf("goal = %+v", p.GoalMode)
	}
	if got := StartGoal(p, MaxGoalPushes+50, t0).GoalMode.MaxPushes; got != MaxGoalPushes {
		t.Fatalf("max pushes = %d", got)
	}
	p = GoalPermission(p, "manual", t0)
	if !p.GoalMode.PermissionSet || p.GoalMode.RestorePermission != "manual" {
		t.Fatalf("goal = %+v", p.GoalMode)
	}
	// A new budget while on keeps what the session's mode was.
	if again := StartGoal(p, 5, t0); !again.GoalMode.PermissionSet || again.GoalMode.RestorePermission != "manual" || again.GoalMode.MaxPushes != 5 {
		t.Fatalf("restarted goal = %+v", again.GoalMode)
	}
	if plain := GoalPermission(New("s1", "g", t0), "manual", t0); plain.GoalMode != nil {
		t.Fatalf("goal permission on a pipeline without goal mode: %+v", plain.GoalMode)
	}

	ended, ok := EndGoal(p, GoalEndExhausted, later)
	if !ok || ended.GoalActive() || ended.GoalMode.EndReason != GoalEndExhausted || ended.GoalMode.EndedAt == nil || ended.GoalMode.PermissionSet {
		t.Fatalf("ended = %+v", ended.GoalMode)
	}
	if last := ended.Cards[len(ended.Cards)-1]; last.Kind != CardNotice || last.Title != NoticeGoalEnded {
		t.Fatalf("last card = %+v", last)
	}
	if p.GoalMode.EndedAt != nil || !p.GoalActive() {
		t.Fatal("EndGoal changed its input")
	}
	if quiet, _ := EndGoal(p, GoalEndFinished, later); len(quiet.Cards) != len(p.Cards) {
		t.Fatal("a finished goal left a notice")
	}
	if _, ok := EndGoal(ended, GoalEndDisabled, later); ok {
		t.Fatal("ended a goal that was not on")
	}
	// Turned on again after it ended: nothing of the old permission record.
	if again := StartGoal(ended, 0, later); again.GoalMode.PermissionSet || again.GoalMode.EndReason != "" {
		t.Fatalf("goal after an end = %+v", again.GoalMode)
	}
	if step := NextGoalStep(ended, later); step.Kind != GoalWait {
		t.Fatalf("step without goal mode = %+v", step)
	}
}

func TestNextGoalStepApprovesGates(t *testing.T) {
	p := StartGoal(planned(t, StagePlan, StageBuild, StagePR, StageMerge), 0, t0)
	step := NextGoalStep(p, t0)
	if step.Kind != GoalGate || step.Gate != GatePlan || step.Action != GateApprove || step.Push || step.CardID == "" {
		t.Fatalf("plan gate step = %+v", step)
	}
	p = GoalApplied(p, step, t0)
	if p.GoalMode.Decisions != 1 || p.GoalMode.Pushes != 0 {
		t.Fatalf("goal = %+v", p.GoalMode)
	}

	// G3: the PR draft.
	p, _, _ = Apply(p, Event{Kind: EventGate, Gate: GatePlan, Action: GateApprove}, t0)
	p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: 2, Blocks: Blocks{Report: &Report{Summary: "done", TasksDone: true}}}, t0)
	p, _, _ = Apply(p, Event{Kind: EventVerification, Turn: 2, Verification: &Verification{Passed: true}}, t0)
	p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: 3, Blocks: Blocks{PR: &PRDraft{Title: "feat: x"}, Report: &Report{Summary: "draft"}}}, t0)
	if step = NextGoalStep(p, t0); step.Kind != GoalGate || step.Gate != GatePR || step.Action != GateApprove {
		t.Fatalf("pr gate step = %+v", step)
	}
	// Approved: the open turn is owed, and after it the probe is awaited.
	p, _, _ = Apply(p, Event{Kind: EventGate, Gate: GatePR, Action: GateApprove}, t0)
	if step = NextGoalStep(p, t0.Add(time.Second)); step.Kind != GoalWait {
		t.Fatalf("step right after an approval = %+v", step)
	}
	p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: 4, Blocks: Blocks{Report: &Report{Summary: "opened"}}}, t0)
	if step = NextGoalStep(p, later); step.Kind != GoalWait {
		t.Fatalf("step while the PR is awaited = %+v", step)
	}

	// G4 opens on a green probe; goal mode approves it.
	probe := PRProbe{Status: ProbeFound, Number: 7, State: PRStateOpen, HeadOID: "abc", Checks: []PRCheck{{Name: "ci", State: CheckPass}}}
	p, _, err := Apply(p, Event{Kind: EventPRProbe, Probe: &probe}, t0)
	if err != nil || p.OpenGate != GateMerge {
		t.Fatalf("probe: %v gate=%q current=%s", err, p.OpenGate, p.Current)
	}
	if step = NextGoalStep(p, t0); step.Kind != GoalGate || step.Gate != GateMerge || step.Action != GateApprove {
		t.Fatalf("merge gate step = %+v", step)
	}
	p, _, _ = Apply(p, Event{Kind: EventGate, Gate: GateMerge, Action: GateApprove, CardID: step.CardID}, t0)
	p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: 5, Blocks: Blocks{Report: &Report{Summary: "merged"}}}, t0)
	merged := PRProbe{Status: ProbeFound, Number: 7, State: PRStateMerged, HeadOID: "abc"}
	p, _, _ = Apply(p, Event{Kind: EventPRProbe, Probe: &merged}, t0)
	if step = NextGoalStep(p, later); step.Kind != GoalEnd || step.Reason != GoalEndFinished {
		t.Fatalf("step on a finished pipeline = %+v (finished=%v)", step, Finished(p))
	}
}

// TestNextGoalStepRunsReleaseStage is TestNextGoalStepApprovesGates' plan
// but of a template with a stage after merge: the merge that ended
// goal mode there instead hands off to it, and only its own turn finishes
// the pipeline.
func TestNextGoalStepRunsReleaseStage(t *testing.T) {
	p := StartGoal(plannedFrom(t, shipTemplate(), StagePlan, StageBuild, StagePR, StageMerge, shipStage), 0, t0)
	p, _, _ = Apply(p, Event{Kind: EventGate, Gate: GatePlan, Action: GateApprove}, t0)
	p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: 2, Blocks: Blocks{Report: &Report{Summary: "done", TasksDone: true}}}, t0)
	p, _, _ = Apply(p, Event{Kind: EventVerification, Turn: 2, Verification: &Verification{Passed: true}}, t0)
	p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: 3, Blocks: Blocks{PR: &PRDraft{Title: "feat: x"}, Report: &Report{Summary: "draft"}}}, t0)
	p, _, _ = Apply(p, Event{Kind: EventGate, Gate: GatePR, Action: GateApprove}, t0)
	p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: 4, Blocks: Blocks{Report: &Report{Summary: "opened"}}}, t0)
	probe := PRProbe{Status: ProbeFound, Number: 7, State: PRStateOpen, HeadOID: "abc", Checks: []PRCheck{{Name: "ci", State: CheckPass}}}
	p, _, err := Apply(p, Event{Kind: EventPRProbe, Probe: &probe}, t0)
	if err != nil || p.OpenGate != GateMerge {
		t.Fatalf("probe: %v gate=%q", err, p.OpenGate)
	}
	step := NextGoalStep(p, t0)
	p, _, _ = Apply(p, Event{Kind: EventGate, Gate: GateMerge, Action: GateApprove, CardID: step.CardID}, t0)
	p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: 5, Blocks: Blocks{Report: &Report{Summary: "merged"}}}, t0)

	merged := PRProbe{Status: ProbeFound, Number: 7, State: PRStateMerged, HeadOID: "abc"}
	p, act, err := Apply(p, Event{Kind: EventPRProbe, Probe: &merged}, t0)
	if err != nil || Finished(p) || p.Current != shipStage || !p.Active() ||
		act.Kind != ActionSendTurn || !strings.Contains(act.Prompt, "release stage") {
		t.Fatalf("merge should hand off to release: current=%s finished=%v act=%+v", p.Current, Finished(p), act)
	}
	if p.PendingTurn != act.Prompt {
		t.Fatalf("release turn not owed: pending=%q", p.PendingTurn)
	}
	if step := NextGoalStep(p, t0); step.Kind == GoalEnd {
		t.Fatalf("goal mode ended before the release stage ran: %+v", step)
	}

	// The release stage runs like any other build stage.
	p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: 6, Blocks: Blocks{Report: &Report{Summary: "released", TasksDone: true}}}, t0)
	p, _, _ = Apply(p, Event{Kind: EventVerification, Turn: 6, Verification: &Verification{Passed: true}}, t0)
	if !Finished(p) || !Releasable(p) {
		t.Fatalf("release stage should finish the pipeline: finished=%v releasable=%v", Finished(p), Releasable(p))
	}
	if step := NextGoalStep(p, later); step.Kind != GoalEnd || step.Reason != GoalEndFinished {
		t.Fatalf("step after release = %+v", step)
	}
}

func TestNextGoalStepTriagesBySeverity(t *testing.T) {
	p := goalBuilding(t, StagePlan, StageBuild, StageReview)
	p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: 2, Blocks: Blocks{Report: &Report{Summary: "done", TasksDone: true}}}, t0)
	p, _, _ = Apply(p, Event{Kind: EventVerification, Turn: 2, Verification: &Verification{Passed: true}}, t0)
	p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: 3, Blocks: Blocks{Findings: []Finding{
		{ID: "f1", Severity: "high", File: "a.go", Line: 1, Title: "crash"},
		{ID: "f2", Severity: " Low ", File: "a.go", Line: 2, Title: "nit"},
		{ID: "f3", File: "a.go", Line: 3, Title: "unlabelled"},
	}}}, t0)
	if p.OpenGate != GateTriage {
		t.Fatalf("gate = %q", p.OpenGate)
	}
	var decisions []string
	var act Action
	for range 3 {
		step := NextGoalStep(p, t0)
		if step.Kind != GoalCard {
			t.Fatalf("triage step = %+v", step)
		}
		decisions = append(decisions, step.Decision)
		var err error
		if p, act, err = SetCardState(p, step.CardID, CardDecided, step.Decision, t0); err != nil {
			t.Fatal(err)
		}
	}
	// Round 1 of 2: a low finding is fixed like the others.
	if strings.Join(decisions, ",") != "fix,fix,fix" {
		t.Fatalf("decisions = %v", decisions)
	}
	if act.Kind != ActionSendTurn || !strings.Contains(act.Prompt, "crash") || !strings.Contains(act.Prompt, "nit") || p.OpenGate != GateNone {
		t.Fatalf("after triage: %+v gate=%q", act, p.OpenGate)
	}
}

// goalReviewRound is a goal-mode pipeline whose review stage (loop limit
// limit, 0 = the default) has its round-th triage open over findings.
func goalReviewRound(t *testing.T, limit, round int, findings []Finding) Pipeline {
	t.Helper()
	plan := testPlan(StagePlan, StageBuild, StageReview)
	if limit > 0 {
		plan.Limits["review"] = limit
	}
	p, _, err := Apply(New("s1", "goal", t0), Event{Kind: EventTurnCompleted, Turn: 1, Blocks: Blocks{Plan: plan}}, t0)
	if err != nil {
		t.Fatal(err)
	}
	p = StartGoal(p, 0, t0)
	p, _, _ = Apply(p, Event{Kind: EventGate, Gate: GatePlan, Action: GateApprove}, t0)
	p, _ = turn(p, t, &Report{Summary: "done", TasksDone: true})
	p, _ = verify(p, t, passed())
	for r := 1; r < round; r++ {
		p, _ = reviewTurn(t, p, []Finding{{Severity: "high", Title: fmt.Sprintf("round %d", r), File: "a.go", Line: r}})
		p, _ = decide(t, p, p.Review.Triage[0], DecisionFix)
		p, _ = turn(p, t, &Report{Summary: "fixed"})
		p, _ = verify(p, t, passed())
	}
	p, _ = reviewTurn(t, p, findings)
	if p.OpenGate != GateTriage {
		t.Fatalf("gate = %q", p.OpenGate)
	}
	if s, _ := p.Stage(StageReview); s.Iteration != round {
		t.Fatalf("iteration = %d, want %d", s.Iteration, round)
	}
	return p
}

// Goal mode fixes a low finding while the review has a fix round left and
// dismisses it only in the last allowed round; other severities are fixed
// in every round.
func TestNextGoalStepLowFindingByRound(t *testing.T) {
	for _, tc := range []struct {
		name         string
		limit, round int
		severity     string
		want         string
	}{
		{"low round 1 of 2", 0, 1, "low", DecisionFix},
		{"low round 2 of 2", 0, 2, "low", DecisionDismiss},
		{"low round 1 of 1", 1, 1, "low", DecisionDismiss},
		{"low round 2 of 3", 3, 2, "LOW", DecisionFix},
		{"medium round 1", 0, 1, "medium", DecisionFix},
		{"medium last round", 0, 2, "medium", DecisionFix},
		{"high round 1", 0, 1, "high", DecisionFix},
		{"high last round", 0, 2, "high", DecisionFix},
		{"unlabelled last round", 0, 2, "", DecisionFix},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := goalReviewRound(t, tc.limit, tc.round, []Finding{{Severity: tc.severity, Title: "it", File: "b.go", Line: 9}})
			step := NextGoalStep(p, t0)
			if step.Kind != GoalCard || step.Decision != tc.want {
				t.Fatalf("step = %+v, want %s", step, tc.want)
			}
		})
	}
}

// In the last round a low finding is dismissed only when nothing else in
// the triage is fixed: a fix turn that goes out anyway takes it along.
func TestNextGoalStepLastRoundLowRidesAlongAFix(t *testing.T) {
	decideAll := func(p Pipeline) []string {
		t.Helper()
		var got []string
		for range len(p.Review.Triage) {
			step := NextGoalStep(p, t0)
			if step.Kind != GoalCard {
				t.Fatalf("step = %+v", step)
			}
			got = append(got, step.Decision)
			var err error
			if p, _, err = SetCardStateBy(p, step.CardID, CardDecided, step.Decision, AnswerGoal, t0); err != nil {
				t.Fatal(err)
			}
		}
		return got
	}
	for _, tc := range []struct {
		name       string
		severities []string
		want       string
	}{
		{"high then low", []string{"high", "low"}, "fix,fix"},
		{"low then high", []string{"low", "high"}, "fix,fix"},
		{"low then unlabelled", []string{"low", ""}, "fix,fix"},
		{"two lows", []string{"low", "low"}, "dismiss,dismiss"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var findings []Finding
			for i, sev := range tc.severities {
				findings = append(findings, Finding{Severity: sev, Title: fmt.Sprintf("f%d", i), File: "b.go", Line: i + 1})
			}
			p := goalReviewRound(t, 0, 2, findings)
			if got := strings.Join(decideAll(p), ","); got != tc.want {
				t.Fatalf("decisions = %s, want %s", got, tc.want)
			}
		})
	}
	// A low finding a person already decided to fix sends a fix turn too.
	p := goalReviewRound(t, 0, 2, []Finding{{Severity: "low", Title: "a"}, {Severity: "low", Title: "b"}})
	p, _, err := SetCardStateBy(p, p.Review.Triage[0], CardDecided, DecisionFix, AnswerDesk, t0)
	if err != nil {
		t.Fatal(err)
	}
	if step := NextGoalStep(p, t0); step.Kind != GoalCard || step.Decision != DecisionFix {
		t.Fatalf("step = %+v", step)
	}
}

// Every finding goal mode dismissed is listed; a desk dismissal and a
// reversed one are not.
func TestGoalDismissedFindings(t *testing.T) {
	p := goalReviewRound(t, 0, 2, []Finding{
		{Severity: "low", Title: "nit one", File: "b.go", Line: 1},
		{Severity: "low", Title: "nit two", File: "b.go", Line: 2},
		{Severity: "high", Title: "crash", File: "b.go", Line: 3},
	})
	if got := GoalDismissedFindings(p); len(got) != 0 {
		t.Fatalf("before triage = %+v", got)
	}
	ids := append([]string(nil), p.Review.Triage...)
	var err error
	p, _, err = SetCardStateBy(p, ids[0], CardDecided, DecisionDismiss, AnswerGoal, t0)
	if err != nil {
		t.Fatal(err)
	}
	p, _, err = SetCardStateBy(p, ids[1], CardDecided, DecisionDismiss, AnswerDesk, t0)
	if err != nil {
		t.Fatal(err)
	}
	p, _, err = SetCardStateBy(p, ids[2], CardDecided, DecisionFix, AnswerGoal, t0)
	if err != nil {
		t.Fatal(err)
	}
	got := GoalDismissedFindings(p)
	if len(got) != 1 || got[0].ID != ids[0] {
		t.Fatalf("goal dismissed = %+v", got)
	}
	// G4 counts them across stages: these were review findings.
	if s := p.mergeSummary(); s.GoalDismissed != 1 || s.Dismissed != 0 {
		t.Fatalf("merge summary = %+v", s)
	}
	if raw, _ := json.Marshal(planned(t, StagePlan).mergeSummary()); strings.Contains(string(raw), "goal_dismissed") {
		t.Fatalf("summary without goal mode = %s", raw)
	}
	reversed := p
	reversed.Cards = append([]Card(nil), p.Cards...)
	for i := range reversed.Cards {
		if reversed.Cards[i].ID == ids[0] {
			reversed.Cards[i].ReversedBy, reversed.Cards[i].ReversedAt = AnswerDesk, &t0
		}
	}
	if got := GoalDismissedFindings(reversed); len(got) != 0 {
		t.Fatalf("reversed still listed: %+v", got)
	}
}

func TestNextGoalStepAnswersDecisions(t *testing.T) {
	p := goalBuilding(t, StagePlan, StageBuild)
	p, act, _ := Apply(p, Event{Kind: EventTurnCompleted, Turn: 2, Blocks: Blocks{Report: &Report{
		Summary: "which one", Decisions: []Decision{{ID: "d1", Question: "A or B?", Options: []string{"A", "B"}}},
	}}}, t0)
	if act.Kind != ActionNone {
		t.Fatalf("a decision did not pause the loop: %+v", act)
	}
	step := NextGoalStep(p, t0)
	if step.Kind != GoalCard || step.Decision != GoalDecisionAnswer {
		t.Fatalf("decision step = %+v", step)
	}
	p, act, err := SetCardState(p, step.CardID, CardDecided, step.Decision, t0)
	if err != nil || act.Kind != ActionSendTurn || !strings.Contains(act.Prompt, "Decide yourself") || !strings.Contains(act.Prompt, "do not list it again") {
		t.Fatalf("answer: %v %+v", err, act)
	}
	if g := Guidance(p); !strings.Contains(g, "Goal mode: nobody is watching") {
		t.Fatalf("guidance in goal mode:\n%s", g)
	}
	off, _ := EndGoal(p, GoalEndDisabled, t0)
	if g := Guidance(off); strings.Contains(g, "Goal mode") {
		t.Fatalf("guidance after goal mode ended:\n%s", g)
	}
}

func TestNextGoalStepFixesPRFindings(t *testing.T) {
	p := goalBuilding(t, StagePlan, StageBuild, StagePR, StagePRReview, StageMerge)
	p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: 2, Blocks: Blocks{Report: &Report{Summary: "done", TasksDone: true}}}, t0)
	p, _, _ = Apply(p, Event{Kind: EventVerification, Turn: 2, Verification: &Verification{Passed: true}}, t0)
	p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: 3, Blocks: Blocks{PR: &PRDraft{Title: "feat: x"}}}, t0)
	p, _, _ = Apply(p, Event{Kind: EventGate, Gate: GatePR, Action: GateApprove}, t0)
	p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: 4, Blocks: Blocks{Report: &Report{Summary: "opened"}}}, t0)
	failing := PRProbe{Status: ProbeFound, Number: 7, State: PRStateOpen, HeadOID: "abc", Checks: []PRCheck{{Name: "ci", State: CheckFail}}}
	p, _, err := Apply(p, Event{Kind: EventPRProbe, Probe: &failing}, t0)
	if err != nil || p.Current != StagePRReview {
		t.Fatalf("probe: %v current=%s", err, p.Current)
	}
	step := NextGoalStep(p, t0)
	if step.Kind != GoalCard || step.Decision != FindingFix {
		t.Fatalf("pr finding step = %+v", step)
	}
	p, act, err := SetCardState(p, step.CardID, CardDecided, step.Decision, t0)
	if err != nil || act.Kind != ActionSendTurn || p.PRWait != PRWaitFix {
		t.Fatalf("fix: %v %+v wait=%q", err, act, p.PRWait)
	}
	if step = NextGoalStep(p, t0.Add(time.Second)); step.Kind != GoalWait {
		t.Fatalf("step while the fix turn is owed = %+v", step)
	}
}

// TestNextGoalStepFixesMergeConflict is requirement 4 (#1253): a merge
// conflict finding is fixed by the existing pr_review branch, with no new
// GoalStep kind or branch in goal.go.
func TestNextGoalStepFixesMergeConflict(t *testing.T) {
	p := goalBuilding(t, StagePlan, StageBuild, StagePR, StagePRReview, StageMerge)
	p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: 2, Blocks: Blocks{Report: &Report{Summary: "done", TasksDone: true}}}, t0)
	p, _, _ = Apply(p, Event{Kind: EventVerification, Turn: 2, Verification: &Verification{Passed: true}}, t0)
	p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: 3, Blocks: Blocks{PR: &PRDraft{Title: "feat: x"}}}, t0)
	p, _, _ = Apply(p, Event{Kind: EventGate, Gate: GatePR, Action: GateApprove}, t0)
	p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: 4, Blocks: Blocks{Report: &Report{Summary: "opened"}}}, t0)
	conflicted := PRProbe{Status: ProbeFound, Number: 7, State: PRStateOpen, HeadOID: "abc", MergeState: MergeStateDirty}
	p, _, err := Apply(p, Event{Kind: EventPRProbe, Probe: &conflicted}, t0)
	if err != nil || p.Current != StagePRReview {
		t.Fatalf("probe: %v current=%s", err, p.Current)
	}
	step := NextGoalStep(p, t0)
	if step.Kind != GoalCard || step.Decision != FindingFix {
		t.Fatalf("conflict finding step = %+v", step)
	}
	p, act, err := SetCardState(p, step.CardID, CardDecided, step.Decision, t0)
	if err != nil || act.Kind != ActionSendTurn || p.PRWait != PRWaitFix || !strings.Contains(act.Prompt, "`git merge`") {
		t.Fatalf("fix: %v %+v wait=%q", err, act, p.PRWait)
	}
}

func TestNextGoalStepRetriesBlockedGates(t *testing.T) {
	p := goalBuilding(t, StagePlan, StageBuild)
	fail := &Verification{Results: []VerificationResult{{Command: "make test", ExitCode: 1, Excerpt: "boom"}}}
	p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: 2, Blocks: Blocks{Report: &Report{Summary: "done", TasksDone: true}}}, t0)
	p, _, _ = Apply(p, Event{Kind: EventVerification, Turn: 2, Verification: fail}, t0)
	p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: 3, Blocks: Blocks{Report: &Report{Summary: "again", TasksDone: true}}}, t0)
	p, _, _ = Apply(p, Event{Kind: EventVerification, Turn: 3, Verification: fail}, t0)
	if p.OpenGate != GateBlocked {
		t.Fatalf("gate = %q", p.OpenGate)
	}
	step := NextGoalStep(p, t0)
	if step.Kind != GoalGate || step.Gate != GateBlocked || step.Action != GateRetry || !step.Push || step.FailedTurn {
		t.Fatalf("blocked step = %+v", step)
	}
	applied := GoalApplied(p, step, t0)
	if applied.GoalMode.Pushes != 1 || applied.GoalMode.Decisions != 1 || applied.GoalMode.Failures != 0 {
		t.Fatalf("goal = %+v", applied.GoalMode)
	}

	// The budget spent: goal mode ends at the gate.
	spent := p.clone()
	spent.GoalMode.Pushes = spent.GoalMode.MaxPushes
	if step = NextGoalStep(spent, t0); step.Kind != GoalEnd || step.Reason != GoalEndExhausted {
		t.Fatalf("step with the budget spent = %+v", step)
	}

	// A closed pull request is somebody's decision.
	closed := p.clone()
	closed.Cards[closed.openGateCard()].Payload = []byte(`{"reason":"pr_closed"}`)
	if step = NextGoalStep(closed, t0); step.Kind != GoalEnd || step.Reason != GoalEndPRClosed {
		t.Fatalf("step on a closed PR = %+v", step)
	}

	// Stopped by the developer.
	stopped, _, err := Apply(p, Event{Kind: EventStop}, t0)
	if err != nil {
		t.Fatal(err)
	}
	if step = NextGoalStep(stopped, later); step.Kind != GoalEnd || step.Reason != GoalEndStopped {
		t.Fatalf("step on a stopped pipeline = %+v", step)
	}
}

func TestNextGoalStepBacksOffAfterFailedTurns(t *testing.T) {
	p := goalBuilding(t, StagePlan, StageBuild)
	failed, ok := FailTurn(p, "provider timeout", t0)
	if !ok {
		t.Fatal("no turn was owed")
	}
	if step := NextGoalStep(failed, t0.Add(10*time.Second)); step.Kind != GoalWait || !step.Until.Equal(t0.Add(goalRetryBase)) {
		t.Fatalf("step right after a failed turn = %+v", step)
	}
	step := NextGoalStep(failed, t0.Add(goalRetryBase))
	if step.Kind != GoalGate || step.Action != GateRetry || !step.Push || !step.FailedTurn {
		t.Fatalf("step after the backoff = %+v", step)
	}
	applied := GoalApplied(failed, step, t0)
	if applied.GoalMode.Failures != 1 || applied.GoalMode.Pushes != 1 {
		t.Fatalf("goal = %+v", applied.GoalMode)
	}
	if step = NextGoalStep(applied, t0.Add(goalRetryBase)); step.Kind != GoalWait {
		t.Fatalf("second failure retried without a longer wait: %+v", step)
	}
	if got := goalRetryDelay(0); got != goalRetryBase {
		t.Fatalf("delay(0) = %s", got)
	}
	if got := goalRetryDelay(2); got != 4*goalRetryBase {
		t.Fatalf("delay(2) = %s", got)
	}
	if got := goalRetryDelay(40); got != goalRetryMax {
		t.Fatalf("delay(40) = %s", got)
	}
	// A turn that completes ends the streak.
	retried, _, err := Apply(applied, Event{Kind: EventGate, Gate: GateBlocked, Action: GateRetry}, t0)
	if err != nil {
		t.Fatal(err)
	}
	done, _, _ := Apply(retried, Event{Kind: EventTurnCompleted, Turn: 2, Blocks: Blocks{Report: &Report{Summary: "ok"}}}, t0)
	if done.GoalMode.Failures != 0 {
		t.Fatalf("failures after a completed turn = %d", done.GoalMode.Failures)
	}
}

func TestNextGoalStepPushesAStalledPipeline(t *testing.T) {
	// A turn is owed and nothing runs: the interrupted gate, then its retry.
	p := goalBuilding(t, StagePlan, StageBuild)
	if p.PendingTurn == "" {
		t.Fatal("no turn owed after the plan was approved")
	}
	if step := NextGoalStep(p, t0.Add(GoalStallGrace-time.Second)); step.Kind != GoalWait {
		t.Fatalf("step inside the grace = %+v", step)
	}
	if step := NextGoalStep(p, t0.Add(GoalStallGrace)); step.Kind != GoalInterrupt {
		t.Fatalf("step on an owed turn = %+v", step)
	}
	interrupted, ok := Interrupt(p, later)
	if !ok {
		t.Fatal("Interrupt found nothing")
	}
	if step := NextGoalStep(interrupted, later); step.Kind != GoalGate || step.Action != GateRetry || !step.Push {
		t.Fatalf("step at the interrupted gate = %+v", step)
	}

	// Nothing owed, nothing decided (a reply without its block, twice).
	p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: 2}, t0)
	p, act, _ := Apply(p, Event{Kind: EventTurnCompleted, Turn: 3}, t0)
	if act.Kind != ActionNone || p.PendingTurn != "" {
		t.Fatalf("after two replies without a block: %+v pending=%q", act, p.PendingTurn)
	}
	step := NextGoalStep(p, later)
	if step.Kind != GoalNudge || !step.Push || !strings.Contains(step.Prompt, "build stage") {
		t.Fatalf("step on an idle stage = %+v", step)
	}
	nudged := GoalApplied(p, step, later)
	if nudged.PendingTurn != step.Prompt || nudged.GoalMode.Pushes != 1 || nudged.GoalMode.Decisions != 0 {
		t.Fatalf("after the nudge: pending=%q goal=%+v", nudged.PendingTurn, nudged.GoalMode)
	}
	spent := p.clone()
	spent.GoalMode.Pushes = spent.GoalMode.MaxPushes
	if step = NextGoalStep(spent, later); step.Kind != GoalEnd || step.Reason != GoalEndExhausted {
		t.Fatalf("idle step with the budget spent = %+v", step)
	}

	// A pipeline nothing ran on yet is started with its goal, free of charge.
	fresh := StartGoal(New("s1", "ship it", t0), 0, t0)
	if step = NextGoalStep(fresh, later); step.Kind != GoalNudge || step.Push || step.Prompt != "ship it" {
		t.Fatalf("first step = %+v", step)
	}
	fresh.Kickoff = "ship it, in detail"
	if step = NextGoalStep(fresh, later); step.Prompt != "ship it, in detail" {
		t.Fatalf("first step with a kickoff = %+v", step)
	}
	if plain := GoalApplied(New("s1", "g", t0), step, later); plain.GoalMode != nil {
		t.Fatal("GoalApplied touched a pipeline without goal mode")
	}
}

// askingAgain is a report that asks the same two questions every turn.
func askingAgain() *Report {
	return &Report{Summary: "still asking", Decisions: []Decision{
		{ID: "d1", Question: "Checkout or worktree?", Options: []string{"checkout", "worktree"}},
		{ID: "d2", Question: "Run the Swift build?", Options: []string{"yes", "no"}},
	}}
}

// An answer turn draws on the push budget once, however many questions
// its turn asked, and a spent budget ends goal mode at the next question.
func TestNextGoalStepChargesAnswerTurns(t *testing.T) {
	p := goalBuilding(t, StagePlan, StageBuild)
	p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: 2, Blocks: Blocks{Report: askingAgain()}}, t0)

	first := NextGoalStep(p, t0)
	if first.Kind != GoalCard || first.Push {
		t.Fatalf("first of two questions = %+v", first)
	}
	p, act, err := SetCardState(p, first.CardID, CardDecided, first.Decision, t0)
	if err != nil || act.Kind != ActionNone {
		t.Fatalf("first answer: %v %+v", err, act)
	}
	p = GoalApplied(p, first, t0)

	last := NextGoalStep(p, t0)
	if last.Kind != GoalCard || !last.Push || last.CardID == first.CardID {
		t.Fatalf("last of two questions = %+v", last)
	}
	p, act, err = SetCardState(p, last.CardID, CardDecided, last.Decision, t0)
	if err != nil || act.Kind != ActionSendTurn || len(act.Answers) != 2 {
		t.Fatalf("last answer: %v %+v", err, act)
	}
	p = GoalApplied(p, last, t0)
	if p.GoalMode.Pushes != 1 || p.GoalMode.Decisions != 2 {
		t.Fatalf("goal after one answer turn = %+v", p.GoalMode)
	}

	p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: 3, Blocks: Blocks{Report: askingAgain()}}, t0)
	p.GoalMode.Pushes = p.GoalMode.MaxPushes
	if step := NextGoalStep(p, t0); step.Kind != GoalEnd || step.Reason != GoalEndExhausted {
		t.Fatalf("question with the budget spent = %+v", step)
	}
}

// askingNew is a turn that asks two questions worded for its round, so
// goal mode never sees the same question twice.
func askingNew(round int) *Report {
	return &Report{Summary: "still asking", Decisions: []Decision{
		{ID: "d1", Question: fmt.Sprintf("Checkout or worktree? (round %d)", round), Options: []string{"checkout", "worktree"}},
		{ID: "d2", Question: fmt.Sprintf("Run the Swift build? (round %d)", round), Options: []string{"yes", "no"}},
	}}
}

// The loop of 2026-10-21: the agent asked questions after every "decide
// yourself", and the transcript turn the server counted stayed the same, so
// each answer turn re-sent every answer the stage ever got, and a build
// turn that only asks never met the build turn cap. Goal mode now stops
// within its budget, the cap blocks the stage on the way, and an answer
// turn carries only the answers to the turn that asked. (Questions asked
// word for word again end it sooner: TestGoalModeEndsOnARepeatedQuestion.)
func TestGoalModeEndsAnAgentThatKeepsAsking(t *testing.T) {
	p := goalBuilding(t, StagePlan, StageBuild)
	const stuckTurn = 11
	turns, blocks := 1, 0
	p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: stuckTurn, Blocks: Blocks{Report: askingNew(turns)}}, t0)
	for p.GoalActive() && turns <= 10*DefaultGoalPushes {
		step := NextGoalStep(p, t0)
		var act Action
		var err error
		switch step.Kind {
		case GoalEnd:
			if step.Reason != GoalEndExhausted {
				t.Fatalf("goal mode ended as %q", step.Reason)
			}
			p, _ = EndGoal(p, step.Reason, t0)
			continue
		case GoalCard:
			p, act, err = SetCardState(p, step.CardID, CardDecided, step.Decision, t0)
			if act.Kind == ActionSendTurn && strings.Count(act.Prompt, "Checkout or worktree?") != 1 {
				t.Fatalf("answer turn %d re-sent old answers (%d):\n%s", turns, len(act.Answers), act.Prompt)
			}
		case GoalGate:
			if step.Gate != GateBlocked || p.openBlockedFact().Reason != BlockedNoProgress {
				t.Fatalf("turn %d: gate step = %+v", turns, step)
			}
			blocks++
			p, act, err = Apply(p, Event{Kind: EventGate, Gate: step.Gate, Action: step.Action}, t0)
		default:
			t.Fatalf("turn %d: step = %+v", turns, step)
		}
		if err != nil {
			t.Fatal(err)
		}
		p = GoalApplied(p, step, t0)
		if act.Kind == ActionSendTurn {
			turns++
			p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: stuckTurn, Blocks: Blocks{Report: askingNew(turns)}}, t0)
		}
	}
	if p.GoalActive() || turns > DefaultGoalPushes+1 || p.GoalMode.Pushes != DefaultGoalPushes {
		t.Fatalf("goal mode ran %d turns (active=%v, goal=%+v)", turns, p.GoalActive(), p.GoalMode)
	}
	if blocks == 0 {
		t.Fatal("the build turn cap never held a stage that only asks")
	}
}

// The loop of 2026-11-15 (dogfooding with an end-to-end goal that
// contradicted the task): the agent asked the same question after every
// "decide yourself" and spent the whole budget, thirteen turns, without the
// stage moving. Goal mode answers a question once; asked again in the same
// stage, word for word but for case, spacing and the question mark, the
// question goes to the developer and goal mode ends.
func TestGoalModeEndsOnARepeatedQuestion(t *testing.T) {
	ask := func(q string) *Report {
		return &Report{Summary: "asking", Decisions: []Decision{{ID: "d1", Question: q, Options: []string{"keep", "change"}}}}
	}
	p := goalBuilding(t, StagePlan, StageBuild)
	p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: 2, Blocks: Blocks{Report: ask("Which end-to-end goal should this run use?")}}, t0)
	step := NextGoalStep(p, t0)
	if step.Kind != GoalCard {
		t.Fatalf("first time asked: step = %+v", step)
	}
	p, act, err := SetCardStateBy(p, step.CardID, CardDecided, step.Decision, AnswerGoal, t0)
	if err != nil || act.Kind != ActionSendTurn {
		t.Fatalf("answer: %v %+v", err, act)
	}
	p = GoalApplied(p, step, t0)

	// A different question is answered as before.
	p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: 3, Blocks: Blocks{Report: ask("Keep the SVG or use a photo?")}}, t0)
	step = NextGoalStep(p, t0)
	if step.Kind != GoalCard {
		t.Fatalf("a new question: step = %+v", step)
	}
	p, _, _ = SetCardStateBy(p, step.CardID, CardDecided, step.Decision, AnswerGoal, t0)
	p = GoalApplied(p, step, t0)

	p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: 4, Blocks: Blocks{Report: ask("which end-to-end goal  should this run use")}}, t0)
	step = NextGoalStep(p, t0)
	if step.Kind != GoalEnd || step.Reason != GoalEndRepeatedQuestion {
		t.Fatalf("asked again: step = %+v", step)
	}
	ended, _ := EndGoal(p, step.Reason, t0)
	last := ended.Cards[len(ended.Cards)-1]
	if last.Kind != CardNotice || last.Title != NoticeGoalEnded || !strings.Contains(string(last.Payload), GoalEndRepeatedQuestion) {
		t.Fatalf("goal end notice = %+v", last)
	}
	open := 0
	for _, c := range ended.Cards {
		if c.Kind == CardDecision && c.State != CardDecided {
			open++
		}
	}
	if open != 1 {
		t.Fatalf("the repeated question is not left open for the developer: %d open", open)
	}

	// The same words in another stage are a new question.
	other := p.clone()
	for i := range other.Cards {
		if other.Cards[i].Kind == CardDecision && other.Cards[i].State == CardDecided {
			other.Cards[i].Stage = StagePlan
		}
	}
	if step := NextGoalStep(other, t0); step.Kind != GoalCard {
		t.Fatalf("question answered in another stage: step = %+v", step)
	}
}

// A build turn that asks a question pauses for its answer, and counts
// toward the build turn cap like any other: an agent that asks after every
// answer blocks the stage once the cap is reached.
func TestBuildTurnCapHoldsQuestionTurns(t *testing.T) {
	p := building(t)
	limit := buildTurnCap(p)
	for n := 1; n <= limit; n++ {
		var act Action
		p, act, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: n + 1, Blocks: Blocks{Report: askingAgain()}}, t0)
		if act.Kind != ActionNone {
			t.Fatalf("turn %d: act = %+v", n, act)
		}
		if n < limit && p.OpenGate != GateNone {
			t.Fatalf("turn %d of %d blocked: gate %q", n, limit, p.OpenGate)
		}
	}
	if p.OpenGate != GateBlocked || p.openBlockedFact().Reason != BlockedNoProgress {
		t.Fatalf("after %d question turns: gate %q fact %+v", limit, p.OpenGate, p.openBlockedFact())
	}
}

func TestNextGoalStepEndsOnUsageLimit(t *testing.T) {
	p := goalBuilding(t, StagePlan, StageBuild)
	failed, ok := FailTurn(p, "claude-code-cli request: You've hit your session limit · resets 2:40pm (Asia/Seoul)", t0)
	if !ok {
		t.Fatal("no turn was owed")
	}
	// No backoff and no retry: the limit lifts in hours.
	if step := NextGoalStep(failed, t0); step.Kind != GoalEnd || step.Reason != GoalEndUsageLimit {
		t.Fatalf("step after a usage-limit failure = %+v", step)
	}
	ended, ok := EndGoal(failed, GoalEndUsageLimit, t0)
	if !ok || ended.OpenGate != GateBlocked {
		t.Fatalf("ended: ok=%v gate=%q", ok, ended.OpenGate)
	}
	if last := ended.Cards[len(ended.Cards)-1]; last.Kind != CardNotice || last.Title != NoticeGoalEnded {
		t.Fatalf("no notice for the developer: %+v", last)
	}
}

func TestUsageLimitError(t *testing.T) {
	for text, want := range map[string]bool{
		"claude-code-cli request: You've hit your session limit · resets 2:40pm (Asia/Seoul)": true,
		"Claude AI usage limit reached|1760000000":                                            true,
		"You've hit your usage limit. Upgrade or try again later.":                            true,
		"You've reached your weekly limit":                                                    true,
		"5-hour limit reached ∙ resets 3pm":                                                   true,
		"usage limit exceeded (daily: 5.000000 >= 5.000000 USD)":                              true,
		"provider timeout": false,
		"429 Too Many Requests: rate limit, retry after 20s": false,
		"context window exceeded":                            false,
		"":                                                   false,
	} {
		if got := UsageLimitError(text); got != want {
			t.Errorf("UsageLimitError(%q) = %v, want %v", text, got, want)
		}
	}
}

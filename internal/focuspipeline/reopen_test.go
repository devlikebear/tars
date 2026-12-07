package focuspipeline

import (
	"errors"
	"strings"
	"testing"
)

func reopen(t *testing.T, p Pipeline, cardID, note string) (Pipeline, Action) {
	t.Helper()
	got, act, err := Apply(p, Event{Kind: EventReopen, CardID: cardID, Note: note, By: AnswerDesk}, t0)
	if err != nil {
		t.Fatalf("reopen %s: %v", cardID, err)
	}
	return got, act
}

func reopenRefused(t *testing.T, p Pipeline, cardID, note, want string) {
	t.Helper()
	got, _, err := Apply(p, Event{Kind: EventReopen, CardID: cardID, Note: note}, t0)
	var re *ReopenError
	if !errors.As(err, &re) || re.Reason != want || !errors.Is(err, ErrCannotReopen) {
		t.Fatalf("reopen %s: err = %v, want reason %q", cardID, err, want)
	}
	if len(got.Cards) != len(p.Cards) {
		t.Fatal("a refused reopen changed the pipeline")
	}
}

func planGateCard(t *testing.T, p Pipeline) Card {
	t.Helper()
	for _, c := range p.Cards {
		if c.Kind == CardGate && c.Stage == StagePlan {
			return c
		}
	}
	t.Fatal("no plan gate card")
	return Card{}
}

func TestReopenPlanApprovalReplans(t *testing.T) {
	p := building(t, StagePlan, StageBuild, StageReview)
	gate := planGateCard(t, p)
	if ok, why := CanReopen(p, gate.ID); !ok {
		t.Fatalf("CanReopen = %q", why)
	}
	got, act := reopen(t, p, gate.ID, "split task 2")
	if got.Current != StagePlan || stageOf(got, StagePlan).Status != StatusActive || stageOf(got, StageBuild).Status != StatusPending {
		t.Fatalf("current %s stages %+v", got.Current, got.Stages)
	}
	// The stages the plan skipped wait again: a new plan may want them.
	if s := stageOf(got, StagePR); s.Status != StatusPending {
		t.Fatalf("pr stage = %+v", s)
	}
	if act.Kind != ActionSendTurn || !strings.HasPrefix(act.Prompt, ReopenPlanPrompt) || !strings.HasSuffix(act.Prompt, "split task 2") || got.PendingTurn != act.Prompt {
		t.Fatalf("act = %+v pending %q", act, got.PendingTurn)
	}
	old := cardByID(t, got, gate.ID)
	if old.Decision != GateApprove || old.ReversedBy != AnswerDesk || old.ReversedAt == nil || len(old.Notes) != 1 || old.Notes[0].Note != "split task 2" {
		t.Fatalf("reversed card = %+v", old)
	}
	if cardByID(t, p, gate.ID).Reversed() {
		t.Fatal("reopen changed its input")
	}
	// The new plan opens the gate again, and approving it lets the stage start.
	got, _ = mustApply(t, got, Event{Kind: EventTurnCompleted, Turn: 3, Blocks: Blocks{Plan: testPlan(StagePlan, StageBuild)}})
	if got.OpenGate != GatePlan {
		t.Fatalf("gate = %q", got.OpenGate)
	}
	got, _ = mustApply(t, got, Event{Kind: EventGate, Gate: GatePlan, Action: GateApprove})
	if got.Current != StageBuild || stageOf(got, StageReview).Status != StatusSkipped {
		t.Fatalf("after approving again: %s %+v", got.Current, got.Stages)
	}
	// The reversed approval stays reversed; the new one is reopenable.
	reopenRefused(t, got, gate.ID, "", ReopenReversed)
	if ok, why := CanReopen(got, planGateCard2(got).ID); !ok {
		t.Fatalf("new approval: %q", why)
	}
}

// planGateCard2 is the latest plan gate card.
func planGateCard2(p Pipeline) Card {
	return p.Cards[p.lastPlanApproval()]
}

func TestReopenPlanApprovalOnlyBeforeTheFirstStageEnds(t *testing.T) {
	p := inReview(t)
	reopenRefused(t, p, planGateCard(t, p).ID, "", ReopenStagePassed)
	reopenRefused(t, planned(t), "c1", "", ReopenNotDecided)
}

func TestReopenRefusesWhatCannotBeUndone(t *testing.T) {
	p := opening(t)
	var pr Card
	for _, c := range p.Cards {
		if c.Kind == CardGate && c.Stage == StagePR && c.Decision == GateApprove {
			pr = c
		}
	}
	reopenRefused(t, p, pr.ID, "", ReopenPROpened)
	reopenRefused(t, p, "nope", "", ReopenNotFound)
	m := merging(t)
	for _, c := range m.Cards {
		if c.Kind == CardGate && c.Stage == StageMerge && c.Decision == GateApprove {
			if ok, why := CanReopen(m, c.ID); ok || why != ReopenMerged {
				t.Fatalf("merge approval: %v %q", ok, why)
			}
		}
	}
}

func TestReopenDismissedFindingWaitsForTheNextTriage(t *testing.T) {
	p, _ := reviewTurn(t, inReview(t), twoFindings())
	triage := p.Review.Triage
	p, _ = decide(t, p, triage[0], DecisionFix)
	p, act := decide(t, p, triage[1], DecisionDismiss)
	if act.Kind != ActionSendTurn || len(p.Review.Dismissed) != 1 {
		t.Fatalf("triage closed: %+v dismissed %+v", act, p.Review.Dismissed)
	}
	// The fix turn is out: the fixed one cannot be taken back any more.
	reopenRefused(t, p, triage[0], "", ReopenFixSent)
	got, act := reopen(t, p, triage[1], "it is not a typo, it is the label")
	if act.Kind != ActionNone || len(got.Review.Dismissed) != 0 || len(got.Review.Triage) != 1 {
		t.Fatalf("act %+v dismissed %+v triage %v", act, got.Review.Dismissed, got.Review.Triage)
	}
	copyID := got.Review.Triage[0]
	cp := cardByID(t, got, copyID)
	if cp.Reopens != triage[1] || cp.Decision != DecisionFix || cp.State != CardDecided || cp.DecidedBy != AnswerDesk || cp.Title != "typo" {
		t.Fatalf("copy = %+v", cp)
	}
	if len(got.QueuedNotes) != 1 || got.QueuedNotes[0].CardID != copyID {
		t.Fatalf("notes = %+v", got.QueuedNotes)
	}
	// The fix turn reports; the next round's review finds nothing more and
	// the triage that opens holds the reopened finding, decided: it closes
	// at once with its fix turn.
	got, _ = mustApply(t, got, Event{Kind: EventTurnCompleted, Turn: 8, Blocks: Blocks{Report: &Report{Summary: "fixed"}}})
	got, _ = verify(got, t, passed())
	got, act = reviewTurn(t, got, []Finding{})
	if act.Kind != ActionSendTurn || !strings.Contains(act.Prompt, "typo") || strings.Contains(act.Prompt, "nil deref") {
		t.Fatalf("act = %+v", act)
	}
}

// A finding goal mode dismissed in the review's last round can be taken
// back like any other while the stage is current, and it can be raised
// again as a developer finding.
func TestReopenGoalDismissedFinding(t *testing.T) {
	p := goalReviewRound(t, 0, 2, []Finding{{Severity: "low", Title: "pid reuse", File: "scope.go", Line: 40}})
	step := NextGoalStep(p, t0)
	if step.Kind != GoalCard || step.Decision != DecisionDismiss {
		t.Fatalf("step = %+v", step)
	}
	dismissedID := step.CardID
	p, _, err := SetCardStateBy(p, dismissedID, CardDecided, step.Decision, AnswerGoal, t0)
	if err != nil {
		t.Fatal(err)
	}
	if got := GoalDismissedFindings(p); len(got) != 1 || got[0].ID != dismissedID {
		t.Fatalf("goal dismissed = %+v", got)
	}
	if ok, reason := CanReopen(p, dismissedID); !ok {
		t.Fatalf("cannot reopen: %s", reason)
	}
	// The developer finding path accepts the same finding again.
	if _, _, _, err := AddFinding(p, Finding{Title: "pid reuse", File: "scope.go", Line: 40}, DecisionFix, t0); err != nil {
		t.Fatalf("add finding: %v", err)
	}
	got, _ := reopen(t, p, dismissedID, "")
	if len(GoalDismissedFindings(got)) != 0 {
		t.Fatalf("reversed card still listed")
	}
	if old := cardByID(t, got, dismissedID); !old.Reversed() || old.DecidedBy != AnswerGoal {
		t.Fatalf("old card = %+v", old)
	}
	var copyCard Card
	for _, c := range got.Cards {
		if c.Reopens == dismissedID {
			copyCard = c
		}
	}
	if copyCard.ID == "" || copyCard.Decision != DecisionFix || copyCard.DecidedBy != AnswerDesk {
		t.Fatalf("copy = %+v", copyCard)
	}
}

func TestReopenFindingInAnOpenTriage(t *testing.T) {
	p, _ := reviewTurn(t, inReview(t), twoFindings())
	triage := p.Review.Triage
	p, _ = decide(t, p, triage[0], DecisionFix)
	got, act := reopen(t, p, triage[0], "")
	if act.Kind != ActionNone || got.OpenGate != GateTriage || len(got.Review.Triage) != 2 || got.Review.Triage[0] != triage[1] {
		t.Fatalf("act %+v gate %q triage %v", act, got.OpenGate, got.Review.Triage)
	}
	cp := cardByID(t, got, got.Review.Triage[1])
	if cp.Decision != DecisionDismiss || cp.Reopens != triage[0] {
		t.Fatalf("copy = %+v", cp)
	}
	// Dismissing the other closes the triage with nothing to fix.
	got, act = decide(t, got, triage[1], DecisionDismiss)
	if act.Kind != ActionRunVerification || len(got.Review.Dismissed) != 2 {
		t.Fatalf("act %+v dismissed %+v", act, got.Review.Dismissed)
	}
}

func TestReopenDismissedCheckFindingInPRReview(t *testing.T) {
	p := inPRReview(t, PRCheck{Name: "test", State: CheckFail})
	findings := cardsOf(p, CardFinding, StagePRReview)
	if len(findings) != 1 {
		t.Fatalf("findings = %+v", findings)
	}
	id := findings[0].ID
	p, _ = decide(t, p, id, DecisionDismiss)
	if !p.dismissedCheck("test", "h1") {
		t.Fatal("dismissal not recorded")
	}
	got, act := reopen(t, p, id, "")
	if got.dismissedCheck("test", "h1") {
		t.Fatal("a reversed dismissal still counts")
	}
	if act.Kind != ActionSendTurn || got.PRWait != PRWaitFix || !strings.Contains(act.Prompt, "test") {
		t.Fatalf("act = %+v wait %q", act, got.PRWait)
	}
	reopenRefused(t, got, id, "", ReopenReversed)
	cp := got.Cards[len(got.Cards)-1]
	reopenRefused(t, got, cp.ID, "", ReopenFixSent)
	if s := got.mergeSummary(); s.Fixed != 1 || s.Dismissed != 0 {
		t.Fatalf("merge summary = %+v", s)
	}
}

func TestReopenQuestionNeedsTheDevelopersAnswer(t *testing.T) {
	p := building(t)
	p, _ = mustApply(t, p, Event{Kind: EventTurnCompleted, Turn: 2, Blocks: Blocks{
		Report: &Report{Summary: "asking", Decisions: []Decision{{ID: "d1", Question: "Which table?", Options: []string{"a", "b"}}}},
	}})
	var q Card
	for _, c := range p.Cards {
		if c.Kind == CardDecision {
			q = c
		}
	}
	p, _ = decide(t, p, q.ID, "a")
	reopenRefused(t, p, q.ID, "  ", ReopenNeedsNote)
	got, act := reopen(t, p, q.ID, "use b after all")
	if act.Kind != ActionNone || len(got.QueuedNotes) != 1 {
		t.Fatalf("act %+v notes %+v", act, got.QueuedNotes)
	}
	if text := got.NoteText(got.QueuedNotes[0]); text != `About "Which table?": use b after all` {
		t.Fatalf("note text = %q", text)
	}
	if c := cardByID(t, got, q.ID); c.Decision != "a" || !c.Reversed() || len(c.Notes) != 1 {
		t.Fatalf("question = %+v", c)
	}
}

func TestCanReopenRefusesOtherCards(t *testing.T) {
	p := inReview(t)
	for _, c := range p.Cards {
		if c.Kind == CardReport && c.State == CardDecided {
			reopenRefused(t, p, c.ID, "", ReopenNoDecision)
		}
	}
	p, _ = mustApply(t, p, Event{Kind: EventStop})
	reopenRefused(t, p, planGateCard(t, p).ID, "", ReopenNotActive)
}

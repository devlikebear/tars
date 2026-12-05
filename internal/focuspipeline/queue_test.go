package focuspipeline

import (
	"testing"
	"time"
)

func queueClone(p Pipeline) Pipeline {
	p.Stages = append([]Stage(nil), p.Stages...)
	return p
}

func queueAtStage(p Pipeline, id StageID) Pipeline {
	p = queueClone(p)
	for i := range p.Stages {
		switch {
		case p.Stages[i].ID == id:
			p.Stages[i].Status = StatusActive
		case p.Stages[i].Status == StatusActive:
			p.Stages[i].Status = StatusDone
		}
	}
	p.Current = id
	return p
}

func TestSlotOf(t *testing.T) {
	base := New("s1", "goal", t0)
	goal := StartGoal(base, 0, t0)
	resume := t0.Add(time.Hour)

	limited := goal
	gm := *goal.GoalMode
	gm.ResumeAt = &resume
	limited.GoalMode = &gm

	held := goal
	held.Critical = &Critical{Kind: CriticalRepetition}

	gated := base
	gated.OpenGate = GatePlan
	gatedGoal := goal
	gatedGoal.OpenGate = GatePlan

	owed := base
	owed.PendingTurn = "go"

	prWait := queueAtStage(goal, StagePR)
	prWait.PRWait = PRWaitOpen
	prDraft := queueAtStage(goal, StagePR)
	prReview := queueAtStage(goal, StagePRReview)
	prReviewOwed := prReview
	prReviewOwed.PendingTurn = "fix it"

	finished := queueClone(base)
	for i := range finished.Stages {
		finished.Stages[i].Status = StatusDone
	}

	stopped := queueClone(base)
	stopped.Stages[0].Status = StatusBlocked

	cases := []struct {
		name    string
		p       Pipeline
		running bool
		want    Slot
	}{
		{"a turn runs", base, true, SlotRunning},
		{"outside goal mode, waiting on the person", base, false, SlotHeld},
		{"goal mode between steps", goal, false, SlotRunning},
		{"resting on a usage limit", limited, false, SlotHeld},
		{"critical stop", held, false, SlotHeld},
		{"gate outside goal mode", gated, false, SlotHeld},
		{"gate in goal mode", gatedGoal, false, SlotRunning},
		{"a turn owed", owed, false, SlotRunning},
		{"waiting on the pull request", prWait, false, SlotWaitingFacts},
		{"drafting the pull request", prDraft, false, SlotRunning},
		{"PR review waits on CI", prReview, false, SlotWaitingFacts},
		{"PR review owes a fix turn", prReviewOwed, false, SlotRunning},
		{"PR review fix turn running", prReview, true, SlotRunning},
		{"finished", finished, true, SlotDone},
		{"stopped", stopped, false, SlotHeld},
	}
	for _, tc := range cases {
		if got := SlotOf(tc.p, tc.running); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
	if !RestingOnLimit(limited, t0) || RestingOnLimit(limited, resume.Add(time.Second)) || RestingOnLimit(goal, t0) {
		t.Fatal("RestingOnLimit")
	}
}

func TestClampMaxRunning(t *testing.T) {
	for in, want := range map[int]int{0: 2, -3: 1, 1: 1, 3: 3, 4: 4, 9: 4} {
		if got := ClampMaxRunning(in); got != want {
			t.Errorf("%d: %d, want %d", in, got, want)
		}
	}
}

func TestNextToStart(t *testing.T) {
	q := []string{"a", "b", "c"}
	cases := []struct {
		used, capacity int
		want           int
	}{{0, 2, 2}, {1, 2, 1}, {2, 2, 0}, {3, 2, 0}, {0, 4, 3}}
	for _, tc := range cases {
		got := NextToStart(q, tc.used, tc.capacity)
		if len(got) != tc.want || (tc.want > 0 && got[0] != "a") {
			t.Errorf("used %d cap %d: %v", tc.used, tc.capacity, got)
		}
	}
	if NextToStart([]string(nil), 0, 2) != nil {
		t.Fatal("empty queue")
	}
	if !MayTakeSlot(1, 0, 2) || MayTakeSlot(1, 1, 2) || MayTakeSlot(2, 0, 2) {
		t.Fatal("MayTakeSlot")
	}
}

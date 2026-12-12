package tarsserver

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/rs/zerolog"
)

// goalDismissedPipeline is a finished-looking pipeline with n findings goal
// mode dismissed, plus one a person dismissed (never counted).
func goalDismissedPipeline(n int) focuspipeline.Pipeline {
	p := focuspipeline.Pipeline{SessionID: "s1", Goal: "ship it"}
	for range n {
		p.Cards = append(p.Cards, focuspipeline.Card{
			Kind: focuspipeline.CardFinding, State: focuspipeline.CardDecided,
			Decision: focuspipeline.DecisionDismiss, DecidedBy: focuspipeline.AnswerGoal,
		})
	}
	p.Cards = append(p.Cards, focuspipeline.Card{
		Kind: focuspipeline.CardFinding, State: focuspipeline.CardDecided,
		Decision: focuspipeline.DecisionDismiss, DecidedBy: focuspipeline.AnswerDesk,
	})
	return p
}

// A finding goal mode dismissed is reversed through the routes a person
// uses today: the card's reopen, and a developer finding.
func TestFocusGoalDismissedFindingCanBeReversed(t *testing.T) {
	isolateGitEnv(t)
	repo, base := focusReviewRepo(t)
	d, _, store, _ := testFocusDriver(t, func(int, string) string { return focusTwoFindings }, &fakeVerifier{result: passAll})
	sess := reviewingFocusSession(t, store, repo, base)
	h := newFocusPipelineHandler(store, nil, d, zerolog.Nop())
	path := "/v1/focus/pipelines/" + sess.ID

	d.start(sess.ID, sendTurn("Start the review stage."), "")
	waitDriverIdle(t, d, sess.ID)
	p := pipelineOf(t, store, sess.ID)
	if p.OpenGate != focuspipeline.GateTriage || len(p.Review.Triage) != 2 {
		t.Fatalf("triage not open: %+v", p)
	}
	low := p.Review.Triage[1]
	// Goal mode dismisses the low finding, as it does in a last round.
	if _, _, err := focusStoreFor(store).Update(sess.ID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		next, _, err := focuspipeline.SetCardStateBy(p, low, focuspipeline.CardDecided, focuspipeline.DecisionDismiss, focuspipeline.AnswerGoal, time.Now())
		return next, err
	}); err != nil {
		t.Fatal(err)
	}
	if got := focuspipeline.GoalDismissedFindings(pipelineOf(t, store, sess.ID)); len(got) != 1 || got[0].ID != low {
		t.Fatalf("goal dismissed = %+v", got)
	}
	// Reads say it can be taken back.
	rec := focusRequest(t, h, http.MethodGet, path, "", false)
	var read struct {
		Reopen map[string]string `json:"reopen"`
	}
	decodeInto(t, rec, &read)
	if reason, ok := read.Reopen[low]; !ok || reason != "" {
		t.Fatalf("reopen = %+v", read.Reopen)
	}
	rec = focusRequest(t, h, http.MethodPost, path+"/cards/"+low+"/reopen", `{}`, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("reopen: %d %s", rec.Code, rec.Body.String())
	}
	if got := focuspipeline.GoalDismissedFindings(pipelineOf(t, store, sess.ID)); len(got) != 0 {
		t.Fatalf("reversed still listed: %+v", got)
	}
	rec = focusRequest(t, h, http.MethodPost, path+"/findings", `{"title":"typo","file":"b.go","line":9,"severity":"low","decision":"fix"}`, false)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add finding: %d %s", rec.Code, rec.Body.String())
	}
}

func captureNotify() (*focusDriver, *[]notificationEvent) {
	var got []notificationEvent
	d := &focusDriver{ctx: context.Background(), notify: func(_ context.Context, evt notificationEvent) {
		got = append(got, evt)
	}}
	return d, &got
}

func TestGoalReachedNotificationCountsGoalDismissedFindings(t *testing.T) {
	for _, tc := range []struct {
		n    int
		want string
	}{
		{0, "ship it"},
		{2, "ship it · 2 finding(s) dismissed by goal mode"},
	} {
		d, got := captureNotify()
		d.announceGoalEnd("s1", goalDismissedPipeline(tc.n), focuspipeline.GoalEndFinished)
		if len(*got) != 1 || (*got)[0].Message != tc.want {
			t.Fatalf("n=%d: events = %+v", tc.n, *got)
		}
	}
	// A goal mode that stopped elsewhere keeps its message.
	d, got := captureNotify()
	d.announceGoalEnd("s1", goalDismissedPipeline(2), focuspipeline.GoalEndExhausted)
	if len(*got) != 1 || (*got)[0].Message != "ship it" {
		t.Fatalf("exhausted: %+v", *got)
	}
}

func TestPipelineFinishedNotificationCountsGoalDismissedFindings(t *testing.T) {
	finished := func(n int) focuspipeline.Pipeline {
		p := goalDismissedPipeline(n)
		p.Stages = []focuspipeline.Stage{{ID: focuspipeline.StageMerge, Status: focuspipeline.StatusDone}}
		p.Current = focuspipeline.StageMerge
		p.PR = &focuspipeline.PRInfo{Number: 7}
		return p
	}
	for _, tc := range []struct {
		n    int
		want string
	}{
		{0, "#7 ship it"},
		{2, "#7 ship it · 2 finding(s) dismissed by goal mode"},
	} {
		d, got := captureNotify()
		prev := finished(tc.n)
		prev.Stages = []focuspipeline.Stage{{ID: focuspipeline.StageMerge, Status: focuspipeline.StatusActive}}
		d.announce("s1", prev, finished(tc.n))
		if len(*got) != 1 || (*got)[0].Title != "Pipeline finished" || (*got)[0].Message != tc.want {
			t.Fatalf("n=%d: events = %+v", tc.n, *got)
		}
	}
}

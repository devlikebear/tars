package tarsserver

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/rs/zerolog"
)

func planApproval(t *testing.T, p focuspipeline.Pipeline) string {
	t.Helper()
	for _, c := range p.Cards {
		if c.Kind == focuspipeline.CardGate && c.Stage == focuspipeline.StagePlan && c.Decision == focuspipeline.GateApprove {
			return c.ID
		}
	}
	t.Fatalf("no plan approval in %+v", p.Cards)
	return ""
}

// Taking a plan approval back mid-build stops the build turn, keeps goal
// mode on and sends the plan stage again.
func TestFocusReopenPlanApprovalReplansInGoalMode(t *testing.T) {
	d, turns, store, id := goalDriver(t, stageReply, &fakeVerifier{result: passAll})
	h := newFocusPipelineHandler(store, nil, d, zerolog.Nop())
	var blocked atomic.Bool
	turns.block = func(n int) bool {
		if n == 2 && !blocked.Load() {
			blocked.Store(true)
			return true
		}
		return false
	}
	startGoal(t, d, store, id, 0)
	waitFor(t, "the build turn to hang", func() bool { return len(turns.seen()) >= 2 && blocked.Load() })

	gate := planApproval(t, pipelineOf(t, store, id))
	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+id+"/cards/"+gate+"/reopen", `{"note":"keep the old API"}`, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("reopen = %d %s", rec.Code, rec.Body.String())
	}
	if p := pipelineOf(t, store, id); !p.GoalActive() {
		t.Fatalf("goal mode ended: %+v", p.GoalMode)
	}
	waitFor(t, "the plan turn", func() bool {
		for _, prompt := range turns.seen()[2:] {
			if strings.Contains(prompt, focuspipeline.ReopenPlanPrompt) && strings.Contains(prompt, "keep the old API") {
				return true
			}
		}
		return false
	})
	waitFor(t, "goal mode to finish", func() bool { return !pipelineOf(t, store, id).GoalActive() })
	p := pipelineOf(t, store, id)
	if p.GoalMode.EndReason != focuspipeline.GoalEndFinished {
		t.Fatalf("goal = %+v", p.GoalMode)
	}
	var old focuspipeline.Card
	for _, c := range p.Cards {
		if c.ID == gate {
			old = c
		}
	}
	if !old.Reversed() || old.ReversedBy != focuspipeline.AnswerDesk || old.Decision != focuspipeline.GateApprove {
		t.Fatalf("reversed card = %+v", old)
	}
	// A finished pipeline takes nothing back, and says why.
	rec = focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+id+"/cards/"+gate+"/reopen", `{}`, false)
	var resp struct {
		Reason string `json:"reason"`
	}
	decodeInto(t, rec, &resp)
	if rec.Code != http.StatusConflict || resp.Reason != focuspipeline.ReopenReversed {
		t.Fatalf("again = %d %q", rec.Code, resp.Reason)
	}
}

func TestFocusReopenRefusals(t *testing.T) {
	d, _, store, _ := testFocusDriver(t, func(int, string) string { return focusReport("done", true) }, &fakeVerifier{result: passAll})
	h := newFocusPipelineHandler(store, nil, d, zerolog.Nop())
	id := plannedFocusSession(t, store).ID
	gate := pipelineOf(t, store, id).Cards[0].ID
	for _, tc := range []struct {
		card   string
		status int
		reason string
	}{
		{card: "nope", status: http.StatusNotFound, reason: focuspipeline.ReopenNotFound},
		{card: gate, status: http.StatusConflict, reason: focuspipeline.ReopenNotDecided},
	} {
		rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+id+"/cards/"+tc.card+"/reopen", `{}`, false)
		var resp struct {
			Reason string `json:"reason"`
		}
		decodeInto(t, rec, &resp)
		if rec.Code != tc.status || resp.Reason != tc.reason {
			t.Fatalf("%s = %d %q", tc.card, rec.Code, resp.Reason)
		}
	}
	// An undecided plan gate is not an approval; an unknown card is nothing.
	if focusReopensPlan(pipelineOf(t, store, id), gate) || focusReopensPlan(pipelineOf(t, store, id), "nope") {
		t.Fatal("focusReopensPlan on a card that approved nothing")
	}

	// Once approved, reads say the approval can be taken back.
	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+id+"/gates/plan", `{"action":"approve"}`, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("approve = %d %s", rec.Code, rec.Body.String())
	}
	var action struct {
		Pipeline struct {
			Reopen map[string]string `json:"reopen"`
		} `json:"pipeline"`
	}
	decodeInto(t, rec, &action)
	if reason, ok := action.Pipeline.Reopen[gate]; !ok || reason != "" {
		t.Fatalf("reopen after approve = %+v", action.Pipeline.Reopen)
	}
	rec = focusRequest(t, h, http.MethodGet, "/v1/focus/pipelines/"+id, "", false)
	var read struct {
		Reopen map[string]string `json:"reopen"`
	}
	decodeInto(t, rec, &read)
	if reason, ok := read.Reopen[gate]; !ok || reason != "" {
		t.Fatalf("GET reopen = %+v", read.Reopen)
	}
	if !focusReopensPlan(pipelineOf(t, store, id), gate) {
		t.Fatal("an approved plan gate is a plan approval")
	}
}

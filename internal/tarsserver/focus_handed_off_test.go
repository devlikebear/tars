package tarsserver

import (
	"net/http"
	"testing"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/rs/zerolog"
)

// `tars task start` marks its pipeline handed off and asks for goal mode
// after the plan; the create request carries both onto the pipeline.
func TestFocusCreateHandedOff(t *testing.T) {
	f := newWorktreeFixture(t)
	h := newFocusPipelineHandler(f.store, f.c, nil, zerolog.Nop())
	cwd := `"cwd":` + jsonString(f.repo)

	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines",
		`{"goal":"handed",`+cwd+`,"handed_off":{"from":"claude-code"},"goal_mode_after_plan":true}`, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Pipeline focuspipeline.Pipeline `json:"pipeline"`
	}
	decodeInto(t, rec, &out)
	if out.Pipeline.HandedOff == nil || out.Pipeline.HandedOff.From != focuspipeline.HandedOffFromClaudeCode {
		t.Fatalf("handed_off: %+v", out.Pipeline.HandedOff)
	}
	if !out.Pipeline.GoalAfterPlan || out.Pipeline.GoalActive() {
		t.Fatalf("goal after plan %v, active %v", out.Pipeline.GoalAfterPlan, out.Pipeline.GoalActive())
	}

	// A plain create stays as it was.
	rec = focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":"plain",`+cwd+`}`, true)
	var plain struct {
		Pipeline focuspipeline.Pipeline `json:"pipeline"`
	}
	decodeInto(t, rec, &plain)
	if rec.Code != http.StatusCreated || plain.Pipeline.HandedOff != nil || plain.Pipeline.GoalAfterPlan {
		t.Fatalf("plain create: %d handed_off %+v, goal after plan %v", rec.Code, plain.Pipeline.HandedOff, plain.Pipeline.GoalAfterPlan)
	}

	before, _ := f.store.List()
	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines",
		`{"goal":"g",`+cwd+`,"handed_off":{"from":"someone"}}`, true); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown agent: %d %s", rec.Code, rec.Body.String())
	}
	if after, _ := f.store.List(); len(after) != len(before) {
		t.Fatal("a refused create left a session")
	}
}

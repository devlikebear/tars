package focuspipeline

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCleanHandedOff(t *testing.T) {
	if got, ok := CleanHandedOff(nil); got != nil || !ok {
		t.Fatalf("nil: %+v %v", got, ok)
	}
	if got, ok := CleanHandedOff(&HandedOff{From: " claude-code "}); !ok || got.From != HandedOffFromClaudeCode {
		t.Fatalf("claude-code: %+v %v", got, ok)
	}
	if _, ok := CleanHandedOff(&HandedOff{From: "someone"}); ok {
		t.Fatal("an unknown agent was accepted")
	}
}

// A handed-off pipeline keeps every check of its latest verification round
// with its exit code, passes included, so `tars task result` can answer
// with them; a pipeline that was not handed off keeps nothing new.
func TestHandedOffPipelineKeepsItsChecks(t *testing.T) {
	verify := func(p Pipeline) Pipeline {
		t.Helper()
		p, _, _ = Apply(p, Event{Kind: EventTurnCompleted, Turn: 2, Blocks: Blocks{Report: &Report{Summary: "done", TasksDone: true}}}, t0)
		v := &Verification{Passed: false, Results: []VerificationResult{
			{Command: "make test", Passed: true, Excerpt: "ok"},
			{Command: "make lint", ExitCode: 2, Excerpt: "lint failed"},
		}}
		got, _, err := Apply(p, Event{Kind: EventVerification, Turn: 2, Verification: v}, t0)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	plain := verify(goalBuilding(t, StagePlan, StageBuild))
	if plain.HandoffChecks != nil || plain.HandedOff != nil {
		t.Fatalf("a plain pipeline recorded handoff checks: %+v", plain.HandoffChecks)
	}
	raw, _ := json.Marshal(plain)
	if strings.Contains(string(raw), "handoff_checks") || strings.Contains(string(raw), "handed_off") {
		t.Fatalf("a plain pipeline's JSON changed: %s", raw)
	}

	p := goalBuilding(t, StagePlan, StageBuild)
	p.HandedOff = &HandedOff{From: HandedOffFromClaudeCode}
	got := verify(p)
	if got.HandoffChecks == nil || len(got.HandoffChecks.Results) != 2 {
		t.Fatalf("handoff checks: %+v", got.HandoffChecks)
	}
	if r := got.HandoffChecks.Results; !r[0].Passed || r[0].ExitCode != 0 || r[1].Passed || r[1].ExitCode != 2 || r[1].Command != "make lint" {
		t.Fatalf("results: %+v", r)
	}
	if got.HandoffChecks.Stage != StageBuild || got.HandoffChecks.Round != 1 {
		t.Fatalf("labeled %q round %d", got.HandoffChecks.Stage, got.HandoffChecks.Round)
	}
	// A passing round moves the pipeline on; the checks keep the stage they
	// ran in.
	p2 := goalBuilding(t, StagePlan, StageBuild)
	p2.HandedOff = &HandedOff{From: HandedOffFromClaudeCode}
	p2, _, _ = Apply(p2, Event{Kind: EventTurnCompleted, Turn: 2, Blocks: Blocks{Report: &Report{Summary: "done", TasksDone: true}}}, t0)
	passed, _, err := Apply(p2, Event{Kind: EventVerification, Turn: 2, Verification: &Verification{Passed: true, Results: []VerificationResult{{Command: "make test", Passed: true}}}}, t0)
	if err != nil {
		t.Fatal(err)
	}
	if passed.HandoffChecks == nil || passed.HandoffChecks.Stage != StageBuild {
		t.Fatalf("passing round: current %q, checks %+v", passed.Current, passed.HandoffChecks)
	}
	if got.hasBots() {
		t.Fatal("recording handoff checks made the pipeline read as a bot pipeline")
	}
	// The record is copied, not shared.
	c := got.clone()
	c.HandoffChecks.Results[0].ExitCode = 9
	c.HandedOff.From = "x"
	if got.HandoffChecks.Results[0].ExitCode != 0 || got.HandedOff.From != HandedOffFromClaudeCode {
		t.Fatal("clone shares the handoff record")
	}
}

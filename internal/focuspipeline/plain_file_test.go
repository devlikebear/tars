package focuspipeline

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// plainFilePipeline uses most of what a pipeline can hold, apart from bots.
func plainFilePipeline() Pipeline {
	at := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	p := NewFromTemplate("plain-1", "Ship <it> & more", WebAppTemplate(), at)
	p.Current, p.OpenGate = "make", GateBlocked
	p.Plan = &Plan{
		Goal: "g", Tasks: []PlanTask{{Title: "t", Done: "d", Stage: "make"}}, Stages: []StageID{StagePlan, "make"},
		Verify: []string{"make test"}, Limits: map[string]int{"make": 3},
		Checks: []PlanCheck{{Label: "opens", Command: "./check.sh"}}, Saved: []string{"notes"}, NotNow: []string{"login"},
	}
	p.Cards = []Card{{
		ID: "c1", Kind: CardFinding, Stage: "make", Turn: 2, Seq: 1, Iteration: 1, Title: "한글 title",
		Payload: json.RawMessage(`{"b":1,"a":"<x>"}`), State: CardDecided, Decision: "fix", CreatedAt: at, DecidedBy: AnswerPhone, DecidedAt: &at,
	}}
	p.PR = &PRInfo{Number: 7, URL: "https://example.invalid/7", State: "OPEN", Checks: []PRCheck{{Name: "test"}}, HeadSince: &at}
	p.LastFailure = &FailureFact{Command: "make test", ExitCode: 1, Excerpt: "boom"}
	p.PendingTurn, p.TurnSeq, p.QASessionID = "next", 4, "qa-1"
	p.QATurns = map[string][]int{"c1": {1, 2}}
	p.Review = ReviewState{Triage: []string{"c1"}, Fixing: true, Dismissed: []DismissedFinding{{File: "a.go", Line: 3, Title: "x"}}}
	p.SecondOpinion = &SecondOpinion{Tier: "heavy", SessionID: "so-1"}
	p.ExecTier = &ExecTier{Tier: "light", At: at}
	p.Harness, p.Promotion = &HarnessOptIn{}, &PromotionOptIn{}
	p.RepoVerify, p.BrowserCheck = []string{"make lint"}, "agent-browser"
	p.Checks = &PinnedChecks{Verify: []string{"make vet"}}
	p.Saved, p.SaveVersion, p.GoalAfterPlan = &SavedVersion{Commit: "abc", At: at}, true, true
	return StartGoal(p, 5, at)
}

// testdata/plain_file.golden is this pipeline's file as the last version
// before bots wrote it (87bd9bb8). Never write it again with newer code: a
// pipeline without bots must keep exactly these bytes.
func TestStore_PipelineWithoutBotsKeepsItsBytes(t *testing.T) {
	want, err := os.ReadFile(filepath.Join("testdata", "plain_file.golden"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "plain-1"+fileSuffix)
	s := NewStore(dir)
	if err := s.Save(plainFilePipeline()); err != nil {
		t.Fatal(err)
	}
	for _, step := range []string{"save", "update"} {
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("after %s the file is\n%s\nwant\n%s", step, got, want)
		}
		if _, _, err := s.Update("plain-1", func(p Pipeline) (Pipeline, error) { return p.clone(), nil }); err != nil {
			t.Fatal(err)
		}
	}
	p, _, err := s.Get("plain-1")
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := json.Marshal(p); !bytes.Equal(raw, want) {
		t.Fatalf("what the API sends changed:\n%s", raw)
	}
}

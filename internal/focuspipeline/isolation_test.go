package focuspipeline

import (
	"encoding/json"
	"testing"
	"time"
)

func TestIsolationFor(t *testing.T) {
	yes, no := true, false
	type want struct {
		isolate bool
		source  string
	}
	cases := []struct {
		name string
		f    IsolationFacts
		want want
	}{
		{"omitted, repo, pr stage", IsolationFacts{InRepo: true, HasPR: true}, want{true, IsolationAuto}},
		{"omitted, repo, no pr stage", IsolationFacts{InRepo: true}, want{false, IsolationAuto}},
		{"omitted, no repo, pr stage", IsolationFacts{HasPR: true}, want{false, IsolationAuto}},
		{"omitted, no repo, no pr stage", IsolationFacts{}, want{false, IsolationAuto}},
		{"explicit true, repo, pr stage", IsolationFacts{Explicit: &yes, InRepo: true, HasPR: true}, want{true, IsolationExplicit}},
		{"explicit true, repo, no pr stage", IsolationFacts{Explicit: &yes, InRepo: true}, want{true, IsolationExplicit}},
		{"explicit true, no repo", IsolationFacts{Explicit: &yes, HasPR: true}, want{true, IsolationExplicit}},
		{"explicit false, repo, pr stage", IsolationFacts{Explicit: &no, InRepo: true, HasPR: true}, want{false, IsolationExplicit}},
		{"explicit false, no repo", IsolationFacts{Explicit: &no}, want{false, IsolationExplicit}},
		{"release omitted", IsolationFacts{InRepo: true, HasPR: true, Release: true}, want{false, IsolationAuto}},
		{"release explicit true", IsolationFacts{Explicit: &yes, InRepo: true, HasPR: true, Release: true}, want{true, IsolationExplicit}},
		{"easy omitted", IsolationFacts{InRepo: true, HasPR: true, StayInFolder: true}, want{false, IsolationAuto}},
		{"easy explicit false", IsolationFacts{Explicit: &no, InRepo: true, StayInFolder: true}, want{false, IsolationExplicit}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			isolate, source := IsolationFor(c.f)
			if isolate != c.want.isolate || source != c.want.source {
				t.Fatalf("IsolationFor(%+v) = %v, %q; want %v, %q", c.f, isolate, source, c.want.isolate, c.want.source)
			}
		})
	}
}

func TestHasPRStage(t *testing.T) {
	for _, tpl := range BuiltinTemplates() {
		want := tpl.ID == DevTemplateID
		if got := tpl.HasPRStage(); got != want {
			t.Errorf("%s: HasPRStage = %v, want %v", tpl.ID, got, want)
		}
	}
}

func TestInFolderNoticeDue(t *testing.T) {
	onMain := FolderState{Branch: "main", DefaultBranch: "main"}
	feature := FolderState{Branch: "feat/x", DefaultBranch: "main"}
	dirtyFeature := FolderState{Branch: "feat/x", DefaultBranch: "main", Dirty: 3}
	cases := []struct {
		name     string
		isolate  bool
		source   string
		goalMode bool
		hasPR    bool
		state    FolderState
		want     bool
	}{
		{"explicit false, goal, pr, on default", false, IsolationExplicit, true, true, onMain, true},
		{"explicit false, goal, pr, dirty feature", false, IsolationExplicit, true, true, dirtyFeature, true},
		{"explicit false, goal, pr, clean feature", false, IsolationExplicit, true, true, feature, false},
		{"explicit false, no goal mode", false, IsolationExplicit, false, true, onMain, false},
		{"explicit false, no pr stage", false, IsolationExplicit, true, false, onMain, false},
		{"auto not isolated", false, IsolationAuto, true, true, onMain, false},
		{"isolated", true, IsolationExplicit, true, true, onMain, false},
		{"unknown default branch, clean", false, IsolationExplicit, true, true, FolderState{Branch: "main"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := InFolderNoticeDue(c.isolate, c.source, c.goalMode, c.hasPR, c.state); got != c.want {
				t.Fatalf("InFolderNoticeDue = %v, want %v", got, c.want)
			}
		})
	}
}

func TestAddInFolderNotice(t *testing.T) {
	now := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	p := AddInFolderNotice(New("s1", "goal", now), FolderState{Branch: "main", DefaultBranch: "main", Dirty: 2}, now)
	if len(p.Cards) != 1 || p.Cards[0].Kind != CardNotice || p.Cards[0].Title != NoticeWorkingInFolder {
		t.Fatalf("cards = %+v", p.Cards)
	}
	var payload map[string]any
	if err := json.Unmarshal(p.Cards[0].Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload["branch"] != "main" || payload["default_branch"] != "main" || payload["dirty_files"] != float64(2) || payload["on_default"] != true {
		t.Fatalf("payload = %v", payload)
	}
}

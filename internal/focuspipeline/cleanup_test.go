package focuspipeline

import (
	"strings"
	"testing"
	"time"
)

func warnCodes(p CleanupPlan) []string {
	var out []string
	for _, w := range p.Warnings {
		out = append(out, w.Code)
	}
	return out
}

func itemByID(p CleanupPlan, id string) (CleanupItem, bool) {
	for _, it := range p.Items {
		if it.ID == id {
			return it, true
		}
	}
	return CleanupItem{}, false
}

func TestPlanCleanupStoppedTaskRemovesEverythingItOwns(t *testing.T) {
	f := CleanupFacts{
		Action: CleanupDelete, Phase: "stopped", Repo: "/repo", DefaultBranch: "main",
		Worktree: &CleanupDirFact{Path: "/ws/wt/repo/s1"}, WorktreeBranch: "tars/session-s1",
		Branches: []CleanupBranchFact{{Name: "tars/session-s1", Exists: true}, {Name: "feat/x", Exists: true}},
		Remote:   &CleanupRemoteFact{Remote: "origin", Name: "feat/x", Known: true, Exists: true},
		PRNumber: 7, PRState: "MERGED",
		Dirs: []CleanupDirFact{{Kind: CleanupTempDir, Path: "/ws/_shared/focus-hooks/ab"}, {Kind: CleanupArtifacts, Path: "/ws/artifacts/s1", Files: 2, Bytes: 2048}},
	}
	p := PlanCleanup(f)
	if p.NeedsForce || len(p.Warnings) != 0 {
		t.Fatalf("stopped task: no warnings expected, got %+v", p.Warnings)
	}
	sel := CleanupSelected(p, nil)
	if len(sel) != 6 {
		t.Fatalf("want 6 items, got %d: %+v", len(sel), sel)
	}
	if sel[0].Kind != CleanupWorktree || sel[len(sel)-1].Kind != CleanupArtifacts {
		t.Fatalf("order wrong: %+v", sel)
	}
	if it, _ := itemByID(p, "artifacts:/ws/artifacts/s1"); !strings.Contains(it.Detail, "2.0 KB") {
		t.Fatalf("artifact detail: %q", it.Detail)
	}
	if p.Token == "" || p.Token != PlanCleanup(f).Token {
		t.Fatal("token must be stable for the same facts")
	}
}

func TestPlanCleanupWarnsAndNeedsForceWhileWorking(t *testing.T) {
	p := PlanCleanup(CleanupFacts{Action: CleanupArchive, Phase: "active", GoalMode: true, Repo: "/r",
		Worktree: &CleanupDirFact{Path: "/wt"}, Dirty: 3,
		Branches: []CleanupBranchFact{{Name: "tars/session-a", Exists: true, Unpushed: 2}}})
	if !p.NeedsForce {
		t.Fatal("an active task needs force")
	}
	got := strings.Join(warnCodes(p), ",")
	if got != "still_working,uncommitted_changes,unpushed_commits" {
		t.Fatalf("warnings: %s", got)
	}
}

func TestPlanCleanupLeavesProtectedSharedAndOpenPRBranches(t *testing.T) {
	p := PlanCleanup(CleanupFacts{Action: CleanupDelete, Phase: "finished", Repo: "/r", DefaultBranch: "trunk-x",
		Branches: []CleanupBranchFact{
			{Name: "main", Exists: true},
			{Name: "trunk-x", Exists: true},
			{Name: "shared", Exists: true},
			{Name: "here", Exists: true, CheckedOut: true},
			{Name: "gone", Exists: false},
		},
		SharedBranches: []string{"shared"},
		Remote:         &CleanupRemoteFact{Remote: "origin", Name: "feat/open", Known: true, Exists: true},
		PRNumber:       9, PRState: "OPEN",
	})
	for id, want := range map[string]string{
		"local:main": "protected branch", "local:trunk-x": "protected branch", "local:shared": "another task uses this branch",
		"local:here": "checked out in another folder", "remote:feat/open": "pull request #9 is open",
	} {
		it, ok := itemByID(p, id)
		if !ok || it.Skip != want {
			t.Errorf("%s: got %+v, want skip %q", id, it, want)
		}
	}
	if _, ok := itemByID(p, "local:gone"); ok {
		t.Error("a branch that does not exist is not listed")
	}
	if len(CleanupSelected(p, nil)) != 0 {
		t.Error("nothing is selected")
	}
	if strings.Join(warnCodes(p), ",") != WarnPROpen {
		t.Errorf("warnings: %v", warnCodes(p))
	}
}

func TestPlanCleanupRemoteUnknownAndMissing(t *testing.T) {
	p := PlanCleanup(CleanupFacts{Action: CleanupDelete, Phase: "stopped", Repo: "/r",
		Remote: &CleanupRemoteFact{Remote: "origin", Name: "feat/a", Known: false}})
	if it, _ := itemByID(p, "remote:feat/a"); it.Skip == "" {
		t.Fatal("unknown remote is skipped")
	}
	p = PlanCleanup(CleanupFacts{Action: CleanupDelete, Phase: "stopped", Repo: "/r",
		Remote: &CleanupRemoteFact{Remote: "origin", Name: "feat/a", Known: true, Exists: false}})
	if _, ok := itemByID(p, "remote:feat/a"); ok {
		t.Fatal("a remote branch that is gone is not listed")
	}
}

func TestPlanCleanupUnknownRepoTouchesNoBranch(t *testing.T) {
	p := PlanCleanup(CleanupFacts{Action: CleanupDelete, Phase: "stopped",
		Branches: []CleanupBranchFact{{Name: "tars/session-x", Exists: true}}})
	if len(CleanupSelected(p, nil)) != 0 {
		t.Fatal("no branch is deleted without a known repository")
	}
}

func TestCleanupSelectedLeavesOutRequestedItems(t *testing.T) {
	p := PlanCleanup(CleanupFacts{Action: CleanupArchive, Phase: "stopped",
		Dirs: []CleanupDirFact{{Kind: CleanupArtifacts, Path: "/a"}, {Kind: CleanupTempDir, Path: "/t"}}})
	sel := CleanupSelected(p, []string{"artifacts:/a"})
	if len(sel) != 1 || sel[0].ID != "temp_dir:/t" {
		t.Fatalf("got %+v", sel)
	}
}

func TestTokenChangesWithThePlan(t *testing.T) {
	a := PlanCleanup(CleanupFacts{Action: CleanupDelete, Phase: "stopped"})
	b := PlanCleanup(CleanupFacts{Action: CleanupArchive, Phase: "stopped"})
	c := PlanCleanup(CleanupFacts{Action: CleanupDelete, Phase: "active"})
	if a.Token == b.Token || a.Token == c.Token {
		t.Fatal("tokens must differ when the plan differs")
	}
}

func TestArchiveAndUnarchive(t *testing.T) {
	now := time.Date(2026, 12, 13, 1, 0, 0, 0, time.UTC)
	p := Pipeline{SessionID: "s"}
	a := Archive(p, now)
	if !a.Archived() || p.Archived() {
		t.Fatal("archive marks a copy")
	}
	if Unarchive(a, now).Archived() {
		t.Fatal("unarchive clears it")
	}
}

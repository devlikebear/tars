package focusprobe

import (
	"context"
	"testing"

	"github.com/devlikebear/tars/internal/focuspipeline"
)

func TestFolderState(t *testing.T) {
	ctx := context.Background()
	_, clone := pushRepos(t)

	// The clone is on feat/x; origin/HEAD names main.
	got := FolderState(ctx, clone)
	if got.Branch != "feat/x" || got.DefaultBranch != "main" || got.Dirty != 0 || got.OnDefault() {
		t.Fatalf("feature branch: %+v", got)
	}

	// origin/HEAD wins over the local names.
	gitRun(t, clone, "branch", "-q", "master", "main")
	gitRun(t, clone, "remote", "set-head", "origin", "feat/x")
	if got := FolderState(ctx, clone); got.DefaultBranch != "feat/x" || !got.OnDefault() {
		t.Fatalf("origin/HEAD at feat/x: %+v", got)
	}
	gitRun(t, clone, "remote", "set-head", "origin", "main")

	// Uncommitted changes are counted, untracked files included.
	gitRun(t, clone, "switch", "-q", "main")
	writeRepoFile(t, clone, "new.txt", "x\n")
	writeRepoFile(t, clone, "a.txt", "changed\n")
	got = FolderState(ctx, clone)
	want := focuspipeline.FolderState{Branch: "main", DefaultBranch: "main", Dirty: 2}
	if got != want || !got.OnDefault() {
		t.Fatalf("on main with changes: %+v, want %+v", got, want)
	}

	// Without origin/HEAD, a local main, else a local master.
	gitRun(t, clone, "remote", "set-head", "origin", "--delete")
	if got := FolderState(ctx, clone); got.DefaultBranch != "main" {
		t.Fatalf("no origin/HEAD: %+v", got)
	}
	gitRun(t, clone, "branch", "-q", "-m", "main", "trunk")
	if got := FolderState(ctx, clone); got.DefaultBranch != "master" || got.Branch != "trunk" {
		t.Fatalf("no main: %+v", got)
	}

	// Outside a repository nothing is known.
	if got := FolderState(ctx, t.TempDir()); got != (focuspipeline.FolderState{}) {
		t.Fatalf("not a repository: %+v", got)
	}
}

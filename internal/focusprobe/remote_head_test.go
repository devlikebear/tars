package focusprobe

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
)

func TestRemoteBranchHeadsReadsTheRemote(t *testing.T) {
	remote, clone := pushRepos(t)
	ctx := context.Background()

	heads, err := RemoteBranchHeads(ctx, clone, "origin", []string{"main", "master"})
	if err != nil {
		t.Fatal(err)
	}
	if want := head(t, clone, "origin/main"); heads["main"] != want {
		t.Fatalf("main = %q, want %q", heads["main"], want)
	}
	if oid, ok := heads["master"]; !ok || oid != "" {
		t.Fatalf("an absent branch is known to be absent: %q, %v", oid, ok)
	}

	// The remote moves: the head read changes with it.
	before := heads["main"]
	gitRun(t, clone, "switch", "-q", "main")
	commitRepoFile(t, clone, "c.txt", "third")
	gitRun(t, clone, "push", "-q", "origin", "main")
	after, err := RemoteBranchHeads(ctx, clone, "origin", []string{"main"})
	if err != nil || after["main"] == before || after["main"] != head(t, clone, "main") {
		t.Fatalf("after = %v, %v (before %s)", after, err, before)
	}

	// A remote that is not there, or an odd argument, is "unreadable", never
	// a guess.
	for _, r := range []string{"nope", filepath.Join(filepath.Dir(remote), "missing.git"), "", "--upload-pack=x"} {
		if _, err := RemoteBranchHeads(ctx, clone, r, []string{"main"}); !errors.Is(err, ErrRemoteUnreadable) {
			t.Errorf("remote %q: err = %v", r, err)
		}
	}
	if _, err := RemoteBranchHeads(ctx, clone, "origin", []string{"-x"}); !errors.Is(err, ErrRemoteUnreadable) {
		t.Errorf("odd branch: err = %v", err)
	}
}

func TestBranchAndRemoteReads(t *testing.T) {
	_, clone := pushRepos(t)
	ctx := context.Background()
	if got := CurrentBranch(ctx, clone); got != "feat/x" {
		t.Fatalf("branch = %q", got)
	}
	if got := RemoteNames(ctx, clone); !slices.Equal(got, []string{"origin"}) {
		t.Fatalf("remotes = %v", got)
	}
	if got := DefaultBranchNames(ctx, clone, "origin"); !slices.Equal(got, []string{"main"}) {
		t.Fatalf("defaults = %v", got)
	}
	if got := DefaultBranchNames(ctx, clone, "nope"); !slices.Equal(got, []string{"main", "master"}) {
		t.Fatalf("fallback defaults = %v", got)
	}
	gitRun(t, clone, "checkout", "-q", "--detach")
	if got := CurrentBranch(ctx, clone); got != "" {
		t.Fatalf("detached branch = %q", got)
	}
}

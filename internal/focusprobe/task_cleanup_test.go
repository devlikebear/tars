package focusprobe

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestIsBranchName(t *testing.T) {
	for name, want := range map[string]bool{
		"tars/session-abc": true, "feat/x_y.z": true, "-D": false, "a..b": false, "a b": false,
		"": false, "/x": false, "x/": false, "x.lock": false, "x;rm": false,
	} {
		if got := IsBranchName(name); got != want {
			t.Errorf("IsBranchName(%q) = %v, want %v", name, got, want)
		}
	}
	if IsRemoteName("a/b") || IsRemoteName("--upload-pack=x") || !IsRemoteName("origin") {
		t.Error("remote names")
	}
}

func TestTaskCleanupGitFacts(t *testing.T) {
	ctx := context.Background()
	repo, _ := focusReviewRepo(t)
	remote := t.TempDir()
	gitRun(t, remote, "init", "-q", "--bare", "-b", "main")
	gitRun(t, repo, "remote", "add", "origin", remote)
	gitRun(t, repo, "push", "-q", "origin", "main")
	gitRun(t, repo, "remote", "set-head", "origin", "main")

	if got := DefaultBranch(ctx, repo); got != "main" {
		t.Fatalf("default branch = %q", got)
	}
	gitRun(t, repo, "branch", "feat/a")
	if !BranchExists(ctx, repo, "feat/a") || BranchExists(ctx, repo, "nope") {
		t.Fatal("branch exists")
	}
	if !BranchCheckedOutElsewhere(ctx, repo, "main", "") {
		t.Fatal("main is checked out in the repo")
	}
	if BranchCheckedOutElsewhere(ctx, repo, "main", repo) {
		t.Fatal("the excepted checkout does not count")
	}
	// A commit only on feat/a is unpushed.
	gitRun(t, repo, "switch", "-q", "feat/a")
	writeRepoFile(t, repo, "new.txt", "x\n")
	gitRun(t, repo, "add", "-A")
	gitRun(t, repo, "commit", "-q", "-m", "new")
	if n := UnpushedCommits(ctx, repo, "feat/a"); n != 1 {
		t.Fatalf("unpushed = %d", n)
	}
	writeRepoFile(t, repo, "dirty.txt", "y\n")
	if n := DirtyFiles(ctx, repo); n != 1 {
		t.Fatalf("dirty = %d", n)
	}
	gitRun(t, repo, "push", "-q", "origin", "feat/a")
	if ok, known := RemoteBranchExists(ctx, repo, "origin", "feat/a"); !ok || !known {
		t.Fatalf("remote branch: %v %v", ok, known)
	}
	if err := DeleteRemoteBranch(ctx, repo, "origin", "feat/a"); err != nil {
		t.Fatal(err)
	}
	if ok, known := RemoteBranchExists(ctx, repo, "origin", "feat/a"); ok || !known {
		t.Fatalf("remote branch after delete: %v %v", ok, known)
	}
	if _, known := RemoteBranchExists(ctx, repo, "nowhere", "feat/a"); known {
		t.Fatal("a missing remote is unknown")
	}
	gitRun(t, repo, "switch", "-q", "main")
	if err := DeleteLocalBranch(ctx, repo, "feat/a"); err != nil {
		t.Fatal(err)
	}
	if BranchExists(ctx, repo, "feat/a") {
		t.Fatal("local branch deleted")
	}
	if DeleteLocalBranch(ctx, repo, "-D") == nil || DeleteRemoteBranch(ctx, repo, "origin", "--all") == nil {
		t.Fatal("option-shaped names are refused")
	}
}

func TestDirUsage(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a"), []byte("1234"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "s"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "s", "b"), []byte("12"), 0o600); err != nil {
		t.Fatal(err)
	}
	files, bytes, ok := DirUsage(dir)
	if !ok || files != 2 || bytes != 6 {
		t.Fatalf("got %d %d %v", files, bytes, ok)
	}
	if _, _, ok := DirUsage(filepath.Join(dir, "missing")); ok {
		t.Fatal("missing dir")
	}
}

package sessionworktree

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func carryRepo(t *testing.T) string {
	t.Helper()
	clone, _ := newRepoWithRemote(t)
	write(t, filepath.Join(clone, "tracked.txt"), "one\n")
	run(t, clone, "add", "-A")
	run(t, clone, "commit", "-q", "-m", "tracked")
	return clone
}

func TestCreateBaseHeadBranchesFromHEAD(t *testing.T) {
	clone := carryRepo(t)
	head := gitOut(t, clone, "rev-parse", "HEAD")
	m := New(filepath.Join(t.TempDir(), "worktrees"))
	created, err := m.Create(context.Background(), CreateRequest{SessionID: "s1", SourceDir: clone, Base: BaseHead})
	if err != nil {
		t.Fatal(err)
	}
	if created.Base.Commit != head || created.Base.Ref != "" || created.Base.Fallback != "" || created.Base.Carried != "" {
		t.Fatalf("base = %+v, want plain HEAD %s", created.Base, head)
	}
}

func TestCreateCarryApplied(t *testing.T) {
	ctx := context.Background()
	clone := carryRepo(t)
	write(t, filepath.Join(clone, "tracked.txt"), "one\ntwo\n")
	write(t, filepath.Join(clone, "added.txt"), "new\n")
	run(t, clone, "add", "added.txt")
	carry := gitOut(t, clone, "stash", "create")
	if carry == "" {
		t.Fatal("stash create made nothing")
	}
	status := run(t, clone, "status", "--porcelain")
	stashes := run(t, clone, "stash", "list")

	m := New(filepath.Join(t.TempDir(), "worktrees"))
	created, err := m.Create(ctx, CreateRequest{SessionID: "s1", SourceDir: clone, Base: BaseHead, Carry: carry})
	if err != nil {
		t.Fatal(err)
	}
	if created.Base.Carried != carry {
		t.Fatalf("carried = %q, want %q", created.Base.Carried, carry)
	}
	wtPath := created.Worktree.Path
	if b, _ := os.ReadFile(filepath.Join(wtPath, "tracked.txt")); strings.ReplaceAll(string(b), "\r\n", "\n") != "one\ntwo\n" {
		t.Fatalf("tracked.txt = %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(wtPath, "added.txt")); strings.ReplaceAll(string(b), "\r\n", "\n") != "new\n" {
		t.Fatalf("added.txt = %q", b)
	}
	if got := gitOut(t, wtPath, "rev-parse", "HEAD"); got != created.Worktree.BaseCommit {
		t.Fatalf("worktree HEAD moved to %s: carried changes must stay uncommitted", got)
	}
	if strings.TrimSpace(run(t, wtPath, "status", "--porcelain")) == "" {
		t.Fatal("worktree has no uncommitted changes")
	}
	if got := run(t, clone, "status", "--porcelain"); got != status {
		t.Fatalf("source status changed:\n%s\nwas:\n%s", got, status)
	}
	if got := run(t, clone, "stash", "list"); got != stashes {
		t.Fatalf("stash list changed: %q", got)
	}
}

func TestCreateCarryRefusedAndCleanedUp(t *testing.T) {
	ctx := context.Background()
	clone := carryRepo(t)
	write(t, filepath.Join(clone, "tracked.txt"), "changed\n")
	stale := gitOut(t, clone, "stash", "create")
	run(t, clone, "checkout", "-q", "--", "tracked.txt")
	write(t, filepath.Join(clone, "later.txt"), "x\n")
	run(t, clone, "add", "-A")
	run(t, clone, "commit", "-q", "-m", "moves HEAD")
	head := gitOut(t, clone, "rev-parse", "HEAD")

	cases := map[string]string{
		"stale":        stale,
		"not a commit": gitOut(t, clone, "rev-parse", "HEAD:"),
		"unknown":      strings.Repeat("a", 40),
	}
	for name, carry := range cases {
		root := filepath.Join(t.TempDir(), "worktrees")
		m := New(root)
		_, err := m.Create(ctx, CreateRequest{SessionID: "s1", SourceDir: clone, Base: BaseHead, Carry: carry})
		if !errors.Is(err, ErrCarryStale) {
			t.Fatalf("%s: err = %v, want ErrCarryStale", name, err)
		}
		if out := run(t, clone, "branch", "--list", BranchPrefix+"*"); strings.TrimSpace(out) != "" {
			t.Fatalf("%s: branch left behind: %s", name, out)
		}
		if out := run(t, clone, "worktree", "list", "--porcelain"); strings.Count(out, "worktree ") != 1 {
			t.Fatalf("%s: worktree left registered: %s", name, out)
		}
		if recs, _ := m.Records(); len(recs) != 0 {
			t.Fatalf("%s: record left behind", name)
		}
		if entries, _ := filepath.Glob(filepath.Join(root, "*", "s1")); len(entries) != 0 {
			t.Fatalf("%s: worktree folder left behind: %v", name, entries)
		}
		if got := gitOut(t, clone, "rev-parse", "HEAD"); got != head {
			t.Fatalf("%s: HEAD changed", name)
		}
	}
}

func TestCreateCarryRefusesNonShaWithoutGit(t *testing.T) {
	clone := carryRepo(t)
	m := New(filepath.Join(t.TempDir(), "worktrees"))
	for _, carry := range []string{"--help", "HEAD", "abc"} {
		_, err := m.Create(context.Background(), CreateRequest{SessionID: "s1", SourceDir: clone, Base: BaseHead, Carry: carry})
		if !errors.Is(err, ErrCarryStale) {
			t.Fatalf("carry %q: err = %v, want ErrCarryStale", carry, err)
		}
	}
}

// gitOut runs git and returns its trimmed stdout only: on Windows git also
// prints CRLF warnings on stderr, which must never end up in a sha.
func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

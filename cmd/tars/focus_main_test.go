package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/focusprobe"
)

// The hook's command: a deletion is refused and marked; a new branch goes
// through; a hook that cannot leave its mark refuses.
func TestFocusPrePush(t *testing.T) {
	// No repository here: git fails and main/master are the default
	// branches. Keep git away from the person's own config all the same.
	root := t.TempDir()
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "xdg"))
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(root, "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	ctx, dir, now := context.Background(), t.TempDir(), time.Now()
	zero := strings.Repeat("0", 40)
	sha := strings.Repeat("a", 40)
	marks := filepath.Join(t.TempDir(), "marks")

	var stderr bytes.Buffer
	del := "(delete) " + zero + " refs/heads/old " + sha + "\n"
	if err := focusPrePush(ctx, strings.NewReader(del), &stderr, "origin", "", dir, marks, "", now); err == nil {
		t.Fatal("a deletion went through")
	}
	if !strings.Contains(stderr.String(), "refused delete of refs/heads/old") {
		t.Fatalf("stderr = %q", stderr.String())
	}
	if got := focusprobe.TakePushRefusals(marks); len(got) != 1 || got[0].Kind != focuspipeline.PushDelete {
		t.Fatalf("marks = %+v", got)
	}

	fresh := "refs/heads/feat " + sha + " refs/heads/feat " + zero + "\n"
	if err := focusPrePush(ctx, strings.NewReader(fresh), &stderr, "origin", "", dir, marks, "", now); err != nil {
		t.Fatalf("a new branch: %v", err)
	}
	if err := focusPrePush(ctx, strings.NewReader(del), &stderr, "origin", "", dir, marks, focuspipeline.PushDelete, now); err != nil {
		t.Fatalf("allowed once: %v", err)
	}
	if err := focusPrePush(ctx, strings.NewReader(del), &stderr, "origin", "", dir, "", "", now); err == nil {
		t.Fatal("refused without marks went through")
	}
	if err := focusPrePush(ctx, strings.NewReader(fresh), &stderr, "origin", "", dir, "", "", now); err != nil {
		t.Fatalf("nothing to refuse without marks: %v", err)
	}
	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := focusPrePush(ctx, strings.NewReader(del), &stderr, "origin", "", dir, filepath.Join(blocked, "marks"), "", now); err == nil {
		t.Fatal("a hook that could not mark went through")
	}
	cmd := newFocusCommand(&stderr)
	if !cmd.Hidden || len(cmd.Commands()) != 1 {
		t.Fatal("focus command shape")
	}
}

// isolateFocusGit keeps git away from the person's own config and from a
// hook setting the test run may have inherited from an agent's turn.
func isolateFocusGit(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	global := filepath.Join(root, "gitconfig")
	if err := os.WriteFile(global, []byte("[user]\n\temail = t@example.com\n\tname = t\n[commit]\n\tgpgsign = false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "xdg"))
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "GIT_CONFIG_COUNT") || strings.HasPrefix(k, "GIT_CONFIG_KEY_") || strings.HasPrefix(k, "GIT_CONFIG_VALUE_") || strings.HasPrefix(k, "TARS_FOCUS_HOOK_") {
			t.Setenv(k, "")
			_ = os.Unsetenv(k)
		}
	}
}

func focusGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// From a session worktree, a push to main is refused and the mark says
// which checkout pushed where.
func TestFocusPrePushFromAWorktreeRecordsItsOrigin(t *testing.T) {
	isolateFocusGit(t)
	root := t.TempDir()
	remote := filepath.Join(root, "remote.git")
	clone := filepath.Join(root, "clone")
	wt := filepath.Join(root, "wt")
	focusGit(t, root, "init", "-q", "--bare", "-b", "main", remote)
	focusGit(t, root, "init", "-q", "-b", "main", clone)
	focusGit(t, clone, "commit", "-q", "--allow-empty", "-m", "first")
	focusGit(t, clone, "remote", "add", "origin", remote)
	focusGit(t, clone, "push", "-q", "origin", "main")
	focusGit(t, clone, "worktree", "add", "-q", "-b", "feat/task", wt)
	focusGit(t, wt, "commit", "-q", "--allow-empty", "-m", "second")
	local := focusGit(t, wt, "rev-parse", "HEAD")
	base := focusGit(t, wt, "rev-parse", "main")

	marks := filepath.Join(t.TempDir(), "marks")
	var stderr bytes.Buffer
	line := "refs/heads/feat/task " + local + " refs/heads/main " + base + "\n"
	if err := focusPrePush(context.Background(), strings.NewReader(line), &stderr, "origin", remote, wt, marks, "", time.Now()); err == nil {
		t.Fatal("a push to main went through")
	}
	got := focusprobe.TakePushRefusals(marks)
	if len(got) != 1 || got[0].Kind != focuspipeline.PushDefaultBranch || got[0].URL != remote || !focusprobe.SameRepository(got[0].Repo, wt) {
		t.Fatalf("marks = %+v", got)
	}
}

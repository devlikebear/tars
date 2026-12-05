package main

import (
	"bytes"
	"context"
	"os"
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
	if err := focusPrePush(ctx, strings.NewReader(del), &stderr, "origin", dir, marks, "", now); err == nil {
		t.Fatal("a deletion went through")
	}
	if !strings.Contains(stderr.String(), "refused delete of refs/heads/old") {
		t.Fatalf("stderr = %q", stderr.String())
	}
	if got := focusprobe.TakePushRefusals(marks); len(got) != 1 || got[0].Kind != focuspipeline.PushDelete {
		t.Fatalf("marks = %+v", got)
	}

	fresh := "refs/heads/feat " + sha + " refs/heads/feat " + zero + "\n"
	if err := focusPrePush(ctx, strings.NewReader(fresh), &stderr, "origin", dir, marks, "", now); err != nil {
		t.Fatalf("a new branch: %v", err)
	}
	if err := focusPrePush(ctx, strings.NewReader(del), &stderr, "origin", dir, marks, focuspipeline.PushDelete, now); err != nil {
		t.Fatalf("allowed once: %v", err)
	}
	if err := focusPrePush(ctx, strings.NewReader(del), &stderr, "origin", dir, "", "", now); err == nil {
		t.Fatal("refused without marks went through")
	}
	if err := focusPrePush(ctx, strings.NewReader(fresh), &stderr, "origin", dir, "", "", now); err != nil {
		t.Fatalf("nothing to refuse without marks: %v", err)
	}
	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := focusPrePush(ctx, strings.NewReader(del), &stderr, "origin", dir, filepath.Join(blocked, "marks"), "", now); err == nil {
		t.Fatal("a hook that could not mark went through")
	}
	cmd := newFocusCommand(&stderr)
	if !cmd.Hidden || len(cmd.Commands()) != 1 {
		t.Fatal("focus command shape")
	}
}

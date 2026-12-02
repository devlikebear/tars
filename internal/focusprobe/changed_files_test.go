package focusprobe

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestChangedFilesSinceItsBase(t *testing.T) {
	repo := t.TempDir()
	gitRun(t, repo, "init", "-q")
	gitRun(t, repo, "config", "user.email", "test@example.invalid")
	gitRun(t, repo, "config", "user.name", "test")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, repo, "add", ".")
	gitRun(t, repo, "commit", "-q", "-m", "base")
	base := strings.TrimSpace(gitRun(t, repo, "rev-parse", "HEAD"))
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("changed SECRET-CONTENT"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "new.txt"), []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	files, ok := ChangedFiles(context.Background(), repo, base)
	if !ok || strings.Join(files, ",") != "a.txt,new.txt" {
		t.Fatalf("files = %v %v", files, ok)
	}
	// A base that is not a commit id is HEAD, never passed to git as given.
	if files, ok := ChangedFiles(context.Background(), repo, "--output=/tmp/x"); !ok || len(files) != 2 {
		t.Fatalf("odd base = %v %v", files, ok)
	}
	if _, ok := ChangedFiles(context.Background(), t.TempDir(), base); ok {
		t.Fatal("not a repository")
	}
	if _, ok := ChangedFiles(context.Background(), "", base); ok {
		t.Fatal("no folder")
	}
}

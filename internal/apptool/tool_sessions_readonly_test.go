package apptool

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/session"
)

type treeFact struct {
	dir     bool
	content string
	modTime time.Time
}

func treeOf(t *testing.T, root string) map[string]treeFact {
	t.Helper()
	out := map[string]treeFact{}
	if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		fact := treeFact{dir: d.IsDir(), modTime: info.ModTime()}
		if !d.IsDir() {
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			fact.content = string(raw)
		}
		out[rel] = fact
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// The session tool's list and history actions are allowed without asking
// in a read-only chat (pkg/tools.readOnlyActions), so they must write
// nothing — not even the normalizing Get and List do: no index rewrite, no
// artifact folder created, no legacy folder moved.
func TestSessionToolListAndHistoryWriteNothing(t *testing.T) {
	root := t.TempDir()
	sessionsDir := filepath.Join(root, "sessions")
	if err := os.MkdirAll(sessionsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	index := map[string]session.Session{
		"a": {ID: "a", Title: "needs lineage", ParentSessionID: "  p  "},
	}
	raw, _ := json.Marshal(index)
	if err := os.WriteFile(filepath.Join(sessionsDir, "sessions.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sessionsDir, "a.jsonl"), []byte(`{"role":"user","content":"hello"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(root, "workspace", "artifacts", "a")
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "note.md"), []byte("legacy"), 0o644); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Hour).Truncate(time.Second)
	_ = filepath.WalkDir(root, func(path string, _ fs.DirEntry, _ error) error { return os.Chtimes(path, past, past) })
	before := treeOf(t, root)

	tool := NewSessionTool(session.NewStore(root), nil, nil)
	for _, args := range []string{
		`{"action":"list"}`,
		`{"action":"history","session_id":"a"}`,
	} {
		res, err := tool.Execute(context.Background(), json.RawMessage(args))
		if err != nil || res.IsError {
			t.Fatalf("%s: %+v %v", args, res, err)
		}
		text := res.Content[0].Text
		if !strings.Contains(text, `"a"`) {
			t.Fatalf("%s answered %s", args, text)
		}
	}
	if after := treeOf(t, root); !reflect.DeepEqual(before, after) {
		t.Fatalf("the workspace changed:\nbefore %+v\nafter  %+v", before, after)
	}
}

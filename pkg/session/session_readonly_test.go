package session

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"
)

type fileFact struct {
	dir     bool
	content string
	modTime time.Time
}

// snapshotTree records every path under root with its content and mtime.
func snapshotTree(t *testing.T, root string) map[string]fileFact {
	t.Helper()
	out := map[string]fileFact{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		fact := fileFact{dir: d.IsDir(), modTime: info.ModTime()}
		if !d.IsDir() {
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			fact.content = string(raw)
		}
		out[rel] = fact
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func assertTreeUnchanged(t *testing.T, before, after map[string]fileFact) {
	t.Helper()
	if reflect.DeepEqual(before, after) {
		return
	}
	var paths []string
	for p := range before {
		paths = append(paths, p)
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	for _, p := range paths {
		if !reflect.DeepEqual(before[p], after[p]) {
			t.Errorf("%s changed: before %+v, after %+v", p, before[p], after[p])
		}
	}
}

// readOnlyFixture writes an index whose records Get and List would
// normalize and save, with no artifact folder and a legacy one to migrate.
func readOnlyFixture(t *testing.T) (*Store, string) {
	t.Helper()
	root := t.TempDir()
	store := NewStore(root)
	if err := os.MkdirAll(store.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	index := map[string]Session{
		"a": {ID: "a", Title: "needs lineage", ParentSessionID: "  p  "},
		"b": {ID: "b", Title: "hidden", Hidden: true},
	}
	raw, err := json.MarshalIndent(index, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.indexPath(), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.TranscriptPath("a"), []byte(`{"role":"user","content":"hi"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(root, "workspace", "artifacts", "a")
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "note.md"), []byte("legacy"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Push every mtime into the past so a rewrite cannot hide in the same tick.
	past := time.Now().Add(-time.Hour).Truncate(time.Second)
	_ = filepath.WalkDir(root, func(path string, _ fs.DirEntry, _ error) error {
		return os.Chtimes(path, past, past)
	})
	return store, root
}

func TestReadOnlyReadsLeaveTheWorkspaceUnchanged(t *testing.T) {
	store, root := readOnlyFixture(t)
	before := snapshotTree(t, root)

	list, err := store.ListReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.GetReadOnly("a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetReadOnly("missing"); err != ErrSessionNotFound {
		t.Fatalf("missing session: %v", err)
	}
	if _, err := store.GetReadOnly("b"); err != nil {
		t.Fatalf("hidden session: %v", err)
	}
	if _, err := ReadMessages(store.TranscriptPath("a")); err != nil {
		t.Fatal(err)
	}
	assertTreeUnchanged(t, before, snapshotTree(t, root))

	if len(list) != 1 || list[0].ID != "a" || list[0].RootSessionID != "a" || list[0].ParentSessionID != "p" {
		t.Fatalf("list = %+v", list)
	}

	// The read-only answers are what Get and List give, which still do
	// their saving and migrating.
	full, err := store.Get("a")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, full) {
		t.Fatalf("GetReadOnly = %+v\nGet         = %+v", got, full)
	}
	listed, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].RootSessionID != list[0].RootSessionID || listed[0].ParentSessionID != list[0].ParentSessionID {
		t.Fatalf("List = %+v, ListReadOnly = %+v", listed, list)
	}
	if _, err := os.Stat(filepath.Join(root, "artifacts", "a", "note.md")); err != nil {
		t.Fatalf("Get no longer migrates the legacy artifact folder: %v", err)
	}
	if after := snapshotTree(t, root); reflect.DeepEqual(before, after) {
		t.Fatal("Get and List saved nothing: the fixture does not need normalizing")
	}
}

func TestReadOnlyReadsWithoutAnIndex(t *testing.T) {
	root := t.TempDir()
	store := NewStore(root)
	before := snapshotTree(t, root)
	if list, err := store.ListReadOnly(); err != nil || len(list) != 0 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if _, err := store.GetReadOnly("x"); err != ErrSessionNotFound {
		t.Fatalf("get: %v", err)
	}
	assertTreeUnchanged(t, before, snapshotTree(t, root))
}

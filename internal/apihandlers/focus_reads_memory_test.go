package apihandlers

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/devmemory"
	"github.com/devlikebear/tars/internal/focuspipeline"
)

// The memory route lists the memories the pipeline in the path recorded
// that are still stored, and reaches nothing through a session that is no
// pipeline.
func TestFocusReadsMemory(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", filepath.Join(tmp, "home"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "xdg"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(tmp, "claude"))
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(tmp, "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	f := newFocusReadsFixture(t, false)
	workspace := f.sessions.WorkspaceDir()

	// Before anything is recorded: an empty list.
	rec := f.get(t, "/v1/focus/pipelines/"+f.pipeline.ID+"/memory")
	if rec.Code != http.StatusOK || rec.Body.String() != "{\"items\":[]}\n" {
		t.Fatalf("empty: %d %s", rec.Code, rec.Body.String())
	}

	seen := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	repo := devmemory.Memory{ID: "m_a", Kind: "pitfall", Text: "Run make test.", State: devmemory.StateConfirmed, LastSeen: seen,
		Sources: []devmemory.MemorySource{{NoteID: "n1", SessionID: "s1"}, {NoteID: "n2", SessionID: "s2"}}}
	other := devmemory.Memory{ID: "m_other", Kind: "fact", Text: "Another pipeline's.", State: devmemory.StateConfirmed, LastSeen: seen}
	dev := devmemory.Memory{ID: "d_a", Kind: "convention", Text: "Small commits.", State: devmemory.StateConfirmed, RepoKeys: []string{"a", "b", "c"}, LastSeen: seen}
	if err := devmemory.SaveMemory(workspace, "app-1a2b3c4d", devmemory.MemoryFile{Version: 1, Memories: []devmemory.Memory{repo, other}}); err != nil {
		t.Fatal(err)
	}
	if err := devmemory.SaveMemory(workspace, devmemory.DeveloperKey, devmemory.MemoryFile{Version: 1, Memories: []devmemory.Memory{dev}}); err != nil {
		t.Fatal(err)
	}
	store := focuspipeline.NewStore(filepath.Join(workspace, "sessions"))
	if _, _, err := store.Update(f.pipeline.ID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		p.MemoryUsed = []string{"m_a", "m_forgotten", "d_a"}
		return p, nil
	}); err != nil {
		t.Fatal(err)
	}

	rec = f.get(t, "/v1/focus/pipelines/"+f.pipeline.ID+"/memory")
	var body struct {
		Items []focusMemoryItem `json:"items"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &body) != nil {
		t.Fatalf("read: %d %s", rec.Code, rec.Body.String())
	}
	want := []focusMemoryItem{
		{ID: "m_a", Kind: "pitfall", Text: "Run make test.", Sessions: 2, LastSeen: seen},
		{ID: "d_a", Kind: "convention", Text: "Small commits.", Sessions: 3, LastSeen: seen},
	}
	if len(body.Items) != len(want) {
		t.Fatalf("items %+v", body.Items)
	}
	for i := range want {
		if body.Items[i] != want[i] {
			t.Fatalf("item %d = %+v, want %+v", i, body.Items[i], want[i])
		}
	}

	// A Q&A or ordinary session is no pipeline: 404, whatever is stored.
	for _, id := range []string{f.qa.ID, f.plain.ID, "nope"} {
		if rec := f.get(t, "/v1/focus/pipelines/"+id+"/memory"); rec.Code != http.StatusNotFound {
			t.Fatalf("%s: %d %s", id, rec.Code, rec.Body.String())
		}
	}
}

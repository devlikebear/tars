package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/devmemory"
)

// seedDevMemory stores one L1 note and a confirmed and a candidate memory
// for the fixture's repository, and returns the two memory ids.
func seedDevMemory(t *testing.T, f devMemoryCLIFixture) (confirmed, candidate string) {
	t.Helper()
	key := devmemory.RepoKey(f.repo)
	end := time.Now().UTC().Add(-time.Hour)
	note := devmemory.StoredNote{ID: "n_1", Kind: "convention", Text: "Run make test before pushing.", Quote: "a quote of twenty characters or more",
		Scope: devmemory.ScopeRepo, Tool: devmemory.ToolClaudeCode, SessionID: "s1", SessionEnd: end, ExtractedAt: end}
	if _, err := devmemory.AddNotes(f.workspace, f.repo, []devmemory.StoredNote{note}); err != nil {
		t.Fatal(err)
	}
	src := func(noteID, session string) devmemory.MemorySource {
		return devmemory.MemorySource{NoteID: noteID, Tool: devmemory.ToolClaudeCode, SessionID: session, SessionEnd: end, Quote: note.Quote}
	}
	file := devmemory.MemoryFile{Memories: []devmemory.Memory{
		{ID: "m_confirmed", Kind: "convention", Text: note.Text, State: devmemory.StateConfirmed, Sources: []devmemory.MemorySource{src("n_1", "s1"), src("n_2", "s2")}, FirstSeen: end, LastSeen: end},
		{ID: "m_candidate", Kind: "pitfall", Text: "Port 43180 may be taken.", State: devmemory.StateCandidate, Sources: []devmemory.MemorySource{src("n_3", "s3")}, FirstSeen: end, LastSeen: end},
	}}
	if err := devmemory.WithMemoryLock(f.workspace, func() error { return devmemory.SaveMemory(f.workspace, key, file) }); err != nil {
		t.Fatal(err)
	}
	return "m_confirmed", "m_candidate"
}

func TestMemoryDevListPinForget(t *testing.T) {
	f := newDevMemoryCLIFixture(t)
	out, err := runMemory(t, "dev", "list", "--config", f.config)
	if err != nil || !strings.Contains(out, "No confirmed development memories") {
		t.Fatalf("empty: %q %v", out, err)
	}
	confirmed, candidate := seedDevMemory(t, f)

	out, err = runMemory(t, "dev", "list", "--config", f.config)
	if err != nil || !strings.Contains(out, confirmed) || strings.Contains(out, candidate) || !strings.Contains(out, "2 sessions") {
		t.Fatalf("list: %q %v", out, err)
	}
	if strings.Contains(out, "quote of twenty") {
		t.Fatalf("a quote was printed: %q", out)
	}
	out, err = runMemory(t, "dev", "list", "--all", "--repo", f.repo, "--config", f.config)
	if err != nil || !strings.Contains(out, candidate) {
		t.Fatalf("--all: %q %v", out, err)
	}
	out, err = runMemory(t, "dev", "list", "--all", "--repo", f.root, "--config", f.config)
	if err != nil || strings.Contains(out, candidate) {
		t.Fatalf("another repo: %q %v", out, err)
	}
	out, err = runMemory(t, "dev", "list", "--all", "--json", "--config", f.config)
	var rows []map[string]any
	if err != nil || json.Unmarshal([]byte(out), &rows) != nil || len(rows) != 2 {
		t.Fatalf("json: %q %v", out, err)
	}

	out, err = runMemory(t, "dev", "pin", candidate, "--config", f.config)
	if err != nil || !strings.Contains(out, "Pinned "+candidate) {
		t.Fatalf("pin: %q %v", out, err)
	}
	if out, _ = runMemory(t, "dev", "list", "--config", f.config); !strings.Contains(out, "confirmed, pinned") {
		t.Fatalf("after pin: %q", out)
	}
	if out, err = runMemory(t, "dev", "status", "--config", f.config); err != nil || !strings.Contains(out, "2 confirmed, 0 candidates") || !strings.Contains(out, "Confirm sessions: 2") {
		t.Fatalf("status: %q %v", out, err)
	}

	out, err = runMemory(t, "dev", "forget", confirmed, "--config", f.config)
	if err != nil || !strings.Contains(out, "1 memories and 1 notes removed, 1 fingerprints") {
		t.Fatalf("forget: %q %v", out, err)
	}
	forgotten, err := devmemory.LoadForgotten(f.workspace)
	if err != nil || !forgotten[devmemory.Fingerprint("Run make test before pushing.")] {
		t.Fatalf("forgotten = %v %v", forgotten, err)
	}
	if _, err := runMemory(t, "dev", "forget", confirmed, "--config", f.config); err == nil {
		t.Fatal("forgetting twice did not fail")
	}
	if _, err := runMemory(t, "dev", "pin", "m_none", "--config", f.config); err == nil {
		t.Fatal("pinning an unknown id did not fail")
	}
}

func TestDoctorDevMemoryShowsMemoryCounts(t *testing.T) {
	f := newDevMemoryCLIFixture(t)
	seedDevMemory(t, f)
	if err := devmemory.AppendRun(f.workspace, devmemory.RunRecord{At: time.Now(), Trigger: "nightly", Calls: 1, Matched: 1}); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{}
	cfg.WorkspaceDir = f.workspace
	cfg.DevMemoryEnabled = true
	var r doctorReport
	checkDoctorDevMemory(&r, cfg)
	if len(r.checks) != 1 || !strings.Contains(r.checks[0].detail, "1 confirmed, 1 candidates") || !strings.Contains(r.checks[0].detail, "1 matched") {
		t.Fatalf("checks = %+v", r.checks)
	}
}

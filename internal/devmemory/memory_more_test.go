package devmemory

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestLatestToolAndSeenAt(t *testing.T) {
	if TextToolOf(Memory{}) != "" {
		t.Fatal("no sources has a tool")
	}
	m := Memory{Sources: []MemorySource{
		{Tool: ToolClaudeCode, SessionEnd: testNow.Add(-2 * time.Hour)},
		{Tool: ToolCodex, SessionEnd: testNow},
		{Tool: ToolClaudeCode, SessionEnd: testNow.Add(-time.Hour)},
	}}
	if TextToolOf(m) != ToolCodex {
		t.Fatalf("latest = %s", TextToolOf(m))
	}
	m.TextTool = ToolClaudeCode
	if TextToolOf(m) != ToolClaudeCode {
		t.Fatal("a recorded text tool wins")
	}
	if got := NewMemory("m", "fact", "t", MemorySource{NoteID: "n", SessionEnd: testNow.Add(-45 * 24 * time.Hour)}, testNow); !got.LastSeen.Equal(testNow) {
		t.Fatalf("a memory is seen when it was extracted: %v", got.LastSeen)
	}
}

func TestRunRecordChanged(t *testing.T) {
	for _, tc := range []struct {
		r    RunRecord
		want bool
	}{
		{RunRecord{}, false},
		{RunRecord{NotesKept: 1}, true},
		{RunRecord{NotesPruned: 1}, true},
		{RunRecord{StaleNow: 1}, true},
		{RunRecord{PromotedToDeveloper: 1}, true},
		{RunRecord{Calls: 3}, false},
	} {
		if tc.r.Changed() != tc.want {
			t.Fatalf("%+v changed = %v", tc.r, !tc.want)
		}
	}
}

func TestFormatMemoryCounts(t *testing.T) {
	if got := FormatMemoryCounts(nil); got != "no memories yet" {
		t.Fatal(got)
	}
	got := FormatMemoryCounts([]MemoryCount{{Key: "app-1", Confirmed: 2, Candidates: 1, Stale: 1}, {Key: "empty-2"}, {Key: DeveloperKey, Confirmed: 1}})
	if got != "app-1 2 confirmed, 1 candidates (1 stale); developer 1 confirmed, 0 candidates" {
		t.Fatal(got)
	}
}

func TestListMemoriesOrderAndDeveloper(t *testing.T) {
	f := newFixture(t)
	day := 24 * time.Hour
	repo := MemoryFile{Memories: []Memory{
		{ID: "old", State: StateConfirmed, LastSeen: testNow.Add(-2 * day)},
		{ID: "stale", State: StateConfirmed, Stale: true, LastSeen: testNow},
		{ID: "new", State: StateConfirmed, LastSeen: testNow},
		{ID: "pinned", State: StateConfirmed, Pinned: true, LastSeen: testNow.Add(-5 * day)},
		{ID: "cand", State: StateCandidate, LastSeen: testNow},
	}}
	dev := MemoryFile{Memories: []Memory{{ID: "d", State: StateConfirmed, RepoKeys: []string{"a", "b"}}}}
	if err := WithMemoryLock(f.workspace, func() error {
		if err := SaveMemory(f.workspace, "app-1", repo); err != nil {
			return err
		}
		return SaveMemory(f.workspace, DeveloperKey, dev)
	}); err != nil {
		t.Fatal(err)
	}
	list, err := ListMemories(f.workspace, "", false)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, l := range list {
		ids = append(ids, l.Memory.ID)
	}
	if strings.Join(ids, ",") != "pinned,new,old,stale,d" || list[4].Key != DeveloperKey {
		t.Fatalf("order = %v", ids)
	}
	if only, _ := ListMemories(f.workspace, DeveloperKey, true); len(only) != 1 {
		t.Fatalf("developer only = %+v", only)
	}
	counts, err := MemoryCounts(f.workspace)
	if err != nil || len(counts) != 2 || counts[0].Candidates != 1 || counts[0].Stale != 1 || counts[1].Key != DeveloperKey {
		t.Fatalf("counts = %+v %v", counts, err)
	}
	// Pinning a developer memory works by id too.
	if m, err := Pin(f.workspace, "d", testNow); err != nil || !m.Pinned {
		t.Fatalf("pin dev = %+v %v", m, err)
	}
}

func TestUnreadableMemoryFails(t *testing.T) {
	f := newFixture(t)
	repo := f.dir(t, "repos", "app")
	key := RepoKey(repo)
	addNotes(t, f.workspace, repo, storedNote("fact", "A fact.", "s1", testNow.Add(-time.Hour)))
	if err := os.WriteFile(MemoryPath(f.workspace, key), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadMemory(f.workspace, key); err == nil {
		t.Fatal("broken memory.json read")
	}
	rec, err := Run(context.Background(), f.runOptions(&fakeClient{}, repo))
	if err == nil || rec.Error != "consolidate_failed" {
		t.Fatalf("record %+v err %v", rec, err)
	}
	if _, err := MemoryCounts(f.workspace); err == nil {
		t.Fatal("counts of a broken file")
	}
	if _, err := ListMemories(f.workspace, "", true); err == nil {
		t.Fatal("list of a broken file")
	}
	if _, err := Forget(f.workspace, "m_x"); err == nil {
		t.Fatal("forget with a broken file")
	}
	if _, err := Pin(f.workspace, "m_x", testNow); err == nil {
		t.Fatal("pin with a broken file")
	}
	if err := updateMemory(f.workspace, key, func(*MemoryFile) (bool, error) { return true, nil }); err == nil {
		t.Fatal("update of a broken file")
	}
}

func TestPromoteWaitsWithoutModelAndRetriesAFailedCall(t *testing.T) {
	f := newFixture(t)
	repoA, repoB := f.dir(t, "repos", "a"), f.dir(t, "repos", "b")
	opts := f.runOptionsMulti(&fakeClient{}, repoA, repoB)
	opts.ConfirmSessions = 1
	addNotes(t, f.workspace, repoA, storedNote(PreferenceKind, "Short answers please.", "a1", testNow.Add(-time.Hour)))
	if _, err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	addNotes(t, f.workspace, repoB, storedNote(PreferenceKind, "Keep answers short.", "b1", testNow.Add(-time.Hour)))

	// No model for the source: the preference waits, unlinked.
	opts.Models = map[Tool]Model{}
	if _, err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if b := loadMem(t, f.workspace, RepoKey(repoB)).Memories[0]; b.Developer != "" {
		t.Fatalf("linked without a model: %+v", b)
	}
	// A failed call leaves it unlinked too.
	fail := &fakeClient{replies: []fakeReply{{err: errors.New("boom")}}}
	opts.Models = map[Tool]Model{ToolClaudeCode: {Client: fail}}
	rec, err := Run(context.Background(), opts)
	if err != nil || rec.FailedCalls != 1 || loadMem(t, f.workspace, RepoKey(repoB)).Memories[0].Developer != "" {
		t.Fatalf("record %+v err %v", rec, err)
	}
	// Past the backoff a broken reply also fails; then a good one links.
	opts.Now = func() time.Time { return testNow.Add(3 * time.Hour) }
	devID := loadMem(t, f.workspace, DeveloperKey).Memories[0].ID
	ok := &fakeClient{replies: []fakeReply{{content: `{"match":"` + devID + `"}`}}}
	opts.Models = map[Tool]Model{ToolClaudeCode: {Client: ok}}
	if rec, err = Run(context.Background(), opts); err != nil || rec.PromotedToDeveloper != 1 {
		t.Fatalf("record %+v err %v", rec, err)
	}
}

func TestConsolidateKeepsTheVendorOfTheText(t *testing.T) {
	f := newFixture(t)
	repo := f.dir(t, "repos", "app")
	key := RepoKey(repo)
	addNotes(t, f.workspace, repo, storedNote("fact", "A fact from Claude Code.", "s1", testNow.Add(-2*time.Hour)))
	if _, err := Run(context.Background(), f.runOptions(&fakeClient{}, repo)); err != nil {
		t.Fatal(err)
	}
	codex := storedNote("fact", "A fact from Codex.", "c1", testNow.Add(-time.Hour))
	codex.Tool = ToolCodex
	codex.ID = NoteID(ToolCodex, "c1", codex.Text)
	addNotes(t, f.workspace, repo, codex)
	c := &fakeClient{}
	rec, err := Run(context.Background(), f.runOptions(c, repo))
	if err != nil {
		t.Fatal(err)
	}
	// The only fact memory's text came from Claude Code: it is never sent
	// to the Codex note's model, so no call is made and a new candidate starts.
	if c.count() != 0 || rec.NewCandidates != 1 {
		t.Fatalf("calls %d record %+v", c.count(), rec)
	}
	mems := loadMem(t, f.workspace, key).Memories
	if len(mems) != 2 || mems[0].TextTool != ToolClaudeCode || mems[1].TextTool != ToolCodex {
		t.Fatalf("memories = %+v", mems)
	}
}

func TestForgetReplacesTheDeveloperText(t *testing.T) {
	f := newFixture(t)
	repoA, repoB := f.dir(t, "repos", "a"), f.dir(t, "repos", "b")
	opts := f.runOptionsMulti(&fakeClient{}, repoA, repoB)
	opts.ConfirmSessions = 1
	addNotes(t, f.workspace, repoA, storedNote(PreferenceKind, "Answer in Korean.", "a1", testNow.Add(-time.Hour)))
	if _, err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	devID := loadMem(t, f.workspace, DeveloperKey).Memories[0].ID
	addNotes(t, f.workspace, repoB, storedNote(PreferenceKind, "Reply to me in Korean.", "b1", testNow.Add(-time.Hour)))
	opts.Models = map[Tool]Model{ToolClaudeCode: {Client: &fakeClient{replies: []fakeReply{{content: `{"match":"` + devID + `"}`}}}}}
	if _, err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if d := loadMem(t, f.workspace, DeveloperKey).Memories[0]; d.Text != "Answer in Korean." || len(d.Links) != 2 {
		t.Fatalf("dev = %+v", d)
	}
	if _, err := Forget(f.workspace, loadMem(t, f.workspace, RepoKey(repoA)).Memories[0].ID); err != nil {
		t.Fatal(err)
	}
	d := loadMem(t, f.workspace, DeveloperKey).Memories
	if len(d) != 1 || d[0].Text != "Reply to me in Korean." || len(d[0].Links) != 1 || d[0].State != StateCandidate {
		t.Fatalf("the forgotten text stayed on developer memory: %+v", d)
	}
}

func TestForgetRemovesADeveloperEntryWithNoOtherText(t *testing.T) {
	f := newFixture(t)
	end := testNow.Add(-time.Hour)
	same := "Answer in Korean."
	repo := func(id string) Memory {
		return Memory{ID: id, Kind: PreferenceKind, Text: same, State: StateConfirmed, Developer: "d",
			Sources: []MemorySource{{NoteID: "n_" + id, Tool: ToolClaudeCode, SessionID: id, SessionEnd: end}}, LastSeen: end}
	}
	dev := Memory{ID: "d", Kind: PreferenceKind, Text: same, State: StateConfirmed,
		Links: []MemoryLink{{RepoKey: "a-1", MemoryID: "ma"}, {RepoKey: "b-2", MemoryID: "mb"}}, RepoKeys: []string{"a-1", "b-2"}}
	if err := WithMemoryLock(f.workspace, func() error {
		for key, m := range map[string]Memory{"a-1": repo("ma"), "b-2": repo("mb")} {
			if err := SaveMemory(f.workspace, key, MemoryFile{Memories: []Memory{m}}); err != nil {
				return err
			}
		}
		return SaveMemory(f.workspace, DeveloperKey, MemoryFile{Memories: []Memory{dev}})
	}); err != nil {
		t.Fatal(err)
	}
	// B's memory says the very same text: nothing can replace it.
	if _, err := Forget(f.workspace, "ma"); err != nil {
		t.Fatal(err)
	}
	if d := loadMem(t, f.workspace, DeveloperKey).Memories; len(d) != 0 {
		t.Fatalf("developer memory kept forgotten text: %+v", d)
	}
}

func TestConsolidateWaitsWithoutModel(t *testing.T) {
	f := newFixture(t)
	repo := f.dir(t, "repos", "app")
	key := RepoKey(repo)
	addNotes(t, f.workspace, repo, storedNote("fact", "First fact here.", "s1", testNow.Add(-2*time.Hour)))
	if _, err := Run(context.Background(), f.runOptions(&fakeClient{}, repo)); err != nil {
		t.Fatal(err)
	}
	addNotes(t, f.workspace, repo, storedNote("fact", "Second fact here.", "s2", testNow.Add(-time.Hour)))
	opts := f.runOptions(&fakeClient{}, repo)
	opts.Models = nil
	rec, err := Run(context.Background(), opts)
	if err != nil || rec.Calls != 0 || len(loadMem(t, f.workspace, key).Memories) != 1 {
		t.Fatalf("record %+v err %v", rec, err)
	}
	// A cancelled run leaves it too.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	opts = f.runOptions(&fakeClient{}, repo)
	if rec, err = Run(ctx, opts); err != nil || rec.Calls != 0 || len(loadMem(t, f.workspace, key).Memories) != 1 {
		t.Fatalf("cancelled: record %+v err %v", rec, err)
	}
}

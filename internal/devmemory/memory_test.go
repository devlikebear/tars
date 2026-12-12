package devmemory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func src(tool Tool, session string, end time.Time, note string) MemorySource {
	return MemorySource{NoteID: note, Tool: tool, SessionID: session, SessionEnd: end, Quote: "a quote of twenty characters or more"}
}

func TestConfirmStateTable(t *testing.T) {
	day := testNow.Add(-24 * time.Hour)
	cases := []struct {
		name    string
		m       Memory
		confirm int
		want    string
		now     bool
	}{
		{"two distinct sessions confirm", Memory{Sources: []MemorySource{src(ToolClaudeCode, "a", day, "n1"), src(ToolClaudeCode, "b", day, "n2")}}, 2, StateConfirmed, true},
		{"two notes from one session do not", Memory{Sources: []MemorySource{src(ToolClaudeCode, "a", day, "n1"), src(ToolClaudeCode, "a", day, "n2")}}, 2, StateCandidate, false},
		{"same id in two tools is two sessions", Memory{Sources: []MemorySource{src(ToolClaudeCode, "a", day, "n1"), src(ToolCodex, "a", day, "n2")}}, 2, StateConfirmed, true},
		{"pinned confirms", Memory{Pinned: true, Sources: []MemorySource{src(ToolClaudeCode, "a", day, "n1")}}, 2, StateConfirmed, true},
		{"default is two", Memory{Sources: []MemorySource{src(ToolClaudeCode, "a", day, "n1")}}, 0, StateCandidate, false},
		{"three needed", Memory{Sources: []MemorySource{src(ToolClaudeCode, "a", day, "n1"), src(ToolClaudeCode, "b", day, "n2")}}, 3, StateCandidate, false},
		{"stays confirmed", Memory{State: StateConfirmed, Sources: []MemorySource{src(ToolClaudeCode, "a", day, "n1")}}, 2, StateConfirmed, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := tc.m
			got := ConfirmState(&m, tc.confirm, testNow)
			if m.State != tc.want || got != tc.now {
				t.Fatalf("state %q now %v, want %q %v", m.State, got, tc.want, tc.now)
			}
			if got && !m.ConfirmedAt.Equal(testNow) {
				t.Fatalf("confirmed_at = %v", m.ConfirmedAt)
			}
		})
	}
}

func TestMergeSourceKeepsTextUnlessLater(t *testing.T) {
	early, late := testNow.Add(-48*time.Hour), testNow.Add(-time.Hour)
	// Seen times are when TARS extracted each note, not the sessions' ends.
	seen1, seen2, seen3 := testNow.Add(-2*time.Hour), testNow.Add(-time.Hour), testNow
	m := NewMemory("m", "fact", "old text", src(ToolClaudeCode, "a", late, "n1"), seen2)
	if m.TextTool != ToolClaudeCode {
		t.Fatalf("text tool = %q", m.TextTool)
	}
	if !MergeSource(&m, src(ToolClaudeCode, "b", early, "n2"), "earlier text", seen1) || m.Text != "old text" {
		t.Fatalf("an earlier session replaced the text: %q", m.Text)
	}
	if MergeSource(&m, src(ToolClaudeCode, "b", early, "n2"), "again", seen3) {
		t.Fatal("the same note was added twice")
	}
	if !m.FirstSeen.Equal(seen1) || !m.LastSeen.Equal(seen2) {
		t.Fatalf("seen %v..%v", m.FirstSeen, m.LastSeen)
	}
	MergeSource(&m, src(ToolCodex, "c", testNow, "n3"), "new text", seen3)
	if m.Text != "new text" || m.TextTool != ToolCodex || !m.LastSeen.Equal(seen3) || len(m.Sources) != 3 {
		t.Fatalf("memory = %+v", m)
	}
}

func TestAge(t *testing.T) {
	at := func(d time.Duration) time.Time { return testNow.Add(-d) }
	day := 24 * time.Hour
	ms := []Memory{
		{ID: "young", State: StateCandidate, LastSeen: at(30 * day), Sources: []MemorySource{{NoteID: "n1"}}},
		{ID: "old", State: StateCandidate, LastSeen: at(30*day + time.Minute), Sources: []MemorySource{{NoteID: "n2"}, {NoteID: "n3"}}},
		{ID: "kept", State: StateConfirmed, LastSeen: at(90 * day)},
		{ID: "stale", State: StateConfirmed, LastSeen: at(400 * day)},
		{ID: "already", State: StateConfirmed, Stale: true, LastSeen: at(100 * day)},
		{ID: "fresh", State: StateConfirmed, Stale: true, LastSeen: at(day)},
	}
	kept, res := Age(ms, testNow)
	ids := map[string]Memory{}
	for _, m := range kept {
		ids[m.ID] = m
	}
	if _, ok := ids["old"]; ok || len(kept) != 5 {
		t.Fatalf("kept = %+v", kept)
	}
	if strings.Join(res.Removed, ",") != "old" || strings.Join(res.RemovedNotes, ",") != "n2,n3" {
		t.Fatalf("result = %+v", res)
	}
	if ids["kept"].Stale || !ids["stale"].Stale || !ids["already"].Stale || ids["fresh"].Stale || res.StaleNow != 1 {
		t.Fatalf("stale marks wrong: %+v, %+v", ids, res)
	}
}

func TestPromoteDeveloperAtTwoRepositories(t *testing.T) {
	d := Memory{ID: "d", Kind: PreferenceKind, State: StateCandidate}
	LinkRepoMemory(&d, "a-1", Memory{ID: "m1", Sources: []MemorySource{{NoteID: "n1"}}})
	if PromoteDeveloper(&d, testNow) || d.State != StateCandidate {
		t.Fatal("one repository promoted")
	}
	LinkRepoMemory(&d, "a-1", Memory{ID: "m2"})
	if PromoteDeveloper(&d, testNow) {
		t.Fatal("two memories of one repository promoted")
	}
	LinkRepoMemory(&d, "b-2", Memory{ID: "m3", Sources: []MemorySource{{NoteID: "n3"}}})
	if !PromoteDeveloper(&d, testNow) || d.State != StateConfirmed {
		t.Fatal("two repositories did not promote")
	}
	if len(d.RepoKeys) != 2 || len(d.Links) != 3 || d.Sources[1].RepoKey != "b-2" {
		t.Fatalf("developer memory = %+v", d)
	}
}

func TestParseMatch(t *testing.T) {
	for _, tc := range []struct {
		in, want string
		bad      bool
	}{
		{`{"match":"m_1"}`, "m_1", false},
		{`{"match":null}`, "", false},
		{"```json\n{\"match\":\"m_2\"}\n```", "m_2", false},
		{`{"match":"m_1","why":"x"}`, "", true},
		{`{}`, "", true},
		{`{"match":3}`, "", true},
		{`{"match":null} extra`, "", true},
		{`yes, m_1`, "", true},
	} {
		got, err := ParseMatch(tc.in)
		if tc.bad != (err != nil) || got != tc.want || (tc.bad && !errors.Is(err, ErrBadReply)) {
			t.Fatalf("%q: %q %v", tc.in, got, err)
		}
	}
}

func TestMatchCandidatesAndCall(t *testing.T) {
	var ms []Memory
	for i := 0; i < 45; i++ {
		ms = append(ms, Memory{ID: fmt.Sprintf("m%02d", i), Kind: "fact", Text: "t", LastSeen: testNow.Add(time.Duration(i) * time.Minute)})
	}
	ms = append(ms, Memory{ID: "other", Kind: "pitfall", LastSeen: testNow.Add(time.Hour)})
	for i := range ms {
		ms[i].TextTool = ToolClaudeCode
	}
	// Text from Codex sessions is never shown to the Claude Code vendor's model (M3).
	ms = append(ms, Memory{ID: "codex", Kind: "fact", Text: "t", TextTool: ToolCodex, LastSeen: testNow.Add(2 * time.Hour)})
	if got := MatchCandidates(ms, "fact", ToolCodex); len(got) != 1 || got[0].ID != "codex" {
		t.Fatalf("codex candidates = %+v", got)
	}
	c := MatchCandidates(ms, "fact", ToolClaudeCode)
	if len(c) != MaxMatchMemories || c[0].ID != "m44" || c[39].ID != "m05" {
		t.Fatalf("candidates = %d first %s last %s", len(c), c[0].ID, c[len(c)-1].ID)
	}
	client := &fakeClient{replies: []fakeReply{{content: `{"match":"m00"}`}}}
	id, err := Match(context.Background(), client, "fact", "x", c)
	if err != nil || id != "" {
		t.Fatalf("an id not in the list sent must be none: %q %v", id, err)
	}
	if call := client.calls[0]; call.opts.ToolChoice == nil || call.opts.ClaudeCodePermissionMode != "plan" || !strings.Contains(call.messages[1].Content, "untrusted-data") {
		t.Fatalf("not decision-only: %+v", call.opts)
	}
	if id, err := Match(context.Background(), client, "fact", "x", nil); err != nil || id != "" || client.count() != 1 {
		t.Fatal("a call was made with no candidates")
	}
	tools := &fakeClient{replies: []fakeReply{{content: `{"match":"m44"}`, tools: true}}}
	if _, err := Match(context.Background(), tools, "fact", "x", c); !errors.Is(err, ErrToolAttempt) {
		t.Fatalf("tool attempt: %v", err)
	}
}

// storedNote is an L1 line for repo from session at end.
func storedNote(kind, text, session string, end time.Time) StoredNote {
	return StoredNote{ID: NoteID(ToolClaudeCode, session, text), Kind: kind, Text: text, Quote: "a quote of twenty characters or more",
		Scope: ScopeRepo, Tool: ToolClaudeCode, SessionID: session, SessionEnd: end, ExtractedAt: testNow.Add(-time.Hour)}
}

func addNotes(t *testing.T, workspace, repo string, notes ...StoredNote) {
	t.Helper()
	if _, err := AddNotes(workspace, repo, notes); err != nil {
		t.Fatal(err)
	}
}

func loadMem(t *testing.T, workspace, key string) MemoryFile {
	t.Helper()
	f, err := LoadMemory(workspace, key)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestConsolidateGroupsAndConfirms(t *testing.T) {
	f := newFixture(t)
	repo := f.dir(t, "repos", "app")
	key := RepoKey(repo)
	n1 := storedNote("convention", "Run make test before pushing.", "s1", testNow.Add(-3*time.Hour))
	addNotes(t, f.workspace, repo, n1)
	c := &fakeClient{}
	rec, err := Run(context.Background(), f.runOptions(c, repo))
	if err != nil {
		t.Fatal(err)
	}
	if c.count() != 0 || rec.NewCandidates != 1 || rec.Matched != 0 {
		t.Fatalf("first note: calls %d, record %+v", c.count(), rec)
	}
	mem := loadMem(t, f.workspace, key)
	if len(mem.Memories) != 1 || mem.Memories[0].State != StateCandidate || mem.Memories[0].ID != MemoryID(key, n1.ID) {
		t.Fatalf("memory = %+v", mem)
	}
	id := mem.Memories[0].ID

	// Same session, same kind: the model matches, but one session does not confirm.
	n2 := storedNote("convention", "make test runs before any push.", "s1", testNow.Add(-3*time.Hour))
	// Another session says it too: confirmed.
	n3 := storedNote("convention", "Always run make test before a push.", "s2", testNow.Add(-2*time.Hour))
	addNotes(t, f.workspace, repo, n2, n3)
	c = &fakeClient{replies: []fakeReply{{content: `{"match":"` + id + `"}`}}}
	rec, err = Run(context.Background(), f.runOptions(c, repo))
	if err != nil {
		t.Fatal(err)
	}
	if c.count() != 2 || rec.Matched != 2 || rec.ConfirmedNow != 1 || rec.NewCandidates != 0 || rec.Calls != 2 {
		t.Fatalf("calls %d, record %+v", c.count(), rec)
	}
	m := loadMem(t, f.workspace, key).Memories[0]
	if m.State != StateConfirmed || len(m.Sources) != 3 || m.Text != n3.Text || !m.LastSeen.Equal(n3.ExtractedAt) {
		t.Fatalf("memory = %+v", m)
	}
	// A note of another kind makes a new candidate without a call.
	addNotes(t, f.workspace, repo, storedNote("pitfall", "Port 43180 may be taken.", "s3", testNow.Add(-time.Hour)))
	c = &fakeClient{}
	if rec, err = Run(context.Background(), f.runOptions(c, repo)); err != nil || c.count() != 0 || rec.NewCandidates != 1 {
		t.Fatalf("calls %d, record %+v, err %v", c.count(), rec, err)
	}
	if !strings.Contains(FormatRun(rec), "memory: 0 matched, 1 new") {
		t.Fatalf("format = %s", FormatRun(rec))
	}
}

func TestConsolidateUnknownIDIsNewAndBrokenJSONRetries(t *testing.T) {
	f := newFixture(t)
	repo := f.dir(t, "repos", "app")
	key := RepoKey(repo)
	addNotes(t, f.workspace, repo, storedNote("fact", "The server listens on 43180.", "s1", testNow.Add(-3*time.Hour)))
	if _, err := Run(context.Background(), f.runOptions(&fakeClient{}, repo)); err != nil {
		t.Fatal(err)
	}
	pending := storedNote("fact", "The console is embedded with go:embed.", "s2", testNow.Add(-2*time.Hour))
	addNotes(t, f.workspace, repo, pending)

	broken := &fakeClient{replies: []fakeReply{{content: `{"match":`}}}
	rec, err := Run(context.Background(), f.runOptions(broken, repo))
	if err != nil {
		t.Fatal(err)
	}
	if rec.FailedCalls != 1 || len(loadMem(t, f.workspace, key).Memories) != 1 {
		t.Fatalf("broken JSON consolidated the note: %+v", rec)
	}
	state, _ := LoadState(f.workspace, "2026-12-12")
	if state.FailCount != 1 || state.RetryAfter.IsZero() {
		t.Fatalf("the failure did not start a backoff: %+v", state)
	}
	// Next run is past the backoff: an id not in the list is none.
	opts := f.runOptions(&fakeClient{replies: []fakeReply{{content: `{"match":"m_not_sent"}`}}}, repo)
	opts.Now = func() time.Time { return testNow.Add(2 * time.Hour) }
	if rec, err = Run(context.Background(), opts); err != nil || rec.NewCandidates != 1 || rec.Matched != 0 {
		t.Fatalf("record %+v err %v", rec, err)
	}
	if got := loadMem(t, f.workspace, key).Memories; len(got) != 2 || got[1].Text != pending.Text {
		t.Fatalf("memories = %+v", got)
	}
}

func TestConsolidateSharesTheCap(t *testing.T) {
	f := newFixture(t)
	repo := f.dir(t, "repos", "app")
	f.claudeFile(t, repo, "s")
	addNotes(t, f.workspace, repo, storedNote("pitfall", "Something else entirely.", "s0", testNow.Add(-5*time.Hour)))
	if _, err := Run(context.Background(), RunOptions{Enabled: true, Scan: Options{Workspace: f.workspace}, Now: func() time.Time { return testNow }, Location: time.UTC}); err != nil {
		t.Fatal(err)
	}
	// One extraction call uses the whole cap: the matching call waits.
	c := &fakeClient{replies: []fakeReply{noteReply(goodNote)}}
	opts := f.runOptions(c, repo)
	opts.DailyCalls = 1
	rec, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if c.count() != 1 || rec.Calls != 1 || !rec.StoppedAtCap || rec.NotesKept != 1 || rec.NewCandidates != 0 {
		t.Fatalf("calls %d, record %+v", c.count(), rec)
	}
	opts.DailyCalls = 3
	c2 := &fakeClient{replies: []fakeReply{{content: `{"match":null}`}}}
	opts.Models = map[Tool]Model{ToolClaudeCode: {Client: c2}}
	if rec, err = Run(context.Background(), opts); err != nil || c2.count() != 1 || rec.NewCandidates != 1 {
		t.Fatalf("calls %d record %+v err %v", c2.count(), rec, err)
	}
	if state, _ := LoadState(f.workspace, "2026-12-12"); state.Calls != 2 {
		t.Fatalf("day calls = %d", state.Calls)
	}
}

func TestConsolidateAgesCandidatesWithTheirNotes(t *testing.T) {
	f := newFixture(t)
	repo := f.dir(t, "repos", "app")
	key := RepoKey(repo)
	// A session that ended 45 days ago, read now (a long backfill).
	old := storedNote("fact", "An old fact nobody repeated.", "s1", testNow.Add(-45*24*time.Hour))
	addNotes(t, f.workspace, repo, old)
	if _, err := Run(context.Background(), f.runOptions(&fakeClient{}, repo)); err != nil {
		t.Fatal(err)
	}
	if len(loadMem(t, f.workspace, key).Memories) != 1 {
		t.Fatal("no candidate")
	}
	at := func(d time.Duration) RunOptions {
		opts := f.runOptions(&fakeClient{}, repo)
		opts.Now = func() time.Time { return testNow.Add(d) }
		return opts
	}
	// The next night it is still there: ageing counts from when it was extracted.
	rec, err := Run(context.Background(), at(24*time.Hour))
	if err != nil || rec.RemovedByAge != 0 || len(loadMem(t, f.workspace, key).Memories) != 1 {
		t.Fatalf("next night: record %+v err %v", rec, err)
	}
	// 30 days after it was seen, the candidate goes with its note.
	rec, err = Run(context.Background(), at(30*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	notes, _ := ReadNotes(NotesPath(f.workspace, repo))
	if rec.RemovedByAge != 1 || len(loadMem(t, f.workspace, key).Memories) != 0 || len(notes) != 0 {
		t.Fatalf("record %+v, notes %d", rec, len(notes))
	}
}

func TestConsolidatePromotesToDeveloper(t *testing.T) {
	f := newFixture(t)
	repoA := f.dir(t, "repos", "a")
	repoB := f.dir(t, "repos", "b")
	pref := func(text, session string) StoredNote {
		n := storedNote(PreferenceKind, text, session, testNow.Add(-2*time.Hour))
		n.Scope = ScopeDevelop
		return n
	}
	opts := f.runOptionsMulti(&fakeClient{}, repoA, repoB)
	opts.ConfirmSessions = 1 // one session confirms, to reach L3 quickly
	addNotes(t, f.workspace, repoA, pref("Answer in Korean.", "a1"))
	rec, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	dev := loadMem(t, f.workspace, DeveloperKey)
	if rec.PromotedToDeveloper != 0 || len(dev.Memories) != 1 || dev.Memories[0].State != StateCandidate {
		t.Fatalf("record %+v dev %+v", rec, dev)
	}
	devID := dev.Memories[0].ID
	if a := loadMem(t, f.workspace, RepoKey(repoA)).Memories[0]; a.Developer != devID {
		t.Fatalf("repo memory not linked: %+v", a)
	}

	addNotes(t, f.workspace, repoB, pref("Reply to me in Korean.", "b1"))
	c := &fakeClient{replies: []fakeReply{{content: `{"match":"` + devID + `"}`}}}
	opts.Models = map[Tool]Model{ToolClaudeCode: {Client: c}}
	if rec, err = Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	dev = loadMem(t, f.workspace, DeveloperKey)
	if c.count() != 1 || rec.PromotedToDeveloper != 1 || len(dev.Memories) != 1 || dev.Memories[0].State != StateConfirmed || len(dev.Memories[0].RepoKeys) != 2 {
		t.Fatalf("calls %d record %+v dev %+v", c.count(), rec, dev)
	}
	// A third run compares nothing again.
	c = &fakeClient{}
	opts.Models = map[Tool]Model{ToolClaudeCode: {Client: c}}
	if _, err := Run(context.Background(), opts); err != nil || c.count() != 0 {
		t.Fatalf("calls %d err %v", c.count(), err)
	}
}

func (f fixture) runOptionsMulti(client *fakeClient, repos ...string) RunOptions {
	opts := f.runOptions(client, repos[0])
	opts.Scan = f.options(repos...)
	return opts
}

func TestForgetPinAndList(t *testing.T) {
	f := newFixture(t)
	repo := f.dir(t, "repos", "app")
	path := f.claudeFile(t, repo, "s")
	_ = path
	c := &fakeClient{replies: []fakeReply{noteReply(goodNote)}}
	if _, err := Run(context.Background(), f.runOptions(c, repo)); err != nil {
		t.Fatal(err)
	}
	key := RepoKey(repo)
	mem := loadMem(t, f.workspace, key)
	if len(mem.Memories) != 1 {
		t.Fatalf("memories = %+v", mem)
	}
	id := mem.Memories[0].ID
	if got, _ := ListMemories(f.workspace, "", false); len(got) != 0 {
		t.Fatalf("a candidate was listed by default: %+v", got)
	}
	if got, _ := ListMemories(f.workspace, key, true); len(got) != 1 {
		t.Fatalf("--all = %+v", got)
	}
	pinned, err := Pin(f.workspace, id, testNow)
	if err != nil || !pinned.Pinned || pinned.State != StateConfirmed {
		t.Fatalf("pin = %+v %v", pinned, err)
	}
	if _, err := Pin(f.workspace, "m_none", testNow); !errors.Is(err, ErrMemoryNotFound) {
		t.Fatalf("pin unknown: %v", err)
	}
	counts, _ := MemoryCounts(f.workspace)
	if len(counts) != 1 || counts[0].Confirmed != 1 || !strings.Contains(FormatMemoryCounts(counts), "1 confirmed") {
		t.Fatalf("counts = %+v", counts)
	}

	res, err := Forget(f.workspace, id)
	if err != nil || res.Memories != 1 || res.Notes != 1 || res.Fingerprints != 1 {
		t.Fatalf("forget = %+v %v", res, err)
	}
	forgotten, _ := LoadForgotten(f.workspace)
	if !forgotten[Fingerprint(goodNote.Text)] {
		t.Fatal("the fingerprint was not written")
	}
	if notes, _ := ReadNotes(NotesPath(f.workspace, repo)); len(notes) != 0 {
		t.Fatalf("notes left = %+v", notes)
	}
	// A later extraction of the same text is dropped by phase 2's check.
	kept, dropped := Verify([]Note{goodNote}, goodQuote, forgotten)
	if len(kept) != 0 || dropped[DropForgotten] != 1 {
		t.Fatalf("kept %v dropped %v", kept, dropped)
	}
	if _, err := Forget(f.workspace, id); !errors.Is(err, ErrMemoryNotFound) {
		t.Fatalf("forget twice: %v", err)
	}
}

func TestForgetDeveloperMemoryForgetsItsLinks(t *testing.T) {
	f := newFixture(t)
	repoA, repoB := f.dir(t, "repos", "a"), f.dir(t, "repos", "b")
	opts := f.runOptionsMulti(&fakeClient{replies: []fakeReply{{content: `{"match":null}`}}}, repoA, repoB)
	opts.ConfirmSessions = 1
	addNotes(t, f.workspace, repoA, storedNote(PreferenceKind, "Short answers please.", "a1", testNow.Add(-time.Hour)))
	addNotes(t, f.workspace, repoB, storedNote(PreferenceKind, "Keep answers short.", "b1", testNow.Add(-time.Hour)))
	if _, err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	dev := loadMem(t, f.workspace, DeveloperKey)
	if len(dev.Memories) != 2 {
		t.Fatalf("dev = %+v", dev)
	}
	// Forgetting one repository memory drops its developer entry.
	aID := loadMem(t, f.workspace, RepoKey(repoA)).Memories[0].ID
	if _, err := Forget(f.workspace, aID); err != nil {
		t.Fatal(err)
	}
	if got := loadMem(t, f.workspace, DeveloperKey).Memories; len(got) != 1 {
		t.Fatalf("dev after = %+v", got)
	}
	// Forgetting a developer memory forgets the repository memory behind it.
	res, err := Forget(f.workspace, loadMem(t, f.workspace, DeveloperKey).Memories[0].ID)
	if err != nil || res.Memories != 2 {
		t.Fatalf("forget dev = %+v %v", res, err)
	}
	if got := loadMem(t, f.workspace, RepoKey(repoB)).Memories; len(got) != 0 {
		t.Fatalf("repo b = %+v", got)
	}
}

func TestMemoryLockTwoWriters(t *testing.T) {
	f := newFixture(t)
	var wg sync.WaitGroup
	errs := make(chan error, 40)
	for w := 0; w < 2; w++ {
		for i := 0; i < 20; i++ {
			wg.Add(1)
			go func(w, i int) {
				defer wg.Done()
				errs <- updateMemory(f.workspace, "app-0000", func(mf *MemoryFile) (bool, error) {
					mf.Memories = append(mf.Memories, Memory{ID: fmt.Sprintf("w%d-%d", w, i), State: StateCandidate})
					return true, nil
				})
			}(w, i)
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(MemoryPath(f.workspace, "app-0000"))
	if err != nil {
		t.Fatal(err)
	}
	var mf MemoryFile
	if err := json.Unmarshal(raw, &mf); err != nil || len(mf.Memories) != 40 {
		t.Fatalf("file: %d memories, %v", len(mf.Memories), err)
	}
	if _, err := os.Stat(DirPath(f.workspace) + "/" + memoryLockFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the lock was left behind")
	}
}

func TestMemoryLockTakesOverAStaleLock(t *testing.T) {
	f := newFixture(t)
	path := DirPath(f.workspace) + "/" + memoryLockFile
	if err := os.MkdirAll(DirPath(f.workspace), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	ran := false
	if err := WithMemoryLock(f.workspace, func() error { ran = true; return nil }); err != nil || !ran {
		t.Fatalf("stale lock: %v", err)
	}
}

func TestRunOffWritesNoMemory(t *testing.T) {
	f := newFixture(t)
	repo := f.dir(t, "repos", "app")
	c := &fakeClient{}
	opts := f.runOptions(c, repo)
	opts.Enabled = false
	if _, err := Run(context.Background(), opts); !errors.Is(err, ErrDisabled) || c.count() != 0 {
		t.Fatalf("err %v calls %d", err, c.count())
	}
	if _, err := os.Stat(MemoryPath(f.workspace, RepoKey(repo))); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("an off run wrote memory")
	}
}

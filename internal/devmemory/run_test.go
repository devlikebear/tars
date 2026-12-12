package devmemory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

// goodReply quotes the reduced text of a claudeLines session.
const goodQuote = "[user] please do step A\n[assistant] working on step A"

func noteReply(notes ...Note) fakeReply {
	raw, _ := json.Marshal(map[string]any{"notes": append([]Note{}, notes...)})
	return fakeReply{content: string(raw)}
}

var goodNote = Note{Kind: "pitfall", Text: "Step A needs make test to pass.", Quote: goodQuote, Scope: ScopeRepo}

func (f fixture) runOptions(client *fakeClient, repo string) RunOptions {
	scan := f.options(repo)
	return RunOptions{
		Enabled:    true,
		Scan:       scan,
		Models:     map[Tool]Model{ToolClaudeCode: {Client: client, Candidate: Candidate{Source: CandidateRole, Kind: "anthropic"}}, ToolCodex: {Client: client, Candidate: Candidate{Source: CandidateRole, Kind: "openai-codex"}}},
		DailyCalls: 40,
		Trigger:    "test",
		Now:        func() time.Time { return testNow },
		Location:   time.UTC,
		Sleep:      func(context.Context, time.Duration) error { return errors.New("unexpected sleep") },
	}
}

// claudeFile writes one Claude Code session file for repo and returns its
// path.
func (f fixture) claudeFile(t *testing.T, repo, id string) string {
	t.Helper()
	path := filepath.Join(f.claudeDir, "p", id+".jsonl")
	writeLog(t, path, claudeLines(t, claudeOpts{id: id, cwd: repo, users: 4})...)
	return path
}

func TestRunOffDoesNothing(t *testing.T) {
	f := newFixture(t)
	repo := f.dir(t, "repos", "app")
	f.claudeFile(t, repo, "s")
	c := &fakeClient{}
	opts := f.runOptions(c, repo)
	opts.Enabled = false
	if _, err := Run(context.Background(), opts); !errors.Is(err, ErrDisabled) {
		t.Fatalf("err = %v", err)
	}
	if c.count() != 0 {
		t.Fatalf("calls = %d", c.count())
	}
	if _, err := os.Stat(DirPath(f.workspace)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("an off run wrote the dev-memory folder: %v", err)
	}
}

func TestRunKeepsVerifiedNotes(t *testing.T) {
	f := newFixture(t)
	repo := f.dir(t, "repos", "app")
	path := f.claudeFile(t, repo, "s")
	bad := Note{Kind: "fact", Text: "made up", Quote: "this quote is nowhere in the session", Scope: ScopeRepo}
	c := &fakeClient{replies: []fakeReply{noteReply(goodNote, bad)}}
	rec, err := Run(context.Background(), f.runOptions(c, repo))
	if err != nil {
		t.Fatal(err)
	}
	if rec.Calls != 1 || rec.NotesKept != 1 || rec.Dropped[DropQuoteNotFound] != 1 || rec.SessionsRead != 1 || rec.Stopped != "" {
		t.Fatalf("record = %+v", rec)
	}
	cursors, _ := LoadCursors(f.workspace)
	info, _ := os.Stat(path)
	if cursors[path].Offset != info.Size() {
		t.Fatalf("cursor = %+v, want %d", cursors[path], info.Size())
	}
	raw, err := os.ReadFile(NotesPath(f.workspace, repo))
	if err != nil {
		t.Fatal(err)
	}
	var line map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(raw))), &line); err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(line))
	for k := range line {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	want := []string{"extracted_at", "id", "kind", "quote", "scope", "session_end", "session_id", "text", "tool"}
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("note keys = %v", keys)
	}
	if line["quote"] != "[user] please do step A [assistant] working on step A" || line["session_id"] != "s" || line["tool"] != string(ToolClaudeCode) {
		t.Fatalf("note = %v", line)
	}
	if !strings.HasPrefix(filepath.Base(filepath.Dir(NotesPath(f.workspace, repo))), "app-") {
		t.Fatalf("repo key = %s", NotesPath(f.workspace, repo))
	}
	runs, _ := os.ReadFile(RunsPath(f.workspace))
	if strings.Contains(string(runs), "step A") || strings.Contains(string(runs), "Step A") {
		t.Fatalf("run record holds message text: %s", runs)
	}
	last, ok, err := LastRun(f.workspace)
	if err != nil || !ok || last.NotesKept != 1 {
		t.Fatalf("last run = %+v %v %v", last, ok, err)
	}
	if line := FormatRun(last); !strings.Contains(line, "1 notes kept") || !strings.Contains(line, "quote_not_found 1") {
		t.Fatalf("formatted = %q", line)
	}
	// Running again reads nothing new and calls nothing.
	rec, err = Run(context.Background(), f.runOptions(c, repo))
	if err != nil || rec.Calls != 0 || c.count() != 1 {
		t.Fatalf("second run = %+v err = %v calls = %d", rec, err, c.count())
	}
}

func TestRunFailedCallLeavesTheCursor(t *testing.T) {
	f := newFixture(t)
	repo := f.dir(t, "repos", "app")
	path := f.claudeFile(t, repo, "s")
	c := &fakeClient{replies: []fakeReply{{content: `{"notes":[`}, noteReply(goodNote)}}
	opts := f.runOptions(c, repo)
	rec, err := Run(context.Background(), opts)
	if err != nil || rec.Calls != 1 || rec.FailedCalls != 1 {
		t.Fatalf("record = %+v err = %v", rec, err)
	}
	if cursors, _ := LoadCursors(f.workspace); cursors[path].Offset != 0 {
		t.Fatalf("a failed call moved the cursor: %+v", cursors[path])
	}
	// The same night: the file is not sent again.
	opts.Now = func() time.Time { return testNow.Add(2 * time.Hour) }
	rec, err = Run(context.Background(), opts)
	if err != nil || rec.Calls != 0 || rec.Skipped[ReasonFailedToday] != 1 || c.count() != 1 {
		t.Fatalf("same-day run = %+v err = %v", rec, err)
	}
	// The next night it is retried and the cursor moves.
	opts.Now = func() time.Time { return testNow.Add(24 * time.Hour) }
	rec, err = Run(context.Background(), opts)
	if err != nil || rec.Calls != 1 || rec.NotesKept != 1 {
		t.Fatalf("next-night run = %+v err = %v", rec, err)
	}
	info, _ := os.Stat(path)
	if cursors, _ := LoadCursors(f.workspace); cursors[path].Offset != info.Size() {
		t.Fatalf("cursor = %+v", cursors[path])
	}
	state, _ := LoadState(f.workspace, testNow.Add(24*time.Hour).Format("2006-01-02"))
	if state.FailCount != 0 || !state.RetryAfter.IsZero() {
		t.Fatalf("state = %+v", state)
	}
}

func TestRunStopsAtTheCap(t *testing.T) {
	f := newFixture(t)
	repo := f.dir(t, "repos", "app")
	var paths []string
	for i := 0; i < 3; i++ {
		paths = append(paths, f.claudeFile(t, repo, fmt.Sprintf("s%d", i)))
	}
	c := &fakeClient{replies: []fakeReply{noteReply()}}
	opts := f.runOptions(c, repo)
	opts.DailyCalls = 2
	rec, err := Run(context.Background(), opts)
	if err != nil || rec.Calls != 2 || !rec.StoppedAtCap || rec.Stopped != StopCap {
		t.Fatalf("record = %+v err = %v", rec, err)
	}
	cursors, _ := LoadCursors(f.workspace)
	advanced := 0
	for _, p := range paths {
		if cursors[p].Offset > 0 {
			advanced++
		}
	}
	if advanced != 2 {
		t.Fatalf("advanced %d files, want 2: %+v", advanced, cursors)
	}
	// Later the same day the cap still holds.
	rec, err = Run(context.Background(), opts)
	if err != nil || rec.Calls != 0 || !rec.StoppedAtCap {
		t.Fatalf("second run = %+v err = %v", rec, err)
	}
	// The next day the rest is read.
	opts.Now = func() time.Time { return testNow.Add(24 * time.Hour) }
	rec, err = Run(context.Background(), opts)
	if err != nil || rec.Calls != 1 || rec.StoppedAtCap {
		t.Fatalf("next day = %+v err = %v", rec, err)
	}
}

func TestBackoffDuration(t *testing.T) {
	want := []time.Duration{0, 5 * time.Minute, 10 * time.Minute, 20 * time.Minute, 40 * time.Minute, 60 * time.Minute, 60 * time.Minute}
	for n, d := range want {
		if got := BackoffDuration(n); got != d {
			t.Errorf("BackoffDuration(%d) = %v, want %v", n, got, d)
		}
	}
}

func TestRunBacksOffAfterFailures(t *testing.T) {
	setup := func(t *testing.T) (fixture, string, []string) {
		f := newFixture(t)
		repo := f.dir(t, "repos", "app")
		var paths []string
		for i := 0; i < 3; i++ {
			paths = append(paths, f.claudeFile(t, repo, fmt.Sprintf("s%d", i)))
		}
		return f, repo, paths
	}
	t.Run("the nightly job waits 5m, then 10m", func(t *testing.T) {
		f, repo, _ := setup(t)
		c := &fakeClient{replies: []fakeReply{{err: errors.New("boom")}, {err: errors.New("boom")}, noteReply(goodNote)}}
		opts := f.runOptions(c, repo)
		clock := testNow
		opts.Now = func() time.Time { return clock }
		var waits []time.Duration
		opts.WaitOnBackoff = true
		opts.Sleep = func(_ context.Context, d time.Duration) error {
			waits = append(waits, d)
			clock = clock.Add(d)
			return nil
		}
		rec, err := Run(context.Background(), opts)
		if err != nil || rec.Calls != 3 || rec.FailedCalls != 2 || rec.NotesKept != 1 {
			t.Fatalf("record = %+v err = %v", rec, err)
		}
		if !reflect.DeepEqual(waits, []time.Duration{5 * time.Minute, 10 * time.Minute}) {
			t.Fatalf("waits = %v", waits)
		}
	})
	t.Run("run --once stops at the first backoff", func(t *testing.T) {
		f, repo, paths := setup(t)
		c := &fakeClient{replies: []fakeReply{{err: errors.New("boom")}}}
		rec, err := Run(context.Background(), f.runOptions(c, repo))
		if err != nil || rec.Calls != 1 || rec.Stopped != StopBackoff {
			t.Fatalf("record = %+v err = %v", rec, err)
		}
		if cursors, _ := LoadCursors(f.workspace); len(cursors) != 0 {
			t.Fatalf("cursors moved: %+v (%v)", cursors, paths)
		}
	})
	t.Run("a wait past the deadline stops", func(t *testing.T) {
		f, repo, _ := setup(t)
		c := &fakeClient{replies: []fakeReply{{err: errors.New("boom")}}}
		opts := f.runOptions(c, repo)
		opts.WaitOnBackoff = true
		opts.Deadline = testNow.Add(time.Minute)
		rec, err := Run(context.Background(), opts)
		if err != nil || rec.Calls != 1 || rec.Stopped != StopDeadline {
			t.Fatalf("record = %+v err = %v", rec, err)
		}
	})
	t.Run("a cancelled wait stops", func(t *testing.T) {
		f, repo, _ := setup(t)
		c := &fakeClient{replies: []fakeReply{{err: errors.New("boom")}}}
		opts := f.runOptions(c, repo)
		opts.WaitOnBackoff = true
		opts.Sleep = func(context.Context, time.Duration) error { return context.Canceled }
		rec, err := Run(context.Background(), opts)
		if err != nil || rec.Calls != 1 || rec.Stopped != StopCancelled {
			t.Fatalf("record = %+v err = %v", rec, err)
		}
	})
}

func TestRunSourceWithoutModelKeepsItsPosition(t *testing.T) {
	f := newFixture(t)
	repo := f.dir(t, "repos", "app")
	path := f.claudeFile(t, repo, "s")
	c := &fakeClient{}
	opts := f.runOptions(c, repo)
	delete(opts.Models, ToolClaudeCode)
	rec, err := Run(context.Background(), opts)
	if err != nil || rec.Calls != 0 || rec.Skipped[ReasonNoMatchingModel] != 1 || c.count() != 0 {
		t.Fatalf("record = %+v err = %v", rec, err)
	}
	if cursors, _ := LoadCursors(f.workspace); cursors[path].Offset != 0 {
		t.Fatalf("cursor = %+v", cursors[path])
	}
}

func TestRunFirstEnableHonorsBackfill(t *testing.T) {
	f := newFixture(t)
	repo := f.dir(t, "repos", "app")
	writeLog(t, filepath.Join(f.claudeDir, "p", "old.jsonl"), claudeLines(t, claudeOpts{id: "old", cwd: repo, users: 4, at: testNow.AddDate(0, 0, -30)})...)
	f.claudeFile(t, repo, "new")
	c := &fakeClient{}
	rec, err := Run(context.Background(), f.runOptions(c, repo))
	if err != nil || rec.Calls != 1 || rec.Skipped[ReasonTooOld] != 1 {
		t.Fatalf("record = %+v err = %v", rec, err)
	}
}

func TestRunLockAndCancel(t *testing.T) {
	f := newFixture(t)
	repo := f.dir(t, "repos", "app")
	f.claudeFile(t, repo, "s")
	c := &fakeClient{}
	release, err := acquireLock(f.workspace, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Run(context.Background(), f.runOptions(c, repo)); !errors.Is(err, ErrBusy) {
		t.Fatalf("err = %v", err)
	}
	release()
	// A lock left by a dead run is taken over.
	if err := os.WriteFile(filepath.Join(DirPath(f.workspace), lockFile), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	old := testNow.Add(-7 * time.Hour)
	_ = os.Chtimes(filepath.Join(DirPath(f.workspace), lockFile), old, old)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rec, err := Run(ctx, f.runOptions(c, repo))
	if err == nil {
		// Scan notices the cancelled context first.
		t.Fatalf("record = %+v", rec)
	}
	if c.count() != 0 {
		t.Fatalf("calls = %d", c.count())
	}
}

func TestNotesStore(t *testing.T) {
	f := newFixture(t)
	repo := filepath.Join(f.root, "repos", "app")
	n := func(id string, at time.Time) StoredNote {
		return StoredNote{ID: id, Kind: "fact", Text: id, Quote: "q", Scope: ScopeRepo, Tool: ToolCodex, SessionID: "s", ExtractedAt: at}
	}
	added, err := AddNotes(f.workspace, repo, []StoredNote{n("a", testNow.AddDate(0, 0, -31)), n("b", testNow), n("b", testNow)})
	if err != nil || added != 2 {
		t.Fatalf("added = %d err = %v", added, err)
	}
	if added, err = AddNotes(f.workspace, repo, []StoredNote{n("b", testNow)}); err != nil || added != 0 {
		t.Fatalf("duplicate added = %d err = %v", added, err)
	}
	removed, err := PruneNotes(f.workspace, testNow)
	if err != nil || removed != 1 {
		t.Fatalf("removed = %d err = %v", removed, err)
	}
	notes, _ := ReadNotes(NotesPath(f.workspace, repo))
	if len(notes) != 1 || notes[0].ID != "b" {
		t.Fatalf("notes = %+v", notes)
	}
	if removed, err = PruneNotes(f.workspace, testNow); err != nil || removed != 0 {
		t.Fatalf("second prune = %d err = %v", removed, err)
	}
	if NoteID(ToolCodex, "s", "a  b") != NoteID(ToolCodex, "s", "a b") || NoteID(ToolCodex, "s", "a") == NoteID(ToolClaudeCode, "s", "a") {
		t.Fatal("note ids")
	}
}

func TestRunsKeepTheLatest(t *testing.T) {
	f := newFixture(t)
	for i := 0; i < maxRuns+3; i++ {
		if err := AppendRun(f.workspace, RunRecord{At: testNow, Calls: i}); err != nil {
			t.Fatal(err)
		}
	}
	runs, err := ReadRuns(f.workspace)
	if err != nil || len(runs) != maxRuns || runs[len(runs)-1].Calls != maxRuns+2 {
		t.Fatalf("runs = %d err = %v", len(runs), err)
	}
	line := FormatRun(RunRecord{At: testNow, Trigger: "manual", Stopped: StopBackoff, Error: "scan_failed", Skipped: map[Reason]int{ReasonTooShort: 2, ReasonTARSRun: 0}})
	if !strings.Contains(line, "stopped: backoff") || !strings.Contains(line, "error: scan_failed") || !strings.Contains(line, "skipped too_short 2") || strings.Contains(line, "tars_run") {
		t.Fatalf("line = %q", line)
	}
	if line := FormatRun(RunRecord{At: testNow, StoppedAtCap: true}); !strings.Contains(line, "daily cap") {
		t.Fatalf("line = %q", line)
	}
}

func TestStateRollsOverByDay(t *testing.T) {
	f := newFixture(t)
	retry := testNow.Add(time.Minute)
	if err := SaveState(f.workspace, State{Day: "2026-12-12", Calls: 9, FailCount: 2, FailedFiles: []string{"x"}, RetryAfter: retry}); err != nil {
		t.Fatal(err)
	}
	s, err := LoadState(f.workspace, "2026-12-13")
	if err != nil || s.Calls != 0 || len(s.FailedFiles) != 0 || s.FailCount != 2 || !s.RetryAfter.Equal(retry) {
		t.Fatalf("state = %+v err = %v", s, err)
	}
	if err := os.WriteFile(StatePath(f.workspace), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadState(f.workspace, "2026-12-13"); err == nil {
		t.Fatal("a broken state read")
	}
}

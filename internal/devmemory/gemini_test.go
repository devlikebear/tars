package devmemory

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// geminiMsg is one synthetic Gemini CLI chat message.
type geminiMsg struct {
	typ     string
	content any
	tools   []map[string]any
}

// writeGeminiChat writes a synthetic chat file the way the Gemini CLI
// does: one JSON document, rewritten whole as the session grows.
func writeGeminiChat(t *testing.T, path, sessionID, projectHash string, msgs []geminiMsg) {
	t.Helper()
	at := testNow.Add(-time.Hour)
	var messages []map[string]any
	for i, m := range msgs {
		stamp := at.Add(time.Duration(i) * time.Minute).Format(time.RFC3339Nano)
		msg := map[string]any{"id": "m", "timestamp": stamp, "type": m.typ, "content": m.content}
		if m.typ == "gemini" {
			msg["model"] = "synthetic-model"
			msg["thoughts"] = []any{}
			msg["tokens"] = map[string]any{"input": 1}
		}
		if m.tools != nil {
			msg["toolCalls"] = m.tools
		}
		messages = append(messages, msg)
	}
	raw, err := json.MarshalIndent(map[string]any{
		"sessionId": sessionID, "projectHash": projectHash,
		"startTime":   at.Format(time.RFC3339Nano),
		"lastUpdated": at.Add(time.Duration(len(msgs)) * time.Minute).Format(time.RFC3339Nano),
		"messages":    messages,
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// geminiTurns is users user messages, each answered, plus the CLI's own
// info message.
func geminiTurns(users int) []geminiMsg {
	var out []geminiMsg
	for i := 0; i < users; i++ {
		out = append(out,
			geminiMsg{typ: "user", content: "please do step " + string(rune('A'+i))},
			geminiMsg{typ: "gemini", content: "done with step " + string(rune('A'+i))},
		)
	}
	return append(out, geminiMsg{typ: "info", content: "a note from the CLI"})
}

func TestReadGemini(t *testing.T) {
	f := newFixture(t)
	repo := f.dir(t, "repos", "alpha")
	path := filepath.Join(f.root, "gemini", "tmp", ProjectHash(repo), "chats", "session-one.json")
	writeGeminiChat(t, path, "synthetic-session", ProjectHash(repo), []geminiMsg{
		{typ: "user", content: "add the flag"},
		{typ: "gemini", content: []map[string]any{{"text": "first part"}, {"text": "second part"}}, tools: []map[string]any{
			{"id": "c1", "name": "run_shell_command", "status": "error", "timestamp": testNow.Add(-50 * time.Minute).Format(time.RFC3339Nano), "resultDisplay": "exit 1\nboom", "result": []any{}},
			{"id": "c2", "name": "read_file", "status": "success", "result": []any{}},
		}},
		{typ: "info", content: "dropped"},
		{typ: "error", content: "dropped too"},
		{typ: "user", content: []map[string]any{{"text": "and test it"}}},
		{typ: "gemini", content: ""},
	})

	read, err := ReadGemini(path, 0, GeminiRoots([]string{repo}))
	if err != nil {
		t.Fatal(err)
	}
	if read.Offset != 6 || len(read.Sessions) != 1 {
		t.Fatalf("read = %+v", read)
	}
	s := read.Sessions[0]
	if s.Tool != ToolGemini || s.ID != "synthetic-session" || s.CWD != repo || s.TARSRun {
		t.Fatalf("session = %+v", s)
	}
	want := []Entry{
		{Role: RoleUser, Text: "add the flag"},
		{Role: RoleAssistant, Text: "first part\nsecond part"},
		{Role: RoleTool, Tool: "run_shell_command", Text: "exit 1\nboom", Failed: true},
		{Role: RoleTool, Tool: "read_file"},
		{Role: RoleUser, Text: "and test it"},
	}
	if len(s.Entries) != len(want) {
		t.Fatalf("entries = %+v", s.Entries)
	}
	for i, w := range want {
		got := s.Entries[i]
		if got.Role != w.Role || got.Text != w.Text || got.Tool != w.Tool || got.Failed != w.Failed {
			t.Fatalf("entry %d = %+v, want %+v", i, got, w)
		}
	}
	if s.Start.IsZero() || !s.End.After(s.Start) {
		t.Fatalf("times = %v %v", s.Start, s.End)
	}

	// From a later message only what follows is read.
	read, err = ReadGemini(path, 4, GeminiRoots([]string{repo}))
	if err != nil || len(read.Sessions[0].Entries) != 1 || read.Sessions[0].Offset != 4 {
		t.Fatalf("partial read = %+v, %v", read, err)
	}
	// An offset past the end starts again.
	read, err = ReadGemini(path, 99, nil)
	if err != nil || len(read.Sessions[0].Entries) != 5 || read.Sessions[0].CWD != "" {
		t.Fatalf("reset read = %+v, %v", read, err)
	}
}

func TestReadGeminiUnreadable(t *testing.T) {
	f := newFixture(t)
	garbage := filepath.Join(f.root, "garbage.json")
	if err := os.WriteFile(garbage, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadGemini(garbage, 0, nil); err == nil {
		t.Fatal("garbage read")
	}
	noID := filepath.Join(f.root, "noid.json")
	if err := os.WriteFile(noID, []byte(`{"messages":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadGemini(noID, 0, nil); readErrorCode(err) != "no_session_id" {
		t.Fatalf("err = %v", err)
	}
	if geminiText(json.RawMessage(`42`)) != "" {
		t.Fatal("a number is no text")
	}
}

func TestGeminiFilesAndDir(t *testing.T) {
	f := newFixture(t)
	if got := GeminiTmpDir(); got != filepath.Join(f.root, "home", ".gemini", "tmp") {
		t.Fatalf("dir = %q", got)
	}
	base := filepath.Join(f.root, "gemini", "tmp")
	writeGeminiChat(t, filepath.Join(base, "b", "chats", "session-2.json"), "s2", "h", nil)
	writeGeminiChat(t, filepath.Join(base, "a", "chats", "session-1.json"), "s1", "h", nil)
	writeLog(t, filepath.Join(base, "a", "logs.json"), "[]")
	writeLog(t, filepath.Join(base, "a", "chats", "other.json"), "{}")
	got := GeminiFiles(base)
	if len(got) != 2 || filepath.Base(got[0]) != "session-1.json" {
		t.Fatalf("files = %v", got)
	}
	if GeminiFiles("") != nil {
		t.Fatal("no dir, no files")
	}
}

func geminiOptions(f fixture, dir string, targets ...string) Options {
	opts := f.options(targets...)
	opts.ClaudeCode, opts.Codex = false, false
	opts.Gemini, opts.GeminiDir = true, dir
	return opts
}

func TestScanGemini(t *testing.T) {
	f := newFixture(t)
	repo := f.dir(t, "repos", "alpha")
	other := f.dir(t, "repos", "other")
	dir := filepath.Join(f.root, "gemini", "tmp")
	kept := filepath.Join(dir, "p1", "chats", "session-kept.json")
	writeGeminiChat(t, kept, "kept", ProjectHash(repo), geminiTurns(4))
	writeGeminiChat(t, filepath.Join(dir, "p2", "chats", "session-elsewhere.json"), "elsewhere", ProjectHash(other), geminiTurns(4))
	writeGeminiChat(t, filepath.Join(dir, "p3", "chats", "session-short.json"), "short", ProjectHash(repo), geminiTurns(2))

	report, err := Scan(context.Background(), geminiOptions(f, dir, repo))
	if err != nil {
		t.Fatal(err)
	}
	src := sourceOf(t, report, ToolGemini)
	if !src.Enabled || src.Files != 3 || src.Sessions != 1 || src.Skipped[ReasonNotTarget] != 1 || src.Skipped[ReasonTooShort] != 1 {
		t.Fatalf("source = %+v", src)
	}
	if len(report.Kept) != 1 || report.Kept[0].Repo != repo || report.Kept[0].Session.Tool != ToolGemini {
		t.Fatalf("kept = %+v", report.Kept)
	}

	// Nothing new: nothing kept again.
	report, err = Scan(context.Background(), geminiOptions(f, dir, repo))
	if err != nil || len(report.Kept) != 0 {
		t.Fatalf("second scan kept %+v, %v", report.Kept, err)
	}

	// The CLI rewrites the file with more messages: only those are read.
	writeGeminiChat(t, kept, "kept", ProjectHash(repo), append(geminiTurns(4), geminiTurns(4)...))
	report, err = Scan(context.Background(), geminiOptions(f, dir, repo))
	if err != nil || len(report.Kept) != 1 || report.Kept[0].Session.Offset != 9 {
		t.Fatalf("grown scan kept %+v, %v", report.Kept, err)
	}
	if got := report.Kept[0].Reduced.UserMessages; got != 4 {
		t.Fatalf("user messages = %d", got)
	}

	// The same path now holds another session: read from the start.
	writeGeminiChat(t, kept, "replaced", ProjectHash(repo), geminiTurns(5))
	report, err = Scan(context.Background(), geminiOptions(f, dir, repo))
	if err != nil || len(report.Kept) != 1 || report.Kept[0].Session.ID != "replaced" || report.Kept[0].Session.Offset != 0 {
		t.Fatalf("replaced scan kept %+v, %v", report.Kept, err)
	}
}

func TestScanGeminiOffLeavesReportUnchanged(t *testing.T) {
	f := newFixture(t)
	repo := f.dir(t, "repos", "alpha")
	dir := filepath.Join(f.root, "gemini", "tmp")
	writeGeminiChat(t, filepath.Join(dir, "p", "chats", "session-1.json"), "s", ProjectHash(repo), geminiTurns(4))
	opts := f.options(repo)
	opts.GeminiDir = dir
	report, err := Scan(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range report.Sources {
		if s.Tool == ToolGemini {
			t.Fatalf("gemini reported while off: %+v", report.Sources)
		}
	}
	if len(report.Sources) != 2 || len(report.Kept) != 0 {
		t.Fatalf("report = %+v", report)
	}
}

// TestRunGeminiPositionsAreMessageCounts drives a Gemini chat file through
// Run: a successful call moves the position to the message count, a failed
// call on the grown file holds it at the first unsent message (never 0,
// never past the end), and a source with no model keeps it where it was.
func TestRunGeminiPositionsAreMessageCounts(t *testing.T) {
	f := newFixture(t)
	repo := f.dir(t, "repos", "alpha")
	dir := filepath.Join(f.root, "gemini", "tmp")
	path := filepath.Join(dir, "p", "chats", "session-1.json")
	writeGeminiChat(t, path, "g", ProjectHash(repo), geminiTurns(4))

	c := &fakeClient{replies: []fakeReply{
		{content: `{"notes":[]}`}, // first night: read, nothing to keep
		{content: `{"notes":[`},   // second night: a broken reply fails the call
		{content: `{"notes":[]}`}, // third night: retried
	}}
	opts := f.runOptions(c, repo)
	opts.Scan = geminiOptions(f, dir, repo)
	opts.Models = map[Tool]Model{ToolGemini: {Client: c, Candidate: Candidate{Source: CandidateRole, Kind: "gemini"}}}
	cursorAt := func() Cursor {
		t.Helper()
		cursors, err := LoadCursors(f.workspace)
		if err != nil {
			t.Fatal(err)
		}
		return cursors[path]
	}

	rec, err := Run(context.Background(), opts)
	if err != nil || rec.Calls != 1 || rec.FailedCalls != 0 {
		t.Fatalf("first run = %+v err = %v", rec, err)
	}
	if got := cursorAt(); got.Offset != 9 || got.HeadHash != geminiIdentity("g") {
		t.Fatalf("after the first run cursor = %+v, want 9 messages", got)
	}

	// The CLI rewrites the file with four more turns; the call fails.
	writeGeminiChat(t, path, "g", ProjectHash(repo), append(geminiTurns(4), geminiTurns(4)...))
	opts.Now = func() time.Time { return testNow.Add(24 * time.Hour) }
	rec, err = Run(context.Background(), opts)
	if err != nil || rec.Calls != 1 || rec.FailedCalls != 1 {
		t.Fatalf("failing run = %+v err = %v", rec, err)
	}
	if got := cursorAt(); got.Offset != 9 {
		t.Fatalf("a failed call moved the cursor to %d, want 9 (the first unsent message)", got.Offset)
	}

	// A source with no model is skipped and keeps its position.
	noModel := opts
	noModel.Models = map[Tool]Model{}
	noModel.Now = func() time.Time { return testNow.Add(48 * time.Hour) }
	rec, err = Run(context.Background(), noModel)
	if err != nil || rec.Calls != 0 || rec.Skipped[ReasonNoMatchingModel] != 1 {
		t.Fatalf("no-model run = %+v err = %v", rec, err)
	}
	if got := cursorAt(); got.Offset != 9 {
		t.Fatalf("no model moved the cursor to %d", got.Offset)
	}

	// Retried with a model: only the four new turns are sent, then the
	// position is the whole file.
	opts.Now = func() time.Time { return testNow.Add(72 * time.Hour) }
	rec, err = Run(context.Background(), opts)
	if err != nil || rec.Calls != 1 || rec.FailedCalls != 0 || rec.SessionsRead != 1 {
		t.Fatalf("retry run = %+v err = %v", rec, err)
	}
	if got := cursorAt(); got.Offset != 18 {
		t.Fatalf("after the retry cursor = %d, want 18", got.Offset)
	}
	if c.count() != 3 {
		t.Fatalf("calls = %d", c.count())
	}
}

func TestScanGeminiDeferredCursors(t *testing.T) {
	f := newFixture(t)
	repo := f.dir(t, "repos", "alpha")
	dir := filepath.Join(f.root, "gemini", "tmp")
	path := filepath.Join(dir, "p", "chats", "session-1.json")
	writeGeminiChat(t, path, "s", ProjectHash(repo), geminiTurns(4))
	opts := geminiOptions(f, dir, repo)
	opts.DeferCursors = true
	report, err := Scan(context.Background(), opts)
	if err != nil || len(report.Files) != 1 || report.Files[0].Tool != ToolGemini || report.Files[0].Hold != 9 {
		t.Fatalf("files = %+v, %v", report.Files, err)
	}
	if n, err := CommitCursors(f.workspace, report.Files); err != nil || n != 1 {
		t.Fatalf("commit = %d, %v", n, err)
	}
	cursors, err := LoadCursors(f.workspace)
	if err != nil || cursors[path].Offset != 9 || cursors[path].HeadHash != geminiIdentity("s") || cursors[path].HeadLen != 0 {
		t.Fatalf("cursors = %+v, %v", cursors, err)
	}
	report, err = Scan(context.Background(), geminiOptions(f, dir, repo))
	if err != nil || len(report.Kept) != 0 {
		t.Fatalf("after commit kept %+v, %v", report.Kept, err)
	}
	// A garbled file keeps its old position and is reported.
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := geminiCursorAt(path, 1); err == nil {
		t.Fatal("cursor of a garbled file")
	}
	report, err = Scan(context.Background(), geminiOptions(f, dir, repo))
	if err != nil || len(report.Unreadable) != 1 || report.Unreadable[0].Tool != ToolGemini {
		t.Fatalf("unreadable = %+v, %v", report.Unreadable, err)
	}
}

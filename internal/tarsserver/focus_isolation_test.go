package tarsserver

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/rs/zerolog"
)

type focusIsolationCreated struct {
	SessionID string                 `json:"session_id"`
	Pipeline  focuspipeline.Pipeline `json:"pipeline"`
	Isolation string                 `json:"isolation"`
}

// A create that leaves isolate out gets the server's decision: a git
// folder with a template that opens a pull request works in its own
// worktree; anything else works in the folder. An explicit value wins.
func TestFocusCreateDecidesIsolation(t *testing.T) {
	isolateGitEnv(t)
	f := newWorktreeFixture(t)
	d, _ := createFocusDriver(t, f.store, focusPlanReply)
	h := newFocusPipelineHandler(f.store, f.c, d, zerolog.Nop())
	plain := t.TempDir()
	// A fresh `git init` with no commit: a worktree has nothing to branch
	// from, so the task works in the folder, as before.
	empty := t.TempDir()
	gitRun(t, empty, "init", "-q", "-b", "main")

	cases := []struct {
		name      string
		body      string
		isolated  bool
		isolation string
	}{
		{"omitted, git folder, dev", `{"goal":"g","cwd":` + jsonString(f.repo) + `}`, true, focuspipeline.IsolationAuto},
		{"omitted, git folder, writing", `{"goal":"g","template":"writing","cwd":` + jsonString(f.repo) + `}`, false, focuspipeline.IsolationAuto},
		{"omitted, plain folder, dev", `{"goal":"g","cwd":` + jsonString(plain) + `}`, false, focuspipeline.IsolationAuto},
		{"omitted, repository with no commit, dev", `{"goal":"g","cwd":` + jsonString(empty) + `}`, false, focuspipeline.IsolationAuto},
		{"explicit false, git folder, dev", `{"goal":"g","isolate":false,"cwd":` + jsonString(f.repo) + `}`, false, focuspipeline.IsolationExplicit},
		{"explicit true, git folder, writing", `{"goal":"g","isolate":true,"template":"writing","cwd":` + jsonString(f.repo) + `}`, true, focuspipeline.IsolationExplicit},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", c.body, true)
			if rec.Code != http.StatusCreated {
				t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
			}
			var out focusIsolationCreated
			decodeInto(t, rec, &out)
			if out.Isolation != c.isolation || out.Pipeline.Isolation != c.isolation {
				t.Fatalf("isolation = %q / %q, want %q", out.Isolation, out.Pipeline.Isolation, c.isolation)
			}
			sess, err := f.store.Get(out.SessionID)
			if err != nil {
				t.Fatal(err)
			}
			if got := sess.Worktree != nil; got != c.isolated {
				t.Fatalf("isolated = %v, want %v (%+v)", got, c.isolated, sess.Worktree)
			}
			if c.isolated && sess.CurrentDir != sess.Worktree.Dir {
				t.Fatalf("cwd %q is not the worktree %q", sess.CurrentDir, sess.Worktree.Dir)
			}
		})
	}

	// A release keeps its own rule: left out, it is not isolated.
	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":"Release: ship it","kind":"release","cwd":`+jsonString(f.repo)+`}`, true)
	var out focusIsolationCreated
	decodeInto(t, rec, &out)
	if rec.Code != http.StatusCreated {
		t.Fatalf("release: %d %s", rec.Code, rec.Body.String())
	}
	if sess, _ := f.store.Get(out.SessionID); sess.Worktree != nil {
		t.Fatalf("release isolated: %+v", sess.Worktree)
	}

	// carry still needs an explicit true.
	sha := "0123456789abcdef0123456789abcdef01234567"
	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":"g","cwd":`+jsonString(f.repo)+`,"worktree_base":"head","carry":"`+sha+`"}`, true); rec.Code != http.StatusBadRequest {
		t.Fatalf("carry without isolate: %d %s", rec.Code, rec.Body.String())
	}
}

// The folder check and the recent folders say when a repository has no
// commit yet, so the New task screen shows the same default the server
// decides (focusIsolation keeps such a task in the folder).
func TestSessionFoldersMarkNoCommit(t *testing.T) {
	isolateGitEnv(t)
	f := newWorktreeFixture(t)
	h := newSessionFoldersHandler(f.c)
	empty := realDir(t, t.TempDir())
	gitRun(t, empty, "init", "-q", "-b", "main")

	probe := func(dir string) chatFolder {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/admin/session-folders?path="+url.QueryEscape(dir), nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("probe %s: %d %s", dir, rec.Code, rec.Body.String())
		}
		var resp struct {
			Folder chatFolder `json:"folder"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		return resp.Folder
	}
	if got := probe(empty); got.RepoRoot == "" || !got.NoCommit {
		t.Fatalf("empty repository = %+v", got)
	}
	if got := probe(f.repo); got.RepoRoot == "" || got.NoCommit {
		t.Fatalf("repository with commits = %+v", got)
	}
	if got := probe(realDir(t, t.TempDir())); got.RepoRoot != "" || got.NoCommit {
		t.Fatalf("plain folder = %+v", got)
	}

	// The recent list carries it too (a picked recent folder skips the probe).
	s, err := f.store.Create("empty repo")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.store.SetWorkDirs(s.ID, []string{empty}, empty); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/admin/session-folders", nil))
	var resp struct {
		Recent []chatFolder `json:"recent"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Recent) == 0 || resp.Recent[0].Path != empty || !resp.Recent[0].NoCommit {
		t.Fatalf("recent = %+v", resp.Recent)
	}
}

// The queue takes the same body: a request that leaves isolate out keeps
// it left out (in the queue file too) and is decided when it opens.
func TestFocusQueueDecidesIsolation(t *testing.T) {
	f := newWorktreeFixture(t)
	_, _, h := queueDriver(t, f, 2)
	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/queue", `{"goal":"queued","cwd":`+jsonString(f.repo)+`,"start":true}`, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("queue add = %d %s", rec.Code, rec.Body.String())
	}
	var out queueAddResponse
	decodeInto(t, rec, &out)
	sess, err := f.store.Get(out.SessionID)
	if err != nil || sess.Worktree == nil {
		t.Fatalf("queued task not isolated: %+v %v", sess, err)
	}

	// A new entry keeps a left-out isolate left out through the file.
	var stored focusQueueEntry
	if err := json.Unmarshal([]byte(`{"request":{"goal":"g","cwd":"/x"},"three_state_isolate":true}`), &stored); err != nil {
		t.Fatal(err)
	}
	again, err := json.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	var back focusQueueEntry
	if err := json.Unmarshal(again, &back); err != nil || upgradeQueueEntry(back).Request.Isolate != nil {
		t.Fatalf("a left-out isolate did not stay left out: %s", again)
	}
}

// An entry written while isolate was a plain bool with omitempty lost its
// explicit false: it is read back as false, never as "the server decides".
func TestFocusQueueReadsOldEntriesAsNotIsolated(t *testing.T) {
	var old focusQueueEntry
	if err := json.Unmarshal([]byte(`{"id":"q1","state":"queued","request":{"goal":"g","cwd":"/x"}}`), &old); err != nil {
		t.Fatal(err)
	}
	up := upgradeQueueEntry(old)
	if up.Request.Isolate == nil || *up.Request.Isolate || !up.ThreeStateIsolate {
		t.Fatalf("old entry = %+v", up.Request.Isolate)
	}
	var oldOn focusQueueEntry
	if err := json.Unmarshal([]byte(`{"id":"q2","state":"queued","request":{"goal":"g","cwd":"/x","isolate":true}}`), &oldOn); err != nil {
		t.Fatal(err)
	}
	if up := upgradeQueueEntry(oldOn); up.Request.Isolate == nil || !*up.Request.Isolate {
		t.Fatalf("old explicit true = %+v", up.Request.Isolate)
	}

	// Loading the queue file applies it.
	q := &focusQueue{path: filepath.Join(t.TempDir(), focusQueueFileName)}
	if err := os.WriteFile(q.path, []byte(`{"entries":[{"id":"q1","state":"failed","request":{"goal":"g","cwd":"/x"}}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := q.load(); err != nil {
		t.Fatal(err)
	}
	if got := q.entries[0].Request.Isolate; got == nil || *got {
		t.Fatalf("loaded old entry isolate = %v", got)
	}
}

// A phone leaves isolate out and gets a worktree in a git folder with a
// pull request; it may not turn isolation off.
func TestFocusDeviceCreateIsolation(t *testing.T) {
	isolateGitEnv(t)
	f := newWorktreeFixture(t)
	d, _ := createFocusDriver(t, f.store, focusPlanReply)
	h := newFocusPipelineHandler(f.store, f.c, d, zerolog.Nop())
	registerDeviceFolders(t, f, f.repo)
	cwd := `"cwd":` + jsonString(f.repo)

	if rec := focusRequestAs(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":"g","isolate":false,`+cwd+`}`, serverauth.RoleFocus); rec.Code != http.StatusForbidden {
		t.Fatalf("isolate false from a phone: %d %s", rec.Code, rec.Body.String())
	}
	if list, _ := f.store.List(); len(list) != 0 {
		t.Fatalf("a refused create left sessions: %+v", list)
	}
	for _, body := range []string{`{"goal":"g","goal_mode":true,` + cwd + `}`, `{"goal":"g","isolate":true,` + cwd + `}`} {
		rec := focusRequestAs(t, h, http.MethodPost, "/v1/focus/pipelines", body, serverauth.RoleFocus)
		if rec.Code != http.StatusCreated {
			t.Fatalf("%s: %d %s", body, rec.Code, rec.Body.String())
		}
		var out focusIsolationCreated
		decodeInto(t, rec, &out)
		sess, err := f.store.Get(out.SessionID)
		if err != nil || sess.Worktree == nil {
			t.Fatalf("%s: phone task not isolated: %+v %v", body, sess.Worktree, err)
		}
		waitDriverIdle(t, d, out.SessionID)
	}
}

// A goal-mode task told to work in the folder itself, with a pull request
// to push, leaves one notice when the folder is the default branch or has
// uncommitted changes. It is never refused.
func TestFocusCreateInFolderNotice(t *testing.T) {
	isolateGitEnv(t)
	f := newWorktreeFixture(t)
	d, _ := createFocusDriver(t, f.store, focusPlanReply)
	h := newFocusPipelineHandler(f.store, f.c, d, zerolog.Nop())
	cwd := `"cwd":` + jsonString(f.repo)

	notices := func(t *testing.T, body string) []focuspipeline.Card {
		t.Helper()
		rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", body, true)
		if rec.Code != http.StatusCreated {
			t.Fatalf("%s: %d %s", body, rec.Code, rec.Body.String())
		}
		var out focusIsolationCreated
		decodeInto(t, rec, &out)
		var cards []focuspipeline.Card
		for _, c := range out.Pipeline.Cards {
			if c.Kind == focuspipeline.CardNotice && c.Title == focuspipeline.NoticeWorkingInFolder {
				cards = append(cards, c)
			}
		}
		return cards
	}

	// On main (the default branch), clean.
	cards := notices(t, `{"goal":"g","isolate":false,"goal_mode":true,`+cwd+`}`)
	if len(cards) != 1 {
		t.Fatalf("on main: %d notices", len(cards))
	}
	var payload map[string]any
	if err := json.Unmarshal(cards[0].Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload["branch"] != "main" || payload["default_branch"] != "main" || payload["on_default"] != true || payload["dirty_files"] != float64(0) {
		t.Fatalf("payload = %v", payload)
	}
	// Goal mode after the plan counts as goal mode.
	if n := len(notices(t, `{"goal":"g","isolate":false,"goal_mode_after_plan":true,`+cwd+`}`)); n != 1 {
		t.Fatalf("goal mode after plan: %d notices", n)
	}
	// Goal mode off, no pr stage, or isolated: none.
	for _, body := range []string{
		`{"goal":"g","isolate":false,` + cwd + `}`,
		`{"goal":"g","isolate":false,"goal_mode":true,"template":"writing",` + cwd + `}`,
		`{"goal":"g","goal_mode":true,` + cwd + `}`,
	} {
		if n := len(notices(t, body)); n != 0 {
			t.Fatalf("%s: %d notices", body, n)
		}
	}

	// A clean feature branch: none; with uncommitted changes: one.
	gitRun(t, f.repo, "switch", "-q", "-c", "feat/x")
	if n := len(notices(t, `{"goal":"g","isolate":false,"goal_mode":true,`+cwd+`}`)); n != 0 {
		t.Fatalf("clean feature branch: %d notices", n)
	}
	if err := os.WriteFile(filepath.Join(f.repo, "a.txt"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if n := len(notices(t, `{"goal":"g","isolate":false,"goal_mode":true,`+cwd+`}`)); n != 1 {
		t.Fatalf("dirty feature branch: %d notices", n)
	}
}

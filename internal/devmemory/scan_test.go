package devmemory

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/pkg/session"
)

func sourceOf(t *testing.T, r Report, tool Tool) SourceReport {
	t.Helper()
	for _, s := range r.Sources {
		if s.Tool == tool {
			return s
		}
	}
	t.Fatalf("no source %s in %+v", tool, r.Sources)
	return SourceReport{}
}

func TestScanExcludesWhatTARSRan(t *testing.T) {
	f := newFixture(t)
	repo := f.dir(t, "repos", "app")
	worktree := f.dir(t, "workspace", "_shared", "session-worktrees", "app", "s9")
	inTemp := f.dir(t, "tmp", "scratch")
	tests := []struct {
		name string
		o    claudeOpts
		want Reason // "" = kept
	}{
		{"the developer's own session is kept", claudeOpts{id: "own", cwd: repo, users: 4}, ""},
		{"claude -p (sdk-cli) is TARS's", claudeOpts{id: "sdk", cwd: repo, entrypoint: "sdk-cli", users: 4}, ReasonTARSRun},
		{"a session worktree is TARS's", claudeOpts{id: "wt", cwd: worktree, users: 4}, ReasonTARSRun},
		{"a temp folder is TARS's", claudeOpts{id: "tmp", cwd: inTemp, users: 4}, ReasonTARSRun},
		{"a sidechain-only session never shows up", claudeOpts{id: "side", cwd: repo, sidechain: true, users: 4}, "none"},
	}
	for i, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_ = os.RemoveAll(f.claudeDir)
			writeLog(t, filepath.Join(f.claudeDir, "p", "s"+string(rune('0'+i))+".jsonl"), claudeLines(t, tc.o)...)
			opts := f.options(repo, worktree, inTemp)
			opts.DryRun = true
			r, err := Scan(context.Background(), opts)
			if err != nil {
				t.Fatal(err)
			}
			src := sourceOf(t, r, ToolClaudeCode)
			switch tc.want {
			case "":
				if src.Sessions != 1 || len(r.Kept) != 1 {
					t.Fatalf("not kept: %+v", src)
				}
			case "none":
				if src.Sessions != 0 || src.Skipped[ReasonTARSRun] != 0 {
					t.Fatalf("sidechain session counted: %+v", src)
				}
			default:
				if src.Sessions != 0 || src.Skipped[tc.want] != 1 {
					t.Fatalf("want %s: %+v", tc.want, src)
				}
			}
		})
	}
}

func TestScanCodexTempDirExcluded(t *testing.T) {
	f := newFixture(t)
	repo := f.dir(t, "repos", "app")
	writeLog(t, filepath.Join(f.codexDir, "a.jsonl"), codexLines(t, repo, "codex_cli_rs", testNow, 4)...)
	writeLog(t, filepath.Join(f.codexDir, "b.jsonl"), codexLines(t, f.dir(t, "tmp", "x"), "codex_cli_rs", testNow, 4)...)
	writeLog(t, filepath.Join(f.codexDir, "c.jsonl"), codexLines(t, repo, "codex_exec", testNow, 4)...)
	writeLog(t, filepath.Join(f.codexDir, "d.jsonl"), "garbage")
	opts := f.options(repo)
	opts.DryRun = true
	r, err := Scan(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	src := sourceOf(t, r, ToolCodex)
	if src.Files != 4 || src.Sessions != 1 || src.Skipped[ReasonTARSRun] != 2 || src.Skipped[ReasonUnreadable] != 1 {
		t.Fatalf("codex = %+v", src)
	}
	if len(r.Unreadable) != 1 || r.Unreadable[0].Code != "no_session_meta" {
		t.Fatalf("unreadable = %+v", r.Unreadable)
	}
}

func TestScanTargetRepositories(t *testing.T) {
	f := newFixture(t)
	piped := f.gitRepo(t, "piped")
	other := f.gitRepo(t, "other")
	extra := f.gitRepo(t, "extra")
	sub := f.dir(t, "repos", "piped", "internal", "pkg")
	writeLog(t, filepath.Join(f.claudeDir, "p", "1.jsonl"), claudeLines(t, claudeOpts{id: "a", cwd: sub, users: 4})...)
	writeLog(t, filepath.Join(f.claudeDir, "p", "2.jsonl"), claudeLines(t, claudeOpts{id: "b", cwd: other, users: 4})...)
	writeLog(t, filepath.Join(f.claudeDir, "p", "3.jsonl"), claudeLines(t, claudeOpts{id: "c", cwd: extra, users: 4})...)
	writeLog(t, filepath.Join(f.claudeDir, "p", "4.jsonl"), claudeLines(t, claudeOpts{id: "d", cwd: f.dir(t, "nogit"), users: 4})...)

	topLevel := GitTopLevel(context.Background())
	targets := TargetRepos([]string{sub}, []string{extra, "relative/ignored", ""}, topLevel)
	if len(targets) != 2 || targets[0] != extra || targets[1] != piped {
		t.Fatalf("targets = %v", targets)
	}
	opts := f.options(targets...)
	opts.TopLevel = topLevel
	opts.DryRun = true
	r, err := Scan(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	src := sourceOf(t, r, ToolClaudeCode)
	if src.Sessions != 2 || src.Skipped[ReasonNotTarget] != 2 {
		t.Fatalf("claude = %+v", src)
	}
	if len(r.Repos) != 2 || r.Repos[0].Repo != extra || r.Repos[1].Repo != piped || r.Repos[0].Chars == 0 {
		t.Fatalf("repos = %+v", r.Repos)
	}
}

func TestScanLinkedWorktreeBelongsToItsRepository(t *testing.T) {
	f := newFixture(t)
	repo := f.gitRepo(t, "app")
	git := func(args ...string) {
		t.Helper()
		full := append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)
		if out, err := exec.Command("git", full...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	git("commit", "-q", "--allow-empty", "-m", "start")
	live := filepath.Join(repo, ".claude", "worktrees", "feat-x")
	git("worktree", "add", "-q", "-b", "feat-x", live)
	outside := filepath.Join(f.root, "elsewhere", "feat-y")
	git("worktree", "add", "-q", "-b", "feat-y", outside)
	gone := filepath.Join(repo, ".claude", "worktrees", "feat-gone")

	topLevel := GitTopLevel(context.Background())
	if top, ok := topLevel(filepath.Join(live, ".")); !ok || top != repo {
		t.Fatalf("live worktree top = %q %v, want %q", top, ok, repo)
	}
	if top, ok := topLevel(outside); !ok || top != repo {
		t.Fatalf("outside worktree top = %q %v, want %q", top, ok, repo)
	}
	if top, ok := topLevel(filepath.Join(repo, "sub")); ok {
		t.Fatalf("a missing folder resolved to %q", top)
	}
	sub := f.dir(t, "repos", "app", "internal")
	if top, ok := topLevel(sub); !ok || top != repo {
		t.Fatalf("subfolder top = %q %v", top, ok)
	}

	for i, cwd := range []string{live, outside, gone} {
		writeLog(t, filepath.Join(f.claudeDir, "p", fmt.Sprintf("w%d.jsonl", i)), claudeLines(t, claudeOpts{id: fmt.Sprintf("w%d", i), cwd: cwd, users: 4})...)
	}
	opts := f.options(repo)
	opts.TopLevel = topLevel
	opts.DryRun = true
	r, err := Scan(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if src := sourceOf(t, r, ToolClaudeCode); src.Sessions != 3 || src.Skipped[ReasonNotTarget] != 0 {
		t.Fatalf("claude = %+v", src)
	}
}

func TestMainCheckout(t *testing.T) {
	// Absolute paths come from a real absolute base, so the cases hold on
	// Windows too, where "/r" is not absolute.
	base := t.TempDir()
	abs := func(p string) string {
		if p == "" {
			return ""
		}
		return filepath.Join(base, filepath.FromSlash(p))
	}
	for _, tc := range []struct {
		dir, common string
		commonAbs   bool
		want        string
	}{
		{"r", ".git", false, "r"},
		{"r/a/b", "../../.git", false, "r"},
		{"w", "r/.git", true, "r"},
		{"r/sub", "r/.git/modules/sub", true, ""},
		{"bare.git", ".", false, ""},
		{"r", "", false, ""},
	} {
		common := filepath.FromSlash(tc.common)
		if tc.commonAbs {
			common = abs(tc.common)
		}
		if got := mainCheckout(abs(tc.dir), common); got != abs(tc.want) {
			t.Errorf("mainCheckout(%q, %q) = %q, want %q", abs(tc.dir), common, got, abs(tc.want))
		}
	}
}

func TestTargetReposKeepsAConfiguredFolderOutsideGit(t *testing.T) {
	f := newFixture(t)
	plain := f.dir(t, "plain")
	targets := TargetRepos(nil, []string{plain}, GitTopLevel(context.Background()))
	if len(targets) != 1 || targets[0] != plain {
		t.Fatalf("targets = %v", targets)
	}
	writeLog(t, filepath.Join(f.claudeDir, "p", "1.jsonl"), claudeLines(t, claudeOpts{id: "a", cwd: filepath.Join(plain, "x"), users: 4})...)
	opts := f.options(targets...)
	opts.TopLevel = GitTopLevel(context.Background())
	opts.DryRun = true
	r, err := Scan(context.Background(), opts)
	if err != nil || sourceOf(t, r, ToolClaudeCode).Sessions != 1 {
		t.Fatalf("report = %+v err = %v", r, err)
	}
}

func TestPipelineFolders(t *testing.T) {
	f := newFixture(t)
	source := f.gitRepo(t, "source")
	plain := f.gitRepo(t, "plain")
	sessions := session.NewStore(f.workspace)
	isolated, err := sessions.Create("isolated")
	if err != nil {
		t.Fatal(err)
	}
	wt := f.dir(t, "workspace", "_shared", "session-worktrees", "source", isolated.ID)
	if err := sessions.SetWorktree(isolated.ID, &session.SessionWorktree{Path: wt, Dir: wt, Branch: "tars/session-x", SourceDir: source}); err != nil {
		t.Fatal(err)
	}
	direct, err := sessions.Create("direct")
	if err != nil {
		t.Fatal(err)
	}
	if err := sessions.SetWorkDirs(direct.ID, []string{plain}, plain); err != nil {
		t.Fatal(err)
	}
	chat, err := sessions.Create("not a pipeline")
	if err != nil {
		t.Fatal(err)
	}
	if err := sessions.SetWorkDirs(chat.ID, []string{f.gitRepo(t, "chat")}, ""); err != nil {
		t.Fatal(err)
	}
	store := focuspipeline.NewStore(filepath.Join(f.workspace, "sessions"))
	for _, id := range []string{isolated.ID, direct.ID, "gone"} {
		if err := store.Save(focuspipeline.Pipeline{SessionID: id}); err != nil {
			t.Fatal(err)
		}
	}
	folders, err := PipelineFolders(f.workspace)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(folders, "|")
	if !strings.Contains(joined, source) || !strings.Contains(joined, plain) || strings.Contains(joined, "session-worktrees") || strings.Contains(joined, "chat") {
		t.Fatalf("folders = %v", folders)
	}
	targets := TargetRepos(folders, nil, GitTopLevel(context.Background()))
	if len(targets) != 2 {
		t.Fatalf("targets = %v", targets)
	}
}

func TestScanSkipsShortSessions(t *testing.T) {
	f := newFixture(t)
	repo := f.dir(t, "repos", "app")
	writeLog(t, filepath.Join(f.claudeDir, "p", "short.jsonl"), claudeLines(t, claudeOpts{id: "s", cwd: repo, users: MinUserMessages - 1})...)
	opts := f.options(repo)
	opts.DryRun = true
	r, err := Scan(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if src := sourceOf(t, r, ToolClaudeCode); src.Sessions != 0 || src.Skipped[ReasonTooShort] != 1 {
		t.Fatalf("claude = %+v", src)
	}
}

func TestScanCursors(t *testing.T) {
	t.Run("a real scan saves positions and the next one resumes", func(t *testing.T) {
		f := newFixture(t)
		repo := f.dir(t, "repos", "app")
		path := filepath.Join(f.claudeDir, "p", "s.jsonl")
		writeLog(t, path, claudeLines(t, claudeOpts{id: "s", cwd: repo, users: 4})...)
		r, err := Scan(context.Background(), f.options(repo))
		if err != nil || r.CursorsSaved != 1 || len(r.Kept) != 1 {
			t.Fatalf("first scan = %+v err = %v", r, err)
		}
		cursors, err := LoadCursors(f.workspace)
		info, _ := os.Stat(path)
		if err != nil || cursors[path].Offset != info.Size() || cursors[path].HeadHash == "" {
			t.Fatalf("cursors = %+v err = %v", cursors, err)
		}
		appendLog(t, path, claudeLines(t, claudeOpts{id: "s", cwd: repo, users: 5, at: testNow.Add(-time.Minute)})...)
		r, err = Scan(context.Background(), f.options(repo))
		if err != nil || len(r.Kept) != 1 {
			t.Fatalf("second scan = %+v err = %v", r, err)
		}
		if got := r.Kept[0].Reduced.UserMessages; got != 5 {
			t.Fatalf("second scan read %d user messages, want only the 5 new ones", got)
		}
	})
	t.Run("a replaced file is read from the start", func(t *testing.T) {
		f := newFixture(t)
		repo := f.dir(t, "repos", "app")
		path := filepath.Join(f.claudeDir, "p", "s.jsonl")
		writeLog(t, path, claudeLines(t, claudeOpts{id: "s", cwd: repo, users: 4})...)
		if _, err := Scan(context.Background(), f.options(repo)); err != nil {
			t.Fatal(err)
		}
		// Same size and longer, different head: a new file under the old
		// name.
		writeLog(t, path, claudeLines(t, claudeOpts{id: "t", cwd: repo, users: 6})...)
		r, err := Scan(context.Background(), f.options(repo))
		if err != nil || len(r.Kept) != 1 || r.Kept[0].Session.ID != "t" || r.Kept[0].Reduced.UserMessages != 6 {
			t.Fatalf("report = %+v err = %v", r, err)
		}
	})
	t.Run("a short session is read again from its start once it grows", func(t *testing.T) {
		f := newFixture(t)
		repo := f.dir(t, "repos", "app")
		path := filepath.Join(f.claudeDir, "p", "s.jsonl")
		writeLog(t, path, claudeLines(t, claudeOpts{id: "done", cwd: repo, users: 4})...)
		info, _ := os.Stat(path)
		doneEnd := info.Size()
		appendLog(t, path, claudeLines(t, claudeOpts{id: "open", cwd: repo, users: 3})...)
		r, err := Scan(context.Background(), f.options(repo))
		if err != nil || len(r.Kept) != 1 || sourceOf(t, r, ToolClaudeCode).Skipped[ReasonTooShort] != 1 {
			t.Fatalf("first scan = %+v err = %v", r, err)
		}
		cursors, _ := LoadCursors(f.workspace)
		if cursors[path].Offset != doneEnd {
			t.Fatalf("offset %d, want %d (the short session's first line)", cursors[path].Offset, doneEnd)
		}
		appendLog(t, path, claudeLines(t, claudeOpts{id: "open", cwd: repo, users: 3, at: testNow.Add(-time.Minute)})...)
		r, err = Scan(context.Background(), f.options(repo))
		if err != nil || len(r.Kept) != 1 || r.Kept[0].Session.ID != "open" || r.Kept[0].Reduced.UserMessages != 6 {
			t.Fatalf("second scan = %+v err = %v", r.Kept, err)
		}
	})
	t.Run("a first read held at the start keeps the backfill rule", func(t *testing.T) {
		f := newFixture(t)
		repo := f.dir(t, "repos", "app")
		path := filepath.Join(f.claudeDir, "p", "s.jsonl")
		writeLog(t, path, claudeLines(t, claudeOpts{id: "open", cwd: repo, users: 2})...)
		r, err := Scan(context.Background(), f.options(repo))
		if err != nil || r.CursorsSaved != 0 {
			t.Fatalf("report = %+v err = %v", r, err)
		}
		if cursors, _ := LoadCursors(f.workspace); len(cursors) != 0 {
			t.Fatalf("cursors = %+v", cursors)
		}
	})
	t.Run("a dry run writes nothing", func(t *testing.T) {
		f := newFixture(t)
		repo := f.dir(t, "repos", "app")
		writeLog(t, filepath.Join(f.claudeDir, "p", "s.jsonl"), claudeLines(t, claudeOpts{id: "s", cwd: repo, users: 4})...)
		opts := f.options(repo)
		opts.DryRun = true
		r, err := Scan(context.Background(), opts)
		if err != nil || r.CursorsSaved != 0 || len(r.Kept) != 1 {
			t.Fatalf("report = %+v err = %v", r, err)
		}
		if _, err := os.Stat(filepath.Join(f.workspace, "_shared", "dev-memory")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("dry run created the dev-memory folder: %v", err)
		}
	})
	t.Run("deferred cursors are reported, not saved, until committed", func(t *testing.T) {
		f := newFixture(t)
		repo := f.dir(t, "repos", "app")
		path := filepath.Join(f.claudeDir, "p", "s.jsonl")
		writeLog(t, path, claudeLines(t, claudeOpts{id: "s", cwd: repo, users: 4})...)
		opts := f.options(repo)
		opts.DeferCursors = true
		r, err := Scan(context.Background(), opts)
		if err != nil || r.CursorsSaved != 0 || len(r.Kept) != 1 || r.Kept[0].Path != path {
			t.Fatalf("report = %+v err = %v", r, err)
		}
		if _, err := os.Stat(CursorsPath(f.workspace)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("deferred scan wrote cursors: %v", err)
		}
		info, _ := os.Stat(path)
		if len(r.Files) != 1 || r.Files[0].Path != path || r.Files[0].Hold != info.Size() || r.Files[0].Had || r.Files[0].Tool != ToolClaudeCode {
			t.Fatalf("files = %+v", r.Files)
		}
		// A first read held at the start saves nothing.
		if n, err := CommitCursors(f.workspace, []FilePos{{Path: path, Hold: 0}}); err != nil || n != 0 {
			t.Fatalf("commit at start = %d err = %v", n, err)
		}
		if n, err := CommitCursors(f.workspace, r.Files); err != nil || n != 1 {
			t.Fatalf("commit = %d err = %v", n, err)
		}
		r, err = Scan(context.Background(), opts)
		if err != nil || len(r.Kept) != 0 || len(r.Files) != 1 || !r.Files[0].Had {
			t.Fatalf("after commit = %+v err = %v", r, err)
		}
		if n, err := CommitCursors(f.workspace, nil); err != nil || n != 0 {
			t.Fatalf("empty commit = %d err = %v", n, err)
		}
	})
	t.Run("a file shorter than its saved position starts over", func(t *testing.T) {
		f := newFixture(t)
		path := filepath.Join(f.claudeDir, "p", "s.jsonl")
		writeLog(t, path, "{}")
		if offset, first := startFrom(path, 3, Cursor{Path: path, Offset: 100}, true); offset != 0 || first {
			t.Fatalf("offset %d first %v", offset, first)
		}
	})
}

func TestScanBackfill(t *testing.T) {
	f := newFixture(t)
	repo := f.dir(t, "repos", "app")
	old := claudeLines(t, claudeOpts{id: "old", cwd: repo, users: 4, at: testNow.AddDate(0, 0, -30)})
	recent := claudeLines(t, claudeOpts{id: "new", cwd: repo, users: 4, at: testNow.AddDate(0, 0, -2)})
	writeLog(t, filepath.Join(f.claudeDir, "p", "mixed.jsonl"), append(old, recent...)...)
	stale := filepath.Join(f.claudeDir, "p", "stale.jsonl")
	writeLog(t, stale, claudeLines(t, claudeOpts{id: "stale", cwd: repo, users: 4, at: testNow.AddDate(0, 0, -40)})...)
	if err := os.Chtimes(stale, testNow.AddDate(0, 0, -40), testNow.AddDate(0, 0, -40)); err != nil {
		t.Fatal(err)
	}
	opts := f.options(repo)
	r, err := Scan(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	src := sourceOf(t, r, ToolClaudeCode)
	if src.Sessions != 1 || r.Kept[0].Session.ID != "new" || src.Skipped[ReasonTooOld] != 2 {
		t.Fatalf("claude = %+v kept = %+v", src, r.Kept)
	}
	// Once a file has a position the window no longer applies to it: what
	// is appended is read whatever its dates. The stale file has none.
	appendLog(t, filepath.Join(f.claudeDir, "p", "mixed.jsonl"), claudeLines(t, claudeOpts{id: "late", cwd: repo, users: 4, at: testNow.AddDate(0, 0, -20)})...)
	r, err = Scan(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	src = sourceOf(t, r, ToolClaudeCode)
	if src.Sessions != 1 || r.Kept[0].Session.ID != "late" || src.Skipped[ReasonTooOld] != 1 {
		t.Fatalf("second scan = %+v kept = %+v", src, r.Kept)
	}
}

func TestScanDisabledSourceAndCancel(t *testing.T) {
	f := newFixture(t)
	repo := f.dir(t, "repos", "app")
	writeLog(t, filepath.Join(f.claudeDir, "p", "s.jsonl"), claudeLines(t, claudeOpts{id: "s", cwd: repo, users: 4})...)
	opts := f.options(repo)
	opts.ClaudeCode = false
	opts.DryRun = true
	r, err := Scan(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if src := sourceOf(t, r, ToolClaudeCode); src.Enabled || src.Files != 0 {
		t.Fatalf("disabled source read: %+v", src)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	opts.ClaudeCode = true
	if _, err := Scan(ctx, opts); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestScanBadCursorFile(t *testing.T) {
	f := newFixture(t)
	writeLog(t, CursorsPath(f.workspace), "{not json")
	if _, err := Scan(context.Background(), f.options()); err == nil {
		t.Fatal("a broken cursors file scanned without error")
	}
}

func TestExcluder(t *testing.T) {
	f := newFixture(t)
	link := filepath.Join(f.root, "link")
	if err := os.Symlink(f.tmp, link); err != nil {
		t.Skip("no symlinks:", err)
	}
	e := NewExcluder(f.workspace, []string{f.tmp, ""})
	for _, tc := range []struct {
		cwd  string
		want bool
	}{
		{f.tmp, true},
		{filepath.Join(f.tmp, "a", "b"), true},
		{filepath.Join(link, "a"), true},
		{filepath.Join(f.workspace, "_shared", "session-worktrees", "r", "s"), true},
		{filepath.Join(f.workspace, "_shared"), false},
		{f.tmp + "-other", false},
		{"", false},
	} {
		if got := e.Excluded(tc.cwd); got != tc.want {
			t.Errorf("Excluded(%q) = %v, want %v", tc.cwd, got, tc.want)
		}
	}
	if len(DefaultTempDirs()) != 3 {
		t.Fatal("default temp dirs changed")
	}
}

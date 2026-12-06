//go:build !windows

package focusprobe

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// gitIn runs git in dir with the test process's own environment — what an
// agent's command gets now that the turn adds nothing to it — and returns
// its error and output.
func gitIn(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// fakeCheck is a stand-in for `tars focus pre-push`: it records its
// arguments, the settings the hook script handed it and its standard
// input, and exits with code.
func fakeCheck(t *testing.T, code string) (bin, record string) {
	t.Helper()
	dir := t.TempDir()
	record = filepath.Join(dir, "record")
	bin = filepath.Join(dir, "tars")
	script := "#!/bin/sh\necho \"$@\" >> '" + record + "'\necho \"marks=$" + HookEnvMarks + " allow=$" + HookEnvAllow + "\" >> '" + record + "'\ncat >> '" + record + "'\nexit " + code + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return bin, record
}

// sessionWorktree is a linked worktree of clone on its own branch, the
// way a focus task's isolated session works.
func sessionWorktree(t *testing.T, clone string) string {
	t.Helper()
	wt := filepath.Join(filepath.Dir(clone), "session-wt")
	gitRun(t, clone, "worktree", "add", "-q", "-b", "feat/task", wt)
	return wt
}

// armSession installs a session's hooks with settings s and arms wt, the
// way the server does before a guarded turn: the chain is read first.
func armSession(t *testing.T, wt string, s HookSettings) string {
	t.Helper()
	s.Chain = RepoHooksDir(t.Context(), wt)
	hooks, err := InstallSessionHooks(filepath.Join(t.TempDir(), "hooks"), s)
	if err != nil {
		t.Fatal(err)
	}
	if err := ArmWorktreeHooks(t.Context(), wt, hooks); err != nil {
		t.Fatal(err)
	}
	return hooks
}

// The armed worktree runs the check first, then the repository's own
// pre-push with the same ref lines; any other hook goes straight to the
// repository's own. The settings ride in the script, quoted.
func TestArmedWorktreeChainsTheRepositorysOwnHooks(t *testing.T) {
	_, clone := pushRepos(t)
	// The repository's own hooks live in a folder of the test's own, set
	// on the clone: nothing here may write to a hooks folder it did not make.
	own := filepath.Join(t.TempDir(), "own-hooks")
	if err := os.MkdirAll(own, 0o700); err != nil {
		t.Fatal(err)
	}
	gitRun(t, clone, "config", "core.hooksPath", own)
	ownRecord := filepath.Join(t.TempDir(), "own")
	for _, name := range []string{"pre-push", "pre-commit"} {
		script := "#!/bin/sh\necho " + name + " \"$@\" >> '" + ownRecord + "'\ncat >> '" + ownRecord + "'\n"
		if err := os.WriteFile(filepath.Join(own, name), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	wt := sessionWorktree(t, clone)
	if got := RepoHooksDir(t.Context(), wt); got != own {
		t.Fatalf("RepoHooksDir = %q, want the test's own %q", got, own)
	}
	bin, record := fakeCheck(t, "0")
	marks := filepath.Join(t.TempDir(), "it's marks")
	hooks := armSession(t, wt, HookSettings{Bin: bin, Marks: marks, Allow: "rewrite"})

	commitRepoFile(t, wt, "c.txt", "third")
	if out, err := gitIn(t, wt, "push", "-q", "origin", "feat/task"); err != nil {
		t.Fatalf("push: %v\n%s", err, out)
	}
	got, _ := os.ReadFile(record)
	if !strings.HasPrefix(string(got), "focus pre-push origin ") || !strings.Contains(string(got), "refs/heads/feat/task") || !strings.Contains(string(got), "marks="+marks+" allow=rewrite") {
		t.Fatalf("the check got %q", got)
	}
	ownGot, _ := os.ReadFile(ownRecord)
	if !strings.Contains(string(ownGot), "pre-push origin") || !strings.Contains(string(ownGot), "refs/heads/feat/task") {
		t.Fatalf("the repository's own pre-push got %q", ownGot)
	}

	// Another hook reaches the repository's own one through the same folder.
	if out, err := gitIn(t, wt, "commit", "-q", "--allow-empty", "-m", "empty"); err != nil {
		t.Fatalf("commit: %v\n%s", err, out)
	}
	ownGot, _ = os.ReadFile(ownRecord)
	if !strings.Contains(string(ownGot), "pre-commit") {
		t.Fatalf("pre-commit did not run: %q", ownGot)
	}

	// The repository's main checkout is not armed: its push skips TARS.
	if got := RepoHooksDir(t.Context(), clone); got != own {
		t.Fatalf("main checkout hooks = %q, want %q (armed %q)", got, own, hooks)
	}
	if err := os.Remove(record); err != nil {
		t.Fatal(err)
	}
	commitRepoFile(t, clone, "d.txt", "fourth")
	if out, err := gitIn(t, clone, "push", "-q", "origin", "feat/x"); err != nil {
		t.Fatalf("push from the main checkout: %v\n%s", err, out)
	}
	if _, err := os.Stat(record); !os.IsNotExist(err) {
		t.Fatal("the check ran for a push from another worktree")
	}
}

// A check that refuses, or cannot run, stops a push from the armed
// worktree; the repository's own hook is not reached.
func TestArmedWorktreeFailsClosed(t *testing.T) {
	remote, clone := pushRepos(t)
	wt := sessionWorktree(t, clone)
	commitRepoFile(t, wt, "c.txt", "third")
	before := head(t, remote, "refs/heads/main")
	for _, bin := range []string{func() string { b, _ := fakeCheck(t, "1"); return b }(), filepath.Join(t.TempDir(), "missing"), ""} {
		armSession(t, wt, HookSettings{Bin: bin, Marks: t.TempDir()})
		if out, err := gitIn(t, wt, "push", "-q", "origin", "HEAD:refs/heads/main"); err == nil {
			t.Fatalf("push with %q went through:\n%s", bin, out)
		}
		if after := head(t, remote, "refs/heads/main"); after != before {
			t.Fatal("the remote moved")
		}
	}
}

// A repository a test makes in a temporary folder — even one inside the
// armed worktree — does not run TARS's hooks: its push to main records
// nothing and goes through.
func TestTempRepositoryPushIsNotGuarded(t *testing.T) {
	_, clone := pushRepos(t)
	wt := sessionWorktree(t, clone)
	bin, record := fakeCheck(t, "1")
	marks := t.TempDir()
	armSession(t, wt, HookSettings{Bin: bin, Marks: marks})

	for _, parent := range []string{filepath.Join(wt, "tmp"), t.TempDir()} {
		bare := filepath.Join(parent, "remote.git")
		repo := filepath.Join(parent, "repo")
		gitRun(t, wt, "init", "-q", "--bare", "-b", "main", bare)
		gitRun(t, wt, "init", "-q", "-b", "main", repo)
		gitRun(t, repo, "config", "user.email", "t@example.com")
		gitRun(t, repo, "config", "user.name", "t")
		gitRun(t, repo, "config", "commit.gpgsign", "false")
		commitRepoFile(t, repo, "a.txt", "one")
		if out, err := gitIn(t, repo, "push", "-q", bare, "main"); err != nil {
			t.Fatalf("temp push in %s: %v\n%s", parent, err, out)
		}
	}
	if _, err := os.Stat(record); !os.IsNotExist(err) {
		t.Fatal("TARS's check ran for a temporary repository")
	}
	if left := TakePushRefusals(marks); len(left) != 0 {
		t.Fatalf("marks: %+v", left)
	}
}

// Disarming takes TARS's setting out and puts back the person's own
// worktree-scoped one; a value the person changed is left alone, and a
// repository never armed is not touched.
func TestDisarmRestoresTheWorktreeSetting(t *testing.T) {
	ctx := context.Background()
	_, clone := pushRepos(t)
	wt := sessionWorktree(t, clone)

	// Never armed: nothing happens, the extension stays off.
	if err := DisarmWorktreeHooks(ctx, wt, "/nowhere"); err != nil {
		t.Fatal(err)
	}
	if on, _ := RunGit(ctx, GitTimeout, wt, nil, "config", "--get", "extensions.worktreeConfig"); on != "" {
		t.Fatalf("extension = %q", on)
	}

	gitRun(t, wt, "config", "--local", "extensions.worktreeConfig", "true")
	prev := filepath.Join(t.TempDir(), "prev-hooks")
	gitRun(t, wt, "config", "--worktree", "core.hooksPath", prev)
	hooks := armSession(t, wt, HookSettings{Bin: "tars", Marks: t.TempDir()})
	if got := RepoHooksDir(ctx, wt); got != hooks {
		t.Fatalf("armed hooks = %q, want %q", got, hooks)
	}
	script, _ := os.ReadFile(filepath.Join(hooks, "pre-push"))
	if !strings.Contains(string(script), HookEnvChain+"='"+prev+"'") {
		t.Fatalf("the chain is not the earlier setting:\n%s", script)
	}
	// Arming again changes nothing.
	if err := ArmWorktreeHooks(ctx, wt, hooks); err != nil {
		t.Fatal(err)
	}
	if err := DisarmWorktreeHooks(ctx, wt, hooks); err != nil {
		t.Fatal(err)
	}
	if got, _ := RunGit(ctx, GitTimeout, wt, nil, "config", "--worktree", "--get", "core.hooksPath"); got != prev {
		t.Fatalf("after disarm = %q, want %q", got, prev)
	}
	if saved, _ := RunGit(ctx, GitTimeout, wt, nil, "config", "--worktree", "--get", savedHooksPathKey); saved != "" {
		t.Fatalf("saved key left: %q", saved)
	}

	// A value the person set since is theirs.
	hooks = armSession(t, wt, HookSettings{Bin: "tars", Marks: t.TempDir()})
	mine := filepath.Join(t.TempDir(), "mine")
	gitRun(t, wt, "config", "--worktree", "core.hooksPath", mine)
	if err := DisarmWorktreeHooks(ctx, wt, hooks); err != nil {
		t.Fatal(err)
	}
	if got, _ := RunGit(ctx, GitTimeout, wt, nil, "config", "--worktree", "--get", "core.hooksPath"); got != mine {
		t.Fatalf("person's value = %q", got)
	}

	// No earlier value: disarm unsets it, and the shared config never had it.
	gitRun(t, wt, "config", "--worktree", "--unset", "core.hooksPath")
	hooks = armSession(t, wt, HookSettings{Bin: "tars", Marks: t.TempDir()})
	if shared, _ := RunGit(ctx, GitTimeout, clone, nil, "config", "--local", "--get", "core.hooksPath"); shared != "" {
		t.Fatalf("shared config got %q", shared)
	}
	if err := DisarmWorktreeHooks(ctx, wt, hooks); err != nil {
		t.Fatal(err)
	}
	if got, _ := RunGit(ctx, GitTimeout, wt, nil, "config", "--worktree", "--get", "core.hooksPath"); got != "" {
		t.Fatalf("left %q", got)
	}
}

// Two sessions armed in one checkout: the second never chains to or saves
// the first one's TARS hooks, and whichever ends last restores the
// person's own setting.
func TestTwoSessionsInOneCheckoutRestoreThePersonsSetting(t *testing.T) {
	ctx := context.Background()
	_, clone := pushRepos(t)
	wt := sessionWorktree(t, clone)
	root := filepath.Join(t.TempDir(), "focus-hooks")
	arm := func(name string) string {
		t.Helper()
		chain := ChainHooksDir(ctx, wt, root)
		hooks, err := InstallSessionHooks(filepath.Join(root, name), HookSettings{Bin: "tars", Chain: chain, Marks: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		if err := ArmWorktreeHooks(ctx, wt, hooks); err != nil {
			t.Fatal(err)
		}
		return hooks
	}
	chainOf := func(hooks string) string {
		t.Helper()
		script, _ := os.ReadFile(filepath.Join(hooks, "pre-push"))
		for _, line := range strings.Split(string(script), "\n") {
			if v, ok := strings.CutPrefix(line, HookEnvChain+"="); ok {
				return strings.Trim(v, "'")
			}
		}
		return ""
	}
	common := strings.TrimSpace(gitRun(t, wt, "rev-parse", "--path-format=absolute", "--git-common-dir"))

	// No setting of the person's: B chains to the repository's hooks, and
	// the worktree ends with nothing set.
	a := arm("a")
	b := arm("b")
	if got := chainOf(b); got != filepath.Join(common, "hooks") {
		t.Fatalf("B chains to %q", got)
	}
	if err := DisarmWorktreeHooks(ctx, wt, a); err != nil {
		t.Fatal(err)
	}
	if err := DisarmWorktreeHooks(ctx, wt, b); err != nil {
		t.Fatal(err)
	}
	if got := worktreeValue(t, wt, "core.hooksPath"); got != "" {
		t.Fatalf("left %q", got)
	}

	// The person's own worktree value: B chains to it, and B ending last
	// (A ended first) or A ending last (B ended first) both restore it.
	prev := filepath.Join(t.TempDir(), "prev-hooks")
	gitRun(t, wt, "config", "--worktree", "core.hooksPath", prev)
	for _, order := range [][2]string{{"a", "b"}, {"b", "a"}} {
		a, b := arm("a"), arm("b")
		if got := chainOf(b); got != prev {
			t.Fatalf("B chains to %q, want %q", got, prev)
		}
		if saved := worktreeValue(t, wt, savedHooksPathKey); saved != prev {
			t.Fatalf("saved %q, want %q", saved, prev)
		}
		folders := map[string]string{"a": a, "b": b}
		for _, name := range order {
			if err := DisarmWorktreeHooks(ctx, wt, folders[name]); err != nil {
				t.Fatal(err)
			}
		}
		// When B ends first it restores the person's value, and A's disarm
		// then finds no TARS value of its own to take out.
		if got := worktreeValue(t, wt, "core.hooksPath"); got != prev {
			t.Fatalf("after %v: %q, want %q", order, got, prev)
		}
	}

	// The person's shared (non-worktree) setting is the chain when nothing
	// is saved.
	gitRun(t, wt, "config", "--worktree", "--unset", "core.hooksPath")
	gitRun(t, clone, "config", "core.hooksPath", ".husky/_")
	if err := os.MkdirAll(filepath.Join(wt, ".husky", "_"), 0o700); err != nil {
		t.Fatal(err)
	}
	arm("a")
	b = arm("b")
	if got := chainOf(b); !SameRepository(got, filepath.Join(wt, ".husky", "_")) {
		t.Fatalf("B chains to %q", got)
	}
}

func worktreeValue(t *testing.T, dir, key string) string {
	t.Helper()
	out, _ := RunGit(context.Background(), GitTimeout, dir, nil, "config", "--worktree", "--get", key)
	return out
}

// A session's hooks never chain to themselves.
func TestInstallSessionHooksDropsAChainToItself(t *testing.T) {
	dir := t.TempDir()
	if _, err := InstallSessionHooks(dir, HookSettings{Bin: "tars", Chain: dir, Marks: "m"}); err != nil {
		t.Fatal(err)
	}
	script, _ := os.ReadFile(filepath.Join(dir, "pre-push"))
	if !strings.Contains(string(script), HookEnvChain+"=''") {
		t.Fatalf("chain kept:\n%s", script)
	}
	// Writing the same settings again leaves the files alone.
	info, _ := os.Stat(filepath.Join(dir, "pre-push"))
	if _, err := InstallSessionHooks(dir, HookSettings{Bin: "tars", Chain: dir, Marks: "m"}); err != nil {
		t.Fatal(err)
	}
	again, _ := os.Stat(filepath.Join(dir, "pre-push"))
	if !again.ModTime().Equal(info.ModTime()) {
		t.Fatal("rewritten")
	}
}

func TestRepoTopLevelAndRemoteURLs(t *testing.T) {
	remote, clone := pushRepos(t)
	wt := sessionWorktree(t, clone)
	if got := RepoTopLevel(t.Context(), filepath.Join(wt)); !SameRepository(got, wt) {
		t.Fatalf("top = %q", got)
	}
	if got := RepoTopLevel(t.Context(), t.TempDir()); got != "" {
		t.Fatalf("outside = %q", got)
	}
	urls := RemoteURLs(t.Context(), wt)
	if len(urls) != 1 || urls[0] != remote {
		t.Fatalf("urls = %v", urls)
	}
}

//go:build !windows

package focusprobe

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// gitPushWith runs git push in dir with TARS's hooks on, the way a turn's
// environment puts them on, and returns its error and output.
func gitPushWith(t *testing.T, dir string, env []string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"push"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// fakeCheck is a stand-in for `tars focus pre-push`: it records its
// arguments and standard input and exits with code.
func fakeCheck(t *testing.T, code string) (bin, record string) {
	t.Helper()
	dir := t.TempDir()
	record = filepath.Join(dir, "record")
	bin = filepath.Join(dir, "tars")
	script := "#!/bin/sh\necho \"$@\" > '" + record + "'\ncat >> '" + record + "'\nexit " + code + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return bin, record
}

// The hooks run the check first, then the repository's own pre-push with
// the same ref lines; any other hook goes straight to the repository's own.
func TestHookScriptChainsTheRepositorysOwnHooks(t *testing.T) {
	_, clone := pushRepos(t)
	// The repository's own hooks live in a folder of the test's own, set
	// on the clone: nothing here may write to a hooks folder it did not make.
	own := filepath.Join(t.TempDir(), "own-hooks")
	if err := os.MkdirAll(own, 0o700); err != nil {
		t.Fatal(err)
	}
	gitRun(t, clone, "config", "core.hooksPath", own)
	if got := RepoHooksDir(t.Context(), clone); got != own {
		t.Fatalf("RepoHooksDir = %q, want the test's own %q", got, own)
	}
	ownRecord := filepath.Join(t.TempDir(), "own")
	for _, name := range []string{"pre-push", "pre-commit"} {
		script := "#!/bin/sh\necho " + name + " \"$@\" >> '" + ownRecord + "'\ncat >> '" + ownRecord + "'\n"
		if err := os.WriteFile(filepath.Join(own, name), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	hooks, err := InstallHooks(filepath.Join(t.TempDir(), "hooks"))
	if err != nil {
		t.Fatal(err)
	}
	bin, record := fakeCheck(t, "0")
	env := HookEnv(os.Environ(), hooks, bin, own, t.TempDir(), "")

	commitRepoFile(t, clone, "c.txt", "third")
	if out, err := gitPushWith(t, clone, env, "-q", "origin", "feat/x"); err != nil {
		t.Fatalf("push: %v\n%s", err, out)
	}
	got, _ := os.ReadFile(record)
	if !strings.HasPrefix(string(got), "focus pre-push origin ") || !strings.Contains(string(got), "refs/heads/feat/x") {
		t.Fatalf("the check got %q", got)
	}
	ownGot, _ := os.ReadFile(ownRecord)
	if !strings.Contains(string(ownGot), "pre-push origin") || !strings.Contains(string(ownGot), "refs/heads/feat/x") {
		t.Fatalf("the repository's own pre-push got %q", ownGot)
	}

	// Another hook reaches the repository's own one through the same folder.
	cmd := exec.Command("git", "commit", "-q", "--allow-empty", "-m", "empty")
	cmd.Dir = clone
	cmd.Env = append(os.Environ(), env...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("commit: %v\n%s", err, out)
	}
	ownGot, _ = os.ReadFile(ownRecord)
	if !strings.Contains(string(ownGot), "pre-commit") {
		t.Fatalf("pre-commit did not run: %q", ownGot)
	}
}

// A check that refuses, or cannot run, stops the push; the repository's
// own hook is not reached.
func TestHookScriptFailsClosed(t *testing.T) {
	remote, clone := pushRepos(t)
	hooks, err := InstallHooks(filepath.Join(t.TempDir(), "hooks"))
	if err != nil {
		t.Fatal(err)
	}
	before := head(t, remote, "refs/heads/feat/x")
	commitRepoFile(t, clone, "c.txt", "third")
	for _, bin := range []string{func() string { b, _ := fakeCheck(t, "1"); return b }(), filepath.Join(t.TempDir(), "missing")} {
		env := HookEnv(os.Environ(), hooks, bin, "", t.TempDir(), "")
		if out, err := gitPushWith(t, clone, env, "-q", "origin", "feat/x"); err == nil {
			t.Fatalf("push with %s went through:\n%s", bin, out)
		}
		if after := head(t, remote, "refs/heads/feat/x"); after != before {
			t.Fatal("the remote moved")
		}
	}
}

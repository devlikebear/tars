package easyproject

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func posixOnly(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the sign-in script is a POSIX shell script")
	}
}

func writeExecutable(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
}

// openerFunc stands in for the window; it gets the script's path.
type openerFunc func(ctx context.Context, script string) error

func (f openerFunc) Ready() error                                  { return nil }
func (f openerFunc) Open(ctx context.Context, script string) error { return f(ctx, script) }

const awkward = `a b'c"d$(touch pwned)` + "`touch pwned`" + `;&|\x *~!#` + "\nend"

// The script runs exactly `<claude> auth login`, in the server's folder,
// with the server's Claude setup in place of the Terminal's, whatever
// characters the paths hold.
func TestSignInScriptRunsOnlyTheSignInWithTheServersSetup(t *testing.T) {
	posixOnly(t)
	base := t.TempDir()
	claude := filepath.Join(base, awkward, "claude")
	out := filepath.Join(base, "out")
	writeExecutable(t, claude, "#!/bin/sh\n{ printf 'args=%s|%s|%s\\n' \"$#\" \"$1\" \"$2\"; pwd -P; env; } > '"+out+"'\n")
	workDir := filepath.Join(base, "work "+awkward)
	if err := os.Mkdir(workDir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(workDir)
	server := map[string]string{
		"HOME":                            filepath.Join(base, "home "+awkward),
		"CLAUDE_CONFIG_DIR":               "relative/" + awkward,
		"CLAUDE_SECURESTORAGE_CONFIG_DIR": "/store",
		"PATH":                            "/server/bin:/usr/bin:/bin",
		"TARS_API_TOKEN":                  "server-token-value",
		"ANTHROPIC_API_KEY":               "server-key-value",
		"CLAUDE_CODE_OAUTH_TOKEN":         "server-oauth-value",
		"HTTPS_PROXY":                     "http://user:server-proxy-value@proxy",
	}
	script, err := signInScript("/unused/script", claude, func(name string) (string, bool) {
		v, ok := server[name]
		return v, ok
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"server-token-value", "server-key-value", "server-oauth-value", "server-proxy-value"} {
		if strings.Contains(script, secret) {
			t.Fatalf("the script holds %q", secret)
		}
	}
	cmd := exec.Command("/bin/sh", "-c", script)
	cmd.Dir = base
	// The Terminal's own environment, as the person's shell set it up.
	cmd.Env = []string{
		"PATH=/terminal/bin", "HOME=/terminal/home", "USER=terminal-user", "TERM=xterm", "HTTPS_PROXY=http://terminal-proxy",
		"CLAUDE_CONFIG_DIR=/terminal/claude", "ANTHROPIC_API_KEY=terminal-key", "ANTHROPIC_BASE_URL=http://terminal",
		"CLAUDE_CODE_USE_BEDROCK=1", "ANTHROPIC_PROFILE=terminal", "ANTHROPIC_X=a\nCLAUDE_Y=b",
	}
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s\n%s", err, output, script)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	got := string(raw)
	realWork, err := filepath.EvalSymlinks(workDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"args=2|auth|login\n",
		realWork + "\n",
		"HOME=" + server["HOME"] + "\n",
		"CLAUDE_CONFIG_DIR=" + server["CLAUDE_CONFIG_DIR"] + "\n",
		"CLAUDE_SECURESTORAGE_CONFIG_DIR=/store\n",
		"PATH=/server/bin:/usr/bin:/bin\n",
		// What the person's own shell says about the network stays.
		"HTTPS_PROXY=http://terminal-proxy\n",
		"TERM=xterm\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	// Set in the Terminal but not for the server: the readiness check would
	// look somewhere else.
	for _, not := range []string{"terminal/claude", "terminal-key", "ANTHROPIC_", "CLAUDE_CODE_", "terminal-user", "CLAUDE_Y"} {
		if strings.Contains(got, not) {
			t.Errorf("%q reached the sign-in:\n%s", not, got)
		}
	}
	for _, dir := range []string{base, workDir} {
		if _, err := os.Stat(filepath.Join(dir, "pwned")); err == nil {
			t.Errorf("a path was run as a command in %s", dir)
		}
	}
}

func TestSignInScriptRefusesWhatItCannotQuote(t *testing.T) {
	none := func(string) (string, bool) { return "", false }
	if _, err := signInScript("/s", "/bin/cla\x00ude", none); err == nil {
		t.Error("a NUL in the program's path")
	}
	if _, err := signInScript("/s", "/bin/claude", func(string) (string, bool) { return "a\x00b", true }); err == nil {
		t.Error("a NUL in the environment")
	}
}

// The script is private, removes itself when it runs, and is removed when it
// could not be opened or nobody ran it.
func TestOpenSignInWindowKeepsTheScriptPrivateAndCleansUp(t *testing.T) {
	posixOnly(t)
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "t m'p"))
	if err := os.Mkdir(os.Getenv("TMPDIR"), 0o700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "ran")
	claude := filepath.Join(t.TempDir(), "claude")
	writeExecutable(t, claude, "#!/bin/sh\necho \"$*\" > '"+marker+"'\n")

	var opened string
	run := openerFunc(func(ctx context.Context, script string) error {
		opened = script
		for path, want := range map[string]os.FileMode{script: 0o700, filepath.Dir(script): 0o700} {
			info, err := os.Stat(path)
			if err != nil {
				return err
			}
			if info.Mode().Perm() != want {
				t.Errorf("%s is %v", path, info.Mode())
			}
		}
		if filepath.Ext(script) != ".command" || !filepath.IsAbs(script) {
			t.Errorf("script = %s", script)
		}
		return exec.CommandContext(ctx, script).Run()
	})
	if err := OpenSignInWindow(context.Background(), run, claude); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(marker); string(raw) != "auth login\n" {
		t.Fatalf("ran %q", raw)
	}
	if _, err := os.Stat(filepath.Dir(opened)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the script did not remove itself: %v", err)
	}

	fail := openerFunc(func(_ context.Context, script string) error {
		opened = script
		return errors.New("no window")
	})
	if err := OpenSignInWindow(context.Background(), fail, claude); err == nil {
		t.Fatal("want the failure")
	}
	if _, err := os.Stat(filepath.Dir(opened)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("left behind after a failure: %v", err)
	}

	life := signInScriptLife
	signInScriptLife = 10 * time.Millisecond
	defer func() { signInScriptLife = life }()
	ignored := openerFunc(func(_ context.Context, script string) error { opened = script; return nil })
	if err := OpenSignInWindow(context.Background(), ignored, claude); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(filepath.Dir(opened)); errors.Is(err, os.ErrNotExist) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("a script nobody ran was kept")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if left, _ := os.ReadDir(os.Getenv("TMPDIR")); len(left) != 0 {
		t.Fatalf("left %v", left)
	}
}

// A server that stopped before its timer ran left a script behind; the next
// window clears it, and nothing else.
func TestOpenSignInWindowClearsOldScripts(t *testing.T) {
	temp := filepath.Join(t.TempDir(), "t[m]p")
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, temp)
	}
	long := time.Now().Add(-time.Hour)
	for name, at := range map[string]time.Time{"tars-sign-in-old": long, "tars-sign-in-new": time.Now(), "someone-elses": long} {
		writeExecutable(t, filepath.Join(temp, name, "sign-in.command"), "")
		if err := os.Chtimes(filepath.Join(temp, name), at, at); err != nil {
			t.Fatal(err)
		}
	}
	fail := openerFunc(func(context.Context, string) error { return errors.New("no window") })
	if err := OpenSignInWindow(context.Background(), fail, "/bin/claude"); err == nil {
		t.Fatal("want the failure")
	}
	for name, kept := range map[string]bool{"tars-sign-in-old": false, "tars-sign-in-new": true, "someone-elses": true} {
		if _, err := os.Stat(filepath.Join(temp, name)); (err == nil) != kept {
			t.Errorf("%s: %v, want kept = %v", name, err, kept)
		}
	}
}

func TestOpenSignInWindowWithNowhereToWrite(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, missing)
	}
	never := openerFunc(func(context.Context, string) error { t.Error("opened"); return nil })
	if err := OpenSignInWindow(context.Background(), never, "/bin/claude"); err == nil {
		t.Fatal("want an error")
	}
}

// `open` hands its environment to the app it starts, so the server's must
// not reach it.
func TestTerminalIsOpenedByBundleIDWithNoneOfTheServersEnvironment(t *testing.T) {
	posixOnly(t)
	out := filepath.Join(t.TempDir(), "out")
	open := filepath.Join(t.TempDir(), "open")
	writeExecutable(t, open, "#!/bin/sh\n{ printf '%s\\n' \"$@\"; env; } > '"+out+"'\necho noise; echo noise >&2\n")
	t.Setenv("TARS_API_TOKEN", "server-token-value")
	t.Setenv("CLAUDE_CONFIG_DIR", "/server/claude")
	if err := (TerminalWindow{GOOS: "darwin", openPath: open}).Open(context.Background(), "/tmp/x y/s.command"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(out)
	got := string(raw)
	if !strings.HasPrefix(got, "-b\ncom.apple.Terminal\n/tmp/x y/s.command\n") {
		t.Fatalf("ran with %q", got)
	}
	for _, not := range []string{"server-token-value", "CLAUDE_CONFIG_DIR", "TARS_", "HOME="} {
		if strings.Contains(got, not) {
			t.Errorf("%q reached open:\n%s", not, got)
		}
	}
}

func TestSignInOpenerFromEnv(t *testing.T) {
	t.Setenv(SignInPathEnv, "")
	if got, ok := SignInOpenerFromEnv().(TerminalWindow); !ok || got.GOOS != runtime.GOOS {
		t.Fatalf("default = %#v", SignInOpenerFromEnv())
	}
	for goos, ready := range map[string]bool{"darwin": true, "linux": false, "windows": false} {
		w := TerminalWindow{GOOS: goos}
		if err := w.Ready(); (err == nil) != ready || (err != nil && !errors.Is(err, ErrSignInUnsupported)) {
			t.Errorf("%s: %v", goos, err)
		}
	}
	if err := (TerminalWindow{GOOS: "linux", openPath: "/no/such/open"}).Open(context.Background(), "/s"); !errors.Is(err, ErrSignInUnsupported) {
		t.Errorf("opening on linux: %v", err)
	}

	posixOnly(t)
	out := filepath.Join(t.TempDir(), "out")
	standIn := filepath.Join(t.TempDir(), "stand-in")
	writeExecutable(t, standIn, "#!/bin/sh\necho \"$#:$1\" > '"+out+"'\n")
	t.Setenv(SignInPathEnv, " "+standIn+" ")
	opener := SignInOpenerFromEnv()
	if err := opener.Ready(); err != nil {
		t.Fatal(err)
	}
	if err := opener.Open(context.Background(), "/a b"); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(out); string(raw) != "1:/a b\n" {
		t.Fatalf("stand-in got %q", raw)
	}
}

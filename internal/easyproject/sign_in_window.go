package easyproject

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// The sign-in window (vibe-coder-identity.md phase 4): the Start screen's
// button opens a Terminal window that runs Claude Code's own
// `claude auth login`, so the person does not have to type it. That is all
// TARS does. The person signs in to the unmodified program themselves; TARS
// is not connected to the window, so it never sees what is shown or typed
// there, and it learns that it worked only from the readiness check.

// SignInPathEnv names a stand-in that gets the script's path in place of
// Terminal, for tests.
const SignInPathEnv = "TARS_EASY_SIGN_IN_PATH"

// ErrSignInUnsupported: no window can be opened on this system.
var ErrSignInUnsupported = errors.New("opening the sign-in window is not supported on this system")

const (
	// signInOpenTimeout bounds asking the system to open the window, not
	// the sign-in itself.
	signInOpenTimeout = 10 * time.Second
	terminalBundleID  = "com.apple.Terminal"
	signInDirPrefix   = "tars-sign-in-"
)

// signInScriptLife is how long a script nobody ran is kept. One that runs
// removes itself first.
var signInScriptLife = 2 * time.Minute

// SignInOpener opens a window that runs a script.
type SignInOpener interface {
	// Ready answers ErrSignInUnsupported when no window can open here.
	Ready() error
	Open(ctx context.Context, script string) error
}

// SignInOpenerFromEnv is the stand-in when SignInPathEnv is set, else
// Terminal.
func SignInOpenerFromEnv() SignInOpener {
	if path := strings.TrimSpace(os.Getenv(SignInPathEnv)); path != "" {
		return scriptWindow{path: path}
	}
	return TerminalWindow{GOOS: runtime.GOOS}
}

// TerminalWindow opens macOS's Terminal. It hands it a .command file through
// `open`, which needs no Automation permission; scripting Terminal with
// AppleScript would ask for one.
type TerminalWindow struct {
	GOOS     string
	openPath string
}

// Ready is ErrSignInUnsupported everywhere but macOS, so readiness never
// offers the button there and the screen shows the command to run by hand.
// On Windows a window could be a new console (CREATE_NEW_CONSOLE) running
// claude.exe with a rebuilt environment, but which variables Claude Code
// needs there to find its sign-in, and what the window shows when it ends,
// cannot be checked without a Windows computer, and a window that opens
// and closes at once is worse than a line to paste into PowerShell.
func (w TerminalWindow) Ready() error {
	if w.GOOS != "darwin" {
		return ErrSignInUnsupported
	}
	return nil
}

func (w TerminalWindow) Open(ctx context.Context, script string) error {
	if err := w.Ready(); err != nil {
		return err
	}
	program := w.openPath
	if program == "" {
		program = "/usr/bin/open"
	}
	return runSignInOpener(ctx, program, "-b", terminalBundleID, script)
}

type scriptWindow struct{ path string }

func (scriptWindow) Ready() error { return nil }

func (w scriptWindow) Open(ctx context.Context, script string) error {
	return runSignInOpener(ctx, w.path, script)
}

// runSignInOpener runs the opener with an empty environment: `open` passes
// its own on to the app it starts, and the server's holds tokens and keys.
// Its output goes nowhere.
func runSignInOpener(ctx context.Context, program string, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, signInOpenTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...) // #nosec G204 -- fixed program (or the operator's stand-in) and the server's own script path
	cmd.Env = []string{}
	return cmd.Run()
}

// OpenSignInWindow opens a window that runs `<claude> auth login` with this
// server's Claude setup. claude is the program the readiness check asked.
func OpenSignInWindow(ctx context.Context, opener SignInOpener, claude string) error {
	clearOldSignInScripts()
	dir, err := os.MkdirTemp("", signInDirPrefix) // created 0700
	if err != nil {
		return err
	}
	remove := func() { _ = os.RemoveAll(dir) }
	if err := openSignInScript(ctx, opener, dir, claude); err != nil {
		remove()
		return err
	}
	time.AfterFunc(signInScriptLife, remove)
	return nil
}

// clearOldSignInScripts removes scripts nobody ran that an earlier server
// left when it stopped before its timer did.
func clearOldSignInScripts() {
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		return
	}
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil || !info.IsDir() || !strings.HasPrefix(entry.Name(), signInDirPrefix) {
			continue
		}
		if time.Since(info.ModTime()) > signInScriptLife {
			_ = os.RemoveAll(filepath.Join(os.TempDir(), entry.Name()))
		}
	}
}

func openSignInScript(ctx context.Context, opener SignInOpener, dir, claude string) error {
	path, err := filepath.Abs(filepath.Join(dir, "sign-in.command"))
	if err != nil {
		return err
	}
	script, err := signInScript(path, claude, os.LookupEnv)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil { // #nosec G306 -- Terminal runs it, so it must be executable; only its owner can read it
		return err
	}
	return opener.Open(ctx, path)
}

// signInSetupEnv decides which Claude setup the program uses and how it
// finds what it needs to run. Each is a folder or a name, never a secret,
// and these are the only values taken from the server's environment.
var signInSetupEnv = []string{
	"HOME", "USER", "LOGNAME", "PATH", "XDG_CONFIG_HOME",
	"CLAUDE_CONFIG_DIR", "CLAUDE_SECURESTORAGE_CONFIG_DIR",
	"ANTHROPIC_CONFIG_DIR", "ANTHROPIC_PROFILE",
}

// signInScript is the script at path. A variable the server does not have
// is cleared as well, and so is every other Claude variable the person's
// shell sets, or the sign-in could go somewhere the readiness check never
// looks. Values are passed on exactly as they are, and the script starts in
// the server's folder: Claude Code names its stored sign-in after the
// CLAUDE_CONFIG_DIR text itself, so a relative one must stay relative.
func signInScript(path, claude string, lookup func(string) (string, bool)) (string, error) {
	program, err := filepath.Abs(claude)
	if err != nil {
		return "", err
	}
	workDir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("#!/bin/sh\n# Written by TARS: runs Claude Code's own sign-in, then nothing else.\n")
	fmt.Fprintf(&b, "/bin/rm -f -- %s\n/bin/rmdir -- %s 2>/dev/null\n", shellQuote(path), shellQuote(filepath.Dir(path)))
	fmt.Fprintf(&b, "cd -- %s || exit 1\n", shellQuote(workDir))
	b.WriteString("for name in $(/usr/bin/awk 'BEGIN { for (n in ENVIRON) if (n ~ /^(ANTHROPIC|CLAUDE)_[A-Za-z0-9_]+$/) print n }'); do\n  unset \"$name\"\ndone\n")
	for _, name := range signInSetupEnv {
		if value, ok := lookup(name); ok {
			fmt.Fprintf(&b, "export %s=%s\n", name, shellQuote(value))
		} else {
			fmt.Fprintf(&b, "unset %s\n", name)
		}
	}
	fmt.Fprintf(&b, "exec %s auth login\n", shellQuote(program))
	if strings.ContainsRune(b.String(), 0) {
		return "", errors.New("a path holds a NUL character")
	}
	return b.String(), nil
}

// shellQuote makes s one literal word for a POSIX shell.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

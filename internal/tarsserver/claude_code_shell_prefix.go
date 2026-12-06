package tarsserver

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/devlikebear/tars/internal/procscope"
)

// claudeCodeShellPrefixKey is Claude Code's own setting for a program its
// Bash tool (and its hooks) run every command through.
const claudeCodeShellPrefixKey = "CLAUDE_CODE_SHELL_PREFIX"

// claudeCodeShellPrefixEnv is what a claude-code-cli run adds so the turn's
// process scope learns each Bash command's shell before that shell can start
// anything: the scope's join socket and CLAUDE_CODE_SHELL_PREFIX set to a
// script in the scope's private folder that execs this binary's hidden
// `claude-hook shell` (procscope.RunShellPrefix). Claude Code starts every
// command's shell in a session of its own that often exits within
// milliseconds, so a `cmd &` it leaves behind is otherwise found by no look
// at the process tree. The prefix is a script because Claude Code takes the
// setting as one path, with no arguments.
//
// Nothing when there is no scope, when the server's own environment already
// sets a prefix (it is the user's, and Claude Code takes one), or when the
// binary or the scope's folder is not there.
func claudeCodeShellPrefixEnv(scope *procscope.Scope, getenv func(string) string, executable func() (string, error)) []string {
	if scope == nil || strings.TrimSpace(getenv(claudeCodeShellPrefixKey)) != "" {
		return nil
	}
	exe, err := executable()
	if err != nil || !filepath.IsAbs(exe) {
		return nil
	}
	script := scope.ShellPrefixScript([]string{exe, "claude-hook", "shell"})
	if script == "" {
		return nil
	}
	return append(scope.JoinEnv(), claudeCodeShellPrefixKey+"="+script)
}

// claudeCodeShellPrefixFor is claudeCodeShellPrefixEnv for this process.
func claudeCodeShellPrefixFor(scope *procscope.Scope) []string {
	return claudeCodeShellPrefixEnv(scope, os.Getenv, os.Executable)
}

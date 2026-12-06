package procscope

import (
	"os"
	"path"
)

// SockEnvKey is the environment variable that carries the path of a scope's
// join socket (Scope.JoinEnv). A process the run starts connects to it
// through RunShellPrefix before it runs anything, so the scope knows it even
// when it exits before the next look at the process tree.
const SockEnvKey = "TARS_PROC_SCOPE_SOCK"

// admitted reports whether pid, now running as table shows it, descends from
// a member that is still the same process: some ancestor (parent, its
// parent, …) is a member whose recorded start time is the one it runs with
// now. A member already gone, or recorded without a start time, vouches for
// nothing — its pid may belong to another process by now. protected pids
// never join.
func admitted(members map[int]string, table map[int]proc, protected map[int]bool, pid int) bool {
	p, ok := table[pid]
	if !ok || pid <= 1 || protected[pid] {
		return false
	}
	seen := map[int]bool{pid: true}
	for cur := p.ppid; cur > 1 && !seen[cur]; {
		seen[cur] = true
		q, running := table[cur]
		if !running {
			return false
		}
		if start, member := members[cur]; member && start != "" && start == q.start {
			return true
		}
		cur = q.ppid
	}
	return false
}

// prefixShell is the shell RunShellPrefix runs a one-string command with.
// Claude Code hands its prefix one argument, written to run under bash or
// zsh (measured on 2.1.331), so it is the shell Claude Code would have run:
// CLAUDE_CODE_SHELL or SHELL when it names bash or zsh, else the first of
// /bin/zsh, /bin/bash and /bin/sh that exists.
func prefixShell(getenv func(string) string, exists func(string) bool) string {
	for _, candidate := range []string{getenv("CLAUDE_CODE_SHELL"), getenv("SHELL")} {
		// POSIX paths on every system (path, not path/filepath): the prefix
		// only runs where Claude Code runs a POSIX shell, and on Windows
		// filepath would not call "/bin/zsh" absolute.
		if !path.IsAbs(candidate) {
			continue
		}
		switch path.Base(candidate) {
		case "zsh", "bash":
			if exists(candidate) {
				return candidate
			}
		}
	}
	for _, candidate := range []string{"/bin/zsh", "/bin/bash", "/bin/sh"} {
		if exists(candidate) {
			return candidate
		}
	}
	return "/bin/sh"
}

// prefixArgv is what RunShellPrefix execs for args: one argument is a
// command string for the shell, more are a program and its arguments.
func prefixArgv(args []string, getenv func(string) string, exists func(string) bool) []string {
	if len(args) == 1 {
		return []string{prefixShell(getenv, exists), "-c", args[0]}
	}
	return args
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

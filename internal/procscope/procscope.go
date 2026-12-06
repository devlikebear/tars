// Package procscope keeps what a chat turn or a verification run starts from
// outliving it.
//
// A Scope is given the processes the run starts (Add) and, while it is open,
// watches their process tree: every process whose parent or process group is
// already in the scope joins it. A descendant that later leaves the group
// (setsid, a double fork) and is reparented to launchd or init stays known by
// its pid and start time, which is exactly what killing the process group
// misses. Close stops them all: SIGTERM, then SIGKILL after a grace period,
// each pid checked again against the start time it was seen with, so a pid
// the system reused is never signalled.
//
// Looking every DefaultInterval misses a process that starts and exits
// between two looks. That is how Claude Code runs every Bash command: each in
// a shell that leads a session and process group of its own and often exits
// within milliseconds, so what `cmd &`, `nohup cmd &` or `(cmd &)` leaves
// behind is reparented to launchd, in the group of a shell the scope never
// saw. For claude-code-cli runs the scope therefore also takes joins (JoinEnv,
// SockEnvKey): CLAUDE_CODE_SHELL_PREFIX points at a script
// (ShellPrefixScript) that execs `tars claude-hook shell` (RunShellPrefix),
// which connects to the scope's private unix socket before the command runs.
// The kernel names the connecting pid (LOCAL_PEERPID on macOS, SO_PEERCRED on
// Linux); the scope admits it only when a fresh look shows it descends from a
// running member with the start time it was recorded with (admitted), and
// only then does the process become the command's shell (exec, same pid). So
// the shell's group is in the scope before it can start anything, and grow
// takes what it leaves. A process that is not the turn's — a user's own
// shell, even one that knows the socket — is refused and never signalled.
// Joining is best effort: no socket, no answer within two seconds or a
// refusal, and the command runs as before.
//
// Every process the run starts also carries TARS_PROC_SCOPE=<token> in its
// environment. Where another process's environment is readable (Linux
// /proc/<pid>/environ), Close also stops what carries the marker but was
// never seen in the tree. On macOS (measured on 27.2 with sysctl
// KERN_PROCARGS2 and ps -E) a process reads the environment of itself and of
// its ancestors only: the server, a parent of every process the run starts,
// gets their arguments and no environment, so there the marker finds
// nothing and the tree and the joins are the whole scope.
//
// Not covered: a process that leaves the group by itself (setsid, a double
// fork) between two looks, without a member being its parent when the scope
// looks; commands of CLIs other than claude-code-cli (codex-cli's shells
// join nothing) beyond what the tree shows; a server whose environment
// already sets CLAUDE_CODE_SHELL_PREFIX (it is left alone).
//
// No root, cgroups or launchd job of its own: it works for a server started
// by launchd. On Windows Close does nothing.
//
// A guardrail, not a security boundary: the run is the same user and can
// change the prefix script or clear its environment. It never signals the
// calling process, its ancestors or its own process group.
package procscope

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

// EnvKey is the environment variable that carries a scope's token.
const EnvKey = "TARS_PROC_SCOPE"

// DefaultGrace is how long Close waits between SIGTERM and SIGKILL.
const DefaultGrace = 2 * time.Second

// DefaultInterval is how often an open scope looks at the process tree.
const DefaultInterval = 500 * time.Millisecond

func newToken(prefix string) string {
	var raw [12]byte
	_, _ = rand.Read(raw[:])
	token := hex.EncodeToString(raw[:])
	if p := cleanPrefix(prefix); p != "" {
		token = p + "-" + token
	}
	return token
}

func cleanPrefix(prefix string) string {
	var b strings.Builder
	for _, r := range prefix {
		if b.Len() >= 24 {
			break
		}
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// EnvironHasToken reports whether a NUL-separated environment block (Linux
// /proc/<pid>/environ) holds exactly TARS_PROC_SCOPE=<token>.
func EnvironHasToken(environ []byte, token string) bool {
	if token == "" {
		return false
	}
	want := []byte(EnvKey + "=" + token)
	for _, entry := range bytes.Split(environ, []byte{0}) {
		if bytes.Equal(entry, want) {
			return true
		}
	}
	return false
}

// proc is one line of a process table snapshot.
type proc struct {
	pid, ppid, pgid int
	// start identifies this process among every process that ever had its
	// pid (ps lstart).
	start string
}

// parseTable reads `ps -ax -o pid=,ppid=,pgid=,lstart=` output.
func parseTable(out string) map[int]proc {
	table := map[int]proc{}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		pid, err1 := strconv.Atoi(fields[0])
		ppid, err2 := strconv.Atoi(fields[1])
		pgid, err3 := strconv.Atoi(fields[2])
		if err1 != nil || err2 != nil || err3 != nil || pid <= 0 {
			continue
		}
		table[pid] = proc{pid: pid, ppid: ppid, pgid: pgid, start: strings.Join(fields[3:], " ")}
	}
	return table
}

// grow adds to members (pid → start) every process of table whose parent is
// a member or whose process group is led by a member, until nothing changes.
// A member whose pid now belongs to another process (a different start) is
// not a parent of anything. protected pids never join.
func grow(members map[int]string, table map[int]proc, protected map[int]bool) {
	for {
		added := false
		for pid, p := range table {
			if _, ok := members[pid]; ok || protected[pid] || pid <= 1 {
				continue
			}
			if isMember(members, table, p.ppid) || (p.pgid > 1 && isMember(members, table, p.pgid)) {
				members[pid] = p.start
				added = true
			}
		}
		if !added {
			return
		}
	}
}

// isMember reports whether pid is a member that is still the same process,
// or one that has exited (what it left in its group or as its children was
// already in the scope). A running pid counts only when its start time is
// the one recorded: an empty start means the member was already gone when it
// was added, so a process running under that pid now is another one that
// reused it, and neither it nor its children belong to the scope.
func isMember(members map[int]string, table map[int]proc, pid int) bool {
	start, ok := members[pid]
	if !ok {
		return false
	}
	p, running := table[pid]
	if !running {
		return true
	}
	return start != "" && p.start == start
}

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
// Every process the run starts also carries TARS_PROC_SCOPE=<token> in its
// environment. Where another process's environment is readable (Linux
// /proc/<pid>/environ), Close also stops what carries the marker but was
// never seen in the tree. macOS no longer shows another process's
// environment, so there the tree is the whole scope.
//
// No root, cgroups or launchd job of its own: it works for a server started
// by launchd. On Windows Close does nothing.
//
// A guardrail, not a security boundary: a process that forks away between two
// looks and clears its environment escapes it. It never signals the calling
// process, its ancestors or its own process group.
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

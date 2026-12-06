//go:build !windows

package procscope

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"syscall"
	"time"
)

// closeRounds bounds how many times Close looks again: a process being
// stopped may start another one on its way out.
const closeRounds = 3

// Scope is one run's set of processes. The zero value and nil are unusable
// but safe: every method does nothing.
type Scope struct {
	token    string
	interval time.Duration

	mu      sync.Mutex
	members map[int]string
	// expired are members that vouch for nothing any more (expire).
	expired   map[int]bool
	protected map[int]bool
	watching  bool
	closed    bool
	stop      chan struct{}
	done      chan struct{}
	// listener is the join socket (JoinEnv) in sockDir, nil until asked
	// for.
	listener *net.UnixListener
	sockDir  string
	// table reads the process table (psOutput with processTableArgs) and
	// signal sends a signal (syscall.Kill); tests replace both.
	table  func(context.Context) (string, error)
	signal func(int, syscall.Signal) error
}

// New returns an open scope. prefix (letters, digits, '-') only makes its
// marker easier to recognize; it never makes two scopes match.
func New(prefix string) *Scope {
	return &Scope{
		token:    newToken(prefix),
		interval: DefaultInterval,
		members:  map[int]string{},
		expired:  map[int]bool{},
		stop:     make(chan struct{}),
		done:     make(chan struct{}),
		table: func(ctx context.Context) (string, error) {
			return psOutput(ctx, processTableArgs...)
		},
		signal: syscall.Kill,
	}
}

// Token is the scope's marker value.
func (s *Scope) Token() string {
	if s == nil {
		return ""
	}
	return s.token
}

// Env is the KEY=VALUE entry to add to the environment of what the run
// starts. Empty for a nil scope.
func (s *Scope) Env() string {
	if s == nil || s.token == "" {
		return ""
	}
	return EnvKey + "=" + s.token
}

// Add puts a process the run started into the scope and, the first time,
// starts watching its tree. Call it right after the process starts.
func (s *Scope) Add(pid int) {
	if s == nil || pid <= 1 {
		return
	}
	// The start time is read now, before the pid can be reused: "" means the
	// process was already gone (or ps could not say), and a later process
	// with the same pid is then never taken for it (isMember).
	start := startOf(context.Background(), pid)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	if s.protected == nil {
		s.protected = ancestors(context.Background())
	}
	if s.protected[pid] {
		return
	}
	if _, ok := s.members[pid]; !ok {
		s.members[pid] = start
	}
	s.startWatching()
}

// startWatching starts the watcher the first time. Called with s.mu held.
func (s *Scope) startWatching() {
	if !s.watching {
		s.watching = true
		go s.watch()
	}
}

func (s *Scope) watch() {
	defer close(s.done)
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		s.look(context.Background())
		select {
		case <-s.stop:
			return
		case <-ticker.C:
		}
	}
}

// processTableArgs lists every process with what grow needs. -A is POSIX for
// every process on BSD ps and Linux procps alike; -ax is not: procps reads it
// as the POSIX -a, which leaves out session leaders and processes without a
// terminal — every detached process.
var processTableArgs = []string{"-A", "-o", "pid=,ppid=,pgid=,lstart="}

// look takes one snapshot of the process table, expires the members whose
// pid may have been reused, and grows the scope from it.
func (s *Scope) look(ctx context.Context) map[int]proc {
	out, err := s.table(ctx)
	if err != nil {
		return nil
	}
	table := parseTable(out)
	s.mu.Lock()
	expire(s.members, s.expired, table)
	grow(s.members, s.expired, table, s.protected)
	s.mu.Unlock()
	return table
}

// Close stops watching and stops every process still in the scope: SIGTERM,
// then SIGKILL after grace. It returns how many processes it signalled. Safe
// to call more than once; only the first call does anything.
func (s *Scope) Close(ctx context.Context, grace time.Duration) int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return 0
	}
	s.closed = true
	watching := s.watching
	s.closeJoin()
	s.mu.Unlock()
	close(s.stop)
	if !watching {
		// Nothing was ever added: the run started no process of its own
		// (a native provider's turn), so there is nothing to look for.
		return 0
	}
	<-s.done
	if grace <= 0 {
		grace = DefaultGrace
	}
	signalled := map[int]bool{}
	for round := 0; round < closeRounds; round++ {
		targets := s.targets(ctx)
		if len(targets) == 0 {
			break
		}
		for pid := range targets {
			signalled[pid] = true
			_ = s.signal(pid, syscall.SIGTERM)
		}
		waitGone(ctx, grace, func() bool {
			for pid := range targets {
				if alive(pid) {
					return false
				}
			}
			return true
		})
		if left := s.targets(ctx); len(left) > 0 {
			for pid := range left {
				if targets[pid] != "" && left[pid] == targets[pid] {
					_ = s.signal(pid, syscall.SIGKILL)
				}
			}
		}
	}
	return len(signalled)
}

// targets returns the running members (pid → start), after one more look at
// the tree, plus what carries the marker where environments are readable.
func (s *Scope) targets(ctx context.Context) map[int]string {
	table := s.look(ctx)
	if table == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	targets := map[int]string{}
	for pid, start := range s.members {
		if p, ok := table[pid]; ok && start != "" && p.start == start && !s.protected[pid] {
			targets[pid] = start
		}
	}
	if runtime.GOOS == "linux" {
		for _, pid := range markedPIDs(s.token) {
			if p, ok := table[pid]; ok && !s.protected[pid] {
				targets[pid] = p.start
				s.members[pid] = p.start
			}
		}
	}
	own := syscall.Getpgrp()
	for pid := range targets {
		if pid == own {
			delete(targets, pid)
		}
	}
	return targets
}

// KillGroup stops the process group pgid: SIGTERM, then SIGKILL after grace
// for what is still in it. It never signals the caller's own group.
func KillGroup(pgid int, grace time.Duration) {
	if pgid <= 1 || pgid == syscall.Getpgrp() {
		return
	}
	if grace <= 0 {
		grace = DefaultGrace
	}
	if err := syscall.Kill(-pgid, syscall.SIGTERM); errors.Is(err, syscall.ESRCH) {
		return
	}
	waitGone(context.Background(), grace, func() bool {
		return errors.Is(syscall.Kill(-pgid, 0), syscall.ESRCH)
	})
	_ = syscall.Kill(-pgid, syscall.SIGKILL)
}

func waitGone(ctx context.Context, grace time.Duration, gone func() bool) {
	deadline := time.Now().Add(grace)
	for !gone() && time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func alive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// markedPIDs lists this user's processes whose environment carries the
// marker (Linux only).
func markedPIDs(token string) []int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	uid := os.Getuid()
	var pids []int
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 1 {
			continue
		}
		dir := filepath.Join("/proc", entry.Name())
		info, err := os.Stat(dir)
		if err != nil {
			continue
		}
		if st, ok := info.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != uid {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, "environ"))
		if err == nil && EnvironHasToken(raw, token) {
			pids = append(pids, pid)
		}
	}
	return pids
}

// startOf reads one process's start time (ps lstart), or "" when it is gone
// or ps cannot say.
func startOf(ctx context.Context, pid int) string {
	out, err := psOutput(ctx, "-o", "pid=,ppid=,pgid=,lstart=", "-p", strconv.Itoa(pid))
	if err != nil {
		return ""
	}
	return parseTable(out)[pid].start
}

// ancestors returns the calling process and every ancestor it can name.
func ancestors(ctx context.Context) map[int]bool {
	protected := map[int]bool{os.Getpid(): true}
	out, err := psOutput(ctx, processTableArgs...)
	if err != nil {
		return protected
	}
	table := parseTable(out)
	for pid := os.Getppid(); pid > 1 && !protected[pid]; pid = table[pid].ppid {
		protected[pid] = true
	}
	return protected
}

func psOutput(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	bin := "/bin/ps"
	if _, err := os.Stat(bin); err != nil {
		bin = "ps"
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LC_ALL=C"}
	out, err := cmd.Output()
	if err != nil && len(out) == 0 {
		return "", err
	}
	return string(out), nil
}

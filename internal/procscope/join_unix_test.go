//go:build !windows

package procscope

import (
	"bufio"
	"context"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// memberScript stands in for the claude CLI: a long-lived process that, when
// told to, starts the shell prefix (the test binary in prefix mode) in a
// session of its own — as Claude Code does — waits for it, prints "ready" and
// stays. Whatever the prefix's command prints comes first.
const memberScript = `use POSIX; $| = 1; my $go = <STDIN>; my $p = fork(); ` +
	`if (!$p) { POSIX::setsid(); exec @ARGV; exit 127 } waitpid($p, 0); print "ready\n"; sleep 300;`

// backgroundSleep is the agent's command: a sleep left running in the
// background, with its pid printed, by a shell that exits at once.
const backgroundSleep = "sleep 600 >/dev/null 2>&1 & echo $!"

// startMember starts the stand-in CLI in a group of its own, adds it to s
// when add is set, lets the scope's first look at the tree pass (so that
// look cannot be what finds the prefix), then has it run command through
// the prefix with env. It returns the pid the command printed.
func startMember(t *testing.T, s *Scope, add bool, command string, env ...string) int {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	member := exec.Command("perl", "-e", memberScript, exe, command)
	member.Env = append(os.Environ(), append([]string{prefixHelperEnv + "=1"}, env...)...)
	member.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := member.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := member.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := member.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = syscall.Kill(-member.Process.Pid, syscall.SIGKILL)
		_ = member.Wait()
	})
	if add {
		s.Add(member.Process.Pid)
		time.Sleep(300 * time.Millisecond)
	}
	if _, err := io.WriteString(stdin, "go\n"); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(stdout)
	line, err := reader.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatalf("command printed %q", line)
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	if line, err := reader.ReadString('\n'); err != nil || strings.TrimSpace(line) != "ready" {
		t.Fatalf("member: %q %v", line, err)
	}
	return pid
}

// The dogfooding case (#1511 follow-up): the shell a command runs in exits
// long before the scope looks again, and what it backgrounded is
// reparented, in the dead shell's group. The scope's poll is set to an hour,
// so only joining can find it.
func TestCloseStopsWhatAShortLivedPrefixShellBackgrounded(t *testing.T) {
	isolateEnv(t)
	needPerl(t)
	s := New("test")
	s.interval = time.Hour
	sleepPID := startMember(t, s, true, backgroundSleep, s.JoinEnv()...)

	s.Close(t.Context(), time.Second)
	if !gone(sleepPID, 3*time.Second) {
		t.Fatalf("backgrounded sleep %d survived Close", sleepPID)
	}
}

// A process that does not descend from a member — a user's own, started
// outside TARS while the scope is open — is refused even when it knows the
// socket, and what it leaves running survives Close.
func TestJoinRefusesProcessesOutsideTheScope(t *testing.T) {
	isolateEnv(t)
	needPerl(t)
	s := New("test")
	s.interval = time.Hour
	joinEnv := s.JoinEnv()
	if len(joinEnv) != 1 {
		t.Fatalf("JoinEnv = %v", joinEnv)
	}
	inside := startMember(t, s, true, backgroundSleep, joinEnv...)
	outside := startMember(t, nil, false, backgroundSleep, joinEnv...)

	path := strings.TrimPrefix(joinEnv[0], SockEnvKey+"=")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := Join(ctx, path); err == nil {
		t.Fatal("the test process itself (an ancestor, outside the scope) was admitted")
	}
	s.mu.Lock()
	_, took := s.members[outside]
	s.mu.Unlock()
	if took {
		t.Fatalf("process outside the scope (%d) became a member", outside)
	}

	s.Close(t.Context(), time.Second)
	if !gone(inside, 3*time.Second) {
		t.Fatalf("sleep in the scope (%d) survived Close", inside)
	}
	if !alive(outside) {
		t.Fatalf("process outside the scope (%d) was killed", outside)
	}
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatalf("join socket folder left behind: %v", err)
	}
	if env := s.JoinEnv(); env != nil {
		t.Fatalf("a closed scope opened a socket: %v", env)
	}
}

// Joining is best effort: without a socket, or with one nobody answers,
// the command still runs.
func TestShellPrefixRunsTheCommandWithoutAScope(t *testing.T) {
	isolateEnv(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, env := range [][]string{
		nil,
		{SockEnvKey + "=" + filepath.Join(t.TempDir(), "missing")},
	} {
		cmd := exec.Command(exe, "echo prefix-ran")
		cmd.Env = append(os.Environ(), append([]string{prefixHelperEnv + "=1"}, env...)...)
		out, err := cmd.Output()
		if err != nil || strings.TrimSpace(string(out)) != "prefix-ran" {
			t.Fatalf("env %v: %q %v", env, out, err)
		}
	}
	// More than one argument is a program and its arguments.
	cmd := exec.Command(exe, "echo", "as", "argv")
	cmd.Env = append(os.Environ(), prefixHelperEnv+"=1")
	if out, err := cmd.Output(); err != nil || strings.TrimSpace(string(out)) != "as argv" {
		t.Fatalf("argv: %q %v", out, err)
	}
	if err := RunShellPrefix(nil); err == nil {
		t.Fatal("RunShellPrefix with nothing to run returned nil")
	}
}

// The steps of RunShellPrefix, in this process: join when a socket is named,
// then exec the shell (or the program) — and say so when that fails.
func TestRunShellPrefixJoinsThenExecs(t *testing.T) {
	var joined string
	var ran []string
	env := map[string]string{SockEnvKey: "/sock/path", "SHELL": "/bin/zsh"}
	deps := shellPrefixDeps{
		getenv:   func(k string) string { return env[k] },
		exists:   func(string) bool { return true },
		lookPath: func(name string) (string, error) { return "/usr/bin/" + name, nil },
		join: func(_ context.Context, path string) error {
			joined = path
			return errNotJoined // a refusal still runs the command
		},
		exec: func(bin string, argv, _ []string) error {
			ran = append([]string{bin}, argv...)
			return nil
		},
	}
	if err := runShellPrefix([]string{"echo hi"}, deps); err != nil {
		t.Fatal(err)
	}
	if joined != "/sock/path" || strings.Join(ran, "|") != "/bin/zsh|/bin/zsh|-c|echo hi" {
		t.Fatalf("joined %q, ran %q", joined, ran)
	}

	joined, ran = "", nil
	delete(env, SockEnvKey)
	if err := runShellPrefix([]string{"env", "X=1"}, deps); err != nil {
		t.Fatal(err)
	}
	if joined != "" || strings.Join(ran, "|") != "/usr/bin/env|env|X=1" {
		t.Fatalf("joined %q, ran %q", joined, ran)
	}

	deps.lookPath = func(string) (string, error) { return "", os.ErrNotExist }
	if err := runShellPrefix([]string{"nope", "x"}, deps); err == nil {
		t.Fatal("a program not found was not reported")
	}
	deps.exec = func(string, []string, []string) error { return syscall.ENOEXEC }
	if err := runShellPrefix([]string{"/bin/x", "y"}, deps); err == nil || !strings.Contains(err.Error(), "/bin/x") {
		t.Fatalf("exec failure: %v", err)
	}
	if !fileExists("/bin/sh") || fileExists("/") || fileExists(filepath.Join(t.TempDir(), "missing")) {
		t.Fatal("fileExists")
	}
}

// Join reports a socket nobody listens on and an answer cut short.
func TestJoinFailsWithoutAnAnswer(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("/tmp", "tars-ps-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if err := Join(ctx, filepath.Join(dir, "missing")); err == nil {
		t.Fatal("joining a missing socket succeeded")
	}
	path := filepath.Join(dir, "s")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	go func() {
		if conn, err := listener.Accept(); err == nil {
			_ = conn.Close() // hangs up without answering
		}
	}()
	if err := Join(ctx, path); err == nil {
		t.Fatal("a hang-up was taken for a yes")
	}
}

// A temporary folder too long for a socket path falls back to /tmp; one that
// cannot be made leaves the scope without a socket.
func TestJoinEnvSocketFolder(t *testing.T) {
	long := filepath.Join(t.TempDir(), strings.Repeat("d", 80))
	if err := os.MkdirAll(long, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", long)
	s := New("test")
	env := s.JoinEnv()
	if len(env) != 1 || !strings.HasPrefix(env[0], SockEnvKey+"=/tmp/tars-ps-") {
		t.Fatalf("long TMPDIR: %v", env)
	}
	s.Close(t.Context(), time.Second)

	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "missing"))
	broken := New("test")
	if env := broken.JoinEnv(); env != nil {
		t.Fatalf("unmakeable folder: %v", env)
	}
	if path := broken.ShellPrefixScript([]string{"/bin/true"}); path != "" {
		t.Fatalf("script without a folder: %q", path)
	}
	broken.Close(t.Context(), time.Second)
}

// admit refuses the scope's own process group and pid 1 before it looks.
func TestAdmitRefusesOwnGroup(t *testing.T) {
	s := New("test")
	defer s.Close(t.Context(), time.Second)
	if s.admit(t.Context(), syscall.Getpgrp()) || s.admit(t.Context(), 1) || s.admit(t.Context(), os.Getpid()) {
		t.Fatal("admitted the caller, its group or pid 1")
	}
}

// fakeTableScope is a scope over a process table the test sets, whose
// signals are only recorded: nothing real is read or signalled. The pids are
// above every system's pid range.
func fakeTableScope(t *testing.T) (s *Scope, setTable func(string), signals func() map[int][]syscall.Signal) {
	t.Helper()
	var mu sync.Mutex
	current := ""
	looked := make(chan struct{}, 1)
	sent := map[int][]syscall.Signal{}
	s = New("test")
	s.interval = time.Hour
	s.table = func(context.Context) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		select {
		case looked <- struct{}{}:
		default:
		}
		return current, nil
	}
	s.signal = func(pid int, sig syscall.Signal) error {
		mu.Lock()
		defer mu.Unlock()
		sent[pid] = append(sent[pid], sig)
		return nil
	}
	setTable = func(table string) {
		mu.Lock()
		current = table
		mu.Unlock()
	}
	signals = func() map[int][]syscall.Signal {
		mu.Lock()
		defer mu.Unlock()
		out := map[int][]syscall.Signal{}
		for pid, sigs := range sent {
			out[pid] = append([]syscall.Signal(nil), sigs...)
		}
		return out
	}
	t.Cleanup(func() { <-looked })
	return s, setTable, signals
}

// The finding on #1512: a joined shell (member) exits, its group empties,
// the system gives its pid to a user's terminal shell that leads its own
// group, starts `nohup x &` and exits. x is in a group with the member's old
// pid but was not started by the turn: Close must not signal it. While the
// member's group was still alive, what was in it is the turn's.
func TestCloseLeavesAProcessInAGroupThatReusedADeadMembersPID(t *testing.T) {
	const (
		shell = 3999100 // joined member, then its pid reused
		left  = 3999101 // backgrounded by the shell while it lived
		user  = 3999300 // the user's child in the reused group
	)
	line := func(pid, ppid, pgid int, start string) string {
		return strconv.Itoa(pid) + " " + strconv.Itoa(ppid) + " " + strconv.Itoa(pgid) + " Sun Dec  6 21:00:" + start + " 2026\n"
	}
	s, setTable, signals := fakeTableScope(t)

	// The member is alive and joined.
	setTable(line(shell, 1, shell, "00"))
	s.mu.Lock()
	s.members[shell] = "Sun Dec 6 21:00:00 2026"
	s.protected = map[int]bool{}
	s.startWatching()
	s.mu.Unlock()
	// It exits; what it backgrounded is still in its group.
	setTable(line(left, 1, shell, "01"))
	s.look(t.Context())
	// That ends too: the group is empty and the pid free.
	setTable("")
	s.look(t.Context())
	// The pid comes back as a user's group leader, which starts a child and
	// exits.
	setTable(line(user, 1, shell, "09"))

	s.Close(t.Context(), 10*time.Millisecond)
	sent := signals()
	if len(sent[user]) != 0 {
		t.Fatalf("Close signalled %d, a process in a group that reused a dead member's pid: %v", user, sent)
	}
	s.mu.Lock()
	_, took := s.members[user]
	_, kept := s.members[left]
	s.mu.Unlock()
	if took || !kept {
		t.Fatalf("members: user joined %v, left kept %v", took, kept)
	}
}

func TestNilScopeHasNoJoinEnv(t *testing.T) {
	var s *Scope
	if env := s.JoinEnv(); env != nil {
		t.Fatalf("nil scope JoinEnv = %v", env)
	}
	if path := s.ShellPrefixScript([]string{"/bin/true"}); path != "" {
		t.Fatalf("nil scope script = %q", path)
	}
}

// The prefix script lives next to the socket, runs its argv with the
// arguments it is given (one process: exec), and goes with the scope.
func TestShellPrefixScriptExecsArgvWithItsArguments(t *testing.T) {
	isolateEnv(t)
	s := New("test")
	if path := s.ShellPrefixScript(nil); path != "" {
		t.Fatalf("empty argv gave %q", path)
	}
	path := s.ShellPrefixScript([]string{"/bin/sh", "-c", `echo "$0:$1:it's"`})
	if path == "" {
		t.Fatal("no script")
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("script %s: %v %v", path, info, err)
	}
	out, err := exec.Command(path, "a b", "c").Output()
	if err != nil || strings.TrimSpace(string(out)) != "a b:c:it's" {
		t.Fatalf("script ran: %q %v", out, err)
	}
	s.Close(t.Context(), time.Second)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("script left behind: %v", err)
	}
	if again := s.ShellPrefixScript([]string{"/bin/true"}); again != "" {
		t.Fatalf("closed scope wrote %q", again)
	}
}

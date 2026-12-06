//go:build !windows

package procscope

import (
	"bufio"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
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

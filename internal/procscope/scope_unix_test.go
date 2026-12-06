//go:build !windows

package procscope

import (
	"bufio"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func isolateEnv(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("GIT_CONFIG_GLOBAL", dir+"/gitconfig")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

func needPerl(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("perl"); err != nil {
		t.Skip("perl not available")
	}
}

// detachScript prints the pid of a `sleep 300` that left its parent's
// session (setsid after a fork), so it is reparented and in no process group
// a group kill could reach. With a delay it waits that many seconds before
// detaching, so a watching scope sees it as a descendant first.
func detachScript(delay int) string {
	return `use POSIX; my $p = fork(); if ($p) { print "$p\n"; ` +
		`if ($ARGV[0] > 0) { sleep($ARGV[0] + 1) } exit 0 } ` +
		`sleep($ARGV[0]); POSIX::setsid(); open STDIN, "</dev/null"; open STDOUT, ">/dev/null"; open STDERR, ">/dev/null"; exec "sleep", "300";`
}

func gone(pid int, within time.Duration) bool {
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		if !alive(pid) {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return !alive(pid)
}

// startRoot starts perl in a group of its own (as TARS starts a verify shell
// or a CLI), adds it to s when s is not nil, and returns the detached
// sleep's pid once perl has exited.
func startRoot(t *testing.T, s *Scope, delay int, env ...string) int {
	t.Helper()
	cmd := exec.Command("perl", "-e", detachScript(delay), strconv.Itoa(delay))
	cmd.Env = append(os.Environ(), env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	s.Add(cmd.Process.Pid)
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	if err := cmd.Wait(); err != nil {
		t.Fatalf("perl: %v", err)
	}
	// The sleep has detached by now; wait until it has exec'd.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		out, _ := psOutput(t.Context(), "-o", "command=", "-p", strconv.Itoa(pid))
		if strings.Contains(out, "sleep") {
			return pid
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("detached child %d never started sleep", pid)
	return 0
}

func TestCloseStopsReparentedDescendantOnly(t *testing.T) {
	isolateEnv(t)
	needPerl(t)
	s := New("test")
	s.interval = 50 * time.Millisecond
	// The child stays a child of perl for a second, then detaches.
	inScope := startRoot(t, s, 1)
	outside := startRoot(t, nil, 0)

	if n := s.Close(t.Context(), time.Second); n < 1 {
		t.Fatalf("Close signalled %d processes, want the detached descendant", n)
	}
	if !gone(inScope, 3*time.Second) {
		t.Fatalf("detached descendant %d still running after Close", inScope)
	}
	if !alive(outside) {
		t.Fatalf("process outside the scope (%d) was killed", outside)
	}
	if n := s.Close(t.Context(), time.Second); n != 0 {
		t.Fatalf("second Close signalled %d", n)
	}
	s.Add(outside) // a closed scope takes nothing
	if !alive(outside) {
		t.Fatal("Add after Close killed a process")
	}
}

// Add records a process's start time at once, so a later process that
// reuses the pid is never taken for it; a pid already gone is recorded with
// none.
func TestAddRecordsStartTime(t *testing.T) {
	isolateEnv(t)
	live := exec.Command("sleep", "300")
	if err := live.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = live.Process.Kill(); _ = live.Wait() })
	gone := exec.Command("true")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}

	s := New("test")
	s.interval = time.Hour // only Add's own look
	s.Add(live.Process.Pid)
	s.Add(gone.Process.Pid)
	s.mu.Lock()
	liveStart, goneStart := s.members[live.Process.Pid], s.members[gone.Process.Pid]
	s.mu.Unlock()
	if liveStart == "" {
		t.Fatal("Add recorded no start time for a running process")
	}
	if goneStart != "" {
		t.Fatalf("Add recorded %q for a process already gone", goneStart)
	}
	s.Close(t.Context(), time.Second)
}

func TestCloseStopsMarkedProcessOnLinux(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("another process's environment is readable only on Linux")
	}
	isolateEnv(t)
	needPerl(t)
	s := New("test")
	other := New("test")
	// Detaches at once: only the marker can find it.
	marked := startRoot(t, s, 0, s.Env())
	otherMarked := startRoot(t, nil, 0, other.Env())
	if n := s.Close(t.Context(), time.Second); n < 1 {
		t.Fatalf("Close signalled %d", n)
	}
	if !gone(marked, 3*time.Second) {
		t.Fatalf("marked process %d survived", marked)
	}
	if !alive(otherMarked) {
		t.Fatalf("process of another scope (%d) was killed", otherMarked)
	}
}

func TestKillGroupStopsTheGroup(t *testing.T) {
	isolateEnv(t)
	cmd := exec.Command("sh", "-c", "sleep 300 & echo $!; wait")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	child, _ := strconv.Atoi(strings.TrimSpace(line))
	t.Cleanup(func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })

	KillGroup(cmd.Process.Pid, time.Second)
	_ = cmd.Wait()
	if !gone(child, 3*time.Second) {
		t.Fatalf("background child %d survived KillGroup", child)
	}
	// The caller's own group and pid 1 are refused.
	KillGroup(syscall.Getpgrp(), time.Second)
	KillGroup(1, time.Second)
	KillGroup(cmd.Process.Pid, time.Second) // already gone
}

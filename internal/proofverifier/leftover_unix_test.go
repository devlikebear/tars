//go:build !windows

package proofverifier

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/procscope"
)

func isolateHome(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(dir, "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

func pidAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func goneWithin(pid int, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if !pidAlive(pid) {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return !pidAlive(pid)
}

func firstPID(t *testing.T, out string) int {
	t.Helper()
	pid, err := strconv.Atoi(strings.TrimSpace(strings.SplitN(strings.TrimSpace(out), "\n", 2)[0]))
	if err != nil || pid <= 1 {
		t.Fatalf("no pid in output %q", out)
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	return pid
}

// A verify command that backgrounds a child (an e2e server, say) leaves
// nothing running once it returns, whether it passed or failed.
func TestProcessRunnerStopsBackgroundChildAfterCommand(t *testing.T) {
	isolateHome(t)
	for _, tc := range []struct {
		name, command string
		exit          int
	}{
		{"passed", "sleep 300 >/dev/null 2>&1 & echo $!", 0},
		{"failed", "sleep 300 >/dev/null 2>&1 & echo $!; exit 3", 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := (processCommandRunner{}).Run(context.Background(), t.TempDir(), tc.command, commandTestBudget)
			if err != nil {
				t.Fatal(err)
			}
			if result.ExitCode != tc.exit || result.TimedOut {
				t.Fatalf("result = %+v", result)
			}
			if pid := firstPID(t, result.Stdout); !goneWithin(pid, 3*time.Second) {
				t.Fatalf("background child %d outlived the command", pid)
			}
		})
	}
}

// A grandchild that left the command's session (setsid) and was reparented
// is stopped too: a process group kill alone misses it.
func TestProcessRunnerStopsDetachedGrandchild(t *testing.T) {
	isolateHome(t)
	if _, err := exec.LookPath("perl"); err != nil {
		t.Skip("perl not available")
	}
	command := `perl -MPOSIX -e 'my $p = fork(); if ($p) { print "$p\n"; sleep 1; exit 0 } POSIX::setsid(); open STDIN, "</dev/null"; open STDOUT, ">/dev/null"; open STDERR, ">/dev/null"; exec "sleep", "300";'`
	result, err := (processCommandRunner{}).Run(context.Background(), t.TempDir(), command, commandTestBudget)
	if err != nil {
		t.Fatal(err)
	}
	if result.ExitCode != 0 {
		t.Fatalf("result = %+v", result)
	}
	if pid := firstPID(t, result.Stdout); !goneWithin(pid, 3*time.Second) {
		t.Fatalf("detached grandchild %d outlived the command", pid)
	}
}

// With a shared scope a command's background child stays until the caller
// closes the scope: a focus e2e_setup server must live through the goals.
func TestProcessRunnerSharedScopeKeepsChildUntilClose(t *testing.T) {
	isolateHome(t)
	scope := procscope.New("test")
	result, err := (processCommandRunner{scope: scope}).Run(context.Background(), t.TempDir(), "sleep 300 >/dev/null 2>&1 & echo $!", commandTestBudget)
	if err != nil {
		t.Fatal(err)
	}
	pid := firstPID(t, result.Stdout)
	time.Sleep(200 * time.Millisecond)
	if !pidAlive(pid) {
		t.Fatalf("child %d stopped before the scope closed", pid)
	}
	scope.Close(context.Background(), time.Second)
	if !goneWithin(pid, 3*time.Second) {
		t.Fatalf("child %d outlived the scope", pid)
	}
}

// The timeout path is unchanged: a command over its budget reports TimedOut.
func TestProcessRunnerTimeoutStillReported(t *testing.T) {
	isolateHome(t)
	result, err := (processCommandRunner{}).Run(context.Background(), t.TempDir(), "sleep 30", 200*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if !result.TimedOut || result.ExitCode != -1 {
		t.Fatalf("result = %+v, want a timeout", result)
	}
}

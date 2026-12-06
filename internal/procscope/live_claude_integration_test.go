//go:build integration && !windows

package procscope

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestLiveClaudeBackgroundedSleepIsStopped runs the real claude CLI (haiku)
// the way a TARS turn does — in a group of its own, added to a scope, with
// the scope's marker, join socket and shell prefix (this test binary in
// prefix mode, standing in for `tars claude-hook shell`) — has it background
// a sleep from one Bash command, and checks that Close stops it.
//
//	go test -tags integration ./internal/procscope -run TestLiveClaude -v
//
// HOME stays the real one: the CLI signs in from it. Git's global and system
// configuration are kept out.
func TestLiveClaudeBackgroundedSleepIsStopped(t *testing.T) {
	claude, err := exec.LookPath("claude")
	if err != nil {
		t.Skipf("claude cli not available: %v", err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	work := t.TempDir()
	pidFile := filepath.Join(work, "sleep.pid")

	s := New("live")
	s.interval = time.Hour // only the join can find the shell
	// As TARS sets it: a script in the scope's folder that execs the prefix.
	script := s.ShellPrefixScript([]string{exe})
	if script == "" {
		t.Fatal("no prefix script")
	}
	env := append(os.Environ(), s.Env(), prefixHelperEnv+"=1", "CLAUDE_CODE_SHELL_PREFIX="+script)
	env = append(env, s.JoinEnv()...)

	prompt := "Run exactly this one Bash command and nothing else: nohup sleep 1719 >/dev/null 2>&1 & echo $! > sleep.pid\nThen reply done."
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, claude, "-p", prompt, "--model", "haiku", "--no-session-persistence",
		"--strict-mcp-config", "--setting-sources=", "--allowedTools=Bash")
	cmd.Dir = work
	cmd.Env = env
	cmd.Stdin = strings.NewReader("")
	var output strings.Builder
	cmd.Stdout, cmd.Stderr = &output, &output
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	s.Add(cmd.Process.Pid)
	if err := cmd.Wait(); err != nil {
		t.Fatalf("claude: %v\n%s", err, output.String())
	}

	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("the turn backgrounded nothing: %v\n%s", err, output.String())
	}
	sleepPID, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || sleepPID <= 1 {
		t.Fatalf("pid file = %q", raw)
	}
	t.Cleanup(func() { _ = syscall.Kill(sleepPID, syscall.SIGKILL) })
	if !alive(sleepPID) {
		t.Fatal("the sleep died before Close; the test proves nothing")
	}
	s.Close(t.Context(), time.Second)
	if !gone(sleepPID, 3*time.Second) {
		t.Fatalf("sleep %d backgrounded by the turn survived Close", sleepPID)
	}
}

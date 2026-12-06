//go:build !windows

package tarsserver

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

	"github.com/devlikebear/tars/internal/agent"
	"github.com/devlikebear/tars/internal/llm"
	"github.com/rs/zerolog"
)

// A CLI turn that starts something and leaves it running (a dev server, the
// console e2e's server and browsers) does not leave it behind: closing the
// turn's bridge stops it, even after it left the CLI's process group. A
// process outside the turn is untouched.
func TestTurnScopeStopsWhatTheCLILeftRunning(t *testing.T) {
	isolateGitEnv(t)
	if _, err := exec.LookPath("perl"); err != nil {
		t.Skip("perl not available")
	}
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "leftover.pid")
	markerFile := filepath.Join(dir, "marker")
	// The stand-in CLI records the marker it was given, starts a sleep that
	// leaves its session (setsid) and outlives the CLI, then answers. Its
	// parent lives a second, as a dev server's or test runner's launcher
	// does, so the scope sees the sleep before it is reparented.
	script := "#!/bin/sh\n" +
		"printf '%s' \"$TARS_PROC_SCOPE\" > " + strconv.Quote(markerFile) + "\n" +
		"perl -MPOSIX -e 'my $p = fork(); if ($p) { open my $f, \">\", $ARGV[0]; print $f $p; close $f; sleep 1; exit 0 } POSIX::setsid(); open STDIN, \"</dev/null\"; open STDOUT, \">/dev/null\"; open STDERR, \">/dev/null\"; exec \"sleep\", \"300\";' " + strconv.Quote(pidFile) + "\n" +
		`printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"num_turns":1,"session_id":"s","stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1},"result":"ok"}'` + "\n"
	cli := filepath.Join(dir, "claude")
	if err := os.WriteFile(cli, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CODE_CLI_PATH", cli)
	t.Setenv(claudeCodeShellPrefixKey, "")

	outside := exec.Command("sleep", "300")
	if err := outside.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = outside.Process.Kill(); _ = outside.Wait() })

	client, err := llm.NewProvider(llm.ProviderOptions{Provider: "claude-code-cli", Model: "sonnet", WorkDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	bridge := openToolBridge(context.Background(), toolBridgeRun{provider: "claude-code-cli", logger: zerolog.Nop()})
	var runOptions agent.RunOptions
	bridge.apply(&runOptions)
	// The marker, then the join socket and the shell prefix
	// (claudeCodeShellPrefixEnv), which this stand-in does not use.
	if len(runOptions.ClaudeCodeEnv) != 3 || !strings.HasPrefix(runOptions.ClaudeCodeEnv[0], "TARS_PROC_SCOPE=") || runOptions.OnProcessStart == nil {
		t.Fatalf("run options = env %v, hook set %v", runOptions.ClaudeCodeEnv, runOptions.OnProcessStart != nil)
	}
	if _, err := client.Chat(context.Background(), []llm.ChatMessage{{Role: "user", Content: "start a server"}},
		llm.ChatOptions{ClaudeCodeEnv: runOptions.ClaudeCodeEnv, OnProcessStart: runOptions.OnProcessStart}); err != nil {
		t.Fatalf("chat: %v", err)
	}

	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("the CLI started nothing: %v", err)
	}
	leftover, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || leftover <= 1 {
		t.Fatalf("pid = %q", raw)
	}
	t.Cleanup(func() { _ = syscall.Kill(leftover, syscall.SIGKILL) })
	if marker, _ := os.ReadFile(markerFile); "TARS_PROC_SCOPE="+string(marker) != runOptions.ClaudeCodeEnv[0] {
		t.Fatalf("the CLI saw marker %q", marker)
	}
	if !processAlive(leftover) {
		t.Fatal("the leftover died before the turn ended; the test proves nothing")
	}

	bridge.close()
	deadline := time.Now().Add(5 * time.Second)
	for processAlive(leftover) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if processAlive(leftover) {
		t.Fatalf("process %d the turn left running outlived the turn", leftover)
	}
	if !processAlive(outside.Process.Pid) {
		t.Fatal("a process outside the turn was stopped")
	}
}

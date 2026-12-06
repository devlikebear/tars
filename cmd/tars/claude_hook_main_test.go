package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func runClaudeHook(t *testing.T, input string) (int, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	root := newRootCommand(strings.NewReader(input), &stdout, &stderr)
	root.SetArgs([]string{"claude-hook", "bash"})
	code := exitStatus(root.Execute(), &stderr)
	return code, stderr.String()
}

func TestClaudeHookBashBlocksAnInPlaceEdit(t *testing.T) {
	code, stderr := runClaudeHook(t, `{"tool_name":"Bash","cwd":"/work","tool_input":{"command":"sed -i 's/a/b/' main.go"}}`)
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stderr, "Edit tool") || strings.Contains(stderr, "exit status") {
		t.Fatalf("stderr = %q", stderr)
	}
}

func TestClaudeHookBashAllowsACommand(t *testing.T) {
	code, stderr := runClaudeHook(t, `{"tool_name":"Bash","cwd":"/work","tool_input":{"command":"go test ./..."}}`)
	if code != 0 || stderr != "" {
		t.Fatalf("exit = %d, stderr %q", code, stderr)
	}
}

func TestClaudeHookIsHidden(t *testing.T) {
	var stdout, stderr bytes.Buffer
	root := newRootCommand(strings.NewReader(""), &stdout, &stderr)
	root.SetArgs([]string{"--help"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stdout.String(), "claude-hook") {
		t.Fatal("claude-hook shows in help")
	}
}

func TestClaudeHookShellHandsTheCommandOver(t *testing.T) {
	var got []string
	prev := runShellPrefix
	runShellPrefix = func(args []string) error {
		got = args
		return errors.New("exec failed")
	}
	t.Cleanup(func() { runShellPrefix = prev })

	var stdout, stderr bytes.Buffer
	root := newRootCommand(strings.NewReader(""), &stdout, &stderr)
	root.SetArgs([]string{"claude-hook", "shell", "-c --help && echo 'a b'"})
	code := exitStatus(root.Execute(), &stderr)
	if len(got) != 1 || got[0] != "-c --help && echo 'a b'" {
		t.Fatalf("args = %q", got)
	}
	if code != 1 || !strings.Contains(stderr.String(), "exec failed") {
		t.Fatalf("exit = %d, stderr %q", code, stderr.String())
	}
}

func TestExitStatus(t *testing.T) {
	var stderr bytes.Buffer
	if got := exitStatus(nil, &stderr); got != 0 {
		t.Fatalf("nil = %d", got)
	}
	if got := exitStatus(errors.New("boom"), &stderr); got != 1 || !strings.Contains(stderr.String(), "boom") {
		t.Fatalf("plain error = %d, stderr %q", got, stderr.String())
	}
	stderr.Reset()
	if got := exitStatus(exitCodeError{code: 2}, &stderr); got != 2 || stderr.Len() != 0 {
		t.Fatalf("coded = %d, stderr %q", got, stderr.String())
	}
}

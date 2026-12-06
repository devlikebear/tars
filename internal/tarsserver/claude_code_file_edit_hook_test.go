package tarsserver

import (
	"errors"
	"testing"
)

func TestClaudeCodeFileEditHookCommand(t *testing.T) {
	exe := func() (string, error) { return "/opt/it's tars/tars", nil }
	if got := claudeCodeFileEditHookFor(true, exe); got != `'/opt/it'\''s tars/tars' claude-hook bash` {
		t.Fatalf("hook = %q", got)
	}
	if got := claudeCodeFileEditHookFor(false, exe); got != "" {
		t.Fatalf("off: hook = %q", got)
	}
	missing := func() (string, error) { return "", errors.New("no executable") }
	if got := claudeCodeFileEditHookFor(true, missing); got != "" {
		t.Fatalf("no executable: hook = %q", got)
	}
	if claudeCodeFileEditHook(false) != "" {
		t.Fatal("off must add no hook")
	}
	if claudeCodeFileEditHook(true) == "" {
		t.Fatal("on must name this binary")
	}
}

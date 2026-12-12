package tarsserver

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/procscope"
)

func envValue(env []string, key string) (string, bool) {
	for _, entry := range env {
		if k, v, ok := strings.Cut(entry, "="); ok && k == key {
			return v, true
		}
	}
	return "", false
}

func TestToolBridgeScopeShellPrefixOnlyForClaudeCodeCLI(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no join socket on Windows")
	}
	t.Setenv(claudeCodeShellPrefixKey, "")
	for _, provider := range []string{"claude-code-cli", "codex-cli", "anthropic", ""} {
		bridge := chatToolBridge{scope: procscope.New("turn"), provider: provider}
		var env []string
		var onStart func(int)
		bridge.applyScope(&env, &onStart)
		if onStart == nil {
			t.Fatalf("%s: no process start hook", provider)
		}
		if _, ok := envValue(env, procscope.EnvKey); !ok {
			t.Fatalf("%s: no scope marker in %v", provider, env)
		}
		prefix, hasPrefix := envValue(env, claudeCodeShellPrefixKey)
		sock, hasSock := envValue(env, procscope.SockEnvKey)
		if provider == "claude-code-cli" {
			if !hasPrefix || !filepath.IsAbs(prefix) || !hasSock || sock == "" {
				t.Fatalf("claude-code-cli env = %v", env)
			}
			script, err := os.ReadFile(prefix)
			if err != nil || !strings.Contains(string(script), "' 'claude-hook' 'shell' \"$@\"") {
				t.Fatalf("prefix script %q: %v", script, err)
			}
		} else if hasPrefix || hasSock {
			t.Fatalf("%s got the shell prefix: %v", provider, env)
		}
		bridge.close()
	}
}

func TestToolBridgeScopeWithoutScopeAddsNothing(t *testing.T) {
	var env []string
	var onStart func(int)
	chatToolBridge{provider: "claude-code-cli"}.applyScope(&env, &onStart)
	if env != nil || onStart != nil {
		t.Fatalf("env %v, hook set %v", env, onStart != nil)
	}
}

func TestClaudeCodeShellPrefixScopeEnvRules(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no join socket on Windows")
	}
	exe := func(path string, err error) func() (string, error) {
		return func() (string, error) { return path, err }
	}
	noEnv := func(string) string { return "" }
	scope := procscope.New("turn")
	defer scope.Close(context.Background(), time.Second)

	if got := claudeCodeShellPrefixEnv(nil, noEnv, exe("/opt/tars/bin/tars", nil)); got != nil {
		t.Fatalf("nil scope: %v", got)
	}
	userPrefix := func(k string) string {
		if k == claudeCodeShellPrefixKey {
			return "/opt/audit/log.sh"
		}
		return ""
	}
	if got := claudeCodeShellPrefixEnv(scope, userPrefix, exe("/opt/tars/bin/tars", nil)); got != nil {
		t.Fatalf("the server's own prefix was replaced: %v", got)
	}
	for _, bad := range []string{"", "tars", "bin/tars"} {
		if got := claudeCodeShellPrefixEnv(scope, noEnv, exe(bad, nil)); got != nil {
			t.Fatalf("executable %q: %v", bad, got)
		}
	}
	if got := claudeCodeShellPrefixEnv(scope, noEnv, exe("", errors.New("gone"))); got != nil {
		t.Fatalf("executable error: %v", got)
	}
	// The binary's path goes into the script quoted, whatever it holds.
	got := claudeCodeShellPrefixEnv(scope, noEnv, exe("/opt/my tars/it's/tars", nil))
	path, _ := envValue(got, claudeCodeShellPrefixKey)
	script, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("prefix %q (env %v): %v", path, got, err)
	}
	if want := "#!/bin/sh\nexec '/opt/my tars/it'\\''s/tars' 'claude-hook' 'shell' \"$@\"\n"; string(script) != want {
		t.Fatalf("script = %q, want %q", script, want)
	}
	if _, ok := envValue(got, procscope.SockEnvKey); !ok {
		t.Fatalf("no join socket in %v", got)
	}
	closed := procscope.New("turn")
	closed.Close(context.Background(), time.Second)
	if got := claudeCodeShellPrefixEnv(closed, noEnv, exe("/opt/tars/bin/tars", nil)); got != nil {
		t.Fatalf("closed scope: %v", got)
	}
}

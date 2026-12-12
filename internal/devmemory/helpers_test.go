package devmemory

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestMain keeps the whole package away from the developer's real home,
// Claude Code and Codex folders and git configuration, whatever a test
// forgets.
func TestMain(m *testing.M) {
	root, err := os.MkdirTemp("", "devmemory-test-")
	if err != nil {
		panic(err)
	}
	for key, value := range map[string]string{
		"HOME":                filepath.Join(root, "home"),
		"USERPROFILE":         filepath.Join(root, "home"), // os.UserHomeDir on Windows
		"XDG_CONFIG_HOME":     filepath.Join(root, "xdg"),
		"CLAUDE_CONFIG_DIR":   filepath.Join(root, "claude"),
		"CODEX_HOME":          filepath.Join(root, "codex"),
		"GIT_CONFIG_GLOBAL":   filepath.Join(root, "gitconfig"),
		"GIT_CONFIG_NOSYSTEM": "1",
	} {
		_ = os.Setenv(key, value)
	}
	for _, key := range os.Environ() {
		name, _, _ := strings.Cut(key, "=")
		if strings.HasPrefix(name, "GIT_CONFIG_") && name != "GIT_CONFIG_GLOBAL" && name != "GIT_CONFIG_NOSYSTEM" {
			_ = os.Unsetenv(name)
		}
	}
	code := m.Run()
	_ = os.RemoveAll(root)
	os.Exit(code)
}

// fixture is one test's isolated world: a home, Claude Code and Codex
// folders, a TARS workspace and a folder standing in for the temp dirs.
type fixture struct {
	root      string
	claudeDir string // CLAUDE_CONFIG_DIR/projects
	codexDir  string // CODEX_HOME/sessions
	workspace string
	tmp       string
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	root := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	f := fixture{
		root:      root,
		claudeDir: filepath.Join(root, "claude", "projects"),
		codexDir:  filepath.Join(root, "codex", "sessions"),
		workspace: filepath.Join(root, "workspace"),
		tmp:       filepath.Join(root, "tmp"),
	}
	gitconfig := filepath.Join(root, "gitconfig")
	if err := os.WriteFile(gitconfig, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", filepath.Join(root, "home"))
	// os.UserHomeDir reads USERPROFILE on Windows, HOME elsewhere.
	t.Setenv("USERPROFILE", filepath.Join(root, "home"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "xdg"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(root, "claude"))
	t.Setenv("CODEX_HOME", filepath.Join(root, "codex"))
	t.Setenv("GIT_CONFIG_GLOBAL", gitconfig)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, dir := range []string{f.claudeDir, f.codexDir, f.workspace, f.tmp} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

// dir makes a folder under the fixture root.
func (f fixture) dir(t *testing.T, parts ...string) string {
	t.Helper()
	p := filepath.Join(append([]string{f.root}, parts...)...)
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// gitRepo makes a git repository under the fixture root.
func (f fixture) gitRepo(t *testing.T, name string) string {
	t.Helper()
	dir := f.dir(t, "repos", name)
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	return dir
}

func (f fixture) options(targets ...string) Options {
	return Options{
		Workspace:    f.workspace,
		ClaudeDir:    f.claudeDir,
		CodexDir:     f.codexDir,
		ClaudeCode:   true,
		Codex:        true,
		Targets:      targets,
		BackfillDays: 14,
		TempDirs:     []string{f.tmp},
		TopLevel:     fixedTopLevel(targets...),
		Now:          func() time.Time { return testNow },
	}
}

// fixedTopLevel treats each repo as a repository and anything under it as
// inside it; everything else is outside git.
func fixedTopLevel(repos ...string) TopLevelFunc {
	return func(dir string) (string, bool) {
		for _, r := range repos {
			if under(filepath.Clean(dir), r) {
				return r, true
			}
		}
		return "", false
	}
}

var testNow = time.Date(2026, 12, 12, 3, 0, 0, 0, time.UTC)

func jsonLine(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func writeLog(t *testing.T, path string, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	body := ""
	for _, l := range lines {
		body += l + "\n"
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func appendLog(t *testing.T, path string, lines ...string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	for _, l := range lines {
		if _, err := f.WriteString(l + "\n"); err != nil {
			t.Fatal(err)
		}
	}
}

// claudeLines builds a Claude Code session: users user messages, each
// answered with assistant text, and one failing Bash call.
type claudeOpts struct {
	id         string
	cwd        string
	entrypoint string
	sidechain  bool
	at         time.Time
	users      int
}

func claudeLines(t *testing.T, o claudeOpts) []string {
	t.Helper()
	if o.entrypoint == "" {
		o.entrypoint = "cli"
	}
	if o.at.IsZero() {
		o.at = testNow.Add(-time.Hour)
	}
	line := func(typ string, at time.Time, message any) string {
		return jsonLine(t, map[string]any{
			"type": typ, "sessionId": o.id, "cwd": o.cwd, "gitBranch": "feat/x",
			"entrypoint": o.entrypoint, "isSidechain": o.sidechain,
			"timestamp": at.Format(time.RFC3339Nano), "message": message,
			"uuid": "u", "version": "2.1.300", // fields nobody reads
		})
	}
	var out []string
	for i := 0; i < o.users; i++ {
		at := o.at.Add(time.Duration(i) * time.Minute)
		out = append(out, line("user", at, map[string]any{"role": "user", "content": "please do step " + string(rune('A'+i))}))
		out = append(out, line("assistant", at, map[string]any{"role": "assistant", "content": []any{
			map[string]any{"type": "text", "text": "working on step " + string(rune('A'+i))},
			map[string]any{"type": "tool_use", "id": "call-" + string(rune('a'+i)), "name": "Bash", "input": map[string]any{"command": "make test"}},
		}}))
		out = append(out, line("user", at, map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "tool_result", "tool_use_id": "call-" + string(rune('a'+i)), "content": "FAIL step", "is_error": true},
		}}))
	}
	return out
}

func codexLines(t *testing.T, cwd, originator string, at time.Time, users int) []string {
	t.Helper()
	line := func(typ string, payload any) string {
		return jsonLine(t, map[string]any{"timestamp": at.Format(time.RFC3339Nano), "type": typ, "payload": payload})
	}
	out := []string{line("session_meta", map[string]any{
		"id": "codex-1", "cwd": cwd, "originator": originator, "cli_version": "0.147.0",
		"git": map[string]any{"branch": "main"},
	})}
	out = append(out, line("response_item", map[string]any{"type": "message", "role": "user", "content": []any{
		map[string]any{"type": "input_text", "text": "<environment_context>cwd</environment_context>"},
	}}))
	for i := 0; i < users; i++ {
		out = append(out,
			line("response_item", map[string]any{"type": "message", "role": "user", "content": []any{map[string]any{"type": "input_text", "text": "fix bug " + string(rune('A'+i))}}}),
			line("event_msg", map[string]any{"type": "user_message", "message": "duplicate"}),
			line("response_item", map[string]any{"type": "function_call", "name": "shell", "arguments": "{}", "call_id": "c" + string(rune('a'+i))}),
			line("response_item", map[string]any{"type": "function_call_output", "call_id": "c" + string(rune('a'+i)), "output": `{"output":"boom","metadata":{"exit_code":1}}`}),
			line("response_item", map[string]any{"type": "message", "role": "assistant", "content": []any{map[string]any{"type": "output_text", "text": "fixed " + string(rune('A'+i))}}}),
		)
	}
	return out
}

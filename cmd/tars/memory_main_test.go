package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/devmemory"
)

// devMemoryCLIFixture isolates HOME, Claude Code, Codex and git, makes one
// target repository with a Claude Code and a Codex session in it, and a
// config that names the repository.
type devMemoryCLIFixture struct {
	root, config, workspace, repo string
}

const devMemoryPhrase = "please refactor the zebra-parser module"

func newDevMemoryCLIFixture(t *testing.T) devMemoryCLIFixture {
	t.Helper()
	root := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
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
	tmp := filepath.Join(root, "tmp")
	prev := devMemoryTempDirs
	devMemoryTempDirs = func() []string { return []string{tmp} }
	t.Cleanup(func() { devMemoryTempDirs = prev })

	repo := filepath.Join(root, "repos", "app")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	workspace := filepath.Join(root, "workspace")
	cfgPath := filepath.Join(root, "config.yaml")
	body := "workspace_dir: " + workspace + "\ndev_memory:\n  repos:\n    - " + repo + "\n"
	if err := os.WriteFile(cfgPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339Nano)
	var claude []string
	for i := 0; i < 4; i++ {
		claude = append(claude,
			mustJSON(t, map[string]any{"type": "user", "sessionId": "s1", "cwd": repo, "entrypoint": "cli", "timestamp": now, "message": map[string]any{"role": "user", "content": devMemoryPhrase}}),
			mustJSON(t, map[string]any{"type": "assistant", "sessionId": "s1", "cwd": repo, "entrypoint": "cli", "timestamp": now, "message": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": "done: " + devMemoryPhrase}}}}),
		)
	}
	writeLines(t, filepath.Join(root, "claude", "projects", "app", "s1.jsonl"), claude...)
	// One session TARS ran and one too short.
	writeLines(t, filepath.Join(root, "claude", "projects", "app", "s2.jsonl"),
		mustJSON(t, map[string]any{"type": "user", "sessionId": "s2", "cwd": repo, "entrypoint": "sdk-cli", "timestamp": now, "message": map[string]any{"role": "user", "content": devMemoryPhrase}}))
	writeLines(t, filepath.Join(root, "claude", "projects", "app", "s3.jsonl"),
		mustJSON(t, map[string]any{"type": "user", "sessionId": "s3", "cwd": repo, "entrypoint": "cli", "timestamp": now, "message": map[string]any{"role": "user", "content": devMemoryPhrase}}))
	writeLines(t, filepath.Join(root, "codex", "sessions", "2026", "x.jsonl"), "not json")
	return devMemoryCLIFixture{root: root, config: cfgPath, workspace: workspace, repo: repo}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func writeLines(t *testing.T, path string, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func runMemory(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out strings.Builder
	cmd := newRootCommand(strings.NewReader(""), &out, io.Discard)
	cmd.SetArgs(append([]string{"memory"}, args...))
	err := cmd.Execute()
	return out.String(), err
}

func TestMemoryDevScanDryRun(t *testing.T) {
	f := newDevMemoryCLIFixture(t)
	out, err := runMemory(t, "dev", "scan", "--dry-run", "--config", f.config)
	if err != nil {
		t.Fatalf("scan: %v\n%s", err, out)
	}
	if strings.Contains(out, "zebra-parser") {
		t.Fatalf("message text printed:\n%s", out)
	}
	for _, want := range []string{
		"Development memory: off — dry run",
		"Target repositories: 1",
		"claude_code: 3 files, 1 sessions",
		"tars_run 1, not_target 0, too_short 1, too_old 0, unreadable 0",
		"codex: 1 files, 0 sessions",
		"unreadable 1",
		f.repo + "  claude_code  1 sessions",
		"no_session_meta",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if _, err := os.Stat(devmemory.CursorsPath(f.workspace)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dry run wrote positions: %v", err)
	}

	out, err = runMemory(t, "dev", "scan", "--dry-run", "--json", "--config", f.config)
	if err != nil {
		t.Fatalf("scan --json: %v", err)
	}
	if strings.Contains(out, "zebra-parser") {
		t.Fatalf("message text in JSON:\n%s", out)
	}
	var got struct {
		Enabled bool `json:"enabled"`
		DryRun  bool `json:"dry_run"`
		Sources []struct {
			Tool     string         `json:"tool"`
			Sessions int            `json:"sessions"`
			Chars    int            `json:"chars"`
			Skipped  map[string]int `json:"skipped"`
		} `json:"sources"`
		Repos []struct {
			Repo string `json:"repo"`
		} `json:"repos"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("json: %v\n%s", err, out)
	}
	if got.Enabled || !got.DryRun || len(got.Sources) != 2 || got.Sources[0].Sessions != 1 || got.Sources[0].Chars == 0 || got.Sources[0].Skipped["tars_run"] != 1 || len(got.Repos) != 1 {
		t.Fatalf("json = %+v", got)
	}
}

func TestMemoryDevScanNeedsDryRun(t *testing.T) {
	f := newDevMemoryCLIFixture(t)
	if _, err := runMemory(t, "dev", "scan", "--config", f.config); err == nil || !strings.Contains(err.Error(), "--dry-run") {
		t.Fatalf("err = %v", err)
	}
}

func TestMemoryDevScanSourceOff(t *testing.T) {
	f := newDevMemoryCLIFixture(t)
	body := "workspace_dir: " + f.workspace + "\ndev_memory:\n  sources:\n    codex: false\n"
	if err := os.WriteFile(f.config, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := runMemory(t, "dev", "scan", "--dry-run", "--config", f.config)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "codex: off") || !strings.Contains(out, "Target repositories: 0") || !strings.Contains(out, "not_target 2, too_short 0") {
		t.Fatalf("out:\n%s", out)
	}
}

func TestMemoryDevScanGemini(t *testing.T) {
	f := newDevMemoryCLIFixture(t)
	// Off by default: the dry run says nothing about it.
	out, err := runMemory(t, "dev", "scan", "--dry-run", "--config", f.config)
	if err != nil || strings.Contains(out, "gemini") {
		t.Fatalf("off: %v\n%s", err, out)
	}
	// On: one synthetic chat file started at the repository's top level.
	at := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339Nano)
	var messages []any
	for i := 0; i < 4; i++ {
		messages = append(messages,
			map[string]any{"id": "m", "timestamp": at, "type": "user", "content": devMemoryPhrase},
			map[string]any{"id": "m", "timestamp": at, "type": "gemini", "content": "done: " + devMemoryPhrase},
		)
	}
	chat := filepath.Join(f.root, "home", ".gemini", "tmp", "p", "chats", "session-1.json")
	if err := os.MkdirAll(filepath.Dir(chat), 0o755); err != nil {
		t.Fatal(err)
	}
	body := mustJSON(t, map[string]any{"sessionId": "g1", "projectHash": devmemory.ProjectHash(f.repo), "startTime": at, "lastUpdated": at, "messages": messages})
	if err := os.WriteFile(chat, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := "workspace_dir: " + f.workspace + "\ndev_memory:\n  sources:\n    gemini: true\n  repos:\n    - " + f.repo + "\n"
	if err := os.WriteFile(f.config, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err = runMemory(t, "dev", "scan", "--dry-run", "--config", f.config)
	if err != nil || !strings.Contains(out, "gemini: 1 files, 1 sessions") || !strings.Contains(out, f.repo+"  gemini  1 sessions") {
		t.Fatalf("on: %v\n%s", err, out)
	}
	out, err = runMemory(t, "dev", "status", "--config", f.config)
	if err != nil || !strings.Contains(out, "gemini       on  ") {
		t.Fatalf("status: %v\n%s", err, out)
	}
}

func TestMemoryDevStatus(t *testing.T) {
	f := newDevMemoryCLIFixture(t)
	if err := devmemory.SaveCursors(f.workspace, map[string]devmemory.Cursor{"/a.jsonl": {Path: "/a.jsonl"}, "/b.jsonl": {Path: "/b.jsonl"}}); err != nil {
		t.Fatal(err)
	}
	out, err := runMemory(t, "dev", "status", "--config", f.config)
	if err != nil {
		t.Fatalf("status: %v\n%s", err, out)
	}
	for _, want := range []string{
		"Development memory: off",
		"claude_code  on  " + filepath.Join(f.root, "claude", "projects"),
		"codex        on  " + filepath.Join(f.root, "codex", "sessions"),
		"gemini       off  " + filepath.Join(f.root, "home", ".gemini", "tmp"),
		"Backfill: 14 days",
		"Target repositories: 1\n  " + f.repo,
		"Read positions: 2 files",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if err := os.WriteFile(f.config, []byte("workspace_dir: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runMemory(t, "dev", "status", "--config", f.config); err == nil {
		t.Fatal("a broken config gave no error")
	}
}

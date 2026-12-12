package tarsserver

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/devmemory"
	"github.com/devlikebear/tars/internal/session"
	"github.com/devlikebear/tars/pkg/llm"
	"github.com/rs/zerolog"
)

// devMemoryFakeClient answers every extraction with no notes (or fails,
// when fail is set) and counts the calls. It never reaches a model.
type devMemoryFakeClient struct {
	calls int
	fail  bool
}

func (c *devMemoryFakeClient) Ask(context.Context, string) (string, error) { return "", nil }

func (c *devMemoryFakeClient) Chat(context.Context, []llm.ChatMessage, llm.ChatOptions) (llm.ChatResponse, error) {
	c.calls++
	if c.fail {
		return llm.ChatResponse{}, errors.New("model unavailable")
	}
	return llm.ChatResponse{Message: llm.ChatMessage{Content: `{"notes":[]}`}}, nil
}

// writeDevMemorySession writes one Claude Code session of four user
// messages in repo to path.
func writeDevMemorySession(t *testing.T, path, id, repo string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-time.Hour)
	var body []byte
	for i := 0; i < 4; i++ {
		for _, role := range []string{"user", "assistant"} {
			line, _ := json.Marshal(map[string]any{
				"type": role, "sessionId": id, "cwd": repo, "entrypoint": "cli",
				"timestamp": at.Add(time.Duration(i) * time.Minute).Format(time.RFC3339Nano),
				"message":   map[string]any{"role": role, "content": role + " message " + string(rune('A'+i))},
			})
			body = append(append(body, line...), '\n')
		}
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
}

// devMemoryFakeRouter hands out one client per tier and records which
// role or tier was asked for.
type devMemoryFakeRouter struct {
	clients map[llm.Tier]llm.Client
	role    llm.Tier
	asked   []string
}

func (r *devMemoryFakeRouter) ClientFor(role llm.Role) (llm.Client, llm.TierResolution, error) {
	r.asked = append(r.asked, "role:"+string(role))
	return r.clients[r.role], llm.TierResolution{Tier: r.role, Role: role}, nil
}

func (r *devMemoryFakeRouter) ClientForTier(tier llm.Tier) (llm.Client, llm.TierResolution, error) {
	r.asked = append(r.asked, "tier:"+string(tier))
	c, ok := r.clients[tier]
	if !ok {
		return nil, llm.TierResolution{}, errors.New("no tier")
	}
	return c, llm.TierResolution{Tier: tier}, nil
}

func (r *devMemoryFakeRouter) DefaultTier() llm.Tier         { return llm.TierStandard }
func (r *devMemoryFakeRouter) TierForRole(llm.Role) llm.Tier { return r.role }

func devMemoryLLMConfig(lightKind, lightBase, chatKind, chatBase string) config.Config {
	return config.Config{LLMConfig: config.LLMConfig{
		LLMDefaultTier:  "standard",
		LLMRoleDefaults: map[string]string{"dev_memory": "light"},
		LLMProviders: map[string]config.LLMProviderSettings{
			"light": {Kind: lightKind, BaseURL: lightBase, APIKey: "k"},
			"chat":  {Kind: chatKind, BaseURL: chatBase, APIKey: "k"},
		},
		LLMTiers: map[string]config.LLMTierBinding{
			"heavy":    {Provider: "chat", Model: "m"},
			"standard": {Provider: "chat", Model: "m"},
			"light":    {Provider: "light", Model: "m"},
		},
	}}
}

func TestDevMemoryModelsSameVendor(t *testing.T) {
	light, chat := &devMemoryFakeClient{}, &devMemoryFakeClient{}
	router := &devMemoryFakeRouter{clients: map[llm.Tier]llm.Client{llm.TierLight: light, llm.TierStandard: chat}, role: llm.TierLight}

	// Claude Code matches the role tier; Codex falls back to the chat tier.
	models := devMemoryModels(devMemoryLLMConfig("anthropic", "", "openai", ""), router)
	if m := models[devmemory.ToolClaudeCode]; m.Client != light || m.Candidate.Source != devmemory.CandidateRole {
		t.Fatalf("claude code = %+v", m)
	}
	if m := models[devmemory.ToolCodex]; m.Client != chat || m.Candidate.Source != devmemory.CandidateChat || m.Candidate.Tier != "standard" {
		t.Fatalf("codex = %+v", m)
	}
	if !reflect.DeepEqual(router.asked, []string{"role:dev_memory", "tier:standard"}) {
		t.Fatalf("asked = %v", router.asked)
	}

	// No same-vendor model: an openai server at a custom address and
	// codex-cli (no decision-only call) match nothing.
	models = devMemoryModels(devMemoryLLMConfig("openai", "http://127.0.0.1:9/v1", "codex-cli", ""), router)
	if len(models) != 0 {
		t.Fatalf("models = %+v", models)
	}
	// Gemini CLI sessions go only to gemini or gemini-native; antigravity-cli
	// cannot make a decision-only call.
	if _, ok := devMemoryModels(devMemoryLLMConfig("anthropic", "", "openai", ""), router)[devmemory.ToolGemini]; ok {
		t.Fatal("gemini got a model with no Google tier")
	}
	models = devMemoryModels(devMemoryLLMConfig("antigravity-cli", "", "gemini-native", ""), router)
	if m := models[devmemory.ToolGemini]; m.Client != chat || m.Candidate.Kind != "gemini-native" || len(models) != 1 {
		t.Fatalf("gemini = %+v", models)
	}
	if got := devMemoryModels(devMemoryLLMConfig("anthropic", "", "openai", ""), nil); len(got) != 0 {
		t.Fatalf("nil router = %+v", got)
	}
}

func TestReflectionRegistersDevMemoryOnlyWhenOn(t *testing.T) {
	cfg := config.Config{}
	cfg.ReflectionEnabled = true
	in := reflectionSetupInputs{Config: cfg, WorkspaceDir: t.TempDir(), SessionStore: session.NewStore(t.TempDir()), Logger: zerolog.Nop()}
	off := buildReflectionRuntime(in).Runtime.JobNames()
	if !reflect.DeepEqual(off, []string{"memory", "kb_cleanup"}) {
		t.Fatalf("jobs off = %v", off)
	}
	in.Config.DevMemoryEnabled = true
	on := buildReflectionRuntime(in).Runtime.JobNames()
	if !reflect.DeepEqual(on, append(off, "dev_memory")) {
		t.Fatalf("jobs on = %v", on)
	}
}

func TestRunDevMemory(t *testing.T) {
	isolateGitEnv(t)
	root := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	// Sessions under the temporary folders are TARS's own, and the fake
	// repository lives under the test's temp dir (under /tmp on Linux):
	// stand in a folder of its own for the temp list.
	prevTemps := devMemoryTempDirs
	devMemoryTempDirs = func() []string { return []string{filepath.Join(root, "tmp")} }
	t.Cleanup(func() { devMemoryTempDirs = prevTemps })
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(root, "claude"))
	t.Setenv("CODEX_HOME", filepath.Join(root, "codex"))
	repo := filepath.Join(root, "repos", "app")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	projects := filepath.Join(root, "claude", "projects", "p")
	writeDevMemorySession(t, filepath.Join(projects, "s.jsonl"), "s", repo)

	cfg := devMemoryLLMConfig("claude-code-cli", "", "openai", "")
	cfg.WorkspaceDir = filepath.Join(root, "workspace")
	cfg.DevMemoryClaudeCode = true
	cfg.DevMemoryCodex = true
	cfg.DevMemoryRepos = []string{repo}
	cfg.DevMemoryBackfillDays = 14
	cfg.DevMemoryDailyCalls = 40

	if _, err := RunDevMemoryOnce(context.Background(), cfg); !errors.Is(err, devmemory.ErrDisabled) {
		t.Fatalf("off err = %v", err)
	}
	cfg.DevMemoryEnabled = true
	light := &devMemoryFakeClient{}
	router := &devMemoryFakeRouter{clients: map[llm.Tier]llm.Client{llm.TierLight: light}, role: llm.TierLight}
	rec, err := runDevMemoryWith(context.Background(), cfg, router)
	if err != nil || rec.Calls != 1 || light.calls != 1 || rec.Trigger != "manual" {
		t.Fatalf("record = %+v err = %v calls = %d", rec, err, light.calls)
	}
	nightly := devMemoryNightly(cfg, router)
	if rec, err = nightly(context.Background(), time.Now().Add(time.Hour)); err != nil || rec.Calls != 0 || rec.Trigger != "nightly" {
		t.Fatalf("nightly = %+v err = %v", rec, err)
	}

	// Run by hand outside the sleep window (no deadline) with a failing
	// model: it stops at the first backoff instead of waiting, and is
	// recorded as a reflection run, not a nightly one.
	writeDevMemorySession(t, filepath.Join(projects, "t.jsonl"), "t", repo)
	writeDevMemorySession(t, filepath.Join(projects, "u.jsonl"), "u", repo)
	light.fail = true
	done := make(chan struct{})
	go func() {
		defer close(done)
		rec, err = nightly(context.Background(), time.Time{})
	}()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("a run with no deadline waited out a backoff")
	}
	if err != nil || rec.Calls != 1 || rec.FailedCalls != 1 || rec.Stopped != devmemory.StopBackoff || rec.Trigger != "reflection" {
		t.Fatalf("manual reflection run = %+v err = %v", rec, err)
	}
}

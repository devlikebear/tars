package tarsserver

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/llmengine"
	"github.com/devlikebear/tars/pkg/llm"
	"github.com/rs/zerolog"
)

// engineTestConfig registers four subscriptions: Claude Code on the
// tiers, two Codex models and an Antigravity engine nobody verified.
func engineTestConfig() config.Config {
	return config.Config{LLMConfig: config.LLMConfig{
		LLMProviders: map[string]config.LLMProviderSettings{
			"claude": {Kind: "claude-code-cli"},
			"codex":  {Kind: "codex-cli"},
			"agy":    {Kind: "antigravity-cli"},
			"api":    {Kind: "anthropic", APIKey: "k"},
		},
		LLMTiers: map[string]config.LLMTierBinding{
			"heavy":    {Provider: "claude", Model: "opus"},
			"standard": {Provider: "claude", Model: "sonnet"},
			"light":    {Provider: "claude", Model: "haiku"},
		},
		LLMDefaultTier: "standard",
		LLMEngines: []config.LLMEngineBinding{
			{LLMTierBinding: config.LLMTierBinding{Provider: "codex", Model: "gpt-5.5"}, Label: "Codex"},
			{LLMTierBinding: config.LLMTierBinding{Provider: "codex", Model: "gpt-5.5-mini"}},
			{LLMTierBinding: config.LLMTierBinding{Provider: "agy", Model: "gemini-3"}},
			{LLMTierBinding: config.LLMTierBinding{Provider: "api", Model: "claude-opus-5-5"}},
		},
	}}
}

// testEngineRegistry is the registry of engineTestConfig with fake
// clients: each engine answers with its own ref.
func testEngineRegistry(t *testing.T) *llmengine.Registry {
	t.Helper()
	reg, errs := llmengine.FromConfig(engineTestConfig(), llmengine.Options{
		NewClient: func(e config.ResolvedLLMEngine) (llm.Client, error) {
			return &llm.FakeClient{Label: e.Ref}, nil
		},
		Installed: func(string) bool { return true },
	})
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	return reg
}

func TestFocusEnginesListsEnginesAndDefaults(t *testing.T) {
	f := newWorktreeFixture(t)
	d := newFocusDriver(zerolog.Nop())
	t.Cleanup(func() { d.Close(context.Background()) })
	d.sessions = f.store
	d.engineReg = testEngineRegistry(t)
	d.engineDefaults = focusEngineDefaults{Dev: "codex:gpt-5.5", Chat: "codex:gone"}
	h := newFocusPipelineHandler(f.store, f.c, d, zerolog.Nop())

	rec := focusRequest(t, h, http.MethodGet, "/v1/focus/engines", "", false)
	if rec.Code != http.StatusOK {
		t.Fatalf("engines: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Engines  []llmengine.Engine `json:"engines"`
		Defaults focusEngineDefaults
		Problems map[string]string `json:"default_problems"`
	}
	decodeInto(t, rec, &out)
	if len(out.Engines) != 7 || out.Engines[0].Ref != "claude:opus" || out.Engines[0].Tiers[0] != "heavy" {
		t.Fatalf("engines = %+v", out.Engines)
	}
	if out.Defaults.Dev != "codex:gpt-5.5" || out.Problems["chat"] != "unknown" || out.Problems["dev"] != "" {
		t.Fatalf("defaults %+v problems %+v", out.Defaults, out.Problems)
	}

	// No registry: an empty list, never null.
	plain := newFocusPipelineHandler(f.store, f.c, nil, zerolog.Nop())
	rec = focusRequest(t, plain, http.MethodGet, "/v1/focus/engines", "", false)
	if rec.Code != http.StatusOK || rec.Body.String() == "" || !strings.Contains(rec.Body.String(), `"engines":[]`) {
		t.Fatalf("no registry: %d %s", rec.Code, rec.Body.String())
	}
}

func TestResolveChatClientForEngineNeverSubstitutes(t *testing.T) {
	deps := chatHandlerDeps{tooling: chatToolingOptions{Engines: testEngineRegistry(t)}}
	_, res, err := deps.resolveChatClientForEngine("codex:gpt-5.5-mini")
	if err != nil || res.EngineRef != "codex:gpt-5.5-mini" || res.Model != "gpt-5.5-mini" || res.Provider != "codex-cli" {
		t.Fatalf("resolution %+v err %v", res, err)
	}
	if _, _, err := deps.resolveChatClientForEngine("codex:gone"); !errors.Is(err, llmengine.ErrUnknownEngine) {
		t.Fatalf("gone ref: %v", err)
	}
	if _, _, err := deps.resolveChatClientForEngine("agy:gemini-3"); !errors.Is(err, llmengine.ErrEngineUnavailable) {
		t.Fatalf("unverified: %v", err)
	}
	if _, _, err := (chatHandlerDeps{}).resolveChatClientForEngine("claude:opus"); !errors.Is(err, llmengine.ErrUnknownEngine) {
		t.Fatalf("no registry: %v", err)
	}
}

func TestBuildEngineRegistryLeavesOutBadEntries(t *testing.T) {
	cfg := engineTestConfig()
	cfg.LLMEngines = append(cfg.LLMEngines, config.LLMEngineBinding{LLMTierBinding: config.LLMTierBinding{Provider: "nope", Model: "x"}})
	reg := buildEngineRegistry(cfg, nil, zerolog.Nop())
	if len(reg.List()) != 7 {
		t.Fatalf("engines = %+v", reg.List())
	}
	if _, ok := reg.Get("nope:x"); ok {
		t.Fatal("a bad entry was registered")
	}
	// The real factory makes a tracked client for an API engine.
	_, res, err := reg.ClientForEngine("api:claude-opus-5-5")
	if err != nil || res.EngineRef != "api:claude-opus-5-5" || res.Tier != "" {
		t.Fatalf("api engine: %+v %v", res, err)
	}
}

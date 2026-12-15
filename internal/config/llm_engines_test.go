package config

import (
	"os"
	"path/filepath"
	"testing"
)

func engineTestConfig() *Config {
	return &Config{LLMConfig: LLMConfig{
		LLMProviders: map[string]LLMProviderSettings{
			"claude": {Kind: "claude-code-cli"},
			"codex":  {Kind: "codex-cli"},
		},
		LLMTiers: map[string]LLMTierBinding{
			"heavy":    {Provider: "claude", Model: "opus"},
			"standard": {Provider: "claude", Model: "sonnet"},
			"light":    {Provider: "claude", Model: "sonnet"},
		},
		LLMDefaultTier: "standard",
	}}
}

func TestResolveLLMEnginesFromTiersAndEntries(t *testing.T) {
	cfg := engineTestConfig()
	cfg.LLMEngines = []LLMEngineBinding{
		{LLMTierBinding: LLMTierBinding{Provider: "codex", Model: "gpt-5.5", ReasoningEffort: "high"}, Label: "Codex"},
		{LLMTierBinding: LLMTierBinding{Provider: "claude", Model: "opus", ReasoningEffort: "low"}, Label: "Opus low"},
		{LLMTierBinding: LLMTierBinding{Provider: "codex", Model: "gpt-5.5-mini"}},
		{LLMTierBinding: LLMTierBinding{Provider: "missing", Model: "x"}},
	}
	engines, errs := ResolveLLMEngines(cfg)
	if len(errs) != 1 {
		t.Fatalf("errs = %v, want the one unknown alias", errs)
	}
	var refs []string
	for _, e := range engines {
		refs = append(refs, e.Ref)
	}
	want := []string{"claude:opus", "claude:sonnet", "codex:gpt-5.5", "codex:gpt-5.5-mini"}
	if len(refs) != len(want) {
		t.Fatalf("refs = %v, want %v", refs, want)
	}
	for i := range want {
		if refs[i] != want[i] {
			t.Fatalf("refs = %v, want %v", refs, want)
		}
	}
	if got := engines[1].Tiers; len(got) != 2 || got[0] != "standard" || got[1] != "light" {
		t.Fatalf("sonnet tiers = %v", got)
	}
	// An entry on a tier's provider and model takes its knobs and label.
	if engines[0].ReasoningEffort != "low" || engines[0].Label != "Opus low" || engines[0].Tiers[0] != "heavy" || engines[0].Tier != "heavy" {
		t.Fatalf("opus = %+v", engines[0])
	}
	if engines[2].Kind != "codex-cli" || engines[2].Tier != "" || engines[2].Label != "Codex" {
		t.Fatalf("codex = %+v", engines[2])
	}
}

func TestResolveLLMEnginesKeepsGoodTiersWhenOneFails(t *testing.T) {
	cfg := engineTestConfig()
	cfg.LLMTiers["light"] = LLMTierBinding{Provider: "nope", Model: "m"}
	engines, errs := ResolveLLMEngines(cfg)
	if len(errs) != 1 || len(engines) != 2 {
		t.Fatalf("engines = %d, errs = %v", len(engines), errs)
	}
}

func TestParseLLMEnginesJSONDropsIncompleteEntries(t *testing.T) {
	got := parseLLMEnginesJSON(`[{"provider":" codex ","model":"gpt","label":" C "},{"provider":"codex"},{"model":"x"}]`, nil)
	if len(got) != 1 || got[0].Provider != "codex" || got[0].Label != "C" {
		t.Fatalf("got %+v", got)
	}
	keep := []LLMEngineBinding{{Label: "keep"}}
	if got := parseLLMEnginesJSON(`not json`, keep); len(got) != 1 || got[0].Label != "keep" {
		t.Fatalf("broken JSON = %+v", got)
	}
	if got := parseLLMEnginesJSON(`[]`, keep); len(got) != 0 {
		t.Fatalf("empty list = %+v", got)
	}
}

func TestLoadReadsEnginesAndRoleDefaults(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tars.config.yaml")
	body := `llm:
  providers:
    codex:
      kind: codex-cli
  engines:
    - provider: codex
      model: gpt-5.5
      label: Codex
focus:
  engine_defaults:
    dev: "codex:gpt-5.5"
    chat: ""
`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.LLMEngines) != 1 || cfg.LLMEngines[0].Model != "gpt-5.5" || cfg.LLMEngines[0].Label != "Codex" {
		t.Fatalf("engines = %+v", cfg.LLMEngines)
	}
	if cfg.FocusEngineDev != "codex:gpt-5.5" || cfg.FocusEngineChat != "" {
		t.Fatalf("defaults = %q %q", cfg.FocusEngineDev, cfg.FocusEngineChat)
	}
}

func TestLoadReadsTheLimitHandoff(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tars.config.yaml")
	body := `focus:
  limit_handoff:
    enabled: true
    order: ["codex:gpt-5.5", "claude:sonnet"]
`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.FocusLimitHandoff || len(cfg.FocusLimitHandoffOrder) != 2 || cfg.FocusLimitHandoffOrder[0] != "codex:gpt-5.5" {
		t.Fatalf("limit handoff = %v %v", cfg.FocusLimitHandoff, cfg.FocusLimitHandoffOrder)
	}
	if def := Default(); def.FocusLimitHandoff {
		t.Fatal("on by default")
	}
}

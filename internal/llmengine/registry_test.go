package llmengine

import (
	"errors"
	"testing"

	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/pkg/llm"
)

func testConfig() config.Config {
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

type fakeFactory struct{ made []string }

func (f *fakeFactory) make(e config.ResolvedLLMEngine) (llm.Client, error) {
	f.made = append(f.made, e.Ref)
	return &llm.FakeClient{}, nil
}

func TestRegistryListsEveryEngineWithMoreThanThreeSubscriptions(t *testing.T) {
	r, errs := FromConfig(testConfig(), Options{Installed: func(kind string) bool { return kind != "codex-cli" || true }})
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	list := r.List()
	if len(list) != 7 {
		t.Fatalf("engines = %d, want 7", len(list))
	}
	if r.RefForTier("heavy") != "claude:opus" || r.RefForTier("nope") != "" {
		t.Fatalf("tier refs: %q %q", r.RefForTier("heavy"), r.RefForTier("nope"))
	}
	codex, ok := r.Get("codex:gpt-5.5")
	if !ok || codex.Vendor != VendorOpenAI || !codex.Selectable || codex.Label != "Codex" || len(codex.Tiers) != 0 {
		t.Fatalf("codex = %+v", codex)
	}
	agy, _ := r.Get("agy:gemini-3")
	if agy.Selectable || agy.Reason != ReasonUnverified || agy.Vendor != VendorGoogle {
		t.Fatalf("agy = %+v", agy)
	}
	api, _ := r.Get("api:claude-opus-5-5")
	if !api.Selectable || api.Vendor != VendorAnthropic {
		t.Fatalf("api = %+v", api)
	}
}

func TestRegistryDistinguishesModelsOfOneConnection(t *testing.T) {
	f := &fakeFactory{}
	r, _ := FromConfig(testConfig(), Options{NewClient: f.make})
	_, a, err := r.ClientForEngine("codex:gpt-5.5")
	if err != nil {
		t.Fatal(err)
	}
	_, b, err := r.ClientForEngine("codex:gpt-5.5-mini")
	if err != nil {
		t.Fatal(err)
	}
	if a.Model != "gpt-5.5" || b.Model != "gpt-5.5-mini" || a.EngineRef == b.EngineRef || a.Source != "engine" {
		t.Fatalf("resolutions %+v %+v", a, b)
	}
	if _, _, err := r.ClientForEngine("codex:gpt-5.5"); err != nil || len(f.made) != 2 {
		t.Fatalf("clients made = %v, err %v", f.made, err)
	}
}

func TestRegistryNeverSubstitutesAnEngine(t *testing.T) {
	f := &fakeFactory{}
	r, _ := FromConfig(testConfig(), Options{NewClient: f.make, Installed: func(kind string) bool { return kind != "codex-cli" }})
	if _, _, err := r.ClientForEngine("codex:gone"); !errors.Is(err, ErrUnknownEngine) {
		t.Fatalf("unknown ref err = %v", err)
	}
	if _, _, err := r.ClientForEngine("codex:gpt-5.5"); !errors.Is(err, ErrEngineUnavailable) {
		t.Fatalf("missing CLI err = %v", err)
	}
	if e, _ := r.Get("codex:gpt-5.5"); e.Reason != ReasonMissing {
		t.Fatalf("reason = %q", e.Reason)
	}
	if _, _, err := r.ClientForEngine("agy:gemini-3"); !errors.Is(err, ErrEngineUnavailable) {
		t.Fatalf("unverified err = %v", err)
	}
	if len(f.made) != 0 {
		t.Fatalf("made clients %v", f.made)
	}
}

func TestRegistryWithOnlyTiers(t *testing.T) {
	cfg := testConfig()
	cfg.LLMEngines = nil
	r, _ := FromConfig(cfg, Options{})
	if len(r.List()) != 3 {
		t.Fatalf("list = %+v", r.List())
	}
	var nilReg *Registry
	if nilReg.List() != nil || nilReg.RefForTier("heavy") != "" {
		t.Fatal("nil registry")
	}
	if _, ok := nilReg.Get("x"); ok {
		t.Fatal("nil registry get")
	}
}

func TestVendorOf(t *testing.T) {
	for kind, want := range map[string]string{
		"claude-code-cli": VendorAnthropic, "anthropic": VendorAnthropic, "codex-cli": VendorOpenAI,
		"openai": VendorOpenAI, "openai-codex": VendorOpenAI, "gemini-native": VendorGoogle, "x": VendorOther,
	} {
		if got := VendorOf(kind); got != want {
			t.Errorf("VendorOf(%q) = %q, want %q", kind, got, want)
		}
	}
}

func TestRegistryClientErrors(t *testing.T) {
	r, _ := FromConfig(testConfig(), Options{})
	if _, _, err := r.ClientForEngine("claude:opus"); !errors.Is(err, ErrEngineUnavailable) {
		t.Fatalf("no factory: %v", err)
	}
	boom := errors.New("boom")
	r, _ = FromConfig(testConfig(), Options{NewClient: func(config.ResolvedLLMEngine) (llm.Client, error) { return nil, boom }})
	if _, _, err := r.ClientForEngine("claude:opus"); !errors.Is(err, boom) {
		t.Fatalf("factory error: %v", err)
	}
	if New([]config.ResolvedLLMEngine{{Ref: ""}, {Ref: "a"}, {Ref: "a"}}, Options{}).List()[0].Ref != "a" {
		t.Fatal("dedupe")
	}
}

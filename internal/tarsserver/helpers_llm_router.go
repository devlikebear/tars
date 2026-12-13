package tarsserver

import (
	"fmt"

	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/llm"
	"github.com/devlikebear/tars/internal/llmengine"
	"github.com/devlikebear/tars/internal/usage"
	pkgllm "github.com/devlikebear/tars/pkg/llm"
	"github.com/rs/zerolog"
)

// buildLLMRouter constructs a 3-tier llm.Router from the resolved config.
// Each tier gets its own llm.Client (may be identical when the operator
// has not overridden the tier-specific fields, which matches legacy
// behavior). All clients are wrapped with usage.TrackedClient so that
// metering remains accurate per (provider, model) and tier.
//
// The provider pool schema (cfg.LLMProviders + cfg.LLMTiers) is read
// through config.ResolveAllLLMTiers, which merges pool + binding into a
// flat ResolvedLLMTier per tier.
//
// The caller is responsible for calling router.Close() on shutdown.
func buildLLMRouter(cfg config.Config, tracker *usage.Tracker) (llm.Router, error) {
	resolved, err := config.ResolveAllLLMTiers(&cfg)
	if err != nil {
		return nil, fmt.Errorf("resolve llm tiers: %w", err)
	}

	tiers := make(map[llm.Tier]llm.TierEntry, len(resolved))
	for _, r := range resolved {
		tier, err := llm.ParseTier(r.Tier)
		if err != nil {
			return nil, fmt.Errorf("tier %q: %w", r.Tier, err)
		}
		tracked, err := newTrackedLLMClient(cfg, r, tracker, tier)
		if err != nil {
			return nil, fmt.Errorf("tier %s: %w", r.Tier, err)
		}
		tiers[tier] = llm.TierEntry{
			Client:         tracked,
			Provider:       r.Kind,
			Model:          r.Model,
			ContextWindow:  r.ContextWindow,
			MaxTokens:      r.MaxTokens,
			ThinkingBudget: r.ThinkingBudget,
		}
	}

	defaultTier, err := llm.ParseTier(cfg.LLMDefaultTier)
	if err != nil {
		return nil, fmt.Errorf("invalid llm_default_tier %q: %w", cfg.LLMDefaultTier, err)
	}
	if _, ok := tiers[defaultTier]; !ok {
		return nil, fmt.Errorf("llm_default_tier %q is not present in llm_tiers", defaultTier)
	}

	roleDefaults := make(map[llm.Role]llm.Tier, len(cfg.LLMRoleDefaults))
	for name, tierName := range cfg.LLMRoleDefaults {
		role, ok := llm.ParseRole(name)
		if !ok {
			continue
		}
		tier, err := llm.ParseTier(tierName)
		if err != nil {
			continue
		}
		roleDefaults[role] = tier
	}

	router, err := llm.NewRouter(llm.RouterConfig{
		Tiers:        tiers,
		DefaultTier:  defaultTier,
		RoleDefaults: roleDefaults,
	})
	if err != nil {
		return nil, fmt.Errorf("build llm router: %w", err)
	}
	return router, nil
}

// newTrackedLLMClient makes the provider client of one resolved binding,
// wrapped to record usage under its kind and model (and tier, "" for an
// engine no tier is bound to).
func newTrackedLLMClient(cfg config.Config, r config.ResolvedLLMTier, tracker *usage.Tracker, tier llm.Tier) (*usage.TrackedClient, error) {
	client, err := llm.NewProvider(llm.ProviderOptions{
		Provider:        r.Kind,
		AuthMode:        r.AuthMode,
		OAuthProvider:   r.OAuthProvider,
		BaseURL:         r.BaseURL,
		WorkDir:         cfg.WorkspaceDir,
		Model:           r.Model,
		APIKey:          r.APIKey,
		ReasoningEffort: r.ReasoningEffort,
		ThinkingBudget:  r.ThinkingBudget,
		ServiceTier:     r.ServiceTier,
		MaxTokens:       r.MaxTokens,
		BetaFeatures:    r.BetaFeatures,

		ClaudeCodeInheritMCP:   cfg.ClaudeCodeCLIInheritMCP,
		ClaudeCodeFileEditHook: claudeCodeFileEditHook(cfg.ClaudeCodeCLIFileEditHook),
	})
	if err != nil {
		return nil, err
	}
	return usage.NewTrackedClient(client, tracker, r.Kind, r.Model, tier), nil
}

// buildEngineRegistry is the server's registered engines (focus v3 phase
// 1): the tiers' bindings and llm_engines, each client made on first use.
// An entry that does not resolve is logged and left out; it never stops
// the server, which the tiers alone decide.
func buildEngineRegistry(cfg config.Config, tracker *usage.Tracker, logger zerolog.Logger) *llmengine.Registry {
	reg, errs := llmengine.FromConfig(cfg, llmengine.Options{
		NewClient: func(e config.ResolvedLLMEngine) (pkgllm.Client, error) {
			return newTrackedLLMClient(cfg, e.ResolvedLLMTier, tracker, llm.Tier(e.Tier))
		},
		Installed: func(kind string) bool { return findProviderCLI(kind) == nil },
	})
	for _, err := range errs {
		logger.Warn().Err(err).Msg("llm engine left out")
	}
	return reg
}

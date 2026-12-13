package config

import (
	"fmt"
	"slices"
	"strings"
)

// ResolvedLLMEngine is one registered engine (focus v3 phase 1): a
// provider alias and a model, with the binding's knobs, addressed by Ref.
// Every tier binding is one; llm_engines adds more.
type ResolvedLLMEngine struct {
	ResolvedLLMTier
	// Ref is the engine's reference (LLMEngineRef). Clients treat it as
	// opaque: they get it from the server and send it back.
	Ref   string
	Label string
	// Tiers are the tiers bound to this engine, in canonical order.
	Tiers []string
}

// LLMEngineRef is the reference of the engine on provider alias with
// model. It names only what the server registered: a ref is never parsed
// back into an alias or a model.
func LLMEngineRef(alias, model string) string {
	return strings.TrimSpace(alias) + ":" + strings.TrimSpace(model)
}

// ResolveLLMEngines lists every registered engine: the tiers' first, in
// canonical order (heavy, standard, light, then other tiers by name), then
// llm_engines in its order, each ref once. An llm_engines entry's knobs and
// label win over a tier bound to the same provider and model. A tier or
// entry that does not resolve is left out and reported in errs, so one bad
// entry never takes the rest away.
func ResolveLLMEngines(cfg *Config) (engines []ResolvedLLMEngine, errs []error) {
	if cfg == nil {
		return nil, []error{fmt.Errorf("resolve llm engines: nil config")}
	}
	index := map[string]int{}
	for _, tier := range canonicalTierNames(cfg.LLMTiers) {
		r, err := ResolveLLMTier(cfg, tier)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		ref := LLMEngineRef(r.ProviderAlias, r.Model)
		if i, ok := index[ref]; ok {
			engines[i].Tiers = append(engines[i].Tiers, r.Tier)
			continue
		}
		index[ref] = len(engines)
		engines = append(engines, ResolvedLLMEngine{ResolvedLLMTier: r, Ref: ref, Tiers: []string{r.Tier}})
	}
	for i, e := range cfg.LLMEngines {
		r, err := resolveLLMBinding(cfg, fmt.Sprintf("llm_engines[%d]", i), e.LLMTierBinding)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		ref := LLMEngineRef(r.ProviderAlias, r.Model)
		if j, ok := index[ref]; ok {
			tiers := engines[j].Tiers
			r.Tier = engines[j].Tier
			engines[j] = ResolvedLLMEngine{ResolvedLLMTier: r, Ref: ref, Label: e.Label, Tiers: tiers}
			continue
		}
		r.Tier = ""
		index[ref] = len(engines)
		engines = append(engines, ResolvedLLMEngine{ResolvedLLMTier: r, Ref: ref, Label: e.Label})
	}
	return engines, errs
}

// canonicalTierNames orders tier names heavy, standard, light, then the
// rest by name.
func canonicalTierNames(tiers map[string]LLMTierBinding) []string {
	known := []string{"heavy", "standard", "light"}
	out := make([]string, 0, len(tiers))
	for _, name := range known {
		if _, ok := tiers[name]; ok {
			out = append(out, name)
		}
	}
	rest := make([]string, 0, len(tiers))
	for name := range tiers {
		if !slices.Contains(known, name) {
			rest = append(rest, name)
		}
	}
	slices.Sort(rest)
	return append(out, rest...)
}

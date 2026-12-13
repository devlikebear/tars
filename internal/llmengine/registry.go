// Package llmengine keeps the engines a server registered — a provider
// connection and a model each, addressed by an opaque engine ref — and
// makes their clients when a task asks for one by ref (focus v3 phase 1).
//
// It sits next to the tier Router, never in its place: Auto (role → tier)
// keeps going through the Router, and a fourth subscription is registered
// here, not as a fourth tier. A ref names only what the configuration
// registered: there is no way in to a token, a command or a URL, and a ref
// that is no longer registered is an error, never a quiet substitute.
package llmengine

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/llmdefaults"
	"github.com/devlikebear/tars/pkg/llm"
)

// Vendors: the company a kind's requests go to. A switch between engines
// of different vendors sends the task's description and code to another
// company, which the person confirms first.
const (
	VendorAnthropic = "anthropic"
	VendorOpenAI    = "openai"
	VendorGoogle    = "google"
	VendorOther     = "other"
)

// Reasons an engine cannot be chosen.
const (
	// ReasonUnverified: a kind TARS has not verified for moving a task to
	// (docs/plans focus v3 phase 0: unverified engines stay unselectable).
	ReasonUnverified = "unverified"
	// ReasonMissing: its CLI is not installed where the provider looks.
	ReasonMissing = "missing"
)

var (
	// ErrUnknownEngine: the ref is not registered (any more).
	ErrUnknownEngine = errors.New("engine is not registered")
	// ErrEngineUnavailable: registered but cannot be chosen now.
	ErrEngineUnavailable = errors.New("engine is not available")
)

// VendorOf is the company kind's requests go to.
func VendorOf(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case llmdefaults.ProviderAnthropic, "claude-code-cli":
		return VendorAnthropic
	case "openai", "openai-codex", llmdefaults.ProviderCodexCLI:
		return VendorOpenAI
	case "gemini", "gemini-native", "antigravity-cli":
		return VendorGoogle
	}
	return VendorOther
}

// unverifiedKinds are the kinds a task is not moved to until their
// login, billing, cancel, permission and limit behaviour is checked.
var unverifiedKinds = map[string]bool{"antigravity-cli": true}

// Engine is one registered engine as callers see it: never its credentials.
type Engine struct {
	Ref    string `json:"ref"`
	Label  string `json:"label,omitempty"`
	Alias  string `json:"provider"`
	Kind   string `json:"kind"`
	Vendor string `json:"vendor"`
	Model  string `json:"model"`
	// Tiers are the tiers bound to it ("" when none: an llm_engines entry).
	Tiers []string `json:"tiers,omitempty"`
	// ContextWindow and MaxTokens are its sizing; 0 is unknown.
	ContextWindow int `json:"context_window,omitempty"`
	MaxTokens     int `json:"max_tokens,omitempty"`
	// Selectable says a task can be moved to it now; Reason says why not.
	Selectable bool   `json:"selectable"`
	Reason     string `json:"reason,omitempty"`
}

// Options are what the registry needs from the server.
type Options struct {
	// NewClient makes an engine's client (tracked for usage). Required for
	// ClientForEngine.
	NewClient func(config.ResolvedLLMEngine) (llm.Client, error)
	// Installed reports whether a CLI kind's binary is found; nil finds all.
	Installed func(kind string) bool
}

// Registry is the server's registered engines. Safe for concurrent use.
type Registry struct {
	engines []config.ResolvedLLMEngine
	byRef   map[string]int
	opts    Options

	mu      sync.Mutex
	clients map[string]llm.Client
}

var _ llm.EngineResolver = (*Registry)(nil)

// New builds a registry from the resolved engines (config.ResolveLLMEngines).
func New(engines []config.ResolvedLLMEngine, opts Options) *Registry {
	r := &Registry{byRef: map[string]int{}, opts: opts, clients: map[string]llm.Client{}}
	for _, e := range engines {
		if _, dup := r.byRef[e.Ref]; dup || strings.TrimSpace(e.Ref) == "" {
			continue
		}
		r.byRef[e.Ref] = len(r.engines)
		r.engines = append(r.engines, e)
	}
	return r
}

// FromConfig builds the registry of cfg; errs are the bindings that did
// not resolve and were left out.
func FromConfig(cfg config.Config, opts Options) (*Registry, []error) {
	engines, errs := config.ResolveLLMEngines(&cfg)
	return New(engines, opts), errs
}

// List is every registered engine, tiers' first.
func (r *Registry) List() []Engine {
	if r == nil {
		return nil
	}
	out := make([]Engine, 0, len(r.engines))
	for _, e := range r.engines {
		out = append(out, r.view(e))
	}
	return out
}

// Get is the engine ref names.
func (r *Registry) Get(ref string) (Engine, bool) {
	if r == nil {
		return Engine{}, false
	}
	i, ok := r.byRef[strings.TrimSpace(ref)]
	if !ok {
		return Engine{}, false
	}
	return r.view(r.engines[i]), true
}

// Check is the engine ref names when a task can be moved to it now:
// ErrUnknownEngine when it is not registered, ErrEngineUnavailable (with
// the reason) when it cannot be chosen.
func (r *Registry) Check(ref string) (Engine, error) {
	e, ok := r.Get(ref)
	if !ok {
		return Engine{}, fmt.Errorf("%w: %q", ErrUnknownEngine, strings.TrimSpace(ref))
	}
	if !e.Selectable {
		return e, fmt.Errorf("%w: %q (%s)", ErrEngineUnavailable, e.Ref, e.Reason)
	}
	return e, nil
}

// RefForTier is the ref of the engine tier is bound to, "" when tier is
// not configured (or did not resolve).
func (r *Registry) RefForTier(tier string) string {
	if r == nil {
		return ""
	}
	tier = strings.ToLower(strings.TrimSpace(tier))
	for _, e := range r.engines {
		for _, t := range e.Tiers {
			if t == tier {
				return e.Ref
			}
		}
	}
	return ""
}

// ClientForEngine is the client of the engine ref names, made once. An
// unregistered ref is ErrUnknownEngine; a registered one that cannot run
// now is ErrEngineUnavailable — never another engine's client.
func (r *Registry) ClientForEngine(ref string) (llm.Client, llm.TierResolution, error) {
	e, err := r.Check(ref)
	if err != nil {
		return nil, llm.TierResolution{}, err
	}
	resolved := r.engines[r.byRef[e.Ref]]
	resolution := llm.TierResolution{
		Tier:           llm.Tier(resolved.Tier),
		Provider:       resolved.Kind,
		Model:          resolved.Model,
		Source:         "engine",
		ContextWindow:  resolved.ContextWindow,
		MaxTokens:      resolved.MaxTokens,
		ThinkingBudget: resolved.ThinkingBudget,
		EngineRef:      e.Ref,
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if c, ok := r.clients[e.Ref]; ok {
		return c, resolution, nil
	}
	if r.opts.NewClient == nil {
		return nil, llm.TierResolution{}, fmt.Errorf("%w: %q (no client factory)", ErrEngineUnavailable, e.Ref)
	}
	c, err := r.opts.NewClient(resolved)
	if err != nil {
		return nil, llm.TierResolution{}, fmt.Errorf("engine %q: %w", e.Ref, err)
	}
	r.clients[e.Ref] = c
	return c, resolution, nil
}

func (r *Registry) view(e config.ResolvedLLMEngine) Engine {
	v := Engine{
		Ref: e.Ref, Label: e.Label, Alias: e.ProviderAlias, Kind: e.Kind, Vendor: VendorOf(e.Kind), Model: e.Model,
		Tiers: append([]string(nil), e.Tiers...), ContextWindow: e.ContextWindow, MaxTokens: e.MaxTokens, Selectable: true,
	}
	switch {
	case unverifiedKinds[e.Kind]:
		v.Selectable, v.Reason = false, ReasonUnverified
	case isCLIKind(e.Kind) && r.opts.Installed != nil && !r.opts.Installed(e.Kind):
		v.Selectable, v.Reason = false, ReasonMissing
	}
	return v
}

// isCLIKind reports a kind that runs a local CLI.
func isCLIKind(kind string) bool {
	switch kind {
	case "claude-code-cli", llmdefaults.ProviderCodexCLI, "antigravity-cli":
		return true
	}
	return false
}

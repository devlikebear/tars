package tarsserver

import (
	"context"
	"slices"
	"strings"

	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/llmdefaults"
	"github.com/devlikebear/tars/internal/session"
	"github.com/devlikebear/tars/pkg/llm"
)

// The engine switch's server side (focuspipeline/engine_switch.go,
// docs/decisions/focus-first-autonomy.md D4). The pipeline decides whether
// a goal-mode step calls for it; the server picks the engine, records the
// switch, and runs the stage's next turns in a private conversation of
// purpose engine on that engine's tier, until the stage passes.
//
// Which engine: focus.second_engine names a tier, "off" never switches,
// and empty (the default) picks a codex-cli tier when the Codex CLI is
// installed and signed in, else the session's own engine in a new
// conversation — on the heavy tier when the session runs on another one of
// the same engine. No model is asked.

// focusSecondEngineOff turns the engine switch off in focus.second_engine.
const focusSecondEngineOff = "off"

// focusEngineSetup is what the driver knows to pick a second engine.
type focusEngineSetup struct {
	// optIn is focus.second_engine as configured.
	optIn string
	// chatTier is the tier a session without a pin runs on.
	chatTier string
	// tiers maps every configured tier to its provider kind.
	tiers map[string]string
	// codex reports the Codex CLI's state; nil reads it as missing.
	codex func(ctx context.Context) llm.CodexCLIState
}

// newFocusEngineSetup reads the engine switch's setup from cfg.
func newFocusEngineSetup(cfg config.Config) *focusEngineSetup {
	setup := &focusEngineSetup{optIn: strings.TrimSpace(cfg.FocusSecondEngine), tiers: map[string]string{}}
	setup.chatTier = strings.TrimSpace(cfg.LLMRoleDefaults[string(llm.RoleChatMain)])
	if setup.chatTier == "" {
		setup.chatTier = strings.TrimSpace(cfg.LLMDefaultTier)
	}
	for name := range cfg.LLMTiers {
		if resolved, err := config.ResolveLLMTier(&cfg, name); err == nil {
			setup.tiers[name] = resolved.Kind
		}
	}
	setup.codex = func(ctx context.Context) llm.CodexCLIState { return llm.ProbeCodexCLI(ctx, nil) }
	return setup
}

// pipelineOptIn is the SecondEngine a new pipeline with critical stops
// carries: "" when the switch is off.
func (s *focusEngineSetup) pipelineOptIn() string {
	if s == nil {
		return ""
	}
	switch strings.ToLower(s.optIn) {
	case focusSecondEngineOff:
		return ""
	case "", focuspipeline.SecondEngineAuto:
		return focuspipeline.SecondEngineAuto
	}
	return s.optIn
}

// pickSecondEngine is the engine p switches to from the session's tier
// (its pin, else the chat tier): ok is false when none can be used (an
// unknown tier, nothing configured). codexReady is read only when needed.
func pickSecondEngine(optIn, sessionTier string, tiers map[string]string, codexReady func() bool) (focuspipeline.EngineSwitch, bool) {
	fromKind, known := tiers[sessionTier]
	if !known {
		return focuspipeline.EngineSwitch{}, false
	}
	sw := focuspipeline.EngineSwitch{From: fromKind, FromTier: sessionTier}
	to := ""
	if optIn != focuspipeline.SecondEngineAuto {
		if _, ok := tiers[optIn]; !ok {
			return focuspipeline.EngineSwitch{}, false
		}
		to = optIn
	} else {
		names := make([]string, 0, len(tiers))
		for name := range tiers {
			names = append(names, name)
		}
		slices.Sort(names)
		if fromKind != llmdefaults.ProviderCodexCLI && codexReady != nil {
			for _, name := range names {
				if tiers[name] == llmdefaults.ProviderCodexCLI && codexReady() {
					to = name
					break
				}
			}
		}
		if to == "" {
			// The same engine, fresh: on its heavy tier when the session is
			// on another of that engine's tiers.
			to = sessionTier
			if kind, ok := tiers[llm.TierHeavy.String()]; ok && kind == fromKind {
				to = llm.TierHeavy.String()
			}
		}
	}
	sw.To, sw.ToTier = tiers[to], to
	sw.Fresh = sw.To == sw.From
	return sw, true
}

// switchEngine records the switch the step on p called for (trigger is its
// reason), when an engine can be picked. ok is false when none could, and
// goal mode goes on as it would have without the opt-in.
func (d *focusDriver) switchEngine(sessionID string, p focuspipeline.Pipeline, trigger string) bool {
	setup := d.engines
	if setup == nil {
		return false
	}
	sessionTier := setup.chatTier
	if sess, err := d.sessions.Get(sessionID); err == nil {
		if pin := sessionTierPin(sess, nil).String(); pin != "" {
			sessionTier = pin
		}
	}
	ctx := d.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	sw, ok := pickSecondEngine(p.SecondEngine, sessionTier, setup.tiers, func() bool {
		return setup.codex != nil && setup.codex(ctx).Ready()
	})
	log := d.logger.With().Str("session_id", sessionID).Logger()
	if !ok {
		log.Warn().Str("second_engine", p.SecondEngine).Str("tier", sessionTier).Msg("focus goal: no second engine to switch to")
		return false
	}
	sw.Reason = trigger
	switched := false
	if _, _, err := focusStoreFor(d.sessions).Update(sessionID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		if p.EngineSwitched != nil {
			return p, nil
		}
		switched = true
		return focuspipeline.SwitchEngine(p, sw, d.now()), nil
	}); err != nil || !switched {
		if err != nil {
			log.Warn().Err(err).Msg("focus goal: record the engine switch")
		}
		return false
	}
	log.Info().Str("reason", trigger).Str("from", sw.From).Str("to", sw.To).Str("to_tier", sw.ToTier).Bool("fresh", sw.Fresh).Msg("focus goal: switched engines")
	d.auditGoal(sessionID, "engine_switched", map[string]any{
		"reason": trigger, "from": sw.From, "from_tier": sw.FromTier, "to": sw.To, "to_tier": sw.ToTier, "fresh": sw.Fresh,
	})
	return true
}

// focusEngineTurnContext is ctx for a turn of p's second engine: its own
// private conversation, made the first time.
func focusEngineTurnContext(ctx context.Context, store *session.Store, p focuspipeline.Pipeline) (context.Context, error) {
	conv, err := focusPrivateConversation(store, p.SessionID, session.PrivateEngine, "", true)
	if err != nil {
		return ctx, errBotConversation
	}
	conv.engine = true
	return withBotConversation(ctx, conv), nil
}

// focusEngineHandoff is what the second engine's first turn in its
// conversation is told (focuspipeline.EngineHandoff); "" for any other turn.
func focusEngineHandoff(conv *botConversation, store *session.Store, sessionID string, firstTurn bool) string {
	if conv == nil || !conv.engine || !firstTurn {
		return ""
	}
	p, ok, err := readTurnPipeline(store, sessionID)
	if err != nil || !ok {
		return ""
	}
	return focuspipeline.EngineHandoff(p)
}

// engineConversation reports whether sess is p's second engine
// conversation and the engine still works on p.
func engineConversation(store *session.Store, sess session.Session, sessionID string) bool {
	if sess.OwnerSessionID != sessionID || sess.PrivatePurpose != session.PrivateEngine {
		return false
	}
	p, ok, err := readTurnPipeline(store, sessionID)
	return err == nil && ok && p.EngineActive()
}

package tarsserver

import (
	"context"
	"strings"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/devlikebear/tars/pkg/session"
)

// The limit handoff (focus v3 phase 2, focuspipeline/limit_handoff.go):
// when an Auto task in goal mode with critical stops hits its
// subscription's usage limit, the goal watcher hands it once to another
// subscription instead of waiting for the reset — only when the owner
// turned it on (focus.limit_handoff.enabled, off by default) and only to a
// company a person already sent this project's work to (the engine
// panel's consent, focus_engine_consent.go). Anything that stands in the
// way leaves the existing wait in place and says why on the task. Nothing
// here asks a model.

// focusLimitHandoff is the owner's setting.
type focusLimitHandoff struct {
	Enabled bool
	// Order is the engine refs to try, in order; empty is the registry's.
	Order []string
}

// focusSubscriptionKinds bill through a signed-in subscription. An API key
// bills on its own, so it is never a limit handoff's target.
var focusSubscriptionKinds = map[string]bool{"claude-code-cli": true, "codex-cli": true}

// limitHandoff hands sessionID's task, stopped on a usage limit, to the
// next subscription when it may; true when it did (the next tick sees the
// retried turn). Otherwise it records why the task waits and returns false.
func (d *focusDriver) limitHandoff(sessionID string, p focuspipeline.Pipeline) bool {
	if !d.limitCfg.Enabled || d.engineReg == nil || d.sessions == nil {
		return false
	}
	log := d.logger.With().Str("session_id", sessionID).Logger()
	from := d.taskEngineRef(p)
	block := focuspipeline.LimitHandoffBlock(p, d.limitHandoffFacts(sessionID, p))
	to := ""
	if block == "" {
		fromKind := ""
		if e, ok := d.engineReg.Get(from); ok {
			fromKind = e.Kind
		}
		if to = focuspipeline.PickLimitEngine(d.limitCandidates(sessionID, p), fromKind); to == "" {
			block = focuspipeline.LimitHandoffNoEngine
		}
	}
	store := focusStoreFor(d.sessions)
	if block != "" {
		if block != focuspipeline.LimitHandoffNotLimit && p.GoalMode.LimitNote != block {
			if _, _, err := store.Update(sessionID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
				return focuspipeline.SetLimitNote(p, block), nil
			}); err == nil {
				log.Info().Str("reason", block).Msg("focus goal: the usage limit is waited out, not handed over")
				d.auditGoal(sessionID, "limit_handoff_skipped", map[string]any{"reason": block})
			}
		}
		return false
	}
	facts := d.handoffFacts(d.ctx, sessionID, p)
	next, _, err := store.Update(sessionID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		return focuspipeline.HandOverOnLimit(p, from, to, facts, d.now())
	})
	if err != nil {
		log.Debug().Err(err).Msg("focus goal: limit handoff not applied")
		return false
	}
	gen := next.EngineGen()
	log.Info().Str("from_ref", from).Str("to_ref", to).Int("gen", gen).Msg("focus goal: handed the task to another subscription at its usage limit")
	d.auditGoal(sessionID, "engine_limit_handoff", map[string]any{"from_ref": from, "to_ref": to, "gen": gen})
	// The retry is the new engine's first turn. A person who answered the
	// gate first already sent it; the engine is switched either way.
	step := focuspipeline.GoalStep{Kind: focuspipeline.GoalGate, Gate: focuspipeline.GateBlocked, Action: focuspipeline.GateRetry}
	if i := openGateCardID(next); i != "" {
		step.CardID = i
	}
	req := focusGateRequest{Action: step.Action, CardID: step.CardID, By: focuspipeline.AnswerGoal}
	if _, _, _, err := focusApplyGate(d.ctx, d.sessions, d, d.logger, d.now, sessionID, step.Gate, req, serverauth.RoleAdmin); err != nil {
		log.Debug().Err(err).Msg("focus goal: the gate was answered first")
		return true
	}
	if _, _, err := store.Update(sessionID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		return focuspipeline.GoalApplied(p, step, d.now()), nil
	}); err != nil {
		log.Warn().Err(err).Msg("focus goal: record step")
	}
	return true
}

// openGateCardID is the open gate's card, "" for none.
func openGateCardID(p focuspipeline.Pipeline) string {
	for i := len(p.Cards) - 1; i >= 0; i-- {
		c := p.Cards[i]
		if c.Kind == focuspipeline.CardGate && c.State != focuspipeline.CardDecided {
			return c.ID
		}
	}
	return ""
}

// limitHandoffFacts reads what stands in a handoff's way.
func (d *focusDriver) limitHandoffFacts(sessionID string, p focuspipeline.Pipeline) focuspipeline.LimitHandoffFacts {
	var f focuspipeline.LimitHandoffFacts
	if sess, err := d.sessions.Get(sessionID); err == nil && strings.TrimSpace(sess.TierPin) != "" {
		f.Pinned = true
	}
	f.Running = d.goalBusy(sessionID)
	ids := map[string]bool{sessionID: true}
	if p.QASessionID != "" {
		ids[p.QASessionID] = true
	}
	if d.activity != nil {
		for _, a := range d.activity.snapshot().Pending {
			if ids[a.SessionID] {
				f.Approval = true
			}
		}
		for _, q := range d.activity.queuedApprovals() {
			if ids[q.SessionID] {
				f.Approval = true
			}
		}
	}
	f.Unconfirmed = lastTurnLeftToolUnconfirmed(d.sessions.TranscriptPath(sessionID))
	return f
}

// lastTurnLeftToolUnconfirmed reports a tool call of the last turn whose
// result never came back: what it did is not known.
func lastTurnLeftToolUnconfirmed(path string) bool {
	msgs, err := session.ReadMessages(path)
	if err != nil {
		return false
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		if m.Role == "user" {
			return false
		}
		if m.Role == "tool" && m.Content == providerToolInterruptedResult {
			return true
		}
	}
	return false
}

// limitCandidates are the engines a limit handoff could pick for p, in
// the owner's order (the registry's when none).
func (d *focusDriver) limitCandidates(sessionID string, p focuspipeline.Pipeline) []focuspipeline.LimitCandidate {
	refs := d.limitCfg.Order
	if len(refs) == 0 {
		for _, e := range d.engineReg.List() {
			refs = append(refs, e.Ref)
		}
	}
	vendor := d.taskVendor(p)
	consent := d.engineConsent()
	repo := d.consentRepo(d.ctx, sessionID)
	var out []focuspipeline.LimitCandidate
	seen := map[string]bool{}
	for _, ref := range refs {
		ref = strings.TrimSpace(ref)
		if ref == "" || seen[ref] {
			continue
		}
		seen[ref] = true
		e, ok := d.engineReg.Get(ref)
		if !ok {
			continue
		}
		_, err := d.engineReg.Check(ref)
		out = append(out, focuspipeline.LimitCandidate{
			Ref: e.Ref, Kind: e.Kind, Vendor: e.Vendor,
			Subscription: focusSubscriptionKinds[e.Kind],
			Ready:        err == nil && e.Selectable,
			Allowed:      e.Vendor == vendor || consent.Allowed(repo, e.Vendor),
		})
	}
	return out
}

// recordEngineConsent keeps a person's consent to send sessionID's project
// to vendor (the engine panel's confirmation).
func (d *focusDriver) recordEngineConsent(ctx context.Context, sessionID, vendor string) {
	if err := d.engineConsent().Allow(d.consentRepo(ctx, sessionID), vendor); err != nil {
		d.logger.Warn().Err(err).Str("session_id", sessionID).Msg("focus: record the engine consent")
	}
}

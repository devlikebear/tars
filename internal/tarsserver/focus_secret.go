package tarsserver

import (
	"context"
	"strings"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/focusprobe"
)

// Secrets on their way out, server side (focuspipeline/secret.go,
// focusprobe/secretscan.go, docs/decisions/focus-first-autonomy.md phase
// 1b, C2).
//
// Two places scan, both only on a pipeline in goal mode with critical
// stops: TARS's pre-push hook scans each push of a guarded turn
// (focus_irreversible.go turns the hook on) and leaves a mark this side
// reads after the turn; and goal mode scans the task's branch right before
// it approves the PR gate or the merge gate. A hit holds goal mode at C2
// instead: no model decides, and the stop names files and lines, never
// the value.
//
// It stops rather than only recording: a secret that reached a pull
// request is in the remote's history even after the branch is fixed, and
// "Not a secret" (kept per hit, for the rest of the task) makes a false
// positive cost one answer.

// gitleaksPath is the gitleaks binary scans use, "" for the fallback.
func (d *focusDriver) gitleaksPath() string {
	if d.findGitleaks != nil {
		return d.findGitleaks()
	}
	return focusprobe.FindGitleaks()
}

// secretPushRefused holds goal mode at C2 for a push the hook refused.
func (d *focusDriver) secretPushRefused(sessionID string, p focuspipeline.Pipeline, r focusprobe.PushMark) {
	d.holdGoal(sessionID, focuspipeline.SecretCritical(p, focuspipeline.SecretPushRefused, r.Ref, "", r.Hits))
}

// secretAtGate scans the task's branch before goal mode approves the PR or
// merge gate, and holds at C2 instead when it adds a secret not allowed.
// It reports whether it held.
func (d *focusDriver) secretAtGate(sessionID string, p focuspipeline.Pipeline, step focuspipeline.GoalStep) bool {
	if !p.CriticalStops || step.Kind != focuspipeline.GoalGate || step.Action != focuspipeline.GateApprove ||
		(step.Gate != focuspipeline.GatePR && step.Gate != focuspipeline.GateMerge) {
		return false
	}
	dir := d.sessionDir(sessionID)
	if dir == "" {
		return false
	}
	ctx := d.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	base := focusprobe.GateBase(ctx, dir)
	if base == "" {
		// No remote default branch to measure from: nothing can be pushed
		// there either. The hook still scans each push.
		return false
	}
	gitleaks := d.gitleaksPath()
	hits, err := focusprobe.ScanOutgoing(ctx, dir, base, "HEAD", gitleaks)
	if err != nil && gitleaks != "" {
		hits, err = focusprobe.ScanOutgoing(ctx, dir, base, "HEAD", "")
	}
	if err != nil {
		d.logger.Warn().Err(err).Str("session_id", sessionID).Msg("focus goal: secret scan before the gate did not run")
		// Nothing scanned is no reason to hold: the hook scans every push,
		// and the gate stays goal mode's as before.
		return false
	}
	if hits = focuspipeline.UnallowedSecrets(p, hits); len(hits) == 0 {
		return false
	}
	_, held := d.holdGoal(sessionID, focuspipeline.SecretCritical(p, focuspipeline.SecretAtGate, "", step.CardID, hits))
	return held
}

// secretAnswer applies "Remove it, go on" or "Not a secret" to a C2 stop.
// At a gate, "Remove it" asks for changes on that gate, which closes it and
// sends the turn; "Not a secret" only releases, and goal mode approves the
// gate on its next look. After a refused push either answer sends a turn
// saying what the person decided.
func (d *focusDriver) secretAnswer(ctx context.Context, id string, c focuspipeline.Critical, p focuspipeline.Pipeline, action, role, by string) (focuspipeline.Pipeline, focuspipeline.Action, error) {
	store := focusStoreFor(d.sessions)
	notSecret := action == focuspipeline.CriticalNotSecret
	act := focuspipeline.Action{Kind: focuspipeline.ActionNone}
	if notSecret {
		updated, _, err := store.Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
			return focuspipeline.AllowSecretsOf(p, c, d.now()), nil
		})
		if err != nil {
			return p, act, err
		}
		if err := focusprobe.WriteSecretsOK(d.pushMarksDir(id), updated.SecretsAllowed); err != nil {
			d.logger.Warn().Err(err).Str("session_id", id).Msg("focus: record allowed secrets for the hook")
		}
		p = updated
	}
	atGate := c.Reason == focuspipeline.SecretAtGate && (p.OpenGate == focuspipeline.GatePR || p.OpenGate == focuspipeline.GateMerge)
	if atGate && !notSecret {
		gate := focusGateRequest{Action: focuspipeline.GateRequestChanges, CardID: c.CardID, Note: focuspipeline.SecretGoOnPrompt(c, false), By: by}
		var err error
		if p, act, _, err = focusApplyGate(ctx, d.sessions, d, d.logger, d.now, id, p.OpenGate, gate, role); err != nil {
			return p, act, err
		}
	}
	if released, ok := d.releaseCritical(id, action); ok {
		p = released
	}
	if !atGate {
		act = focuspipeline.Action{Kind: focuspipeline.ActionSendTurn, Prompt: focuspipeline.SecretGoOnPrompt(c, notSecret)}
		d.start(id, act, role)
	}
	return p, act, nil
}

// secretStopTakes reports whether a C2 answer is one secretAnswer applies.
func secretStopTakes(c *focuspipeline.Critical, action string) bool {
	return c != nil && c.Kind == focuspipeline.CriticalSecret &&
		(strings.TrimSpace(action) == focuspipeline.CriticalRetry || action == focuspipeline.CriticalNotSecret)
}

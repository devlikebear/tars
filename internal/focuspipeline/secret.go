package focuspipeline

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// Secrets on their way out (C2, docs/decisions/focus-first-autonomy.md
// phase 1b). focusprobe.ScanOutgoing finds them in the lines a push or a
// pull request adds; this file holds what the pipeline records about them
// and how the stop reads. A hit names a file and a line, never the value.

// CriticalNotSecret is the answer "this is not a secret": the hits it
// stood on are allowed for the rest of the task and it goes on.
const CriticalNotSecret = "not_secret"

// Reasons a C2 stop is raised for.
const (
	// SecretPushRefused: TARS's pre-push hook refused a push that adds
	// what looks like a secret.
	SecretPushRefused = "secret_push"
	// SecretAtGate: goal mode was about to approve the PR or merge gate
	// on changes that add what looks like a secret.
	SecretAtGate = "secret_gate"
)

// SecretHitsMax is how many hits a stop keeps.
const SecretHitsMax = 10

// SecretHit is one place an outgoing change adds what looks like a
// secret: the file, the line in the new version, the rule that matched
// and a fingerprint (a hash, not the value) that "not a secret" allows.
type SecretHit struct {
	File        string `json:"file"`
	Line        int    `json:"line,omitempty"`
	Rule        string `json:"rule,omitempty"`
	Fingerprint string `json:"fingerprint"`
}

// String is the hit as the stop names it: file:line.
func (h SecretHit) String() string {
	if h.Line > 0 {
		return fmt.Sprintf("%s:%d", h.File, h.Line)
	}
	return h.File
}

// UnallowedSecrets drops the hits a person already said are not secrets.
func UnallowedSecrets(p Pipeline, hits []SecretHit) []SecretHit {
	var out []SecretHit
	for _, h := range hits {
		if h.Fingerprint == "" || !slices.Contains(p.SecretsAllowed, h.Fingerprint) {
			out = append(out, h)
		}
	}
	return out
}

// AllowSecrets records hits as not secrets for the rest of the task.
func AllowSecrets(p Pipeline, hits []SecretHit) Pipeline {
	next := p.clone()
	for _, h := range hits {
		if h.Fingerprint != "" && !slices.Contains(next.SecretsAllowed, h.Fingerprint) {
			next.SecretsAllowed = append(next.SecretsAllowed, h.Fingerprint)
		}
	}
	return next
}

// SecretCritical is the C2 stop for hits. command is the ref a refused
// push named; cardID the gate card goal mode was about to approve.
func SecretCritical(p Pipeline, reason, command, cardID string, hits []SecretHit) Critical {
	if len(hits) > SecretHitsMax {
		hits = hits[:SecretHitsMax]
	}
	c := Critical{
		Kind:    CriticalSecret,
		Reason:  reason,
		Actions: []string{CriticalRetry, CriticalNotSecret, CriticalStop},
		Command: command,
		CardID:  cardID,
		Hits:    append([]SecretHit(nil), hits...),
		Detail:  secretPlaces(hits),
	}
	if p.PR != nil {
		c.PR = p.PR.Number
	}
	return c
}

// secretPlaces is "a.go:12, b.go:3" for the stop's second line.
func secretPlaces(hits []SecretHit) string {
	places := make([]string, 0, len(hits))
	for _, h := range hits {
		places = append(places, h.String())
	}
	return strings.Join(places, ", ")
}

// SecretGoOnPrompt is the turn that tells the agent what the person
// decided about a C2 stop.
func SecretGoOnPrompt(c Critical, notSecret bool) string {
	places := secretPlaces(c.Hits)
	if notSecret {
		return "The developer looked at what the secret check flagged (" + places + ") and says it is not a secret. " +
			"Go on with the task where you were; push again if the push was refused."
	}
	return "The secret check flagged what looks like a secret in the changes going out (" + places + "). " +
		"Remove it from the files and from every commit not yet on the remote (rewrite the task's own branch if a commit already holds it; " +
		"use git push --force-with-lease for that branch only), read secrets from the environment or configuration instead, " +
		"then go on with the task. Do not print the value."
}

// AllowSecretsOf records the hits of c as not secrets.
func AllowSecretsOf(p Pipeline, c Critical, now time.Time) Pipeline {
	next := AllowSecrets(p, c.Hits)
	next.UpdatedAt = now.UTC()
	return next
}

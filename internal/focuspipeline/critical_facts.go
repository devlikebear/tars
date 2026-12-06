package focuspipeline

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"sort"
	"strings"
	"time"
)

// Confirming a critical stop from facts (C1, irreversible.go).
//
// Before an irreversible stop calls the person, the server re-reads the
// facts the stop stands on (did the remote's default branch move, did the
// refused push come from this session's checkout). When they show nothing
// irreversible happened, no stop is raised: a notice card says so and why.
// When they cannot be read, the stop is raised as before. Go decides, never
// a model.

// NoticeCriticalNotRaised is the title of the card that says a critical
// stop was checked against the facts and not raised.
const NoticeCriticalNotRaised = "critical stop not raised"

// Reasons a checked stop was not raised.
const (
	// NotRaisedDefaultUnmoved: the push named the default branch, and the
	// remote's head is the one it had when the turn started.
	NotRaisedDefaultUnmoved = "default_branch_unmoved"
	// NotRaisedForeignPush: the refused push came from another repository,
	// not the session's checkout or its remotes.
	NotRaisedForeignPush = "push_not_from_session"
)

const maxCriticalSeen = 30

// CriticalFingerprint is a stable short hash of a stop's reason and the
// facts it stands on.
func CriticalFingerprint(reason string, facts map[string]string) string {
	keys := make([]string, 0, len(facts))
	for k := range facts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	h := sha256.New()
	h.Write([]byte(reason))
	for _, k := range keys {
		h.Write([]byte("\x00" + k + "=" + facts[k]))
	}
	return hex.EncodeToString(h.Sum(nil)[:10])
}

// CriticalFactsSeen reports whether the stop for these facts was already
// answered.
func CriticalFactsSeen(p Pipeline, fingerprint string) bool {
	return fingerprint != "" && slices.Contains(p.CriticalSeen, fingerprint)
}

// MarkCriticalFactsSeen records that the stop for these facts was answered
// (raised, or checked and not raised). The list keeps the latest few.
func MarkCriticalFactsSeen(p Pipeline, fingerprint string) Pipeline {
	if fingerprint == "" || CriticalFactsSeen(p, fingerprint) {
		return p
	}
	next := p.clone()
	next.CriticalSeen = append(next.CriticalSeen, fingerprint)
	if over := len(next.CriticalSeen) - maxCriticalSeen; over > 0 {
		next.CriticalSeen = next.CriticalSeen[over:]
	}
	return next
}

// NoteCriticalNotRaised adds the `critical stop not raised` notice for a
// stop the facts did not bear out, once per fingerprint. facts are short
// strings (a branch, two commit ids); the command is clipped to its first
// line.
func NoteCriticalNotRaised(p Pipeline, fingerprint, reason, command string, facts map[string]string, now time.Time) Pipeline {
	if CriticalFactsSeen(p, fingerprint) {
		return p
	}
	payload := map[string]any{"reason": reason, "facts": facts}
	if command = strings.TrimSpace(command); command != "" {
		payload["command"] = clip(firstLine(command), maxCriticalDetail)
	}
	next := AddNotice(p, NoticeCriticalNotRaised, payload, now)
	return MarkCriticalFactsSeen(next, fingerprint)
}

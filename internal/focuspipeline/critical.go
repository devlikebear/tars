package focuspipeline

import (
	"slices"
	"strings"
	"time"
)

// Critical stops (docs/decisions/focus-first-autonomy.md, phase 1a).
//
// Goal mode used to end at the first thing it could not get past: from
// then on every gate waited for a person, and the rest of the task was no
// longer autonomous. A pipeline that opted in (CriticalStops) holds
// instead: goal mode stays on, the watcher does nothing, and the pipeline
// carries one Critical saying what stopped it and which answers it takes.
// One answer and it goes on as it was.
//
// What is critical is a fixed list read from facts the server already has
// (CriticalOf). No model is asked whether something looks dangerous.
//
// Seven kinds are planned. This phase can tell four of them:
//
//	C3 spend_limit  TARS's own spend limit refused the turn
//	C4 repetition   the budget is spent, retries change nothing, the agent
//	                asks the same question again, an end-to-end goal fails
//	C5 pr_closed    the pull request was closed without merging
//	C7 no_means     gh cannot run, a bot's engine or conversation is gone
//
// C1 (an irreversible action) and C2 (a secret about to leave) come with
// the refusal rules and the outgoing scan of phase 1b, C6 (the checker did
// not answer) with the delegated end-to-end check of phase 5a: their kinds
// are named here and nothing raises them yet.

// Critical kinds.
const (
	CriticalIrreversible = "irreversible" // C1, phase 1b
	CriticalSecret       = "secret"       // C2, phase 1b
	CriticalSpendLimit   = "spend_limit"  // C3
	CriticalRepetition   = "repetition"   // C4
	CriticalPRClosed     = "pr_closed"    // C5
	CriticalChecker      = "checker"      // C6, phase 5a
	CriticalNoMeans      = "no_means"     // C7
	// CriticalUncheckedMerge is not one of the seven: it is the one
	// approval goal mode leaves to a person (D1). A pull request no check
	// ever ran on is merged only on their word.
	CriticalUncheckedMerge = "unchecked_merge"
)

// Answers a critical stop takes. Each kind lists its own, most common
// first (Critical.Actions).
const (
	CriticalInstruct = "instruct" // go on with the person's own words
	CriticalRetry    = "retry"    // go on as it was
	CriticalStop     = "stop"     // stop the task
	CriticalApprove  = "approve"  // approve the gate it stands on
	// CriticalSkipCheck goes on without the end-to-end check no checker
	// answered (C6): the stage's delegated checks are not run again.
	CriticalSkipCheck = "skip_check"
)

// Reasons goal mode holds on that it never ended on before: they exist
// only on a pipeline with CriticalStops.
const (
	// GoalEndSpendLimit: the turn was refused by TARS's own spend limit
	// (SpendLimitError), not by a subscription's allowance. Waiting does
	// not lift it before the period ends; a person raises it or stops.
	GoalEndSpendLimit = "spend_limit"
	// GoalEndGHUnavailable: CriticalGHProbes pull request probes in a row
	// could not run gh while the pipeline waits on pull request facts.
	GoalEndGHUnavailable = "gh_unavailable"
	// GoalEndUncheckedMerge: the merge gate is open on a pull request with
	// no checks at all (PRInfo.NoCI).
	GoalEndUncheckedMerge = "unchecked_merge"
)

// CriticalGHProbes is how many probes in a row must fail to run gh before
// it is a critical stop: one or two is a network that dropped for a
// moment (the poller probes once a minute).
const CriticalGHProbes = 3

// maxCriticalDetail bounds the words a Critical quotes (a question, an
// error's first line, a command).
const maxCriticalDetail = 120

// Critical is the one thing a held pipeline waits on a person for.
type Critical struct {
	Kind string `json:"kind"`
	// Reason is the goal-mode reason it was raised for (GoalEnd…).
	Reason string `json:"reason"`
	// Actions are the answers it takes, most common first.
	Actions []string `json:"actions"`
	// CardID is the gate or question card it stands on, when there is
	// one: answering that card by hand also releases the stop.
	CardID string `json:"card_id,omitempty"`
	// Command and ExitCode are the check that failed (a verification
	// failure), Count the retries spent, PR the pull request's number.
	Command  string `json:"command,omitempty"`
	ExitCode int    `json:"exit_code,omitempty"`
	Count    int    `json:"count,omitempty"`
	PR       int    `json:"pr,omitempty"`
	// Detail is the question asked again, the bot that cannot run, or the
	// first line of the error, as the server recorded it.
	Detail string `json:"detail,omitempty"`
	// Hits are the places a secret check found (C2): file and line, never
	// the value.
	Hits []SecretHit `json:"hits,omitempty"`
	At   time.Time   `json:"at"`
	// Text is the stop's three lines (critical_text.go), written when it
	// was raised. NotifiedAt is when its alert was sent: once per stop.
	Text       *CriticalText `json:"text,omitempty"`
	NotifiedAt *time.Time    `json:"notified_at,omitempty"`
}

// SpendLimitError reports whether a failed turn's error is TARS's own
// spend limit ("usage limit exceeded (daily: 12.400000 >= 10.000000
// USD)", internal/usage) and not a provider's allowance.
func SpendLimitError(errText string) bool {
	text := strings.ToLower(errText)
	return strings.Contains(text, "usage limit exceeded") && strings.Contains(text, "usd")
}

// CriticalOf classifies the reason goal mode would end for on p: the
// critical stop it is, or nil when it is none (the task finished, a person
// stopped it, a subscription's limit that lifts by itself). Pure: it reads
// only what the pipeline already records.
func CriticalOf(p Pipeline, reason string) *Critical {
	c := Critical{Reason: reason}
	blocked := p.OpenGate == GateBlocked
	fact := BlockedFact{}
	if blocked {
		fact = p.openBlockedFact()
		if i := p.openGateCard(); i >= 0 {
			c.CardID = p.Cards[i].ID
		}
	}
	if p.GoalMode != nil {
		c.Count = p.GoalMode.Pushes
	}
	if p.PR != nil {
		c.PR = p.PR.Number
	}
	if f := fact.Failure; f != nil {
		c.Command, c.ExitCode = clip(firstLine(f.Command), maxCriticalDetail), f.ExitCode
	}
	switch reason {
	case GoalEndExhausted:
		c.Kind = CriticalRepetition
		c.Actions = []string{CriticalRetry, CriticalStop}
		if blocked {
			c.Actions = []string{CriticalInstruct, CriticalRetry, CriticalStop}
		} else if i := p.openQuestion(); i >= 0 {
			c.CardID, c.Detail = p.Cards[i].ID, clip(p.Cards[i].Title, maxCriticalDetail)
		}
	case GoalEndNoProgress, GoalEndE2EFailed, GoalEndSecondEngineFailed:
		c.Kind = CriticalRepetition
		c.Actions = []string{CriticalInstruct, CriticalRetry, CriticalStop}
	case GoalEndCheckerIncomplete:
		c.Kind = CriticalChecker
		c.Actions = []string{CriticalRetry, CriticalSkipCheck, CriticalStop}
		if f := fact.Failure; f != nil {
			c.Detail = clip(firstLine(checkerIncompleteDetail(*f)), maxCriticalDetail)
		}
	case GoalEndRepeatedQuestion:
		c.Kind = CriticalRepetition
		c.Actions = []string{CriticalInstruct, CriticalStop}
		if i := p.openQuestion(); i >= 0 {
			c.CardID, c.Detail = p.Cards[i].ID, clip(p.Cards[i].Title, maxCriticalDetail)
		}
	case GoalEndPRClosed:
		c.Kind = CriticalPRClosed
		c.Actions = []string{CriticalRetry, CriticalStop}
	case GoalEndSpendLimit:
		c.Kind = CriticalSpendLimit
		c.Actions = []string{CriticalRetry, CriticalStop}
		c.Detail = clip(firstLine(fact.Error), maxCriticalDetail)
	case GoalEndBotUnavailable:
		c.Kind = CriticalNoMeans
		c.Actions = []string{CriticalRetry, CriticalStop}
		c.Detail = clip(fact.Worker, maxCriticalDetail)
	case GoalEndBotSessionMissing:
		c.Kind = CriticalNoMeans
		c.Actions = []string{CriticalRetry, CriticalStop}
		c.Detail = clip(fact.BotSessionMissing, maxCriticalDetail)
	case GoalEndGHUnavailable:
		c.Kind = CriticalNoMeans
		c.Actions = []string{CriticalRetry, CriticalStop}
		c.CardID = "" // no card: it clears when a probe runs again
		c.Detail = clip(firstLine(p.PRUnavailable), maxCriticalDetail)
	case GoalEndUncheckedMerge:
		c.Kind = CriticalUncheckedMerge
		c.Actions = []string{CriticalApprove, CriticalStop}
		c.CardID = ""
		if i := p.openGateCard(); i >= 0 && p.OpenGate == GateMerge {
			c.CardID = p.Cards[i].ID
		}
	default:
		// finished, stopped, cancelled, disabled, and a subscription's
		// usage limit: nothing a person must decide.
		return nil
	}
	return &c
}

// openQuestion is the index of the first question card nobody answered,
// or -1.
func (p Pipeline) openQuestion() int {
	return slices.IndexFunc(p.Cards, func(c Card) bool { return c.Kind == CardDecision && c.State != CardDecided })
}

// GoalHeld reports whether goal mode is on and held at a critical stop.
func (p Pipeline) GoalHeld() bool {
	return p.GoalActive() && p.GoalMode.Held && p.Critical != nil
}

// HoldFor is the critical stop a goal-mode end becomes on a pipeline that
// opted in: ok is false when the pipeline did not opt in or the reason is
// not critical, and goal mode ends as it always did.
func HoldFor(p Pipeline, step GoalStep) (Critical, bool) {
	if step.Kind != GoalEnd || !p.CriticalStops || !p.GoalActive() {
		return Critical{}, false
	}
	c := CriticalOf(p, step.Reason)
	if c == nil {
		return Critical{}, false
	}
	return *c, true
}

// HoldGoal holds goal mode at c: it stays on and decides nothing more
// until the stop is released.
func HoldGoal(p Pipeline, c Critical, now time.Time) Pipeline {
	if !p.GoalActive() {
		return p
	}
	next := p.clone()
	c.At = now.UTC()
	c.Actions = append([]string(nil), c.Actions...)
	next.Critical = &c
	next.GoalMode.Held = true
	next.Criticals = append(next.Criticals, CriticalMark{Kind: c.Kind, Reason: c.Reason, Stage: next.Current, Count: c.Count, At: c.At})
	if extra := len(next.Criticals) - CriticalMarksMax; extra > 0 {
		next.Criticals = append([]CriticalMark(nil), next.Criticals[extra:]...)
	}
	next.UpdatedAt = now.UTC()
	return next
}

// CriticalAlertDue reports whether p is held at a stop nobody was told
// about yet.
func CriticalAlertDue(p Pipeline) bool {
	return p.GoalHeld() && p.Critical.NotifiedAt == nil
}

// MarkCriticalNotified records that the stop's alert went out. It does not
// count as a change to the pipeline's work (UpdatedAt stays).
func MarkCriticalNotified(p Pipeline, now time.Time) Pipeline {
	if p.Critical == nil || p.Critical.NotifiedAt != nil {
		return p
	}
	next := p.clone()
	at := now.UTC()
	next.Critical.NotifiedAt = &at
	return next
}

// CriticalStale reports whether what a held pipeline stopped on is gone:
// its card was answered by hand, gh runs again, or the pipeline stopped or
// finished. The watcher then releases the stop (GoalRelease).
func CriticalStale(p Pipeline) bool {
	c := p.Critical
	if c == nil {
		return true
	}
	if Finished(p) || (!p.Active() && p.OpenGate == GateNone) {
		return true
	}
	if c.CardID != "" {
		i := p.cardIndex(c.CardID)
		return i < 0 || p.Cards[i].State == CardDecided
	}
	if c.Reason == GoalEndGHUnavailable {
		return p.PRUnavailableRun == 0
	}
	return false
}

// ReleaseCritical lets a held pipeline go on: the stop is cleared and what
// goal mode held on is given room again — a spent budget is fresh, the run
// of empty retries and the count of failed probes start over. Whatever the
// person answered (a gate, a card, nothing but "go on") is applied by the
// caller through the paths the console's buttons use.
func ReleaseCritical(p Pipeline, now time.Time) Pipeline {
	if p.Critical == nil && (p.GoalMode == nil || !p.GoalMode.Held) {
		return p
	}
	next := p.clone()
	reason := ""
	if next.Critical != nil {
		reason = next.Critical.Reason
	}
	next.Critical = nil
	if g := next.GoalMode; g != nil {
		g.Held = false
		switch reason {
		case GoalEndExhausted:
			g.Pushes = 0
		case GoalEndNoProgress, GoalEndSecondEngineFailed:
			g.LastRetry, g.EmptyRetries = nil, 0
		}
	}
	if reason == GoalEndGHUnavailable {
		next.PRUnavailableRun = 0
	}
	next.UpdatedAt = now.UTC()
	return next
}

// CriticalTakes reports whether the stop takes the answer.
func (c Critical) CriticalTakes(action string) bool {
	return slices.Contains(c.Actions, action)
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

// clip cuts s to at most n runes, ending a cut text with an ellipsis.
func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n <= 1 {
		return string(r[:max(n, 0)])
	}
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

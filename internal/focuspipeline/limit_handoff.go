package focuspipeline

import (
	"errors"
	"strings"
	"time"
)

// Handing a task to another subscription when its own hits a usage limit
// (Focus v3 phase 2). Opt-in and off by default; without it, or whenever
// one of the conditions below fails, the limit is waited out as before
// (goal_limit.go).
//
// Only a task on Auto (no engine, tier or execution tier chosen for it, no
// bots) in goal mode with critical stops is handed over, once: the stuck
// switch (engine_switch.go) and the limit handoff share one automatic
// switch per task. The next engine is picked by the server from a set
// order among the subscriptions it may use; the handoff itself is one
// pure step that keeps the new engine for the later stages too, drops the
// rest it replaces and leaves the blocked gate open for its retry, which
// is the new engine's first turn. Nothing here asks a model.

// Why a usage limit is waited out instead of handed over.
const (
	// LimitHandoffNotLimit: the stop is not a subscription's usage limit
	// in goal mode with critical stops (TARS's own spend limit included).
	LimitHandoffNotLimit = "not_limit"
	// LimitHandoffUsed: the task's one automatic switch was spent.
	LimitHandoffUsed = "auto_handoff_used"
	// LimitHandoffPinned: the engine was chosen for the task (an engine,
	// a tier pin, an execution tier, bots).
	LimitHandoffPinned = "pinned"
	// LimitHandoffReservation: a person's own switch waits; it is not
	// brought forward.
	LimitHandoffReservation = "manual_reservation"
	// LimitHandoffRunning: a turn (a write) still runs.
	LimitHandoffRunning = "turn_running"
	// LimitHandoffApproval: a tool call waits for a person's answer.
	LimitHandoffApproval = "approval_pending"
	// LimitHandoffUnconfirmed: the stopped turn left a tool call whose
	// result was never seen.
	LimitHandoffUnconfirmed = "unconfirmed_action"
	// LimitHandoffNoEngine: no other subscription the task may use.
	LimitHandoffNoEngine = "no_engine"
)

// LimitHandoffReason is the reason a limit handoff's switch records.
const LimitHandoffReason = "usage_limit"

var (
	ErrLimitHandoffNotDue = errors.New("the task is not stopped on a subscription's usage limit in goal mode")
	ErrLimitHandoffUsed   = errors.New("the task's automatic switch was already used")
)

// LimitHandoffFacts are what the server reads for LimitHandoffBlock.
type LimitHandoffFacts struct {
	// Pinned: the task's session has a tier of its own (tier_pin).
	Pinned bool
	// Running: a turn of the task runs.
	Running bool
	// Approval: a tool call of the task waits for a person.
	Approval bool
	// Unconfirmed: the stopped turn left a tool call without a result.
	Unconfirmed bool
}

// AutoSwitchUsed reports whether the task spent its one automatic switch:
// the stuck switch, or a limit handoff (tried or done).
func (p Pipeline) AutoSwitchUsed() bool {
	if p.EngineSwitched != nil {
		return true
	}
	for _, sw := range p.EngineLog {
		if sw.Kind == EngineSwitchLimit {
			return true
		}
	}
	return false
}

// limitHandoffStop reports a stop a limit handoff may answer.
func (p Pipeline) limitHandoffStop() bool {
	fact := p.UsageLimitStop()
	return fact != nil && !SpendLimitError(fact.Error) && p.CriticalStops && p.GoalActive() && !p.GoalMode.Held
}

// LimitHandoffBlock is why p, stopped on a usage limit, is not handed to
// another subscription, "" when it may be. The first reason that applies,
// in a fixed order.
func LimitHandoffBlock(p Pipeline, f LimitHandoffFacts) string {
	switch {
	case !p.limitHandoffStop():
		return LimitHandoffNotLimit
	case p.AutoSwitchUsed():
		return LimitHandoffUsed
	case (p.Engine != nil && p.Engine.Ref != "") || p.ExecTier != nil || p.hasBots() || f.Pinned:
		return LimitHandoffPinned
	case p.EngineReservation.Pending():
		return LimitHandoffReservation
	case f.Running:
		return LimitHandoffRunning
	case f.Approval:
		return LimitHandoffApproval
	case f.Unconfirmed:
		return LimitHandoffUnconfirmed
	}
	return ""
}

// LimitCandidate is one engine the server could hand a task to.
type LimitCandidate struct {
	Ref, Kind, Vendor string
	// Subscription: billed through a signed-in subscription (a CLI), not
	// an API key, which bills on its own.
	Subscription bool
	// Ready: the server can run it now.
	Ready bool
	// Allowed: its company may get this project's work.
	Allowed bool
}

// PickLimitEngine is the first candidate, in the order given, the task may
// go to from an engine of kind fromKind: a ready, allowed subscription of
// another kind (the same kind shares the limit that was hit). "" for none.
func PickLimitEngine(cands []LimitCandidate, fromKind string) string {
	for _, c := range cands {
		if c.Subscription && c.Ready && c.Allowed && c.Ref != "" && !strings.EqualFold(c.Kind, fromKind) {
			return c.Ref
		}
	}
	return ""
}

// HandOverOnLimit makes to the task's engine from this turn on, after the
// engine from hit its subscription's limit: a new generation in its own
// conversation, started from facts (ManualHandoffText), kept for the later
// stages. The rest it replaces is dropped; the blocked gate stays open and
// its retry is the new engine's first turn.
func HandOverOnLimit(p Pipeline, from, to string, facts HandoffFacts, now time.Time) (Pipeline, error) {
	if !p.limitHandoffStop() {
		return p, ErrLimitHandoffNotDue
	}
	if p.AutoSwitchUsed() {
		return p, ErrLimitHandoffUsed
	}
	next := p.clone()
	at := now.UTC()
	if next.Engine == nil {
		next.Engine = &EngineChoice{Source: EngineSourceTask}
	}
	next.Engine.Gen++
	next.Engine.Ref, next.Engine.At = to, at
	sw := EngineSwitch{Kind: EngineSwitchLimit, Reason: LimitHandoffReason, FromRef: strings.TrimSpace(from), ToRef: to, Gen: next.Engine.Gen, Stage: next.Current, At: at}
	next.EngineLog = append(next.EngineLog, sw)
	next.EngineReservation = &EngineReservation{RequestID: "limit", To: to, State: ReservationApplying, Stage: next.Current, At: at, Gen: next.Engine.Gen, Reason: LimitHandoffReason}
	facts.Files = newest(facts.Files, handoffFiles)
	next.HandoffFacts = &facts
	g := next.GoalMode
	g.ResumeAt, g.LimitRetries, g.LimitNote = nil, 0, ""
	next.addCard(CardNotice, 0, NoticeEngineHandedOver, engineSwitchPayload(sw), at)
	next.UpdatedAt = at
	return next, nil
}

// SetLimitNote records why a usage limit is waited out, for the screens.
// Like SetGoalResume it is no change to the work: UpdatedAt stays.
func SetLimitNote(p Pipeline, note string) Pipeline {
	if !p.GoalActive() || p.GoalMode.LimitNote == note {
		return p
	}
	next := p.clone()
	next.GoalMode.LimitNote = note
	return next
}

package focuspipeline

import "time"

// The task queue (docs/decisions/focus-first-autonomy.md §6): several
// tasks at once, at most a few of them working. Which task holds a running
// slot, and which queued task starts next, is decided here from facts the
// server reads — never by asking a model.

// Slot is what a pipeline does with a running slot.
type Slot string

const (
	// SlotRunning holds a slot: a turn or a check runs or is about to.
	SlotRunning Slot = "running"
	// SlotWaitingFacts waits on facts the server reads (a pull request,
	// its CI, a reviewer): no slot.
	SlotWaitingFacts Slot = "waiting_facts"
	// SlotHeld waits on a person (a critical stop, a gate outside goal
	// mode, a stopped task, the person's next turn) or rests on a usage
	// limit: no slot.
	SlotHeld Slot = "held"
	// SlotDone ran to its end: no slot.
	SlotDone Slot = "done"
)

// MaxRunningDefault, MaxRunningMin and MaxRunningMax bound
// focus.max_running, the number of queued tasks that hold a slot at once.
const (
	MaxRunningDefault = 2
	MaxRunningMin     = 1
	MaxRunningMax     = 4
)

// MaxVerifyingDefault, MaxVerifyingMin and MaxVerifyingMax bound
// focus.max_verifying, the number of focus verification runs this machine
// runs at once.
const (
	MaxVerifyingDefault = 1
	MaxVerifyingMin     = 1
	MaxVerifyingMax     = 4
)

// ClampMaxVerifying reads focus.max_verifying: 0 (unset) is the default 1,
// and a value outside 1 to 4 is brought inside.
func ClampMaxVerifying(n int) int {
	switch {
	case n == 0:
		return MaxVerifyingDefault
	case n < MaxVerifyingMin:
		return MaxVerifyingMin
	case n > MaxVerifyingMax:
		return MaxVerifyingMax
	}
	return n
}

// ClampMaxRunning reads focus.max_running: 0 (unset) is the default, and
// a value outside 1 to 4 is brought inside.
func ClampMaxRunning(n int) int {
	switch {
	case n == 0:
		return MaxRunningDefault
	case n < MaxRunningMin:
		return MaxRunningMin
	case n > MaxRunningMax:
		return MaxRunningMax
	}
	return n
}

// SlotOf says whether p holds a running slot. running is the fact the
// server reads beside the pipeline: a turn or a check runs on its session,
// or a driver run was let through to start one.
//
// In goal mode a pipeline between steps still holds its slot (the watcher
// takes the next step within seconds), unless it is held at a critical
// stop or rests on a usage limit. Outside goal mode only an owed or
// running turn holds one: everything else waits on the person.
func SlotOf(p Pipeline, running bool) Slot {
	if Finished(p) {
		return SlotDone
	}
	if running {
		return SlotRunning
	}
	if p.Stopped() || p.Critical != nil || (p.GoalMode != nil && p.GoalMode.Held) {
		return SlotHeld
	}
	if p.GoalActive() && p.GoalMode.ResumeAt != nil {
		return SlotHeld // resting on a usage limit
	}
	if p.OpenGate != GateNone {
		if p.GoalActive() {
			return SlotRunning // the watcher answers it next
		}
		return SlotHeld
	}
	if p.PendingTurn != "" {
		return SlotRunning
	}
	switch p.CurrentKind() {
	case StagePR:
		if p.PRWait != "" {
			return SlotWaitingFacts
		}
	case StagePRReview, StageMerge:
		return SlotWaitingFacts
	}
	if p.GoalActive() {
		return SlotRunning
	}
	return SlotHeld
}

// RestingOnLimit reports whether p's goal mode waits out a usage limit
// that has not reset by now. While any queued task rests on one, no new
// task starts: it would only hit the same limit.
func RestingOnLimit(p Pipeline, now time.Time) bool {
	return p.GoalActive() && p.GoalMode.ResumeAt != nil && now.Before(*p.GoalMode.ResumeAt)
}

// NextToStart picks the queued tasks that start now: as many as the free
// slots allow, in queue order. used counts the slots held and the tasks
// already waiting for one — a task that gave its slot up and needs a turn
// again goes ahead of new tasks.
func NextToStart[E any](queued []E, used, capacity int) []E {
	free := capacity - used
	if free <= 0 || len(queued) == 0 {
		return nil
	}
	if free > len(queued) {
		free = len(queued)
	}
	return queued[:free]
}

// Reasons a driver turn goes on without waiting for a running slot.
const (
	// SlotSkipFinishing: the pipeline is in its pr, pr_review or merge
	// stage, whose turns are short (push, open the pull request, a CI fix,
	// the merge).
	SlotSkipFinishing = "finishing_stage"
	// SlotSkipPersonAnswered: the first turn after a person answered a
	// gate or card — someone is waiting for it.
	SlotSkipPersonAnswered = "person_answered"
)

// SlotWaitSkip reports whether a queued task's next driver turn goes on
// without waiting for a running slot, and why. The slot limit caps
// concurrent long implementation work: plan, build and review turns wait
// for one, the short finishing turns of the pr, pr_review and merge stages
// do not, nor does the first turn after a person answered (personAnswered).
// It decides only the wait: what counts as holding a slot is SlotOf's.
func SlotWaitSkip(p Pipeline, personAnswered bool) (bool, string) {
	if Finished(p) {
		return false, ""
	}
	switch p.CurrentKind() {
	case StagePR, StagePRReview, StageMerge:
		return true, SlotSkipFinishing
	}
	if personAnswered {
		return true, SlotSkipPersonAnswered
	}
	return false, ""
}

// MayTakeSlot reports whether a task that needs a slot gets one now:
// holders are the other tasks holding slots, ahead the tasks that began
// waiting before it.
func MayTakeSlot(holders, ahead, capacity int) bool {
	return holders+ahead < capacity
}

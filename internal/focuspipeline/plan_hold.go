package focuspipeline

import "time"

// PlanHold marks a task proposed from the focus board's input
// (docs/decisions/focus-first-autonomy.md, the D5 exception): until a person
// approves its plan, its session stays in the plan permission mode, so no
// turn can write before the plan gate. The server sets it when it creates
// such a task (focus_board_task.go) and releases it in the same update that
// approves the plan; it is never read from a request.
type PlanHold struct {
	// Restore is the permission mode the session had before the hold (""
	// = inherit). Releasing the hold puts it back, unless a person changed
	// the mode meanwhile.
	Restore string    `json:"restore,omitempty"`
	At      time.Time `json:"at"`
	// ReleasedAt is when the plan was approved; nil while the hold stands.
	ReleasedAt *time.Time `json:"released_at,omitempty"`
}

// PlanHeld reports whether p's session must stay in the plan permission
// mode: a hold that no plan approval has released yet.
func (p Pipeline) PlanHeld() bool {
	return p.PlanHold != nil && p.PlanHold.ReleasedAt == nil
}

// HoldPlan puts a hold on p, remembering the session's mode before it.
func HoldPlan(p Pipeline, restore string, now time.Time) Pipeline {
	p.PlanHold = &PlanHold{Restore: restore, At: now.UTC()}
	return p
}

// ReleasePlanHold releases p's hold; ok is false when there was none to
// release.
func ReleasePlanHold(p Pipeline, now time.Time) (Pipeline, bool) {
	if !p.PlanHeld() {
		return p, false
	}
	hold := *p.PlanHold
	at := now.UTC()
	hold.ReleasedAt = &at
	p.PlanHold = &hold
	return p, true
}

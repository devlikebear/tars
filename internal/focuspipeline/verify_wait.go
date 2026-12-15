package focuspipeline

import "time"

// VerifyWait says a pipeline's verification is waiting its turn on this
// machine (tarsserver/focus_verify_slot.go): heavy verifications run one at
// a time by default, because several console end-to-end suites side by side
// took 1.5–3 times as long each and ran past the command timeout.
type VerifyWait struct {
	// Since is when the wait began.
	Since time.Time `json:"since"`
	// Behind is how many verifications are queued ahead of this one.
	Behind int `json:"behind"`
	// Outside is set when the slot is free but a console end-to-end run
	// outside TARS's verifications (a person's or an agent's own make
	// console-e2e) holds the machine-wide lock.
	Outside bool `json:"outside,omitempty"`
	// OutsidePID is that run's process id, when known.
	OutsidePID int `json:"outside_pid,omitempty"`
}

// Equal reports whether two waits say the same thing.
func (w *VerifyWait) Equal(o *VerifyWait) bool {
	if w == nil || o == nil {
		return w == o
	}
	return w.Since.Equal(o.Since) && w.Behind == o.Behind && w.Outside == o.Outside && w.OutsidePID == o.OutsidePID
}

package tarsserver

import "github.com/devlikebear/tars/internal/focuspipeline"

// slots is the driver's verification slot pool (focus_verify_slot.go),
// made at first use from focus.max_verifying and the machine lock's folder.
func (d *focusDriver) slots() *focusVerifySlots {
	d.verifySlotsOnce.Do(func() {
		d.verifySlots = newFocusVerifySlots(d.maxVerifying, d.verifyLockDir, d.verifyLockHolder, d.showVerifyWait)
	})
	return d.verifySlots
}

// showVerifyWait writes a session's wait onto its pipeline, or clears it
// (wait nil). A pipeline already saying the same is not written again, so
// a verification that never waited writes nothing.
func (d *focusDriver) showVerifyWait(sessionID string, wait *focuspipeline.VerifyWait) {
	if d.sessions == nil {
		return
	}
	store := focusStoreFor(d.sessions)
	p, found, err := store.Get(sessionID)
	if err != nil || !found || p.VerifyWaiting.Equal(wait) {
		return
	}
	_, _, _ = store.Update(sessionID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		p.VerifyWaiting = wait
		return p, nil
	})
}

// clearVerifyWaits removes the waits a stopped server left on pipelines:
// a restart drops every wait (the owed verification raises the interrupted
// gate as before).
func (d *focusDriver) clearVerifyWaits() int {
	if d.sessions == nil {
		return 0
	}
	store := focusStoreFor(d.sessions)
	list, err := store.List()
	if err != nil {
		return 0
	}
	n := 0
	for _, p := range list {
		if p.VerifyWaiting == nil {
			continue
		}
		if _, _, err := store.Update(p.SessionID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
			p.VerifyWaiting = nil
			return p, nil
		}); err == nil {
			n++
		}
	}
	return n
}

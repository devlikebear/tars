package main

import (
	"strconv"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
)

// verifyWaitText says what a verification waits for: the verifications
// queued ahead of it ("2 ahead", "next"), or a console end-to-end run
// outside TARS that holds the machine-wide lock.
func verifyWaitText(w *focuspipeline.VerifyWait) string {
	switch {
	case w == nil:
		return ""
	case w.Outside && w.OutsidePID > 0:
		return "another e2e run, pid " + strconv.Itoa(w.OutsidePID)
	case w.Outside:
		return "another e2e run"
	case w.Behind <= 0:
		return "next"
	}
	return strconv.Itoa(w.Behind) + " ahead"
}

// verifyWaitLine is tars task status's line for a waiting verification.
func verifyWaitLine(w *focuspipeline.VerifyWait, loc *time.Location) string {
	if w == nil {
		return ""
	}
	return "waiting to verify since " + w.Since.In(loc).Format("15:04:05") + " (" + verifyWaitText(w) + ")"
}

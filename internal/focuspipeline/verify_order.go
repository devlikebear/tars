package focuspipeline

// Re-verification order (cheaper, never weaker). The first verification of
// a stage round runs every command, so the fix turn sees every failure at
// once. A re-verification — the one after a fix turn, when the last
// verification failed (Pipeline.LastFailure) — first runs the commands that
// failed last time, in their original order, and stops there when any of
// them still fails: the commands it did not reach are recorded as not run,
// never as passed, and the fix turn starts at once. Only when all of them
// pass does it run the rest. After a failed verification, a command that
// already passed on exactly this working tree (the server reads
// focusprobe.WorkTreeState) is not run again — also on the retry of a
// blocked gate, goal mode's usual retry — and its result is reused with a
// recorded reason. End-to-end goals and
// their setup and teardown are never part of this list: they run after
// every verify command passed, as before.

// Reasons on a verification result that did not run its command.
const (
	// VerifyStoppedEarly is a command a re-verification never reached:
	// a command that failed last time failed again first.
	VerifyStoppedEarly = "stopped_early"
	// VerifyUnchangedTree is a command that passed on exactly this
	// working tree before, so its result could not differ.
	VerifyUnchangedTree = "unchanged_tree"
)

// VerifySchedule is the order a verification runs its commands in.
type VerifySchedule struct {
	// Order holds indices into the command list, in the order they run.
	// Reused commands are not in it.
	Order []int
	// First is how many leading entries of Order are the commands that
	// failed last time; 0 is a first verification, which never stops
	// early.
	First int
	// Reused maps the index of a command not run again to why.
	Reused map[int]string
}

// ReverifyResults is what ScheduleVerify takes as last: the failed
// verification the next one re-checks (never nil then), or nil when the
// last verification passed and the next one is a stage round's first.
func (p Pipeline) ReverifyResults() []VerificationResult {
	if p.LastFailure == nil {
		return nil
	}
	return append([]VerificationResult{}, p.LastFailure.Results...)
}

// ScheduleVerify orders commands for a verification. last is the previous
// verification's results when it failed (nil for a first verification);
// unchanged names the commands that passed on the working tree as it is
// now. A first verification (a stage round's, or the one a blocked gate's
// retry starts, which clears the last failure) has no failed-first group and
// never stops early, but still reuses a pass on an unchanged tree: the
// server keeps those only after a failed verification, and a command that
// passed on this exact tree has nothing new to say.
func ScheduleVerify(commands []string, last []VerificationResult, unchanged map[string]bool) VerifySchedule {
	s := VerifySchedule{}
	failed := map[string]bool{}
	for _, r := range last {
		if !r.E2E && !r.Passed && !r.NotRun && !r.Skipped {
			failed[r.Command] = true
		}
	}
	var rest []int
	for i, c := range commands {
		switch {
		case failed[c]:
			s.Order = append(s.Order, i)
		case unchanged[c]:
			if s.Reused == nil {
				s.Reused = map[int]string{}
			}
			s.Reused[i] = VerifyUnchangedTree
		default:
			rest = append(rest, i)
		}
	}
	s.First = len(s.Order)
	s.Order = append(s.Order, rest...)
	return s
}

// StopAfter reports whether the verification stops once done commands of
// Order have run and anyFailed says whether one of them failed: only after
// the commands that failed last time, and only when one failed again.
func (s VerifySchedule) StopAfter(done int, anyFailed bool) bool {
	return s.First > 0 && done == s.First && anyFailed
}

// AssembleVerification puts a verification's results back in the command
// list's order: ran holds the results of the commands that ran (by index),
// reused the commands not run again (VerifySchedule.Reused), and every
// other command is recorded as not run (VerifyStoppedEarly). It passes only
// when every command ran — or was reused on an unchanged tree — and passed.
func AssembleVerification(commands []string, ran map[int]VerificationResult, reused map[int]string) Verification {
	v := Verification{Passed: true, Results: make([]VerificationResult, 0, len(commands))}
	for i, c := range commands {
		r, ok := ran[i]
		switch {
		case ok:
		case reused[i] != "":
			r = VerificationResult{Command: c, Passed: true, Reused: reused[i]}
		default:
			r = VerificationResult{Command: c, NotRun: true, Reason: VerifyStoppedEarly}
		}
		if !r.Passed {
			v.Passed = false
		}
		v.Results = append(v.Results, r)
	}
	return v
}

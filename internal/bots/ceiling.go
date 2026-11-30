package bots

// The session permission modes a ceiling may use, the same values as a
// session's own mode. bypassPermissions is never one of them.
const (
	ModePlan        = "plan"
	ModeManual      = "manual"
	ModeAcceptEdits = "accept_edits"
	ModeAuto        = "auto"
)

// ceilingModes is the order, narrowest first, by what may run without a
// person saying yes:
//
//	plan          nothing that changes anything
//	manual        nothing risky; each such call is asked about
//	accept_edits  file edits; the rest is asked about
//	auto          everything, as far as Claude Code's own classifier allows
//
// Each mode allows what the one before it does, so these four can always be
// compared. Claude Code's other modes are outside the order.
// bypassPermissions allows more than all four, so any ceiling brings it
// down to the ceiling. dontAsk runs what is allowed beforehand and refuses
// the rest without asking, so it is neither above nor below manual.
var ceilingModes = []string{ModePlan, ModeManual, ModeAcceptEdits, ModeAuto}

func modeRank(mode string) int {
	for rank, m := range ceilingModes {
		if m == mode {
			return rank
		}
	}
	return -1
}

// Narrow is the mode a stage that would run in mode may run in under
// ceiling: the narrower of the two. No ceiling leaves mode as it is. When
// the two cannot be compared (dontAsk, an unknown mode, or an empty mode,
// which means the caller has not worked out what the session inherits) the
// answer is plan.
//
// Nothing calls it yet. Its caller must apply it last, and again when an
// approved plan switches a running turn out of plan mode.
func Narrow(mode, ceiling string) string {
	if ceiling == "" {
		return mode
	}
	limit := modeRank(ceiling)
	if limit < 0 {
		return ModePlan
	}
	if mode == "bypassPermissions" {
		return ceiling
	}
	rank := modeRank(mode)
	if rank < 0 {
		return ModePlan
	}
	return ceilingModes[min(rank, limit)]
}

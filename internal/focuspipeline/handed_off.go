package focuspipeline

import "strings"

// HandedOffFromClaudeCode is HandedOff.From for a task a Claude Code (or
// Claude Desktop) session handed off with `tars task start`
// (docs/decisions/beside-claude-code.md).
const HandedOffFromClaudeCode = "claude-code"

// HandedOff records that another agent handed the task off, so its results
// can be read back as facts (`tars task status|result`). It changes no
// transition: it only has the machine keep HandoffChecks.
type HandedOff struct {
	// From names the handing agent: HandedOffFromClaudeCode.
	From string `json:"from"`
}

// CleanHandedOff checks a create request's handed_off value: nil stays nil,
// and From must name a known agent.
func CleanHandedOff(h *HandedOff) (*HandedOff, bool) {
	if h == nil {
		return nil, true
	}
	from := strings.TrimSpace(h.From)
	if from != HandedOffFromClaudeCode {
		return nil, false
	}
	return &HandedOff{From: from}, true
}

// recordHandoffChecks keeps a handed-off pipeline's latest verification
// round: every command with its exit code, never its output. Other
// pipelines keep only failures (failure cards), which is all their screens
// need. The round is labeled with the stage it ran in (prev's): a passing
// round has already moved next to the following stage.
func recordHandoffChecks(prev, next Pipeline, ev Event) Pipeline {
	if next.HandedOff == nil || ev.Kind != EventVerification || ev.Verification == nil {
		return next
	}
	stage, _ := prev.Stage(prev.Current)
	last := &LastChecks{Stage: stage.ID, Round: stage.Iteration}
	for _, r := range ev.Verification.Results {
		last.Results = append(last.Results, HandoffCheck{Command: handoffClip(r.Command, handoffCheckChars), Passed: r.Passed, ExitCode: r.ExitCode, NotRun: r.NotRun})
	}
	next.HandoffChecks = last
	return next
}

package main

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
)

// taskFacts is what `tars task status|result` answers: only what the server
// recorded about a handed-off task, never a model's summary of it
// (docs/decisions/beside-claude-code.md §3).
type taskFacts struct {
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
	Goal  string `json:"goal"`
	// Phase is active, blocked (a gate waits), stopped (blocked with no
	// gate) or finished — the console's rule (lib/focus.ts pipelinePhase).
	Phase string `json:"phase"`
	// Outcome is the finished task's end: merged, closed, or finished when
	// it had no pull request. Empty while it runs.
	Outcome string      `json:"outcome,omitempty"`
	Stage   string      `json:"stage"`
	Stages  []taskStage `json:"stages"`
	// OpenGate is the gate waiting on the developer, and Waiting every card
	// waiting on them (WaitingOf: nothing while goal mode answers by itself).
	OpenGate string        `json:"open_gate,omitempty"`
	Waiting  []taskCard    `json:"waiting,omitempty"`
	Worktree *taskWorktree `json:"worktree,omitempty"`
	// Isolation is who chose whether the task works in its own worktree:
	// auto (the server, for a request that left isolate out) or explicit.
	// Empty from a server older than the field.
	Isolation   string                     `json:"isolation,omitempty"`
	WorktreeEnd *focuspipeline.WorktreeEnd `json:"worktree_end,omitempty"`
	PR          *taskPR                    `json:"pr,omitempty"`
	// Checks is the latest verification round, each command with its exit
	// code.
	Checks      *focuspipeline.LastChecks `json:"checks,omitempty"`
	LastFailure *taskFailure              `json:"last_failure,omitempty"`
	GoalMode    *taskGoalMode             `json:"goal_mode,omitempty"`
	// GoalDismissed is every finding goal mode itself dismissed and nobody
	// took back (focuspipeline.GoalDismissedFindings), so it is never
	// silent.
	GoalDismissed []taskFinding `json:"goal_dismissed,omitempty"`
	Critical      *taskCritical `json:"critical,omitempty"`
	// VerifyWaiting is set while the task's verification waits for the
	// machine's verification slot (one verification at a time).
	VerifyWaiting *focuspipeline.VerifyWait `json:"verify_waiting,omitempty"`
	// E2EWindow is "regular" when the task's delegated end-to-end checks
	// run in Aside's regular, signed-in window; "" otherwise.
	E2EWindow string `json:"e2e_window,omitempty"`
	// Now says what the task is doing right now, from the pipeline and the
	// server's chat activity. Phase keeps the console's rule and is not
	// changed by it. Nil only where no activity was looked at (task list).
	Now        *taskNow   `json:"now,omitempty"`
	HandedOff  bool       `json:"handed_off"`
	UpdatedAt  time.Time  `json:"updated_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

type taskStage struct {
	ID     string `json:"id"`
	Label  string `json:"label,omitempty"`
	Status string `json:"status"`
	Round  int    `json:"round,omitempty"`
}

type taskCard struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Stage string `json:"stage"`
	Title string `json:"title"`
}

// taskFinding is a finding card's facts: its card, severity, place and
// title.
type taskFinding struct {
	ID       string `json:"id"`
	Stage    string `json:"stage"`
	Severity string `json:"severity,omitempty"`
	File     string `json:"file,omitempty"`
	Line     int    `json:"line,omitempty"`
	Title    string `json:"title"`
}

// taskGoalDismissed reads the findings goal mode dismissed.
func taskGoalDismissed(p focuspipeline.Pipeline) []taskFinding {
	var out []taskFinding
	for _, c := range focuspipeline.GoalDismissedFindings(p) {
		var f focuspipeline.Finding
		_ = json.Unmarshal(c.Payload, &f)
		title := strings.TrimSpace(f.Title)
		if title == "" {
			title = c.Title
		}
		out = append(out, taskFinding{
			ID: c.ID, Stage: string(c.Stage), Severity: strings.ToLower(strings.TrimSpace(f.Severity)),
			File: strings.TrimSpace(f.File), Line: f.Line, Title: title,
		})
	}
	return out
}

type taskWorktree struct {
	Path       string `json:"path"`
	Branch     string `json:"branch"`
	BaseCommit string `json:"base_commit"`
	SourceDir  string `json:"source_dir,omitempty"`
}

type taskPR struct {
	Number      int    `json:"number"`
	URL         string `json:"url"`
	State       string `json:"state"`
	MergeState  string `json:"merge_state,omitempty"`
	Head        string `json:"head,omitempty"`
	MergeCommit string `json:"merge_commit,omitempty"`
	// ChecksPassed, ChecksFailed and ChecksPending count the PR's CI checks
	// on its head (skipped ones count as passed); Checks lists them.
	ChecksPassed  int                     `json:"checks_passed"`
	ChecksFailed  int                     `json:"checks_failed"`
	ChecksPending int                     `json:"checks_pending"`
	Checks        []focuspipeline.PRCheck `json:"checks,omitempty"`
	NoCI          bool                    `json:"no_ci,omitempty"`
}

type taskFailure struct {
	Command  string                     `json:"command"`
	ExitCode int                        `json:"exit_code"`
	TimedOut bool                       `json:"timed_out,omitempty"`
	Check    *focuspipeline.CheckReport `json:"check,omitempty"`
	// Excerpt is the tail of the command's own output.
	Excerpt string `json:"excerpt,omitempty"`
}

type taskGoalMode struct {
	Enabled   bool   `json:"enabled"`
	Pushes    int    `json:"pushes"`
	MaxPushes int    `json:"max_pushes"`
	EndReason string `json:"end_reason,omitempty"`
	// AfterPlan says goal mode turns on when the developer approves the
	// plan (and has not yet).
	AfterPlan bool `json:"after_plan,omitempty"`
	// ResumeAt is when goal mode retries by itself after a usage limit.
	ResumeAt *time.Time `json:"resume_at,omitempty"`
}

// taskCritical is the critical stop goal mode is held at: the server's own
// kind, reason, answers and one-line why.
type taskCritical struct {
	Kind    string   `json:"kind"`
	Reason  string   `json:"reason"`
	Actions []string `json:"actions"`
	Why     string   `json:"why,omitempty"`
}

// taskFactsOf reads p (and its session's worktree, when the server
// answered with it) into taskFacts. withExcerpt keeps the last failure's
// output tail, which only `tars task result` shows.
func taskFactsOf(p focuspipeline.Pipeline, title string, wt *taskWorktree, withExcerpt bool) taskFacts {
	f := taskFacts{
		ID:          p.SessionID,
		Title:       strings.TrimSpace(title),
		Goal:        p.Goal,
		Phase:       taskPhase(p),
		Stage:       string(p.Current),
		OpenGate:    p.OpenGate,
		Worktree:    wt,
		Isolation:   p.Isolation,
		WorktreeEnd: p.WorktreeEnd,
		HandedOff:   p.HandedOff != nil,
		UpdatedAt:   p.UpdatedAt,
		FinishedAt:  p.FinishedAt,
	}
	for _, s := range p.Stages {
		f.Stages = append(f.Stages, taskStage{ID: string(s.ID), Label: s.Label, Status: string(s.Status), Round: s.Iteration})
	}
	f.Waiting = taskWaiting(p)
	if p.PR != nil {
		f.PR = taskPROf(*p.PR)
	}
	switch {
	case p.HandoffChecks != nil:
		f.Checks = p.HandoffChecks
	case p.LastChecks != nil:
		f.Checks = p.LastChecks
	}
	if lf := p.LastFailure; lf != nil {
		f.LastFailure = &taskFailure{Command: lf.Command, ExitCode: lf.ExitCode, TimedOut: lf.TimedOut, Check: lf.Check}
		if withExcerpt {
			f.LastFailure.Excerpt = lf.Excerpt
		}
	}
	if g := p.GoalMode; g != nil {
		f.GoalMode = &taskGoalMode{Enabled: g.Enabled, Pushes: g.Pushes, MaxPushes: g.MaxPushes, EndReason: g.EndReason, ResumeAt: g.ResumeAt}
	} else if p.GoalAfterPlan {
		f.GoalMode = &taskGoalMode{AfterPlan: true}
	}
	f.GoalDismissed = taskGoalDismissed(p)
	f.VerifyWaiting = p.VerifyWaiting
	if p.RegularE2EWindow() {
		f.E2EWindow = focuspipeline.E2EWindowRegular
	}
	if c := p.Critical; c != nil && p.GoalHeld() {
		f.Critical = &taskCritical{Kind: c.Kind, Reason: c.Reason, Actions: c.Actions}
		if c.Text != nil {
			f.Critical.Why = c.Text.EN.Why
		}
	}
	if f.Phase == "finished" {
		f.Outcome = "finished"
		if f.PR != nil && (f.PR.State == focuspipeline.PRStateMerged || f.PR.State == focuspipeline.PRStateClosed) {
			f.Outcome = strings.ToLower(f.PR.State)
		}
	}
	return f
}

// taskPhase is the console's phase rule (lib/focus.ts pipelinePhase,
// tarsserver focusListPhase).
func taskPhase(p focuspipeline.Pipeline) string {
	if p.FinishedAt != nil {
		return "finished"
	}
	stage, _ := p.Stage(p.Current)
	switch stage.Status {
	case focuspipeline.StatusActive:
		return "active"
	case focuspipeline.StatusBlocked:
		if p.OpenGate != focuspipeline.GateNone {
			return "blocked"
		}
		return "stopped"
	}
	return "finished"
}

// taskWaiting lists what waits on the developer: the open gate's card, then
// the undecided decision and finding cards WaitingOf names.
func taskWaiting(p focuspipeline.Pipeline) []taskCard {
	w := focuspipeline.WaitingOf(p)
	var out []taskCard
	if w.Gate != "" {
		for i := len(p.Cards) - 1; i >= 0; i-- {
			if c := p.Cards[i]; c.Kind == focuspipeline.CardGate && c.State != focuspipeline.CardDecided {
				out = append(out, taskCard{ID: c.ID, Kind: c.Kind, Stage: string(c.Stage), Title: c.Title})
				break
			}
		}
	}
	want := map[string]bool{}
	for _, id := range w.Cards {
		want[id] = true
	}
	for _, c := range p.Cards {
		if want[c.ID] {
			out = append(out, taskCard{ID: c.ID, Kind: c.Kind, Stage: string(c.Stage), Title: c.Title})
		}
	}
	return out
}

func taskPROf(pr focuspipeline.PRInfo) *taskPR {
	out := &taskPR{
		Number: pr.Number, URL: pr.URL, State: pr.State, MergeState: pr.MergeState,
		Head: pr.HeadOID, MergeCommit: pr.MergeOID, NoCI: pr.NoCI,
		Checks: pr.Checks,
	}
	for _, c := range pr.Checks {
		switch c.State {
		case focuspipeline.CheckPass, focuspipeline.CheckSkipped:
			out.ChecksPassed++
		case focuspipeline.CheckFail:
			out.ChecksFailed++
		default:
			out.ChecksPending++
		}
	}
	return out
}

// Values of taskNow.State.
const (
	nowFinished     = "finished"       // the task ended
	nowWaitingOnYou = "waiting_on_you" // a gate, card, tool approval or a stop needs the developer
	nowRunning      = "running"        // a turn is running and nothing waits on the developer
	nowIdle         = "idle"           // no turn, nothing waiting
	nowUnknown      = "unknown"        // activity could not be read, so a turn may be running
)

// taskNow is what the task is doing now. State is one of finished,
// waiting_on_you, running, idle, unknown.
type taskNow struct {
	State string `json:"state"`
	// Reasons says why the developer is waited on: gate:<name>, cards,
	// approval, stopped.
	Reasons []string `json:"reasons,omitempty"`
	// Turn is the running turn of the pipeline or its Q&A session; it is
	// reported even when the task waits on the developer.
	Turn *taskTurn `json:"turn,omitempty"`
	// Approvals are tool calls waiting for the developer's answer.
	Approvals []taskApproval `json:"approvals,omitempty"`
	// ActivityUnknown is set when /v1/chat/activity could not be read:
	// Turn and Approvals are then not known, not absent.
	ActivityUnknown bool `json:"activity_unknown,omitempty"`
}

type taskTurn struct {
	// Session is pipeline or qa.
	Session   string    `json:"session"`
	StartedAt time.Time `json:"started_at"`
}

type taskApproval struct {
	Tool string `json:"tool"`
	ID   string `json:"id"`
	// Kind is live (a running turn asks) or queued (an unattended run's
	// call in the ops queue).
	Kind string `json:"kind"`
	// Session is pipeline or qa.
	Session string `json:"session"`
}

// taskActivity is the part of GET /v1/chat/activity the facts read.
type taskActivity struct {
	Running []struct {
		SessionID string    `json:"session_id"`
		StartedAt time.Time `json:"started_at"`
	} `json:"running"`
	Pending []struct {
		RequestID string `json:"request_id"`
		SessionID string `json:"session_id"`
		ToolName  string `json:"tool_name"`
	} `json:"pending_approvals"`
	Queued []struct {
		ApprovalID string `json:"approval_id"`
		SessionID  string `json:"session_id"`
		ToolName   string `json:"tool_name"`
	} `json:"queued_approvals"`
}

// taskNowOf decides taskNow from the pipeline, what waits on the developer
// (taskWaiting) and the activity snapshot; act nil means the read failed.
// Order: finished, then waiting_on_you, then running, then idle. When a
// turn runs and something also waits on the developer, waiting_on_you wins
// and the turn is still reported. A failed read never gives idle.
func taskNowOf(p focuspipeline.Pipeline, waiting []taskCard, act *taskActivity) taskNow {
	if p.FinishedAt != nil {
		return taskNow{State: nowFinished}
	}
	n := taskNow{}
	which := func(id string) string {
		if id == "" {
			return ""
		}
		if id == p.SessionID {
			return "pipeline"
		}
		if id == p.QASessionID {
			return "qa"
		}
		return ""
	}
	if act == nil {
		n.ActivityUnknown = true
	} else {
		for _, r := range act.Running {
			if s := which(r.SessionID); s != "" && n.Turn == nil {
				n.Turn = &taskTurn{Session: s, StartedAt: r.StartedAt}
			}
		}
		for _, a := range act.Pending {
			if s := which(a.SessionID); s != "" {
				n.Approvals = append(n.Approvals, taskApproval{Tool: a.ToolName, ID: a.RequestID, Kind: "live", Session: s})
			}
		}
		for _, a := range act.Queued {
			if s := which(a.SessionID); s != "" {
				n.Approvals = append(n.Approvals, taskApproval{Tool: a.ToolName, ID: a.ApprovalID, Kind: "queued", Session: s})
			}
		}
	}
	if p.OpenGate != focuspipeline.GateNone {
		n.Reasons = append(n.Reasons, "gate:"+p.OpenGate)
	}
	for _, c := range waiting {
		if c.Kind != focuspipeline.CardGate {
			n.Reasons = append(n.Reasons, "cards")
			break
		}
	}
	if len(n.Approvals) > 0 {
		n.Reasons = append(n.Reasons, "approval")
	}
	if taskPhase(p) == "stopped" {
		n.Reasons = append(n.Reasons, "stopped")
	}
	switch {
	case len(n.Reasons) > 0:
		n.State = nowWaitingOnYou
	case n.Turn != nil:
		n.State = nowRunning
	case act == nil:
		n.State = nowUnknown
	default:
		n.State = nowIdle
	}
	return n
}

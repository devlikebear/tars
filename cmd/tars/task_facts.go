package main

import (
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
	OpenGate    string                     `json:"open_gate,omitempty"`
	Waiting     []taskCard                 `json:"waiting,omitempty"`
	Worktree    *taskWorktree              `json:"worktree,omitempty"`
	WorktreeEnd *focuspipeline.WorktreeEnd `json:"worktree_end,omitempty"`
	PR          *taskPR                    `json:"pr,omitempty"`
	// Checks is the latest verification round, each command with its exit
	// code.
	Checks      *focuspipeline.LastChecks `json:"checks,omitempty"`
	LastFailure *taskFailure              `json:"last_failure,omitempty"`
	GoalMode    *taskGoalMode             `json:"goal_mode,omitempty"`
	HandedOff   bool                      `json:"handed_off"`
	UpdatedAt   time.Time                 `json:"updated_at"`
	FinishedAt  *time.Time                `json:"finished_at,omitempty"`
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
		f.GoalMode = &taskGoalMode{Enabled: g.Enabled, Pushes: g.Pushes, MaxPushes: g.MaxPushes, EndReason: g.EndReason}
	} else if p.GoalAfterPlan {
		f.GoalMode = &taskGoalMode{AfterPlan: true}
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

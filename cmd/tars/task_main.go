package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	protocol "github.com/devlikebear/tars/pkg/tarsclient"
	"github.com/spf13/cobra"
)

// `tars task` is the door a Claude Code session hands work through
// (docs/decisions/beside-claude-code.md): start a focus pipeline on the
// current folder's HEAD with a written brief, and read back what the server
// recorded about it. It adds no transition: start is POST
// /v1/focus/pipelines, the rest read the pipeline JSON.

// Goal mode choices for `tars task start --goal-mode`.
const (
	taskGoalAfterPlan = "after-plan"
	taskGoalOn        = "on"
	taskGoalOff       = "off"
)

type taskStartOptions struct {
	goal, goalFile string
	done, doneFile string
	title          string
	cwd            string
	template       string
	checks         []string
	goalMode       string
	maxPushes      int
	// criticalStops has goal mode hold at a critical stop and go on once
	// it is answered, instead of ending.
	criticalStops bool
	// queue puts the task in the server's task queue (focus-first phase
	// 6): it starts now when a running slot is free, else in its turn.
	queue bool
	// tier pins every turn of the task to heavy|standard|light; execTier
	// sends only its execution turns (build, fixes) on one. "" = the
	// server's default.
	tier, execTier string
	// visualPlan asks for the plan as a picture at the plan gate
	// (wireframe|diagram). goalModeSet says --goal-mode was given: without
	// it a visual plan moves goal mode to after-plan, since goal mode from
	// the start approves the plan before anyone sees the picture.
	visualPlan  string
	goalModeSet bool
	// e2eWindow "regular" turns on delegated end-to-end checks ("e2e":
	// "auto") and has Aside run them in the profile's regular, signed-in
	// window instead of an incognito one. "" and "incognito" send nothing.
	e2eWindow string
}

// defaultTaskStart is `tars task start` with no flags: the task runs to
// its end by itself, the plan gate included, and calls its developer only
// for a critical stop (docs/decisions/focus-first-autonomy.md, A8).
func defaultTaskStart() taskStartOptions {
	return taskStartOptions{goalMode: taskGoalOn, criticalStops: true}
}

// taskAPI is the server the commands talk to; tests swap it.
type taskAPI interface {
	Do(ctx context.Context, method, path string, body any, out any) error
}

var newTaskAPI = func(opts clientOptions) taskAPI {
	// Starting a pipeline in a folder needs the admin token (any token
	// works under auth off), so the admin token goes first.
	token := strings.TrimSpace(opts.adminToken)
	if token == "" {
		token = strings.TrimSpace(opts.apiToken)
	}
	return protocol.New(protocol.Config{ServerURL: strings.TrimSpace(opts.serverURL), APIToken: token})
}

// taskGit runs git in dir; tests swap it.
var taskGit = func(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && len(exit.Stderr) > 0 {
			return "", fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(string(exit.Stderr)))
		}
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	return strings.TrimSpace(string(out)), nil
}

func newTaskCommand(stdout, stderr io.Writer) *cobra.Command {
	clientOpts := defaultClientOptions()
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "task",
		Short: "Hand a task to TARS and read back what happened to it",
		Long: "Hand a task off to the local TARS server, which finishes it on checks " +
			"(plan, build, review, pull request, merge), and read back the facts it recorded.",
	}
	cmd.PersistentFlags().StringVar(&clientOpts.serverURL, "server-url", clientOpts.serverURL, "tars server url")
	secretStringVar(cmd.PersistentFlags(), &clientOpts.apiToken, "api-token", "TARS_API_TOKEN", "api token")
	secretStringVar(cmd.PersistentFlags(), &clientOpts.adminToken, "admin-api-token", "TARS_ADMIN_API_TOKEN", "admin api token")
	cmd.PersistentFlags().BoolVar(&asJSON, "json", false, "print JSON")

	start := defaultTaskStart()
	startCmd := &cobra.Command{
		Use:   "start",
		Short: "Hand a task off, starting from this folder's HEAD and uncommitted changes",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			start.goalModeSet = cmd.Flags().Changed("goal-mode")
			return runTaskStart(cmd.Context(), stdout, stderr, newTaskAPI(clientOpts), start, asJSON)
		},
	}
	sf := startCmd.Flags()
	sf.StringVar(&start.goal, "goal", "", "what the task must achieve")
	sf.StringVar(&start.goalFile, "goal-file", "", "read the goal from a file (- for stdin)")
	sf.StringVar(&start.done, "done", "", "what was already done before the handoff")
	sf.StringVar(&start.doneFile, "done-file", "", "read what was already done from a file (- for stdin)")
	sf.StringArrayVar(&start.checks, "check", nil, "a shell command that must pass (repeatable); pinned, the plan cannot drop it")
	sf.StringVar(&start.title, "title", "", "task title (default: the goal's first line)")
	sf.StringVar(&start.cwd, "cwd", "", "the folder to work from (default: the current folder)")
	sf.StringVar(&start.template, "template", "", "focus template id (default: development)")
	sf.StringVar(&start.goalMode, "goal-mode", start.goalMode, "on (runs unattended, the plan included), after-plan (you approve the plan first), or off")
	sf.BoolVar(&start.criticalStops, "critical-stops", start.criticalStops, "in goal mode, hold at a critical stop and go on once answered instead of ending goal mode")
	sf.IntVar(&start.maxPushes, "max-pushes", 0, "goal mode's push budget (0 = the server's default)")
	sf.BoolVar(&start.queue, "queue", false, "put the task in the queue: it starts when a running slot is free (focus.max_running)")
	sf.StringVar(&start.tier, "tier", "", "run every turn of the task, plan and review included, on this tier: heavy, standard or light")
	sf.StringVar(&start.execTier, "exec-tier", "", "run the execution turns (build, fixes) on this tier: heavy, standard or light")
	sf.StringVar(&start.visualPlan, "visual-plan", "", "show the plan as a picture at the plan gate: wireframe or diagram (without --goal-mode, goal mode waits for your approval of the plan)")
	sf.StringVar(&start.e2eWindow, "e2e-window", "", "regular: run delegated end-to-end checks (turned on) in Aside's regular, signed-in window instead of an incognito one")

	statusCmd := &cobra.Command{
		Use:   "status <id>",
		Short: "Show where a task is: stage, gate, pull request, checks",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTaskShow(cmd.Context(), stdout, newTaskAPI(clientOpts), args[0], false, asJSON)
		},
	}
	resultCmd := &cobra.Command{
		Use:   "result <id>",
		Short: "Show every fact recorded about a task, including the last failure's output",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTaskShow(cmd.Context(), stdout, newTaskAPI(clientOpts), args[0], true, asJSON)
		},
	}
	var listAll bool
	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List tasks (unfinished ones unless --all)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runTaskList(cmd.Context(), stdout, newTaskAPI(clientOpts), listAll, asJSON)
		},
	}
	listCmd.Flags().BoolVar(&listAll, "all", false, "include finished tasks")

	watch := defaultTaskWatchOptions()
	watchCmd := &cobra.Command{
		Use:   "watch",
		Short: "Print one line per unfinished task (stage, goal mode, critical stop, PR, CI), then only what changes",
		Long: "Print one line per unfinished task from the facts the server recorded, then read again " +
			"whenever the server reports a change (and every 30 seconds) and print only the lines that changed. " +
			"A fact the server does not have prints as -. Runs no gh and asks no model. Ctrl-C stops it.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			opts := watch
			opts.asJSON = asJSON
			return runTaskWatch(ctx, stdout, stderr, newTaskAPI(clientOpts), opts)
		},
	}
	watchCmd.Flags().BoolVar(&watch.all, "all", false, "include finished tasks")
	watchCmd.Flags().BoolVar(&watch.once, "once", false, "print the current lines and exit")

	cmd.AddCommand(startCmd, statusCmd, resultCmd, listCmd, watchCmd)
	return cmd
}

// taskStartRequest is the body of POST /v1/focus/pipelines a handoff sends.
type taskStartRequest struct {
	Goal              string                      `json:"goal"`
	Title             string                      `json:"title,omitempty"`
	Cwd               string                      `json:"cwd"`
	Isolate           bool                        `json:"isolate"`
	WorktreeBase      string                      `json:"worktree_base"`
	Carry             string                      `json:"carry,omitempty"`
	Start             bool                        `json:"start"`
	Kickoff           string                      `json:"kickoff,omitempty"`
	Template          string                      `json:"template,omitempty"`
	Checks            *focuspipeline.PinnedChecks `json:"checks,omitempty"`
	GoalMode          bool                        `json:"goal_mode,omitempty"`
	GoalModeAfterPlan bool                        `json:"goal_mode_after_plan,omitempty"`
	GoalMaxPushes     int                         `json:"goal_max_pushes,omitempty"`
	CriticalStops     bool                        `json:"critical_stops,omitempty"`
	HandedOff         *focuspipeline.HandedOff    `json:"handed_off"`
	Tier              string                      `json:"tier,omitempty"`
	ExecTier          string                      `json:"exec_tier,omitempty"`
	VisualPlan        string                      `json:"visual_plan,omitempty"`
	E2E               string                      `json:"e2e,omitempty"`
	E2EWindow         string                      `json:"e2e_window,omitempty"`
}

type taskWorktreeBase struct {
	Ref      string `json:"ref,omitempty"`
	Commit   string `json:"commit"`
	Fallback string `json:"fallback,omitempty"`
	Carried  string `json:"carried,omitempty"`
}

// taskStarted is what `tars task start` answers.
type taskStarted struct {
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
	// Head is the commit the folder was on; Base is what the server
	// branched from. They differ only on a server too old to branch from
	// HEAD.
	Head string           `json:"head"`
	Base taskWorktreeBase `json:"base"`
	// Carry is the `git stash create` commit holding the uncommitted
	// changes sent along ("" when the tree was clean).
	Carry string `json:"carry,omitempty"`
	// Untracked counts files git does not track, which are not carried.
	Untracked int      `json:"untracked_not_carried,omitempty"`
	Checks    []string `json:"checks,omitempty"`
	GoalMode  string   `json:"goal_mode"`
	// VisualPlan is the picture asked for at the plan gate, "" for none.
	VisualPlan string   `json:"visual_plan,omitempty"`
	Warnings   []string `json:"warnings,omitempty"`
}

func runTaskStart(ctx context.Context, stdout, _ io.Writer, api taskAPI, opts taskStartOptions, asJSON bool) error {
	goal, err := taskText(opts.goal, opts.goalFile, "goal")
	if err != nil {
		return err
	}
	if goal == "" {
		return errors.New("a goal is required (--goal or --goal-file)")
	}
	done, err := taskText(opts.done, opts.doneFile, "done")
	if err != nil {
		return err
	}
	mode := strings.TrimSpace(opts.goalMode)
	if mode != taskGoalAfterPlan && mode != taskGoalOn && mode != taskGoalOff {
		return fmt.Errorf("--goal-mode must be after-plan, on or off, not %q", opts.goalMode)
	}
	visualPlan, ok := focuspipeline.CleanVisualPlan(opts.visualPlan)
	if !ok {
		return fmt.Errorf("--visual-plan must be wireframe or diagram, not %q", opts.visualPlan)
	}
	e2eWindow, ok := focuspipeline.CleanE2EWindow(opts.e2eWindow)
	if !ok {
		return fmt.Errorf("--e2e-window must be incognito or regular, not %q", opts.e2eWindow)
	}
	// The picture is for the plan gate: goal mode from the start would
	// approve the plan before anyone saw it.
	movedForPicture := visualPlan != "" && !opts.goalModeSet && mode == taskGoalOn
	if movedForPicture {
		mode = taskGoalAfterPlan
	}
	tier, err := taskTier("--tier", opts.tier)
	if err != nil {
		return err
	}
	execTier, err := taskTier("--exec-tier", opts.execTier)
	if err != nil {
		return err
	}
	cwd := strings.TrimSpace(opts.cwd)
	if cwd == "" {
		if cwd, err = os.Getwd(); err != nil {
			return err
		}
	}
	if cwd, err = filepath.Abs(cwd); err != nil {
		return err
	}
	if _, err := taskGit(ctx, cwd, "rev-parse", "--show-toplevel"); err != nil {
		return fmt.Errorf("%s is not in a git repository: %w", cwd, err)
	}
	head, err := taskGit(ctx, cwd, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return fmt.Errorf("the folder has no commit to start from: %w", err)
	}
	// A commit object of the uncommitted changes; neither the working tree
	// nor the stash list changes.
	carry, err := taskGit(ctx, cwd, "stash", "create")
	if err != nil {
		return err
	}
	untracked := 0
	if out, err := taskGit(ctx, cwd, "ls-files", "--others", "--exclude-standard"); err == nil && out != "" {
		untracked = len(strings.Split(out, "\n"))
	}

	var checks []string
	for _, c := range opts.checks {
		if c = strings.TrimSpace(c); c != "" {
			checks = append(checks, c)
		}
	}
	req := taskStartRequest{
		Goal: goal, Title: strings.TrimSpace(opts.title), Cwd: cwd,
		Isolate: true, WorktreeBase: "head", Carry: carry, Start: true,
		Kickoff:       taskKickoff(goal, done, head, carry != ""),
		Template:      strings.TrimSpace(opts.template),
		GoalMaxPushes: opts.maxPushes,
		HandedOff:     &focuspipeline.HandedOff{From: focuspipeline.HandedOffFromClaudeCode},
		Tier:          tier,
		ExecTier:      execTier,
		VisualPlan:    visualPlan,
	}
	if len(checks) > 0 {
		req.Checks = &focuspipeline.PinnedChecks{Verify: checks}
	}
	if e2eWindow != "" {
		req.E2E, req.E2EWindow = "auto", e2eWindow
	}
	switch mode {
	case taskGoalOn:
		req.GoalMode = true
	case taskGoalAfterPlan:
		req.GoalModeAfterPlan = true
	}
	req.CriticalStops = opts.criticalStops && mode != taskGoalOff
	var resp struct {
		SessionID    string                 `json:"session_id"`
		Pipeline     focuspipeline.Pipeline `json:"pipeline"`
		WorktreeBase *taskWorktreeBase      `json:"worktree_base"`
		Queued       bool                   `json:"queued"`
		QueueID      string                 `json:"queue_id"`
		Entry        struct {
			Position int `json:"position"`
		} `json:"entry"`
	}
	path := "/v1/focus/pipelines"
	if opts.queue {
		path = "/v1/focus/queue"
	}
	if err := api.Do(ctx, http.MethodPost, path, req, &resp); err != nil {
		return fmt.Errorf("start task: %w", err)
	}
	if resp.Queued {
		return writeTaskQueued(stdout, taskQueued{QueueID: resp.QueueID, Position: resp.Entry.Position, Head: head, Carry: carry, Untracked: untracked}, asJSON)
	}
	out := taskStarted{ID: resp.SessionID, Head: head, Carry: carry, Untracked: untracked, Checks: checks, GoalMode: mode, VisualPlan: visualPlan}
	if resp.WorktreeBase != nil {
		out.Base = *resp.WorktreeBase
	}
	if out.Base.Commit != head {
		out.Warnings = append(out.Warnings, fmt.Sprintf("the server branched from %s, not this folder's HEAD %s: it may be older than this CLI", shortSHA(out.Base.Commit), shortSHA(head)))
	}
	if carry != "" && out.Base.Carried != carry {
		out.Warnings = append(out.Warnings, "the server did not report carrying the uncommitted changes")
	}
	if e2eWindow != "" && resp.Pipeline.E2EWindow != e2eWindow {
		// The server keeps the window only when a checker was chosen; an
		// older server ignores the field.
		out.Warnings = append(out.Warnings, "the server did not keep the regular browser window: no end-to-end checker was found on that computer, or the server is older than this CLI")
	}
	if visualPlan != "" && mode == taskGoalOn {
		out.Warnings = append(out.Warnings, "goal mode approves the plan by itself, before anyone sees the picture: use --goal-mode after-plan to look first")
	}
	if untracked > 0 {
		out.Warnings = append(out.Warnings, fmt.Sprintf("%d untracked file(s) were not carried: commit or `git add` them first if the task needs them", untracked))
	}
	if asJSON {
		return writeTaskJSON(stdout, out)
	}
	fprintf(stdout, "task %s started\n", out.ID)
	fprintf(stdout, "base: %s (this folder's HEAD)\n", shortSHA(out.Base.Commit))
	if out.Base.Carried != "" {
		fprintf(stdout, "carried: uncommitted changes (%s), not committed in the task's worktree\n", shortSHA(out.Base.Carried))
	}
	if len(checks) > 0 {
		fprintf(stdout, "pinned checks: %s\n", strings.Join(checks, " · "))
	}
	switch mode {
	case taskGoalAfterPlan:
		fprintln(stdout, "goal mode: turns on when you approve the plan")
	case taskGoalOn:
		fprintln(stdout, "goal mode: on (no plan gate)")
	default:
		fprintln(stdout, "goal mode: off (every gate waits for you)")
	}
	if visualPlan != "" {
		note := ""
		if movedForPicture {
			note = " (so goal mode waits for the plan; --goal-mode on runs straight through)"
		}
		fprintf(stdout, "visual plan: %s at the plan gate%s\n", visualPlan, note)
	}
	if resp.Pipeline.E2EWindow == focuspipeline.E2EWindowRegular {
		fprintln(stdout, "end-to-end checks: delegated, in Aside's regular (signed-in) window")
	}
	if req.CriticalStops {
		fprintln(stdout, "critical stops: on (it holds and tells you when only you can settle something)")
	}
	for _, w := range out.Warnings {
		fprintf(stdout, "warning: %s\n", w)
	}
	fprintf(stdout, "read it back: tars task status %s\n", out.ID)
	return nil
}

// taskKickoff is the pipeline's first turn: the goal, then where the work
// starts and what the handing session already did.
func taskKickoff(goal, done, head string, carried bool) string {
	var b strings.Builder
	b.WriteString(goal)
	b.WriteString("\n\nThis task was handed off from a Claude Code session. Your worktree starts from that session's HEAD (")
	b.WriteString(shortSHA(head))
	b.WriteString(")")
	if carried {
		b.WriteString(", with its uncommitted changes applied and left uncommitted")
	}
	b.WriteString(".")
	if done != "" {
		b.WriteString("\n\nWhat was already done there:\n")
		b.WriteString(done)
	}
	return b.String()
}

func taskText(value, file, name string) (string, error) {
	if strings.TrimSpace(file) == "" {
		return strings.TrimSpace(value), nil
	}
	if strings.TrimSpace(value) != "" {
		return "", fmt.Errorf("give --%s or --%s-file, not both", name, name)
	}
	var raw []byte
	var err error
	if file == "-" {
		raw, err = io.ReadAll(os.Stdin)
	} else {
		raw, err = os.ReadFile(file)
	}
	if err != nil {
		return "", fmt.Errorf("read --%s-file: %w", name, err)
	}
	return strings.TrimSpace(string(raw)), nil
}

func runTaskShow(ctx context.Context, stdout io.Writer, api taskAPI, id string, full, asJSON bool) error {
	id = strings.TrimSpace(id)
	var p focuspipeline.Pipeline
	if err := api.Do(ctx, http.MethodGet, "/v1/focus/pipelines/"+url.PathEscape(id), nil, &p); err != nil {
		return fmt.Errorf("read task %s: %w", id, err)
	}
	// The session holds the title and the worktree; a server that will not
	// answer (a user token) still leaves the pipeline's facts.
	var sess struct {
		Title    string        `json:"title"`
		Worktree *taskWorktree `json:"worktree"`
	}
	_ = api.Do(ctx, http.MethodGet, "/v1/admin/sessions/"+url.PathEscape(id), nil, &sess)
	f := taskFactsOf(p, sess.Title, sess.Worktree, full)
	// A failed activity read leaves the running part unknown; it never
	// fails the command or reads as idle.
	var act *taskActivity
	var raw taskActivity
	if err := api.Do(ctx, http.MethodGet, "/v1/chat/activity", nil, &raw); err == nil {
		act = &raw
	}
	now := taskNowOf(p, f.Waiting, act)
	f.Now = &now
	if asJSON {
		return writeTaskJSON(stdout, f)
	}
	writeTaskFacts(stdout, f, full)
	return nil
}

type taskListItem struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Stage     string    `json:"stage"`
	Phase     string    `json:"phase"`
	OpenGate  string    `json:"open_gate,omitempty"`
	GoalMode  bool      `json:"goal_mode,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

func runTaskList(ctx context.Context, stdout io.Writer, api taskAPI, all, asJSON bool) error {
	var raw []struct {
		SessionID string    `json:"session_id"`
		Title     string    `json:"title"`
		Current   string    `json:"current"`
		OpenGate  string    `json:"open_gate"`
		GoalMode  bool      `json:"goal_mode"`
		Phase     string    `json:"phase"`
		UpdatedAt time.Time `json:"updated_at"`
	}
	if err := api.Do(ctx, http.MethodGet, "/v1/focus/pipelines", nil, &raw); err != nil {
		return fmt.Errorf("list tasks: %w", err)
	}
	items := []taskListItem{}
	for _, r := range raw {
		if !all && r.Phase == "finished" {
			continue
		}
		items = append(items, taskListItem{ID: r.SessionID, Title: r.Title, Stage: r.Current, Phase: r.Phase, OpenGate: r.OpenGate, GoalMode: r.GoalMode, UpdatedAt: r.UpdatedAt})
	}
	if asJSON {
		return writeTaskJSON(stdout, items)
	}
	if len(items) == 0 {
		fprintln(stdout, "no tasks")
		return nil
	}
	for _, it := range items {
		gate := ""
		if it.OpenGate != "" {
			gate = " gate=" + it.OpenGate
		}
		goal := ""
		if it.GoalMode {
			goal = " goal-mode"
		}
		fprintf(stdout, "%s  %-8s %-9s%s%s  %s\n", it.ID, it.Phase, it.Stage, gate, goal, it.Title)
	}
	return nil
}

func writeTaskFacts(w io.Writer, f taskFacts, full bool) {
	title := f.Title
	if title == "" {
		title = strings.SplitN(f.Goal, "\n", 2)[0]
	}
	fprintf(w, "task %s  %s\n", f.ID, title)
	line := "phase: " + f.Phase
	if f.Outcome != "" {
		line += " (" + f.Outcome + ")"
	}
	line += "   stage: " + f.Stage
	if f.OpenGate != "" {
		line += "   gate: " + f.OpenGate
	}
	fprintln(w, line)
	if f.Now != nil {
		fprintln(w, "now: "+taskNowLine(*f.Now))
	}
	if f.VerifyWaiting != nil {
		fprintln(w, "verify: "+verifyWaitLine(f.VerifyWaiting, time.Local))
	}
	if full {
		var stages []string
		for _, s := range f.Stages {
			name := s.ID
			if s.Label != "" {
				name = s.Label
			}
			stages = append(stages, name+"="+s.Status)
		}
		fprintf(w, "stages: %s\n", strings.Join(stages, " "))
	}
	if wt := f.Worktree; wt != nil {
		fprintf(w, "worktree: %s (branch %s, base %s)\n", wt.Path, wt.Branch, shortSHA(wt.BaseCommit))
	}
	if f.Isolation != "" {
		if where := isolationWhere(f); where != "" {
			fprintf(w, "isolation: %s (%s)\n", where, f.Isolation)
		} else {
			fprintf(w, "isolation: %s\n", f.Isolation)
		}
	}
	if e := f.WorktreeEnd; e != nil {
		fprintf(w, "worktree end: %s", e.Action)
		if e.Reason != "" {
			fprintf(w, " (%s)", e.Reason)
		}
		fprintln(w, "")
	}
	if pr := f.PR; pr != nil {
		fprintf(w, "pr: #%d %s %s", pr.Number, pr.State, pr.URL)
		if pr.NoCI {
			fprintln(w, "  ci: none")
		} else {
			fprintf(w, "  ci: %d passed, %d failed, %d pending\n", pr.ChecksPassed, pr.ChecksFailed, pr.ChecksPending)
		}
		if pr.MergeCommit != "" {
			fprintf(w, "merge commit: %s\n", pr.MergeCommit)
		}
		if full {
			for _, c := range pr.Checks {
				fprintf(w, "  ci %s: %s\n", c.State, c.Name)
			}
		}
	}
	if c := f.Checks; c != nil {
		fprintf(w, "checks (%s round %d):\n", c.Stage, c.Round)
		for _, r := range c.Results {
			if r.NotRun {
				fprintf(w, "  not run (stopped early)  %s\n", r.Command)
				continue
			}
			mark := "pass"
			if !r.Passed {
				mark = "FAIL"
			}
			fprintf(w, "  %s exit %d  %s\n", mark, r.ExitCode, r.Command)
		}
	}
	if lf := f.LastFailure; lf != nil {
		fprintf(w, "last failure: exit %d  %s", lf.ExitCode, lf.Command)
		if lf.TimedOut {
			fprint(w, " (timed out)")
		}
		fprintln(w, "")
		if lf.Check != nil {
			fprintf(w, "  expected: %s\n  seen: %s\n", lf.Check.Expected, lf.Check.Seen)
		}
		if full && lf.Excerpt != "" {
			fprintln(w, "  output (tail):")
			for _, l := range strings.Split(lf.Excerpt, "\n") {
				fprintf(w, "    %s\n", l)
			}
		}
	}
	if g := f.GoalMode; g != nil {
		switch {
		case g.AfterPlan:
			fprintln(w, "goal mode: turns on when the plan is approved")
		case g.Enabled && g.ResumeAt != nil:
			fprintf(w, "goal mode: on, waiting for the usage limit until %s, pushes %d/%d\n", g.ResumeAt.Local().Format("2006-01-02 15:04"), g.Pushes, g.MaxPushes)
		case g.Enabled:
			fprintf(w, "goal mode: on, pushes %d/%d\n", g.Pushes, g.MaxPushes)
		default:
			fprintf(w, "goal mode: ended (%s), pushes %d/%d\n", g.EndReason, g.Pushes, g.MaxPushes)
		}
	}
	if f.E2EWindow == focuspipeline.E2EWindowRegular {
		fprintln(w, "browser window: regular (signed-in)")
	}
	if len(f.GoalDismissed) > 0 {
		fprintf(w, "dismissed by goal mode (%d):\n", len(f.GoalDismissed))
		for _, d := range f.GoalDismissed {
			fprintf(w, "  %s\n", taskFindingLine(d))
		}
	}
	if c := f.Critical; c != nil {
		fprintf(w, "critical stop (%s): %s\n", c.Kind, c.Why)
		fprintf(w, "  answers: %s\n", strings.Join(c.Actions, ", "))
	}
	approvals := []taskApproval(nil)
	if f.Now != nil {
		approvals = f.Now.Approvals
	}
	if len(f.Waiting) > 0 || len(approvals) > 0 {
		fprintln(w, "waiting on you:")
		for _, c := range f.Waiting {
			fprintf(w, "  [%s %s] %s\n", c.Kind, c.ID, c.Title)
		}
		for _, a := range approvals {
			fprintf(w, "  [approval %s %s] %s\n", a.Kind, a.ID, a.Tool)
		}
	}
}

// taskFindingLine is one finding as "[low] a.go:12 — title": the place is
// left out when the finding names no file, the severity when it has none.
func taskFindingLine(d taskFinding) string {
	var b strings.Builder
	if d.Severity != "" {
		b.WriteString("[" + d.Severity + "] ")
	}
	if d.File != "" {
		b.WriteString(d.File)
		if d.Line > 0 {
			fmt.Fprintf(&b, ":%d", d.Line)
		}
		b.WriteString(" — ")
	}
	b.WriteString(d.Title)
	return b.String()
}

// taskNowLine is the one-line reading of taskNow.
func taskNowLine(n taskNow) string {
	session := func(s string) string {
		if s == "qa" {
			return "Q&A session"
		}
		return "pipeline session"
	}
	turn := ""
	if n.Turn != nil {
		turn = fmt.Sprintf("turn running in %s since %s", session(n.Turn.Session), n.Turn.StartedAt.Local().Format("15:04"))
	}
	switch n.State {
	case nowFinished:
		return "finished"
	case nowWaitingOnYou:
		var why []string
		for _, r := range n.Reasons {
			switch {
			case strings.HasPrefix(r, "gate:"):
				why = append(why, strings.TrimPrefix(r, "gate:")+" gate open")
			case r == "cards":
				why = append(why, "cards to decide")
			case r == "approval":
				why = append(why, "tool call needs approval")
			case r == "stopped":
				why = append(why, "stopped, needs Resume")
			}
		}
		line := "waiting on you — " + strings.Join(why, ", ")
		if turn != "" {
			line += "; " + turn
		}
		return line
	case nowRunning:
		return turn
	case nowUnknown:
		return "unknown (could not read activity)"
	}
	return "idle"
}

func writeTaskJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// isolationWhere says where the task works from the facts that say so: a
// live worktree, or a recorded worktree end (anything but "none" means one
// was there). Without either it cannot be told — the worktree may already
// be gone, or the session was not readable with this token — so it says
// nothing rather than guess "in the folder".
func isolationWhere(f taskFacts) string {
	if f.Worktree != nil {
		return "own worktree"
	}
	if e := f.WorktreeEnd; e != nil {
		if e.Action == "none" {
			return "in the folder"
		}
		return "own worktree"
	}
	return ""
}

func shortSHA(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

// taskQueued is what `tars task start --queue` reports for a task that
// waits in the queue.
type taskQueued struct {
	QueueID   string   `json:"queue_id"`
	Queued    bool     `json:"queued"`
	Position  int      `json:"position"`
	Head      string   `json:"head"`
	Carry     string   `json:"carry,omitempty"`
	Untracked int      `json:"untracked,omitempty"`
	Warnings  []string `json:"warnings,omitempty"`
}

func writeTaskQueued(w io.Writer, q taskQueued, asJSON bool) error {
	q.Queued = true
	if q.Carry != "" {
		q.Warnings = append(q.Warnings, "the uncommitted changes are carried only while this folder's HEAD stays where it is: the task fails to start if HEAD moves first")
	}
	if q.Untracked > 0 {
		q.Warnings = append(q.Warnings, fmt.Sprintf("%d untracked file(s) will not be carried: commit or `git add` them first if the task needs them", q.Untracked))
	}
	if asJSON {
		return writeTaskJSON(w, q)
	}
	fprintf(w, "task queued (%s), position %d: it starts when a running slot is free\n", q.QueueID, q.Position)
	for _, warning := range q.Warnings {
		fprintf(w, "warning: %s\n", warning)
	}
	fprintln(w, "see the queue on the focus board (/console/focus)")
	return nil
}

// taskTier checks a --tier or --exec-tier value before anything runs: ""
// (the server's default) or one of heavy, standard and light.
func taskTier(flag, raw string) (string, error) {
	tier := strings.ToLower(strings.TrimSpace(raw))
	switch tier {
	case "", "heavy", "standard", "light":
		return tier, nil
	}
	return "", fmt.Errorf("%s must be heavy, standard or light, not %q", flag, raw)
}

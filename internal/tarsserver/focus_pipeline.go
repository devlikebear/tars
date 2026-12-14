package tarsserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/devlikebear/tars/internal/bots"
	"github.com/devlikebear/tars/internal/focuschat"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/focusprobe"
	"github.com/devlikebear/tars/internal/ops"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/devlikebear/tars/internal/session"
	"github.com/devlikebear/tars/internal/sessionworktree"
	"github.com/devlikebear/tars/internal/skillhub"
	"github.com/rs/zerolog"
)

// Focus mode's server surface (docs/decisions/focus-mode.md, P1a).
//
// A pipeline is a sidecar of an ordinary chat session,
// <workspace>/sessions/<id>.pipeline.json:
//
//	POST /v1/focus/pipelines                      {goal, cwd, isolate, extra_dirs?, title?, kind?, kickoff?, start?, release_items?, release_since?} → 201 {session_id, pipeline, started}; 409 {error, session_id} when kind is release and the repository's release is still running. extra_dirs adds more folders the session can reach besides cwd, which stays the only active/isolated one
//	GET  /v1/focus/pipelines                      → [{session_id, title, goal, current, open_gate, needs_input, updated_at, waiting?, qa_session_id?}]
//	GET  /v1/focus/pipelines/{id}                 → pipeline
//	POST /v1/focus/pipelines/{id}/gates/{gate}    {action, note?, edits?, pr?, card_id?} → {pipeline, next_prompt}; 409 {error, pipeline} when the gate is not open, card_id is not the open gate's card, or approving merge finds the PR head moved (the probe it runs first closes G4)
//	POST /v1/focus/pipelines/{id}/cards/{card}    {state, decision?} → {pipeline, next_prompt}
//	POST /v1/focus/pipelines/{id}/cards/{card}/reopen {note?} → {pipeline, next_prompt} (focus_reopen.go)
//	POST /v1/focus/pipelines/{id}/findings        {title, scenario?, file?, line?, severity?, decision?} → 201 {pipeline, next_prompt, card_id}; the developer's own finding joins the review triage or the pr_review fix round (decision "fix" = decided from the start); 400 without a title, 409 {error, pipeline} outside those stages or behind a blocked/merge gate; allowed while a turn runs (focus_finding.go)
//	POST /v1/focus/pipelines/{id}/advance         {stage} → {pipeline, next_prompt}; 409 unless stage is the active current one with no gate open
//	POST /v1/focus/pipelines/{id}/stop            → {pipeline, next_prompt: ""}; 409 when already finished or stopped
//	POST /v1/focus/pipelines/{id}/resume          → {pipeline, next_prompt}; reopens the gate the stop closed, or sends a turn that continues the stage (focuspipeline/resume.go); 409 when not stopped or a turn is running
//	POST /v1/focus/pipelines/{id}/cleanup         {action?: "keep"|"discard"} → {pipeline, worktree_end}; finishes the session worktree a stopped or finished pipeline leaves behind (action defaults to "keep"); 409 while the pipeline is still active or a gate is open (focus_pr_poll.go's cleanupWorktree)
//	GET  /v1/focus/pipelines/{id}/cleanup-plan?action=archive|delete, POST …/archive|delete {token, force?, leave_out?}, POST …/unarchive — archive or delete a task with its worktree, branches (local and its PR's remote), temporary folders and artifacts; admin only, never for a phone (focus_task_cleanup.go). GET /v1/focus/pipelines leaves archived tasks out; ?archived=1 lists only them
//	POST /v1/focus/pipelines/{id}/qa              {card_id, question} → 202 {qa_session_id, turn} (focus_qa.go)
//	POST /v1/focus/pipelines/{id}/goal            {enabled, max_pushes?} → {pipeline}; turning it on needs the admin token (focus_goal.go)
//	POST /v1/focus/pipelines/{id}/plan            {goal?, verify?, e2e?, e2e_setup?, e2e_teardown?} → {pipeline, changed}; edits the approved plan, 409 before G1 or once finished (focus_plan_edit.go)
//	POST /v1/focus/pipelines also takes verify_promotion: true — once the pipeline finishes merged, record its fixed findings in the repository's recurrence ledger and propose checks for those that keep coming back as a new pipeline (400 outside a git repository or for a release, 503 without the focus_harness role, checkpoints or the OS sandbox) (focus_promotion.go)
//	POST /v1/focus/pipelines also takes harness_proposal: true — once the pipeline finishes merged, propose harness changes from its facts as a new pipeline (400 outside a git repository or for a release, 503 when the server cannot run it) (focus_harness.go)
//	GET  /v1/focus/templates                      → {templates, diagnostics, hub: {id: version} of the TARS Hub ones, dir}; POST /v1/focus/pipelines takes {template, goal_mode, goal_max_pushes, e2e, second_opinion?: {tier}} — second_opinion opts in to the second opinion review (heavy|standard|light; 400 when the tier cannot be used, 503 when the server cannot run it, second_opinion_warning "same_model_as_chat" in the 201) (focus_second_opinion.go)
//	POST /v1/focus/templates/draft                {request, base_id?, draft?} → AI-drafted save/delete (focus_template_edit.go); PUT/DELETE /v1/focus/templates/{id} actually save or remove
//
// Every chat turn of a session with a pipeline gets the stage's guidance
// appended to the user message as a <focus-stage> block, and the reply's
// <focus-*> blocks advance the pipeline after the turn, reported on the
// chat stream as a "pipeline" event. From P2 the server carries out what
// the pipeline asks for next (focusDriver): it runs the plan's verification
// after a build turn and starts the next turn itself; next_prompt is only
// shown.
//
// Who sends the first turn (kickoff, or goal without one): creating a
// pipeline does not start it. By default the caller sends it as an ordinary
// chat turn on session_id — the console does, because its first turn can
// carry pasted images the create request has no field for. A caller with
// no chat client of its own (a script, the desktop shell) passes
// start: true and the server driver sends it, exactly as it sends every
// later turn; the response then says started: true and the pipeline holds
// the text as pending_turn until that turn completes. A client that sends
// first turns itself must not send one to a pipeline with pending_turn set.
// A pipeline in goal mode gets its first turn from the goal watcher either
// way.

const (
	focusStageOpen  = "<focus-stage>"
	focusStageClose = "</focus-stage>"
	// focusTitleRunes caps a session title made from the goal.
	focusTitleRunes = 60
)

// focusStoreFor is the pipeline store next to a session store's sessions.
func focusStoreFor(sessions *session.Store) *focuspipeline.Store {
	if sessions == nil {
		return nil
	}
	return focuspipeline.NewStore(filepath.Join(sessions.WorkspaceDir(), "sessions"))
}

// focusTurnMark records the stage a turn's guidance was built for. Only a
// marked turn feeds the pipeline, and only while the pipeline is still at
// that stage and iteration: a reply that ends after the developer approved
// or passed the stage belongs to no stage that is open any more.
type focusTurnMark struct {
	Stage     focuspipeline.StageID
	Iteration int
	// Gate is the gate open when the guidance was built: a turn started at
	// a question gate completes as a question even after the gate closes.
	Gate string
	// FixBeforeState is the session's working tree fingerprint
	// (focusprobe.WorkTreeState) read right before a review stage's fix
	// turn (tars dogfooding fix #2), "" otherwise (not a fix turn, or the
	// read failed) — focusAfterTurn compares it to a second read to prove,
	// from git state and never from the turn's own report, that a fix
	// turn changed nothing.
	FixBeforeState string
	// Attempt is a bot's turn's attempt id (focus_bot_attempt.go): its
	// result is recorded only while it is the pipeline's current attempt.
	Attempt string
}

// errFocusStaleTurn aborts an update for a turn whose stage has moved on.
var errFocusStaleTurn = errors.New("focus: turn belongs to an earlier stage")

// focusQuestionGateKey carries, on a server turn's context, the question
// gate its decision answers were given at (Action.QuestionGate).
type focusQuestionGateKey struct{}

func withFocusQuestionGate(ctx context.Context, gate string) context.Context {
	if gate == "" {
		return ctx
	}
	return context.WithValue(ctx, focusQuestionGateKey{}, gate)
}

func focusQuestionGateFrom(ctx context.Context) string {
	gate, _ := ctx.Value(focusQuestionGateKey{}).(string)
	return gate
}

// appendFocusGuidanceTo puts the current stage's instructions after the
// user's message as one <focus-stage> block when p is active, and returns
// the mark the turn carries to focusAfterTurn (nil when no guidance was
// added). Unlike <console-context> it has no size cap: the block format it
// quotes must arrive whole. Slash commands keep their arguments clean and do
// not feed the pipeline.
//
// A turn that is the developer's question at questionGate (decision answers
// given there) gets that gate's guidance and is marked with it, even when
// the gate was decided before the turn started.
func appendFocusGuidanceTo(p focuspipeline.Pipeline, message string, sessions *session.Store, sessionID, questionGate string, logger zerolog.Logger) (string, *focusTurnMark) {
	if strings.HasPrefix(strings.TrimSpace(message), "/") {
		return message, nil
	}
	p = focusRecordBaseCommit(sessions, sessionID, p, logger)
	guidance := strings.TrimSpace(strings.ReplaceAll(focuspipeline.QuestionGuidance(p, questionGate), focusStageClose, ""))
	if guidance == "" {
		return message, nil
	}
	if p.Stopped() {
		// Only the note that it is stopped: no turn mark, since nothing
		// the turn says moves a stopped pipeline.
		return strings.TrimRight(message, "\n") + "\n\n" + focusStageOpen + "\n" + guidance + "\n" + focusStageClose, nil
	}
	stage, _ := p.Stage(p.Current)
	mark := &focusTurnMark{Stage: stage.ID, Iteration: stage.Iteration, Gate: p.OpenGate}
	if questionGate != "" {
		mark.Gate = questionGate
	}
	if p.CurrentKind() == focuspipeline.StageReview && p.Review.Fixing && p.Review.FixingInstructed {
		// The turn about to run is a fix turn started by the developer's
		// instruct note on the review blocked gate: read the working tree
		// now, before it runs, so focusAfterTurn can prove by git state
		// whether it changed anything (tars dogfooding fix #2). The other
		// two fix-turn origins (an accepted finding, a verification
		// failure) are not read here — focuspipeline.reviewTurnAction
		// only honors FixUnchanged for a FixingInstructed turn anyway.
		// CurrentKind(), not Current: a review-kind stage can sit under a
		// non-default id (the writing template's "revise", research's
		// "check") and the pure state machine dispatches on kind too
		// (verification.go's applyBlockedGate) — comparing the literal id
		// here left those templates' review stages never captured, so
		// fix #2 never engaged for them (tars dogfooding fix #2 review
		// finding f1).
		if dir, dirErr := sessions.GetCurrentDir(sessionID); dirErr == nil && strings.TrimSpace(dir) != "" {
			if state, stateErr := focusprobe.WorkTreeState(context.Background(), dir); stateErr == nil {
				mark.FixBeforeState = state
			} else {
				logger.Debug().Err(stateErr).Str("session_id", sessionID).Msg("focus: work tree state before fix turn failed")
			}
		}
	}
	focusNoteScriptTurn(p, sessions, sessionID, logger)
	return strings.TrimRight(message, "\n") + "\n\n" + focusStageOpen + "\n" + guidance + "\n" + focusStageClose, mark
}

// focusFixUnchanged reads the working tree again after a review stage's
// fix turn and reports whether it matches mark.FixBeforeState — the
// server's git-state proof (tars dogfooding fix #2), never the turn's own
// report, that the turn changed nothing. false (unknown or not a tracked
// fix turn) keeps today's behavior: the turn still counts as having fixed
// something.
func focusFixUnchanged(sessions *session.Store, sessionID string, mark *focusTurnMark, logger zerolog.Logger) bool {
	if mark == nil || strings.TrimSpace(mark.FixBeforeState) == "" {
		return false
	}
	dir, err := sessions.GetCurrentDir(sessionID)
	if err != nil || strings.TrimSpace(dir) == "" {
		return false
	}
	after, err := focusprobe.WorkTreeState(context.Background(), dir)
	if err != nil {
		logger.Debug().Err(err).Str("session_id", sessionID).Msg("focus: work tree state after fix turn failed")
		return false
	}
	return after == mark.FixBeforeState
}

// focusAfterTurn feeds a completed turn's reply to the session's pipeline
// and returns the action the pipeline asks for next. ok is false when the
// turn carried no mark, the pipeline has moved past the marked stage, or
// there is no pipeline (or it could not be updated). audit records a
// <focus-plan-edit> block that goal mode refused (nil records none).
func focusAfterTurn(sessions *session.Store, sessionID, transcriptPath, reply string, mark *focusTurnMark, now time.Time, audit func(ops.AutomationAuditEntry), logger zerolog.Logger) (focuspipeline.Pipeline, focuspipeline.Action, bool) {
	none := focuspipeline.Action{Kind: focuspipeline.ActionNone}
	store := focusStoreFor(sessions)
	if store == nil || mark == nil {
		return focuspipeline.Pipeline{}, none, false
	}
	turn := countUserTurns(transcriptPath)
	blocks := focusEnrichFindings(sessions, sessionID, focuspipeline.ParseBlocks(reply))
	// Read outside the pipeline store's lock, like focusEnrichFindings:
	// only when mark came from a fix turn (FixBeforeState set).
	fixUnchanged := focusFixUnchanged(sessions, sessionID, mark, logger)
	next := none
	var locked []string
	p, ok, err := store.Update(sessionID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		if stage, _ := p.Stage(p.Current); stage.ID != mark.Stage || stage.Iteration != mark.Iteration {
			return p, errFocusStaleTurn
		}
		// The machine refuses the block itself (EditPlanByAgent, a notice
		// card); this only learns that it will, for the audit.
		if blocks.PlanEdit != nil && p.Active() {
			locked = focuspipeline.GoalModeLockedFields(p, *blocks.PlanEdit)
		}
		ev := focuspipeline.Event{
			Kind:         focuspipeline.EventTurnCompleted,
			Turn:         turn,
			Blocks:       blocks,
			QuestionGate: mark.Gate,
			FixUnchanged: fixUnchanged,
		}
		if p.HasBots() {
			// Only its own attempt's result, and the cards say which bot.
			updated, act, err := focuspipeline.ApplyBotTurn(p, mark.Attempt, ev, now)
			if errors.Is(err, focuspipeline.ErrStaleAttempt) {
				return p, errFocusStaleTurn
			}
			next = act
			return updated, err
		}
		updated, act, err := focuspipeline.Apply(p, ev, now)
		next = act
		return updated, err
	})
	if errors.Is(err, errFocusStaleTurn) {
		logger.Debug().Str("session_id", sessionID).Str("stage", string(mark.Stage)).Msg("focus: reply ignored, its stage has moved on")
		return focuspipeline.Pipeline{}, none, false
	}
	if err != nil {
		logger.Warn().Err(err).Str("session_id", sessionID).Msg("focus: update pipeline after turn failed")
		return focuspipeline.Pipeline{}, none, false
	}
	switch {
	case ok && len(locked) > 0:
		focusAuditGoalModeRejection(audit, "focus_turn", sessionID, locked)
	case ok && blocks.PlanEdit != nil:
		// Outside the pipeline store's lock, like focusWritePlanTasks.
		focusPlanEdited(sessions, p, "focus_turn", nil, logger)
	}
	return p, next, ok
}

// focusNextPrompt is the prompt of a send_turn action, "" otherwise: shown
// to the developer, sent by the server.
func focusNextPrompt(act focuspipeline.Action) string {
	if act.Kind == focuspipeline.ActionSendTurn {
		return act.Prompt
	}
	return ""
}

// countUserTurns is the 1-based number of the transcript's latest turn.
func countUserTurns(transcriptPath string) int {
	messages, err := session.ReadMessages(transcriptPath)
	if err != nil {
		return 0
	}
	n := 0
	for _, m := range messages {
		if m.Role == "user" {
			n++
		}
	}
	return n
}

// focusPipelineCleanup is the session delete hook that removes the
// session's pipeline file. It runs under the session index lock and only
// removes one file.
func focusPipelineCleanup(sessions *session.Store, logger zerolog.Logger) func(string) {
	store := focusStoreFor(sessions)
	return func(sessionID string) {
		p, ok, err := store.Get(sessionID)
		if err != nil {
			// It may hold the only list of its older hidden sessions: keep
			// it. Its private sessions are found by their saved owner.
			logger.Warn().Err(err).Str("session_id", sessionID).Msg("focus: kept the unreadable pipeline of a deleted session")
		} else if err := store.Delete(sessionID); err != nil {
			logger.Warn().Err(err).Str("session_id", sessionID).Msg("focus: delete pipeline of deleted session failed")
		}
		var hidden []string
		if ok {
			hidden = focusHiddenSessions(p)
		}
		// The hook runs under the session index lock: delete the sessions
		// the pipeline owns after it is released.
		go deleteFocusOwnedSessions(sessions, sessionID, hidden, logger)
	}
}

// deleteFocusOwnedSessions deletes what a deleted pipeline session owned:
// its private sessions, by their saved owner, and hidden sessions its
// pipeline listed before private sessions existed.
func deleteFocusOwnedSessions(sessions *session.Store, owner string, hidden []string, logger zerolog.Logger) {
	if _, err := sessions.DeletePrivateOwnedBy(owner); err != nil {
		logger.Warn().Err(err).Str("session_id", owner).Msg("focus: delete private sessions of deleted session failed")
	}
	for _, id := range hidden {
		if err := sessions.Delete(id); err != nil && !isSessionNotFound(err) {
			logger.Warn().Err(err).Str("session_id", id).Msg("focus: delete hidden session of deleted session failed")
		}
	}
}

// focusHiddenSessions are the worker sessions a pipeline made: its Q&A
// session and its second opinion session.
func focusHiddenSessions(p focuspipeline.Pipeline) []string {
	var out []string
	if qa := strings.TrimSpace(p.QASessionID); qa != "" {
		out = append(out, qa)
	}
	if p.SecondOpinion != nil {
		if so := strings.TrimSpace(p.SecondOpinion.SessionID); so != "" {
			out = append(out, so)
		}
	}
	return out
}

// interruptFocusPipelines runs at startup, before any driver run: a
// pipeline the previous server left mid-step (verification awaited, a turn
// owed) gets the blocked "interrupted" gate instead of resuming silently,
// so the developer decides — retry resumes the cut-off step.
func interruptFocusPipelines(sessions *session.Store, now time.Time, logger zerolog.Logger) int {
	store := focusStoreFor(sessions)
	if store == nil {
		return 0
	}
	list, err := store.List()
	if err != nil {
		logger.Warn().Err(err).Msg("focus: list pipelines for interrupted runs failed")
		return 0
	}
	count := 0
	for _, listed := range list {
		interrupted := false
		_, _, err := store.Update(listed.SessionID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
			next, ok := focuspipeline.Interrupt(p, now)
			interrupted = ok
			return next, nil
		})
		if err != nil {
			logger.Warn().Err(err).Str("session_id", listed.SessionID).Msg("focus: mark interrupted pipeline failed")
			continue
		}
		if interrupted {
			count++
		}
	}
	return count
}

// sweepOrphanFocusPipelines removes pipelines whose session is gone (deleted
// while the server was down, or before this cleanup existed).
func sweepOrphanFocusPipelines(sessions *session.Store, logger zerolog.Logger) int {
	store := focusStoreFor(sessions)
	if store == nil {
		return 0
	}
	list, err := store.List()
	if err != nil {
		logger.Warn().Err(err).Msg("focus: list pipelines for sweep failed")
		return 0
	}
	removed := 0
	for _, p := range list {
		if _, err := sessions.Get(p.SessionID); err == nil || !isSessionNotFound(err) {
			continue
		}
		deleteFocusOwnedSessions(sessions, p.SessionID, focusHiddenSessions(p), logger)
		if err := store.Delete(p.SessionID); err == nil {
			removed++
		}
	}
	// Private sessions whose owner went without its cleanup, as with an
	// older TARS. Only an owner missing from a readable index counts.
	if _, err := sessions.SweepOrphanPrivate(); err != nil {
		logger.Warn().Err(err).Msg("focus: sweep private sessions without an owner failed")
	}
	return removed
}

// focusAPI serves /v1/focus/pipelines.
type focusAPI struct {
	sessions  *session.Store
	worktrees *chatWorktrees
	// driver runs the next turn a gate, card or advance action asks for.
	driver *focusDriver
	logger zerolog.Logger
	now    func() time.Time
	// qaMu makes finding or creating a pipeline's Q&A session one step.
	qaMu sync.Mutex
	// board remembers board task requests (focus_board_task.go).
	board focusBoardRequests
}

func newFocusPipelineHandler(sessions *session.Store, worktrees *chatWorktrees, driver *focusDriver, logger zerolog.Logger) http.Handler {
	api := &focusAPI{sessions: sessions, worktrees: worktrees, driver: driver, logger: logger, now: time.Now}
	if driver != nil {
		// A harness proposal opens its pipeline through this API's create
		// path (focus_harness.go).
		driver.openPipeline = focusOpenPipeline(api)
		if sessions != nil {
			driver.queue = newFocusQueue(api, driver, sessions.WorkspaceDir(), driver.maxRunning, logger)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/focus/pipelines", api.list)
	mux.HandleFunc("POST /v1/focus/pipelines", api.create)
	mux.HandleFunc("POST /v1/focus/board/tasks", api.boardTask)
	mux.HandleFunc("GET /v1/focus/board", api.boardState)
	mux.HandleFunc("POST /v1/focus/board/chat", api.boardChat)
	mux.HandleFunc("GET /v1/focus/pipelines/{id}", api.get)
	mux.HandleFunc("POST /v1/focus/pipelines/{id}/gates/{gate}", api.gate)
	mux.HandleFunc("POST /v1/focus/pipelines/{id}/cards/{card}", api.card)
	mux.HandleFunc("POST /v1/focus/pipelines/{id}/findings", api.addFinding)
	mux.HandleFunc("POST /v1/focus/pipelines/{id}/advance", api.advance)
	mux.HandleFunc("POST /v1/focus/pipelines/{id}/stop", api.stop)
	mux.HandleFunc("POST /v1/focus/pipelines/{id}/resume", api.resume)
	mux.HandleFunc("GET /v1/focus/pipelines/{id}/held", api.held)
	mux.HandleFunc("POST /v1/focus/pipelines/{id}/recover", api.recover)
	mux.HandleFunc("POST /v1/focus/pipelines/{id}/cleanup", api.cleanup)
	mux.HandleFunc("GET /v1/focus/pipelines/{id}/cleanup-plan", api.cleanupPlanRoute)
	mux.HandleFunc("POST /v1/focus/pipelines/{id}/archive", api.archiveRoute)
	mux.HandleFunc("POST /v1/focus/pipelines/{id}/unarchive", api.unarchiveRoute)
	mux.HandleFunc("POST /v1/focus/pipelines/{id}/delete", api.deleteRoute)
	mux.HandleFunc("POST /v1/focus/pipelines/{id}/qa", api.qa)
	mux.HandleFunc("POST /v1/focus/pipelines/{id}/goal", api.goal)
	mux.HandleFunc("POST /v1/focus/pipelines/{id}/critical", api.critical)
	mux.HandleFunc("POST /v1/focus/pipelines/{id}/instruct", api.instruct)
	mux.HandleFunc("POST /v1/focus/pipelines/{id}/cards/{card}/reopen", api.reopen)
	mux.HandleFunc("POST /v1/focus/pipelines/{id}/plan", api.planEdit)
	mux.HandleFunc("POST /v1/focus/pipelines/{id}/engine", api.engineReserve)
	mux.HandleFunc("POST /v1/focus/pipelines/{id}/engine/cancel", api.engineCancel)
	mux.HandleFunc("GET /v1/focus/queue", api.queueList)
	mux.HandleFunc("POST /v1/focus/queue", api.queueAdd)
	mux.HandleFunc("PATCH /v1/focus/queue/{id}", api.queueMove)
	mux.HandleFunc("DELETE /v1/focus/queue/{id}", api.queueCancel)
	mux.HandleFunc("POST /v1/focus/queue/{id}/start", api.queueStart)
	mux.HandleFunc("GET /v1/focus/templates", api.templates)
	mux.HandleFunc("GET /v1/focus/folders", api.folders)
	mux.HandleFunc("GET /v1/focus/exec-report", api.execReport)
	mux.HandleFunc("GET /v1/focus/engines", api.engines)
	mux.HandleFunc("GET /v1/focus/answer-report", api.answerReport)
	registerEasyProjects(mux, api, logger)
	registerFocusChats(mux, api)
	return mux
}

func (a *focusAPI) store() *focuspipeline.Store { return focusStoreFor(a.sessions) }

type focusCreateRequest struct {
	Goal string `json:"goal"`
	Cwd  string `json:"cwd"`
	// Isolate is three-state: nil (left out) lets the server decide
	// (focuspipeline.IsolationFor — a git folder and a template with a pr
	// stage are isolated), true or false is the caller's own choice.
	Isolate *bool `json:"isolate,omitempty"`
	// ExtraDirs adds more folders the pipeline's session can reach
	// (registered work dirs) besides Cwd, which stays the only active cwd —
	// isolation, the git/PR probe and the release train all work from Cwd.
	ExtraDirs []string `json:"extra_dirs,omitempty"`
	Title     string   `json:"title,omitempty"`
	// Kind is "" (feature work) or "release" (started from the release
	// train, which never lists release pipelines).
	Kind string `json:"kind,omitempty"`
	// Kickoff is the first turn when it says more than the goal; stage
	// guidance repeats only the goal.
	Kickoff string `json:"kickoff,omitempty"`
	// Start has the server driver send the first turn (Kickoff, else Goal)
	// instead of leaving it to the caller. The console leaves it off: it
	// sends the first turn itself, with the goal field's attachments.
	Start bool `json:"start,omitempty"`
	// Template is the id of the pipeline's template (GET
	// /v1/focus/templates); empty is the development one.
	Template string `json:"template,omitempty"`
	// GoalMode starts the pipeline in goal mode (focus_goal.go), with
	// GoalMaxPushes as its push budget (0 = the default).
	GoalMode      bool `json:"goal_mode,omitempty"`
	GoalMaxPushes int  `json:"goal_max_pushes,omitempty"`
	// GoalModeAfterPlan keeps the plan gate for the developer and turns
	// goal mode on the moment they approve the plan (the default of `tars
	// task start`, docs/decisions/beside-claude-code.md). Admin only, like
	// GoalMode.
	GoalModeAfterPlan bool `json:"goal_mode_after_plan,omitempty"`
	// CriticalStops has goal mode hold at a critical stop and go on once
	// it is answered, instead of ending (focus_critical.go). Needs GoalMode
	// or GoalModeAfterPlan. Off unless asked for.
	CriticalStops bool `json:"critical_stops,omitempty"`
	// HandedOff marks a task another agent handed off (`tars task start`):
	// the pipeline then keeps each check's exit code for it to read back.
	HandedOff *focuspipeline.HandedOff `json:"handed_off,omitempty"`
	// FromChat is the focus chat the task was made from (docs/plans/
	// focus-chat W4): it must be one, the pipeline keeps its id and the
	// chat's record lists the task. FromChatBackground rides once on the
	// first turn as a <from-chat> block (C5).
	FromChat           string `json:"from_chat,omitempty"`
	FromChatBackground string `json:"from_chat_background,omitempty"`
	// E2ERaw is the request's "e2e": true opts the pipeline in to
	// end-to-end goals run through computer_use (focus_e2e.go); "auto"
	// turns on delegated checks (focus_e2e_delegated.go) when the template
	// touches a web UI and a checker is installed, and nothing otherwise.
	// Off unless asked for: the plan's verify commands are the checks.
	// Read by readE2E into E2E and e2eAuto.
	E2ERaw json.RawMessage `json:"e2e,omitempty"`
	E2E    bool            `json:"-"`
	// e2eAuto is "e2e": "auto".
	e2eAuto bool
	// E2EWindow "regular" opts the pipeline's delegated checks in to
	// Aside's regular, signed-in window (focus_e2e_window.go); "" and
	// "incognito" are the private window. Needs "e2e": "auto" and an admin
	// at the desk; a phone never sends it.
	E2EWindow string `json:"e2e_window,omitempty"`
	// Checks pins verify commands and (with E2E) end-to-end goals, setup
	// and teardown: every plan carries them and no edit removes them
	// (focuspipeline/pinned.go). Absent pins nothing.
	Checks *focuspipeline.PinnedChecks `json:"checks,omitempty"`
	// SecondOpinion opts the pipeline in to the second opinion review
	// (focus_second_opinion.go): {tier: heavy|standard|light}. Absent is off.
	SecondOpinion *focusSecondOpinionRequest `json:"second_opinion,omitempty"`
	// HarnessProposal opts the pipeline in to a harness proposal once it
	// finishes merged (focus_harness.go). Off unless asked for.
	HarnessProposal bool `json:"harness_proposal,omitempty"`
	// VerifyPromotion opts the pipeline in to verify promotion once it
	// finishes merged (focus_promotion.go). Off unless asked for.
	VerifyPromotion bool `json:"verify_promotion,omitempty"`
	// VisualPlan opts the pipeline in to a visual plan the person reads at
	// the plan gate (focuspipeline/visual_plan.go): "wireframe" or
	// "diagram". Empty is off.
	VisualPlan string `json:"visual_plan,omitempty"`
	// ExecTier opts the pipeline in to running its execution turns (build,
	// fix rounds) on heavy|standard|light (focus_exec_tier.go). Empty is
	// off: every turn on the session's tier.
	ExecTier string `json:"exec_tier,omitempty"`
	// Tier (heavy|standard|light) pins the pipeline's session to that tier
	// when it is created, so every turn of the task — plan and review
	// included — runs on it (focus_session_tier.go). Only an admin at this
	// computer may send it; a phone never. Empty pins nothing.
	Tier string `json:"tier,omitempty"`
	// Engine is the engine ref every turn of the task runs on, "auto" for
	// the tiers, empty for the development role default
	// (focus_task_engine.go). Admin at this computer only; never a phone.
	Engine string `json:"engine,omitempty"`
	// WorktreeBase is "" (a feature pipeline's isolated worktree branches
	// from the fetched remote default branch, a release from HEAD) or
	// "head" (from the folder's HEAD, no fetch).
	WorktreeBase string `json:"worktree_base,omitempty"`
	// Carry is a commit made by `git stash create` in the folder, on its
	// current HEAD: the developer's uncommitted changes, applied
	// uncommitted in the isolated worktree. Needs Isolate and
	// WorktreeBase "head".
	Carry string `json:"carry,omitempty"`
	// harnessFrom marks a pipeline the server opens as a harness proposal;
	// never read from a request.
	harnessFrom *focuspipeline.HarnessSource
	// memoryFrom marks a pipeline the server opens to promote a development
	// memory to a rule (focus_memory.go); never read from a request.
	memoryFrom *focuspipeline.MemorySource
	// saveVersion has the server save the finished work as a version (an
	// easy-mode project, easy_projects.go); never read from a request.
	saveVersion bool
	// goalAfterPlan turns goal mode on when the plan is approved (an
	// easy-mode project); never read from a request.
	goalAfterPlan bool
	// goalBy names who turned goal mode on when it is not the admin: "phone"
	// for a paired phone's create (focus_device.go). It goes into the
	// focus_goal_mode audit; never read from a request.
	goalBy string
	// stayInFolder turns the session's automatic worktree isolation off
	// (an easy-mode project, whose folder is its own): a change pipeline
	// opened while the last one still holds the folder's lease must work in
	// the folder, not move into a worktree the project never sees. Never
	// read from a request.
	stayInFolder bool
	// boardProposed holds the session in the plan permission mode until
	// the plan is approved (a task proposed from the board,
	// focus_board_task.go). Never read from a request.
	boardProposed bool
	// atDesk says that an admin at this computer, on the console's own
	// page, sent the request (focusBotsAtDesk). Never read from a request.
	atDesk bool
	// ReleaseItems and ReleaseSince (kind release only) are the release
	// train's list and cut-off the release ships.
	ReleaseItems []string   `json:"release_items,omitempty"`
	ReleaseSince *time.Time `json:"release_since,omitempty"`
}

// create starts a session in a folder exactly as POST /v1/admin/sessions
// with a cwd does (same admin-only rule), then attaches a new pipeline.
func (a *focusAPI) create(w http.ResponseWriter, r *http.Request) {
	var req focusCreateRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	role := serverauth.RoleFromRequest(r)
	switch role {
	case serverauth.RoleAdmin:
	case serverauth.RoleFocus:
		// A paired phone (focus_device.go): registered folders only, and
		// the server sends the first turn — the phone has no chat turn of
		// its own to send it with.
		if status, msg := checkDeviceCreate(focusDeviceStore(a.sessions), req); status != 0 {
			writeJSON(w, status, map[string]string{"error": msg})
			return
		}
		req.Start = true
		if req.GoalMode {
			// Nobody is at the desk (D10): such a task always holds at a
			// critical stop instead of ending, whatever the phone sent.
			req.CriticalStops = true
			req.goalBy = focuspipeline.AnswerPhone
		}
	default:
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "starting a focus task in a folder needs the admin token"})
		return
	}
	if refuseFocusTier(w, r, req) || refuseFocusEngine(w, r, req) || refuseFocusE2EWindow(w, r, req) {
		return
	}
	req.atDesk = focusBotsAtDesk(r) == nil
	status, resp := a.open(r.Context(), req, role)
	writeJSON(w, status, resp)
}

// open creates the session and its pipeline for an admin's create request,
// or for the server itself (a harness proposal, focus_harness.go), and
// returns the response's status and body. role is who the first turn runs
// as when req.Start asks the server to send it.
func (a *focusAPI) open(ctx context.Context, req focusCreateRequest, role string) (int, map[string]any) {
	if err := req.readE2E(); err != nil {
		return http.StatusBadRequest, map[string]any{"error": err.Error()}
	}
	e2eWindow, err := req.checkE2EWindow()
	if err != nil {
		return http.StatusBadRequest, map[string]any{"error": err.Error()}
	}
	goal := strings.TrimSpace(req.Goal)
	if goal == "" {
		return http.StatusBadRequest, map[string]any{"error": "goal is required"}
	}
	kind := strings.TrimSpace(req.Kind)
	if kind != "" && kind != focuspipeline.KindRelease {
		return http.StatusBadRequest, map[string]any{"error": "unknown pipeline kind"}
	}
	if req.CriticalStops && !req.GoalMode && !req.GoalModeAfterPlan {
		return http.StatusBadRequest, map[string]any{"error": "critical_stops needs goal_mode or goal_mode_after_plan"}
	}
	if a.worktrees == nil {
		return http.StatusServiceUnavailable, map[string]any{"error": "sessions in folders are unavailable"}
	}
	if req.Start && !a.driver.canRunTurns() {
		return http.StatusServiceUnavailable, map[string]any{"error": "the server cannot start the first turn"}
	}
	baseHead, carry, err := checkWorktreeBase(req)
	if err != nil {
		return http.StatusBadRequest, map[string]any{"error": err.Error()}
	}
	templateID := req.Template
	if strings.TrimSpace(templateID) == "" && kind != focuspipeline.KindRelease {
		// A task that names no template starts from the one chosen for new
		// tasks (a built-in template's copy, phase 3b), else development.
		templateID = focuspipeline.DefaultTemplateID(focusTemplateDir(a.sessions))
	}
	tpl, ok := focuspipeline.FindTemplate(focusTemplateDir(a.sessions), templateID)
	if !ok {
		return http.StatusBadRequest, map[string]any{"error": "unknown focus template"}
	}
	var team []bots.Record
	if tpl.NamesBots() {
		records, refused := a.driver.botChecks().admitBots(ctx, tpl, req, role)
		if refused != nil {
			return refused.status, refused.body()
		}
		team = records
	}
	if kind == focuspipeline.KindRelease && tpl.ID != focuspipeline.DevTemplateID {
		return http.StatusBadRequest, map[string]any{"error": "a release runs the development template"}
	}
	checker := ""
	if req.e2eAuto && kind != focuspipeline.KindRelease && focuspipeline.TemplateTakesDelegatedChecks(tpl) {
		checker = a.driver.availableChecker()
		req.E2E = checker != ""
	}
	visualPlan, ok := focuspipeline.CleanVisualPlan(req.VisualPlan)
	if !ok {
		return http.StatusBadRequest, map[string]any{"error": "unknown visual_plan (wireframe or diagram)"}
	}
	checks, err := focuspipeline.CleanPinnedChecks(req.Checks, req.E2E)
	if err != nil {
		return http.StatusBadRequest, map[string]any{"error": err.Error()}
	}
	handedOff, ok := focuspipeline.CleanHandedOff(req.HandedOff)
	if !ok {
		return http.StatusBadRequest, map[string]any{"error": "unknown handed_off.from"}
	}
	fromChat, err := a.checkFromChat(req)
	if err != nil {
		return http.StatusBadRequest, map[string]any{"error": err.Error()}
	}
	secondOpinion, secondOpinionWarning, status, err := a.driver.checkSecondOpinion(req.SecondOpinion)
	if err != nil {
		return status, map[string]any{"error": err.Error()}
	}
	harness, status, err := a.driver.checkHarness(ctx, req, kind)
	if err != nil {
		return status, map[string]any{"error": err.Error()}
	}
	promotion, status, err := a.driver.checkPromotion(ctx, req, kind)
	if err != nil {
		return status, map[string]any{"error": err.Error()}
	}
	tierPin, status, err := a.driver.checkSessionTier(req)
	if err != nil {
		return status, map[string]any{"error": err.Error()}
	}
	execTier, execTierWarning, status, err := a.driver.checkExecTier(ctx, req, kind)
	if err != nil {
		return status, map[string]any{"error": err.Error()}
	}
	engine, status, err := a.driver.checkTaskEngine(req, team != nil)
	if err != nil {
		return status, map[string]any{"error": err.Error()}
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = focusTitleFromGoal(goal)
	}
	if kind == focuspipeline.KindRelease {
		// One release at a time per repository: a second Start release
		// (another tab, a double click) opens the running one instead.
		releaseCreateMu.Lock()
		defer releaseCreateMu.Unlock()
		active, err := activeReleaseIn(ctx, a.sessions, a.repoRoot(), expandCwdHome(strings.TrimSpace(req.Cwd)))
		if err != nil {
			return http.StatusInternalServerError, map[string]any{"error": err.Error()}
		}
		if active != "" {
			return http.StatusConflict, map[string]any{"error": "a release is already running for this repository", "session_id": active}
		}
	}
	isolate, isolation := focusIsolation(ctx, req, tpl, kind)
	sess, worktreeNoticeResult, err := a.worktrees.createIn(ctx, newSessionRequest{
		Title: title, Cwd: req.Cwd, Isolate: isolate, ExtraDirs: req.ExtraDirs,
		// A feature pipeline's own worktree branches from the remote's
		// default branch, not the checkout's HEAD (tars dogfooding fix
		// #1): the checkout may sit on an unrelated feature branch with
		// local commits the review diff and PR must never carry. A
		// release pipeline keeps HEAD — it ships whatever the repository
		// currently has, same as before.
		isolateBaseRemoteDefault: kind != focuspipeline.KindRelease,
		isolateBaseHead:          baseHead,
		isolateCarry:             carry,
	})
	if err != nil {
		return folderErrorStatus(err), map[string]any{"error": err.Error()}
	}
	if team != nil {
		// Until its pipeline is saved, the new session would read as an
		// ordinary chat: no turn may use it before then.
		_, release, _ := a.driver.claims().Claim(sess.ID)
		defer release()
		focusTeamClaimed(sess.ID)
	}
	if tierPin != "" {
		// Every turn of the task runs on the asked tier: the session's pin
		// is what a turn without a tier of its own uses.
		if err := a.sessions.SetTierPin(sess.ID, tierPin); err != nil {
			a.worktrees.retire(context.WithoutCancel(ctx), sess)
			_ = a.sessions.Delete(sess.ID)
			return http.StatusInternalServerError, map[string]any{"error": "the task's tier could not be set"}
		}
	}
	if req.stayInFolder {
		if err := a.sessions.SetIsolation(sess.ID, session.IsolationOff); err != nil {
			return http.StatusInternalServerError, map[string]any{"error": err.Error()}
		}
	}
	p := focuspipeline.NewFromTemplate(sess.ID, goal, tpl, a.now())
	if req.boardProposed {
		restore, err := a.holdBoardPlan(sess.ID)
		if err != nil {
			a.worktrees.retire(context.WithoutCancel(ctx), sess)
			_ = a.sessions.Delete(sess.ID)
			return http.StatusInternalServerError, map[string]any{"error": "the task could not be held in plan mode"}
		}
		p = focuspipeline.HoldPlan(p, restore, a.now())
	}
	// Which version of the template the stages were copied from: a file
	// changed since its last version is recorded first, as found.
	ref, err := focuspipeline.EnsureTemplateVersion(focusTemplateDir(a.sessions), tpl, a.now())
	if err != nil {
		a.logger.Warn().Err(err).Str("template", ref.ID).Msg("focus: record the template's version")
	}
	p.TemplateVersion = &ref
	if team != nil {
		if p, err = withTeam(p, team); err != nil {
			a.worktrees.retire(context.WithoutCancel(ctx), sess)
			_ = a.sessions.Delete(sess.ID)
			return http.StatusInternalServerError, map[string]any{"error": "the task's team could not be set up"}
		}
	}
	if worktreeNoticeResult != nil && worktreeNoticeResult.Base.Fallback != "" {
		p = focuspipeline.SetWorktreeBase(p, worktreeNoticeResult.Base.Fallback, a.now())
	}
	p.Isolation = isolation
	if goalMode := req.GoalMode || req.GoalModeAfterPlan; !isolate && isolation == focuspipeline.IsolationExplicit && goalMode && tpl.HasPRStage() {
		// Told to work in the folder itself, unattended, with a pull
		// request to push: say so when the folder is the default branch or
		// holds someone's uncommitted work.
		if state := focusprobe.FolderState(ctx, sess.CurrentDir); focuspipeline.InFolderNoticeDue(isolate, isolation, goalMode, true, state) {
			p = focuspipeline.AddInFolderNotice(p, state, a.now())
		}
	}
	p.E2E = req.E2E
	p.E2EChecker = checker
	if checker != "" {
		// Only a pipeline whose checks go to a checker keeps the window.
		p.E2EWindow = e2eWindow
	}
	p.SecondOpinion = secondOpinion
	p.ExecTier = execTier
	p.Engine = engine
	p.Harness, p.HarnessFrom = harness, req.harnessFrom
	p.MemoryFrom = req.memoryFrom
	p.Promotion = promotion
	p.VisualPlan = visualPlan
	// The repository's default verify list, from the folder the pipeline
	// works in (its worktree when isolated): every plan carries it.
	p.RepoVerify = focusprobe.ReadRepoVerify(ctx, sess.CurrentDir)
	// Whether this desk can run scripted browser checks, read like the
	// repository's verify list: once, from the folder the pipeline works in.
	p.BrowserCheck = focusprobe.BrowserCheckCLI(sess.CurrentDir)
	if req.E2E {
		// Scripts earlier tasks left for end-to-end goals, and what a new
		// one would be written with (focus_e2e_script.go).
		p.RepoE2EScripts = a.driver.repoE2EScripts(ctx, sess.CurrentDir)
		if p.DelegatedE2E() {
			p.E2EScriptTool = focusprobe.E2EScriptTool(ctx, sess.CurrentDir)
		}
	}
	p.Checks = checks
	p.SaveVersion = req.saveVersion
	p.GoalAfterPlan = req.goalAfterPlan || (req.GoalModeAfterPlan && !req.GoalMode)
	p.HandedOff = handedOff
	p.CriticalStops = req.CriticalStops
	if req.CriticalStops && kind != focuspipeline.KindRelease && a.driver != nil {
		// The engine switch rides on critical stops: where goal mode would
		// hold at a repeated failure, it first tries a second engine.
		p.SecondEngine = a.driver.engines.pipelineOptIn()
	}
	if req.GoalMode {
		p = focuspipeline.StartGoal(p, req.GoalMaxPushes, a.now())
	}
	p.Kind = kind
	p.Kickoff = strings.TrimSpace(req.Kickoff)
	if fromChat != "" {
		p.FromChat = fromChat
		if background := strings.TrimSpace(req.FromChatBackground); background != "" {
			p.Kickoff = focuspipeline.FromChatKickoff(p.FirstTurn(), background)
		}
	}
	if kind == focuspipeline.KindRelease {
		p.ReleaseItems = releaseItemsOf(req.ReleaseItems)
		if req.ReleaseSince != nil {
			since := req.ReleaseSince.UTC()
			p.ReleaseSince = &since
		}
	}
	first := focuspipeline.Action{Kind: focuspipeline.ActionNone}
	if req.Start {
		// Owed from the first save: a failed first turn raises the blocked
		// gate, a restart the interrupted one, and no client sends a second
		// kickoff while it is set.
		first = focuspipeline.Action{Kind: focuspipeline.ActionSendTurn, Prompt: p.FirstTurn()}
		p.PendingTurn = first.Prompt
	}
	if err := a.store().Save(p); err != nil {
		// Never leave a focus session without its pipeline.
		a.worktrees.retire(context.WithoutCancel(ctx), sess)
		_ = a.sessions.Delete(sess.ID)
		return http.StatusInternalServerError, map[string]any{"error": "save pipeline failed"}
	}
	if fromChat != "" {
		// The chat lists the task (C6); a record that cannot be written
		// leaves the task running and the chat without its card.
		if _, err := focuschat.New(a.sessions.WorkspaceDir()).AddTask(fromChat, sess.ID, a.now()); err != nil {
			a.logger.Warn().Err(err).Str("chat", fromChat).Msg("focus: list the task on its chat")
		}
	}
	// Before the goal watcher looks: it must find the run, not a turn owed
	// with nothing running.
	a.driver.start(sess.ID, first, role)
	if req.GoalMode {
		p = a.driver.goalStartedBy(sess.ID, p, req.goalBy)
	}
	resp := map[string]any{"session_id": sess.ID, "pipeline": focusView(p), "started": req.Start, "isolation": isolation}
	if secondOpinionWarning != "" {
		resp["second_opinion_warning"] = secondOpinionWarning
	}
	if execTierWarning != "" {
		resp["exec_tier_warning"] = execTierWarning
	}
	if worktreeNoticeResult != nil {
		resp["worktree_base"] = worktreeNoticeResult.Base
	}
	return http.StatusCreated, resp
}

// checkFromChat says which focus chat a task is made from: none, or one
// whose record and session exist. A phone reaches every focus chat (C7), so
// no other rule applies to it here.
func (a *focusAPI) checkFromChat(req focusCreateRequest) (string, error) {
	id := strings.TrimSpace(req.FromChat)
	if id == "" {
		if strings.TrimSpace(req.FromChatBackground) != "" {
			return "", errors.New("from_chat_background needs from_chat")
		}
		return "", nil
	}
	if a.sessions == nil {
		return "", errors.New("from_chat is not a focus chat")
	}
	if _, ok, err := focuschat.New(a.sessions.WorkspaceDir()).Get(id); err != nil || !ok {
		return "", errors.New("from_chat is not a focus chat")
	}
	if _, err := a.sessions.Get(id); err != nil {
		return "", errors.New("from_chat is not a focus chat")
	}
	return id, nil
}

var focusCarryShape = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

// checkWorktreeBase validates worktree_base and carry before any git runs.
func checkWorktreeBase(req focusCreateRequest) (head bool, carry string, err error) {
	switch req.WorktreeBase {
	case "":
	case sessionworktree.BaseHead:
		head = true
	default:
		return false, "", errors.New(`worktree_base must be "" or "head"`)
	}
	carry = strings.TrimSpace(req.Carry)
	if carry == "" {
		return head, "", nil
	}
	if !focusCarryShape.MatchString(carry) {
		return false, "", errors.New("carry must be a commit sha (40 or 64 lowercase hex characters)")
	}
	// An explicit true only: the server's own decision comes later, after
	// the folder is read, and carry must never land in the person's folder.
	if req.Isolate == nil || !*req.Isolate || !head {
		return false, "", errors.New(`carry needs isolate: true and worktree_base "head"`)
	}
	return head, carry, nil
}

// isolateOn is an explicit isolate: true, for the server's own create
// requests (harness and verify promotions, memory promotions).
func isolateOn() *bool {
	on := true
	return &on
}

// focusIsolation decides whether a new pipeline's session works in its own
// worktree (focuspipeline.IsolationFor) from the request and the folder:
// whether it is in a git repository is read here, before the session
// exists. A folder that cannot be read is not a repository; the session
// create then refuses it with its own error. A repository with no commit
// yet (a fresh `git init`) counts as none: a worktree needs a commit to
// branch from, and the task works in the folder as it did before.
func focusIsolation(ctx context.Context, req focusCreateRequest, tpl focuspipeline.Template, kind string) (bool, string) {
	inRepo := false
	if req.Isolate == nil && !req.stayInFolder && kind != focuspipeline.KindRelease {
		if folder, err := resolveChatFolder(ctx, expandCwdHome(req.Cwd)); err == nil && folder.RepoRoot != "" {
			inRepo = repoHasCommit(ctx, folder.Path)
		}
	}
	return focuspipeline.IsolationFor(focuspipeline.IsolationFacts{
		Explicit: req.Isolate, InRepo: inRepo, HasPR: tpl.HasPRStage(),
		Release: kind == focuspipeline.KindRelease, StayInFolder: req.stayInFolder,
	})
}

// focusTeamClaimed runs while a new bot pipeline's session is claimed and
// its pipeline not yet saved; tests look into that window through it.
var focusTeamClaimed = func(string) {}

func focusTitleFromGoal(goal string) string {
	line := strings.TrimSpace(strings.SplitN(goal, "\n", 2)[0])
	if runes := []rune(line); len(runes) > focusTitleRunes {
		return strings.TrimSpace(string(runes[:focusTitleRunes-1])) + "…"
	}
	return line
}

type focusListItem struct {
	SessionID  string                `json:"session_id"`
	Title      string                `json:"title"`
	Goal       string                `json:"goal"`
	Current    focuspipeline.StageID `json:"current"`
	OpenGate   string                `json:"open_gate"`
	NeedsInput int                   `json:"needs_input"`
	UpdatedAt  time.Time             `json:"updated_at"`
	// CurrentLabel is the template's name for the current stage ("" for
	// the development stages), Template its id, GoalMode whether goal mode
	// is on.
	CurrentLabel string `json:"current_label,omitempty"`
	Template     string `json:"template,omitempty"`
	GoalMode     bool   `json:"goal_mode,omitempty"`
	// Waiting is what the pipeline waits on its developer for, by the rule
	// the phone's Telegram alert uses (focuspipeline.WaitingOf): the open
	// gate and how many decision and finding cards nobody has decided.
	// Always sent, so the phone's inbox (docs/decisions/mobile-remote.md
	// §2) tells "nothing waits" from a server too old to say.
	Waiting focusListWaiting `json:"waiting"`
	// QASessionID is the hidden Q&A session, so a tool call queued there
	// can be shown under its pipeline.
	QASessionID string `json:"qa_session_id,omitempty"`
	// Phase is active, blocked, stopped or finished, by the console's own
	// rule (lib/focus.ts pipelinePhase), so a list reader does not fetch
	// every pipeline to tell running ones from finished ones.
	Phase string `json:"phase"`
	// Critical is the critical stop goal mode holds at (focus_critical.go).
	Critical *focuspipeline.Critical `json:"critical,omitempty"`
	// PR is the pull request the pipeline found, with its latest probe's
	// check counts, so the board can show what a task waiting on CI waits
	// for without reading each pipeline.
	PR *focusListPR `json:"pr,omitempty"`
	// Slot is what a task the queue started does with a running slot
	// (focus_queue.go): running, waiting_slot, waiting_facts, held or done.
	// Absent for a task that never went through the queue.
	Slot string `json:"slot,omitempty"`
	// ArchivedAt is set on an archived task (listed with ?archived=1).
	ArchivedAt *time.Time `json:"archived_at,omitempty"`
	// VerifyWaiting is set while the task's verification waits for this
	// machine's verification slot (focus_verify_slot.go).
	VerifyWaiting *focuspipeline.VerifyWait `json:"verify_waiting,omitempty"`
	// Engine is what the board's card names as the task's engine
	// (focusListEngine); empty is Auto.
	Engine string `json:"engine,omitempty"`
}

type focusListPR struct {
	Number int                       `json:"number"`
	URL    string                    `json:"url,omitempty"`
	State  string                    `json:"state,omitempty"`
	Checks focuspipeline.CheckCounts `json:"checks"`
}

// focusListEngine is the engine a task was given: its engine ref, else
// its execution tier, else "" (Auto, the tiers decide).
func focusListEngine(p focuspipeline.Pipeline) string {
	if p.Engine != nil && p.Engine.Ref != "" {
		return p.Engine.Ref
	}
	if p.ExecTier != nil {
		return p.ExecTier.Tier
	}
	return ""
}

func focusListPROf(p focuspipeline.Pipeline) *focusListPR {
	if p.PR == nil || p.PR.Number == 0 {
		return nil
	}
	return &focusListPR{Number: p.PR.Number, URL: p.PR.URL, State: p.PR.State, Checks: focuspipeline.CountChecks(p.PR.Checks)}
}

// focusListPhase reads a pipeline's phase from its current stage: active,
// blocked at an open gate, stopped (blocked with no gate), or finished.
func focusListPhase(p focuspipeline.Pipeline) string {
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

type focusListWaiting struct {
	Gate  string `json:"gate,omitempty"`
	Cards int    `json:"cards"`
}

func focusListWaitingOf(p focuspipeline.Pipeline) focusListWaiting {
	w := focuspipeline.WaitingOf(p)
	return focusListWaiting{Gate: w.Gate, Cards: len(w.Cards)}
}

func (a *focusAPI) list(w http.ResponseWriter, r *http.Request) {
	// An archived task (focus_task_cleanup.go) leaves the board; ?archived=1
	// lists only those.
	archived := r.URL.Query().Get("archived") == "1"
	pipelines, err := a.store().List()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	out := make([]focusListItem, 0, len(pipelines))
	for _, p := range pipelines {
		if p.Archived() != archived {
			continue
		}
		sess, err := a.sessions.Get(p.SessionID)
		if err != nil {
			continue // its session is gone; the sweep removes the file
		}
		out = append(out, focusListItem{
			SessionID:     p.SessionID,
			Title:         sess.Title,
			Goal:          p.Goal,
			Current:       p.Current,
			OpenGate:      p.OpenGate,
			NeedsInput:    p.NeedsInput(),
			UpdatedAt:     p.UpdatedAt,
			CurrentLabel:  focusCurrentLabel(p),
			Template:      p.Template,
			GoalMode:      p.GoalActive(),
			Waiting:       focusListWaitingOf(p),
			QASessionID:   p.QASessionID,
			Phase:         focusListPhase(p),
			Critical:      focusHeldCritical(p),
			PR:            focusListPROf(p),
			Slot:          a.slotOf(p.SessionID),
			ArchivedAt:    p.ArchivedAt,
			VerifyWaiting: p.VerifyWaiting,
			Engine:        focusListEngine(p),
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func focusCurrentLabel(p focuspipeline.Pipeline) string {
	stage, _ := p.Stage(p.Current)
	return stage.Label
}

// focusTemplateDir is the workspace folder user templates are read from.
func focusTemplateDir(sessions *session.Store) string {
	if sessions == nil {
		return ""
	}
	return filepath.Join(sessions.WorkspaceDir(), focuspipeline.TemplateDirName)
}

// templates lists the templates a pipeline can start from: the built-in
// ones, then the workspace's, with a diagnostic for each file not loaded.
//
// A phone is not shown the templates that name bots: it may not start one,
// and create refuses it anyway.
func (a *focusAPI) templates(w http.ResponseWriter, r *http.Request) {
	dir := focusTemplateDir(a.sessions)
	templates, diagnostics := focuspipeline.LoadTemplates(dir)
	hub := hubFocusTemplateVersions(dir)
	if isFocusDevice(r) {
		templates = slices.DeleteFunc(templates, func(t focuspipeline.Template) bool {
			if t.NamesBots() {
				delete(hub, t.ID)
			}
			return t.NamesBots()
		})
	}
	if diagnostics == nil {
		diagnostics = []focuspipeline.TemplateDiagnostic{}
	}
	// The version each user template's content is (0 when none is: never
	// saved through TARS, or changed by hand since).
	versions := map[string]int{}
	for _, t := range templates {
		if !t.Builtin {
			versions[t.ID] = focuspipeline.CurrentTemplateVersion(dir, t)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"templates":   templates,
		"diagnostics": diagnostics,
		"hub":         hub,
		"versions":    versions,
		"dir":         dir,
		// The template a new task starts from when it names none (phase 3b).
		"default": focuspipeline.DefaultTemplateID(dir),
	})
}

// hubFocusTemplateVersions maps the id of each template installed from the
// TARS Hub to its version, so the focus templates page can mark it and
// point updates at the hub. An unreadable hub DB just marks none.
func hubFocusTemplateVersions(dir string) map[string]string {
	out := map[string]string{}
	if strings.TrimSpace(dir) == "" {
		return out
	}
	rows, err := skillhub.NewInstaller(filepath.Dir(dir)).ListFocusTemplates()
	if err != nil {
		return out
	}
	for _, row := range rows {
		out[row.Name] = row.Version
	}
	return out
}

type focusGoalRequest struct {
	Enabled   bool `json:"enabled"`
	MaxPushes int  `json:"max_pushes,omitempty"`
}

// goal turns goal mode on or off. Turning it on hands every gate and tool
// permission of the session to the server, so it needs the admin token,
// like starting a task in a folder.
func (a *focusAPI) goal(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	current, ok := a.load(w, id)
	if !ok {
		return
	}
	var req focusGoalRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if !req.Enabled {
		p, ended := a.driver.endGoal(id, focuspipeline.GoalEndDisabled)
		if !ended {
			p = current // goal mode was not on
		}
		writeJSON(w, http.StatusOK, map[string]any{"pipeline": focusView(p)})
		return
	}
	if serverauth.RoleFromRequest(r) != serverauth.RoleAdmin {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "goal mode needs the admin token"})
		return
	}
	if focuspipeline.Finished(current) || (!current.Active() && current.OpenGate != focuspipeline.GateBlocked) {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "the pipeline is finished or stopped", "pipeline": focusView(current)})
		return
	}
	if current.PlanHeld() {
		// A board task: goal mode would approve the plan in the person's
		// place (focus_board_task.go). It starts by itself at approval.
		writeJSON(w, http.StatusConflict, map[string]any{"error": "approve the plan first: goal mode starts by itself when it is approved", "pipeline": focusView(current)})
		return
	}
	p, _, err := a.store().Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		return focuspipeline.StartGoal(p, req.MaxPushes, a.now()), nil
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pipeline": focusView(a.driver.goalStarted(id, p))})
}

// load reads the pipeline of a live session, writing 404 otherwise.
func (a *focusAPI) load(w http.ResponseWriter, sessionID string) (focuspipeline.Pipeline, bool) {
	if _, err := a.sessions.Get(sessionID); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "pipeline not found"})
		return focuspipeline.Pipeline{}, false
	}
	p, ok, err := a.store().Get(sessionID)
	switch {
	case errors.Is(err, focuspipeline.ErrInvalidSessionID), err == nil && !ok:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "pipeline not found"})
		return focuspipeline.Pipeline{}, false
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return focuspipeline.Pipeline{}, false
	}
	return p, true
}

func (a *focusAPI) get(w http.ResponseWriter, r *http.Request) {
	if p, ok := a.load(w, r.PathValue("id")); ok {
		writeJSON(w, http.StatusOK, focusView(p))
	}
}

type focusGateRequest struct {
	Action string              `json:"action"`
	Note   string              `json:"note,omitempty"`
	Edits  *focuspipeline.Plan `json:"edits,omitempty"`
	// PR is G3's edited title and body.
	PR *focuspipeline.PRDraft `json:"pr,omitempty"`
	// CardID is the gate card the console showed: a gate replaced since
	// (G4 reopened on a new head) refuses the action with 409.
	CardID string `json:"card_id,omitempty"`
	// FreshConversation, on the blocked gate's retry, starts a bot whose
	// own conversation is gone over in a new, empty one
	// (focuspipeline.FailBotSessionMissing).
	FreshConversation bool `json:"fresh_conversation,omitempty"`
	// By is where the action came from, set by the server (never the body).
	By string `json:"-"`
}

// gate applies a gate action. Approving the plan also writes the session's
// tasks and an approved contract, in the same update, so the two never
// disagree.
func (a *focusAPI) gate(w http.ResponseWriter, r *http.Request) {
	id, gate := r.PathValue("id"), r.PathValue("gate")
	if _, ok := a.load(w, id); !ok {
		return
	}
	var req focusGateRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	req.By = focusAnswerSource(r)
	p, act, warning, err := focusApplyGate(r.Context(), a.sessions, a.driver, a.logger, a.now, id, gate, req, serverauth.RoleFromRequest(r))
	switch {
	case errors.Is(err, errFocusGateUnchecked):
		// The head was not checked: never approve unchecked.
		return
	case errors.Is(err, focuspipeline.ErrGateNotOpen), errors.Is(err, focuspipeline.ErrHeadMoved):
		writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "pipeline": focusView(p)})
		return
	case errors.Is(err, focuspipeline.ErrInvalidAction), errors.Is(err, focuspipeline.ErrInvalidEdits):
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error(), "pipeline": focusView(p)})
		return
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	resp := focusActionResponse(p, act)
	if warning != "" {
		resp["warning"] = warning
	}
	writeJSON(w, http.StatusOK, resp)
}

// errFocusGateUnchecked is a merge approval whose head check was cut off
// (the request ended): nothing was applied.
var errFocusGateUnchecked = errors.New("focus: merge gate head was not checked")

// focusApplyGate applies a gate action the way the console's buttons do —
// the developer's request, or goal mode deciding for them (focus_goal.go):
// approving merge probes the PR head first (ErrHeadMoved with the current
// pipeline when it moved), approving the plan writes the session's tasks
// (warning says when that failed), and the turn the action asks for is
// started as role. On error the pipeline returned is the unchanged one.
func focusApplyGate(ctx context.Context, sessions *session.Store, driver *focusDriver, logger zerolog.Logger, clock func() time.Time, id, gate string, req focusGateRequest, role string) (focuspipeline.Pipeline, focuspipeline.Action, string, error) {
	none := focuspipeline.Action{Kind: focuspipeline.ActionNone}
	store := focusStoreFor(sessions)
	action := strings.TrimSpace(req.Action)
	if gate == focuspipeline.GateMerge && action == focuspipeline.GateApprove {
		p, moved := driver.refreshMergeGate(ctx, id)
		if ctx.Err() != nil {
			return p, none, "", errFocusGateUnchecked
		}
		if moved {
			return p, none, "", focuspipeline.ErrHeadMoved
		}
	}
	now := clock()
	act := none
	goalOn, released := false, false
	p, _, err := store.Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		goalOn, released = focuspipeline.GoalDueOnApproval(p, gate, action), false
		next, result, err := focuspipeline.Apply(p, focuspipeline.Event{
			Kind:   focuspipeline.EventGate,
			Gate:   gate,
			Action: action,
			Edits:  req.Edits,
			PR:     req.PR,
			Note:   req.Note,
			CardID: strings.TrimSpace(req.CardID),
			By:     req.By,
			Fresh:  req.FreshConversation,
		}, now)
		if err != nil {
			goalOn = false
			return p, err
		}
		act = result
		if gate == focuspipeline.GatePlan && action == focuspipeline.GateApprove {
			// A board task's plan hold ends with the approval itself.
			next, released = focuspipeline.ReleasePlanHold(next, now)
		}
		if goalOn {
			// An easy-mode project: from the approved plan on, goal mode
			// decides the gates and findings (vibe-coder-identity.md §4).
			next = focuspipeline.StartGoal(next, 0, now)
		}
		return next, nil
	})
	if err != nil {
		return p, none, "", err
	}
	if released {
		driver.releasePlanHold(id, p)
	}
	if goalOn {
		// Before the build turn starts, so it runs in goal mode's
		// permission mode. The watcher sends nothing yet: the pipeline has
		// just changed and the turn below is already owed to the driver.
		p = driver.goalStarted(id, p)
	}
	warning := ""
	if gate == focuspipeline.GatePlan && action == focuspipeline.GateApprove && p.Plan != nil {
		if text, updated, failed := focusWritePlanTasks(sessions, logger, clock, id, *p.Plan, now); failed {
			p, warning = updated, text
		}
	}
	// After the tasks are written: the build turn the approval starts
	// reads them.
	driver.startAnswered(id, act, role, req.By)
	return p, act, warning, nil
}

// focusNoticeTasksNotSaved titles the card raised when an approved plan's
// session tasks could not be written.
const focusNoticeTasksNotSaved = "plan approved, but session tasks were not saved"

// focusWritePlanTasks writes the approved plan's session tasks and contract. It
// runs after the pipeline update committed and released the folder lock:
// saving tasks fires the session store's hooks, which take the session index
// lock, while a session delete holds that lock and calls into the pipeline
// store, so the two locks are never held together. On failure the approval
// stands and a notice card says the tasks are missing.
func focusWritePlanTasks(sessions *session.Store, logger zerolog.Logger, clock func() time.Time, id string, plan focuspipeline.Plan, now time.Time) (string, focuspipeline.Pipeline, bool) {
	err := sessions.SaveTasks(id, focuspipeline.SessionTasks(plan, now))
	if err == nil {
		return "", focuspipeline.Pipeline{}, false
	}
	logger.Error().Err(err).Str("session_id", id).Msg("focus: save tasks of approved plan failed")
	updated, _, uerr := focusStoreFor(sessions).Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		return focuspipeline.AddNotice(p, focusNoticeTasksNotSaved, map[string]any{"errors": []string{err.Error()}}, clock()), nil
	})
	if uerr != nil {
		logger.Error().Err(uerr).Str("session_id", id).Msg("focus: record tasks notice failed")
	}
	return focusNoticeTasksNotSaved + ": " + err.Error(), updated, true
}

type focusCardRequest struct {
	State    string `json:"state"`
	Decision string `json:"decision,omitempty"`
	// By is where the decision came from, set by the server (never the
	// body): focusAnswerSource for a request, AnswerGoal for goal mode.
	By string `json:"-"`
}

// focusAnswerSource is where a gate or card answer in r came from: a paired
// phone or the desk (the console, or any other caller with a token).
func focusAnswerSource(r *http.Request) string {
	if isFocusDevice(r) {
		return focuspipeline.AnswerPhone
	}
	return focuspipeline.AnswerDesk
}

func (a *focusAPI) card(w http.ResponseWriter, r *http.Request) {
	id, cardID := r.PathValue("id"), r.PathValue("card")
	if _, ok := a.load(w, id); !ok {
		return
	}
	var req focusCardRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	req.By = focusAnswerSource(r)
	p, act, err := focusDecideCard(a.sessions, a.driver, a.now, id, cardID, req, serverauth.RoleFromRequest(r))
	switch {
	case errors.Is(err, focuspipeline.ErrCardNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	case errors.Is(err, focuspipeline.ErrCardDecided):
		writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "pipeline": focusView(p)})
		return
	case errors.Is(err, focuspipeline.ErrInvalidCardState):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, focusActionResponse(p, act))
}

// focusDecideCard sets a card's state — the developer's click, or goal
// mode deciding for them — and starts the turn the decision asks for.
func focusDecideCard(sessions *session.Store, driver *focusDriver, clock func() time.Time, id, cardID string, req focusCardRequest, role string) (focuspipeline.Pipeline, focuspipeline.Action, error) {
	act := focuspipeline.Action{Kind: focuspipeline.ActionNone}
	p, _, err := focusStoreFor(sessions).Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		next, action, err := focuspipeline.SetCardStateBy(p, cardID, strings.TrimSpace(req.State), req.Decision, req.By, clock())
		act = action
		return next, err
	})
	if err != nil {
		return p, act, err
	}
	driver.startAnswered(id, act, role, req.By)
	return p, act, nil
}

type focusAdvanceRequest struct {
	Stage focuspipeline.StageID `json:"stage"`
}

// advance passes the current stage by hand: the developer's call until a
// stage has fact-based completion (build before P2, PR stages without gh).
func (a *focusAPI) advance(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := a.load(w, id); !ok {
		return
	}
	var req focusAdvanceRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	stage := focuspipeline.StageID(strings.TrimSpace(string(req.Stage)))
	if a.driver.turnRunning(id) {
		// A pass by hand never races a turn: passing merge ends the session
		// worktree, which must not move under a running turn. Refused even
		// when the pipeline cannot be re-read for the answer.
		resp := map[string]any{"error": "a turn is running on the session"}
		if p, ok, err := a.store().Get(id); err == nil && ok {
			resp["pipeline"] = p
		}
		writeJSON(w, http.StatusConflict, resp)
		return
	}
	a.applyEvent(w, r, id, focuspipeline.Event{Kind: focuspipeline.EventAdvance, Stage: stage}, focuspipeline.ErrCannotAdvance)
}

// stop stops the pipeline whether or not a gate is open.
func (a *focusAPI) stop(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	p, ok := a.load(w, id)
	if !ok {
		return
	}
	// A stopped pipeline starts nothing more: end the driver's run (and
	// with it a turn it started) first.
	a.driver.cancel(id)
	// A bot pipeline's turn, a person's included, ends before it stops: a
	// turn still running could record its result after the stop. If it
	// does not end in time, nothing is stopped.
	if p.HasBots() && !a.driver.endTurn(id) {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "the turn did not end in time, so the task was not stopped; try again", "code": "turn_still_running", "pipeline": focusView(p),
		})
		return
	}
	a.applyEvent(w, r, id, focuspipeline.Event{Kind: focuspipeline.EventStop}, focuspipeline.ErrNotActive)
}

// resume picks a stopped pipeline up where it stopped. Refused while a
// turn runs: a chat turn typed into the stopped session must end first, or
// the turn resume sends would collide with it.
func (a *focusAPI) resume(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	p, ok := a.load(w, id)
	if !ok {
		return
	}
	if p.Archived() {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "the task is archived; restore it first", "code": "archived", "pipeline": focusView(p)})
		return
	}
	if a.driver.turnRunning(id) {
		resp := map[string]any{"error": "a turn is running on the session"}
		if p, ok, err := a.store().Get(id); err == nil && ok {
			resp["pipeline"] = p
		}
		writeJSON(w, http.StatusConflict, resp)
		return
	}
	a.applyEvent(w, r, id, focuspipeline.Event{Kind: focuspipeline.EventResume}, focuspipeline.ErrNotStopped)
}

// focusCleanupRequest is POST .../cleanup's body. Action is "keep" (commit
// what the worktree gathered to its branch, then remove it — the default)
// or "discard" (remove the folder and its branch outright).
type focusCleanupRequest struct {
	Action string `json:"action"`
}

// cleanup finishes a stopped or finished pipeline's session worktree by
// hand: stop only blocks the pipeline, it never touches the files a
// session's worktree gathered (focus_pr_poll.go's endWorktree only runs
// past a merge stage). A developer who stops a task still wants the
// worktree gone. 409 while the pipeline is still active or a gate is open
// — cleanup follows a stop or a finish, it never replaces one.
func (a *focusAPI) cleanup(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	p, ok := a.load(w, id)
	if !ok {
		return
	}
	if phase := focusListPhase(p); phase != "stopped" && phase != "finished" {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "the pipeline is still active", "pipeline": focusView(p)})
		return
	}
	var req focusCleanupRequest
	if !decodeOptionalJSONBody(w, r, &req) {
		return
	}
	action := strings.TrimSpace(req.Action)
	if action == "" {
		action = worktreeEndKeep
	}
	if action != worktreeEndKeep && action != worktreeEndDiscard {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": `action must be "keep" or "discard"`})
		return
	}
	end := a.driver.cleanupWorktree(id, action)
	next, _, err := a.store().Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		return focuspipeline.RecordWorktreeEnd(p, end, a.now()), nil
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	// Shaped like every other mutating route (next_prompt: "", no turn):
	// the console reads the result the same way, and next.WorktreeEnd
	// already carries end for anyone who only looks at the pipeline.
	writeJSON(w, http.StatusOK, map[string]any{"pipeline": focusView(next), "next_prompt": "", "worktree_end": end})
}

// applyEvent applies ev to a session's pipeline and writes the result; the
// conflict error answers 409 with the unchanged pipeline.
func (a *focusAPI) applyEvent(w http.ResponseWriter, r *http.Request, id string, ev focuspipeline.Event, conflict error) {
	var act focuspipeline.Action
	var prev focuspipeline.Pipeline
	p, _, err := a.store().Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		prev = p
		next, result, err := focuspipeline.Apply(p, ev, a.now())
		act = result
		return next, err
	})
	if err == nil {
		// A manual pass of the merge stage finishes the pipeline: its
		// worktree is kept (focus_pr_poll.go), after the store's lock.
		a.driver.pipelineFinished(id, prev, p)
	}
	switch {
	case errors.Is(err, conflict):
		writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "pipeline": focusView(p)})
		return
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	a.driver.start(id, act, serverauth.RoleFromRequest(r))
	writeJSON(w, http.StatusOK, focusActionResponse(p, act))
}

// focusActionResponse answers a gate, card or advance action. next_prompt
// is the turn the server has started for it, for display only: the console
// no longer sends it (P2).
func focusActionResponse(p focuspipeline.Pipeline, act focuspipeline.Action) map[string]any {
	next := ""
	if act.Kind == focuspipeline.ActionSendTurn {
		next = act.Prompt
	}
	return map[string]any{"pipeline": focusView(p), "next_prompt": next}
}

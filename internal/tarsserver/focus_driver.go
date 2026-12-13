package tarsserver

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/focusprobe"
	"github.com/devlikebear/tars/internal/llmengine"
	"github.com/devlikebear/tars/internal/machinelock"
	"github.com/devlikebear/tars/internal/ops"
	"github.com/devlikebear/tars/internal/procscope"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/devlikebear/tars/internal/session"
	"github.com/devlikebear/tars/internal/usage"
	"github.com/rs/zerolog"
)

// focusDriver carries out the actions a focus pipeline asks for after a
// turn or a gate action (docs/decisions/focus-mode.md §4, §9): it runs the
// plan's verification commands and feeds the result back, and it starts
// the next turn itself, so the build loop continues with no console open.
//
// One run per session at a time, in a goroutine bound to the server's
// lifetime, working through a queue of actions: an action that arrives
// while the run is busy (a person's turn ended while a decision answer
// waited) joins the queue instead of replacing what is owed. Every step
// claims the session like any chat turn (chatCancelRegistry.Claim), so a
// driver step and a person's turn never run together, and re-reads the
// pipeline first: a stopped, finished or gated pipeline gets nothing more.
// A run ends when the queue is empty, on POST /v1/chat/cancel for the
// session, at shutdown, and when a person starts a turn on the session —
// human input wins; that turn's post-turn hook starts a new run. A server
// turn that fails raises the resumable blocked gate (FailTurn), and a
// restart that cut a step off raises it at startup (Interrupt).
//
// The driver never asks the model whether a stage is done: it only moves
// facts (verification exit codes, the turn's blocks) into the pipeline.
type focusDriver struct {
	ctx    context.Context
	stop   context.CancelFunc
	logger zerolog.Logger
	now    func() time.Time
	// idlePoll is how often a run checks whether another turn on its
	// session has ended before it starts the next step.
	idlePoll time.Duration
	// stopWait is how long stopping a bot pipeline waits for its turn to
	// end (endTurn).
	stopWait time.Duration
	// phonePreview is the preview relay the easy project routes hand
	// tickets into (easy_preview_relay.go); nil when the server has none.
	phonePreview *easyPhonePreview

	// Bound by the chat handler (bind): how a turn runs and a command is
	// verified, and where the verification step reports progress.
	sessions *session.Store
	runTurn  focusTurnRunner
	verify   focusVerifier
	// e2e runs one of the plan's end-to-end items through computer use
	// (focus_e2e.go); nil only in a test that never calls bind.
	e2e focusE2ERunner
	// delegatedE2E runs the end-to-end goals of a pipeline whose checks go
	// to a checker (focus_e2e_delegated.go); nil falls back to e2e.
	delegatedE2E focusE2ERunner
	// e2eCheckers names the checker a new pipeline's delegated checks go
	// to first, "" when none is installed; nil offers none.
	e2eCheckers func() string
	feeds       *chatTurnFeeds
	activity    *chatActivity
	cancels     *chatCancelRegistry
	qaTurn      focusQATurnRunner
	// chatTurn sends a focus chat's first message for the person who
	// typed it (focus_chat.go).
	chatTurn focusChatTurnRunner
	// chatDraft runs a focus chat's "Make a task" turn and returns its reply.
	chatDraft focusChatDraftRunner
	// secondOpinionTurn runs a second opinion review turn
	// (focus_second_opinion.go); secondOpinionTiers checks its tier against
	// the configuration. Without both, pipelines cannot opt in.
	secondOpinionTurn  focusSecondOpinionTurnRunner
	secondOpinionTiers focusSecondOpinionTiers
	// tierKind resolves a tier to its provider kind for the execution tier
	// (focus_exec_tier.go); without it, pipelines cannot opt in. execCosts
	// reads pipeline sessions' costs for its report.
	tierKind  focusTierKind
	execCosts func(starts map[string]time.Time) map[string]usage.SessionCost
	// bots checks the bots a template names (focus_bots.go). With or
	// without it, no pipeline is created with bots.
	bots *focusBotChecks
	// harnessLLM asks the focus_harness role for harness lessons, harnessCost
	// reads a session's recorded cost, and openPipeline opens the proposal
	// pipeline through the create path (focus_harness.go). Without the
	// first and the last, pipelines cannot opt in.
	harnessLLM   focusHarnessLLM
	harnessCost  func(sessionID string) float64
	openPipeline func(ctx context.Context, req focusCreateRequest) (string, error)
	// The PR stages (focus_pr_poll.go): the gh probe, how often it runs,
	// how a finished pipeline's worktree ends, and where attention-worthy
	// changes are announced.
	probe  focusprobe.PRProber
	prPoll time.Duration
	// checkLog reads a failing check's job log (focus_check_log.go); nil
	// reads none.
	checkLog focusprobe.CheckLogReader
	// criticalTelegram sends a critical stop's lines to Telegram
	// (focus_critical.go); nil sends none.
	criticalTelegram func(ctx context.Context, sessionID, text string) error
	// irreversibleExtra are the person's own command patterns
	// (focus.critical.extra_commands) and hookBin finds the binary git's
	// hooks call back into (focus_irreversible.go); nil turns no hooks on.
	irreversibleExtra []string
	// engines picks the engine a pipeline switches to
	// (focus_engine_switch.go); nil never switches.
	engines *focusEngineSetup
	// engineReg are the registered engines a task can run on by ref and
	// engineDefaults the role defaults (focus_engines.go); nil registers
	// none, and every task is Auto.
	engineReg      *llmengine.Registry
	engineDefaults focusEngineDefaults
	// limitCfg is the owner's limit handoff setting
	// (focus_limit_handoff.go); off by default.
	limitCfg focusLimitHandoff
	hookBin  func() (string, error)
	// findGitleaks finds the gitleaks binary secret scans use
	// (focus_secret.go); nil searches the usual places.
	findGitleaks func() string
	// goalTick is how often the goal watcher looks; audit records its
	// decisions in the ops automation audit (nil records none).
	goalTick       time.Duration
	audit          func(ops.AutomationAuditEntry)
	finishWorktree func(ctx context.Context, sessionID, action string) error
	notify         func(context.Context, notificationEvent)
	// localBranch is the branch checked out in a folder; discardCheck says
	// why a merged pipeline's worktree must be kept ("" = safe to discard).
	localBranch  func(ctx context.Context, dir string) string
	discardCheck func(ctx context.Context, dir, head string) string
	// treeState reads a session's working tree fingerprint for the
	// verification pass cache (focus_verify_order.go); nil reads it with
	// focusprobe.WorkTreeState in the session's folder.
	treeState func(ctx context.Context, sessionID string) (string, error)
	// verifyPasses are the verify commands that passed on an exact tree.
	verifyPasses focusVerifyPasses

	mu   sync.Mutex
	runs map[string]*focusRun
	// held are steps the driver could not take (focus_held_step.go).
	held map[string]focusHeldStep
	// qaBusy holds the Q&A sessions answering a question now.
	qaBusy map[string]bool
	// pollers holds each session's running PR poller.
	pollers map[string]*focusPoller
	// goals holds the sessions whose pipeline is in goal mode
	// (focus_goal.go); goalWatching says their watcher runs.
	goals        map[string]bool
	goalWatching bool
	// turnAllowed is the one-time allowance a guarded turn runs with, so
	// its after-turn check does not stop on what the person allowed.
	turnAllowed map[string]focuspipeline.AllowOnce
	// turnArmed is the worktree a guarded turn armed TARS's git hooks in
	// (focus_irreversible.go), so the turn's end disarms that one.
	turnArmed map[string]string
	// turnHeads are the heads of the remotes' default branches when a
	// guarded turn started (remote → branch → commit, "" for none), so the
	// turn's end can tell whether a push to one really moved it. Absent when
	// they could not be read.
	turnHeads map[string]map[string]map[string]string
	// harnessBusy holds the sessions whose harness proposal runs now.
	harnessBusy map[string]bool
	// promotion runs verify promotions (focus_promotion.go); nil when
	// this host cannot (no checkpoints or no OS sandbox).
	promotion *focusPromotion
	wg        sync.WaitGroup
	// queue is the task queue (focus_queue.go) and maxRunning its cap
	// (focus.max_running, 0 = the default).
	queue      *focusQueue
	maxRunning int
	// maxVerifying caps the verifications running at once on this machine
	// (focus.max_verifying, 0 = the default 1) and verifyLockDir is the
	// machine-wide console-e2e lock they hold ("" for none: tests);
	// verifySlots is made from both at first use (focus_verify_slot.go).
	maxVerifying  int
	verifyLockDir string
	// verifyLockHolder is the lock token this server inherited from a
	// console-e2e run that started it ("" for none).
	verifyLockHolder string
	verifySlotsOnce  sync.Once
	verifySlots      *focusVerifySlots
	// mainEnabled is focus.main_enabled: the board input and its board
	// tasks (focus_board_task.go).
	mainEnabled bool
	// closers run when the driver closes, after its runs: what the focus
	// API started beside the pipelines (easy-mode previews).
	closers []func()
}

// onClose adds f to what Close runs.
func (d *focusDriver) onClose(f func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closers = append(d.closers, f)
}

// focusTurnRunner runs one turn on a session (runServerChatTurn in the
// server). ctx carries the run and the role the turn runs as.
type focusTurnRunner func(ctx context.Context, sessionID, message string) error

// focusVerifier runs one verification command for a session.
type focusVerifier func(ctx context.Context, sessionID, command string) (focuspipeline.VerificationResult, error)

// focusE2ERunner runs one of the plan's end-to-end items for a session
// (focus_e2e.go): a plain-language goal for TARS's own computer_use engine,
// never a shell command.
type focusE2ERunner func(ctx context.Context, sessionID, goal string) (focuspipeline.VerificationResult, error)

// focusVerifyTimeout bounds one verification command: longer than a full
// `make test` of this repository.
const focusVerifyTimeout = 15 * time.Minute

// focusPreemptWait bounds how long a person's turn waits for a cancelled
// run to wind down.
const focusPreemptWait = 30 * time.Second

// focusBusyRetries bounds how often a step that found its session claimed
// (a person's turn starting in the same instant) waits and tries again.
const focusBusyRetries = 50

type focusRun struct {
	sessionID string
	role      string
	ctx       context.Context
	cancel    context.CancelFunc
	done      chan struct{}
	// answered: a person's gate or card answer started the run, so its
	// first step does not wait for a running slot (focuspipeline.SlotWaitSkip).
	answered bool

	mu        sync.Mutex
	queue     []focuspipeline.Action
	cancelled bool
}

// push queues act after what the run already owes. Decision answers join
// answers already waiting in the queue, so answers given while a turn runs
// (or before the run reaches them) go out as one turn.
func (r *focusRun) push(act focuspipeline.Action) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(act.Answers) > 0 {
		for i := range r.queue {
			if len(r.queue[i].Answers) > 0 {
				r.queue[i] = mergeAnswers(r.queue[i], act)
				return
			}
		}
	}
	r.queue = append(r.queue, act)
}

// mergeAnswers is one answer turn carrying a's answers and then b's (a
// card answered twice keeps its latest answer).
func mergeAnswers(a, b focuspipeline.Action) focuspipeline.Action {
	answers := append([]focuspipeline.Answer(nil), a.Answers...)
	for _, ans := range b.Answers {
		if i := slices.IndexFunc(answers, func(x focuspipeline.Answer) bool { return x.CardID == ans.CardID }); i >= 0 {
			answers[i] = ans
			continue
		}
		answers = append(answers, ans)
	}
	// Answers given at the same question gate stay a question there.
	gate := a.QuestionGate
	if b.QuestionGate != gate {
		gate = ""
	}
	return focuspipeline.Action{Kind: focuspipeline.ActionSendTurn, Prompt: focuspipeline.AnswersPrompt(answers), Answers: answers, QuestionGate: gate}
}

// foldLate appends late answers as context to the next turn the run owes;
// false when none is queued.
func (r *focusRun) foldLate(late []focuspipeline.Answer) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.queue {
		if r.queue[i].Kind == focuspipeline.ActionSendTurn && len(r.queue[i].Answers) == 0 {
			r.queue[i].Prompt = strings.TrimRight(r.queue[i].Prompt, "\n") + "\n\n" + focuspipeline.LateAnswersContext(late)
			return true
		}
	}
	return false
}

// pushFront makes act the run's next step: what its own step asked for
// comes before what was queued meanwhile.
func (r *focusRun) pushFront(act focuspipeline.Action) {
	r.mu.Lock()
	r.queue = append([]focuspipeline.Action{act}, r.queue...)
	r.mu.Unlock()
}

func (r *focusRun) pop() (focuspipeline.Action, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.queue) == 0 {
		return focuspipeline.Action{}, false
	}
	act := r.queue[0]
	r.queue = r.queue[1:]
	return act, true
}

func (r *focusRun) stop() {
	r.mu.Lock()
	r.cancelled = true
	r.mu.Unlock()
	r.cancel()
}

func (r *focusRun) isCancelled() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cancelled
}

type focusRunKey struct{}

func focusRunFrom(ctx context.Context) *focusRun {
	if ctx == nil {
		return nil
	}
	run, _ := ctx.Value(focusRunKey{}).(*focusRun)
	return run
}

func newFocusDriver(logger zerolog.Logger) *focusDriver {
	ctx, stop := context.WithCancel(context.Background())
	return &focusDriver{
		ctx:      ctx,
		stop:     stop,
		logger:   logger,
		now:      time.Now,
		idlePoll: 100 * time.Millisecond,
		stopWait: focusPreemptWait,
		prPoll:   focusPRPollInterval,
		goalTick: focusGoalTick,
		goals:    map[string]bool{},
		runs:     map[string]*focusRun{},
		qaBusy:   map[string]bool{},
		pollers:  map[string]*focusPoller{},
	}
}

// bind connects the driver to the chat handler's turn path.
func (d *focusDriver) bind(deps chatHandlerDeps) {
	if d == nil {
		return
	}
	d.sessions = deps.store
	d.feeds = deps.turnFeeds
	d.activity = deps.chatActivity
	d.cancels = deps.cancelRegistry
	d.bindPR(deps.tooling)
	d.bots = newFocusBotChecks(deps, func(tier string) (string, error) {
		if d.tierKind == nil {
			return "", errors.New("tiers are not configured")
		}
		return d.tierKind(tier)
	})
	d.runTurn = func(ctx context.Context, sessionID, message string) error {
		p, err := requireTurnPipeline(deps.store, sessionID)
		if err != nil {
			return err
		}
		// A person's handoff to another engine takes effect here, before
		// the turn and never during one (focus_engine_handoff.go).
		p = d.applyDueHandoff(ctx, sessionID, p)
		// A pipeline with bots: the saved worker's own conversation, or no
		// turn at all.
		var tier, engine string
		gen := 0
		switch {
		case p.EngineActive():
			// The second engine works on the stage it switched for, in its
			// own conversation (focus_engine_switch.go). A switch recorded
			// before engine refs names a tier.
			if ctx, err = focusEngineTurnContext(ctx, deps.store, p); err != nil {
				return err
			}
			engine, tier = p.EngineSwitched.ToRef, p.EngineSwitched.ToTier
		case p.Engine != nil:
			// The task's engine (focus_engines.go); a later generation in
			// its own conversation.
			ref, own := p.TurnEngine()
			if own {
				if ctx, err = focusGenTurnContext(ctx, deps.store, p); err != nil {
					return err
				}
				gen = p.EngineGen()
			} else if ctx, err = focusTurnContext(ctx, deps.store, p); err != nil {
				return err
			}
			engine = ref
		default:
			if ctx, err = focusTurnContext(ctx, deps.store, p); err != nil {
				return err
			}
			tier = d.execTierFor(p, d.logger.With().Str("session_id", sessionID).Logger())
		}
		ctx = withFocusTurnOwner(ctx, sessionID)
		if engine != "" {
			_, err = runServerChatTurnOnEngine(ctx, deps, sessionID, message, engine)
		} else {
			_, err = runServerChatTurnOnTier(ctx, deps, sessionID, message, tier)
		}
		if err == nil {
			d.confirmHandoff(sessionID, gen)
		}
		return err
	}
	// For a bot pipeline, a question or second opinion runs in a private
	// session of its own purpose (focusSideTurnContext); ctx names the
	// pipeline as the turn's owner.
	d.qaTurn = func(ctx context.Context, qaSessionID, question, consoleContext string) error {
		owner, _ := ctx.Value(focusTurnOwnerKey{}).(string)
		ctx, err := focusSideTurnContext(ctx, deps.store, owner, session.PrivateQA)
		if err != nil {
			return err
		}
		_, err = runServerChatTurnAs(ctx, deps, qaSessionID, question, consoleContext, chatTurnOrigin{unattended: focusQASource, readOnly: true})
		return err
	}
	d.chatTurn = focusChatTurnFor(deps)
	d.chatDraft = focusChatDraftFor(deps)
	d.secondOpinionTurn = func(ctx context.Context, sessionID, prompt string) (string, error) {
		owner, _ := ctx.Value(focusTurnOwnerKey{}).(string)
		ctx, err := focusSideTurnContext(ctx, deps.store, owner, session.PrivateSecondOpinion)
		if err != nil {
			return "", err
		}
		resp, err := runServerChatTurnAs(ctx, deps, sessionID, prompt, "", chatTurnOrigin{unattended: focusSecondOpinionSource, readOnly: true})
		return resp.Message.Content, err
	}
	d.verify = focusVerifyCommand(deps.store)
	if n := d.clearVerifyWaits(); n > 0 {
		d.logger.Info().Int("count", n).Msg("focus: cleared verification waits a restart left")
	}
	// Pipelines a restart left waiting on PR facts poll again.
	if n := d.resumePRPolls(); n > 0 {
		d.logger.Info().Int("count", n).Msg("focus: resumed PR polls")
	}
	if n := d.resumeGoals(); n > 0 {
		d.logger.Info().Int("count", n).Msg("focus: resumed pipelines in goal mode")
	}
	if n := d.resumeHarness(); n > 0 {
		d.logger.Info().Int("count", n).Msg("focus: resumed harness proposals")
	}
	if n := d.resumePromotions(); n > 0 {
		d.logger.Info().Int("count", n).Msg("focus: resumed verify promotions")
	}
}

// Close stops every run and waits for them, at most until ctx ends:
// server shutdown must not hang on a turn that ignores its cancel.
func (d *focusDriver) Close(ctx context.Context) {
	if d == nil {
		return
	}
	// Under mu: start and ask add to wg only while the driver is open.
	d.mu.Lock()
	d.stop()
	d.mu.Unlock()
	finished := make(chan struct{})
	go func() {
		d.wg.Wait()
		close(finished)
	}()
	select {
	case <-finished:
	case <-ctx.Done():
		d.logger.Warn().Msg("focus: driver runs still going at shutdown")
	}
	d.mu.Lock()
	closers := d.closers
	d.closers = nil
	d.mu.Unlock()
	for _, f := range closers {
		f()
	}
}

// canRunTurns reports whether the driver is bound to the chat turn path.
func (d *focusDriver) canRunTurns() bool {
	return d != nil && d.runTurn != nil && d.sessions != nil
}

// start carries out act for sessionID: queued on the session's run when
// one is going, else in a new run. role is the role of the person whose
// action led here; the run's turns run as that role.
func (d *focusDriver) start(sessionID string, act focuspipeline.Action, role string) {
	d.startRun(sessionID, act, role, false)
}

// startAnswered is start for an action a gate or card answer led to; by is
// where the answer came from. A new run started by a person's answer (not
// goal mode's) lets its first step past the running-slot wait.
func (d *focusDriver) startAnswered(sessionID string, act focuspipeline.Action, role, by string) {
	d.startRun(sessionID, act, role, by == focuspipeline.AnswerDesk || by == focuspipeline.AnswerPhone)
}

func (d *focusDriver) startRun(sessionID string, act focuspipeline.Action, role string, answered bool) {
	d.watchPR(sessionID)
	if d == nil || act.Kind == focuspipeline.ActionNone || strings.TrimSpace(sessionID) == "" || d.runTurn == nil {
		return
	}
	d.mu.Lock()
	if d.ctx.Err() != nil {
		d.mu.Unlock()
		return
	}
	previous := d.runs[sessionID]
	if previous != nil && !previous.isCancelled() {
		previous.push(act)
		d.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(d.ctx)
	run := &focusRun{sessionID: sessionID, role: role, cancel: cancel, done: make(chan struct{}), answered: answered, queue: []focuspipeline.Action{act}}
	run.ctx = context.WithValue(serverauth.WithRoleContext(ctx, role), focusRunKey{}, run)
	d.runs[sessionID] = run
	d.wg.Add(1)
	d.mu.Unlock()
	var after <-chan struct{}
	if previous != nil {
		after = previous.done
	}
	go d.loop(run, after)
}

// afterTurn is the post-turn hook: a turn the run itself started hands its
// next action back to the front of the run's queue; any other turn (a
// person's) starts or joins a run.
func (d *focusDriver) afterTurn(ctx context.Context, sessionID string, act focuspipeline.Action, role string) {
	d.watchPR(sessionID)
	d.probeEarlyPR(sessionID)
	if d == nil {
		return
	}
	if act.Kind == focuspipeline.ActionNone {
		// Nothing owed: the developer's waiting notes go as their own turn.
		d.flushNotes(sessionID, role)
		return
	}
	if run := focusRunFrom(ctx); run != nil && run.sessionID == sessionID {
		run.pushFront(act)
		return
	}
	d.start(sessionID, act, role)
}

// cancel stops the session's run, if any, and waits (bounded) for it to
// end. The run stays the session's run until it has ended, so a new run
// never starts beside it. It reports whether there was a run.
func (d *focusDriver) cancel(sessionID string) bool {
	if d == nil {
		return false
	}
	d.mu.Lock()
	run := d.runs[sessionID]
	d.mu.Unlock()
	if run == nil {
		return false
	}
	run.stop()
	select {
	case <-run.done:
	case <-time.After(focusPreemptWait):
		d.logger.Warn().Str("session_id", sessionID).Msg("focus: driver run did not stop in time")
	}
	return true
}

func (d *focusDriver) loop(run *focusRun, after <-chan struct{}) {
	defer d.wg.Done()
	defer close(run.done)
	defer func() {
		d.mu.Lock()
		if d.runs[run.sessionID] == run {
			delete(d.runs, run.sessionID)
		}
		d.mu.Unlock()
	}()
	if after != nil {
		// The run this one follows winds down first: one run per session.
		select {
		case <-after:
		case <-run.ctx.Done():
			return
		}
	}
	defer d.queue.give(run.sessionID)
	log := d.logger.With().Str("session_id", run.sessionID).Logger()
	busy := 0
	holding, first := false, true
	for {
		act, ok := run.pop()
		if !ok {
			// Notes the developer sent while the run worked go out as a
			// turn of their own once nothing else is owed.
			if !d.notesWaiting(run.sessionID) {
				return
			}
			if allowed, err := d.stepAllowed(run.sessionID, focuspipeline.Action{Kind: focuspipeline.ActionSendTurn}); err != nil || !allowed {
				return
			}
			act = focuspipeline.Action{Kind: focuspipeline.ActionSendTurn}
		}
		if !holding {
			// A task the queue started waits here for a running slot,
			// unless its step is a short finishing one.
			var proceed bool
			if proceed, holding = d.slotFor(run, first && run.answered, log); !proceed {
				return
			}
		}
		first = false
		if !d.waitIdle(run) {
			return
		}
		if len(act.Answers) > 0 {
			var ok bool
			if act, ok = d.currentAnswers(run, act, log); !ok {
				continue
			}
		}
		allowed, err := d.stepAllowed(run.sessionID, act)
		if err != nil {
			// Never dropped silently, never run by itself later.
			log.Warn().Err(err).Str("action", act.Kind).Msg("focus: step held, the pipeline could not be read")
			d.hold(run.sessionID, act, err)
			return
		}
		if !allowed {
			log.Debug().Str("action", act.Kind).Msg("focus: step skipped, the pipeline moved on")
			continue
		}
		switch act.Kind {
		case focuspipeline.ActionSendTurn:
			if len(act.Answers) == 0 {
				act.Prompt = d.withQueuedNotes(run.sessionID, act.Prompt)
			}
			if strings.TrimSpace(act.Prompt) == "" {
				continue
			}
			err := d.runTurn(withFocusQuestionGate(run.ctx, act.QuestionGate), run.sessionID, act.Prompt)
			if errors.Is(err, errChatTurnBusy) && busy < focusBusyRetries {
				busy++
				run.pushFront(act)
				continue
			}
			busy = 0
			if err != nil {
				if run.ctx.Err() == nil {
					d.turnFailed(run.sessionID, err, log)
				}
				return
			}
		case focuspipeline.ActionRunVerification:
			next, claimed := d.runVerification(run, log)
			if !claimed && busy < focusBusyRetries {
				busy++
				run.pushFront(act)
				continue
			}
			busy = 0
			if next.Kind != focuspipeline.ActionNone {
				run.pushFront(next)
			}
		case focuspipeline.ActionSecondOpinion:
			next, claimed := d.runSecondOpinion(run, log)
			if !claimed && busy < focusBusyRetries {
				busy++
				run.pushFront(act)
				continue
			}
			busy = 0
			if next.Kind != focuspipeline.ActionNone {
				run.pushFront(next)
			}
		default:
			log.Warn().Str("action", act.Kind).Msg("focus: unknown action")
		}
	}
}

// stepAllowed re-reads the pipeline before a step: only an active pipeline
// with no gate open gets a turn or a verification, verification only while
// one is awaited and a second opinion review only while one is owed — a
// stopped pipeline never gets a fix turn. Decision
// answers also go out while a gate that takes questions is open (#1079):
// held there, they were never sent.
//
// An error says the pipeline could not be read (the step is held, not
// dropped); a pipeline that is gone allows nothing.
func (d *focusDriver) stepAllowed(sessionID string, act focuspipeline.Action) (bool, error) {
	p, ok, err := readTurnPipeline(d.sessions, sessionID)
	if err != nil || !ok {
		return false, err
	}
	if act.Kind == focuspipeline.ActionSendTurn && len(act.Answers) > 0 {
		return focuspipeline.AnswersMayRun(p), nil
	}
	if !p.Active() || p.OpenGate != focuspipeline.GateNone {
		return false, nil
	}
	// Held at an irreversible action, nothing goes on until a person
	// answers; whatever was owed comes back through the interrupted gate.
	if c := focusHeldCritical(p); c != nil && c.Kind == focuspipeline.CriticalIrreversible {
		return false, nil
	}
	switch act.Kind {
	case focuspipeline.ActionRunVerification:
		return p.AwaitingVerification, nil
	case focuspipeline.ActionSecondOpinion:
		return p.Review.SecondOpinionOwed, nil
	}
	return true, nil
}

// currentAnswers keeps the answers of act whose decision card is still in
// the pipeline's current stage and round. The rest are never sent as a turn
// of a stage they were not asked in: they ride in the next turn the run
// owes as context, or, with none queued, leave a notice card. ok is false
// when no answer is left to send.
func (d *focusDriver) currentAnswers(run *focusRun, act focuspipeline.Action, log zerolog.Logger) (focuspipeline.Action, bool) {
	store := focusStoreFor(d.sessions)
	p, found, err := store.Get(run.sessionID)
	if err != nil || !found {
		return act, false
	}
	fresh, late := focuspipeline.SplitStaleAnswers(p, act.Answers)
	if len(late) > 0 && !run.foldLate(late) {
		if _, _, err := store.Update(run.sessionID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
			next := focuspipeline.AddNotice(p, focuspipeline.NoticeLateAnswers, map[string]any{"answers": late}, d.now())
			if len(fresh) == 0 && next.PendingTurn == act.Prompt {
				next.PendingTurn = "" // nothing of it is sent
			}
			return next, nil
		}); err != nil {
			log.Warn().Err(err).Msg("focus: record late decision answers")
		}
	}
	if len(fresh) == 0 {
		log.Debug().Int("late", len(late)).Msg("focus: decision answers arrived after their stage moved on")
		return act, false
	}
	if len(late) > 0 {
		act = focuspipeline.Action{Kind: focuspipeline.ActionSendTurn, Prompt: focuspipeline.AnswersPrompt(fresh), Answers: fresh, QuestionGate: act.QuestionGate}
	}
	return act, true
}

// turnFailed raises the resumable blocked gate for a server turn that
// ended in an error, so the loop never stops silently.
func (d *focusDriver) turnFailed(sessionID string, cause error, log zerolog.Logger) {
	log.Info().Err(cause).Msg("focus: driver turn failed; raising the blocked gate")
	if _, _, err := focusStoreFor(d.sessions).Update(sessionID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		if errors.Is(cause, errBotUnavailable) {
			next, _ := focuspipeline.FailBotUnavailable(p, cause.Error(), d.now())
			return next, nil
		}
		if errors.Is(cause, errBotSessionMissing) {
			next, _ := focuspipeline.FailBotSessionMissing(p, p.Worker, cause.Error(), d.now())
			return next, nil
		}
		next, _ := focuspipeline.FailTurn(p, cause.Error(), d.now())
		return next, nil
	}); err != nil {
		// The gate could not be saved: hold the turn instead of losing it.
		log.Warn().Err(err).Msg("focus: record failed turn")
		hold := err
		if _, _, readErr := readTurnPipeline(d.sessions, sessionID); readErr != nil {
			hold = readErr
		}
		d.hold(sessionID, focuspipeline.Action{Kind: focuspipeline.ActionSendTurn}, hold)
	}
}

// claims is the chat turns' claim registry; nil claims nothing.
func (d *focusDriver) claims() *chatCancelRegistry {
	if d == nil {
		return nil
	}
	return d.cancels
}

// endTurn cancels the turn that holds sessionID, whoever started it, and
// waits for it to release the session: true once none holds it.
func (d *focusDriver) endTurn(sessionID string) bool {
	if d == nil || d.cancels == nil {
		return true
	}
	ended, running := d.cancels.Cancel(sessionID)
	if !running {
		return true
	}
	select {
	case <-ended:
	case <-time.After(d.stopWait):
	}
	return !d.cancels.Running(sessionID)
}

// waitIdle waits until no turn holds the run's session (a person's turn
// still finishing, the turn whose hook started this run). False when the
// run was cancelled meanwhile.
func (d *focusDriver) waitIdle(run *focusRun) bool {
	for d.cancels.Running(run.sessionID) {
		select {
		case <-run.ctx.Done():
			return false
		case <-time.After(d.idlePoll):
		}
	}
	return run.ctx.Err() == nil
}

// runVerification runs the plan's verify commands — and in review its
// end-to-end commands after them — and applies the result. It claims the session like a
// turn: the session shows as running, its progress goes to a turn feed a
// console follows on GET /v1/chat/stream, and POST /v1/chat/cancel stops
// it. claimed is false when another turn held the session.
func (d *focusDriver) runVerification(run *focusRun, log zerolog.Logger) (focuspipeline.Action, bool) {
	none := focuspipeline.Action{Kind: focuspipeline.ActionNone}
	claim, release, ok := d.cancels.Claim(run.sessionID)
	if !ok {
		return none, false
	}
	defer release()
	claim.setCancel(run.cancel)
	store := focusStoreFor(d.sessions)
	p, found, err := store.Get(run.sessionID)
	if err != nil || !found || !p.AwaitingVerification {
		return none, true
	}
	// One verification at a time on this machine (focus_verify_slot.go):
	// the wait comes before any command, so no command's timeout counts
	// it, and ends with the run (cancel, stop, shutdown) with nothing
	// held. The slot is given back last, after the teardown and the
	// scope's close below.
	slots := d.slots()
	releaseSlot, err := slots.Acquire(run.ctx, run.sessionID)
	if err != nil {
		return none, true
	}
	defer releaseSlot()
	// The wait can last as long as another pipeline's whole verification:
	// read the pipeline again, so a plan edited meanwhile is the one
	// verified, and one no longer awaiting verification runs nothing.
	p, found, err = store.Get(run.sessionID)
	if err != nil || !found || !p.AwaitingVerification {
		return none, true
	}
	slotCtx := run.ctx
	if slots.lockDir != "" {
		slotCtx = withVerifyEnv(run.ctx, machinelock.EnvHolder+"="+slots.Holder())
	}
	// After a script turn the server first decides which scripts count
	// (focus_e2e_script.go); an accepted one stands for its goal in this
	// very verification.
	scriptAdds, scriptRefused := d.checkScripts(slotCtx, p, log)
	planned := p
	for _, s := range scriptAdds {
		planned = focuspipeline.AppendCheckByServer(planned, 0, s.Goal, s.Command, s.Script, d.now())
	}
	verifyCmds, e2eGoals := focusVerifyCommands(planned)
	setup, teardown := focusE2ESetup(p, e2eGoals)
	total := len(verifyCmds) + len(setup) + len(e2eGoals)

	feed, endFeed := d.feeds.begin(run.sessionID)
	defer endFeed()
	defer d.activity.begin(run.sessionID)()
	stream := newChatStreamWriter(discardResponseWriter{header: http.Header{}}, run.sessionID, log)
	stream.feed = feed
	stream.status("stream_open", "stream connected", "", "", "", "")

	// Everything this run's commands start — an e2e_setup server, a test
	// runner's browsers — belongs to one scope that is stopped when the run
	// ends, after the teardown below: the setup's server must live through
	// the goals, and nothing may outlive the run to hold its ports.
	scope := procscope.New("focus-verify")
	defer scope.Close(context.WithoutCancel(run.ctx), procscope.DefaultGrace)
	verifyCtx := withVerifyScope(slotCtx, scope)

	i := 0
	// step reports false on a cancelled run (verification stops there);
	// true otherwise, whichever way the step itself came out.
	step := func(command string, call func() (focuspipeline.VerificationResult, error)) (focuspipeline.VerificationResult, bool) {
		i++
		stream.focusProgress("verifying", command, i, total, nil)
		started := time.Now()
		result, err := call()
		if run.ctx.Err() != nil {
			stream.cancelled()
			return result, false
		}
		if err != nil {
			// A command that could not run at all is a failed fact, not a
			// reason to guess: the loop sees the error as its output.
			result = focuspipeline.VerificationResult{Command: command, ExitCode: -1, Excerpt: err.Error()}
		}
		logE2EResult(log, result, time.Since(started))
		stream.focusProgress("verified", command, i, total, &result)
		return result, true
	}

	// A re-verification (the last one failed) runs last time's failures
	// first and stops when one fails again; a first verification runs every
	// command. Either reuses a pass on exactly this working tree, which the
	// driver keeps only after a failed verification — so a blocked gate's
	// retry (which clears the last failure) skips what passed on a tree
	// nothing changed (focuspipeline/verify_order.go).
	last := p.ReverifyResults()
	tree := d.workTreeState(run.ctx, run.sessionID)
	unchanged := d.verifyPasses.on(run.sessionID, tree)
	schedule := focuspipeline.ScheduleVerify(verifyCmds, last, unchanged)
	for idx, command := range verifyCmds {
		if reason := schedule.Reused[idx]; reason != "" {
			i++
			stream.focusProgress("reused", command, i, total, &focuspipeline.VerificationResult{Command: command, Passed: true, Reused: reason})
		}
	}
	ran := make(map[int]focuspipeline.VerificationResult, len(schedule.Order))
	anyFailed := false
	for k, idx := range schedule.Order {
		command := verifyCmds[idx]
		result, ok := step(command, func() (focuspipeline.VerificationResult, error) {
			return d.verify(verifyCtx, run.sessionID, command)
		})
		if !ok {
			return none, true
		}
		ran[idx] = result
		anyFailed = anyFailed || !result.Passed
		if schedule.StopAfter(k+1, anyFailed) {
			break
		}
	}
	v := focuspipeline.AssembleVerification(verifyCmds, ran, schedule.Reused)
	v.ScriptAdds, v.ScriptRefused = scriptAdds, scriptRefused
	for _, r := range v.Results {
		if r.NotRun {
			i++
			stream.focusProgress("not_run", r.Command, i, total, &r)
		}
	}
	// The passes are kept for the next re-verification only when nothing
	// changed the tree while the commands ran (read before the end-to-end
	// setup, which builds and launches the app); a passing verification
	// ends the round, and the next one runs everything.
	commandsOnly := v
	treeKept := tree != "" && d.workTreeState(run.ctx, run.sessionID) == tree
	defer func() {
		if v.Passed || !treeKept {
			d.verifyPasses.forget(run.sessionID)
			return
		}
		d.verifyPasses.record(run.sessionID, tree, commandsOnly)
	}()
	runOne := func(command string, call func() (focuspipeline.VerificationResult, error)) bool {
		result, ok := step(command, call)
		if !ok {
			return false
		}
		if !result.Passed {
			v.Passed = false
		}
		v.Results = append(v.Results, result)
		return true
	}
	// The end-to-end goals check this folder's build, not whatever copy of
	// the app happens to be on screen: the plan's setup commands build and
	// launch it first, every time. A goal never runs after a failed
	// verify or setup command — it would only report on a stale screen.
	if v.Passed && len(e2eGoals) > 0 {
		if len(teardown) > 0 {
			defer d.e2eTeardown(run.sessionID, teardown, scope, verifyEnvFrom(slotCtx), log)
		}
		for _, command := range setup {
			if !runOne(command, func() (focuspipeline.VerificationResult, error) {
				return d.verify(verifyCtx, run.sessionID, command)
			}) {
				return none, true
			}
			if !v.Passed {
				break
			}
		}
		for _, goal := range e2eGoals {
			if !v.Passed {
				break
			}
			runner := d.e2e
			if p.DelegatedE2E() && d.delegatedE2E != nil {
				runner = d.delegatedE2E
			}
			if !runOne(goal, func() (focuspipeline.VerificationResult, error) {
				if !p.DelegatedE2E() {
					return runner(run.ctx, run.sessionID, goal)
				}
				return runner(d.e2eRunContext(run.ctx, run.sessionID, p), run.sessionID, goal)
			}) {
				return none, true
			}
		}
	}

	turn := countUserTurns(d.sessions.TranscriptPath(run.sessionID))
	act := none
	var prev focuspipeline.Pipeline
	updated, _, err := store.Update(run.sessionID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		prev = p
		next, a, err := focuspipeline.Apply(p, focuspipeline.Event{Kind: focuspipeline.EventVerification, Turn: turn, Verification: &v}, d.now())
		act = a
		return next, err
	})
	if err != nil {
		log.Warn().Err(err).Msg("focus: apply verification failed")
		return none, true
	}
	// A passing verification is how a pipeline without a merge stage ends:
	// the after-finish steps run here, outside the store's lock.
	d.pipelineFinished(run.sessionID, prev, updated)
	if saved, found, err := store.Get(run.sessionID); err == nil && found && saved.Saved != nil && updated.Saved == nil {
		updated = saved
	}
	stream.pipeline(updated, focusNextPrompt(act))
	stream.focusDone()
	return act, true
}

// logE2EResult leaves one server log line per end-to-end goal: a passing
// goal was otherwise recorded nowhere but the turn feed, which a restart
// clears. The goal is the plan's text; the checker's transcript is not
// logged.
func logE2EResult(log zerolog.Logger, r focuspipeline.VerificationResult, took time.Duration) {
	if !r.E2E {
		return
	}
	ev := log.Info()
	if !r.Passed {
		ev = log.Warn()
	}
	goal := []rune(r.Command)
	if len(goal) > 200 {
		goal = append(goal[:200], '…')
	}
	ev.Str("goal", string(goal)).Bool("passed", r.Passed).Bool("skipped", r.Skipped).
		Dur("took", took).Msg("focus: end-to-end goal checked")
}

// focusVerifyCommands are a verification's shell commands (the plan's
// verify list) and, in review, its end-to-end goals after them (the plan's
// e2e list — computer_use goals, never shell commands; see focus_e2e.go),
// which only a pipeline that opted in to them (Pipeline.E2E) has.
func focusVerifyCommands(p focuspipeline.Pipeline) (verify, e2e []string) {
	if p.Plan == nil {
		return nil, nil
	}
	verify = cleanedCommands(p.Plan.Verify)
	if p.E2E && p.CurrentKind() == focuspipeline.StageReview && !p.E2ESkippedHere() {
		// A goal a script stands for runs as that script (a verify
		// command by now): the checker is asked only about new goals.
		for _, goal := range cleanedCommands(p.Plan.E2E) {
			if _, covered := p.ScriptFor(goal); !covered {
				e2e = append(e2e, goal)
			}
		}
	}
	return verify, e2e
}

// focusE2ESetup are the shell commands around the end-to-end goals: none
// when no goal runs.
func focusE2ESetup(p focuspipeline.Pipeline, goals []string) (setup, teardown []string) {
	if p.Plan == nil || len(goals) == 0 {
		return nil, nil
	}
	return cleanedCommands(p.Plan.E2ESetup), cleanedCommands(p.Plan.E2ETeardown)
}

// focusE2ETeardownTimeout bounds one teardown command.
const focusE2ETeardownTimeout = 2 * time.Minute

// e2eTeardown runs the plan's teardown commands after the end-to-end
// goals, whatever their result and also when the run was cancelled — what
// the setup launched must not outlive the check. A failing teardown is
// logged, never a verification fact.
func (d *focusDriver) e2eTeardown(sessionID string, commands []string, scope *procscope.Scope, env []string, log zerolog.Logger) {
	for _, command := range commands {
		ctx, cancel := context.WithTimeout(withVerifyEnv(withVerifyScope(context.WithoutCancel(d.ctx), scope), env...), focusE2ETeardownTimeout)
		result, err := d.verify(ctx, sessionID, command)
		cancel()
		if err != nil || !result.Passed {
			log.Warn().Err(err).Str("command", command).Int("exit_code", result.ExitCode).Msg("focus: end-to-end teardown command failed")
		}
	}
}

func cleanedCommands(list []string) []string {
	var out []string
	for _, c := range list {
		if c = strings.TrimSpace(c); c != "" {
			out = append(out, c)
		}
	}
	return out
}

// focusVerifyCommand runs one verify command in the session's folder as the
// pipeline's verification does. What it starts is stopped when it returns,
// or added to the verification run's scope (withVerifyScope) when there is
// one.
func focusVerifyCommand(store *session.Store) func(ctx context.Context, sessionID, command string) (focuspipeline.VerificationResult, error) {
	return func(ctx context.Context, sessionID, command string) (focuspipeline.VerificationResult, error) {
		results, _, err := runTaskVerificationCommands(ctx, store, sessionID, "", []string{command}, focusVerifyTimeout, focusprobe.FailureExcerpt)
		if err != nil || len(results) == 0 {
			return focuspipeline.VerificationResult{Command: command}, err
		}
		r := results[0]
		return focuspipeline.VerificationResult{
			Command: command, ExitCode: r.ExitCode, TimedOut: r.TimedOut,
			Passed: r.Status == "passed", Excerpt: r.Output,
		}, nil
	}
}

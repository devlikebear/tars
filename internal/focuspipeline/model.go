// Package focuspipeline is the server side of Focus mode
// (docs/decisions/focus-mode.md): a development pipeline attached to one
// ordinary chat session.
//
// The package is deliberately small and mostly pure:
//
//   - model.go   the persisted pipeline (stages, gates, cards, plan)
//   - blocks.go  the parser for the <focus-*> blocks a focus turn ends with
//   - machine.go Apply, the pure state machine fed by turn completions and
//     gate actions
//   - guidance.go the stage instructions appended to each focus turn
//   - store.go   <workspace>/sessions/<id>.pipeline.json
//   - template.go the stage lists a pipeline can start from (development,
//     writing, research, and the workspace's own)
//   - goal.go    goal mode: the fixed policy that decides the gates when
//     nobody is at them
//   - finding_add.go the developer's own findings, joining a review or
//     pr_review round
//   - second_opinion.go the opt-in second opinion review: another tier's
//     findings joining a review stage's first round
//   - harness.go, harness_lesson.go, harness_library.go the opt-in harness
//     proposal: a merged pipeline's facts, the lessons a model draws from
//     them, and the repository's library of lessons proposed and adopted
//   - promotion.go, promotion_ledger.go, promotion_check.go the opt-in
//     verify promotion: recurrence keys, the repository's recurrence
//     ledger, and the checks a model proposes for recurring defects
//
// Stage transitions are decided by facts (blocks, gate actions, and from P2
// on verification exit codes) and never by asking the model whether a stage
// is done.
package focuspipeline

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"
)

// Version is the pipeline file format version.
const Version = 1

// StageID names one stage of the development loop.
type StageID string

// The stages, in pipeline order.
const (
	StagePlan     StageID = "plan"
	StageBuild    StageID = "build"
	StageReview   StageID = "review"
	StagePR       StageID = "pr"
	StagePRReview StageID = "pr_review"
	StageMerge    StageID = "merge"
)

// StageOrder is the order of the development template's stages, the
// default every pipeline had before templates (template.go). A stage of
// another template keeps one of these as its Kind.
var StageOrder = []StageID{StagePlan, StageBuild, StageReview, StagePR, StagePRReview, StageMerge}

// StageStatus is where a stage stands.
type StageStatus string

// Stage statuses.
const (
	StatusPending StageStatus = "pending"
	StatusActive  StageStatus = "active"
	StatusDone    StageStatus = "done"
	StatusSkipped StageStatus = "skipped"
	StatusBlocked StageStatus = "blocked"
)

// Gates the developer acts on. GateNone means no gate is open.
const (
	GateNone    = ""
	GatePlan    = "plan"
	GateTriage  = "triage"
	GatePR      = "pr"
	GateMerge   = "merge"
	GateBlocked = "blocked"
)

// Card kinds, in deck priority order.
const (
	CardGate     = "gate"
	CardDecision = "decision"
	CardFinding  = "finding"
	CardFailure  = "failure"
	CardReport   = "report"
	CardChange   = "change"
	CardNotice   = "notice"
)

// Card states.
const (
	CardUnseen  = "unseen"
	CardSeen    = "seen"
	CardDecided = "decided"
)

// DefaultLimits are the loop limits a plan does not override.
var DefaultLimits = map[StageID]int{StageBuild: 3, StageReview: 2, StagePR: 3}

// Stage is one step of the pipeline.
type Stage struct {
	ID        StageID     `json:"id"`
	Status    StageStatus `json:"status"`
	Iteration int         `json:"iteration"`
	Limit     int         `json:"limit,omitempty"`
	// Turns counts the focus turns completed in the stage (build's
	// no-progress cap).
	Turns int `json:"turns,omitempty"`
	// Kind is the behaviour the stage runs with (template.go): one of the
	// development stages. Empty means the stage's own id, which is every
	// pipeline from before templates.
	Kind StageID `json:"kind,omitempty"`
	// Label is the template's name for the stage, shown as written.
	Label string `json:"label,omitempty"`
	// Instructions replace the kind's default stage instructions, and
	// FixInstructions a review-kind stage's fix-turn instructions.
	Instructions    string `json:"instructions,omitempty"`
	FixInstructions string `json:"fix_instructions,omitempty"`
	// Bot is the id of the bot that does the stage (bots.go); empty names
	// none. Nothing reads it to run a turn yet.
	Bot string `json:"bot,omitempty"`
	// BotDefault says the server gave the stage its built-in bot because the
	// template named none for it (WithDefaultBots); a person did not choose
	// it. Never set in a template.
	BotDefault bool `json:"bot_default,omitempty"`
}

// KindOf is the behaviour the stage runs with: its Kind, or its id.
func (s Stage) KindOf() StageID {
	if s.Kind != "" {
		return s.Kind
	}
	return s.ID
}

// Card is one item of the focus deck.
type Card struct {
	ID    string  `json:"id"`
	Kind  string  `json:"kind"`
	Stage StageID `json:"stage"`
	// Turn is the transcript turn (1-based count of user messages) the card
	// came from; 0 when it came from no turn.
	Turn int `json:"turn"`
	// Seq is the pipeline's own count of completed turns (Pipeline.TurnSeq)
	// when the card was added: the decisions one turn asked share it. Turn
	// cannot tell turns apart when the transcript does not grow with them
	// (0 on cards from before it was recorded).
	Seq int `json:"seq,omitempty"`
	// Iteration is the stage's round the card came from (0 on cards from
	// before it was recorded).
	Iteration int             `json:"iteration,omitempty"`
	Title     string          `json:"title"`
	Payload   json.RawMessage `json:"payload,omitempty"`
	State     string          `json:"state"`
	Decision  string          `json:"decision,omitempty"`
	CreatedAt time.Time       `json:"created_at"`
	// DecidedBy is where the developer decided the card — AnswerPhone,
	// AnswerDesk or AnswerGoal — and DecidedAt when; absent on cards decided
	// before this was recorded, and on cards the pipeline closed by itself
	// (superseded, stopped). docs/decisions/mobile-remote.md phase 3 reads
	// them to measure how much is answered from a phone.
	DecidedBy string     `json:"decided_by,omitempty"`
	DecidedAt *time.Time `json:"decided_at,omitempty"`
	// Bot is the bot whose turn added the card (ApplyBotTurn); empty for a
	// card no bot's turn added, and in a pipeline without bots.
	Bot string `json:"bot,omitempty"`
	// ReversedBy and ReversedAt say the developer took the decision back
	// (EventReopen); the decision itself stays. Reopens, on a finding,
	// names the reversed card whose new decision this card carries.
	ReversedBy string     `json:"reversed_by,omitempty"`
	ReversedAt *time.Time `json:"reversed_at,omitempty"`
	Reopens    string     `json:"reopens,omitempty"`
	// Notes are what the developer said about the card; each went to the
	// agent with the card's title on the next turn.
	Notes []CardNote `json:"notes,omitempty"`
}

// Where a card was decided.
const (
	AnswerPhone = "phone" // a paired phone (role focus)
	AnswerDesk  = "desk"  // the console or any other API caller
	AnswerGoal  = "goal"  // goal mode, with nobody at the gate
)

// Plan is what the plan stage proposes and G1 approves.
type Plan struct {
	Goal   string     `json:"goal"`
	Tasks  []PlanTask `json:"tasks"`
	Stages []StageID  `json:"stages"`
	Verify []string   `json:"verify"`
	E2E    []string   `json:"e2e,omitempty"`
	// E2ESetup are shell commands run in the session's folder before the
	// end-to-end goals, every time: they build the working tree and bring
	// the app under test to the screen, so the goals never check a copy
	// that was installed or started before the change. E2ETeardown are
	// run after the goals, whatever their result.
	E2ESetup    []string       `json:"e2e_setup,omitempty"`
	E2ETeardown []string       `json:"e2e_teardown,omitempty"`
	Limits      map[string]int `json:"limits,omitempty"`
	// Checks, Screens, Saved and NotNow are the blueprint (blueprint.go):
	// kept only in a pipeline whose template is marked Blueprint. Every
	// check's command is in Verify.
	Checks  []PlanCheck  `json:"checks,omitempty"`
	Screens []PlanScreen `json:"screens,omitempty"`
	Saved   []string     `json:"saved,omitempty"`
	NotNow  []string     `json:"not_now,omitempty"`
	// Diagram is the visual plan's Mermaid source (visual_plan.go): kept
	// only in a pipeline that asked for a visual plan, where Screens are
	// kept for a wireframe too. Shown to the person, read by no transition.
	Diagram string `json:"diagram,omitempty"`
}

// PlanTask is one task of a plan and what "done" means for it.
type PlanTask struct {
	Title string `json:"title"`
	Done  string `json:"done"`
	// Stage is the work stage the task belongs to, for templates with more
	// than one; empty means every work stage.
	Stage StageID `json:"stage,omitempty"`
}

// PRInfo is the pull request a pipeline opened (P4).
type PRInfo struct {
	Number int    `json:"number"`
	URL    string `json:"url"`
	State  string `json:"state"`
	// MergeState, Checks and the head are the latest probe's (P4).
	MergeState string    `json:"merge_state,omitempty"`
	Checks     []PRCheck `json:"checks,omitempty"`
	HeadOID    string    `json:"head_oid,omitempty"`
	HeadRef    string    `json:"head_ref,omitempty"`
	// MergeOID is the commit the PR merged as (the squash or merge commit
	// on the base branch); "" until it merges. The release train reads it.
	MergeOID string `json:"merge_oid,omitempty"`
	// HeadSince is when HeadOID was first seen (the last push); NoCI holds
	// while no probe of the PR has reported a check.
	HeadSince *time.Time `json:"head_since,omitempty"`
	NoCI      bool       `json:"no_ci,omitempty"`
}

// Pipeline is the persisted focus state of one session.
type Pipeline struct {
	Version   int     `json:"version"`
	SessionID string  `json:"session_id"`
	Goal      string  `json:"goal"`
	Stages    []Stage `json:"stages"`
	Current   StageID `json:"current"`
	Plan      *Plan   `json:"plan,omitempty"`
	// OpenGate is the gate waiting for the developer, GateNone when none.
	OpenGate string  `json:"open_gate,omitempty"`
	Cards    []Card  `json:"cards"`
	PR       *PRInfo `json:"pr,omitempty"`
	// TasksDone is the latest build report's claim that every task is
	// complete; build exits when it holds and verification passes.
	TasksDone bool `json:"tasks_done,omitempty"`
	// AwaitingVerification is set when a build turn asked for verification
	// and cleared by its result, so a stale result changes nothing.
	AwaitingVerification bool `json:"awaiting_verification,omitempty"`
	// VerifyWaiting is set while the pipeline's verification waits for the
	// machine's verification slot (focus.max_verifying) and cleared when it
	// starts, is cancelled, or the server starts again. No transition reads
	// it; a wait is never a verification result.
	VerifyWaiting *VerifyWait `json:"verify_waiting,omitempty"`
	// PendingTurn is the prompt of the turn the server owes the pipeline:
	// set with every send_turn action, cleared when a turn completes or the
	// pipeline stops. A server restart that finds it set (or verification
	// awaited) raises the interrupted gate instead of resuming silently.
	PendingTurn string `json:"pending_turn,omitempty"`
	// Worker is the bot whose conversation the latest owed turn goes to
	// (WorkerFor), saved when the turn became owed: routing reads it and
	// never works it out again. Empty for a pipeline without bots.
	Worker string `json:"worker,omitempty"`
	// Attempt is the bot turn that has started and whose result is not
	// recorded yet (attempt.go); TurnLog says which bot ran each of the
	// newest turns. Both only in a pipeline with bots.
	Attempt *Attempt       `json:"attempt,omitempty"`
	TurnLog []TurnLogEntry `json:"turn_log,omitempty"`
	// UsedBots are the bots that have started a turn, whose conversation
	// is never made again by itself, and FreshConversations those a person
	// allowed a new one after it went missing (attempt.go).
	UsedBots           []string `json:"used_bots,omitempty"`
	FreshConversations []string `json:"fresh_conversations,omitempty"`
	// GateNotes and LastChecks keep, for the handoff (handoff.go), a
	// person's notes at the gates and the latest checks.
	GateNotes []GateNote `json:"gate_notes,omitempty"`
	// QueuedNotes are instructions the developer sent while a turn ran,
	// waiting for the next turn (notes.go).
	QueuedNotes []QueuedNote `json:"queued_notes,omitempty"`
	// Said are the words a person added to the task — instructions sent
	// while it ran, notes on cards, a note with a gate's answer — and
	// Criticals every critical stop it held at, kept for its template's
	// evidence (template_evidence.go). Nil on a pipeline nobody said
	// anything to and that never held.
	Said       []SaidNote     `json:"said,omitempty"`
	Criticals  []CriticalMark `json:"criticals,omitempty"`
	LastChecks *LastChecks    `json:"last_checks,omitempty"`
	// TurnSeq counts the turns completed while the pipeline was active,
	// stamped on every card as Card.Seq.
	TurnSeq int `json:"turn_seq,omitempty"`
	// LastFailure is the build's latest verification failure, for repeat
	// detection and the blocked gate's retry.
	LastFailure *FailureFact `json:"last_failure,omitempty"`
	// QASessionID is the hidden Q&A session of the pipeline (ADR §8), and
	// QATurns maps a card id to the Q&A turns asked about it. Q&A changes
	// nothing else.
	QASessionID string           `json:"qa_session_id,omitempty"`
	QATurns     map[string][]int `json:"qa_turns,omitempty"`
	UpdatedAt   time.Time        `json:"updated_at"`
	// FinishedAt is when the pipeline ran to its end (Finished), stamped once
	// by Apply; nil while it runs and for pipelines finished before P5. The
	// release train compares it, not UpdatedAt, with the latest tag, since
	// acknowledging a card later moves UpdatedAt.
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	// Kind is KindRelease for a pipeline started from the release train;
	// empty for feature work.
	Kind string `json:"kind,omitempty"`
	// Kickoff is the first turn's text when it differs from Goal (a release
	// lists every merged change there); stage guidance repeats only Goal.
	Kickoff string `json:"kickoff,omitempty"`
	// ReleaseItems are the sessions a release pipeline ships, and
	// ReleaseSince the cut-off its list started from (the latest tag then);
	// once the release finishes, the release train treats both as released.
	ReleaseItems []string   `json:"release_items,omitempty"`
	ReleaseSince *time.Time `json:"release_since,omitempty"`
	// BaseCommit is HEAD of the session's folder when the pipeline's first
	// turn ran, before any change: the review diff starts there (P3).
	BaseCommit string `json:"base_commit,omitempty"`
	// Review is the review loop's position in its round (P3).
	Review ReviewState `json:"review,omitzero"`
	// PRDraft is the draft G3 approved (P4, pr.go). PRWait is what the
	// pipeline waits for after a write turn (PRWaitOpen, PRWaitFix,
	// PRWaitMerge) and PRProbes how many probes found nothing meanwhile.
	// PRFixCursor is the card count at the last fix turn: findings from
	// there on are the next round's.
	PRDraft     *PRDraft `json:"pr_draft,omitempty"`
	PRWait      string   `json:"pr_wait,omitempty"`
	PRProbes    int      `json:"pr_probes,omitempty"`
	PRFixCursor int      `json:"pr_fix_cursor,omitempty"`
	// PRUnavailable is the latest probe's error while gh cannot run; a
	// probe that runs clears it.
	PRUnavailable string `json:"pr_unavailable,omitempty"`
	// PRUnavailableRun counts the probes in a row that could not run gh,
	// on a pipeline with CriticalStops only (critical.go).
	PRUnavailableRun int `json:"pr_unavailable_run,omitempty"`
	// WorktreeEnd is how the session worktree ended once the pipeline
	// finished (server-recorded).
	WorktreeEnd *WorktreeEnd `json:"worktree_end,omitempty"`
	// ArchivedAt is when the person archived the task (cleanup.go): it
	// leaves the focus board and nothing runs for it. Server-recorded.
	ArchivedAt *time.Time `json:"archived_at,omitempty"`
	// Template is the id of the template the stages came from (template.go);
	// empty is the development template.
	Template string `json:"template,omitempty"`
	// TemplateVersion is the template and version the stages were copied
	// from (template_versions.go). Set by the server when it creates the
	// pipeline; nil on pipelines from before versions, and on ones made
	// with New in tests.
	TemplateVersion *TemplateRef `json:"template_version,omitempty"`
	// E2E opts the pipeline in to end-to-end goals: the plan may list them
	// (e2e, e2e_setup, e2e_teardown) and review runs them through
	// computer_use after the verification commands. Off by default — the
	// shell commands in verify are the checks; a plan's end-to-end fields
	// are dropped and never run.
	E2E bool `json:"e2e_enabled,omitempty"`
	// E2EChecker is the checker a pipeline's delegated end-to-end checks
	// go to first (e2e_delegated.go): CheckerAside or CheckerClaudeChrome,
	// chosen by the server when the pipeline was created. Empty on every
	// pipeline that never asked for delegated checks, which keep the
	// computer_use path above.
	E2EChecker string `json:"e2e_checker,omitempty"`
	// E2EWindow is E2EWindowRegular when a person at the desk opted the
	// pipeline in to running Aside's delegated checks in the profile's
	// regular, signed-in window; "" is the private (incognito) window.
	// Only set with E2EChecker, only from a create request (never from a
	// repository file or config).
	E2EWindow string `json:"e2e_window,omitempty"`
	// E2ESkipped are the stages a person let go on without their delegated
	// checks after the checker gave no answer (GateSkipCheck).
	E2ESkipped []StageID `json:"e2e_skipped,omitempty"`
	// GoalMode is the pipeline's goal mode (goal.go): the server decides
	// every gate itself and pushes the pipeline to its end.
	GoalMode *GoalMode `json:"goal_mode,omitempty"`
	// CriticalStops opts the pipeline in to critical stops (critical.go):
	// where goal mode would end on something only a person can settle, it
	// holds with Critical set and goes on once that is answered. Off —
	// every pipeline that did not ask for it — ends goal mode as before.
	CriticalStops bool      `json:"critical_stops,omitempty"`
	Critical      *Critical `json:"critical,omitempty"`
	// AllowOnce is the irreversible action a person let through once at a
	// critical stop (irreversible.go): the next turn runs without the rule
	// or the hook check that refused it, and the server clears it then.
	AllowOnce *AllowOnce `json:"allow_once,omitempty"`
	// SecretsAllowed are the fingerprints of secret-check hits a person
	// said are not secrets (secret.go): they stop the task no more.
	SecretsAllowed []string `json:"secrets_allowed,omitempty"`
	// CriticalSeen are the fingerprints of irreversible-action facts the
	// server already answered (critical_facts.go): a stop raised, or one
	// not raised, for the same facts is not answered again.
	CriticalSeen []string `json:"critical_seen,omitempty"`
	// SecondOpinion opts the pipeline in to the second opinion review
	// (second_opinion.go): another tier reviews the first round of each
	// review-kind stage. Nil — every pipeline that did not ask for it —
	// is off.
	SecondOpinion *SecondOpinion `json:"second_opinion,omitempty"`
	// ExecTier opts the pipeline in to running its execution turns (build,
	// fix rounds) on another tier, and labels it for the measurement report
	// (exec_tier.go). Nil — every pipeline that did not ask for it — runs
	// every turn on the session's tier.
	ExecTier *ExecTier `json:"exec_tier,omitempty"`
	// SecondEngine opts the pipeline in to the engine switch
	// (engine_switch.go): SecondEngineAuto or a tier name, set by the server
	// at create for a pipeline with critical stops. Empty — every pipeline
	// that did not opt in — never switches. EngineSwitched is the switch it
	// made, at most one.
	SecondEngine   string        `json:"second_engine,omitempty"`
	EngineSwitched *EngineSwitch `json:"engine_switched,omitempty"`
	// Engine is the engine the task runs on when it named one (engine.go):
	// nil — every task on Auto — runs on the tiers. EngineLog is every
	// engine switch the task made, manual or automatic, in one form.
	Engine    *EngineChoice  `json:"engine,omitempty"`
	EngineLog []EngineSwitch `json:"engine_log,omitempty"`
	// EngineReservation is a person's handoff to another engine, waiting
	// for its boundary or what became of it, and HandoffFacts the working
	// tree as the server read it when the handoff was applied
	// (engine_handoff.go).
	EngineReservation *EngineReservation `json:"engine_reservation,omitempty"`
	HandoffFacts      *HandoffFacts      `json:"handoff_facts,omitempty"`
	// Harness opts the pipeline in to a harness proposal once it finishes
	// with its work merged (harness.go). Nil — every pipeline that did not
	// ask for it — is off. HarnessFrom marks a pipeline that is itself a
	// harness proposal.
	Harness     *HarnessOptIn  `json:"harness,omitempty"`
	HarnessFrom *HarnessSource `json:"harness_from,omitempty"`
	// Promotion opts the pipeline in to verify promotion once it finishes
	// with its work merged (promotion.go): its fixed findings join the
	// repository's recurrence ledger, and a finding that keeps coming back
	// is proposed as a check. Nil — every pipeline that did not ask for
	// it — is off.
	Promotion *PromotionOptIn `json:"verify_promotion,omitempty"`
	// MemoryFrom marks a pipeline the server opened to promote a
	// development memory to a rule (decision M10): when its pull request
	// merges, the memory is marked in the repository. Nil on every other
	// pipeline.
	MemoryFrom *MemorySource `json:"memory_from,omitempty"`
	// RepoVerify is the repository's default verify list (.tars/verify.json
	// of the session's folder, read when the pipeline was created): every
	// plan's verify carries these commands, and no edit removes them
	// (MergeRepoVerify). Empty — a repository without the file — changes
	// nothing.
	RepoVerify []string `json:"repo_verify,omitempty"`
	// E2EScripts are the scripts the server accepted for delegated
	// end-to-end goals in this task (AppendCheckByServer), RepoE2EScripts
	// those the repository already had when the task was created
	// (.tars/e2e-scripts.json), E2EScriptTool how a new one is written
	// (ScriptToolPlaywright, ScriptToolAgentBrowser; empty: no tool, no
	// script) and E2EScriptAsked the goals already asked about
	// (e2e_script.go). All empty on a pipeline without delegated checks.
	E2EScripts     []E2EScript `json:"e2e_scripts,omitempty"`
	RepoE2EScripts []E2EScript `json:"repo_e2e_scripts,omitempty"`
	E2EScriptTool  string      `json:"e2e_script_tool,omitempty"`
	E2EScriptAsked []string    `json:"e2e_script_asked,omitempty"`
	// BrowserCheck is how a shell in the session's folder runs the
	// scripted-browser CLI (agent-browser), found when the pipeline was
	// created (browser_check.go): the plan stage is then taught to prove a
	// web UI change with a scripted check in verify. Empty — the CLI is not
	// on this desk — changes nothing.
	BrowserCheck string `json:"browser_check,omitempty"`
	// WebUI copies the template's WebUI: the work is a web page someone
	// uses, so the browser-check teaching applies without a pr stage.
	WebUI bool `json:"web_ui,omitempty"`
	// Blueprint copies the template's Blueprint: the plan carries a
	// blueprint for someone who cannot read code, and the leader may ask
	// questions before it (blueprint.go). CheckResults are the approved
	// blueprint's checks with their latest results; nil without checks.
	Blueprint    bool          `json:"blueprint,omitempty"`
	CheckResults []CheckResult `json:"check_results,omitempty"`
	// VisualPlan opts the pipeline in to a visual plan (visual_plan.go):
	// "wireframe" or "diagram". Empty is off: the plan carries no picture.
	VisualPlan string `json:"visual_plan,omitempty"`
	// SaveVersion has the server save the work as a version once the
	// pipeline finishes (saved.go): set by the server for an easy-mode
	// project, which has no pull request. Saved is how that went.
	SaveVersion bool          `json:"save_version,omitempty"`
	Saved       *SavedVersion `json:"saved,omitempty"`
	// GoalAfterPlan turns goal mode on the moment a person approves the
	// plan (GoalDueOnApproval): set by the server for an easy-mode project,
	// whose owner cannot judge a reviewer's finding. Goal mode is otherwise
	// turned on by an admin only.
	GoalAfterPlan bool `json:"goal_after_plan,omitempty"`
	// PlanHold keeps the session in the plan permission mode until a person
	// approves the plan (plan_hold.go): set by the server for a task proposed
	// from the focus board's input. Nil for every other pipeline.
	PlanHold *PlanHold `json:"plan_hold,omitempty"`
	// Checks are the checks the pipeline's creator pinned (pinned.go):
	// every plan carries them and no edit removes them. Nil — every
	// pipeline started without them — changes nothing.
	Checks *PinnedChecks `json:"pinned_checks,omitempty"`
	// Bots are the bots the stages name, as people see them, and
	// botSnapshot the server's full copies (bots.go). Set together, by
	// WithBots, and never changed after the pipeline's first save.
	Bots        []PipelineBot `json:"bots,omitempty"`
	botSnapshot *botSnapshot
	// HandedOff marks a task another agent handed off through the tars
	// task CLI (handed_off.go), and HandoffChecks is its latest
	// verification round, each command with its exit code, so the handing
	// session can read back passes as well as failures. Nil for every other
	// pipeline, which changes nothing.
	HandedOff     *HandedOff  `json:"handed_off,omitempty"`
	HandoffChecks *LastChecks `json:"handoff_checks,omitempty"`
	// FromChat is the focus chat the task was made from ("Make a task",
	// docs/plans/focus-chat W4/W6): the chat's session id. It stays when the
	// chat is deleted; the screen then says so. Empty for every other
	// pipeline, which changes nothing.
	FromChat string `json:"from_chat,omitempty"`
	// MemoryUsed is the development memories the server put on the
	// pipeline's first turn (a <repo-memory> block, focus-first §8 phase
	// 4), set once by the server. Empty when development memory is off or
	// had nothing for the repository, which changes nothing.
	MemoryUsed []string `json:"memory_used,omitempty"`
	// Isolation is who decided whether the session works in its own
	// worktree (isolation.go): IsolationAuto or IsolationExplicit, set once
	// by the server at creation. Empty for a pipeline made before the field.
	Isolation string `json:"isolation,omitempty"`
}

// KindRelease marks a release pipeline, which the release train never lists.
const KindRelease = "release"

// New starts a pipeline for a session: every stage pending but plan, which
// is active.
func New(sessionID, goal string, now time.Time) Pipeline {
	return NewFromTemplate(sessionID, goal, DevTemplate(), now)
}

// NewFromTemplate starts a pipeline with a template's stages. The stages
// are copied into the pipeline, so editing the template later never changes
// a pipeline that is running. tpl must be valid (Template.Validate).
func NewFromTemplate(sessionID, goal string, tpl Template, now time.Time) Pipeline {
	stages := make([]Stage, 0, len(tpl.Stages))
	for _, ts := range tpl.Stages {
		stage := Stage{
			ID: ts.ID, Status: StatusPending, Label: strings.TrimSpace(ts.Label),
			Instructions: strings.TrimSpace(ts.Instructions), FixInstructions: strings.TrimSpace(ts.FixInstructions),
			Bot: strings.TrimSpace(ts.Bot),
		}
		if ts.Kind != "" && ts.Kind != ts.ID {
			stage.Kind = ts.Kind
		}
		stages = append(stages, stage)
	}
	stages[0].Status = StatusActive
	stages[0].Iteration = 1
	p := Pipeline{
		Version:   Version,
		SessionID: sessionID,
		Goal:      goal,
		Stages:    stages,
		Current:   StagePlan,
		Cards:     []Card{},
		UpdatedAt: now.UTC(),
	}
	if tpl.ID != DevTemplateID {
		p.Template = tpl.ID
	}
	p.WebUI = tpl.WebUI
	p.Blueprint = tpl.Blueprint
	return p
}

// CurrentKind is the behaviour of the current stage.
func (p Pipeline) CurrentKind() StageID {
	s, _ := p.Stage(p.Current)
	return s.KindOf()
}

// workStages counts the pipeline's build-kind stages.
func (p Pipeline) workStages() int {
	n := 0
	for _, s := range p.Stages {
		if s.KindOf() == StageBuild {
			n++
		}
	}
	return n
}

// hasStageKind reports whether the pipeline's template includes a stage of
// the given kind — e.g. whether a plan or build task should ever push or
// open a pull request (guidance.go's pushPRInWrongStageWarning): a
// template without a pr stage at all (writing, research) never mentions
// one.
// touchesWebUI reports whether the pipeline's work may be a web page, so
// that its plan is taught scripted browser checks: code work that ends in
// a pull request, or a template marked WebUI.
func (p Pipeline) touchesWebUI() bool {
	return p.WebUI || p.hasStageKind(StagePR)
}

func (p Pipeline) hasStageKind(kind StageID) bool {
	for _, s := range p.Stages {
		if s.KindOf() == kind {
			return true
		}
	}
	return false
}

// stageTasks are the plan's tasks of a work stage: those naming it, and,
// for the pipeline's first build-kind stage, those naming none (a plan the
// agent did not tag defaults to the first work stage, not every one of them).
func (p Pipeline) stageTasks(id StageID) []PlanTask {
	if p.Plan == nil {
		return nil
	}
	unassigned := id == p.firstWorkStage()
	var out []PlanTask
	for _, t := range p.Plan.Tasks {
		if t.Stage == id || (t.Stage == "" && unassigned) {
			out = append(out, t)
		}
	}
	return out
}

// firstWorkStage is the id of the pipeline's first build-kind stage, the
// one an untagged task is assigned to when there is more than one.
func (p Pipeline) firstWorkStage() StageID {
	for _, s := range p.Stages {
		if s.KindOf() == StageBuild {
			return s.ID
		}
	}
	return ""
}

// Stage returns the stage with id, or false.
func (p Pipeline) Stage(id StageID) (Stage, bool) {
	for _, s := range p.Stages {
		if s.ID == id {
			return s, true
		}
	}
	return Stage{}, false
}

// Active reports whether the pipeline still has a stage to work on: its
// current stage is active (not blocked, and not past the last stage).
func (p Pipeline) Active() bool {
	s, ok := p.Stage(p.Current)
	return ok && s.Status == StatusActive
}

// NeedsInput counts the cards waiting for the developer: unseen gates,
// decisions and findings. A card of a stage that is done or skipped no
// longer waits: the developer passed the stage (approved its gate, say)
// instead of answering, and nothing will act on an answer now.
func (p Pipeline) NeedsInput() int {
	n := 0
	for _, c := range p.Cards {
		if c.State != CardUnseen {
			continue
		}
		if s, ok := p.Stage(c.Stage); ok && (s.Status == StatusDone || s.Status == StatusSkipped) {
			continue
		}
		switch c.Kind {
		case CardGate, CardDecision, CardFinding:
			n++
		}
	}
	return n
}

// clone copies the slices and pointers Apply mutates so the caller's
// pipeline is never changed.
func (p Pipeline) clone() Pipeline {
	out := p
	out.Stages = append([]Stage(nil), p.Stages...)
	out.Cards = append([]Card{}, p.Cards...)
	out.CheckResults = append([]CheckResult(nil), p.CheckResults...)
	out.Bots = append([]PipelineBot(nil), p.Bots...)
	out.botSnapshot = p.botSnapshot.clone()
	out.TurnLog = append([]TurnLogEntry(nil), p.TurnLog...)
	out.UsedBots = append([]string(nil), p.UsedBots...)
	out.FreshConversations = append([]string(nil), p.FreshConversations...)
	out.GateNotes = append([]GateNote(nil), p.GateNotes...)
	out.QueuedNotes = append([]QueuedNote(nil), p.QueuedNotes...)
	out.Said = append([]SaidNote(nil), p.Said...)
	out.Criticals = append([]CriticalMark(nil), p.Criticals...)
	out.E2ESkipped = append([]StageID(nil), p.E2ESkipped...)
	if p.LastChecks != nil {
		lc := *p.LastChecks
		lc.Results = append([]HandoffCheck(nil), p.LastChecks.Results...)
		out.LastChecks = &lc
	}
	if p.AllowOnce != nil {
		a := *p.AllowOnce
		out.AllowOnce = &a
	}
	if p.EngineSwitched != nil {
		sw := *p.EngineSwitched
		out.EngineSwitched = &sw
	}
	if p.Engine != nil {
		e := *p.Engine
		out.Engine = &e
	}
	out.EngineLog = append([]EngineSwitch(nil), p.EngineLog...)
	if p.EngineReservation != nil {
		r := *p.EngineReservation
		out.EngineReservation = &r
	}
	if p.HandoffFacts != nil {
		f := *p.HandoffFacts
		f.Files = append([]string(nil), f.Files...)
		out.HandoffFacts = &f
	}
	out.SecretsAllowed = append([]string(nil), p.SecretsAllowed...)
	out.CriticalSeen = append([]string(nil), p.CriticalSeen...)
	out.MemoryUsed = append([]string(nil), p.MemoryUsed...)
	if p.TemplateVersion != nil {
		ref := *p.TemplateVersion
		out.TemplateVersion = &ref
	}
	if p.HandedOff != nil {
		h := *p.HandedOff
		out.HandedOff = &h
	}
	if p.HandoffChecks != nil {
		hc := *p.HandoffChecks
		hc.Results = append([]HandoffCheck(nil), p.HandoffChecks.Results...)
		out.HandoffChecks = &hc
	}
	if p.Attempt != nil {
		a := *p.Attempt
		out.Attempt = &a
	}
	if p.ArchivedAt != nil {
		at := *p.ArchivedAt
		out.ArchivedAt = &at
	}
	if p.Plan != nil {
		plan := clonePlan(*p.Plan)
		out.Plan = &plan
	}
	if p.PR != nil {
		pr := *p.PR
		pr.Checks = append([]PRCheck(nil), p.PR.Checks...)
		if p.PR.HeadSince != nil {
			at := *p.PR.HeadSince
			pr.HeadSince = &at
		}
		out.PR = &pr
	}
	if p.WorktreeEnd != nil {
		end := *p.WorktreeEnd
		out.WorktreeEnd = &end
	}
	if p.Saved != nil {
		saved := *p.Saved
		out.Saved = &saved
	}
	if p.PRDraft != nil {
		d := *p.PRDraft
		out.PRDraft = &d
	}
	if p.FinishedAt != nil {
		at := *p.FinishedAt
		out.FinishedAt = &at
	}
	out.ReleaseItems = append([]string(nil), p.ReleaseItems...)
	if p.ReleaseSince != nil {
		since := *p.ReleaseSince
		out.ReleaseSince = &since
	}
	if p.LastFailure != nil {
		f := *p.LastFailure
		f.Results = append([]VerificationResult(nil), f.Results...)
		out.LastFailure = &f
	}
	out.Review = p.Review.clone()
	if p.GoalMode != nil {
		g := *p.GoalMode
		if g.EndedAt != nil {
			at := *g.EndedAt
			g.EndedAt = &at
		}
		if g.ResumeAt != nil {
			at := *g.ResumeAt
			g.ResumeAt = &at
		}
		out.GoalMode = &g
	}
	if p.Critical != nil {
		c := *p.Critical
		c.Actions = append([]string(nil), p.Critical.Actions...)
		c.Hits = append([]SecretHit(nil), p.Critical.Hits...)
		if p.Critical.NotifiedAt != nil {
			at := *p.Critical.NotifiedAt
			c.NotifiedAt = &at
		}
		out.Critical = &c
	}
	if p.SecondOpinion != nil {
		so := *p.SecondOpinion
		so.Done = append([]StageID(nil), p.SecondOpinion.Done...)
		out.SecondOpinion = &so
	}
	if p.ExecTier != nil {
		et := *p.ExecTier
		out.ExecTier = &et
	}
	if p.Harness != nil {
		h := *p.Harness
		if h.At != nil {
			at := *h.At
			h.At = &at
		}
		out.Harness = &h
	}
	if p.HarnessFrom != nil {
		from := *p.HarnessFrom
		from.Lessons = append([]string(nil), p.HarnessFrom.Lessons...)
		out.HarnessFrom = &from
	}
	if p.Promotion != nil {
		pr := *p.Promotion
		if pr.At != nil {
			at := *pr.At
			pr.At = &at
		}
		out.Promotion = &pr
	}
	if p.MemoryFrom != nil {
		from := *p.MemoryFrom
		out.MemoryFrom = &from
	}
	if p.RepoVerify != nil {
		out.RepoVerify = append([]string(nil), p.RepoVerify...)
	}
	out.E2EScripts = slices.Clone(p.E2EScripts)
	out.RepoE2EScripts = slices.Clone(p.RepoE2EScripts)
	out.E2EScriptAsked = slices.Clone(p.E2EScriptAsked)
	if p.Checks != nil {
		c := PinnedChecks{
			Verify: slices.Clone(p.Checks.Verify), E2E: slices.Clone(p.Checks.E2E),
			E2ESetup: slices.Clone(p.Checks.E2ESetup), E2ETeardown: slices.Clone(p.Checks.E2ETeardown),
		}
		out.Checks = &c
	}
	if p.QATurns != nil {
		out.QATurns = make(map[string][]int, len(p.QATurns))
		for k, v := range p.QATurns {
			out.QATurns[k] = append([]int(nil), v...)
		}
	}
	return out
}

func clonePlan(p Plan) Plan {
	out := p
	out.Tasks = append([]PlanTask(nil), p.Tasks...)
	out.Stages = append([]StageID(nil), p.Stages...)
	out.Verify = append([]string(nil), p.Verify...)
	out.E2E = append([]string(nil), p.E2E...)
	out.E2ESetup = append([]string(nil), p.E2ESetup...)
	out.E2ETeardown = append([]string(nil), p.E2ETeardown...)
	out.Limits = maps.Clone(p.Limits)
	out.Checks = append([]PlanCheck(nil), p.Checks...)
	out.Screens = append([]PlanScreen(nil), p.Screens...)
	for i := range out.Screens {
		out.Screens[i].Parts = append([]ScreenPart(nil), p.Screens[i].Parts...)
	}
	out.Saved = append([]string(nil), p.Saved...)
	out.NotNow = append([]string(nil), p.NotNow...)
	return out
}

package focuspipeline

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// The build loop (ADR §4, P2): a build turn that reports asks for
// verification; its result either loops (failure card + a fix turn), blocks
// (loop limit, the same failure twice, no progress), continues to the next
// task, or ends the stage when the report said every task is done.

// Blocked gate actions, accepted only on GateBlocked.
const (
	GateRetry    = "retry"
	GateInstruct = "instruct"
)

// Reasons a build blocks, in the blocked gate card's payload.
const (
	BlockedLimit      = "limit"
	BlockedRepeated   = "repeated"
	BlockedNoProgress = "no_progress"
	// BlockedInterrupted is a pipeline the server stopped mid-step (a
	// restart): retry resumes exactly the step that was cut off.
	BlockedInterrupted = "interrupted"
	// BlockedTurnFailed is a turn the server sent that ended in an error
	// (provider timeout, crash): retry sends it again.
	BlockedTurnFailed = "turn_failed"
)

// TurnFailedTitle is the title of the gate a failed server turn raises.
const TurnFailedTitle = "Turn failed"

// InterruptedTitle is the title of the gate an interruption raises.
const InterruptedTitle = "Pipeline interrupted"

// BlockedTitle is the title of the blocked gate card.
const BlockedTitle = "Build blocked"

// excerptRunes caps a failure excerpt carried into a prompt and a card.
const excerptRunes = 4000

// ErrInvalidVerification is a verification event without its facts.
var ErrInvalidVerification = errors.New("invalid verification event")

// Verification is one run of the plan's verification commands.
type Verification struct {
	Passed  bool                 `json:"passed"`
	Results []VerificationResult `json:"results"`
	// ScriptAdds and ScriptRefused are what the server found in the
	// scripts a script turn wrote (e2e_script.go): the verification after
	// that turn carries them.
	ScriptAdds    []E2EScript     `json:"script_adds,omitempty"`
	ScriptRefused []ScriptRefusal `json:"script_refused,omitempty"`
}

// VerificationResult is one command's outcome.
type VerificationResult struct {
	Command  string `json:"command"`
	ExitCode int    `json:"exit_code"`
	Passed   bool   `json:"passed"`
	TimedOut bool   `json:"timed_out,omitempty"`
	// Excerpt is the tail of the command's output.
	Excerpt string `json:"excerpt,omitempty"`
	// Skipped is an end-to-end goal (focus_e2e.go) that never ran its
	// check at all — no computer_use backend or driver configured — rather
	// than one that ran and failed. It counts as passed: the stage is not
	// blocked on a capability the environment does not have.
	Skipped bool `json:"skipped,omitempty"`
	// E2E marks an end-to-end goal's result, as opposed to a shell command's.
	E2E bool `json:"e2e,omitempty"`
	// Incomplete is a delegated end-to-end check that gave no verdict at
	// all — its checker hit a limit, a model error or a time-out, on every
	// checker it could go to (e2e_delegated.go). Never passed and never a
	// failure of the app: the stage stops on it (BlockedCheckerIncomplete).
	Incomplete bool `json:"incomplete,omitempty"`
	// Checker is the checker that answered a delegated check (or the last
	// one asked, when none did), and Reason its verdict's words: the text
	// after "VERDICT: FAIL:", or why there was no verdict.
	Checker string `json:"checker,omitempty"`
	Reason  string `json:"reason,omitempty"`
	// Window is E2EWindowRegular when Aside ran the delegated check in the
	// profile's regular, signed-in window (Pipeline.E2EWindow); "" for an
	// incognito window and every other check.
	Window string `json:"window,omitempty"`
	// NotRun is a command a re-verification never ran: an earlier command
	// that failed last time still failed, so it stopped there
	// (verify_order.go, Reason VerifyStoppedEarly). Never passed, never a
	// failure of its own.
	NotRun bool `json:"not_run,omitempty"`
	// Reused is why a passed command was not run again: it passed on
	// exactly this working tree in an earlier verification
	// (VerifyUnchangedTree).
	Reused string `json:"reused,omitempty"`
}

// ran reports whether the command actually ran (or was reused) in this
// verification.
func (r VerificationResult) ran() bool { return !r.NotRun }

// FailureFact is a failed verification as a failure card shows it.
type FailureFact struct {
	Command  string `json:"command"`
	ExitCode int    `json:"exit_code"`
	TimedOut bool   `json:"timed_out,omitempty"`
	// E2E is true when the failed check is an end-to-end goal.
	E2E     bool   `json:"e2e,omitempty"`
	Excerpt string `json:"excerpt,omitempty"`
	// Check is the failure in the check's own words, when the command
	// printed a CHECK FAILED block (browser_check.go). Nil otherwise.
	Check     *CheckReport         `json:"check,omitempty"`
	Iteration int                  `json:"iteration"`
	Results   []VerificationResult `json:"results,omitempty"`
}

// BlockedFact is the blocked gate card's payload.
type BlockedFact struct {
	Reason    string       `json:"reason"`
	Iteration int          `json:"iteration"`
	Limit     int          `json:"limit"`
	Failure   *FailureFact `json:"failure,omitempty"`
	// Prompt, Verify and SecondOpinion are what an interruption cut off:
	// the turn that was owed, the verification that was running, or the
	// second opinion review the round waited for.
	Prompt        string `json:"prompt,omitempty"`
	Verify        bool   `json:"verify,omitempty"`
	SecondOpinion bool   `json:"second_opinion,omitempty"`
	// Worker is the bot the cut-off turn was owed to. A retry sends it to
	// the same bot, whatever changed since.
	Worker string `json:"worker,omitempty"`
	// Error is why a server turn failed (BlockedTurnFailed).
	Error string `json:"error,omitempty"`
	// UsageLimit says the turn failed because the provider's usage
	// allowance is spent (UsageLimitError), and Resets is when it comes
	// back, in the provider's own words ("2:40pm (Asia/Seoul)"), or
	// ResetsAt when the provider gave a time. Easy mode tells the person
	// to wait instead of showing the error (vibe-coder-identity.md §4).
	UsageLimit bool       `json:"usage_limit,omitempty"`
	Resets     string     `json:"resets,omitempty"`
	ResetsAt   *time.Time `json:"resets_at,omitempty"`
	// BotUnavailable says the turn did not run because its bot's engine
	// could not be used (FailBotUnavailable). A retry tries the same bot on
	// the same engine; goal mode never retries it.
	BotUnavailable bool `json:"bot_unavailable,omitempty"`
	// BotSessionMissing is the bot whose used conversation was gone
	// (FailBotSessionMissing): only a retry with a fresh conversation may
	// make it a new one.
	BotSessionMissing string `json:"bot_session_missing,omitempty"`
	// Attempt is the bot turn that had started when it was cut off
	// (Interrupt): a retry says it may already have changed files.
	Attempt string `json:"attempt,omitempty"`
	// DeveloperFindings is how many of the findings the round at the
	// pr_review fix limit holds are the developer's own (BlockedPRFixLimit).
	DeveloperFindings int `json:"developer_findings,omitempty"`
}

var (
	digitRun = regexp.MustCompile(`[0-9]+`)
	spaceRun = regexp.MustCompile(`\s+`)
)

// key identifies a failure across runs: the command and its excerpt with
// numbers (durations, line counts, ports) and spacing ignored.
func (f FailureFact) key() string {
	excerpt := digitRun.ReplaceAllString(f.Excerpt, "#")
	excerpt = spaceRun.ReplaceAllString(strings.TrimSpace(excerpt), " ")
	return strings.TrimSpace(f.Command) + "\x00" + excerpt
}

// buildTurnCap is how many build turns may pass without the report claiming
// tasks_done before the loop blocks — whether they passed verification,
// missed their block or only asked questions: two turns per task plus the
// loop limit.
func buildTurnCap(p Pipeline) int {
	tasks := max(1, len(p.stageTasks(p.Current)))
	return 2*tasks + p.stageLimit(p.Current)
}

func (p Pipeline) stageLimit(id StageID) int {
	if s, ok := p.Stage(id); ok && s.Limit > 0 {
		return s.Limit
	}
	return p.limitFor(id)
}

func (p *Pipeline) stageRef(id StageID) *Stage {
	for i := range p.Stages {
		if p.Stages[i].ID == id {
			return &p.Stages[i]
		}
	}
	return nil
}

// buildTurnAction decides what a completed build turn asks for. A report
// without decisions runs verification; a decision pauses the loop until it
// is answered.
func buildTurnAction(p *Pipeline, b Blocks) Action {
	if s := p.stageRef(p.Current); s != nil {
		s.Turns++
	}
	if b.Report == nil || len(b.Report.Decisions) > 0 {
		p.AwaitingVerification = false
		return noAction
	}
	p.TasksDone = b.Report.TasksDone
	p.AwaitingVerification = true
	return Action{Kind: ActionRunVerification}
}

func applyVerification(p Pipeline, ev Event, now time.Time) (Pipeline, Action, error) {
	if ev.Verification == nil {
		return p, noAction, fmt.Errorf("%w: no results", ErrInvalidVerification)
	}
	if kind := p.CurrentKind(); !p.Active() || (kind != StageBuild && kind != StageReview) || p.OpenGate != GateNone || !p.AwaitingVerification {
		return p, noAction, nil // stale: the loop has moved on
	}
	next := p.clone()
	next.AwaitingVerification = false
	next.UpdatedAt = now
	v := *ev.Verification
	next.recordCheckResults(v, now)
	if checks := passedE2EChecks(v); len(checks) > 0 {
		// A failed goal leaves its failure card; a passed one left nothing,
		// so the pipeline could not show that its end-to-end goals ever ran.
		next.addCard(CardNotice, ev.Turn, NoticeE2EPassed, map[string]any{"checks": checks}, now)
	}
	scriptRound := false
	if next.CurrentKind() == StageReview && next.Review.ScriptCheck {
		next.applyScriptOutcome(v, ev.Turn, now)
		scriptRound = true
	}
	next.noteScriptsOwed(v, ev.Turn, now)
	if next.CurrentKind() == StageReview && next.DelegatedE2E() && !v.Passed {
		if out, act, ok := next.delegatedVerificationFailed(v, ev.Turn, now); ok {
			return out, act, nil
		}
	}
	if next.CurrentKind() == StageReview {
		if v.Passed && scriptRound && !next.Review.Fixed {
			// One more look at the diff the script turn changed, whether
			// the server kept its scripts or not; the round is not counted
			// against the stage's limit.
			next.Review = next.Review.nextRound()
			return next, Action{Kind: ActionSendTurn, Prompt: scriptRoundPrompt(v.ScriptRefused)}, nil
		}
		if v.Passed {
			return next.reviewVerificationPassed(ev.Turn, now)
		}
		return next.reviewVerificationFailed(v, ev.Turn, now)
	}
	if v.Passed {
		return next.verificationPassed(ev.Turn, now)
	}
	return next.verificationFailed(v, ev.Turn, now)
}

func (p Pipeline) verificationPassed(turn int, now time.Time) (Pipeline, Action, error) {
	p.LastFailure = nil
	if p.TasksDone {
		stage := p.advance()
		return p, Action{Kind: ActionSendTurn, Prompt: buildDonePrompt(stage)}, nil
	}
	build, _ := p.Stage(p.Current)
	if build.Turns >= buildTurnCap(p) {
		p.block(BlockedNoProgress, nil, turn, now)
		return p, noAction, nil
	}
	return p, Action{Kind: ActionSendTurn, Prompt: "Verification passed. Continue with the next task."}, nil
}

func (p Pipeline) verificationFailed(v Verification, turn int, now time.Time) (Pipeline, Action, error) {
	build := p.stageRef(p.Current)
	fact := failureFact(v, build.Iteration)
	repeated := p.LastFailure != nil && p.LastFailure.key() == fact.key()
	limit := p.stageLimit(p.Current)
	switch {
	case repeated:
		p.block(BlockedRepeated, &fact, turn, now)
		return p, noAction, nil
	case build.Iteration >= limit:
		p.block(BlockedLimit, &fact, turn, now)
		return p, noAction, nil
	}
	p.addCard(CardFailure, turn, failureTitle(fact), fact, now)
	p.LastFailure = &fact
	build.Iteration++
	build.Limit = limit
	return p, Action{Kind: ActionSendTurn, Prompt: failurePrompt(fact, build.Iteration, limit)}, nil
}

// block raises the blocked gate: the stage stops until the developer
// retries, instructs, or stops.
func (p *Pipeline) block(reason string, failure *FailureFact, turn int, now time.Time) {
	stage, _ := p.Stage(p.Current)
	if failure != nil {
		p.LastFailure = failure
	}
	p.raiseBlocked(blockedTitle(p.CurrentKind()), BlockedFact{
		Reason: reason, Iteration: stage.Iteration, Limit: p.stageLimit(p.Current), Failure: failure,
	}, turn, now)
}

// raiseBlocked opens the blocked gate on the current stage with its card.
func (p *Pipeline) raiseBlocked(title string, fact BlockedFact, turn int, now time.Time) {
	if fact.Prompt != "" && p.hasBots() {
		fact.Worker = p.Worker // the turn that was owed
		if fact.Prompt != p.PendingTurn {
			fact.Worker = WorkerFor(*p) // a round held back, never owed
		}
	}
	p.setStatus(p.Current, StatusBlocked)
	p.OpenGate = GateBlocked
	p.AwaitingVerification = false
	p.PendingTurn = ""
	// No result of a started attempt is recorded once its gate is up.
	p.Attempt = nil
	p.Review.SecondOpinionOwed = false
	p.addCard(CardGate, turn, title, fact, now)
}

// Interrupt raises the blocked gate on a pipeline the server stopped
// mid-step — verification awaited, a second opinion review owed or a turn
// owed — so a restart never resumes it silently (ADR §4: the developer
// decides). ok is false, and p is returned unchanged, when nothing was cut
// off.
func Interrupt(p Pipeline, now time.Time) (Pipeline, bool) {
	if !p.Active() || p.OpenGate != GateNone || (!p.AwaitingVerification && p.PendingTurn == "" && !p.Review.SecondOpinionOwed) {
		return p, false
	}
	next := p.clone()
	stage, _ := next.Stage(next.Current)
	fact := BlockedFact{
		Reason: BlockedInterrupted, Iteration: stage.Iteration, Limit: next.stageLimit(next.Current),
		Prompt: p.PendingTurn, Verify: p.AwaitingVerification, SecondOpinion: p.Review.SecondOpinionOwed,
	}
	if p.Attempt != nil {
		fact.Attempt = p.Attempt.ID
	}
	next.raiseBlocked(InterruptedTitle, fact, 0, now.UTC())
	next.UpdatedAt = now.UTC()
	return next, true
}

// FailTurn raises the blocked gate when the turn the server owed ended in
// an error, so the loop never stops silently; retry sends the turn again.
// ok is false, and p is returned unchanged, when no turn was owed.
func FailTurn(p Pipeline, errText string, now time.Time) (Pipeline, bool) {
	return failTurn(p, errText, false, now)
}

// FailBotUnavailable is FailTurn for a bot's turn that did not run because
// its engine could not be used: the blocked gate says so, and goal mode
// ends on it instead of retrying (GoalEndBotUnavailable).
func FailBotUnavailable(p Pipeline, errText string, now time.Time) (Pipeline, bool) {
	return failTurn(p, errText, true, now)
}

func failTurn(p Pipeline, errText string, botUnavailable bool, now time.Time) (Pipeline, bool) {
	if !p.Active() || p.OpenGate != GateNone || p.PendingTurn == "" {
		return p, false
	}
	next := p.clone()
	stage, _ := next.Stage(next.Current)
	fact := BlockedFact{
		Reason: BlockedTurnFailed, Iteration: stage.Iteration, Limit: next.stageLimit(next.Current),
		Prompt: p.PendingTurn, Error: tailRunes(strings.TrimSpace(errText), excerptRunes),
	}
	if UsageLimitError(errText) {
		fact.UsageLimit = true
		fact.Resets, fact.ResetsAt = UsageLimitResets(errText)
	}
	fact.BotUnavailable = botUnavailable
	next.raiseBlocked(TurnFailedTitle, fact, 0, now.UTC())
	next.UpdatedAt = now.UTC()
	return next, true
}

// resumable reports whether a blocked reason resumes the cut-off step on
// retry instead of starting a new round.
func resumable(reason string) bool {
	switch reason {
	case BlockedInterrupted, BlockedTurnFailed, BlockedPRMissing, BlockedPRClosed, BlockedNotMerged, BlockedCheckerIncomplete:
		return true
	}
	return false
}

// openBlockedFact is the payload of the open blocked gate's card.
func (p Pipeline) openBlockedFact() BlockedFact {
	var fact BlockedFact
	if i := p.openGateCard(); i >= 0 {
		_ = json.Unmarshal(p.Cards[i].Payload, &fact)
	}
	return fact
}

// applyBlockedGate answers the blocked gate: retry and instruct allow one
// more iteration; stop leaves the stage blocked.
func applyBlockedGate(p *Pipeline, ev Event, decide func()) (Pipeline, Action, error) {
	note := strings.TrimSpace(ev.Note)
	switch ev.Action {
	case GateStop:
		p.AwaitingVerification, p.PendingTurn = false, ""
		decide()
		return *p, noAction, nil
	case GateInstruct:
		if note == "" {
			return *p, noAction, fmt.Errorf("%w: instruct needs a note", ErrInvalidAction)
		}
	case GateRetry:
	case GateSkipCheck:
		return p.skipDelegatedCheck(decide)
	default:
		return *p, noAction, fmt.Errorf("%w: the blocked gate takes retry, instruct or stop", ErrInvalidAction)
	}
	fact := p.openBlockedFact()
	if ev.Fresh {
		// A new, empty conversation for the bot whose own one is gone:
		// only on the gate that says so, and only on a person's retry.
		if ev.Action != GateRetry || fact.BotSessionMissing == "" {
			return *p, noAction, fmt.Errorf("%w: a fresh conversation is only for a bot whose conversation is gone", ErrInvalidAction)
		}
		if !p.FreshAllowed(fact.BotSessionMissing) {
			p.FreshConversations = append(p.FreshConversations, fact.BotSessionMissing)
		}
	}
	s := p.stageRef(p.Current)
	s.Status = StatusActive
	if resumable(fact.Reason) {
		// Resume the step that was cut off, in the same round.
		decide()
		if ev.Action == GateRetry && fact.SecondOpinion {
			// Read-only, so running it again is safe.
			p.Review.SecondOpinionOwed = true
			return *p, Action{Kind: ActionSecondOpinion}, nil
		}
		if ev.Action == GateRetry && fact.Verify {
			p.AwaitingVerification = true
			return *p, Action{Kind: ActionRunVerification}, nil
		}
		prompt := note
		if ev.Action == GateRetry {
			prompt = fact.Prompt
			if prompt == "" {
				prompt = retryPrompt(p.LastFailure)
			}
		}
		if prompt == fact.Prompt {
			return *p, Action{Kind: ActionSendTurn, Prompt: withAttemptNote(prompt, fact), Worker: fact.Worker}, nil
		}
		return *p, Action{Kind: ActionSendTurn, Prompt: prompt}, nil
	}
	prompt := note
	worker := ""
	if ev.Action == GateRetry {
		prompt = retryPrompt(p.LastFailure)
		if fact.Prompt != "" {
			// The round the limit held back (a pr_review fix turn).
			prompt, worker = fact.Prompt, fact.Worker
		}
	}
	s.Limit = p.stageLimit(p.Current) + 1
	s.Iteration++
	s.Turns = 0
	if p.CurrentKind() == StageReview {
		if retry := reviewRetry(p, ev.Action); retry != "" {
			prompt = retry
		}
	}
	p.LastFailure = nil
	p.AwaitingVerification = false
	decide()
	return *p, Action{Kind: ActionSendTurn, Prompt: prompt, Worker: worker}, nil
}

func failureFact(v Verification, iteration int) FailureFact {
	fact := FailureFact{Iteration: iteration, Results: append([]VerificationResult(nil), v.Results...)}
	for _, r := range v.Results {
		if !r.Passed && r.ran() {
			fact.Command, fact.ExitCode, fact.TimedOut, fact.E2E = r.Command, r.ExitCode, r.TimedOut, r.E2E
			fact.Excerpt = tailRunes(strings.TrimSpace(r.Excerpt), excerptRunes)
			if !r.E2E && !r.TimedOut {
				fact.Check = ParseCheckReport(r.Excerpt)
			}
			break
		}
	}
	if fact.Command == "" {
		fact.Command = "verification"
	}
	for i := range fact.Results {
		fact.Results[i].Excerpt = tailRunes(fact.Results[i].Excerpt, excerptRunes)
	}
	return fact
}

func failureTitle(f FailureFact) string {
	if f.TimedOut {
		return fmt.Sprintf("Verification timed out: %s", f.Command)
	}
	if f.Check != nil {
		return f.Check.title()
	}
	return fmt.Sprintf("Verification failed: %s (exit %d)", f.Command, f.ExitCode)
}

func failurePrompt(f FailureFact, iteration, limit int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Verification failed (iteration %d of %d): `%s` ", iteration, limit, f.Command)
	if f.TimedOut {
		b.WriteString("timed out.")
	} else {
		fmt.Fprintf(&b, "ended with exit %d.", f.ExitCode)
	}
	writeExcerpt(&b, f.Excerpt)
	b.WriteString("\n\nFix the failure, run the verification commands yourself, and report.")
	return b.String()
}

func retryPrompt(f *FailureFact) string {
	if f == nil {
		return "Try once more: continue the build and report."
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Try once more. The last verification failure was `%s` (exit %d).", f.Command, f.ExitCode)
	writeExcerpt(&b, f.Excerpt)
	b.WriteString("\n\nTake a different approach, run the verification commands yourself, and report.")
	return b.String()
}

func writeExcerpt(b *strings.Builder, excerpt string) {
	if excerpt == "" {
		return
	}
	b.WriteString("\n\n```\n")
	b.WriteString(strings.ReplaceAll(excerpt, "```", "ˋˋˋ"))
	b.WriteString("\n```")
}

func buildDonePrompt(next StageID) string {
	const lead = "Verification passed and every task is done."
	if next == "" {
		return lead + " The pipeline is complete."
	}
	return fmt.Sprintf("%s Start the %s stage.", lead, next)
}

func tailRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return "…" + string(r[len(r)-n+1:])
}

// RecordQATurn stores the pipeline's Q&A session and the Q&A turn asked
// about a card. It changes nothing else (ADR §8). On error p is returned
// unchanged.
func RecordQATurn(p Pipeline, qaSessionID, cardID string, turn int, now time.Time) (Pipeline, error) {
	found := false
	for _, c := range p.Cards {
		if c.ID == cardID {
			found = true
			break
		}
	}
	if !found {
		return p, ErrCardNotFound
	}
	next := p.clone()
	next.QASessionID = qaSessionID
	if next.QATurns == nil {
		next.QATurns = map[string][]int{}
	}
	next.QATurns[cardID] = append(next.QATurns[cardID], turn)
	next.UpdatedAt = now.UTC()
	return next, nil
}

// NoticeE2EPassed is the title of the card a passing verification that ran
// end-to-end goals leaves, with each goal in its payload ("checks").
const NoticeE2EPassed = "end-to-end checks passed"

// E2ECheck is one end-to-end goal of a passing verification as its notice
// card shows it: the goal, whether it was skipped (no backend to run it),
// and the last lines of what the checker said.
type E2ECheck struct {
	Goal    string `json:"goal"`
	Skipped bool   `json:"skipped,omitempty"`
	Summary string `json:"summary,omitempty"`
	// Checker and Steps are a delegated check's (e2e_delegated.go): who
	// passed it and the end of its run as it reported it, bounded. They
	// are what a later step reads to write the check down as a script.
	Checker string `json:"checker,omitempty"`
	Steps   string `json:"steps,omitempty"`
}

// e2eSummaryLines and e2eSummaryRunes bound a check's summary on its card.
const (
	e2eSummaryLines = 3
	e2eSummaryRunes = 600
)

// passedE2EChecks lists the end-to-end goals of a passing verification; nil
// when it failed or ran none.
func passedE2EChecks(v Verification) []E2ECheck {
	if !v.Passed {
		return nil
	}
	var checks []E2ECheck
	for _, r := range v.Results {
		if r.E2E {
			check := E2ECheck{Goal: r.Command, Skipped: r.Skipped, Summary: summaryTail(r.Excerpt)}
			if r.Checker != "" {
				check.Checker, check.Steps = r.Checker, tailRunes(strings.TrimSpace(r.Excerpt), e2eStepsRunes)
			}
			checks = append(checks, check)
		}
	}
	return checks
}

// summaryTail is the last non-empty lines of an excerpt, capped.
func summaryTail(excerpt string) string {
	var lines []string
	for _, line := range strings.Split(excerpt, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) > e2eSummaryLines {
		lines = lines[len(lines)-e2eSummaryLines:]
	}
	out := []rune(strings.Join(lines, "\n"))
	if len(out) > e2eSummaryRunes {
		out = append([]rune("…"), out[len(out)-e2eSummaryRunes:]...)
	}
	return string(out)
}

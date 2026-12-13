package focuspipeline

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Event kinds Apply understands.
const (
	EventTurnCompleted = "turn_completed"
	EventGate          = "gate"
	// EventAdvance passes the current stage by hand: until fact-based
	// completion exists for it (build before P2, PR stages without gh).
	EventAdvance = "advance"
	// EventStop stops the pipeline at any time, gate open or not.
	EventStop = "stop"
	// EventVerification is the result of the verification a build turn
	// asked for (ActionRunVerification).
	EventVerification = "verification"
	// EventSecondOpinion is the result of the second opinion review a
	// review turn asked for (ActionSecondOpinion, second_opinion.go).
	EventSecondOpinion = "second_opinion"
)

// Gate actions.
const (
	GateApprove        = "approve"
	GateRequestChanges = "request_changes"
	GateStop           = "stop"
)

// Action kinds Apply returns.
const (
	ActionNone     = "none"
	ActionSendTurn = "send_turn"
	// ActionRunVerification asks the server to run the plan's verify
	// commands and feed the result back as EventVerification.
	ActionRunVerification = "run_verification"
	// ActionSecondOpinion asks the server to run the second opinion review
	// of the round and feed the result back as EventSecondOpinion.
	ActionSecondOpinion = "second_opinion"
)

// NoticeFormatMissing is the title of the card a turn without its required
// block raises.
const NoticeFormatMissing = "report format missing"

// PlanGateTitle is the title of G1's card.
const PlanGateTitle = "Approve plan"

// PRDraftTitle is the title of the card a <focus-pr> draft becomes.
const PRDraftTitle = "PR draft"

// DecisionSuperseded marks a plan gate card replaced by a newer plan.
const DecisionSuperseded = "superseded"

var (
	// ErrGateNotOpen is a gate action on a gate that is not the open one: a
	// double click, or a stale tab.
	ErrGateNotOpen = errors.New("gate not open")
	// ErrInvalidAction is a gate action other than approve, request_changes
	// and stop.
	ErrInvalidAction = errors.New("invalid gate action")
	// ErrInvalidEdits is a G1 edit that leaves the plan without tasks.
	ErrInvalidEdits = errors.New("invalid plan edits")
	// ErrCardNotFound names no card of the pipeline.
	ErrCardNotFound = errors.New("card not found")
	// ErrCardDecided is a decision on a card already decided.
	ErrCardDecided = errors.New("card already decided")
	// ErrInvalidCardState is a card update the card cannot take.
	ErrInvalidCardState = errors.New("invalid card state")
	// ErrCannotAdvance is a manual pass of a stage that is not the active
	// current one, of the plan stage (only G1 approval leaves it), or while
	// a gate is open (the gate decides then).
	ErrCannotAdvance = errors.New("cannot advance this stage")
	// ErrNotActive is a stop of a pipeline already finished or stopped.
	ErrNotActive = errors.New("pipeline is not active")
)

// Event is one fact fed to Apply.
type Event struct {
	Kind string // EventTurnCompleted | EventGate
	// Turn is the transcript turn that completed (EventTurnCompleted), or
	// the turn a verification ran after (EventVerification).
	Turn   int
	Blocks Blocks
	// QuestionGate is the question gate that was open when the completed
	// turn started (EventTurnCompleted): a turn begun as the developer's
	// question stays one even if the gate was decided while it ran.
	QuestionGate string
	// Stage is the stage to pass (EventAdvance); it must be Current, so a
	// stale tab cannot pass the stage after it.
	Stage StageID
	// Gate, Action, Edits and Note describe a gate action (EventGate).
	Gate   string
	Action string
	Edits  *Plan
	Note   string
	// CardID is the gate card the developer acted on (EventGate): when
	// set, a gate replaced since (G4 reopened on a new head) refuses it.
	CardID string
	// By is where a gate action came from (AnswerPhone, AnswerDesk,
	// AnswerGoal); the decided gate card records it. Empty records nothing.
	By string
	// Fresh asks, on the blocked gate's retry, for a new conversation for
	// the bot whose own one is gone (FailBotSessionMissing).
	Fresh bool
	// Verification is the verification result (EventVerification).
	Verification *Verification
	// PR is G3's edited draft (EventGate on GatePR); Probe the probe's
	// result (EventPRProbe).
	PR    *PRDraft
	Probe *PRProbe
	// SecondOpinion is the second opinion review's result
	// (EventSecondOpinion).
	SecondOpinion *SecondOpinionResult
	// FixUnchanged is EventTurnCompleted's server-checked fact (tars
	// dogfooding fix #2, focusprobe.WorkTreeState compared before and
	// after the turn) that a review stage's fix turn left the working
	// tree exactly as it was: no commit, no edited or new file. It is
	// never set from the turn's own report — the model's claim that it
	// "found nothing to fix" is not trusted, only git state is. The zero
	// value (false, including every event that is not a review stage's
	// fix turn, and a check the server could not run) is today's
	// behavior: the turn still counts as having fixed something, so
	// verification passing starts a new review round (and the stage's
	// iteration limit applies as before).
	FixUnchanged bool
}

// Action is what the server should do next.
type Action struct {
	Kind   string // ActionSendTurn | ActionRunVerification | ActionNone
	Prompt string // the next user turn's text for ActionSendTurn
	// Answers are the decision answers a send_turn delivers: the server
	// merges queued answers and drops those whose stage moved on.
	Answers []Answer
	// QuestionGate is the question gate open when the answers were given:
	// their turn is the developer's question even if it starts after that
	// gate was decided.
	QuestionGate string
	// Worker, when set, is the bot a resent turn was owed to before (a
	// blocked gate's retry). Otherwise owe works it out (WorkerFor).
	Worker string
}

var noAction = Action{Kind: ActionNone}

// Apply is the pipeline's pure state machine: it returns the pipeline after
// ev and the action to take. On error the input pipeline is returned
// unchanged. Apply never modifies p. The event that finishes the pipeline
// stamps FinishedAt.
func Apply(p Pipeline, ev Event, now time.Time) (Pipeline, Action, error) {
	next, act, err := applyEvent(backfillFinished(p.clone()), ev, now)
	if err != nil {
		return p, act, err
	}
	next, act = afterPREvent(p, next, ev, act, now.UTC())
	next = recordBotFacts(next, ev, now)
	next = recordGateSaid(p, next, ev, now)
	next = recordHandoffChecks(p, next, ev)
	return owe(stampFinished(next, now), act), act, nil
}

// owe records a send_turn action as the turn the server owes the pipeline
// (PendingTurn); a completed turn or a stop cleared the previous one.
// A finished or stopped pipeline owes nothing: its last prompt ("the
// pipeline is complete") is shown, never sent.
func owe(p Pipeline, act Action) Pipeline {
	if !p.Active() {
		p.PendingTurn = ""
		return p
	}
	if act.Kind == ActionSendTurn && p.PendingTurn != act.Prompt {
		p.PendingTurn = act.Prompt
	}
	if act.Kind == ActionSendTurn && p.hasBots() {
		p.Worker = act.Worker
		if p.Worker == "" {
			p.Worker = WorkerFor(p)
		}
	}
	return p
}

func applyEvent(p Pipeline, ev Event, now time.Time) (Pipeline, Action, error) {
	switch ev.Kind {
	case EventTurnCompleted:
		next, act := applyTurn(p.clone(), ev, now.UTC())
		return next, act, nil
	case EventGate:
		next, act, err := applyGate(p.clone(), ev, now.UTC())
		if err != nil {
			return p, noAction, err
		}
		return next, act, nil
	case EventAdvance:
		// The plan stage's only exit is G1 approval (ADR §4).
		if !p.Active() || p.OpenGate != GateNone || ev.Stage != p.Current || p.Current == StagePlan {
			return p, noAction, ErrCannotAdvance
		}
		next := p.clone()
		next.UpdatedAt = now.UTC()
		// Passing the stage by hand drops a turn it still owed (one cut
		// off by a cancel): the next stage's own turn or gate replaces it.
		next.PendingTurn = ""
		stage := next.advance()
		return next, Action{Kind: ActionSendTurn, Prompt: next.approvedPrompt(GateNone, stage)}, nil
	case EventVerification:
		return applyVerification(p, ev, now.UTC())
	case EventPRProbe:
		return applyProbe(p, ev, now.UTC())
	case EventSecondOpinion:
		return applySecondOpinionEvent(p, ev, now.UTC())
	case EventResume:
		return applyResume(p, now.UTC())
	case EventReopen:
		return applyReopen(p, ev, now.UTC())
	case EventStop:
		if !p.Active() && p.OpenGate != GateBlocked {
			return p, noAction, ErrNotActive
		}
		next := p.clone()
		if i := next.openGateCard(); i >= 0 && next.OpenGate != GateNone {
			next.Cards[i].State = CardDecided
			next.Cards[i].Decision = GateStop
		}
		next.OpenGate = GateNone
		next.AwaitingVerification, next.PendingTurn = false, ""
		next.Review.SecondOpinionOwed = false
		next.Attempt = nil // a stopped turn's result is never recorded
		next.setStatus(next.Current, StatusBlocked)
		next.UpdatedAt = now.UTC()
		return next, noAction, nil
	default:
		return p, noAction, fmt.Errorf("unknown event kind %q", ev.Kind)
	}
}

func applyTurn(p Pipeline, ev Event, now time.Time) (Pipeline, Action) {
	if !p.Active() {
		return p, noAction
	}
	p.TurnSeq++
	// The developer's plan edit applies whatever the turn was (a question
	// at a gate included): it changes no stage and asks for nothing. The
	// block is the agent's own output, so goal mode locks its checks.
	if ev.Blocks.PlanEdit != nil {
		if edited, _, err := EditPlanByAgent(p, *ev.Blocks.PlanEdit, now); err == nil {
			p = edited
		} else {
			p.addCard(CardNotice, ev.Turn, NoticeFormatMissing, map[string]any{"errors": []string{TagPlanEdit + ": " + err.Error()}}, now)
		}
	}
	if questionGates[ev.QuestionGate] && p.OpenGate != ev.QuestionGate {
		return lateQuestionTurn(p, ev, now)
	}
	kind := p.CurrentKind()
	if kind == StageReview && p.OpenGate == GateTriage {
		return triageTurn(p, now)
	}
	b := ev.Blocks
	act := noAction
	// A turn completed: the turn the server owed (if any) is not owed any
	// more. Asked before this turn's cards land on top of the last one.
	p.PendingTurn = ""
	if p.GoalMode != nil {
		p.GoalMode.Failures, p.GoalMode.LimitRetries = 0, 0
	}
	priorNotice := lastCardIsFormatNotice(p)
	asking := p.asksBeforePlan(b)
	if p.Current == StagePlan && b.Plan != nil {
		supersedeOpenGate(&p)
		plan := clonePlan(*b.Plan)
		plan = p.fitPlan(plan)
		p.Plan = &plan
		p.resetCheckResults()
		p.addCard(CardGate, ev.Turn, PlanGateTitle, plan, now)
		p.OpenGate = GatePlan
		if p.hasStageKind(StagePR) {
			if titles := tasksPushingOrOpeningPR(plan.Tasks); len(titles) > 0 {
				p.addCard(CardNotice, ev.Turn, NoticePlanPushesOrOpensPR, map[string]any{"errors": titles}, now)
			}
		}
	}
	if b.Report != nil {
		report := *b.Report
		report.Decisions = p.planDecisions(report)
		p.addCard(CardReport, ev.Turn, reportTitle(report), report, now)
		for _, d := range report.Decisions {
			p.addCard(CardDecision, ev.Turn, d.Question, d, now)
		}
	}
	if kind != StageReview {
		for _, f := range b.Findings {
			p.addCard(CardFinding, ev.Turn, f.Title, f, now)
		}
	}
	switch {
	case b.PR != nil && p.Current == StagePR && p.PRWait == "":
		p.openPRGate(*b.PR, ev.Turn, now)
	case b.PR != nil:
		p.addCard(CardReport, ev.Turn, PRDraftTitle, *b.PR, now)
	}
	missing := !asking && missingRequiredBlock(p, b)
	if kind == StageBuild && !missing {
		act = buildTurnAction(&p, b)
		if build, _ := p.Stage(p.Current); act.Kind == ActionNone && build.Turns >= buildTurnCap(p) {
			// A turn that only asks questions never reaches verification,
			// whose cap check would stop the loop: an agent that asks again
			// after every answer is held by the same cap here.
			p.block(BlockedNoProgress, nil, ev.Turn, now)
		}
	} else if kind == StageBuild {
		buildTurnAction(&p, Blocks{})
	} else if kind == StageReview && !missing {
		act = reviewTurnAction(&p, b, ev.Turn, now, ev.FixUnchanged)
	}
	if missing {
		p.addCard(CardNotice, ev.Turn, NoticeFormatMissing, map[string]any{"errors": missingBlockErrors(p, b.Errors)}, now)
		build, _ := p.Stage(p.Current)
		switch {
		case kind == StageBuild && build.Turns >= buildTurnCap(p):
			p.block(BlockedNoProgress, nil, ev.Turn, now)
		case !priorNotice:
			act = Action{Kind: ActionSendTurn, Prompt: reRequestPrompt(p)}
		}
	} else if len(b.Errors) > 0 {
		p.addCard(CardNotice, ev.Turn, NoticeFormatMissing, map[string]any{"errors": b.Errors}, now)
	}
	p.UpdatedAt = now
	return p, act
}

// lateQuestionTurn completes a turn that started as the developer's question
// at a gate decided while it ran: it is still a question, not the stage's
// work — the turn the gate's decision owes stays owed, no block is
// required, and only its report (and the decisions it asks) is recorded.
func lateQuestionTurn(p Pipeline, ev Event, now time.Time) (Pipeline, Action) {
	if r := ev.Blocks.Report; r != nil {
		p.addCard(CardReport, ev.Turn, reportTitle(*r), *r, now)
		for _, d := range r.Decisions {
			p.addCard(CardDecision, ev.Turn, d.Question, d, now)
		}
	}
	p.UpdatedAt = now
	return p, noAction
}

// questionGates are the gates during which a turn is the developer's
// question, not the stage's work: G1 (plan), P3's triage, G3 (PR draft) and
// G4 (merge). Nothing is required of such a turn.
var questionGates = map[string]bool{GatePlan: true, GateTriage: true, GatePR: true, GateMerge: true}

// AnswersMayRun reports whether a turn delivering decision answers may run
// now: the pipeline is active and either no gate is open or the open gate
// takes questions. Behind a blocked gate the answers wait.
func AnswersMayRun(p Pipeline) bool {
	return p.Active() && (p.OpenGate == GateNone || questionGates[p.OpenGate])
}

// missingRequiredBlock reports whether the turn lacked the block its stage
// requires.
func missingRequiredBlock(p Pipeline, b Blocks) bool {
	if questionGates[p.OpenGate] {
		return false
	}
	switch p.CurrentKind() {
	case StagePlan:
		return b.Plan == nil
	case StagePR:
		return b.Report == nil && b.Findings == nil && b.PR == nil
	case StageReview:
		if p.Review.Fixing {
			return b.Report == nil
		}
		return b.Findings == nil
	default:
		return b.Report == nil && b.Findings == nil
	}
}

// requiredBlockTags lists the blocks any one of which satisfies the current
// stage, in the order missingRequiredBlock checks them.
func requiredBlockTags(p Pipeline) []string {
	switch p.CurrentKind() {
	case StagePlan:
		return []string{TagPlan}
	case StagePR:
		return []string{TagReport, TagFindings, TagPR}
	case StageReview:
		if p.Review.Fixing {
			return []string{TagReport}
		}
		return []string{TagFindings}
	default:
		return []string{TagReport, TagFindings}
	}
}

// missingBlockErrors is the error list of the card a turn without its
// required block raises. The parse errors say what was wrong with a block
// that was there; when none of them is about a block the stage accepts, the
// reply had no such block at all, and the list says so — otherwise the card
// would carry an empty list and tell the developer nothing.
func missingBlockErrors(p Pipeline, parseErrors []string) []string {
	tags := requiredBlockTags(p)
	for _, e := range parseErrors {
		for _, tag := range tags {
			if strings.HasPrefix(e, tag+":") {
				return parseErrors
			}
		}
	}
	names := make([]string, len(tags))
	for i, tag := range tags {
		names[i] = "<" + tag + ">"
	}
	msg := "no " + strings.Join(names, " or ") + " block in the reply"
	return append([]string{msg}, parseErrors...)
}

func lastCardIsFormatNotice(p Pipeline) bool {
	// The card just added this turn is not there yet.
	if len(p.Cards) == 0 {
		return false
	}
	last := p.Cards[len(p.Cards)-1]
	return last.Kind == CardNotice && last.Title == NoticeFormatMissing
}

func reRequestPrompt(p Pipeline) string {
	tag := TagReport
	switch {
	case p.Current == StagePlan:
		tag = TagPlan
	case p.CurrentKind() == StageReview && !p.Review.Fixing:
		tag = TagFindings
	}
	return fmt.Sprintf("Your last reply did not end with a well-formed <%s> block. Reply again, following the <focus-stage> instructions, and end with exactly one <%s>…</%s> block containing valid JSON.", tag, tag, tag)
}

func reportTitle(r Report) string {
	summary := strings.TrimSpace(r.Summary)
	if summary == "" {
		return "Stage report"
	}
	if i := strings.IndexAny(summary, "\n"); i >= 0 {
		summary = summary[:i]
	}
	const maxTitle = 120
	if r := []rune(summary); len(r) > maxTitle {
		summary = string(r[:maxTitle-1]) + "…"
	}
	return summary
}

func supersedeOpenGate(p *Pipeline) {
	if p.OpenGate == GateNone {
		return
	}
	if i := p.openGateCard(); i >= 0 {
		p.Cards[i].State = CardDecided
		p.Cards[i].Decision = DecisionSuperseded
	}
	p.OpenGate = GateNone
}

func applyGate(p Pipeline, ev Event, now time.Time) (Pipeline, Action, error) {
	switch ev.Action {
	case GateApprove, GateRequestChanges, GateStop, GateRetry, GateInstruct, GateSkipCheck:
	default:
		return p, noAction, ErrInvalidAction
	}
	if p.OpenGate == GateNone || ev.Gate != p.OpenGate {
		return p, noAction, ErrGateNotOpen
	}
	if ev.CardID != "" {
		if i := p.openGateCard(); i < 0 || p.Cards[i].ID != ev.CardID {
			return p, noAction, fmt.Errorf("%w: card %s is no longer the open gate", ErrGateNotOpen, ev.CardID)
		}
	}
	if p.OpenGate == GateTriage && ev.Action != GateStop {
		return p, noAction, fmt.Errorf("%w: triage closes when every finding is decided", ErrInvalidAction)
	}
	gate := p.OpenGate
	cardIdx := p.openGateCard()
	decide := func() {
		if cardIdx >= 0 {
			p.Cards[cardIdx].State = CardDecided
			p.Cards[cardIdx].Decision = ev.Action
			stampDecided(&p.Cards[cardIdx], ev.By, now)
		}
		p.OpenGate = GateNone
		p.UpdatedAt = now
	}
	if gate == GateBlocked {
		return applyBlockedGate(&p, ev, decide)
	}
	switch ev.Action {
	case GateRetry, GateInstruct, GateSkipCheck:
		return p, noAction, fmt.Errorf("%w: %s is only for the blocked gate", ErrInvalidAction, ev.Action)
	case GateStop:
		p.setStatus(p.Current, StatusBlocked)
		p.AwaitingVerification, p.PendingTurn = false, ""
		p.Review.SecondOpinionOwed = false
		decide()
		return p, noAction, nil
	case GateRequestChanges:
		decide()
		return p, Action{Kind: ActionSendTurn, Prompt: requestChangesPrompt(gate, ev.Note)}, nil
	}
	// approve
	if gate == GatePlan {
		if ev.Edits != nil {
			plan, err := normalizePlan(clonePlan(*ev.Edits))
			if err != nil {
				return p, noAction, fmt.Errorf("%w: %v", ErrInvalidEdits, err)
			}
			plan = p.fitPlan(plan)
			p.Plan = &plan
			p.resetCheckResults()
		}
		if p.Plan == nil {
			return p, noAction, fmt.Errorf("%w: no plan to approve", ErrInvalidEdits)
		}
		p.skipUnplannedStages()
	}
	if gate == GatePR || gate == GateMerge {
		return approvePRGate(&p, gate, ev, decide)
	}
	decide()
	next := p.advance()
	return p, Action{Kind: ActionSendTurn, Prompt: withApprovalNote(p.approvedPrompt(gate, next), ev.Note)}, nil
}

// withApprovalNote adds the developer's note given with an approval to the
// turn it starts; no note leaves the prompt as it was.
func withApprovalNote(prompt, note string) string {
	note = strings.TrimSpace(note)
	if note == "" {
		return prompt
	}
	return prompt + "\n\nNote from the developer: " + note
}

func requestChangesPrompt(gate, note string) string {
	note = strings.TrimSpace(note)
	lead := "Changes requested."
	if gate == GatePlan {
		lead = "Revise the plan."
	}
	if note == "" {
		return lead
	}
	return lead + " " + note
}

func (p Pipeline) approvedPrompt(gate string, next StageID) string {
	lead := "Approved."
	if gate == GatePlan {
		lead = "Plan approved."
	}
	stage, _ := p.Stage(next)
	switch {
	case next == "":
		return lead + " The pipeline is complete."
	case stage.KindOf() == StageBuild:
		return fmt.Sprintf("%s Start the %s stage with task 1.", lead, next)
	default:
		return fmt.Sprintf("%s Start the %s stage.", lead, next)
	}
}

// fitPlan fits a parsed plan to the pipeline's template: its stages are the
// pipeline's own, in pipeline order, plan always among them (none listed
// means every stage), a task names a work stage of the pipeline or none,
// and its checks carry what the pipeline fixes (pinList: the repository's
// default verify, the creator's pinned checks).
func (p Pipeline) fitPlan(plan Plan) Plan {
	if !p.E2E {
		plan.E2E, plan.E2ESetup, plan.E2ETeardown = nil, nil, nil
	}
	plan = p.fitBlueprint(plan)
	plan = p.pinPlan(plan)
	want := map[StageID]bool{StagePlan: true}
	for _, id := range plan.Stages {
		want[StageID(strings.TrimSpace(string(id)))] = true
	}
	if p.DelegatedE2E() && len(plan.E2E) > 0 {
		// The delegated checks run in the review stage: a plan that lists
		// them cannot leave it out.
		for _, s := range p.Stages {
			if s.KindOf() == StageReview {
				want[s.ID] = true
			}
		}
	}
	all := len(plan.Stages) == 0
	stages := make([]StageID, 0, len(p.Stages))
	work := map[StageID]bool{}
	for _, s := range p.Stages {
		if all || want[s.ID] {
			stages = append(stages, s.ID)
		}
		if s.KindOf() == StageBuild {
			work[s.ID] = true
		}
	}
	plan.Stages = stages
	for i := range plan.Tasks {
		if !work[plan.Tasks[i].Stage] {
			plan.Tasks[i].Stage = ""
		}
	}
	return plan
}

// skipUnplannedStages marks the stages the plan leaves out as skipped.
func (p *Pipeline) skipUnplannedStages() {
	keep := map[StageID]bool{StagePlan: true}
	for _, id := range p.Plan.Stages {
		keep[id] = true
	}
	for i := range p.Stages {
		if !keep[p.Stages[i].ID] && p.Stages[i].Status == StatusPending {
			p.Stages[i].Status = StatusSkipped
		}
	}
}

// advance finishes the current stage and activates the next pending one,
// returning its id, or "" when none is left (the pipeline is complete and
// Current stays on the last finished stage).
func (p *Pipeline) advance() StageID {
	p.setStatus(p.Current, StatusDone)
	p.TasksDone, p.AwaitingVerification, p.LastFailure = false, false, nil
	p.Review = ReviewState{}
	p.PRWait, p.PRProbes, p.PRUnavailable = "", 0, ""
	for i := range p.Stages {
		s := &p.Stages[i]
		if s.Status != StatusPending {
			continue
		}
		s.Status = StatusActive
		s.Iteration = 1
		s.Limit = p.limitFor(s.ID)
		p.Current = s.ID
		return s.ID
	}
	return ""
}

func (p Pipeline) limitFor(id StageID) int {
	if p.Plan != nil {
		if n, ok := p.Plan.Limits[string(id)]; ok && n > 0 {
			return n
		}
	}
	if id == StagePRReview {
		// The plan's "pr" limit bounds the PR loop's fix rounds.
		return p.limitFor(StagePR)
	}
	stage, _ := p.Stage(id)
	return DefaultLimits[stage.KindOf()]
}

func (p *Pipeline) setStatus(id StageID, status StageStatus) {
	for i := range p.Stages {
		if p.Stages[i].ID == id {
			p.Stages[i].Status = status
		}
	}
}

// openGateCard is the index of the undecided gate card of the open gate's
// stage, latest first, or -1.
func (p Pipeline) openGateCard() int {
	for i := len(p.Cards) - 1; i >= 0; i-- {
		c := p.Cards[i]
		if c.Kind == CardGate && c.State != CardDecided {
			return i
		}
	}
	return -1
}

// nextCardID is the id addCard gives the next card.
func (p Pipeline) nextCardID() string {
	return fmt.Sprintf("c%d", len(p.Cards)+1)
}

func (p *Pipeline) addCard(kind string, turn int, title string, payload any, now time.Time) {
	raw, err := json.Marshal(payload)
	if err != nil {
		raw = nil
	}
	stage, _ := p.Stage(p.Current)
	p.Cards = append(p.Cards, Card{
		ID:        p.nextCardID(),
		Kind:      kind,
		Stage:     p.Current,
		Turn:      turn,
		Seq:       p.TurnSeq,
		Iteration: stage.Iteration,
		Title:     title,
		Payload:   raw,
		State:     CardUnseen,
		CreatedAt: now,
	})
}

// AddNotice adds a notice card to the current stage, for facts the server
// observes outside a turn (a failed tasks write, for one).
func AddNotice(p Pipeline, title string, payload any, now time.Time) Pipeline {
	next := p.clone()
	next.addCard(CardNotice, 0, title, payload, now.UTC())
	next.UpdatedAt = now.UTC()
	return next
}

// SetCardState marks a card seen, or decides a decision/finding card. A
// decided decision card returns the answer as the next turn's prompt. Gate
// cards are decided only through their gate (Apply). On error p is returned
// unchanged.
func SetCardState(p Pipeline, cardID, state, decision string, now time.Time) (Pipeline, Action, error) {
	return SetCardStateBy(p, cardID, state, decision, "", now)
}

// stampDecided records where and when a card was decided; by "" records
// nothing, so a caller that does not say leaves the card as before.
func stampDecided(card *Card, by string, now time.Time) {
	if by == "" {
		return
	}
	at := now.UTC()
	card.DecidedBy, card.DecidedAt = by, &at
}

// SetCardStateBy is SetCardState recording where a decision came from (by:
// AnswerPhone, AnswerDesk, AnswerGoal; "" records nothing).
func SetCardStateBy(p Pipeline, cardID, state, decision, by string, now time.Time) (Pipeline, Action, error) {
	idx := -1
	for i, c := range p.Cards {
		if c.ID == cardID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return p, noAction, ErrCardNotFound
	}
	card := p.Cards[idx]
	decision = strings.TrimSpace(decision)
	switch state {
	case CardSeen:
		if card.State != CardUnseen {
			return p, noAction, nil
		}
		card.State = CardSeen
	case CardDecided:
		if card.Kind == CardGate {
			return p, noAction, fmt.Errorf("%w: gate cards are decided through their gate", ErrInvalidCardState)
		}
		if card.State == CardDecided {
			return p, noAction, ErrCardDecided
		}
		if decision == "" && card.Kind == CardDecision {
			return p, noAction, fmt.Errorf("%w: a decision needs an answer", ErrInvalidCardState)
		}
		if card.Kind == CardFinding {
			d, err := validFindingDecision(decision)
			if err != nil {
				return p, noAction, err
			}
			decision = d
		}
		card.State = CardDecided
		card.Decision = decision
		stampDecided(&card, by, now)
	default:
		return p, noAction, fmt.Errorf("%w: %q", ErrInvalidCardState, state)
	}
	next := p.clone()
	next.Cards[idx] = card
	next.UpdatedAt = now.UTC()
	if card.Kind == CardDecision && card.State == CardDecided {
		// The turn's other questions still open: wait, and send every
		// answer as one turn with the last.
		answers, ok := turnAnswers(next, card)
		if !ok {
			return next, noAction, nil
		}
		act := Action{Kind: ActionSendTurn, Prompt: AnswersPrompt(answers), Answers: answers}
		if questionGates[next.OpenGate] {
			// A gate waits for the developer (#1079): the answers go out
			// now as the developer's question, like a typed instruction —
			// the gate stays open and the pipeline owes nothing.
			act.QuestionGate = next.OpenGate
			return next, act, nil
		}
		return owe(next, act), act, nil
	}
	if card.Kind == CardFinding && card.State == CardDecided {
		// One decision path for findings: the review stage's triage gate
		// (P3) closes when its round is decided; in pr_review the PR loop
		// (P4) sends its fix round. Each is a no-op outside its own stage.
		act := closeTriage(&next)
		if act.Kind == ActionNone {
			next, act = next.prFindingDecided(now.UTC())
		}
		return owe(next, act), act, nil
	}
	return next, noAction, nil
}

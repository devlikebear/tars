package focuspipeline

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
)

// Taking a decision back (docs/decisions/focus-first-autonomy.md phase 1b,
// "되돌리기"). A decided card can be reopened when the kind of decision and
// the current stage allow it; CanReopen says so, from recorded facts only:
//
//	plan approval    until the first work stage after the plan ends: the
//	                 plan stage runs again with a turn that writes the plan
//	                 anew (files already changed stay as they are).
//	dismissed        while the finding's review or pr_review stage is the
//	finding          current one: it goes into the next fix round.
//	fixed finding    until its fix turn is sent: it is dismissed instead.
//	answered         while the pipeline is active, with the developer's own
//	question         answer: it rides on the next turn with the question.
//
// Opening a pull request and merging cannot be undone (reason pr_opened,
// merged); the screen offers what can be done instead. A reopened card
// keeps its decision: ReversedBy and ReversedAt say it was taken back, and
// a finding's new decision is a new card (Reopens names the old one) in the
// round that will act on it. Every reader of a finding's decision skips a
// reversed card (Card.Reversed).

// EventReopen takes the decision of Event.CardID back; Event.Note is the
// developer's words, Event.By where they came from.
const EventReopen = "reopen"

// Why a card cannot be reopened.
const (
	ReopenNotFound    = "not_found"
	ReopenNotDecided  = "not_decided"
	ReopenReversed    = "already_reversed"
	ReopenNotActive   = "not_active"
	ReopenNoDecision  = "not_a_decision"
	ReopenStagePassed = "stage_passed"
	ReopenFixSent     = "fix_sent"
	ReopenGateOpen    = "gate_open"
	ReopenPROpened    = "pr_opened"
	ReopenMerged      = "merged"
	ReopenNeedsNote   = "note_required"
)

// ErrCannotReopen is a reopen CanReopen refuses; ReopenError carries why.
var ErrCannotReopen = errors.New("the card cannot be reopened")

// ReopenError is ErrCannotReopen with its reason code.
type ReopenError struct{ Reason string }

func (e *ReopenError) Error() string { return ErrCannotReopen.Error() + ": " + e.Reason }
func (e *ReopenError) Unwrap() error { return ErrCannotReopen }

// CardNote is something the developer said about a card: it went to the
// agent with the card's title on the next turn.
type CardNote struct {
	Note string    `json:"note"`
	By   string    `json:"by,omitempty"`
	At   time.Time `json:"at"`
}

// NoteOnCard records a note the developer sent about a card (the notes
// path's card_id) on the card itself, so its history keeps what was said.
// ok is false when no such card exists.
func NoteOnCard(p Pipeline, cardID, note, by string, now time.Time) (Pipeline, bool) {
	i := p.cardIndex(cardID)
	if i < 0 {
		return p, false
	}
	next := p.clone()
	c := next.Cards[i]
	c.Notes = append(slices.Clone(c.Notes), CardNote{Note: strings.TrimSpace(note), By: by, At: now.UTC()})
	next.Cards[i] = c
	next.UpdatedAt = now.UTC()
	return next, true
}

// Reversed reports whether the card's decision was taken back.
func (c Card) Reversed() bool { return c.ReversedAt != nil }

// CanReopen reports whether the decided card can be reopened now, and why
// not when it cannot. A question's reopen also needs the developer's note
// (ReopenNeedsNote is returned only by Apply, which has the note).
func CanReopen(p Pipeline, cardID string) (bool, string) {
	i := p.cardIndex(cardID)
	if i < 0 {
		return false, ReopenNotFound
	}
	c := p.Cards[i]
	switch {
	case c.State != CardDecided:
		return false, ReopenNotDecided
	case c.Reversed():
		return false, ReopenReversed
	}
	switch c.Kind {
	case CardGate:
		return canReopenGate(p, c)
	case CardFinding:
		return canReopenFinding(p, i)
	case CardDecision:
		if c.Decision == DecisionSuperseded {
			return false, ReopenNoDecision
		}
		if !p.Active() && p.OpenGate != GateBlocked {
			return false, ReopenNotActive
		}
		return true, ""
	default:
		return false, ReopenNoDecision
	}
}

func canReopenGate(p Pipeline, c Card) (bool, string) {
	switch {
	case c.Stage == StagePR && c.Decision == GateApprove:
		return false, ReopenPROpened
	case c.Stage == StageMerge && c.Decision == GateApprove:
		return false, ReopenMerged
	case c.Stage != StagePlan || c.Decision != GateApprove:
		return false, ReopenNoDecision
	}
	if !p.Active() {
		return false, ReopenNotActive
	}
	if p.OpenGate != GateNone && p.OpenGate != GateBlocked {
		return false, ReopenGateOpen
	}
	if p.Current == StagePlan || p.Current != p.firstPlannedStage() {
		return false, ReopenStagePassed
	}
	// The approval reopened must be the one that let the stage start: a
	// later plan gate card (a reopened plan approved again) replaces it.
	if j := p.lastPlanApproval(); j < 0 || p.Cards[j].ID != c.ID {
		return false, ReopenStagePassed
	}
	return true, ""
}

func canReopenFinding(p Pipeline, i int) (bool, string) {
	c := p.Cards[i]
	if c.Stage != p.Current || !p.Active() {
		return false, ReopenStagePassed
	}
	kind := p.CurrentKind()
	switch {
	case kind == StageReview:
		if p.OpenGate != GateNone && p.OpenGate != GateTriage {
			return false, ReopenGateOpen
		}
		if c.Decision == DecisionFix && !slices.Contains(p.Review.Triage, c.ID) {
			return false, ReopenFixSent
		}
	case p.Current == StagePRReview:
		if p.OpenGate != GateNone {
			return false, ReopenGateOpen
		}
		if c.Decision == DecisionFix && i < p.PRFixCursor {
			return false, ReopenFixSent
		}
	default:
		return false, ReopenStagePassed
	}
	switch c.Decision {
	case DecisionFix, DecisionDismiss:
		return true, ""
	}
	return false, ReopenNoDecision
}

// firstPlannedStage is the first stage after the plan the plan did not skip.
func (p Pipeline) firstPlannedStage() StageID {
	for _, s := range p.Stages {
		if s.ID != StagePlan && s.Status != StatusSkipped {
			return s.ID
		}
	}
	return ""
}

// lastPlanApproval is the index of the latest decided plan gate card, or -1.
func (p Pipeline) lastPlanApproval() int {
	for i := len(p.Cards) - 1; i >= 0; i-- {
		c := p.Cards[i]
		if c.Kind == CardGate && c.Stage == StagePlan && c.State == CardDecided {
			if c.Decision == GateApprove {
				return i
			}
			return -1
		}
	}
	return -1
}

// ReopenPlanPrompt is the turn a taken-back plan approval sends.
const ReopenPlanPrompt = "The developer took back the plan approval. Stop the work in progress; the files already changed stay as they are. Write the plan again, from where the work stands now."

func applyReopen(p Pipeline, ev Event, now time.Time) (Pipeline, Action, error) {
	ok, reason := CanReopen(p, ev.CardID)
	if !ok {
		return p, noAction, &ReopenError{Reason: reason}
	}
	note := strings.TrimSpace(ev.Note)
	i := p.cardIndex(ev.CardID)
	if p.Cards[i].Kind == CardDecision && note == "" {
		return p, noAction, &ReopenError{Reason: ReopenNeedsNote}
	}
	next := p.clone()
	next.UpdatedAt = now
	at := now
	card := next.Cards[i]
	card.ReversedBy, card.ReversedAt = ev.By, &at
	if note != "" {
		card.Notes = append(slices.Clone(card.Notes), CardNote{Note: note, By: ev.By, At: now})
	}
	next.Cards[i] = card
	switch card.Kind {
	case CardGate:
		return reopenPlan(next, note)
	case CardFinding:
		next, act := reopenFinding(next, i, ev.By, note, now)
		return next, act, nil
	default:
		// A question: the developer's own answer rides on the next turn
		// with the question's title (the notes path, card id kept).
		next, _ = QueueNote(next, QueuedNote{Note: note, CardID: card.ID, By: ev.By}, now)
		return next, noAction, nil
	}
}

// reopenPlan sends the pipeline back to the plan stage: the stages after it
// wait again (the ones the plan skipped included), an open blocked gate is
// superseded, and one turn asks for the plan anew. Its plan block opens the
// plan gate as on the first plan.
func reopenPlan(p Pipeline, note string) (Pipeline, Action, error) {
	supersedeOpenGate(&p)
	p.OpenGate = GateNone
	for i := range p.Stages {
		s := &p.Stages[i]
		if s.ID == StagePlan {
			s.Status = StatusActive
			continue
		}
		s.Status, s.Iteration = StatusPending, 0
	}
	p.Current = StagePlan
	p.TasksDone, p.AwaitingVerification, p.LastFailure = false, false, nil
	p.Review = ReviewState{}
	p.PendingTurn = ""
	p.Attempt = nil
	prompt := ReopenPlanPrompt
	if note != "" {
		prompt += " " + note
	}
	return p, Action{Kind: ActionSendTurn, Prompt: prompt}, nil
}

// reopenFinding marks the old card reversed (done by the caller) and adds
// its new decision as a new card in the round that acts on it: the review
// stage's triage (open, or waiting for the next one), or pr_review's fix
// round being collected.
func reopenFinding(p Pipeline, i int, by, note string, now time.Time) (Pipeline, Action) {
	old := p.Cards[i]
	decision := DecisionFix
	if old.Decision == DecisionFix {
		decision = DecisionDismiss
	}
	id := p.nextCardID()
	stage, _ := p.Stage(p.Current)
	card := Card{
		ID: id, Kind: CardFinding, Stage: p.Current, Turn: old.Turn, Seq: p.TurnSeq,
		Iteration: stage.Iteration, Title: old.Title, Payload: json.RawMessage(old.Payload),
		State: CardDecided, Decision: decision, CreatedAt: now, Bot: old.Bot, Reopens: old.ID,
	}
	stampDecided(&card, by, now)
	p.Cards = append(p.Cards, card)
	if note != "" {
		p, _ = QueueNote(p, QueuedNote{Note: note, CardID: id, By: by}, now)
	}
	if p.CurrentKind() == StageReview {
		triage := slices.DeleteFunc(slices.Clone(p.Review.Triage), func(t string) bool { return t == old.ID })
		p.Review.Triage = append(triage, id)
		if old.Decision == DecisionDismiss && p.OpenGate != GateTriage {
			p.Review.Dismissed = undismiss(p.Review.Dismissed, old)
		}
		return p, closeTriage(&p)
	}
	return p.prFindingDecided(now)
}

// undismiss drops the dismissal a reopened finding left in the stage's
// list (it goes to the next review's guidance otherwise).
func undismiss(list []DismissedFinding, c Card) []DismissedFinding {
	var f Finding
	if !decodePayload(c.Payload, &f) {
		return list
	}
	d := DismissedFinding{File: strings.TrimSpace(f.File), Line: f.Line, Title: strings.TrimSpace(f.Title)}
	out := slices.Clone(list)
	if j := slices.Index(out, d); j >= 0 {
		out = slices.Delete(out, j, j+1)
	}
	return out
}

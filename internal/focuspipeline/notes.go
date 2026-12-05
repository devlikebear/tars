package focuspipeline

import (
	"strings"
	"time"
)

// Instructions sent while a turn runs (docs/decisions/focus-first-autonomy.md
// phase 1b, "끼어들기"). A note sent "after this turn" waits in
// Pipeline.QueuedNotes and rides on the next turn the pipeline sends; a
// note sent "now" cuts the running turn and goes as the next one. Neither
// ends goal mode. A note may name a card: the card's title goes with it.

// When a note goes out.
const (
	NoteAfterTurn = "after_turn"
	NoteNow       = "now"
)

// QueuedNotesMax bounds the notes that wait: a turn that never ends must
// not collect them without end.
const QueuedNotesMax = 20

// QueuedNote is one instruction waiting for the next turn.
type QueuedNote struct {
	Note   string `json:"note"`
	CardID string `json:"card_id,omitempty"`
	By     string `json:"by,omitempty"`
	// Cut says the note was sent "now": the turn it stopped may have left
	// files half changed.
	Cut bool      `json:"cut,omitempty"`
	At  time.Time `json:"at"`
}

// QueueNote adds a note for the next turn. ok is false when the queue is
// full.
func QueueNote(p Pipeline, n QueuedNote, now time.Time) (Pipeline, bool) {
	if len(p.QueuedNotes) >= QueuedNotesMax {
		return p, false
	}
	next := p.clone()
	n.Note = strings.TrimSpace(n.Note)
	n.At = now.UTC()
	next.QueuedNotes = append(next.QueuedNotes, n)
	next.UpdatedAt = now.UTC()
	return next, true
}

// TakeNotes empties the queue and returns what it held.
func TakeNotes(p Pipeline, now time.Time) (Pipeline, []QueuedNote) {
	if len(p.QueuedNotes) == 0 {
		return p, nil
	}
	next := p.clone()
	notes := next.QueuedNotes
	next.QueuedNotes = nil
	for _, n := range notes {
		next = recordSaid(next, SaidNote{Kind: SaidInstruct, Stage: next.Current, CardID: n.CardID, Note: n.Note, By: n.By, At: n.At})
	}
	next.UpdatedAt = now.UTC()
	return next, notes
}

// NoteText is one note as a turn reads it: with the title of the card it
// names, when it names one still on the pipeline.
func (p Pipeline) NoteText(n QueuedNote) string {
	note := strings.TrimSpace(n.Note)
	if n.CardID == "" {
		return note
	}
	if i := p.cardIndex(n.CardID); i >= 0 {
		if title := strings.TrimSpace(p.Cards[i].Title); title != "" {
			return "About \"" + title + "\": " + note
		}
	}
	return note
}

// NotesPrompt is what queued notes add to the next turn; "" for none.
func (p Pipeline) NotesPrompt(notes []QueuedNote) string {
	if len(notes) == 0 {
		return ""
	}
	var b strings.Builder
	for _, n := range notes {
		if n.Cut {
			b.WriteString(InterruptedLead)
			break
		}
	}
	if len(notes) == 1 {
		b.WriteString("While the last turn ran, the developer sent this instruction:\n")
		b.WriteString(p.NoteText(notes[0]))
		return b.String()
	}
	b.WriteString("While the last turn ran, the developer sent these instructions, oldest first:")
	for _, n := range notes {
		b.WriteString("\n- ")
		b.WriteString(p.NoteText(n))
	}
	return b.String()
}

// WithNotes puts the notes ahead of a turn's own prompt.
func (p Pipeline) WithNotes(prompt string, notes []QueuedNote) string {
	lead := p.NotesPrompt(notes)
	switch {
	case lead == "":
		return prompt
	case strings.TrimSpace(prompt) == "":
		return lead
	}
	return lead + "\n\n" + prompt
}

// InterruptedLead goes before a note sent "now": the turn it cut may have
// left files half changed.
const InterruptedLead = "The developer stopped the previous turn part way to send this. " +
	"It may have left files half changed: check the working tree (git status, git diff) before you go on.\n\n"

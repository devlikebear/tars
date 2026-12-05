package focuspipeline

import (
	"strings"
	"testing"
	"time"
)

func TestQueuedNotes(t *testing.T) {
	now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	p := Pipeline{Cards: []Card{{ID: "c1", Title: "Cookie name"}}}
	p, ok := QueueNote(p, QueuedNote{Note: "  use v2  ", CardID: "c1", By: AnswerDesk}, now)
	if !ok || len(p.QueuedNotes) != 1 || p.QueuedNotes[0].Note != "use v2" || !p.QueuedNotes[0].At.Equal(now) {
		t.Fatalf("queued = %+v", p.QueuedNotes)
	}
	if got := p.NoteText(p.QueuedNotes[0]); got != `About "Cookie name": use v2` {
		t.Fatalf("note = %q", got)
	}
	single := p.NotesPrompt(p.QueuedNotes)
	if !strings.HasPrefix(single, "While the last turn ran, the developer sent this instruction:\n") || strings.Contains(single, "working tree") {
		t.Fatalf("single = %q", single)
	}
	p, _ = QueueNote(p, QueuedNote{Note: "also docs", Cut: true}, now)
	multi := p.WithNotes("Start task 2.", p.QueuedNotes)
	if !strings.HasPrefix(multi, InterruptedLead) || !strings.Contains(multi, "- also docs") || !strings.HasSuffix(multi, "\n\nStart task 2.") {
		t.Fatalf("multi = %q", multi)
	}
	if got := p.WithNotes("", p.QueuedNotes); got != p.NotesPrompt(p.QueuedNotes) {
		t.Fatalf("empty prompt = %q", got)
	}
	if got := p.WithNotes("x", nil); got != "x" {
		t.Fatalf("no notes = %q", got)
	}
	q := p.clone()
	if &q.QueuedNotes[0] == &p.QueuedNotes[0] {
		t.Fatal("clone shares notes")
	}
	rest, taken := TakeNotes(p, now)
	if len(taken) != 2 || len(rest.QueuedNotes) != 0 || len(p.QueuedNotes) != 2 {
		t.Fatalf("taken %d, left %d", len(taken), len(rest.QueuedNotes))
	}
	if again, none := TakeNotes(rest, now); none != nil || len(again.QueuedNotes) != 0 {
		t.Fatal("taken twice")
	}
	full := Pipeline{}
	for i := 0; i < QueuedNotesMax; i++ {
		full, _ = QueueNote(full, QueuedNote{Note: "n"}, now)
	}
	if _, ok := QueueNote(full, QueuedNote{Note: "one more"}, now); ok {
		t.Fatal("a full queue took another note")
	}
	if got := (Pipeline{}).NoteText(QueuedNote{Note: "x", CardID: "gone"}); got != "x" {
		t.Fatalf("unknown card = %q", got)
	}
}

package tarsserver

import (
	"bytes"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/session"
	"github.com/rs/zerolog"
)

// A bot's stage turn through the real chat route is saved as an attempt
// before its model call and logged with its own turn id; its result is
// recorded by that attempt only, with the bot on the cards it added. A
// reply that arrives for an attempt that is no longer current records
// nothing.
func TestRealServer_ABotsStageTurnIsAnAttempt(t *testing.T) {
	s := teamServer(t)
	conv, err := focusBotConversation(s.store, s.task, "planner")
	if err != nil {
		t.Fatal(err)
	}
	before := len(pipelineOf(t, s.store, s.task).Cards)
	if rec := s.chatIn(t, s.task, "plan it", &conv); rec.Code != http.StatusOK {
		t.Fatalf("turn = %d %s", rec.Code, rec.Body)
	}
	p := pipelineOf(t, s.store, s.task)
	if len(p.TurnLog) != 1 || p.TurnLog[0].Bot != "planner" || p.TurnLog[0].Stage != focuspipeline.StagePlan || p.TurnLog[0].Iteration != 1 {
		t.Fatalf("turn log = %+v", p.TurnLog)
	}
	messages, err := session.ReadMessages(s.store.TranscriptPath(conv.id))
	if err != nil || len(messages) == 0 || messages[0].ID != p.TurnLog[0].TurnID {
		t.Fatalf("the log's turn id %q is not the turn's message (%v)", p.TurnLog[0].TurnID, err)
	}
	added := p.Cards[before:]
	if len(added) == 0 {
		t.Fatal("the turn added no card")
	}
	for _, c := range added {
		if c.Bot != "planner" {
			t.Fatalf("card %s bot %q", c.ID, c.Bot)
		}
	}

	// A late reply: its attempt is not the pipeline's current one.
	s.api.focusDriver.Close(t.Context())
	raw, _ := os.ReadFile(pipelinePath(s.store, s.task))
	p = pipelineOf(t, s.store, s.task)
	stage, _ := p.Stage(p.Current)
	mark := &focusTurnMark{Stage: stage.ID, Iteration: stage.Iteration, Attempt: "an-old-attempt"}
	if _, _, ok := focusAfterTurn(s.store, s.task, s.store.TranscriptPath(conv.id), "late", mark, time.Now(), nil, zerolog.Nop()); ok {
		t.Fatal("a late reply was recorded")
	}
	if after, _ := os.ReadFile(pipelinePath(s.store, s.task)); !bytes.Equal(raw, after) {
		t.Fatal("a late reply changed the pipeline")
	}
}

// A plain pipeline's turns start no attempt and log nothing.
func TestRealServer_APlainPipelinesTurnIsNoAttempt(t *testing.T) {
	s := newRealServer(t)
	if rec := s.chatIn(t, s.task, "plan it", nil); rec.Code != http.StatusOK {
		t.Fatalf("turn = %d %s", rec.Code, rec.Body)
	}
	s.api.focusDriver.Close(t.Context())
	if p := pipelineOf(t, s.store, s.task); p.Attempt != nil || len(p.TurnLog) > 0 {
		t.Fatalf("a plain pipeline: %+v %+v", p.Attempt, p.TurnLog)
	}
	for _, c := range pipelineOf(t, s.store, s.task).Cards {
		if c.Bot != "" {
			t.Fatalf("a plain card names a bot: %+v", c)
		}
	}
}

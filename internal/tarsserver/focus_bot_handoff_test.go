package tarsserver

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/session"
)

// A bot's turn carries the handoff as turn context: built from the
// pipeline's saved facts, saved in no transcript, and holding nothing from
// another bot's conversation. Other turns carry none.
func TestRealServer_ABotsTurnCarriesTheHandoff(t *testing.T) {
	s := identityServer(t, "")
	// The maker's own conversation holds text no other bot may see.
	maker, err := focusBotConversation(s.store, s.task, "maker")
	if err != nil {
		t.Fatal(err)
	}
	if err := session.AppendMessage(s.store.TranscriptPath(maker.id), session.Message{Role: "assistant", Content: "MAKER-ONLY-8821", Timestamp: time.Now()}); err != nil {
		t.Fatal(err)
	}
	p := pipelineOf(t, s.store, s.task)
	p.GateNotes = append(p.GateNotes, focusGateNoteForTest("Keep the API stable"))
	saveFocus(t, s.store, p)

	if rec := s.botTurn(t, "planner"); rec.Code != http.StatusOK {
		t.Fatalf("turn = %d %s", rec.Code, rec.Body)
	}
	call := s.lastCall(t)
	if !strings.Contains(call.text, "<pipeline-handoff>") || !strings.Contains(call.text, "Keep the API stable") || !strings.Contains(call.text, `"bot":"planner"`) {
		t.Fatalf("no handoff in the turn: %.600s", call.text)
	}
	if strings.Contains(call.text, "MAKER-ONLY-8821") {
		t.Fatal("another bot's conversation reached the turn")
	}
	planner, _ := focusBotConversation(s.store, s.task, "planner")
	for _, id := range []string{planner.id, s.task} {
		if strings.Contains(transcriptOf(t, s.store, id), "pipeline-handoff") {
			t.Fatalf("a transcript keeps the handoff: %s", id)
		}
	}

	// A plain pipeline's turn and an ordinary chat get none.
	plain := newRealServer(t)
	for _, id := range []string{plain.task, plain.other} {
		if rec := plain.chatIn(t, id, "go on", nil); rec.Code != http.StatusOK {
			t.Fatalf("%s = %d %s", id, rec.Code, rec.Body)
		}
		if strings.Contains(plain.lastCall(t).text, "pipeline-handoff") {
			t.Fatalf("%s got a handoff", id)
		}
	}
}

func focusGateNoteForTest(note string) focuspipeline.GateNote {
	return focuspipeline.GateNote{Gate: focuspipeline.GatePlan, Action: focuspipeline.GateRequestChanges, Stage: focuspipeline.StagePlan, Note: note, At: time.Now()}
}

// Only a bot's turn in a bot pipeline gets one: never a Q&A or second
// opinion conversation (no bot), never a pipeline without bots.
func TestTheHandoffIsOnlyForABotsTurn(t *testing.T) {
	s := teamServer(t)
	if focusBotHandoff(&botConversation{bot: "planner"}, s.store, s.task, "") == "" {
		t.Fatal("a bot's turn got none")
	}
	if got := focusBotHandoff(&botConversation{}, s.store, s.task, ""); got != "" {
		t.Fatal("a conversation of no bot got one")
	}
	plain := newRealServer(t)
	if got := focusBotHandoff(&botConversation{bot: "planner"}, plain.store, plain.task, ""); got != "" {
		t.Fatal("a pipeline without bots got one")
	}
	if focusBotHandoff(nil, s.store, s.task, "") != "" {
		t.Fatal("an ordinary turn got one")
	}
}

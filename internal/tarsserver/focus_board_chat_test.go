package tarsserver

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devlikebear/tars/internal/focuschat"
	"github.com/devlikebear/tars/internal/session"
)

type boardChatAnswer struct {
	SessionID string `json:"session_id"`
	Created   bool   `json:"created"`
}

func boardChat(t *testing.T, h http.Handler, message string) (int, boardChatAnswer) {
	t.Helper()
	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/board/chat", `{"message":`+jsonString(message)+`}`, true)
	var out boardChatAnswer
	if rec.Code == http.StatusOK || rec.Code == http.StatusCreated {
		decodeInto(t, rec, &out)
	}
	return rec.Code, out
}

func boardChatID(t *testing.T, h http.Handler) string {
	t.Helper()
	rec := focusRequest(t, h, http.MethodGet, "/v1/focus/board", "", false)
	var out struct {
		ChatID string `json:"chat_id"`
	}
	decodeInto(t, rec, &out)
	return out.ChatID
}

// The board has one chat per server: made on the first question, read by
// every browser from the server, and made again when it was archived or
// deleted.
func TestFocusBoardChatIsOnePerServer(t *testing.T) {
	cf := newFocusChatFixture(t)
	cf.d.mainEnabled = true
	if id := boardChatID(t, cf.h); id != "" {
		t.Fatalf("a board chat before any question: %q", id)
	}

	code, first := boardChat(t, cf.h, "What does pulse watch?")
	if code != http.StatusCreated || !first.Created || first.SessionID == "" {
		t.Fatalf("first question = %d %+v", code, first)
	}
	cf.waitReply(t, first.SessionID)
	if id := boardChatID(t, cf.h); id != first.SessionID {
		t.Fatalf("board chat = %q, want %q", id, first.SessionID)
	}
	sess, _ := cf.f.store.Get(first.SessionID)
	if sess.PermissionMode != chatPermissionModePlan {
		t.Fatalf("board chat mode = %q, want it to read only", sess.PermissionMode)
	}

	// Another browser asks: the same chat, and the server sends nothing —
	// the browser streams its own turn.
	code, again := boardChat(t, cf.h, "And reflection?")
	if code != http.StatusOK || again.Created || again.SessionID != first.SessionID {
		t.Fatalf("second question = %d %+v", code, again)
	}
	messages, _ := session.ReadMessages(cf.f.store.TranscriptPath(first.SessionID))
	for _, m := range messages {
		if strings.Contains(m.Content, "And reflection?") {
			t.Fatal("the server sent a question the browser streams")
		}
	}
	if chats := cf.list(t, ""); len(chats) != 1 {
		t.Fatalf("chats = %d, want the one board chat", len(chats))
	}

	// Archived: the next question starts a new board chat.
	if rec := focusRequest(t, cf.h, http.MethodPatch, "/v1/focus/chats/"+first.SessionID, `{"archived":true}`, true); rec.Code != http.StatusOK {
		t.Fatalf("archive = %d %s", rec.Code, rec.Body.String())
	}
	code, second := boardChat(t, cf.h, "Is it still there?")
	if code != http.StatusCreated || second.SessionID == first.SessionID {
		t.Fatalf("after archiving = %d %+v", code, second)
	}
	cf.waitReply(t, second.SessionID)
	if rec, ok, _ := focuschat.New(cf.f.store.WorkspaceDir()).Get(first.SessionID); !ok || rec.Board {
		t.Fatalf("the archived chat kept the board's mark: %+v", rec)
	}

	// Deleted: the same.
	if rec := focusRequest(t, cf.h, http.MethodDelete, "/v1/focus/chats/"+second.SessionID, "", true); rec.Code != http.StatusOK && rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	code, third := boardChat(t, cf.h, "And now?")
	if code != http.StatusCreated || third.SessionID == second.SessionID || third.SessionID == first.SessionID {
		t.Fatalf("after deleting = %d %+v", code, third)
	}
	cf.waitReply(t, third.SessionID)
	if id := boardChatID(t, cf.h); id != third.SessionID {
		t.Fatalf("board chat = %q, want %q", id, third.SessionID)
	}
}

func TestFocusBoardChatRefusals(t *testing.T) {
	cf := newFocusChatFixture(t)
	if code, _ := boardChat(t, cf.h, "q"); code != http.StatusNotFound {
		t.Fatalf("input off = %d", code)
	}
	cf.d.mainEnabled = true
	if code, _ := boardChat(t, cf.h, "  "); code != http.StatusBadRequest {
		t.Fatalf("empty = %d", code)
	}
	if rec := focusRequest(t, cf.h, http.MethodPost, "/v1/focus/board/chat", `{"message":"q"}`, false); rec.Code != http.StatusForbidden {
		t.Fatalf("not admin = %d", rec.Code)
	}
	if chats := cf.list(t, ""); len(chats) != 0 {
		t.Fatalf("refusals made %d chats", len(chats))
	}
}

// A board chat that cannot be recorded is not left behind, and a server
// with no chat turns says so.
func TestFocusBoardChatFailures(t *testing.T) {
	if id := (&focusAPI{}).liveBoardChat(); id != "" {
		t.Fatalf("no sessions, board chat %q", id)
	}
	cf := newFocusChatFixture(t)
	cf.d.mainEnabled = true
	path := focuschat.New(cf.f.store.WorkspaceDir()).Path()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if id := boardChatID(t, cf.h); id != "" {
		t.Fatalf("an unreadable record names board chat %q", id)
	}
	if code, _ := boardChat(t, cf.h, "q"); code != http.StatusInternalServerError {
		t.Fatalf("unreadable record = %d", code)
	}
	if list, _ := cf.f.store.List(); len(list) != 0 {
		t.Fatalf("a failed board chat left %d sessions", len(list))
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	cf.d.chatTurn = nil
	if code, _ := boardChat(t, cf.h, "q"); code != http.StatusServiceUnavailable {
		t.Fatalf("no chat turns = %d", code)
	}
}

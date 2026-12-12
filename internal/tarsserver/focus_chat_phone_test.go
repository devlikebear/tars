package tarsserver

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/focuschat"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/devlikebear/tars/internal/session"
)

// phoneRequest is a request from a paired phone with device id d1.
func phoneRequest(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	ctx := serverauth.WithRoleContext(req.Context(), serverauth.RoleFocus)
	req = req.WithContext(serverauth.WithDeviceIDContext(ctx, "d1"))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestFocusChatFromAPhone(t *testing.T) {
	cf := newFocusChatFixture(t)
	body := `{"cwd":` + jsonString(cf.f.repo) + `,"message":"from the train"}`
	if rec := phoneRequest(t, cf.h, http.MethodPost, "/v1/focus/chats", body); rec.Code != http.StatusForbidden {
		t.Fatalf("unregistered folder = %d %s", rec.Code, rec.Body.String())
	}
	registerDeviceFolders(t, cf.f, cf.f.repo)
	if rec := phoneRequest(t, cf.h, http.MethodPost, "/v1/focus/chats", `{"cwd":`+jsonString(cf.f.repo)+`,"tier":"light","message":"hi"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("phone tier = %d", rec.Code)
	}
	rec := phoneRequest(t, cf.h, http.MethodPost, "/v1/focus/chats", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("phone create = %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		SessionID string        `json:"session_id"`
		Chat      focusChatView `json:"chat"`
	}
	decodeInto(t, rec, &created)
	if created.Chat.CreatedBy != focuschat.CreatedByPhone || created.Chat.DeviceID != "d1" || created.Chat.PermissionMode != chatPermissionModePlan {
		t.Fatalf("phone chat = %+v", created.Chat)
	}
	cf.waitReply(t, created.SessionID)

	id := created.SessionID
	if rec := phoneRequest(t, cf.h, http.MethodGet, "/v1/focus/chats/"+id, ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"unread":true`) {
		t.Fatalf("phone read = %d %s", rec.Code, rec.Body.String())
	}
	if rec := phoneRequest(t, cf.h, http.MethodPost, "/v1/focus/chats/"+id+"/seen", ""); rec.Code != http.StatusOK {
		t.Fatalf("phone seen = %d", rec.Code)
	}
	rec = phoneRequest(t, cf.h, http.MethodPatch, "/v1/focus/chats/"+id, `{"edit":true,"title":"t","archived":false}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"permission_mode":"manual"`) {
		t.Fatalf("phone patch = %d %s", rec.Code, rec.Body.String())
	}
	if rec := phoneRequest(t, cf.h, http.MethodDelete, "/v1/focus/chats/"+id, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("phone delete = %d", rec.Code)
	}
	if _, err := cf.f.store.Get(id); err != nil {
		t.Fatal("a phone's delete removed the chat")
	}
	if rec := phoneRequest(t, cf.h, http.MethodGet, "/v1/focus/chats", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), id) {
		t.Fatalf("phone list = %d %s", rec.Code, rec.Body.String())
	}
	rec = phoneRequest(t, cf.h, http.MethodGet, "/v1/focus/chats/"+id+"/history", "")
	var hist struct {
		SessionID string            `json:"session_id"`
		Messages  []session.Message `json:"messages"`
	}
	decodeInto(t, rec, &hist)
	if rec.Code != http.StatusOK || hist.SessionID != id || len(hist.Messages) < 2 || hist.Messages[0].Content != "from the train" {
		t.Fatalf("phone history = %d %+v", rec.Code, hist)
	}
	if rec := phoneRequest(t, cf.h, http.MethodGet, "/v1/focus/chats/no-such-chat/history", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("history of a missing chat = %d", rec.Code)
	}
	if rec := phoneRequest(t, cf.h, http.MethodGet, "/v1/focus/chats/no-such-chat", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("phone read of a missing chat = %d", rec.Code)
	}
}

// A phone reaches every focus chat (C7) — one the desk started too — the
// way it reaches a pipeline's own session, and the answers that outlive the
// question stay refused there.
func TestFocusDeviceScopeReachesFocusChats(t *testing.T) {
	f := newWorktreeFixture(t)
	chat := f.session(t, "desk chat")
	other := f.session(t, "plain")
	if err := focuschat.New(f.store.WorkspaceDir()).Add(focuschat.Chat{SessionID: chat.ID}); err != nil {
		t.Fatal(err)
	}
	scope := newFocusDeviceScope(f.store)
	phone := httptest.NewRequest(http.MethodPost, "/v1/chat", nil)
	phone = phone.WithContext(serverauth.WithRoleContext(phone.Context(), serverauth.RoleFocus))
	for _, pipelineOnly := range []bool{true, false} {
		if ok, err := scope.allows(phone, chat.ID, pipelineOnly); err != nil || !ok {
			t.Fatalf("chat (pipelineOnly=%v) = %v %v", pipelineOnly, ok, err)
		}
		if ok, _ := scope.allows(phone, other.ID, pipelineOnly); ok {
			t.Fatalf("a plain session was reached (pipelineOnly=%v)", pipelineOnly)
		}
	}
	snap := chatActivitySnapshot{
		Running: []chatRunningSession{{SessionID: chat.ID}, {SessionID: other.ID}},
		Pending: []chatPendingApproval{{SessionID: chat.ID, RequestID: "r"}},
		Queued:  []chatQueuedApproval{{SessionID: other.ID}},
	}
	got, err := scope.filterActivity(phone, snap)
	if err != nil || len(got.Running) != 1 || got.Running[0].SessionID != chat.ID || len(got.Pending) != 1 || len(got.Queued) != 0 {
		t.Fatalf("filtered = %+v %v", got, err)
	}

	for _, c := range []struct {
		name string
		deny func(w http.ResponseWriter) bool
		want int
	}{
		{"turn", func(w http.ResponseWriter) bool {
			return scope.refuseChatRequest(w, phone, chatRequestPayload{SessionID: chat.ID})
		}, 0},
		{"tier pin", func(w http.ResponseWriter) bool {
			return scope.refuseChatRequest(w, phone, chatRequestPayload{SessionID: chat.ID, TierRecommendation: &chatTierRecommendationPayload{Pin: true}})
		}, http.StatusForbidden},
		{"allow session", func(w http.ResponseWriter) bool {
			return scope.refusePermissionAnswer(w, phone, chat.ID, chatPermissionAnswer{Decision: "allow_session"})
		}, 0},
		{"allow always", func(w http.ResponseWriter) bool {
			return scope.refusePermissionAnswer(w, phone, chat.ID, chatPermissionAnswer{Decision: "allow_always"})
		}, http.StatusForbidden},
		{"plan mode", func(w http.ResponseWriter) bool {
			return scope.refusePermissionAnswer(w, phone, chat.ID, chatPermissionAnswer{Decision: "allow_once", Mode: "auto"})
		}, http.StatusForbidden},
	} {
		rec := httptest.NewRecorder()
		refused := c.deny(rec)
		if refused != (c.want != 0) || (refused && rec.Code != c.want) {
			t.Fatalf("%s: refused=%v code=%d", c.name, refused, rec.Code)
		}
	}

	// A chat record that cannot be read refuses rather than guesses.
	if err := os.WriteFile(focuschat.New(f.store.WorkspaceDir()).Path(), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := scope.allows(phone, other.ID, true); err == nil {
		t.Fatal("an unreadable chat record was read as no chat")
	}
	if _, err := scope.filterActivity(phone, snap); err == nil {
		t.Fatal("an unreadable chat record filtered the activity")
	}
}

func TestFocusEventHubTellsClientsWhichChatChanged(t *testing.T) {
	f := newFocusEventsFixture(t)
	sessions := f.hub.sessions
	sess, err := sessions.Create("chat")
	if err != nil {
		t.Fatal(err)
	}
	chats := focuschat.New(sessions.WorkspaceDir())
	events, stop := f.hub.subscribe()
	defer stop()
	f.waitBaseline(t)

	// The record is written: a new chat.
	if err := chats.Add(focuschat.Chat{SessionID: sess.ID}); err != nil {
		t.Fatal(err)
	}
	want := focusEvent{Type: "chat", SessionID: sess.ID}
	if evt := nextFocusEvent(t, events); evt != want {
		t.Fatalf("event = %+v", evt)
	}
	// A turn starts and a message lands.
	end := f.activity.begin(sess.ID)
	if evt := nextFocusEvent(t, events); evt != want {
		t.Fatalf("event = %+v", evt)
	}
	if err := session.AppendMessage(sessions.TranscriptPath(sess.ID), session.Message{Role: "user", Content: "hi", Timestamp: time.Now()}); err != nil {
		t.Fatal(err)
	}
	end()
	if evt := nextFocusEvent(t, events); evt != want {
		t.Fatalf("event = %+v", evt)
	}
	// Seen, then an archive told through Changed.
	if _, err := chats.MarkSeen(sess.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if evt := nextFocusEvent(t, events); evt != want {
		t.Fatalf("event = %+v", evt)
	}
	if _, err := sessions.SetArchived(sess.ID, true); err != nil {
		t.Fatal(err)
	}
	chats.Changed()
	if evt := nextFocusEvent(t, events); evt != want {
		t.Fatalf("event = %+v", evt)
	}
	// Removed.
	if _, err := chats.Remove(sess.ID); err != nil {
		t.Fatal(err)
	}
	if evt := nextFocusEvent(t, events); evt != want {
		t.Fatalf("event = %+v", evt)
	}
}

func TestFocusChatEventFingerprints(t *testing.T) {
	facts := []focusChatFacts{{record: focuschat.Chat{SessionID: "c"}, session: session.Session{ID: "c", Title: "t"}, messages: 2}}
	base := focusChatEventFingerprints(facts, chatActivitySnapshot{}, nil)
	if again := focusChatEventFingerprints(facts, chatActivitySnapshot{}, nil); again["c"] != base["c"] {
		t.Fatal("the same facts read differently")
	}
	more := []focusChatFacts{facts[0]}
	more[0].messages = 3
	for name, got := range map[string]map[string]string{
		"message":  focusChatEventFingerprints(more, chatActivitySnapshot{}, nil),
		"running":  focusChatEventFingerprints(facts, chatActivitySnapshot{Running: []chatRunningSession{{SessionID: "c"}}}, nil),
		"question": focusChatEventFingerprints(facts, chatActivitySnapshot{Pending: []chatPendingApproval{{SessionID: "c", RequestID: "r"}}}, nil),
		"queued":   focusChatEventFingerprints(facts, chatActivitySnapshot{}, []chatQueuedApproval{{SessionID: "c", ApprovalID: "a"}}),
	} {
		if got["c"] == base["c"] {
			t.Errorf("%s did not change the fingerprint", name)
		}
	}
	if transcriptLines("/no/such/transcript") != 0 {
		t.Fatal("a missing transcript has lines")
	}
}

// The hub reads chats it can and says when it cannot read them at all.
func TestFocusEventHubChatFingerprintsEdges(t *testing.T) {
	f := newFocusEventsFixture(t)
	hub := f.hub
	if fp, ok := (&focusEventHub{}).chatFingerprints(chatActivitySnapshot{}, nil); !ok || len(fp) != 0 {
		t.Fatalf("no chat store = %v %v", fp, ok)
	}
	// A record whose session is gone is left out.
	chats := focuschat.New(hub.sessions.WorkspaceDir())
	if err := chats.Add(focuschat.Chat{SessionID: "gone"}); err != nil {
		t.Fatal(err)
	}
	if fp, ok := hub.chatFingerprints(chatActivitySnapshot{}, nil); !ok || len(fp) != 0 {
		t.Fatalf("missing session = %v %v", fp, ok)
	}
	// An unreadable record is not read as "no chats".
	if err := os.WriteFile(chats.Path(), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := hub.chatFingerprints(chatActivitySnapshot{}, nil); ok {
		t.Fatal("a broken record read as fine")
	}
	if _, _, ok := hub.fingerprints(); ok {
		t.Fatal("fingerprints ok with a broken chat record")
	}
	if _, _, ok := (&focusEventHub{}).fingerprints(); ok {
		t.Fatal("fingerprints ok with no pipelines")
	}
}

// A chat with no transcript yet reads as no messages; one that cannot be
// read is a server error, never an empty chat.
func TestFocusChatHistoryEdges(t *testing.T) {
	cf := newFocusChatFixture(t)
	sess, err := cf.f.store.Create("quiet")
	if err != nil {
		t.Fatal(err)
	}
	if err := focuschat.New(cf.f.store.WorkspaceDir()).Add(focuschat.Chat{SessionID: sess.ID}); err != nil {
		t.Fatal(err)
	}
	path := cf.f.store.TranscriptPath(sess.ID)
	_ = os.Remove(path)
	rec := phoneRequest(t, cf.h, http.MethodGet, "/v1/focus/chats/"+sess.ID+"/history", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"messages":[]`) {
		t.Fatalf("empty history = %d %s", rec.Code, rec.Body.String())
	}
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if rec := phoneRequest(t, cf.h, http.MethodGet, "/v1/focus/chats/"+sess.ID+"/history", ""); rec.Code != http.StatusInternalServerError {
		t.Fatalf("unreadable history = %d %s", rec.Code, rec.Body.String())
	}
}

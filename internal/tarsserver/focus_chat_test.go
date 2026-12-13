package tarsserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/focuschat"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/devlikebear/tars/internal/session"
	"github.com/rs/zerolog"
)

type focusChatFixture struct {
	f      *worktreeFixture
	h      http.Handler
	d      *focusDriver
	client *replyGateClient
	deps   chatHandlerDeps
}

// newFocusChatFixture serves /v1/focus/chats with a driver whose chat turn
// runs the real chat path against a model that answers at once.
func newFocusChatFixture(t *testing.T) *focusChatFixture {
	t.Helper()
	f := newWorktreeFixture(t)
	client := newReplyGateClient("pulse sends it twice because the fingerprint has a number in it")
	close(client.release)
	deps := chatHandlerDeps{
		workspaceDir:   f.store.WorkspaceDir(),
		store:          f.store,
		client:         client,
		logger:         zerolog.Nop(),
		maxIters:       2,
		tooling:        defaultChatToolingOptions(),
		cancelRegistry: newChatCancelRegistry(),
		turnFeeds:      newChatTurnFeeds(),
		chatActivity:   newChatActivity(f.store, nil),
	}
	d := newFocusDriver(zerolog.Nop())
	t.Cleanup(func() { d.Close(context.Background()) })
	d.sessions = f.store
	d.cancels = deps.cancelRegistry
	d.chatTurn = focusChatTurnFor(deps)
	d.chatDraft = focusChatDraftFor(deps)
	attachSessionDeleteHooks(f.store, focusChatCleanup(f.store, zerolog.Nop()))
	return &focusChatFixture{f: f, h: newFocusPipelineHandler(f.store, f.c, d, zerolog.Nop()), d: d, client: client, deps: deps}
}

type focusChatList struct {
	Chats []focusChatView `json:"chats"`
}

func (cf *focusChatFixture) list(t *testing.T, query string) []focusChatView {
	t.Helper()
	rec := focusRequest(t, cf.h, http.MethodGet, "/v1/focus/chats"+query, "", false)
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d %s", rec.Code, rec.Body.String())
	}
	var out focusChatList
	decodeInto(t, rec, &out)
	return out.Chats
}

func (cf *focusChatFixture) waitReply(t *testing.T, id string) []session.Message {
	t.Helper()
	var messages []session.Message
	waitFor(t, "the chat's first reply", func() bool {
		messages, _ = session.ReadMessages(cf.f.store.TranscriptPath(id))
		for _, m := range messages {
			if m.Role == "assistant" && !m.Interim {
				return !cf.d.cancels.Running(id)
			}
		}
		return false
	})
	return messages
}

func TestFocusChatLifecycle(t *testing.T) {
	cf := newFocusChatFixture(t)

	rec := focusRequest(t, cf.h, http.MethodPost, "/v1/focus/chats", `{"cwd":`+jsonString(cf.f.repo)+`,"message":"why does pulse warn twice every night?"}`, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		SessionID string        `json:"session_id"`
		Chat      focusChatView `json:"chat"`
	}
	decodeInto(t, rec, &created)
	id := created.SessionID
	if id == "" || created.Chat.SessionID != id || created.Chat.PermissionMode != chatPermissionModePlan || created.Chat.Edit ||
		created.Chat.CreatedBy != focuschat.CreatedByDesk || created.Chat.Cwd != cf.f.repo || created.Chat.Tasks == nil {
		t.Fatalf("created chat = %+v", created)
	}
	sess, err := cf.f.store.Get(id)
	if err != nil || sess.Hidden || sess.Worktree != nil || sess.CurrentDir != cf.f.repo || sess.TierPin != "" {
		t.Fatalf("chat session = %+v, %v", sess, err)
	}

	// The server sent the person's message as an ordinary chat turn: no
	// Origin (a person wrote it), no pipeline guidance.
	messages := cf.waitReply(t, id)
	if messages[0].Role != "user" || messages[0].Origin != "" || messages[0].Content != "why does pulse warn twice every night?" {
		t.Fatalf("first message = %+v", messages[0])
	}
	cf.client.mu.Lock()
	for _, call := range cf.client.seen {
		for _, m := range call {
			if strings.Contains(m.Content, "<focus-stage>") {
				t.Fatalf("a focus chat turn carried stage guidance: %q", m.Content)
			}
		}
	}
	cf.client.mu.Unlock()
	if got, _ := appendFocusGuidance("next question", cf.f.store, id, zerolog.Nop()); got != "next question" {
		t.Fatalf("a chat turn got focus guidance: %q", got)
	}

	chats := cf.list(t, "")
	if len(chats) != 1 || !chats[0].Unread || chats[0].TaskCount != 0 || !strings.HasPrefix(chats[0].LastMessage, "pulse sends it twice") {
		t.Fatalf("list after the reply = %+v", chats)
	}

	if rec := focusRequest(t, cf.h, http.MethodPost, "/v1/focus/chats/"+id+"/seen", "", false); rec.Code != http.StatusOK {
		t.Fatalf("seen = %d %s", rec.Code, rec.Body.String())
	}
	if chats := cf.list(t, ""); len(chats) != 1 || chats[0].Unread || chats[0].SeenAt == nil {
		t.Fatalf("list after seen = %+v", chats)
	}

	rec = focusRequest(t, cf.h, http.MethodPatch, "/v1/focus/chats/"+id, `{"title":"pulse twice","edit":true}`, false)
	var patched struct {
		Chat focusChatView `json:"chat"`
	}
	decodeInto(t, rec, &patched)
	if rec.Code != http.StatusOK || patched.Chat.Title != "pulse twice" || patched.Chat.PermissionMode != chatPermissionModeManual || !patched.Chat.Edit {
		t.Fatalf("patch = %d %s", rec.Code, rec.Body.String())
	}

	if rec := focusRequest(t, cf.h, http.MethodPatch, "/v1/focus/chats/"+id, `{"archived":true}`, false); rec.Code != http.StatusOK {
		t.Fatalf("archive = %d %s", rec.Code, rec.Body.String())
	}
	if chats := cf.list(t, ""); len(chats) != 0 {
		t.Fatalf("an archived chat is listed: %+v", chats)
	}
	if chats := cf.list(t, "?archived=1"); len(chats) != 1 || !chats[0].Archived || chats[0].ArchivedAt == nil {
		t.Fatalf("archived list = %+v", chats)
	}

	if rec := focusRequest(t, cf.h, http.MethodDelete, "/v1/focus/chats/"+id, "", false); rec.Code != http.StatusOK {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := cf.f.store.Get(id); err == nil {
		t.Fatal("the deleted chat's session is still there")
	}
	if _, ok, _ := focuschat.New(cf.f.store.WorkspaceDir()).Get(id); ok {
		t.Fatal("the deleted chat is still recorded")
	}
	if rec := focusRequest(t, cf.h, http.MethodDelete, "/v1/focus/chats/"+id, "", false); rec.Code != http.StatusNotFound {
		t.Fatalf("second delete = %d", rec.Code)
	}
}

func TestFocusChatCreateRefusals(t *testing.T) {
	cf := newFocusChatFixture(t)
	body := `{"cwd":` + jsonString(cf.f.repo) + `,"message":"hi"}`

	if rec := focusRequestAs(t, cf.h, http.MethodPost, "/v1/focus/chats", body, serverauth.RoleUser); rec.Code != http.StatusForbidden {
		t.Fatalf("user create = %d", rec.Code)
	}
	if rec := focusRequestAs(t, cf.h, http.MethodPost, "/v1/focus/chats", body, serverauth.RoleFocus); rec.Code != http.StatusForbidden {
		t.Fatalf("phone create = %d", rec.Code)
	}
	if rec := focusRequest(t, cf.h, http.MethodPost, "/v1/focus/chats", `{"cwd":`+jsonString(cf.f.repo)+`,"message":"  "}`, true); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty message = %d", rec.Code)
	}
	if rec := focusRequest(t, cf.h, http.MethodPost, "/v1/focus/chats", `{"cwd":"/no/such/folder/here","message":"hi"}`, true); rec.Code != http.StatusNotFound {
		t.Fatalf("missing folder = %d", rec.Code)
	}
	// A tier is chosen only at the desk (a test request is not one).
	if rec := focusRequest(t, cf.h, http.MethodPost, "/v1/focus/chats", `{"cwd":`+jsonString(cf.f.repo)+`,"tier":"light","message":"hi"}`, true); rec.Code != http.StatusForbidden {
		t.Fatalf("tier away from the desk = %d", rec.Code)
	}
	cf.d.chatTurn = nil
	if rec := focusRequest(t, cf.h, http.MethodPost, "/v1/focus/chats", body, true); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("no turn path = %d", rec.Code)
	}
	if chats := cf.list(t, ""); len(chats) != 0 {
		t.Fatalf("a refused create left a chat: %+v", chats)
	}
}

func TestFocusChatTierAndEdit(t *testing.T) {
	cf := newFocusChatFixture(t)
	cf.d.tierKind = func(string) (string, error) { return "claude-code-cli", nil }
	req := focusCreateRequest{Tier: "light"}
	tier, _, err := cf.d.checkSessionTier(req)
	if err != nil || tier != "light" {
		t.Fatalf("tier = %q %v", tier, err)
	}
	// Edit starts the chat in Ask (manual), never auto.
	rec := focusRequest(t, cf.h, http.MethodPost, "/v1/focus/chats", `{"cwd":`+jsonString(cf.f.repo)+`,"edit":true,"message":"fix the typo"}`, true)
	var created struct {
		SessionID string `json:"session_id"`
	}
	decodeInto(t, rec, &created)
	cf.waitReply(t, created.SessionID)
	if sess, _ := cf.f.store.Get(created.SessionID); sess.PermissionMode != chatPermissionModeManual {
		t.Fatalf("edit chat mode = %q", sess.PermissionMode)
	}
}

func TestFocusChatRoutesNeedAChat(t *testing.T) {
	cf := newFocusChatFixture(t)
	plain := cf.f.session(t, "plain chat")
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPost, "/v1/focus/chats/" + plain.ID + "/seen", ""},
		{http.MethodPatch, "/v1/focus/chats/" + plain.ID, `{"archived":true}`},
		{http.MethodDelete, "/v1/focus/chats/" + plain.ID, ""},
		{http.MethodPost, "/v1/focus/chats/nope/seen", ""},
	} {
		if rec := focusRequest(t, cf.h, c.method, c.path, c.body, true); rec.Code != http.StatusNotFound {
			t.Fatalf("%s %s = %d", c.method, c.path, rec.Code)
		}
	}
	if _, err := cf.f.store.Get(plain.ID); err != nil {
		t.Fatal("a plain session was touched")
	}
	// A record whose session is gone is not listed.
	if err := focuschat.New(cf.f.store.WorkspaceDir()).Add(focuschat.Chat{SessionID: "gone"}); err != nil {
		t.Fatal(err)
	}
	if chats := cf.list(t, ""); len(chats) != 0 {
		t.Fatalf("list = %+v", chats)
	}
	if rec := focusRequest(t, cf.h, http.MethodPost, "/v1/focus/chats/gone/seen", "", true); rec.Code != http.StatusNotFound {
		t.Fatalf("seen of a gone session = %d", rec.Code)
	}
}

func TestFocusChatDeleteRefusedWhileATurnRuns(t *testing.T) {
	cf := newFocusChatFixture(t)
	sess := cf.f.session(t, "chat")
	if err := focuschat.New(cf.f.store.WorkspaceDir()).Add(focuschat.Chat{SessionID: sess.ID}); err != nil {
		t.Fatal(err)
	}
	_, release, ok := cf.d.cancels.Claim(sess.ID)
	if !ok {
		t.Fatal("claim")
	}
	defer release()
	if rec := focusRequest(t, cf.h, http.MethodDelete, "/v1/focus/chats/"+sess.ID, "", true); rec.Code != http.StatusConflict {
		t.Fatalf("delete while running = %d", rec.Code)
	}
}

// Session retention treats a chat like any session: archived when idle,
// deleted later, and the delete hook drops its record.
func TestFocusChatFollowsSessionRetention(t *testing.T) {
	cf := newFocusChatFixture(t)
	sess := cf.f.session(t, "old chat")
	chats := focuschat.New(cf.f.store.WorkspaceDir())
	if err := chats.Add(focuschat.Chat{SessionID: sess.ID}); err != nil {
		t.Fatal(err)
	}
	r := &sessionRetention{store: cf.f.store}
	if r.pipelineInUse(sess) {
		t.Fatal("a chat is kept as a pipeline in use")
	}
	plan := planSessionRetention([]session.Session{sess}, sessionRetentionPolicyFromDays(7, 30), sess.UpdatedAt.Add(8*24*time.Hour), "", r.pipelineInUse)
	if len(plan.Archive) != 1 || plan.Archive[0].ID != sess.ID {
		t.Fatalf("plan = %+v", plan)
	}
	if err := cf.f.store.Delete(sess.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := chats.Get(sess.ID); ok {
		t.Fatal("the delete hook left the chat's record")
	}
}

func TestChatTurnOriginOfAPersonTypedServerTurn(t *testing.T) {
	if got := (chatTurnOrigin{unattended: focusChatSource, personTyped: true}).messageOrigin(); got != "" {
		t.Fatalf("person-typed origin = %q", got)
	}
	if got := (chatTurnOrigin{unattended: " focus "}).messageOrigin(); got != "focus" {
		t.Fatalf("server origin = %q", got)
	}
}

// A chat record that cannot be read is an error, never an empty board, and a
// create that cannot record its chat leaves no session behind.
func TestFocusChatBrokenRecord(t *testing.T) {
	cf := newFocusChatFixture(t)
	sess := cf.f.session(t, "chat")
	path := focuschat.New(cf.f.store.WorkspaceDir()).Path()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	before, _ := cf.f.store.List()
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, "/v1/focus/chats", ""},
		{http.MethodPost, "/v1/focus/chats/" + sess.ID + "/seen", ""},
		{http.MethodPatch, "/v1/focus/chats/" + sess.ID, `{"edit":true}`},
		{http.MethodDelete, "/v1/focus/chats/" + sess.ID, ""},
		{http.MethodPost, "/v1/focus/chats", `{"cwd":` + jsonString(cf.f.repo) + `,"message":"hi"}`},
	} {
		if rec := focusRequest(t, cf.h, c.method, c.path, c.body, true); rec.Code != http.StatusInternalServerError {
			t.Fatalf("%s %s = %d %s", c.method, c.path, rec.Code, rec.Body.String())
		}
	}
	if after, _ := cf.f.store.List(); len(after) != len(before) {
		t.Fatalf("a create that could not record its chat left a session: %d → %d", len(before), len(after))
	}
	// The delete hook only logs a record it cannot drop.
	focusChatCleanup(cf.f.store, zerolog.Nop())(sess.ID)
	if focusChatCleanup(nil, zerolog.Nop()) != nil {
		t.Fatal("a cleanup without sessions")
	}
}

func TestFocusChatBadRequests(t *testing.T) {
	cf := newFocusChatFixture(t)
	sess := cf.f.session(t, "chat")
	if err := focuschat.New(cf.f.store.WorkspaceDir()).Add(focuschat.Chat{SessionID: sess.ID}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		method, path, body string
		want               int
	}{
		{http.MethodPatch, "/v1/focus/chats/" + sess.ID, `{"title":"  "}`, http.StatusBadRequest},
		{http.MethodPatch, "/v1/focus/chats/" + sess.ID, `{`, http.StatusBadRequest},
		{http.MethodPost, "/v1/focus/chats", `{`, http.StatusBadRequest},
		{http.MethodPatch, "/v1/focus/chats/" + sess.ID, `{"archived":true,"edit":false}`, http.StatusOK},
	} {
		if rec := focusRequest(t, cf.h, c.method, c.path, c.body, true); rec.Code != c.want {
			t.Fatalf("%s %s %s = %d %s", c.method, c.path, c.body, rec.Code, rec.Body.String())
		}
	}
	if got, _ := cf.f.store.Get(sess.ID); got.ArchivedAt == nil || got.PermissionMode != chatPermissionModePlan {
		t.Fatalf("patched session = %+v", got)
	}

	// Without a session store there is nothing to serve.
	bare := &focusChatAPI{logger: zerolog.Nop(), now: time.Now}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/focus/chats", bare.list)
	mux.HandleFunc("POST /v1/focus/chats/{id}/seen", bare.seen)
	mux.HandleFunc("POST /v1/focus/chats", bare.create)
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, "/v1/focus/chats", ""},
		{http.MethodPost, "/v1/focus/chats/x/seen", ""},
		{http.MethodPost, "/v1/focus/chats", `{"cwd":"/","message":"hi"}`},
	} {
		if rec := focusRequest(t, mux, c.method, c.path, c.body, true); rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("bare %s %s = %d", c.method, c.path, rec.Code)
		}
	}
}

func TestFocusChatSendAfterClose(t *testing.T) {
	d := newFocusDriver(zerolog.Nop())
	ran := false
	d.chatTurn = func(context.Context, string, string, bool) error { ran = true; return nil }
	d.Close(context.Background())
	d.sendChat("s", "hi", serverauth.RoleAdmin, true)
	var nilDriver *focusDriver
	nilDriver.sendChat("s", "hi", serverauth.RoleAdmin, true)
	if ran {
		t.Fatal("a closed driver ran a chat turn")
	}

	// A failed first turn is only logged.
	d = newFocusDriver(zerolog.Nop())
	done := make(chan struct{})
	d.chatTurn = func(context.Context, string, string, bool) error { close(done); return errors.New("provider down") }
	d.sendChat("s", "hi", serverauth.RoleAdmin, true)
	<-done
	d.Close(context.Background())
}

// A plain question needs no folder: the chat starts in no folder and only
// reads; asking it to edit files with no folder is refused.
func TestFocusChatWithoutAFolder(t *testing.T) {
	cf := newFocusChatFixture(t)
	if rec := focusRequest(t, cf.h, http.MethodPost, "/v1/focus/chats", `{"edit":true,"message":"hi"}`, true); rec.Code != http.StatusBadRequest {
		t.Fatalf("edit with no folder = %d", rec.Code)
	}
	cases := []struct {
		who  string
		send func() (int, string)
	}{
		{"desk", func() (int, string) {
			rec := focusRequest(t, cf.h, http.MethodPost, "/v1/focus/chats", `{"message":"what's the weather?"}`, true)
			return rec.Code, rec.Body.String()
		}},
		{"phone", func() (int, string) {
			rec := phoneRequest(t, cf.h, http.MethodPost, "/v1/focus/chats", `{"cwd":"  ","message":"what's the weather?"}`)
			return rec.Code, rec.Body.String()
		}},
	}
	for _, tc := range cases {
		code, body := tc.send()
		if code != http.StatusCreated {
			t.Fatalf("%s create with no folder = %d %s", tc.who, code, body)
		}
		var created struct {
			SessionID string        `json:"session_id"`
			Chat      focusChatView `json:"chat"`
		}
		if err := json.Unmarshal([]byte(body), &created); err != nil {
			t.Fatal(err)
		}
		if created.Chat.Cwd != "" || created.Chat.PermissionMode != chatPermissionModePlan || created.Chat.Edit {
			t.Fatalf("%s chat with no folder = %+v", tc.who, created.Chat)
		}
		cf.waitReply(t, created.SessionID)
		if rec := focusRequest(t, cf.h, http.MethodPatch, "/v1/focus/chats/"+created.SessionID, `{"edit":true}`, true); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: edit on a chat with no folder = %d", tc.who, rec.Code)
		}
	}
	if chats := cf.list(t, ""); len(chats) != 2 {
		t.Fatalf("chats = %+v", chats)
	}
}

package tarsserver

import (
	"context"
	"net/http"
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
	attachSessionDeleteHooks(f.store, focusChatCleanup(f.store, zerolog.Nop()))
	return &focusChatFixture{f: f, h: newFocusPipelineHandler(f.store, f.c, d, zerolog.Nop()), d: d, client: client}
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

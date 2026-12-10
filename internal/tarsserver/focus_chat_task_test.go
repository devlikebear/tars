package tarsserver

import (
	"net/http"
	"strings"
	"testing"

	"github.com/devlikebear/tars/internal/focuschat"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/session"
)

type focusDraftAnswer struct {
	Goal       string `json:"goal"`
	Background string `json:"background"`
	Fallback   bool   `json:"fallback"`
}

func (cf *focusChatFixture) newChat(t *testing.T, edit bool) string {
	t.Helper()
	body := `{"cwd":` + jsonString(cf.f.repo) + `,"message":"why does pulse warn twice every night?"`
	if edit {
		body += `,"edit":true`
	}
	rec := focusRequest(t, cf.h, http.MethodPost, "/v1/focus/chats", body+`}`, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		SessionID string `json:"session_id"`
	}
	decodeInto(t, rec, &created)
	cf.waitReply(t, created.SessionID)
	return created.SessionID
}

func (cf *focusChatFixture) draft(t *testing.T, id string) focusDraftAnswer {
	t.Helper()
	rec := focusRequest(t, cf.h, http.MethodPost, "/v1/focus/chats/"+id+"/draft-task", "", false)
	if rec.Code != http.StatusOK {
		t.Fatalf("draft = %d %s", rec.Code, rec.Body.String())
	}
	var out focusDraftAnswer
	decodeInto(t, rec, &out)
	return out
}

func TestFocusChatDraftTask(t *testing.T) {
	cf := newFocusChatFixture(t)
	id := cf.newChat(t, true)

	cf.client.reply = "Here you go.\n<focus-task-draft>{\"goal\":\"Drop the counter from the pulse fingerprint\",\"background\":\"The fingerprint carries a count, so every tick looks new.\"}</focus-task-draft>"
	got := cf.draft(t, id)
	if got.Fallback || got.Goal != "Drop the counter from the pulse fingerprint" || !strings.Contains(got.Background, "every tick looks new") {
		t.Fatalf("draft = %+v", got)
	}
	// The draft turn is a server turn nobody typed: its message carries the
	// draft Origin, and the chat's own mode is back after it.
	messages, _ := session.ReadMessages(cf.f.store.TranscriptPath(id))
	var draftTurn *session.Message
	for i := range messages {
		if messages[i].Role == "user" && messages[i].Content == focuspipeline.TaskDraftPrompt {
			draftTurn = &messages[i]
		}
	}
	if draftTurn == nil || draftTurn.Origin != focusChatDraftSource {
		t.Fatalf("draft turn message = %+v", draftTurn)
	}
	if sess, _ := cf.f.store.Get(id); sess.PermissionMode != chatPermissionModeManual {
		t.Fatalf("mode after the draft = %q", sess.PermissionMode)
	}

	// No block: not asked again, the person's last message is the draft.
	cf.client.reply = "I think we should fix the fingerprint."
	got = cf.draft(t, id)
	if !got.Fallback || got.Goal != "why does pulse warn twice every night?" || got.Background != "" {
		t.Fatalf("fallback = %+v", got)
	}

	// A running turn refuses the draft; something that is not a chat is 404.
	_, release, _ := cf.d.cancels.Claim(id)
	if rec := focusRequest(t, cf.h, http.MethodPost, "/v1/focus/chats/"+id+"/draft-task", "", false); rec.Code != http.StatusConflict {
		t.Fatalf("draft while running = %d %s", rec.Code, rec.Body.String())
	}
	release()
	if rec := focusRequest(t, cf.h, http.MethodPost, "/v1/focus/chats/nope/draft-task", "", false); rec.Code != http.StatusNotFound {
		t.Fatalf("draft of no chat = %d", rec.Code)
	}
	cf.d.chatDraft = nil
	if rec := focusRequest(t, cf.h, http.MethodPost, "/v1/focus/chats/"+id+"/draft-task", "", false); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("draft with no runner = %d", rec.Code)
	}
}

func TestLastPersonMessage(t *testing.T) {
	cf := newFocusChatFixture(t)
	sess, err := cf.f.store.Create("c")
	if err != nil {
		t.Fatal(err)
	}
	path := cf.f.store.TranscriptPath(sess.ID)
	if got := lastPersonMessage(path); got != "" {
		t.Fatalf("empty = %q", got)
	}
	for _, m := range []session.Message{
		{Role: "user", Content: "the person's words\n\n<console-context>hidden</console-context>"},
		{Role: "assistant", Content: "reply"},
		{Role: "user", Content: "server words", Origin: focusChatDraftSource},
	} {
		if err := session.AppendMessage(path, m); err != nil {
			t.Fatal(err)
		}
	}
	if got := lastPersonMessage(path); got != "the person's words" {
		t.Fatalf("last person message = %q", got)
	}
}

func TestFocusTaskFromChat(t *testing.T) {
	cf := newFocusChatFixture(t)
	id := cf.newChat(t, false)

	create := func(body string) (int, map[string]any) {
		rec := focusRequest(t, cf.h, http.MethodPost, "/v1/focus/pipelines", body, true)
		var out map[string]any
		decodeInto(t, rec, &out)
		return rec.Code, out
	}
	base := `"goal":"Drop the counter","cwd":` + jsonString(cf.f.repo)
	if code, _ := create(`{` + base + `,"from_chat":"nope"}`); code != http.StatusBadRequest {
		t.Fatalf("unknown chat = %d", code)
	}
	if code, _ := create(`{` + base + `,"from_chat_background":"why"}`); code != http.StatusBadRequest {
		t.Fatalf("background alone = %d", code)
	}
	code, out := create(`{` + base + `,"from_chat":` + jsonString(id) + `,"from_chat_background":"The fingerprint has a count."}`)
	if code != http.StatusCreated {
		t.Fatalf("create from chat = %d %v", code, out)
	}
	taskID, _ := out["session_id"].(string)
	p, ok, err := focusStoreFor(cf.f.store).Get(taskID)
	if err != nil || !ok {
		t.Fatalf("pipeline = %v %v", ok, err)
	}
	if p.FromChat != id || p.FirstTurn() != "Drop the counter\n\n<from-chat>\nThe fingerprint has a count.\n</from-chat>" {
		t.Fatalf("pipeline from chat = %q %q", p.FromChat, p.FirstTurn())
	}
	rec, _, _ := focuschat.New(cf.f.store.WorkspaceDir()).Get(id)
	if len(rec.Tasks) != 1 || rec.Tasks[0].PipelineSessionID != taskID {
		t.Fatalf("chat tasks = %+v", rec.Tasks)
	}

	// Without a background the first turn is the goal alone.
	code, out = create(`{` + base + `,"from_chat":` + jsonString(id) + `}`)
	if code != http.StatusCreated {
		t.Fatalf("create without background = %d %v", code, out)
	}
	p, _, _ = focusStoreFor(cf.f.store).Get(out["session_id"].(string))
	if p.FromChat != id || p.FirstTurn() != "Drop the counter" {
		t.Fatalf("no background = %q %q", p.FromChat, p.FirstTurn())
	}
	if chats := cf.list(t, ""); len(chats) != 1 || chats[0].TaskCount != 2 {
		t.Fatalf("task count = %+v", chats)
	}
}

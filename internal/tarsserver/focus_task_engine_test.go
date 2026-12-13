package tarsserver

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/llmengine"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/devlikebear/tars/internal/session"
	"github.com/devlikebear/tars/pkg/llm"
	"github.com/rs/zerolog"
)

func taskEngineDriver(t *testing.T, f *worktreeFixture, defaults focusEngineDefaults) (*focusDriver, http.Handler) {
	t.Helper()
	d := newFocusDriver(zerolog.Nop())
	t.Cleanup(func() { d.Close(context.Background()) })
	d.sessions = f.store
	d.tierKind = execTierKinds(map[string]string{"chat": "claude-code-cli", "heavy": "claude-code-cli", "standard": "claude-code-cli"})
	d.engineReg = testEngineRegistry(t)
	d.engineDefaults = defaults
	return d, newFocusPipelineHandler(f.store, f.c, d, zerolog.Nop())
}

func createdEngine(t *testing.T, f *worktreeFixture, out map[string]any) *focuspipeline.EngineChoice {
	t.Helper()
	return pipelineOf(t, f.store, out["session_id"].(string)).Engine
}

func TestFocusCreateTaskEngine(t *testing.T) {
	f := newWorktreeFixture(t)
	_, h := taskEngineDriver(t, f, focusEngineDefaults{Dev: "codex:gpt-5.5"})
	desk := newFocusDesk(t, h)
	body := func(extra map[string]any) map[string]any {
		out := map[string]any{"goal": "g", "cwd": f.repo}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}

	code, out, text := desk.send(t, http.MethodPost, "/v1/focus/pipelines", body(map[string]any{"engine": "codex:gpt-5.5-mini"}), nil)
	if code != http.StatusCreated {
		t.Fatalf("engine: %d %s", code, text)
	}
	if e := createdEngine(t, f, out); e == nil || e.Ref != "codex:gpt-5.5-mini" || e.SessionRef != e.Ref || e.Source != focuspipeline.EngineSourceTask || e.Gen != 0 {
		t.Fatalf("engine = %+v", e)
	}
	// No engine: the role default, copied into the task.
	code, out, _ = desk.send(t, http.MethodPost, "/v1/focus/pipelines", body(nil), nil)
	if e := createdEngine(t, f, out); code != http.StatusCreated || e == nil || e.Ref != "codex:gpt-5.5" || e.Source != focuspipeline.EngineSourceDefault {
		t.Fatalf("default: %d %+v", code, e)
	}
	// Auto, and a task on a tier, stay on the tiers.
	for _, extra := range []map[string]any{{"engine": "auto"}, {"tier": "heavy"}, {"exec_tier": "heavy"}} {
		code, out, text = desk.send(t, http.MethodPost, "/v1/focus/pipelines", body(extra), nil)
		if code != http.StatusCreated {
			t.Fatalf("%v: %d %s", extra, code, text)
		}
		if e := createdEngine(t, f, out); e != nil {
			t.Fatalf("%v: engine = %+v", extra, e)
		}
	}

	before, _ := f.store.List()
	for _, tc := range []struct {
		name   string
		extra  map[string]any
		change func(*http.Request)
		want   int
	}{
		{"engine and tier", map[string]any{"engine": "claude:opus", "tier": "heavy"}, nil, http.StatusBadRequest},
		{"engine and exec tier", map[string]any{"engine": "claude:opus", "exec_tier": "heavy"}, nil, http.StatusBadRequest},
		{"unknown ref", map[string]any{"engine": "codex:gone"}, nil, http.StatusBadRequest},
		{"unverified engine", map[string]any{"engine": "agy:gemini-3"}, nil, http.StatusConflict},
		{"not at the desk", map[string]any{"engine": "claude:opus"}, notDesk, http.StatusForbidden},
	} {
		if code, _, text := desk.send(t, http.MethodPost, "/v1/focus/pipelines", body(tc.extra), tc.change); code != tc.want {
			t.Fatalf("%s: %d %s, want %d", tc.name, code, text, tc.want)
		}
	}
	if after, _ := f.store.List(); len(after) != len(before) {
		t.Fatalf("a refused engine left a session: %d → %d", len(before), len(after))
	}
}

func TestFocusCreateNeverRunsElsewhereThanABrokenDefault(t *testing.T) {
	f := newWorktreeFixture(t)
	_, h := taskEngineDriver(t, f, focusEngineDefaults{Dev: "codex:removed"})
	desk := newFocusDesk(t, h)
	code, _, text := desk.send(t, http.MethodPost, "/v1/focus/pipelines", map[string]any{"goal": "g", "cwd": f.repo}, nil)
	if code != http.StatusBadRequest || !strings.Contains(text, "default engine") {
		t.Fatalf("broken default: %d %s", code, text)
	}
	code, out, text := desk.send(t, http.MethodPost, "/v1/focus/pipelines", map[string]any{"goal": "g", "cwd": f.repo, "engine": "auto"}, nil)
	if code != http.StatusCreated || createdEngine(t, f, out) != nil {
		t.Fatalf("auto past a broken default: %d %s", code, text)
	}
}

func TestFocusCreateEngineIsNeverAPhones(t *testing.T) {
	f := newWorktreeFixture(t)
	_, h := taskEngineDriver(t, f, focusEngineDefaults{})
	registerDeviceFolders(t, f, f.repo)
	rec := focusRequestAs(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":"g","cwd":`+jsonString(f.repo)+`,"engine":"claude:opus"}`, serverauth.RoleFocus)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("phone with an engine: %d %s", rec.Code, rec.Body.String())
	}
}

func TestFocusQueueKeepsTheEngineChosenWhenQueued(t *testing.T) {
	f := newWorktreeFixture(t)
	d, _, h := queueDriver(t, f, 1)
	d.engineReg = testEngineRegistry(t)
	d.engineDefaults = focusEngineDefaults{Dev: "codex:gpt-5.5"}
	desk := newFocusDesk(t, h)
	first := queueAdd(t, h, f, "first task")
	if first.Queued {
		t.Fatalf("first: %+v", first)
	}
	if code, _, text := desk.send(t, http.MethodPost, "/v1/focus/queue", map[string]any{"goal": "x", "cwd": f.repo, "engine": "codex:gone"}, nil); code != http.StatusBadRequest {
		t.Fatalf("unknown engine queued: %d %s", code, text)
	}
	code, out, text := desk.send(t, http.MethodPost, "/v1/focus/queue", map[string]any{"goal": "second", "cwd": f.repo, "isolate": true, "worktree_base": "head", "start": true}, nil)
	if code != http.StatusAccepted || out["queued"] != true {
		t.Fatalf("queued: %d %s", code, text)
	}
	// The default changes before the task's turn comes: it keeps the one
	// chosen when it was queued.
	d.engineDefaults = focusEngineDefaults{Dev: "claude:opus"}
	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/queue/"+out["queue_id"].(string)+"/start", "", true)
	if rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
		t.Fatalf("start now: %d %s", rec.Code, rec.Body.String())
	}
	var started struct {
		SessionID string `json:"session_id"`
	}
	decodeInto(t, rec, &started)
	if e := pipelineOf(t, f.store, started.SessionID).Engine; e == nil || e.Ref != "codex:gpt-5.5" {
		t.Fatalf("queued engine = %+v", e)
	}
}

// engineTurnFixture is a turn fixture whose registry serves stand-ins:
// one per engine, so a test sees which engine a turn ran on.
func engineTurnFixture(t *testing.T, p func(*focuspipeline.Pipeline)) (*turnCheckFixture, map[string]*standInProvider) {
	t.Helper()
	f := newTurnCheckFixture(t)
	f.provider.kind = "claude-code-cli"
	stands := map[string]*standInProvider{}
	reg, errs := llmengine.FromConfig(engineTestConfig(), llmengine.Options{
		NewClient: func(e config.ResolvedLLMEngine) (llm.Client, error) {
			s := &standInProvider{kind: e.Kind, model: e.Model}
			stands[e.Ref] = s
			return s, nil
		},
		Installed: func(string) bool { return true },
	})
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	f.deps.tooling.Engines = reg
	if _, _, err := focusStoreFor(f.store).Update(f.sess.ID, func(pl focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		p(&pl)
		return pl, nil
	}); err != nil {
		t.Fatal(err)
	}
	return f, stands
}

func TestChatTurnInATaskSessionRunsOnItsEngine(t *testing.T) {
	f, stands := engineTurnFixture(t, func(p *focuspipeline.Pipeline) {
		p.Engine = focuspipeline.NewEngineChoice("codex:gpt-5.5", focuspipeline.EngineSourceTask, time.Now())
	})
	if rec := f.post(f.sess.ID, "first"); rec.Code != http.StatusOK {
		t.Fatalf("turn: %d %s", rec.Code, rec.Body.String())
	}
	if len(f.provider.calls) != 0 || stands["codex:gpt-5.5"] == nil || len(stands["codex:gpt-5.5"].calls) != 1 {
		t.Fatalf("tier calls %d, engine stand-ins %+v", len(f.provider.calls), stands)
	}
}

func TestChatTurnOnAGoneEngineRunsNowhere(t *testing.T) {
	f, stands := engineTurnFixture(t, func(p *focuspipeline.Pipeline) {
		p.Engine = focuspipeline.NewEngineChoice("codex:gone", focuspipeline.EngineSourceTask, time.Now())
	})
	if rec := f.post(f.sess.ID, "first"); rec.Code == http.StatusOK {
		t.Fatalf("a gone engine ran: %s", rec.Body.String())
	}
	if len(f.provider.calls) != 0 || len(stands) != 0 {
		t.Fatalf("a substitute ran: tiers %d, engines %+v", len(f.provider.calls), stands)
	}
}

// A later generation's turns run in a conversation of their own on the
// new engine: the task's session transcript and its upstream session are
// never sent to it.
func TestDriverTurnOfALaterGenerationRunsInItsOwnConversation(t *testing.T) {
	f, stands := engineTurnFixture(t, func(p *focuspipeline.Pipeline) {
		p.Engine = &focuspipeline.EngineChoice{Ref: "codex:gpt-5.5", SessionRef: "claude:opus", Gen: 1, Source: focuspipeline.EngineSourceTask, At: time.Now()}
	})
	if err := session.AppendMessage(f.store.TranscriptPath(f.sess.ID), session.Message{Role: "user", Content: "secret plan from before", Timestamp: time.Now()}); err != nil {
		t.Fatal(err)
	}
	d := newFocusDriver(zerolog.Nop())
	t.Cleanup(func() { d.Close(context.Background()) })
	d.bind(f.deps)
	if err := d.runTurn(context.Background(), f.sess.ID, "carry on"); err != nil {
		t.Fatal(err)
	}
	codex := stands["codex:gpt-5.5"]
	if codex == nil || len(codex.calls) != 1 || len(f.provider.calls) != 0 {
		t.Fatalf("engine calls: %+v, tier calls %d", stands, len(f.provider.calls))
	}
	if strings.Contains(codex.calls[0].transcript, "secret plan from before") || codex.calls[0].resumeID != "" {
		t.Fatalf("the new engine saw the old conversation: %+v", codex.calls[0])
	}
	conv, err := focusPrivateConversation(f.store, f.sess.ID, session.PrivateEngine, engineGenKey(1), false)
	if err != nil {
		t.Fatalf("no generation conversation: %v", err)
	}
	msgs, _ := session.ReadMessages(f.store.TranscriptPath(conv.id))
	if len(msgs) == 0 {
		t.Fatal("the turn was not kept in the generation's conversation")
	}
	// The task's own session still runs on the engine it started on.
	if rec := f.post(f.sess.ID, "a question"); rec.Code != http.StatusOK {
		t.Fatalf("session turn: %d", rec.Code)
	}
	if opus := stands["claude:opus"]; opus == nil || len(opus.calls) != 1 {
		t.Fatalf("session turn engines: %+v", stands)
	}
}

func TestEngineGenerationConversationIsOnlyForTheCurrentOne(t *testing.T) {
	store := session.NewStore(t.TempDir())
	sess := focusSession(t, store, "ship it")
	if _, err := focusGenTurnContext(context.Background(), store, pipelineOf(t, store, sess.ID)); !errors.Is(err, errBotConversation) {
		t.Fatalf("gen 0: %v", err)
	}
	if _, _, err := focusStoreFor(store).Update(sess.ID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		p.Engine = &focuspipeline.EngineChoice{Ref: "codex:gpt-5.5", SessionRef: "claude:opus", Gen: 1}
		return p, nil
	}); err != nil {
		t.Fatal(err)
	}
	ctx, err := focusGenTurnContext(context.Background(), store, pipelineOf(t, store, sess.ID))
	if err != nil {
		t.Fatal(err)
	}
	if conv, err := turnConversation(ctx, store, sess.ID); err != nil || conv == nil || conv.gen != 1 {
		t.Fatalf("gen 1: %+v %v", conv, err)
	}
	// The task moves on to generation 2: generation 1's conversation is
	// closed to it.
	if _, _, err := focusStoreFor(store).Update(sess.ID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		p.Engine.Gen = 2
		return p, nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := turnConversation(ctx, store, sess.ID); err == nil {
		t.Fatal("an old generation's conversation was used")
	}
	if got := privateTitle(session.PrivateEngine, engineGenKey(2), "Ship"); got != "Engine · Ship" {
		t.Fatalf("title = %q", got)
	}
}

// A new focus chat takes the general chat default, keeps it, and runs its
// turns on it.
func TestFocusChatRunsOnItsEngine(t *testing.T) {
	cf := newFocusChatFixture(t)
	stands := map[string]*standInProvider{}
	var mu sync.Mutex
	reg, errs := llmengine.FromConfig(engineTestConfig(), llmengine.Options{
		NewClient: func(e config.ResolvedLLMEngine) (llm.Client, error) {
			mu.Lock()
			defer mu.Unlock()
			s := &standInProvider{kind: e.Kind, model: e.Model}
			stands[e.Ref] = s
			return s, nil
		},
		Installed: func(string) bool { return true },
	})
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	cf.deps.tooling.Engines = reg
	cf.d.chatTurn = focusChatTurnFor(cf.deps)
	cf.d.engineReg = reg
	cf.d.engineDefaults = focusEngineDefaults{Chat: "codex:gpt-5.5"}
	desk := newFocusDesk(t, cf.h)

	code, out, text := desk.send(t, http.MethodPost, "/v1/focus/chats", map[string]any{"cwd": cf.f.repo, "message": "what does this do?"}, nil)
	if code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, text)
	}
	id := out["session_id"].(string)
	if chat := out["chat"].(map[string]any); chat["engine"] != "codex:gpt-5.5" {
		t.Fatalf("chat = %v", chat)
	}
	cf.waitReply(t, id)
	mu.Lock()
	codex := stands["codex:gpt-5.5"]
	mu.Unlock()
	if codex == nil || len(codex.calls) != 1 || tierCalls(cf.client) != 0 {
		t.Fatalf("engine stand-ins %+v, tier client calls %d", stands, tierCalls(cf.client))
	}
	// The default changes; the chat keeps the engine it was made with.
	cf.d.engineDefaults = focusEngineDefaults{Chat: "claude:opus"}
	if got, err := chatTurnEngine(cf.f.store, id, nil, chatRequestPayload{}, ""); err != nil || got != "codex:gpt-5.5" {
		t.Fatalf("chat engine = %q %v", got, err)
	}

	for _, tc := range []struct {
		name string
		body map[string]any
		want int
	}{
		{"engine and tier", map[string]any{"cwd": cf.f.repo, "message": "hi", "engine": "claude:opus", "tier": "light"}, http.StatusBadRequest},
		{"unknown engine", map[string]any{"cwd": cf.f.repo, "message": "hi", "engine": "nope:x"}, http.StatusBadRequest},
	} {
		cf.d.tierKind = func(string) (string, error) { return "claude-code-cli", nil }
		if code, _, text := desk.send(t, http.MethodPost, "/v1/focus/chats", tc.body, nil); code != tc.want {
			t.Fatalf("%s: %d %s", tc.name, code, text)
		}
	}
	// Away from the desk, and from a phone, no engine can be chosen.
	if code, _, _ := desk.send(t, http.MethodPost, "/v1/focus/chats", map[string]any{"cwd": cf.f.repo, "message": "hi", "engine": "claude:opus"}, notDesk); code != http.StatusForbidden {
		t.Fatalf("not at the desk: %d", code)
	}
	if rec := focusRequestAs(t, cf.h, http.MethodPost, "/v1/focus/chats", `{"message":"hi","engine":"claude:opus"}`, serverauth.RoleFocus); rec.Code != http.StatusForbidden {
		t.Fatalf("phone: %d", rec.Code)
	}
	// Auto, or a tier, keeps a chat on the tiers.
	code, out, text = desk.send(t, http.MethodPost, "/v1/focus/chats", map[string]any{"cwd": cf.f.repo, "message": "hi", "engine": "auto"}, nil)
	if code != http.StatusCreated || out["chat"].(map[string]any)["engine"] != nil {
		t.Fatalf("auto: %d %s", code, text)
	}
}

func tierCalls(c *replyGateClient) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.seen)
}

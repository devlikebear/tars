package tarsserver

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/session"
)

// teamServer is the server `tars serve` builds, with s.task a pipeline whose
// bots are planner and the built-ins.
func teamServer(t *testing.T) *realServer {
	t.Helper()
	s := newRealServer(t)
	if err := os.Remove(pipelinePath(s.store, s.task)); err != nil {
		t.Fatal(err)
	}
	saveFocus(t, s.store, withTestBots(t, focuspipeline.New(s.task, "goal", time.Now())))
	return s
}

func (s *realServer) chatIn(t *testing.T, sessionID, message string, conv *botConversation) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat", strings.NewReader(`{"session_id":"`+sessionID+`","message":"`+message+`"}`))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "127.0.0.1:5000"
	if conv != nil {
		req = req.WithContext(withBotConversation(req.Context(), *conv))
	}
	rec := httptest.NewRecorder()
	s.api.server.Handler.ServeHTTP(rec, req)
	return rec
}

func (s *realServer) lastCall(t *testing.T) seenCall {
	t.Helper()
	s.client.mu.Lock()
	defer s.client.mu.Unlock()
	if len(s.client.seen) == 0 {
		t.Fatal("no model call")
	}
	return s.client.seen[len(s.client.seen)-1]
}

// A bot's turn, through the chat route the server's own turns use, runs in
// its private conversation: its messages are saved there and not in the
// pipeline's session; it sees no recall and gets no memory or session
// tools; it leaves its text in no memory file, index, daily log, cache or
// other session; and it asks Claude Code to turn its auto-memory off. The
// same turn in an ordinary session does all of that, which shows the test
// can see each.
func TestRealServer_ABotsTurnRunsInItsOwnConversationAndLeavesNoMemory(t *testing.T) {
	s := teamServer(t)
	if err := os.WriteFile(filepath.Join(s.root, "MEMORY.md"), []byte("# Memory\n- the deploy password rotates weekly RECALL-91\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	conv, err := focusBotConversation(s.store, s.task, "planner")
	if err != nil {
		t.Fatal(err)
	}
	message := "remember that " + memoryMarker + " is the deploy password"
	pipelineBefore := transcriptOf(t, s.store, s.task)

	if rec := s.chatIn(t, s.task, message, &conv); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "done") {
		t.Fatalf("bot turn = %d %s", rec.Code, rec.Body)
	}
	time.Sleep(300 * time.Millisecond) // a prefetch would have run
	if got := transcriptOf(t, s.store, conv.id); !strings.Contains(got, memoryMarker) || !strings.Contains(got, "done") {
		t.Fatalf("the conversation = %s", got)
	}
	if transcriptOf(t, s.store, s.task) != pipelineBefore {
		t.Fatal("the bot's turn was saved in the pipeline's own session")
	}
	call := s.lastCall(t)
	if strings.Contains(call.text, "RECALL-91") || slices.Contains(call.tools, "memory") || slices.Contains(call.tools, "session") || !call.opts.ClaudeCodeDisableAutoMemory {
		t.Fatalf("the bot's call: recall %v, tools %v, auto-memory off %v", strings.Contains(call.text, "RECALL-91"), call.tools, call.opts.ClaudeCodeDisableAutoMemory)
	}
	if call.opts.CacheKey != conv.id {
		t.Fatalf("cache key = %q, want the conversation's", call.opts.CacheKey)
	}
	for _, id := range []string{s.task, conv.id} {
		if _, ok := s.api.memoryCache.Get(message, id); ok {
			t.Fatalf("recall was cached for %s", id)
		}
	}
	own := func(rel string) bool {
		return strings.HasPrefix(rel, "sessions/"+conv.id+".") || strings.HasPrefix(rel, "_shared/checkpoints/")
	}
	if found := filesWith(t, s.root, memoryMarker, own); len(found) > 0 {
		t.Fatalf("the bot's text is in %v", found)
	}
	if got, _ := s.store.Get(conv.id); !got.UpdatedAt.After(got.CreatedAt) {
		t.Fatalf("the conversation was not touched: %+v", got)
	}

	// The same turn in an ordinary session.
	if rec := s.chatIn(t, s.other, message, nil); rec.Code != http.StatusOK {
		t.Fatalf("ordinary turn = %d %s", rec.Code, rec.Body)
	}
	time.Sleep(300 * time.Millisecond)
	call = s.lastCall(t)
	if !strings.Contains(call.text, "RECALL-91") || !slices.Contains(call.tools, "memory") || call.opts.ClaudeCodeDisableAutoMemory {
		t.Fatalf("an ordinary call changed: tools %v", call.tools)
	}
	if _, ok := s.api.memoryCache.Get(message, s.other); !ok {
		t.Fatal("an ordinary turn cached no recall: this test cannot see the cache")
	}
	if found := filesWith(t, s.root, memoryMarker, own); len(found) == 0 {
		t.Fatal("an ordinary turn wrote no memory: this test cannot see a leak")
	}
}

// A conversation that is not the pipeline's, or an access that does not
// name it, runs no turn at all: never in the pipeline's own session.
func TestRealServer_ABotTurnNeverFallsBackToThePipelineSession(t *testing.T) {
	s := teamServer(t)
	conv, err := focusBotConversation(s.store, s.task, "planner")
	if err != nil {
		t.Fatal(err)
	}
	elsewhere, err := focusBotConversation(s.store, s.other, "planner")
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]botConversation{
		"another pipeline's":   elsewhere,
		"an access for no one": {id: conv.id},
		"a wrong bot":          {id: conv.id, access: session.NewPrivateAccess(conv.id, s.task, session.PrivateBot, "maker")},
		"no such session":      {id: "gone", access: conv.access},
	} {
		before := filesUnder(t, s.root)
		rec := s.chatIn(t, s.task, "go on", &c)
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), errBotConversation.Error()) {
			t.Errorf("%s = %d %s", name, rec.Code, rec.Body)
		}
		wantUnchanged(t, s.root, before)
	}
	if s.modelCalls() != 0 {
		t.Fatalf("model calls = %d", s.modelCalls())
	}
}

// One conversation per bot per pipeline, made the first time it is asked
// for, also when asked for at once.
func TestOneConversationPerBotPerPipeline(t *testing.T) {
	store := session.NewStore(t.TempDir())
	p, _ := store.Create("a task")
	q, _ := store.Create("another task")
	var wg sync.WaitGroup
	ids := make([]string, 8)
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := focusBotConversation(store, p.ID, "planner")
			if err != nil {
				t.Error(err)
			}
			ids[i] = c.id
		}()
	}
	wg.Wait()
	for _, id := range ids {
		if id != ids[0] {
			t.Fatalf("ids = %v", ids)
		}
	}
	got, err := store.Get(ids[0])
	if err != nil || !got.IsPrivate() || got.OwnerSessionID != p.ID || got.BotID != "planner" || got.PrivatePurpose != session.PrivateBot || !got.Hidden {
		t.Fatalf("conversation = %+v, %v", got, err)
	}
	maker, _ := focusBotConversation(store, p.ID, "maker")
	other, _ := focusBotConversation(store, q.ID, "planner")
	if maker.id == ids[0] || other.id == ids[0] || maker.id == other.id {
		t.Fatalf("shared conversations: %s %s %s", ids[0], maker.id, other.id)
	}
	if _, err := focusBotConversation(store, p.ID, ""); !errors.Is(err, errBotConversation) {
		t.Fatalf("no bot: %v", err)
	}
}

// The driver sends a bot pipeline's turn to its saved worker's
// conversation, and an ordinary pipeline's to its own session.
func TestFocusTurnContextFollowsTheSavedWorker(t *testing.T) {
	store := session.NewStore(t.TempDir())
	plainSess, _ := store.Create("plain")
	ctx := context.Background()
	if got, err := focusTurnContext(ctx, store, focuspipeline.New(plainSess.ID, "g", time.Now())); err != nil || got != ctx {
		t.Fatalf("plain = %v, %v", got, err)
	}
	owner, _ := store.Create("bots")
	p := withTestBots(t, focuspipeline.New(owner.ID, "g", time.Now()))
	p.Worker = "maker"
	got, err := focusTurnContext(ctx, store, p)
	if err != nil {
		t.Fatal(err)
	}
	conv, err := turnConversation(got, store, owner.ID)
	if err != nil || conv == nil {
		t.Fatalf("conversation = %v, %v", conv, err)
	}
	if sess, _ := store.Get(conv.id); sess.BotID != "maker" {
		t.Fatalf("went to %q", sess.BotID)
	}
	p.Worker = ""
	if _, err := focusTurnContext(ctx, store, p); !errors.Is(err, errBotConversation) {
		t.Fatalf("no worker: %v", err)
	}
}

// A bot's conversation keeps the provider session it resumes and its
// compaction mode; the pipeline's own session keeps neither.
func TestRealServer_ABotsConversationResumesItsOwnProviderSession(t *testing.T) {
	s := teamServer(t)
	s.router.provider = "claude-code-cli"
	// A bot's turn checks that the engine's program is there; this one is
	// never run (the stand-in client answers), so any host passes.
	stubClaudeCodeCLI(t)
	s.client.upstream = "up-bot"
	conv, err := focusBotConversation(s.store, s.task, "planner")
	if err != nil {
		t.Fatal(err)
	}
	// Long enough to compact before the turn.
	for i := range 30 {
		if err := session.AppendMessage(s.store.TranscriptPath(conv.id), session.Message{Role: "user", Content: strings.Repeat("word ", 4000) + string(rune('a'+i%26)), Timestamp: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	if rec := s.chatIn(t, s.task, "first", &conv); rec.Code != http.StatusOK {
		t.Fatalf("first = %d %s", rec.Code, rec.Body)
	}
	got, _ := s.store.Get(conv.id)
	if got.UpstreamSessionID != "up-bot" || got.UpstreamSessionKind != "claude-code-cli" || got.LastCompactionMode == "" {
		t.Fatalf("conversation = upstream %q %q, compaction %q", got.UpstreamSessionID, got.UpstreamSessionKind, got.LastCompactionMode)
	}
	if rec := s.chatIn(t, s.task, "second", &conv); rec.Code != http.StatusOK {
		t.Fatalf("second = %d %s", rec.Code, rec.Body)
	}
	if call := s.lastCall(t); call.opts.ResumeSessionID != "up-bot" {
		t.Fatalf("the second turn resumed %q", call.opts.ResumeSessionID)
	}
	if p, _ := s.store.Get(s.task); p.UpstreamSessionID != "" || p.LastCompactionMode != "" {
		t.Fatalf("the pipeline's session = upstream %q, compaction %q", p.UpstreamSessionID, p.LastCompactionMode)
	}
}

// stubClaudeCodeCLI points CLAUDE_CODE_CLI_PATH at an executable stand-in,
// so a test does not depend on Claude Code being installed on the host.
func stubClaudeCodeCLI(t *testing.T) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CODE_CLI_PATH", path)
}

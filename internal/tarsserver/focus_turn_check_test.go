package tarsserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/casebridge"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/llm"
	"github.com/devlikebear/tars/internal/ops"
	"github.com/devlikebear/tars/internal/pulse"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/devlikebear/tars/internal/session"
	"github.com/rs/zerolog"
)

// secretInPipeline is in every broken file: no answer may show it.
const secretInPipeline = "SECRET-IN-THE-FILE"

// turnBreak makes a session's pipeline unreadable, or the whole sessions
// folder. fix undoes it.
type turnBreak struct {
	name string
	code string
	do   func(t *testing.T, store *session.Store, id string) (fix func())
}

func turnBreaks() []turnBreak {
	write := func(content string) func(*testing.T, *session.Store, string) func() {
		return func(t *testing.T, store *session.Store, id string) func() {
			return breakPipelineFile(t, store, id, content)
		}
	}
	return []turnBreak{
		{"bad JSON", focusPipelineUnreadable, write(`{"goal":"` + secretInPipeline)},
		{"a later tag", focusPipelineUnreadable, write(`["tars-focus-bots-9",{"goal":"` + secretInPipeline + `"},{}]`)},
		{"a link to nothing", focusPipelineUnreadable, func(t *testing.T, store *session.Store, id string) func() {
			path := pipelinePath(store, id)
			if err := os.RemoveAll(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(t.TempDir(), "gone"), path); err != nil {
				t.Skipf("no symlinks here: %v", err)
			}
			return func() { _ = os.Remove(path) }
		}},
		{"the folder is a file", focusPipelineUnknown, func(t *testing.T, store *session.Store, _ string) func() {
			return breakSessionsFolder(t, store)
		}},
	}
}

func pipelinePath(store *session.Store, id string) string {
	return filepath.Join(store.WorkspaceDir(), "sessions", id+".pipeline.json")
}

func breakPipelineFile(t *testing.T, store *session.Store, id, content string) func() {
	t.Helper()
	path := pipelinePath(store, id)
	before, readErr := os.ReadFile(path)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return func() {
		if readErr != nil {
			_ = os.Remove(path)
			return
		}
		_ = os.WriteFile(path, before, 0o600)
	}
}

func breakSessionsFolder(t *testing.T, store *session.Store) func() {
	t.Helper()
	dir := filepath.Join(store.WorkspaceDir(), "sessions")
	if err := os.Rename(dir, dir+".away"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte(secretInPipeline), 0o600); err != nil {
		t.Fatal(err)
	}
	return func() {
		_ = os.Remove(dir)
		_ = os.Rename(dir+".away", dir)
	}
}

// filesUnder is every path under root with its content: a refusal must leave
// all of it as it was.
func filesUnder(t *testing.T, root string) string {
	t.Helper()
	var out strings.Builder
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		content := ""
		if d.Type().IsRegular() {
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			content = string(raw)
		}
		fmt.Fprintf(&out, "%s %s %q\n", path, d.Type(), content)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func wantUnchanged(t *testing.T, root, before string) {
	t.Helper()
	after := filesUnder(t, root)
	if after == before {
		return
	}
	old, now := strings.Split(before, "\n"), strings.Split(after, "\n")
	for i := range max(len(old), len(now)) {
		if i >= len(old) || i >= len(now) || old[i] != now[i] {
			t.Fatalf("the refusal changed files: %d lines before, %d after, first at %d", len(old), len(now), i)
		}
	}
}

func wantTurnRefused(t *testing.T, rec *httptest.ResponseRecorder, code string) {
	t.Helper()
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	want := http.StatusServiceUnavailable
	switch code {
	case sessionPrivate, errBotPipelineSession.code, errBotPipelineTurn.code:
		want = http.StatusForbidden
	case errBotFirstTurnImages.code:
		want = http.StatusBadRequest
	}
	if rec.Code != want || body["code"] != code || len(body) != 2 {
		t.Fatalf("answer = %d %v, want %d %s", rec.Code, body, want, code)
	}
	wantPlainRefusal(t, body["error"])
}

func wantPlainRefusal(t *testing.T, text string) {
	t.Helper()
	if text == "" || strings.Contains(text, secretInPipeline) || strings.ContainsAny(text, `/\{["`) || strings.Contains(strings.ToLower(text), "delete") {
		t.Fatalf("refusal text = %q", text)
	}
}

func TestDecideTurnPipeline(t *testing.T) {
	type get struct {
		ok  bool
		err error
	}
	bad := errors.New("bad")
	for name, tc := range map[string]struct {
		gets      []get
		exists    bool
		existsErr error
		gone      bool
		ok        bool
		want      error
	}{
		"a pipeline":                       {gets: []get{{ok: true}}, ok: true},
		"no file":                          {gets: []get{{}}},
		"an id that names no file":         {gets: []get{{err: focuspipeline.ErrInvalidSessionID}}},
		"replaced while it was read":       {gets: []get{{err: bad}, {ok: true}}, ok: true},
		"removed while it was read":        {gets: []get{{err: bad}, {}}},
		"unreadable":                       {gets: []get{{err: bad}, {err: bad}}, exists: true, want: errFocusPipelineUnreadable},
		"left by a deleted session":        {gets: []get{{err: bad}, {err: bad}}, exists: true, gone: true},
		"removed after it was read":        {gets: []get{{err: bad}, {err: bad}}, want: errFocusPipelineUnknown},
		"cannot tell":                      {gets: []get{{err: bad}, {err: bad}}, existsErr: bad, want: errFocusPipelineUnknown},
		"cannot tell, and no such session": {gets: []get{{err: bad}, {err: bad}}, existsErr: bad, gone: true, want: errFocusPipelineUnknown},
		// What Windows gives for a path below a file. It must not be "none".
		"cannot tell, with not exist": {gets: []get{{err: bad}, {err: bad}}, existsErr: fs.ErrNotExist, gone: true, want: errFocusPipelineUnknown},
	} {
		n := 0
		_, ok, err := decideTurnPipeline(
			func() (focuspipeline.Pipeline, bool, error) {
				g := tc.gets[n]
				n++
				return focuspipeline.Pipeline{}, g.ok, g.err
			},
			func() (bool, error) { return tc.exists, tc.existsErr },
			func() bool { return tc.gone },
		)
		if ok != tc.ok || !errors.Is(err, tc.want) || n != len(tc.gets) {
			t.Errorf("%s: ok=%v err=%v reads=%d", name, ok, err, n)
		}
	}
}

// turnCheckFixture is a chat server over one pipeline session in a git
// repository, with everything a turn touches.
type turnCheckFixture struct {
	*worktreeFixture
	deps     chatHandlerDeps
	provider *standInProvider
	router   *turnCheckRouter
	sess     session.Session
}

// turnCheckRouter serves the stand-in for chat and compact for compaction.
type turnCheckRouter struct {
	switchRouter
	compact llm.Client
}

func (r *turnCheckRouter) ClientFor(role llm.Role) (llm.Client, llm.TierResolution, error) {
	if role == llm.RoleContextCompactor && r.compact != nil {
		return r.compact, llm.TierResolution{Provider: "anthropic"}, nil
	}
	return r.switchRouter.ClientFor(role)
}

func newTurnCheckFixture(t *testing.T) *turnCheckFixture {
	t.Helper()
	w := newWorktreeFixture(t)
	sess := w.session(t, "a task")
	if err := focusStoreFor(w.store).Save(focuspipeline.New(sess.ID, "goal", time.Now())); err != nil {
		t.Fatal(err)
	}
	provider := &standInProvider{kind: "anthropic"}
	router := &turnCheckRouter{switchRouter: switchRouter{current: provider}}
	tooling := defaultChatToolingOptions()
	tooling.Worktrees = w.c
	return &turnCheckFixture{
		worktreeFixture: w, provider: provider, router: router, sess: sess,
		deps: chatHandlerDeps{
			workspaceDir: w.store.WorkspaceDir(), store: w.store, router: router, maxIters: 2, logger: zerolog.Nop(),
			tooling: tooling, cancelRegistry: newChatCancelRegistry(), turnFeeds: newChatTurnFeeds(),
			chatActivity: newChatActivity(w.store, nil), mainSessionID: sess.ID,
		},
	}
}

func (f *turnCheckFixture) post(sessionID, message string) *httptest.ResponseRecorder {
	raw, _ := json.Marshal(map[string]string{"session_id": sessionID, "message": message})
	req := httptest.NewRequest(http.MethodPost, "/v1/chat", strings.NewReader(string(raw)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handleChatRequest(rec, req, f.deps)
	return rec
}

// wantNothingStarted checks what a turn holds in memory.
func (f *turnCheckFixture) wantNothingStarted(t *testing.T) {
	t.Helper()
	if len(f.provider.calls) != 0 {
		t.Fatalf("the model was called %d times", len(f.provider.calls))
	}
	if holder := f.c.leases.holder(f.repo); holder != "" {
		t.Fatalf("%s holds the repository", holder)
	}
	if f.deps.cancelRegistry.Running(f.sess.ID) || len(f.deps.chatActivity.snapshot().Running) != 0 || f.deps.turnFeeds.get(f.sess.ID) != nil {
		t.Fatal("a turn is still shown")
	}
}

func TestChatTurn_RefusedBeforeAnythingChanges(t *testing.T) {
	for _, b := range turnBreaks() {
		for name, send := range map[string]struct{ id, message string }{
			"a message":        {"", "hello"},
			"a slash message":  {"", "/review now"},
			"the main session": {"main", "hello"},
			"no session named": {"none", "hello"},
		} {
			t.Run(b.name+"/"+name, func(t *testing.T) {
				f := newTurnCheckFixture(t)
				fix := b.do(t, f.store, f.sess.ID)
				before := filesUnder(t, f.store.WorkspaceDir())
				id := map[string]string{"": f.sess.ID, "main": "main", "none": ""}[send.id]
				wantTurnRefused(t, f.post(id, send.message), b.code)
				wantUnchanged(t, f.store.WorkspaceDir(), before)
				f.wantNothingStarted(t)

				// Once the file or folder is back, the same message runs.
				fix()
				if rec := f.post(id, send.message); rec.Code != http.StatusOK || len(f.provider.calls) != 1 {
					t.Fatalf("after the fix: %d, %d calls", rec.Code, len(f.provider.calls))
				}
			})
		}
	}
}

// The second check, under the claim, is what stops a turn when the file
// breaks after the first: the server's own turns have only that one.
func TestServerTurn_RefusedBeforeAnythingChanges(t *testing.T) {
	for _, b := range turnBreaks() {
		if b.code == focusPipelineUnknown {
			continue // the server's own lookup of the session already fails
		}
		t.Run(b.name, func(t *testing.T) {
			f := newTurnCheckFixture(t)
			b.do(t, f.store, f.sess.ID)
			before := filesUnder(t, f.store.WorkspaceDir())
			_, err := runServerChatTurn(context.Background(), f.deps, f.sess.ID, "go on", "")
			var rejected *errChatTurnRejected
			if !errors.As(err, &rejected) || rejected.status != http.StatusServiceUnavailable || !errors.Is(err, errFocusPipelineUnreadable) {
				t.Fatalf("err = %v", err)
			}
			// A focus gate card shows this text.
			wantPlainRefusal(t, err.Error())
			wantUnchanged(t, f.store.WorkspaceDir(), before)
			f.wantNothingStarted(t)
		})
	}
}

// A request for a new session, or for a deleted one that left its file, does
// not run beside that file, so nothing stops it.
func TestChatTurn_AFileOfNoSessionStopsNothing(t *testing.T) {
	f := newTurnCheckFixture(t)
	breakPipelineFile(t, f.store, "deleted-session", "{")
	for _, id := range []string{"deleted-session", "new"} {
		if rec := f.post(id, "hello"); rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", id, rec.Code, rec.Body.String())
		}
	}
	if len(f.provider.calls) != 2 {
		t.Fatalf("%d calls", len(f.provider.calls))
	}
}

// What can be left behind when it breaks after the repository step: the
// worktree the session moved into, its branch and the lease on it. Nothing
// else: no compaction, message or other session.
func TestChatTurn_BreaksAfterTheWorktreeStep(t *testing.T) {
	for _, b := range turnBreaks() {
		t.Run(b.name, func(t *testing.T) {
			f := newTurnCheckFixture(t)
			compactor := f.needsCompaction(t, func() {})
			other := f.session(t, "holds the repository")
			_, end := f.c.beginTurn(context.Background(), other.ID, false)
			defer end()
			all, err := f.store.ListAll()
			if err != nil {
				t.Fatal(err)
			}
			fix, before := func() {}, ""
			f.c.audit = func(ops.AutomationAuditEntry) {
				fix = b.do(t, f.store, f.sess.ID)
				before = filesUnder(t, f.store.WorkspaceDir())
			}

			wantTurnRefused(t, f.post(f.sess.ID, "hello"), b.code)
			if compactor.calls != 0 || len(f.provider.calls) != 0 {
				t.Fatalf("compaction calls = %d, chat calls = %d", compactor.calls, len(f.provider.calls))
			}
			wantUnchanged(t, f.store.WorkspaceDir(), before)
			if f.deps.cancelRegistry.Running(f.sess.ID) || len(f.deps.chatActivity.snapshot().Running) != 0 {
				t.Fatal("a turn is still shown")
			}
			fix()
			now, err := f.store.ListAll()
			if err != nil || len(now) != len(all) {
				t.Fatalf("%d sessions, want %d (%v)", len(now), len(all), err)
			}
			moved, err := f.store.Get(f.sess.ID)
			if err != nil || moved.Worktree == nil {
				t.Fatalf("worktree = %+v, %v", moved.Worktree, err)
			}
			if _, err := os.Stat(moved.Worktree.Path); err != nil {
				t.Fatal(err)
			}
		})
	}
}

type breakingCompactor struct {
	calls int
	do    func()
}

func (c *breakingCompactor) Ask(context.Context, string) (string, error) { return "", nil }
func (c *breakingCompactor) Chat(context.Context, []llm.ChatMessage, llm.ChatOptions) (llm.ChatResponse, error) {
	c.calls++
	c.do()
	return llm.ChatResponse{Message: llm.ChatMessage{Role: "assistant", Content: "a summary of the conversation so far"}}, nil
}

// needsCompaction fills the session so that its next turn compacts first,
// with do run by the compaction's model call.
func (f *turnCheckFixture) needsCompaction(t *testing.T, do func()) *breakingCompactor {
	t.Helper()
	for i := range 12 {
		role := []string{"user", "assistant"}[i%2]
		if err := session.AppendMessage(f.store.TranscriptPath(f.sess.ID), session.Message{Role: role, Content: fmt.Sprintf("old %d %s", i, strings.Repeat("word ", 400)), Timestamp: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	compactor := &breakingCompactor{do: do}
	f.router.compact = compactor
	f.deps.tooling.Compaction = chatCompactionOptions{TriggerTokens: 500, KeepRecentTokens: 200, LLMMode: "auto"}
	return compactor
}

// When it breaks during compaction, the compacted transcript and what
// compaction writes to memory stay too. The message itself is not saved.
func TestChatTurn_FileBreaksDuringCompaction(t *testing.T) {
	for _, message := range []string{"the new question", "/the new question"} {
		f := newTurnCheckFixture(t)
		compactor := f.needsCompaction(t, func() { breakPipelineFile(t, f.store, f.sess.ID, "{"+secretInPipeline) })

		wantTurnRefused(t, f.post(f.sess.ID, message), focusPipelineUnreadable)
		if compactor.calls == 0 || len(f.provider.calls) != 0 {
			t.Fatalf("compaction calls = %d, chat calls = %d", compactor.calls, len(f.provider.calls))
		}
		messages, err := session.ReadMessages(f.store.TranscriptPath(f.sess.ID))
		if err != nil || len(messages) == 0 || len(messages) >= 12 {
			t.Fatalf("%d messages, %v: the transcript is not compacted", len(messages), err)
		}
		for _, m := range messages {
			if strings.Contains(m.Content, "the new question") {
				t.Fatal("the refused message was saved")
			}
		}
	}
}

// A refused message must not stop the driver's work, and cancel, stop and
// the live feed must go on working.
func TestChatTurn_RefusalLeavesTheRunningTurn(t *testing.T) {
	f := newTurnCheckFixture(t)
	d := newFocusDriver(zerolog.Nop())
	t.Cleanup(func() { d.Close(context.Background()) })
	d.bind(f.deps)
	started, stopped := make(chan struct{}), make(chan struct{})
	d.runTurn = func(ctx context.Context, _, _ string) error {
		close(started)
		<-ctx.Done()
		close(stopped)
		return ctx.Err()
	}
	f.deps.tooling.Focus = d
	d.start(f.sess.ID, focuspipeline.Action{Kind: focuspipeline.ActionSendTurn, Prompt: "work"}, "")
	<-started
	breakPipelineFile(t, f.store, f.sess.ID, "{")

	wantTurnRefused(t, f.post(f.sess.ID, "hello"), focusPipelineUnreadable)
	select {
	case <-stopped:
		t.Fatal("the refused message stopped the driver's turn")
	case <-time.After(50 * time.Millisecond):
	}

	feed, endFeed := f.deps.turnFeeds.begin(f.sess.ID)
	defer endFeed()
	if f.deps.turnFeeds.get(f.sess.ID) != feed {
		t.Fatal("the live feed is gone")
	}
	claim, release, ok := f.deps.cancelRegistry.Claim(f.sess.ID)
	if !ok {
		t.Fatal("the refused turn kept the session")
	}
	claim.setCancel(func() { go release() })
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/cancel?session_id="+f.sess.ID, nil)
	handleChatCancel(rec, req, f.deps.cancelRegistry, d, 5*time.Second)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ended":true`) {
		t.Fatalf("cancel = %d %s", rec.Code, rec.Body.String())
	}
	<-stopped
}

// The driver's own turn needs its pipeline. The file stays as it was and the
// action is not sent.
func TestFocusDriverTurn_RefusedWithoutItsPipeline(t *testing.T) {
	for name, tc := range map[string]struct {
		do   func(t *testing.T, f *turnCheckFixture)
		want error
	}{
		"unreadable": {func(t *testing.T, f *turnCheckFixture) { breakPipelineFile(t, f.store, f.sess.ID, "{") }, errFocusPipelineUnreadable},
		"gone": {func(t *testing.T, f *turnCheckFixture) {
			if err := os.Remove(pipelinePath(f.store, f.sess.ID)); err != nil {
				t.Fatal(err)
			}
		}, errFocusPipelineMissing},
	} {
		t.Run(name, func(t *testing.T) {
			f := newTurnCheckFixture(t)
			d := newFocusDriver(zerolog.Nop())
			t.Cleanup(func() { d.Close(context.Background()) })
			d.bind(f.deps)
			tc.do(t, f)
			before := filesUnder(t, f.store.WorkspaceDir())
			if err := d.runTurn(context.Background(), f.sess.ID, "go on"); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v", err)
			}
			d.turnFailed(f.sess.ID, tc.want, zerolog.Nop())
			wantUnchanged(t, f.store.WorkspaceDir(), before)
			f.wantNothingStarted(t)
		})
	}
}

// Q&A and second opinion turns run in sessions of their own, so they check
// the pipeline they work for as well.
func TestFocusExtraTurns_CheckTheirOwner(t *testing.T) {
	for name, tc := range map[string]struct {
		do   func(t *testing.T, f *turnCheckFixture, extra string)
		want error
	}{
		"the owner's file is unreadable": {func(t *testing.T, f *turnCheckFixture, _ string) { breakPipelineFile(t, f.store, f.sess.ID, "{") }, errFocusPipelineUnreadable},
		"the owner's file is gone":       {func(_ *testing.T, f *turnCheckFixture, _ string) { _ = os.Remove(pipelinePath(f.store, f.sess.ID)) }, errFocusPipelineMissing},
		"its own file is unreadable":     {func(t *testing.T, f *turnCheckFixture, extra string) { breakPipelineFile(t, f.store, extra, "{") }, errFocusPipelineUnreadable},
		"neither":                        {func(*testing.T, *turnCheckFixture, string) {}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			f := newTurnCheckFixture(t)
			d := newFocusDriver(zerolog.Nop())
			t.Cleanup(func() { d.Close(context.Background()) })
			d.bind(f.deps)
			extra, err := f.store.CreateWithOptions("extra", "worker", true)
			if err != nil {
				t.Fatal(err)
			}
			tc.do(t, f, extra.ID)
			before := filesUnder(t, f.store.WorkspaceDir())
			ctx := withFocusTurnOwner(context.Background(), f.sess.ID)
			qaErr := d.qaTurn(ctx, extra.ID, "why?", "")
			_, soErr := d.secondOpinionTurn(ctx, extra.ID, "review")
			if !errors.Is(qaErr, tc.want) || !errors.Is(soErr, tc.want) {
				t.Fatalf("Q&A = %v, second opinion = %v", qaErr, soErr)
			}
			if tc.want == nil {
				if len(f.provider.calls) != 2 {
					t.Fatalf("%d calls", len(f.provider.calls))
				}
				return
			}
			wantUnchanged(t, f.store.WorkspaceDir(), before)
			f.wantNothingStarted(t)
		})
	}
}

func TestFocusQA_NamesItsOwnerAndIsRefusedFirst(t *testing.T) {
	h, d, _, sess, _ := qaFixture(t)
	owners := make(chan string, 1)
	d.qaTurn = func(ctx context.Context, _, _, _ string) error {
		owner, _ := ctx.Value(focusTurnOwnerKey{}).(string)
		owners <- owner
		return nil
	}
	if code, _ := askQA(t, h, sess.ID, `{"card_id":"c1","question":"why?"}`); code != http.StatusAccepted {
		t.Fatalf("ask = %d", code)
	}
	if owner := <-owners; owner != sess.ID {
		t.Fatalf("owner = %q", owner)
	}

	for _, b := range turnBreaks() {
		h, d, store, sess, _ := qaFixture(t)
		d.qaTurn = func(context.Context, string, string, string) error {
			t.Error("a refused question ran")
			return nil
		}
		b.do(t, store, sess.ID)
		before := filesUnder(t, store.WorkspaceDir())
		rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+sess.ID+"/qa", `{"card_id":"c1","question":"why?"}`, false)
		wantTurnRefused(t, rec, b.code)
		wantUnchanged(t, store.WorkspaceDir(), before)
	}
}

func TestSecondOpinion_BothCallsNameTheirOwner(t *testing.T) {
	var owners []string
	so := &fakeSecondOpinion{reply: func(ctx context.Context, _ int, _ string) (string, error) {
		owner, _ := ctx.Value(focusTurnOwnerKey{}).(string)
		owners = append(owners, owner)
		return "no block in this reply", nil
	}}
	d, _, store, id, _ := testSecondOpinionDriver(t, "", so)
	result := d.secondOpinionResult(context.Background(), id, pipelineOf(t, store, id), zerolog.Nop())
	if result.Outcome != focuspipeline.SecondOpinionNoBlock || len(owners) != 2 || owners[0] != id || owners[1] != id {
		t.Fatalf("outcome = %s, owners = %v", result.Outcome, owners)
	}
}

func TestCaseBridge_RefusedBeforeItMakesASession(t *testing.T) {
	for _, b := range turnBreaks() {
		f := newCaseBridgeFixture(t)
		ran := 0
		f.bridge.runTurn = func(context.Context, string, string, string) error { ran++; return nil }
		id, _, err := f.bridge.ask("first", "", casebridge.View{}, "")
		if err != nil {
			t.Fatal(err)
		}
		waitCaseIdle(t, f.bridge)
		fix := b.do(t, f.store, id)
		before := filesUnder(t, f.store.WorkspaceDir())
		wantTurnRefused(t, caseRequest(t, f.handler, http.MethodPost, "/v1/case/ask", `{"question":"second"}`), b.code)
		wantUnchanged(t, f.store.WorkspaceDir(), before)
		if f.bridge.answer().Busy || ran != 1 {
			t.Fatalf("%s: ran %d turns", b.name, ran)
		}

		// Tomorrow CASE uses a new session, so only the folder matters.
		f.bridge.now = func() time.Time { return f.now.Add(24 * time.Hour) }
		rec := caseRequest(t, f.handler, http.MethodPost, "/v1/case/ask", `{"question":"third"}`)
		if b.code == focusPipelineUnknown {
			wantTurnRefused(t, rec, b.code)
			fix()
			continue
		}
		if rec.Code != http.StatusAccepted || strings.Contains(rec.Body.String(), id) {
			t.Fatalf("%s, the next day: %d %s", b.name, rec.Code, rec.Body.String())
		}
		waitCaseIdle(t, f.bridge)
	}
}

func TestManualCompaction_RefusedBeforeAnythingChanges(t *testing.T) {
	for _, b := range turnBreaks() {
		f := newTurnCheckFixture(t)
		for i := range 12 {
			if err := session.AppendMessage(f.store.TranscriptPath(f.sess.ID), session.Message{Role: "user", Content: fmt.Sprintf("%d %s", i, strings.Repeat("word ", 400))}); err != nil {
				t.Fatal(err)
			}
		}
		compactor := &breakingCompactor{do: func() {}}
		f.router.compact = compactor
		b.do(t, f.store, f.sess.ID)
		before := filesUnder(t, f.store.WorkspaceDir())
		for _, send := range []struct {
			h          http.Handler
			path, body string
		}{
			{newCompactAPIHandler(f.store.WorkspaceDir(), f.store, f.router, zerolog.Nop()), "/v1/compact", `{"session_id":"` + f.sess.ID + `"}`},
			{newSessionAPIHandler(f.store, zerolog.Nop()), "/v1/admin/sessions/" + f.sess.ID + "/compact", ""},
		} {
			req := httptest.NewRequest(http.MethodPost, send.path, strings.NewReader(send.body))
			req.Header.Set("Content-Type", "application/json")
			req = req.WithContext(serverauth.WithRoleContext(req.Context(), serverauth.RoleAdmin))
			rec := httptest.NewRecorder()
			send.h.ServeHTTP(rec, req)
			wantTurnRefused(t, rec, b.code)
		}
		wantUnchanged(t, f.store.WorkspaceDir(), before)
		if compactor.calls != 0 {
			t.Fatal("compaction called a model")
		}
	}
}

func TestTelegram_RefusedBeforeAnythingChanges(t *testing.T) {
	for _, b := range turnBreaks() {
		for _, scope := range []string{"main", "per-user"} {
			t.Run(b.name+"/"+scope, func(t *testing.T) {
				f := newTurnCheckFixture(t)
				pairings, err := newTelegramPairingStore(filepath.Join(t.TempDir(), "pairings.json"), time.Now)
				if err != nil {
					t.Fatal(err)
				}
				sender, media := &telegramTestSender{}, &telegramTestMediaDownloader{}
				h := newTelegramInboundHandler(f.store.WorkspaceDir(), f.store, f.provider, sender, nil, pairings, "open", zerolog.Nop())
				h.sessionScope, h.media = scope, media
				if scope == "main" {
					h.mainSessionID = f.sess.ID
				} else {
					issued, _, err := pairings.issue(telegramPairingIdentity{UserID: 11, ChatID: "101", Username: "alice"}, telegramPairingTTL)
					if err != nil {
						t.Fatal(err)
					}
					if _, err := pairings.approve(issued.Code); err != nil {
						t.Fatal(err)
					}
					if err := pairings.bindSession(11, f.sess.ID); err != nil {
						t.Fatal(err)
					}
				}
				b.do(t, f.store, f.sess.ID)
				before := filesUnder(t, f.store.WorkspaceDir())
				msg := telegramMessage{Text: "hello", Chat: telegramChat{ID: json.Number("101"), Type: "private"}, From: telegramUser{ID: json.Number("11"), Username: "alice"}}
				photo := msg
				photo.Text, photo.Caption, photo.Photo = "", "look at this", []telegramPhoto{{FileID: "p", FileSize: 10}}
				for i, m := range []telegramMessage{msg, photo} {
					h.HandleUpdate(context.Background(), telegramUpdate{UpdateID: int64(i + 1), Message: &m})
					if len(sender.sent) != i+1 {
						t.Fatalf("sent %v", sender.sent)
					}
					text := sender.sent[i].Text
					wantPlainRefusal(t, text)
					if want := map[string]string{focusPipelineUnreadable: errFocusPipelineUnreadable.text, focusPipelineUnknown: errFocusPipelineUnknown.text}[b.code]; text != want {
						t.Fatalf("told %q", text)
					}
				}
				wantUnchanged(t, f.store.WorkspaceDir(), before)
				f.wantNothingStarted(t)
				if len(media.seen) != 0 {
					t.Fatal("the attachment was downloaded")
				}
			})
		}
	}
}

// Pulse asks again on every tick. It writes one audit entry until the reason
// changes, across a restart too, sends no notice, and counts no resume.
func TestPulse_RefusalIsAuditedOnce(t *testing.T) {
	now := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	type result struct{ resumed, skipped, escalated int }
	loops := map[string]struct {
		action string
		setup  func(t *testing.T, store *session.Store, id string)
		run    func(c *sessionAutoResumeController) (result, error)
	}{
		"stalled chat": {"auto_continue_chat", func(*testing.T, *session.Store, string) {}, func(c *sessionAutoResumeController) (result, error) {
			r, err := c.AutoContinueStalledChats(context.Background())
			return result{r.Resumed, r.Skipped, r.Escalated}, err
		}},
		"failed chat": {"auto_resume_failed_chat", func(t *testing.T, store *session.Store, id string) {
			if err := session.AppendMessage(store.TranscriptPath(id), session.Message{ID: "u1", Role: "user", Content: "do it", Timestamp: now.Add(-9 * time.Minute)}); err != nil {
				t.Fatal(err)
			}
		}, func(c *sessionAutoResumeController) (result, error) {
			r, err := c.ResumeFailedChats(context.Background())
			return result{r.Resumed, r.Skipped, r.Escalated}, err
		}},
		"finished plan": {"auto_continue_goal_plan", func(t *testing.T, store *session.Store, id string) {
			if err := store.SaveTasks(id, session.SessionTasks{Plan: &session.Plan{Goal: "ship", Status: session.PlanStatusCompleted, AutoContinueEnabled: true}}); err != nil {
				t.Fatal(err)
			}
		}, func(c *sessionAutoResumeController) (result, error) {
			r, err := c.ContinueGoalPlans(context.Background())
			return result{r.Continued + r.GoalsCompleted, r.Skipped, r.Escalated}, err
		}},
	}
	for name, loop := range loops {
		t.Run(name, func(t *testing.T) {
			root, store, sess := setupStalledChatSession(t, now)
			loop.setup(t, store, sess.ID)
			at, home := now, t.TempDir()
			ran, notices := 0, 0
			var refuse error
			// Each controller has a new audit manager, as after a restart.
			tick := func(times int, want result) []ops.AutomationAuditEntry {
				t.Helper()
				manager := ops.NewManager(root, ops.Options{HomeDir: home, Now: func() time.Time { return at }})
				c := &sessionAutoResumeController{
					workspaceDir: root, store: store, manager: manager, logger: zerolog.Nop(),
					now:  func() time.Time { return at },
					emit: func(context.Context, notificationEvent) { notices++ },
					runTurn: func(context.Context, pulse.StalledChatCandidate, string) (string, error) {
						ran++
						return "done", refuse
					},
				}
				for range times {
					at = at.Add(time.Second)
					if got, err := loop.run(c); err != nil || got != want {
						t.Fatalf("tick = %+v, %v, want %+v", got, err, want)
					}
				}
				items, err := manager.ListAutomationAudit(ops.AutomationAuditListOptions{SessionID: sess.ID, Limit: 500})
				if err != nil {
					t.Fatal(err)
				}
				return items
			}
			wantAudit := func(items []ops.AutomationAuditEntry, n int, reason string) {
				t.Helper()
				if len(items) != n || items[0].Action != loop.action || items[0].Result != "refused" || items[0].Reason != reason {
					t.Fatalf("audit = %+v, want %d ending in %s", items, n, reason)
				}
			}
			skipped := result{skipped: 1}

			fix := breakPipelineFile(t, store, sess.ID, "{")
			before, _ := os.ReadFile(store.TranscriptPath(sess.ID))
			wantAudit(tick(5, skipped), 1, focusPipelineUnreadable)
			wantAudit(tick(5, skipped), 1, focusPipelineUnreadable)
			if after, _ := os.ReadFile(store.TranscriptPath(sess.ID)); string(after) != string(before) {
				t.Fatal("the transcript changed")
			}
			fix()

			// Refused only once the turn starts: the same, with its reason.
			refuse = errFocusPipelineUnknown
			wantAudit(tick(3, skipped), 2, focusPipelineUnknown)
			if notices != 0 {
				t.Fatalf("%d notices", notices)
			}

			// No refusal counted as a resume, so the first real one runs.
			refuse, ran = nil, 0
			items := tick(1, result{resumed: 1})
			if ran != 1 || items[0].Result != "success" {
				t.Fatalf("ran %d, audit %+v", ran, items[0])
			}
		})
	}
}

func TestPulseTurn_RefusedBeforeAnythingChanges(t *testing.T) {
	for _, b := range turnBreaks() {
		f := newTurnCheckFixture(t)
		b.do(t, f.store, f.sess.ID)
		before := filesUnder(t, f.store.WorkspaceDir())
		c := &sessionAutoResumeController{workspaceDir: f.store.WorkspaceDir(), store: f.store, logger: zerolog.Nop(), chatDeps: f.deps}
		_, err := c.runAutoResumeTurn(context.Background(), pulse.StalledChatCandidate{SessionID: f.sess.ID}, "go on")
		var refused *sessionTurnError
		if !errors.As(err, &refused) || refused.code != b.code {
			t.Fatalf("%s: %v", b.name, err)
		}
		wantUnchanged(t, f.store.WorkspaceDir(), before)
		f.wantNothingStarted(t)
	}
}

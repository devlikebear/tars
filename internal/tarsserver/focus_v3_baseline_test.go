package tarsserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/rs/zerolog"
)

// Focus v3 baseline (ADR focus-first-autonomy §11; §6 and C3): pins what the
// server does today, before the board's input box sends general questions
// to a focus chat with no folder. A Focus v3 change that alters this must
// say so in its pull request instead of editing the expectation.

// Two queued tasks hold both running slots and a third waits for one. A
// focus chat with no folder still starts its turn at once — a chat takes
// no slot — and a second turn on that chat while the first runs is
// refused (one turn per session), without touching the queue.
func TestBaselineFolderlessChatAnswersWhileTheQueueIsFull(t *testing.T) {
	f := newWorktreeFixture(t)
	isolateGitEnv(t)
	client := newReplyGateClient("no weather tool here")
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
	d.idlePoll = 5 * time.Millisecond
	d.sessions = f.store
	d.feeds = deps.turnFeeds
	d.activity = deps.chatActivity
	d.cancels = deps.cancelRegistry
	d.chatTurn = focusChatTurnFor(deps)
	d.maxRunning = 2
	turns := &fakeFocusTurns{t: t, store: f.store, driver: d, gate: make(chan struct{})}
	turns.reply = func(int, string) string { return "working on it" }
	turns.block = func(int) bool { return true }
	d.runTurn = turns.run
	d.verify = (&fakeVerifier{result: passAll}).verify
	h := newFocusPipelineHandler(f.store, f.c, d, zerolog.Nop())
	d.queue.tick = 10 * time.Millisecond
	d.queue.poll = 5 * time.Millisecond
	released := false
	release := func() {
		if !released {
			released = true
			close(client.release)
		}
	}
	defer release()
	defer close(turns.gate)

	a := queueStarted(t, f, d.queue)
	b := queueStarted(t, f, d.queue)
	d.start(a, sendTurn("task a"), "")
	d.start(b, sendTurn("task b"), "")
	waitFor(t, "both tasks' turns", func() bool { return len(turns.seen()) == 2 })
	c := queueStarted(t, f, d.queue)
	d.start(c, sendTurn("task c"), "")
	waitFor(t, "the third task waits for a slot", func() bool { return d.queue.slotOf(c) == focusSlotWaiting })
	if snap := queueRead(t, h); snap.Running != 2 || snap.WaitingSlot != 1 {
		t.Fatalf("queue = %+v", snap)
	}

	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/chats", `{"message":"what's the weather?"}`, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create chat = %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		SessionID string        `json:"session_id"`
		Chat      focusChatView `json:"chat"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Chat.Cwd != "" {
		t.Fatalf("chat = %+v", created.Chat)
	}
	select {
	case <-client.started:
	case <-time.After(20 * time.Second):
		t.Fatal("the chat's turn did not start while the queue was full")
	}
	if !d.cancels.Running(created.SessionID) {
		t.Fatal("the chat's turn holds no claim")
	}

	// One turn per session: a second turn on the same chat is refused.
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := d.chatTurn(ctx, created.SessionID, "and tomorrow?", true); !errors.Is(err, errChatTurnBusy) {
		t.Fatalf("second turn on the chat = %v, want errChatTurnBusy", err)
	}

	release()
	waitFor(t, "the chat's reply", func() bool { return !d.cancels.Running(created.SessionID) })
	if n := len(turns.seen()); n != 2 {
		t.Fatalf("task turns = %d: the chat moved the queue", n)
	}
	if d.queue.slotOf(c) != focusSlotWaiting || d.queue.slotOf(a) != string(focuspipeline.SlotRunning) || d.queue.slotOf(b) != string(focuspipeline.SlotRunning) {
		t.Fatalf("slots after the chat: a=%q b=%q c=%q", d.queue.slotOf(a), d.queue.slotOf(b), d.queue.slotOf(c))
	}
}

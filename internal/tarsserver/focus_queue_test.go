package tarsserver

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/rs/zerolog"
)

// queueDriver is a driver bound to the worktree fixture's store, with
// blocking fake turns and a fast queue.
func queueDriver(t *testing.T, f *worktreeFixture, capacity int) (*focusDriver, *fakeFocusTurns, http.Handler) {
	t.Helper()
	isolateGitEnv(t)
	d := newFocusDriver(zerolog.Nop())
	t.Cleanup(func() { d.Close(context.Background()) })
	d.idlePoll = 5 * time.Millisecond
	d.sessions = f.store
	d.feeds = newChatTurnFeeds()
	d.activity = newChatActivity(f.store, nil)
	d.cancels = newChatCancelRegistry()
	d.maxRunning = capacity
	turns := &fakeFocusTurns{t: t, store: f.store, driver: d, gate: make(chan struct{})}
	turns.reply = func(int, string) string { return "working on it" }
	turns.block = func(int) bool { return true }
	d.runTurn = turns.run
	d.verify = (&fakeVerifier{result: passAll}).verify
	h := newFocusPipelineHandler(f.store, f.c, d, zerolog.Nop())
	d.queue.tick = 10 * time.Millisecond
	d.queue.poll = 5 * time.Millisecond
	return d, turns, h
}

type queueAddResponse struct {
	Queued    bool           `json:"queued"`
	QueueID   string         `json:"queue_id"`
	SessionID string         `json:"session_id"`
	Entry     focusQueueItem `json:"entry"`
}

type queueSnapshot struct {
	MaxRunning  int              `json:"max_running"`
	Running     int              `json:"running"`
	WaitingSlot int              `json:"waiting_slot"`
	Entries     []focusQueueItem `json:"entries"`
}

func queueAdd(t *testing.T, h http.Handler, f *worktreeFixture, goal string) queueAddResponse {
	t.Helper()
	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/queue", `{"goal":`+jsonString(goal)+`,"cwd":`+jsonString(f.repo)+`,"isolate":true,"worktree_base":"head","start":true}`, true)
	if rec.Code != http.StatusCreated && rec.Code != http.StatusAccepted {
		t.Fatalf("queue add = %d %s", rec.Code, rec.Body.String())
	}
	var out queueAddResponse
	decodeInto(t, rec, &out)
	return out
}

func queueRead(t *testing.T, h http.Handler) queueSnapshot {
	t.Helper()
	var out queueSnapshot
	decodeInto(t, focusRequest(t, h, http.MethodGet, "/v1/focus/queue", "", false), &out)
	return out
}

func TestFocusQueueRunsAtMostTheCap(t *testing.T) {
	f := newWorktreeFixture(t)
	d, turns, h := queueDriver(t, f, 2)

	a := queueAdd(t, h, f, "first task")
	b := queueAdd(t, h, f, "second task")
	c := queueAdd(t, h, f, "third task")
	if a.Queued || b.Queued || a.SessionID == "" || b.SessionID == "" {
		t.Fatalf("the first two start at once: %+v %+v", a, b)
	}
	if !c.Queued || c.Entry.Position != 1 || c.SessionID != "" {
		t.Fatalf("the third waits: %+v", c)
	}
	waitFor(t, "two turns", func() bool { return len(turns.seen()) == 2 })
	snap := queueRead(t, h)
	if snap.MaxRunning != 2 || snap.Running != 2 || len(snap.Entries) != 1 || snap.Entries[0].ID != c.QueueID {
		t.Fatalf("snapshot = %+v", snap)
	}
	var list []focusListItem
	decodeInto(t, focusRequest(t, h, http.MethodGet, "/v1/focus/pipelines", "", false), &list)
	for _, item := range list {
		if item.Slot != string(focuspipeline.SlotRunning) {
			t.Fatalf("slot of %s = %q", item.SessionID, item.Slot)
		}
	}
	time.Sleep(50 * time.Millisecond)
	if n := len(turns.seen()); n != 2 {
		t.Fatalf("turns before a slot frees = %d", n)
	}

	// The first task is stopped: it holds no slot, and the third starts.
	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+a.SessionID+"/stop", "", true); rec.Code != http.StatusOK {
		t.Fatalf("stop = %d %s", rec.Code, rec.Body.String())
	}
	waitFor(t, "the third task's turn", func() bool { return len(turns.seen()) == 3 })
	if snap := queueRead(t, h); len(snap.Entries) != 0 {
		t.Fatalf("queue after the third started = %+v", snap)
	}
	if !d.queue.manages(a.SessionID) || d.queue.slotOf(a.SessionID) != string(focuspipeline.SlotHeld) {
		t.Fatalf("stopped task slot = %q", d.queue.slotOf(a.SessionID))
	}
	close(turns.gate)
}

func TestFocusQueueStartNowGoesPastTheCap(t *testing.T) {
	f := newWorktreeFixture(t)
	_, turns, h := queueDriver(t, f, 1)
	defer close(turns.gate)
	queueAdd(t, h, f, "first task")
	waitFor(t, "the first turn", func() bool { return len(turns.seen()) == 1 })
	c := queueAdd(t, h, f, "second task")
	if !c.Queued {
		t.Fatalf("second = %+v", c)
	}
	var started struct {
		SessionID string `json:"session_id"`
	}
	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/queue/"+c.QueueID+"/start", "", true)
	decodeInto(t, rec, &started)
	if rec.Code != http.StatusCreated || started.SessionID == "" {
		t.Fatalf("start now = %d %s", rec.Code, rec.Body.String())
	}
	waitFor(t, "the started task's turn", func() bool { return len(turns.seen()) == 2 })
	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/queue/"+c.QueueID+"/start", "", true); rec.Code != http.StatusConflict {
		t.Fatalf("start twice = %d", rec.Code)
	}
	if rec := focusRequest(t, h, http.MethodDelete, "/v1/focus/queue/"+c.QueueID, "", true); rec.Code != http.StatusConflict {
		t.Fatalf("cancel a started task = %d", rec.Code)
	}
}

// queueStarted puts a building pipeline in the queue as a started task,
// owing nothing.
func queueStarted(t *testing.T, f *worktreeFixture, q *focusQueue) string {
	t.Helper()
	sess := buildingFocusSession(t, f.store)
	if _, _, err := focusStoreFor(f.store).Update(sess.ID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		p.PendingTurn = ""
		return p, nil
	}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	q.mu.Lock()
	q.entries = append(q.entries, focusQueueEntry{ID: newFocusQueueID(), State: focusQueueStarted, SessionID: sess.ID, StartedAt: &now})
	q.mu.Unlock()
	return sess.ID
}

func TestFocusQueueRunWaitsForASlot(t *testing.T) {
	f := newWorktreeFixture(t)
	d, turns, h := queueDriver(t, f, 1)
	defer close(turns.gate)
	a := queueStarted(t, f, d.queue)
	b := queueStarted(t, f, d.queue)
	if d.queue.slotOf(a) != string(focuspipeline.SlotHeld) {
		t.Fatalf("idle task slot = %q", d.queue.slotOf(a))
	}
	d.start(a, sendTurn("go on"), "")
	waitFor(t, "the first task's turn", func() bool { return len(turns.seen()) == 1 })
	d.start(b, sendTurn("go on too"), "")
	waitFor(t, "the second task waits", func() bool { return d.queue.slotOf(b) == focusSlotWaiting })
	if snap := queueRead(t, h); snap.Running != 1 || snap.WaitingSlot != 1 {
		t.Fatalf("snapshot = %+v", snap)
	}
	time.Sleep(30 * time.Millisecond)
	if n := len(turns.seen()); n != 1 {
		t.Fatalf("a turn ran without a slot: %d", n)
	}
	// The first task's run ends: its slot goes to the waiting one.
	d.cancel(a)
	waitFor(t, "the second task's turn", func() bool { return len(turns.seen()) == 2 })
	if d.queue.slotOf(b) != string(focuspipeline.SlotRunning) {
		t.Fatalf("let-through slot = %q", d.queue.slotOf(b))
	}
	// A run cancelled while it waits gives nothing up and leaves.
	c := queueStarted(t, f, d.queue)
	d.start(c, sendTurn("third"), "")
	waitFor(t, "the third task waits", func() bool { return d.queue.slotOf(c) == focusSlotWaiting })
	d.cancel(c)
	waitFor(t, "the third task's run ends", func() bool { return d.queue.slotOf(c) != focusSlotWaiting })
}

// sawTurn reports whether a turn carrying prompt has started.
func sawTurn(turns *fakeFocusTurns, prompt string) bool {
	return slices.ContainsFunc(turns.seen(), func(p string) bool { return strings.Contains(p, prompt) })
}

// queueAtPRStage moves a started task's pipeline to its pr stage, owing
// nothing: what is left is the short turn that pushes and opens the PR.
func queueAtPRStage(t *testing.T, f *worktreeFixture, sessionID string) {
	t.Helper()
	if _, _, err := focusStoreFor(f.store).Update(sessionID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		for i := range p.Stages {
			switch p.Stages[i].ID {
			case focuspipeline.StagePR:
				p.Stages[i].Status = focuspipeline.StatusActive
			case focuspipeline.StagePlan, focuspipeline.StageBuild, focuspipeline.StageReview:
				p.Stages[i].Status = focuspipeline.StatusDone
			}
		}
		p.Current = focuspipeline.StagePR
		p.PendingTurn = ""
		return p, nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestFocusQueueFinishingTurnSkipsTheSlotWait(t *testing.T) {
	f := newWorktreeFixture(t)
	d, turns, _ := queueDriver(t, f, 1)
	defer close(turns.gate)
	logs := &syncBuffer{}
	d.logger = zerolog.New(logs)
	a := queueStarted(t, f, d.queue)
	b := queueStarted(t, f, d.queue)
	c := queueStarted(t, f, d.queue)

	// A is busy in a long build turn and holds the only slot.
	d.start(a, sendTurn("build"), "")
	waitFor(t, "the building task's turn", func() bool { return len(turns.seen()) == 1 })

	// C's build turn still waits for a slot.
	d.start(c, sendTurn("build too"), "")
	waitFor(t, "the second building task waits", func() bool { return d.queue.slotOf(c) == focusSlotWaiting })

	// B's PR turn starts at once.
	queueAtPRStage(t, f, b)
	d.start(b, sendTurn("push and open the PR"), "")
	waitFor(t, "the PR turn", func() bool { return sawTurn(turns, "push and open the PR") })
	if d.queue.slotOf(c) != focusSlotWaiting {
		t.Fatalf("building task slot = %q", d.queue.slotOf(c))
	}
	if sawTurn(turns, "build too") {
		t.Fatal("a build turn ran without a slot")
	}
	out := logs.String()
	if !strings.Contains(out, "a turn skips the running-slot wait") || !strings.Contains(out, `"reason":"finishing_stage"`) || !strings.Contains(out, `"stage":"pr"`) {
		t.Fatalf("log = %s", out)
	}
	d.cancel(b)
	d.cancel(c)
}

func TestFocusQueuePersonAnswerLetsOneTurnThrough(t *testing.T) {
	f := newWorktreeFixture(t)
	d, turns, _ := queueDriver(t, f, 1)
	defer close(turns.gate)
	turns.block = func(n int) bool { return n == 1 }
	logs := &syncBuffer{}
	d.logger = zerolog.New(logs)
	a := queueStarted(t, f, d.queue)
	b := queueStarted(t, f, d.queue)
	d.start(a, sendTurn("build"), "")
	waitFor(t, "the building task's turn", func() bool { return len(turns.seen()) == 1 })

	// Goal mode's answer is no person's: its turn waits.
	d.startAnswered(b, sendTurn("goal answered"), "", focuspipeline.AnswerGoal)
	waitFor(t, "goal mode's turn waits", func() bool { return d.queue.slotOf(b) == focusSlotWaiting })
	d.cancel(b)

	// A person's answer lets the first turn through; what the run does
	// after it in the build stage waits for a slot again.
	d.startAnswered(b, sendTurn("person answered"), "", focuspipeline.AnswerDesk)
	d.start(b, sendTurn("build more"), "")
	waitFor(t, "the answered turn", func() bool { return sawTurn(turns, "person answered") })
	waitFor(t, "the next build step waits", func() bool { return d.queue.slotOf(b) == focusSlotWaiting })
	if sawTurn(turns, "build more") || sawTurn(turns, "goal answered") {
		t.Fatalf("a build turn ran without a slot: %v", turns.seen())
	}
	if out := logs.String(); !strings.Contains(out, `"reason":"person_answered"`) {
		t.Fatalf("log = %s", out)
	}
	d.cancel(b)
}

func TestFocusQueueKeepsItsOrderAcrossARestart(t *testing.T) {
	f := newWorktreeFixture(t)
	d, turns, h := queueDriver(t, f, 1)
	defer close(turns.gate)
	queueAdd(t, h, f, "running")
	b := queueAdd(t, h, f, "second")
	c := queueAdd(t, h, f, "third")
	// Third first.
	if rec := focusRequest(t, h, http.MethodPatch, "/v1/focus/queue/"+c.QueueID, `{"position":1}`, true); rec.Code != http.StatusOK {
		t.Fatalf("move = %d %s", rec.Code, rec.Body.String())
	}
	snap := queueRead(t, h)
	if len(snap.Entries) != 2 || snap.Entries[0].ID != c.QueueID || snap.Entries[0].Position != 1 || snap.Entries[1].ID != b.QueueID {
		t.Fatalf("after move = %+v", snap)
	}
	if _, err := os.Stat(filepath.Join(f.store.WorkspaceDir(), "_shared", focusQueueFileName)); err != nil {
		t.Fatal(err)
	}
	again := newFocusQueue(d.queue.api, d, f.store.WorkspaceDir(), 1, zerolog.Nop())
	if ids := again.queuedIDs(); len(ids) != 2 || ids[0] != c.QueueID || ids[1] != b.QueueID {
		t.Fatalf("reloaded = %v", ids)
	}
	if len(again.startedSessions()) != 1 {
		t.Fatalf("started after reload = %v", again.startedSessions())
	}

	// Cancel the second; a started task is not cancelled here.
	if rec := focusRequest(t, h, http.MethodDelete, "/v1/focus/queue/"+b.QueueID, "", true); rec.Code != http.StatusOK {
		t.Fatalf("cancel = %d", rec.Code)
	}
	if rec := focusRequest(t, h, http.MethodDelete, "/v1/focus/queue/"+b.QueueID, "", true); rec.Code != http.StatusNotFound {
		t.Fatalf("cancel twice = %d", rec.Code)
	}
	if rec := focusRequest(t, h, http.MethodPatch, "/v1/focus/queue/nope", `{"position":1}`, true); rec.Code != http.StatusNotFound {
		t.Fatalf("move unknown = %d", rec.Code)
	}
}

func TestFocusQueueRefusals(t *testing.T) {
	f := newWorktreeFixture(t)
	_, turns, h := queueDriver(t, f, 2)
	defer close(turns.gate)
	cwd := jsonString(f.repo)
	cases := []struct {
		body  string
		admin bool
		want  int
	}{
		{`{"goal":"g","cwd":` + cwd + `}`, false, http.StatusForbidden},
		{`{"goal":" ","cwd":` + cwd + `}`, true, http.StatusBadRequest},
		{`{"goal":"g","cwd":` + cwd + `,"kind":"release"}`, true, http.StatusBadRequest},
		{`{"goal":"g","cwd":` + cwd + `,"critical_stops":true}`, true, http.StatusBadRequest},
		{`{"goal":"g","cwd":` + cwd + `,"template":"nope"}`, true, http.StatusBadRequest},
		{`{"goal":"g","cwd":` + cwd + `,"worktree_base":"x"}`, true, http.StatusBadRequest},
		{`{"goal":"g","cwd":` + jsonString(filepath.Join(f.repo, "missing")) + `}`, true, http.StatusNotFound},
	}
	for _, tc := range cases {
		if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/queue", tc.body, tc.admin); rec.Code != tc.want {
			t.Errorf("%s = %d, want %d (%s)", tc.body, rec.Code, tc.want, rec.Body.String())
		}
	}
	for _, path := range []string{"/v1/focus/queue/x/start"} {
		if rec := focusRequest(t, h, http.MethodPost, path, "", false); rec.Code != http.StatusForbidden {
			t.Errorf("%s as user = %d", path, rec.Code)
		}
	}
	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/queue/x/start", "", true); rec.Code != http.StatusNotFound {
		t.Errorf("start unknown = %d", rec.Code)
	}
	if snap := queueRead(t, h); len(snap.Entries) != 0 {
		t.Fatalf("refused tasks stayed: %+v", snap)
	}
}

// A task created without the queue is never held for a slot or shown one.
func TestFocusQueueLeavesOtherTasksAlone(t *testing.T) {
	f := newWorktreeFixture(t)
	d, turns, h := queueDriver(t, f, 1)
	defer close(turns.gate)
	queueAdd(t, h, f, "queued")
	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":"direct","cwd":`+jsonString(f.repo)+`,"isolate":true,"worktree_base":"head","start":true}`, true)
	var created struct {
		SessionID string `json:"session_id"`
	}
	decodeInto(t, rec, &created)
	if rec.Code != http.StatusCreated {
		t.Fatalf("direct = %d %s", rec.Code, rec.Body.String())
	}
	waitFor(t, "both turns", func() bool { return len(turns.seen()) == 2 })
	if d.queue.manages(created.SessionID) {
		t.Fatal("a direct task is in the queue")
	}
	var list []focusListItem
	decodeInto(t, focusRequest(t, h, http.MethodGet, "/v1/focus/pipelines", "", false), &list)
	for _, item := range list {
		if item.SessionID == created.SessionID && item.Slot != "" {
			t.Fatalf("direct task slot = %q", item.Slot)
		}
	}
}

func TestFocusQueueUnavailableWithoutDriver(t *testing.T) {
	f := newWorktreeFixture(t)
	h := newFocusPipelineHandler(f.store, f.c, nil, zerolog.Nop())
	if rec := focusRequest(t, h, http.MethodGet, "/v1/focus/queue", "", false); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("queue without a driver = %d", rec.Code)
	}
	var nilQueue *focusQueue
	if nilQueue.manages("x") || !nilQueue.take(context.Background(), "x") {
		t.Fatal("a nil queue holds runs")
	}
	nilQueue.give("x")
	nilQueue.wake()
}

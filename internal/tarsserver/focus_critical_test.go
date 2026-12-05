package tarsserver

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/ops"
	"github.com/devlikebear/tars/internal/session"
	"github.com/rs/zerolog"
)

// startCriticalGoal starts goal mode on a pipeline that opted in to
// critical stops.
func startCriticalGoal(t *testing.T, d *focusDriver, store *session.Store, id string, maxPushes int) {
	t.Helper()
	p, _, err := focusStoreFor(store).Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		p.CriticalStops = true
		return focuspipeline.StartGoal(p, maxPushes, time.Now()), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	d.goalStarted(id, p)
}

// failUntil is a verifier whose checks fail until pass is set.
type failUntil struct {
	mu   sync.Mutex
	pass bool
}

func (f *failUntil) set() {
	f.mu.Lock()
	f.pass = true
	f.mu.Unlock()
}

func (f *failUntil) result(_ int, command string) focuspipeline.VerificationResult {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.pass {
		return focuspipeline.VerificationResult{Command: command, Passed: true}
	}
	return focuspipeline.VerificationResult{Command: command, ExitCode: 1, Excerpt: "boom"}
}

func heldPipeline(t *testing.T, store *session.Store, id string) focuspipeline.Pipeline {
	t.Helper()
	waitFor(t, "goal mode to hold", func() bool { return pipelineOf(t, store, id).GoalHeld() })
	return pipelineOf(t, store, id)
}

// The budget spent on a pipeline with critical stops: goal mode holds
// instead of ending, and one answer lets it finish.
func TestFocusGoalHoldsAtACriticalStopAndGoesOn(t *testing.T) {
	checks := &failUntil{}
	d, _, store, id := goalDriver(t, stageReply, &fakeVerifier{result: checks.result})
	h := newFocusPipelineHandler(store, nil, d, zerolog.Nop())
	startCriticalGoal(t, d, store, id, 2)

	p := heldPipeline(t, store, id)
	waitDriverIdle(t, d, id)
	c := p.Critical
	if c.Kind != focuspipeline.CriticalRepetition || c.Reason != focuspipeline.GoalEndExhausted || c.Command != "make test" || c.ExitCode != 1 || c.Count != 2 {
		t.Fatalf("critical = %+v", c)
	}
	if !p.GoalActive() || p.GoalMode.EndReason != "" || p.OpenGate != focuspipeline.GateBlocked {
		t.Fatalf("goal = %+v gate = %q", p.GoalMode, p.OpenGate)
	}
	if sess, _ := store.Get(id); sess.PermissionMode != chatPermissionModeAuto {
		t.Fatalf("permission mode while held = %q", sess.PermissionMode)
	}
	var list []focusListItem
	decodeInto(t, focusRequest(t, h, http.MethodGet, "/v1/focus/pipelines", "", false), &list)
	if len(list) != 1 || list[0].Critical == nil || list[0].Critical.Kind != focuspipeline.CriticalRepetition {
		t.Fatalf("list = %+v", list)
	}

	path := "/v1/focus/pipelines/" + id + "/critical"
	if rec := focusRequest(t, h, http.MethodPost, path, `{"action":"approve"}`, false); rec.Code != http.StatusBadRequest {
		t.Fatalf("an answer the stop does not take = %d %s", rec.Code, rec.Body.String())
	}
	if rec := focusRequest(t, h, http.MethodPost, path, `{"action":"instruct"}`, false); rec.Code != http.StatusBadRequest {
		t.Fatalf("instruct without words = %d", rec.Code)
	}

	checks.set()
	rec := focusRequest(t, h, http.MethodPost, path, `{"action":"instruct","note":"the cookie is named auth_v2"}`, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("answer = %d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Pipeline   focuspipeline.Pipeline `json:"pipeline"`
		NextPrompt string                 `json:"next_prompt"`
	}
	decodeInto(t, rec, &resp)
	if resp.Pipeline.Critical != nil || resp.Pipeline.GoalMode.Held || resp.Pipeline.GoalMode.Pushes != 0 || resp.NextPrompt != "the cookie is named auth_v2" {
		t.Fatalf("after the answer: goal=%+v critical=%+v next=%q", resp.Pipeline.GoalMode, resp.Pipeline.Critical, resp.NextPrompt)
	}
	waitFor(t, "the pipeline to finish", func() bool { return focuspipeline.Finished(pipelineOf(t, store, id)) })
	waitFor(t, "goal mode to end", func() bool { return !pipelineOf(t, store, id).GoalActive() })
	p = pipelineOf(t, store, id)
	if p.GoalMode.EndReason != focuspipeline.GoalEndFinished || p.Critical != nil {
		t.Fatalf("goal = %+v critical = %+v", p.GoalMode, p.Critical)
	}
	if rec := focusRequest(t, h, http.MethodPost, path, `{"action":"retry"}`, false); rec.Code != http.StatusConflict {
		t.Fatalf("answer with nothing held = %d", rec.Code)
	}
}

// Answering the gate itself, as before, releases the stop too.
func TestFocusCriticalStopReleasedByTheGate(t *testing.T) {
	checks := &failUntil{}
	d, _, store, id := goalDriver(t, stageReply, &fakeVerifier{result: checks.result})
	h := newFocusPipelineHandler(store, nil, d, zerolog.Nop())
	startCriticalGoal(t, d, store, id, 1)
	heldPipeline(t, store, id)
	waitDriverIdle(t, d, id)

	checks.set()
	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+id+"/gates/blocked", `{"action":"retry"}`, false); rec.Code != http.StatusOK {
		t.Fatalf("gate retry = %d %s", rec.Code, rec.Body.String())
	}
	waitFor(t, "the pipeline to finish", func() bool { return focuspipeline.Finished(pipelineOf(t, store, id)) })
	waitFor(t, "goal mode to end", func() bool { return !pipelineOf(t, store, id).GoalActive() })
	if p := pipelineOf(t, store, id); p.Critical != nil || p.GoalMode.EndReason != focuspipeline.GoalEndFinished {
		t.Fatalf("goal = %+v critical = %+v", p.GoalMode, p.Critical)
	}
}

func TestFocusCriticalStopAnsweredWithStop(t *testing.T) {
	verifier := &fakeVerifier{result: func(_ int, command string) focuspipeline.VerificationResult {
		return focuspipeline.VerificationResult{Command: command, ExitCode: 1, Excerpt: "boom"}
	}}
	d, _, store, id := goalDriver(t, stageReply, verifier)
	var mu sync.Mutex
	var titles []string
	d.notify = func(_ context.Context, e notificationEvent) {
		mu.Lock()
		titles = append(titles, e.Title)
		mu.Unlock()
	}
	h := newFocusPipelineHandler(store, nil, d, zerolog.Nop())
	startCriticalGoal(t, d, store, id, 1)
	heldPipeline(t, store, id)
	waitDriverIdle(t, d, id)

	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+id+"/critical", `{"action":"stop"}`, false); rec.Code != http.StatusOK {
		t.Fatalf("stop = %d %s", rec.Code, rec.Body.String())
	}
	waitFor(t, "goal mode to end", func() bool { return !pipelineOf(t, store, id).GoalActive() })
	p := pipelineOf(t, store, id)
	if p.GoalMode.EndReason != focuspipeline.GoalEndStopped || p.Critical != nil || p.Active() || p.OpenGate != focuspipeline.GateNone {
		t.Fatalf("goal = %+v critical = %+v gate = %q", p.GoalMode, p.Critical, p.OpenGate)
	}
	if sess, _ := store.Get(id); sess.PermissionMode != "" {
		t.Fatalf("permission mode after the stop = %q", sess.PermissionMode)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, title := range titles {
		if title == "Goal mode stopped" {
			t.Fatalf("a person's stop was announced: %v", titles)
		}
	}
}

func TestFocusCreateRefusesCriticalStopsWithoutGoalMode(t *testing.T) {
	d, _, store, _ := goalDriver(t, stageReply, &fakeVerifier{result: passAll})
	h := newFocusPipelineHandler(store, nil, d, zerolog.Nop())
	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":"g","cwd":"`+t.TempDir()+`","critical_stops":true}`, true)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
}

// criticalAlerts records what a driver sent about critical stops.
type criticalAlerts struct {
	mu       sync.Mutex
	desk     []notificationEvent
	telegram []string
	fail     error
}

func (a *criticalAlerts) attach(d *focusDriver) {
	d.notify = func(_ context.Context, e notificationEvent) {
		a.mu.Lock()
		a.desk = append(a.desk, e)
		a.mu.Unlock()
	}
	d.criticalTelegram = func(_ context.Context, _ string, text string) error {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.fail != nil {
			return a.fail
		}
		a.telegram = append(a.telegram, text)
		return nil
	}
}

func (a *criticalAlerts) counts() (int, int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.desk), len(a.telegram)
}

// A critical stop is announced once, with its three lines, on the desk and
// on Telegram, and nothing else is announced for it.
func TestFocusCriticalStopIsAnnouncedOnceInThreeLines(t *testing.T) {
	verifier := &fakeVerifier{result: func(_ int, command string) focuspipeline.VerificationResult {
		return focuspipeline.VerificationResult{Command: command, ExitCode: 1, Excerpt: "boom"}
	}}
	d, _, store, id := goalDriver(t, stageReply, verifier)
	alerts := &criticalAlerts{}
	alerts.attach(d)
	h := newFocusPipelineHandler(store, nil, d, zerolog.Nop())
	startCriticalGoal(t, d, store, id, 1)
	heldPipeline(t, store, id)
	waitFor(t, "the alert", func() bool { return pipelineOf(t, store, id).Critical.NotifiedAt != nil })
	waitDriverIdle(t, d, id)
	// Many ticks later it has still gone out once.
	time.Sleep(20 * d.goalTick)
	if desk, telegram := alerts.counts(); desk != 1 || telegram != 1 {
		t.Fatalf("alerts: desk %d, telegram %d", desk, telegram)
	}
	alerts.mu.Lock()
	evt, text := alerts.desk[0], alerts.telegram[0]
	alerts.mu.Unlock()
	lines := strings.Split(text, "\n")
	if len(lines) != 3 || lines[0] != "Stopped: focus" || lines[1] != "The same check keeps failing: make test (exit 1), 1 retry" || lines[2] != "Send instructions · Try again · Stop" {
		t.Fatalf("telegram = %q", text)
	}
	if evt.Title != lines[0] || evt.Message != lines[1]+"\n"+lines[2] || evt.Severity != "warning" || evt.SessionID != id || evt.OpenPath != "/console/focus/"+id {
		t.Fatalf("desk = %+v", evt)
	}

	// Answered and stopped on again: that is a new stop, announced again.
	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+id+"/critical", `{"action":"retry"}`, false); rec.Code != http.StatusOK {
		t.Fatalf("answer = %d %s", rec.Code, rec.Body.String())
	}
	waitFor(t, "the second alert", func() bool {
		desk, telegram := alerts.counts()
		return desk == 2 && telegram == 2
	})
}

// Telegram being off or failing does not hold the desk notification back,
// and the stop is still marked: it is not retried every tick.
func TestFocusCriticalStopAlertSurvivesAFailedSend(t *testing.T) {
	verifier := &fakeVerifier{result: func(_ int, command string) focuspipeline.VerificationResult {
		return focuspipeline.VerificationResult{Command: command, ExitCode: 1, Excerpt: "boom"}
	}}
	d, _, store, id := goalDriver(t, stageReply, verifier)
	alerts := &criticalAlerts{fail: errFocusAlertNoChat}
	alerts.attach(d)
	startCriticalGoal(t, d, store, id, 1)
	heldPipeline(t, store, id)
	waitFor(t, "the alert", func() bool { return pipelineOf(t, store, id).Critical.NotifiedAt != nil })
	time.Sleep(20 * d.goalTick)
	if desk, telegram := alerts.counts(); desk != 1 || telegram != 0 {
		t.Fatalf("alerts: desk %d, telegram %d", desk, telegram)
	}
	for err, want := range map[error]string{errFocusAlertNoTelegram: "telegram_off", errFocusAlertNoChat: "no_single_chat", context.Canceled: "send_failed"} {
		if got := focusCriticalSendReason(err); got != want {
			t.Errorf("reason for %v = %q", err, got)
		}
	}
}

// The Telegram message goes out with no phone paired, with the pipeline's
// link; with the channel off there is nothing to send through.
func TestFocusAlertsSendACriticalStopWithoutAPhone(t *testing.T) {
	f := newAlertFixture(t)
	f.paired = false
	if err := f.alerts.critical(context.Background(), "s1", "Stopped: x\nwhy\nStop"); err != nil {
		t.Fatal(err)
	}
	if len(f.sent) != 1 || f.sent[0] != "TARS\nStopped: x\nwhy\nStop\nhttps://mac-mini.tail1.ts.net/console/focus/s1" {
		t.Fatalf("sent = %q", f.sent)
	}
	f.alerts.baseURL = nil
	_ = f.alerts.critical(context.Background(), "s1", "a\nb\nc")
	if f.sent[1] != "TARS\na\nb\nc" {
		t.Fatalf("without an address = %q", f.sent[1])
	}
	f.alerts.send = nil
	if err := f.alerts.critical(context.Background(), "s1", "x"); err != errFocusAlertNoTelegram {
		t.Fatalf("channel off = %v", err)
	}
	var none *focusMobileAlerts
	if err := none.critical(context.Background(), "s1", "x"); err != errFocusAlertNoTelegram {
		t.Fatalf("nil alerts = %v", err)
	}
}

// A turn refused by a subscription's usage limit: with critical stops goal
// mode waits for the limit to lift and goes on by itself, the budget
// untouched; it does not end and nobody is called.
func TestFocusGoalWaitsOutTheUsageLimitAndFinishes(t *testing.T) {
	d, turns, store, id := goalDriver(t, stageReply, &fakeVerifier{result: passAll})
	alerts := &criticalAlerts{}
	alerts.attach(d)
	turns.fail = func(n int) error {
		if n == 2 {
			return errors.New("claude-code-cli request: You've hit your session limit · resets 2:40pm (UTC)")
		}
		return nil
	}
	// A clock that starts hours before the limit lifts and moves a minute a
	// reading: the wait is always seen, whatever the time of day.
	var minutes atomic.Int64
	base := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	d.now = func() time.Time { return base.Add(time.Duration(minutes.Add(1)) * time.Minute) }
	var waited atomic.Bool
	d.audit = func(e ops.AutomationAuditEntry) {
		if e.Result == "waiting" {
			waited.Store(true)
		}
	}
	startCriticalGoal(t, d, store, id, 0)

	waitFor(t, "the pipeline to finish", func() bool { return focuspipeline.Finished(pipelineOf(t, store, id)) })
	waitFor(t, "goal mode to end", func() bool { return !pipelineOf(t, store, id).GoalActive() })
	p := pipelineOf(t, store, id)
	if p.GoalMode.EndReason != focuspipeline.GoalEndFinished || p.GoalMode.Pushes != 0 || p.GoalMode.ResumeAt != nil || p.Critical != nil {
		t.Fatalf("goal = %+v critical = %+v", p.GoalMode, p.Critical)
	}
	if !waited.Load() {
		t.Fatal("the wait was not recorded")
	}
	if n := len(turns.seen()); n != 3 {
		t.Fatalf("turns sent = %d (%q)", n, turns.seen())
	}
	alerts.mu.Lock()
	defer alerts.mu.Unlock()
	for _, e := range alerts.desk {
		if e.Title != "Goal reached" {
			t.Fatalf("announced %q for a usage limit", e.Title)
		}
	}
	if len(alerts.telegram) != 0 {
		t.Fatalf("telegram = %q", alerts.telegram)
	}
}

// A pull request with no checks at all: goal mode holds at the merge gate,
// and the stop's "approve" merges it.
func TestFocusGoalAsksOnceBeforeMergingAnUncheckedPR(t *testing.T) {
	var merged atomic.Bool
	d, store, id, _, _ := testPRDriver(t, func(int) focuspipeline.PRProbe {
		if merged.Load() {
			pr := foundPR(focuspipeline.PRStateMerged)
			pr.MergeOID = "m1"
			return pr
		}
		return foundPR(focuspipeline.PRStateOpen)
	})
	d.goalTick = 5 * time.Millisecond
	var hours atomic.Int64
	d.now = func() time.Time { return time.Now().Add(time.Duration(hours.Add(1)) * time.Hour) }
	alerts := &criticalAlerts{}
	alerts.attach(d)
	h := newFocusPipelineHandler(store, nil, d, zerolog.Nop())
	startCriticalGoal(t, d, store, id, 0)
	d.watchPR(id)

	p := heldPipeline(t, store, id)
	c := p.Critical
	if c.Kind != focuspipeline.CriticalUncheckedMerge || p.OpenGate != focuspipeline.GateMerge || c.PR != 7 || c.Text == nil || c.Text.EN.Buttons() != "Merge · Stop" {
		t.Fatalf("critical = %+v gate = %q", c, p.OpenGate)
	}
	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+id+"/critical", `{"action":"approve"}`, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("approve = %d %s", rec.Code, rec.Body.String())
	}
	merged.Store(true) // the merge turn ran
	waitFor(t, "the pipeline to finish", func() bool { return focuspipeline.Finished(pipelineOf(t, store, id)) })
	p = pipelineOf(t, store, id)
	gate := focuspipeline.Card{}
	for _, card := range p.Cards {
		if card.ID == c.CardID {
			gate = card
		}
	}
	if gate.DecidedBy != focuspipeline.AnswerDesk || p.Critical != nil {
		t.Fatalf("merge gate decided by %q, critical = %+v", gate.DecidedBy, p.Critical)
	}
}

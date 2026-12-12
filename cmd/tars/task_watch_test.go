package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
)

var updateTaskWatchGolden = flag.Bool("update-task-watch", false, "rewrite testdata/task_watch.golden")

var watchNow = time.Date(2026, 12, 6, 7, 0, 0, 0, time.UTC)

// watchPipeline is a dev pipeline whose current stage has status; the
// stages before it are done.
func watchPipeline(id string, current focuspipeline.StageID, status focuspipeline.StageStatus) focuspipeline.Pipeline {
	p := focuspipeline.New(id, "goal of "+id, watchNow)
	p.Current = current
	reached := false
	for i := range p.Stages {
		switch {
		case p.Stages[i].ID == current:
			p.Stages[i].Status = status
			reached = true
		case !reached:
			p.Stages[i].Status = focuspipeline.StatusDone
		default:
			p.Stages[i].Status = focuspipeline.StatusPending
		}
	}
	return p
}

// watchStates are the golden file's pipelines, in list order.
func watchStates() []focuspipeline.Pipeline {
	planning := watchPipeline("planning", focuspipeline.StagePlan, focuspipeline.StatusActive)
	planning.GoalMode = &focuspipeline.GoalMode{Enabled: true, MaxPushes: 20}

	held := watchPipeline("held", focuspipeline.StagePRReview, focuspipeline.StatusBlocked)
	held.OpenGate = focuspipeline.GateBlocked
	held.GoalMode = &focuspipeline.GoalMode{Enabled: true, MaxPushes: 20, Held: true}
	held.Critical = &focuspipeline.Critical{Kind: "repetition", Reason: "exhausted", Actions: []string{"instruct", "retry", "stop"}}
	held.PR = &focuspipeline.PRInfo{Number: 42, State: focuspipeline.PRStateOpen, Checks: []focuspipeline.PRCheck{
		{Name: "lint", State: focuspipeline.CheckFail},
		{Name: "test", State: focuspipeline.CheckFail},
		{Name: "build", State: focuspipeline.CheckPending},
		{Name: "CodeQL / Analyze (go)", State: focuspipeline.CheckPending},
		{Name: "format", State: focuspipeline.CheckPass},
		{Name: "docs", State: focuspipeline.CheckSkipped},
	}}

	gate := watchPipeline("gate", focuspipeline.StageMerge, focuspipeline.StatusBlocked)
	gate.OpenGate = focuspipeline.GateMerge
	gate.GoalAfterPlan = true
	gate.PR = &focuspipeline.PRInfo{Number: 7, State: focuspipeline.PRStateOpen, NoCI: true}

	stopped := watchPipeline("stopped", focuspipeline.StageBuild, focuspipeline.StatusBlocked)
	stopped.GoalMode = &focuspipeline.GoalMode{Enabled: false, EndReason: "stopped"}
	stopped.PR = &focuspipeline.PRInfo{Number: 9, State: focuspipeline.PRStateOpen}

	merged := watchPipeline("merged", focuspipeline.StageMerge, focuspipeline.StatusDone)
	finished := watchNow.Add(time.Hour)
	merged.FinishedAt = &finished
	merged.PR = &focuspipeline.PRInfo{Number: 5, State: focuspipeline.PRStateMerged, Checks: []focuspipeline.PRCheck{
		{Name: "test", State: focuspipeline.CheckPass},
	}}
	return []focuspipeline.Pipeline{planning, held, gate, stopped, merged}
}

// watchAPI answers the list and each pipeline from its pipelines; it is
// safe to change while a watch reads it.
type watchAPI struct {
	mu        sync.Mutex
	pipelines []focuspipeline.Pipeline
	broken    map[string]bool
	listErr   error
	reads     int
}

func (a *watchAPI) set(ps []focuspipeline.Pipeline) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.pipelines = ps
}

func (a *watchAPI) readCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.reads
}

func (a *watchAPI) Do(_ context.Context, method, path string, _ any, out any) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if method != http.MethodGet {
		return errors.New("unexpected " + method)
	}
	var v any
	if path == "/v1/focus/pipelines" {
		a.reads++
		if a.listErr != nil {
			return a.listErr
		}
		items := []map[string]any{}
		for _, p := range a.pipelines {
			item := map[string]any{"session_id": p.SessionID, "title": "Task " + p.SessionID, "current": p.Current,
				"open_gate": p.OpenGate, "goal_mode": p.GoalActive(), "phase": taskPhase(p)}
			if p.GoalHeld() {
				item["critical"] = p.Critical
			}
			if p.PR != nil {
				item["pr"] = map[string]any{"number": p.PR.Number, "state": p.PR.State, "checks": focuspipeline.CountChecks(p.PR.Checks)}
			}
			items = append(items, item)
		}
		v = items
	} else {
		id := strings.TrimPrefix(path, "/v1/focus/pipelines/")
		found := false
		for _, p := range a.pipelines {
			if p.SessionID == id && !a.broken[id] {
				v, found = p, true
			}
		}
		if !found {
			return errors.New("not found")
		}
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

// watchStreamAPI adds a focus event stream: it says connected, then sends
// whatever arrives on events, until ctx ends.
type watchStreamAPI struct {
	*watchAPI
	events chan string
	opens  chan struct{}
}

func (a *watchStreamAPI) StreamSSE(ctx context.Context, _, path string, _ any, onData func([]byte) error) error {
	if path != "/v1/focus/events" {
		return errors.New("unexpected stream " + path)
	}
	select {
	case a.opens <- struct{}{}:
	default:
	}
	_ = onData([]byte(`{"type":"connected"}`))
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case id := <-a.events:
			_ = onData([]byte(`{"type":"pipeline","session_id":"` + id + `"}`))
		}
	}
}

// failingStream never connects.
type failingStream struct {
	*watchAPI
	streamMu sync.Mutex
	tries    int
}

func (a *failingStream) StreamSSE(context.Context, string, string, any, func([]byte) error) error {
	a.streamMu.Lock()
	defer a.streamMu.Unlock()
	a.tries++
	return errors.New("404 not found")
}

func (a *failingStream) triesCount() int {
	a.streamMu.Lock()
	defer a.streamMu.Unlock()
	return a.tries
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func testWatchOptions() taskWatchOptions {
	opts := defaultTaskWatchOptions()
	opts.now = func() time.Time { return watchNow }
	opts.settle = 5 * time.Millisecond
	opts.backoffMax = 5 * time.Millisecond
	opts.poll = time.Hour
	return opts
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestTaskWatchGolden(t *testing.T) {
	var got bytes.Buffer
	cases := []struct {
		name string
		opts func(*taskWatchOptions)
		api  func(*watchAPI)
	}{
		{name: "once", opts: func(o *taskWatchOptions) { o.once = true }},
		{name: "once --all", opts: func(o *taskWatchOptions) { o.once, o.all = true, true }},
		{name: "once --json", opts: func(o *taskWatchOptions) { o.once, o.asJSON = true, true }},
		{name: "once, the held pipeline unreadable", opts: func(o *taskWatchOptions) { o.once = true },
			api: func(a *watchAPI) { a.broken = map[string]bool{"held": true} }},
		{name: "once, no tasks", opts: func(o *taskWatchOptions) { o.once = true },
			api: func(a *watchAPI) { a.pipelines = nil }},
	}
	for _, tc := range cases {
		api := &watchAPI{pipelines: watchStates()}
		if tc.api != nil {
			tc.api(api)
		}
		opts := testWatchOptions()
		tc.opts(&opts)
		var out bytes.Buffer
		if err := runTaskWatch(context.Background(), &out, &bytes.Buffer{}, api, opts); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		got.WriteString("== " + tc.name + "\n" + out.String())
	}
	path := filepath.Join("testdata", "task_watch.golden")
	if *updateTaskWatchGolden {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden (run with -update-task-watch): %v", err)
	}
	if got.String() != string(want) {
		t.Fatalf("output differs from %s:\n--- got\n%s--- want\n%s", path, got.String(), want)
	}
}

func TestTaskWatchLineShowsDashForMissingFacts(t *testing.T) {
	p := watchPipeline("bare", focuspipeline.StageBuild, focuspipeline.StatusActive)
	line := taskWatchText(taskWatchLineOf(p, ""))
	for _, want := range []string{"gate=-", "goal=off", "critical=-", "pr=-", "ci=-"} {
		if !strings.Contains(line, want) {
			t.Fatalf("line %q lacks %q", line, want)
		}
	}
	// A PR whose checks were never probed has no CI facts.
	p.PR = &focuspipeline.PRInfo{Number: 3}
	line = taskWatchText(taskWatchLineOf(p, ""))
	if !strings.Contains(line, "pr=#3 - ci=-") {
		t.Fatalf("line %q", line)
	}
	// A critical stop is shown only while goal mode holds at it.
	p.Critical = &focuspipeline.Critical{Kind: "no_means", Reason: "gh_unavailable"}
	if l := taskWatchLineOf(p, ""); l.Critical != nil {
		t.Fatalf("critical shown without goal mode holding: %+v", l.Critical)
	}
}

func TestTaskWatchCountsGoalDismissedFindings(t *testing.T) {
	p := watchPipeline("w1", focuspipeline.StageReview, focuspipeline.StatusActive)
	before := taskWatchLineOf(p, "")
	if before.GoalDismissed != 0 || strings.Contains(taskWatchText(before), "dismissed") {
		t.Fatalf("line without any = %q", taskWatchText(before))
	}
	p.Cards = append(p.Cards,
		goalDismissedCard(t, "c1", focuspipeline.AnswerGoal, focuspipeline.Finding{Severity: "low", Title: "a"}),
		goalDismissedCard(t, "c2", focuspipeline.AnswerGoal, focuspipeline.Finding{Severity: "low", Title: "b"}),
		goalDismissedCard(t, "c3", focuspipeline.AnswerDesk, focuspipeline.Finding{Severity: "low", Title: "c"}),
	)
	after := taskWatchLineOf(p, "")
	if after.GoalDismissed != 2 || !strings.Contains(taskWatchText(after), "ci=- dismissed=2  ") {
		t.Fatalf("line = %q", taskWatchText(after))
	}
	if got := diffTaskWatch([]taskWatchLine{before}, []taskWatchLine{after}); len(got) != 1 || got[0].GoalDismissed != 2 {
		t.Fatalf("diff = %+v", got)
	}
	raw, _ := json.Marshal(after)
	if !strings.Contains(string(raw), `"goal_dismissed":2`) {
		t.Fatalf("json = %s", raw)
	}
}

func TestDiffTaskWatch(t *testing.T) {
	a := taskWatchLine{ID: "a", Stage: "build"}
	b := taskWatchLine{ID: "b", Stage: "plan"}
	if got := diffTaskWatch([]taskWatchLine{a, b}, []taskWatchLine{a, b}); len(got) != 0 {
		t.Fatalf("unchanged snapshot printed %+v", got)
	}
	b2 := b
	b2.CI = &taskWatchCI{Pending: 1}
	c := taskWatchLine{ID: "c"}
	got := diffTaskWatch([]taskWatchLine{a, b}, []taskWatchLine{b2, c})
	want := []taskWatchLine{b2, c, {ID: "a", Gone: true}}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if taskWatchText(got[i]) != taskWatchText(want[i]) {
			t.Fatalf("line %d: got %q want %q", i, taskWatchText(got[i]), taskWatchText(want[i]))
		}
	}
	// Gone is printed once: the next diff no longer knows the task.
	if got := diffTaskWatch([]taskWatchLine{b2, c}, []taskWatchLine{b2, c}); len(got) != 0 {
		t.Fatalf("gone printed again: %+v", got)
	}
}

func TestTaskWatchRereadsOnFocusEventAndPrintsOnlyChanges(t *testing.T) {
	api := &watchStreamAPI{watchAPI: &watchAPI{pipelines: watchStates()[:2]}, events: make(chan string), opens: make(chan struct{}, 1)}
	ctx, cancel := context.WithCancel(context.Background())
	out := &syncBuffer{}
	done := make(chan error, 1)
	go func() { done <- runTaskWatch(ctx, out, &bytes.Buffer{}, api, testWatchOptions()) }()

	<-api.opens
	// "connected" reads again; nothing changed, so nothing more prints.
	waitFor(t, "the read after connected", func() bool { return api.readCount() >= 2 })
	first := out.String()
	if strings.Count(first, "\n") != 2 {
		t.Fatalf("first print:\n%s", first)
	}

	ps := watchStates()[:2]
	building := watchPipeline("planning", focuspipeline.StageBuild, focuspipeline.StatusActive)
	building.GoalMode = ps[0].GoalMode
	ps[0] = building
	api.set(ps)
	api.events <- "planning"
	waitFor(t, "the changed line", func() bool { return len(out.String()) > len(first) })
	waitFor(t, "the read to settle", func() bool { return api.readCount() >= 3 })
	added := strings.TrimPrefix(out.String(), first)
	if !strings.HasPrefix(added, "07:00:00 planning ") || strings.Count(added, "\n") != 1 || !strings.Contains(added, " build ") {
		t.Fatalf("change printed:\n%s", added)
	}

	// The task leaves: one gone line.
	api.set(ps[:1])
	api.events <- "held"
	waitFor(t, "the gone line", func() bool { return strings.Contains(out.String(), "07:00:00 held  gone\n") })

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("watch ended with %v", err)
	}
}

func TestTaskWatchPollsWhenTheStreamFails(t *testing.T) {
	api := &failingStream{watchAPI: &watchAPI{pipelines: watchStates()[:1]}}
	opts := testWatchOptions()
	opts.poll = 10 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	out, errOut := &syncBuffer{}, &syncBuffer{}
	done := make(chan error, 1)
	go func() { done <- runTaskWatch(ctx, out, errOut, api, opts) }()

	waitFor(t, "the stream to be retried", func() bool { return api.triesCount() >= 3 })
	ps := watchStates()[:1]
	ps[0].OpenGate = focuspipeline.GatePlan
	api.set(ps)
	waitFor(t, "the polled change", func() bool { return strings.Contains(out.String(), "07:00:00 planning ") })

	// A failed read is reported once and does not end the watch.
	api.mu.Lock()
	api.listErr = errors.New("server down")
	api.mu.Unlock()
	waitFor(t, "the read error", func() bool { return strings.Contains(errOut.String(), "server down") })
	reads := api.readCount()
	waitFor(t, "reads to go on", func() bool { return api.readCount() >= reads+3 })
	if n := strings.Count(errOut.String(), "server down"); n != 1 {
		t.Fatalf("error printed %d times", n)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("watch ended with %v", err)
	}
}

// hangingAPI never answers the reads hang says to hang (by list request
// number, hung ones included, or a pipeline id): they block until their
// ctx ends.
type hangingAPI struct {
	*watchAPI
	hangMu    sync.Mutex
	hang      func(path string, listRequest int) bool
	listTries int
}

func (a *hangingAPI) Do(ctx context.Context, method, path string, body any, out any) error {
	a.hangMu.Lock()
	hang := a.hang
	if path == "/v1/focus/pipelines" {
		a.listTries++
	}
	n := a.listTries
	a.hangMu.Unlock()
	if hang != nil && hang(path, n) {
		<-ctx.Done()
		return ctx.Err()
	}
	return a.watchAPI.Do(ctx, method, path, body, out)
}

func TestTaskWatchKeepsWatchingAfterAReadThatNeverAnswers(t *testing.T) {
	api := &hangingAPI{watchAPI: &watchAPI{pipelines: watchStates()[:1]}}
	// The first poll's list read hangs, as a request on a client with no
	// timeout did in dogfooding.
	api.hang = func(path string, n int) bool { return path == "/v1/focus/pipelines" && n == 2 }
	opts := testWatchOptions()
	opts.poll = 10 * time.Millisecond
	opts.readTimeout = 30 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	out, errOut := &syncBuffer{}, &syncBuffer{}
	done := make(chan error, 1)
	go func() { done <- runTaskWatch(ctx, out, errOut, api, opts) }()

	waitFor(t, "the timed-out read", func() bool { return strings.Contains(errOut.String(), "no answer within") })
	ps := watchStates()[:1]
	ps[0].OpenGate = focuspipeline.GatePlan
	api.set(ps)
	waitFor(t, "the change after the hung read", func() bool { return strings.Contains(out.String(), "07:00:00 planning ") })
	if n := strings.Count(errOut.String(), "no answer within"); n != 1 {
		t.Fatalf("timeout reported %d times:\n%s", n, errOut.String())
	}

	// A pipeline read that hangs fails the whole read rather than printing
	// the list's shorter line as a change.
	before := out.String()
	api.hangMu.Lock()
	api.hang = func(path string, _ int) bool { return path == "/v1/focus/pipelines/planning" }
	api.hangMu.Unlock()
	reads := api.readCount()
	waitFor(t, "reads to go on", func() bool { return api.readCount() >= reads+3 })
	if out.String() != before {
		t.Fatalf("a hung pipeline read printed:\n%s", strings.TrimPrefix(out.String(), before))
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("watch ended with %v", err)
	}
}

func TestTaskWatchFirstReadHasADeadline(t *testing.T) {
	api := &hangingAPI{watchAPI: &watchAPI{pipelines: watchStates()[:1]}}
	api.hang = func(string, int) bool { return true }
	opts := testWatchOptions()
	opts.once = true
	opts.readTimeout = 10 * time.Millisecond
	err := runTaskWatch(context.Background(), &bytes.Buffer{}, &bytes.Buffer{}, api, opts)
	if err == nil || !strings.Contains(err.Error(), "no answer within") {
		t.Fatalf("err = %v", err)
	}
}

// quietStream says connected on every open and then, when keepalive is
// zero, sends nothing more without ending, like a connection that went
// quiet; otherwise it sends a keepalive every keepalive.
type quietStream struct {
	*watchAPI
	keepalive time.Duration
	streamMu  sync.Mutex
	opened    int
}

func (a *quietStream) StreamSSE(ctx context.Context, _, _ string, _ any, onData func([]byte) error) error {
	a.streamMu.Lock()
	a.opened++
	a.streamMu.Unlock()
	_ = onData([]byte(`{"type":"connected"}`))
	if a.keepalive == 0 {
		<-ctx.Done()
		return ctx.Err()
	}
	tick := time.NewTicker(a.keepalive)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
			_ = onData([]byte(`{"type":"keepalive"}`))
		}
	}
}

func (a *quietStream) opens() int {
	a.streamMu.Lock()
	defer a.streamMu.Unlock()
	return a.opened
}

func TestTaskWatchReopensAStreamThatGoesQuiet(t *testing.T) {
	api := &quietStream{watchAPI: &watchAPI{pipelines: watchStates()[:1]}}
	opts := testWatchOptions()
	opts.streamIdle = 20 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- runTaskWatch(ctx, &syncBuffer{}, &syncBuffer{}, api, opts) }()
	waitFor(t, "the quiet stream to be reopened", func() bool { return api.opens() >= 3 })
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("watch ended with %v", err)
	}
}

func TestTaskWatchKeepsAStreamThatSendsKeepalives(t *testing.T) {
	api := &quietStream{watchAPI: &watchAPI{pipelines: watchStates()[:1]}, keepalive: 5 * time.Millisecond}
	opts := testWatchOptions()
	opts.streamIdle = 100 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- runTaskWatch(ctx, &syncBuffer{}, &syncBuffer{}, api, opts) }()
	waitFor(t, "the stream to open", func() bool { return api.opens() >= 1 })
	time.Sleep(300 * time.Millisecond)
	if n := api.opens(); n != 1 {
		t.Fatalf("a stream with keepalives was opened %d times", n)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("watch ended with %v", err)
	}
}

func TestTaskWatchOnceFailsWhenTheListFails(t *testing.T) {
	api := &watchAPI{listErr: errors.New("boom")}
	opts := testWatchOptions()
	opts.once = true
	if err := runTaskWatch(context.Background(), &bytes.Buffer{}, &bytes.Buffer{}, api, opts); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v", err)
	}
}

func TestTaskWatchCommandOnceJSON(t *testing.T) {
	api := &watchAPI{pipelines: watchStates()}
	prev := newTaskAPI
	newTaskAPI = func(clientOptions) taskAPI { return api }
	t.Cleanup(func() { newTaskAPI = prev })

	var out bytes.Buffer
	cmd := newTaskCommand(&out, &bytes.Buffer{})
	cmd.SetArgs([]string{"watch", "--once", "--all", "--json"})
	if err := cmd.ExecuteContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 5 {
		t.Fatalf("want 5 lines, got:\n%s", out.String())
	}
	var held taskWatchLine
	if err := json.Unmarshal([]byte(lines[1]), &held); err != nil {
		t.Fatal(err)
	}
	if held.Critical == nil || held.Critical.Kind != "repetition" || held.CI == nil || held.CI.Pending != 2 || strings.Join(held.CI.Failing, ",") != "lint,test" {
		t.Fatalf("held line: %+v", held)
	}
}

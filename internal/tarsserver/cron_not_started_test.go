package tarsserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/agentruntime"
	"github.com/devlikebear/tars/internal/cron"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/llm"
	"github.com/devlikebear/tars/internal/memory"
	"github.com/devlikebear/tars/internal/ops"
	"github.com/devlikebear/tars/internal/session"
	"github.com/rs/zerolog"
)

// cronSessions is a workspace with a main session, a session with a focus
// pipeline and one without.
type cronSessions struct {
	root              string
	store             *session.Store
	main, task, other string
	prompts           int
	events            []notificationEvent
	runner            func(context.Context, cron.Job) (string, error)
}

func newCronSessions(t *testing.T) *cronSessions {
	t.Helper()
	c := &cronSessions{root: t.TempDir()}
	c.store = session.NewStore(c.root)
	main, err := c.store.EnsureMain()
	if err != nil {
		t.Fatal(err)
	}
	task, err := c.store.Create("a task")
	if err != nil {
		t.Fatal(err)
	}
	other, err := c.store.Create("ordinary")
	if err != nil {
		t.Fatal(err)
	}
	c.main, c.task, c.other = main.ID, task.ID, other.ID
	if err := focusStoreFor(c.store).Save(focuspipeline.New(task.ID, "goal", time.Now())); err != nil {
		t.Fatal(err)
	}
	c.runner = newCronJobRunnerWithNotify(c.root, c.store,
		func(context.Context, string, string, []string, string, *agentruntime.ProviderOverride) (string, error) {
			c.prompts++
			return "done", nil
		},
		zerolog.Nop(),
		func(_ context.Context, evt notificationEvent) { c.events = append(c.events, evt) },
		c.main, 10, nil, nil)
	return c
}

func wantNotStarted(t *testing.T, err error, code string) {
	t.Helper()
	var refusal *cron.NotStartedError
	var turn *sessionTurnError
	if !errors.As(err, &refusal) || refusal.Code != code || !errors.As(err, &turn) || turn.code != code {
		t.Fatalf("err = %v, want a run that did not start (%s)", err, code)
	}
	wantPlainRefusal(t, err.Error())
}

// A prompt job bound to, or aimed at, a session whose pipeline cannot be
// read does not start: no model call, no target text, no note, no notice
// from the runner (its caller tells a person once), no file.
func TestCronRunnerRefusesPromptJobsBeforeTheyStart(t *testing.T) {
	for _, b := range turnBreaks() {
		t.Run(b.name, func(t *testing.T) {
			c := newCronSessions(t)
			if err := session.AppendMessage(c.store.TranscriptPath(c.task), session.Message{Role: "user", Content: "TARGET TEXT", Timestamp: time.Now()}); err != nil {
				t.Fatal(err)
			}
			jobs := map[string]cron.Job{
				"bound":           {ID: "j1", Name: "bound", Prompt: "p", Schedule: "every:1h", SessionID: c.task},
				"target":          {ID: "j2", Name: "target", Prompt: "p", Schedule: "every:1h", SessionTarget: c.task},
				"bound elsewhere": {ID: "j3", Name: "both", Prompt: "p", Schedule: "every:1h", SessionID: c.other, SessionTarget: c.task},
			}
			fix := b.do(t, c.store, c.task)
			before := filesUnder(t, c.root)
			for name, job := range jobs {
				_, err := c.runner(context.Background(), job)
				if err == nil {
					t.Fatalf("%s ran", name)
				}
				wantNotStarted(t, err, b.code)
			}
			wantUnchanged(t, c.root, before)
			if c.prompts != 0 || len(c.events) != 0 {
				t.Fatalf("prompts %d, events %+v", c.prompts, c.events)
			}

			fix()
			for name, job := range jobs {
				if _, err := c.runner(context.Background(), job); err != nil {
					t.Fatalf("%s once fixed: %v", name, err)
				}
			}
			if c.prompts != len(jobs) {
				t.Fatalf("prompts once fixed = %d", c.prompts)
			}
		})
	}
}

// When TARS cannot read the sessions folder, a saved session looks missing.
// A prompt job did not start then; it did not fail, which would delete a
// one-time job.
func TestCronRunnerTreatsAnUnreadableFolderAsNotStarted(t *testing.T) {
	c := newCronSessions(t)
	breakSessionsFolder(t, c.store)
	for _, job := range []cron.Job{
		{ID: "j1", Name: "bound", Prompt: "p", SessionID: c.task},
		{ID: "j2", Name: "target", Prompt: "p", SessionTarget: c.task},
		{ID: "j3", Name: "main", Prompt: "p", SessionTarget: "main"},
		{ID: "j4", Name: "current", Prompt: "p", SessionTarget: "current"},
	} {
		_, err := c.runner(context.Background(), job)
		wantNotStarted(t, err, focusPipelineUnknown)
	}
	if c.prompts != 0 {
		t.Fatalf("prompts = %d", c.prompts)
	}
}

// Reminders run no model, so they are delivered as before.
func TestCronRunnerStillDeliversRemindersBesideABrokenPipeline(t *testing.T) {
	c := newCronSessions(t)
	payload, err := cron.MergePayloadMeta(nil, cron.PayloadMeta{TaskType: "reminder", ReminderMessage: "stretch"})
	if err != nil {
		t.Fatal(err)
	}
	breakPipelineFile(t, c.store, c.task, `{"goal":"`+secretInPipeline)
	for _, job := range []cron.Job{
		{ID: "r1", Name: "bound", Prompt: "p", SessionID: c.task, Payload: payload},
		{ID: "r2", Name: "target", Prompt: "p", SessionTarget: c.task, DeliveryMode: "session", Payload: payload},
	} {
		if _, err := c.runner(context.Background(), job); err != nil {
			t.Fatalf("%s: %v", job.Name, err)
		}
	}
	if got := strings.Count(transcriptOf(t, c.store, c.task), "stretch"); got != 2 || c.prompts != 0 {
		t.Fatalf("reminders in the session = %d, prompts %d", got, c.prompts)
	}
}

// The session-bound turn may refuse after the job was prepared, when the
// file broke in between. That run did not start either: no failure notice
// and no artifact.
func TestCronRunnerPassesOnARefusalFromItsTurn(t *testing.T) {
	c := newCronSessions(t)
	var events []notificationEvent
	runner := newCronJobRunnerWithNotify(c.root, c.store,
		func(context.Context, string, string, []string, string, *agentruntime.ProviderOverride) (string, error) {
			return "", checkCronSessions(c.store, c.task)
		},
		zerolog.Nop(), func(_ context.Context, evt notificationEvent) { events = append(events, evt) }, c.main, 10, nil, nil)
	breakPipelineFile(t, c.store, c.task, `{"goal":"`+secretInPipeline)
	before := filesUnder(t, c.root)
	_, err := runner(context.Background(), cron.Job{ID: "j", Name: "n", Prompt: "p", SessionID: c.other})
	wantNotStarted(t, err, focusPipelineUnreadable)
	wantUnchanged(t, c.root, before)
	if len(events) != 0 {
		t.Fatalf("events = %+v", events)
	}
}

// Any other error is still an ordinary error, as before.
func TestCronRunnerKeepsOtherErrorsOrdinary(t *testing.T) {
	c := newCronSessions(t)
	_, err := c.runner(context.Background(), cron.Job{ID: "j", Name: "gone", Prompt: "p", SessionID: "sess_missing"})
	var refusal *cron.NotStartedError
	if err == nil || errors.As(err, &refusal) {
		t.Fatalf("err = %v", err)
	}
}

// The session-bound runner checks again right before its turn: nothing is
// made, compacted or asked when the file broke after the job was prepared.
func TestSessionBoundCronRunnerChecksBeforeItsTurn(t *testing.T) {
	for _, b := range turnBreaks() {
		t.Run(b.name, func(t *testing.T) {
			c := newCronSessions(t)
			client := &mockLLMClient{response: llm.ChatResponse{Message: llm.ChatMessage{Role: "assistant", Content: "ok"}}, disableDelta: true}
			tooling := buildChatToolingOptions(nil, nil, nil, defaultChatToolingOptions().Compaction, "standard", true, memory.SemanticConfig{}, 1, nil, "smart", defaultChatToolingOptions().StyleDefaults)
			tooling.OpsManager = ops.NewManager(c.root, ops.Options{})
			fallback := 0
			runner := newCronPromptRunnerWithSessionContext(func(context.Context, string, string, []string, string, *agentruntime.ProviderOverride) (string, error) {
				fallback++
				return "", nil
			}, chatHandlerDeps{workspaceDir: c.root, store: c.store, client: client, logger: zerolog.Nop(), maxIters: 1, mainSessionID: c.main, tooling: tooling})

			fix := b.do(t, c.store, c.task)
			before := filesUnder(t, c.root)
			_, err := runner(withCronExecutionContext(context.Background(), cronExecutionContext{SessionID: c.task}), "cron:j", "p", nil, "", nil)
			wantNotStarted(t, err, b.code)
			wantUnchanged(t, c.root, before)
			if client.callCount != 0 || fallback != 0 {
				t.Fatalf("model calls %d, fallback %d", client.callCount, fallback)
			}
			fix()
			if _, err := runner(withCronExecutionContext(context.Background(), cronExecutionContext{SessionID: c.task}), "cron:j", "p", nil, "", nil); err != nil || client.callCount != 1 {
				t.Fatalf("once fixed: %v, %d calls", err, client.callCount)
			}
		})
	}
}

// A person hears once per period, also after a restart, and again only
// after a real run or a different refusal.
func TestCronNoticeOncePerPeriod(t *testing.T) {
	root := t.TempDir()
	store := cron.NewStore(root)
	job, err := store.CreateWithOptions(cron.CreateInput{Name: "nightly", Prompt: "p", Schedule: "every:1h", Enabled: true, HasEnable: true})
	if err != nil {
		t.Fatal(err)
	}
	result := cron.NotStarted(focusPipelineUnreadable, errFocusPipelineUnreadable)
	var events []notificationEvent
	now := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	wrap := func(store *cron.Store) func(context.Context, cron.Job) (string, error) {
		return withCronNotStartedNotice(func(context.Context, cron.Job) (string, error) { return "", result }, store,
			func(_ context.Context, evt notificationEvent) { events = append(events, evt) }, func() time.Time { return now })
	}
	attempt := func(store *cron.Store) {
		t.Helper()
		_, err := wrap(store)(context.Background(), job)
		if _, markErr := store.MarkRunResult(job.ID, now, "", err); markErr != nil {
			t.Fatal(markErr)
		}
		now = now.Add(cron.NotStartedRetry)
	}

	attempt(store)
	attempt(store)
	attempt(cron.NewStore(root)) // after a restart
	if len(events) != 1 || events[0].Severity != "warn" || events[0].JobID != job.ID ||
		!strings.Contains(events[0].Message, errFocusPipelineUnreadable.text) || !strings.Contains(events[0].Title, "nightly") {
		t.Fatalf("events = %+v", events)
	}

	result = cron.NotStarted(focusPipelineUnknown, errFocusPipelineUnknown)
	attempt(store)
	if len(events) != 2 {
		t.Fatalf("a different refusal: %d events", len(events))
	}
	if _, err := store.MarkRunResult(job.ID, now, "ok", nil); err != nil {
		t.Fatal(err)
	}
	attempt(store)
	if len(events) != 3 {
		t.Fatalf("after a real run: %d events", len(events))
	}

	// Other errors pass through and say nothing here.
	other := withCronNotStartedNotice(func(context.Context, cron.Job) (string, error) { return "", errors.New("x") }, store,
		func(context.Context, notificationEvent) { t.Fatal("notice for an ordinary error") }, time.Now)
	if _, err := other(context.Background(), job); err == nil {
		t.Fatal("the error was lost")
	}
}

// share_result reports runs, and one that did not start is not one.
func TestCronResultReportSkipsARunThatDidNotStart(t *testing.T) {
	queue := newInitiativeResultQueue(filepath.Join(t.TempDir(), "results.json"), nil, zerolog.Nop())
	runner := withCronResultReport(func(context.Context, cron.Job) (string, error) {
		return "", cron.NotStarted(focusPipelineUnreadable, errFocusPipelineUnreadable)
	}, queue, time.Now)
	if _, err := runner(context.Background(), cron.Job{ID: "j", Name: "n", Prompt: "p"}); err == nil {
		t.Fatal("no error")
	}
	if queue.Len() != 0 {
		t.Fatalf("queued %d results", queue.Len())
	}
}

func getCronJob(t *testing.T, s *realServer, id string) (cron.Job, bool) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/v1/cron/jobs/"+id, nil)
	req.RemoteAddr = "127.0.0.1:5000"
	rec := httptest.NewRecorder()
	s.api.server.Handler.ServeHTTP(rec, req)
	if rec.Code == http.StatusNotFound {
		return cron.Job{}, false
	}
	var job cron.Job
	if err := json.Unmarshal(rec.Body.Bytes(), &job); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("get job = %d %s", rec.Code, rec.Body)
	}
	return job, true
}

func cronNotices(t *testing.T, s *realServer) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/v1/events/history?limit=200", nil)
	req.RemoteAddr = "127.0.0.1:5000"
	rec := httptest.NewRecorder()
	s.api.server.Handler.ServeHTTP(rec, req)
	return strings.Count(rec.Body.String(), "Cron job did not start")
}

// Through the server `tars serve` builds: the scheduler, the HTTP run and the
// tool all keep a job that could not start, say so once, and run it once the
// session can be used.
func TestRealServer_CronJobsThatCannotStartAreKept(t *testing.T) {
	for _, b := range turnBreaks() {
		t.Run(b.name, func(t *testing.T) {
			s := newRealServer(t)
			create := func(body map[string]any) string {
				rec := s.post("/v1/cron/jobs", body)
				var job cron.Job
				if err := json.Unmarshal(rec.Body.Bytes(), &job); err != nil || job.ID == "" {
					t.Fatalf("create = %d %s", rec.Code, rec.Body)
				}
				return job.ID
			}
			past := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
			once := create(map[string]any{"name": "once", "prompt": "p", "schedule": "at:" + past, "session_id": s.task, "delete_after_run": true})
			aimed := create(map[string]any{"name": "aimed", "prompt": "p", "schedule": "every:1h", "session_target": s.task})
			fix := b.do(t, s.store, s.task)

			// The first tick tries both, and the next ones wait.
			for range 3 {
				if err := s.api.cronManager.Tick(context.Background()); err != nil {
					t.Fatal(err)
				}
			}
			// A person may try at any time, and hears the reason each time.
			for range 2 {
				for _, id := range []string{once, aimed} {
					wantTurnRefused(t, s.post("/v1/cron/jobs/"+id+"/run", nil), b.code)
				}
			}
			if s.modelCalls() != 0 {
				t.Fatalf("model calls = %d", s.modelCalls())
			}
			for _, id := range []string{once, aimed} {
				job, ok := getCronJob(t, s, id)
				if !ok || job.NotStarted == nil || job.NotStarted.Code != b.code || job.LastRunAt != nil || job.ConsecutiveFailures != 0 || job.LastRunError != "" {
					t.Fatalf("job %s = %+v (kept %v)", id, job, ok)
				}
			}
			if got := cronNotices(t, s); got != 2 {
				t.Fatalf("notices = %d, want one per job", got)
			}
			calls := 0

			// Aimed elsewhere, it runs, and that ends its period.
			if b.code == focusPipelineUnreadable {
				req := httptest.NewRequest(http.MethodPut, "/v1/cron/jobs/"+aimed, strings.NewReader(`{"session_target":"`+s.other+`"}`))
				req.RemoteAddr = "127.0.0.1:5000"
				rec := httptest.NewRecorder()
				s.api.server.Handler.ServeHTTP(rec, req)
				if rec.Code != http.StatusOK {
					t.Fatalf("change the target = %d %s", rec.Code, rec.Body)
				}
				if rec := s.post("/v1/cron/jobs/"+aimed+"/run", nil); rec.Code != http.StatusOK {
					t.Fatalf("run aimed elsewhere = %d %s", rec.Code, rec.Body)
				}
				if job, _ := getCronJob(t, s, aimed); job.NotStarted != nil || job.LastRunAt == nil {
					t.Fatalf("after a real run: %+v", job)
				}
				calls = 1
			}

			fix()
			if rec := s.post("/v1/cron/jobs/"+once+"/run", nil); rec.Code != http.StatusOK {
				t.Fatalf("once fixed = %d %s", rec.Code, rec.Body)
			}
			if _, ok := getCronJob(t, s, once); ok || s.modelCalls() != calls+1 {
				t.Fatalf("the one-time job after its real run: kept %v, model calls %d", ok, s.modelCalls())
			}
		})
	}
}

package cron

import (
	"context"
	"errors"
	"os"
	"reflect"
	"sync"
	"testing"
	"time"
)

var errRefused = errors.New("refused for a reason")

func refusal() error { return NotStarted("pipeline_unreadable", errRefused) }

func createJob(t *testing.T, store *Store, schedule string, deleteAfterRun bool) Job {
	t.Helper()
	job, err := store.CreateWithOptions(CreateInput{
		Name: "job", Prompt: "do it", Schedule: schedule, Enabled: true, HasEnable: true,
		DeleteAfterRun: deleteAfterRun, HasDeleteAfterRun: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	return job
}

func getJob(t *testing.T, store *Store, id string) Job {
	t.Helper()
	job, err := store.Get(id)
	if err != nil {
		t.Fatalf("the job is gone: %v", err)
	}
	return job
}

// A job that did not start keeps everything a run would change, and says why.
func TestARunThatDidNotStartKeepsTheJob(t *testing.T) {
	at := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, schedule string
		deleteAfterRun bool
		ranBefore      bool
	}{
		{"@at with delete after run", "at:2026-12-02T08:00:00Z", true, false},
		{"one-time interval with delete after run", "every:1h", true, false},
		{"recurring that ran before", "0 * * * *", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := NewStore(t.TempDir())
			job := createJob(t, store, tc.schedule, tc.deleteAfterRun)
			if tc.ranBefore {
				if _, err := store.MarkRunResult(job.ID, at.Add(-2*time.Hour), "ok", errors.New("earlier failure")); err != nil {
					t.Fatal(err)
				}
			}
			before := getJob(t, store, job.ID)

			got, err := store.MarkRunResult(job.ID, at, "", refusal())
			if err != nil {
				t.Fatal(err)
			}
			after := getJob(t, store, job.ID)
			if !reflect.DeepEqual(got, after) {
				t.Fatalf("returned %+v, saved %+v", got, after)
			}
			if !reflect.DeepEqual(after.LastRunAt, before.LastRunAt) || after.LastRunError != before.LastRunError ||
				after.ConsecutiveFailures != before.ConsecutiveFailures || after.DeleteAfterRun != tc.deleteAfterRun {
				t.Fatalf("before %+v\nafter %+v", before, after)
			}
			want := &NotStartedState{Code: "pipeline_unreadable", Reason: errRefused.Error(), Since: at}
			if !reflect.DeepEqual(after.NotStarted, want) {
				t.Fatalf("not started = %+v, want %+v", after.NotStarted, want)
			}
			if after.BackoffUntil == nil || !after.BackoffUntil.Equal(at.Add(NotStartedRetry)) {
				t.Fatalf("backoff until = %v", after.BackoffUntil)
			}
			if runs := mustRuns(t, store, job.ID); tc.ranBefore && len(runs) != 1 || !tc.ranBefore && len(runs) != 0 {
				t.Fatalf("a run was recorded: %+v", runs)
			}
		})
	}
}

func mustRuns(t *testing.T, store *Store, id string) []RunRecord {
	t.Helper()
	runs, err := store.ListRuns(id, 100)
	if err != nil {
		t.Fatal(err)
	}
	return runs
}

// One notice per period: the first refusal starts one, the same refusal
// again does not, after a restart too, and a different one starts a new one.
func TestOnlyTheFirstRefusalOfAPeriodIsNew(t *testing.T) {
	root := t.TempDir()
	store := NewStore(root)
	job := createJob(t, store, "every:1h", false)
	at := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	ns := func(code string) *NotStartedError {
		var e *NotStartedError
		errors.As(NotStarted(code, errRefused), &e)
		return e
	}

	steps := []struct {
		store *Store
		code  string
		after time.Duration
		isNew bool
	}{
		{store, "a", 0, true},
		{store, "a", 20 * time.Minute, false},
		{NewStore(root), "a", 40 * time.Minute, false}, // after a restart
		{store, "b", time.Hour, true},
	}
	for i, step := range steps {
		got, isNew, err := step.store.MarkNotStarted(job.ID, at.Add(step.after), ns(step.code))
		if err != nil || isNew != step.isNew {
			t.Fatalf("step %d: new = %v, %v", i, isNew, err)
		}
		since := at
		if step.code == "b" {
			since = at.Add(time.Hour)
		}
		if got.NotStarted == nil || got.NotStarted.Code != step.code || !got.NotStarted.Since.Equal(since) {
			t.Fatalf("step %d: %+v", i, got.NotStarted)
		}
	}
	// The caller's MarkRunResult afterwards, with the time its attempt
	// began, changes nothing more.
	before := getJob(t, store, job.ID)
	if _, err := store.MarkRunResult(job.ID, at.Add(time.Hour-time.Second), "", NotStarted("b", errRefused)); err != nil {
		t.Fatal(err)
	}
	if after := getJob(t, store, job.ID); !reflect.DeepEqual(before, after) {
		t.Fatalf("before %+v\nafter %+v", before, after)
	}
}

// The period ends with a real start, whatever its result, and with any
// other error.
func TestARealRunEndsThePeriod(t *testing.T) {
	at := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name     string
		err      error
		failures int
	}{
		{"success", nil, 0},
		{"failure", errors.New("the model failed"), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := NewStore(t.TempDir())
			job := createJob(t, store, "every:1h", false)
			if _, err := store.MarkRunResult(job.ID, at, "", refusal()); err != nil {
				t.Fatal(err)
			}
			got, err := store.MarkRunResult(job.ID, at.Add(NotStartedRetry), "ok", tc.err)
			if err != nil {
				t.Fatal(err)
			}
			if got.NotStarted != nil || got.ConsecutiveFailures != tc.failures || got.LastRunAt == nil {
				t.Fatalf("after a real run: %+v", got)
			}
			if _, isNew, _ := store.MarkNotStarted(job.ID, at.Add(time.Hour), asNotStarted(refusal())); !isNew {
				t.Fatal("a refusal after a real run did not start a new period")
			}
		})
	}
}

func asNotStarted(err error) *NotStartedError {
	var e *NotStartedError
	errors.As(err, &e)
	return e
}

func TestNotStartedErrorKeepsItsCause(t *testing.T) {
	err := NotStarted("code", errRefused)
	if !errors.Is(err, errRefused) || err.Error() != errRefused.Error() {
		t.Fatalf("err = %v", err)
	}
	if e := asNotStarted(err); e == nil || e.Code != "code" {
		t.Fatalf("as = %+v", e)
	}
	if asNotStarted(errRefused) != nil {
		t.Fatal("an ordinary error counts as not started")
	}
}

// The scheduler does not try again on every tick, keeps an @at job that was
// refused, and once the session can be used runs it, and a recurring job,
// once, not for every time it missed.
func TestTheSchedulerWaitsThenRunsOnce(t *testing.T) {
	root := t.TempDir()
	store := NewStore(root)
	created := time.Date(2026, 12, 2, 8, 30, 0, 0, time.UTC)
	hourly := createJob(t, store, "0 * * * *", false)
	once := createJob(t, store, "at:2026-12-02T08:45:00Z", true)
	for _, id := range []string{hourly.ID, once.ID} {
		setCreated(t, store, id, created)
	}

	refuse := true
	var mu sync.Mutex // The scheduler runs due jobs at the same time.
	runs := map[string]int{}
	now := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	mgr := NewManager(store, func(_ context.Context, job Job) (string, error) {
		if refuse {
			return "", refusal()
		}
		mu.Lock()
		defer mu.Unlock()
		runs[job.ID]++
		return "ok", nil
	}, func() time.Time { return now })

	tick := func() {
		t.Helper()
		if err := mgr.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	tick()
	// Every 30 seconds for 14 minutes: nothing is tried again.
	for range 28 {
		now = now.Add(30 * time.Second)
		tick()
	}
	for _, id := range []string{hourly.ID, once.ID} {
		if j := getJob(t, store, id); j.NotStarted == nil || !j.NotStarted.Since.Equal(time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)) {
			t.Fatalf("job %s: %+v", id, j)
		}
	}

	// Hours later the session can be used again.
	refuse = false
	now = time.Date(2026, 12, 2, 13, 10, 0, 0, time.UTC)
	tick()
	tick()
	if runs[hourly.ID] != 1 || runs[once.ID] != 1 {
		t.Fatalf("runs = %v", runs)
	}
	if _, err := store.Get(once.ID); err == nil {
		t.Fatal("the @at job was kept after it really ran")
	}
	if j := getJob(t, store, hourly.ID); j.NotStarted != nil || j.LastRunAt == nil || !j.LastRunAt.Equal(now) {
		t.Fatalf("hourly after its run: %+v", j)
	}
}

func setCreated(t *testing.T, store *Store, id string, at time.Time) {
	t.Helper()
	store.mu.Lock()
	defer store.mu.Unlock()
	jobs, err := store.load()
	if err != nil {
		t.Fatal(err)
	}
	for i := range jobs {
		if jobs[i].ID == id {
			jobs[i].CreatedAt = at
		}
	}
	if err := store.save(jobs); err != nil {
		t.Fatal(err)
	}
}

// A jobs file written before this field loads as it did.
func TestAJobsFileWithoutTheFieldLoads(t *testing.T) {
	root := t.TempDir()
	store := NewStore(root)
	if err := os.MkdirAll(store.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	old := `[{"id":"j1","name":"n","prompt":"p","schedule":"every:1h","enabled":true,"created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:00:00Z"}]`
	if err := os.WriteFile(store.path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	if j := getJob(t, store, "j1"); j.NotStarted != nil {
		t.Fatalf("job = %+v", j)
	}
}

// Two refusals at once start one period.
func TestConcurrentRefusalsStartOnePeriod(t *testing.T) {
	store := NewStore(t.TempDir())
	job := createJob(t, store, "every:1h", false)
	at := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	results := make(chan bool, 8)
	for range 8 {
		go func() {
			_, isNew, err := store.MarkNotStarted(job.ID, at, asNotStarted(refusal()))
			if err != nil {
				t.Error(err)
			}
			results <- isNew
		}()
	}
	news := 0
	for range 8 {
		if <-results {
			news++
		}
	}
	if news != 1 {
		t.Fatalf("%d refusals started a period, want 1", news)
	}
}

func paused() error { return Paused("session_private", errRefused) }

// A paused job is kept, turned off with its reason, and records no run. Only
// the first refusal is new; turning it on clears the reason.
func TestAPausedJobIsKeptAndTurnedOff(t *testing.T) {
	root := t.TempDir()
	store := NewStore(root)
	job := createJob(t, store, "at:2026-12-02T08:00:00Z", true)
	at := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	var p *PausedError
	errors.As(paused(), &p)

	got, isNew, err := store.MarkPaused(job.ID, at, p)
	if err != nil || !isNew || got.Enabled || got.Paused == nil || got.Paused.Code != "session_private" || got.LastRunAt != nil {
		t.Fatalf("paused = %+v, new %v, %v", got, isNew, err)
	}
	if _, isNew, _ := NewStore(root).MarkPaused(job.ID, at.Add(time.Hour), p); isNew {
		t.Fatal("a second refusal (after a restart) was new")
	}
	if _, err := store.MarkRunResult(job.ID, at, "", paused()); err != nil {
		t.Fatal(err)
	}
	if runs := mustRuns(t, store, job.ID); len(runs) != 0 {
		t.Fatalf("runs = %+v", runs)
	}
	on := true
	got, err = store.Update(job.ID, UpdateInput{Enabled: &on})
	if err != nil || !got.Enabled || got.Paused != nil {
		t.Fatalf("turned on = %+v, %v", got, err)
	}
	if !errors.Is(paused(), errRefused) || paused().Error() != errRefused.Error() {
		t.Fatal("Paused lost its cause")
	}
}

// The session check refuses a job aimed at a session it may not use, when
// it is made and when what aims it changes, but not a rename.
func TestTheSessionCheckRefusesJobsAimedWhereTheyMayNotRun(t *testing.T) {
	store := NewStore(t.TempDir())
	store.SetSessionCheck(func(sessionID, sessionTarget string) error {
		if sessionID == "private" || sessionTarget == "private" {
			return errRefused
		}
		return nil
	})
	for _, in := range []CreateInput{
		{Prompt: "p", Schedule: "every:1h", SessionID: "private"},
		{Prompt: "p", Schedule: "every:1h", SessionTarget: "private"},
	} {
		if _, err := store.CreateWithOptions(in); !errors.Is(err, errRefused) {
			t.Fatalf("create %+v: %v", in, err)
		}
	}
	job := createJob(t, store, "every:1h", false)
	target, name, on := "private", "renamed", true
	if _, err := store.Update(job.ID, UpdateInput{SessionTarget: &target}); !errors.Is(err, errRefused) {
		t.Fatalf("aim it there: %v", err)
	}
	if _, err := store.Update(job.ID, UpdateInput{Name: &name, Enabled: &on}); err != nil {
		t.Fatalf("rename and turn on: %v", err)
	}
	if jobs, _ := store.List(); len(jobs) != 1 || jobs[0].SessionTarget == "private" {
		t.Fatalf("jobs = %+v", jobs)
	}
}

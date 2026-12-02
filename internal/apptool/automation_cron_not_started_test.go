package apptool

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/devlikebear/tars/internal/cron"
)

// The tool tells its caller that the job did not start and was kept, and
// nothing is recorded as a run: a one-time job is not deleted.
func TestCronRunToolKeepsAJobThatDidNotStart(t *testing.T) {
	store := cron.NewStore(t.TempDir())
	job, err := store.CreateWithOptions(cron.CreateInput{
		Name: "once", Prompt: "p", Schedule: "at:2026-12-02T08:00:00Z", Enabled: true, HasEnable: true,
		DeleteAfterRun: true, HasDeleteAfterRun: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	reason := errors.New("this session's task cannot be read")
	tl := NewCronRunTool(store, func(context.Context, cron.Job) (string, error) {
		return "", cron.NotStarted("focus_pipeline_unreadable", reason)
	})
	result, err := tl.Execute(context.Background(), json.RawMessage(`{"job_id":"`+job.ID+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !result.IsError || !strings.Contains(result.Text(), "did not start, and it is kept") || !strings.Contains(result.Text(), reason.Error()) {
		t.Fatalf("result = %s", result.Text())
	}
	kept, err := store.Get(job.ID)
	if err != nil || kept.NotStarted == nil || kept.LastRunAt != nil || kept.ConsecutiveFailures != 0 {
		t.Fatalf("job = %+v, %v", kept, err)
	}
	if runs, _ := store.ListRuns(job.ID, 10); len(runs) != 0 {
		t.Fatalf("runs = %+v", runs)
	}

	// Any other error still reads as a failed run.
	tl = NewCronRunTool(store, func(context.Context, cron.Job) (string, error) { return "", errors.New("boom") })
	result, _ = tl.Execute(context.Background(), json.RawMessage(`{"job_id":"`+job.ID+`"}`))
	if !strings.Contains(result.Text(), "run cron job failed: boom") {
		t.Fatalf("result = %s", result.Text())
	}
}

// A job turned off for good says so, and is kept.
func TestCronRunToolSaysAPausedJobIsTurnedOff(t *testing.T) {
	store := cron.NewStore(t.TempDir())
	job, err := store.CreateWithOptions(cron.CreateInput{Name: "j", Prompt: "p", Schedule: "every:1h", Enabled: true, HasEnable: true})
	if err != nil {
		t.Fatal(err)
	}
	tl := NewCronRunTool(store, func(context.Context, cron.Job) (string, error) {
		return "", cron.Paused("session_private", errors.New("private"))
	})
	result, err := tl.Execute(context.Background(), json.RawMessage(`{"job_id":"`+job.ID+`"}`))
	if err != nil || !result.IsError || !strings.Contains(result.Text(), "kept but turned off") {
		t.Fatalf("result = %s, %v", result.Text(), err)
	}
	if kept, err := store.Get(job.ID); err != nil || kept.Enabled {
		t.Fatalf("job = %+v, %v", kept, err)
	}
}

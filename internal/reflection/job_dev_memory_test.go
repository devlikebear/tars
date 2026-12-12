package reflection

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/devmemory"
)

func TestDevMemoryJob(t *testing.T) {
	cfg := Config{Enabled: true, SleepWindow: "02:00-05:00", Timezone: "UTC"}
	now := time.Date(2026, 12, 12, 3, 0, 0, 0, time.UTC)
	var gotDeadline time.Time
	job := &DevMemoryJob{
		Config: cfg,
		Now:    func() time.Time { return now },
		Runner: func(_ context.Context, deadline time.Time) (devmemory.RunRecord, error) {
			gotDeadline = deadline
			return devmemory.RunRecord{At: now, Calls: 2, NotesKept: 1}, nil
		},
	}
	if job.Name() != "dev_memory" {
		t.Fatal(job.Name())
	}
	res := runJob(context.Background(), job)
	if !res.Success || !res.Changed || res.Details["calls"] != 2 {
		t.Fatalf("result = %+v", res)
	}
	if want := time.Date(2026, 12, 12, 5, 0, 0, 0, time.UTC); !gotDeadline.Equal(want) {
		t.Fatalf("deadline = %v, want %v", gotDeadline, want)
	}

	// Consolidation alone counts as a change.
	job.Runner = func(context.Context, time.Time) (devmemory.RunRecord, error) {
		return devmemory.RunRecord{At: now, Matched: 1, ConfirmedNow: 1}, nil
	}
	if res := runJob(context.Background(), job); !res.Changed || res.Details["confirmed_now"] != 1 {
		t.Fatalf("consolidation result = %+v", res)
	}

	for _, tc := range []struct {
		err     error
		success bool
	}{
		{devmemory.ErrBusy, true},
		{devmemory.ErrDisabled, true},
		{errors.New("scan failed"), false},
	} {
		job.Runner = func(context.Context, time.Time) (devmemory.RunRecord, error) {
			return devmemory.RunRecord{}, tc.err
		}
		if res := runJob(context.Background(), job); res.Success != tc.success {
			t.Fatalf("%v: result = %+v", tc.err, res)
		}
	}
	job.Runner = nil
	if res := runJob(context.Background(), job); res.Success {
		t.Fatalf("a job without a runner succeeded: %+v", res)
	}
}

func TestWindowEnd(t *testing.T) {
	utc := func(h, m int) time.Time { return time.Date(2026, 12, 12, h, m, 0, 0, time.UTC) }
	cfg := Config{SleepWindow: "02:00-05:00", Timezone: "UTC"}
	if got := WindowEnd(cfg, utc(3, 0)); !got.Equal(utc(5, 0)) {
		t.Fatalf("inside = %v", got)
	}
	if got := WindowEnd(cfg, utc(6, 0)); !got.IsZero() {
		t.Fatalf("outside = %v", got)
	}
	wrap := Config{SleepWindow: "22:00-02:00", Timezone: "UTC"}
	if got := WindowEnd(wrap, utc(23, 0)); !got.Equal(time.Date(2026, 12, 13, 2, 0, 0, 0, time.UTC)) {
		t.Fatalf("wrap before midnight = %v", got)
	}
	if got := WindowEnd(wrap, utc(1, 0)); !got.Equal(utc(2, 0)) {
		t.Fatalf("wrap after midnight = %v", got)
	}
	if got := WindowEnd(Config{SleepWindow: "bad"}, utc(3, 0)); !got.IsZero() {
		t.Fatalf("bad window = %v", got)
	}
}

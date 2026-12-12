package reflection

import (
	"context"
	"errors"
	"time"

	"github.com/devlikebear/tars/internal/devmemory"
)

// DevMemoryJob runs development memory's nightly extraction and
// consolidation (devmemory.Run): new sessions of the developer's own
// coding agents go once each to a same-vendor model, the notes whose
// quote is in the session are kept, and right after, in the same window,
// they are grouped into repository and developer memory. It is registered
// only when dev_memory.enabled is on.
type DevMemoryJob struct {
	// Config is the reflection config: the job waits out backoffs only
	// until its sleep window closes.
	Config Config
	// Runner runs one extraction with the given deadline.
	Runner func(ctx context.Context, deadline time.Time) (devmemory.RunRecord, error)
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// Name implements Job.
func (j *DevMemoryJob) Name() string { return "dev_memory" }

// Run implements Job.
func (j *DevMemoryJob) Run(ctx context.Context) (JobResult, error) {
	if j.Runner == nil {
		return JobResult{Name: j.Name()}, errors.New("dev memory job has no runner")
	}
	now := time.Now
	if j.Now != nil {
		now = j.Now
	}
	rec, err := j.Runner(ctx, WindowEnd(j.Config, now()))
	if errors.Is(err, devmemory.ErrBusy) {
		return JobResult{Name: j.Name(), Summary: "another development memory run is in progress"}, nil
	}
	if errors.Is(err, devmemory.ErrDisabled) {
		return JobResult{Name: j.Name(), Summary: "development memory is off"}, nil
	}
	result := JobResult{
		Name:    j.Name(),
		Changed: rec.Changed(),
		Summary: devmemory.FormatRun(rec),
		Details: map[string]any{
			"sessions_read":         rec.SessionsRead,
			"calls":                 rec.Calls,
			"failed_calls":          rec.FailedCalls,
			"notes_kept":            rec.NotesKept,
			"notes_pruned":          rec.NotesPruned,
			"stopped_at_cap":        rec.StoppedAtCap,
			"matched":               rec.Matched,
			"new_candidates":        rec.NewCandidates,
			"confirmed_now":         rec.ConfirmedNow,
			"removed_by_age":        rec.RemovedByAge,
			"stale_now":             rec.StaleNow,
			"promoted_to_developer": rec.PromotedToDeveloper,
		},
	}
	return result, err
}

// WindowEnd is when the sleep window that holds now closes; zero when the
// window cannot be read or now is outside it.
func WindowEnd(cfg Config, now time.Time) time.Time {
	startMin, endMin, err := parseSleepWindow(cfg.EffectiveSleepWindow())
	if err != nil {
		return time.Time{}
	}
	local := now.In(resolveLocation(cfg.Timezone))
	nowMin := local.Hour()*60 + local.Minute()
	if !windowContains(startMin, endMin, nowMin) {
		return time.Time{}
	}
	anchor := windowAnchorDay(local, startMin, endMin)
	end := anchor.Add(time.Duration(endMin) * time.Minute)
	if startMin > endMin {
		end = end.AddDate(0, 0, 1)
	}
	return end
}

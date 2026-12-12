package devmemory

import (
	"context"
	"errors"
	"time"

	"github.com/devlikebear/tars/pkg/llm"
)

// ReasonFailedToday: a call for this file already failed today, so the
// file waits for the next night (it is never sent twice in one night).
const ReasonFailedToday Reason = "failed_today"

// Why a run ended early (RunRecord.Stopped).
const (
	StopCap       = "cap"
	StopBackoff   = "backoff"
	StopDeadline  = "deadline"
	StopCancelled = "cancelled"
)

// Backoff after consecutive failed calls, like initiative's: 5 minutes,
// doubling, at most 60.
const (
	BackoffStart = 5 * time.Minute
	BackoffMax   = 60 * time.Minute
)

// ErrDisabled: development memory is off; nothing was read or called.
var ErrDisabled = errors.New("devmemory: development memory is off (dev_memory.enabled)")

// BackoffDuration is how long to wait after failures consecutive failed
// calls.
func BackoffDuration(failures int) time.Duration {
	if failures <= 0 {
		return 0
	}
	d := BackoffStart
	for i := 1; i < failures; i++ {
		d *= 2
		if d >= BackoffMax {
			return BackoffMax
		}
	}
	return d
}

// Model is the model a source's sessions go to: the client and the tier
// PickModel chose for it.
type Model struct {
	Client    llm.Client
	Candidate Candidate
}

// RunOptions configure one extraction run.
type RunOptions struct {
	// Enabled is dev_memory.enabled: off, Run reads, calls and writes
	// nothing.
	Enabled bool
	// Scan is how logs are read (sources, targets, backfill window).
	Scan Options
	// Models are the chosen model per source; a source without one is
	// skipped with ReasonNoMatchingModel and its files keep their
	// position, so a model configured later still reads them.
	Models map[Tool]Model
	// DailyCalls caps calls a day (≤ 0: DefaultDailyCalls).
	DailyCalls int
	// Trigger names who ran it (nightly, manual).
	Trigger string
	// WaitOnBackoff waits out a backoff (the nightly job); without it a
	// run stops at the first backoff (tars memory dev run --once).
	WaitOnBackoff bool
	// Deadline: no wait may end past it (zero: none).
	Deadline time.Time
	// Sleep waits d or until ctx ends; nil is a real timer.
	Sleep func(ctx context.Context, d time.Duration) error
	// Now is the clock; nil is time.Now. Location is the day's time zone;
	// nil is time.Local.
	Now      func() time.Time
	Location *time.Location
}

// DefaultDailyCalls is the daily call cap when none is set (decision M6).
const DefaultDailyCalls = 40

// Run reads new sessions from the saved positions, sends each kept one
// once to its source's model, keeps the notes that pass Verify, and saves
// a file's position only past sessions that were processed or skipped for
// good: a failed call, the cap, a backoff stop or a source without a model
// leaves the position at that session for a later night. It appends one
// RunRecord (counts only) and returns it.
func Run(ctx context.Context, opts RunOptions) (RunRecord, error) {
	if !opts.Enabled {
		return RunRecord{}, ErrDisabled
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	loc := opts.Location
	if loc == nil {
		loc = time.Local
	}
	sleep := opts.Sleep
	if sleep == nil {
		sleep = sleepCtx
	}
	limit := opts.DailyCalls
	if limit <= 0 {
		limit = DefaultDailyCalls
	}
	workspace := opts.Scan.Workspace
	started := now()
	rec := RunRecord{At: started.UTC(), Trigger: opts.Trigger, Dropped: map[DropReason]int{}, Skipped: map[Reason]int{}}

	release, err := acquireLock(workspace, started)
	if err != nil {
		return rec, err
	}
	defer release()

	finish := func(code string, err error) (RunRecord, error) {
		rec.Error = code
		if appendErr := AppendRun(workspace, rec); appendErr != nil && err == nil {
			err = appendErr
		}
		return rec, err
	}

	state, err := LoadState(workspace, started.In(loc).Format("2006-01-02"))
	if err != nil {
		return finish("state_unreadable", err)
	}
	forgotten, err := LoadForgotten(workspace)
	if err != nil {
		return finish("forgotten_unreadable", err)
	}
	if rec.NotesPruned, err = PruneNotes(workspace, started); err != nil {
		return finish("prune_failed", err)
	}

	scanOpts := opts.Scan
	scanOpts.DryRun = false
	scanOpts.DeferCursors = true
	if scanOpts.Now == nil {
		scanOpts.Now = now
	}
	report, err := Scan(ctx, scanOpts)
	if err != nil {
		return finish("scan_failed", err)
	}
	rec.SessionsRead = len(report.Kept)
	for _, src := range report.Sources {
		for r, n := range src.Skipped {
			if n > 0 {
				rec.Skipped[r] += n
			}
		}
	}

	byPath := map[string][]Kept{}
	for _, k := range report.Kept {
		byPath[k.Path] = append(byPath[k.Path], k)
	}
	positions := make([]FilePos, 0, len(report.Files))
	for _, fp := range report.Files {
		hold := fp.Hold
		holdAt := func(offset int64) {
			if offset < hold {
				hold = offset
			}
		}
		kept := byPath[fp.Path]
		fileDone := false
		for _, k := range kept {
			if fileDone || rec.Stopped != "" {
				holdAt(k.Session.Offset)
				continue
			}
			if state.failedToday(fp.Path) {
				rec.Skipped[ReasonFailedToday]++
				holdAt(k.Session.Offset)
				continue
			}
			model, ok := opts.Models[k.Session.Tool]
			if !ok || model.Client == nil {
				rec.Skipped[ReasonNoMatchingModel]++
				holdAt(k.Session.Offset)
				continue
			}
			if state.Calls >= limit {
				rec.Stopped, rec.StoppedAtCap = StopCap, true
				holdAt(k.Session.Offset)
				continue
			}
			if wait := state.RetryAfter.Sub(now()); wait > 0 {
				switch {
				case !opts.WaitOnBackoff:
					rec.Stopped = StopBackoff
				case !opts.Deadline.IsZero() && now().Add(wait).After(opts.Deadline):
					rec.Stopped = StopDeadline
				default:
					if err := sleep(ctx, wait); err != nil {
						rec.Stopped = StopCancelled
					}
				}
				if rec.Stopped != "" {
					holdAt(k.Session.Offset)
					continue
				}
			}
			if ctx.Err() != nil {
				rec.Stopped = StopCancelled
				holdAt(k.Session.Offset)
				continue
			}
			state.Calls++
			rec.Calls++
			notes, err := Extract(ctx, model.Client, k.Repo, k.Session.Tool, k.Reduced.Text)
			if err != nil {
				holdAt(k.Session.Offset)
				fileDone = true
				if ctx.Err() != nil {
					rec.Stopped = StopCancelled
					_ = SaveState(workspace, state)
					continue
				}
				rec.FailedCalls++
				state.FailCount++
				state.RetryAfter = now().Add(BackoffDuration(state.FailCount))
				state.FailedFiles = append(state.FailedFiles, fp.Path)
				_ = SaveState(workspace, state)
				continue
			}
			state.FailCount = 0
			state.RetryAfter = time.Time{}
			_ = SaveState(workspace, state)
			verified, dropped := Verify(notes, k.Reduced.Text, forgotten)
			for r, n := range dropped {
				rec.Dropped[r] += n
			}
			stored := make([]StoredNote, 0, len(verified))
			at := now().UTC()
			for _, n := range verified {
				stored = append(stored, StoredNote{
					ID: NoteID(k.Session.Tool, k.Session.ID, n.Text), Kind: n.Kind, Text: n.Text, Quote: n.Quote, Scope: n.Scope,
					Tool: k.Session.Tool, SessionID: k.Session.ID, SessionEnd: k.Session.End.UTC(), ExtractedAt: at,
				})
			}
			added, err := AddNotes(workspace, k.Repo, stored)
			if err != nil {
				// Not stored: read the session again on a later night.
				holdAt(k.Session.Offset)
				fileDone = true
				continue
			}
			rec.NotesKept += added
		}
		positions = append(positions, FilePos{Tool: fp.Tool, Path: fp.Path, Hold: hold, Had: fp.Had})
	}
	if _, err := CommitCursors(workspace, positions); err != nil {
		return finish("cursors_unsaved", err)
	}
	if err := SaveState(workspace, state); err != nil {
		return finish("state_unsaved", err)
	}
	return finish("", nil)
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

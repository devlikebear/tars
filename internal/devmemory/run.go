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
	// DailyCalls caps calls a day (≤ 0: DefaultDailyCalls); extraction
	// and matching calls share it.
	DailyCalls int
	// ConfirmSessions is how many distinct sessions confirm a memory
	// (dev_memory.confirm_sessions; ≤ 0: DefaultConfirmSessions).
	ConfirmSessions int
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
	if err := WithMemoryLock(workspace, func() error {
		var pruneErr error
		rec.NotesPruned, pruneErr = PruneNotes(workspace, started)
		return pruneErr
	}); err != nil {
		return finish("prune_failed", err)
	}
	gate := &callGate{ctx: ctx, opts: &opts, state: &state, rec: &rec, limit: limit, now: now, sleep: sleep, workspace: workspace}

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
			if !gate.ready() {
				holdAt(k.Session.Offset)
				continue
			}
			gate.called()
			notes, err := Extract(ctx, model.Client, k.Repo, k.Session.Tool, k.Reduced.Text)
			if err != nil {
				holdAt(k.Session.Offset)
				fileDone = true
				if ctx.Err() != nil {
					rec.Stopped = StopCancelled
					_ = SaveState(workspace, state)
					continue
				}
				state.FailedFiles = append(state.FailedFiles, fp.Path)
				gate.failed()
				continue
			}
			gate.succeeded()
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
			var added int
			err = WithMemoryLock(workspace, func() error {
				var addErr error
				added, addErr = AddNotes(workspace, k.Repo, stored)
				return addErr
			})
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
	if err := consolidate(ctx, gate, opts, forgotten); err != nil {
		_ = SaveState(workspace, state)
		return finish("consolidate_failed", err)
	}
	if err := SaveState(workspace, state); err != nil {
		return finish("state_unsaved", err)
	}
	return finish("", nil)
}

// callGate is the daily cap and backoff that extraction and matching
// calls share: one State, one count, one failure streak.
type callGate struct {
	ctx       context.Context
	opts      *RunOptions
	state     *State
	rec       *RunRecord
	limit     int
	now       func() time.Time
	sleep     func(context.Context, time.Duration) error
	workspace string
}

// ready reports whether a call may be made now. At the cap, in a backoff
// the run does not wait out, past the deadline or when cancelled it sets
// rec.Stopped and every later call is refused too.
func (g *callGate) ready() bool {
	if g.rec.Stopped != "" {
		return false
	}
	if g.state.Calls >= g.limit {
		g.rec.Stopped, g.rec.StoppedAtCap = StopCap, true
		return false
	}
	if wait := g.state.RetryAfter.Sub(g.now()); wait > 0 {
		switch {
		case !g.opts.WaitOnBackoff:
			g.rec.Stopped = StopBackoff
		case !g.opts.Deadline.IsZero() && g.now().Add(wait).After(g.opts.Deadline):
			g.rec.Stopped = StopDeadline
		default:
			if err := g.sleep(g.ctx, wait); err != nil {
				g.rec.Stopped = StopCancelled
			}
		}
		if g.rec.Stopped != "" {
			return false
		}
	}
	if g.ctx.Err() != nil {
		g.rec.Stopped = StopCancelled
		return false
	}
	return true
}

// called counts one call against the day's cap.
func (g *callGate) called() {
	g.state.Calls++
	g.rec.Calls++
}

// failed records a failed call: the streak grows and the backoff starts.
func (g *callGate) failed() {
	g.rec.FailedCalls++
	g.state.FailCount++
	g.state.RetryAfter = g.now().Add(BackoffDuration(g.state.FailCount))
	_ = SaveState(g.workspace, *g.state)
}

// succeeded ends the failure streak.
func (g *callGate) succeeded() {
	g.state.FailCount = 0
	g.state.RetryAfter = time.Time{}
	_ = SaveState(g.workspace, *g.state)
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

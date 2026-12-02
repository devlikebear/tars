package cron

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// NotStartedRetry is how long a job that did not start waits before it is
// tried again, so a refusal that lasts is not repeated on every tick.
const NotStartedRetry = 15 * time.Minute

// NotStartedError is a run refused before any of its work started. Its job
// is kept as it was: no run is recorded, it is not deleted, and it does not
// count as a failure. Only a refusal that changed nothing may use it.
type NotStartedError struct {
	// Code names the refusal. A different code starts a new period.
	Code string
	Err  error
}

// NotStarted wraps err, the reason a run was refused before it started.
func NotStarted(code string, err error) error {
	return &NotStartedError{Code: strings.TrimSpace(code), Err: err}
}

func (e *NotStartedError) Error() string { return e.Err.Error() }
func (e *NotStartedError) Unwrap() error { return e.Err }

// NotStartedState is saved on a job while its runs are refused before they
// start. It ends with a run that starts or with any other error.
type NotStartedState struct {
	Code   string    `json:"code"`
	Reason string    `json:"reason"`
	Since  time.Time `json:"since"`
}

// MarkNotStarted records that a run of job id did not start. isNew is true
// only for the first refusal of a period, so a caller tells a person once,
// also across restarts.
func (s *Store) MarkNotStarted(id string, at time.Time, refusal *NotStartedError) (job Job, isNew bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.markNotStartedLocked(id, at, refusal)
}

func (s *Store) markNotStartedLocked(id string, at time.Time, refusal *NotStartedError) (Job, bool, error) {
	if refusal == nil {
		return Job{}, false, errors.New("no refusal")
	}
	jobs, err := s.load()
	if err != nil {
		return Job{}, false, err
	}
	for i := range jobs {
		if jobs[i].ID != id {
			continue
		}
		at = at.UTC()
		isNew := jobs[i].NotStarted == nil || jobs[i].NotStarted.Code != refusal.Code
		if isNew {
			jobs[i].NotStarted = &NotStartedState{Code: refusal.Code, Reason: strings.TrimSpace(refusal.Error()), Since: at}
		}
		// A caller marks the same attempt again, sometimes with an earlier
		// time: the wait is never shortened.
		changed := isNew
		if until := at.Add(NotStartedRetry); jobs[i].BackoffUntil == nil || jobs[i].BackoffUntil.Before(until) {
			jobs[i].BackoffUntil = &until
			changed = true
		}
		if !changed {
			return jobs[i], false, nil
		}
		jobs[i].UpdatedAt = at
		if err := s.save(jobs); err != nil {
			return Job{}, false, err
		}
		return jobs[i], isNew, nil
	}
	return Job{}, false, fmt.Errorf("job not found: %s", id)
}

// PausedError is a run refused before it started for a reason that will not
// clear by itself, such as a session only a focus pipeline may use. Unlike
// NotStartedError, the job is turned off (Enabled false) with the reason in
// Paused, so it stays off until a person turns it on again. It is kept, and
// nothing is recorded as a run.
type PausedError struct {
	Code string
	Err  error
}

// Paused wraps err, the lasting reason a run was refused before it started.
func Paused(code string, err error) error {
	return &PausedError{Code: strings.TrimSpace(code), Err: err}
}

func (e *PausedError) Error() string { return e.Err.Error() }
func (e *PausedError) Unwrap() error { return e.Err }

// MarkPaused turns job id off for refusal. isNew is true only when this
// paused it, so a caller tells a person once.
func (s *Store) MarkPaused(id string, at time.Time, refusal *PausedError) (job Job, isNew bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.markPausedLocked(id, at, refusal)
}

func (s *Store) markPausedLocked(id string, at time.Time, refusal *PausedError) (Job, bool, error) {
	if refusal == nil {
		return Job{}, false, errors.New("no refusal")
	}
	jobs, err := s.load()
	if err != nil {
		return Job{}, false, err
	}
	for i := range jobs {
		if jobs[i].ID != id {
			continue
		}
		if !jobs[i].Enabled && jobs[i].Paused != nil && jobs[i].Paused.Code == refusal.Code {
			return jobs[i], false, nil
		}
		at = at.UTC()
		jobs[i].Enabled = false
		jobs[i].Paused = &NotStartedState{Code: refusal.Code, Reason: strings.TrimSpace(refusal.Error()), Since: at}
		jobs[i].NotStarted = nil
		jobs[i].UpdatedAt = at
		if err := s.save(jobs); err != nil {
			return Job{}, false, err
		}
		return jobs[i], true, nil
	}
	return Job{}, false, fmt.Errorf("job not found: %s", id)
}

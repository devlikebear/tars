package cron

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/devlikebear/tars/internal/atomicwrite"
	"github.com/devlikebear/tars/internal/textutil"
)

const defaultRunHistoryLimit = 200

type Job struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Prompt   string `json:"prompt"`
	Schedule string `json:"schedule"`
	// Timezone is the zone a cron expression's hours are read in: an IANA
	// name or LocalTimezone. Empty means UTC — jobs saved before this field
	// existed ran that way and keep doing so until their schedule is edited.
	Timezone            string          `json:"timezone,omitempty"`
	Enabled             bool            `json:"enabled"`
	SessionID           string          `json:"session_id,omitempty"`
	SessionTarget       string          `json:"session_target,omitempty"`
	WakeMode            string          `json:"wake_mode,omitempty"`
	DeliveryMode        string          `json:"delivery_mode,omitempty"`
	Payload             json.RawMessage `json:"payload,omitempty"`
	DeleteAfterRun      bool            `json:"delete_after_run,omitempty"`
	LastRunAt           *time.Time      `json:"last_run_at,omitempty"`
	LastRunError        string          `json:"last_run_error,omitempty"`
	ConsecutiveFailures int             `json:"consecutive_failures,omitempty"`
	BackoffUntil        *time.Time      `json:"backoff_until,omitempty"`
	// NotStarted is set while runs are refused before they start.
	NotStarted *NotStartedState `json:"not_started,omitempty"`
	// Paused is set when TARS turned the job off because its runs can never
	// start (see Paused). Enabled is false then; turning it on clears this.
	Paused    *NotStartedState `json:"paused,omitempty"`
	CreatedAt time.Time        `json:"created_at"`
	UpdatedAt time.Time        `json:"updated_at"`
}

type RunRecord struct {
	JobID    string    `json:"job_id"`
	RanAt    time.Time `json:"ran_at"`
	Response string    `json:"response,omitempty"`
	Error    string    `json:"error,omitempty"`
	Created  time.Time `json:"created_at"`
}

type CreateInput struct {
	Name              string
	Prompt            string
	Schedule          string
	Enabled           bool
	HasEnable         bool
	SessionID         string
	SessionTarget     string
	WakeMode          string
	DeliveryMode      string
	Payload           json.RawMessage
	DeleteAfterRun    bool
	HasDeleteAfterRun bool
}

type UpdateInput struct {
	Name           *string
	Prompt         *string
	Schedule       *string
	Enabled        *bool
	SessionID      *string
	SessionTarget  *string
	WakeMode       *string
	DeliveryMode   *string
	Payload        *json.RawMessage
	DeleteAfterRun *bool
}

type StoreOptions struct {
	RunHistoryLimit int
}

type Store struct {
	// checkSessions refuses a job aimed at a session it may not use; nil
	// allows every session (SetSessionCheck).
	checkSessions func(job Job) error

	mu              sync.Mutex
	dir             string
	path            string
	runsDir         string
	runHistoryLimit int
	running         map[string]struct{}
}

func NewStore(workspaceDir string) *Store {
	return NewStoreWithOptions(workspaceDir, StoreOptions{})
}

func NewStoreWithOptions(workspaceDir string, opts StoreOptions) *Store {
	limit := opts.RunHistoryLimit
	if limit <= 0 {
		limit = defaultRunHistoryLimit
	}
	dir := filepath.Join(workspaceDir, "cron")
	return &Store{
		dir:             dir,
		path:            filepath.Join(dir, "jobs.json"),
		runsDir:         filepath.Join(dir, "runs"),
		runHistoryLimit: limit,
		running:         map[string]struct{}{},
	}
}

// SetSessionCheck makes Create and Update refuse a job the check refuses:
// one aimed at a session it may not use, which can depend on what the job
// runs. Set it before the store is shared.
func (s *Store) SetSessionCheck(check func(job Job) error) {
	s.checkSessions = check
}

func (s *Store) checkJobSessions(job Job) error {
	if s.checkSessions == nil {
		return nil
	}
	return s.checkSessions(job)
}

func (s *Store) WorkspaceDir() string {
	if s == nil {
		return ""
	}
	return filepath.Dir(s.dir)
}

func (s *Store) RunHistoryLimit() int {
	if s == nil {
		return defaultRunHistoryLimit
	}
	if s.runHistoryLimit <= 0 {
		return defaultRunHistoryLimit
	}
	return s.runHistoryLimit
}

func (s *Store) List() ([]Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

func (s *Store) Create(name, prompt string) (Job, error) {
	return s.CreateWithOptions(CreateInput{
		Name:      name,
		Prompt:    prompt,
		Schedule:  "",
		Enabled:   true,
		HasEnable: true,
	})
}

func (s *Store) CreateWithOptions(input CreateInput) (Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	name := strings.TrimSpace(input.Name)
	prompt := strings.TrimSpace(input.Prompt)
	if prompt == "" {
		return Job{}, fmt.Errorf("prompt is required")
	}
	if name == "" {
		name = defaultJobName(prompt)
	}
	schedule, err := normalizeSchedule(input.Schedule)
	if err != nil {
		return Job{}, err
	}
	enabled := true
	if input.HasEnable {
		enabled = input.Enabled
	}
	sessionTarget, err := normalizeSessionTarget(input.SessionTarget)
	if err != nil {
		return Job{}, err
	}
	sessionID := normalizeSessionID(input.SessionID)
	wakeMode, err := normalizeWakeMode(input.WakeMode)
	if err != nil {
		return Job{}, err
	}
	deliveryMode, err := normalizeDeliveryMode(input.DeliveryMode, sessionTarget, sessionID)
	if err != nil {
		return Job{}, err
	}
	payload, err := normalizePayload(input.Payload)
	if err != nil {
		return Job{}, err
	}

	jobs, err := s.load()
	if err != nil {
		return Job{}, err
	}
	now := time.Now().UTC()
	job := Job{
		ID:             newJobID(),
		Name:           name,
		Prompt:         prompt,
		Schedule:       schedule,
		Timezone:       LocalTimezone,
		Enabled:        enabled,
		SessionID:      sessionID,
		SessionTarget:  sessionTarget,
		WakeMode:       wakeMode,
		DeliveryMode:   deliveryMode,
		Payload:        payload,
		DeleteAfterRun: resolveDefaultDeleteAfterRun(schedule, input.DeleteAfterRun, input.HasDeleteAfterRun),
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := s.checkJobSessions(job); err != nil {
		return Job{}, err
	}
	jobs = append(jobs, job)
	if err := s.save(jobs); err != nil {
		return Job{}, err
	}
	return job, nil
}

func (s *Store) Get(id string) (Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	jobs, err := s.load()
	if err != nil {
		return Job{}, err
	}
	for _, job := range jobs {
		if job.ID == id {
			return job, nil
		}
	}
	return Job{}, fmt.Errorf("job not found: %s", id)
}

func (s *Store) Update(id string, input UpdateInput) (Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	jobs, err := s.load()
	if err != nil {
		return Job{}, err
	}
	for i := range jobs {
		if jobs[i].ID != id {
			continue
		}
		updated := jobs[i]
		if err := applyUpdateInput(&updated, input); err != nil {
			return Job{}, err
		}
		// Only what aims the job, what it runs, or turning it on is checked:
		// a paused job can still be renamed.
		if input.SessionID != nil || input.SessionTarget != nil || input.Payload != nil || (input.Enabled != nil && *input.Enabled) {
			if err := s.checkJobSessions(updated); err != nil {
				return Job{}, err
			}
		}
		updated.UpdatedAt = time.Now().UTC()
		jobs[i] = updated
		if err := s.save(jobs); err != nil {
			return Job{}, err
		}
		return jobs[i], nil
	}
	return Job{}, fmt.Errorf("job not found: %s", id)
}

func applyUpdateInput(job *Job, input UpdateInput) error {
	if job == nil {
		return fmt.Errorf("job is required")
	}
	if input.Name != nil {
		value, err := requiredTrimmedValue(*input.Name, "name is required")
		if err != nil {
			return err
		}
		job.Name = value
	}
	if input.Prompt != nil {
		value, err := requiredTrimmedValue(*input.Prompt, "prompt is required")
		if err != nil {
			return err
		}
		job.Prompt = value
	}
	if input.Schedule != nil {
		schedule, err := normalizeSchedule(*input.Schedule)
		if err != nil {
			return err
		}
		job.Schedule = schedule
		if strings.TrimSpace(job.Timezone) == "" {
			job.Timezone = LocalTimezone
		}
	}
	if input.Enabled != nil {
		job.Enabled = *input.Enabled
		if job.Enabled {
			job.Paused = nil // A person turned it back on.
		}
	}
	if input.SessionID != nil {
		job.SessionID = normalizeSessionID(*input.SessionID)
		if strings.TrimSpace(job.DeliveryMode) == "" {
			job.DeliveryMode, _ = normalizeDeliveryMode("", job.SessionTarget, job.SessionID)
		}
	}
	if input.SessionTarget != nil {
		sessionTarget, err := normalizeSessionTarget(*input.SessionTarget)
		if err != nil {
			return err
		}
		job.SessionTarget = sessionTarget
		if strings.TrimSpace(job.DeliveryMode) == "" {
			job.DeliveryMode, _ = normalizeDeliveryMode("", sessionTarget, job.SessionID)
		}
	}
	if input.WakeMode != nil {
		wakeMode, err := normalizeWakeMode(*input.WakeMode)
		if err != nil {
			return err
		}
		job.WakeMode = wakeMode
	}
	if input.DeliveryMode != nil {
		deliveryMode, err := normalizeDeliveryMode(*input.DeliveryMode, job.SessionTarget, job.SessionID)
		if err != nil {
			return err
		}
		job.DeliveryMode = deliveryMode
	}
	if input.Payload != nil {
		payload, err := normalizePayload(*input.Payload)
		if err != nil {
			return err
		}
		job.Payload = payload
	}
	if input.DeleteAfterRun != nil {
		job.DeleteAfterRun = *input.DeleteAfterRun
	}
	return nil
}

func requiredTrimmedValue(raw string, message string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New(message)
	}
	return trimmed, nil
}

func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	jobs, err := s.load()
	if err != nil {
		return err
	}
	filtered := make([]Job, 0, len(jobs))
	found := false
	for _, job := range jobs {
		if job.ID == id {
			found = true
			continue
		}
		filtered = append(filtered, job)
	}
	if !found {
		return fmt.Errorf("job not found: %s", id)
	}
	if err := s.save(filtered); err != nil {
		return err
	}
	delete(s.running, id)
	return s.deleteRunFile(id)
}

// MarkRunResult records a run's result. A run that did not start (see
// NotStarted) only marks its job and keeps it, even a one-time job.
func (s *Store) MarkRunResult(id string, ranAt time.Time, response string, runErr error) (Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var paused *PausedError
	if errors.As(runErr, &paused) {
		job, _, err := s.markPausedLocked(id, ranAt, paused)
		return job, err
	}
	var refusal *NotStartedError
	if errors.As(runErr, &refusal) {
		job, _, err := s.markNotStartedLocked(id, ranAt, refusal)
		return job, err
	}

	jobs, err := s.load()
	if err != nil {
		return Job{}, err
	}
	for i := range jobs {
		if jobs[i].ID != id {
			continue
		}
		ran := ranAt.UTC()
		jobs[i].LastRunAt = &ran
		jobs[i].NotStarted = nil
		if runErr != nil {
			jobs[i].LastRunError = strings.TrimSpace(runErr.Error())
			jobs[i].ConsecutiveFailures++
			backoff := computeBackoffDuration(jobs[i].Schedule, jobs[i].ConsecutiveFailures)
			until := ran.Add(backoff)
			jobs[i].BackoffUntil = &until
		} else {
			jobs[i].LastRunError = ""
			jobs[i].ConsecutiveFailures = 0
			jobs[i].BackoffUntil = nil
		}
		jobs[i].UpdatedAt = ran
		record := RunRecord{
			JobID:    id,
			RanAt:    ran,
			Response: strings.TrimSpace(response),
			Error:    jobs[i].LastRunError,
			Created:  ran,
		}
		if err := s.appendRunRecord(record); err != nil {
			return Job{}, err
		}
		if jobs[i].DeleteAfterRun {
			filtered := make([]Job, 0, len(jobs)-1)
			for _, job := range jobs {
				if job.ID != id {
					filtered = append(filtered, job)
				}
			}
			if err := s.save(filtered); err != nil {
				return Job{}, err
			}
			delete(s.running, id)
			_ = s.deleteRunFile(id)
			return jobs[i], nil
		}
		if err := s.save(jobs); err != nil {
			return Job{}, err
		}
		return jobs[i], nil
	}
	return Job{}, fmt.Errorf("job not found: %s", id)
}

func (s *Store) ListRuns(id string, limit int) ([]RunRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	runs, err := s.loadRuns(id)
	if err != nil {
		return nil, err
	}
	limit = clampRunListLimit(limit, len(runs))
	filtered := make([]RunRecord, 0, limit)
	for i := len(runs) - 1; i >= 0; i-- {
		filtered = append(filtered, runs[i])
		if len(filtered) >= limit {
			break
		}
	}
	return filtered, nil
}

func clampRunListLimit(limit int, available int) int {
	if limit <= 0 {
		limit = 50
	}
	if available < 0 {
		available = 0
	}
	if limit > available {
		return available
	}
	return limit
}

func (s *Store) TryStartRun(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.running[id]; exists {
		return false
	}
	s.running[id] = struct{}{}
	return true
}

func (s *Store) FinishRun(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.running, id)
}

func (s *Store) load() ([]Job, error) {
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return nil, fmt.Errorf("create cron directory: %w", err)
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return []Job{}, nil
		}
		return nil, fmt.Errorf("read cron jobs: %w", err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return []Job{}, nil
	}
	var jobs []Job
	if err := json.Unmarshal(data, &jobs); err != nil {
		return nil, fmt.Errorf("decode cron jobs: %w", err)
	}
	for i := range jobs {
		jobs[i].SessionID = normalizeSessionID(jobs[i].SessionID)
		normalized, err := normalizeSessionTarget(jobs[i].SessionTarget)
		if err != nil {
			normalized = "isolated"
		}
		jobs[i].SessionTarget = normalized
		if mode, err := normalizeWakeMode(jobs[i].WakeMode); err == nil {
			jobs[i].WakeMode = mode
		} else {
			jobs[i].WakeMode = "agent_loop"
		}
		if mode, err := normalizeDeliveryMode(jobs[i].DeliveryMode, jobs[i].SessionTarget, jobs[i].SessionID); err == nil {
			jobs[i].DeliveryMode = mode
		} else {
			if strings.TrimSpace(jobs[i].SessionID) != "" || strings.EqualFold(jobs[i].SessionTarget, "main") {
				jobs[i].DeliveryMode = "session"
			} else {
				jobs[i].DeliveryMode = "daily_log"
			}
		}
		payload, err := normalizePayload(jobs[i].Payload)
		if err == nil {
			jobs[i].Payload = payload
		}
	}
	sort.Slice(jobs, func(i, j int) bool {
		return jobs[i].CreatedAt.Before(jobs[j].CreatedAt)
	})
	return jobs, nil
}

func (s *Store) save(jobs []Job) error {
	payload, err := json.MarshalIndent(jobs, "", "  ")
	if err != nil {
		return fmt.Errorf("encode cron jobs: %w", err)
	}
	if err := atomicwrite.Write(s.path, append(payload, '\n')); err != nil {
		return fmt.Errorf("write cron jobs: %w", err)
	}
	return nil
}

func (s *Store) loadRuns(jobID string) ([]RunRecord, error) {
	if err := os.MkdirAll(s.runsDir, 0o755); err != nil {
		return nil, fmt.Errorf("create cron runs directory: %w", err)
	}
	f, err := os.Open(runPath(s.runsDir, jobID))
	if err != nil {
		if os.IsNotExist(err) {
			return []RunRecord{}, nil
		}
		return nil, fmt.Errorf("open cron runs: %w", err)
	}
	defer f.Close()

	records := make([]RunRecord, 0, 64)
	var decodeErr error
	scanErr := textutil.EachLine(f, func(raw []byte) error {
		line := bytes.TrimSpace(raw)
		if len(line) == 0 {
			return nil
		}
		var rec RunRecord
		if err := json.Unmarshal(line, &rec); err != nil {
			decodeErr = fmt.Errorf("decode cron run: %w", err)
			return decodeErr
		}
		records = append(records, rec)
		return nil
	})
	if decodeErr != nil {
		return nil, decodeErr
	}
	if scanErr != nil {
		return nil, fmt.Errorf("scan cron runs: %w", scanErr)
	}
	return records, nil
}

func (s *Store) appendRunRecord(record RunRecord) error {
	if err := os.MkdirAll(s.runsDir, 0o755); err != nil {
		return fmt.Errorf("create cron runs directory: %w", err)
	}
	path := runPath(s.runsDir, record.JobID)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("open cron runs: %w", err)
	}
	data, err := json.Marshal(record)
	if err != nil {
		_ = f.Close()
		return fmt.Errorf("encode cron run: %w", err)
	}
	if _, err := f.Write(append(data, '\n')); err != nil {
		_ = f.Close()
		return fmt.Errorf("write cron run: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close cron runs: %w", err)
	}
	return s.pruneRunFile(path, s.runHistoryLimit)
}

func (s *Store) pruneRunFile(path string, limit int) error {
	if limit <= 0 {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read cron runs: %w", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) <= limit {
		return nil
	}
	keep := lines[len(lines)-limit:]
	rewritten := strings.Join(keep, "\n") + "\n"
	if err := atomicwrite.Write(path, []byte(rewritten)); err != nil {
		return fmt.Errorf("write pruned cron runs: %w", err)
	}
	return nil
}

func (s *Store) deleteRunFile(jobID string) error {
	err := os.Remove(runPath(s.runsDir, jobID))
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("delete cron run file: %w", err)
	}
	return nil
}

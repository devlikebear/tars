package workstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSchedulerPromotesDependenciesAndAllowsOneClaim(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := openTestStore(t, filepath.Join(t.TempDir(), "ledger.db"))
	work := mustCreateWork(t, store, "workspace-scheduler", "scheduler-dag")
	first := mustCreateScheduledStep(t, store, work, "first", 1)
	second := mustCreateScheduledStep(t, store, work, "second", 2)
	if err := store.AddStepDependency(ctx, AddStepDependencyInput{
		WorkspaceID: work.WorkspaceID,
		WorkID:      work.ID,
		StepID:      second.ID,
		DependsOnID: first.ID,
		ActorID:     "planner",
	}); err != nil {
		t.Fatalf("add dependency: %v", err)
	}
	for _, step := range []Step{first, second} {
		if _, err := store.ConfigureStepSchedule(ctx, ConfigureStepScheduleInput{
			WorkspaceID: work.WorkspaceID,
			WorkID:      work.ID,
			StepID:      step.ID,
			Policy: StepSchedulePolicy{
				MaxAttempts:     2,
				RetryLimit:      1,
				EscalationState: WorkStateReview,
			},
			ActorID: "scheduler",
		}); err != nil {
			t.Fatalf("configure step %s: %v", step.ID, err)
		}
	}

	promoted, err := store.PromoteReadySteps(ctx, PromoteReadyStepsInput{
		WorkspaceID: work.WorkspaceID,
		WorkID:      work.ID,
		ActorID:     "scheduler",
	})
	if err != nil {
		t.Fatalf("promote ready steps: %v", err)
	}
	if len(promoted) != 1 || promoted[0].ID != first.ID || promoted[0].State != WorkStateReady {
		t.Fatalf("first promotion = %+v, want only first ready", promoted)
	}

	claim, err := store.ClaimReadyStep(ctx, ClaimReadyStepInput{
		WorkspaceID:   work.WorkspaceID,
		WorkID:        work.ID,
		WorkerID:      "worker-a",
		Adapter:       "local",
		LeaseDuration: time.Minute,
		ActorID:       "scheduler",
	})
	if err != nil {
		t.Fatalf("claim first step: %v", err)
	}
	if claim.Step.ID != first.ID || claim.Step.State != WorkStateRunning || claim.Attempt.Status != AttemptStatusRunning || claim.Schedule.LeaseOwner != "worker-a" {
		t.Fatalf("claim = %+v", claim)
	}
	if _, err := store.ClaimReadyStep(ctx, ClaimReadyStepInput{
		WorkspaceID: work.WorkspaceID,
		WorkID:      work.ID,
		WorkerID:    "worker-b",
		Adapter:     "local",
		ActorID:     "scheduler",
	}); !errors.Is(err, ErrNoReadyStep) {
		t.Fatalf("competing claim error = %v, want ErrNoReadyStep", err)
	}
	if _, err := store.HeartbeatStepClaim(ctx, HeartbeatStepClaimInput{
		WorkspaceID:   work.WorkspaceID,
		WorkID:        work.ID,
		StepID:        first.ID,
		AttemptID:     claim.Attempt.ID,
		WorkerID:      "worker-b",
		LeaseDuration: time.Minute,
		ActorID:       "worker-b",
	}); !errors.Is(err, ErrClaimConflict) {
		t.Fatalf("foreign heartbeat error = %v, want ErrClaimConflict", err)
	}
	if _, err := store.HeartbeatStepClaim(ctx, HeartbeatStepClaimInput{
		WorkspaceID:   work.WorkspaceID,
		WorkID:        work.ID,
		StepID:        first.ID,
		AttemptID:     claim.Attempt.ID,
		WorkerID:      "worker-a",
		LeaseDuration: 2 * time.Minute,
		ActorID:       "worker-a",
	}); err != nil {
		t.Fatalf("heartbeat claim: %v", err)
	}
	resolution, err := store.CompleteStepAttempt(ctx, CompleteStepAttemptInput{
		WorkspaceID: work.WorkspaceID,
		WorkID:      work.ID,
		StepID:      first.ID,
		AttemptID:   claim.Attempt.ID,
		WorkerID:    "worker-a",
		Succeeded:   true,
		ActorID:     "worker-a",
	})
	if err != nil {
		t.Fatalf("complete first step: %v", err)
	}
	if resolution.Step.State != WorkStateDone || resolution.Attempt.Status != AttemptStatusSucceeded || resolution.Disposition != StepDispositionDone {
		t.Fatalf("completion = %+v", resolution)
	}

	promoted, err = store.PromoteReadySteps(ctx, PromoteReadyStepsInput{
		WorkspaceID: work.WorkspaceID,
		WorkID:      work.ID,
		ActorID:     "scheduler",
	})
	if err != nil {
		t.Fatalf("promote dependent step: %v", err)
	}
	if len(promoted) != 1 || promoted[0].ID != second.ID {
		t.Fatalf("dependent promotion = %+v, want second", promoted)
	}

	projection, err := store.GetWorkProjection(ctx, work.WorkspaceID, work.ID)
	if err != nil {
		t.Fatalf("get scheduler projection: %v", err)
	}
	if len(projection.Schedules) != 2 || projection.Schedules[0].StepID != first.ID || projection.Schedules[1].StepID != second.ID {
		t.Fatalf("scheduler projection schedules = %+v", projection.Schedules)
	}
	for _, eventType := range []EventType{
		EventTypeStepReady,
		EventTypeStepClaimed,
		EventTypeStepHeartbeat,
		EventTypeAttemptCompleted,
		EventTypeStepCompleted,
	} {
		if !hasEventType(projection.Events, eventType) {
			t.Fatalf("scheduler events missing %q: %+v", eventType, projection.Events)
		}
	}
}

func TestDoctorReportsBrokenSchedulerClaim(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := openTestStore(t, filepath.Join(t.TempDir(), "ledger.db"))
	work := mustCreateWork(t, store, "workspace-doctor-scheduler", "doctor-scheduler")
	step := mustCreateScheduledStep(t, store, work, "broken", 1)
	if _, err := store.ConfigureStepSchedule(ctx, ConfigureStepScheduleInput{
		WorkspaceID: work.WorkspaceID,
		WorkID:      work.ID,
		StepID:      step.ID,
		Policy:      StepSchedulePolicy{MaxAttempts: 1, EscalationState: WorkStateReview},
		ActorID:     "scheduler",
	}); err != nil {
		t.Fatalf("configure schedule: %v", err)
	}
	if _, err := store.db.ExecContext(ctx, `
		UPDATE step_schedules
		SET lease_owner = 'ghost', lease_expires_at = ?, active_attempt_id = NULL
		WHERE step_id = ?
	`, time.Now().Add(time.Minute).UnixMilli(), step.ID); err != nil {
		t.Fatalf("corrupt schedule claim: %v", err)
	}

	report, err := store.Doctor(ctx, work.WorkspaceID)
	if err != nil {
		t.Fatalf("doctor broken schedule: %v", err)
	}
	if report.Healthy || !hasDoctorIssue(report, "invalid_schedule_claim", "step_schedule", step.ID) {
		t.Fatalf("broken schedule doctor report = %+v", report)
	}
}

func TestSchedulerReleaseRequeuesWithoutConsumingPolicyCycle(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := openTestStore(t, filepath.Join(t.TempDir(), "ledger.db"))
	work := mustCreateWork(t, store, "workspace-release", "scheduler-release")
	step := mustCreateScheduledStep(t, store, work, "release", 1)
	if _, err := store.ConfigureStepSchedule(ctx, ConfigureStepScheduleInput{
		WorkspaceID: work.WorkspaceID, WorkID: work.ID, StepID: step.ID,
		Policy:  StepSchedulePolicy{MaxAttempts: 2, RetryLimit: 1, EscalationState: WorkStateReview},
		ActorID: "scheduler",
	}); err != nil {
		t.Fatalf("configure release schedule: %v", err)
	}
	if _, err := store.PromoteReadySteps(ctx, PromoteReadyStepsInput{WorkspaceID: work.WorkspaceID, WorkID: work.ID, ActorID: "scheduler"}); err != nil {
		t.Fatalf("promote release step: %v", err)
	}
	claim := mustClaimStep(t, store, work, "worker-release", time.Minute)
	released, err := store.ReleaseStepClaim(ctx, ReleaseStepClaimInput{
		WorkspaceID: work.WorkspaceID, WorkID: work.ID, StepID: step.ID,
		AttemptID: claim.Attempt.ID, WorkerID: "worker-release", ActorID: "worker-release",
		Reason: "graceful worker shutdown",
	})
	if err != nil {
		t.Fatalf("release step claim: %v", err)
	}
	if released.Step.State != WorkStateReady || released.Attempt.Status != AttemptStatusCancelled || released.Schedule.CycleAttemptCount != 0 {
		t.Fatalf("released claim = %+v", released)
	}
	reclaimed := mustClaimStep(t, store, work, "worker-next", time.Minute)
	if reclaimed.Attempt.Number != 2 || reclaimed.Schedule.CycleAttemptCount != 1 {
		t.Fatalf("claim after release = %+v", reclaimed)
	}
}

func TestSchedulerCancelTerminatesActiveClaim(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := openTestStore(t, filepath.Join(t.TempDir(), "ledger.db"))
	work := mustCreateWork(t, store, "workspace-cancel", "scheduler-cancel")
	step := mustCreateScheduledStep(t, store, work, "cancel", 1)
	if _, err := store.ConfigureStepSchedule(ctx, ConfigureStepScheduleInput{
		WorkspaceID: work.WorkspaceID, WorkID: work.ID, StepID: step.ID,
		Policy: StepSchedulePolicy{MaxAttempts: 1, EscalationState: WorkStateReview}, ActorID: "scheduler",
	}); err != nil {
		t.Fatalf("configure cancelled schedule: %v", err)
	}
	if _, err := store.PromoteReadySteps(ctx, PromoteReadyStepsInput{WorkspaceID: work.WorkspaceID, WorkID: work.ID, ActorID: "scheduler"}); err != nil {
		t.Fatalf("promote cancelled step: %v", err)
	}
	claim := mustClaimStep(t, store, work, "worker-cancel", time.Minute)
	cancelled, err := store.CancelScheduledStep(ctx, CancelScheduledStepInput{
		WorkspaceID: work.WorkspaceID, WorkID: work.ID, StepID: step.ID,
		ActorID: "operator", Reason: "operator cancelled work",
	})
	if err != nil {
		t.Fatalf("cancel scheduled step: %v", err)
	}
	if cancelled.Step.State != WorkStateCancelled || cancelled.Attempt.ID != claim.Attempt.ID || cancelled.Attempt.Status != AttemptStatusCancelled || cancelled.Schedule.LeaseOwner != "" {
		t.Fatalf("cancelled claim = %+v", cancelled)
	}
	if _, err := store.HeartbeatStepClaim(ctx, HeartbeatStepClaimInput{
		WorkspaceID: work.WorkspaceID, WorkID: work.ID, StepID: step.ID,
		AttemptID: claim.Attempt.ID, WorkerID: "worker-cancel", ActorID: "worker-cancel",
	}); !errors.Is(err, ErrClaimConflict) {
		t.Fatalf("heartbeat after cancel error=%v want ErrClaimConflict", err)
	}
}

func TestSchedulerReopensActiveClaimAndReclaimsAfterExpiry(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "ledger.db")
	var nowMu sync.Mutex
	now := time.Date(2026, time.August, 2, 14, 0, 0, 0, time.UTC)
	nowFn := func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return now
	}
	store, err := Open(ctx, databasePath, Options{Now: nowFn})
	if err != nil {
		t.Fatalf("open recovery store: %v", err)
	}
	work := mustCreateWork(t, store, "workspace-reopen", "scheduler-reopen")
	step := mustCreateScheduledStep(t, store, work, "reopen", 1)
	if _, err := store.ConfigureStepSchedule(ctx, ConfigureStepScheduleInput{
		WorkspaceID: work.WorkspaceID, WorkID: work.ID, StepID: step.ID,
		Policy: StepSchedulePolicy{MaxAttempts: 2, RetryLimit: 1, EscalationState: WorkStateReview}, ActorID: "scheduler",
	}); err != nil {
		t.Fatalf("configure reopened schedule: %v", err)
	}
	if _, err := store.PromoteReadySteps(ctx, PromoteReadyStepsInput{WorkspaceID: work.WorkspaceID, WorkID: work.ID, ActorID: "scheduler"}); err != nil {
		t.Fatalf("promote reopened step: %v", err)
	}
	claim := mustClaimStep(t, store, work, "external-worker", time.Minute)
	if err := store.Close(); err != nil {
		t.Fatalf("close claimed store: %v", err)
	}

	reopened, err := Open(ctx, databasePath, Options{Now: nowFn})
	if err != nil {
		t.Fatalf("reopen claimed store: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	if _, err := reopened.HeartbeatStepClaim(ctx, HeartbeatStepClaimInput{
		WorkspaceID: work.WorkspaceID, WorkID: work.ID, StepID: step.ID,
		AttemptID: claim.Attempt.ID, WorkerID: "external-worker", LeaseDuration: time.Minute, ActorID: "external-worker",
	}); err != nil {
		t.Fatalf("heartbeat reopened external claim: %v", err)
	}
	nowMu.Lock()
	now = now.Add(2 * time.Minute)
	nowMu.Unlock()
	reclaimed, err := reopened.ReclaimExpiredStepClaims(ctx, ReclaimExpiredStepClaimsInput{
		WorkspaceID: work.WorkspaceID, WorkID: work.ID, ActorID: "recovery", Reason: "restarted worker unavailable",
	})
	if err != nil {
		t.Fatalf("reclaim reopened claim: %v", err)
	}
	if len(reclaimed) != 1 || reclaimed[0].Attempt.ID != claim.Attempt.ID || reclaimed[0].Step.State != WorkStateReady {
		t.Fatalf("reopened reclaim = %+v", reclaimed)
	}
}

func TestSchedulerTransitionBoundariesSurviveReopen(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "ledger.db")
	store, err := Open(ctx, databasePath, Options{})
	if err != nil {
		t.Fatalf("open transition-boundary store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	reopen := func(boundary string) {
		t.Helper()
		if err := store.Close(); err != nil {
			t.Fatalf("close after %s: %v", boundary, err)
		}
		store, err = Open(ctx, databasePath, Options{})
		if err != nil {
			t.Fatalf("reopen after %s: %v", boundary, err)
		}
	}

	work := mustCreateWork(t, store, "workspace-boundaries", "scheduler-boundaries")
	step := mustCreateScheduledStep(t, store, work, "boundary-step", 1)
	if _, err := store.ConfigureStepSchedule(ctx, ConfigureStepScheduleInput{
		WorkspaceID: work.WorkspaceID, WorkID: work.ID, StepID: step.ID,
		Policy:  StepSchedulePolicy{MaxAttempts: 2, RetryLimit: 1, EscalationState: WorkStateReview},
		ActorID: "scheduler",
	}); err != nil {
		t.Fatalf("configure boundary schedule: %v", err)
	}
	reopen("schedule configuration")
	projection, err := store.GetWorkProjection(ctx, work.WorkspaceID, work.ID)
	if err != nil || projection.Work.State != WorkStateRunning || projection.Steps[0].State != WorkStateTodo {
		t.Fatalf("configured projection=%+v err=%v", projection, err)
	}

	if _, err := store.PromoteReadySteps(ctx, PromoteReadyStepsInput{
		WorkspaceID: work.WorkspaceID, WorkID: work.ID, ActorID: "scheduler",
	}); err != nil {
		t.Fatalf("promote boundary step: %v", err)
	}
	reopen("ready promotion")
	projection, err = store.GetWorkProjection(ctx, work.WorkspaceID, work.ID)
	if err != nil || projection.Steps[0].State != WorkStateReady || len(projection.Attempts) != 0 {
		t.Fatalf("ready projection=%+v err=%v", projection, err)
	}

	firstClaim := mustClaimStep(t, store, work, "boundary-worker", time.Minute)
	reopen("atomic claim")
	projection, err = store.GetWorkProjection(ctx, work.WorkspaceID, work.ID)
	if err != nil || projection.Steps[0].State != WorkStateRunning || len(projection.Attempts) != 1 || projection.Attempts[0].Status != AttemptStatusRunning {
		t.Fatalf("claimed projection=%+v err=%v", projection, err)
	}
	if _, err := store.HeartbeatStepClaim(ctx, HeartbeatStepClaimInput{
		WorkspaceID: work.WorkspaceID, WorkID: work.ID, StepID: step.ID,
		AttemptID: firstClaim.Attempt.ID, WorkerID: "boundary-worker",
		LeaseDuration: time.Minute, ActorID: "boundary-worker",
	}); err != nil {
		t.Fatalf("heartbeat reopened claim: %v", err)
	}
	reopen("heartbeat")

	firstResolution, err := store.CompleteStepAttempt(ctx, CompleteStepAttemptInput{
		WorkspaceID: work.WorkspaceID, WorkID: work.ID, StepID: step.ID,
		AttemptID: firstClaim.Attempt.ID, WorkerID: "boundary-worker",
		Succeeded: false, ErrorText: "retry after restart", ActorID: "boundary-worker",
	})
	if err != nil || firstResolution.Disposition != StepDispositionRetry {
		t.Fatalf("resolve first boundary attempt=%+v err=%v", firstResolution, err)
	}
	reopen("retry decision")
	projection, err = store.GetWorkProjection(ctx, work.WorkspaceID, work.ID)
	if err != nil || projection.Work.State != WorkStateRunning || projection.Steps[0].State != WorkStateReady || projection.Attempts[0].Status != AttemptStatusFailed {
		t.Fatalf("retry projection=%+v err=%v", projection, err)
	}

	secondClaim := mustClaimStep(t, store, work, "boundary-worker-next", time.Minute)
	reopen("retry claim")
	if secondClaim.Attempt.Number != 2 {
		t.Fatalf("retry attempt number=%d want=2", secondClaim.Attempt.Number)
	}
	secondResolution, err := store.CompleteStepAttempt(ctx, CompleteStepAttemptInput{
		WorkspaceID: work.WorkspaceID, WorkID: work.ID, StepID: step.ID,
		AttemptID: secondClaim.Attempt.ID, WorkerID: "boundary-worker-next",
		Succeeded: true, ActorID: "boundary-worker-next",
	})
	if err != nil || secondResolution.Disposition != StepDispositionDone {
		t.Fatalf("resolve second boundary attempt=%+v err=%v", secondResolution, err)
	}
	currentWork, err := store.GetWork(ctx, work.WorkspaceID, work.ID)
	if err != nil {
		t.Fatalf("get boundary work before completion: %v", err)
	}
	if _, err := store.TransitionWork(ctx, TransitionWorkInput{
		WorkspaceID: work.WorkspaceID, WorkID: work.ID, ToState: WorkStateDone,
		ExpectedVersion: currentWork.Version, ActorID: "scheduler", Reason: "all durable steps completed",
	}); err != nil {
		t.Fatalf("complete boundary work: %v", err)
	}
	reopen("terminal completion")

	projection, err = store.GetWorkProjection(ctx, work.WorkspaceID, work.ID)
	if err != nil {
		t.Fatalf("get terminal boundary projection: %v", err)
	}
	if projection.Work.State != WorkStateDone || projection.Steps[0].State != WorkStateDone || len(projection.Attempts) != 2 || projection.Attempts[0].Status != AttemptStatusFailed || projection.Attempts[1].Status != AttemptStatusSucceeded {
		t.Fatalf("terminal boundary projection=%+v", projection)
	}
	for index, event := range projection.Events {
		if index > 0 && event.Sequence <= projection.Events[index-1].Sequence {
			t.Fatalf("event sequence is not strictly ordered at %d: %+v", index, projection.Events)
		}
	}
	for _, eventType := range []EventType{
		EventTypeStepScheduleConfigured, EventTypeStepReady, EventTypeStepClaimed,
		EventTypeStepHeartbeat, EventTypeStepRetryScheduled, EventTypeStepCompleted,
	} {
		if !hasEventType(projection.Events, eventType) {
			t.Fatalf("reopened projection missing event %q: %+v", eventType, projection.Events)
		}
	}
}

func TestSchedulerStopsAtBudgetBoundary(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := openTestStore(t, filepath.Join(t.TempDir(), "ledger.db"))
	work := mustCreateWork(t, store, "workspace-budget", "scheduler-budget")
	step := mustCreateScheduledStep(t, store, work, "budget", 1)
	if _, err := store.ConfigureStepSchedule(ctx, ConfigureStepScheduleInput{
		WorkspaceID: work.WorkspaceID, WorkID: work.ID, StepID: step.ID,
		Policy: StepSchedulePolicy{
			MaxAttempts: 2, RetryLimit: 1, MaxTokens: 100, EscalationState: WorkStateReview,
		},
		ActorID: "scheduler",
	}); err != nil {
		t.Fatalf("configure budget schedule: %v", err)
	}
	if _, err := store.PromoteReadySteps(ctx, PromoteReadyStepsInput{WorkspaceID: work.WorkspaceID, WorkID: work.ID, ActorID: "scheduler"}); err != nil {
		t.Fatalf("promote budget step: %v", err)
	}
	claim := mustClaimStep(t, store, work, "worker-budget", time.Minute)
	resolution, err := store.CompleteStepAttempt(ctx, CompleteStepAttemptInput{
		WorkspaceID: work.WorkspaceID, WorkID: work.ID, StepID: step.ID,
		AttemptID: claim.Attempt.ID, WorkerID: "worker-budget", Succeeded: false,
		ErrorText: "token budget reached", Usage: StepAttemptUsage{Tokens: 100}, ActorID: "worker-budget",
	})
	if err != nil {
		t.Fatalf("complete budget attempt: %v", err)
	}
	if resolution.Disposition != StepDispositionReview || resolution.Step.State != WorkStateReview {
		t.Fatalf("budget boundary resolution = %+v", resolution)
	}
}

func TestSchedulerCompletionGateRejectsWorkerReportedAndSelfVerifiedSuccess(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := openTestStore(t, filepath.Join(t.TempDir(), "ledger.db"))

	tests := []struct {
		name        string
		proofs      func(t *testing.T, work Work, step Step, claim StepClaim)
		wantState   WorkState
		wantOutcome StepDisposition
	}{
		{
			name: "worker report only",
			proofs: func(t *testing.T, work Work, step Step, claim StepClaim) {
				t.Helper()
				if _, err := store.CreateProof(ctx, CreateProofInput{
					WorkspaceID: work.WorkspaceID, WorkID: work.ID, StepID: step.ID, AttemptID: claim.Attempt.ID,
					IdempotencyKey: claim.Attempt.ID + ":reported", Kind: "test",
					Status: ProofStatusReported, Origin: ProofOriginWorkerReport,
					Summary: "worker says tests passed", ReporterID: "worker-1", ActorID: "worker-1",
				}); err != nil {
					t.Fatalf("create worker report: %v", err)
				}
			},
			wantState: WorkStateReview, wantOutcome: StepDispositionReview,
		},
		{
			name: "worker verifies itself",
			proofs: func(t *testing.T, work Work, step Step, claim StepClaim) {
				t.Helper()
				if _, err := store.CreateProof(ctx, CreateProofInput{
					WorkspaceID: work.WorkspaceID, WorkID: work.ID, StepID: step.ID, AttemptID: claim.Attempt.ID,
					IdempotencyKey: claim.Attempt.ID + ":self", Kind: "test",
					Status: ProofStatusPassed, Origin: ProofOriginIndependentVerifier,
					Summary: "self verification", ReporterID: "worker-1", VerifierID: "worker-1",
					Verifier: "command", EnvironmentJSON: json.RawMessage(`{"runner":"same-process"}`),
					SubjectDigest: "sha256:self", Rationale: "claimed success", ActorID: "worker-1",
				}); err != nil {
					t.Fatalf("create self verification: %v", err)
				}
			},
			wantState: WorkStateReview, wantOutcome: StepDispositionReview,
		},
		{
			name: "independent verifier passes",
			proofs: func(t *testing.T, work Work, step Step, claim StepClaim) {
				t.Helper()
				if _, err := store.CreateProof(ctx, CreateProofInput{
					WorkspaceID: work.WorkspaceID, WorkID: work.ID, StepID: step.ID, AttemptID: claim.Attempt.ID,
					IdempotencyKey: claim.Attempt.ID + ":independent", Kind: "test",
					Status: ProofStatusPassed, Origin: ProofOriginIndependentVerifier,
					Summary: "independent tests passed", ReporterID: "worker-1", VerifierID: "verifier-1",
					Verifier: "command", EnvironmentJSON: json.RawMessage(`{"runner":"isolated-verifier"}`),
					SubjectDigest: "sha256:verified", Rationale: "exit code 0", ActorID: "verifier-1",
				}); err != nil {
					t.Fatalf("create independent verification: %v", err)
				}
			},
			wantState: WorkStateDone, wantOutcome: StepDispositionDone,
		},
	}

	for index, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			work := mustCreateWork(t, store, "workspace-proof-gate", fmt.Sprintf("proof-gate-%d", index))
			step := mustCreateScheduledStep(t, store, work, fmt.Sprintf("step-%d", index), 1)
			if _, err := store.ConfigureStepSchedule(ctx, ConfigureStepScheduleInput{
				WorkspaceID: work.WorkspaceID, WorkID: work.ID, StepID: step.ID,
				Policy: StepSchedulePolicy{MaxAttempts: 1, EscalationState: WorkStateReview, Proof: StepProofPolicy{
					Required: true, Requirements: []ProofRequirement{{Kind: "test", Verifier: "command"}},
					FailureState: WorkStateReview,
				}}, ActorID: "scheduler",
			}); err != nil {
				t.Fatalf("configure proof gate: %v", err)
			}
			if _, err := store.PromoteReadySteps(ctx, PromoteReadyStepsInput{WorkspaceID: work.WorkspaceID, WorkID: work.ID, ActorID: "scheduler"}); err != nil {
				t.Fatalf("promote proof-gated step: %v", err)
			}
			claim := mustClaimStep(t, store, work, "worker-1", time.Minute)
			test.proofs(t, work, step, claim)
			resolution, err := store.CompleteStepAttempt(ctx, CompleteStepAttemptInput{
				WorkspaceID: work.WorkspaceID, WorkID: work.ID, StepID: step.ID,
				AttemptID: claim.Attempt.ID, WorkerID: "worker-1", Succeeded: true, ActorID: "scheduler",
			})
			if err != nil {
				t.Fatalf("complete proof-gated step: %v", err)
			}
			if resolution.Step.State != test.wantState || resolution.Disposition != test.wantOutcome {
				t.Fatalf("proof gate resolution = %+v, want state=%s disposition=%s", resolution, test.wantState, test.wantOutcome)
			}
		})
	}
}

func TestSchedulerRequiresRunningParentWork(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := openTestStore(t, filepath.Join(t.TempDir(), "ledger.db"))
	work, err := store.CreateWork(ctx, CreateWorkInput{
		WorkspaceID: "workspace-parent-state", Kind: "task", IdempotencyKey: "parent-state",
		Title: "parent-state", InitialState: WorkStateTodo, ActorID: "planner",
	})
	if err != nil {
		t.Fatalf("create parent-state work: %v", err)
	}
	step, err := store.CreateStep(ctx, CreateStepInput{
		WorkspaceID: work.WorkspaceID, WorkID: work.ID, IdempotencyKey: "parent-state-step",
		Title: "parent-state-step", State: WorkStateTodo, Position: 1, ActorID: "planner",
	})
	if err != nil {
		t.Fatalf("create parent-state step: %v", err)
	}
	if _, err := store.ConfigureStepSchedule(ctx, ConfigureStepScheduleInput{
		WorkspaceID: work.WorkspaceID, WorkID: work.ID, StepID: step.ID,
		Policy: StepSchedulePolicy{MaxAttempts: 1, EscalationState: WorkStateReview}, ActorID: "scheduler",
	}); err != nil {
		t.Fatalf("configure parent-state schedule: %v", err)
	}
	promoted, err := store.PromoteReadySteps(ctx, PromoteReadyStepsInput{WorkspaceID: work.WorkspaceID, WorkID: work.ID, ActorID: "scheduler"})
	if err != nil {
		t.Fatalf("promote while parent todo: %v", err)
	}
	if len(promoted) != 0 {
		t.Fatalf("promoted with todo parent = %+v", promoted)
	}
	work, err = store.TransitionWork(ctx, TransitionWorkInput{
		WorkspaceID: work.WorkspaceID, WorkID: work.ID, ToState: WorkStateRunning,
		ExpectedVersion: work.Version, ActorID: "scheduler", Reason: "scheduler started",
	})
	if err != nil {
		t.Fatalf("start parent work: %v", err)
	}
	if _, err := store.PromoteReadySteps(ctx, PromoteReadyStepsInput{WorkspaceID: work.WorkspaceID, WorkID: work.ID, ActorID: "scheduler"}); err != nil {
		t.Fatalf("promote running parent: %v", err)
	}
	if _, err := store.TransitionWork(ctx, TransitionWorkInput{
		WorkspaceID: work.WorkspaceID, WorkID: work.ID, ToState: WorkStateCancelled,
		ExpectedVersion: work.Version, ActorID: "operator", Reason: "cancel parent",
	}); err != nil {
		t.Fatalf("cancel parent work: %v", err)
	}
	if _, err := store.ClaimReadyStep(ctx, ClaimReadyStepInput{
		WorkspaceID: work.WorkspaceID, WorkID: work.ID, WorkerID: "worker", Adapter: "local", ActorID: "scheduler",
	}); !errors.Is(err, ErrNoReadyStep) {
		t.Fatalf("claim with cancelled parent error=%v want ErrNoReadyStep", err)
	}
}

func TestSchedulerCompetingWorkersCannotShareClaim(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := openTestStore(t, filepath.Join(t.TempDir(), "ledger.db"))
	work := mustCreateWork(t, store, "workspace-race", "scheduler-race")
	step := mustCreateScheduledStep(t, store, work, "only", 1)
	if _, err := store.ConfigureStepSchedule(ctx, ConfigureStepScheduleInput{
		WorkspaceID: work.WorkspaceID,
		WorkID:      work.ID,
		StepID:      step.ID,
		Policy:      StepSchedulePolicy{MaxAttempts: 1, EscalationState: WorkStateBlocked},
		ActorID:     "scheduler",
	}); err != nil {
		t.Fatalf("configure schedule: %v", err)
	}
	if _, err := store.PromoteReadySteps(ctx, PromoteReadyStepsInput{WorkspaceID: work.WorkspaceID, WorkID: work.ID, ActorID: "scheduler"}); err != nil {
		t.Fatalf("promote ready step: %v", err)
	}

	const competitors = 24
	var successes atomic.Int32
	var unexpected atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < competitors; i++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			_, claimErr := store.ClaimReadyStep(ctx, ClaimReadyStepInput{
				WorkspaceID:   work.WorkspaceID,
				WorkID:        work.ID,
				WorkerID:      "worker-" + string(rune('a'+worker)),
				Adapter:       "local",
				LeaseDuration: time.Minute,
				ActorID:       "scheduler",
			})
			switch {
			case claimErr == nil:
				successes.Add(1)
			case errors.Is(claimErr, ErrNoReadyStep):
			default:
				unexpected.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if successes.Load() != 1 || unexpected.Load() != 0 {
		t.Fatalf("competing claims successes=%d unexpected=%d", successes.Load(), unexpected.Load())
	}
	schedule, err := store.GetStepSchedule(ctx, work.WorkspaceID, work.ID, step.ID)
	if err != nil {
		t.Fatalf("get winning schedule: %v", err)
	}
	if schedule.LeaseOwner == "" || schedule.ActiveAttemptID == "" || schedule.AttemptCount != 1 {
		t.Fatalf("winning schedule = %+v", schedule)
	}
}

func TestSchedulerReclaimsAndEscalatesByBoundedPolicy(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	var nowMu sync.Mutex
	now := time.Date(2026, time.August, 2, 12, 0, 0, 0, time.UTC)
	store, err := Open(ctx, filepath.Join(t.TempDir(), "ledger.db"), Options{Now: func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return now
	}})
	if err != nil {
		t.Fatalf("open scheduler store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	advance := func(delta time.Duration) {
		nowMu.Lock()
		now = now.Add(delta)
		nowMu.Unlock()
	}

	work := mustCreateWork(t, store, "workspace-policy", "scheduler-policy")
	step := mustCreateScheduledStep(t, store, work, "bounded", 1)
	if _, err := store.ConfigureStepSchedule(ctx, ConfigureStepScheduleInput{
		WorkspaceID: work.WorkspaceID,
		WorkID:      work.ID,
		StepID:      step.ID,
		Policy: StepSchedulePolicy{
			MaxAttempts:     4,
			RetryLimit:      1,
			ReplanLimit:     1,
			DecomposeLimit:  1,
			MaxIterations:   8,
			MaxTokens:       1000,
			MaxCostUSD:      1,
			EscalationState: WorkStateReview,
		},
		ActorID: "scheduler",
	}); err != nil {
		t.Fatalf("configure bounded policy: %v", err)
	}
	if _, err := store.PromoteReadySteps(ctx, PromoteReadyStepsInput{WorkspaceID: work.WorkspaceID, WorkID: work.ID, ActorID: "scheduler"}); err != nil {
		t.Fatalf("promote policy step: %v", err)
	}

	claim := mustClaimStep(t, store, work, "worker-1", time.Second)
	advance(2 * time.Second)
	reclaimed, err := store.ReclaimExpiredStepClaims(ctx, ReclaimExpiredStepClaimsInput{
		WorkspaceID: work.WorkspaceID,
		WorkID:      work.ID,
		ActorID:     "recovery",
		Reason:      "worker lease expired",
	})
	if err != nil {
		t.Fatalf("reclaim expired claim: %v", err)
	}
	if len(reclaimed) != 1 || reclaimed[0].Attempt.ID != claim.Attempt.ID || reclaimed[0].Disposition != StepDispositionRetry || reclaimed[0].Step.State != WorkStateReady {
		t.Fatalf("first reclaim = %+v", reclaimed)
	}

	for attemptNumber, wantDisposition := range []StepDisposition{
		StepDispositionReplan,
		StepDispositionDecompose,
		StepDispositionReview,
	} {
		claim = mustClaimStep(t, store, work, "worker-policy", time.Minute)
		resolution, completeErr := store.CompleteStepAttempt(ctx, CompleteStepAttemptInput{
			WorkspaceID: work.WorkspaceID,
			WorkID:      work.ID,
			StepID:      step.ID,
			AttemptID:   claim.Attempt.ID,
			WorkerID:    "worker-policy",
			Succeeded:   false,
			ErrorText:   "attempt failed",
			Usage: StepAttemptUsage{
				Iterations: 1,
				Tokens:     100,
				CostUSD:    0.1,
			},
			ActorID: "worker-policy",
		})
		if completeErr != nil {
			t.Fatalf("complete failed attempt %d: %v", attemptNumber+2, completeErr)
		}
		if resolution.Disposition != wantDisposition {
			t.Fatalf("attempt %d disposition=%s want=%s", attemptNumber+2, resolution.Disposition, wantDisposition)
		}
	}

	schedule, err := store.GetStepSchedule(ctx, work.WorkspaceID, work.ID, step.ID)
	if err != nil {
		t.Fatalf("get escalated schedule: %v", err)
	}
	if schedule.LastDisposition != StepDispositionReview || schedule.BlockedReason != "attempt failed" || !schedule.HumanResumeRequired {
		t.Fatalf("escalated schedule = %+v", schedule)
	}
	resumed, err := store.ResumeScheduledStep(ctx, ResumeScheduledStepInput{
		WorkspaceID: work.WorkspaceID,
		WorkID:      work.ID,
		StepID:      step.ID,
		ActorID:     "operator",
		Reason:      "operator supplied missing context",
	})
	if err != nil {
		t.Fatalf("resume reviewed step: %v", err)
	}
	if resumed.Step.State != WorkStateReady || resumed.Schedule.HumanResumeRequired || resumed.Schedule.NextAction != StepExecutionActionExecute {
		t.Fatalf("resumed step = %+v", resumed)
	}
	claim = mustClaimStep(t, store, work, "worker-resumed", time.Minute)
	if claim.Attempt.Number != 5 {
		t.Fatalf("resumed attempt number=%d want=5", claim.Attempt.Number)
	}
	if claim.Schedule.CycleAttemptCount != 1 {
		t.Fatalf("resumed cycle attempt count=%d want=1", claim.Schedule.CycleAttemptCount)
	}
}

func mustCreateScheduledStep(t *testing.T, store *Store, work Work, key string, position int) Step {
	t.Helper()
	ensureScheduledWorkRunning(t, store, work)
	step, err := store.CreateStep(context.Background(), CreateStepInput{
		WorkspaceID:    work.WorkspaceID,
		WorkID:         work.ID,
		IdempotencyKey: "scheduler-step:" + key,
		Title:          key,
		State:          WorkStateTodo,
		Position:       position,
		ActorID:        "planner",
	})
	if err != nil {
		t.Fatalf("create scheduled step %s: %v", key, err)
	}
	return step
}

func ensureScheduledWorkRunning(t *testing.T, store *Store, work Work) {
	t.Helper()
	ctx := context.Background()
	current, err := store.GetWork(ctx, work.WorkspaceID, work.ID)
	if err != nil {
		t.Fatalf("get scheduled work: %v", err)
	}
	if current.State == WorkStateTriage {
		current, err = store.TransitionWork(ctx, TransitionWorkInput{
			WorkspaceID: current.WorkspaceID, WorkID: current.ID, ToState: WorkStateTodo,
			ExpectedVersion: current.Version, ActorID: "scheduler", Reason: "scheduler accepted work",
		})
		if err != nil {
			t.Fatalf("accept scheduled work: %v", err)
		}
	}
	if current.State == WorkStateTodo || current.State == WorkStateReady {
		if _, err := store.TransitionWork(ctx, TransitionWorkInput{
			WorkspaceID: current.WorkspaceID, WorkID: current.ID, ToState: WorkStateRunning,
			ExpectedVersion: current.Version, ActorID: "scheduler", Reason: "scheduler started work",
		}); err != nil {
			t.Fatalf("start scheduled work: %v", err)
		}
	}
}

func mustClaimStep(t *testing.T, store *Store, work Work, workerID string, lease time.Duration) StepClaim {
	t.Helper()
	claim, err := store.ClaimReadyStep(context.Background(), ClaimReadyStepInput{
		WorkspaceID:   work.WorkspaceID,
		WorkID:        work.ID,
		WorkerID:      workerID,
		Adapter:       "local",
		LeaseDuration: lease,
		ActorID:       "scheduler",
	})
	if err != nil {
		t.Fatalf("claim scheduled step: %v", err)
	}
	return claim
}

func hasEventType(events []Event, want EventType) bool {
	for _, event := range events {
		if event.Type == want {
			return true
		}
	}
	return false
}

// A step refused before it started waits for a person at once, in the state
// its policy names, with every retry left. Nothing new is stored: an older
// version reads the same columns.
func TestSchedulerNoRetryWaitsForAPerson(t *testing.T) {
	t.Parallel()
	for _, escalation := range []WorkState{WorkStateReview, WorkStateBlocked} {
		for _, noRetry := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, NoRetry %v", escalation, noRetry), func(t *testing.T) {
				t.Parallel()
				ctx := context.Background()
				store, err := Open(ctx, filepath.Join(t.TempDir(), "ledger.db"), Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = store.Close() })
				work := mustCreateWork(t, store, "workspace", "no-retry")
				step := mustCreateScheduledStep(t, store, work, "step", 1)
				if _, err := store.ConfigureStepSchedule(ctx, ConfigureStepScheduleInput{
					WorkspaceID: work.WorkspaceID, WorkID: work.ID, StepID: step.ID, ActorID: "scheduler",
					Policy: StepSchedulePolicy{MaxAttempts: 4, RetryLimit: 1, ReplanLimit: 1, DecomposeLimit: 1, EscalationState: escalation},
				}); err != nil {
					t.Fatal(err)
				}
				if _, err := store.PromoteReadySteps(ctx, PromoteReadyStepsInput{WorkspaceID: work.WorkspaceID, WorkID: work.ID, ActorID: "scheduler"}); err != nil {
					t.Fatal(err)
				}
				claim := mustClaimStep(t, store, work, "worker", time.Minute)
				resolution, err := store.CompleteStepAttempt(ctx, CompleteStepAttemptInput{
					WorkspaceID: work.WorkspaceID, WorkID: work.ID, StepID: step.ID, AttemptID: claim.Attempt.ID,
					WorkerID: "worker", ErrorText: "why", NoRetry: noRetry, ActorID: "scheduler",
				})
				if err != nil {
					t.Fatal(err)
				}
				if !noRetry {
					if resolution.Disposition != StepDispositionRetry || resolution.Step.State != WorkStateReady || resolution.Schedule.HumanResumeRequired {
						t.Fatalf("an ordinary failure = %+v", resolution)
					}
					return
				}
				if resolution.Step.State != escalation || !resolution.Schedule.HumanResumeRequired || resolution.Schedule.BlockedReason != "why" {
					t.Fatalf("refused = %+v", resolution)
				}
				_, err = store.ClaimReadyStep(ctx, ClaimReadyStepInput{
					WorkspaceID: work.WorkspaceID, WorkerID: "worker", Adapter: "local", LeaseDuration: time.Minute, ActorID: "scheduler",
				})
				if !errors.Is(err, ErrNoReadyStep) {
					t.Fatalf("claimed again: %v", err)
				}
				resumed, err := store.ResumeScheduledStep(ctx, ResumeScheduledStepInput{
					WorkspaceID: work.WorkspaceID, WorkID: work.ID, StepID: step.ID, ActorID: "person", Reason: "fixed",
				})
				if err != nil || resumed.Step.State != WorkStateReady || resumed.Schedule.CycleAttemptCount != 0 || resumed.Schedule.BlockedReason != "" {
					t.Fatalf("resumed = %+v, %v", resumed, err)
				}
			})
		}
	}
}

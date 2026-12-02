package tarsserver

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/devlikebear/tars/internal/cron"
	"github.com/devlikebear/tars/internal/session"
)

// A cron prompt job runs a model turn, so it may not run in or read a
// session whose focus pipeline cannot be read (see focus_turn_check.go).
// Such a run did not start: cron keeps the job as it was, waits
// cron.NotStartedRetry before it tries again, and tells a person once.
// Reminders run no model and are never refused here.

// checkCronSessions refuses a prompt job when any of sessionIDs may not run
// a turn. The error is a *cron.NotStartedError around a *sessionTurnError.
func checkCronSessions(store *session.Store, sessionIDs ...string) error {
	for _, id := range sessionIDs {
		if strings.TrimSpace(id) == "" {
			continue
		}
		if err := checkSessionTurn(store, id); err != nil {
			var refused *sessionTurnError
			if errors.As(err, &refused) && (refused.code == sessionPrivate || refused.code == errBotPipelineTurn.code) {
				// It never clears: turn the job off instead of trying again.
				return cron.Paused(refused.code, refused)
			}
			if errors.As(err, &refused) {
				return cron.NotStarted(refused.code, refused)
			}
			return err
		}
	}
	return nil
}

// checkCronReminder refuses a reminder only for a focus_private session,
// once its target is resolved: it runs no model, so an unreadable pipeline
// does not stop it.
func checkCronReminder(store *session.Store, sessionIDs ...string) error {
	for _, id := range sessionIDs {
		if err := refusePrivateSession(store, id, nil); err != nil {
			return cron.Paused(sessionPrivate, err)
		}
	}
	return nil
}

// cronSessionsNamed lists the sessions job names before they are resolved:
// the bound one, an explicit target, and main for "main" or "current". They
// are checked first, because an unreadable sessions folder makes a saved
// session look missing, which would fail the job as if it had run.
func cronSessionsNamed(job cron.Job, mainSessionID string) []string {
	ids := []string{job.SessionID}
	switch target := strings.TrimSpace(job.SessionTarget); {
	case target == "" || strings.EqualFold(target, "isolated"):
	case strings.EqualFold(target, "main") || strings.EqualFold(target, "current"):
		ids = append(ids, mainSessionID)
	default:
		ids = append(ids, target)
	}
	return ids
}

// withCronNotStartedNotice records a run that did not start on its job and
// tells a person when such a period begins: once, also across restarts, and
// again only after a real run or a different refusal. Every caller of the
// cron runner (the scheduler, the HTTP run and the cron_run tool) goes
// through it.
func withCronNotStartedNotice(
	runner func(context.Context, cron.Job) (string, error),
	store *cron.Store,
	emit func(context.Context, notificationEvent),
	now func() time.Time,
) func(context.Context, cron.Job) (string, error) {
	if runner == nil || store == nil {
		return runner
	}
	return func(ctx context.Context, job cron.Job) (string, error) {
		response, err := runner(ctx, job)
		var paused *cron.PausedError
		if errors.As(err, &paused) {
			if _, isNew, markErr := store.MarkPaused(job.ID, now(), paused); markErr == nil && isNew && emit != nil {
				evt := buildCronNotificationEvent(job, "warn", "Cron job turned off", "", "", job.SessionID)
				evt.Message = paused.Error() + " TARS turned the job off. Point it at another session, then turn it back on."
				emit(ctx, evt)
			}
			return response, err
		}
		var refusal *cron.NotStartedError
		if !errors.As(err, &refusal) {
			return response, err
		}
		if _, isNew, markErr := store.MarkNotStarted(job.ID, now(), refusal); markErr == nil && isNew && emit != nil {
			evt := buildCronNotificationEvent(job, "warn", "Cron job did not start", "", "", job.SessionID)
			evt.Message = refusal.Error() + " TARS keeps the job and tries again every 15 minutes."
			emit(ctx, evt)
		}
		return response, err
	}
}

// cronSessionCheck refuses a cron job bound to, or aimed at, a
// focus_private session, and a prompt job bound to or aimed at a bot
// pipeline's own session, when it is made, aimed or turned on
// (cron.Store.SetSessionCheck). A reminder still goes to a bot pipeline: it
// runs no model. "main" and "current" never name one.
func cronSessionCheck(store *session.Store) func(job cron.Job) error {
	return func(job cron.Job) error {
		prompt := cronReminderMessage(job) == ""
		for _, id := range cronSessionsNamed(cron.Job{SessionID: job.SessionID, SessionTarget: job.SessionTarget}, "") {
			if strings.TrimSpace(id) == "" {
				continue
			}
			if err := refusePrivateSession(store, id, nil); err != nil {
				return err
			}
			// A pipeline that cannot be read is left to the run's own check,
			// which keeps the job and tries again.
			if bots, err := focusBotPipeline(store, id); err == nil && prompt && bots {
				return errBotPipelineTurn
			}
		}
		return nil
	}
}

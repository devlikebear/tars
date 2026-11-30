package tarsserver

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/session"
)

// A session whose focus pipeline cannot be read must not run as an ordinary
// chat: the turn would have no stage, no gates and no verification. Every way
// to start a turn asks here first, before it changes anything. Cron prompts
// do not yet.
//
// Both refusals are 503 on purpose. The focus screen takes a 409 to mean that
// another turn runs and sends again at once, so a 409 that does not clear by
// itself would be resent without end, on installed phones too.
const (
	focusPipelineUnreadable = "focus_pipeline_unreadable"
	focusPipelineUnknown    = "focus_pipeline_unknown"
	focusPipelineMissing    = "focus_pipeline_missing"
)

// sessionTurnError is a turn refused because of its session's pipeline. Its
// text is fixed: never a path, a parser's error or what the file holds.
type sessionTurnError struct{ code, text string }

func (e *sessionTurnError) Error() string { return e.text }

// writeIfTurnRefused answers with err when it is a *sessionTurnError.
func writeIfTurnRefused(w http.ResponseWriter, err error) bool {
	var refused *sessionTurnError
	if !errors.As(err, &refused) {
		return false
	}
	writeError(w, http.StatusServiceUnavailable, refused.code, refused.text)
	return true
}

var (
	errFocusPipelineUnreadable = &sessionTurnError{focusPipelineUnreadable,
		"This session's focus task is saved, but this TARS cannot read it, so it did not continue. Keep the saved task. If a newer TARS saved it, update TARS; otherwise ask for help with it. You can keep working in another chat."}
	errFocusPipelineUnknown = &sessionTurnError{focusPipelineUnknown,
		"TARS cannot tell whether this session has a focus task, so it did not continue. Check that the disk and the TARS workspace can be read, then try again."}
	errFocusPipelineMissing = &sessionTurnError{focusPipelineMissing,
		"The focus task this turn belongs to is gone, so TARS did not continue."}
)

// readTurnPipeline reads the pipeline a turn in sessionID works for; ok is
// false for an ordinary session. The error is always a *sessionTurnError.
func readTurnPipeline(sessions *session.Store, sessionID string) (focuspipeline.Pipeline, bool, error) {
	sessionID = strings.TrimSpace(sessionID)
	store := focusStoreFor(sessions)
	if store == nil || sessionID == "" {
		return focuspipeline.Pipeline{}, false, nil
	}
	return decideTurnPipeline(
		func() (focuspipeline.Pipeline, bool, error) { return store.Get(sessionID) },
		func() (bool, error) { return store.Exists(sessionID) },
		func() bool {
			_, err := sessions.Get(sessionID)
			return errors.Is(err, session.ErrSessionNotFound)
		},
	)
}

// decideTurnPipeline is readTurnPipeline without the files. exists and gone
// (no such session) are asked only when get fails.
func decideTurnPipeline(get func() (focuspipeline.Pipeline, bool, error), exists func() (bool, error), gone func() bool) (focuspipeline.Pipeline, bool, error) {
	// The second try is for a file replaced or removed during the first.
	for range 2 {
		p, ok, err := get()
		if err == nil {
			return p, ok, nil
		}
		if errors.Is(err, focuspipeline.ErrInvalidSessionID) {
			return focuspipeline.Pipeline{}, false, nil
		}
	}
	if found, err := exists(); err != nil || !found {
		return focuspipeline.Pipeline{}, false, errFocusPipelineUnknown
	}
	if gone() {
		// A file left by a deleted session: the turn runs in another one.
		return focuspipeline.Pipeline{}, false, nil
	}
	return focuspipeline.Pipeline{}, false, errFocusPipelineUnreadable
}

// checkSessionTurn reports why no turn may run in sessionID, nil when one may.
func checkSessionTurn(sessions *session.Store, sessionID string) error {
	_, _, err := readTurnPipeline(sessions, sessionID)
	return err
}

// requireTurnPipeline reads a pipeline that must exist: that of a turn the
// server starts for it.
func requireTurnPipeline(sessions *session.Store, sessionID string) (focuspipeline.Pipeline, error) {
	p, ok, err := readTurnPipeline(sessions, sessionID)
	if err == nil && !ok {
		err = errFocusPipelineMissing
	}
	return p, err
}

// focusTurnOwnerKey carries, on a server turn's context, the session of the
// pipeline the turn works for: its own for the driver, the pipeline's for a
// Q&A or second opinion turn. No request sets it.
type focusTurnOwnerKey struct{}

func withFocusTurnOwner(ctx context.Context, sessionID string) context.Context {
	return context.WithValue(ctx, focusTurnOwnerKey{}, sessionID)
}

// checkChatTurn is checkSessionTurn for a chat turn and its owner.
func checkChatTurn(ctx context.Context, sessions *session.Store, sessionID string) error {
	if err := checkSessionTurn(sessions, sessionID); err != nil {
		return err
	}
	if owner, _ := ctx.Value(focusTurnOwnerKey{}).(string); owner != "" {
		_, err := requireTurnPipeline(sessions, owner)
		return err
	}
	return nil
}

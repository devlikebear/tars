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
type sessionTurnError struct {
	code, text string
	// status is the HTTP answer; 0 is 503.
	status int
}

func (e *sessionTurnError) Error() string { return e.text }

// writeIfTurnRefused answers with err when it is a *sessionTurnError.
func writeIfTurnRefused(w http.ResponseWriter, err error) bool {
	var refused *sessionTurnError
	if !errors.As(err, &refused) {
		return false
	}
	status := refused.status
	if status == 0 {
		status = http.StatusServiceUnavailable
	}
	writeError(w, status, refused.code, refused.text)
	return true
}

// sessionPrivate refuses a focus_private session: it belongs to a focus
// pipeline's own team, and only that pipeline's turns use it. It never
// clears, so it is a 403, never a 409 (a 409 is sent again at once).
const sessionPrivate = "session_private"

var errSessionPrivate = &sessionTurnError{sessionPrivate,
	"This session belongs to a focus task's own team, so it cannot be used here. Open the focus task instead.", http.StatusForbidden}

// refusePrivateSession reports errSessionPrivate for a focus_private
// session that access does not name. A session that cannot be read is left
// to the caller's own checks.
func refusePrivateSession(sessions *session.Store, sessionID string, access *session.PrivateAccess) error {
	if sessions == nil || strings.TrimSpace(sessionID) == "" {
		return nil
	}
	sess, err := sessions.Get(strings.TrimSpace(sessionID))
	if err != nil || !sess.IsPrivate() {
		return nil
	}
	if access != nil && access.Allows(sess) {
		return nil
	}
	return errSessionPrivate
}

// focusPrivateAccessKey carries the PrivateAccess a pipeline's own turn in
// a private session holds. Only server code sets it; no request can.
type focusPrivateAccessKey struct{}

func withPrivateTurnAccess(ctx context.Context, access session.PrivateAccess) context.Context {
	return context.WithValue(ctx, focusPrivateAccessKey{}, access)
}

func privateTurnAccess(ctx context.Context) *session.PrivateAccess {
	if access, ok := ctx.Value(focusPrivateAccessKey{}).(session.PrivateAccess); ok {
		return &access
	}
	return nil
}

var (
	errFocusPipelineUnreadable = &sessionTurnError{focusPipelineUnreadable,
		"This session's focus task is saved, but this TARS cannot read it, so it did not continue. Keep the saved task. If a newer TARS saved it, update TARS; otherwise ask for help with it. You can keep working in another chat.", 0}
	errFocusPipelineUnknown = &sessionTurnError{focusPipelineUnknown,
		"TARS cannot tell whether this session has a focus task, so it did not continue. Check that the disk and the TARS workspace can be read, then try again.", 0}
	errFocusPipelineMissing = &sessionTurnError{focusPipelineMissing,
		"The focus task this turn belongs to is gone, so TARS did not continue.", 0}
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
// It refuses every focus_private session: only checkChatTurn, with the
// pipeline's own access, allows one.
func checkSessionTurn(sessions *session.Store, sessionID string) error {
	if err := refusePrivateSession(sessions, sessionID, nil); err != nil {
		return err
	}
	// Cron, pulse, Telegram, agent runs and compaction never run in a bot
	// pipeline's own session (refuseBotPipelineSession), in any state.
	return refuseBotPipelineSession(sessions, sessionID)
}

// checkPipelineQuestion is checkSessionTurn for a question about a
// pipeline's card, which runs in the pipeline's Q&A session, never in its
// own: a bot pipeline is not refused here.
func checkPipelineQuestion(sessions *session.Store, sessionID string) error {
	if err := refusePrivateSession(sessions, sessionID, nil); err != nil {
		return err
	}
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
	if err := refusePrivateSession(sessions, sessionID, privateTurnAccess(ctx)); err != nil {
		return err
	}
	// A bot pipeline's own session runs only a turn in one of its bots'
	// conversations: the driver's, or a person's message routed there.
	if _, routed := ctx.Value(botConversationKey{}).(botConversation); !routed {
		if err := refuseBotPipelineSession(sessions, sessionID); err != nil {
			return err
		}
	} else if _, _, err := readTurnPipeline(sessions, sessionID); err != nil {
		return err
	}
	if owner, _ := ctx.Value(focusTurnOwnerKey{}).(string); owner != "" {
		_, err := requireTurnPipeline(sessions, owner)
		return err
	}
	return nil
}

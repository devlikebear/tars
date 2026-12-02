package tarsserver

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
)

// errBotAttempt refuses a bot's turn whose start could not be saved: its
// result could not be told from a late one, so it does not run.
var errBotAttempt = &sessionTurnError{"bot_attempt_unsaved",
	"This bot's turn could not be saved as started, so it did not run.", http.StatusServiceUnavailable}

// startFocusAttempt saves a bot's stage turn as started
// (focuspipeline.StartAttempt), just before its model call, and marks the
// turn with its attempt. Every other turn is left as it is.
func startFocusAttempt(state chatRunState, now time.Time) error {
	mark, conv := state.focusMark, state.conversation
	if mark == nil || conv == nil || conv.bot == "" {
		return nil
	}
	id, err := newAttemptID()
	if err != nil {
		return errBotAttempt
	}
	_, _, err = focusStoreFor(state.store).Update(state.sessionID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		return focuspipeline.StartAttempt(p, focuspipeline.Attempt{
			ID: id, TurnID: state.turnID, Worker: conv.bot, Stage: mark.Stage, Iteration: mark.Iteration,
		}, now)
	})
	if errors.Is(err, focuspipeline.ErrStaleAttempt) {
		return errFocusStaleTurnRefused
	}
	if err != nil {
		return errBotAttempt
	}
	mark.Attempt = id
	return nil
}

// errFocusStaleTurnRefused refuses a turn prepared for a stage that moved
// on before it started.
var errFocusStaleTurnRefused = &sessionTurnError{"focus_stage_moved",
	"The focus task moved on while this turn was being prepared, so it did not run.", http.StatusConflict}

func newAttemptID() (string, error) {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// errorText is err's text, "" for nil.
func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

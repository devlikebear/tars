package tarsserver

import (
	"errors"
	"strings"
	"time"

	"github.com/devlikebear/tars/internal/session"
	"github.com/devlikebear/tars/internal/usage"
	"github.com/rs/zerolog"
)

// The transcript is the conversation; the session a CLI provider keeps of its
// own (the upstream session) is a cache of it. A turn resumes that cache only
// while it holds every turn of the transcript, which means:
//
//   - the same provider kind made it (session.UpstreamSessionKind), and
//   - no turn has run anywhere else since: a turn on another kind, resumable
//     or not, and a turn that runs on the transcript alone (Telegram, pulse
//     auto-resume, an agent run writing here) drop the stored ID before they
//     are saved.
//
// Otherwise the turn starts fresh from the transcript and later turns resume
// what it started. The kind is enough to compare: a CLI provider takes no
// credentials or address from its alias (NewProvider gives it a model and a
// folder), so every alias of a kind runs the same program, signed in as
// itself, with the same saved sessions.

// resumableUpstreamSession returns the upstream session a turn on kind may
// resume, or "" to start fresh. Call it before the turn's message is saved.
func resumableUpstreamSession(sess session.Session, kind, transcriptPath string, tracker *usage.Tracker, logger zerolog.Logger) string {
	id := strings.TrimSpace(sess.UpstreamSessionID)
	if id == "" || !providerResumesUpstream(kind) {
		return ""
	}
	if sess.UpstreamSessionKind != "" {
		if sess.UpstreamSessionKind != kind {
			return ""
		}
		return id
	}
	messages, err := session.ReadMessages(transcriptPath)
	if err != nil {
		logger.Warn().Err(err).Str("session_id", sess.ID).Msg("read transcript for an upstream session saved without its kind failed")
		return ""
	}
	if !upstreamMadeByKind(kind, messages, tracker.SessionEntriesSince(sess.ID, sess.CreatedAt)) {
		logger.Info().Str("session_id", sess.ID).Str("provider", kind).
			Msg("upstream session saved without its kind is not proven safe to resume; starting fresh from the transcript")
		return ""
	}
	return id
}

// upstreamMadeByKind decides for an ID saved without its kind, from what was
// recorded at the time: the transcript has the turns but not their provider,
// the usage log has the provider of each turn's calls. It is true when kind
// ran the last turn and every recorded turn since its first one. Anything
// else — another kind in between, a turn made outside the upstream session,
// or a last turn the log does not have — is false: starting fresh costs one
// replay of the transcript, resuming wrongly loses turns.
func upstreamMadeByKind(kind string, messages []session.Message, calls []usage.Entry) bool {
	var first, last time.Time
	for _, call := range calls {
		// Only the turns' own calls carry tools; the goal judge's, for one,
		// are charged to the session too.
		if call.ToolCount == 0 || (call.Source != "chat" && call.Source != "pulse") {
			continue
		}
		switch {
		case call.Source == "chat" && call.Provider == kind:
			if first.IsZero() {
				first = call.Timestamp
			}
			last = call.Timestamp
		case !first.IsZero():
			return false
		}
	}
	if first.IsZero() {
		return false
	}
	for _, msg := range messages {
		if msg.Role != "user" {
			continue
		}
		// A call is logged when it ends, so after its turn's message.
		if msg.Timestamp.After(last) {
			return false
		}
		if (msg.Origin == "pulse" || msg.Origin == "agent_run") && msg.Timestamp.After(first) {
			return false
		}
	}
	return true
}

// settleUpstreamSession saves what was decided for a turn on kind: an ID it
// does not resume is dropped, one it resumes is marked with its kind. priorID
// is the ID read when preparing the turn began; if it was dropped or replaced
// since, the turn starts fresh. instructions is what to store with a resumed
// ID. It returns the ID the turn resumes.
func settleUpstreamSession(store upstreamStore, sessionID, priorID, kind, resumeID string, instructions map[string]string) (string, error) {
	swapped, err := store.SwapUpstreamSession(sessionID, priorID, kind, resumeID, instructions)
	if errors.Is(err, session.ErrSessionNotFound) {
		return "", nil // no record, so nothing to resume or drop
	}
	if err != nil {
		return "", err
	}
	if !swapped {
		return "", store.SetUpstreamSession(sessionID, "", "", nil)
	}
	return resumeID, nil
}

// rememberUpstreamSession stores the upstream session the turn ended on, with
// its kind and the instructions it has, so the next turn resumes it. Only a
// turn that succeeded delivered its instructions. An ID another turn dropped
// meanwhile stays dropped.
func rememberUpstreamSession(deps chatHandlerDeps, state chatRunState, upstream string, succeeded bool) {
	upstream = strings.TrimSpace(upstream)
	kind := state.llmResolution.Provider
	if state.store == nil || upstream == "" || !providerResumesUpstream(kind) {
		return
	}
	instructions := state.instructionPrints
	var err error
	if upstream == state.resumeID {
		if !succeeded || state.instructionPlan.block == "" {
			return // nothing new to save
		}
		_, err = state.upstream().SwapUpstreamSession(state.conversationID(), upstream, kind, upstream, instructions)
	} else {
		if !succeeded {
			instructions = undelivered(instructions)
		}
		if turnSavedAfter(state.transcriptPath, state.turnID) {
			// The new session began from a transcript without that turn.
			upstream = ""
		}
		err = state.upstream().SetUpstreamSession(state.conversationID(), kind, upstream, instructions)
	}
	if err != nil {
		// Non-fatal: the next turn will just start a fresh upstream
		// session instead of resuming. Log and continue.
		deps.logger.Debug().Str("session_id", state.sessionID).Str("upstream_session_id", upstream).Err(err).Msg("persist upstream session id failed")
	}
}

// turnSavedAfter reports whether something other than the turn whose user
// message is turnID saved a message since: Telegram, pulse and agent runs do
// not wait for a chat turn, which saves its own reply only once it is over.
// A transcript that cannot be read counts, since nothing rules one out.
func turnSavedAfter(transcriptPath, turnID string) bool {
	messages, err := session.ReadMessages(transcriptPath)
	if err != nil {
		return true
	}
	for i := len(messages) - 1; i >= 0 && messages[i].ID != turnID; i-- {
		if messages[i].Role == "user" || messages[i].Role == "assistant" {
			return true
		}
	}
	return false
}

// leaveUpstreamSession drops the session's upstream session for a turn that
// runs on the transcript alone, whatever its provider: call it before each
// message the upstream session will not have.
func leaveUpstreamSession(store *session.Store, sessionID string) error {
	err := store.SetUpstreamSession(sessionID, "", "", nil)
	if errors.Is(err, session.ErrSessionNotFound) {
		return nil // no record, so no upstream session to leave
	}
	return err
}

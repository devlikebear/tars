package tarsserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/devlikebear/tars/internal/llm"
)

// focusTurnSource names server-started focus turns in the ops approval
// queue and the automation audit.
const focusTurnSource = "focus"

// runServerChatTurn runs one chat turn the server starts itself (the focus
// driver's next turn, a Q&A question) through the same path as a console
// request: prepared state, turn feed, cancel registry, worktree lease, chat
// activity, checkpoint, persistence and the post-turn focus hook. Nobody
// reads the response; consoles follow it on GET /v1/chat/stream. ctx bounds
// the turn (the server lifetime) and carries the role the turn runs as
// (serverauth.WithRoleContext).
func runServerChatTurn(ctx context.Context, deps chatHandlerDeps, sessionID, message, consoleContext string) (llm.ChatResponse, error) {
	return runServerChatTurnAs(ctx, deps, sessionID, message, consoleContext, chatTurnOrigin{unattended: focusTurnSource})
}

// runServerChatTurnAs is runServerChatTurn for another origin (a Q&A turn
// is read-only and named focus_qa).
func runServerChatTurnAs(ctx context.Context, deps chatHandlerDeps, sessionID, message, consoleContext string, origin chatTurnOrigin) (llm.ChatResponse, error) {
	return runServerChatTurnWith(ctx, deps, sessionID, message, consoleContext, origin, nil, "")
}

// runServerChatTurnOnTier is runServerChatTurn on another tier for this
// turn only ("" is the session's own): a focus pipeline's execution turn
// (focus_exec_tier.go). The session's tier pin is never changed.
func runServerChatTurnOnTier(ctx context.Context, deps chatHandlerDeps, sessionID, message, tier string) (llm.ChatResponse, error) {
	return runServerChatTurnWith(ctx, deps, sessionID, message, "", chatTurnOrigin{unattended: focusTurnSource}, focusExecTierRequest(tier), "")
}

// runServerChatTurnOnEngine is runServerChatTurn on a registered engine
// for this turn (focus_engines.go): the engine or nothing.
func runServerChatTurnOnEngine(ctx context.Context, deps chatHandlerDeps, sessionID, message, engine string) (llm.ChatResponse, error) {
	return runServerChatTurnWith(ctx, deps, sessionID, message, "", chatTurnOrigin{unattended: focusTurnSource}, nil, engine)
}

func runServerChatTurnWith(ctx context.Context, deps chatHandlerDeps, sessionID, message, consoleContext string, origin chatTurnOrigin, tier *chatTierRecommendationPayload, engine string) (llm.ChatResponse, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		// An empty or stale id would start a new session.
		return llm.ChatResponse{}, errors.New("server turn needs a session id")
	}
	if deps.store == nil {
		return llm.ChatResponse{}, errors.New("server turn needs a session store")
	}
	if _, err := deps.store.Get(sessionID); err != nil {
		return llm.ChatResponse{}, fmt.Errorf("server turn: %w", err)
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, "/v1/chat", http.NoBody)
	if err != nil {
		return llm.ChatResponse{}, err
	}
	req := chatRequestPayload{SessionID: sessionID, Message: message, ConsoleContext: consoleContext, TierRecommendation: tier, engineRef: engine}
	return runChatTurn(discardResponseWriter{header: http.Header{}}, r, req, deps, origin)
}

// discardResponseWriter is the response of a turn nobody requested: its
// events still reach the turn feed.
type discardResponseWriter struct{ header http.Header }

func (d discardResponseWriter) Header() http.Header       { return d.header }
func (discardResponseWriter) Write(b []byte) (int, error) { return len(b), nil }
func (discardResponseWriter) WriteHeader(int)             {}

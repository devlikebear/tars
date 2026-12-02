package tarsserver

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/devlikebear/tars/internal/session"
)

// privateSessionGuard refuses, before any handler runs, a request that
// would change or act in a focus_private session (403 session_private):
//   - every method but GET, HEAD and OPTIONS under one session's admin path
//     (/v1/admin/sessions/{id}/...) and its public path (/v1/sessions/{id}),
//     however many handlers serve them;
//   - routes elsewhere that name the session in their query or body and
//     act in it: terminals (the WebSocket is a GET), git changes, skill
//     extraction and memory prefetch.
//
// Chat turns, agent runs, compaction and cron check through
// checkSessionTurn instead. Reads are left as they were. Files, tools and the
// shell can still reach the session: this is not a security boundary.
func privateSessionGuard(store *session.Store, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id := guardedSessionID(r); id != "" && writeIfTurnRefused(w, refusePrivateSession(store, id, nil)) {
			return
		}
		if id := botPipelineGuardedID(r); id != "" && writeIfTurnRefused(w, refuseBotPipelineChange(store, id)) {
			return
		}
		next.ServeHTTP(w, r)
	})
}

func guardedSessionID(r *http.Request) string {
	changes := r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions
	path := r.URL.Path
	for _, prefix := range []string{"/v1/admin/sessions/", "/v1/sessions/"} {
		if rest, ok := strings.CutPrefix(path, prefix); ok && changes {
			id, _, _ := strings.Cut(rest, "/")
			return id
		}
	}
	switch {
	case path == "/v1/terminal/ws": // opens a terminal, though a GET
	case !changes:
		return ""
	case path == "/v1/terminal/open", strings.HasPrefix(path, "/v1/git/"),
		path == "/v1/admin/skills/extractions/extract", path == "/v1/memory/prefetch":
	default:
		return ""
	}
	if id := strings.TrimSpace(r.URL.Query().Get("session_id")); id != "" {
		return id
	}
	return bodySessionID(r)
}

// bodySessionID reads a JSON body's session_id and puts the body back.
func bodySessionID(r *http.Request) string {
	if r.Body == nil {
		return ""
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(raw), r.Body), r.Body}
	if err != nil {
		return ""
	}
	var body struct {
		SessionID string `json:"session_id"`
	}
	_ = json.Unmarshal(raw, &body)
	return strings.TrimSpace(body.SessionID)
}

// botPipelineGuardedID is the session a fork, a manual compaction or a
// change through the tasks route names: a bot pipeline's own session refuses
// them (refuseBotPipelineChange), and so does one whose pipeline cannot be
// read. Task checks (…/tasks/verify) are not changes to the tasks.
func botPipelineGuardedID(r *http.Request) string {
	if r.Method != http.MethodPost {
		return ""
	}
	if r.URL.Path == "/v1/compact" {
		return bodySessionID(r)
	}
	rest, ok := strings.CutPrefix(r.URL.Path, "/v1/admin/sessions/")
	if !ok {
		return ""
	}
	id, sub, _ := strings.Cut(rest, "/")
	switch sub {
	case "fork", "compact", "tasks":
		return id
	}
	return ""
}

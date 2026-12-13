package apihandlers

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/devlikebear/tars/internal/bots"
	"github.com/devlikebear/tars/internal/httpapi"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/devlikebear/tars/pkg/llm"
	"github.com/rs/zerolog"
	zlog "github.com/rs/zerolog/log"
)

// Bot records (internal/bots, vibe-coder-identity.md phase 6). These routes
// manage records. They do not run bots.
//
//	GET    /v1/admin/bots                        → {bots, files}
//	GET    /v1/admin/bots/{id}                   → {bot} with its record, what was approved, what changed
//	POST   /v1/admin/bots/draft {request, base_id?} → {bot, base?, base_version, changes, defaults, missing?}; saves nothing
//	PUT    /v1/admin/bots/{id}  {version, bot}   → {bot}; "" is the version of a new one
//	POST   /v1/admin/bots/{id}/approve {version} → {bot}
//	DELETE /v1/admin/bots/{id}?version=          → {deleted}
//
// All of them need the admin role, which the server's middleware gives every
// request when auth is off. All but the two reads also have to come straight
// from this computer and from the console's own page, in every auth mode
// (drafting too: it spends the owner's AI usage). Never put any of them in
// serverauth's focusEndpointRules: bots are managed at the desk only.
//
// A local program can send the same headers a browser does, so these checks
// keep out other devices and other web pages, not programs on this computer
// (see the bots package comment).
//
// Errors are {error, code, field?}. They never hold a path or any of a
// record's text. This handler logs nothing.

// maxBotRequestBytes leaves room for the largest record, escaped.
const maxBotRequestBytes = 256 << 10

// BotsOptions is what NewBotsHandler needs.
type BotsOptions struct {
	Store *bots.Store
	// Available is what is configured now. It is asked on every request.
	Available func() bots.Catalog
	// Router finds the model for drafts; nil turns drafting off.
	Router llm.Router
	// LogLevel is the level pkg/llm logs at; nil reads its global logger.
	LogLevel func() zerolog.Level
	// LogPayloads reports the llm.log_payloads opt-in; nil reads pkg/llm's.
	LogPayloads func() bool
}

type botsHandler struct{ BotsOptions }

// NewBotsHandler serves the routes above.
func NewBotsHandler(opts BotsOptions) http.Handler {
	if opts.LogLevel == nil {
		opts.LogLevel = func() zerolog.Level { return max(zlog.Logger.GetLevel(), zerolog.GlobalLevel()) }
	}
	if opts.LogPayloads == nil {
		opts.LogPayloads = llm.PayloadLoggingEnabled
	}
	h := &botsHandler{opts}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/admin/bots", botsAdmin(h.list))
	mux.HandleFunc("GET /v1/admin/bots/{id}", botsAdmin(h.get))
	mux.HandleFunc("POST /v1/admin/bots/draft", botsDesk(h.draft))
	mux.HandleFunc("PUT /v1/admin/bots/{id}", botsDesk(h.save))
	mux.HandleFunc("POST /v1/admin/bots/{id}/approve", botsDesk(h.approve))
	mux.HandleFunc("DELETE /v1/admin/bots/{id}", botsDesk(h.delete))
	return mux
}

// botsAdmin lets only the admin role through, so never a paired phone
// (RoleFocus). It reads the role the middleware put in the context, not the
// header that mirrors it.
func botsAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if serverauth.RoleFromContext(r.Context()) != serverauth.RoleAdmin {
			httpapi.WriteError(w, http.StatusForbidden, "admin_only", "bots need the admin role")
			return
		}
		next(w, r)
	}
}

func botsDesk(next http.HandlerFunc) http.HandlerFunc {
	return botsAdmin(func(w http.ResponseWriter, r *http.Request) {
		if !serverauth.IsDeskRequest(r) {
			httpapi.WriteError(w, http.StatusForbidden, "desk_only", "bots can only be changed at this computer")
			return
		}
		if !serverauth.IsSameOriginRequest(r) {
			httpapi.WriteError(w, http.StatusForbidden, "cross_origin", "only the console's own page can change bots")
			return
		}
		next(w, r)
	})
}

// botSummary is a bot in the list. Reading one adds the rest (botDetail).
type botSummary struct {
	ID         string       `json:"id"`
	Name       string       `json:"name,omitempty"`
	Role       string       `json:"role,omitempty"`
	Tier       string       `json:"tier,omitempty"`
	Builtin    bool         `json:"builtin"`
	Assignable bool         `json:"assignable"`
	Status     bots.Status  `json:"status"`
	Reason     bots.Code    `json:"reason,omitempty"`
	Field      string       `json:"field,omitempty"`
	Version    string       `json:"version"`
	Missing    bots.Missing `json:"missing,omitzero"`
}

type botDetail struct {
	botSummary
	Record   *bots.Record `json:"record,omitempty"`
	Approved *bots.Record `json:"approved,omitempty"`
	// Changes are from what was approved to the file, when both are there.
	Changes []bots.Change `json:"changes,omitempty"`
}

func summaryOf(b bots.Bot) botSummary {
	s := botSummary{
		ID: b.ID, Builtin: b.Builtin, Assignable: b.Assignable, Status: b.Status,
		Reason: b.Reason, Field: b.Field, Version: b.Version, Missing: b.Missing,
	}
	if b.Record != nil {
		s.Name, s.Role, s.Tier = b.Record.Name, b.Record.Role, b.Record.Tier
	}
	return s
}

func (h *botsHandler) list(w http.ResponseWriter, _ *http.Request) {
	all, files := h.Store.List(h.Available)
	out := make([]botSummary, 0, len(all))
	for _, b := range all {
		out = append(out, summaryOf(b))
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"bots": out, "files": files})
}

func (h *botsHandler) get(w http.ResponseWriter, r *http.Request) {
	b, err := h.Store.Get(r.PathValue("id"), h.Available)
	writeBot(w, b, err)
}

func (h *botsHandler) save(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Version *string         `json:"version"`
		Bot     json.RawMessage `json:"bot"`
	}
	if !decodeBotRequest(w, r, &req) {
		return
	}
	if req.Version == nil {
		writeBadBotRequest(w)
		return
	}
	record, err := bots.ParseJSON(req.Bot)
	if err != nil {
		writeBotError(w, err)
		return
	}
	if record.ID != r.PathValue("id") {
		writeBotError(w, &bots.Error{Code: bots.CodeIDMismatch})
		return
	}
	b, err := h.Store.Save(record, *req.Version, h.Available)
	writeBot(w, b, err)
}

func (h *botsHandler) approve(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Version *string `json:"version"`
	}
	if !decodeBotRequest(w, r, &req) {
		return
	}
	if req.Version == nil {
		writeBadBotRequest(w)
		return
	}
	b, err := h.Store.Approve(r.PathValue("id"), *req.Version, h.Available)
	writeBot(w, b, err)
}

func (h *botsHandler) delete(w http.ResponseWriter, r *http.Request) {
	version, given := r.URL.Query()["version"]
	if !given || len(version) != 1 {
		writeBadBotRequest(w)
		return
	}
	if err := h.Store.Delete(r.PathValue("id"), version[0]); err != nil {
		writeBotError(w, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (h *botsHandler) draft(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Request string `json:"request"`
		BaseID  string `json:"base_id"`
	}
	if !decodeBotRequest(w, r, &req) {
		return
	}
	request := strings.TrimSpace(req.Request)
	if request == "" || utf8.RuneCountInString(request) > bots.MaxRequestRunes {
		writeBadBotRequest(w)
		return
	}
	if h.Router == nil {
		writeDraftUnavailable(w)
		return
	}
	client, resolution, err := h.Router.ClientFor(llm.RoleChatMain)
	if err != nil || !llm.SupportsDecisionOnly(resolution.Provider) {
		writeDraftUnavailable(w)
		return
	}
	if payloadsAreLogged(resolution.Provider, h.LogLevel(), h.LogPayloads()) {
		httpapi.WriteError(w, http.StatusServiceUnavailable, "draft_would_be_logged", "drafting is off while llm.log_payloads writes what this provider is sent into the debug log")
		return
	}
	var base *bots.Record
	if req.BaseID != "" {
		b, err := h.Store.Get(req.BaseID, h.Available)
		if err == nil {
			err = draftBaseProblem(b)
		}
		if err != nil {
			writeBotError(w, err)
			return
		}
		base = b.Record
	}
	all, _ := h.Store.List(h.Available)
	taken := make([]string, 0, len(all))
	for _, b := range all {
		taken = append(taken, b.ID)
	}
	draft, err := bots.MakeDraft(r.Context(), client, bots.DraftRequest{
		Request: request, Base: base, DefaultTier: string(resolution.Tier), TakenIDs: taken, Available: h.Available(),
	})
	if err != nil {
		writeBotError(w, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, draft)
}

// draftBaseProblem: a draft starts only from content a person approved, so
// an unapproved edit is never sent to the model or carried into a draft that
// shows it as unchanged. A bot whose names are no longer configured can be
// drafted, since that is how it gets fixed.
func draftBaseProblem(b bots.Bot) error {
	switch {
	case b.Builtin:
		return &bots.Error{Code: bots.CodeBuiltin}
	case b.Status == bots.StatusReady || b.Reason == bots.CodeMissingNames:
		return nil
	default:
		return &bots.Error{Code: b.Reason, Field: b.Field}
	}
}

// payloadsAreLogged reports whether pkg/llm would write the request and
// answer text to the log: only with the owner's llm.log_payloads opt-in, at
// debug level, and never for claude-code-cli (which logs no payloads).
// Debug alone logs only metadata. A draft's text must not be in the logs.
func payloadsAreLogged(provider string, level zerolog.Level, logPayloads bool) bool {
	return logPayloads && provider != "claude-code-cli" && level <= zerolog.DebugLevel
}

func decodeBotRequest(w http.ResponseWriter, r *http.Request, dst any) bool {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBotRequestBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeBotError(w, &bots.Error{Code: bots.CodeTooLarge})
		} else {
			writeBadBotRequest(w)
		}
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if !utf8.Valid(raw) || dec.Decode(dst) != nil {
		writeBadBotRequest(w)
		return false
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		writeBadBotRequest(w)
		return false
	}
	return true
}

func writeBot(w http.ResponseWriter, b bots.Bot, err error) {
	if err != nil {
		writeBotError(w, err)
		return
	}
	detail := botDetail{botSummary: summaryOf(b), Record: b.Record, Approved: b.Approved}
	if b.Record != nil && b.Approved != nil {
		detail.Changes = bots.Diff(*b.Approved, *b.Record)
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"bot": detail})
}

func writeBadBotRequest(w http.ResponseWriter) {
	httpapi.WriteError(w, http.StatusBadRequest, "invalid_request", "the request is not valid")
}

func writeDraftUnavailable(w http.ResponseWriter) {
	httpapi.WriteError(w, http.StatusServiceUnavailable, "draft_unavailable", "no model that can draft safely is set up")
}

// writeBotError writes a fixed code. Anything that is not a bots.Error is
// not shown.
func writeBotError(w http.ResponseWriter, err error) {
	var problem *bots.Error
	if !errors.As(err, &problem) {
		httpapi.WriteError(w, http.StatusInternalServerError, "failed", "")
		return
	}
	body := map[string]string{"error": string(problem.Code), "code": string(problem.Code)}
	if problem.Field != "" {
		body["field"] = problem.Field
	}
	httpapi.WriteJSON(w, botErrorStatus(problem.Code), body)
}

func botErrorStatus(code bots.Code) int {
	switch code {
	case bots.CodeInvalidID, bots.CodeInvalidFile, bots.CodeInvalidField, bots.CodeUnknownField, bots.CodeIDMismatch, bots.CodeSecret:
		return http.StatusBadRequest
	case bots.CodeNotFound:
		return http.StatusNotFound
	case bots.CodeTooLarge:
		return http.StatusRequestEntityTooLarge
	case bots.CodeDraftInvalid:
		return http.StatusUnprocessableEntity
	case bots.CodeDraftFailed, bots.CodeDraftUsedTool:
		return http.StatusBadGateway
	case bots.CodeSaveFailed, bots.CodeApprovalNotSaved, bots.CodeDeleteFailed, bots.CodeFileNotRemoved:
		return http.StatusInternalServerError
	default:
		// The bot, its file or the configuration is not in a state that
		// allows this.
		return http.StatusConflict
	}
}

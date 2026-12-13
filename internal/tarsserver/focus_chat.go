package tarsserver

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/devlikebear/tars/internal/focuschat"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/devlikebear/tars/internal/session"
	"github.com/rs/zerolog"
)

// Focus chats (docs/plans/focus-chat §4): a board item with no stages, one
// plain visible chat session. No template, gate, check or goal mode runs on
// it; its turns are ordinary chat turns (POST /v1/chat with its session id)
// and get no <focus-stage> guidance, since the session has no pipeline. The
// record beside the session (internal/focuschat) keeps only who started it,
// the tasks made from it and when it was last seen.
//
//	GET    /v1/focus/chats[?archived=1]        → 200 {chats: [focusChatView]}, most recently updated first
//	GET    /v1/focus/chats/{id}                 → 200 {chat}
//	POST   /v1/focus/chats {cwd, tier?, edit?, message} → 201 {chat, session_id}; the server sends message as the first turn
//	PATCH  /v1/focus/chats/{id} {title?, archived?, edit?} → 200 {chat}
//	POST   /v1/focus/chats/{id}/seen            → 200 {chat}
//	DELETE /v1/focus/chats/{id}                 → 200 {deleted: true}; the ordinary session delete (delete hooks, worktree kept on its branch)
//
// A session that is not a focus chat is 404 on every {id} route. A chat
// never isolates itself (C2): it works in its folder, and only the usual
// write-lease rule moves it into a worktree. It reads by default — the
// session's permission mode is plan — and edit makes it manual (Ask); auto
// is never set (C1). It takes no task-queue slot (C3), and the ordinary
// session retention applies to it (C10).
//
// A paired phone (role focus) reaches every route but DELETE, for every
// focus chat whoever started it (C7). It starts a chat only in a folder its
// owner registered (the same exact match as a task), never with a tier, and
// its chat records created_by phone and its device id. Its turns, feed,
// cancel and permission answers reach the chat through focusDeviceScope.

// focusChatSource names the server-sent first turn of a focus chat in the
// ops approval queue and the automation audit.
const focusChatSource = "focus_chat"

// focusChatTurnRunner runs a focus chat's first turn. readOnly turns never
// take the repository's write lease.
type focusChatTurnRunner func(ctx context.Context, sessionID, message string, readOnly bool) error

// focusChatTurnFor runs a chat's first turn on the chat path: a server
// turn (its tool questions wait in the ops queue, by the session's mode) whose
// message the person wrote, so it is saved without an Origin.
func focusChatTurnFor(deps chatHandlerDeps) focusChatTurnRunner {
	return func(ctx context.Context, sessionID, message string, readOnly bool) error {
		_, err := runServerChatTurnAs(ctx, deps, sessionID, message, "", chatTurnOrigin{unattended: focusChatSource, readOnly: readOnly, personTyped: true})
		return err
	}
}

// focusChatDraftSource names a focus chat's "Make a task" turn: a server
// turn nobody typed (its message carries this Origin, so initiative never
// reads it as the person's activity), read-only, refused any tool call its
// mode would ask about.
const focusChatDraftSource = "focus_chat_draft"

// focusChatDraftRunner runs the draft turn and returns the reply's text.
type focusChatDraftRunner func(ctx context.Context, sessionID, message string) (string, error)

func focusChatDraftFor(deps chatHandlerDeps) focusChatDraftRunner {
	return func(ctx context.Context, sessionID, message string) (string, error) {
		resp, err := runServerChatTurnAs(ctx, deps, sessionID, message, "", chatTurnOrigin{unattended: focusChatDraftSource, readOnly: true})
		return resp.Message.Content, err
	}
}

var errFocusChatsUnavailable = errors.New("focus chats are unavailable")

// focusChatModeOf is the session permission mode a chat starts with.
func focusChatModeOf(edit bool) string {
	if edit {
		return chatPermissionModeManual
	}
	return chatPermissionModePlan
}

// focusChatAPI serves /v1/focus/chats.
type focusChatAPI struct {
	sessions  *session.Store
	worktrees *chatWorktrees
	driver    *focusDriver
	logger    zerolog.Logger
	now       func() time.Time
}

func registerFocusChats(mux *http.ServeMux, focus *focusAPI) {
	api := &focusChatAPI{sessions: focus.sessions, worktrees: focus.worktrees, driver: focus.driver, logger: focus.logger, now: focus.now}
	mux.HandleFunc("GET /v1/focus/chats", api.list)
	mux.HandleFunc("POST /v1/focus/chats", api.create)
	mux.HandleFunc("GET /v1/focus/chats/{id}", api.get)
	mux.HandleFunc("GET /v1/focus/chats/{id}/history", api.history)
	mux.HandleFunc("PATCH /v1/focus/chats/{id}", api.patch)
	mux.HandleFunc("POST /v1/focus/chats/{id}/seen", api.seen)
	mux.HandleFunc("POST /v1/focus/chats/{id}/draft-task", api.draftTask)
	mux.HandleFunc("DELETE /v1/focus/chats/{id}", api.remove)
}

func (a *focusChatAPI) store() *focuschat.Store {
	return focuschat.New(a.sessions.WorkspaceDir())
}

// focusChatCleanup is the delete hook that drops a deleted session's chat
// record. It runs under the session index lock and touches only the record.
func focusChatCleanup(sessions *session.Store, logger zerolog.Logger) func(string) {
	if sessions == nil {
		return nil
	}
	store := focuschat.New(sessions.WorkspaceDir())
	return func(sessionID string) {
		if _, err := store.Remove(sessionID); err != nil {
			logger.Warn().Err(err).Str("session_id", sessionID).Msg("focus chat: drop the deleted session's record failed")
		}
	}
}

// focusChatView is a chat as the list and every action answer it.
type focusChatView struct {
	SessionID      string           `json:"session_id"`
	Title          string           `json:"title"`
	Cwd            string           `json:"cwd"`
	Tier           string           `json:"tier,omitempty"`
	Engine         string           `json:"engine,omitempty"`
	PermissionMode string           `json:"permission_mode"`
	Edit           bool             `json:"edit"`
	CreatedBy      string           `json:"created_by"`
	DeviceID       string           `json:"device_id,omitempty"`
	LastMessage    string           `json:"last_message"`
	Unread         bool             `json:"unread"`
	TaskCount      int              `json:"task_count"`
	Tasks          []focuschat.Task `json:"tasks"`
	SeenAt         *time.Time       `json:"seen_at,omitempty"`
	CreatedAt      time.Time        `json:"created_at"`
	UpdatedAt      time.Time        `json:"updated_at"`
	Archived       bool             `json:"archived"`
	ArchivedAt     *time.Time       `json:"archived_at,omitempty"`
}

// chosenFolder is the folder the chat was started in, or "" for a chat
// started in no folder (its session's own artifacts folder is not one the
// person chose).
func (a *focusChatAPI) chosenFolder(sess session.Session) string {
	cwd := sessionSourceFolder(sess)
	if sess.Worktree == nil && sessionArtifactFolder(a.sessions, sess, cwd) {
		return ""
	}
	return cwd
}

func (a *focusChatAPI) view(sess session.Session, rec focuschat.Chat) focusChatView {
	messages, err := session.ReadMessages(a.sessions.TranscriptPath(sess.ID))
	if err != nil {
		a.logger.Debug().Err(err).Str("session_id", sess.ID).Msg("focus chat: read the transcript")
	}
	sum := focuschat.Summarize(messages)
	tasks := rec.Tasks
	if tasks == nil {
		tasks = []focuschat.Task{}
	}
	mode := strings.TrimSpace(sess.PermissionMode)
	cwd := a.chosenFolder(sess)
	return focusChatView{
		SessionID:      sess.ID,
		Title:          sess.Title,
		Cwd:            cwd,
		Tier:           sess.TierPin,
		Engine:         rec.Engine,
		PermissionMode: mode,
		Edit:           mode == chatPermissionModeManual,
		CreatedBy:      rec.CreatedBy,
		DeviceID:       rec.DeviceID,
		LastMessage:    sum.Preview,
		Unread:         focuschat.Unread(sum.LastReplyAt, rec.SeenAt),
		TaskCount:      len(tasks),
		Tasks:          tasks,
		SeenAt:         rec.SeenAt,
		CreatedAt:      sess.CreatedAt,
		UpdatedAt:      sess.UpdatedAt,
		Archived:       sess.ArchivedAt != nil,
		ArchivedAt:     sess.ArchivedAt,
	}
}

func (a *focusChatAPI) list(w http.ResponseWriter, r *http.Request) {
	if a.sessions == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": errFocusChatsUnavailable.Error()})
		return
	}
	archived := r.URL.Query().Get("archived") == "1"
	records, err := a.store().List()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	sessions, err := a.sessions.List()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	byID := make(map[string]session.Session, len(sessions))
	for _, s := range sessions {
		byID[s.ID] = s
	}
	chats := []focusChatView{}
	for _, rec := range records {
		sess, ok := byID[rec.SessionID]
		if !ok || (sess.ArchivedAt != nil) != archived {
			continue
		}
		chats = append(chats, a.view(sess, rec))
	}
	slices.SortStableFunc(chats, func(x, y focusChatView) int { return y.UpdatedAt.Compare(x.UpdatedAt) })
	writeJSON(w, http.StatusOK, map[string]any{"chats": chats})
}

type focusChatCreateRequest struct {
	Cwd     string `json:"cwd"`
	Tier    string `json:"tier,omitempty"`
	Engine  string `json:"engine,omitempty"`
	Edit    bool   `json:"edit,omitempty"`
	Message string `json:"message"`
}

func (a *focusChatAPI) create(w http.ResponseWriter, r *http.Request) {
	var req focusChatCreateRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	message := strings.TrimSpace(req.Message)
	if message == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "message is required"})
		return
	}
	// A chat may start in no folder at all — a plain question needs none.
	// Such a chat only reads: with no folder there is nothing for "may edit
	// files" to mean.
	noFolder := strings.TrimSpace(req.Cwd) == ""
	if noFolder && req.Edit {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "editing files needs a folder"})
		return
	}
	rec := focuschat.Chat{CreatedBy: focuschat.CreatedByDesk}
	switch serverauth.RoleFromRequest(r) {
	case serverauth.RoleAdmin:
		if refuseFocusTier(w, r, focusCreateRequest{Tier: req.Tier}) || refuseFocusEngine(w, r, focusCreateRequest{Engine: req.Engine}) {
			return
		}
	case serverauth.RoleFocus:
		// A paired phone: a folder its owner registered, and no tier (a
		// tier spends the owner's money on every later turn).
		if strings.TrimSpace(req.Tier) != "" {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "a paired device cannot pin a session's tier"})
			return
		}
		if raw := strings.TrimSpace(req.Engine); raw != "" && !strings.EqualFold(raw, focusEngineAuto) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "a paired device cannot choose an engine"})
			return
		}
		if !noFolder {
			if status, msg := checkDeviceCreate(focusDeviceStore(a.sessions), focusCreateRequest{Cwd: req.Cwd}); status != 0 {
				writeJSON(w, status, map[string]string{"error": msg})
				return
			}
		}
		rec = focuschat.Chat{CreatedBy: focuschat.CreatedByPhone, DeviceID: serverauth.DeviceIDFromRequest(r)}
	default:
		// Choosing a folder is what a new chat in a folder needs the admin
		// token for (chat_new_session.go).
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "starting a chat in a folder needs the admin token"})
		return
	}
	if a.sessions == nil || a.worktrees == nil || a.driver == nil || a.driver.chatTurn == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": errFocusChatsUnavailable.Error()})
		return
	}
	tier, status, err := a.driver.checkSessionTier(focusCreateRequest{Tier: req.Tier})
	if err != nil {
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	engine, status, err := a.driver.checkChatEngine(req.Engine, req.Tier)
	if err != nil {
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	var sess session.Session
	if noFolder {
		sess, err = a.sessions.Create(focusTitleFromGoal(message))
	} else {
		sess, _, err = a.worktrees.createIn(r.Context(), newSessionRequest{Title: focusTitleFromGoal(message), Cwd: req.Cwd})
	}
	if err != nil {
		writeJSON(w, folderErrorStatus(err), map[string]string{"error": err.Error()})
		return
	}
	undo := func(msg string) {
		_ = a.sessions.Delete(sess.ID)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": msg})
	}
	if err := a.sessions.SetPermissionMode(sess.ID, focusChatModeOf(req.Edit)); err != nil {
		undo("the chat's permission mode could not be set")
		return
	}
	if tier != "" {
		if err := a.sessions.SetTierPin(sess.ID, tier); err != nil {
			undo("the chat's tier could not be set")
			return
		}
	}
	now := a.now().UTC()
	rec.SessionID, rec.SeenAt, rec.Engine = sess.ID, &now, engine
	if err := a.store().Add(rec); err != nil {
		undo("the chat could not be recorded")
		return
	}
	if sess, err = a.sessions.Get(sess.ID); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	// The person has no turn stream open yet (a phone never does): the
	// server sends their first message, as a focus task's start does.
	a.driver.sendChat(sess.ID, message, serverauth.RoleFromRequest(r), !req.Edit)
	writeJSON(w, http.StatusCreated, map[string]any{"session_id": sess.ID, "chat": a.view(sess, rec)})
}

// load returns the chat's session and record, or writes the 404.
func (a *focusChatAPI) load(w http.ResponseWriter, id string) (session.Session, focuschat.Chat, bool) {
	if a.sessions == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": errFocusChatsUnavailable.Error()})
		return session.Session{}, focuschat.Chat{}, false
	}
	rec, ok, err := a.store().Get(id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return session.Session{}, focuschat.Chat{}, false
	}
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": focuschat.ErrNotFound.Error()})
		return session.Session{}, focuschat.Chat{}, false
	}
	sess, err := a.sessions.Get(rec.SessionID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": focuschat.ErrNotFound.Error()})
		return session.Session{}, focuschat.Chat{}, false
	}
	return sess, rec, true
}

func (a *focusChatAPI) get(w http.ResponseWriter, r *http.Request) {
	sess, rec, ok := a.load(w, r.PathValue("id"))
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"chat": a.view(sess, rec)})
}

// history is the chat session's transcript: the one way the desk's chat
// screen and a phone read a focus chat (a phone never reaches
// /v1/admin/sessions). 404 for anything that is not a focus chat.
func (a *focusChatAPI) history(w http.ResponseWriter, r *http.Request) {
	sess, _, ok := a.load(w, r.PathValue("id"))
	if !ok {
		return
	}
	messages, err := session.ReadMessages(a.sessions.TranscriptPath(sess.ID))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "read chat history failed"})
		return
	}
	if messages == nil {
		messages = []session.Message{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"session_id": sess.ID, "messages": messages})
}

type focusChatPatchRequest struct {
	Title    *string `json:"title,omitempty"`
	Archived *bool   `json:"archived,omitempty"`
	Edit     *bool   `json:"edit,omitempty"`
}

func (a *focusChatAPI) patch(w http.ResponseWriter, r *http.Request) {
	var req focusChatPatchRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	sess, rec, ok := a.load(w, r.PathValue("id"))
	if !ok {
		return
	}
	if req.Edit != nil && *req.Edit && a.chosenFolder(sess) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "editing files needs a folder"})
		return
	}
	if req.Title != nil {
		title := strings.TrimSpace(*req.Title)
		if title == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "title is empty"})
			return
		}
		if err := a.sessions.SetTitle(sess.ID, title); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
	}
	if req.Edit != nil {
		if err := a.sessions.SetPermissionMode(sess.ID, focusChatModeOf(*req.Edit)); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
	}
	if req.Archived != nil {
		if _, err := a.sessions.SetArchived(sess.ID, *req.Archived); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
	}
	// The record did not change, its session did: tell the event stream.
	a.store().Changed()
	sess, err := a.sessions.Get(sess.ID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"chat": a.view(sess, rec)})
}

func (a *focusChatAPI) seen(w http.ResponseWriter, r *http.Request) {
	sess, _, ok := a.load(w, r.PathValue("id"))
	if !ok {
		return
	}
	rec, err := a.store().MarkSeen(sess.ID, a.now())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"chat": a.view(sess, rec)})
}

// draftTask is "Make a task" (docs/plans/focus-chat W4, C4): one turn in
// the chat asks the engine to write the task it settled as a
// <focus-task-draft> block, in plan mode for that turn only, and the server
// parses and trims it. A reply without a usable block is not asked again:
// the draft is the person's last message, with fallback true. Nothing
// starts here — the person edits the draft on the New task sheet and starts
// it (POST /v1/focus/pipelines with from_chat).
func (a *focusChatAPI) draftTask(w http.ResponseWriter, r *http.Request) {
	sess, _, ok := a.load(w, r.PathValue("id"))
	if !ok {
		return
	}
	if a.driver == nil || a.driver.chatDraft == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the server cannot run the draft turn"})
		return
	}
	if a.driver.cancels != nil && a.driver.cancels.Running(sess.ID) {
		writeError(w, http.StatusConflict, "turn_running", "a turn is running in this chat")
		return
	}
	restore := a.draftInPlan(sess)
	// The turn outlives a client that stops waiting: its reply stays in the
	// chat either way.
	reply, err := a.driver.chatDraft(context.WithoutCancel(r.Context()), sess.ID, focuspipeline.TaskDraftPrompt)
	restore()
	if err != nil {
		var rejected *errChatTurnRejected
		if errors.As(err, &rejected) && rejected.status == http.StatusConflict {
			writeError(w, http.StatusConflict, "turn_running", "a turn is running in this chat")
			return
		}
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "the draft turn failed"})
		return
	}
	draft, parsed := focuspipeline.ParseTaskDraft(reply)
	if !parsed {
		draft = focuspipeline.TaskDraftFallback(lastPersonMessage(a.sessions.TranscriptPath(sess.ID)))
	}
	writeJSON(w, http.StatusOK, map[string]any{"goal": draft.Goal, "background": draft.Background, "fallback": !parsed})
}

// draftInPlan puts a chat that may edit in plan mode for the draft turn and
// returns what puts it back — unless the person changed the mode meanwhile.
func (a *focusChatAPI) draftInPlan(sess session.Session) func() {
	before := strings.TrimSpace(sess.PermissionMode)
	if before == chatPermissionModePlan {
		return func() {}
	}
	if err := a.sessions.SetPermissionMode(sess.ID, chatPermissionModePlan); err != nil {
		return func() {}
	}
	return func() {
		now, err := a.sessions.Get(sess.ID)
		if err == nil && strings.TrimSpace(now.PermissionMode) == chatPermissionModePlan {
			_ = a.sessions.SetPermissionMode(sess.ID, before)
		}
	}
}

// lastPersonMessage is the newest message a person wrote in a transcript:
// role user, no server Origin, the hidden console context left out.
func lastPersonMessage(path string) string {
	messages, err := session.ReadMessages(path)
	if err != nil {
		return ""
	}
	for i := len(messages) - 1; i >= 0; i-- {
		m := messages[i]
		if m.Role != "user" || strings.TrimSpace(m.Origin) != "" {
			continue
		}
		text, _, _ := strings.Cut(m.Content, "\n\n<console-context>")
		if text = strings.TrimSpace(text); text != "" {
			return text
		}
	}
	return ""
}

// remove deletes the chat's session the way a session delete does: its
// worktree (if the lease moved it into one) keeps its work on its branch,
// and the delete hooks take what is kept beside it, this record included.
// Only the desk reaches it: it is never in the phone's table, and the
// handler refuses a phone too.
func (a *focusChatAPI) remove(w http.ResponseWriter, r *http.Request) {
	if isFocusDevice(r) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "a paired device cannot delete a chat"})
		return
	}
	sess, _, ok := a.load(w, r.PathValue("id"))
	if !ok {
		return
	}
	if a.driver != nil && a.driver.cancels != nil && a.driver.cancels.Running(sess.ID) {
		writeError(w, http.StatusConflict, "turn_running", "a turn is running in this chat")
		return
	}
	if a.worktrees != nil {
		a.worktrees.retire(context.WithoutCancel(r.Context()), sess)
	}
	if err := a.sessions.Delete(sess.ID); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	// The delete hook drops the record; without the hook chain (a test, a
	// store that failed to attach it) it goes here.
	if _, err := a.store().Remove(sess.ID); err != nil {
		a.logger.Warn().Err(err).Str("session_id", sess.ID).Msg("focus chat: drop the record failed")
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "session_id": sess.ID})
}

// sendChat runs a focus chat's first turn in the background, bound to the
// server's lifetime, as role.
func (d *focusDriver) sendChat(sessionID, message, role string, readOnly bool) {
	if d == nil || d.chatTurn == nil {
		return
	}
	d.mu.Lock()
	if d.ctx.Err() != nil {
		d.mu.Unlock()
		return
	}
	d.wg.Add(1)
	d.mu.Unlock()
	go func() {
		defer d.wg.Done()
		ctx := serverauth.WithRoleContext(d.ctx, role)
		if err := d.chatTurn(ctx, sessionID, message, readOnly); err != nil {
			d.logger.Info().Err(err).Str("session_id", sessionID).Msg("focus chat: first turn ended without an answer")
		}
	}()
}

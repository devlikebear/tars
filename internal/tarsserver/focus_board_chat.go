package tarsserver

import (
	"net/http"
	"strings"

	"github.com/devlikebear/tars/internal/focuschat"
	"github.com/devlikebear/tars/internal/serverauth"
)

// The board input's chat (Focus v3 phase 4): one focus chat per server
// where the board's plain questions go. It is an ordinary folderless,
// read-only focus chat whose record carries the board mark in chats.json —
// no session kind or state of its own — so every browser asks the server
// which chat it is.
//
//	POST /v1/focus/board/chat {message} → 200 {session_id, created: false}
//	  when the board chat stands (the browser streams the turn itself), or
//	  201 {session_id, created: true} after making a new one and sending
//	  message as its first turn, as POST /v1/focus/chats does. A chat that
//	  was archived or deleted is replaced. Admin, like a task from the board.

type focusBoardChatRequest struct {
	Message string `json:"message"`
}

// liveBoardChat is the board chat's session id, when it still stands: its
// record carries the mark, its session exists and is not archived.
func (a *focusAPI) liveBoardChat() string {
	if a.sessions == nil {
		return ""
	}
	rec, ok, err := focuschat.New(a.sessions.WorkspaceDir()).Board()
	if err != nil || !ok {
		return ""
	}
	sess, err := a.sessions.Get(rec.SessionID)
	if err != nil || sess.ArchivedAt != nil {
		return ""
	}
	return sess.ID
}

func (a *focusAPI) boardChat(w http.ResponseWriter, r *http.Request) {
	if !a.driver.boardEnabled() {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "the board input is off (focus.main_enabled)"})
		return
	}
	if serverauth.RoleFromRequest(r) != serverauth.RoleAdmin {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "the board's chat needs the admin token"})
		return
	}
	var req focusBoardChatRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	message := strings.TrimSpace(req.Message)
	if message == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "message is required"})
		return
	}
	if a.sessions == nil || a.driver.chatTurn == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": errFocusChatsUnavailable.Error()})
		return
	}
	// One at a time, so two browsers asking first make one chat.
	a.board.chatMu.Lock()
	defer a.board.chatMu.Unlock()
	if id := a.liveBoardChat(); id != "" {
		writeJSON(w, http.StatusOK, map[string]any{"session_id": id, "created": false})
		return
	}
	sess, err := a.sessions.Create(focusTitleFromGoal(message))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	undo := func(msg string) {
		_ = a.sessions.Delete(sess.ID)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": msg})
	}
	if err := a.sessions.SetPermissionMode(sess.ID, focusChatModeOf(false)); err != nil {
		undo("the chat's permission mode could not be set")
		return
	}
	store := focuschat.New(a.sessions.WorkspaceDir())
	now := a.now().UTC()
	if err := store.Add(focuschat.Chat{SessionID: sess.ID, CreatedBy: focuschat.CreatedByDesk, SeenAt: &now}); err != nil {
		undo("the chat could not be recorded")
		return
	}
	if err := store.MarkBoard(sess.ID); err != nil {
		undo("the chat could not be marked as the board's")
		return
	}
	a.driver.sendChat(sess.ID, message, serverauth.RoleFromRequest(r), true)
	writeJSON(w, http.StatusCreated, map[string]any{"session_id": sess.ID, "created": true})
}

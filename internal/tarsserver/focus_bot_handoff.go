package tarsserver

import (
	"context"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/focusprobe"
	"github.com/devlikebear/tars/internal/session"
)

// focusBotHandoff is the handoff block of a bot's turn
// (focuspipeline.BuildHandoff), "" for any other turn: the pipeline's saved
// facts, and the changed files the server reads from git in the pipeline's
// folder (names only). It is turn context, so no transcript keeps it, and
// it goes on every bot turn: a fresh conversation always has it, and until
// the resume fallback can tell a resumed one already has the same version,
// so does every other.
func focusBotHandoff(conv *botConversation, store *session.Store, sessionID, dir string) string {
	if conv == nil || conv.bot == "" {
		return ""
	}
	p, ok, err := readTurnPipeline(store, sessionID)
	if err != nil || !ok || !p.HasBots() {
		return ""
	}
	files, _ := focusprobe.ChangedFiles(context.Background(), dir, p.BaseCommit)
	_, block := focuspipeline.BuildHandoff(p, files)
	return block
}

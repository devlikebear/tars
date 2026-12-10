package tarsserver

import (
	"github.com/devlikebear/tars/internal/consoleauth"
	"github.com/devlikebear/tars/internal/focuschat"
	"github.com/devlikebear/tars/internal/session"
	"github.com/rs/zerolog"
)

// migrateDeviceChats moves the "Phone · <device>" chat sessions into focus
// chats once per workspace (docs/plans/focus-chat C11). A failure is only
// logged: the sessions stay as they were and the next start tries again.
// The sessions keep their permission mode (manual).
func migrateDeviceChats(sessions *session.Store, auth *consoleauth.Store, logger zerolog.Logger) {
	if sessions == nil || auth == nil {
		return
	}
	exists := func(id string) bool {
		_, err := sessions.Get(id)
		return err == nil
	}
	n, err := focuschat.New(sessions.WorkspaceDir()).MigrateDeviceChats(auth.DeviceChatSessions, exists)
	if err != nil {
		logger.Warn().Err(err).Msg("focus chats: could not move the device chats")
		return
	}
	if n > 0 {
		logger.Info().Int("chats", n).Msg("focus chats: moved the device chats")
	}
}

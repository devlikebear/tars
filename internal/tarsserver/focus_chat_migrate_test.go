package tarsserver

import (
	"testing"

	"github.com/devlikebear/tars/internal/consoleauth"
	"github.com/devlikebear/tars/internal/focuschat"
	"github.com/devlikebear/tars/internal/session"
	"github.com/rs/zerolog"
)

func TestMigrateDeviceChatsAtStart(t *testing.T) {
	dir := t.TempDir()
	sessions := session.NewStore(dir)
	auth := consoleauth.NewStore(dir)
	sess, err := sessions.Create("Phone · iPhone")
	if err != nil {
		t.Fatal(err)
	}
	if err := sessions.SetPermissionMode(sess.ID, "manual"); err != nil {
		t.Fatal(err)
	}
	if err := auth.SetDeviceChatSession("dev-1", sess.ID); err != nil {
		t.Fatal(err)
	}
	if err := auth.SetDeviceChatSession("dev-2", "gone"); err != nil {
		t.Fatal(err)
	}
	migrateDeviceChats(sessions, auth, zerolog.Nop())
	migrateDeviceChats(sessions, auth, zerolog.Nop())
	all, err := focuschat.New(dir).List()
	if err != nil || len(all) != 1 || all[0].SessionID != sess.ID || all[0].DeviceID != "dev-1" || all[0].CreatedBy != focuschat.CreatedByPhone {
		t.Fatalf("focus chats = %+v %v", all, err)
	}
	got, _ := sessions.Get(sess.ID)
	if got.PermissionMode != "manual" {
		t.Fatalf("permission mode = %q", got.PermissionMode)
	}
	migrateDeviceChats(nil, auth, zerolog.Nop())
}

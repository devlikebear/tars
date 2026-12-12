package focuschat

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// DeviceChatsFrom is the one-time move of the "Phone · <device>" chat
// sessions (docs/decisions/mobile-remote.md §8) into focus chats
// (docs/plans/focus-chat C11): each device's session becomes a focus chat
// started on the phone by that device. A session that no longer exists is
// skipped, and so is one that already has a record — running it twice adds
// nothing. The result is ordered by session id so the file is stable.
func DeviceChatsFrom(devices map[string]string, exists func(sessionID string) bool, have []Chat) []Chat {
	known := map[string]bool{}
	for _, c := range have {
		known[c.SessionID] = true
	}
	var out []Chat
	for device, sessionID := range devices {
		device, sessionID = strings.TrimSpace(device), strings.TrimSpace(sessionID)
		if device == "" || sessionID == "" || known[sessionID] || !exists(sessionID) {
			continue
		}
		known[sessionID] = true
		out = append(out, Chat{SessionID: sessionID, CreatedBy: CreatedByPhone, DeviceID: device, Tasks: []Task{}})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SessionID < out[j].SessionID })
	return out
}

// migratedMark is the file that says the device chats were moved: the move
// runs once per workspace, not on every start.
func (s *Store) migratedMark() string {
	return filepath.Join(filepath.Dir(s.path), "device-chats-migrated")
}

// MigrateDeviceChats moves the device chats into this store once. It does
// nothing when the mark is there; otherwise it adds what DeviceChatsFrom
// gives and then writes the mark. It returns how many chats it added.
func (s *Store) MigrateDeviceChats(devices func() (map[string]string, error), exists func(sessionID string) bool) (int, error) {
	if _, err := os.Stat(s.migratedMark()); err == nil {
		return 0, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return 0, err
	}
	found, err := devices()
	if err != nil {
		return 0, err
	}
	added := 0
	if err := s.update(func(f *file) error {
		moved := DeviceChatsFrom(found, exists, f.Chats)
		if len(moved) == 0 {
			return errUnchanged
		}
		f.Chats = append(f.Chats, moved...)
		added = len(moved)
		return nil
	}); err != nil {
		return 0, err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return added, err
	}
	return added, os.WriteFile(s.migratedMark(), []byte("device chats moved into focus chats\n"), 0o600)
}

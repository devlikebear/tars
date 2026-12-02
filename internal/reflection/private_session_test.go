package reflection

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/session"
)

// Reflection never reads a focus pipeline's own team for memory, and never
// deletes one: it goes with its owner.
func TestReflectionLeavesPrivateSessionsAlone(t *testing.T) {
	workspace := newTestWorkspace(t)
	dir := filepath.Join(workspace, "sessions")
	turn := []session.Message{{Role: "user", Content: "I prefer dark mode for terminals"}, {Role: "assistant", Content: "Noted."}}
	writeTranscript(t, dir, "priv", turn)
	writeTranscript(t, dir, "plain", turn)
	now := time.Now()
	private := session.Session{ID: "priv", Kind: session.KindFocusPrivate, Hidden: true, OwnerSessionID: "o", UpdatedAt: now}
	job := &MemoryJob{WorkspaceDir: workspace, Sessions: &fakeSessionSource{dir: dir, sessions: []session.Session{private}}, Now: func() time.Time { return now }}
	result, err := job.Run(context.Background())
	if err != nil || result.Details["candidates_added"].(int) != 0 || result.Details["sessions_scanned"].(int) != 0 {
		t.Fatalf("private: %+v, %v", result, err)
	}
	plain := session.Session{ID: "plain", UpdatedAt: now}
	job.Sessions = &fakeSessionSource{dir: dir, sessions: []session.Session{plain}}
	if result, err := job.Run(context.Background()); err != nil || result.Details["candidates_added"].(int) != 1 {
		t.Fatalf("an ordinary session was not read: %+v, %v", result, err)
	}

	empty := t.TempDir()
	touchEmptyTranscript(t, empty, "priv")
	private.UpdatedAt = now.Add(-48 * time.Hour)
	deleter := &fakeSessionDeleter{dir: empty, sessions: []session.Session{private}}
	cleanup := &KBCleanupJob{Sessions: deleter, EmptySessionAge: time.Hour, Now: func() time.Time { return now }}
	if _, err := cleanup.Run(context.Background()); err != nil || len(deleter.deleted) != 0 {
		t.Fatalf("deleted %v, %v", deleter.deleted, err)
	}
}

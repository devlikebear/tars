package session

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestStoreSetUpstreamSessionID_PersistsAndRoundTrips(t *testing.T) {
	store := NewStore(t.TempDir())
	sess, err := store.Create("chat")
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	if sess.UpstreamSessionID != "" {
		t.Fatalf("new session should have empty upstream id, got %q", sess.UpstreamSessionID)
	}

	if err := store.SetUpstreamSessionID(sess.ID, "  sess-upstream-1  "); err != nil {
		t.Fatalf("set upstream: %v", err)
	}
	reloaded, err := store.Get(sess.ID)
	if err != nil {
		t.Fatalf("reload session: %v", err)
	}
	if reloaded.UpstreamSessionID != "sess-upstream-1" {
		t.Fatalf("expected trimmed upstream id, got %q", reloaded.UpstreamSessionID)
	}

	// Clearing.
	if err := store.SetUpstreamSessionID(sess.ID, ""); err != nil {
		t.Fatalf("clear upstream: %v", err)
	}
	cleared, err := store.Get(sess.ID)
	if err != nil {
		t.Fatalf("reload session: %v", err)
	}
	if cleared.UpstreamSessionID != "" {
		t.Fatalf("expected cleared upstream id, got %q", cleared.UpstreamSessionID)
	}
}

func TestStoreSetUpstreamSessionID_NoBumpWhenUnchanged(t *testing.T) {
	store := NewStore(t.TempDir())
	sess, err := store.Create("chat")
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := store.SetUpstreamSessionID(sess.ID, "sess-X"); err != nil {
		t.Fatalf("first set: %v", err)
	}
	first, err := store.Get(sess.ID)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if err := store.SetUpstreamSessionID(sess.ID, "sess-X"); err != nil {
		t.Fatalf("idempotent set: %v", err)
	}
	again, err := store.Get(sess.ID)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if !again.UpdatedAt.Equal(first.UpdatedAt) {
		t.Fatalf("UpdatedAt must not bump when value is unchanged: before=%v after=%v", first.UpdatedAt, again.UpdatedAt)
	}
}

func TestStoreSetUpstreamSessionID_UnknownSession(t *testing.T) {
	store := NewStore(t.TempDir())
	if err := store.SetUpstreamSessionID("nope", "sess-Y"); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("expected ErrSessionNotFound, got %v", err)
	}
}

// The ID and the kind that made it change together, whichever setter runs.
func TestStoreSetUpstreamSession_KeepsIDAndKindTogether(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	sess, err := store.Create("main")
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		name             string
		set              func() error
		wantID, wantKind string
	}{
		{"both", func() error { return store.SetUpstreamSession(sess.ID, " claude-code-cli ", " c-1 ") }, "c-1", "claude-code-cli"},
		{"kind only", func() error { return store.SetUpstreamSession(sess.ID, "antigravity-cli", "c-1") }, "c-1", "antigravity-cli"},
		{"an ID without a kind", func() error { return store.SetUpstreamSessionID(sess.ID, "c-2") }, "c-2", ""},
		{"both again", func() error { return store.SetUpstreamSession(sess.ID, "claude-code-cli", "c-3") }, "c-3", "claude-code-cli"},
		{"cleared", func() error { return store.SetUpstreamSession(sess.ID, "claude-code-cli", "") }, "", ""},
	} {
		if err := step.set(); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		got, err := NewStore(dir).Get(sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.UpstreamSessionID != step.wantID || got.UpstreamSessionKind != step.wantKind {
			t.Fatalf("%s: stored %q from %q, want %q from %q", step.name,
				got.UpstreamSessionID, got.UpstreamSessionKind, step.wantID, step.wantKind)
		}
	}
}

// A session file without the kind, as older versions save it, loads with its
// ID and an empty kind.
func TestStoreLoadsSessionSavedWithoutUpstreamKind(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	sess, err := store.Create("old")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetUpstreamSessionID(sess.ID, "saved-before"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(store.indexPath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "upstream_session_kind") {
		t.Fatalf("an unknown kind is written out: %s", raw)
	}
	got, err := NewStore(dir).Get(sess.ID)
	if err != nil || got.UpstreamSessionID != "saved-before" || got.UpstreamSessionKind != "" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

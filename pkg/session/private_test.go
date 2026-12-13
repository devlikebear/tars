package session

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"
)

// filesIn lists every file under dir with its content, for "nothing changed".
func filesIn(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := os.ReadFile(path)
		out[path] = string(raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func newPrivate(t *testing.T, store *Store, owner string) Session {
	t.Helper()
	sess, err := store.CreatePrivate(PrivateOwner{OwnerSessionID: owner, Purpose: PrivateBot, BotID: "maker", Title: "maker"})
	if err != nil {
		t.Fatal(err)
	}
	return sess
}

func TestCreatePrivateSavesItsOwner(t *testing.T) {
	store := NewStore(t.TempDir())
	owner, err := store.Create("a task")
	if err != nil {
		t.Fatal(err)
	}
	sess := newPrivate(t, store, owner.ID)
	got, err := NewStore(store.WorkspaceDir()).Get(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !got.IsPrivate() || !got.Hidden || got.Kind != KindFocusPrivate || got.OwnerSessionID != owner.ID ||
		got.PrivatePurpose != PrivateBot || got.BotID != "maker" {
		t.Fatalf("saved = %+v", got)
	}

	for _, bad := range []PrivateOwner{
		{Purpose: PrivateBot, BotID: "maker"},                                  // no owner
		{OwnerSessionID: owner.ID, Purpose: "chat", BotID: "maker"},            // unknown purpose
		{OwnerSessionID: owner.ID, Purpose: PrivateBot},                        // a bot needs its id
		{OwnerSessionID: owner.ID, Purpose: PrivateQA, BotID: "maker"},         // only a bot has one
		{OwnerSessionID: sess.ID, Purpose: PrivateSecondOpinion},               // owned by a private one
		{OwnerSessionID: "sess_missing", Purpose: PrivateSecondOpinion},        // no such owner
		{OwnerSessionID: "../x", Purpose: PrivateQA},                           // not an id
		{OwnerSessionID: owner.ID + " ", Purpose: PrivateQA, BotID: " "},       // spaces are not ids
		{OwnerSessionID: owner.ID, Purpose: PrivateBot, BotID: "maker\nother"}, // not a bot id
		{OwnerSessionID: owner.ID, Purpose: PrivateEngine, BotID: "gen/1"},     // not a plain key
	} {
		if _, err := store.CreatePrivate(bad); err == nil {
			t.Errorf("created %+v", bad)
		}
	}
	// An engine conversation may be keyed by its generation.
	if gen, err := store.CreatePrivate(PrivateOwner{OwnerSessionID: owner.ID, Purpose: PrivateEngine, BotID: "gen-1"}); err != nil || gen.BotID != "gen-1" {
		t.Fatalf("engine generation: %+v %v", gen, err)
	}
	if _, err := store.CreateWithOptions("x", KindFocusPrivate, true); err == nil {
		t.Fatal("created a private session without an owner")
	}
}

// Every store method that changes a session refuses a private one, and
// changes nothing. The reflection check below keeps this list complete.
func TestEveryChangeRefusesAPrivateSession(t *testing.T) {
	changes := map[string]func(s *Store, id string) error{
		"Touch":                func(s *Store, id string) error { return s.Touch(id, time.Now()) },
		"SetTitle":             func(s *Store, id string) error { return s.SetTitle(id, "x") },
		"SetArchived":          func(s *Store, id string) error { _, err := s.SetArchived(id, true); return err },
		"SetPinned":            func(s *Store, id string) error { _, err := s.SetPinned(id, true); return err },
		"SetToolConfig":        func(s *Store, id string) error { return s.SetToolConfig(id, &SessionToolConfig{}) },
		"SetAutomationConsent": func(s *Store, id string) error { return s.SetAutomationConsent(id, &SessionAutomationConsent{}) },
		"SetStyleControl":      func(s *Store, id string) error { return s.SetStyleControl(id, &SessionStyleControl{}) },
		"SetPromptOverride":    func(s *Store, id string) error { return s.SetPromptOverride(id, "x") },
		"SetGoal":              func(s *Store, id string) error { _, err := s.SetGoal(id, &SessionGoal{Description: "x"}); return err },
		"ClearGoal":            func(s *Store, id string) error { _, err := s.ClearGoal(id); return err },
		"SetCritic":            func(s *Store, id string) error { _, err := s.SetCritic(id, &SessionCritic{}); return err },
		"UpdateCriticProgress": func(s *Store, id string) error {
			_, err := s.UpdateCriticProgress(id, func(c *SessionCritic) *SessionCritic { return c })
			return err
		},
		"TakePendingCriticFeedback": func(s *Store, id string) error { _, err := s.TakePendingCriticFeedback(id); return err },
		"UpdateGoalProgress": func(s *Store, id string) error {
			_, err := s.UpdateGoalProgress(id, func(g *SessionGoal) *SessionGoal { return g })
			return err
		},
		"SetLastCompactionMode": func(s *Store, id string) error { return s.SetLastCompactionMode(id, "x") },
		"SetWorkDirs":           func(s *Store, id string) error { return s.SetWorkDirs(id, nil, "") },
		"SetWorktree":           func(s *Store, id string) error { return s.SetWorktree(id, nil) },
		"SetIsolation":          func(s *Store, id string) error { return s.SetIsolation(id, IsolationOff) },
		"SetUpstreamSessionID":  func(s *Store, id string) error { return s.SetUpstreamSessionID(id, "u") },
		"SetUpstreamSession":    func(s *Store, id string) error { return s.SetUpstreamSession(id, "k", "u", nil) },
		"SwapUpstreamSession": func(s *Store, id string) error {
			_, err := s.SwapUpstreamSession(id, "", "k", "u", nil)
			return err
		},
		"SetPermissionMode": func(s *Store, id string) error { return s.SetPermissionMode(id, "plan") },
		"SetTierPin":        func(s *Store, id string) error { return s.SetTierPin(id, "light") },
		"SetCurrentDir":     func(s *Store, id string) error { return s.SetCurrentDir(id, t.TempDir()) },
		"SwitchCurrentDir": func(s *Store, id string) error {
			_, err := s.SwitchCurrentDir(id, t.TempDir())
			return err
		},
		"Delete":    func(s *Store, id string) error { return s.Delete(id) },
		"SaveTasks": func(s *Store, id string) error { return s.SaveTasks(id, SessionTasks{}) },
		"ForkFromMessage": func(s *Store, id string) error {
			_, err := s.ForkFromMessage(id, "m1", ForkOptions{})
			return err
		},
	}
	// These read, create, or work only through the methods above.
	others := map[string]bool{
		"Create": true, "CreateWithOptions": true, "CreatePrivate": true, "EnsureMain": true, "EnsureWorker": true,
		"Get": true, "GetReadOnly": true, "List": true, "ListReadOnly": true, "ListAll": true, "Latest": true, "LatestAll": true, "EligibleCwds": true,
		"GetCurrentDir": true, "GetTasks": true, "ListSessionsWithPlans": true, "TranscriptPath": true,
		"WorkspaceDir": true, "SetTasksSavedHook": true, "SetDeleteHook": true,
		"DeletePrivateOwnedBy": true, "SweepOrphanPrivate": true,
		// These change only the private session their access names
		// (TestPrivateWritesNeedTheirAccess).
		"TouchPrivate": true, "SetPrivateLastCompactionMode": true,
		"SetPrivateUpstreamSession": true, "SwapPrivateUpstreamSession": true,
	}
	typ := reflect.TypeOf(&Store{})
	var missing []string
	for i := range typ.NumMethod() {
		name := typ.Method(i).Name
		if changes[name] == nil && !others[name] {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("store methods not listed as a change or as safe: %v", missing)
	}

	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			store := NewStore(t.TempDir())
			owner, err := store.Create("a task")
			if err != nil {
				t.Fatal(err)
			}
			sess := newPrivate(t, store, owner.ID)
			if err := AppendMessage(store.TranscriptPath(sess.ID), Message{ID: "m1", Role: "user", Content: "private", Timestamp: time.Now()}); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(store.tasksPath(sess.ID), []byte(`{"tasks":[]}`), 0o600); err != nil {
				t.Fatal(err)
			}
			before := filesIn(t, store.WorkspaceDir())
			if err := change(store, sess.ID); !errors.Is(err, ErrSessionPrivate) {
				t.Fatalf("err = %v", err)
			}
			if after := filesIn(t, store.WorkspaceDir()); !reflect.DeepEqual(before, after) {
				t.Fatalf("files changed:\n%v\n%v", before, after)
			}
			// An ordinary session still works.
			if err := change(store, owner.ID); errors.Is(err, ErrSessionPrivate) {
				t.Fatalf("an ordinary session: %v", err)
			}
		})
	}
}

// Fork with tasks still works: the check takes no second lock.
func TestForkWithTasksStillWorks(t *testing.T) {
	store := NewStore(t.TempDir())
	parent, err := store.Create("p")
	if err != nil {
		t.Fatal(err)
	}
	if err := AppendMessage(store.TranscriptPath(parent.ID), Message{ID: "m1", Role: "user", Content: "hi", Timestamp: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveTasks(parent.ID, SessionTasks{Tasks: []Task{{ID: "t1", Title: "x", Status: "pending"}}}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := store.ForkFromMessage(parent.ID, "m1", ForkOptions{}); done <- err }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("fork did not return")
	}
}

func TestPrivateAccessMatchesOneSession(t *testing.T) {
	store := NewStore(t.TempDir())
	owner, err := store.Create("a task")
	if err != nil {
		t.Fatal(err)
	}
	sess := newPrivate(t, store, owner.ID)
	ok := NewPrivateAccess(sess.ID, owner.ID, PrivateBot, "maker")
	if !ok.Allows(sess) {
		t.Fatal("the matching access was refused")
	}
	for _, a := range []PrivateAccess{
		{},
		NewPrivateAccess("other", owner.ID, PrivateBot, "maker"),
		NewPrivateAccess(sess.ID, "other", PrivateBot, "maker"),
		NewPrivateAccess(sess.ID, owner.ID, PrivateQA, "maker"),
		NewPrivateAccess(sess.ID, owner.ID, PrivateBot, "reviewer"),
	} {
		if a.Allows(sess) {
			t.Errorf("%+v allowed", a)
		}
	}
	if ok.Allows(owner) {
		t.Fatal("private access allowed an ordinary session")
	}
	// Only the kind makes a session private, whatever else it holds.
	notPrivate := sess
	notPrivate.Kind = ""
	if ok.Allows(notPrivate) {
		t.Fatal("private access allowed a session that is not private")
	}
	// A private session an older TARS saved without its owner is never
	// matched, and stays private.
	oldSaved := sess
	oldSaved.OwnerSessionID, oldSaved.PrivatePurpose, oldSaved.BotID = "", "", ""
	if NewPrivateAccess(sess.ID, "", "", "").Allows(oldSaved) || !oldSaved.IsPrivate() {
		t.Fatal("a private session without an owner was opened")
	}
}

func TestDeletePrivateOwnedByDeletesOnlyThatOwners(t *testing.T) {
	store := NewStore(t.TempDir())
	a, _ := store.Create("a")
	b, _ := store.Create("b")
	mine := []Session{newPrivate(t, store, a.ID), newPrivate(t, store, a.ID)}
	theirs := newPrivate(t, store, b.ID)
	for _, s := range append(mine, theirs) {
		if err := AppendMessage(store.TranscriptPath(s.ID), Message{Role: "user", Content: "x", Timestamp: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	var deleted []string
	store.SetDeleteHook(func(id string) { deleted = append(deleted, id) })

	n, err := store.DeletePrivateOwnedBy(a.ID)
	if err != nil || n != 2 {
		t.Fatalf("deleted %d, %v", n, err)
	}
	for _, s := range mine {
		if _, err := store.Get(s.ID); !errors.Is(err, ErrSessionNotFound) {
			t.Fatalf("%s kept: %v", s.ID, err)
		}
		if _, err := os.Stat(store.TranscriptPath(s.ID)); !os.IsNotExist(err) {
			t.Fatalf("transcript kept: %v", err)
		}
	}
	for _, id := range []string{a.ID, b.ID, theirs.ID} {
		if _, err := store.Get(id); err != nil {
			t.Fatalf("%s deleted: %v", id, err)
		}
	}
	sort.Strings(deleted)
	want := []string{mine[0].ID, mine[1].ID}
	sort.Strings(want)
	if !reflect.DeepEqual(deleted, want) {
		t.Fatalf("delete hook saw %v", deleted)
	}
	// An ordinary session is never deleted this way, whatever it holds.
	plain, _ := store.Create("plain")
	editIndex(t, store, func(index map[string]Session) {
		s := index[plain.ID]
		s.OwnerSessionID = b.ID
		index[plain.ID] = s
	})
	if n, err := store.DeletePrivateOwnedBy(b.ID); err != nil || n != 1 {
		t.Fatalf("deleted %d, %v", n, err)
	}
	wantSession(t, store, plain.ID)
	if n, err := store.DeletePrivateOwnedBy(" "); err == nil || n != 0 {
		t.Fatal("an empty owner deleted something")
	}
}

// At start-up a private session is deleted only when its saved owner is
// missing from a fully readable index. Anything else keeps it.
func TestSweepOrphanPrivateDeletesOnlyWhatItCanProve(t *testing.T) {
	store := NewStore(t.TempDir())
	owner, _ := store.Create("owner")
	gone, _ := store.Create("gone")
	kept := newPrivate(t, store, owner.ID)
	orphan := newPrivate(t, store, gone.ID)
	noOwner := newPrivate(t, store, owner.ID)
	editIndex(t, store, func(index map[string]Session) {
		delete(index, gone.ID) // its owner went without its cleanup
		s := index[noOwner.ID]
		s.OwnerSessionID = "" // as an older TARS saves it
		index[noOwner.ID] = s
	})

	n, err := store.SweepOrphanPrivate()
	if err != nil || n != 1 {
		t.Fatalf("swept %d, %v", n, err)
	}
	if _, err := store.Get(orphan.ID); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("orphan kept: %v", err)
	}
	for _, id := range []string{kept.ID, noOwner.ID, owner.ID} {
		if _, err := store.Get(id); err != nil {
			t.Fatalf("%s deleted: %v", id, err)
		}
	}
}

func TestSweepOrphanPrivateNeverGuesses(t *testing.T) {
	t.Run("no index", func(t *testing.T) {
		store := NewStore(t.TempDir())
		if n, err := store.SweepOrphanPrivate(); err != nil || n != 0 {
			t.Fatalf("swept %d, %v", n, err)
		}
	})
	t.Run("unreadable index", func(t *testing.T) {
		store := NewStore(t.TempDir())
		owner, _ := store.Create("owner")
		newPrivate(t, store, owner.ID)
		if err := os.WriteFile(store.indexPath(), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		before := filesIn(t, store.WorkspaceDir())
		if n, err := store.SweepOrphanPrivate(); err == nil || n != 0 {
			t.Fatalf("swept %d, %v", n, err)
		}
		if after := filesIn(t, store.WorkspaceDir()); !reflect.DeepEqual(before, after) {
			t.Fatal("an unreadable index changed files")
		}
	})
	t.Run("the folder is a file", func(t *testing.T) {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "sessions"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		// An error here, or an empty index on Windows, where this reads
		// as missing: either way nothing goes.
		if n, _ := NewStore(root).SweepOrphanPrivate(); n != 0 {
			t.Fatalf("swept %d", n)
		}
	})
}

func TestAnIndexWithoutTheFieldsLoads(t *testing.T) {
	store := NewStore(t.TempDir())
	if err := os.MkdirAll(store.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	old := `{"s1":{"id":"s1","title":"t","kind":"focus_private","hidden":true,"created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:00:00Z"}}`
	if err := os.WriteFile(store.indexPath(), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	sess, err := store.Get("s1")
	if err != nil || !sess.IsPrivate() || sess.OwnerSessionID != "" {
		t.Fatalf("%+v, %v", sess, err)
	}
	if err := store.SetTitle("s1", "renamed"); !errors.Is(err, ErrSessionPrivate) {
		t.Fatalf("err = %v", err)
	}
}

func editIndex(t *testing.T, store *Store, edit func(map[string]Session)) {
	t.Helper()
	unlock := lockPath(store.indexPath())
	defer unlock()
	index, err := store.loadIndex()
	if err != nil {
		t.Fatal(err)
	}
	edit(index)
	if err := store.saveIndex(index); err != nil {
		t.Fatal(err)
	}
}

func wantSession(t *testing.T, store *Store, id string) {
	t.Helper()
	if _, err := store.Get(id); err != nil {
		t.Fatalf("%s is gone: %v", id, err)
	}
}

// A private session's own turn saves what it must through these, with the
// access that names it; nothing else can use them.
func TestPrivateWritesNeedTheirAccess(t *testing.T) {
	writes := map[string]func(s *Store, a PrivateAccess, id string) error{
		"TouchPrivate": func(s *Store, a PrivateAccess, id string) error { return s.TouchPrivate(a, id, time.Now()) },
		"SetPrivateLastCompactionMode": func(s *Store, a PrivateAccess, id string) error {
			return s.SetPrivateLastCompactionMode(a, id, "llm")
		},
		"SetPrivateUpstreamSession": func(s *Store, a PrivateAccess, id string) error {
			return s.SetPrivateUpstreamSession(a, id, "claude-code-cli", "up-1", nil)
		},
		"SwapPrivateUpstreamSession": func(s *Store, a PrivateAccess, id string) error {
			_, err := s.SwapPrivateUpstreamSession(a, id, "", "claude-code-cli", "up-1", nil)
			return err
		},
	}
	for name, write := range writes {
		t.Run(name, func(t *testing.T) {
			store := NewStore(t.TempDir())
			owner, _ := store.Create("a task")
			sess := newPrivate(t, store, owner.ID)
			other := newPrivate(t, store, owner.ID)
			right := NewPrivateAccess(sess.ID, owner.ID, PrivateBot, "maker")
			before := filesIn(t, store.WorkspaceDir())
			for what, try := range map[string]func() error{
				"no access":            func() error { return write(store, PrivateAccess{}, sess.ID) },
				"another session's":    func() error { return write(store, NewPrivateAccess(other.ID, owner.ID, PrivateBot, "maker"), sess.ID) },
				"on an ordinary one":   func() error { return write(store, right, owner.ID) },
				"another owner's name": func() error { return write(store, NewPrivateAccess(sess.ID, "x", PrivateBot, "maker"), sess.ID) },
			} {
				if err := try(); !errors.Is(err, ErrSessionPrivate) {
					t.Errorf("%s: %v", what, err)
				}
			}
			if after := filesIn(t, store.WorkspaceDir()); !reflect.DeepEqual(before, after) {
				t.Fatal("a refused write changed files")
			}
			if err := write(store, right, sess.ID); err != nil {
				t.Fatalf("with its access: %v", err)
			}
			got, _ := store.Get(sess.ID)
			switch name {
			case "SetPrivateLastCompactionMode":
				if got.LastCompactionMode != "llm" {
					t.Fatalf("mode = %q", got.LastCompactionMode)
				}
			case "SetPrivateUpstreamSession", "SwapPrivateUpstreamSession":
				if got.UpstreamSessionID != "up-1" || got.UpstreamSessionKind != "claude-code-cli" {
					t.Fatalf("upstream = %q %q", got.UpstreamSessionID, got.UpstreamSessionKind)
				}
			}
			// The plain methods still refuse it.
			if err := store.Touch(sess.ID, time.Now()); !errors.Is(err, ErrSessionPrivate) {
				t.Fatalf("Touch = %v", err)
			}
		})
	}
}

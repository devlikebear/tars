package tarsserver

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/session"
	"github.com/rs/zerolog"
)

// privateOf creates a focus_private session owned by owner.
func privateOf(t *testing.T, store *session.Store, owner string) session.Session {
	t.Helper()
	sess, err := store.CreatePrivate(session.PrivateOwner{OwnerSessionID: owner, Purpose: session.PrivateQA})
	if err != nil {
		t.Fatal(err)
	}
	return sess
}

func waitGone(t *testing.T, store *session.Store, ids ...string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for _, id := range ids {
		for {
			_, err := store.Get(id)
			if errors.Is(err, session.ErrSessionNotFound) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s was not deleted: %v", id, err)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
}

func wantKept(t *testing.T, store *session.Store, ids ...string) {
	t.Helper()
	for _, id := range ids {
		if _, err := store.Get(id); err != nil {
			t.Fatalf("%s was deleted: %v", id, err)
		}
	}
}

// Deleting a pipeline's session deletes the private sessions it owns, found
// by their saved owner, even when its pipeline file cannot be read. That
// file is then kept: it may hold the only list of its older Q&A sessions.
func TestDeletingAPipelineSessionDeletesItsPrivateSessions(t *testing.T) {
	for _, readable := range []bool{true, false} {
		name := "readable"
		if !readable {
			name = "unreadable"
		}
		t.Run(name, func(t *testing.T) {
			store := session.NewStore(t.TempDir())
			attachSessionDeleteHooks(store, focusPipelineCleanup(store, zerolog.Nop()))
			p, _ := store.Create("a task")
			other, _ := store.Create("other")
			qa, _ := store.CreateWithOptions("qa", "worker", true) // saved before private sessions
			pipeline := focuspipeline.New(p.ID, "goal", time.Now())
			pipeline.QASessionID = qa.ID
			if err := focusStoreFor(store).Save(pipeline); err != nil {
				t.Fatal(err)
			}
			mine := []string{privateOf(t, store, p.ID).ID, privateOf(t, store, p.ID).ID}
			theirs := privateOf(t, store, other.ID).ID
			if !readable {
				breakPipelineFile(t, store, p.ID, `{"goal":"`+secretInPipeline)
			}

			if err := store.Delete(p.ID); err != nil {
				t.Fatal(err)
			}
			waitGone(t, store, mine...)
			wantKept(t, store, theirs, other.ID)
			_, statErr := os.Stat(pipelinePath(store, p.ID))
			if readable {
				waitGone(t, store, qa.ID)
				if !os.IsNotExist(statErr) {
					t.Fatalf("the pipeline file was kept: %v", statErr)
				}
			} else {
				wantKept(t, store, qa.ID)
				if statErr != nil {
					t.Fatalf("an unreadable pipeline file was deleted: %v", statErr)
				}
			}
		})
	}
}

// At start-up, a pipeline file left by a deleted session takes its private
// and older hidden sessions with it, and a private session whose owner is
// gone is deleted. Nothing whose owner exists, or cannot be named, goes.
func TestStartupSweepDeletesWhatADeletedPipelineLeft(t *testing.T) {
	store := session.NewStore(t.TempDir())
	live, _ := store.Create("live")
	qa, _ := store.CreateWithOptions("qa", "worker", true)
	gone, _ := store.Create("gone")
	left := focuspipeline.New(gone.ID, "goal", time.Now())
	left.QASessionID = qa.ID
	if err := focusStoreFor(store).Save(left); err != nil {
		t.Fatal(err)
	}
	if err := focusStoreFor(store).Save(focuspipeline.New(live.ID, "goal", time.Now())); err != nil {
		t.Fatal(err)
	}
	orphan := privateOf(t, store, gone.ID)
	alsoOrphan := privateOf(t, store, gone.ID)
	kept := privateOf(t, store, live.ID)
	noPipeline, _ := store.Create("no pipeline")
	alone := privateOf(t, store, noPipeline.ID)
	// The sessions went with a TARS that had no cleanup for these.
	removeFromIndex(t, store, gone.ID)
	removeFromIndex(t, store, noPipeline.ID)

	if n := sweepOrphanFocusPipelines(store, zerolog.Nop()); n != 1 {
		t.Fatalf("swept %d pipelines", n)
	}
	waitGone(t, store, orphan.ID, alsoOrphan.ID, qa.ID, alone.ID)
	wantKept(t, store, kept.ID, live.ID)
	if _, ok, _ := focusStoreFor(store).Get(live.ID); !ok {
		t.Fatal("a live pipeline was swept")
	}
}

func removeFromIndex(t *testing.T, store *session.Store, id string) {
	t.Helper()
	// The delete hook is not set, so this leaves everything else.
	if err := store.Delete(id); err != nil {
		t.Fatal(err)
	}
}

// Retention never archives or deletes a private session: it goes with its
// owner.
func TestRetentionLeavesPrivateSessionsToTheirOwner(t *testing.T) {
	now := time.Now()
	old := now.Add(-400 * 24 * time.Hour)
	archived := old
	private := session.Session{ID: "p", Kind: session.KindFocusPrivate, OwnerSessionID: "o", UpdatedAt: old}
	archivedPrivate := private
	archivedPrivate.ID, archivedPrivate.ArchivedAt = "a", &archived
	plan := planSessionRetention([]session.Session{private, archivedPrivate}, sessionRetentionPolicy{ArchiveAfter: time.Hour, DeleteAfter: time.Hour}, now, "", nil)
	if len(plan.Archive)+len(plan.Delete)+len(plan.Warn) != 0 {
		t.Fatalf("plan = %+v", plan)
	}
}

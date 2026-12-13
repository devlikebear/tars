package tarsserver

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/devmemory"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/session"
	"github.com/rs/zerolog"
)

// internalMemoryFixture is a session store with one focus session whose
// folder is repo, and dev memory turns that map it to repo.
func internalMemoryFixture(t *testing.T, enabled bool) (*session.Store, *devMemoryTurns, string, string) {
	t.Helper()
	isolateGitEnv(t)
	ws := t.TempDir()
	repo := filepath.Join(t.TempDir(), "app")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	store := session.NewStore(ws)
	sess, err := store.Create("TARS server refactor")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetWorkDirs(sess.ID, []string{repo}, repo); err != nil {
		t.Fatal(err)
	}
	turns := newDevMemoryTurns(ws, enabled, zerolog.Nop())
	turns.topLevel = func(dir string) (string, bool) { return repo, filepath.Base(dir) == "app" }
	return store, turns, repo, sess.ID
}

// stoppedWithNote is a pipeline whose plan a person approved with a note,
// then stopped.
func stoppedWithNote(t *testing.T, id, note string) focuspipeline.Pipeline {
	t.Helper()
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	p := focuspipeline.New(id, "Refactor", at)
	plan := &focuspipeline.Plan{Goal: "Split run management", Tasks: []focuspipeline.PlanTask{{Title: "Keep the external API", Done: "ok"}}, Verify: []string{"make test"}}
	steps := []focuspipeline.Event{
		{Kind: focuspipeline.EventTurnCompleted, Turn: 1, Blocks: focuspipeline.Blocks{Plan: plan}},
		{Kind: focuspipeline.EventGate, Gate: focuspipeline.GatePlan, Action: focuspipeline.GateApprove, Note: note, By: focuspipeline.AnswerDesk},
		{Kind: focuspipeline.EventStop},
	}
	for _, ev := range steps {
		var err error
		if p, _, err = focuspipeline.Apply(p, ev, at); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func TestInternalMemoryRecordsAnEndedPipelineOnlyWhileOn(t *testing.T) {
	store, turns, repo, id := internalMemoryFixture(t, false)
	p := stoppedWithNote(t, id, "Keep the API for the mobile app")
	turns.recordPipeline(store, p)
	if _, err := os.Stat(devmemory.DirPath(turns.workspace)); !os.IsNotExist(err) {
		t.Fatalf("off, the dev memory folder was touched: %v", err)
	}

	turns.enabled.Store(true)
	turns.recordPipeline(store, p)
	f, err := devmemory.LoadMemory(turns.workspace, devmemory.RepoKey(repo))
	if err != nil {
		t.Fatal(err)
	}
	var person *devmemory.Memory
	for i := range f.Memories {
		if strings.Contains(f.Memories[i].Text, "mobile app") {
			person = &f.Memories[i]
		}
	}
	if person == nil || person.State != devmemory.StateConfirmed || person.Sources[0].Task != "TARS server refactor" || person.Sources[0].SessionID != id {
		t.Fatalf("memories = %+v", f.Memories)
	}

	// A running pipeline changes nothing: what it gave when it stopped stays.
	running := focuspipeline.New(id, "Refactor", time.Now())
	turns.recordPipeline(store, running)
	if g, _ := devmemory.LoadMemory(turns.workspace, devmemory.RepoKey(repo)); len(g.Memories) != len(f.Memories) {
		t.Fatalf("a running pipeline changed memory: %+v", g.Memories)
	}

	// The pipeline is deleted: its facts go.
	turns.pipelineGone(id)
	if g, _ := devmemory.LoadMemory(turns.workspace, devmemory.RepoKey(repo)); len(g.Memories) != 0 {
		t.Fatalf("left after delete: %+v", g.Memories)
	}
}

func TestEvidenceRecorderTellsMemoryOfEndsAndDeletes(t *testing.T) {
	store, turns, repo, id := internalMemoryFixture(t, true)
	r := newTemplateEvidenceRecorder(store, zerolog.Nop())
	r.settle = time.Millisecond
	r.onPipeline = func(p focuspipeline.Pipeline) { turns.recordPipeline(store, p) }
	r.onGone = turns.pipelineGone
	fs := focusStoreFor(store)
	if err := fs.Save(stoppedWithNote(t, id, "Keep the API for the mobile app")); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.start(ctx)
	waitFor(t, "recorded", func() bool {
		g, _ := devmemory.LoadMemory(turns.workspace, devmemory.RepoKey(repo))
		return len(g.Memories) > 0
	})
	if err := fs.Delete(id); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "dropped", func() bool {
		g, _ := devmemory.LoadMemory(turns.workspace, devmemory.RepoKey(repo))
		return len(g.Memories) == 0
	})
}

func TestInternalMemorySweepDropsTasksDeletedWhileDown(t *testing.T) {
	store, turns, repo, id := internalMemoryFixture(t, true)
	turns.recordPipeline(store, stoppedWithNote(t, id, "Keep the API for the mobile app"))
	// The pipeline file never existed in the store (deleted while the
	// server was down): the sweep drops what it gave.
	turns.sweepGone(focusStoreFor(store))
	if g, _ := devmemory.LoadMemory(turns.workspace, devmemory.RepoKey(repo)); len(g.Memories) != 0 {
		t.Fatalf("left: %+v", g.Memories)
	}
}

func memGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := memoryGitOut(dir, append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...)...)
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return out
}

func TestInternalMemoryRecordsFilesAndChecksThemAfterARestart(t *testing.T) {
	store, turns, repo, id := internalMemoryFixture(t, true)
	memGit(t, repo, "init", "-q", "-b", "main")
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("api.go", "package api\n")
	write("other.go", "package other\n")
	memGit(t, repo, "add", ".")
	memGit(t, repo, "commit", "-qm", "base")
	base := gitHead(repo)
	write("api.go", "package api // kept\n")
	memGit(t, repo, "commit", "-qam", "task")

	p := stoppedWithNote(t, id, "Keep the API for the mobile app")
	p.BaseCommit = base
	if err := focusStoreFor(store).Save(p); err != nil {
		t.Fatal(err)
	}
	turns.recordPipeline(store, p)
	f, _ := devmemory.LoadMemory(turns.workspace, devmemory.RepoKey(repo))
	if len(f.Memories) == 0 || f.Memories[0].Sources[0].Commit != gitHead(repo) || strings.Join(f.Memories[0].Sources[0].Files, ",") != "api.go" {
		t.Fatalf("recorded %+v", f.Memories)
	}

	// Another file changes: nothing to check again.
	write("other.go", "package other // changed\n")
	memGit(t, repo, "commit", "-qam", "other")
	turns.sweepGone(focusStoreFor(store))
	if g, _ := devmemory.LoadMemory(turns.workspace, devmemory.RepoKey(repo)); g.Memories[0].Revalidate {
		t.Fatal("an unrelated change marked the memory")
	}
	// The task's file changes: the memory needs checking again.
	write("api.go", "package api // removed\n")
	memGit(t, repo, "commit", "-qam", "api")
	turns.sweepGone(focusStoreFor(store))
	if g, _ := devmemory.LoadMemory(turns.workspace, devmemory.RepoKey(repo)); !g.Memories[0].Revalidate {
		t.Fatalf("not marked: %+v", g.Memories[0])
	}
	if changed, err := filesChangedSince(repo, "0000000000000000000000000000000000000000", []string{"api.go"}); err == nil || changed {
		t.Fatalf("unknown commit: %v %v", changed, err)
	}
	// A recorded commit that is not a commit id never reaches git: it
	// could be read as an option.
	if changed, err := filesChangedSince(repo, "--output=/tmp/x", []string{"api.go"}); !errors.Is(err, errUnknownCommit) || changed {
		t.Fatalf("option-shaped commit: %v %v", changed, err)
	}
	if files := taskFiles(repo, focuspipeline.Pipeline{BaseCommit: "--help"}, session.Session{CurrentDir: repo}); files != nil {
		t.Fatalf("option-shaped base: %v", files)
	}
}

// Session retention deleting a task is not a person taking their words
// back: its sweep marks the task's memory sources "task removed" before it
// deletes, so the delete hook and the start sweep leave the memory with its
// quote. A person deleting a task still takes them back.
func TestRetentionKeepsAPersonsMemoryButADeleteTakesItBack(t *testing.T) {
	store, turns, repo, id := internalMemoryFixture(t, true)
	focus := focusStoreFor(store)
	p := stoppedWithNote(t, id, "Keep the API for the mobile app")
	if err := focus.Save(p); err != nil {
		t.Fatal(err)
	}
	turns.recordPipeline(store, p)

	other, err := store.Create("Another refactor")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetWorkDirs(other.ID, []string{repo}, repo); err != nil {
		t.Fatal(err)
	}
	q := stoppedWithNote(t, other.ID, "Drop the cache, it hides bugs")
	if err := focus.Save(q); err != nil {
		t.Fatal(err)
	}
	turns.recordPipeline(store, q)
	attachSessionDeleteHooks(store, focusPipelineCleanup(store, zerolog.Nop()))

	clock := time.Now()
	if err := store.Touch(id, clock.Add(-8*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := store.Touch(other.ID, clock); err != nil {
		t.Fatal(err)
	}
	r := &sessionRetention{store: store, policy: sessionRetentionPolicyFromDays(7, 30), beforeDelete: turns.taskRemoved,
		logger: zerolog.Nop(), now: func() time.Time { return clock }}
	if got := r.sweep(context.Background()); got.Archived != 1 {
		t.Fatalf("archive sweep = %+v", got)
	}
	clock = clock.Add(31 * 24 * time.Hour)
	if got := r.sweep(context.Background()); got.Deleted != 1 {
		t.Fatalf("delete sweep = %+v", got)
	}
	// What the recorder does when the pipeline disappears, and at start.
	turns.pipelineGone(id)
	turns.sweepGone(focus)

	// The person deletes the other task: its words go.
	if err := store.Delete(other.ID); err != nil {
		t.Fatal(err)
	}
	turns.pipelineGone(other.ID)

	f, err := devmemory.LoadMemory(turns.workspace, devmemory.RepoKey(repo))
	if err != nil {
		t.Fatal(err)
	}
	var kept *devmemory.Memory
	for i, m := range f.Memories {
		if strings.Contains(m.Text, "cache") {
			t.Fatalf("a person's delete left %q", m.Text)
		}
		if strings.Contains(m.Text, "mobile app") {
			kept = &f.Memories[i]
		}
	}
	if kept == nil || kept.State != devmemory.StateConfirmed {
		t.Fatalf("retention took the person's memory: %+v", f.Memories)
	}
	for _, src := range kept.Sources {
		if src.TaskRemovedAt == nil || src.Quote == "" {
			t.Fatalf("source = %+v", src)
		}
	}
	view := (&focusMemoryAPI{}).itemView(*kept)
	if view.Sources[0].TaskRemovedAt == nil {
		t.Fatalf("the screen does not say the task was removed: %+v", view.Sources[0])
	}
}

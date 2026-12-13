package tarsserver

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/machinelock"
	"github.com/devlikebear/tars/internal/session"
	"github.com/rs/zerolog"
)

// waitRecorder keeps the latest wait reported for each session.
type waitRecorder struct {
	mu    sync.Mutex
	waits map[string]*focuspipeline.VerifyWait
}

func (r *waitRecorder) report(id string, w *focuspipeline.VerifyWait) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.waits == nil {
		r.waits = map[string]*focuspipeline.VerifyWait{}
	}
	r.waits[id] = w
}

func (r *waitRecorder) get(id string) *focuspipeline.VerifyWait {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.waits[id]
}

func testSlots(capacity int, lockDir string, rec *waitRecorder) *focusVerifySlots {
	s := newFocusVerifySlots(capacity, lockDir, "", rec.report)
	s.poll = 5 * time.Millisecond
	return s
}

// The console e2e suite's own server starts inside make console-e2e, which
// holds the machine lock and hands its holder down: the server's
// verifications pass through it instead of waiting for their own parent
// run (seen: 23 focus specs stalled until this).
func TestFocusVerifySlotInheritedHolderPassesThroughTheParentLock(t *testing.T) {
	lockDir := filepath.Join(t.TempDir(), machinelock.DirName)
	parent, err := machinelock.Acquire(context.Background(), lockDir, "outer-run", machinelock.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s := newFocusVerifySlots(1, lockDir, " outer-run ", (&waitRecorder{}).report)
	s.poll = 5 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	release, err := s.Acquire(ctx, "a")
	if err != nil {
		t.Fatalf("waited on its own parent's lock: %v", err)
	}
	if s.Holder() != "outer-run" {
		t.Fatalf("holder = %q", s.Holder())
	}
	release()
	if owner, ok := machinelock.ReadOwner(lockDir); !ok || owner.Token != "outer-run" {
		t.Fatal("releasing a pass-through removed the parent's lock")
	}
	_ = parent.Release()
}

// acquireAsync starts Acquire and reports the release when granted.
func acquireAsync(ctx context.Context, s *focusVerifySlots, id string) chan func() {
	got := make(chan func(), 1)
	go func() {
		release, err := s.Acquire(ctx, id)
		if err != nil {
			close(got)
			return
		}
		got <- release
	}()
	return got
}

func TestFocusVerifySlotWaitsFIFOAndReportsPlaces(t *testing.T) {
	rec := &waitRecorder{}
	s := testSlots(1, "", rec)
	first, err := s.Acquire(context.Background(), "a")
	if err != nil {
		t.Fatal(err)
	}
	b := acquireAsync(context.Background(), s, "b")
	waitFor(t, "b waiting", func() bool { w := rec.get("b"); return w != nil && w.Behind == 0 })
	c := acquireAsync(context.Background(), s, "c")
	waitFor(t, "c waiting", func() bool { w := rec.get("c"); return w != nil && w.Behind == 1 })
	select {
	case <-b:
		t.Fatal("b got a slot while a held the only one")
	case <-time.After(20 * time.Millisecond):
	}
	first()
	releaseB := <-b
	if rec.get("b") != nil {
		t.Fatalf("b still shows a wait after it started: %+v", rec.get("b"))
	}
	waitFor(t, "c moved up", func() bool { w := rec.get("c"); return w != nil && w.Behind == 0 })
	select {
	case <-c:
		t.Fatal("c skipped b")
	case <-time.After(20 * time.Millisecond):
	}
	releaseB()
	releaseC := <-c
	releaseC()
	releaseC() // a second call does nothing
	if held, waiting, _ := s.inUse(); held != 0 || waiting != 0 {
		t.Fatalf("held %d waiting %d", held, waiting)
	}
}

func TestFocusVerifySlotCancelWhileWaitingLeavesNothingHeld(t *testing.T) {
	rec := &waitRecorder{}
	lockDir := filepath.Join(t.TempDir(), machinelock.DirName)
	s := testSlots(1, lockDir, rec)
	first, err := s.Acquire(context.Background(), "a")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() {
		_, err := s.Acquire(ctx, "b")
		errc <- err
	}()
	waitFor(t, "b waiting", func() bool { return rec.get("b") != nil })
	cancel()
	if err := <-errc; !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if rec.get("b") != nil {
		t.Fatal("a cancelled wait is still shown")
	}
	first()
	if held, waiting, locked := s.inUse(); held != 0 || waiting != 0 || locked {
		t.Fatalf("leaked: held %d waiting %d locked %v", held, waiting, locked)
	}
	if _, err := os.Stat(lockDir); !os.IsNotExist(err) {
		t.Fatalf("machine lock left behind: %v", err)
	}
	// The slot is free for the next run.
	again, err := s.Acquire(context.Background(), "c")
	if err != nil {
		t.Fatal(err)
	}
	again()
}

func TestFocusVerifySlotCapacityTwoLetsTwoThroughAndSharesTheLock(t *testing.T) {
	rec := &waitRecorder{}
	lockDir := filepath.Join(t.TempDir(), machinelock.DirName)
	s := testSlots(2, lockDir, rec)
	a, err := s.Acquire(context.Background(), "a")
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Acquire(context.Background(), "b")
	if err != nil {
		t.Fatal(err)
	}
	if owner, ok := machinelock.ReadOwner(lockDir); !ok || owner.Token != s.Holder() {
		t.Fatalf("machine lock = %+v %v", owner, ok)
	}
	a()
	if _, ok := machinelock.ReadOwner(lockDir); !ok {
		t.Fatal("the lock went with the first release while b still verifies")
	}
	b()
	if _, err := os.Stat(lockDir); !os.IsNotExist(err) {
		t.Fatalf("lock left after the last release: %v", err)
	}
}

func TestFocusVerifySlotWaitsForAnOutsideRun(t *testing.T) {
	rec := &waitRecorder{}
	lockDir := filepath.Join(t.TempDir(), machinelock.DirName)
	// A make console-e2e outside TARS holds the lock (this process stands
	// in for it, so its pid is alive).
	outside, err := machinelock.Acquire(context.Background(), lockDir, "outside", machinelock.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s := testSlots(1, lockDir, rec)
	got := acquireAsync(context.Background(), s, "a")
	waitFor(t, "outside wait shown", func() bool { w := rec.get("a"); return w != nil && w.Outside && w.OutsidePID == os.Getpid() })
	select {
	case <-got:
		t.Fatal("started while an outside run held the lock")
	case <-time.After(20 * time.Millisecond):
	}
	_ = outside.Release()
	release := <-got
	if rec.get("a") != nil {
		t.Fatal("the wait is still shown after the start")
	}
	if owner, _ := machinelock.ReadOwner(lockDir); owner.Token != s.Holder() {
		t.Fatalf("owner = %+v", owner)
	}
	release()
}

func TestFocusVerifySlotCancelWhileWaitingForTheLockGivesTheSlotBack(t *testing.T) {
	rec := &waitRecorder{}
	lockDir := filepath.Join(t.TempDir(), machinelock.DirName)
	outside, err := machinelock.Acquire(context.Background(), lockDir, "outside", machinelock.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = outside.Release() }()
	s := testSlots(1, lockDir, rec)
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() {
		_, err := s.Acquire(ctx, "a")
		errc <- err
	}()
	waitFor(t, "outside wait", func() bool { w := rec.get("a"); return w != nil && w.Outside })
	cancel()
	if err := <-errc; !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if held, waiting, locked := s.inUse(); held != 0 || waiting != 0 || locked {
		t.Fatalf("leaked: held %d waiting %d locked %v", held, waiting, locked)
	}
	if owner, _ := machinelock.ReadOwner(lockDir); owner.Token != "outside" {
		t.Fatal("a cancelled wait touched the outside run's lock")
	}
}

func TestFocusVerifySlotUnusableLockFolderStillRuns(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s := testSlots(1, filepath.Join(file, "lock"), &waitRecorder{})
	release, err := s.Acquire(context.Background(), "a")
	if err != nil {
		t.Fatal(err)
	}
	release()
	if held, _, locked := s.inUse(); held != 0 || locked {
		t.Fatalf("held %d locked %v", held, locked)
	}
}

// verifyLog records when each session's verify command started and ended,
// and what its context carried.
type verifyLog struct {
	mu     sync.Mutex
	starts map[string]time.Time
	ends   map[string]time.Time
	env    map[string][]string
	dead   map[string]bool
}

func (l *verifyLog) record(id string, f func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.starts == nil {
		l.starts, l.ends, l.env, l.dead = map[string]time.Time{}, map[string]time.Time{}, map[string][]string{}, map[string]bool{}
	}
	f()
}

func awaitingVerification(t *testing.T, store *session.Store) string {
	t.Helper()
	sess := buildingFocusSession(t, store)
	if _, _, err := focusStoreFor(store).Update(sess.ID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		p.AwaitingVerification = true
		return p, nil
	}); err != nil {
		t.Fatal(err)
	}
	return sess.ID
}

func verifyRun(d *focusDriver, id string) *focusRun {
	ctx, cancel := context.WithCancel(d.ctx)
	return &focusRun{sessionID: id, ctx: ctx, cancel: cancel, done: make(chan struct{})}
}

func TestFocusVerifySlotSecondPipelineWaitsForTheFirst(t *testing.T) {
	d, _, store, a := testFocusDriver(t, func(int, string) string { return "" }, &fakeVerifier{result: passAll})
	b := awaitingVerification(t, store)
	if _, _, err := focusStoreFor(store).Update(a, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		p.AwaitingVerification = true
		return p, nil
	}); err != nil {
		t.Fatal(err)
	}
	d.verifyLockDir = filepath.Join(t.TempDir(), machinelock.DirName)
	gate := make(chan struct{})
	log := &verifyLog{}
	d.verify = func(ctx context.Context, id, command string) (focuspipeline.VerificationResult, error) {
		log.record(id, func() {
			if _, ok := log.starts[id]; !ok {
				log.starts[id] = time.Now()
			}
			log.env[id] = verifyEnvFrom(ctx)
			_, hasDeadline := ctx.Deadline()
			log.dead[id] = hasDeadline
		})
		if id == a {
			<-gate
		}
		log.record(id, func() { log.ends[id] = time.Now() })
		return focuspipeline.VerificationResult{Command: command, Passed: true}, nil
	}

	var wg sync.WaitGroup
	for _, id := range []string{a, b} {
		run := verifyRun(d, id)
		defer run.cancel()
		wg.Add(1)
		go func() {
			defer wg.Done()
			d.runVerification(run, d.logger)
		}()
		if id == a {
			waitFor(t, "a verifying", func() bool { log.mu.Lock(); defer log.mu.Unlock(); return !log.starts[a].IsZero() })
		}
	}
	waitFor(t, "b shows its wait", func() bool {
		w := pipelineOf(t, store, b).VerifyWaiting
		return w != nil && w.Behind == 0 && !w.Since.IsZero()
	})
	log.mu.Lock()
	_, bStarted := log.starts[b]
	log.mu.Unlock()
	if bStarted {
		t.Fatal("b's command ran while a verified")
	}
	if p := pipelineOf(t, store, b); !p.AwaitingVerification || len(failureCards(p)) != 0 {
		t.Fatalf("a wait changed b's pipeline facts: %+v", p)
	}
	close(gate)
	wg.Wait()

	log.mu.Lock()
	defer log.mu.Unlock()
	if !log.starts[b].After(log.ends[a]) && !log.starts[b].Equal(log.ends[a]) {
		t.Fatalf("b started %v, before a ended %v", log.starts[b], log.ends[a])
	}
	// Nothing bounded the wait: a command's own timeout starts with it
	// (the verifier makes it when the command starts).
	if log.dead[b] {
		t.Fatal("b's command context carries a deadline the wait counted against")
	}
	want := machinelock.EnvHolder + "=" + d.slots().Holder()
	if got := log.env[b]; len(got) != 1 || got[0] != want {
		t.Fatalf("command env = %v, want %s", got, want)
	}
	for _, id := range []string{a, b} {
		if w := pipelineOf(t, store, id).VerifyWaiting; w != nil {
			t.Fatalf("%s still shows a wait: %+v", id, w)
		}
	}
	if held, waiting, locked := d.slots().inUse(); held != 0 || waiting != 0 || locked {
		t.Fatalf("leaked: held %d waiting %d locked %v", held, waiting, locked)
	}
}

func failureCards(p focuspipeline.Pipeline) []focuspipeline.Card {
	var out []focuspipeline.Card
	for _, c := range p.Cards {
		if c.Kind == focuspipeline.CardFailure {
			out = append(out, c)
		}
	}
	return out
}

func TestFocusVerifySlotShutdownWhileWaitingLeavesNothingHeld(t *testing.T) {
	d, _, store, a := testFocusDriver(t, func(int, string) string { return "" }, &fakeVerifier{result: passAll})
	b := awaitingVerification(t, store)
	if _, _, err := focusStoreFor(store).Update(a, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		p.AwaitingVerification = true
		return p, nil
	}); err != nil {
		t.Fatal(err)
	}
	d.verifyLockDir = filepath.Join(t.TempDir(), machinelock.DirName)
	started := make(chan struct{}, 2)
	d.verify = func(ctx context.Context, id, command string) (focuspipeline.VerificationResult, error) {
		started <- struct{}{}
		<-ctx.Done()
		return focuspipeline.VerificationResult{}, ctx.Err()
	}
	var wg sync.WaitGroup
	runA, runB := verifyRun(d, a), verifyRun(d, b)
	wg.Add(2)
	go func() { defer wg.Done(); d.runVerification(runA, d.logger) }()
	<-started
	go func() { defer wg.Done(); d.runVerification(runB, d.logger) }()
	waitFor(t, "b waiting", func() bool { return pipelineOf(t, store, b).VerifyWaiting != nil })
	// Server shutdown cancels every run.
	d.stop()
	wg.Wait()
	if held, waiting, locked := d.slots().inUse(); held != 0 || waiting != 0 || locked {
		t.Fatalf("leaked: held %d waiting %d locked %v", held, waiting, locked)
	}
	if _, err := os.Stat(d.verifyLockDir); !os.IsNotExist(err) {
		t.Fatalf("machine lock left: %v", err)
	}
	if w := pipelineOf(t, store, b).VerifyWaiting; w != nil {
		t.Fatalf("b still shows a wait: %+v", w)
	}
	if len(started) != 0 {
		t.Fatal("b's command ran after the shutdown")
	}
	if p := pipelineOf(t, store, b); !p.AwaitingVerification || len(failureCards(p)) != 0 {
		t.Fatalf("an abandoned wait became a verification result: %+v", p)
	}
}

// A pipeline that waited for the slot verifies the plan as it is when its
// turn comes: a verify list edited during the wait is the one run, and a
// pipeline no longer awaiting verification runs nothing.
func TestFocusVerifySlotRereadsThePipelineAfterTheWait(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(p focuspipeline.Pipeline) focuspipeline.Pipeline
		want   []string
	}{
		{"edited plan", func(p focuspipeline.Pipeline) focuspipeline.Pipeline {
			p.Plan.Verify = []string{"make edited-check"}
			return p
		}, []string{"make edited-check"}},
		{"no longer awaiting", func(p focuspipeline.Pipeline) focuspipeline.Pipeline {
			p.AwaitingVerification = false
			return p
		}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, _, store, a := testFocusDriver(t, func(int, string) string { return "" }, &fakeVerifier{result: passAll})
			b := awaitingVerification(t, store)
			if _, _, err := focusStoreFor(store).Update(a, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
				p.AwaitingVerification = true
				return p, nil
			}); err != nil {
				t.Fatal(err)
			}
			gate := make(chan struct{})
			var mu sync.Mutex
			ran := map[string][]string{}
			d.verify = func(ctx context.Context, id, command string) (focuspipeline.VerificationResult, error) {
				mu.Lock()
				ran[id] = append(ran[id], command)
				mu.Unlock()
				if id == a {
					<-gate
				}
				return focuspipeline.VerificationResult{Command: command, Passed: true}, nil
			}
			runA, runB := verifyRun(d, a), verifyRun(d, b)
			defer runA.cancel()
			defer runB.cancel()
			doneA, doneB := make(chan struct{}), make(chan struct{})
			go func() { defer close(doneA); d.runVerification(runA, d.logger) }()
			waitFor(t, "a verifying", func() bool { mu.Lock(); defer mu.Unlock(); return len(ran[a]) > 0 })
			go func() { defer close(doneB); d.runVerification(runB, d.logger) }()
			waitFor(t, "b waiting", func() bool { return pipelineOf(t, store, b).VerifyWaiting != nil })
			if _, _, err := focusStoreFor(store).Update(b, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
				return tc.change(p), nil
			}); err != nil {
				t.Fatal(err)
			}
			close(gate)
			<-doneA
			<-doneB
			mu.Lock()
			got := ran[b]
			mu.Unlock()
			if len(got) != len(tc.want) {
				t.Fatalf("b ran %q, want %q", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("b ran %q, want %q", got, tc.want)
				}
			}
			if held, waiting, _ := d.slots().inUse(); held != 0 || waiting != 0 {
				t.Fatalf("leaked: held %d waiting %d", held, waiting)
			}
		})
	}
}

func TestFocusVerifySlotCancelOneRunWhileWaiting(t *testing.T) {
	d, _, store, a := testFocusDriver(t, func(int, string) string { return "" }, &fakeVerifier{result: passAll})
	b := awaitingVerification(t, store)
	if _, _, err := focusStoreFor(store).Update(a, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		p.AwaitingVerification = true
		return p, nil
	}); err != nil {
		t.Fatal(err)
	}
	gate := make(chan struct{})
	started := make(chan string, 2)
	d.verify = func(ctx context.Context, id, command string) (focuspipeline.VerificationResult, error) {
		started <- id
		<-gate
		return focuspipeline.VerificationResult{Command: command, Passed: true}, nil
	}
	runA, runB := verifyRun(d, a), verifyRun(d, b)
	defer runA.cancel()
	doneA, doneB := make(chan struct{}), make(chan struct{})
	go func() { defer close(doneA); d.runVerification(runA, d.logger) }()
	<-started
	go func() { defer close(doneB); d.runVerification(runB, d.logger) }()
	waitFor(t, "b waiting", func() bool { return pipelineOf(t, store, b).VerifyWaiting != nil })
	runB.cancel() // the person's cancel or stop on b
	<-doneB
	if w := pipelineOf(t, store, b).VerifyWaiting; w != nil {
		t.Fatalf("cancelled b still shows a wait: %+v", w)
	}
	if _, waiting, _ := d.slots().inUse(); waiting != 0 {
		t.Fatalf("b left in the queue")
	}
	close(gate)
	<-doneA
	if held, _, _ := d.slots().inUse(); held != 0 {
		t.Fatalf("held %d after both ended", held)
	}
}

func TestFocusVerifySlotNoWaitWritesNothing(t *testing.T) {
	d, _, store, id := testFocusDriver(t, func(int, string) string { return "" }, &fakeVerifier{result: passAll})
	path := filepath.Join(store.WorkspaceDir(), "sessions", id+".pipeline.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	release, err := d.slots().Acquire(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	release()
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("a verification that never waited rewrote the pipeline")
	}
	if strings.Contains(string(after), "verify_waiting") {
		t.Fatal("verify_waiting on a pipeline that never waited")
	}
}

func TestFocusVerifySlotClearsWaitsARestartLeft(t *testing.T) {
	d, _, store, id := testFocusDriver(t, func(int, string) string { return "" }, &fakeVerifier{result: passAll})
	if _, _, err := focusStoreFor(store).Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		p.VerifyWaiting = &focuspipeline.VerifyWait{Since: time.Now(), Behind: 2}
		return p, nil
	}); err != nil {
		t.Fatal(err)
	}
	if n := d.clearVerifyWaits(); n != 1 {
		t.Fatalf("cleared %d", n)
	}
	if w := pipelineOf(t, store, id).VerifyWaiting; w != nil {
		t.Fatalf("wait left: %+v", w)
	}
	if n := d.clearVerifyWaits(); n != 0 {
		t.Fatalf("cleared %d on a second sweep", n)
	}
}

func TestFocusVerifySlotUsesTheSetting(t *testing.T) {
	d := newFocusDriver(zerolog.Nop())
	defer d.Close(context.Background())
	d.maxVerifying = 9
	if got := d.slots().capacity; got != focuspipeline.MaxVerifyingMax {
		t.Fatalf("capacity = %d", got)
	}
	d2 := newFocusDriver(zerolog.Nop())
	defer d2.Close(context.Background())
	if got := d2.slots().capacity; got != 1 {
		t.Fatalf("default capacity = %d", got)
	}
}

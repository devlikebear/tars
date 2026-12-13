package tarsserver

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/machinelock"
)

// The verification slot: focus pipelines' verifications run one at a time
// on this machine (focus.max_verifying, default 1, at most 4). On
// 2026-12-13 three pipelines ran make console-e2e side by side: a suite
// that takes 13.6 minutes alone took 16.9, 22.4 and 40.8 minutes, ran past
// the 15-minute command timeout and opened fix turns for code that was fine.
//
// A slot covers a pipeline's whole verification — its script check, verify
// commands, end-to-end setup, goals and teardown — not one command: the
// setup starts a server the goals and teardown still need, and the commands
// share one process scope, so another pipeline's heavy run must not land in
// between. It is taken while the run holds the session's claim, so the
// person's cancel, a stop and a server shutdown (all cancel the run) end
// the wait; and before any command starts, so a command's timeout counts
// from its own start.
//
// Verifications also hold the machine-wide console-e2e lock
// (internal/machinelock, the one make console-e2e takes through
// frontend/console/scripts/e2e-lock.mjs) while any slot is in use: a
// person's or agent's own make console-e2e waits for them, and they wait
// for it before their commands start. Their commands get the lock's holder
// (TARS_E2E_LOCK_HOLDER), so a make console-e2e inside a verification
// passes through instead of waiting on the server's own lock.
//
// Nothing here decides anything about the pipeline: the wait is shown on
// it (Pipeline.VerifyWaiting) and is never a verification result.

// focusVerifySlots is the FIFO slot pool and the machine lock behind it.
type focusVerifySlots struct {
	capacity int
	now      func() time.Time
	// report shows a session's wait (nil when it no longer waits).
	report func(sessionID string, wait *focuspipeline.VerifyWait)
	// lockDir is the machine lock's folder ("" for no machine lock);
	// acquire takes it (machinelock.Acquire, swapped in tests).
	lockDir string
	acquire func(ctx context.Context, dir, token string, opt machinelock.Options) (*machinelock.Lock, error)
	poll    time.Duration

	mu      sync.Mutex
	held    int
	waiters []*focusVerifyWaiter
	// locking are the runs with a slot that wait for the machine lock.
	locking map[string]*focusVerifyWaiter
	// sendMu keeps reports in order: each reads the state when it writes,
	// so the last write for a session is always its current wait.
	sendMu sync.Mutex
	// gate admits one slot holder at a time to taking the machine lock;
	// lock and refs (under lockMu) are the lock held for every slot in use.
	gate   chan struct{}
	lockMu sync.Mutex
	lock   *machinelock.Lock
	refs   int
	token  string
}

type focusVerifyWaiter struct {
	sessionID string
	since     time.Time
	ready     chan struct{}
	granted   bool
	// outsidePID is the run outside TARS whose lock this one waits for.
	outsidePID int
}

// newFocusVerifySlots makes the pool. holder is the machine lock token this
// server inherited (TARS_E2E_LOCK_HOLDER): a server started inside a
// console-e2e run — the e2e suite's own server — runs under that run's lock
// and must pass through it, not wait for its own parent. Empty gets a fresh
// token.
func newFocusVerifySlots(capacity int, lockDir, holder string, report func(string, *focuspipeline.VerifyWait)) *focusVerifySlots {
	token := strings.TrimSpace(holder)
	if token == "" {
		token = machinelock.NewToken()
	}
	return &focusVerifySlots{
		capacity: focuspipeline.ClampMaxVerifying(capacity),
		now:      time.Now,
		report:   report,
		lockDir:  lockDir,
		acquire:  machinelock.Acquire,
		poll:     time.Second,
		locking:  map[string]*focusVerifyWaiter{},
		gate:     make(chan struct{}, 1),
		token:    token,
	}
}

// Holder is the machine lock's holder token, for the commands' environment.
func (s *focusVerifySlots) Holder() string { return s.token }

// Acquire waits for a slot for sessionID, FIFO, and then for the machine
// lock. It returns ctx's error, with nothing held, when ctx ends first.
// release gives everything back; call it exactly once.
func (s *focusVerifySlots) Acquire(ctx context.Context, sessionID string) (release func(), err error) {
	w := &focusVerifyWaiter{sessionID: sessionID, since: s.now().UTC(), ready: make(chan struct{})}
	s.mu.Lock()
	if s.held < s.capacity && len(s.waiters) == 0 {
		s.held++
		w.granted = true
		s.mu.Unlock()
	} else {
		s.waiters = append(s.waiters, w)
		ids := s.waitingLocked()
		s.mu.Unlock()
		s.send(ids...)
		select {
		case <-w.ready:
		case <-ctx.Done():
			s.mu.Lock()
			if w.granted {
				// Granted in the same instant: give the slot on.
				s.releaseSlotLocked()
			} else {
				s.removeLocked(w)
			}
			ids := s.waitingLocked()
			s.mu.Unlock()
			s.send(append(ids, sessionID)...)
			return nil, ctx.Err()
		}
	}
	joined, err := s.takeMachineLock(ctx, w)
	if err != nil {
		s.mu.Lock()
		s.releaseSlotLocked()
		ids := s.waitingLocked()
		s.mu.Unlock()
		s.send(append(ids, sessionID)...)
		return nil, err
	}
	// Clear the wait shown (the report skips a pipeline showing none).
	s.send(sessionID)
	var once sync.Once
	return func() {
		once.Do(func() {
			if joined {
				s.dropMachineLock()
			}
			s.mu.Lock()
			s.releaseSlotLocked()
			ids := s.waitingLocked()
			s.mu.Unlock()
			s.send(ids...)
		})
	}, nil
}

// takeMachineLock joins the lock the slots in use hold, or takes it,
// waiting for a run outside TARS that holds it. joined says this holder
// counts on the lock (and must drop it); false without a lock folder or
// when the folder cannot be used.
func (s *focusVerifySlots) takeMachineLock(ctx context.Context, w *focusVerifyWaiter) (joined bool, err error) {
	if s.lockDir == "" {
		return false, nil
	}
	select {
	case s.gate <- struct{}{}:
	case <-ctx.Done():
		return false, ctx.Err()
	}
	defer func() { <-s.gate }()
	s.lockMu.Lock()
	if s.lock != nil {
		s.refs++
		s.lockMu.Unlock()
		return true, nil
	}
	s.lockMu.Unlock()
	s.mu.Lock()
	s.locking[w.sessionID] = w
	s.mu.Unlock()
	lock, err := s.acquire(ctx, s.lockDir, s.token, machinelock.Options{
		Poll: s.poll,
		OnWait: func(o machinelock.Owner) {
			s.mu.Lock()
			w.outsidePID = o.PID
			s.mu.Unlock()
			s.send(w.sessionID)
		},
	})
	s.mu.Lock()
	delete(s.locking, w.sessionID)
	s.mu.Unlock()
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		// The lock folder cannot be used (a read-only temp directory):
		// the slot alone still keeps TARS's verifications apart.
		return false, nil
	}
	s.lockMu.Lock()
	s.lock, s.refs = lock, 1
	s.lockMu.Unlock()
	return true, nil
}

// dropMachineLock gives back one holder's share; the last releases the
// lock. Only a holder that joined calls it, so the lock is held here.
func (s *focusVerifySlots) dropMachineLock() {
	s.lockMu.Lock()
	defer s.lockMu.Unlock()
	if s.lock == nil {
		return
	}
	s.refs--
	if s.refs <= 0 {
		_ = s.lock.Release()
		s.lock, s.refs = nil, 0
	}
}

func (s *focusVerifySlots) releaseSlotLocked() {
	s.held--
	for s.held < s.capacity && len(s.waiters) > 0 {
		next := s.waiters[0]
		s.waiters = s.waiters[1:]
		next.granted = true
		s.held++
		close(next.ready)
	}
}

func (s *focusVerifySlots) removeLocked(w *focusVerifyWaiter) {
	for i, x := range s.waiters {
		if x == w {
			s.waiters = append(s.waiters[:i], s.waiters[i+1:]...)
			return
		}
	}
}

// waitingLocked are the sessions queued for a slot, whose places may have
// moved.
func (s *focusVerifySlots) waitingLocked() []string {
	out := make([]string, 0, len(s.waiters)+1)
	for _, w := range s.waiters {
		out = append(out, w.sessionID)
	}
	return out
}

// waitOfLocked is a session's wait right now: its place in the queue, the
// run outside TARS it waits for, or nil when it does not wait.
func (s *focusVerifySlots) waitOfLocked(sessionID string) *focuspipeline.VerifyWait {
	for i, w := range s.waiters {
		if w.sessionID == sessionID {
			return &focuspipeline.VerifyWait{Since: w.since, Behind: i}
		}
	}
	if w := s.locking[sessionID]; w != nil && w.outsidePID > 0 {
		return &focuspipeline.VerifyWait{Since: w.since, Outside: true, OutsidePID: w.outsidePID}
	}
	return nil
}

// send shows each session's current wait. Reports go one at a time and
// read the state as they write, so one computed earlier can never land
// after a newer one and leave a stale wait on a running verification.
func (s *focusVerifySlots) send(sessionIDs ...string) {
	if s.report == nil {
		return
	}
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	for _, id := range sessionIDs {
		s.mu.Lock()
		wait := s.waitOfLocked(id)
		s.mu.Unlock()
		s.report(id, wait)
	}
}

// inUse reports the slots held and the runs waiting (tests).
func (s *focusVerifySlots) inUse() (held, waiting int, locked bool) {
	s.mu.Lock()
	held, waiting = s.held, len(s.waiters)
	s.mu.Unlock()
	s.lockMu.Lock()
	locked = s.lock != nil
	s.lockMu.Unlock()
	return held, waiting, locked
}

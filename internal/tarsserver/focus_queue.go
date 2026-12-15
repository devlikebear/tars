package tarsserver

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/rs/zerolog"
)

// The focus task queue (docs/decisions/focus-first-autonomy.md §6, phase
// 6): several tasks at once, at most focus.max_running (default 2) of
// them working, the rest waiting in the order they were put in.
//
// What runs is decided in Go from facts the server reads, never by a
// model:
//   - A queued task is a create request kept in
//     <workspace>/_shared/focus-queue.json until a slot is free; then it
//     is opened through the same path as POST /v1/focus/pipelines, with
//     the server sending its first turn.
//   - A task the queue started holds a slot while a turn or a check runs
//     or is about to (focuspipeline.SlotOf). Waiting on its pull request,
//     held at a critical stop, waiting on a person, resting on a usage
//     limit or finished, it holds none.
//   - When such a task needs a turn again and every slot is taken, its
//     driver run waits for one (take), ahead of tasks still in the queue.
//   - While any queued task rests on a usage limit, no new task starts.
//
// Tasks that never went through the queue are neither counted nor held:
// a pipeline created directly runs exactly as before, and a server whose
// queue is empty behaves exactly as before.
//
// Two tasks in one repository are not ordered (decision D11): each works
// in its own worktree when isolated, a second session in a checkout whose
// write lease another holds moves into one by itself, and the later merge
// meets the conflict finding.

// focusQueueFileName is the queue's file under <workspace>/_shared.
const focusQueueFileName = "focus-queue.json"

// focusQueueTick is how often the queue looks for a free slot; focusSlotPoll
// how often a run waiting for a slot looks again.
const (
	focusQueueTick = 2 * time.Second
	focusSlotPoll  = time.Second
)

// Entry states: waiting in the queue, opened (its session_id is set), or
// failed to open (error says why; it is not tried again by itself).
const (
	focusQueueQueued  = "queued"
	focusQueueStarted = "started"
	focusQueueFailed  = "failed"
)

// focusSlotWaiting is the list item's slot of a task whose driver run waits
// for a slot (beside focuspipeline's four).
const focusSlotWaiting = "waiting_slot"

type focusQueueEntry struct {
	ID      string             `json:"id"`
	State   string             `json:"state"`
	Request focusCreateRequest `json:"request"`
	Role    string             `json:"role"`
	AtDesk  bool               `json:"at_desk,omitempty"`
	// BoardProposed is a task proposed from the board (focus_board_task.go):
	// it opens held in plan mode. Set by the server, like AtDesk.
	BoardProposed bool      `json:"board_proposed,omitempty"`
	QueuedAt      time.Time `json:"queued_at"`
	// SessionID and StartedAt are set once the task is opened.
	SessionID string     `json:"session_id,omitempty"`
	StartedAt *time.Time `json:"started_at,omitempty"`
	// Error is why opening failed.
	Error string `json:"error,omitempty"`
	// ThreeStateIsolate marks an entry written since isolate became
	// three-state: its request's missing isolate means "the server
	// decides". An entry without it was written when isolate was a plain
	// bool with omitempty, so a missing isolate there was an explicit false
	// (load restores it).
	ThreeStateIsolate bool `json:"three_state_isolate,omitempty"`
}

// upgradeQueueEntry reads an entry written before isolate was three-state:
// its missing isolate was false, never "the server decides".
func upgradeQueueEntry(e focusQueueEntry) focusQueueEntry {
	if e.ThreeStateIsolate {
		return e
	}
	if e.Request.Isolate == nil {
		off := false
		e.Request.Isolate = &off
	}
	e.ThreeStateIsolate = true
	return e
}

type focusQueueFile struct {
	Entries []focusQueueEntry `json:"entries"`
}

type focusQueue struct {
	api      *focusAPI
	driver   *focusDriver
	logger   zerolog.Logger
	path     string
	capacity int
	now      func() time.Time
	tick     time.Duration
	poll     time.Duration

	// startMu makes one start at a time (the tick, start now, a free slot
	// at enqueue), so two never take the same slot.
	startMu sync.Mutex

	mu      sync.Mutex
	entries []focusQueueEntry
	// waiting holds the driver runs waiting for a slot, by when they began;
	// admitted the runs let through, until they end.
	waiting  map[string]time.Time
	admitted map[string]bool
	poke     chan struct{}
	running  bool
}

func newFocusQueue(api *focusAPI, driver *focusDriver, workspace string, capacity int, logger zerolog.Logger) *focusQueue {
	q := &focusQueue{
		api: api, driver: driver, logger: logger,
		path:     filepath.Join(workspace, "_shared", focusQueueFileName),
		capacity: focuspipeline.ClampMaxRunning(capacity),
		now:      time.Now,
		tick:     focusQueueTick,
		poll:     focusSlotPoll,
		waiting:  map[string]time.Time{},
		admitted: map[string]bool{},
		poke:     make(chan struct{}, 1),
	}
	if err := q.load(); err != nil {
		logger.Warn().Err(err).Msg("focus queue: the queue file could not be read; starting empty")
	}
	if len(q.entries) > 0 {
		// A restart goes on from the file: queued tasks wait their turn,
		// started ones are counted again.
		q.begin()
	}
	return q
}

func (q *focusQueue) load() error {
	raw, err := os.ReadFile(q.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var f focusQueueFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return err
	}
	for i := range f.Entries {
		f.Entries[i] = upgradeQueueEntry(f.Entries[i])
	}
	q.entries = f.Entries
	return nil
}

// saveLocked writes the queue; mu is held. An empty queue removes the file.
func (q *focusQueue) saveLocked() error {
	if len(q.entries) == 0 {
		if err := os.Remove(q.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	raw, err := json.MarshalIndent(focusQueueFile{Entries: q.entries}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(q.path), 0o700); err != nil {
		return err
	}
	tmp := q.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, q.path)
}

// begin starts the queue's loop; it ends with the driver.
func (q *focusQueue) begin() {
	if q == nil || q.driver == nil {
		return
	}
	d := q.driver
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ctx.Err() != nil || q.running {
		return
	}
	q.running = true
	d.wg.Add(1)
	go q.loop(d.ctx)
}

func (q *focusQueue) loop(ctx context.Context) {
	defer q.driver.wg.Done()
	ticker := time.NewTicker(q.tick)
	defer ticker.Stop()
	for {
		q.step(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-q.poke:
		}
	}
}

// wake has the loop look again now.
func (q *focusQueue) wake() {
	if q == nil {
		return
	}
	select {
	case q.poke <- struct{}{}:
	default:
	}
}

// manages reports whether the queue started the session's task.
func (q *focusQueue) manages(sessionID string) bool {
	if q == nil || sessionID == "" {
		return false
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, e := range q.entries {
		if e.State == focusQueueStarted && e.SessionID == sessionID {
			return true
		}
	}
	return false
}

func (q *focusQueue) startedSessions() []string {
	q.mu.Lock()
	defer q.mu.Unlock()
	var out []string
	for _, e := range q.entries {
		if e.State == focusQueueStarted && e.SessionID != "" {
			out = append(out, e.SessionID)
		}
	}
	return out
}

// slotOf reads what a started task does with a slot now: waiting for one,
// let through, or what its pipeline's facts say.
func (q *focusQueue) slotOf(sessionID string) string {
	q.mu.Lock()
	_, waiting := q.waiting[sessionID]
	admitted := q.admitted[sessionID]
	q.mu.Unlock()
	switch {
	case waiting:
		return focusSlotWaiting
	case admitted && q.driver.hasRun(sessionID):
		return string(focuspipeline.SlotRunning)
	}
	p, ok, err := focusStoreFor(q.driver.sessions).Get(sessionID)
	if err != nil || !ok {
		return string(focuspipeline.SlotDone)
	}
	return string(focuspipeline.SlotOf(p, q.driver.turnRunning(sessionID)))
}

// usage counts the started tasks holding a slot (except one, "" for none)
// and those waiting for one.
func (q *focusQueue) usage(except string) (holders, waiters int) {
	for _, id := range q.startedSessions() {
		if id == except {
			continue
		}
		switch q.slotOf(id) {
		case string(focuspipeline.SlotRunning):
			holders++
		case focusSlotWaiting:
			waiters++
		}
	}
	return holders, waiters
}

// take is called by a driver run before its first step. A task the queue
// did not start goes on at once. Otherwise the run waits until a slot is
// free and every run that began waiting before it has one; it reports
// false when the run was cancelled meanwhile.
func (q *focusQueue) take(ctx context.Context, sessionID string) bool {
	if !q.manages(sessionID) {
		return true
	}
	q.mu.Lock()
	if q.admitted[sessionID] {
		// Let through when the queue opened it (open).
		q.mu.Unlock()
		return true
	}
	since, ok := q.waiting[sessionID]
	if !ok {
		since = q.now()
		q.waiting[sessionID] = since
	}
	q.mu.Unlock()
	defer func() {
		q.mu.Lock()
		delete(q.waiting, sessionID)
		q.mu.Unlock()
	}()
	ticker := time.NewTicker(q.poll)
	defer ticker.Stop()
	logged := false
	for {
		if q.mayTake(sessionID, since) {
			q.mu.Lock()
			q.admitted[sessionID] = true
			q.mu.Unlock()
			return true
		}
		if !logged {
			logged = true
			q.logger.Info().Str("session_id", sessionID).Msg("focus queue: a task waits for a running slot")
		}
		select {
		case <-ctx.Done():
			return false
		case <-ticker.C:
		}
	}
}

// slotFor decides whether a driver run's next step may go now: proceed is
// false when the run was cancelled while it waited. holding reports that
// the run took a slot through take (or is not the queue's, so it never asks
// again). A short finishing step, or the first after a person's answer,
// goes on without taking one (focuspipeline.SlotWaitSkip); the run asks
// again before its next step.
func (d *focusDriver) slotFor(run *focusRun, answered bool, log zerolog.Logger) (proceed, holding bool) {
	if !d.queue.manages(run.sessionID) {
		return true, true
	}
	if p, ok, err := focusStoreFor(d.sessions).Get(run.sessionID); err == nil && ok {
		if skip, reason := focuspipeline.SlotWaitSkip(p, answered); skip {
			log.Info().Str("stage", string(p.Current)).Str("reason", reason).Msg("focus queue: a turn skips the running-slot wait")
			return true, false
		}
	}
	if !d.queue.take(run.ctx, run.sessionID) {
		return false, false
	}
	return true, true
}

func (q *focusQueue) mayTake(sessionID string, since time.Time) bool {
	holders, _ := q.usage(sessionID)
	q.mu.Lock()
	ahead := 0
	for id, t := range q.waiting {
		if id != sessionID && (t.Before(since) || (t.Equal(since) && id < sessionID)) {
			ahead++
		}
	}
	q.mu.Unlock()
	return focuspipeline.MayTakeSlot(holders, ahead, q.capacity)
}

// give is called when a driver run ends: its slot goes back to the facts.
func (q *focusQueue) give(sessionID string) {
	if q == nil {
		return
	}
	q.mu.Lock()
	had := q.admitted[sessionID]
	delete(q.admitted, sessionID)
	q.mu.Unlock()
	if had {
		q.wake()
	}
}

// step drops the started tasks that are over and opens queued tasks into
// the free slots.
func (q *focusQueue) step(ctx context.Context) {
	q.prune()
	q.startMu.Lock()
	defer q.startMu.Unlock()
	if ctx.Err() != nil || !q.driver.canRunTurns() || q.restingOnLimit() {
		return
	}
	holders, waiters := q.usage("")
	next := focuspipeline.NextToStart(q.queuedIDs(), holders+waiters, q.capacity)
	for _, id := range next {
		if ctx.Err() != nil {
			return
		}
		q.open(ctx, id, true)
	}
}

// prune drops started tasks whose pipeline finished or is gone.
func (q *focusQueue) prune() {
	store := focusStoreFor(q.driver.sessions)
	if store == nil {
		return
	}
	var gone []string
	for _, id := range q.startedSessions() {
		p, ok, err := store.Get(id)
		if err != nil {
			continue
		}
		if !ok || focuspipeline.Finished(p) {
			gone = append(gone, id)
		}
	}
	if len(gone) == 0 {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	q.entries = slices.DeleteFunc(q.entries, func(e focusQueueEntry) bool {
		return e.State == focusQueueStarted && slices.Contains(gone, e.SessionID)
	})
	if err := q.saveLocked(); err != nil {
		q.logger.Warn().Err(err).Msg("focus queue: save failed")
	}
}

// restingOnLimit reports whether a started task waits out a usage limit.
func (q *focusQueue) restingOnLimit() bool {
	store := focusStoreFor(q.driver.sessions)
	if store == nil {
		return false
	}
	now := q.now()
	for _, id := range q.startedSessions() {
		if p, ok, err := store.Get(id); err == nil && ok && focuspipeline.RestingOnLimit(p, now) {
			return true
		}
	}
	return false
}

func (q *focusQueue) queuedIDs() []string {
	q.mu.Lock()
	defer q.mu.Unlock()
	var ids []string
	for _, e := range q.entries {
		if e.State == focusQueueQueued {
			ids = append(ids, e.ID)
		}
	}
	return ids
}

// open opens a queued (or failed) task; startMu is held. serverStarts has
// the server send its first turn (always, for a task that waited: nobody
// is there to send it).
func (q *focusQueue) open(ctx context.Context, id string, serverStarts bool) (int, map[string]any) {
	q.mu.Lock()
	i := slices.IndexFunc(q.entries, func(e focusQueueEntry) bool { return e.ID == id })
	if i < 0 {
		q.mu.Unlock()
		return http.StatusNotFound, map[string]any{"error": "no such queued task"}
	}
	e := q.entries[i]
	q.mu.Unlock()
	if e.State == focusQueueStarted {
		return http.StatusConflict, map[string]any{"error": "the task already started", "session_id": e.SessionID}
	}
	req := e.Request
	req.atDesk, req.boardProposed = e.AtDesk, e.BoardProposed
	if serverStarts {
		req.Start = true
	}
	status, resp := q.api.open(ctx, req, e.Role)
	now := q.now()
	q.mu.Lock()
	defer q.mu.Unlock()
	i = slices.IndexFunc(q.entries, func(x focusQueueEntry) bool { return x.ID == id })
	if i < 0 {
		// Taken out while it opened: the task runs, outside the queue.
		return status, resp
	}
	if status != http.StatusCreated {
		msg, _ := resp["error"].(string)
		q.entries[i].State, q.entries[i].Error = focusQueueFailed, msg
		q.logger.Warn().Str("queue_id", id).Str("error", msg).Msg("focus queue: a task could not start")
	} else {
		sid, _ := resp["session_id"].(string)
		q.entries[i].State, q.entries[i].SessionID, q.entries[i].StartedAt, q.entries[i].Error = focusQueueStarted, sid, &now, ""
		if q.driver.hasRun(sid) {
			// Its first run took the slot it was opened into (or went past
			// the cap, on start now): it is not held again.
			q.admitted[sid] = true
		}
		q.logger.Info().Str("queue_id", id).Str("session_id", sid).Msg("focus queue: a task started")
	}
	if err := q.saveLocked(); err != nil {
		q.logger.Warn().Err(err).Msg("focus queue: save failed")
	}
	return status, resp
}

func newFocusQueueID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "q_" + hex.EncodeToString(b[:])
}

// add puts a task at the end of the queue and, when a slot is free and no
// task waits ahead, opens it now (with the caller's own start: the console
// sends the first turn itself, with the goal's attachments).
func (q *focusQueue) add(ctx context.Context, req focusCreateRequest, role string) (int, map[string]any) {
	e := focusQueueEntry{ID: newFocusQueueID(), State: focusQueueQueued, Request: req, Role: role, AtDesk: req.atDesk, BoardProposed: req.boardProposed, QueuedAt: q.now().UTC(), ThreeStateIsolate: true}
	e.Request.Start = false
	q.startMu.Lock()
	defer q.startMu.Unlock()
	q.mu.Lock()
	q.entries = append(q.entries, e)
	err := q.saveLocked()
	q.mu.Unlock()
	if err != nil {
		q.remove(e.ID)
		return http.StatusInternalServerError, map[string]any{"error": "the queue could not be saved"}
	}
	holders, waiters := q.usage("")
	if ids := q.queuedIDs(); len(ids) > 0 && ids[0] == e.ID && !q.restingOnLimit() &&
		len(focuspipeline.NextToStart(ids, holders+waiters, q.capacity)) > 0 {
		status, resp := q.open(ctx, e.ID, req.Start)
		resp["queued"] = false
		resp["queue_id"] = e.ID
		if status != http.StatusCreated {
			// A request open refuses is refused here too: nothing stays queued.
			q.remove(e.ID)
		}
		return status, resp
	}
	q.begin()
	return http.StatusAccepted, map[string]any{"queued": true, "queue_id": e.ID, "entry": q.view(e, q.positionOf(e.ID))}
}

func (q *focusQueue) remove(id string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.entries = slices.DeleteFunc(q.entries, func(e focusQueueEntry) bool { return e.ID == id })
	_ = q.saveLocked()
}

func (q *focusQueue) positionOf(id string) int {
	for i, x := range q.queuedIDs() {
		if x == id {
			return i + 1
		}
	}
	return 0
}

// focusQueueItem is a queued or failed task as the API shows it.
type focusQueueItem struct {
	ID       string    `json:"id"`
	State    string    `json:"state"`
	Position int       `json:"position,omitempty"`
	Goal     string    `json:"goal"`
	Title    string    `json:"title"`
	Cwd      string    `json:"cwd"`
	Template string    `json:"template,omitempty"`
	QueuedAt time.Time `json:"queued_at"`
	Error    string    `json:"error,omitempty"`
}

func (q *focusQueue) view(e focusQueueEntry, position int) focusQueueItem {
	title := strings.TrimSpace(e.Request.Title)
	if title == "" {
		title = focusTitleFromGoal(e.Request.Goal)
	}
	return focusQueueItem{
		ID: e.ID, State: e.State, Position: position, Goal: strings.TrimSpace(e.Request.Goal), Title: title,
		Cwd: e.Request.Cwd, Template: e.Request.Template, QueuedAt: e.QueuedAt, Error: e.Error,
	}
}

// snapshot is GET /v1/focus/queue's body.
func (q *focusQueue) snapshot() map[string]any {
	holders, waiters := q.usage("")
	q.mu.Lock()
	entries := slices.Clone(q.entries)
	q.mu.Unlock()
	items := []focusQueueItem{}
	pos := 0
	for _, e := range entries {
		switch e.State {
		case focusQueueQueued:
			pos++
			items = append(items, q.view(e, pos))
		case focusQueueFailed:
			items = append(items, q.view(e, 0))
		}
	}
	return map[string]any{
		"max_running":   q.capacity,
		"running":       holders,
		"waiting_slot":  waiters,
		"resting_limit": q.restingOnLimit(),
		"entries":       items,
		"started_count": len(q.startedSessions()),
	}
}

// move puts a queued task at position (1 = next to start).
func (q *focusQueue) move(id string, position int) (int, map[string]any) {
	q.mu.Lock()
	defer q.mu.Unlock()
	i := slices.IndexFunc(q.entries, func(e focusQueueEntry) bool { return e.ID == id })
	if i < 0 {
		return http.StatusNotFound, map[string]any{"error": "no such queued task"}
	}
	if q.entries[i].State != focusQueueQueued {
		return http.StatusConflict, map[string]any{"error": "only a task still in the queue moves"}
	}
	e := q.entries[i]
	q.entries = slices.Delete(q.entries, i, i+1)
	// position counts queued tasks only; started and failed ones keep
	// their place around them.
	at, seen := len(q.entries), 0
	for j, x := range q.entries {
		if x.State != focusQueueQueued {
			continue
		}
		seen++
		if seen == position {
			at = j
			break
		}
	}
	if position < 1 {
		at = slices.IndexFunc(q.entries, func(x focusQueueEntry) bool { return x.State == focusQueueQueued })
		if at < 0 {
			at = len(q.entries)
		}
	}
	q.entries = slices.Insert(q.entries, at, e)
	if err := q.saveLocked(); err != nil {
		return http.StatusInternalServerError, map[string]any{"error": "the queue could not be saved"}
	}
	return http.StatusOK, map[string]any{"ok": true}
}

// cancel takes a queued or failed task out; a started one is stopped on
// its own screen instead.
func (q *focusQueue) cancel(id string) (int, map[string]any) {
	q.mu.Lock()
	defer q.mu.Unlock()
	i := slices.IndexFunc(q.entries, func(e focusQueueEntry) bool { return e.ID == id })
	if i < 0 {
		return http.StatusNotFound, map[string]any{"error": "no such queued task"}
	}
	if q.entries[i].State == focusQueueStarted {
		return http.StatusConflict, map[string]any{"error": "the task already started; stop it instead", "session_id": q.entries[i].SessionID}
	}
	q.entries = slices.Delete(q.entries, i, i+1)
	if err := q.saveLocked(); err != nil {
		return http.StatusInternalServerError, map[string]any{"error": "the queue could not be saved"}
	}
	return http.StatusOK, map[string]any{"ok": true}
}

// --- HTTP ---

func (a *focusAPI) requireQueue(w http.ResponseWriter) (*focusQueue, bool) {
	if a.driver == nil || a.driver.queue == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the focus queue is unavailable"})
		return nil, false
	}
	return a.driver.queue, true
}

func requireFocusAdmin(w http.ResponseWriter, r *http.Request) bool {
	if serverauth.RoleFromRequest(r) != serverauth.RoleAdmin {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "the focus queue needs the admin token"})
		return false
	}
	return true
}

// queueAdd is POST /v1/focus/queue: the create request's body.
func (a *focusAPI) queueAdd(w http.ResponseWriter, r *http.Request) {
	q, ok := a.requireQueue(w)
	if !ok || !requireFocusAdmin(w, r) {
		return
	}
	var req focusCreateRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if refuseFocusTier(w, r, req) || refuseFocusEngine(w, r, req) || refuseFocusE2EWindow(w, r, req) {
		return
	}
	if _, status, err := a.driver.checkSessionTier(req); err != nil {
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	engine, status, err := a.driver.checkTaskEngine(req, false)
	if err != nil {
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	if engine != nil {
		// The engine is the one chosen now, not whatever the default is
		// when the task's turn comes.
		req.Engine = engine.Ref
	}
	if strings.TrimSpace(req.Goal) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "goal is required"})
		return
	}
	if strings.TrimSpace(req.Kind) != "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "only feature tasks are queued"})
		return
	}
	if req.CriticalStops && !req.GoalMode && !req.GoalModeAfterPlan {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "critical_stops needs goal_mode or goal_mode_after_plan"})
		return
	}
	if _, _, err := checkWorktreeBase(req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if _, ok := focuspipeline.FindTemplate(focusTemplateDir(a.sessions), req.Template); !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unknown focus template"})
		return
	}
	// The same folder check creating a task does: a queued task with a
	// folder that is not there would only fail when its turn comes.
	if _, err := resolveChatFolder(r.Context(), req.Cwd); err != nil {
		writeJSON(w, folderErrorStatus(err), map[string]string{"error": err.Error()})
		return
	}
	req.atDesk = focusBotsAtDesk(r) == nil
	status, resp := q.add(r.Context(), req, serverauth.RoleAdmin)
	writeJSON(w, status, resp)
}

func (a *focusAPI) queueList(w http.ResponseWriter, _ *http.Request) {
	q, ok := a.requireQueue(w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, q.snapshot())
}

func (a *focusAPI) queueMove(w http.ResponseWriter, r *http.Request) {
	q, ok := a.requireQueue(w)
	if !ok || !requireFocusAdmin(w, r) {
		return
	}
	var body struct {
		Position int `json:"position"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}
	status, resp := q.move(r.PathValue("id"), body.Position)
	q.wake()
	writeJSON(w, status, resp)
}

func (a *focusAPI) queueCancel(w http.ResponseWriter, r *http.Request) {
	q, ok := a.requireQueue(w)
	if !ok || !requireFocusAdmin(w, r) {
		return
	}
	status, resp := q.cancel(r.PathValue("id"))
	writeJSON(w, status, resp)
}

// queueStart is POST /v1/focus/queue/{id}/start: start now, past the cap
// once (or try a failed task again).
func (a *focusAPI) queueStart(w http.ResponseWriter, r *http.Request) {
	q, ok := a.requireQueue(w)
	if !ok || !requireFocusAdmin(w, r) {
		return
	}
	if !a.driver.canRunTurns() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the server cannot start the first turn"})
		return
	}
	q.startMu.Lock()
	status, resp := q.open(r.Context(), r.PathValue("id"), true)
	q.startMu.Unlock()
	writeJSON(w, status, resp)
}

// slotOf is the list item's slot: "" for a task the queue did not start.
func (a *focusAPI) slotOf(sessionID string) string {
	if a.driver == nil || !a.driver.queue.manages(sessionID) {
		return ""
	}
	return a.driver.queue.slotOf(sessionID)
}

// hasRun reports whether a driver run is going for the session.
func (d *focusDriver) hasRun(sessionID string) bool {
	if d == nil {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.runs[sessionID] != nil
}

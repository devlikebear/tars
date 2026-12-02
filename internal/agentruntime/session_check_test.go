package agentruntime

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/devlikebear/tars/internal/session"
	"github.com/devlikebear/tars/internal/usage"
)

var errTestUnreadable = errors.New("test: its task cannot be read")

// refusals is a session check a test can change while runs are going.
type refusals struct {
	mu     sync.Mutex
	ids    map[string]bool
	checks atomic.Int64
}

func (r *refusals) set(id string, refused bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ids == nil {
		r.ids = map[string]bool{}
	}
	r.ids[id] = refused
}

func (r *refusals) check(_ *session.Store, id string) error {
	r.checks.Add(1)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ids[id] {
		return errTestUnreadable
	}
	return nil
}

type checkedRuntime struct {
	*Runtime
	store   *session.Store
	dir     string
	refused *refusals
	prompts atomic.Int64
}

func newCheckedRuntime(t *testing.T, change func(*RuntimeOptions)) *checkedRuntime {
	t.Helper()
	dir := t.TempDir()
	c := &checkedRuntime{store: session.NewStore(dir), dir: dir, refused: &refusals{}}
	opts := RuntimeOptions{
		CheckSession: c.refused.check,
		Enabled:      true,
		WorkspaceDir: dir,
		SessionStore: c.store,
		RunPrompt: func(context.Context, string, string) (string, error) {
			c.prompts.Add(1)
			return "answer", nil
		},
	}
	if change != nil {
		change(&opts)
	}
	c.Runtime = NewRuntime(opts)
	t.Cleanup(func() { closeAgentRuntime(t, c.Runtime) })
	return c
}

func (c *checkedRuntime) newSession(t *testing.T) string {
	t.Helper()
	s, err := c.store.Create("chat")
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	return s.ID
}

// files is every file under the runtime's folder and what it holds.
func (c *checkedRuntime) files(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(c.dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		out[path] = string(data)
		return err
	})
	if err != nil {
		t.Fatalf("read files: %v", err)
	}
	return out
}

// mustRefuse expects spawn to be refused and to have left nothing behind.
func (c *checkedRuntime) mustRefuse(t *testing.T, spawn func() (Run, error)) {
	t.Helper()
	before, runs, prompts := c.files(t), len(c.List(0)), c.prompts.Load()
	_, err := spawn()
	if !errors.Is(err, ErrSessionRefused) || !errors.Is(err, errTestUnreadable) || err.Error() != errTestUnreadable.Error() {
		t.Fatalf("error = %v, want the check's own", err)
	}
	after := c.files(t)
	for path, content := range after {
		if before[path] != content {
			t.Errorf("%s changed", path)
		}
	}
	if len(after) != len(before) || len(c.List(0)) != runs || c.prompts.Load() != prompts {
		t.Errorf("left files %d→%d, runs %d→%d, model calls %d→%d",
			len(before), len(after), runs, len(c.List(0)), prompts, c.prompts.Load())
	}
}

func (c *checkedRuntime) finish(ctx context.Context, t *testing.T, req SpawnRequest) Run {
	t.Helper()
	run, err := c.Spawn(ctx, req)
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}
	final, err := c.Wait(context.Background(), run.ID)
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	return final
}

func TestSpawnRefusesBeforeAnythingIsMade(t *testing.T) {
	c := newCheckedRuntime(t, nil)
	bad, good := c.newSession(t), c.newSession(t)
	c.refused.set(bad, true)

	caller := usage.WithCallMeta(context.Background(), usage.CallMeta{SessionID: bad})
	for name, spawn := range map[string]func() (Run, error){
		"its own session": func() (Run, error) {
			return c.Spawn(context.Background(), SpawnRequest{Prompt: "p", SessionID: bad})
		},
		"its parent": func() (Run, error) {
			return c.Spawn(context.Background(), SpawnRequest{Prompt: "p", ParentSessionID: bad, SessionKind: "subagent", SessionHidden: true})
		},
		// sessions_spawn and sessions_send name no parent.
		"the session that called it, new session":     func() (Run, error) { return c.Spawn(caller, SpawnRequest{Prompt: "p"}) },
		"the session that called it, another session": func() (Run, error) { return c.Spawn(caller, SpawnRequest{Prompt: "p", SessionID: good}) },
	} {
		t.Run(name, func(t *testing.T) { c.mustRefuse(t, spawn) })
	}

	if final := c.finish(context.Background(), t, SpawnRequest{Prompt: "p", SessionID: good}); final.Status != RunStatusCompleted {
		t.Fatalf("a run in another session = %+v", final)
	}
	c.refused.set(bad, false)
	if final := c.finish(context.Background(), t, SpawnRequest{Prompt: "p", SessionID: bad}); final.Status != RunStatusCompleted {
		t.Fatalf("a run once the session can be used = %+v", final)
	}
}

func fixedAgent(t *testing.T, name, mode, sessionID string) AgentExecutor {
	t.Helper()
	executor, err := NewPromptExecutorWithOptions(PromptExecutorOptions{
		Name: name, SessionRoutingMode: mode, SessionFixedID: sessionID,
		RunPrompt: func(context.Context, string, string, []string, string, *ProviderOverride) (string, error) {
			return "answer", nil
		},
	})
	if err != nil {
		t.Fatalf("executor: %v", err)
	}
	return executor
}

func TestSpawnChecksTheSessionTheAgentIsRoutedTo(t *testing.T) {
	c := newCheckedRuntime(t, nil)
	bad, good := c.newSession(t), c.newSession(t)
	c.refused.set(bad, true)
	c.SetExecutors([]AgentExecutor{fixedAgent(t, "fixed", "fixed", bad), fixedAgent(t, "fresh", "new", "")}, "")

	c.mustRefuse(t, func() (Run, error) {
		return c.Spawn(context.Background(), SpawnRequest{Prompt: "p", Agent: "fixed", SessionID: good})
	})
	if err := c.CheckSpawn(context.Background(), SpawnRequest{Agent: "fixed"}); !errors.Is(err, ErrSessionRefused) {
		t.Fatalf("CheckSpawn = %v", err)
	}
	// This agent never runs in the session it is asked to use.
	if final := c.finish(context.Background(), t, SpawnRequest{Prompt: "p", Agent: "fresh", SessionID: bad}); final.Status != RunStatusCompleted || final.SessionID == bad {
		t.Fatalf("run = %+v", final)
	}
}

// A run's tools carry its run id and no session id (helpers_agent.go), so the
// session it works for is found through the runs that led to it.
func TestSpawnChecksEverySessionThatLedToIt(t *testing.T) {
	c := newCheckedRuntime(t, nil)
	top, target := c.newSession(t), c.newSession(t)
	inTop := usage.WithCallMeta(context.Background(), usage.CallMeta{SessionID: top})
	first := c.finish(inTop, t, SpawnRequest{Prompt: "p"})
	inFirst := usage.WithCallMeta(context.Background(), usage.CallMeta{RunID: first.ID})
	second := c.finish(inFirst, t, SpawnRequest{Prompt: "p"})
	inSecond := usage.WithCallMeta(context.Background(), usage.CallMeta{RunID: second.ID})

	c.refused.set(top, true)
	c.mustRefuse(t, func() (Run, error) { return c.Spawn(inSecond, SpawnRequest{Prompt: "p", SessionID: target}) })
	c.mustRefuse(t, func() (Run, error) {
		return c.Spawn(context.Background(), SpawnRequest{Prompt: "p", ParentRunID: second.ID})
	})
	c.mustRefuse(t, func() (Run, error) {
		return c.Spawn(context.Background(), SpawnRequest{Prompt: "p", ParentRunID: first.ID})
	})
	if final := c.finish(context.Background(), t, SpawnRequest{Prompt: "p", SessionID: target}); final.Status != RunStatusCompleted {
		t.Fatalf("an unrelated run = %+v", final)
	}
}

func TestSpawnIgnoresAParentRunInAnotherWorkspace(t *testing.T) {
	c := newCheckedRuntime(t, nil)
	bad := c.newSession(t)
	first := c.finish(context.Background(), t, SpawnRequest{Prompt: "p", SessionID: bad, WorkspaceID: "other"})
	c.refused.set(bad, true)
	if final := c.finish(context.Background(), t, SpawnRequest{Prompt: "p", ParentRunID: first.ID}); final.Status != RunStatusCompleted {
		t.Fatalf("run = %+v", final)
	}
}

func TestARuntimeWithoutACheckRunsNothing(t *testing.T) {
	c := newCheckedRuntime(t, func(opts *RuntimeOptions) { opts.CheckSession = nil })
	before := c.files(t)
	for _, id := range []string{"", "some-session"} {
		if _, err := c.Spawn(context.Background(), SpawnRequest{Prompt: "p", SessionID: id}); !errors.Is(err, ErrSessionRefused) {
			t.Fatalf("spawn in %q = %v", id, err)
		}
	}
	if err := (*Runtime)(nil).checkSessions(""); !errors.Is(err, ErrSessionRefused) {
		t.Fatalf("nil runtime = %v", err)
	}
	if len(c.files(t)) != len(before) || len(c.List(0)) != 0 || c.prompts.Load() != 0 {
		t.Fatal("a refused run left something behind")
	}
}

// takeEverySlot makes new runs wait until the returned func is called.
func takeEverySlot(t *testing.T, rt *Runtime) func() {
	t.Helper()
	for range rt.opts.AgentRuntimeSubagentsMaxThreads {
		if err := rt.acquireExecutionSlot(context.Background()); err != nil {
			t.Fatalf("take a slot: %v", err)
		}
	}
	return func() {
		for range rt.opts.AgentRuntimeSubagentsMaxThreads {
			rt.releaseExecutionSlot()
		}
	}
}

// refusedWhileWaiting is a run refused between being accepted and starting.
func refusedWhileWaiting(t *testing.T, c *checkedRuntime, req SpawnRequest, bad string) Run {
	t.Helper()
	release := takeEverySlot(t, c.Runtime)
	run, err := c.Spawn(context.Background(), req)
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}
	c.refused.set(bad, true)
	release()
	final, err := c.Wait(context.Background(), run.ID)
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	return final
}

func transcriptText(t *testing.T, store *session.Store, id string) string {
	t.Helper()
	msgs, err := session.ReadMessages(store.TranscriptPath(id))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("read transcript: %v", err)
	}
	data, _ := json.Marshal(msgs)
	return string(data)
}

func TestARunRefusedWhileWaitingSavesNothingInASession(t *testing.T) {
	c := newCheckedRuntime(t, nil)
	parent := c.newSession(t)
	var routed []FinishedRun
	c.SetResultRouter(func(f FinishedRun) bool { routed = append(routed, f); return false })
	final := refusedWhileWaiting(t, c, SpawnRequest{Prompt: "secret prompt", ParentSessionID: parent, SessionKind: "subagent", SessionHidden: true}, parent)

	if !final.SessionRefused() || final.Status != RunStatusFailed || final.Error != errTestUnreadable.Error() || final.StartedAt != "" {
		t.Fatalf("run = %+v", final)
	}
	for _, id := range []string{parent, final.SessionID} {
		if got := transcriptText(t, c.store, id); got != "null" && got != "[]" {
			t.Errorf("transcript of %s = %s", id, got)
		}
	}
	if c.prompts.Load() != 0 {
		t.Error("the model was called")
	}
	if len(routed) != 1 || routed[0].Note != "" || !routed[0].Run.SessionRefused() {
		t.Errorf("router got %+v", routed)
	}
}

func TestARunCanceledDuringItsCheckStaysCanceled(t *testing.T) {
	var rt *Runtime
	checks, accepted, canceled := 0, make(chan string, 1), make(chan struct{})
	c := newCheckedRuntime(t, func(opts *RuntimeOptions) {
		opts.CheckSession = func(*session.Store, string) error {
			if checks++; checks == 1 {
				return nil
			}
			if _, err := rt.Cancel(<-accepted); err != nil {
				t.Errorf("cancel: %v", err)
			}
			close(canceled)
			return errTestUnreadable
		}
	})
	rt = c.Runtime
	run, err := c.Spawn(context.Background(), SpawnRequest{Prompt: "p", SessionID: c.newSession(t)})
	if err != nil {
		t.Fatal(err)
	}
	accepted <- run.ID
	<-canceled
	closeAgentRuntime(t, rt) // Waits for the run to end.
	if final, _ := c.Get(run.ID); final.Status != RunStatusCanceled || final.SessionRefused() || final.Error != "canceled by user" {
		t.Fatalf("run = %+v", final)
	}
}

// A restored run no longer has its list of sessions, only its saved record
// and its parent's.
func TestSpawnFollowsRestoredParentRuns(t *testing.T) {
	c := newCheckedRuntime(t, func(opts *RuntimeOptions) {
		opts.AgentRuntimePersistenceEnabled = true
		opts.AgentRuntimeRunsPersistenceEnabled = true
		opts.AgentRuntimeRestoreOnStartup = true
	})
	own, parent := c.newSession(t), c.newSession(t)
	first := c.finish(context.Background(), t, SpawnRequest{Prompt: "p", SessionID: own, ParentSessionID: parent})
	second := c.finish(context.Background(), t, SpawnRequest{Prompt: "p", ParentRunID: first.ID})
	closeAgentRuntime(t, c.Runtime)
	c.Runtime = NewRuntime(c.opts)
	t.Cleanup(func() { closeAgentRuntime(t, c.Runtime) })
	for _, bad := range []string{own, parent} {
		c.refused.set(bad, true)
		c.mustRefuse(t, func() (Run, error) {
			return c.Spawn(context.Background(), SpawnRequest{Prompt: "p", ParentRunID: second.ID})
		})
		c.refused.set(bad, false)
	}
}

// Only a wait for the one consensus place can follow the last check.
func TestConsensusIsCheckedAgainAfterItsWait(t *testing.T) {
	c := newCheckedRuntime(t, func(opts *RuntimeOptions) {
		opts.AgentRuntimeConsensusEnabled = true
		opts.ResolveProviderOverride = func(tier string, override *ProviderOverride) (ResolvedProviderOverride, error) {
			return ResolvedProviderOverride{Alias: override.Alias, Kind: "test", Model: "m", Tier: tier}, nil
		}
	})
	bad := c.newSession(t)
	consensus := SpawnRequest{
		Prompt: "p", ParentSessionID: bad, SessionKind: "subagent", SessionHidden: true, Mode: "consensus",
		Consensus: &ConsensusSpec{Variants: []ProviderOverride{{Alias: "a"}, {Alias: "b"}}},
	}

	if err := c.consensusRuns.Acquire(context.Background()); err != nil {
		t.Fatal(err)
	}
	release := takeEverySlot(t, c.Runtime)
	run, err := c.Spawn(context.Background(), consensus)
	if err != nil {
		t.Fatal(err)
	}
	events, stop := c.SubscribeRunEvents(run.ID)
	defer stop()
	release()
	for event := range events {
		if event.Type == "consensus_planned" {
			break
		}
	}
	c.refused.set(bad, true)
	c.consensusRuns.Release()
	final, err := c.Wait(context.Background(), run.ID)
	if err != nil || !final.SessionRefused() || c.prompts.Load() != 0 {
		t.Fatalf("run = %+v, %v, model calls %d", final, err, c.prompts.Load())
	}
	if final.ConsensusDecision == nil || final.ConsensusDecision.ObservedOutcome != sessionRefusedCode {
		t.Fatalf("decision = %+v", final.ConsensusDecision)
	}
	if got := transcriptText(t, c.store, bad); got != "null" && got != "[]" {
		t.Errorf("the parent's transcript = %s", got)
	}

	c.mustRefuse(t, func() (Run, error) { return c.Spawn(context.Background(), consensus) })
}

func TestARefusedRunIsNotRetriedOnStartAndAPersonCanRunItAgain(t *testing.T) {
	persist := func(opts *RuntimeOptions) {
		opts.AgentRuntimePersistenceEnabled = true
		opts.AgentRuntimeRunsPersistenceEnabled = true
		opts.AgentRuntimeRestoreOnStartup = true
	}
	c := newCheckedRuntime(t, persist)
	bad := c.newSession(t)
	refused := refusedWhileWaiting(t, c, SpawnRequest{Prompt: "p", SessionID: bad}, bad)
	closeAgentRuntime(t, c.Runtime)

	checks := c.refused.checks.Load()
	for range 2 {
		var snapshots atomic.Int64
		opts := c.opts
		opts.OnRunsSnapshot = func([]Run) { snapshots.Add(1) }
		rt := NewRuntime(opts)
		run, ok := rt.Get(refused.ID)
		if !ok || !run.SessionRefused() || run.Error != refused.Error || run.UpdatedAt != refused.UpdatedAt {
			t.Fatalf("restored = %+v, want %+v", run, refused)
		}
		if len(rt.List(0)) != 1 || snapshots.Load() != 0 || c.prompts.Load() != 0 || c.refused.checks.Load() != checks {
			t.Fatalf("starting did something: runs %d, snapshots %d, model calls %d, checks %d",
				len(rt.List(0)), snapshots.Load(), c.prompts.Load(), c.refused.checks.Load()-checks)
		}
		closeAgentRuntime(t, rt)
	}

	c.Runtime = NewRuntime(c.opts)
	t.Cleanup(func() { closeAgentRuntime(t, c.Runtime) })
	restart := RestartRequest{RunID: refused.ID}
	c.mustRefuse(t, func() (Run, error) { return c.RestartFromCheckpoint(context.Background(), restart) })
	c.refused.set(bad, false)
	run, err := c.RestartFromCheckpoint(context.Background(), restart)
	if err != nil {
		t.Fatalf("restart once fixed: %v", err)
	}
	if final, err := c.Wait(context.Background(), run.ID); err != nil || final.Status != RunStatusCompleted {
		t.Fatalf("restarted = %+v, %v", final, err)
	}
	if got := transcriptText(t, c.store, bad); !strings.Contains(got, "answer") {
		t.Fatalf("transcript = %s", got)
	}
}

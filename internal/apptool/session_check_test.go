package apptool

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
	"time"

	"github.com/devlikebear/tars/internal/agentruntime"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/devlikebear/tars/internal/session"
	"github.com/devlikebear/tars/internal/usage"
	"github.com/devlikebear/tars/internal/workscheduler"
	"github.com/devlikebear/tars/internal/workstore"
)

const unreadableText = "test: its task cannot be read"

// checkedTools is a runtime whose session check a test controls, with one
// agent that runs where it is asked to and one that always uses a fixed session.
type checkedTools struct {
	rt     *agentruntime.Runtime
	store  *session.Store
	dir    string
	caller string
	fixed  string

	mu      sync.Mutex
	refused map[string]bool
	prompts []string
	// onPrompt runs inside each model call.
	onPrompt func(prompt string)
}

func newCheckedTools(t *testing.T) *checkedTools {
	t.Helper()
	dir := t.TempDir()
	c := &checkedTools{store: session.NewStore(dir), dir: dir, refused: map[string]bool{}}
	for _, id := range []*string{&c.caller, &c.fixed} {
		s, err := c.store.Create("chat")
		if err != nil {
			t.Fatalf("create session: %v", err)
		}
		*id = s.ID
	}
	var executors []agentruntime.AgentExecutor
	for name, mode := range map[string]string{"explorer": "caller", "fixed": "fixed"} {
		executor, err := agentruntime.NewPromptExecutorWithOptions(agentruntime.PromptExecutorOptions{
			Name: name, PolicyMode: "allowlist", ToolsAllow: []string{"read_file"},
			SessionRoutingMode: mode, SessionFixedID: c.fixed,
			RunPrompt: func(_ context.Context, _ string, prompt string, _ []string, _ string, _ *agentruntime.ProviderOverride) (string, error) {
				c.mu.Lock()
				c.prompts = append(c.prompts, prompt)
				hook := c.onPrompt
				c.mu.Unlock()
				if hook != nil {
					hook(prompt)
				}
				return "did " + prompt, nil
			},
		})
		if err != nil {
			t.Fatalf("executor: %v", err)
		}
		executors = append(executors, executor)
	}
	c.rt = agentruntime.NewRuntime(agentruntime.RuntimeOptions{
		Enabled: true, WorkspaceDir: dir, SessionStore: c.store,
		Executors: executors, DefaultAgent: "explorer",
		AgentRuntimeSubagentsMaxThreads: 4, AgentRuntimeSubagentsMaxDepth: 2,
		AgentRuntimeConsensusEnabled: true,
		ResolveProviderOverride: func(tier string, override *agentruntime.ProviderOverride) (agentruntime.ResolvedProviderOverride, error) {
			return agentruntime.ResolvedProviderOverride{Alias: override.Alias, Kind: "test", Model: "m", Tier: tier}, nil
		},
		CheckSession: func(_ *session.Store, id string) error {
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.refused[id] {
				return errors.New(unreadableText)
			}
			return nil
		},
	})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), subagentTestEventTimeout)
		defer cancel()
		if err := c.rt.Close(ctx); err != nil {
			t.Errorf("close agent runtime: %v", err)
		}
	})
	return c
}

func (c *checkedTools) setRefused(id string, refused bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.refused[id] = refused
}

func (c *checkedTools) seenPrompts() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.prompts...)
}

func (c *checkedTools) ctx() context.Context {
	ctx := serverauth.WithWorkspaceID(context.Background(), "default")
	return usage.WithCallMeta(ctx, usage.CallMeta{Source: "cron", SessionID: c.caller})
}

func (c *checkedTools) mirror() SubagentsTaskMirrorConfig {
	return SubagentsTaskMirrorConfig{Store: c.store, WorkspaceDir: c.dir, GetSessionID: func() string { return c.caller }}
}

// state is every file in the workspace and what it holds, so a session, a
// message or a task list that changed shows up.
func (c *checkedTools) state(t *testing.T) string {
	t.Helper()
	var out strings.Builder
	err := filepath.WalkDir(c.dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		out.WriteString(path + "\n" + string(data) + "\n")
		return err
	})
	if err != nil {
		t.Fatalf("read workspace: %v", err)
	}
	return out.String()
}

func TestEverySpawningToolRefusesBeforeItChangesAnything(t *testing.T) {
	flow := `{"flow_id":"f","agent":"AGENT","steps":[
		{"id":"one","mode":"parallel","tasks":[{"id":"a","prompt":"a"},{"id":"b","prompt":"b"}]},
		{"id":"two","mode":"sequential","tasks":[{"id":"c","prompt":"c"}]}]}`
	type toolCase struct {
		name, params, bad string // bad is "caller" or "fixed"
		build             func(*checkedTools, *workscheduler.Scheduler) Tool
	}
	send := func(c *checkedTools, _ *workscheduler.Scheduler) Tool { return NewSessionsSendTool(c.rt) }
	spawn := func(c *checkedTools, _ *workscheduler.Scheduler) Tool { return NewSessionsSpawnTool(c.rt) }
	run := func(c *checkedTools, _ *workscheduler.Scheduler) Tool { return NewSubagentsRunTool(c.rt) }
	sync := func(c *checkedTools, _ *workscheduler.Scheduler) Tool {
		return NewSubagentsOrchestrateTool(c.rt, c.mirror())
	}
	durable := func(c *checkedTools, s *workscheduler.Scheduler) Tool {
		return NewDurableSubagentsOrchestrateTool(c.rt, s, c.mirror())
	}
	flowFor := func(agent string) string { return strings.Replace(flow, "AGENT", agent, 1) }
	for _, tc := range []toolCase{
		{"sessions_send, caller", `{"message":"p"}`, "caller", send},
		{"sessions_send, target", `{"message":"p","session_id":"FIXED"}`, "fixed", send},
		{"sessions_spawn, caller", `{"message":"p"}`, "caller", spawn},
		{"sessions_spawn, caller, readable target", `{"message":"p","session_id":"FIXED"}`, "caller", spawn},
		{"sessions_spawn, target", `{"message":"p","session_id":"FIXED"}`, "fixed", spawn},
		{"subagents_run, caller", `{"tasks":[{"prompt":"a"},{"prompt":"b"}]}`, "caller", run},
		{"subagents_run, a later task's agent", `{"tasks":[{"prompt":"a"},{"prompt":"b","agent":"fixed"}]}`, "fixed", run},
		{"subagents_run, consensus", `{"mode":"consensus","consensus":{"variants":[{"alias":"x"},{"alias":"y"}]},"tasks":[{"prompt":"a"}]}`, "caller", run},
		{"orchestrate, caller", flowFor("explorer"), "caller", sync},
		{"orchestrate, agent", flowFor("fixed"), "fixed", sync},
		{"durable orchestrate, caller", flowFor("explorer"), "caller", durable},
		{"durable orchestrate, agent", flowFor("fixed"), "fixed", durable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newCheckedTools(t)
			ledger := openDurableToolLedger(t)
			scheduler := startDurableToolScheduler(t, ledger, serverauth.WorkspaceIDFromContext(c.ctx()), c.rt)
			tool := tc.build(c, scheduler)
			params := json.RawMessage(strings.ReplaceAll(tc.params, "FIXED", c.fixed))
			id := map[string]string{"caller": c.caller, "fixed": c.fixed}[tc.bad]
			c.setRefused(id, true)

			before := c.state(t)
			result, err := tool.Execute(c.ctx(), params)
			if err != nil || !result.IsError || !strings.Contains(result.Text(), unreadableText) {
				t.Fatalf("result = %s, %v", result.Text(), err)
			}
			if after := c.state(t); after != before {
				t.Errorf("files changed\n--- before\n%s\n--- after\n%s", before, after)
			}
			works, err := ledger.ListWorks(context.Background(), workstore.ListWorksFilter{WorkspaceID: serverauth.WorkspaceIDFromContext(c.ctx())})
			if err != nil || len(works) != 0 || len(c.rt.List(0)) != 0 || len(c.seenPrompts()) != 0 {
				t.Errorf("works %v (%v), runs %d, model calls %v", works, err, len(c.rt.List(0)), c.seenPrompts())
			}

			// The same call works once the session can be read again.
			c.setRefused(id, false)
			if result, err = tool.Execute(c.ctx(), params); err != nil || result.IsError {
				t.Fatalf("after the fix = %s, %v", result.Text(), err)
			}
		})
	}
}

func TestAFlowRefusedPartWayStopsAndSaysWhichTasksDidNotRun(t *testing.T) {
	c := newCheckedTools(t)
	c.onPrompt = func(string) { c.setRefused(c.caller, true) }
	result, err := NewSubagentsOrchestrateTool(c.rt, c.mirror()).Execute(c.ctx(), json.RawMessage(`{"flow_id":"f","steps":[
		{"id":"one","mode":"sequential","tasks":[{"id":"a","prompt":"a"}]},
		{"id":"two","mode":"parallel","tasks":[{"id":"b","prompt":"b"},{"id":"c","prompt":"c"}]},
		{"id":"three","mode":"sequential","tasks":[{"id":"d","prompt":"d"}]}]}`))
	if err != nil || !result.IsError || !strings.Contains(result.Text(), unreadableText) {
		t.Fatalf("result = %s, %v", result.Text(), err)
	}
	if got := c.seenPrompts(); len(got) != 1 || len(c.rt.List(0)) != 1 {
		t.Fatalf("model calls %v, runs %d", got, len(c.rt.List(0)))
	}
	tasks, err := c.store.GetTasks(c.caller)
	if err != nil || len(tasks.Tasks) != 4 {
		t.Fatalf("tasks = %+v, %v", tasks, err)
	}
	for i, task := range tasks.Tasks {
		want := "cancelled"
		if i == 0 {
			want = "completed"
		}
		if task.Status != want {
			t.Errorf("task %d = %+v, want %s", i, task, want)
		}
	}
}

// generousPolicy would retry, replan and decompose an ordinary failure.
const generousPolicy = `"policy":{"max_attempts":4,"retry_limit":1,"replan_limit":1,"decompose_limit":1}`

func submitDurable(ctx context.Context, t *testing.T, tool Tool, params string) string {
	t.Helper()
	result, err := tool.Execute(ctx, json.RawMessage(params))
	var accepted struct {
		WorkID string `json:"work_id"`
	}
	if err != nil || result.IsError || json.Unmarshal([]byte(result.Text()), &accepted) != nil || accepted.WorkID == "" {
		t.Fatalf("submit = %s, %v", result.Text(), err)
	}
	return accepted.WorkID
}

func waitForWork(t *testing.T, scheduler *workscheduler.Scheduler, workID string) workstore.WorkProjection {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), subagentTestEventTimeout)
	defer cancel()
	projection, err := scheduler.Wait(ctx, workID)
	if err != nil {
		t.Fatalf("wait for work: %v", err)
	}
	return projection
}

func TestARefusedDurableStepWaitsForAPersonAcrossRestarts(t *testing.T) {
	c := newCheckedTools(t)
	ledgerPath := filepath.Join(t.TempDir(), "ledger.db")
	ledger, err := workstore.Open(context.Background(), ledgerPath, workstore.Options{})
	if err != nil {
		t.Fatal(err)
	}
	workspaceID := serverauth.WorkspaceIDFromContext(c.ctx())
	capability := createPromotedDurableToolCapability(t, ledger, workspaceID, "helper")
	newScheduler := func() *workscheduler.Scheduler {
		s, err := workscheduler.New(workscheduler.Options{
			Store: ledger, WorkspaceID: workspaceID, WorkerID: "w", ActorID: "w",
			LeaseDuration: time.Minute, HeartbeatInterval: 100 * time.Millisecond, PollInterval: 5 * time.Millisecond,
			MaxWorkers: 4, Executors: []workscheduler.Executor{NewAgentRuntimeWorkExecutor(c.rt, ledger)},
		})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	start := func(s *workscheduler.Scheduler) func() {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { defer close(done); _ = s.Run(ctx) }()
		return func() { cancel(); s.Close(); <-done }
	}

	c.onPrompt = func(prompt string) { c.setRefused(c.caller, prompt == "a") }
	scheduler := newScheduler()
	stop := start(scheduler)
	ctx := usage.WithCallMeta(c.ctx(), usage.CallMeta{SessionID: c.caller, CapabilityVersionIDs: []string{capability.ID}})
	workID := submitDurable(ctx, t, NewDurableSubagentsOrchestrateTool(c.rt, scheduler), `{"flow_id":"f",`+generousPolicy+`,"steps":[
		{"id":"one","mode":"sequential","tasks":[{"id":"a","prompt":"a"},{"id":"b","prompt":"b"},{"id":"c","prompt":"c"}]}]}`)
	refused := waitForWork(t, scheduler, workID)
	stop()

	stepB := refused.Steps[1]
	if stepB.IdempotencyKey != "b" || stepB.State != workstore.WorkStateReview || refused.Steps[2].State == workstore.WorkStateDone ||
		refused.Work.State != workstore.WorkStateReview || len(refused.Attempts) != 2 {
		t.Fatalf("after the refusal = %+v", refused)
	}
	// What a person sees on the step: why, and that it waits for them.
	for _, schedule := range refused.Schedules {
		if schedule.StepID == stepB.ID && (!schedule.HumanResumeRequired || schedule.BlockedReason != unreadableText) {
			t.Fatalf("schedule = %+v", schedule)
		}
	}
	// Nothing ran, so the capability it would have used did not fail.
	outcomes, err := ledger.ListCapabilityOutcomes(context.Background(), workspaceID, capability.ID)
	if err != nil || len(outcomes) != 2 || outcomes[1].Status != workstore.CapabilityOutcomeCancelled || outcomes[1].VerifierStatus != workstore.ProofStatusPending {
		t.Fatalf("outcomes = %+v, %v", outcomes, err)
	}

	// Two restarts neither try it again nor record anything new.
	for range 2 {
		if err := ledger.Close(); err != nil {
			t.Fatal(err)
		}
		if ledger, err = workstore.Open(context.Background(), ledgerPath, workstore.Options{}); err != nil {
			t.Fatal(err)
		}
		scheduler = newScheduler()
		for range 3 {
			if claimed, err := scheduler.RunOnce(context.Background()); err != nil || claimed != 0 {
				t.Fatalf("after a restart claimed %d, %v", claimed, err)
			}
		}
		again, err := ledger.GetWorkProjection(context.Background(), workspaceID, workID)
		if err != nil || len(again.Attempts) != len(refused.Attempts) || len(again.Events) != len(refused.Events) || len(c.rt.List(0)) != 1 {
			t.Fatalf("after a restart = %+v, %v", again, err)
		}
		scheduler.Close()
	}

	// Run again too early, it waits for a person again after one attempt.
	scheduler = newScheduler()
	stop = start(scheduler)
	if _, err := scheduler.Resume(context.Background(), workID, stepB.ID, "person", "try it"); err != nil {
		t.Fatal(err)
	}
	if early := waitForWork(t, scheduler, workID); early.Work.State != workstore.WorkStateReview || len(early.Attempts) != 3 {
		t.Fatalf("resumed too early = %+v", early)
	}
	c.setRefused(c.caller, false)
	if _, err := scheduler.Resume(context.Background(), workID, stepB.ID, "person", "the task can be read again"); err != nil {
		t.Fatal(err)
	}
	done := waitForWork(t, scheduler, workID)
	stop()
	if done.Work.State != workstore.WorkStateDone || strings.Join(c.seenPrompts(), ",") != "a,b,c" {
		t.Fatalf("after the fix = %+v, model calls %v", done, c.seenPrompts())
	}
	if err := ledger.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestAnOrdinaryDurableFailureStillRetries(t *testing.T) {
	calls := 0
	rt, _ := newAgentRuntimeForSubagentToolTests(t, 1, 1, func(context.Context, string, string, []string, string) (string, error) {
		calls++
		if calls < 3 {
			return "", errors.New("model failed")
		}
		return "ok", nil
	})
	scheduler := startDurableToolScheduler(t, openDurableToolLedger(t), "ws", rt)
	ctx := serverauth.WithWorkspaceID(context.Background(), "ws")
	workID := submitDurable(ctx, t, NewDurableSubagentsOrchestrateTool(rt, scheduler),
		`{"flow_id":"f",`+generousPolicy+`,"steps":[{"mode":"sequential","tasks":[{"id":"a","prompt":"a"}]}]}`)
	if done := waitForWork(t, scheduler, workID); done.Work.State != workstore.WorkStateDone || len(done.Attempts) != 3 {
		t.Fatalf("work = %+v", done)
	}
}

func TestOnlyARefusalSkipsRetries(t *testing.T) {
	for name, want := range map[string]bool{"session_refused": true, "": false, "policy_tool_blocked": false} {
		result, err := agentRunExecutionResult(agentruntime.Run{Status: agentruntime.RunStatusFailed, DiagnosticCode: name, Error: "e"})
		if err != nil || result.NoRetry != want {
			t.Errorf("%q: NoRetry = %v, %v", name, result.NoRetry, err)
		}
	}
}

// After a person resumes a refused step, TARS may stop before the new attempt
// has a run. The earlier run's refusal must not answer for that attempt.
func TestRecoveryIgnoresARefusalFromAnEarlierAttempt(t *testing.T) {
	// Accepted on the first check, refused on the second.
	var checks atomic.Int64
	store := session.NewStore(t.TempDir())
	s, err := store.Create("chat")
	if err != nil {
		t.Fatal(err)
	}
	rt := agentruntime.NewRuntime(agentruntime.RuntimeOptions{
		Enabled: true, SessionStore: store, WorkspaceDir: t.TempDir(),
		RunPrompt: func(context.Context, string, string) (string, error) { return "", errors.New("model failed") },
		CheckSession: func(*session.Store, string) error {
			if checks.Add(1) == 2 {
				return errors.New(unreadableText)
			}
			return nil
		},
	})
	t.Cleanup(func() { _ = rt.Close(context.Background()) })
	run := func(stepID string) agentruntime.Run {
		started, err := rt.Spawn(context.Background(), agentruntime.SpawnRequest{Prompt: "p", SessionID: s.ID, TaskID: stepID})
		if err != nil {
			t.Fatal(err)
		}
		final, err := rt.Wait(context.Background(), started.ID)
		if err != nil {
			t.Fatal(err)
		}
		return final
	}
	refused, failed := run("refused"), run("failed")
	if !refused.SessionRefused() || failed.SessionRefused() {
		t.Fatalf("runs = %+v, %+v", refused, failed)
	}
	runAt, err := time.Parse(time.RFC3339, refused.CreatedAt)
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		step           string
		started        time.Time
		found, noRetry bool
	}{
		"refused in this attempt":          {"refused", runAt.Add(-time.Minute), true, true},
		"refused in this attempt's second": {"refused", runAt.Add(700 * time.Millisecond), true, true},
		"refused in an earlier attempt":    {"refused", runAt.Add(time.Minute), false, false},
		"an ordinary failure, as it was":   {"failed", runAt.Add(time.Minute), true, false},
	} {
		result, found, err := NewAgentRuntimeWorkExecutor(rt).(workscheduler.RecoverableExecutor).Recover(context.Background(), workscheduler.Execution{
			Work:  workstore.Work{WorkspaceID: refused.WorkspaceID},
			Claim: workstore.StepClaim{Step: workstore.Step{ID: tc.step}, Attempt: workstore.Attempt{StartedAt: tc.started}},
		})
		if err != nil || found != tc.found || result.NoRetry != tc.noRetry || result.Succeeded {
			t.Errorf("%s: found %v, NoRetry %v, %v", name, found, result.NoRetry, err)
		}
	}
}

// misroutedAgent has fixed routing and no session to go with it.
type misroutedAgent struct{}

func (misroutedAgent) Info() agentruntime.AgentInfo {
	return agentruntime.AgentInfo{
		Name: "misrouted", Kind: "prompt", PolicyMode: "allowlist", ToolsAllow: []string{"read_file"},
		SessionRoutingMode: "fixed",
	}
}

func (misroutedAgent) Execute(context.Context, agentruntime.ExecuteRequest) (string, error) {
	return "", errors.New("must not run")
}

// Only a refusal is reported before a flow changes anything. Any other
// problem is reported where it always was, when its task starts.
func TestAFlowReportsOtherErrorsWhereItDidBefore(t *testing.T) {
	const want = "session_fixed_id is empty"
	params := `{"flow_id":"f","agent":"misrouted","policy":{"max_attempts":1},"steps":[{"mode":"sequential","tasks":[{"id":"a","prompt":"a"}]}]}`
	newTools := func(t *testing.T) *checkedTools {
		c := newCheckedTools(t)
		c.rt.SetExecutors([]agentruntime.AgentExecutor{misroutedAgent{}}, "misrouted")
		return c
	}
	t.Run("orchestrate", func(t *testing.T) {
		c := newTools(t)
		result, err := NewSubagentsOrchestrateTool(c.rt, c.mirror()).Execute(c.ctx(), json.RawMessage(params))
		if err != nil || !result.IsError || !strings.Contains(result.Text(), want) {
			t.Fatalf("result = %s, %v", result.Text(), err)
		}
		tasks, err := c.store.GetTasks(c.caller)
		if err != nil || len(tasks.Tasks) != 1 || tasks.Tasks[0].Status != "cancelled" {
			t.Fatalf("tasks = %+v, %v", tasks, err)
		}
	})
	t.Run("durable orchestrate", func(t *testing.T) {
		c := newTools(t)
		scheduler := startDurableToolScheduler(t, openDurableToolLedger(t), "default", c.rt)
		work := waitForWork(t, scheduler, submitDurable(c.ctx(), t, NewDurableSubagentsOrchestrateTool(c.rt, scheduler), params))
		if work.Work.State != workstore.WorkStateReview || len(work.Attempts) != 1 || !strings.Contains(work.Attempts[0].ErrorText, want) {
			t.Fatalf("work = %+v", work)
		}
	})
}

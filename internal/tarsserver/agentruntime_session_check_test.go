package tarsserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/agentruntime"
	"github.com/devlikebear/tars/internal/agentruntime/agentruntimetest"
	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/embodiment"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/llm"
	"github.com/devlikebear/tars/internal/memory"
	"github.com/devlikebear/tars/internal/session"
	"github.com/devlikebear/tars/internal/testutil"
	"github.com/devlikebear/tars/internal/workstore"
	"github.com/rs/zerolog"
)

// callingClient calls one tool when its prompt says "use the tool", and
// answers everything else.
type callingClient struct {
	mu      sync.Mutex
	call    llm.ToolCall
	prompts []string // of answers, not of the turn that calls the tool
	results []string
	// seen is every call's text, tool names and options.
	seen []seenCall
	// upstream, when set, is the provider session every answer reports.
	upstream string
}

type seenCall struct {
	text  string
	tools []string
	opts  llm.ChatOptions
}

func (c *callingClient) Ask(context.Context, string) (string, error) { return "", nil }

func (c *callingClient) Chat(_ context.Context, messages []llm.ChatMessage, opts llm.ChatOptions) (llm.ChatResponse, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	call := seenCall{opts: opts}
	for _, m := range messages {
		call.text += m.Content
	}
	for _, schema := range opts.Tools {
		call.tools = append(call.tools, schema.Function.Name)
	}
	c.seen = append(c.seen, call)
	last := messages[len(messages)-1]
	answer := llm.ChatResponse{Message: llm.ChatMessage{Role: "assistant", Content: "done"}, StopReason: "end_turn", SessionID: c.upstream}
	switch {
	case last.Role == "tool":
		c.results = append(c.results, last.Content)
	case strings.Contains(last.Content, "use the tool"):
		return llm.ChatResponse{Message: llm.ChatMessage{Role: "assistant", ToolCalls: []llm.ToolCall{c.call}}, StopReason: "tool_calls"}, nil
	default:
		c.prompts = append(c.prompts, last.Content)
	}
	return answer, nil
}

type callingRouter struct {
	stubGoalRouter
	client *callingClient
	// provider, when set, is the kind every tier resolves to.
	provider string
	// kinds, when set, is the kind of a tier; a tier set to "" is not set up.
	kinds map[llm.Tier]string

	mu sync.Mutex
	// tiers are the tiers asked for, in order; "role:<role>" asked for a
	// role's own (the chat's own is role:chat_main).
	tiers []string
}

func (r *callingRouter) ClientFor(role llm.Role) (llm.Client, llm.TierResolution, error) {
	r.mu.Lock()
	r.tiers = append(r.tiers, "role:"+string(role))
	r.mu.Unlock()
	return r.client, llm.TierResolution{Provider: r.provider}, nil
}
func (r *callingRouter) ClientForTier(tier llm.Tier) (llm.Client, llm.TierResolution, error) {
	r.mu.Lock()
	r.tiers = append(r.tiers, string(tier))
	r.mu.Unlock()
	if kind, ok := r.kinds[tier]; ok {
		if kind == "" {
			// As a real router can: the tier resolves, its client does not.
			return nil, llm.TierResolution{Provider: "anthropic"}, errors.New("tier not set up")
		}
		return r.client, llm.TierResolution{Provider: kind}, nil
	}
	return r.client, llm.TierResolution{Provider: r.provider}, nil
}

// askedTiers is every tier asked for so far.
func (r *callingRouter) askedTiers() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.tiers...)
}

// realServer is the mux `tars serve` builds, with a stand-in model.
type realServer struct {
	api    *serveAPIRuntime
	store  *session.Store
	client *callingClient
	router *callingRouter
	root   string
	// task is the session with a pipeline. other has none.
	task, other string
	// failedRun ran in task, failed, and was loaded when the server started.
	failedRun string
}

// failedRunIn saves a failed run. Closing the runtime waits for the save.
func failedRunIn(t *testing.T, cfg config.Config, store *session.Store, sessionID string) string {
	t.Helper()
	rt := agentruntime.NewRuntime(agentruntime.RuntimeOptions{
		CheckSession: agentruntimetest.AllowAllSessions(t),
		Enabled:      true, WorkspaceDir: cfg.WorkspaceDir, SessionStore: store,
		AgentRuntimePersistenceEnabled: true, AgentRuntimeRunsPersistenceEnabled: true,
		AgentRuntimePersistenceDir: cfg.AgentRuntimePersistenceDir,
		RunPrompt:                  func(context.Context, string, string) (string, error) { return "", errors.New("model failed") },
	})
	run, err := rt.Spawn(context.Background(), agentruntime.SpawnRequest{Prompt: "earlier", SessionID: sessionID, Agent: "default"})
	if err == nil {
		_, err = rt.Wait(context.Background(), run.ID)
	}
	if err == nil {
		err = rt.Close(context.Background())
	}
	if err != nil {
		t.Fatal(err)
	}
	return run.ID
}

func newRealServer(t *testing.T) *realServer {
	t.Helper()
	dir := t.TempDir()
	testutil.SetHome(t, dir)
	cfg, err := config.Load("")
	if err != nil {
		t.Fatal(err)
	}
	s := &realServer{root: filepath.Join(dir, "workspace"), client: &callingClient{}}
	cfg.WorkspaceDir = s.root
	cfg.AgentRuntimePersistenceDir = filepath.Join(s.root, "_shared", "agentruntime")
	cfg.APIAuthMode, cfg.APIAllowInsecureLocalAuth = "off", true
	cfg.AgentRuntimeEnabled, cfg.ToolsAgentRuntimeEnabled = true, true
	cfg.ChannelsWebhookEnabled = true
	// Never called: the router below stands in for it.
	cfg.LLMProviders = map[string]config.LLMProviderSettings{"p": {Kind: "anthropic", APIKey: "unused"}}
	cfg.LLMTiers = map[string]config.LLMTierBinding{}
	for _, tier := range []string{"heavy", "standard", "light"} {
		cfg.LLMTiers[tier] = config.LLMTierBinding{Provider: "p", Model: "m"}
	}
	cfg.LLMDefaultTier = "standard"
	logger := zerolog.Nop()
	base, err := buildBaseDeps(&options{}, cfg, time.Now, logger)
	if err != nil {
		t.Fatal(err)
	}
	s.store = base.sessionStore
	task, err := s.store.Create("a task")
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.store.Create("ordinary")
	if err != nil {
		t.Fatal(err)
	}
	s.task, s.other = task.ID, other.ID
	if err := focusStoreFor(s.store).Save(focuspipeline.New(task.ID, "goal", time.Now())); err != nil {
		t.Fatal(err)
	}
	cfg.AgentRuntimePersistenceEnabled, cfg.AgentRuntimeRunsPersistenceEnabled, cfg.AgentRuntimeRestoreOnStartup = true, true, true
	s.failedRun = failedRunIn(t, cfg, s.store, task.ID)
	base.cfg = cfg
	base.cfg.Embodiment = config.EmbodimentConfig{Enabled: true, Providers: []config.EmbodimentProviderConfig{{
		Name: "host", Enabled: true, Transport: "webhook", Capabilities: []string{"hearing"}, SessionID: task.ID,
	}}}
	// A kind bots can use: a bot's turn checks its engine (focus_bot_identity.go).
	s.router = &callingRouter{client: s.client, provider: "anthropic"}
	base.LLMReady, base.llmRouter = true, s.router
	base.runPromptWithTools = newAgentPromptRunnerWithToolsAndMemory(base.cfg, s.root, nil, base.llmRouter, base.usageTracker, 4, logger, memory.SemanticConfig{})
	if s.api, err = buildAPIMux(&options{APIAddr: "127.0.0.1:0"}, base, time.Now, logger, io.Discard); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		s.api.focusDriver.Close(ctx)
		if err := s.api.agentRuntime.Close(ctx); err != nil {
			t.Errorf("close: %v", err)
		}
		if s.api.workLedger != nil {
			_ = s.api.workLedger.Close()
		}
	})
	return s
}

func (s *realServer) post(path string, body any) *httptest.ResponseRecorder {
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(raw)))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "127.0.0.1:5000"
	rec := httptest.NewRecorder()
	s.api.server.Handler.ServeHTTP(rec, req)
	return rec
}

func (s *realServer) waitForRuns(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, run := range s.api.agentRuntime.List(0) {
		if _, err := s.api.agentRuntime.Wait(ctx, run.ID); err != nil {
			t.Fatal(err)
		}
	}
}

func (s *realServer) channelMessages(t *testing.T) int {
	t.Helper()
	messages, err := s.api.agentRuntime.MessageRead("host", 100)
	if err != nil {
		t.Fatal(err)
	}
	return len(messages)
}

func (s *realServer) modelCalls() int {
	s.client.mu.Lock()
	defer s.client.mu.Unlock()
	return len(s.client.prompts)
}

// This is the proof that the real server sets its check, and not one that
// allows every session: only the files decide what it refuses.
func TestRealServer_RefusesAgentRunsItCannotPlace(t *testing.T) {
	for _, b := range turnBreaks() {
		t.Run(b.name, func(t *testing.T) {
			s := newRealServer(t)
			restart := "/v1/agentruntime/runs/" + s.failedRun + "/restart"
			calls := s.modelCalls()

			fix := b.do(t, s.store, s.task)
			runs, before := len(s.api.agentRuntime.List(0)), filesUnder(t, s.root)
			wantTurnRefused(t, s.post("/v1/agentruntime/runs", map[string]any{"session_id": s.task, "message": "go"}), b.code)
			wantTurnRefused(t, s.post(restart, map[string]any{"confirm_unsafe_recovery": true}), b.code)
			wantUnchanged(t, s.root, before)

			// A sender may send a refused percept again and again, so it
			// leaves nothing, not even its channel message.
			percept := map[string]any{"x-embodiment": true, "modality": "audio", "owner": "owner", "summary": "hello"}
			for _, path := range []string{"/v1/embodiment/percept/host", "/v1/embodiment/percepts/host"} {
				for range 2 {
					wantTurnRefused(t, s.post(path, percept), b.code)
				}
			}
			wantUnchanged(t, s.root, before)
			if got := s.channelMessages(t); got != 0 {
				t.Fatalf("refused percepts saved %d messages", got)
			}

			// A webhook's job is to save its message, so it still does, once,
			// and says so. No run starts.
			sessions := filepath.Join(s.root, "sessions")
			before = filesUnder(t, sessions)
			for i := range 2 {
				rec := s.post("/v1/channels/webhook/inbound/host", percept)
				var saved agentruntime.ChannelMessage
				if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil || rec.Code != http.StatusOK || saved.ID == "" || saved.Text != "hello" {
					t.Fatalf("webhook = %d %s", rec.Code, rec.Body)
				}
				if got := s.channelMessages(t); got != i+1 {
					t.Fatalf("after %d webhooks, %d messages", i+1, got)
				}
			}
			wantUnchanged(t, sessions, before)
			if len(s.api.agentRuntime.List(0)) != runs || s.modelCalls() != calls {
				t.Fatalf("runs %d→%d, model calls %d→%d", runs, len(s.api.agentRuntime.List(0)), calls, s.modelCalls())
			}

			// With the folder readable, a session with no pipeline still runs.
			if b.code == focusPipelineUnreadable {
				if rec := s.post("/v1/agentruntime/runs", map[string]any{"session_id": s.other, "message": "go"}); rec.Code != http.StatusAccepted {
					t.Fatalf("an ordinary session = %d %s", rec.Code, rec.Body)
				}
			} else {
				wantTurnRefused(t, s.post("/v1/agentruntime/runs", map[string]any{"session_id": s.other, "message": "go"}), b.code)
			}

			fix()
			for path, body := range map[string]any{
				"/v1/agentruntime/runs": map[string]any{"session_id": s.task, "message": "go"},
				restart:                 map[string]any{"confirm_unsafe_recovery": true},
			} {
				if rec := s.post(path, body); rec.Code != http.StatusAccepted {
					t.Fatalf("%s once fixed = %d %s", path, rec.Code, rec.Body)
				}
			}
			rec := s.post("/v1/embodiment/percept/host", percept)
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"triggered":true`) {
				t.Fatalf("the percept sent again = %d %s", rec.Code, rec.Body)
			}
			if got := s.channelMessages(t); got != 3 {
				t.Fatalf("the percept sent again left %d messages, want one more", got)
			}
			s.waitForRuns(t)
		})
	}
}

// Only a refusal saves nothing. Any other failure is answered as before.
func TestRealServer_FailedPerceptStillSavesItsMessage(t *testing.T) {
	s := newRealServer(t)
	rec := s.post("/v1/embodiment/percept/host", map[string]any{
		"x-embodiment": true, "modality": "audio", "owner": "owner", "summary": "hello", "session_id": "missing",
	})
	if rec.Code != http.StatusBadRequest || s.channelMessages(t) != 1 || s.modelCalls() != 0 {
		t.Fatalf("answer = %d %s, %d messages, %d model calls", rec.Code, rec.Body, s.channelMessages(t), s.modelCalls())
	}
}

// failingIngress is a body whose percepts all fail with err.
type failingIngress struct{ err error }

func (failingIngress) KnownProvider(string) bool { return true }
func (f failingIngress) IngestPayload(context.Context, string, map[string]any) (embodiment.IngestResult, error) {
	return embodiment.IngestResult{}, f.err
}

func TestWebhook_LogsARefusalAndStillAnswers200(t *testing.T) {
	var log bytes.Buffer
	h := newChannelsAPIHandlerFull(newTestAgentRuntime(t), nil, nil, "pairing", false, failingIngress{errFocusPipelineUnreadable}, zerolog.New(&log))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/channels/webhook/inbound/host",
		strings.NewReader(`{"x-embodiment":true,"modality":"audio","summary":"hello"}`)))
	if rec.Code != http.StatusOK || !strings.Contains(log.String(), `"level":"warn"`) || !strings.Contains(log.String(), errFocusPipelineUnreadable.text) {
		t.Fatalf("answer = %d %s, log %s", rec.Code, rec.Body, log.String())
	}
}

// A cron turn in another session may name this one: the refused tool call
// is an error the turn reads, like any agent run that cannot start, and the
// job ends as it did. A cron turn in this session does not start at all
// (TestRealServer_CronJobsThatCannotStartAreKept).
func TestRealServer_CronTurnCannotStartARefusedAgentRun(t *testing.T) {
	for _, tool := range []struct {
		name string
		args map[string]any
	}{
		{"session", map[string]any{"action": "spawn", "message": "child"}},
		{"session", map[string]any{"action": "send", "message": "child"}},
		{"subagents_run", map[string]any{"tasks": []map[string]any{{"prompt": "child"}}}},
		{"subagents_orchestrate", map[string]any{"steps": []map[string]any{{"mode": "sequential", "tasks": []map[string]any{{"id": "a", "prompt": "child"}}}}}},
	} {
		for _, tc := range []struct{ name, jobIn, target string }{
			{"the target", "other", "task"},
			{"ordinary", "other", ""},
		} {
			if tc.target != "" && tool.name != "session" {
				continue // Only these name a session.
			}
			action, _ := tool.args["action"].(string)
			t.Run(tool.name+" "+action+", "+tc.name, func(t *testing.T) {
				s := newRealServer(t)
				ids := map[string]string{"task": s.task, "other": s.other}
				args := map[string]any{}
				for k, v := range tool.args {
					args[k] = v
				}
				if tc.target != "" {
					args["session_id"] = ids[tc.target]
				}
				raw, _ := json.Marshal(args)
				s.client.call = llm.ToolCall{ID: "call_1", Name: tool.name, Arguments: string(raw)}
				rec := s.post("/v1/cron/jobs", map[string]any{
					"name": "job", "prompt": "use the tool", "schedule": "every:1h", "session_id": ids[tc.jobIn],
				})
				var job struct {
					ID string `json:"id"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &job); err != nil || job.ID == "" {
					t.Fatalf("create job = %d %s", rec.Code, rec.Body)
				}
				breakPipelineFile(t, s.store, s.task, `{"goal":"`+secretInPipeline)
				sessionsBefore, err := s.store.ListAll()
				if err != nil {
					t.Fatal(err)
				}

				rec = s.post("/v1/cron/jobs/"+job.ID+"/run", nil)
				if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "done") {
					t.Fatalf("run job = %d %s", rec.Code, rec.Body)
				}
				s.waitForRuns(t)
				if len(s.client.results) != 1 {
					t.Fatalf("tool results = %q", s.client.results)
				}
				result := s.client.results[0]
				if tc.name == "ordinary" {
					// Its scheduler, which starts later, would make the run.
					if tool.name == "subagents_orchestrate" {
						if !strings.Contains(result, `"durable":true`) {
							t.Fatalf("result = %s", result)
						}
						return
					}
					if len(s.api.agentRuntime.List(0)) != 2 || s.modelCalls() != 1 || strings.Contains(result, errFocusPipelineUnreadable.text) {
						t.Fatalf("runs %d, model calls %d, result %s", len(s.api.agentRuntime.List(0)), s.modelCalls(), result)
					}
					return
				}
				if !strings.Contains(result, errFocusPipelineUnreadable.text) || strings.Contains(result, secretInPipeline) {
					t.Errorf("tool result = %s", result)
				}
				sessionsAfter, err := s.store.ListAll()
				if err != nil || len(sessionsAfter) != len(sessionsBefore) || len(s.api.agentRuntime.List(0)) != 1 || s.modelCalls() != 0 {
					t.Errorf("sessions %d→%d (%v), runs %d, model calls %d", len(sessionsBefore), len(sessionsAfter), err, len(s.api.agentRuntime.List(0)), s.modelCalls())
				}
				works, err := s.api.workLedger.ListWorks(context.Background(), workstore.ListWorksFilter{WorkspaceID: defaultWorkspaceID, Scheduled: true})
				if err != nil || len(works) != 0 {
					t.Errorf("work was submitted: %v, %v", works, err)
				}
				if strings.Contains(transcriptOf(t, s.store, s.task), "child") {
					t.Errorf("the run's prompt was saved: %s", transcriptOf(t, s.store, s.task))
				}
				getJob := httptest.NewRequest(http.MethodGet, "/v1/cron/jobs/"+job.ID, nil)
				getJob.RemoteAddr = "127.0.0.1:5000"
				got := httptest.NewRecorder()
				s.api.server.Handler.ServeHTTP(got, getJob)
				if got.Code != http.StatusOK || strings.Contains(got.Body.String(), "last_run_error") {
					t.Errorf("the job after = %d %s", got.Code, got.Body)
				}
			})
		}
	}
}

func transcriptOf(t *testing.T, store *session.Store, id string) string {
	t.Helper()
	messages, err := session.ReadMessages(store.TranscriptPath(id))
	if err != nil {
		return ""
	}
	raw, _ := json.Marshal(messages)
	return string(raw)
}

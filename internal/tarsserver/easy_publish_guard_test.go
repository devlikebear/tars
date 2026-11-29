package tarsserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/agentruntime"
	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/easyproject"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/llm"
	"github.com/devlikebear/tars/internal/memory"
	"github.com/devlikebear/tars/internal/pulse"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/devlikebear/tars/internal/session"
	"github.com/devlikebear/tars/internal/sessionoverride"
	"github.com/devlikebear/tars/internal/usage"
	"github.com/rs/zerolog"
)

// publishGuardFixture is a workspace with one project whose record and
// pipelines were written before publishing existed: a first pipeline, which
// the record no longer names, and one change.
type publishGuardFixture struct {
	root, folder         string
	store                *session.Store
	first, change, other string
}

func newPublishGuardFixture(t *testing.T) *publishGuardFixture {
	t.Helper()
	tmp, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &publishGuardFixture{root: filepath.Join(tmp, "workspace"), folder: filepath.Join(tmp, "TARS Projects", "book-club")}
	if err := memory.EnsureWorkspace(f.root); err != nil {
		t.Fatal(err)
	}
	t.Setenv(easyproject.BaseDirEnv, filepath.Dir(f.folder))
	f.store = session.NewStore(f.root)
	f.first, f.change = f.session(t, f.folder), f.session(t, f.folder)
	f.other = f.session(t, filepath.Join(tmp, "elsewhere"))
	old := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	raw := `{"projects":[{"id":"0123456789abcdef","name":"Book club","idea":"Book club","folder":"` + f.folder +
		`","status":"ready","session_id":"` + f.change + `","changes":[{"request":"Green","session_id":"` + f.change +
		`","at":"` + old.Format(time.RFC3339) + `"}],"created_at":"` + old.Format(time.RFC3339) + `","updated_at":"` + old.Format(time.RFC3339) + `"}]}`
	f.writeProjects(t, raw)
	return f
}

func (f *publishGuardFixture) writeProjects(t *testing.T, raw string) {
	t.Helper()
	path := filepath.Join(f.root, filepath.FromSlash(easyproject.StoreFile))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (f *publishGuardFixture) session(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	sess, err := f.store.Create("s")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.store.SetWorkDirs(sess.ID, []string{dir}, dir); err != nil {
		t.Fatal(err)
	}
	return sess.ID
}

func (f *publishGuardFixture) client() *mockLLMClient {
	return &mockLLMClient{response: llm.ChatResponse{Message: llm.ChatMessage{Role: "assistant", Content: "ok"}}, disableDelta: true}
}

func lastDeny(t *testing.T, c *mockLLMClient) []string {
	t.Helper()
	if len(c.seenDeny) == 0 {
		t.Fatal("no llm call")
	}
	return c.seenDeny[len(c.seenDeny)-1]
}

func TestEasyPublishDenyChoosesTheRun(t *testing.T) {
	f := newPublishGuardFixture(t)
	rules := easyproject.PublishDenyRules()
	guard := func(dir string, ids ...string) []string {
		return easyPublishDeny(nil, f.store, zerolog.Nop(), dir, ids...)
	}

	// The hidden sessions beside a pipeline (Q&A, the second opinion) are
	// pointed at the same folder, and a worktree session was made from it.
	isolated := f.session(t, filepath.Join(f.root, "wt"))
	if err := f.store.SetWorktree(isolated, &session.SessionWorktree{
		Dir: filepath.Join(f.root, "wt"), SourceDir: f.folder, RepoRoot: f.folder,
	}); err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string][]string{
		"the first pipeline":         guard("", f.first),
		"a change":                   guard("", f.change),
		"a hidden session beside it": guard("", f.session(t, f.folder)),
		"a worktree of the project":  guard("", isolated),
		"a run in the folder":        guard(filepath.Join(f.folder, "worker")),
		"a subagent of the change":   guard(f.root, "gone", f.change),
	} {
		if !reflect.DeepEqual(got, rules) {
			t.Errorf("%s: %d rules, want %d", name, len(got), len(rules))
		}
	}
	for name, got := range map[string][]string{
		"another session":    guard("", f.other),
		"no session":         guard("", ""),
		"a run in workspace": guard(f.root, "gone"),
	} {
		if got != nil {
			t.Errorf("%s got rules: %v", name, got)
		}
	}
	if got := easyPublishDeny([]string{"WebFetch"}, f.store, zerolog.Nop(), "", f.other); !reflect.DeepEqual(got, []string{"WebFetch"}) {
		t.Errorf("another session's own rules changed: %v", got)
	}
	if got := easyPublishDeny([]string{"WebFetch"}, nil, zerolog.Nop(), f.folder); !reflect.DeepEqual(got, []string{"WebFetch"}) {
		t.Errorf("without a store: %v", got)
	}

	// Losing the record must not lift the rules, nor add them elsewhere.
	f.writeProjects(t, "{")
	if got := guard("", f.first); !reflect.DeepEqual(got, rules) {
		t.Errorf("unreadable list: %d rules for a session in the projects folder", len(got))
	}
	if got := guard("", f.other); got != nil {
		t.Errorf("unreadable list: another session got rules")
	}
	f.writeProjects(t, `{"projects":[]}`)
	if got := guard("", f.first); got != nil {
		t.Errorf("no projects: %v", got)
	}
}

// A person's own chat message and a focus turn run the same turn code. The
// project's .tars rules stay beside the server's, and another session keeps
// exactly its own.
func TestChatTurnsCarryThePublishGuard(t *testing.T) {
	f := newPublishGuardFixture(t)
	own := []string{"Bash(rm:*)", "WebFetch"}
	other, err := f.store.Get(f.other)
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{f.folder, other.CurrentDir} {
		if err := os.MkdirAll(filepath.Join(dir, ".tars"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".tars", "settings.json"),
			[]byte(`{"claude_code_cli_permission_deny":["Bash(rm:*)","WebFetch"]}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	client := f.client()
	tooling := defaultChatToolingOptions()
	tooling.OverrideService = sessionoverride.NewService(f.store)
	handler := newChatAPIHandlerWithRuntimeConfig(f.root, f.store, client, nil, zerolog.Nop(), 2, nil, "", tooling)
	send := func(id string) []string {
		t.Helper()
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/chat",
			strings.NewReader(`{"session_id":"`+id+`","message":"put it online"}`)))
		if rec.Code != http.StatusOK {
			t.Fatalf("chat = %d %s", rec.Code, rec.Body.String())
		}
		return lastDeny(t, client)
	}

	want := append(slices.Clone(own), easyproject.PublishDenyRules()...)
	// Goal mode runs its turns in the auto permission mode.
	if err := f.store.SetPermissionMode(f.change, chatPermissionModeAuto); err != nil {
		t.Fatal(err)
	}
	for name, id := range map[string]string{"first pipeline": f.first, "change": f.change} {
		if got := send(id); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %d rules, want %d", name, len(got), len(want))
		}
	}
	if got := send(f.other); !reflect.DeepEqual(got, own) {
		t.Errorf("another session = %v, want %v", got, own)
	}
}

// The other places that run the agent loop.
func TestUnattendedRunsCarryThePublishGuard(t *testing.T) {
	f := newPublishGuardFixture(t)
	rules := easyproject.PublishDenyRules()
	check := func(name string, run func(id string) []string) {
		t.Helper()
		if got := run(f.change); !reflect.DeepEqual(got, rules) {
			t.Errorf("%s on a project: %d rules, want %d", name, len(got), len(rules))
		}
		if got := run(f.other); got != nil {
			t.Errorf("%s elsewhere got rules: %v", name, got)
		}
	}
	client := f.client()
	deps := chatHandlerDeps{
		workspaceDir: f.root, store: f.store, client: client, logger: zerolog.Nop(), maxIters: 1,
		tooling: defaultChatToolingOptions(),
	}

	check("cron", func(id string) []string {
		runner := newCronPromptRunnerWithSessionContext(nil, deps)
		ctx := withCronExecutionContext(context.Background(), cronExecutionContext{SessionID: id})
		if _, err := runner(ctx, "cron:nightly", "tidy up", nil, "", nil); err != nil {
			t.Fatal(err)
		}
		return lastDeny(t, client)
	})
	check("pulse auto-resume", func(id string) []string {
		c := &sessionAutoResumeController{workspaceDir: f.root, store: f.store, chatDeps: deps, logger: zerolog.Nop()}
		if _, err := c.runAutoResumeTurn(context.Background(), pulse.StalledChatCandidate{SessionID: id}, "go on"); err != nil {
			t.Fatal(err)
		}
		return lastDeny(t, client)
	})
	check("telegram", func(id string) []string {
		h := newTelegramInboundHandler(f.root, f.store, client, nil, nil, nil, "open", zerolog.Nop())
		h.sessionScope, h.mainSessionID = "main", id
		if _, got, err := h.processMessage(context.Background(), 1, "a", "1", "", "go on"); err != nil || got != id {
			t.Fatalf("telegram ran in %q: %v", got, err)
		}
		return lastDeny(t, client)
	})
	subagent := newAgentPromptRunnerWithTools(config.Config{}, f.root, client, nil, 2, zerolog.Nop())
	runSubagent := func(ctx context.Context) []string {
		if _, err := subagent(ctx, "agent:helper", "help", nil, "", nil); err != nil {
			t.Fatal(err)
		}
		return lastDeny(t, client)
	}
	check("subagent of the session", func(id string) []string {
		return runSubagent(agentruntime.WithParentSession(context.Background(), id))
	})
	check("agent run in the session", func(id string) []string {
		return runSubagent(usage.WithCallMeta(context.Background(), usage.CallMeta{SessionID: id}))
	})
	if got := runSubagent(agentruntime.WithExecutionRoot(context.Background(), f.folder)); !reflect.DeepEqual(got, rules) {
		t.Errorf("subagent in the project folder: %d rules", len(got))
	}
}

// The record names a pipeline's session only after the pipeline's first
// turn has been sent, for the first version and for a change; the folder
// covers that turn.
func TestPublishGuardCoversTheFirstTurnOfAProjectAndAChange(t *testing.T) {
	easyFixture(t)
	f := newWorktreeFixture(t)
	d, turns := createFocusDriver(t, f.store, focusPlanReply)
	var seen, unguarded atomic.Int32
	turns.reply = func(int, string) string {
		list, err := f.store.ListAll()
		if err != nil {
			t.Error(err)
		}
		for _, sess := range list {
			if _, ok, _ := focusStoreFor(f.store).Get(sess.ID); !ok {
				continue
			}
			seen.Add(1)
			if easyPublishDeny(nil, f.store, zerolog.Nop(), "", sess.ID) == nil {
				unguarded.Add(1)
			}
		}
		return focusPlanReply
	}
	h := newFocusPipelineHandler(f.store, f.c, d, zerolog.Nop())
	rec := focusRequestAs(t, h, http.MethodPost, "/v1/easy/projects", `{"idea":"A sign-up page"}`, serverauth.RoleUser)
	var resp easyProjectResp
	decodeInto(t, rec, &resp)
	var p easyproject.Project
	waitFor(t, "the project to be ready", func() bool {
		p = getEasyProject(t, h, resp.Project.ID)
		return p.Status == easyproject.StatusReady
	})
	first := p.SessionID
	waitFor(t, "the plan gate", func() bool { return pipelineOf(t, f.store, first).OpenGate == focuspipeline.GatePlan })
	waitDriverIdle(t, d, first)
	finishPipeline(t, f.store, first)

	rec = focusRequestAs(t, h, http.MethodPost, "/v1/easy/projects/"+p.ID+"/changes", `{"request":"Make the button green"}`, serverauth.RoleUser)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("change = %d %s", rec.Code, rec.Body.String())
	}
	decodeInto(t, rec, &resp)
	next := resp.Project.SessionID
	waitFor(t, "the change's plan gate", func() bool { return pipelineOf(t, f.store, next).OpenGate == focuspipeline.GatePlan })
	waitDriverIdle(t, d, next)
	// One pipeline during the first turn, two during the change's.
	if seen.Load() < 3 || unguarded.Load() != 0 {
		t.Fatalf("%d pipeline sessions seen during turns, %d without the guard", seen.Load(), unguarded.Load())
	}
}

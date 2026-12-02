package tarsserver

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/agentruntime"
	"github.com/devlikebear/tars/internal/agentruntime/agentruntimetest"
	"github.com/devlikebear/tars/internal/bots"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/session"
	"github.com/devlikebear/tars/internal/tool"
	"github.com/rs/zerolog"
)

const botGoalMarker = "BOT-WROTE-THIS-GOAL-41c2"

// withTestBots makes p a pipeline with bots: its plan stage names one.
func withTestBots(t *testing.T, p focuspipeline.Pipeline) focuspipeline.Pipeline {
	t.Helper()
	for i := range p.Stages {
		if p.Stages[i].ID == focuspipeline.StagePlan {
			p.Stages[i].Bot = "planner"
		}
	}
	p, err := focuspipeline.WithDefaultBots(p)
	if err != nil {
		t.Fatal(err)
	}
	var records []bots.Record
	for _, id := range p.BotIDs() {
		records = append(records, bots.Record{ID: id, Name: id, Role: "a role", Tier: "light"})
	}
	if p, err = focuspipeline.WithBots(p, records); err != nil {
		t.Fatal(err)
	}
	if !p.HasBots() {
		t.Fatal("not a bot pipeline")
	}
	return p
}

// The changes that would copy, compact or rewrite a bot pipeline's own
// session are refused before they do anything; so are they while its file
// cannot be read, and when the file is gone but a private session it owns
// is not. An ordinary pipeline's session is unchanged.
func TestRealServer_ABotPipelineSessionRefusesForkCompactionAndTaskChanges(t *testing.T) {
	s := newRealServer(t)
	// A plain pipeline never becomes one with bots: start afresh.
	if err := os.Remove(pipelinePath(s.store, s.task)); err != nil {
		t.Fatal(err)
	}
	saveFocus(t, s.store, withTestBots(t, focuspipeline.New(s.task, botGoalMarker, time.Now())))
	if err := session.AppendMessage(s.store.TranscriptPath(s.task), session.Message{ID: "m1", Role: "user", Content: "hi", Timestamp: time.Now()}); err != nil {
		t.Fatal(err)
	}
	changes := func(id string) []struct {
		path string
		body any
	} {
		admin := "/v1/admin/sessions/" + id
		return []struct {
			path string
			body any
		}{
			{admin + "/fork", map[string]any{"message_id": "m1"}},
			{admin + "/compact", map[string]any{}},
			{admin + "/tasks", map[string]any{"action": "plan_set", "goal": "x"}},
			{"/v1/compact", map[string]any{"session_id": id}},
		}
	}
	refused := func(code string) {
		t.Helper()
		before := filesUnder(t, s.root)
		for _, c := range changes(s.task) {
			rec := s.post(c.path, c.body)
			var body map[string]string
			if json.Unmarshal(rec.Body.Bytes(), &body) != nil || body["code"] != code {
				t.Errorf("%s = %d %s, want %s", c.path, rec.Code, rec.Body, code)
			}
		}
		wantUnchanged(t, s.root, before)
	}
	refused("bot_pipeline_session")

	// Reading its tasks is not a change.
	get := httptest.NewRequest("GET", "/v1/admin/sessions/"+s.task+"/tasks", nil)
	get.RemoteAddr = "127.0.0.1:5000"
	rec := httptest.NewRecorder()
	s.api.server.Handler.ServeHTTP(rec, get)
	if rec.Code != 200 {
		t.Fatalf("read its tasks = %d %s", rec.Code, rec.Body)
	}
	// Task checks are not changes to the tasks.
	if rec := s.post("/v1/admin/sessions/"+s.task+"/tasks/verify", map[string]any{}); strings.Contains(rec.Body.String(), "bot_pipeline_session") {
		t.Fatalf("task checks = %d %s", rec.Code, rec.Body)
	}

	fix := breakPipelineFile(t, s.store, s.task, `{"goal":"`+secretInPipeline)
	refused(focusPipelineUnreadable)
	fix()

	// The file is gone, but the session still owns its team.
	privateOf(t, s.store, s.task)
	if err := os.Remove(pipelinePath(s.store, s.task)); err != nil {
		t.Fatal(err)
	}
	refused("bot_pipeline_session")

	// An ordinary session still forks, compacts and changes its tasks.
	for _, c := range changes(s.other) {
		if rec := s.post(c.path, c.body); strings.Contains(rec.Body.String(), "bot_pipeline_session") || rec.Code >= 500 {
			t.Errorf("an ordinary %s = %d %s", c.path, rec.Code, rec.Body)
		}
	}
}

// A turn in a bot pipeline's own session still reads memory, but writes
// none: no daily log, "remember", experience or task note.
func TestABotPipelineSessionWritesNoMemory(t *testing.T) {
	root := t.TempDir()
	store := session.NewStore(root)
	p, _ := store.Create("a task")
	saveFocus(t, store, withTestBots(t, focuspipeline.New(p.ID, "goal", time.Now())))
	if err := os.WriteFile(filepath.Join(root, "MEMORY.md"), []byte("# Memory\n- the deploy password rotates weekly RECALL-91\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, client, _ := privateTurn(t, root, store, p.ID, "remember that "+memoryMarker+" is the deploy password")
	if found := filesWith(t, root, memoryMarker, func(rel string) bool { return strings.HasPrefix(rel, "sessions/"+p.ID+".") }); len(found) > 0 {
		t.Fatalf("the turn's text is in %v", found)
	}
	if !strings.Contains(seenText(client), "RECALL-91") {
		t.Fatal("a bot pipeline's own session lost its recall")
	}
}

// The tasks tool and the subagent task copy note a replaced plan in
// MEMORY.md, except for a private session or a bot pipeline's own.
func TestTaskPlanNoteOnlyForOrdinarySessions(t *testing.T) {
	root := t.TempDir()
	store := session.NewStore(root)
	plain, _ := store.Create("plain")
	bot, _ := store.Create("bot")
	saveFocus(t, store, withTestBots(t, focuspipeline.New(bot.ID, "goal", time.Now())))
	deps := chatHandlerDeps{workspaceDir: root, store: store, logger: zerolog.Nop(), tooling: chatToolingOptions{}}
	note := func(id string) bool {
		t.Helper()
		registry := buildChatToolRegistry(store, defaultWorkspaceID, id, root, tool.NewPathPolicy(root, nil, ""), nil, deps)
		tasks, ok := registry.Get("tasks")
		if !ok {
			t.Fatal("no tasks tool")
		}
		for _, goal := range []string{"first " + memoryMarker, "second"} {
			raw, _ := json.Marshal(map[string]any{"action": "plan_set", "goal": goal})
			if _, err := tasks.Execute(context.Background(), raw); err != nil {
				t.Fatal(err)
			}
		}
		raw, _ := os.ReadFile(filepath.Join(root, "MEMORY.md"))
		return strings.Contains(string(raw), id)
	}
	if note(bot.ID) {
		t.Fatal("a bot pipeline's plan was noted in MEMORY.md")
	}
	if !note(plain.ID) {
		t.Fatal("an ordinary plan was not noted: this test cannot see a note")
	}
}

// Messages to other sessions and the release list never carry a bot
// pipeline's goal, which its bots can edit; an ordinary pipeline's is
// unchanged.
func TestABotPipelineGoalStaysOutOfOtherSessions(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	before := now.Add(-30 * time.Hour)
	sessions := []session.Session{{ID: "bot", Title: "Bot task"}, {ID: "untitled"}, {ID: "plain", Title: "Plain task"}}
	bot := withTestBots(t, focuspipeline.New("bot", botGoalMarker, before))
	untitled := withTestBots(t, focuspipeline.New("untitled", botGoalMarker, before))
	plain := focuspipeline.New("plain", "plain goal", before)
	for _, p := range []*focuspipeline.Pipeline{&bot, &untitled, &plain} {
		p.UpdatedAt = before
	}
	all := []focuspipeline.Pipeline{bot, untitled, plain}

	follow := followUpSubject(now, time.UTC, sessions, all)
	raw, _ := json.Marshal(follow)
	if strings.Contains(string(raw), botGoalMarker) || !strings.Contains(string(raw), "Bot task") ||
		!strings.Contains(string(raw), botPipelineLabel) || !strings.Contains(string(raw), "plain goal") {
		t.Fatalf("follow-up = %s", raw)
	}
	raw, _ = json.Marshal(openWork([]session.Session{{ID: "untitled"}, {ID: "bot", Title: "Bot task"}}, all))
	if strings.Contains(string(raw), botGoalMarker) || !strings.Contains(string(raw), botPipelineLabel) {
		t.Fatalf("open work = %s", raw)
	}
	done := withTestBots(t, focuspipeline.New("untitled", botGoalMarker, now))
	finished := now.Add(-time.Hour)
	done.FinishedAt = &finished
	raw, _ = json.Marshal(recapFacts(now, []session.Session{{ID: "untitled"}}, []focuspipeline.Pipeline{done}, nil))
	if strings.Contains(string(raw), botGoalMarker) || !strings.Contains(string(raw), botPipelineLabel) {
		t.Fatalf("recap = %s", raw)
	}
}

// The release list leaves a bot pipeline's goal empty: the console puts it
// in a new pipeline's first turn.
func TestReleaseListLeavesABotPipelineGoalOut(t *testing.T) {
	f := newWorktreeFixture(t)
	later := time.Date(2026, 2, 2, 0, 0, 0, 0, time.UTC)
	bot := f.session(t, "bot")
	p := withTestBots(t, finishedPipeline(bot.ID, later))
	p.Goal = botGoalMarker
	saveFocus(t, f.store, p)
	plain := f.session(t, "plain")
	saveFocus(t, f.store, finishedPipeline(plain.ID, later))
	out := releaseTrainOf(t, f.store)
	raw, _ := json.Marshal(out)
	if strings.Contains(string(raw), botGoalMarker) || !strings.Contains(string(raw), "goal of "+plain.ID) {
		t.Fatalf("release list = %s", raw)
	}
}

// Harness proposals and verify promotion never read a bot pipeline's cards,
// also when a restart resumes them, and a task with bots cannot ask for
// them.
func TestHarnessAndPromotionLeaveBotPipelinesAlone(t *testing.T) {
	d := &focusDriver{}
	p := withTestBots(t, focuspipeline.New("bot", "goal", time.Now()))
	if outcome, _, details := d.proposeHarness(context.Background(), p, zerolog.Nop()); outcome != focuspipeline.HarnessUnavailable || details["reason"] != "bot_pipeline" {
		t.Fatalf("harness = %s %v", outcome, details)
	}
	if outcome, _, details := d.proposePromotion(context.Background(), p, zerolog.Nop()); outcome != focuspipeline.PromotionUnavailable || details["reason"] != "bot_pipeline" {
		t.Fatalf("promotion = %s %v", outcome, details)
	}
	plain := focuspipeline.New("plain", "goal", time.Now())
	if outcome, _, details := d.proposeHarness(context.Background(), plain, zerolog.Nop()); details["reason"] == "bot_pipeline" {
		t.Fatalf("an ordinary pipeline = %s %v", outcome, details)
	}
}

// A subagent flow started in a bot pipeline's own session replaces its
// plan with a copy of the flow, and notes nothing in MEMORY.md.
func TestASubagentTaskCopyInABotPipelineNotesNothing(t *testing.T) {
	for _, bots := range []bool{true, false} {
		root := t.TempDir()
		store := session.NewStore(root)
		owner, _ := store.Create("a task")
		if bots {
			saveFocus(t, store, withTestBots(t, focuspipeline.New(owner.ID, "goal", time.Now())))
		}
		if err := store.SaveTasks(owner.ID, session.SessionTasks{
			Plan:  &session.Plan{Goal: "earlier " + memoryMarker, Status: session.PlanStatusExecuting},
			Tasks: []session.Task{{ID: "t1", Title: "a task", Status: "pending"}},
		}); err != nil {
			t.Fatal(err)
		}
		explorer, err := agentruntime.NewPromptExecutorWithOptions(agentruntime.PromptExecutorOptions{
			Name: "explorer", PolicyMode: "allowlist", ToolsAllow: []string{"read_file"},
			RunPrompt: func(context.Context, string, string, []string, string, *agentruntime.ProviderOverride) (string, error) {
				return "done", nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		rt := agentruntime.NewRuntime(agentruntime.RuntimeOptions{
			CheckSession: agentruntimetest.AllowAllSessions(t), Enabled: true, WorkspaceDir: root, SessionStore: store,
			Executors: []agentruntime.AgentExecutor{explorer}, DefaultAgent: "explorer",
		})
		t.Cleanup(func() { _ = rt.Close(context.Background()) })
		deps := chatHandlerDeps{workspaceDir: root, store: store, logger: zerolog.Nop(), tooling: chatToolingOptions{AgentRuntime: rt}}
		registry := buildChatToolRegistry(store, defaultWorkspaceID, owner.ID, root, tool.NewPathPolicy(root, nil, ""), nil, deps)
		orchestrate, ok := registry.Get("subagents_orchestrate")
		if !ok {
			t.Fatal("no subagents_orchestrate tool")
		}
		raw, _ := json.Marshal(map[string]any{"steps": []map[string]any{{"mode": "sequential", "tasks": []map[string]any{{"id": "a", "prompt": "child"}}}}})
		result, err := orchestrate.Execute(context.Background(), raw)
		if err != nil || result.IsError {
			t.Fatalf("orchestrate = %s, %v", result.Text(), err)
		}
		if tasks, _ := store.GetTasks(owner.ID); tasks.Plan == nil || strings.Contains(tasks.Plan.Goal, memoryMarker) {
			t.Fatalf("bots %v: the plan was not replaced: %+v", bots, tasks.Plan)
		}
		memoryFile, _ := os.ReadFile(filepath.Join(root, "MEMORY.md"))
		if noted := strings.Contains(string(memoryFile), memoryMarker); noted == bots {
			t.Fatalf("bots %v: noted %v\n%s", bots, noted, memoryFile)
		}
	}
}

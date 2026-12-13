package tarsserver

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/llmengine"
	"github.com/devlikebear/tars/internal/session"
	"github.com/devlikebear/tars/pkg/llm"
	"github.com/rs/zerolog"
)

// handoffDesk is a desk over one pipeline at the plan gate, on claude:opus.
func handoffDesk(t *testing.T) (*focusDriver, *focusDesk, *worktreeFixture, string) {
	t.Helper()
	f := newWorktreeFixture(t)
	d, h := taskEngineDriver(t, f, focusEngineDefaults{})
	d.engines = newFocusEngineSetup(engineTestConfig())
	sess := f.session(t, "a task")
	p, _, err := focuspipeline.Apply(focuspipeline.New(sess.ID, "goal", time.Now()), focuspipeline.Event{
		Kind: focuspipeline.EventTurnCompleted, Turn: 1,
		Blocks: focuspipeline.Blocks{Plan: &focuspipeline.Plan{Goal: "g", Tasks: []focuspipeline.PlanTask{{Title: "t", Done: "d"}}, Stages: []focuspipeline.StageID{focuspipeline.StagePlan, focuspipeline.StageBuild}, Verify: []string{"go test ./..."}}},
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	p.Engine = focuspipeline.NewEngineChoice("claude:opus", focuspipeline.EngineSourceTask, time.Now())
	if err := focusStoreFor(f.store).Save(p); err != nil {
		t.Fatal(err)
	}
	return d, newFocusDesk(t, h), f, sess.ID
}

func reserveBody(id, to string, gen int, consent bool) map[string]any {
	return map[string]any{"request_id": id, "to": to, "expect_gen": gen, "consent": consent}
}

func TestFocusEngineReserveRoute(t *testing.T) {
	_, desk, f, id := handoffDesk(t)
	path := "/v1/focus/pipelines/" + id + "/engine"

	// Another company's engine: say who gets what, first.
	code, out, text := desk.send(t, http.MethodPost, path, reserveBody("w1", "codex:gpt-5.5", 0, false), nil)
	if code != http.StatusConflict || out["code"] != "consent_required" || out["to_vendor"] != "openai" || out["from_vendor"] != "anthropic" || !strings.Contains(text, "approved_plan") {
		t.Fatalf("consent: %d %s", code, text)
	}
	if pipelineOf(t, f.store, id).EngineReservation != nil {
		t.Fatal("reserved without consent")
	}
	code, _, text = desk.send(t, http.MethodPost, path, reserveBody("w1", "codex:gpt-5.5", 0, true), nil)
	if code != http.StatusAccepted {
		t.Fatalf("reserve: %d %s", code, text)
	}
	if r := pipelineOf(t, f.store, id).EngineReservation; r == nil || r.RequestID != "w1" || r.To != "codex:gpt-5.5" || !r.Pending() {
		t.Fatalf("reservation = %+v", r)
	}
	// The same request from the same window again.
	if code, _, text := desk.send(t, http.MethodPost, path, reserveBody("w1", "codex:gpt-5.5", 0, true), nil); code != http.StatusOK {
		t.Fatalf("same request: %d %s", code, text)
	}
	for _, tc := range []struct {
		name string
		body map[string]any
		want int
		code string
	}{
		{"other content, same id", reserveBody("w1", "claude:sonnet", 0, true), http.StatusConflict, "conflict"},
		{"a second window", reserveBody("w2", "claude:sonnet", 0, true), http.StatusConflict, "busy"},
		{"an old generation", reserveBody("w3", "claude:sonnet", 1, true), http.StatusConflict, "stale"},
	} {
		code, out, text := desk.send(t, http.MethodPost, path, tc.body, nil)
		if code != tc.want || out["code"] != tc.code || out["pipeline"] == nil {
			t.Fatalf("%s: %d %s", tc.name, code, text)
		}
	}
	// Same company: no consent asked. Unknown and unverified engines are refused.
	if code, _, text := desk.send(t, http.MethodPost, path, reserveBody("w4", "nope:x", 0, true), nil); code != http.StatusBadRequest {
		t.Fatalf("unknown: %d %s", code, text)
	}
	if code, _, text := desk.send(t, http.MethodPost, path, reserveBody("w4", "agy:gemini-3", 0, true), nil); code != http.StatusConflict {
		t.Fatalf("unverified: %d %s", code, text)
	}
	if code, _, _ := desk.send(t, http.MethodPost, path, reserveBody("w4", "claude:sonnet", 0, true), notDesk); code != http.StatusForbidden {
		t.Fatalf("not at the desk: %d", code)
	}
	if code, _, _ := desk.send(t, http.MethodPost, path, map[string]any{"to": "claude:sonnet"}, nil); code != http.StatusBadRequest {
		t.Fatalf("no request id: %d", code)
	}

	// Cancel: only the window that made it.
	cancel := path + "/cancel"
	if code, out, _ := desk.send(t, http.MethodPost, cancel, map[string]any{"request_id": "w2"}, nil); code != http.StatusConflict || out["code"] != "conflict" {
		t.Fatalf("cancel from another window: %d", code)
	}
	if code, _, text := desk.send(t, http.MethodPost, cancel, map[string]any{"request_id": "w1"}, nil); code != http.StatusOK {
		t.Fatalf("cancel: %d %s", code, text)
	}
	if code, out, _ := desk.send(t, http.MethodPost, cancel, map[string]any{"request_id": "w1"}, nil); code != http.StatusConflict || out["code"] != "not_pending" {
		t.Fatalf("cancel twice: %d", code)
	}
	if code, _, _ := desk.send(t, http.MethodPost, cancel, map[string]any{"request_id": "w1"}, notDesk); code != http.StatusForbidden {
		t.Fatalf("cancel away from the desk: %d", code)
	}
	// Same company, no consent needed.
	if code, _, text := desk.send(t, http.MethodPost, path, reserveBody("w5", "claude:sonnet", 0, false), nil); code != http.StatusAccepted {
		t.Fatalf("same company: %d %s", code, text)
	}
}

func TestFocusEngineReserveKeepsATieredTaskOnItsTier(t *testing.T) {
	_, desk, f, id := handoffDesk(t)
	if err := f.store.SetTierPin(id, "heavy"); err != nil {
		t.Fatal(err)
	}
	code, out, text := desk.send(t, http.MethodPost, "/v1/focus/pipelines/"+id+"/engine", reserveBody("w1", "claude:sonnet", 0, true), nil)
	if code != http.StatusConflict || out["code"] != "tier_task" {
		t.Fatalf("tier task: %d %s", code, text)
	}
}

// handoffTurnFixture is a turn fixture over a pipeline on claude:opus at
// the plan gate with a handoff to target reserved, and a driver bound to
// it.
func handoffTurnFixture(t *testing.T, target string) (*turnCheckFixture, map[string]*standInProvider, *focusDriver) {
	t.Helper()
	f, stands := engineTurnFixture(t, func(p *focuspipeline.Pipeline) {
		next, _, err := focuspipeline.Apply(*p, focuspipeline.Event{
			Kind: focuspipeline.EventTurnCompleted, Turn: 1,
			Blocks: focuspipeline.Blocks{Plan: &focuspipeline.Plan{Goal: "g", Tasks: []focuspipeline.PlanTask{{Title: "keep the API", Done: "tests pass"}}, Stages: []focuspipeline.StageID{focuspipeline.StagePlan, focuspipeline.StageBuild}, Verify: []string{"go test ./..."}}},
		}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		next.Engine = focuspipeline.NewEngineChoice("claude:opus", focuspipeline.EngineSourceTask, time.Now())
		next, _, err = focuspipeline.ReserveEngine(next, "w1", 0, target, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		*p = next
	})
	d := newFocusDriver(zerolog.Nop())
	t.Cleanup(func() { d.Close(context.Background()) })
	d.bind(f.deps)
	d.sessions = f.store
	d.engineReg = f.deps.tooling.Engines
	d.engines = newFocusEngineSetup(engineTestConfig())
	return f, stands, d
}

func TestHandoffWaitsForItsBoundaryThenRunsTheNextGeneration(t *testing.T) {
	f, stands, d := handoffTurnFixture(t, "codex:gpt-5.5")
	// A turn while the plan gate is open: not the boundary.
	if err := d.runTurn(context.Background(), f.sess.ID, "about the plan"); err != nil {
		t.Fatal(err)
	}
	if p := pipelineOf(t, f.store, f.sess.ID); !p.EngineReservation.Pending() || p.EngineGen() != 0 || stands["codex:gpt-5.5"] != nil {
		t.Fatalf("applied mid-stage: %+v", p.EngineReservation)
	}
	// The plan gate is answered: the next turn is the next engine's.
	if _, _, err := focusStoreFor(f.store).Update(f.sess.ID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		next, _, err := focuspipeline.Apply(p, focuspipeline.Event{Kind: focuspipeline.EventGate, Gate: focuspipeline.GatePlan, Action: focuspipeline.GateApprove}, time.Now())
		next.Said = append(next.Said, focuspipeline.SaidNote{Kind: "instruct", Stage: focuspipeline.StagePlan, Note: "never change the public API", At: time.Now()})
		return next, err
	}); err != nil {
		t.Fatal(err)
	}
	if err := d.runTurn(context.Background(), f.sess.ID, "build it"); err != nil {
		t.Fatal(err)
	}
	p := pipelineOf(t, f.store, f.sess.ID)
	codex := stands["codex:gpt-5.5"]
	if codex == nil || len(codex.calls) != 1 {
		t.Fatalf("next engine calls: %+v", stands)
	}
	sent := codex.calls[0].transcript
	for _, want := range []string{"<focus-engine-handoff>", "keep the API (done when: tests pass)", "never change the public API", "go test ./...", "build it"} {
		if !strings.Contains(sent, want) {
			t.Fatalf("the next engine was not told %q:\n%s", want, sent)
		}
	}
	if strings.Contains(sent, "about the plan") {
		t.Fatal("the next engine saw the other engine's conversation")
	}
	if p.EngineGen() != 1 || p.Engine.Ref != "codex:gpt-5.5" || p.EngineReservation.State != focuspipeline.ReservationApplied {
		t.Fatalf("after the first turn: engine %+v reservation %+v", p.Engine, p.EngineReservation)
	}
	last := p.EngineLog[len(p.EngineLog)-1]
	if last.Kind != focuspipeline.EngineSwitchManual || last.FromRef != "claude:opus" || last.ToRef != "codex:gpt-5.5" || last.Gen != 1 {
		t.Fatalf("log = %+v", last)
	}
	// The next turn of the generation: no handoff block again.
	if err := d.runTurn(context.Background(), f.sess.ID, "go on"); err != nil {
		t.Fatal(err)
	}
	if len(codex.calls) != 2 || strings.Contains(codex.calls[1].transcript, "<focus-engine-handoff>") {
		t.Fatalf("second turn: %d calls", len(codex.calls))
	}
}

func TestHandoffToAnEngineThatCannotRunKeepsTheTask(t *testing.T) {
	f, stands, d := handoffTurnFixture(t, "codex:gpt-5.5")
	// The engine is gone by the time the boundary comes.
	cfg := engineTestConfig()
	cfg.LLMEngines = nil
	reg := testEngineRegistryFrom(t, cfg, stands)
	d.engineReg = reg
	f.deps.tooling.Engines = reg
	d.bind(f.deps)
	if _, _, err := focusStoreFor(f.store).Update(f.sess.ID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		next, _, err := focuspipeline.Apply(p, focuspipeline.Event{Kind: focuspipeline.EventGate, Gate: focuspipeline.GatePlan, Action: focuspipeline.GateApprove}, time.Now())
		return next, err
	}); err != nil {
		t.Fatal(err)
	}
	if err := d.runTurn(context.Background(), f.sess.ID, "build it"); err != nil {
		t.Fatal(err)
	}
	p := pipelineOf(t, f.store, f.sess.ID)
	if p.EngineReservation.State != focuspipeline.ReservationFailed || p.Engine.Ref != "claude:opus" || p.EngineGen() != 0 {
		t.Fatalf("engine %+v reservation %+v", p.Engine, p.EngineReservation)
	}
	if opus := stands["claude:opus"]; opus == nil || len(opus.calls) != 1 {
		t.Fatalf("the turn did not run on the task's engine: %+v", stands)
	}
}

func TestReservationEndsWhenTheTaskFinishesFirst(t *testing.T) {
	store := session.NewStore(t.TempDir())
	sess := focusSession(t, store, "ship it")
	d := newFocusDriver(zerolog.Nop())
	t.Cleanup(func() { d.Close(context.Background()) })
	d.sessions = store
	p, _, err := focusStoreFor(store).Update(sess.ID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		next, _, err := focuspipeline.ReserveEngine(p, "w1", 0, "codex:gpt-5.5", time.Now())
		for i := range next.Stages {
			next.Stages[i].Status = focuspipeline.StatusDone
		}
		return next, err
	})
	if err != nil {
		t.Fatal(err)
	}
	d.endReservation(sess.ID, p)
	if r := pipelineOf(t, store, sess.ID).EngineReservation; r.State != focuspipeline.ReservationEnded {
		t.Fatalf("reservation = %+v", r)
	}
}

func TestHandoffFactsReadTheWorkingTree(t *testing.T) {
	f := newWorktreeFixture(t)
	sess := f.session(t, "a task")
	d := newFocusDriver(zerolog.Nop())
	t.Cleanup(func() { d.Close(context.Background()) })
	d.sessions = f.store
	facts := d.handoffFacts(context.Background(), sess.ID, focuspipeline.Pipeline{})
	if len(facts.Head) != 12 {
		t.Fatalf("facts = %+v", facts)
	}
	if empty := d.handoffFacts(context.Background(), "missing", focuspipeline.Pipeline{}); empty.Head != "" {
		t.Fatalf("missing session: %+v", empty)
	}
}

// testEngineRegistryFrom is cfg's registry whose clients are stand-ins kept
// in stands by ref.
func testEngineRegistryFrom(t *testing.T, cfg config.Config, stands map[string]*standInProvider) *llmengine.Registry {
	t.Helper()
	reg, errs := llmengine.FromConfig(cfg, llmengine.Options{
		NewClient: func(e config.ResolvedLLMEngine) (llm.Client, error) {
			s := stands[e.Ref]
			if s == nil {
				s = &standInProvider{kind: e.Kind, model: e.Model}
				stands[e.Ref] = s
			}
			return s, nil
		},
		Installed: func(string) bool { return true },
	})
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	return reg
}

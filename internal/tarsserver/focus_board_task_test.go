package tarsserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/llm"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/rs/zerolog"
)

// boardTaskFixture is a focus API with a driver whose tiers resolve to the
// given chat provider kind.
func boardTaskFixture(t *testing.T, chatKind string) (*worktreeFixture, *focusDriver, http.Handler) {
	t.Helper()
	f := newWorktreeFixture(t)
	d := newFocusDriver(zerolog.Nop())
	t.Cleanup(func() { d.Close(context.Background()) })
	d.sessions = f.store
	d.tierKind = execTierKinds(map[string]string{"chat": chatKind, "light": "antigravity-cli"})
	d.mainEnabled = true
	return f, d, newFocusPipelineHandler(f.store, f.c, d, zerolog.Nop())
}

func boardTaskCreate(t *testing.T, h http.Handler, body string) (int, map[string]any) {
	t.Helper()
	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/board/tasks", body, true)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// A task proposed from the board starts held: goal mode comes only after a
// person approves the plan, it holds at critical stops, and its session
// cannot write before then — whatever the request asked for.
func TestFocusBoardTaskStartsHeldInPlanMode(t *testing.T) {
	f, _, h := boardTaskFixture(t, "claude-code-cli")
	code, out := boardTaskCreate(t, h, `{"goal":"refactor the server","cwd":`+jsonString(f.repo)+
		`,"request_id":"r1","goal_mode":true,"critical_stops":false}`)
	if code != http.StatusCreated {
		t.Fatalf("create: %d %v", code, out)
	}
	id := out["session_id"].(string)
	p := pipelineOf(t, f.store, id)
	if !p.GoalAfterPlan || p.GoalActive() || !p.CriticalStops {
		t.Fatalf("goal after plan %v, active %v, critical stops %v", p.GoalAfterPlan, p.GoalActive(), p.CriticalStops)
	}
	if !p.PlanHeld() || p.PlanHold.Restore != "" {
		t.Fatalf("hold = %+v", p.PlanHold)
	}
	if sess, _ := f.store.Get(id); sess.PermissionMode != chatPermissionModePlan {
		t.Fatalf("permission mode = %q, want plan", sess.PermissionMode)
	}

	// The same request again (a double click) opens the same task.
	code, again := boardTaskCreate(t, h, `{"goal":"refactor the server","cwd":`+jsonString(f.repo)+`,"request_id":"r1"}`)
	if code != http.StatusOK || again["session_id"] != id || again["repeated"] != true {
		t.Fatalf("repeated create: %d %v", code, again)
	}
	if list, _ := f.store.List(); len(list) != 1 {
		t.Fatalf("a repeated request made another session: %d", len(list))
	}

	// The ordinary create is unchanged.
	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":"plain","cwd":`+jsonString(f.repo)+`}`, true)
	var plain struct {
		SessionID string                 `json:"session_id"`
		Pipeline  focuspipeline.Pipeline `json:"pipeline"`
	}
	decodeInto(t, rec, &plain)
	if rec.Code != http.StatusCreated || plain.Pipeline.PlanHold != nil || strings.Contains(rec.Body.String(), "plan_hold") {
		t.Fatalf("plain create: %d %s", rec.Code, rec.Body.String())
	}
	if sess, _ := f.store.Get(plain.SessionID); sess.PermissionMode != "" {
		t.Fatalf("plain create's permission mode = %q", sess.PermissionMode)
	}
}

func TestFocusBoardTaskRefusals(t *testing.T) {
	f, _, h := boardTaskFixture(t, "claude-code-cli")
	cwd := `"cwd":` + jsonString(f.repo)
	for name, body := range map[string]string{
		"no request id":          `{"goal":"g",` + cwd + `}`,
		"a release":              `{"goal":"g",` + cwd + `,"request_id":"a","kind":"release"}`,
		"engine without plan":    `{"goal":"g",` + cwd + `,"request_id":"b","tier":"light"}`,
		"no goal":                `{"goal":" ",` + cwd + `,"request_id":"c"}`,
		"an unknown template":    `{"goal":"g",` + cwd + `,"request_id":"d","template":"nope"}`,
		"an overlong request id": `{"goal":"g",` + cwd + `,"request_id":"` + strings.Repeat("x", 200) + `"}`,
	} {
		code, out := boardTaskCreate(t, h, body)
		if code < 400 || code >= 500 {
			t.Errorf("%s: %d %v", name, code, out)
		}
	}
	if list, _ := f.store.List(); len(list) != 0 {
		t.Fatalf("refused board tasks left %d sessions", len(list))
	}

	// Only the desk's admin proposes a task from the board.
	for _, role := range []string{serverauth.RoleUser, serverauth.RoleFocus} {
		rec := focusRequestAs(t, h, http.MethodPost, "/v1/focus/board/tasks", `{"goal":"g",`+cwd+`,"request_id":"e"}`, role)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s: %d %s", role, rec.Code, rec.Body.String())
		}
	}
}

// A chat whose engine cannot be held in plan mode is refused before a
// session is made.
func TestFocusBoardTaskRefusesAnEngineWithoutPlanMode(t *testing.T) {
	for _, kind := range []string{"antigravity-cli", "antigravity-acp", "something-new"} {
		f, _, h := boardTaskFixture(t, kind)
		code, out := boardTaskCreate(t, h, `{"goal":"g","cwd":`+jsonString(f.repo)+`,"request_id":"r"}`)
		if code != http.StatusBadRequest || !strings.Contains(out["error"].(string), "plan") {
			t.Errorf("%s: %d %v", kind, code, out)
		}
	}
	for _, kind := range []string{"claude-code-cli", "codex-cli", "anthropic", "openai"} {
		f, _, h := boardTaskFixture(t, kind)
		if code, out := boardTaskCreate(t, h, `{"goal":"g","cwd":`+jsonString(f.repo)+`,"request_id":"r"}`); code != http.StatusCreated {
			t.Errorf("%s: %d %v", kind, code, out)
		}
	}
}

// Goal mode cannot be turned on while the plan is held: it would approve
// the plan in the person's place.
func TestFocusBoardTaskRefusesGoalModeBeforeApproval(t *testing.T) {
	f, _, h := boardTaskFixture(t, "claude-code-cli")
	_, out := boardTaskCreate(t, h, `{"goal":"g","cwd":`+jsonString(f.repo)+`,"request_id":"r"}`)
	id := out["session_id"].(string)
	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+id+"/goal", `{"enabled":true}`, true)
	if rec.Code != http.StatusConflict {
		t.Fatalf("goal mode on a held plan: %d %s", rec.Code, rec.Body.String())
	}
	if p := pipelineOf(t, f.store, id); p.GoalActive() {
		t.Fatal("goal mode started on a held plan")
	}
}

// Approving the plan releases the hold in the same update: goal mode takes
// over in its own mode and later restores what the session had before the
// hold. A mode a person chose meanwhile is left as they chose it.
func TestFocusBoardTaskApprovalReleasesTheHold(t *testing.T) {
	for _, tc := range []struct {
		name        string
		before      string // the session's mode before the hold
		meanwhile   string // what a person set during the plan stage ("" = nothing)
		wantRestore string
	}{
		{name: "untouched", before: "", wantRestore: ""},
		{name: "untouched manual", before: chatPermissionModeManual, wantRestore: chatPermissionModeManual},
		{name: "changed meanwhile", before: "", meanwhile: chatPermissionModeAcceptEdits, wantRestore: chatPermissionModeAcceptEdits},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, _, store, id := goalDriver(t, stageReply, &fakeVerifier{result: passAll})
			if _, _, ok := focusAfterTurn(store, id, store.TranscriptPath(id), focusGoalPlanReply, currentFocusMark(t, store, id), time.Now(), nil, zerolog.Nop()); !ok {
				t.Fatal("no plan gate")
			}
			if _, _, err := focusStoreFor(store).Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
				p.GoalAfterPlan, p.CriticalStops = true, true
				return focuspipeline.HoldPlan(p, tc.before, time.Now()), nil
			}); err != nil {
				t.Fatal(err)
			}
			mode := chatPermissionModePlan
			if tc.meanwhile != "" {
				mode = tc.meanwhile
			}
			if err := store.SetPermissionMode(id, mode); err != nil {
				t.Fatal(err)
			}
			p, _, _, err := focusApplyGate(context.Background(), store, d, zerolog.Nop(), time.Now, id, focuspipeline.GatePlan, focusGateRequest{Action: focuspipeline.GateApprove}, serverauth.RoleAdmin)
			if err != nil {
				t.Fatal(err)
			}
			if p.PlanHeld() || p.PlanHold == nil || p.PlanHold.ReleasedAt == nil {
				t.Fatalf("hold after approval = %+v", p.PlanHold)
			}
			if !p.GoalActive() || p.GoalMode.RestorePermission != tc.wantRestore {
				t.Fatalf("goal = %+v, want restore %q", p.GoalMode, tc.wantRestore)
			}
			if sess, _ := store.Get(id); sess.PermissionMode != chatPermissionModeAuto {
				t.Fatalf("mode after approval = %q", sess.PermissionMode)
			}
		})
	}
}

// Claude Code's own plan approval (ExitPlanMode) is refused while the plan
// is held: only the plan gate lets the task write.
func TestFocusBoardTaskRefusesExitPlanMode(t *testing.T) {
	f, _, h := boardTaskFixture(t, "claude-code-cli")
	_, out := boardTaskCreate(t, h, `{"goal":"g","cwd":`+jsonString(f.repo)+`,"request_id":"r"}`)
	id := out["session_id"].(string)
	if msg := sessionModeSwitch(f.store, id).heldMessage(); msg == "" {
		t.Fatal("a held plan let ExitPlanMode through")
	}
	if _, _, err := focusStoreFor(f.store).Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		p, _ = focuspipeline.ReleasePlanHold(p, time.Now())
		return p, nil
	}); err != nil {
		t.Fatal(err)
	}
	if msg := sessionModeSwitch(f.store, id).heldMessage(); msg != "" {
		t.Fatalf("a released hold still refuses: %q", msg)
	}
	plain := focusSession(t, f.store, "plain")
	if msg := sessionModeSwitch(f.store, plain.ID).heldMessage(); msg != "" {
		t.Fatalf("a plain pipeline refuses: %q", msg)
	}
}

func TestFocusBoardTaskWithoutQueueOrEngine(t *testing.T) {
	f := newWorktreeFixture(t)
	// No driver: the board input is off, nothing is made.
	h := newFocusPipelineHandler(f.store, f.c, nil, zerolog.Nop())
	if code, out := boardTaskCreate(t, h, `{"goal":"g","cwd":`+jsonString(f.repo)+`,"request_id":"r"}`); code != http.StatusNotFound {
		t.Fatalf("no driver: %d %v", code, out)
	}
	// A driver made without the queue (an older wiring): the task opens
	// directly, still held.
	d := newFocusDriver(zerolog.Nop())
	t.Cleanup(func() { d.Close(context.Background()) })
	h = newFocusPipelineHandler(f.store, f.c, d, zerolog.Nop())
	d.queue = nil
	d.sessions = f.store
	d.mainEnabled = true
	d.tierKind = execTierKinds(map[string]string{"heavy": "anthropic"})
	if code, out := boardTaskCreate(t, h, `{"goal":"g","cwd":`+jsonString(f.repo)+`,"request_id":"r"}`); code != http.StatusBadRequest {
		t.Fatalf("an unresolved chat tier: %d %v", code, out)
	}
	d.tierKind = execTierKinds(map[string]string{"chat": "anthropic"})
	code, out := boardTaskCreate(t, h, `{"goal":"g","cwd":`+jsonString(f.repo)+`,"request_id":"r"}`)
	if code != http.StatusCreated || out["queued"] != nil {
		t.Fatalf("direct create: %d %v", code, out)
	}
	if p := pipelineOf(t, f.store, out["session_id"].(string)); !p.PlanHeld() {
		t.Fatal("a direct board task is not held")
	}
}

func TestFocusBoardTaskQueueChecksTheFolder(t *testing.T) {
	_, _, h := boardTaskFixture(t, "claude-code-cli")
	if code, out := boardTaskCreate(t, h, `{"goal":"g","cwd":"/no/such/folder/anywhere","request_id":"r"}`); code != http.StatusNotFound && code != http.StatusBadRequest {
		t.Fatalf("missing folder: %d %v", code, out)
	}
}

func TestFocusBoardRequestsForgetAndEvict(t *testing.T) {
	var b focusBoardRequests
	t0 := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	b.remember("old", focusBoardAnswer{at: t0})
	if _, ok := b.lookup("old", t0.Add(focusBoardRequestTTL+time.Second)); ok {
		t.Fatal("an expired request id was remembered")
	}
	for i := 0; i < focusBoardRequestsMax+3; i++ {
		b.remember(string(rune('a'+i%26))+strings.Repeat("x", i), focusBoardAnswer{at: t0.Add(time.Duration(i) * time.Second)})
	}
	if len(b.answers) != focusBoardRequestsMax {
		t.Fatalf("remembered %d, want %d", len(b.answers), focusBoardRequestsMax)
	}
	if _, ok := b.lookup("a", t0); ok {
		t.Fatal("the oldest request id was not evicted")
	}
}

func TestPlanApprovalHeldSkipsTheQuestion(t *testing.T) {
	if sessionModeSwitch(nil, "x") != nil {
		t.Fatal("a switch without a store")
	}
	var none *chatModeSwitch
	if none.heldMessage() != "" {
		t.Fatal("a nil switch holds")
	}
	modes := &chatModeSwitch{held: func() string { return focusPlanHoldMessage }}
	decision, err := askPlanApproval(context.Background(), nil, "s", "", nil, llm.ClaudeCodePermissionRequest{ToolName: chatExitPlanModeTool}, modes)
	if err != nil || decision.Allow || decision.Message != focusPlanHoldMessage {
		t.Fatalf("held plan approval = %+v %v", decision, err)
	}
	f := newWorktreeFixture(t)
	sess := focusSession(t, f.store, "g")
	if err := sessionModeSwitch(f.store, sess.ID).set(chatPermissionModeAuto); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.store.Get(sess.ID); got.PermissionMode != chatPermissionModeAuto {
		t.Fatalf("mode = %q", got.PermissionMode)
	}
}

// focus.main_enabled off (the default): no board input, and no board task.
func TestFocusBoardInputFlag(t *testing.T) {
	f, d, h := boardTaskFixture(t, "claude-code-cli")
	registerDeviceFolders(t, f, f.repo)
	rec := focusRequest(t, h, http.MethodGet, "/v1/focus/board", "", true)
	var on struct {
		Enabled bool `json:"enabled"`
		Folders []struct {
			Path string `json:"path"`
			Name string `json:"name"`
		} `json:"folders"`
	}
	decodeInto(t, rec, &on)
	if rec.Code != http.StatusOK || !on.Enabled || len(on.Folders) != 1 || on.Folders[0].Path != f.repo {
		t.Fatalf("board on: %d %s", rec.Code, rec.Body.String())
	}

	d.mainEnabled = false
	rec = focusRequest(t, h, http.MethodGet, "/v1/focus/board", "", true)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"enabled":false}` {
		t.Fatalf("board off: %d %s", rec.Code, rec.Body.String())
	}
	if code, out := boardTaskCreate(t, h, `{"goal":"g","cwd":`+jsonString(f.repo)+`,"request_id":"r"}`); code != http.StatusNotFound {
		t.Fatalf("a board task with the input off: %d %v", code, out)
	}
	if list, _ := f.store.List(); len(list) != 0 {
		t.Fatalf("the input off left %d sessions", len(list))
	}
}

// The server's own mux reaches the board route: the focus handler serves
// only the paths registerAPIRoutes mounts for it.
func TestRegisterAPIRoutesMountsTheBoardTaskRoute(t *testing.T) {
	mux := http.NewServeMux()
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	handlers := testAPIRouteHandlers(handler, handler)
	handlers.focus = handler
	registerAPIRoutes(mux, handlers)
	for _, path := range []string{"/v1/focus/board/tasks", "/v1/focus/board", "/v1/focus/board/chat"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, nil))
		if rec.Code != http.StatusNoContent {
			t.Fatalf("%s = %d, want the focus handler", path, rec.Code)
		}
	}
}

// The engine a board task runs on — the one asked for, or the development
// default — must be one the plan mode can hold, as the chat tier must.
func TestFocusBoardTaskChecksTheTaskEngine(t *testing.T) {
	f, d, h := boardTaskFixture(t, "claude-code-cli")
	d.engineReg = testEngineRegistry(t)
	body := func(engine, request string) string {
		return `{"goal":"g","cwd":` + jsonString(f.repo) + `,"engine":` + jsonString(engine) + `,"request_id":"` + request + `"}`
	}
	if code, out := boardTaskCreate(t, h, body("api:claude-opus-5-5", "plan-capable")); code != http.StatusCreated && code != http.StatusAccepted {
		t.Fatalf("an engine plan mode holds = %d %v", code, out)
	}
	// Antigravity's mode is the CLI's own: refused before anything is made
	// or queued, whether asked for or the development default.
	d.engineDefaults = focusEngineDefaults{Dev: "agy:gemini-3"}
	for _, engine := range []string{"", "agy:gemini-3"} {
		if code, out := boardTaskCreate(t, h, body(engine, "agy-"+engine)); code < 400 || code >= 500 || out["queue_id"] != nil {
			t.Fatalf("engine %q = %d %v", engine, code, out)
		}
	}
	if list, _ := f.store.List(); len(list) != 1 {
		t.Fatalf("sessions = %d, want only the first task's", len(list))
	}
	if q := d.queueOrNil(); q != nil {
		if ids := q.queuedIDs(); len(ids) > 1 {
			t.Fatalf("queue = %v, want nothing from the refused tasks", ids)
		}
	}
}

// Taking back the approved plan of a task proposed from the board puts it
// before an approved plan again: the session goes back to the plan mode
// until the new plan is approved, while goal mode stays on.
func TestFocusBoardTaskReopenedPlanIsHeldAgain(t *testing.T) {
	d, turns, store, id := goalDriver(t, stageReply, &fakeVerifier{result: passAll})
	h := newFocusPipelineHandler(store, nil, d, zerolog.Nop())
	var blocked atomic.Bool
	turns.block = func(n int) bool {
		if n == 1 && !blocked.Load() {
			blocked.Store(true)
			return true
		}
		return false
	}
	if _, _, ok := focusAfterTurn(store, id, store.TranscriptPath(id), focusGoalPlanReply, currentFocusMark(t, store, id), time.Now(), nil, zerolog.Nop()); !ok {
		t.Fatal("no plan gate")
	}
	if _, _, err := focusStoreFor(store).Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		p.GoalAfterPlan, p.CriticalStops = true, true
		return focuspipeline.HoldPlan(p, "", time.Now()), nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.SetPermissionMode(id, chatPermissionModePlan); err != nil {
		t.Fatal(err)
	}
	// Goal mode approves the plan, through the same gate as a person.
	startGoal(t, d, store, id, 0)
	waitFor(t, "the build turn to hang", func() bool { return blocked.Load() })
	if p := pipelineOf(t, store, id); p.PlanHeld() {
		t.Fatalf("the approval left the hold: %+v", p.PlanHold)
	}
	if sess, _ := store.Get(id); sess.PermissionMode == chatPermissionModePlan {
		t.Fatalf("mode while building = %q", sess.PermissionMode)
	}

	gate := planApproval(t, pipelineOf(t, store, id))
	reopenedAt := time.Now()
	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+id+"/cards/"+gate+"/reopen", `{}`, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("reopen = %d %s", rec.Code, rec.Body.String())
	}
	p := pipelineOf(t, store, id)
	if !p.PlanHeld() || p.PlanHold.Restore == chatPermissionModePlan || !p.GoalActive() {
		t.Fatalf("after reopen: hold %+v goal %+v", p.PlanHold, p.GoalMode)
	}
	if sess, _ := store.Get(id); sess.PermissionMode != chatPermissionModePlan {
		t.Fatalf("mode after reopen = %q", sess.PermissionMode)
	}

	// Goal mode approves the new plan, which releases the hold again.
	waitFor(t, "the new plan's approval", func() bool {
		hold := pipelineOf(t, store, id).PlanHold
		return hold != nil && hold.ReleasedAt != nil && hold.ReleasedAt.After(reopenedAt)
	})
}

// A task that was never held is not held when its plan is taken back.
func TestFocusReopenLeavesAnUnheldTaskAlone(t *testing.T) {
	d, turns, store, id := goalDriver(t, stageReply, &fakeVerifier{result: passAll})
	h := newFocusPipelineHandler(store, nil, d, zerolog.Nop())
	var blocked atomic.Bool
	turns.block = func(n int) bool {
		if n == 2 && !blocked.Load() {
			blocked.Store(true)
			return true
		}
		return false
	}
	startGoal(t, d, store, id, 0)
	waitFor(t, "the build turn to hang", func() bool { return blocked.Load() })
	gate := planApproval(t, pipelineOf(t, store, id))
	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+id+"/cards/"+gate+"/reopen", `{}`, false); rec.Code != http.StatusOK {
		t.Fatalf("reopen = %d %s", rec.Code, rec.Body.String())
	}
	if p := pipelineOf(t, store, id); p.PlanHold != nil {
		t.Fatalf("an unheld task got a hold: %+v", p.PlanHold)
	}
	if sess, _ := store.Get(id); sess.PermissionMode == chatPermissionModePlan {
		t.Fatal("an unheld task went to the plan mode")
	}
}

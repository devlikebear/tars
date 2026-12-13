package tarsserver

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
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

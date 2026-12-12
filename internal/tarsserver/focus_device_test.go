package tarsserver

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/devlikebear/tars/internal/apihandlers"
	"github.com/devlikebear/tars/internal/consoleauth"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/ops"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/rs/zerolog"
)

func focusRequestAs(t *testing.T, h http.Handler, method, path, body, role string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if role != "" {
		req = req.WithContext(serverauth.WithRoleContext(req.Context(), role))
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func registerDeviceFolders(t *testing.T, f *worktreeFixture, folders ...string) {
	t.Helper()
	if _, err := consoleauth.NewStore(f.store.WorkspaceDir()).SetDeviceFolders(folders); err != nil {
		t.Fatalf("SetDeviceFolders: %v", err)
	}
}

func TestFocusDeviceCreatesInARegisteredFolder(t *testing.T) {
	f := newWorktreeFixture(t)
	d, turns := createFocusDriver(t, f.store, focusPlanReply)
	h := newFocusPipelineHandler(f.store, f.c, d, zerolog.Nop())
	body := `{"goal":"idea from the train","cwd":` + jsonString(f.repo) + `}`

	if rec := focusRequestAs(t, h, http.MethodPost, "/v1/focus/pipelines", body, serverauth.RoleFocus); rec.Code != http.StatusForbidden {
		t.Fatalf("unregistered folder: %d %s", rec.Code, rec.Body.String())
	}
	if list, _ := f.store.List(); len(list) != 0 {
		t.Fatalf("a refused create left sessions: %+v", list)
	}

	registerDeviceFolders(t, f, f.repo)
	rec := focusRequestAs(t, h, http.MethodPost, "/v1/focus/pipelines", body, serverauth.RoleFocus)
	var out focusCreated
	decodeInto(t, rec, &out)
	if rec.Code != http.StatusCreated || !out.Started {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	// The phone sends no chat turn of its own: the server sends the first one.
	waitFor(t, "the first turn", func() bool { return len(turns.seen()) == 1 })
	waitDriverIdle(t, d, out.SessionID)
	if got := turns.seen(); got[0] != "idea from the train" {
		t.Fatalf("first turn = %q", got)
	}
}

func TestFocusDeviceCreateRefusesAdminOptions(t *testing.T) {
	f := newWorktreeFixture(t)
	d, _ := createFocusDriver(t, f.store, focusPlanReply)
	h := newFocusPipelineHandler(f.store, f.c, d, zerolog.Nop())
	registerDeviceFolders(t, f, f.repo)
	cwd := `"cwd":` + jsonString(f.repo)

	for _, extra := range []string{
		`"goal_mode_after_plan":true`,
		`"handed_off":{"from":"claude-code"}`,
		`"kind":"release"`,
		`"e2e":true`,
		`"harness_proposal":true`,
		`"verify_promotion":true`,
		`"checks":{"verify":["make test"]}`,
		`"tier":"heavy"`,
		`"exec_tier":"light"`,
		`"second_opinion":{"tier":"light"}`,
		`"extra_dirs":[` + jsonString(t.TempDir()) + `]`,
	} {
		// Goal mode, which a phone may ask for (D10), lets none of them through.
		for _, goal := range []string{``, `"goal_mode":true,`} {
			body := `{"goal":"g",` + goal + cwd + `,` + extra + `}`
			if rec := focusRequestAs(t, h, http.MethodPost, "/v1/focus/pipelines", body, serverauth.RoleFocus); rec.Code != http.StatusForbidden {
				t.Fatalf("%s%s: %d %s", goal, extra, rec.Code, rec.Body.String())
			}
		}
	}
	if list, _ := f.store.List(); len(list) != 0 {
		t.Fatalf("refused creates left sessions: %+v", list)
	}

	// A registered extra folder is fine.
	extra := t.TempDir()
	registerDeviceFolders(t, f, f.repo, extra)
	body := `{"goal":"g",` + cwd + `,"extra_dirs":[` + jsonString(extra) + `]}`
	if rec := focusRequestAs(t, h, http.MethodPost, "/v1/focus/pipelines", body, serverauth.RoleFocus); rec.Code != http.StatusCreated {
		t.Fatalf("registered extra folder: %d %s", rec.Code, rec.Body.String())
	}
}

// D10: a phone may start a task in goal mode in a registered folder, and
// such a task always holds at a critical stop — the request cannot turn
// that off, since nobody is at the desk.
func TestFocusDeviceCreatesInGoalMode(t *testing.T) {
	isolateGitEnv(t)
	f := newWorktreeFixture(t)
	d, _ := createFocusDriver(t, f.store, focusPlanReply)
	var mu sync.Mutex
	var audited []ops.AutomationAuditEntry
	d.audit = func(e ops.AutomationAuditEntry) {
		mu.Lock()
		audited = append(audited, e)
		mu.Unlock()
	}
	h := newFocusPipelineHandler(f.store, f.c, d, zerolog.Nop())
	extra := t.TempDir()
	unregistered := t.TempDir()
	registerDeviceFolders(t, f, f.repo, extra)
	cwd := `"cwd":` + jsonString(f.repo)

	// An extra folder that is not registered still refuses goal mode.
	body := `{"goal":"g","goal_mode":true,` + cwd + `,"extra_dirs":[` + jsonString(extra) + `,` + jsonString(unregistered) + `]}`
	if rec := focusRequestAs(t, h, http.MethodPost, "/v1/focus/pipelines", body, serverauth.RoleFocus); rec.Code != http.StatusForbidden {
		t.Fatalf("unregistered extra folder: %d %s", rec.Code, rec.Body.String())
	}

	body = `{"goal":"finish it alone","goal_mode":true,"goal_max_pushes":7,"critical_stops":false,` + cwd + `,"extra_dirs":[` + jsonString(extra) + `]}`
	rec := focusRequestAs(t, h, http.MethodPost, "/v1/focus/pipelines", body, serverauth.RoleFocus)
	var out focusCreated
	decodeInto(t, rec, &out)
	if rec.Code != http.StatusCreated || !out.Started {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	if out.Pipeline.GoalMode == nil || !out.Pipeline.GoalMode.Enabled || out.Pipeline.GoalMode.MaxPushes != 7 || !out.Pipeline.CriticalStops {
		t.Fatalf("goal mode %+v critical stops %v", out.Pipeline.GoalMode, out.Pipeline.CriticalStops)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(audited) == 0 || audited[0].Action != "focus_goal_mode" || audited[0].Result != "started" || audited[0].Details["by"] != focuspipeline.AnswerPhone {
		t.Fatalf("audit = %+v", audited)
	}
}

func TestCheckDeviceCreateGoalMode(t *testing.T) {
	ws := t.TempDir()
	repo, extra := t.TempDir(), t.TempDir()
	store := consoleauth.NewStore(ws)
	if _, err := store.SetDeviceFolders([]string{repo, extra}); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		req  focusCreateRequest
		want int
	}{
		{"goal mode in registered folders", focusCreateRequest{Goal: "g", Cwd: repo, ExtraDirs: []string{extra}, GoalMode: true, GoalMaxPushes: 5}, 0},
		{"goal mode with an unregistered extra folder", focusCreateRequest{Goal: "g", Cwd: repo, ExtraDirs: []string{t.TempDir()}, GoalMode: true}, http.StatusForbidden},
		{"goal mode after the plan", focusCreateRequest{Goal: "g", Cwd: repo, GoalModeAfterPlan: true}, http.StatusForbidden},
		{"goal mode and an execution tier", focusCreateRequest{Goal: "g", Cwd: repo, GoalMode: true, ExecTier: "light"}, http.StatusForbidden},
		{"goal mode and a second opinion", focusCreateRequest{Goal: "g", Cwd: repo, GoalMode: true, SecondOpinion: &focusSecondOpinionRequest{Tier: "light"}}, http.StatusForbidden},
		{"goal mode and pinned checks", focusCreateRequest{Goal: "g", Cwd: repo, GoalMode: true, Checks: &focuspipeline.PinnedChecks{}}, http.StatusForbidden},
	}
	for _, tc := range cases {
		if status, msg := checkDeviceCreate(store, tc.req); status != tc.want {
			t.Errorf("%s: %d %q, want %d", tc.name, status, msg, tc.want)
		}
	}
}

func TestFocusDeviceCreateOtherRoles(t *testing.T) {
	f := newWorktreeFixture(t)
	h := newFocusPipelineHandler(f.store, f.c, nil, zerolog.Nop())
	registerDeviceFolders(t, f, f.repo)
	body := `{"goal":"g","cwd":` + jsonString(f.repo) + `}`
	// Registering a folder for phones does not open it to the user role.
	if rec := focusRequestAs(t, h, http.MethodPost, "/v1/focus/pipelines", body, serverauth.RoleUser); rec.Code != http.StatusForbidden {
		t.Fatalf("user role: %d", rec.Code)
	}
	// Without a driver a phone's create cannot send its first turn.
	if rec := focusRequestAs(t, h, http.MethodPost, "/v1/focus/pipelines", body, serverauth.RoleFocus); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("focus role without a driver: %d %s", rec.Code, rec.Body.String())
	}
}

func TestFocusDeviceCreateUnreadableFolders(t *testing.T) {
	f := newWorktreeFixture(t)
	d, _ := createFocusDriver(t, f.store, focusPlanReply)
	h := newFocusPipelineHandler(f.store, f.c, d, zerolog.Nop())
	authDir := filepath.Join(f.store.WorkspaceDir(), "auth")
	if err := os.MkdirAll(authDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(authDir, "device-folders.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	body := `{"goal":"g","cwd":` + jsonString(f.repo) + `}`
	if rec := focusRequestAs(t, h, http.MethodPost, "/v1/focus/pipelines", body, serverauth.RoleFocus); rec.Code != http.StatusInternalServerError {
		t.Fatalf("broken folders file on create: %d", rec.Code)
	}
	if rec := focusRequestAs(t, h, http.MethodGet, "/v1/focus/folders", "", serverauth.RoleFocus); rec.Code != http.StatusInternalServerError {
		t.Fatalf("broken folders file on list: %d", rec.Code)
	}
}

func TestFocusFoldersList(t *testing.T) {
	f := newWorktreeFixture(t)
	h := newFocusPipelineHandler(f.store, f.c, nil, zerolog.Nop())

	rec := focusRequestAs(t, h, http.MethodGet, "/v1/focus/folders", "", serverauth.RoleFocus)
	// goal_mode tells the phone this desk takes goal mode from it (D10),
	// visual_plan that it draws a visual plan when asked.
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"folders":[]`) || !strings.Contains(rec.Body.String(), `"goal_mode":true`) || !strings.Contains(rec.Body.String(), `"visual_plan":true`) {
		t.Fatalf("empty: %d %s", rec.Code, rec.Body.String())
	}

	gone := filepath.Join(t.TempDir(), "gone")
	registerDeviceFolders(t, f, f.repo, gone)
	rec = focusRequestAs(t, h, http.MethodGet, "/v1/focus/folders", "", serverauth.RoleFocus)
	var out struct {
		Folders []apihandlers.DeviceFolderView `json:"folders"`
	}
	decodeInto(t, rec, &out)
	if len(out.Folders) != 2 {
		t.Fatalf("folders = %+v", out.Folders)
	}
	if out.Folders[0].Path != filepath.Clean(f.repo) || out.Folders[0].Name != filepath.Base(f.repo) || !out.Folders[0].Exists {
		t.Fatalf("first folder = %+v", out.Folders[0])
	}
	if out.Folders[1].Exists {
		t.Fatalf("a missing folder must say so: %+v", out.Folders[1])
	}
}

func TestCheckDeviceCreateWithoutStore(t *testing.T) {
	if status, _ := checkDeviceCreate(nil, focusCreateRequest{Goal: "g", Cwd: "/x"}); status != http.StatusServiceUnavailable {
		t.Fatalf("no store: %d", status)
	}
	if focusDeviceStore(nil) != nil {
		t.Fatal("no sessions, no store")
	}
}

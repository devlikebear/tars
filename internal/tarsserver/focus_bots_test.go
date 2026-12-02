package tarsserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/bots"
	"github.com/devlikebear/tars/internal/easyproject"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/llm"
	"github.com/devlikebear/tars/internal/reflection"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/devlikebear/tars/internal/session"
	"github.com/rs/zerolog"
)

// focusDesk serves h over a real loopback connection as role, which is what
// IsDeskRequest looks at.
type focusDesk struct {
	server *httptest.Server
	role   string
}

func newFocusDesk(t *testing.T, h http.Handler) *focusDesk {
	t.Helper()
	d := &focusDesk{role: serverauth.RoleAdmin}
	d.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r.WithContext(serverauth.WithRoleContext(r.Context(), d.role)))
	}))
	t.Cleanup(d.server.Close)
	return d
}

// send makes a request as the console at the desk does; change may alter it.
func (d *focusDesk) send(t *testing.T, method, path string, body any, change func(*http.Request)) (int, map[string]any, string) {
	t.Helper()
	var raw []byte
	if body != nil {
		var err error
		if raw, err = json.Marshal(body); err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequest(method, d.server.URL+path, strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", d.server.URL)
	if change != nil {
		change(req)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	text, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	_ = json.Unmarshal(text, &out)
	return res.StatusCode, out, string(text)
}

func notDesk(r *http.Request)     { r.Header.Set("X-Forwarded-For", "100.64.0.1") }
func otherOrigin(r *http.Request) { r.Header.Set("Origin", "http://127.0.0.1:1") }
func noOrigin(r *http.Request)    { r.Header.Del("Origin") }

func teamTemplate(ids ...string) focuspipeline.Template {
	tpl := focuspipeline.Template{ID: "team", Name: "Team", Stages: []focuspipeline.TemplateStage{{ID: focuspipeline.StagePlan}}}
	for i, id := range ids {
		tpl.Stages = append(tpl.Stages, focuspipeline.TemplateStage{
			ID: focuspipeline.StageID("make" + string(rune('a'+i))), Kind: focuspipeline.StageBuild, Bot: id,
		})
	}
	return tpl
}

func saveTeam(t *testing.T, store *session.Store, tpl focuspipeline.Template) {
	t.Helper()
	if _, err := focuspipeline.SaveTemplateWith(focusTemplateDir(store), "", tpl, func(focuspipeline.BotEdit) error { return nil }); err != nil {
		t.Fatal(err)
	}
}

func coder() bots.Record {
	return bots.Record{ID: "coder", Name: "Coder", Role: "Writes code", Tier: "light", Instructions: "PRIVATE-MARKER"}
}

// passingBotChecks are checks that every bot passes.
func passingBotChecks() *focusBotChecks {
	return &focusBotChecks{
		resolve: func(id string) (bots.Record, error) {
			r := coder()
			r.ID = id
			return r, nil
		},
		kind:       func(string) (string, error) { return "claude-code-cli", nil },
		vibeFolder: func([]string) (bool, error) { return false, nil },
	}
}

func noFocusFiles(t *testing.T, f *worktreeFixture, when string) {
	t.Helper()
	if list, err := f.store.ListAll(); err != nil || len(list) != 0 {
		t.Fatalf("%s: sessions left behind: %v %v", when, list, err)
	}
	if list, err := focusStoreFor(f.store).List(); err != nil || len(list) != 0 {
		t.Fatalf("%s: pipelines left behind: %v %v", when, list, err)
	}
}

// Only a person at this computer, with the admin token, on the console's
// own page starts a pipeline from a template that names bots; no other
// role, no forged field and nothing the server opens by itself does. With
// the switch off nothing does, and a pipeline that has bots still reads.
func TestFocusCreate_AdmitsBotsOnlyAtTheDesk(t *testing.T) {
	f := newWorktreeFixture(t)
	d, _ := createFocusDriver(t, f.store, focusPlanReply)
	d.bots = passingBotChecks()
	h := newFocusPipelineHandler(f.store, f.c, d, zerolog.Nop())
	desk := newFocusDesk(t, h)
	registerDeviceFolders(t, f, f.repo)
	saveTeam(t, f.store, teamTemplate("coder"))
	base := func() map[string]any { return map[string]any{"goal": "g", "cwd": f.repo, "template": "team"} }

	// Refused: another role, another page, the server's own openers.
	for role, want := range map[string]string{
		serverauth.RoleFocus: focusBotsDeskOnly,
		serverauth.RoleUser:  "", // may not create at all
		"":                   "",
	} {
		desk.role = role
		code, out, text := desk.send(t, http.MethodPost, "/v1/focus/pipelines", base(), nil)
		if code != http.StatusForbidden || (want != "" && out["code"] != want) {
			t.Fatalf("role %q: %d %s", role, code, text)
		}
	}
	desk.role = serverauth.RoleAdmin
	for name, change := range map[string]func(*http.Request){"remote": notDesk, "other origin": otherOrigin, "no origin": noOrigin} {
		body := base()
		body["atDesk"] = true
		code, out, text := desk.send(t, http.MethodPost, "/v1/focus/pipelines", body, change)
		if code != http.StatusForbidden || out["code"] != focusBotsDeskOnly {
			t.Fatalf("%s: %d %s", name, code, text)
		}
	}
	if _, err := d.openPipeline(context.Background(), focusCreateRequest{Goal: "g", Cwd: f.repo, Template: "team", Start: true}); err == nil {
		t.Fatal("the proposal opener started a pipeline with bots")
	}
	api := &focusAPI{sessions: f.store, worktrees: f.c, driver: d, logger: zerolog.Nop(), now: time.Now}
	for name, req := range map[string]focusCreateRequest{
		"inside the server": {Start: true, GoalMode: true},
		"vibe project":      {atDesk: true, stayInFolder: true, saveVersion: true, goalAfterPlan: true},
		"harness proposal":  {harnessFrom: &focuspipeline.HarnessSource{}},
	} {
		req.Goal, req.Cwd, req.Template = "g", f.repo, "team"
		for _, role := range []string{serverauth.RoleAdmin, serverauth.RoleUser, serverauth.RoleFocus, ""} {
			if status, body := api.open(context.Background(), req, role); status < 400 || body["session_id"] != nil {
				t.Fatalf("%s as %q: %d %v", name, role, status, body)
			}
		}
	}
	// Switched off: refused at the desk too; without the checks as well.
	focusBotsOn = false
	code, out, text := desk.send(t, http.MethodPost, "/v1/focus/pipelines", base(), nil)
	focusBotsOn = true
	if code != http.StatusConflict || out["code"] != focusBotsNotAvailable {
		t.Fatalf("switched off: %d %s", code, text)
	}
	d.bots = nil
	if code, out, text := desk.send(t, http.MethodPost, "/v1/focus/pipelines", base(), nil); code != http.StatusConflict || out["code"] != focusBotsNotAvailable {
		t.Fatalf("no checks: %d %s", code, text)
	}
	d.bots = passingBotChecks()
	noFocusFiles(t, f, "after the refusals")

	// Admitted at the desk, whatever a request adds to turn more on.
	for _, extra := range []map[string]any{
		nil,
		{"goal_mode": true},
		{"atDesk": true, "at_desk": true, "bots": []string{"other"}, "force": true},
		{"isolate": true},
	} {
		body := base()
		for k, v := range extra {
			body[k] = v
		}
		code, out, text := desk.send(t, http.MethodPost, "/v1/focus/pipelines", body, nil)
		if code != http.StatusCreated {
			t.Fatalf("%v: %d %s", extra, code, text)
		}
		p := pipelineOf(t, f.store, out["session_id"].(string))
		if !p.HasBots() || fmt.Sprint(p.BotIDs()) != "[leader coder]" {
			t.Fatalf("%v: bots %v", extra, p.BotIDs())
		}
		if plan, _ := p.Stage(focuspipeline.StagePlan); plan.Bot != "leader" || !plan.BotDefault {
			t.Fatalf("%v: the plan stage's bot = %+v", extra, plan)
		}
		if _, ok := p.BotRecord("coder"); !ok {
			t.Fatalf("%v: no copy of the named bot", extra)
		}
	}
	// A pipeline with bots still reads with the switch off.
	created, _ := focusStoreFor(f.store).List()
	focusBotsOn = false
	defer func() { focusBotsOn = true }()
	if code, _, text := desk.send(t, http.MethodGet, "/v1/focus/pipelines/"+created[0].SessionID, nil, nil); code != http.StatusOK || !strings.Contains(text, `"bots"`) {
		t.Fatalf("read with bots switched off: %d %s", code, text)
	}
	// The same request without bots still works.
	if code, _, text := desk.send(t, http.MethodPost, "/v1/focus/pipelines", map[string]any{"goal": "g", "cwd": f.repo, "template": "writing"}, noOrigin); code != http.StatusCreated {
		t.Fatalf("a template without bots: %d %s", code, text)
	}
}

func TestFocusBotChecks(t *testing.T) {
	req := focusCreateRequest{Goal: "g", Cwd: t.TempDir(), atDesk: true}
	with := func(change func(*focusBotChecks)) *focusBotChecks {
		c := passingBotChecks()
		change(c)
		return c
	}
	record := func(change func(*bots.Record)) *focusBotChecks {
		return with(func(c *focusBotChecks) {
			c.resolve = func(string) (bots.Record, error) {
				r := coder()
				change(&r)
				return r, nil
			}
		})
	}
	cases := []struct {
		name   string
		checks *focusBotChecks
		tpl    focuspipeline.Template
		req    func(*focusCreateRequest)
		role   string
		code   string
		field  string
		reason string
	}{
		{name: "a phone", role: serverauth.RoleFocus, code: focusBotsDeskOnly},
		{name: "a user", role: serverauth.RoleUser, code: focusBotsDeskOnly},
		{name: "not at the desk", req: func(r *focusCreateRequest) { r.atDesk = false }, code: focusBotsDeskOnly},
		{name: "a folder that is not there", req: func(r *focusCreateRequest) { r.Cwd = filepath.Join(r.Cwd, "gone") }, code: focusBotsFolder},
		{name: "an extra folder that is not there", req: func(r *focusCreateRequest) { r.ExtraDirs = []string{filepath.Join(r.Cwd, "gone")} }, code: focusBotsFolder},
		{name: "an execution tier", req: func(r *focusCreateRequest) { r.ExecTier = "light" }, code: focusBotsWithExecTier},
		{name: "a harness proposal", req: func(r *focusCreateRequest) { r.HarnessProposal = true }, code: focusBotsWithHarness},
		{name: "a default that would review its own work", code: focusBotsDefaultConflict, tpl: focuspipeline.Template{ID: "t", Stages: []focuspipeline.TemplateStage{
			{ID: focuspipeline.StagePlan}, {ID: "make", Kind: focuspipeline.StageBuild, Bot: "reviewer"}, {ID: "check", Kind: focuspipeline.StageReview},
		}}},
		{name: "verify promotion", req: func(r *focusCreateRequest) { r.VerifyPromotion = true }, code: focusBotsWithHarness},
		{name: "a second opinion is fine", req: func(r *focusCreateRequest) { r.SecondOpinion = &focusSecondOpinionRequest{Tier: "heavy"} }},
		{name: "the vibe folder flag", req: func(r *focusCreateRequest) { r.stayInFolder = true }, code: focusBotsInVibeProject},
		{name: "the vibe version flag", req: func(r *focusCreateRequest) { r.saveVersion = true }, code: focusBotsInVibeProject},
		{name: "the vibe goal flag", req: func(r *focusCreateRequest) { r.goalAfterPlan = true }, code: focusBotsInVibeProject},
		{name: "a vibe folder", code: focusBotsInVibeProject, checks: with(func(c *focusBotChecks) {
			c.vibeFolder = func([]string) (bool, error) { return true, nil }
		})},
		{name: "unreadable vibe projects", code: focusBotsInVibeProject, checks: with(func(c *focusBotChecks) {
			c.vibeFolder = func([]string) (bool, error) { return false, errors.New("unreadable") }
		})},
		{name: "seven bots", tpl: teamTemplate("a1", "a2", "a3", "a4", "a5", "a6", "a7"), code: focusBotsTooMany},
		{name: "six bots, one twice", tpl: teamTemplate("a1", "a2", "a3", "a4", "a5", "a6", "a1")},
		{name: "an unusable bot", code: focusBotUnusable, field: "tools", reason: string(bots.CodeMissingNames), checks: with(func(c *focusBotChecks) {
			c.resolve = func(string) (bots.Record, error) {
				return bots.Record{}, &bots.Error{Code: bots.CodeMissingNames, Field: "tools"}
			}
		})},
		{name: "a ceiling", code: focusBotNeedsLimits, field: "permission_ceiling", checks: record(func(r *bots.Record) { r.PermissionCeiling = bots.ModeAuto })},
		{name: "skills", code: focusBotNeedsLimits, field: "skills", checks: record(func(r *bots.Record) { r.Skills = bots.NewList("x") })},
		{name: "no skills", code: focusBotNeedsLimits, field: "skills", checks: record(func(r *bots.Record) { r.Skills = bots.NewList() })},
		{name: "tools", code: focusBotNeedsLimits, field: "tools", checks: record(func(r *bots.Record) { r.Tools = bots.NewList("x") })},
		{name: "no tools", code: focusBotNeedsLimits, field: "tools", checks: record(func(r *bots.Record) { r.Tools = bots.NewList() })},
		{name: "servers", code: focusBotNeedsLimits, field: "mcp_servers", checks: record(func(r *bots.Record) { r.MCPServers = bots.NewList("x") })},
		{name: "no servers", code: focusBotNeedsLimits, field: "mcp_servers", checks: record(func(r *bots.Record) { r.MCPServers = bots.NewList() })},
		{name: "a tier that is not set up", code: focusBotUnavailable, reason: focusBotNoEngine, checks: with(func(c *focusBotChecks) {
			c.kind = func(string) (string, error) { return "", errors.New("no tier") }
		})},
		{name: "antigravity", code: focusBotUnavailable, reason: focusBotUnsupportedEngine, checks: with(func(c *focusBotChecks) {
			c.kind = func(string) (string, error) { return "antigravity-cli", nil }
		})},
		{name: "an unknown engine", code: focusBotUnavailable, reason: focusBotUnsupportedEngine, checks: with(func(c *focusBotChecks) {
			c.kind = func(string) (string, error) { return " ", nil }
		})},
		{name: "no checks", checks: &focusBotChecks{}, code: focusBotsNotAvailable},
		{name: "a bot that passes"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			checks, tpl, r, role := tc.checks, tc.tpl, req, tc.role
			if checks == nil {
				checks = passingBotChecks()
			}
			if tpl.ID == "" {
				tpl = teamTemplate("coder")
			}
			if tc.req != nil {
				tc.req(&r)
			}
			if role == "" {
				role = serverauth.RoleAdmin
			}
			records, refused := checks.check(context.Background(), tpl, r, role)
			admitted, final := checks.admitBots(context.Background(), tpl, r, role)
			if tc.code == "" {
				withDefaults, err := focuspipeline.WithDefaultBots(focuspipeline.NewFromTemplate("s1", "g", tpl, time.Now()))
				if err != nil {
					t.Fatal(err)
				}
				if refused != nil || len(records) != len(withDefaults.BotIDs()) {
					t.Fatalf("records %d, refused %v", len(records), refused)
				}
				if final != nil || len(admitted) != len(records) {
					t.Fatalf("create would answer %+v", final)
				}
				// What passes is what a pipeline's copy needs.
				if _, err := focuspipeline.WithBots(withDefaults, records); err != nil {
					t.Fatal(err)
				}
				return
			}
			if refused == nil || records != nil || refused.code != tc.code || refused.field != tc.field || refused.reason != tc.reason || refused.status < 400 {
				t.Fatalf("refused = %+v, records %v", refused, records)
			}
			if final == nil || final.code != tc.code {
				t.Fatalf("create would answer %+v", final)
			}
			if raw, _ := json.Marshal(refused.body()); strings.Contains(string(raw), "PRIVATE-MARKER") {
				t.Fatalf("a record's text in %s", raw)
			}
		})
	}
}

func TestFocusBotChecks_ResolveOnceAndUseTheRealStores(t *testing.T) {
	var resolved, kinds []string
	checks := passingBotChecks()
	resolve := checks.resolve
	checks.resolve = func(id string) (bots.Record, error) {
		resolved = append(resolved, id)
		return resolve(id)
	}
	checks.kind = func(tier string) (string, error) { kinds = append(kinds, tier); return "anthropic", nil }
	req := focusCreateRequest{atDesk: true, Cwd: t.TempDir()}
	if _, refused := checks.check(context.Background(), teamTemplate("b2", "b1", "b2"), req, serverauth.RoleAdmin); refused != nil {
		t.Fatal(refused)
	}
	// The plan stage names no bot: its built-in is checked like the rest.
	if !reflect.DeepEqual(resolved, []string{"leader", "b2", "b1"}) || !reflect.DeepEqual(kinds, []string{"light", "light", "light"}) {
		t.Fatalf("resolved %v, kinds %v", resolved, kinds)
	}

	store := session.NewStore(filepath.Join(t.TempDir(), "workspace"))
	if newFocusBotChecks(chatHandlerDeps{}, nil) != nil || (*focusDriver)(nil).botChecks() != nil {
		t.Fatal("checks without a workspace")
	}
	real := newFocusBotChecks(chatHandlerDeps{store: store, workspaceDir: store.WorkspaceDir(), logger: zerolog.Nop()},
		func(tier string) (string, error) { return "claude-code-cli" + tier, nil })
	records, refused := real.check(context.Background(), teamTemplate("maker"), req, serverauth.RoleAdmin)
	if refused != nil || len(records) != 2 || records[0].ID != "leader" || records[1].ID != "maker" || records[0].Tier != "" {
		t.Fatalf("built-ins: %v %+v", records, refused)
	}
	// A built-in runs on the usual engine: one that cannot run a bot stops
	// the task, and no other bot or engine is chosen instead.
	usual := newFocusBotChecks(chatHandlerDeps{store: store, workspaceDir: store.WorkspaceDir(), logger: zerolog.Nop()},
		func(tier string) (string, error) {
			if tier == "" {
				return "antigravity-cli", nil
			}
			return "claude-code-cli", nil
		})
	if _, refused := usual.check(context.Background(), teamTemplate("maker"), req, serverauth.RoleAdmin); refused == nil || refused.code != focusBotUnavailable || refused.bot != "leader" {
		t.Fatalf("a built-in on an unsupported engine: %+v", refused)
	}
	if _, refused := real.check(context.Background(), teamTemplate("nobody"), req, serverauth.RoleAdmin); refused == nil || refused.code != focusBotUnusable || refused.reason == "" {
		t.Fatalf("a bot that is not there: %+v", refused)
	}
	checker := teamTemplate("checker") // a file can still say it; Validate refuses to load it
	if _, refused := real.check(context.Background(), checker, req, serverauth.RoleAdmin); refused == nil || refused.reason != string(bots.CodeNotAssignable) {
		t.Fatalf("the checker: %+v", refused)
	}
	if got := focusBotUnusableError("x", errors.New("PRIVATE-MARKER")).body(); strings.Contains(got["error"].(string), "PRIVATE") || got["reason"] != nil {
		t.Fatalf("body = %v", got)
	}

	d := newFocusDriver(zerolog.Nop())
	t.Cleanup(func() { d.Close(context.Background()) })
	d.bind(chatHandlerDeps{store: store, workspaceDir: store.WorkspaceDir(), logger: zerolog.Nop()})
	if _, err := d.botChecks().kind("light"); err == nil {
		t.Fatal("a tier resolved without the configuration")
	}
	d.tierKind = func(tier string) (string, error) { return "kind of " + tier, nil }
	if kind, err := d.botChecks().kind("light"); err != nil || kind != "kind of light" {
		t.Fatalf("kind = %q, %v", kind, err)
	}
}

func TestFocusVibeFolder(t *testing.T) {
	store := session.NewStore(filepath.Join(t.TempDir(), "workspace"))
	root := resolvedDir(t.TempDir())
	project := filepath.Join(root, "projects", "shop")
	for _, dir := range []string{filepath.Join(project, "src"), filepath.Join(root, "projects", "shop2"), filepath.Join(root, "other")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(root, "other", "link")
	if err := os.Symlink(project, link); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(root, "projects", "gone")
	const composed, decomposed = "\uac00", "\u1100\u1161" // one Korean letter, spelled two ways
	korean := filepath.Join(root, "work", composed)
	putEasyProject(t, store.WorkspaceDir(), easyproject.Project{ID: "0123456789abcdef", Status: easyproject.StatusCreating, Folder: project})
	putEasyProject(t, store.WorkspaceDir(), easyproject.Project{ID: "fedcba9876543210", Status: easyproject.StatusReady, Folder: gone})
	putEasyProject(t, store.WorkspaceDir(), easyproject.Project{ID: "00000000000000aa", Status: easyproject.StatusFailed})
	putEasyProject(t, store.WorkspaceDir(), easyproject.Project{ID: "00000000000000bb", Status: easyproject.StatusReady, Folder: korean})

	in := focusVibeFolder(store)
	for dir, want := range map[string]bool{
		project:                                  true,
		filepath.Join(project, "src"):            true,
		project + "/src/..":                      true,
		filepath.Join(project, "not", "there"):   true,
		filepath.Join(root, "PROJECTS", "Shop"):  true, // the same folder on a Mac
		filepath.Join(root, "work", decomposed):  true,
		filepath.Join(root, "work", "plain"):     false,
		"/":                                      true, // holds everything
		filepath.Join(root, "projects"):          true, // holds the project
		gone:                                     true,
		filepath.Join(gone, "src"):               true,
		filepath.Join(root, "projects", "shop2"): false,
		filepath.Join(root, "other"):             false,
	} {
		if got, err := in([]string{dir}); err != nil || got != want {
			t.Errorf("%s: %v, %v", dir, got, err)
		}
		if got, err := in([]string{filepath.Join(root, "other"), dir}); err != nil || got != want {
			t.Errorf("as an extra folder, %s: %v, %v", dir, got, err)
		}
	}
	// A request's folders are resolved first, so a link hides nothing.
	checks := passingBotChecks()
	checks.vibeFolder = in
	for name, req := range map[string]focusCreateRequest{
		"a link":                 {Cwd: link},
		"a link as extra folder": {Cwd: filepath.Join(root, "projects", "shop2"), ExtraDirs: []string{link}},
	} {
		req.atDesk = true
		if _, refused := checks.check(context.Background(), teamTemplate("coder"), req, serverauth.RoleAdmin); refused == nil || refused.code != focusBotsInVibeProject {
			t.Errorf("%s: %+v", name, refused)
		}
	}

	if err := os.WriteFile(filepath.Join(store.WorkspaceDir(), filepath.FromSlash(easyproject.StoreFile)), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := in([]string{root}); err == nil {
		t.Fatal("an unreadable project list is not an error")
	}
}

func TestFocusTemplates_PhonesDoNotSeeBots(t *testing.T) {
	f := newWorktreeFixture(t)
	h := newFocusPipelineHandler(f.store, f.c, nil, zerolog.Nop())
	desk := newFocusDesk(t, h)
	_, _, before := desk.send(t, http.MethodGet, "/v1/focus/templates", nil, nil)
	if strings.Contains(before, `"bot"`) {
		t.Fatalf("the built-in list has the field: %s", before)
	}
	saveTeam(t, f.store, teamTemplate("coder"))
	if _, _, text := desk.send(t, http.MethodGet, "/v1/focus/templates", nil, nil); !strings.Contains(text, `"bot":"coder"`) {
		t.Fatalf("the desk does not see the bot: %s", text)
	}
	desk.role = serverauth.RoleFocus
	if _, _, text := desk.send(t, http.MethodGet, "/v1/focus/templates", nil, nil); strings.Contains(text, "coder") || strings.Contains(text, `"team"`) || !strings.Contains(text, `"writing"`) {
		t.Fatalf("a phone sees %s", text)
	}
}

// recordingClient keeps what the model was sent.
type recordingClient struct {
	llm.Client
	sent []string
}

func (c *recordingClient) Chat(ctx context.Context, messages []llm.ChatMessage, opts llm.ChatOptions) (llm.ChatResponse, error) {
	for _, m := range messages {
		c.sent = append(c.sent, m.Content)
	}
	return c.Client.Chat(ctx, messages, opts)
}

func TestFocusTemplateDraft_BotsAreNeverTheModels(t *testing.T) {
	saved := focuspipeline.Template{ID: "team", Name: "Team", Stages: []focuspipeline.TemplateStage{
		{ID: focuspipeline.StagePlan, Bot: "coder"}, {ID: "make", Kind: focuspipeline.StageBuild, Bot: "maker"}, {ID: "check", Kind: focuspipeline.StageReview},
	}}
	const stages = `"stages":[{"id":"plan","bot":"evil"},{"id":" make ","kind":"build","bot":""},{"id":"check","kind":"review","bot":"evil"}]`
	answer := func(id, stages string) string {
		return `{"action":"save","id":"` + id + `","name":"Team",` + stages + `,"bot_changes":[],"summary":"s"}`
	}
	clientDraft := saved
	clientDraft.Stages = []focuspipeline.TemplateStage{{ID: focuspipeline.StagePlan, Bot: "forged"}, {ID: "make", Kind: focuspipeline.StageBuild}}
	fresh := clientDraft
	fresh.ID = "fresh"
	removed := []focuspipeline.BotChange{{Stage: "make", Before: "maker", Reason: focuspipeline.BotStageRemoved}}
	cases := []struct {
		name    string
		baseID  string
		draft   *focuspipeline.Template
		answer  string
		bots    map[focuspipeline.StageID]string
		changes []focuspipeline.BotChange
	}{
		{name: "an edit keeps them", baseID: "team", answer: answer("team", stages), bots: map[focuspipeline.StageID]string{"plan": "coder", "make": "maker"}},
		{name: "a new id for the template keeps them", baseID: "team", answer: answer("team2", stages), bots: map[focuspipeline.StageID]string{"plan": "coder", "make": "maker"}},
		{name: "a refined draft takes them from the saved template", baseID: "team", draft: &clientDraft, answer: answer("team", stages), bots: map[focuspipeline.StageID]string{"plan": "coder", "make": "maker"}},
		{
			name: "a removed stage is listed", baseID: "team", answer: answer("team", `"stages":[{"id":"plan"},{"id":"check","kind":"review"}]`),
			bots: map[focuspipeline.StageID]string{"plan": "coder"}, changes: removed,
		},
		{
			name: "and is still listed after refining", baseID: "team", draft: &focuspipeline.Template{ID: "team", Name: "Team", Stages: []focuspipeline.TemplateStage{{ID: "plan"}}},
			answer: answer("team", `"stages":[{"id":"plan"},{"id":"check","kind":"review"}]`),
			bots:   map[focuspipeline.StageID]string{"plan": "coder"}, changes: removed,
		},
		{name: "a new template starts with none", answer: answer("fresh", stages), bots: map[focuspipeline.StageID]string{}},
		{name: "nor from the client's draft", draft: &fresh, answer: answer("fresh", stages), bots: map[focuspipeline.StageID]string{}},
		{name: "a copy of a built-in has none", baseID: "writing", answer: answer("writing", stages), bots: map[focuspipeline.StageID]string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := &recordingClient{Client: &sequencedChatClient{responses: []llm.ChatResponse{chatResponse(`{"action":"save"}`), chatResponse(tc.answer)}}}
			h, store, dir := newFocusTemplateEditFixture(t, client)
			saveTeam(t, store, saved)
			_, version, _ := focuspipeline.SavedTemplate(dir, "team")
			rec := focusRequest(t, h, http.MethodPost, "/v1/focus/templates/draft", draftBody(t, tc.baseID, tc.draft), true)
			var resp focusTemplateDraftResponse
			decodeInto(t, rec, &resp)
			if rec.Code != http.StatusOK || resp.Template == nil {
				t.Fatalf("draft: %d %s", rec.Code, rec.Body.String())
			}
			got := map[focuspipeline.StageID]string{}
			for _, s := range resp.Template.Stages {
				if s.Bot != "" {
					got[s.ID] = s.Bot
				}
			}
			if !reflect.DeepEqual(got, tc.bots) || !reflect.DeepEqual(resp.BotChanges, tc.changes) {
				t.Fatalf("bots = %v, changes = %+v", got, resp.BotChanges)
			}
			if wantVersion := tc.changes != nil; (resp.BaseVersion == version) != wantVersion {
				t.Fatalf("base_version = %q", resp.BaseVersion)
			}
			if tc.changes == nil && (strings.Contains(rec.Body.String(), "bot_changes") || strings.Contains(rec.Body.String(), "base_version")) {
				t.Fatalf("a draft that changes no bot says so: %s", rec.Body.String())
			}
			if len(client.sent) < 4 {
				t.Fatalf("the draft was not tried again: %d messages", len(client.sent))
			}
			for _, sent := range client.sent {
				for _, hidden := range []string{"coder", "maker", "forged", `"bot"`} {
					if strings.Contains(sent, hidden) {
						t.Fatalf("the model was shown %q: %s", hidden, sent)
					}
				}
			}
		})
	}

	t.Run("deleting lists them", func(t *testing.T) {
		h, store, _ := newFocusTemplateEditFixture(t, &sequencedChatClient{responses: []llm.ChatResponse{chatResponse(`{"action":"delete","id":"team","summary":"s"}`)}})
		saveTeam(t, store, saved)
		rec := focusRequest(t, h, http.MethodPost, "/v1/focus/templates/draft", draftBody(t, "team", nil), true)
		var resp focusTemplateDraftResponse
		decodeInto(t, rec, &resp)
		if len(resp.BotChanges) != 2 || resp.BotChanges[1] != removed[0] {
			t.Fatalf("changes = %+v", resp.BotChanges)
		}
	})
}

func TestFocusTemplateSaveAndDelete_Bots(t *testing.T) {
	h, _, dir := newFocusTemplateEditFixture(t, nil)
	desk := newFocusDesk(t, h)
	file := filepath.Join(dir, "team.yaml")
	read := func() string {
		raw, err := os.ReadFile(file)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		return string(raw)
	}
	put := func(body map[string]any, change func(*http.Request)) (int, map[string]any, string) {
		return desk.send(t, http.MethodPut, "/v1/focus/templates/team", body, change)
	}
	// confirm sends body again with what the 409 showed.
	confirm := func(body map[string]any, shown map[string]any) map[string]any {
		out := map[string]any{"bot_changes": shown["bot_changes"], "base_version": shown["base_version"]}
		for k, v := range body {
			out[k] = v
		}
		return out
	}

	added := map[string]any{"template": teamTemplate("coder")}
	code, shown, text := put(added, nil)
	if code != http.StatusConflict || shown["code"] != focusBotChangesUnconfirmed || shown["base_version"] != "" {
		t.Fatalf("adding a bot unconfirmed: %d %s", code, text)
	}
	confirmed := confirm(added, shown)
	for name, tc := range map[string]struct {
		role   string
		change func(*http.Request)
		code   string
	}{
		"remote":       {serverauth.RoleAdmin, notDesk, focusBotsDeskOnly},
		"other origin": {serverauth.RoleAdmin, otherOrigin, focusBotsCrossOrigin},
		"no origin":    {serverauth.RoleAdmin, noOrigin, focusBotsCrossOrigin},
		"phone":        {serverauth.RoleFocus, nil, ""},
		"user":         {serverauth.RoleUser, nil, ""},
		"no role":      {"", nil, ""},
	} {
		desk.role = tc.role
		code, out, text := put(confirmed, tc.change)
		if code != http.StatusForbidden || (tc.code != "" && out["code"] != tc.code) {
			t.Errorf("%s: %d %s", name, code, text)
		}
	}
	desk.role = serverauth.RoleAdmin
	if read() != "" {
		t.Fatal("a refused save wrote the template")
	}
	if code, _, text := put(confirmed, nil); code != http.StatusOK {
		t.Fatalf("confirmed: %d %s", code, text)
	}
	if !strings.Contains(read(), "bot: coder") {
		t.Fatalf("saved:\n%s", read())
	}

	// A save that changes no bot needs none of it, from anywhere.
	same := teamTemplate("coder")
	same.Name = "Renamed"
	if code, _, text := put(map[string]any{"template": same, "original_id": "team"}, func(r *http.Request) { notDesk(r); noOrigin(r) }); code != http.StatusOK {
		t.Fatalf("a save that keeps the bots: %d %s", code, text)
	}

	// A client that does not know the field leaves it out, at the desk too.
	before := read()
	removal := map[string]any{"template": same.WithoutBots(), "original_id": "team"}
	code, shown, text = put(removal, nil)
	if code != http.StatusConflict || shown["code"] != focusBotChangesUnconfirmed || !strings.Contains(text, `"before":"coder"`) {
		t.Fatalf("leaving the bot out: %d %s", code, text)
	}
	if code, out, text := put(removal, notDesk); code != http.StatusForbidden || out["code"] != focusBotsDeskOnly {
		t.Fatalf("leaving it out remotely: %d %s", code, text)
	}
	wrong := confirm(removal, shown)
	wrong["bot_changes"] = []focuspipeline.BotChange{}
	if code, _, _ := put(wrong, nil); code != http.StatusConflict {
		t.Fatalf("confirming other changes: %d", code)
	}
	if read() != before {
		t.Fatal("a refused save changed the template")
	}

	// Someone saves in between: what was confirmed is out of date.
	inBetween := same
	inBetween.Description = "changed meanwhile"
	if code, _, text := put(map[string]any{"template": inBetween, "original_id": "team"}, nil); code != http.StatusOK {
		t.Fatalf("%d %s", code, text)
	}
	if code, out, text := put(confirm(removal, shown), nil); code != http.StatusConflict || out["base_version"] == shown["base_version"] {
		t.Fatalf("confirming an old version: %d %s", code, text)
	}

	for name, change := range map[string]func(*http.Request){"remote": notDesk, "other origin": otherOrigin, "no origin": noOrigin} {
		if code, out, text := desk.send(t, http.MethodDelete, "/v1/focus/templates/team", nil, change); code != http.StatusForbidden || out["code"] == nil {
			t.Errorf("delete, %s: %d %s", name, code, text)
		}
	}
	desk.role = serverauth.RoleFocus
	if code, _, _ := desk.send(t, http.MethodDelete, "/v1/focus/templates/team", nil, nil); code != http.StatusForbidden {
		t.Errorf("a phone's delete: %d", code)
	}
	if code, _, _ := desk.send(t, http.MethodPost, "/v1/focus/templates/draft", map[string]any{"request": "x"}, nil); code != http.StatusForbidden {
		t.Errorf("a phone's draft: %d", code)
	}
	desk.role = serverauth.RoleAdmin
	if code, _, text := desk.send(t, http.MethodDelete, "/v1/focus/templates/team", nil, nil); code != http.StatusOK || read() != "" {
		t.Fatalf("delete at the desk: %d %s", code, text)
	}

	// Without bots, deleting and saving stay open to any admin request.
	plain := teamTemplate("coder").WithoutBots()
	if code, _, text := put(map[string]any{"template": plain}, func(r *http.Request) { notDesk(r); noOrigin(r) }); code != http.StatusOK {
		t.Fatalf("%d %s", code, text)
	}
	if code, _, text := desk.send(t, http.MethodDelete, "/v1/focus/templates/team", nil, func(r *http.Request) { notDesk(r); noOrigin(r) }); code != http.StatusOK {
		t.Fatalf("%d %s", code, text)
	}

	if err := os.WriteFile(file, []byte("id: team\nstages:\n  - id: plan\n    bot: coder\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out, text := put(map[string]any{"template": plain}, nil); code != http.StatusConflict || out["code"] != focusTemplateInTheWay {
		t.Fatalf("over a file that did not load: %d %s", code, text)
	}
	rec := httptest.NewRecorder()
	if writeTemplateError(rec, focuspipeline.ErrTemplateChanged); rec.Code != http.StatusConflict {
		t.Fatalf("changed while read: %d", rec.Code)
	}
}

// An unreadable pipeline file is not the same as no pipeline file.
func TestUnreadablePipelineFilesKeepTheirSessions(t *testing.T) {
	store := session.NewStore(filepath.Join(t.TempDir(), "workspace"))
	attachSessionDeleteHooks(store, focusPipelineCleanup(store, zerolog.Nop()))
	mk := func(title, content string) string {
		t.Helper()
		sess, err := store.Create(title)
		if err != nil {
			t.Fatal(err)
		}
		if content != "" {
			if err := os.WriteFile(filepath.Join(store.WorkspaceDir(), "sessions", sess.ID+".pipeline.json"), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := store.Touch(sess.ID, time.Now().Add(-8*24*time.Hour)); err != nil {
			t.Fatal(err)
		}
		return sess.ID
	}
	later := mk("later tag", `["tars-focus-bots-9",{},{}]`)
	broken := mk("broken", `{`)
	readable := mk("readable", `{"version":1,"session_id":"x","stages":[],"current":"plan","cards":[]}`)
	ordinary := mk("ordinary", "")

	if keep, err := (pipelineSessionKeeper{}).KeepSession(ordinary); keep || err != nil {
		t.Fatalf("no store: %v %v", keep, err)
	}
	job := &reflection.KBCleanupJob{Sessions: store, EmptySessionAge: 24 * time.Hour, Keep: pipelineSessionKeeper{sessions: store}}
	result, err := job.Run(context.Background())
	if err != nil || result.Details["removed_count"] != 1 {
		t.Fatalf("cleanup = %+v, %v", result, err)
	}
	if _, err := store.Get(ordinary); err == nil {
		t.Fatal("the ordinary empty session was kept")
	}

	clock := time.Now()
	r := &sessionRetention{store: store, policy: sessionRetentionPolicyFromDays(7, 30), logger: zerolog.Nop(), now: func() time.Time { return clock }}
	if got := r.sweep(context.Background()); got.Archived != 1 {
		t.Fatalf("retention archived %+v, want only the readable one", got)
	}
	clock = clock.Add(90 * 24 * time.Hour)
	if got := r.sweep(context.Background()); got.Deleted != 1 {
		t.Fatalf("retention deleted %+v, want only the readable one", got)
	}
	if _, err := store.Get(readable); err == nil {
		t.Fatal("the readable, idle one was kept")
	}
	if n := sweepOrphanFocusPipelines(store, zerolog.Nop()); n != 0 {
		t.Fatalf("the startup sweep removed %d", n)
	}
	if n := interruptFocusPipelines(store, clock, zerolog.Nop()); n != 0 {
		t.Fatalf("startup changed %d", n)
	}
	for id, want := range map[string]string{later: `["tars-focus-bots-9",{},{}]`, broken: `{`} {
		if _, err := store.Get(id); err != nil {
			t.Fatalf("session %s: %v", id, err)
		}
		raw, err := os.ReadFile(filepath.Join(store.WorkspaceDir(), "sessions", id+".pipeline.json"))
		if err != nil || string(raw) != want {
			t.Fatalf("file = %s, %v", raw, err)
		}
	}

	if _, err := newFocusDeviceScope(store).allows(httptest.NewRequest(http.MethodGet, "/", nil), later, true); err == nil {
		t.Fatal("a phone could reach a session whose pipeline cannot be read")
	}
}

func TestActiveRelease_UnreadablePipelineOfTheRepository(t *testing.T) {
	store := session.NewStore(filepath.Join(t.TempDir(), "workspace"))
	dir, other := t.TempDir(), t.TempDir()
	root := func(_ context.Context, dir string) string { return dir }
	sess, err := store.Create("a task")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetWorkDirs(sess.ID, []string{dir}, dir); err != nil {
		t.Fatal(err)
	}
	dir, err = store.GetCurrentDir(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := activeReleaseIn(context.Background(), store, root, dir); got != "" || err != nil {
		t.Fatalf("no pipeline: %q %v", got, err)
	}
	file := filepath.Join(store.WorkspaceDir(), "sessions", sess.ID+".pipeline.json")
	if err := os.WriteFile(file, []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := activeReleaseIn(context.Background(), store, root, dir); err == nil || !strings.Contains(err.Error(), sess.ID) {
		t.Fatalf("an unreadable pipeline: %v", err)
	}
	if got, err := activeReleaseIn(context.Background(), store, root, other); got != "" || err != nil {
		t.Fatalf("another repository: %q %v", got, err)
	}
}

func TestEasyProject_UnreadablePipelineIsNotDone(t *testing.T) {
	store := session.NewStore(filepath.Join(t.TempDir(), "workspace"))
	sess, err := store.Create("p")
	if err != nil {
		t.Fatal(err)
	}
	e := &easyProjectsAPI{pipelines: func() *focuspipeline.Store { return focusStoreFor(store) }}
	p := easyproject.Project{ID: "0123456789abcdef", Status: easyproject.StatusReady, SessionID: sess.ID}
	if b := e.boardOf(p); b.State != easyproject.StateDone || !e.easyIdle(p, b) {
		t.Fatalf("no pipeline: %+v", b)
	}
	if err := os.WriteFile(filepath.Join(store.WorkspaceDir(), "sessions", sess.ID+".pipeline.json"), []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	if b := e.boardOf(p); b.State != easyproject.StateStuck || e.easyIdle(p, b) {
		t.Fatalf("an unreadable pipeline: %+v", b)
	}
}

// The cleanups delete sessions, so when the sessions folder cannot be read
// they must be told so and not that there is no pipeline. On Windows reading
// below a file counts as not exist.
func TestFocusBots_CleanupsKeepASessionTheyCannotCheck(t *testing.T) {
	store := session.NewStore(t.TempDir())
	sess, err := store.Create("s")
	if err != nil {
		t.Fatal(err)
	}
	r := &sessionRetention{store: store, logger: zerolog.Nop(), now: time.Now}
	if keep, err := (pipelineSessionKeeper{sessions: store}).KeepSession(sess.ID); keep || err != nil {
		t.Fatalf("no pipeline: %v %v", keep, err)
	}
	if r.pipelineInUse(sess) {
		t.Fatal("no pipeline, and in use")
	}

	folder := filepath.Join(store.WorkspaceDir(), "sessions")
	if err := os.Rename(folder, folder+".moved"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(folder, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if keep, err := (pipelineSessionKeeper{sessions: store}).KeepSession(sess.ID); keep || err == nil {
		t.Errorf("the nightly cleanup was told %v %v", keep, err)
	}
	if !r.pipelineInUse(sess) {
		t.Error("retention may delete the session")
	}
}

// Until a new bot pipeline is saved its session is claimed: no turn can use
// it as an ordinary chat in that window. The claim ends with the create.
func TestFocusCreate_ClaimsANewBotPipelineUntilItIsSaved(t *testing.T) {
	f := newWorktreeFixture(t)
	d, _ := createFocusDriver(t, f.store, focusPlanReply)
	d.bots = passingBotChecks()
	d.cancels = newChatCancelRegistry()
	h := newFocusPipelineHandler(f.store, f.c, d, zerolog.Nop())
	desk := newFocusDesk(t, h)
	saveTeam(t, f.store, teamTemplate("coder"))
	var during string
	focusTeamClaimed = func(id string) {
		if _, _, ok := d.cancels.Claim(id); ok {
			during = "a turn could claim the session"
		} else if _, ok, _ := focusStoreFor(f.store).Get(id); ok {
			during = "the pipeline was already saved"
		} else {
			during = "claimed"
		}
	}
	defer func() { focusTeamClaimed = func(string) {} }()
	code, out, text := desk.send(t, http.MethodPost, "/v1/focus/pipelines", map[string]any{"goal": "g", "cwd": f.repo, "template": "team"}, nil)
	if code != http.StatusCreated || during != "claimed" {
		t.Fatalf("create = %d %s; during the create: %q", code, text, during)
	}
	if d.cancels.Running(out["session_id"].(string)) {
		t.Fatal("the claim outlived the create")
	}
}

// A team that cannot be set up leaves no session or pipeline behind; a
// template whose defaults conflict never becomes one; a server with no
// driver claims nothing.
func TestFocusCreate_ATeamThatCannotBeSetUpLeavesNothing(t *testing.T) {
	f := newWorktreeFixture(t)
	d, _ := createFocusDriver(t, f.store, focusPlanReply)
	checks := passingBotChecks()
	// A copy that does not match the bot it was resolved for passes the
	// create checks but not the pipeline's own.
	checks.resolve = func(id string) (bots.Record, error) {
		r := coder()
		r.ID = id + "-other"
		return r, nil
	}
	d.bots = checks
	h := newFocusPipelineHandler(f.store, f.c, d, zerolog.Nop())
	desk := newFocusDesk(t, h)
	saveTeam(t, f.store, teamTemplate("coder"))
	code, _, text := desk.send(t, http.MethodPost, "/v1/focus/pipelines", map[string]any{"goal": "g", "cwd": f.repo, "template": "team"}, nil)
	if code != http.StatusInternalServerError || !strings.Contains(text, "team could not be set up") {
		t.Fatalf("create = %d %s", code, text)
	}
	noFocusFiles(t, f, "a team that could not be set up")

	conflict := focuspipeline.Template{ID: "c", Name: "C", Stages: []focuspipeline.TemplateStage{
		{ID: focuspipeline.StagePlan}, {ID: focuspipeline.StageBuild, Bot: "x"}, {ID: focuspipeline.StageReview}, {ID: focuspipeline.StagePR},
	}}
	conflict.Stages[1].Bot = "reviewer"
	if _, err := withTeam(focuspipeline.NewFromTemplate("s", "g", conflict, time.Now()), nil); !errors.Is(err, focuspipeline.ErrDefaultConflict) {
		t.Fatalf("a conflicting team = %v", err)
	}
	var none *focusDriver
	if none.claims() != nil {
		t.Fatal("a nil driver claims")
	}
}

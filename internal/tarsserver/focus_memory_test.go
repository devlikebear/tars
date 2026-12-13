package tarsserver

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/devmemory"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/devlikebear/tars/internal/session"
	"github.com/rs/zerolog"
)

type memoryFixture struct {
	api        *focusMemoryAPI
	handler    http.Handler
	workspace  string
	configPath string
	repo       string
	key        string
	store      *session.Store
	driver     *focusDriver

	mu     sync.Mutex
	opened []focusCreateRequest
}

func memorySource(id string, i int) devmemory.MemorySource {
	return devmemory.MemorySource{
		NoteID: id + "-n" + string(rune('0'+i)), Tool: devmemory.ToolClaudeCode,
		SessionID: id + "-s" + string(rune('0'+i)), SessionEnd: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC),
		Quote: "we always run make test before pushing anything",
	}
}

func newMemoryFixture(t *testing.T) *memoryFixture {
	t.Helper()
	isolateGitEnv(t)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(t.TempDir(), "claude"))
	ws := t.TempDir()
	repo := filepath.Join(t.TempDir(), "app")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if resolved, err := filepath.EvalSymlinks(repo); err == nil {
		repo = resolved
	}
	configPath := filepath.Join(ws, "config", "tars.config.yaml")
	if err := config.PatchYAML(configPath, map[string]any{"dev_memory_repos_json": []string{repo}}); err != nil {
		t.Fatal(err)
	}
	runtime, err := config.Load(configPath)
	if err != nil {
		t.Fatal(err)
	}
	config.SetWorkspaceDir(&runtime, ws)
	key := devmemory.RepoKey(repo)
	pit := devmemory.Memory{ID: "m_pit", Kind: "pitfall", Text: "Run make test before pushing.", State: devmemory.StateConfirmed,
		Sources: []devmemory.MemorySource{memorySource("m_pit", 1), memorySource("m_pit", 2)}}
	cand := devmemory.Memory{ID: "m_cand", Kind: "convention", Text: "Use kebab-case branches.", State: devmemory.StateCandidate,
		Sources: []devmemory.MemorySource{memorySource("m_cand", 1)}}
	if err := devmemory.SaveMemory(ws, key, devmemory.MemoryFile{Version: 1, Memories: []devmemory.Memory{pit, cand}}); err != nil {
		t.Fatal(err)
	}
	dev := devmemory.Memory{ID: "d_a", Kind: "preference", Text: "Short replies.", State: devmemory.StateConfirmed, RepoKeys: []string{key}}
	if err := devmemory.SaveMemory(ws, devmemory.DeveloperKey, devmemory.MemoryFile{Version: 1, Memories: []devmemory.Memory{dev}}); err != nil {
		t.Fatal(err)
	}
	store := session.NewStore(ws)
	d := newFocusDriver(zerolog.Nop())
	t.Cleanup(func() { d.Close(context.Background()) })
	d.sessions = store
	f := &memoryFixture{workspace: ws, configPath: configPath, repo: repo, key: key, store: store, driver: d}
	d.openPipeline = func(_ context.Context, req focusCreateRequest) (string, error) {
		sess, err := store.Create("promotion")
		if err != nil {
			return "", err
		}
		p := focuspipeline.New(sess.ID, req.Goal, time.Now())
		p.MemoryFrom = req.memoryFrom
		if err := focusStoreFor(store).Save(p); err != nil {
			return "", err
		}
		f.mu.Lock()
		f.opened = append(f.opened, req)
		f.mu.Unlock()
		return sess.ID, nil
	}
	turns := newDevMemoryTurns(ws, false, zerolog.Nop())
	f.api = &focusMemoryAPI{
		workspace: ws, configPath: configPath, runtime: runtime, turns: turns, driver: d,
		topLevel: func(string) (string, bool) { return "", false }, logger: zerolog.Nop(), now: time.Now,
	}
	f.handler = f.api.routes()
	return f
}

func (f *memoryFixture) do(t *testing.T, role, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	r := httptest.NewRequest(method, path, bytes.NewReader(raw))
	r = r.WithContext(serverauth.WithRoleContext(r.Context(), role))
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, r)
	return w
}

func decodeBody(t *testing.T, w *httptest.ResponseRecorder, dst any) {
	t.Helper()
	if err := json.Unmarshal(w.Body.Bytes(), dst); err != nil {
		t.Fatalf("decode %q: %v", w.Body.String(), err)
	}
}

func TestFocusMemoryRoutesNeedAdmin(t *testing.T) {
	f := newMemoryFixture(t)
	routes := []struct{ method, path string }{
		{http.MethodGet, "/v1/focus/memory"},
		{http.MethodGet, "/v1/focus/memory/items?repo=_developer"},
		{http.MethodPatch, "/v1/focus/memory/items/m_pit"},
		{http.MethodDelete, "/v1/focus/memory/items/m_pit?repo=_developer"},
		{http.MethodPost, "/v1/focus/memory/items/m_pit/promote"},
		{http.MethodPut, "/v1/focus/memory/settings"},
		{http.MethodGet, "/v1/focus/memory/recall?q=why"},
	}
	for _, role := range []string{serverauth.RoleUser, serverauth.RoleFocus, ""} {
		for _, rt := range routes {
			if w := f.do(t, role, rt.method, rt.path, map[string]any{"repo": f.repo, "pinned": true}); w.Code != http.StatusForbidden {
				t.Fatalf("%q %s %s = %d", role, rt.method, rt.path, w.Code)
			}
		}
	}
	if _, err := devmemory.FindMemory(f.workspace, f.key, "m_pit"); err != nil {
		t.Fatal("a refused request changed memory")
	}
}

func TestFocusMemoryOverviewAndItems(t *testing.T) {
	f := newMemoryFixture(t)
	if err := devmemory.AppendRun(f.workspace, devmemory.RunRecord{At: time.Now(), Trigger: "nightly", SessionsRead: 4, NotesKept: 2}); err != nil {
		t.Fatal(err)
	}
	w := f.do(t, serverauth.RoleAdmin, http.MethodGet, "/v1/focus/memory", nil)
	var ov struct {
		Enabled bool `json:"enabled"`
		Repos   []struct {
			Root       string               `json:"root"`
			Name       string               `json:"name"`
			Confirmed  int                  `json:"confirmed"`
			Candidates int                  `json:"candidates"`
			LastRun    *devmemory.RunRecord `json:"last_run"`
		} `json:"repos"`
		Developer struct {
			Confirmed int `json:"confirmed"`
		} `json:"developer"`
		Configured struct {
			Repos []string `json:"repos"`
		} `json:"configured"`
	}
	decodeBody(t, w, &ov)
	if w.Code != http.StatusOK || ov.Enabled || len(ov.Repos) != 1 || ov.Repos[0].Root != f.repo || ov.Repos[0].Name != "app" ||
		ov.Repos[0].Confirmed != 1 || ov.Repos[0].Candidates != 1 || ov.Repos[0].LastRun == nil || ov.Repos[0].LastRun.SessionsRead != 4 ||
		ov.Developer.Confirmed != 1 || len(ov.Configured.Repos) != 1 {
		t.Fatalf("overview %d %s", w.Code, w.Body.String())
	}

	var items struct {
		Items []memoryItemView `json:"items"`
	}
	w = f.do(t, serverauth.RoleAdmin, http.MethodGet, "/v1/focus/memory/items?repo="+f.repo, nil)
	decodeBody(t, w, &items)
	if len(items.Items) != 1 || items.Items[0].ID != "m_pit" || items.Items[0].Sessions != 2 || len(items.Items[0].Sources) != 2 ||
		items.Items[0].Sources[0].Quote == "" {
		t.Fatalf("items %s", w.Body.String())
	}
	w = f.do(t, serverauth.RoleAdmin, http.MethodGet, "/v1/focus/memory/items?all=1&repo="+f.repo, nil)
	decodeBody(t, w, &items)
	if len(items.Items) != 2 {
		t.Fatalf("all %s", w.Body.String())
	}
	w = f.do(t, serverauth.RoleAdmin, http.MethodGet, "/v1/focus/memory/items?repo=_developer", nil)
	decodeBody(t, w, &items)
	if len(items.Items) != 1 || items.Items[0].ID != "d_a" {
		t.Fatalf("developer %s", w.Body.String())
	}
	for _, repo := range []string{"", "app", filepath.Join(t.TempDir(), "other"), f.repo + "/.."} {
		if w := f.do(t, serverauth.RoleAdmin, http.MethodGet, "/v1/focus/memory/items?repo="+repo, nil); w.Code != http.StatusNotFound {
			t.Fatalf("repo %q = %d", repo, w.Code)
		}
	}
}

func TestFocusMemoryPinAndForget(t *testing.T) {
	f := newMemoryFixture(t)
	admin := serverauth.RoleAdmin
	if w := f.do(t, admin, http.MethodPatch, "/v1/focus/memory/items/m_cand", map[string]any{"repo": f.repo}); w.Code != http.StatusBadRequest {
		t.Fatalf("no pinned = %d", w.Code)
	}
	if w := f.do(t, admin, http.MethodPatch, "/v1/focus/memory/items/m_cand", map[string]any{"repo": "_developer", "pinned": true}); w.Code != http.StatusNotFound {
		t.Fatalf("wrong repo = %d", w.Code)
	}
	if w := f.do(t, admin, http.MethodPatch, "/v1/focus/memory/items/m_cand", map[string]any{"repo": "/nowhere", "pinned": true}); w.Code != http.StatusNotFound {
		t.Fatalf("not a target = %d", w.Code)
	}
	w := f.do(t, admin, http.MethodPatch, "/v1/focus/memory/items/m_cand", map[string]any{"repo": f.repo, "pinned": true})
	var pinned struct {
		Item memoryItemView `json:"item"`
	}
	decodeBody(t, w, &pinned)
	if w.Code != http.StatusOK || !pinned.Item.Pinned || pinned.Item.State != devmemory.StateConfirmed {
		t.Fatalf("pin %d %s", w.Code, w.Body.String())
	}
	w = f.do(t, admin, http.MethodPatch, "/v1/focus/memory/items/m_cand", map[string]any{"repo": f.repo, "pinned": false})
	decodeBody(t, w, &pinned)
	if w.Code != http.StatusOK || pinned.Item.Pinned {
		t.Fatalf("unpin %d %s", w.Code, w.Body.String())
	}

	if w := f.do(t, admin, http.MethodDelete, "/v1/focus/memory/items/m_pit?repo=_developer", nil); w.Code != http.StatusNotFound {
		t.Fatalf("forget in the wrong repo = %d", w.Code)
	}
	w = f.do(t, admin, http.MethodDelete, "/v1/focus/memory/items/m_pit?repo="+f.repo, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"memories":1`) {
		t.Fatalf("forget %d %s", w.Code, w.Body.String())
	}
	forgotten, err := devmemory.LoadForgotten(f.workspace)
	if err != nil || !forgotten[devmemory.Fingerprint("Run make test before pushing.")] {
		t.Fatalf("fingerprints %v %v", forgotten, err)
	}
	if w := f.do(t, admin, http.MethodDelete, "/v1/focus/memory/items/m_pit?repo="+f.repo, nil); w.Code != http.StatusNotFound {
		t.Fatalf("forget twice = %d", w.Code)
	}
}

func TestFocusMemorySettingsWriteConfigAndReportRestart(t *testing.T) {
	f := newMemoryFixture(t)
	admin := serverauth.RoleAdmin
	if w := f.do(t, admin, http.MethodPut, "/v1/focus/memory/settings", map[string]any{}); w.Code != http.StatusBadRequest {
		t.Fatalf("nothing = %d", w.Code)
	}
	if w := f.do(t, admin, http.MethodPut, "/v1/focus/memory/settings", map[string]any{"repos": []string{"relative"}}); w.Code != http.StatusBadRequest {
		t.Fatalf("relative repo = %d", w.Code)
	}
	other := filepath.Join(t.TempDir(), "other")
	w := f.do(t, admin, http.MethodPut, "/v1/focus/memory/settings", map[string]any{
		"enabled": true, "sources": map[string]any{"codex": false, "gemini": true}, "repos": []string{f.repo, other, f.repo},
	})
	var resp struct {
		Configured  memorySettingsView `json:"configured"`
		PendingKeys []string           `json:"pending_restart_keys"`
	}
	decodeBody(t, w, &resp)
	if w.Code != http.StatusOK || !resp.Configured.Enabled || resp.Configured.Sources.Codex || !resp.Configured.Sources.ClaudeCode ||
		!resp.Configured.Sources.Gemini || len(resp.Configured.Repos) != 2 {
		t.Fatalf("settings %d %s", w.Code, w.Body.String())
	}
	want := map[string]bool{"dev_memory_enabled": true, "dev_memory_sources_codex": true, "dev_memory_sources_gemini": true, "dev_memory_repos_json": true}
	if len(resp.PendingKeys) != len(want) {
		t.Fatalf("pending %v", resp.PendingKeys)
	}
	for _, k := range resp.PendingKeys {
		if !want[k] {
			t.Fatalf("pending %v", resp.PendingKeys)
		}
	}
	cfg, err := config.Load(f.configPath)
	if err != nil || !cfg.DevMemoryEnabled || cfg.DevMemoryCodex || !cfg.DevMemoryGemini || len(cfg.DevMemoryRepos) != 2 {
		t.Fatalf("config %+v %v", cfg.DevMemoryRepos, err)
	}
	// Writing back what runs now leaves nothing pending.
	w = f.do(t, admin, http.MethodPut, "/v1/focus/memory/settings", map[string]any{
		"enabled": false, "sources": map[string]any{"codex": true, "claude_code": true, "gemini": false}, "repos": []string{f.repo},
	})
	decodeBody(t, w, &resp)
	if w.Code != http.StatusOK || len(resp.PendingKeys) != 0 {
		t.Fatalf("back %d %s", w.Code, w.Body.String())
	}
	f.api.configPath = ""
	if w := f.do(t, admin, http.MethodPut, "/v1/focus/memory/settings", map[string]any{"enabled": true}); w.Code != http.StatusBadRequest {
		t.Fatalf("no config path = %d", w.Code)
	}
}

func TestFocusMemoryPromoteOnceThenInRepo(t *testing.T) {
	f := newMemoryFixture(t)
	admin := serverauth.RoleAdmin
	if w := f.do(t, admin, http.MethodPost, "/v1/focus/memory/items/m_cand/promote", map[string]any{"repo": f.repo}); w.Code != http.StatusConflict ||
		!strings.Contains(w.Body.String(), "not_promotable") {
		t.Fatalf("candidate %d %s", w.Code, w.Body.String())
	}
	if w := f.do(t, admin, http.MethodPost, "/v1/focus/memory/items/d_a/promote", map[string]any{"repo": "_developer"}); w.Code != http.StatusConflict {
		t.Fatalf("developer %d", w.Code)
	}
	if w := f.do(t, admin, http.MethodPost, "/v1/focus/memory/items/m_none/promote", map[string]any{"repo": f.repo}); w.Code != http.StatusNotFound {
		t.Fatalf("unknown %d", w.Code)
	}
	w := f.do(t, admin, http.MethodPost, "/v1/focus/memory/items/m_pit/promote", map[string]any{"repo": f.repo})
	var resp struct {
		SessionID string         `json:"pipeline_session_id"`
		Item      memoryItemView `json:"item"`
	}
	decodeBody(t, w, &resp)
	if w.Code != http.StatusCreated || resp.SessionID == "" || resp.Item.Promoted == nil || !resp.Item.Promoted.Open ||
		resp.Item.Promoted.PipelineSessionID != resp.SessionID {
		t.Fatalf("promote %d %s", w.Code, w.Body.String())
	}
	if len(f.opened) != 1 {
		t.Fatalf("opened %d", len(f.opened))
	}
	req := f.opened[0]
	if req.memoryFrom == nil || req.memoryFrom.MemoryID != "m_pit" || req.memoryFrom.Repo != f.repo || req.Cwd != f.repo ||
		req.Isolate == nil || !*req.Isolate || !req.Start || req.Template != focuspipeline.DevTemplateID || req.GoalMode ||
		!strings.Contains(req.Goal, "Run make test before pushing.") || !strings.Contains(req.Goal, "CLAUDE.md") ||
		!strings.Contains(req.Goal, "AGENTS.md") || !strings.Contains(req.Goal, "we always run make test") {
		t.Fatalf("request %+v", req)
	}
	if w := f.do(t, admin, http.MethodPost, "/v1/focus/memory/items/m_pit/promote", map[string]any{"repo": f.repo}); w.Code != http.StatusConflict ||
		!strings.Contains(w.Body.String(), "promotion_open") {
		t.Fatalf("second %d %s", w.Code, w.Body.String())
	}
	if len(f.opened) != 1 {
		t.Fatal("a second pipeline was opened")
	}

	// The pipeline finishes merged: the memory is in the repository and
	// phase 4's selection leaves it out.
	if sel, _ := devmemory.SelectForRepo(f.workspace, f.repo); !strings.Contains(sel.Block, "Run make test before pushing.") {
		t.Fatalf("before merge %q", sel.Block)
	}
	prev, _, err := focusStoreFor(f.store).Get(resp.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	next, _, err := focusStoreFor(f.store).Get(resp.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	for i := range next.Stages {
		next.Stages[i].Status = focuspipeline.StatusDone
	}
	next.Current = focuspipeline.StageMerge
	next.PR = &focuspipeline.PRInfo{Number: 9, State: focuspipeline.PRStateMerged}
	if !focuspipeline.Finished(next) {
		t.Fatal("fixture pipeline is not finished")
	}
	f.driver.pipelineFinished(resp.SessionID, prev, next)
	m, _ := devmemory.FindMemory(f.workspace, f.key, "m_pit")
	if !m.InRepo {
		t.Fatalf("in_repo not set: %+v", m)
	}
	if sel, _ := devmemory.SelectForRepo(f.workspace, f.repo); strings.Contains(sel.Block, "Run make test before pushing.") {
		t.Fatalf("in-repo memory still selected %q", sel.Block)
	}
	if w := f.do(t, admin, http.MethodPost, "/v1/focus/memory/items/m_pit/promote", map[string]any{"repo": f.repo}); w.Code != http.StatusConflict {
		t.Fatalf("promote an in-repo memory = %d", w.Code)
	}
	// A pipeline that is not a promotion, or not merged, marks nothing.
	f.driver.memoryAfterFinish("other", focuspipeline.Pipeline{})
}

func TestFocusMemoryPromoteWithoutOpener(t *testing.T) {
	f := newMemoryFixture(t)
	f.driver.openPipeline = nil
	if w := f.do(t, serverauth.RoleAdmin, http.MethodPost, "/v1/focus/memory/items/m_pit/promote", map[string]any{"repo": f.repo}); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("no opener = %d", w.Code)
	}
}

func TestFocusMemoryRecallAnswersFromAPersonsNote(t *testing.T) {
	f := newMemoryFixture(t)
	facts, _ := devmemory.PipelineFacts(stoppedWithNote(t, "s1", "기존 모바일 앱과 호환되도록 API 유지"))
	if _, err := devmemory.RecordPipeline(f.workspace, f.repo, devmemory.TaskInfo{SessionID: "s1", Title: "TARS 서버 리팩터링"}, facts, 0, time.Now()); err != nil {
		t.Fatal(err)
	}
	q := "/v1/focus/memory/recall?repo=" + url.QueryEscape(f.repo) + "&q=" + url.QueryEscape("왜 API를 유지했지?")
	w := f.do(t, serverauth.RoleAdmin, http.MethodGet, q, nil)
	var body struct {
		Answer devmemory.RecallAnswer `json:"answer"`
		Text   map[string]string      `json:"text"`
	}
	decodeBody(t, w, &body)
	if w.Code != http.StatusOK || body.Answer.Kind != devmemory.RecallReason || body.Answer.Hits[0].Task != "TARS 서버 리팩터링" ||
		!strings.Contains(body.Text["ko"], "승인 메모에 “기존 모바일 앱과 호환되도록 API 유지”") || body.Text["en"] == "" {
		t.Fatalf("recall %d %s", w.Code, w.Body.String())
	}
	// The memory screen shows who wrote it.
	var items struct {
		Items []memoryItemView `json:"items"`
	}
	decodeBody(t, f.do(t, serverauth.RoleAdmin, http.MethodGet, "/v1/focus/memory/items?repo="+f.repo, nil), &items)
	found := false
	for _, it := range items.Items {
		if it.TextOrigin == devmemory.OriginPerson && it.Sources[0].Origin == devmemory.OriginPerson && it.Sources[0].Fact == devmemory.FactApprovalNote &&
			it.Sources[0].Task == "TARS 서버 리팩터링" {
			found = true
		}
	}
	if !found {
		t.Fatalf("items %+v", items.Items)
	}
	for _, bad := range []string{
		"/v1/focus/memory/recall?repo=" + url.QueryEscape(f.repo),
		"/v1/focus/memory/recall?repo=_developer&q=why",
		"/v1/focus/memory/recall?repo=/elsewhere&q=why",
	} {
		if w := f.do(t, serverauth.RoleAdmin, http.MethodGet, bad, nil); w.Code != http.StatusBadRequest && w.Code != http.StatusNotFound {
			t.Fatalf("%s = %d", bad, w.Code)
		}
	}
}

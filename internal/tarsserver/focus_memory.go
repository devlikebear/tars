package tarsserver

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/devmemory"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/rs/zerolog"
)

// focusMemoryAPI serves development memory's screen (focus-first §8 phase
// 5, decision M11: the desk only, so every route needs the admin role and
// none is in focusEndpointRules):
//
//	GET    /v1/focus/memory                        overview: switches, repositories, counts, last run
//	GET    /v1/focus/memory/items?repo=&all=0|1    one repository's (or _developer's) memories
//	PATCH  /v1/focus/memory/items/{id}             {repo, pinned}
//	DELETE /v1/focus/memory/items/{id}?repo=       forget (fingerprints written, as the CLI does)
//	POST   /v1/focus/memory/items/{id}/promote     {repo} → a "promote to rule" pipeline (M10)
//	PUT    /v1/focus/memory/settings               {enabled?, sources?, repos?} → config, never a restart
//	GET    /v1/focus/memory/recall?repo=&q=&lang=  "why did we …?" answered from the repository's memory by Go
//
// Every change goes through devmemory's own functions under its memory
// lock, the same ones `tars memory dev pin|forget` call.
type focusMemoryAPI struct {
	workspace  string
	configPath string
	// runtime is the config this process started with: what runs now.
	runtime config.Config
	turns   *devMemoryTurns
	driver  *focusDriver
	// topLevel finds a folder's repository (devmemory.GitTopLevel).
	topLevel devmemory.TopLevelFunc
	logger   zerolog.Logger
	now      func() time.Time
	// promoteMu makes checking, opening and recording a promotion one step.
	promoteMu sync.Mutex
}

func newFocusMemoryHandler(cfg config.Config, configPath string, turns *devMemoryTurns, driver *focusDriver, logger zerolog.Logger) http.Handler {
	api := &focusMemoryAPI{
		workspace: cfg.WorkspaceDir, configPath: configPath, runtime: cfg, turns: turns, driver: driver,
		topLevel: devmemory.GitTopLevel(context.Background()), logger: logger, now: time.Now,
	}
	return api.routes()
}

func (a *focusMemoryAPI) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/focus/memory", a.overview)
	mux.HandleFunc("GET /v1/focus/memory/items", a.items)
	mux.HandleFunc("PATCH /v1/focus/memory/items/{id}", a.pin)
	mux.HandleFunc("DELETE /v1/focus/memory/items/{id}", a.forget)
	mux.HandleFunc("POST /v1/focus/memory/items/{id}/promote", a.promote)
	mux.HandleFunc("PUT /v1/focus/memory/settings", a.settings)
	mux.HandleFunc("GET /v1/focus/memory/recall", a.recall)
	return requireMemoryAdmin(mux)
}

// requireMemoryAdmin refuses every role but admin.
func requireMemoryAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if serverauth.RoleFromRequest(r) != serverauth.RoleAdmin {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "development memory needs the admin token"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// fileConfig is the config file as it is now (what the next start reads),
// falling back to the running config.
func (a *focusMemoryAPI) fileConfig() config.Config {
	if strings.TrimSpace(a.configPath) == "" {
		return a.runtime
	}
	cfg, err := config.Load(a.configPath)
	if err != nil {
		return a.runtime
	}
	return cfg
}

// targets are the target repositories: every focus pipeline's repository
// plus dev_memory.repos from the config file (and the e2e hook's).
func (a *focusMemoryAPI) targets(cfg config.Config) []string {
	folders, err := devmemory.PipelineFolders(a.workspace)
	if err != nil {
		a.logger.Debug().Err(err).Msg("focus memory: read pipeline folders")
	}
	extra := append(append([]string(nil), cfg.DevMemoryRepos...), a.turns.extraRepos()...)
	return devmemory.TargetRepos(folders, extra, a.topLevel)
}

// resolveRepo maps a repo parameter to its memory key and root: _developer
// is developer memory; anything else must be a target repository.
func (a *focusMemoryAPI) resolveRepo(repo string) (key, root string, ok bool) {
	repo = strings.TrimSpace(repo)
	if repo == devmemory.DeveloperKey {
		return devmemory.DeveloperKey, "", true
	}
	if repo == "" || !filepath.IsAbs(repo) {
		return "", "", false
	}
	// Compared as text only: the request's path is never read from disk.
	// The overview gives the targets' own (already resolved) roots, which
	// is what the console sends back.
	clean := filepath.Clean(repo)
	for _, t := range a.targets(a.fileConfig()) {
		if t = filepath.Clean(t); t == clean {
			return devmemory.RepoKey(t), t, true
		}
	}
	return "", "", false
}

type memorySourcesView struct {
	ClaudeCode bool `json:"claude_code"`
	Codex      bool `json:"codex"`
	Gemini     bool `json:"gemini"`
}

type memorySettingsView struct {
	Enabled bool              `json:"enabled"`
	Sources memorySourcesView `json:"sources"`
	Repos   []string          `json:"repos"`
}

type memoryRepoView struct {
	Root       string               `json:"root"`
	Name       string               `json:"name"`
	Confirmed  int                  `json:"confirmed"`
	Candidates int                  `json:"candidates"`
	Stale      int                  `json:"stale"`
	LastRun    *devmemory.RunRecord `json:"last_run,omitempty"`
}

// overview is GET /v1/focus/memory. enabled and sources are what runs
// now; configured is the config file, which a restart applies.
func (a *focusMemoryAPI) overview(w http.ResponseWriter, _ *http.Request) {
	cfg := a.fileConfig()
	counts, err := devmemory.MemoryCounts(a.workspace)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the memory files could not be read"})
		return
	}
	byKey := map[string]devmemory.MemoryCount{}
	for _, c := range counts {
		byKey[c.Key] = c
	}
	var last *devmemory.RunRecord
	if rec, ok, err := devmemory.LastRun(a.workspace); err == nil && ok {
		last = &rec
	}
	repos := []memoryRepoView{}
	for _, root := range a.targets(cfg) {
		c := byKey[devmemory.RepoKey(root)]
		repos = append(repos, memoryRepoView{
			Root: root, Name: filepath.Base(root), Confirmed: c.Confirmed, Candidates: c.Candidates, Stale: c.Stale, LastRun: last,
		})
	}
	dev := byKey[devmemory.DeveloperKey]
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":              a.turns != nil && a.turns.enabled.Load(),
		"sources":              memorySourcesView{ClaudeCode: a.runtime.DevMemoryClaudeCode, Codex: a.runtime.DevMemoryCodex, Gemini: a.runtime.DevMemoryGemini},
		"configured":           settingsViewOf(cfg),
		"pending_restart_keys": a.pendingKeys(),
		"repos":                repos,
		"developer":            map[string]int{"confirmed": dev.Confirmed, "candidates": dev.Candidates},
		"last_run":             last,
	})
}

func settingsViewOf(cfg config.Config) memorySettingsView {
	repos := append([]string{}, cfg.DevMemoryRepos...)
	return memorySettingsView{
		Enabled: cfg.DevMemoryEnabled,
		Sources: memorySourcesView{ClaudeCode: cfg.DevMemoryClaudeCode, Codex: cfg.DevMemoryCodex, Gemini: cfg.DevMemoryGemini},
		Repos:   repos,
	}
}

// memoryItemView is one memory as the screen shows it.
type memoryItemView struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Text   string `json:"text"`
	State  string `json:"state"`
	Pinned bool   `json:"pinned"`
	Stale  bool   `json:"stale"`
	InRepo bool   `json:"in_repo,omitempty"`
	// TextOrigin is who wrote a task memory's text (person, model);
	// Revalidate that its task's files changed since (devmemory).
	TextOrigin string              `json:"text_origin,omitempty"`
	Revalidate bool                `json:"revalidate,omitempty"`
	Sessions   int                 `json:"sessions"`
	FirstSeen  time.Time           `json:"first_seen"`
	LastSeen   time.Time           `json:"last_seen"`
	Sources    []memorySourceView  `json:"sources"`
	Promoted   *memoryPromotedView `json:"promoted,omitempty"`
}

type memorySourceView struct {
	Tool       devmemory.Tool `json:"tool"`
	SessionID  string         `json:"session_id"`
	SessionEnd time.Time      `json:"session_end"`
	Quote      string         `json:"quote"`
	// A task's source (tool tars): who wrote it, what it is, the task's
	// title, what it is about and who answered.
	Origin  string `json:"origin,omitempty"`
	Fact    string `json:"fact,omitempty"`
	Task    string `json:"task,omitempty"`
	Context string `json:"context,omitempty"`
	By      string `json:"by,omitempty"`
	// TaskRemovedAt: session retention removed the task; the quote stands
	// on its own and there is no task to open.
	TaskRemovedAt *time.Time `json:"task_removed_at,omitempty"`
}

type memoryPromotedView struct {
	PipelineSessionID string    `json:"pipeline_session_id"`
	At                time.Time `json:"at"`
	// Open: the promotion pipeline has not ended, so the memory cannot be
	// promoted again.
	Open bool `json:"open"`
}

func (a *focusMemoryAPI) itemView(m devmemory.Memory) memoryItemView {
	v := memoryItemView{
		ID: m.ID, Kind: m.Kind, Text: m.Text, State: m.State, Pinned: m.Pinned, Stale: m.Stale, InRepo: m.InRepo,
		TextOrigin: m.TextOrigin, Revalidate: m.Revalidate,
		Sessions: devmemory.DistinctSessions(m.Sources), FirstSeen: m.FirstSeen, LastSeen: m.LastSeen,
		Sources: []memorySourceView{},
	}
	for _, s := range m.Sources {
		v.Sources = append(v.Sources, memorySourceView{
			Tool: s.Tool, SessionID: s.SessionID, SessionEnd: s.SessionEnd, Quote: s.Quote,
			Origin: s.Origin, Fact: s.Fact, Task: s.Task, Context: s.Context, By: s.By,
			TaskRemovedAt: s.TaskRemovedAt,
		})
	}
	if p := m.Promoted; p != nil {
		v.Promoted = &memoryPromotedView{PipelineSessionID: p.PipelineSessionID, At: p.At, Open: a.promotionOpen(p.PipelineSessionID)}
	}
	return v
}

// items is GET /v1/focus/memory/items?repo=&all=.
func (a *focusMemoryAPI) items(w http.ResponseWriter, r *http.Request) {
	key, _, ok := a.resolveRepo(r.URL.Query().Get("repo"))
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not a target repository"})
		return
	}
	all := r.URL.Query().Get("all") == "1"
	list, err := devmemory.ListMemories(a.workspace, key, all)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the memory files could not be read"})
		return
	}
	items := []memoryItemView{}
	for _, l := range list {
		items = append(items, a.itemView(l.Memory))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// maxRecallQuestion bounds a recall question.
const maxRecallQuestion = 500

// recall is GET /v1/focus/memory/recall?repo=&q=: the repository's memory
// answers a "why" question with Go alone (devmemory.Recall) — a person's
// words with their source, or that the decision is recorded without a
// reason, never a made-up one. text is the answer in en and ko.
func (a *focusMemoryAPI) recall(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" || len([]rune(q)) > maxRecallQuestion {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "q is required (at most 500 characters)"})
		return
	}
	key, root, ok := a.resolveRepo(r.URL.Query().Get("repo"))
	if !ok || key == devmemory.DeveloperKey {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not a target repository"})
		return
	}
	ans, err := devmemory.Recall(a.workspace, root, q)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the memory files could not be read"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"answer": ans,
		"text":   map[string]string{"en": devmemory.RecallText(ans, "en"), "ko": devmemory.RecallText(ans, "ko")},
	})
}

// pin is PATCH /v1/focus/memory/items/{id} {repo, pinned}.
func (a *focusMemoryAPI) pin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Repo   string `json:"repo"`
		Pinned *bool  `json:"pinned"`
	}
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if req.Pinned == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "pinned is required"})
		return
	}
	key, _, ok := a.resolveRepo(req.Repo)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not a target repository"})
		return
	}
	m, err := devmemory.SetPinned(a.workspace, key, r.PathValue("id"), *req.Pinned, a.now())
	if err != nil {
		writeMemoryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": a.itemView(m)})
}

// forget is DELETE /v1/focus/memory/items/{id}?repo=.
func (a *focusMemoryAPI) forget(w http.ResponseWriter, r *http.Request) {
	key, _, ok := a.resolveRepo(r.URL.Query().Get("repo"))
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not a target repository"})
		return
	}
	res, err := devmemory.ForgetIn(a.workspace, key, r.PathValue("id"))
	if err != nil {
		writeMemoryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"forgotten": res})
}

func writeMemoryError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, devmemory.ErrMemoryNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no memory with that id in this repository"})
	case errors.Is(err, devmemory.ErrMemoryLocked):
		writeJSON(w, http.StatusConflict, map[string]string{"error": "the memory files are busy; try again", "code": "busy"})
	case errors.Is(err, devmemory.ErrPromotionOpen):
		writeJSON(w, http.StatusConflict, map[string]string{"error": "a promotion of this memory is still open", "code": "promotion_open"})
	case errors.Is(err, devmemory.ErrNotPromotable):
		writeJSON(w, http.StatusConflict, map[string]string{"error": "only a confirmed repository memory not yet in the repository can be promoted", "code": "not_promotable"})
	default:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the memory files could not be changed"})
	}
}

// promotionOpen reports whether pipeline sessionID has not ended: it
// exists and is neither finished nor stopped. One that cannot be read
// counts as open, so a broken read never opens a second promotion.
func (a *focusMemoryAPI) promotionOpen(sessionID string) bool {
	if a.driver == nil || a.driver.sessions == nil || sessionID == "" {
		return false
	}
	p, found, err := focusStoreFor(a.driver.sessions).Get(sessionID)
	if err != nil {
		return true
	}
	return found && !focuspipeline.Finished(p) && !p.Stopped()
}

// promote is POST /v1/focus/memory/items/{id}/promote {repo}: it opens a
// development pipeline in the repository, through the opener the harness
// proposal uses, that adds the memory as one line of its CLAUDE.md (or
// AGENTS.md). Goal mode is off: the developer passes every gate.
func (a *focusMemoryAPI) promote(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Repo string `json:"repo"`
	}
	if !decodeJSONBody(w, r, &req) {
		return
	}
	key, root, ok := a.resolveRepo(req.Repo)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not a target repository"})
		return
	}
	if a.driver == nil || a.driver.openPipeline == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "pipelines cannot be opened on this server"})
		return
	}
	id := r.PathValue("id")
	a.promoteMu.Lock()
	defer a.promoteMu.Unlock()
	m, err := devmemory.FindMemory(a.workspace, key, id)
	if err == nil {
		err = devmemory.CanPromote(key, m, a.promotionOpen)
	}
	if err != nil {
		writeMemoryError(w, err)
		return
	}
	goal := devmemory.PromotionGoal(m)
	sessionID, err := a.driver.openPipeline(r.Context(), focusCreateRequest{
		Goal: goal, Cwd: root, Isolate: isolateOn(), Start: true, Template: focuspipeline.DevTemplateID,
		Title:      "Promote a memory to a rule",
		memoryFrom: &focuspipeline.MemorySource{MemoryID: id, Repo: root},
	})
	if err != nil {
		a.logger.Warn().Err(err).Str("memory", id).Msg("focus memory: open promotion pipeline failed")
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "the promotion pipeline could not be opened"})
		return
	}
	m, err = devmemory.RecordPromotion(a.workspace, key, id, sessionID, func(s string) bool {
		return s != sessionID && a.promotionOpen(s)
	}, a.now())
	if err != nil {
		a.logger.Warn().Err(err).Str("memory", id).Str("session_id", sessionID).Msg("focus memory: record promotion failed")
		writeMemoryError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"pipeline_session_id": sessionID, "item": a.itemView(m)})
}

// memoryAfterFinish marks the memory a merged promotion pipeline put in its
// repository (Pipeline.MemoryFrom), so the first-turn selection and the
// template evidence leave it out from then on.
func (d *focusDriver) memoryAfterFinish(sessionID string, p focuspipeline.Pipeline) {
	if p.MemoryFrom == nil || p.PR == nil || p.PR.State != focuspipeline.PRStateMerged || d.sessions == nil {
		return
	}
	n, err := devmemory.MarkPromotedInRepo(d.sessions.WorkspaceDir(), sessionID, p.MemoryFrom.MemoryID, p.MemoryFrom.Repo)
	if err != nil {
		d.logger.Warn().Err(err).Str("session_id", sessionID).Msg("focus memory: mark the promoted memory in the repository failed")
		return
	}
	if n > 0 {
		d.logger.Info().Str("session_id", sessionID).Str("memory", p.MemoryFrom.MemoryID).Msg("focus memory: promoted memory is in the repository")
	}
}

// memorySettingsRequest is PUT /v1/focus/memory/settings: only the fields
// sent change.
type memorySettingsRequest struct {
	Enabled *bool `json:"enabled"`
	Sources *struct {
		ClaudeCode *bool `json:"claude_code"`
		Codex      *bool `json:"codex"`
		Gemini     *bool `json:"gemini"`
	} `json:"sources"`
	Repos *[]string `json:"repos"`
}

// maxMemoryRepos bounds dev_memory.repos from the screen.
const maxMemoryRepos = 32

// settings is PUT /v1/focus/memory/settings. It writes the dev_memory
// keys with the same function PATCH /v1/admin/config/values uses and
// answers which of them wait for a restart; it never restarts.
func (a *focusMemoryAPI) settings(w http.ResponseWriter, r *http.Request) {
	if strings.TrimSpace(a.configPath) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "no config file path configured"})
		return
	}
	var req memorySettingsRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	updates := map[string]any{}
	if req.Enabled != nil {
		updates["dev_memory_enabled"] = *req.Enabled
	}
	if req.Sources != nil {
		if req.Sources.ClaudeCode != nil {
			updates["dev_memory_sources_claude_code"] = *req.Sources.ClaudeCode
		}
		if req.Sources.Codex != nil {
			updates["dev_memory_sources_codex"] = *req.Sources.Codex
		}
		if req.Sources.Gemini != nil {
			updates["dev_memory_sources_gemini"] = *req.Sources.Gemini
		}
	}
	if req.Repos != nil {
		repos, msg := cleanMemoryRepos(*req.Repos)
		if msg != "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": msg})
			return
		}
		updates["dev_memory_repos_json"] = repos
	}
	if len(updates) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "no settings to change"})
		return
	}
	if err := config.PatchYAML(a.configPath, updates); err != nil {
		var inputErr *config.PatchValidationError
		if errors.As(err, &inputErr) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		a.logger.Error().Err(err).Msg("focus memory: write settings failed")
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the settings could not be saved"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"configured":           settingsViewOf(a.fileConfig()),
		"pending_restart_keys": a.pendingKeys(),
	})
}

// cleanMemoryRepos keeps absolute folders, cleaned and deduplicated.
func cleanMemoryRepos(in []string) ([]string, string) {
	out := []string{}
	seen := map[string]bool{}
	for _, p := range in {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if !filepath.IsAbs(p) {
			return nil, "repos must be absolute paths"
		}
		p = filepath.Clean(p)
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	if len(out) > maxMemoryRepos {
		return nil, "too many repos"
	}
	return out, ""
}

// pendingKeys are the dev_memory keys whose value in the config file
// differs from what this process runs with (they apply after a restart).
func (a *focusMemoryAPI) pendingKeys() []string {
	keys := []string{}
	if strings.TrimSpace(a.configPath) == "" {
		return keys
	}
	file, err := config.Load(a.configPath)
	if err != nil {
		return keys
	}
	for _, k := range config.ConfigMapsDiffer(config.ConfigToMap(a.runtime), config.ConfigToMap(file)) {
		if strings.HasPrefix(k, "dev_memory") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

package tarsserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/llm"
	"github.com/devlikebear/tars/internal/session"
	"github.com/rs/zerolog"
)

const focusPlanReply = "Plan below.\n<focus-plan>" +
	`{"goal":"g","tasks":[{"title":"t1","done":"d1"}],"stages":["plan","build","pr","merge"],"verify":["make test"],"e2e":["make console-e2e"]}` +
	"</focus-plan>"

func focusRequest(t *testing.T, h http.Handler, method, path, body string, admin bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if admin {
		req.Header.Set("Tars-Debug-Auth-Role", "admin")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeInto(t *testing.T, rec *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
		t.Fatalf("decode %s: %v", rec.Body.String(), err)
	}
}

// focusSession makes a session with a fresh pipeline.
func focusSession(t *testing.T, store *session.Store, goal string) session.Session {
	t.Helper()
	sess, err := store.Create("focus")
	if err != nil {
		t.Fatal(err)
	}
	p := focuspipeline.New(sess.ID, goal, time.Now())
	p.E2E = true // these tests cover a pipeline that opted in to end-to-end goals
	if err := focusStoreFor(store).Save(p); err != nil {
		t.Fatal(err)
	}
	return sess
}

// plannedFocusSession makes a session whose plan gate is open.
func plannedFocusSession(t *testing.T, store *session.Store) session.Session {
	t.Helper()
	sess := focusSession(t, store, "goal")
	if _, _, ok := focusAfterTurn(store, sess.ID, store.TranscriptPath(sess.ID), focusPlanReply, currentFocusMark(t, store, sess.ID), time.Now(), nil, zerolog.Nop()); !ok {
		t.Fatal("focusAfterTurn found no pipeline")
	}
	return sess
}

func TestFocusCreate(t *testing.T) {
	f := newWorktreeFixture(t)
	h := newFocusPipelineHandler(f.store, f.c, nil, zerolog.Nop())

	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":"g","cwd":`+jsonString(f.repo)+`}`, false); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin: %d %s", rec.Code, rec.Body.String())
	}
	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":" ","cwd":`+jsonString(f.repo)+`}`, true); rec.Code != http.StatusBadRequest {
		t.Fatalf("no goal: %d", rec.Code)
	}
	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":"g","cwd":"relative/dir"}`, true); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad cwd: %d", rec.Code)
	}
	if list, _ := f.store.List(); len(list) != 0 {
		t.Fatalf("failed creates left sessions: %+v", list)
	}

	goal := "Add a focus mode pipeline view so development has stages, gates and cards"
	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":`+jsonString(goal)+`,"cwd":`+jsonString(f.repo)+`,"isolate":true}`, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		SessionID string                 `json:"session_id"`
		Pipeline  focuspipeline.Pipeline `json:"pipeline"`
	}
	decodeInto(t, rec, &out)
	if out.SessionID == "" || out.Pipeline.Goal != goal || out.Pipeline.Current != focuspipeline.StagePlan {
		t.Fatalf("out = %+v", out)
	}
	if out.Pipeline.E2E {
		t.Fatal("end-to-end goals must be off unless the request asks for them")
	}
	withE2E := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":"with goals","cwd":`+jsonString(f.repo)+`,"e2e":true}`, true)
	var opted struct {
		Pipeline focuspipeline.Pipeline `json:"pipeline"`
	}
	decodeInto(t, withE2E, &opted)
	if withE2E.Code != http.StatusCreated || !opted.Pipeline.E2E {
		t.Fatalf("create with e2e: %d %+v", withE2E.Code, opted.Pipeline)
	}
	pinned := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":"pinned","cwd":`+jsonString(f.repo)+
		`,"e2e":true,"checks":{"verify":[" make test "],"e2e":["@Browser http://127.0.0.1:1/ x"],"e2e_setup":["serve"]}}`, true)
	var pinnedOut struct {
		Pipeline focuspipeline.Pipeline `json:"pipeline"`
	}
	decodeInto(t, pinned, &pinnedOut)
	if c := pinnedOut.Pipeline.Checks; pinned.Code != http.StatusCreated || c == nil ||
		strings.Join(c.Verify, ",") != "make test" || len(c.E2E) != 1 || len(c.E2ESetup) != 1 {
		t.Fatalf("create with pinned checks: %d %+v", pinned.Code, pinnedOut.Pipeline.Checks)
	}
	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":"pinned","cwd":`+jsonString(f.repo)+
		`,"checks":{"e2e":["@Browser http://127.0.0.1:1/ x"]}}`, true); rec.Code != http.StatusBadRequest {
		t.Fatalf("pinned e2e without e2e: %d %s", rec.Code, rec.Body.String())
	}
	sess, err := f.store.Get(out.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Worktree == nil || sess.CurrentDir != sess.Worktree.Dir {
		t.Fatalf("session not isolated: %+v", sess)
	}
	if n := len([]rune(sess.Title)); n == 0 || n > focusTitleRunes || !strings.HasPrefix(goal, strings.TrimSuffix(sess.Title, "…")) {
		t.Fatalf("title = %q", sess.Title)
	}
	if _, ok, _ := focusStoreFor(f.store).Get(out.SessionID); !ok {
		t.Fatal("pipeline not saved")
	}
}

func TestFocusCreateWithExtraDirs(t *testing.T) {
	f := newWorktreeFixture(t)
	h := newFocusPipelineHandler(f.store, f.c, nil, zerolog.Nop())
	extra := realDir(t, t.TempDir())

	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines",
		`{"goal":"g","cwd":`+jsonString(f.repo)+`,"extra_dirs":[`+jsonString(filepath.Join(extra, "nope"))+`]}`, true,
	); rec.Code != http.StatusNotFound {
		t.Fatalf("missing extra dir: %d %s", rec.Code, rec.Body.String())
	}
	if list, _ := f.store.List(); len(list) != 0 {
		t.Fatalf("a failed extra_dirs create left sessions: %+v", list)
	}

	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines",
		`{"goal":"g","cwd":`+jsonString(f.repo)+`,"isolate":true,"extra_dirs":[`+jsonString(extra)+`]}`, true,
	)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		SessionID string `json:"session_id"`
	}
	decodeInto(t, rec, &out)
	sess, err := f.store.Get(out.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	// isolate only moves the primary folder into a worktree; the extra
	// folder stays reachable as-is.
	if sess.Worktree == nil || sess.CurrentDir != sess.Worktree.Dir {
		t.Fatalf("session not isolated on the primary: %+v", sess)
	}
	found := false
	for _, d := range sess.WorkDirs {
		found = found || d == extra
	}
	if !found {
		t.Fatalf("extra dir %q not reachable, work dirs = %v", extra, sess.WorkDirs)
	}
}

// focusRemoteFixture adds an "origin" remote with one commit to f.repo,
// then moves the checkout to a feature branch with a local commit the
// remote never saw, and has a second clone push one more commit to
// origin/main that this checkout's local origin/main ref does not know
// about yet. It returns that commit's sha: what a feature pipeline's
// isolated worktree should branch from (tars dogfooding fix #1), not the
// checkout's own feature-branch HEAD.
func focusRemoteFixture(t *testing.T, f *worktreeFixture) (shippedCommit string) {
	t.Helper()
	upstream := filepath.Join(t.TempDir(), "upstream.git")
	if err := os.MkdirAll(upstream, 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, upstream, "init", "-q", "--bare", "-b", "main")
	gitRun(t, f.repo, "remote", "add", "origin", upstream)
	gitRun(t, f.repo, "push", "-q", "origin", "main")

	other := filepath.Join(t.TempDir(), "other")
	gitRun(t, filepath.Dir(other), "clone", "-q", upstream, other)
	if err := os.WriteFile(filepath.Join(other, "shipped.txt"), []byte("shipped on main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, other, "add", "-A")
	gitRun(t, other, "commit", "-q", "-m", "shipped on main")
	gitRun(t, other, "push", "-q", "origin", "main")
	shipped := strings.TrimSpace(gitRun(t, other, "rev-parse", "HEAD"))

	gitRun(t, f.repo, "checkout", "-q", "-b", "feature")
	if err := os.WriteFile(filepath.Join(f.repo, "wip.txt"), []byte("work in progress\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, f.repo, "add", "-A")
	gitRun(t, f.repo, "commit", "-q", "-m", "local wip")
	return shipped
}

// TestFocusCreateIsolatesFromRemoteDefaultBranch is tars dogfooding fix #1:
// a feature pipeline's isolated worktree branches from the fetched
// origin/main, not the checkout's own feature-branch HEAD with commits the
// remote never saw.
func TestFocusCreateIsolatesFromRemoteDefaultBranch(t *testing.T) {
	f := newWorktreeFixture(t)
	shipped := focusRemoteFixture(t, f)
	h := newFocusPipelineHandler(f.store, f.c, nil, zerolog.Nop())

	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":"g","cwd":`+jsonString(f.repo)+`,"isolate":true}`, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		SessionID    string                 `json:"session_id"`
		Pipeline     focuspipeline.Pipeline `json:"pipeline"`
		WorktreeBase struct {
			Ref      string `json:"ref"`
			Commit   string `json:"commit"`
			Fallback string `json:"fallback"`
		} `json:"worktree_base"`
	}
	decodeInto(t, rec, &out)
	if out.WorktreeBase.Ref != "origin/main" || out.WorktreeBase.Fallback != "" || out.WorktreeBase.Commit != shipped {
		t.Fatalf("worktree_base = %+v, want origin/main at %s with no fallback", out.WorktreeBase, shipped)
	}
	sess, err := f.store.Get(out.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Worktree == nil || sess.Worktree.BaseCommit != shipped {
		t.Fatalf("session worktree base = %+v, want %s", sess.Worktree, shipped)
	}
	if _, err := os.Stat(filepath.Join(sess.Worktree.Path, "wip.txt")); !os.IsNotExist(err) {
		t.Fatalf("worktree should not carry the checkout's own-branch commit (err=%v)", err)
	}
	for _, c := range out.Pipeline.Cards {
		if c.Title == focuspipeline.NoticeWorktreeBaseFallback {
			t.Fatalf("no fallback happened, should not have a notice card: %+v", c)
		}
	}
}

// TestFocusCreateIsolateRemoteDefaultFallsBackToHEAD proves an unreachable
// origin falls back to HEAD (same as before this change) and leaves a
// notice card, instead of failing the whole pipeline creation.
func TestFocusCreateIsolateRemoteDefaultFallsBackToHEAD(t *testing.T) {
	f := newWorktreeFixture(t)
	head := strings.TrimSpace(gitRun(t, f.repo, "rev-parse", "HEAD"))
	gitRun(t, f.repo, "remote", "add", "origin", filepath.Join(t.TempDir(), "does-not-exist"))
	h := newFocusPipelineHandler(f.store, f.c, nil, zerolog.Nop())

	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":"g","cwd":`+jsonString(f.repo)+`,"isolate":true}`, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		SessionID    string                 `json:"session_id"`
		Pipeline     focuspipeline.Pipeline `json:"pipeline"`
		WorktreeBase struct {
			Fallback string `json:"fallback"`
			Commit   string `json:"commit"`
		} `json:"worktree_base"`
	}
	decodeInto(t, rec, &out)
	if out.WorktreeBase.Fallback == "" || out.WorktreeBase.Commit != head {
		t.Fatalf("worktree_base = %+v, want a fallback reason and HEAD %s", out.WorktreeBase, head)
	}
	sess, err := f.store.Get(out.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Worktree == nil || sess.Worktree.BaseCommit != head {
		t.Fatalf("session worktree base = %+v, want HEAD %s", sess.Worktree, head)
	}
	found := false
	for _, c := range out.Pipeline.Cards {
		if c.Title == focuspipeline.NoticeWorktreeBaseFallback {
			found = true
		}
	}
	if !found {
		t.Fatalf("no fallback notice card, cards = %+v", out.Pipeline.Cards)
	}
}

// TestFocusCreateReleaseKindKeepsHEAD is the regression half of fix #1: a
// release pipeline's isolation keeps branching from the checkout's HEAD,
// exactly as before — it ships whatever the repository currently has, not
// the remote's default branch.
func TestFocusCreateReleaseKindKeepsHEAD(t *testing.T) {
	f := newWorktreeFixture(t)
	focusRemoteFixture(t, f) // an origin ahead of this checkout's knowledge
	head := strings.TrimSpace(gitRun(t, f.repo, "rev-parse", "HEAD"))
	h := newFocusPipelineHandler(f.store, f.c, nil, zerolog.Nop())

	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines",
		`{"goal":"Release: ship it","cwd":`+jsonString(f.repo)+`,"isolate":true,"kind":"release"}`, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		SessionID    string `json:"session_id"`
		WorktreeBase struct {
			Ref      string `json:"ref"`
			Fallback string `json:"fallback"`
			Commit   string `json:"commit"`
		} `json:"worktree_base"`
	}
	decodeInto(t, rec, &out)
	if out.WorktreeBase.Ref != "" || out.WorktreeBase.Fallback != "" || out.WorktreeBase.Commit != head {
		t.Fatalf("worktree_base = %+v, want plain HEAD %s", out.WorktreeBase, head)
	}
	sess, err := f.store.Get(out.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Worktree == nil || sess.Worktree.BaseCommit != head {
		t.Fatalf("session worktree base = %+v, want HEAD %s", sess.Worktree, head)
	}
}

// TestNewSessionInFolderIsolateKeepsHEAD is the regression half of fix #1
// for a plain chat session: POST /v1/admin/sessions isolation never asks
// for the remote's default branch, even when a feature pipeline would.
func TestNewSessionInFolderIsolateKeepsHEAD(t *testing.T) {
	f := newWorktreeFixture(t)
	focusRemoteFixture(t, f)
	head := strings.TrimSpace(gitRun(t, f.repo, "rev-parse", "HEAD"))
	h := withSessionCreateIn(http.NotFoundHandler(), f.c)

	rec := focusRequest(t, h, http.MethodPost, "/v1/admin/sessions", `{"cwd":`+jsonString(f.repo)+`,"isolate":true}`, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	var sess session.Session
	decodeInto(t, rec, &sess)
	if sess.Worktree == nil || sess.Worktree.BaseCommit != head {
		t.Fatalf("session worktree base = %+v, want HEAD %s", sess.Worktree, head)
	}
}

func TestFocusListAndGet(t *testing.T) {
	f := newWorktreeFixture(t)
	h := newFocusPipelineHandler(f.store, f.c, nil, zerolog.Nop())
	live := plannedFocusSession(t, f.store)
	// A pipeline whose session is gone never shows.
	if err := focusStoreFor(f.store).Save(focuspipeline.New("ghost", "g", time.Now())); err != nil {
		t.Fatal(err)
	}

	rec := focusRequest(t, h, http.MethodGet, "/v1/focus/pipelines", "", false)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d", rec.Code)
	}
	var items []focusListItem
	decodeInto(t, rec, &items)
	if len(items) != 1 || items[0].SessionID != live.ID || items[0].Title != "focus" || items[0].OpenGate != focuspipeline.GatePlan || items[0].NeedsInput != 1 || items[0].Current != focuspipeline.StagePlan {
		t.Fatalf("items = %+v", items)
	}
	// What waits, for the phone's inbox: the open plan gate (its own card is
	// the gate, not a card to decide).
	if w := items[0].Waiting; w.Gate != focuspipeline.GatePlan || w.Cards != 0 {
		t.Fatalf("waiting = %+v", items[0].Waiting)
	}
	if !strings.Contains(rec.Body.String(), `"waiting":{"gate":"plan","cards":0}`) || items[0].Phase != "active" {
		t.Fatalf("list body = %s", rec.Body.String())
	}

	if rec := focusRequest(t, h, http.MethodGet, "/v1/focus/pipelines/"+live.ID, "", false); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"open_gate":"plan"`) {
		t.Fatalf("get: %d %s", rec.Code, rec.Body.String())
	}
	for _, id := range []string{"ghost", "nope"} {
		if rec := focusRequest(t, h, http.MethodGet, "/v1/focus/pipelines/"+id, "", false); rec.Code != http.StatusNotFound {
			t.Fatalf("get %s: %d", id, rec.Code)
		}
	}
	plain, _ := f.store.Create("plain")
	if rec := focusRequest(t, h, http.MethodGet, "/v1/focus/pipelines/"+plain.ID, "", false); rec.Code != http.StatusNotFound {
		t.Fatalf("session without pipeline: %d", rec.Code)
	}
}

func TestFocusListWaitingOf(t *testing.T) {
	p := focuspipeline.Pipeline{
		Current: focuspipeline.StageReview,
		Stages:  []focuspipeline.Stage{{ID: focuspipeline.StageReview, Status: focuspipeline.StatusActive}},
		Cards: []focuspipeline.Card{
			{ID: "f1", Kind: focuspipeline.CardFinding, Stage: focuspipeline.StageReview, State: focuspipeline.CardSeen},
			{ID: "f2", Kind: focuspipeline.CardFinding, Stage: focuspipeline.StageReview, State: focuspipeline.CardDecided},
			{ID: "q1", Kind: focuspipeline.CardDecision, Stage: focuspipeline.StageReview, State: focuspipeline.CardUnseen},
		},
		QASessionID: "qa-1",
	}
	if w := focusListWaitingOf(p); w.Gate != "" || w.Cards != 2 {
		t.Fatalf("cards only: %+v", w)
	}
	p.OpenGate = focuspipeline.GateTriage
	if w := focusListWaitingOf(p); w.Gate != focuspipeline.GateTriage || w.Cards != 2 {
		t.Fatalf("gate and cards: %+v", w)
	}
	p.GoalMode = &focuspipeline.GoalMode{Enabled: true}
	if w := focusListWaitingOf(p); w != (focusListWaiting{}) {
		t.Fatalf("goal mode waits on nobody: %+v", w)
	}
	// Nothing waits: still sent, so the phone tells it from an older server.
	body, err := json.Marshal(focusListItem{SessionID: "s", Waiting: focusListWaitingOf(p)})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `"waiting":{"cards":0}`) || strings.Contains(string(body), "qa_session_id") {
		t.Fatalf("list item: %s", body)
	}
}

func TestFocusListPhase(t *testing.T) {
	p := focuspipeline.Pipeline{
		Current: focuspipeline.StageReview,
		Stages:  []focuspipeline.Stage{{ID: focuspipeline.StageReview, Status: focuspipeline.StatusActive}},
	}
	for _, tc := range []struct {
		status focuspipeline.StageStatus
		gate   string
		want   string
	}{
		{focuspipeline.StatusActive, "", "active"},
		{focuspipeline.StatusBlocked, focuspipeline.GateBlocked, "blocked"},
		{focuspipeline.StatusBlocked, "", "stopped"},
		{focuspipeline.StatusDone, "", "finished"},
	} {
		p.Stages[0].Status, p.OpenGate = tc.status, tc.gate
		if got := focusListPhase(p); got != tc.want {
			t.Errorf("%s gate %q: %s, want %s", tc.status, tc.gate, got, tc.want)
		}
	}
	// Past the last stage there is no current stage: finished.
	p.Current = "gone"
	if got := focusListPhase(p); got != "finished" {
		t.Errorf("past the end: %s", got)
	}
}

func TestFocusPlanGate(t *testing.T) {
	f := newWorktreeFixture(t)
	h := newFocusPipelineHandler(f.store, f.c, nil, zerolog.Nop())
	sess := plannedFocusSession(t, f.store)
	gateURL := "/v1/focus/pipelines/" + sess.ID + "/gates/plan"

	if rec := focusRequest(t, h, http.MethodPost, gateURL, `{"action":"yolo"}`, false); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad action: %d", rec.Code)
	}
	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+sess.ID+"/gates/merge", `{"action":"approve"}`, false); rec.Code != http.StatusConflict {
		t.Fatalf("wrong gate: %d", rec.Code)
	}

	rec := focusRequest(t, h, http.MethodPost, gateURL, `{"action":"approve"}`, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("approve: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Pipeline   focuspipeline.Pipeline `json:"pipeline"`
		NextPrompt string                 `json:"next_prompt"`
	}
	decodeInto(t, rec, &out)
	if out.NextPrompt != "Plan approved. Start the build stage with task 1." || out.Pipeline.Current != focuspipeline.StageBuild {
		t.Fatalf("out = %+v", out)
	}
	if st, ok := out.Pipeline.Stage(focuspipeline.StageReview); !ok || st.Status != focuspipeline.StatusSkipped {
		t.Fatalf("review = %+v", st)
	}

	tasks, err := f.store.GetTasks(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if tasks.Contract == nil || tasks.Contract.Status != session.ContractStatusApproved ||
		strings.Join(tasks.Contract.VerificationCommands, ",") != "make test,make console-e2e" || len(tasks.Tasks) != 1 {
		t.Fatalf("tasks = %+v contract = %+v", tasks.Tasks, tasks.Contract)
	}

	// A double click or a stale tab: 409 with the current pipeline.
	rec = focusRequest(t, h, http.MethodPost, gateURL, `{"action":"approve"}`, false)
	if rec.Code != http.StatusConflict {
		t.Fatalf("second approve: %d", rec.Code)
	}
	var conflict struct {
		Error    string                 `json:"error"`
		Pipeline focuspipeline.Pipeline `json:"pipeline"`
	}
	decodeInto(t, rec, &conflict)
	if conflict.Error == "" || conflict.Pipeline.Current != focuspipeline.StageBuild {
		t.Fatalf("conflict = %+v", conflict)
	}
	saved, _, _ := focusStoreFor(f.store).Get(sess.ID)
	if !saved.UpdatedAt.Equal(out.Pipeline.UpdatedAt) {
		t.Fatal("a closed gate changed the pipeline")
	}
}

func TestFocusPlanGateEditsAndRequestChanges(t *testing.T) {
	f := newWorktreeFixture(t)
	h := newFocusPipelineHandler(f.store, f.c, nil, zerolog.Nop())

	sess := plannedFocusSession(t, f.store)
	gateURL := "/v1/focus/pipelines/" + sess.ID + "/gates/plan"
	if rec := focusRequest(t, h, http.MethodPost, gateURL, `{"action":"approve","edits":{"goal":"x","tasks":[]}}`, false); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty edits: %d", rec.Code)
	}
	rec := focusRequest(t, h, http.MethodPost, gateURL, `{"action":"request_changes","note":"split t1"}`, false)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "split t1") {
		t.Fatalf("request changes: %d %s", rec.Code, rec.Body.String())
	}
	if tasks, _ := f.store.GetTasks(sess.ID); tasks.Contract != nil {
		t.Fatal("request_changes must not write a contract")
	}

	edited := plannedFocusSession(t, f.store)
	rec = focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+edited.ID+"/gates/plan",
		`{"action":"approve","edits":{"goal":"edited","tasks":[{"title":"a","done":"b"},{"title":"c","done":"d"}],"stages":["plan","build"],"verify":["go test ./..."]}}`, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("approve edits: %d %s", rec.Code, rec.Body.String())
	}
	tasks, _ := f.store.GetTasks(edited.ID)
	if len(tasks.Tasks) != 2 || tasks.Plan == nil || tasks.Plan.Goal != "edited" || tasks.Contract.VerificationCommands[0] != "go test ./..." {
		t.Fatalf("tasks = %+v", tasks)
	}
}

func TestFocusCards(t *testing.T) {
	f := newWorktreeFixture(t)
	h := newFocusPipelineHandler(f.store, f.c, nil, zerolog.Nop())
	sess := focusSession(t, f.store, "g")
	reply := focusPlanReply + "\n<focus-report>{\"summary\":\"s\",\"decisions\":[{\"id\":\"d1\",\"question\":\"Which store?\",\"options\":[\"file\",\"sqlite\"]}]}</focus-report>"
	p, _, ok := focusAfterTurn(f.store, sess.ID, f.store.TranscriptPath(sess.ID), reply, currentFocusMark(t, f.store, sess.ID), time.Now(), nil, zerolog.Nop())
	if !ok || len(p.Cards) != 3 {
		t.Fatalf("cards = %+v", p.Cards)
	}
	base := "/v1/focus/pipelines/" + sess.ID + "/cards/"
	report, decision := p.Cards[1].ID, p.Cards[2].ID

	if rec := focusRequest(t, h, http.MethodPost, base+report, `{"state":"seen"}`, false); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"next_prompt":""`) {
		t.Fatalf("seen: %d %s", rec.Code, rec.Body.String())
	}
	rec := focusRequest(t, h, http.MethodPost, base+decision, `{"state":"decided","decision":"file"}`, false)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"next_prompt":"Which store? → file"`) {
		t.Fatalf("decide: %d %s", rec.Code, rec.Body.String())
	}
	if rec := focusRequest(t, h, http.MethodPost, base+decision, `{"state":"decided","decision":"sqlite"}`, false); rec.Code != http.StatusConflict {
		t.Fatalf("re-decide: %d", rec.Code)
	}
	if rec := focusRequest(t, h, http.MethodPost, base+"c99", `{"state":"seen"}`, false); rec.Code != http.StatusNotFound {
		t.Fatalf("missing card: %d", rec.Code)
	}
	if rec := focusRequest(t, h, http.MethodPost, base+report, `{"state":"bogus"}`, false); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad state: %d", rec.Code)
	}
}

func TestAppendFocusGuidance(t *testing.T) {
	store := session.NewStore(t.TempDir())
	plain, _ := store.Create("plain")
	sess := focusSession(t, store, "ship it")
	log := zerolog.Nop()

	if got, mark := appendFocusGuidance("hello", store, plain.ID, log); got != "hello" || mark != nil {
		t.Fatalf("no pipeline: %q %+v", got, mark)
	}
	got, mark := appendFocusGuidance("hello\n", store, sess.ID, log)
	if !strings.HasPrefix(got, "hello\n\n<focus-stage>\n") || !strings.HasSuffix(got, "\n</focus-stage>") || !strings.Contains(got, "<focus-plan>") {
		t.Fatalf("with pipeline: %q", got)
	}
	if mark == nil || mark.Stage != focuspipeline.StagePlan || mark.Iteration != 1 {
		t.Fatalf("mark = %+v", mark)
	}
	if got, mark := appendFocusGuidance("/review now", store, sess.ID, log); got != "/review now" || mark != nil {
		t.Fatalf("slash command: %q %+v", got, mark)
	}
	// A stopped pipeline gives only the stopped note, and no turn mark:
	// nothing the turn says moves the pipeline.
	if _, _, err := focusStoreFor(store).Update(sess.ID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		p.Stages[0].Status = focuspipeline.StatusBlocked
		return p, nil
	}); err != nil {
		t.Fatal(err)
	}
	if got, mark := appendFocusGuidance("hello", store, sess.ID, log); !strings.HasPrefix(got, "hello\n\n<focus-stage>") || !strings.Contains(got, "pipeline is stopped") || mark != nil {
		t.Fatalf("stopped: %q %+v", got, mark)
	}
}

func TestFocusChatTurn(t *testing.T) {
	root := t.TempDir()
	store := session.NewStore(root)
	sess := focusSession(t, store, "ship it")
	client := &mockLLMClient{response: llm.ChatResponse{Message: llm.ChatMessage{Role: "assistant", Content: focusPlanReply}}}
	handler := newChatAPIHandlerWithRuntimeConfig(root, store, client, nil, zerolog.Nop(), 2, nil, "", defaultChatToolingOptions())

	rec := focusRequest(t, handler, http.MethodPost, "/v1/chat", `{"session_id":"`+sess.ID+`","message":"plan it"}`, false)
	body := rec.Body.String()
	if !strings.Contains(body, `"type":"pipeline"`) || !strings.Contains(body, `"open_gate":"plan"`) {
		t.Fatalf("no pipeline event in %s", body)
	}
	if strings.Index(body, `"type":"pipeline"`) > strings.Index(body, `"type":"done"`) {
		t.Fatal("pipeline event must come before done")
	}
	client.mu.Lock()
	seen := client.seenMessages
	client.mu.Unlock()
	if len(seen) == 0 {
		t.Fatal("llm not called")
	}
	last := seen[0][len(seen[0])-1]
	if last.Role != "user" || !strings.Contains(last.Content, "plan it\n\n<focus-stage>") || !strings.Contains(last.Content, "current stage: plan") {
		t.Fatalf("user message = %q", last.Content)
	}
	p, _, _ := focusStoreFor(store).Get(sess.ID)
	if p.OpenGate != focuspipeline.GatePlan || len(p.Cards) != 1 || p.Cards[0].Turn != 1 {
		t.Fatalf("pipeline = %+v", p)
	}

	// A reply without its block: a notice and a re-request, nothing else.
	client.mu.Lock()
	client.response = llm.ChatResponse{Message: llm.ChatMessage{Role: "assistant", Content: "sorry, no block"}}
	client.mu.Unlock()
	if _, _, err := focusStoreFor(store).Update(sess.ID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		next, _, err := focuspipeline.Apply(p, focuspipeline.Event{Kind: focuspipeline.EventGate, Gate: "plan", Action: "approve"}, time.Now())
		return next, err
	}); err != nil {
		t.Fatal(err)
	}
	rec = focusRequest(t, handler, http.MethodPost, "/v1/chat", `{"session_id":"`+sess.ID+`","message":"go"}`, false)
	if !strings.Contains(rec.Body.String(), `"next_prompt":"Your last reply did not end`) {
		t.Fatalf("no re-request in %s", rec.Body.String())
	}
	p, _, _ = focusStoreFor(store).Get(sess.ID)
	last2 := p.Cards[len(p.Cards)-1]
	if last2.Kind != focuspipeline.CardNotice || last2.Turn != 2 || p.Current != focuspipeline.StageBuild {
		t.Fatalf("pipeline = %+v", p)
	}

	// A session without a pipeline gets no event.
	plain, _ := store.Create("plain")
	rec = focusRequest(t, handler, http.MethodPost, "/v1/chat", `{"session_id":"`+plain.ID+`","message":"hi"}`, false)
	if strings.Contains(rec.Body.String(), `"type":"pipeline"`) {
		t.Fatal("pipeline event for a plain session")
	}
}

func TestFocusPipelineRemovedWithSession(t *testing.T) {
	root := t.TempDir()
	store := session.NewStore(root)
	var other []string
	attachSessionDeleteHooks(store,
		nil,
		func(id string) { other = append(other, id) },
		focusPipelineCleanup(store, zerolog.Nop()),
	)
	sess := focusSession(t, store, "g")
	path := filepath.Join(root, "sessions", sess.ID+".pipeline.json")
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(sess.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("pipeline survived its session: %v", err)
	}
	if len(other) != 1 || other[0] != sess.ID {
		t.Fatalf("chained hook not run: %v", other)
	}

	// Orphans left from before are swept, live ones kept.
	live := focusSession(t, store, "g")
	if err := focusStoreFor(store).Save(focuspipeline.New("gone", "g", time.Now())); err != nil {
		t.Fatal(err)
	}
	if n := sweepOrphanFocusPipelines(store, zerolog.Nop()); n != 1 {
		t.Fatalf("swept %d", n)
	}
	if _, ok, _ := focusStoreFor(store).Get(live.ID); !ok {
		t.Fatal("live pipeline swept")
	}
}

func TestFocusAdvance(t *testing.T) {
	f := newWorktreeFixture(t)
	h := newFocusPipelineHandler(f.store, f.c, nil, zerolog.Nop())
	sess := plannedFocusSession(t, f.store)
	advanceURL := "/v1/focus/pipelines/" + sess.ID + "/advance"

	// The plan gate is open: only the gate may pass the plan stage.
	rec := focusRequest(t, h, http.MethodPost, advanceURL, `{"stage":"plan"}`, false)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"open_gate":"plan"`) {
		t.Fatalf("advance with open gate: %d %s", rec.Code, rec.Body.String())
	}
	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+sess.ID+"/gates/plan", `{"action":"approve"}`, false); rec.Code != http.StatusOK {
		t.Fatalf("approve: %d", rec.Code)
	}

	rec = focusRequest(t, h, http.MethodPost, advanceURL, `{"stage":"build"}`, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("advance: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Pipeline   focuspipeline.Pipeline `json:"pipeline"`
		NextPrompt string                 `json:"next_prompt"`
	}
	decodeInto(t, rec, &out)
	// focusPlanReply skips review and pr_review.
	if out.Pipeline.Current != focuspipeline.StagePR || out.NextPrompt != "Approved. Start the pr stage." {
		t.Fatalf("out = %+v", out)
	}
	if saved, _, _ := focusStoreFor(f.store).Get(sess.ID); saved.Current != focuspipeline.StagePR {
		t.Fatalf("saved current = %s", saved.Current)
	}

	// A stale tab passing build again: 409 with the current pipeline.
	rec = focusRequest(t, h, http.MethodPost, advanceURL, `{"stage":"build"}`, false)
	var conflict struct {
		Error    string                 `json:"error"`
		Pipeline focuspipeline.Pipeline `json:"pipeline"`
	}
	decodeInto(t, rec, &conflict)
	if rec.Code != http.StatusConflict || conflict.Error == "" || conflict.Pipeline.Current != focuspipeline.StagePR {
		t.Fatalf("stale advance: %d %s", rec.Code, rec.Body.String())
	}

	if rec := focusRequest(t, h, http.MethodPost, advanceURL, `{`, false); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad body: %d", rec.Code)
	}
	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/nope/advance", `{"stage":"build"}`, false); rec.Code != http.StatusNotFound {
		t.Fatalf("missing: %d", rec.Code)
	}
}

func TestFocusStop(t *testing.T) {
	f := newWorktreeFixture(t)
	h := newFocusPipelineHandler(f.store, f.c, nil, zerolog.Nop())
	sess := plannedFocusSession(t, f.store)
	stopURL := "/v1/focus/pipelines/" + sess.ID + "/stop"

	rec := focusRequest(t, h, http.MethodPost, stopURL, "", false)
	if rec.Code != http.StatusOK {
		t.Fatalf("stop: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Pipeline   focuspipeline.Pipeline `json:"pipeline"`
		NextPrompt string                 `json:"next_prompt"`
	}
	decodeInto(t, rec, &out)
	st, _ := out.Pipeline.Stage(focuspipeline.StagePlan)
	if st.Status != focuspipeline.StatusBlocked || out.Pipeline.OpenGate != "" || out.NextPrompt != "" {
		t.Fatalf("out = %+v", out)
	}
	if c := out.Pipeline.Cards[0]; c.State != focuspipeline.CardDecided || c.Decision != focuspipeline.GateStop {
		t.Fatalf("gate card = %+v", c)
	}

	// Already stopped: 409 with the pipeline, and it stays as it was.
	rec = focusRequest(t, h, http.MethodPost, stopURL, "", false)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"status":"blocked"`) {
		t.Fatalf("second stop: %d %s", rec.Code, rec.Body.String())
	}
	if saved, _, _ := focusStoreFor(f.store).Get(sess.ID); !saved.UpdatedAt.Equal(out.Pipeline.UpdatedAt) {
		t.Fatal("a refused stop changed the pipeline")
	}
	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/nope/stop", "", false); rec.Code != http.StatusNotFound {
		t.Fatalf("missing: %d", rec.Code)
	}
}

func TestFocusResume(t *testing.T) {
	f := newWorktreeFixture(t)
	h := newFocusPipelineHandler(f.store, f.c, nil, zerolog.Nop())
	sess := plannedFocusSession(t, f.store)
	base := "/v1/focus/pipelines/" + sess.ID

	// Not stopped yet: G1 is open.
	if rec := focusRequest(t, h, http.MethodPost, base+"/resume", "", false); rec.Code != http.StatusConflict {
		t.Fatalf("resume before stop: %d %s", rec.Code, rec.Body.String())
	}
	if rec := focusRequest(t, h, http.MethodPost, base+"/stop", "", false); rec.Code != http.StatusOK {
		t.Fatalf("stop: %d %s", rec.Code, rec.Body.String())
	}
	// A chat turn in the stopped session carries the stopped note, not a
	// stage's instructions.
	if msg, _ := appendFocusGuidance("let's resume", f.store, sess.ID, zerolog.Nop()); !strings.Contains(msg, "pipeline is stopped") || strings.Contains(msg, "<focus-plan>") {
		t.Fatalf("stopped guidance = %q", msg)
	}

	rec := focusRequest(t, h, http.MethodPost, base+"/resume", "", false)
	if rec.Code != http.StatusOK {
		t.Fatalf("resume: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Pipeline   focuspipeline.Pipeline `json:"pipeline"`
		NextPrompt string                 `json:"next_prompt"`
	}
	decodeInto(t, rec, &out)
	st, _ := out.Pipeline.Stage(focuspipeline.StagePlan)
	if st.Status != focuspipeline.StatusActive || out.Pipeline.OpenGate != focuspipeline.GatePlan || out.NextPrompt != "" {
		t.Fatalf("out = %+v", out)
	}
	if n := len(out.Pipeline.Cards); n != 2 || out.Pipeline.Cards[1].State != focuspipeline.CardUnseen {
		t.Fatalf("cards = %+v", out.Pipeline.Cards)
	}

	if rec := focusRequest(t, h, http.MethodPost, base+"/resume", "", false); rec.Code != http.StatusConflict {
		t.Fatalf("second resume: %d", rec.Code)
	}
	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/nope/resume", "", false); rec.Code != http.StatusNotFound {
		t.Fatalf("missing: %d", rec.Code)
	}
}

// currentFocusMark is the mark a turn starting now would carry.
func currentFocusMark(t *testing.T, store *session.Store, sessionID string) *focusTurnMark {
	t.Helper()
	_, mark := appendFocusGuidance("x", store, sessionID, zerolog.Nop())
	if mark == nil {
		t.Fatal("no focus mark: pipeline missing or inactive")
	}
	return mark
}

func approvePlanVia(t *testing.T, h http.Handler, sessionID string) *httptest.ResponseRecorder {
	t.Helper()
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		done <- focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+sessionID+"/gates/plan", `{"action":"approve"}`, false)
	}()
	select {
	case rec := <-done:
		return rec
	case <-time.After(5 * time.Second):
		t.Fatal("deadlock: plan approval never returned")
		return nil
	}
}

// Plan approval writes session tasks, whose saved hook (the work ledger
// sync) takes the session index lock; a session delete holds that lock and
// runs the pipeline delete hook. The two must never wait on each other.
func TestFocusPlanApprovalDoesNotDeadlockWithSessionDelete(t *testing.T) {
	f := newWorktreeFixture(t)
	attachSessionDeleteHooks(f.store, focusPipelineCleanup(f.store, zerolog.Nop()))
	h := newFocusPipelineHandler(f.store, f.c, nil, zerolog.Nop())

	// The deleter runs inside the tasks hook: under the old lock order the
	// approval held the pipeline folder lock here and the delete hook needed
	// it, so this hung forever.
	victim := focusSession(t, f.store, "doomed")
	f.store.SetTasksSavedHook(func(string, session.SessionTasks) {
		_, _ = f.store.Get(victim.ID) // index lock, like the work ledger sync
		_ = f.store.Delete(victim.ID)
	})
	sess := plannedFocusSession(t, f.store)
	if rec := approvePlanVia(t, h, sess.ID); rec.Code != http.StatusOK {
		t.Fatalf("approve: %d %s", rec.Code, rec.Body.String())
	}
	if _, ok, _ := focusStoreFor(f.store).Get(victim.ID); ok {
		t.Fatal("deleted session kept its pipeline")
	}

	// And under real concurrency: approvals and deletes interleaved.
	f.store.SetTasksSavedHook(func(id string, _ session.SessionTasks) { _, _ = f.store.Get(id) })
	const n = 8
	approvals := make([]session.Session, n)
	doomed := make([]session.Session, n)
	for i := range approvals {
		approvals[i] = plannedFocusSession(t, f.store)
		doomed[i] = focusSession(t, f.store, "doomed")
	}
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		var wg sync.WaitGroup
		for i := 0; i < n; i++ {
			wg.Add(2)
			go func(id string) {
				defer wg.Done()
				focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+id+"/gates/plan", `{"action":"approve"}`, false)
			}(approvals[i].ID)
			go func(id string) { defer wg.Done(); _ = f.store.Delete(id) }(doomed[i].ID)
		}
		wg.Wait()
	}()
	select {
	case <-finished:
	case <-time.After(10 * time.Second):
		t.Fatal("deadlock between plan approvals and session deletes")
	}
	for _, s := range approvals {
		if tasks, _ := f.store.GetTasks(s.ID); tasks.Contract == nil {
			t.Fatalf("session %s has no contract", s.ID)
		}
	}
}

func TestFocusPlanApprovalTasksWriteFailure(t *testing.T) {
	f := newWorktreeFixture(t)
	h := newFocusPipelineHandler(f.store, f.c, nil, zerolog.Nop())
	sess := plannedFocusSession(t, f.store)
	// A folder where the tasks file belongs makes the write fail.
	if err := os.MkdirAll(filepath.Join(f.store.WorkspaceDir(), "sessions", sess.ID+".tasks.json", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	rec := approvePlanVia(t, h, sess.ID)
	if rec.Code != http.StatusOK {
		t.Fatalf("approve: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Pipeline   focuspipeline.Pipeline `json:"pipeline"`
		NextPrompt string                 `json:"next_prompt"`
		Warning    string                 `json:"warning"`
	}
	decodeInto(t, rec, &out)
	last := out.Pipeline.Cards[len(out.Pipeline.Cards)-1]
	if out.Warning == "" || last.Kind != focuspipeline.CardNotice || last.Title != focusNoticeTasksNotSaved || out.Pipeline.Current != focuspipeline.StageBuild {
		t.Fatalf("out = %+v", out)
	}
	saved, _, _ := focusStoreFor(f.store).Get(sess.ID)
	if saved.Cards[len(saved.Cards)-1].Title != focusNoticeTasksNotSaved {
		t.Fatal("notice not saved")
	}
	// Nothing is left locked.
	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+sess.ID+"/stop", "", false); rec.Code != http.StatusOK {
		t.Fatalf("stop after failure: %d", rec.Code)
	}
}

// A reply is judged against the stage its guidance was built for: when the
// developer passes the stage mid-turn, the late reply changes nothing.
func TestFocusAfterTurnIgnoresStaleStage(t *testing.T) {
	store := session.NewStore(t.TempDir())
	sess := plannedFocusSession(t, store)
	fs := focusStoreFor(store)
	approve := func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		next, _, err := focuspipeline.Apply(p, focuspipeline.Event{Kind: focuspipeline.EventGate, Gate: "plan", Action: "approve"}, time.Now())
		return next, err
	}

	// Guidance built in plan; the plan is approved before the reply ends.
	mark := currentFocusMark(t, store, sess.ID)
	if _, _, err := fs.Update(sess.ID, approve); err != nil {
		t.Fatal(err)
	}
	before, _, _ := fs.Get(sess.ID)
	if _, next, ok := focusAfterTurn(store, sess.ID, store.TranscriptPath(sess.ID), "no block here", mark, time.Now(), nil, zerolog.Nop()); ok || next.Kind != focuspipeline.ActionNone {
		t.Fatalf("stale turn applied: ok=%v next=%q", ok, next)
	}
	after, _, _ := fs.Get(sess.ID)
	if len(after.Cards) != len(before.Cards) || !after.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatal("stale turn changed the pipeline")
	}

	// Same stage, later iteration: stale too.
	mark = currentFocusMark(t, store, sess.ID)
	if _, _, err := fs.Update(sess.ID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		for i := range p.Stages {
			if p.Stages[i].ID == p.Current {
				p.Stages[i].Iteration++
			}
		}
		return p, nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := focusAfterTurn(store, sess.ID, store.TranscriptPath(sess.ID), "x", mark, time.Now(), nil, zerolog.Nop()); ok {
		t.Fatal("turn from an earlier iteration applied")
	}

	// A turn without a mark (no guidance was injected) never applies.
	if _, _, ok := focusAfterTurn(store, sess.ID, store.TranscriptPath(sess.ID), "x", nil, time.Now(), nil, zerolog.Nop()); ok {
		t.Fatal("unmarked turn applied")
	}

	// The current mark still works.
	if _, next, ok := focusAfterTurn(store, sess.ID, store.TranscriptPath(sess.ID), "x", currentFocusMark(t, store, sess.ID), time.Now(), nil, zerolog.Nop()); !ok || next.Kind == focuspipeline.ActionNone {
		t.Fatalf("current turn: ok=%v next=%q", ok, next)
	}
}

func TestFocusSlashCommandTurnLeavesPipelineAlone(t *testing.T) {
	root := t.TempDir()
	store := session.NewStore(root)
	sess := focusSession(t, store, "ship it")
	client := &mockLLMClient{response: llm.ChatResponse{Message: llm.ChatMessage{Role: "assistant", Content: "done, no block"}}}
	handler := newChatAPIHandlerWithRuntimeConfig(root, store, client, nil, zerolog.Nop(), 2, nil, "", defaultChatToolingOptions())

	rec := focusRequest(t, handler, http.MethodPost, "/v1/chat", `{"session_id":"`+sess.ID+`","message":"/not-a-command please"}`, false)
	if !strings.Contains(rec.Body.String(), `"type":"done"`) {
		t.Fatalf("turn did not complete: %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `"type":"pipeline"`) {
		t.Fatal("a slash-command turn fed the pipeline")
	}
	if p, _, _ := focusStoreFor(store).Get(sess.ID); len(p.Cards) != 0 {
		t.Fatalf("cards = %+v", p.Cards)
	}
}

// createFocusDriver is a driver bound to a fake turn runner over the
// worktree fixture's session store, for creates that start the first turn.
func createFocusDriver(t *testing.T, store *session.Store, reply string) (*focusDriver, *fakeFocusTurns) {
	t.Helper()
	d := newFocusDriver(zerolog.Nop())
	t.Cleanup(func() { d.Close(context.Background()) })
	d.idlePoll = 5 * time.Millisecond
	d.goalTick = 5 * time.Millisecond
	d.sessions = store
	d.feeds = newChatTurnFeeds()
	d.activity = newChatActivity(store, nil)
	d.cancels = newChatCancelRegistry()
	turns := &fakeFocusTurns{t: t, store: store, driver: d, reply: func(int, string) string { return reply }}
	d.runTurn = turns.run
	return d, turns
}

type focusCreated struct {
	SessionID string                 `json:"session_id"`
	Pipeline  focuspipeline.Pipeline `json:"pipeline"`
	Started   bool                   `json:"started"`
}

// A create never starts the pipeline by itself: the caller sends the first
// turn (the console does, with its attachments) unless it asks with start.
func TestFocusCreateLeavesTheFirstTurnToTheCaller(t *testing.T) {
	f := newWorktreeFixture(t)
	d, turns := createFocusDriver(t, f.store, focusPlanReply)
	h := newFocusPipelineHandler(f.store, f.c, d, zerolog.Nop())

	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":"g","kickoff":"g, in detail","cwd":`+jsonString(f.repo)+`}`, true)
	var out focusCreated
	decodeInto(t, rec, &out)
	if rec.Code != http.StatusCreated || out.Started || out.Pipeline.PendingTurn != "" {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	time.Sleep(50 * time.Millisecond)
	if d.running(out.SessionID) || len(turns.seen()) != 0 {
		t.Fatalf("a create without start ran turns: %q", turns.seen())
	}
}

func TestFocusCreateStartSendsTheFirstTurn(t *testing.T) {
	f := newWorktreeFixture(t)
	d, turns := createFocusDriver(t, f.store, focusPlanReply)
	h := newFocusPipelineHandler(f.store, f.c, d, zerolog.Nop())

	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":"g","kickoff":" g, in detail ","start":true,"cwd":`+jsonString(f.repo)+`}`, true)
	var out focusCreated
	decodeInto(t, rec, &out)
	if rec.Code != http.StatusCreated || !out.Started {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	// The response already marks the turn as owed, so a console opening the
	// pipeline before the turn claims the session sends no kickoff itself.
	if out.Pipeline.PendingTurn != "g, in detail" {
		t.Fatalf("pending turn of the created pipeline = %q", out.Pipeline.PendingTurn)
	}
	waitFor(t, "the plan gate", func() bool { return pipelineOf(t, f.store, out.SessionID).OpenGate == focuspipeline.GatePlan })
	waitDriverIdle(t, d, out.SessionID)
	if got := turns.seen(); len(got) != 1 || got[0] != "g, in detail" {
		t.Fatalf("turns = %q", got)
	}
	if p := pipelineOf(t, f.store, out.SessionID); p.PendingTurn != "" {
		t.Fatalf("the completed first turn is still owed: %q", p.PendingTurn)
	}

	// With no kickoff the goal is the first turn.
	rec = focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":"just the goal","start":true,"cwd":`+jsonString(f.repo)+`}`, true)
	var plain focusCreated
	decodeInto(t, rec, &plain)
	waitFor(t, "the goal turn", func() bool { return len(turns.seen()) == 2 })
	waitDriverIdle(t, d, plain.SessionID)
	if got := turns.seen(); got[1] != "just the goal" {
		t.Fatalf("turns = %q", got)
	}
}

// A first turn that fails must not leave the pipeline silently idle.
func TestFocusCreateStartFailedFirstTurnRaisesTheBlockedGate(t *testing.T) {
	f := newWorktreeFixture(t)
	d, turns := createFocusDriver(t, f.store, focusPlanReply)
	turns.fail = func(int) error { return errors.New("provider down") }
	h := newFocusPipelineHandler(f.store, f.c, d, zerolog.Nop())

	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":"g","start":true,"cwd":`+jsonString(f.repo)+`}`, true)
	var out focusCreated
	decodeInto(t, rec, &out)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	waitFor(t, "the blocked gate", func() bool { return pipelineOf(t, f.store, out.SessionID).OpenGate == focuspipeline.GateBlocked })
	waitDriverIdle(t, d, out.SessionID)
	if got := turns.seen(); len(got) != 1 {
		t.Fatalf("turns = %q", got)
	}
}

func TestFocusCreateStartNeedsADriver(t *testing.T) {
	f := newWorktreeFixture(t)
	h := newFocusPipelineHandler(f.store, f.c, nil, zerolog.Nop())
	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":"g","start":true,"cwd":`+jsonString(f.repo)+`}`, true)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("start without a driver = %d %s", rec.Code, rec.Body.String())
	}
	if list, _ := f.store.List(); len(list) != 0 {
		t.Fatalf("a refused start left sessions: %+v", list)
	}
}

// start and goal mode together send one first turn, not one each.
func TestFocusCreateStartWithGoalModeSendsOneFirstTurn(t *testing.T) {
	f := newWorktreeFixture(t)
	d, turns := createFocusDriver(t, f.store, focusPlanReply)
	turns.block = func(n int) bool { return n > 1 } // hold whatever goal mode sends next
	h := newFocusPipelineHandler(f.store, f.c, d, zerolog.Nop())

	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":"ship it","start":true,"goal_mode":true,"cwd":`+jsonString(f.repo)+`}`, true)
	var out focusCreated
	decodeInto(t, rec, &out)
	if rec.Code != http.StatusCreated || !out.Pipeline.GoalActive() {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	waitFor(t, "goal mode to move past the plan", func() bool { return len(turns.seen()) >= 2 })
	got := turns.seen()
	if got[0] != "ship it" || got[1] == "ship it" {
		t.Fatalf("turns = %q", got)
	}
	if p := pipelineOf(t, f.store, out.SessionID); p.Current == focuspipeline.StagePlan {
		t.Fatalf("goal mode never approved the plan: %+v", p.Stages)
	}
}

// The list carries the pull request's number and check counts, nothing
// before one is found.
func TestFocusListPR(t *testing.T) {
	if got := focusListPROf(focuspipeline.Pipeline{}); got != nil {
		t.Fatalf("no PR: %+v", got)
	}
	if got := focusListPROf(focuspipeline.Pipeline{PR: &focuspipeline.PRInfo{}}); got != nil {
		t.Fatalf("no number: %+v", got)
	}
	p := focuspipeline.Pipeline{PR: &focuspipeline.PRInfo{
		Number: 12, URL: "https://example.test/pr/12", State: "OPEN",
		Checks: []focuspipeline.PRCheck{{Name: "a", State: "SUCCESS"}, {Name: "b", State: "PENDING"}},
	}}
	got := focusListPROf(p)
	if got == nil || got.Number != 12 || got.State != "OPEN" || got.Checks.Passed+got.Checks.Pending+got.Checks.Failed != 2 {
		t.Fatalf("PR: %+v", got)
	}
}

func TestFocusListEngine(t *testing.T) {
	cases := []struct {
		name string
		p    focuspipeline.Pipeline
		want string
	}{
		{"engine ref", focuspipeline.Pipeline{Engine: &focuspipeline.EngineChoice{Ref: "codex:gpt-5.6-luna"}}, "codex:gpt-5.6-luna"},
		{"exec tier", focuspipeline.Pipeline{ExecTier: &focuspipeline.ExecTier{Tier: "light"}}, "light"},
		{"both", focuspipeline.Pipeline{Engine: &focuspipeline.EngineChoice{Ref: "claude:opus"}, ExecTier: &focuspipeline.ExecTier{Tier: "light"}}, "claude:opus"},
		{"empty ref", focuspipeline.Pipeline{Engine: &focuspipeline.EngineChoice{}}, ""},
		{"auto", focuspipeline.Pipeline{}, ""},
	}
	for _, c := range cases {
		if got := focusListEngine(c.p); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

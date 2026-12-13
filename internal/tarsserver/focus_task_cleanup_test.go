package tarsserver

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devlikebear/tars/internal/apptool"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/focusprobe"
	"github.com/rs/zerolog"
)

// cleanupTask creates an isolated focus task in the fixture's repository,
// pushes its branch to a bare remote as its PR head, and gives it an
// artifacts folder.
func cleanupTask(t *testing.T, f *worktreeFixture, h http.Handler, prState string) string {
	t.Helper()
	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":"g","cwd":`+jsonString(f.repo)+`,"isolate":true}`, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		SessionID string `json:"session_id"`
	}
	decodeInto(t, rec, &created)
	id := created.SessionID
	sess, err := f.store.Get(id)
	if err != nil || sess.Worktree == nil {
		t.Fatalf("not isolated: %v %+v", err, sess)
	}
	branch := sess.Worktree.Branch
	gitRun(t, sess.Worktree.Path, "push", "-q", "origin", branch)
	if _, _, err := focusStoreFor(f.store).Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		p.PR = &focuspipeline.PRInfo{Number: 3, State: prState, HeadRef: branch}
		return p, nil
	}); err != nil {
		t.Fatal(err)
	}
	art := filepath.Join(f.store.WorkspaceDir(), "artifacts", id)
	if err := os.MkdirAll(art, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(art, "out.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	return id
}

func cleanupFixture(t *testing.T) (*worktreeFixture, http.Handler) {
	t.Helper()
	isolateGitEnv(t)
	f := newWorktreeFixture(t)
	remote := t.TempDir()
	gitRun(t, remote, "init", "-q", "--bare", "-b", "main")
	gitRun(t, f.repo, "remote", "add", "origin", remote)
	gitRun(t, f.repo, "push", "-q", "origin", "main")
	gitRun(t, f.repo, "remote", "set-head", "origin", "main")
	return f, newFocusPipelineHandler(f.store, f.c, nil, zerolog.Nop())
}

func getCleanupPlan(t *testing.T, h http.Handler, id, action string) focuspipeline.CleanupPlan {
	t.Helper()
	rec := focusRequest(t, h, http.MethodGet, "/v1/focus/pipelines/"+id+"/cleanup-plan?action="+action, "", true)
	if rec.Code != http.StatusOK {
		t.Fatalf("plan: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Plan focuspipeline.CleanupPlan `json:"plan"`
	}
	decodeInto(t, rec, &out)
	return out.Plan
}

func TestFocusTaskArchiveCleansAndHidesTheTask(t *testing.T) {
	f, h := cleanupFixture(t)
	id := cleanupTask(t, f, h, "MERGED")
	sess, _ := f.store.Get(id)
	wt := *sess.Worktree
	ctx := context.Background()

	if rec := focusRequest(t, h, http.MethodGet, "/v1/focus/pipelines/"+id+"/cleanup-plan?action=archive", "", false); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin: %d", rec.Code)
	}
	if rec := focusRequest(t, h, http.MethodGet, "/v1/focus/pipelines/"+id+"/cleanup-plan?action=nope", "", true); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad action: %d", rec.Code)
	}
	plan := getCleanupPlan(t, h, id, "archive")
	if !plan.NeedsForce {
		t.Fatalf("a task at its plan stage is still working: %+v", plan)
	}
	kinds := map[string]bool{}
	for _, it := range plan.Items {
		if it.Skip == "" {
			kinds[it.Kind] = true
		}
	}
	for _, k := range []string{focuspipeline.CleanupWorktree, focuspipeline.CleanupLocalBranch, focuspipeline.CleanupRemoteBranch, focuspipeline.CleanupArtifacts} {
		if !kinds[k] {
			t.Errorf("plan misses %s: %+v", k, plan.Items)
		}
	}

	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+id+"/archive", `{"token":"stale","force":true}`, true); rec.Code != http.StatusConflict {
		t.Fatalf("stale token: %d %s", rec.Code, rec.Body.String())
	}
	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+id+"/archive", `{"token":"`+plan.Token+`"}`, true); rec.Code != http.StatusConflict {
		t.Fatalf("no force: %d %s", rec.Code, rec.Body.String())
	}
	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+id+"/archive", `{"token":"`+plan.Token+`","force":true}`, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("archive: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Pipeline focuspipeline.Pipeline `json:"pipeline"`
		Results  []focusCleanupResult   `json:"results"`
	}
	decodeInto(t, rec, &out)
	for _, r := range out.Results {
		if r.Status != "done" {
			t.Errorf("item %s: %+v", r.ID, r)
		}
	}
	if !out.Pipeline.Archived() || focusListPhase(out.Pipeline) != "stopped" {
		t.Fatalf("archived pipeline: %+v", out.Pipeline)
	}
	if _, err := os.Stat(wt.Path); !os.IsNotExist(err) {
		t.Errorf("worktree left: %v", err)
	}
	if focusprobe.BranchExists(ctx, f.repo, wt.Branch) {
		t.Error("local branch left")
	}
	if ok, known := focusprobe.RemoteBranchExists(ctx, f.repo, "origin", wt.Branch); ok || !known {
		t.Errorf("remote branch: %v %v", ok, known)
	}
	if _, err := os.Stat(filepath.Join(f.store.WorkspaceDir(), "artifacts", id)); !os.IsNotExist(err) {
		t.Error("artifacts left")
	}
	if s, _ := f.store.Get(id); s.ArchivedAt == nil {
		t.Error("session not archived")
	}

	var board, archived []focusListItem
	decodeInto(t, focusRequest(t, h, http.MethodGet, "/v1/focus/pipelines", "", true), &board)
	decodeInto(t, focusRequest(t, h, http.MethodGet, "/v1/focus/pipelines?archived=1", "", true), &archived)
	if len(board) != 0 || len(archived) != 1 || archived[0].ArchivedAt == nil {
		t.Fatalf("board %d archived %d", len(board), len(archived))
	}
	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+id+"/resume", "", true); rec.Code != http.StatusConflict {
		t.Fatalf("resume archived: %d", rec.Code)
	}
	if rec := focusRequest(t, h, http.MethodGet, "/v1/focus/pipelines/"+id+"/cleanup-plan?action=archive", "", true); rec.Code != http.StatusConflict {
		t.Fatalf("archive twice: %d", rec.Code)
	}

	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+id+"/unarchive", "", true); rec.Code != http.StatusOK {
		t.Fatalf("unarchive: %d %s", rec.Code, rec.Body.String())
	}
	decodeInto(t, focusRequest(t, h, http.MethodGet, "/v1/focus/pipelines", "", true), &board)
	if len(board) != 1 {
		t.Fatalf("restored task not on the board: %d", len(board))
	}
	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+id+"/unarchive", "", true); rec.Code != http.StatusConflict {
		t.Fatalf("unarchive twice: %d", rec.Code)
	}
}

func TestFocusTaskDeleteKeepsOpenPRBranchAndLeftOutItems(t *testing.T) {
	f, h := cleanupFixture(t)
	id := cleanupTask(t, f, h, "OPEN")
	sess, _ := f.store.Get(id)
	branch := sess.Worktree.Branch
	ctx := context.Background()
	art := filepath.Join(f.store.WorkspaceDir(), "artifacts", id)

	plan := getCleanupPlan(t, h, id, "delete")
	openWarn := false
	for _, w := range plan.Warnings {
		openWarn = openWarn || w.Code == focuspipeline.WarnPROpen
	}
	if !openWarn {
		t.Fatalf("open PR not warned: %+v", plan.Warnings)
	}
	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+id+"/delete",
		`{"token":"`+plan.Token+`","force":true,"leave_out":["artifacts:`+art+`"]}`, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := f.store.Get(id); err == nil {
		t.Fatal("session still there")
	}
	if _, ok, _ := focusStoreFor(f.store).Get(id); ok {
		t.Fatal("pipeline still there")
	}
	if ok, _ := focusprobe.RemoteBranchExists(ctx, f.repo, "origin", branch); !ok {
		t.Error("the open PR's remote branch must stay")
	}
	if focusprobe.BranchExists(ctx, f.repo, branch) {
		t.Error("local branch left")
	}
	if _, err := os.Stat(art); err != nil {
		t.Error("left-out artifacts were removed")
	}
	if rec := focusRequest(t, h, http.MethodGet, "/v1/focus/pipelines/"+id+"/cleanup-plan?action=delete", "", true); rec.Code != http.StatusNotFound {
		t.Fatalf("deleted task plan: %d", rec.Code)
	}
}

func TestFocusTaskCleanupSkipsBranchesAnotherTaskUses(t *testing.T) {
	f, h := cleanupFixture(t)
	a := cleanupTask(t, f, h, "MERGED")
	b := cleanupTask(t, f, h, "MERGED")
	sessA, _ := f.store.Get(a)
	// b's PR head is a's branch.
	if _, _, err := focusStoreFor(f.store).Update(b, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		p.PR.HeadRef = sessA.Worktree.Branch
		return p, nil
	}); err != nil {
		t.Fatal(err)
	}
	plan := getCleanupPlan(t, h, a, "delete")
	for _, it := range plan.Items {
		if it.Target == sessA.Worktree.Branch && it.Skip != "another task uses this branch" {
			t.Errorf("shared branch not kept: %+v", it)
		}
	}
}

func TestFocusTasksToolPlansThenActs(t *testing.T) {
	f, h := cleanupFixture(t)
	id := cleanupTask(t, f, h, "MERGED")
	ctx := context.Background()
	tool := apptool.NewFocusTasksTool(newFocusTaskTool(f.store, f.c, nil, zerolog.Nop()))
	run := func(params string) apptool.Result {
		t.Helper()
		res, err := tool.Execute(ctx, json.RawMessage(params))
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	if res := run(`{"action":"list"}`); res.IsError || !strings.Contains(res.Text(), id) {
		t.Fatalf("list: %s", res.Text())
	}
	res := run(`{"action":"plan","session_id":"` + id + `","plan_action":"delete"}`)
	var planned struct {
		Plan focuspipeline.CleanupPlan `json:"plan"`
	}
	if res.IsError || json.Unmarshal([]byte(res.Text()), &planned) != nil || planned.Plan.Token == "" {
		t.Fatalf("plan: %s", res.Text())
	}
	if res := run(`{"action":"delete","session_id":"` + id + `","token":"` + planned.Plan.Token + `"}`); !res.IsError || !strings.Contains(res.Text(), "force") {
		t.Fatalf("a working task needs force: %s", res.Text())
	}
	if res := run(`{"action":"delete","session_id":"` + id + `","token":"` + planned.Plan.Token + `","force":true}`); res.IsError || !strings.Contains(res.Text(), `"deleted":true`) {
		t.Fatalf("delete: %s", res.Text())
	}
	if _, err := f.store.Get(id); err == nil {
		t.Fatal("session still there")
	}
}

func TestFocusTasksToolWanted(t *testing.T) {
	f, h := cleanupFixture(t)
	id := cleanupTask(t, f, h, "MERGED")
	if focusTasksToolWanted(f.store, id) {
		t.Fatal("a pipeline's own session never gets the tool")
	}
	main, err := f.store.EnsureMain()
	if err != nil {
		t.Fatal(err)
	}
	if !focusTasksToolWanted(f.store, main.ID) {
		t.Fatal("the main session gets the tool")
	}
	plain, err := f.store.Create("chat")
	if err != nil {
		t.Fatal(err)
	}
	if focusTasksToolWanted(f.store, plain.ID) || focusTasksToolWanted(nil, plain.ID) {
		t.Fatal("an ordinary chat does not")
	}
}

func TestFocusTaskCleanupRefusals(t *testing.T) {
	f, h := cleanupFixture(t)
	id := cleanupTask(t, f, h, "MERGED")
	ctx := context.Background()
	base := "/v1/focus/pipelines/" + id

	if rec := focusRequest(t, h, http.MethodGet, "/v1/focus/pipelines/nope/cleanup-plan?action=archive", "", true); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown task: %d", rec.Code)
	}
	if rec := focusRequest(t, h, http.MethodPost, base+"/unarchive", "", true); rec.Code != http.StatusConflict {
		t.Fatalf("unarchive a live task: %d %s", rec.Code, rec.Body.String())
	}
	if rec := focusRequest(t, h, http.MethodPost, base+"/archive", `{"token":"stale","force":true}`, true); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "plan_changed") {
		t.Fatalf("stale token: %d %s", rec.Code, rec.Body.String())
	}

	tool := apptool.NewFocusTasksTool(newFocusTaskTool(f.store, f.c, nil, zerolog.Nop()))
	run := func(params string) apptool.Result {
		t.Helper()
		res, err := tool.Execute(ctx, json.RawMessage(params))
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	if res := run(`{"action":"plan","session_id":"nope"}`); !res.IsError {
		t.Fatalf("plan of an unknown task: %s", res.Text())
	}
	if res := run(`{"action":"archive","session_id":"` + id + `","token":"stale","force":true}`); !res.IsError || !strings.Contains(res.Text(), "token") {
		t.Fatalf("stale token through the tool: %s", res.Text())
	}
	plan := getCleanupPlan(t, h, id, "archive")
	if res := run(`{"action":"archive","session_id":"` + id + `","token":"` + plan.Token + `","force":true}`); res.IsError || !strings.Contains(res.Text(), `"archived":true`) {
		t.Fatalf("archive: %s", res.Text())
	}
	if rec := focusRequest(t, h, http.MethodGet, base+"/cleanup-plan?action=archive", "", true); rec.Code != http.StatusConflict {
		t.Fatalf("archive twice: %d", rec.Code)
	}
	if rec := focusRequest(t, h, http.MethodPost, base+"/resume", "", true); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "archived") {
		t.Fatalf("resume an archived task: %d %s", rec.Code, rec.Body.String())
	}
	if res := run(`{"action":"list","archived":true}`); res.IsError || !strings.Contains(res.Text(), id) {
		t.Fatalf("archived list: %s", res.Text())
	}
	if res := run(`{"action":"unarchive","session_id":"` + id + `"}`); res.IsError || !strings.Contains(res.Text(), `"archived":false`) {
		t.Fatalf("unarchive: %s", res.Text())
	}
	if res := run(`{"action":"unarchive","session_id":"` + id + `"}`); !res.IsError {
		t.Fatalf("unarchive twice: %s", res.Text())
	}
}

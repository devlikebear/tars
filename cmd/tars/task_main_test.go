package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
)

// fakeTaskAPI answers by method+path from canned JSON and keeps what was
// sent.
type fakeTaskAPI struct {
	answers map[string]string
	sent    map[string]any
	err     error
}

func (f *fakeTaskAPI) Do(_ context.Context, method, path string, body any, out any) error {
	if f.sent == nil {
		f.sent = map[string]any{}
	}
	f.sent[method+" "+path] = body
	if f.err != nil {
		return f.err
	}
	raw, ok := f.answers[method+" "+path]
	if !ok {
		return errors.New("not found")
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal([]byte(raw), out)
}

const (
	fakeHead  = "1111111111111111111111111111111111111111"
	fakeCarry = "2222222222222222222222222222222222222222"
)

func withFakeGit(t *testing.T, answers map[string]string) *[][]string {
	t.Helper()
	var calls [][]string
	prev := taskGit
	taskGit = func(_ context.Context, _ string, args ...string) (string, error) {
		calls = append(calls, args)
		key := strings.Join(args, " ")
		if out, ok := answers[key]; ok {
			return out, nil
		}
		return "", errors.New("git " + key + ": unexpected")
	}
	t.Cleanup(func() { taskGit = prev })
	return &calls
}

func dirtyRepoGit() map[string]string {
	return map[string]string{
		"rev-parse --show-toplevel":            "/repo",
		"rev-parse --verify HEAD^{commit}":     fakeHead,
		"stash create":                         fakeCarry,
		"ls-files --others --exclude-standard": "notes.txt\nscratch/a.go",
	}
}

func TestTaskStartSendsAHandoffFromHead(t *testing.T) {
	calls := withFakeGit(t, dirtyRepoGit())
	api := &fakeTaskAPI{answers: map[string]string{
		"POST /v1/focus/pipelines": `{"session_id":"abc123","pipeline":{"session_id":"abc123"},"worktree_base":{"commit":"` + fakeHead + `","carried":"` + fakeCarry + `"}}`,
	}}
	var out bytes.Buffer
	err := runTaskStart(context.Background(), &out, nil, api, taskStartOptions{
		goal: "Fix the flaky test", done: "Found the race in x.go", cwd: t.TempDir(),
		checks: []string{" make test ", ""}, goalMode: taskGoalAfterPlan,
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	req, ok := api.sent["POST /v1/focus/pipelines"].(taskStartRequest)
	if !ok {
		t.Fatalf("sent %T", api.sent["POST /v1/focus/pipelines"])
	}
	if !req.Isolate || req.WorktreeBase != "head" || req.Carry != fakeCarry || !req.Start || !req.GoalModeAfterPlan || req.GoalMode {
		t.Fatalf("request: %+v", req)
	}
	if req.HandedOff == nil || req.HandedOff.From != focuspipeline.HandedOffFromClaudeCode {
		t.Fatalf("handed_off: %+v", req.HandedOff)
	}
	if req.Checks == nil || strings.Join(req.Checks.Verify, "|") != "make test" {
		t.Fatalf("checks: %+v", req.Checks)
	}
	for _, want := range []string{"Fix the flaky test", "handed off from a Claude Code session", "111111111111", "uncommitted changes applied", "Found the race in x.go"} {
		if !strings.Contains(req.Kickoff, want) {
			t.Fatalf("kickoff lacks %q:\n%s", want, req.Kickoff)
		}
	}
	// The developer's tree and stash list are left alone: only read-only
	// git commands and `stash create` ran.
	for _, c := range *calls {
		if c[0] == "stash" && c[1] != "create" {
			t.Fatalf("ran git %v", c)
		}
	}
	var got taskStarted
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("%v: %s", err, out.String())
	}
	if got.ID != "abc123" || got.Base.Commit != fakeHead || got.Carry != fakeCarry || got.Untracked != 2 {
		t.Fatalf("answer: %+v", got)
	}
	if len(got.Warnings) != 1 || !strings.Contains(got.Warnings[0], "2 untracked") {
		t.Fatalf("warnings: %v", got.Warnings)
	}
}

func TestTaskStartWarnsWhenTheServerIgnoredHead(t *testing.T) {
	answers := dirtyRepoGit()
	answers["stash create"] = ""
	answers["ls-files --others --exclude-standard"] = ""
	withFakeGit(t, answers)
	api := &fakeTaskAPI{answers: map[string]string{
		"POST /v1/focus/pipelines": `{"session_id":"abc","worktree_base":{"ref":"origin/main","commit":"3333333333333333333333333333333333333333"}}`,
	}}
	var out bytes.Buffer
	if err := runTaskStart(context.Background(), &out, nil, api, taskStartOptions{goal: "g", cwd: t.TempDir(), goalMode: taskGoalOn}, false); err != nil {
		t.Fatal(err)
	}
	req := api.sent["POST /v1/focus/pipelines"].(taskStartRequest)
	if req.Carry != "" || !req.GoalMode || req.GoalModeAfterPlan || req.Checks != nil {
		t.Fatalf("request: %+v", req)
	}
	text := out.String()
	for _, want := range []string{"task abc started", "not this folder's HEAD", "goal mode: on", "tars task status abc"} {
		if !strings.Contains(text, want) {
			t.Fatalf("output lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "carried:") {
		t.Fatalf("a clean tree reported a carry:\n%s", text)
	}
}

func TestTaskStartRefusals(t *testing.T) {
	withFakeGit(t, dirtyRepoGit())
	api := &fakeTaskAPI{}
	cases := map[string]taskStartOptions{
		"a goal is required":  {goalMode: taskGoalAfterPlan},
		"--goal-mode must be": {goal: "g", goalMode: "sometimes"},
		"not both":            {goal: "g", goalFile: "x", goalMode: taskGoalAfterPlan},
	}
	for want, opts := range cases {
		err := runTaskStart(context.Background(), &bytes.Buffer{}, nil, api, opts, false)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%q: %v", want, err)
		}
	}
	if len(api.sent) != 0 {
		t.Fatalf("a refused start reached the server: %v", api.sent)
	}

	withFakeGit(t, map[string]string{})
	err := runTaskStart(context.Background(), &bytes.Buffer{}, nil, api, taskStartOptions{goal: "g", cwd: t.TempDir(), goalMode: taskGoalOff}, false)
	if err == nil || !strings.Contains(err.Error(), "not in a git repository") {
		t.Fatalf("outside a repository: %v", err)
	}

	withFakeGit(t, dirtyRepoGit())
	api.err = errors.New("boom")
	if err := runTaskStart(context.Background(), &bytes.Buffer{}, nil, api, taskStartOptions{goal: "g", cwd: t.TempDir(), goalMode: taskGoalOff}, false); err == nil || !strings.Contains(err.Error(), "start task") {
		t.Fatalf("server error: %v", err)
	}
}

func TestTaskTextReadsAFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "goal.md")
	if err := os.WriteFile(path, []byte("  the goal\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := taskText("", path, "goal"); err != nil || got != "the goal" {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := taskText("", filepath.Join(t.TempDir(), "missing"), "goal"); err == nil {
		t.Fatal("a missing file was read")
	}
}

// mergedPipeline is a handed-off pipeline that finished on a merged PR.
func mergedPipeline() focuspipeline.Pipeline {
	at := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	return focuspipeline.Pipeline{
		SessionID: "abc", Goal: "Fix the flaky test\nmore", Current: focuspipeline.StageMerge,
		Stages: []focuspipeline.Stage{
			{ID: focuspipeline.StagePlan, Status: focuspipeline.StatusDone, Iteration: 1},
			{ID: focuspipeline.StageMerge, Status: focuspipeline.StatusDone, Iteration: 1},
		},
		PR: &focuspipeline.PRInfo{Number: 7, URL: "https://example.test/pr/7", State: focuspipeline.PRStateMerged, MergeOID: "4444", Checks: []focuspipeline.PRCheck{
			{Name: "test", State: focuspipeline.CheckPass}, {Name: "lint", State: focuspipeline.CheckSkipped},
			{Name: "e2e", State: focuspipeline.CheckFail}, {Name: "slow", State: focuspipeline.CheckPending},
		}},
		HandedOff:     &focuspipeline.HandedOff{From: focuspipeline.HandedOffFromClaudeCode},
		HandoffChecks: &focuspipeline.LastChecks{Stage: focuspipeline.StageReview, Round: 2, Results: []focuspipeline.HandoffCheck{{Command: "make test", Passed: true}, {Command: "make lint", ExitCode: 1}}},
		LastFailure:   &focuspipeline.FailureFact{Command: "make lint", ExitCode: 1, Excerpt: "lint: x.go:3 unused"},
		GoalMode:      &focuspipeline.GoalMode{Pushes: 3, MaxPushes: 20, EndReason: focuspipeline.GoalEndFinished},
		WorktreeEnd:   &focuspipeline.WorktreeEnd{Action: "discard"},
		FinishedAt:    &at,
		UpdatedAt:     at,
	}
}

func TestTaskFactsOfAMergedHandoff(t *testing.T) {
	wt := &taskWorktree{Path: "/wt", Branch: "tars/session-abc", BaseCommit: fakeHead}
	f := taskFactsOf(mergedPipeline(), "Fix it", wt, false)
	if f.Phase != "finished" || f.Outcome != "merged" || !f.HandedOff || f.Title != "Fix it" {
		t.Fatalf("facts: %+v", f)
	}
	if f.PR == nil || f.PR.ChecksPassed != 2 || f.PR.ChecksFailed != 1 || f.PR.ChecksPending != 1 || f.PR.MergeCommit != "4444" {
		t.Fatalf("pr: %+v", f.PR)
	}
	if f.Checks == nil || len(f.Checks.Results) != 2 || f.Checks.Results[1].ExitCode != 1 {
		t.Fatalf("checks: %+v", f.Checks)
	}
	if f.LastFailure == nil || f.LastFailure.Excerpt != "" {
		t.Fatalf("status keeps no excerpt: %+v", f.LastFailure)
	}
	if full := taskFactsOf(mergedPipeline(), "", nil, true); full.LastFailure.Excerpt == "" {
		t.Fatal("result lost the excerpt")
	}
	if f.Waiting != nil {
		t.Fatalf("a finished task waits: %+v", f.Waiting)
	}

	var out bytes.Buffer
	writeTaskFacts(&out, taskFactsOf(mergedPipeline(), "", wt, true), true)
	text := out.String()
	for _, want := range []string{
		"task abc  Fix the flaky test", "phase: finished (merged)", "stages: plan=done merge=done",
		"worktree: /wt (branch tars/session-abc, base 111111111111)", "worktree end: discard",
		"pr: #7 MERGED https://example.test/pr/7  ci: 2 passed, 1 failed, 1 pending", "merge commit: 4444",
		"ci fail: e2e", "checks (review round 2):", "pass exit 0  make test", "FAIL exit 1  make lint",
		"last failure: exit 1  make lint", "lint: x.go:3 unused", "goal mode: ended (finished), pushes 3/20",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("output lacks %q:\n%s", want, text)
		}
	}
}

func TestTaskFactsWhatWaits(t *testing.T) {
	p := focuspipeline.Pipeline{
		SessionID: "abc", Goal: "g", Current: focuspipeline.StagePlan, OpenGate: focuspipeline.GatePlan,
		Stages: []focuspipeline.Stage{{ID: focuspipeline.StagePlan, Status: focuspipeline.StatusBlocked}},
		Cards: []focuspipeline.Card{
			{ID: "c1", Kind: focuspipeline.CardGate, Stage: focuspipeline.StagePlan, Title: "Approve plan", State: focuspipeline.CardUnseen},
			{ID: "c2", Kind: focuspipeline.CardDecision, Stage: focuspipeline.StagePlan, Title: "Which database?", State: focuspipeline.CardSeen},
			{ID: "c3", Kind: focuspipeline.CardNotice, Stage: focuspipeline.StagePlan, Title: "fyi", State: focuspipeline.CardUnseen},
		},
		GoalAfterPlan: true,
	}
	f := taskFactsOf(p, "", nil, false)
	if f.Phase != "blocked" || len(f.Waiting) != 2 || f.Waiting[0].ID != "c1" || f.Waiting[1].ID != "c2" {
		t.Fatalf("facts: %+v", f)
	}
	if f.GoalMode == nil || !f.GoalMode.AfterPlan {
		t.Fatalf("goal mode: %+v", f.GoalMode)
	}
	var out bytes.Buffer
	writeTaskFacts(&out, f, false)
	for _, want := range []string{"gate: plan", "waiting on you:", "[gate c1] Approve plan", "[decision c2] Which database?", "turns on when the plan is approved"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("output lacks %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "stages:") {
		t.Fatal("status printed every stage")
	}

	p.OpenGate = ""
	if got := taskPhase(p); got != "stopped" {
		t.Fatalf("phase %q", got)
	}
	p.Stages[0].Status = focuspipeline.StatusActive
	if got := taskPhase(p); got != "active" {
		t.Fatalf("phase %q", got)
	}
}

func TestTaskShowAndList(t *testing.T) {
	raw, _ := json.Marshal(mergedPipeline())
	api := &fakeTaskAPI{answers: map[string]string{
		"GET /v1/focus/pipelines/abc": string(raw),
		"GET /v1/admin/sessions/abc":  `{"title":"Fix it","worktree":{"path":"/wt","branch":"b","base_commit":"` + fakeHead + `"}}`,
		"GET /v1/focus/pipelines":     `[{"session_id":"abc","title":"Fix it","current":"merge","phase":"finished"},{"session_id":"def","title":"Other","current":"build","phase":"blocked","open_gate":"blocked","goal_mode":true}]`,
	}}
	var out bytes.Buffer
	if err := runTaskShow(context.Background(), &out, api, "abc", true, true); err != nil {
		t.Fatal(err)
	}
	var f taskFacts
	if err := json.Unmarshal(out.Bytes(), &f); err != nil || f.Outcome != "merged" || f.Worktree == nil || f.Title != "Fix it" {
		t.Fatalf("%v %+v", err, f)
	}
	if err := runTaskShow(context.Background(), &bytes.Buffer{}, api, "nope", false, false); err == nil {
		t.Fatal("a missing task was shown")
	}

	out.Reset()
	if err := runTaskList(context.Background(), &out, api, false, false); err != nil {
		t.Fatal(err)
	}
	if text := out.String(); strings.Contains(text, "abc") || !strings.Contains(text, "def") || !strings.Contains(text, "gate=blocked goal-mode") {
		t.Fatalf("list:\n%s", text)
	}
	out.Reset()
	if err := runTaskList(context.Background(), &out, api, true, true); err != nil {
		t.Fatal(err)
	}
	var items []taskListItem
	if err := json.Unmarshal(out.Bytes(), &items); err != nil || len(items) != 2 {
		t.Fatalf("%v %+v", err, items)
	}
	api.answers["GET /v1/focus/pipelines"] = `[]`
	out.Reset()
	if err := runTaskList(context.Background(), &out, api, false, false); err != nil || !strings.Contains(out.String(), "no tasks") {
		t.Fatalf("%v %q", err, out.String())
	}
}

func TestTaskCommandWiring(t *testing.T) {
	cmd := newTaskCommand(&bytes.Buffer{}, &bytes.Buffer{})
	for _, name := range []string{"start", "status", "result", "list"} {
		if sub, _, err := cmd.Find([]string{name}); err != nil || sub.Name() != name {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if got := shortSHA("abc"); got != "abc" {
		t.Fatal(got)
	}
	// The real git runner reports git's own error text.
	if _, err := taskGit(context.Background(), t.TempDir(), "rev-parse", "--show-toplevel"); err == nil {
		t.Fatal("a temp folder is a repository")
	}
}

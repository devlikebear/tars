package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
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
	if !req.Isolate || req.WorktreeBase != "head" || req.Carry != fakeCarry || !req.Start || !req.GoalModeAfterPlan || req.GoalMode || req.CriticalStops {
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

func TestTaskFactsIsolation(t *testing.T) {
	wt := &taskWorktree{Path: "/wt", Branch: "tars/session-abc", BaseCommit: fakeHead}
	discarded := &focuspipeline.WorktreeEnd{Action: "discard"}
	none := &focuspipeline.WorktreeEnd{Action: "none"}
	cases := []struct {
		isolation string
		wt        *taskWorktree
		end       *focuspipeline.WorktreeEnd
		want      string
	}{
		{focuspipeline.IsolationAuto, wt, nil, "isolation: own worktree (auto)"},
		// Merged: the worktree is gone from the session, its end says one was there.
		{focuspipeline.IsolationAuto, nil, discarded, "isolation: own worktree (auto)"},
		{focuspipeline.IsolationExplicit, nil, none, "isolation: in the folder (explicit)"},
		// Nothing says where (worktree gone, or the session not readable): no guess.
		{focuspipeline.IsolationAuto, nil, nil, "isolation: auto\n"},
		{"", nil, discarded, ""},
	}
	for _, c := range cases {
		p := mergedPipeline()
		p.Isolation = c.isolation
		p.WorktreeEnd = c.end
		f := taskFactsOf(p, "", c.wt, false)
		if f.Isolation != c.isolation {
			t.Fatalf("facts isolation = %q, want %q", f.Isolation, c.isolation)
		}
		var out bytes.Buffer
		writeTaskFacts(&out, f, false)
		text := out.String()
		if c.want == "" {
			if strings.Contains(text, "isolation:") {
				t.Fatalf("an older server's task prints isolation:\n%s", text)
			}
			continue
		}
		if !strings.Contains(text, c.want) {
			t.Fatalf("output lacks %q:\n%s", c.want, text)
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

func activePipeline() focuspipeline.Pipeline {
	return focuspipeline.Pipeline{
		SessionID: "abc", QASessionID: "qa1", Goal: "g", Current: focuspipeline.StageBuild,
		Stages: []focuspipeline.Stage{{ID: focuspipeline.StageBuild, Status: focuspipeline.StatusActive}},
	}
}

func TestTaskNowOf(t *testing.T) {
	started := time.Date(2026, 12, 5, 14, 2, 0, 0, time.UTC)
	running := func(id string) *taskActivity {
		a := &taskActivity{}
		a.Running = append(a.Running, struct {
			SessionID string    `json:"session_id"`
			StartedAt time.Time `json:"started_at"`
		}{id, started})
		return a
	}
	live := func(id string) *taskActivity {
		a := &taskActivity{}
		a.Pending = append(a.Pending, struct {
			RequestID string `json:"request_id"`
			SessionID string `json:"session_id"`
			ToolName  string `json:"tool_name"`
		}{"r1", id, "bash"})
		return a
	}
	queued := func(id string) *taskActivity {
		a := &taskActivity{}
		a.Queued = append(a.Queued, struct {
			ApprovalID string `json:"approval_id"`
			SessionID  string `json:"session_id"`
			ToolName   string `json:"tool_name"`
		}{"q1", id, "write_file"})
		return a
	}
	gate := activePipeline()
	gate.Current = focuspipeline.StagePlan
	gate.Stages = []focuspipeline.Stage{{ID: focuspipeline.StagePlan, Status: focuspipeline.StatusActive}}
	gate.OpenGate = focuspipeline.GatePlan
	cards := activePipeline()
	cards.Cards = []focuspipeline.Card{{ID: "c2", Kind: focuspipeline.CardDecision, Stage: focuspipeline.StageBuild, Title: "Which?", State: focuspipeline.CardSeen}}
	stopped := activePipeline()
	stopped.Stages[0].Status = focuspipeline.StatusBlocked
	done := mergedPipeline()

	tests := []struct {
		name    string
		p       focuspipeline.Pipeline
		act     *taskActivity
		state   string
		turn    string
		reasons []string
		appr    int
	}{
		{"finished ignores activity", done, running("abc"), nowFinished, "", nil, 0},
		{"plan gate with phase active", gate, &taskActivity{}, nowWaitingOnYou, "", []string{"gate:plan"}, 0},
		{"cards", cards, &taskActivity{}, nowWaitingOnYou, "", []string{"cards"}, 0},
		{"live approval", activePipeline(), live("abc"), nowWaitingOnYou, "", []string{"approval"}, 1},
		{"queued approval in qa", activePipeline(), queued("qa1"), nowWaitingOnYou, "", []string{"approval"}, 1},
		{"pipeline turn", activePipeline(), running("abc"), nowRunning, "pipeline", nil, 0},
		{"qa turn", activePipeline(), running("qa1"), nowRunning, "qa", nil, 0},
		{"waiting wins but turn reported", gate, running("abc"), nowWaitingOnYou, "pipeline", []string{"gate:plan"}, 0},
		{"stopped", stopped, &taskActivity{}, nowWaitingOnYou, "", []string{"stopped"}, 0},
		{"idle", activePipeline(), &taskActivity{}, nowIdle, "", nil, 0},
		{"unknown never idle", activePipeline(), nil, nowUnknown, "", nil, 0},
		{"other sessions ignored", activePipeline(), func() *taskActivity {
			a := running("other")
			b := live("other")
			a.Pending = b.Pending
			return a
		}(), nowIdle, "", nil, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			phase := taskPhase(tc.p)
			n := taskNowOf(tc.p, taskWaiting(tc.p), tc.act)
			if taskPhase(tc.p) != phase {
				t.Fatal("phase changed")
			}
			if n.State != tc.state || len(n.Approvals) != tc.appr || !reflect.DeepEqual(n.Reasons, tc.reasons) {
				t.Fatalf("%+v", n)
			}
			if (n.Turn == nil) != (tc.turn == "") || (n.Turn != nil && n.Turn.Session != tc.turn) {
				t.Fatalf("turn %+v", n.Turn)
			}
			if n.ActivityUnknown != (tc.act == nil) {
				t.Fatalf("unknown flag %+v", n)
			}
		})
	}
	if taskPhase(gate) != "active" {
		t.Fatal("plan gate must leave phase active")
	}
}

func TestTaskShowNow(t *testing.T) {
	started := `"started_at":"2026-12-05T14:02:00Z"`
	show := func(p focuspipeline.Pipeline, activity string) (taskFacts, string) {
		raw, _ := json.Marshal(p)
		api := &fakeTaskAPI{answers: map[string]string{"GET /v1/focus/pipelines/abc": string(raw)}}
		if activity != "" {
			api.answers["GET /v1/chat/activity"] = activity
		}
		var js, txt bytes.Buffer
		if err := runTaskShow(context.Background(), &js, api, "abc", false, true); err != nil {
			t.Fatal(err)
		}
		if err := runTaskShow(context.Background(), &txt, api, "abc", false, false); err != nil {
			t.Fatal(err)
		}
		var f taskFacts
		if err := json.Unmarshal(js.Bytes(), &f); err != nil || f.Now == nil {
			t.Fatalf("%v %s", err, js.String())
		}
		return f, txt.String()
	}
	has := func(text, want string) {
		t.Helper()
		if !strings.Contains(text, want) {
			t.Fatalf("lacks %q:\n%s", want, text)
		}
	}

	f, txt := show(activePipeline(), `{"running":[{"session_id":"abc",`+started+`}]}`)
	if f.Now.State != nowRunning || f.Now.Turn.Session != "pipeline" {
		t.Fatalf("%+v", f.Now)
	}
	has(txt, "now: turn running in pipeline session since")

	f, txt = show(activePipeline(), `{"running":[{"session_id":"qa1",`+started+`}]}`)
	if f.Now.Turn == nil || f.Now.Turn.Session != "qa" {
		t.Fatalf("%+v", f.Now)
	}
	has(txt, "turn running in Q&A session")

	gate := activePipeline()
	gate.Current = focuspipeline.StagePlan
	gate.Stages = []focuspipeline.Stage{{ID: focuspipeline.StagePlan, Status: focuspipeline.StatusActive}}
	gate.OpenGate = focuspipeline.GatePlan
	f, txt = show(gate, `{}`)
	if f.Phase != "active" || f.Now.State != nowWaitingOnYou {
		t.Fatalf("%+v", f)
	}
	has(txt, "phase: active")
	has(txt, "now: waiting on you — plan gate open")

	f, txt = show(activePipeline(), `{"queued_approvals":[{"approval_id":"q1","session_id":"abc","tool_name":"write_file"}]}`)
	if f.Now.State != nowWaitingOnYou || len(f.Now.Approvals) != 1 || f.Now.Approvals[0].Kind != "queued" {
		t.Fatalf("%+v", f.Now)
	}
	has(txt, "[approval queued q1] write_file")

	f, txt = show(activePipeline(), "")
	if f.Now.State != nowUnknown || f.Now.Turn != nil || !f.Now.ActivityUnknown {
		t.Fatalf("%+v", f.Now)
	}
	has(txt, "now: unknown")

	f, txt = show(mergedPipeline(), `{}`)
	if f.Now.State != nowFinished {
		t.Fatalf("%+v", f.Now)
	}
	has(txt, "now: finished")

	_, txt = show(activePipeline(), `{}`)
	has(txt, "now: idle")
}

// With no flags a task runs unattended from the start, the plan gate
// included, and holds at a critical stop instead of ending goal mode.
func TestTaskStartDefaultsToGoalModeWithCriticalStops(t *testing.T) {
	withFakeGit(t, dirtyRepoGit())
	answer := `{"session_id":"abc","pipeline":{"session_id":"abc"},"worktree_base":{"commit":"` + fakeHead + `","carried":"` + fakeCarry + `"}}`
	start := func(change func(*taskStartOptions)) (taskStartRequest, string) {
		t.Helper()
		api := &fakeTaskAPI{answers: map[string]string{"POST /v1/focus/pipelines": answer}}
		opts := defaultTaskStart()
		opts.goal, opts.cwd = "g", t.TempDir()
		if change != nil {
			change(&opts)
		}
		var out bytes.Buffer
		if err := runTaskStart(context.Background(), &out, nil, api, opts, false); err != nil {
			t.Fatal(err)
		}
		return api.sent["POST /v1/focus/pipelines"].(taskStartRequest), out.String()
	}
	req, out := start(nil)
	if !req.GoalMode || req.GoalModeAfterPlan || !req.CriticalStops {
		t.Fatalf("default request: %+v", req)
	}
	if !strings.Contains(out, "goal mode: on") || !strings.Contains(out, "critical stops: on") {
		t.Fatalf("output: %s", out)
	}
	if req, _ := start(func(o *taskStartOptions) { o.goalMode = taskGoalAfterPlan }); !req.GoalModeAfterPlan || req.GoalMode || !req.CriticalStops {
		t.Fatalf("after-plan request: %+v", req)
	}
	// Critical stops belong to goal mode: off sends neither.
	if req, out := start(func(o *taskStartOptions) { o.goalMode = taskGoalOff }); req.GoalMode || req.GoalModeAfterPlan || req.CriticalStops || strings.Contains(out, "critical stops") {
		t.Fatalf("off request: %+v\n%s", req, out)
	}
	if req, _ := start(func(o *taskStartOptions) { o.criticalStops = false }); !req.GoalMode || req.CriticalStops {
		t.Fatalf("without critical stops: %+v", req)
	}
}

func TestTaskFactsShowACriticalStopAndTheLimitWait(t *testing.T) {
	at := time.Date(2026, 12, 5, 5, 40, 0, 0, time.UTC)
	text := focuspipeline.CriticalTextOf(focuspipeline.Critical{Reason: focuspipeline.GoalEndPRClosed, Kind: focuspipeline.CriticalPRClosed, PR: 7, Actions: []string{"retry", "stop"}}, "x")
	p := focuspipeline.Pipeline{
		SessionID: "s1", Goal: "g", CriticalStops: true,
		GoalMode: &focuspipeline.GoalMode{Enabled: true, Held: true, MaxPushes: 20, ResumeAt: &at},
		Critical: &focuspipeline.Critical{Kind: focuspipeline.CriticalPRClosed, Reason: focuspipeline.GoalEndPRClosed, Actions: []string{"retry", "stop"}, Text: &text},
	}
	f := taskFactsOf(p, "t", nil, false)
	if f.Critical == nil || f.Critical.Kind != focuspipeline.CriticalPRClosed || f.Critical.Why != "PR #7 was closed without merging" || f.GoalMode.ResumeAt == nil {
		t.Fatalf("facts: %+v %+v", f.Critical, f.GoalMode)
	}
	var out bytes.Buffer
	writeTaskFacts(&out, f, false)
	for _, want := range []string{"critical stop (pr_closed): PR #7 was closed without merging", "answers: retry, stop", "waiting for the usage limit until"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	// Not held: nothing is shown as a stop.
	p.GoalMode.Held = false
	if f := taskFactsOf(p, "t", nil, false); f.Critical != nil {
		t.Fatalf("critical shown while not held: %+v", f.Critical)
	}
}

// goalDismissedCard is a finding card goal mode (by) dismissed.
func goalDismissedCard(t *testing.T, id, by string, f focuspipeline.Finding) focuspipeline.Card {
	t.Helper()
	raw, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	return focuspipeline.Card{
		ID: id, Kind: focuspipeline.CardFinding, Stage: focuspipeline.StageReview, Title: f.Title, Payload: raw,
		State: focuspipeline.CardDecided, Decision: focuspipeline.DecisionDismiss, DecidedBy: by,
	}
}

func TestTaskFactsListFindingsGoalModeDismissed(t *testing.T) {
	p := focuspipeline.Pipeline{SessionID: "s1", Goal: "g", Cards: []focuspipeline.Card{
		goalDismissedCard(t, "c1", focuspipeline.AnswerGoal, focuspipeline.Finding{Severity: "Low", File: "a.go", Line: 12, Title: "pid reuse"}),
		goalDismissedCard(t, "c2", focuspipeline.AnswerDesk, focuspipeline.Finding{Severity: "low", File: "b.go", Line: 1, Title: "a person's"}),
		goalDismissedCard(t, "c3", focuspipeline.AnswerGoal, focuspipeline.Finding{Severity: "low", Title: "no place"}),
	}}
	f := taskFactsOf(p, "t", nil, false)
	if len(f.GoalDismissed) != 2 || f.GoalDismissed[0].ID != "c1" || f.GoalDismissed[0].Severity != "low" || f.GoalDismissed[1].ID != "c3" {
		t.Fatalf("goal dismissed = %+v", f.GoalDismissed)
	}
	var out bytes.Buffer
	writeTaskFacts(&out, f, false)
	for _, want := range []string{"dismissed by goal mode (2):\n", "  [low] a.go:12 — pid reuse\n", "  [low] no place\n"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "a person's") {
		t.Errorf("a person's dismissal listed:\n%s", out.String())
	}
	raw, _ := json.Marshal(f)
	if !strings.Contains(string(raw), `"goal_dismissed":[{"id":"c1","stage":"review","severity":"low","file":"a.go","line":12,"title":"pid reuse"}`) {
		t.Fatalf("json = %s", raw)
	}
	// None: the output and the JSON say nothing about it.
	none := taskFactsOf(focuspipeline.Pipeline{SessionID: "s1", Goal: "g"}, "t", nil, false)
	out.Reset()
	writeTaskFacts(&out, none, false)
	raw, _ = json.Marshal(none)
	if strings.Contains(out.String(), "dismissed") || strings.Contains(string(raw), "goal_dismissed") {
		t.Fatalf("none shown: %s %s", out.String(), raw)
	}
}

func TestTaskStartQueue(t *testing.T) {
	withFakeGit(t, dirtyRepoGit())
	api := &fakeTaskAPI{answers: map[string]string{
		"POST /v1/focus/queue": `{"queued":true,"queue_id":"q_1","entry":{"position":2}}`,
	}}
	var out bytes.Buffer
	opts := defaultTaskStart()
	opts.goal, opts.cwd, opts.queue = "g", t.TempDir(), true
	if err := runTaskStart(context.Background(), &out, nil, api, opts, false); err != nil {
		t.Fatal(err)
	}
	if _, ok := api.sent["POST /v1/focus/queue"].(taskStartRequest); !ok {
		t.Fatalf("sent = %v", api.sent)
	}
	for _, want := range []string{"task queued (q_1), position 2", "HEAD moves"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("output lacks %q:\n%s", want, out.String())
		}
	}
	out.Reset()
	if err := runTaskStart(context.Background(), &out, nil, api, opts, true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"queue_id": "q_1"`) {
		t.Fatalf("json = %s", out.String())
	}
	// A free slot starts it at once: the started report as before.
	api.answers["POST /v1/focus/queue"] = `{"queued":false,"session_id":"abc","worktree_base":{"commit":"1111111111111111111111111111111111111111"}}`
	out.Reset()
	if err := runTaskStart(context.Background(), &out, nil, api, opts, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "task abc started") {
		t.Fatalf("output:\n%s", out.String())
	}
}

func TestTaskStartTiers(t *testing.T) {
	withFakeGit(t, dirtyRepoGit())
	answer := `{"session_id":"abc","worktree_base":{"commit":"` + fakeHead + `","carried":"` + fakeCarry + `"}}`
	start := func(opts taskStartOptions) (map[string]any, error) {
		api := &fakeTaskAPI{answers: map[string]string{"POST /v1/focus/pipelines": answer}}
		opts.goal, opts.cwd = "g", t.TempDir()
		if opts.goalMode == "" {
			opts.goalMode = taskGoalOn
		}
		if err := runTaskStart(context.Background(), &bytes.Buffer{}, nil, api, opts, true); err != nil {
			return nil, err
		}
		raw, err := json.Marshal(api.sent["POST /v1/focus/pipelines"])
		if err != nil {
			t.Fatal(err)
		}
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatal(err)
		}
		return body, nil
	}

	body, err := start(taskStartOptions{tier: " Heavy ", execTier: "light"})
	if err != nil {
		t.Fatal(err)
	}
	if body["tier"] != "heavy" || body["exec_tier"] != "light" {
		t.Fatalf("body = %v, want tier heavy and exec_tier light", body)
	}
	body, err = start(taskStartOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := body["tier"]; ok {
		t.Fatalf("no --tier sent a tier: %v", body)
	}
	if _, ok := body["exec_tier"]; ok {
		t.Fatalf("no --exec-tier sent an exec_tier: %v", body)
	}

	for want, opts := range map[string]taskStartOptions{
		"--tier must be heavy, standard or light":      {tier: "opus"},
		"--exec-tier must be heavy, standard or light": {execTier: "max"},
	} {
		if _, err := start(opts); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%q: %v", want, err)
		}
	}
}

func TestTaskFactsShowChecksNotRun(t *testing.T) {
	p := mergedPipeline()
	p.HandoffChecks.Results = append(p.HandoffChecks.Results, focuspipeline.HandoffCheck{Command: "make console-e2e", NotRun: true})
	var out bytes.Buffer
	writeTaskFacts(&out, taskFactsOf(p, "", nil, false), false)
	if text := out.String(); !strings.Contains(text, "not run (stopped early)  make console-e2e") {
		t.Fatalf("output lacks the not-run check:\n%s", text)
	}
}

// A visual plan is for the plan gate: without --goal-mode it moves goal
// mode to after-plan; an explicit --goal-mode stays, with a warning when
// the plan would be approved unseen.
func TestTaskStartE2EWindow(t *testing.T) {
	withFakeGit(t, dirtyRepoGit())
	answerWith := func(pipeline string) string {
		return `{"session_id":"abc","pipeline":` + pipeline + `,"worktree_base":{"commit":"` + fakeHead + `","carried":"` + fakeCarry + `"}}`
	}
	answer := answerWith(`{"session_id":"abc","e2e_enabled":true,"e2e_checker":"aside","e2e_window":"regular"}`)
	start := func(window string) (taskStartRequest, string) {
		t.Helper()
		api := &fakeTaskAPI{answers: map[string]string{"POST /v1/focus/pipelines": answer}}
		opts := defaultTaskStart()
		opts.goal, opts.cwd, opts.e2eWindow = "g", t.TempDir(), window
		var out bytes.Buffer
		if err := runTaskStart(context.Background(), &out, nil, api, opts, false); err != nil {
			t.Fatal(err)
		}
		return api.sent["POST /v1/focus/pipelines"].(taskStartRequest), out.String()
	}
	req, out := start(" Regular ")
	if req.E2E != "auto" || req.E2EWindow != focuspipeline.E2EWindowRegular || !strings.Contains(out, "regular (signed-in) window") || strings.Contains(out, "did not keep the regular") {
		t.Fatalf("regular: %+v\n%s", req, out)
	}
	// The server kept no window (no checker on that computer): say so,
	// never claim the regular window.
	answer = answerWith(`{"session_id":"abc"}`)
	if _, out := start("regular"); strings.Contains(out, "regular (signed-in) window") || !strings.Contains(out, "warning: the server did not keep the regular browser window") {
		t.Fatalf("not kept:\n%s", out)
	}
	for _, w := range []string{"", "incognito"} {
		if req, out := start(w); req.E2E != "" || req.E2EWindow != "" || strings.Contains(out, "signed-in") {
			t.Fatalf("%q: %+v\n%s", w, req, out)
		}
	}
	api := &fakeTaskAPI{}
	opts := defaultTaskStart()
	opts.goal, opts.e2eWindow = "g", "private"
	if err := runTaskStart(context.Background(), &bytes.Buffer{}, nil, api, opts, false); err == nil || !strings.Contains(err.Error(), "--e2e-window must be") || len(api.sent) != 0 {
		t.Fatalf("unknown window: %v", err)
	}
}

func TestTaskFactsShowARegularE2EWindow(t *testing.T) {
	p := mergedPipeline()
	p.E2E, p.E2EChecker, p.E2EWindow = true, focuspipeline.CheckerAside, focuspipeline.E2EWindowRegular
	var out bytes.Buffer
	writeTaskFacts(&out, taskFactsOf(p, "", nil, false), false)
	if !strings.Contains(out.String(), "browser window: regular (signed-in)") {
		t.Fatalf("status:\n%s", out.String())
	}
	out.Reset()
	writeTaskFacts(&out, taskFactsOf(mergedPipeline(), "", nil, false), false)
	if strings.Contains(out.String(), "browser window") {
		t.Fatalf("incognito status:\n%s", out.String())
	}
}

func TestTaskStartVisualPlan(t *testing.T) {
	withFakeGit(t, dirtyRepoGit())
	answer := `{"session_id":"abc","pipeline":{"session_id":"abc"},"worktree_base":{"commit":"` + fakeHead + `","carried":"` + fakeCarry + `"}}`
	start := func(change func(*taskStartOptions)) (taskStartRequest, string) {
		t.Helper()
		api := &fakeTaskAPI{answers: map[string]string{"POST /v1/focus/pipelines": answer}}
		opts := defaultTaskStart()
		opts.goal, opts.cwd = "g", t.TempDir()
		change(&opts)
		var out bytes.Buffer
		if err := runTaskStart(context.Background(), &out, nil, api, opts, false); err != nil {
			t.Fatal(err)
		}
		return api.sent["POST /v1/focus/pipelines"].(taskStartRequest), out.String()
	}

	req, out := start(func(o *taskStartOptions) { o.visualPlan = " Wireframe " })
	if req.VisualPlan != focuspipeline.VisualPlanWireframe || req.GoalMode || !req.GoalModeAfterPlan || !req.CriticalStops {
		t.Fatalf("moved request: %+v", req)
	}
	if !strings.Contains(out, "visual plan: wireframe at the plan gate (so goal mode waits") || !strings.Contains(out, "turns on when you approve the plan") || strings.Contains(out, "goal mode approves the plan") {
		t.Fatalf("moved output: %s", out)
	}

	req, out = start(func(o *taskStartOptions) { o.visualPlan, o.goalModeSet = "diagram", true })
	if req.VisualPlan != focuspipeline.VisualPlanDiagram || !req.GoalMode || req.GoalModeAfterPlan {
		t.Fatalf("explicit on request: %+v", req)
	}
	if !strings.Contains(out, "warning: goal mode approves the plan by itself") || strings.Contains(out, "so goal mode waits") {
		t.Fatalf("explicit on output: %s", out)
	}

	req, out = start(func(o *taskStartOptions) { o.visualPlan, o.goalMode, o.goalModeSet = "diagram", taskGoalOff, true })
	if req.GoalMode || req.GoalModeAfterPlan || strings.Contains(out, "goal mode approves the plan") || !strings.Contains(out, "visual plan: diagram at the plan gate\n") {
		t.Fatalf("off: %+v\n%s", req, out)
	}

	// Without the flag nothing is sent or said.
	if req, out := start(func(*taskStartOptions) {}); req.VisualPlan != "" || !req.GoalMode || strings.Contains(out, "visual plan") {
		t.Fatalf("no flag: %+v\n%s", req, out)
	}

	api := &fakeTaskAPI{}
	opts := defaultTaskStart()
	opts.goal, opts.visualPlan = "g", "mockup"
	if err := runTaskStart(context.Background(), &bytes.Buffer{}, nil, api, opts, false); err == nil || !strings.Contains(err.Error(), "--visual-plan must be") {
		t.Fatalf("unknown kind: %v", err)
	}
}

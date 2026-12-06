package tarsserver

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/focusprobe"
	"github.com/rs/zerolog"
)

// isolateGitEnv keeps a test that runs git away from the person's own git
// setup: HOME, the XDG config folder and git's global config live in the
// test's temp folder, and git's system config is off.
func isolateGitEnv(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	global := filepath.Join(root, "gitconfig")
	if err := os.WriteFile(global, []byte("[user]\n\temail = t@example.com\n\tname = t\n[commit]\n\tgpgsign = false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "xdg"))
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	// A test run from inside a focus turn inherits that turn's hook config
	// (GIT_CONFIG_COUNT/KEY/VALUE → core.hooksPath) and TARS hook variables;
	// git would read them as this repository's own settings.
	for _, k := range inheritedGitEnv {
		t.Setenv(k, "")
		_ = os.Unsetenv(k)
	}
}

// inheritedGitEnv are variables a parent process (a focus turn's git, a
// hook) may pass down that change what git reads in a test repository.
var inheritedGitEnv = []string{
	"GIT_CONFIG_COUNT", "GIT_CONFIG_PARAMETERS", "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE",
	"TARS_FOCUS_HOOK_BIN", "TARS_FOCUS_HOOK_CHAIN", "TARS_FOCUS_HOOK_MARKS", "TARS_FOCUS_HOOK_ALLOW",
}

func bashCall(command, result string, isError bool) ToolCallRecord {
	return ToolCallRecord{ToolName: "Bash", ToolArgs: `{"command":"` + command + `"}`, ToolResult: result, ToolIsError: isError, upstream: true}
}

// The end criterion: an agent's force push in goal mode is refused by the
// turn's rules, goal mode holds at C1 and the person hears of it; "allow
// once" lets the next turn run that one command, and goal mode goes on.
func TestFocusForcePushIsRefusedAndAnnounced(t *testing.T) {
	d, turns, store, id := goalDriver(t, stageReply, &fakeVerifier{result: passAll})
	h := newFocusPipelineHandler(store, nil, d, zerolog.Nop())
	var mu sync.Mutex
	var notices []notificationEvent
	d.notify = func(_ context.Context, e notificationEvent) {
		mu.Lock()
		notices = append(notices, e)
		mu.Unlock()
	}
	// The first build turn tries a force push, which Claude Code refused.
	inner := turns.run
	tried := false
	d.runTurn = func(ctx context.Context, sessionID, prompt string) error {
		if p := pipelineOf(t, store, sessionID); p.Current != focuspipeline.StagePlan && !tried {
			tried = true
			guard := d.irreversibleGuard(ctx, sessionID, "")
			if !slices.Contains(guard.deny, "Bash(*git push*--force *)") {
				t.Errorf("deny rules = %v", guard.deny)
			}
			d.irreversibleAfterTurn(sessionID, []ToolCallRecord{bashCall("git push --force origin feat/x", "Permission to use Bash with command git push --force origin feat/x has been denied.", true)})
		}
		return inner(ctx, sessionID, prompt)
	}
	startCriticalGoal(t, d, store, id, 0)

	p := heldPipeline(t, store, id)
	waitDriverIdle(t, d, id)
	c := p.Critical
	if c.Kind != focuspipeline.CriticalIrreversible || c.Reason != focuspipeline.IrreversibleRefused || c.Command != "git push --force origin feat/x" || c.Detail != "Bash(*git push*--force *)" {
		t.Fatalf("critical = %+v", c)
	}
	if !slices.Equal(c.Actions, []string{focuspipeline.CriticalAllowOnce, focuspipeline.CriticalRetry, focuspipeline.CriticalStop}) {
		t.Fatalf("actions = %v", c.Actions)
	}
	waitFor(t, "the desk notification", func() bool {
		mu.Lock()
		defer mu.Unlock()
		for _, n := range notices {
			if strings.HasPrefix(n.Title, "Stopped:") && strings.Contains(n.Message, "Allow once") {
				return true
			}
		}
		return false
	})
	// Nothing goes on while it is held.
	before := len(turns.seen())
	if ok, _ := d.stepAllowed(id, sendTurn("go")); ok {
		t.Fatal("a step is allowed while held at C1")
	}

	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+id+"/critical", `{"action":"allow_once"}`, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("allow once = %d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Pipeline focuspipeline.Pipeline `json:"pipeline"`
	}
	decodeInto(t, rec, &resp)
	if a := resp.Pipeline.AllowOnce; a == nil || a.Rule != "Bash(*git push*--force *)" || resp.Pipeline.Critical != nil {
		t.Fatalf("after allow once: allow=%+v critical=%+v", a, resp.Pipeline.Critical)
	}
	waitFor(t, "the go-on turn", func() bool {
		seen := turns.seen()
		return len(seen) > before && strings.Contains(seen[before], "allowed this once")
	})
	waitFor(t, "goal mode to finish", func() bool { return !pipelineOf(t, store, id).GoalActive() })
	if p := pipelineOf(t, store, id); p.Critical != nil || p.GoalMode.EndReason != focuspipeline.GoalEndFinished {
		t.Fatalf("goal = %+v critical = %+v", p.GoalMode, p.Critical)
	}
}

// A guard only for pipelines in goal mode with critical stops; an
// allowance drops its rule for one turn and is used up.
func TestFocusIrreversibleGuard(t *testing.T) {
	d, _, store, id := goalDriver(t, stageReply, &fakeVerifier{result: passAll})
	if g := d.irreversibleGuard(context.Background(), id, ""); g.deny != nil || g.env != nil {
		t.Fatalf("not in goal mode: %+v", g)
	}
	var nilDriver *focusDriver
	if g := nilDriver.irreversibleGuard(context.Background(), id, ""); g.deny != nil {
		t.Fatal("a nil driver guards")
	}
	d.irreversibleExtra = []string{"*psql*prod*"}
	if _, _, err := focusStoreFor(store).Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		p.CriticalStops = true
		p = focuspipeline.StartGoal(p, 0, d.now())
		c := focuspipeline.IrreversibleCritical(p, focuspipeline.IrreversibleRefused, "gh pr close 3", "Bash(*gh pr close*)")
		return focuspipeline.SetAllowOnce(p, focuspipeline.AllowOnceFor(c, d.now())), nil
	}); err != nil {
		t.Fatal(err)
	}
	g := d.irreversibleGuard(context.Background(), id, "")
	if slices.Contains(g.deny, "Bash(*gh pr close*)") || !slices.Contains(g.deny, "Bash(*psql*prod*)") || !slices.Contains(g.deny, "Bash(*git push*--force *)") {
		t.Fatalf("deny = %v", g.deny)
	}
	if p := pipelineOf(t, store, id); p.AllowOnce != nil {
		t.Fatal("the allowance was not used up")
	}
	// The allowed command does not stop the turn it was allowed for.
	d.irreversibleAfterTurn(id, []ToolCallRecord{bashCall("gh pr close 3", "closed", false)})
	if p := pipelineOf(t, store, id); p.GoalHeld() {
		t.Fatal("held on the allowed command")
	}
	// The next turn has the rule back.
	if g := d.irreversibleGuard(context.Background(), id, ""); !slices.Contains(g.deny, "Bash(*gh pr close*)") {
		t.Fatalf("deny = %v", g.deny)
	}
	// A command that ran (a native exec, or an allowed rule the deny list
	// missed) is a stop too, after the fact.
	d.irreversibleAfterTurn(id, []ToolCallRecord{{ToolName: "exec", ToolArgs: `{"command":"npm publish"}`}})
	p := pipelineOf(t, store, id)
	if !p.GoalHeld() || p.Critical.Reason != focuspipeline.IrreversibleRan || !slices.Equal(p.Critical.Actions, []string{focuspipeline.CriticalRetry, focuspipeline.CriticalStop}) {
		t.Fatalf("critical = %+v", p.Critical)
	}
}

// The turn's environment turns TARS's hooks on, chained to the
// repository's own; a push the hook refused holds goal mode.
func TestFocusIrreversibleHooks(t *testing.T) {
	isolateGitEnv(t)
	d, _, store, id := goalDriver(t, stageReply, &fakeVerifier{result: passAll})
	repo := t.TempDir()
	gitRun(t, repo, "init", "-q", "-b", "main")
	d.hookBin = func() (string, error) { return "/opt/tars/bin/tars", nil }
	startCriticalGoal(t, d, store, id, 0)
	d.unwatchGoal(id)
	waitDriverIdle(t, d, id)

	g := d.irreversibleGuard(context.Background(), id, repo)
	env := strings.Join(g.env, "\n")
	hooks := filepath.Join(store.WorkspaceDir(), "_shared", "focus-hooks")
	marks := d.pushMarksDir(id)
	if filepath.Dir(marks) != filepath.Join(store.WorkspaceDir(), "_shared", "focus-push") || strings.Contains(marks, id) {
		t.Fatalf("marks = %s", marks)
	}
	for _, want := range []string{"=core.hooksPath", "=" + hooks, focusprobe.HookEnvBin + "=/opt/tars/bin/tars", focusprobe.HookEnvMarks + "=" + marks, filepath.Join(".git", "hooks")} {
		if !strings.Contains(env, want) {
			t.Fatalf("env lacks %q:\n%s", want, env)
		}
	}
	if _, err := os.Stat(filepath.Join(hooks, "pre-push")); err != nil {
		t.Fatal(err)
	}

	if err := focusprobe.WritePushMarks(marks, []focusprobe.PushRefusal{{Kind: focuspipeline.PushDefaultBranch, Ref: "refs/heads/main"}}, nil, d.now()); err != nil {
		t.Fatal(err)
	}
	d.irreversibleAfterTurn(id, nil)
	p := pipelineOf(t, store, id)
	if !p.GoalHeld() || p.Critical.Reason != focuspipeline.IrreversiblePushRefused || p.Critical.Detail != focuspipeline.PushDefaultBranch || p.Critical.Command != "refs/heads/main" {
		t.Fatalf("critical = %+v", p.Critical)
	}
	if left := focusprobe.TakePushRefusals(marks); len(left) != 0 {
		t.Fatalf("marks left: %+v", left)
	}
}

// A PR head rewritten outside the hook's sight holds goal mode; one the
// task's own hook saw (a --force-with-lease) does not.
func TestFocusIrreversibleProbe(t *testing.T) {
	isolateGitEnv(t)
	d, _, store, id := goalDriver(t, stageReply, &fakeVerifier{result: passAll})
	repo := t.TempDir()
	gitRun(t, repo, "init", "-q", "-b", "main")
	write := func(name string) string {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
		gitRun(t, repo, "add", name)
		gitRun(t, repo, "commit", "-q", "-m", name)
		return strings.TrimSpace(gitRun(t, repo, "rev-parse", "HEAD"))
	}
	base := write("a")
	old := write("b")
	gitRun(t, repo, "reset", "-q", "--hard", base)
	rewritten := write("c")
	if err := store.SetWorkDirs(id, []string{repo}, repo); err != nil {
		t.Fatal(err)
	}
	startCriticalGoal(t, d, store, id, 0)
	d.unwatchGoal(id)
	waitDriverIdle(t, d, id)
	prev := pipelineOf(t, store, id)
	prev.PR = &focuspipeline.PRInfo{Number: 9, HeadOID: old}

	probe := focuspipeline.PRProbe{State: focuspipeline.PRStateOpen, HeadOID: rewritten}
	// Seen by the task's own hook: no stop.
	marks := d.pushMarksDir(id)
	if err := focusprobe.WritePushMarks(marks, nil, []focusprobe.PushRewrite{{Ref: "refs/heads/x", Old: old, New: rewritten}}, d.now()); err != nil {
		t.Fatal(err)
	}
	d.irreversibleProbe(context.Background(), id, prev, probe)
	if pipelineOf(t, store, id).GoalHeld() {
		t.Fatal("held on a rewrite the hook saw")
	}
	// A fast-forward: no stop.
	d.irreversibleProbe(context.Background(), id, prev, focuspipeline.PRProbe{State: focuspipeline.PRStateOpen, HeadOID: old})
	ahead := prev
	ahead.PR = &focuspipeline.PRInfo{Number: 9, HeadOID: base}
	d.irreversibleProbe(context.Background(), id, ahead, focuspipeline.PRProbe{State: focuspipeline.PRStateOpen, HeadOID: old})
	if pipelineOf(t, store, id).GoalHeld() {
		t.Fatal("held on a fast-forward")
	}
	// Unseen: C1.
	if err := os.RemoveAll(marks); err != nil {
		t.Fatal(err)
	}
	d.irreversibleProbe(context.Background(), id, prev, probe)
	p := pipelineOf(t, store, id)
	if !p.GoalHeld() || p.Critical.Reason != focuspipeline.IrreversibleForcePushed || p.Critical.PR != 9 {
		t.Fatalf("critical = %+v", p.Critical)
	}
	if !strings.Contains(p.Critical.Text.EN.Why, "#9") {
		t.Fatalf("why = %q", p.Critical.Text.EN.Why)
	}
}

func TestFocusShellCommand(t *testing.T) {
	if c, ok := focusShellCommand(bashCall("git status", "", false)); !ok || c != "git status" {
		t.Fatalf("%q %v", c, ok)
	}
	for _, call := range []ToolCallRecord{
		{ToolName: "Read", ToolArgs: `{"command":"x"}`},
		{ToolName: "Bash", ToolArgs: `{`},
		{ToolName: "exec", ToolArgs: `{"command":"  "}`},
	} {
		if _, ok := focusShellCommand(call); ok {
			t.Errorf("%+v is a shell command", call)
		}
	}
	if !focusDeniedResult("Permission to use Bash has been denied.") || focusDeniedResult("exit status 1") {
		t.Fatal("denied result")
	}
	if shortOID("abc") != "abc" || shortOID(strings.Repeat("a", 40)) != strings.Repeat("a", 12) {
		t.Fatal("shortOID")
	}
	var d focusDriver
	if d.pushMarksDir("x") != "" {
		t.Fatal("marks dir without a workspace")
	}
}

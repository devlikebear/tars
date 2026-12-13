package tarsserver

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/focusprobe"
	"github.com/devlikebear/tars/internal/session"
)

const (
	scriptTestGoal   = "@Browser http://127.0.0.1:5199/ the list shows three items"
	scriptTestScript = "e2e/list.sh"
	scriptTestCmd    = "sh e2e/list.sh"
)

// scriptRepo is a git repository holding a one-file "app": page.html. The
// script a turn writes checks it, as a Playwright spec would check a page.
func scriptRepo(t *testing.T) string {
	t.Helper()
	isolateGitEnv(t)
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	gitRun(t, repo, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "page.html"), []byte("<li>one</li><li>two</li><li>three</li> items\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, repo, "add", "-A")
	gitRun(t, repo, "commit", "-q", "-m", "init")
	return repo
}

func writeScriptFile(t *testing.T, repo, name, body string) {
	t.Helper()
	path := filepath.Join(repo, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// shellVerifier runs every command in repo with sh, as the real verifier
// does; the delegated checker is a fake that always passes and counts.
type shellVerifier struct {
	t       *testing.T
	repo    string
	dir     string // where commands run (the session's folder); repo when empty
	turns   *fakeFocusTurns
	ran     []string
	checked int
}

func (s *shellVerifier) verify(ctx context.Context, _ string, command string) (focuspipeline.VerificationResult, error) {
	s.ran = append(s.ran, command)
	if command == "make test" {
		return focuspipeline.VerificationResult{Command: command, Passed: true}, nil
	}
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.Dir = s.repo
	if s.dir != "" {
		cmd.Dir = s.dir
	}
	out, err := cmd.CombinedOutput()
	code := 0
	if err != nil {
		code = 1
	}
	return focuspipeline.VerificationResult{Command: command, ExitCode: code, Passed: err == nil, Excerpt: string(out)}, nil
}

func (s *shellVerifier) checker(_ context.Context, _, goal string) (focuspipeline.VerificationResult, error) {
	s.checked++
	return focuspipeline.VerificationResult{
		Command: goal, Passed: true, E2E: true, Checker: focuspipeline.CheckerAside,
		Excerpt: "Steps:\nopened http://127.0.0.1:5199/ and counted the items\n\nAnswer:\nVERDICT: PASS",
	}, nil
}

// reviewReadyForScript puts the session's pipeline in review with a
// delegated goal, the shell checks of the plan passed and a review turn
// done: the verification is owed.
func reviewReadyForScript(t *testing.T, store *session.Store, cwd, tool string) string {
	t.Helper()
	sess, err := store.Create("focus")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetWorkDirs(sess.ID, []string{cwd}, cwd); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	p := focuspipeline.New(sess.ID, "goal", now)
	p.E2E, p.E2EChecker, p.E2EScriptTool = true, focuspipeline.CheckerAside, tool
	apply := func(ev focuspipeline.Event) {
		t.Helper()
		next, _, err := focuspipeline.Apply(p, ev, now)
		if err != nil {
			t.Fatal(err)
		}
		p = next
	}
	apply(focuspipeline.Event{Kind: focuspipeline.EventTurnCompleted, Turn: 1, Blocks: focuspipeline.Blocks{Plan: &focuspipeline.Plan{
		Goal: "g", Tasks: []focuspipeline.PlanTask{{Title: "t1", Done: "d1"}},
		Stages: []focuspipeline.StageID{focuspipeline.StagePlan, focuspipeline.StageBuild, focuspipeline.StageReview, focuspipeline.StagePR},
		Verify: []string{"make test"}, E2E: []string{scriptTestGoal},
	}}})
	apply(focuspipeline.Event{Kind: focuspipeline.EventGate, Gate: focuspipeline.GatePlan, Action: focuspipeline.GateApprove})
	apply(focuspipeline.Event{Kind: focuspipeline.EventTurnCompleted, Turn: 2, Blocks: focuspipeline.Blocks{Report: &focuspipeline.Report{Summary: "built", TasksDone: true}}})
	apply(focuspipeline.Event{Kind: focuspipeline.EventVerification, Turn: 2, Verification: &focuspipeline.Verification{Passed: true}})
	apply(focuspipeline.Event{Kind: focuspipeline.EventTurnCompleted, Turn: 3, Blocks: focuspipeline.Blocks{Findings: []focuspipeline.Finding{}, Report: &focuspipeline.Report{Summary: "reviewed"}}})
	if p.Current != focuspipeline.StageReview || !p.AwaitingVerification {
		t.Fatalf("not verifying in review: %s %v", p.Current, p.AwaitingVerification)
	}
	if err := focusStoreFor(store).Save(p); err != nil {
		t.Fatal(err)
	}
	return sess.ID
}

const noFindings = "<focus-findings>[]</focus-findings>\n<focus-report>{\"summary\":\"reviewed\",\"tasks_done\":false}</focus-report>"

func scriptDriver(t *testing.T, repo string, reply func(int, string) string, sv *shellVerifier) (*focusDriver, *fakeFocusTurns, *session.Store) {
	t.Helper()
	store := session.NewStore(t.TempDir())
	d := newFocusDriver(zerolog.Nop())
	t.Cleanup(func() { d.Close(context.Background()) })
	d.idlePoll = 5 * time.Millisecond
	d.sessions = store
	d.feeds = newChatTurnFeeds()
	d.activity = newChatActivity(store, nil)
	d.cancels = newChatCancelRegistry()
	turns := &fakeFocusTurns{t: t, store: store, driver: d, reply: reply}
	d.runTurn = turns.run
	d.verify = sv.verify
	d.e2e = sv.checker
	d.delegatedE2E = sv.checker
	return d, turns, store
}

func runScriptPipeline(t *testing.T, tool string, reply func(repo string) func(int, string) string) (*focusDriver, *session.Store, string, *shellVerifier, string) {
	t.Helper()
	return runScriptPipelineIn(t, "", tool, reply)
}

// runScriptPipelineIn runs it with the session in sub, a folder of the
// repository ("" for its top level).
func runScriptPipelineIn(t *testing.T, sub, tool string, reply func(repo string) func(int, string) string) (*focusDriver, *session.Store, string, *shellVerifier, string) {
	t.Helper()
	repo := scriptRepo(t)
	cwd := repo
	if sub != "" {
		cwd = filepath.Join(repo, sub)
		writeScriptFile(t, repo, sub+"/keep.txt", "x")
		gitRun(t, repo, "add", "-A")
		gitRun(t, repo, "commit", "-q", "-m", "sub")
	}
	sv := &shellVerifier{t: t, repo: repo, dir: cwd}
	d, turns, store := scriptDriver(t, repo, reply(repo), sv)
	sv.turns = turns
	id := reviewReadyForScript(t, store, cwd, tool)
	d.start(id, focuspipeline.Action{Kind: focuspipeline.ActionRunVerification}, "")
	waitDriverIdle(t, d, id)
	return d, store, id, sv, repo
}

// writeScript is the implementation engine's side of the script turn: a
// new script that reads the "app" and the list that names it.
func writeScript(repo string) {
	body := "grep -q 'three' page.html || { echo CHECK FAILED; echo 'screen: the list at http://127.0.0.1:5199/'; echo 'expected: three items'; echo 'seen: fewer'; exit 1; }\n# http://127.0.0.1:5199/\n"
	_ = os.MkdirAll(filepath.Join(repo, "e2e"), 0o755)
	_ = os.WriteFile(filepath.Join(repo, scriptTestScript), []byte(body), 0o644)
	_ = os.MkdirAll(filepath.Join(repo, ".tars"), 0o755)
	_ = os.WriteFile(filepath.Join(repo, focuspipeline.E2EScriptsFile),
		[]byte(`{"scripts":[{"goal":"`+scriptTestGoal+`","script":"`+scriptTestScript+`","command":"`+scriptTestCmd+`"}]}`), 0o644)
}

func TestScriptLandsAndTheNextTaskRunsOnlyIt(t *testing.T) {
	d, store, id, sv, repo := runScriptPipeline(t, focuspipeline.ScriptToolAgentBrowser, func(repo string) func(int, string) string {
		return func(n int, prompt string) string {
			switch {
			case strings.Contains(prompt, "Write each one down as a script"):
				writeScript(repo)
				return focusReport("wrote the script", false)
			default:
				return noFindings
			}
		}
	})
	p := pipelineOf(t, store, id)
	if len(p.E2EScripts) != 1 || p.E2EScripts[0].Script != scriptTestScript || p.E2EScripts[0].Command != scriptTestCmd {
		t.Fatalf("scripts = %+v\ncards = %v", p.E2EScripts, cardTitlesOf(p))
	}
	if !strings.Contains(strings.Join(p.Plan.Verify, "|"), scriptTestCmd) {
		t.Fatalf("verify = %v", p.Plan.Verify)
	}
	added := false
	for _, c := range p.Cards {
		added = added || c.Title == focuspipeline.NoticeE2EScriptAdded
	}
	if !added || p.Current != focuspipeline.StagePR {
		t.Fatalf("stage = %s cards = %v", p.Current, cardTitlesOf(p))
	}
	// The checker ran in the first verification only: from the one after
	// the script turn the script stands for the goal.
	if sv.checked != 1 {
		t.Fatalf("the checker ran %d times", sv.checked)
	}

	// Nothing is trusted before the pipeline finishes: the script may
	// still change in the review round after the script turn.
	if got := d.repoE2EScripts(context.Background(), repo); len(got) != 0 {
		t.Fatalf("trusted before the pipeline finished: %+v", got)
	}
	// A fix edits the accepted script; the record taken when the pipeline
	// finishes holds the file as it ships.
	writeScriptFile(t, repo, scriptTestScript, "grep -q 'three' page.html || { echo CHECK FAILED; echo 'screen: the list at http://127.0.0.1:5199/'; echo 'expected: three items'; echo 'seen: fewer'; exit 1; }\n# fixed: http://127.0.0.1:5199/\n")
	d.recordScriptsAfterFinish(id, p)

	// The next task in the repository: its pipeline reads the list and
	// runs only the script for the goal.
	next := focuspipeline.New("next", "goal", time.Now())
	next.E2E, next.E2EChecker = true, focuspipeline.CheckerAside
	next.RepoE2EScripts = d.repoE2EScripts(context.Background(), repo)
	if len(next.RepoE2EScripts) != 1 || next.RepoE2EScripts[0].Command != scriptTestCmd {
		t.Fatalf("repo scripts = %+v", next.RepoE2EScripts)
	}
	next.Plan = &focuspipeline.Plan{Verify: []string{"make test", scriptTestCmd}, E2E: []string{scriptTestGoal}}
	next.Current = focuspipeline.StageReview
	verify, e2e := focusVerifyCommands(next)
	if len(e2e) != 0 || len(verify) != 2 || verify[1] != scriptTestCmd {
		t.Fatalf("verify = %v e2e = %v", verify, e2e)
	}
	if res, _ := sv.verify(context.Background(), "", verify[1]); !res.Passed {
		t.Fatalf("the script fails on a good page: %+v", res)
	}
	// Break the screen: the script fails with the check's own report.
	if err := os.WriteFile(filepath.Join(repo, "page.html"), []byte("<li>one</li>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, _ := sv.verify(context.Background(), "", verify[1])
	if res.Passed || focuspipeline.ParseCheckReport(res.Excerpt) == nil {
		t.Fatalf("a broken page passed the script: %+v", res)
	}
}

func TestRefusedScriptsLeaveNotices(t *testing.T) {
	cases := map[string]struct {
		write  func(repo string)
		reason string
	}{
		"no file listed": {func(string) {}, focuspipeline.ScriptMissing},
		"not new": {func(repo string) {
			writeScriptFile(t, repo, "page.html", "<li>three</li> http://127.0.0.1:5199/\n")
			writeScriptFile(t, repo, focuspipeline.E2EScriptsFile, `{"scripts":[{"goal":"`+scriptTestGoal+`","script":"page.html","command":"true"}]}`)
		}, focuspipeline.ScriptNotNew},
		"no url": {func(repo string) {
			writeScriptFile(t, repo, scriptTestScript, "exit 0\n")
			writeScriptFile(t, repo, focuspipeline.E2EScriptsFile, `{"scripts":[{"goal":"`+scriptTestGoal+`","script":"`+scriptTestScript+`","command":"`+scriptTestCmd+`"}]}`)
		}, focuspipeline.ScriptNoURL},
		"command fails": {func(repo string) {
			writeScriptFile(t, repo, scriptTestScript, "# http://127.0.0.1:5199/\nexit 3\n")
			writeScriptFile(t, repo, focuspipeline.E2EScriptsFile, `{"scripts":[{"goal":"`+scriptTestGoal+`","script":"`+scriptTestScript+`","command":"`+scriptTestCmd+`"}]}`)
		}, focuspipeline.ScriptFailed},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			d, store, id, sv, repo := runScriptPipeline(t, focuspipeline.ScriptToolPlaywright, func(repo string) func(int, string) string {
				return func(n int, prompt string) string {
					if strings.Contains(prompt, "Write each one down as a script") {
						tc.write(repo)
						return focusReport("wrote it", false)
					}
					return noFindings
				}
			})
			p := pipelineOf(t, store, id)
			var notes []string
			for _, c := range p.Cards {
				if c.Title == focuspipeline.NoticeE2EScriptNotLeft {
					notes = append(notes, string(c.Payload))
				}
			}
			if len(p.E2EScripts) != 0 || len(notes) != 1 || !strings.Contains(notes[0], tc.reason) {
				t.Fatalf("scripts = %+v notes = %v cards = %v", p.E2EScripts, notes, cardTitlesOf(p))
			}
			if p.Current != focuspipeline.StagePR {
				t.Fatalf("a refused script held the stage: %s", p.Current)
			}
			// The round after the script turn was told what to remove.
			if !strings.Contains(strings.Join(sv.turns.seen(), "\n"), "The server did not accept these scripts") {
				t.Fatal("the round after the script turn was not told about the refusal")
			}
			// Its list entry, still in the work tree, is not trusted later.
			if got := d.repoE2EScripts(context.Background(), repo); len(got) != 0 {
				t.Fatalf("a refused script was trusted: %+v", got)
			}
		})
	}
}

func TestNoToolTheCheckersPassStands(t *testing.T) {
	_, store, id, sv, _ := runScriptPipeline(t, "", func(string) func(int, string) string {
		return func(int, string) string { return noFindings }
	})
	p := pipelineOf(t, store, id)
	var notes []string
	for _, c := range p.Cards {
		if c.Title == focuspipeline.NoticeE2EScriptNotLeft {
			notes = append(notes, string(c.Payload))
		}
	}
	if p.Current != focuspipeline.StagePR || len(notes) != 1 || !strings.Contains(notes[0], focuspipeline.ScriptNoTool) || sv.checked != 1 {
		t.Fatalf("stage = %s notes = %v checked = %d", p.Current, notes, sv.checked)
	}
}

func TestCreateRecordsTheScriptToolAndRepoScripts(t *testing.T) {
	repo := scriptRepo(t)
	writeScriptFile(t, repo, "playwright.config.ts", "export default {}\n")
	writeScript(repo)
	if got := focusprobe.E2EScriptTool(context.Background(), repo); got != focuspipeline.ScriptToolPlaywright {
		t.Fatalf("tool = %q", got)
	}
	if got := focusprobe.ReadRepoE2EScripts(context.Background(), repo); len(got) != 1 {
		t.Fatalf("scripts = %+v", got)
	}
}

func cardTitlesOf(p focuspipeline.Pipeline) []string {
	var out []string
	for _, c := range p.Cards {
		out = append(out, c.Title)
	}
	return out
}

func TestFocusCreateRecordsScriptFacts(t *testing.T) {
	f := newWorktreeFixture(t)
	writeScriptFile(t, f.repo, "playwright.config.ts", "export default {}\n")
	writeScript(f.repo)
	driver := newFocusDriver(zerolog.Nop())
	driver.e2eCheckers = func() string { return focuspipeline.CheckerAside }
	h := newFocusPipelineHandler(f.store, f.c, driver, zerolog.Nop())
	create := func(body string) focuspipeline.Pipeline {
		t.Helper()
		rec := focusRequest(t, h, "POST", "/v1/focus/pipelines", body, true)
		if rec.Code != 201 {
			t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
		}
		var out struct {
			Pipeline focuspipeline.Pipeline `json:"pipeline"`
		}
		decodeInto(t, rec, &out)
		return out.Pipeline
	}
	// In the folder itself: the scripts and config written above are
	// uncommitted, so a worktree would not have them.
	cwd := `,"cwd":` + jsonString(f.repo) + `,"isolate":false`
	// The repository lists a script no pipeline accepted: it is not trusted.
	p := create(`{"goal":"web","e2e":"auto"` + cwd + `}`)
	if p.E2EScriptTool != focuspipeline.ScriptToolPlaywright || len(p.RepoE2EScripts) != 0 {
		t.Fatalf("tool = %q scripts = %+v", p.E2EScriptTool, p.RepoE2EScripts)
	}
	// Once a pipeline's server checks accepted it, a new pipeline runs it.
	driver.sessions = f.store
	entry := focuspipeline.E2EScript{Goal: scriptTestGoal, Script: scriptTestScript, Command: scriptTestCmd, Hash: focusprobe.ScriptHash(f.repo, scriptTestScript)}
	if err := driver.recordAcceptedScript(context.Background(), f.repo, entry); err != nil {
		t.Fatal(err)
	}
	if p := create(`{"goal":"web","e2e":"auto"` + cwd + `}`); len(p.RepoE2EScripts) != 1 || p.RepoE2EScripts[0].Command != scriptTestCmd {
		t.Fatalf("accepted script not trusted: %+v", p.RepoE2EScripts)
	}
	// computer_use goals read the repository's scripts but write none; a
	// pipeline without end-to-end goals is untouched.
	if p := create(`{"goal":"old","e2e":true` + cwd + `}`); p.E2EScriptTool != "" || len(p.RepoE2EScripts) != 1 {
		t.Fatalf("e2e true: tool = %q scripts = %+v", p.E2EScriptTool, p.RepoE2EScripts)
	}
	if p := create(`{"goal":"plain"` + cwd + `}`); p.E2EScriptTool != "" || p.RepoE2EScripts != nil {
		t.Fatalf("no e2e: %+v %+v", p.E2EScriptTool, p.RepoE2EScripts)
	}
}

func TestScriptCommandRunsFromTheTopLevelForASubfolderSession(t *testing.T) {
	_, store, id, sv, repo := runScriptPipelineIn(t, "web", focuspipeline.ScriptToolAgentBrowser, func(repo string) func(int, string) string {
		return func(n int, prompt string) string {
			if strings.Contains(prompt, "Write each one down as a script") {
				writeScript(repo)
				return focusReport("wrote the script", false)
			}
			return noFindings
		}
	})
	p := pipelineOf(t, store, id)
	want := "cd '..' && " + scriptTestCmd
	if len(p.E2EScripts) != 1 || p.E2EScripts[0].Command != want {
		t.Fatalf("scripts = %+v cards = %v ran = %v", p.E2EScripts, cardTitlesOf(p), sv.ran)
	}
	if res, _ := sv.verify(context.Background(), "", want); !res.Passed {
		t.Fatalf("the command does not pass from the subfolder: %+v", res)
	}
	_ = repo
}

func TestRecordScriptsAfterFinishOnlyListedSameScript(t *testing.T) {
	repo := scriptRepo(t)
	sv := &shellVerifier{t: t, repo: repo}
	d, _, store := scriptDriver(t, repo, func(int, string) string { return noFindings }, sv)
	sess, err := store.Create("focus")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetWorkDirs(sess.ID, []string{repo}, repo); err != nil {
		t.Fatal(err)
	}
	writeScript(repo)
	p := focuspipeline.New(sess.ID, "goal", time.Now())
	d.recordScriptsAfterFinish(sess.ID, p) // no accepted scripts: nothing
	// Accepted under another path than the list now names: not recorded.
	p.E2EScripts = []focuspipeline.E2EScript{{Goal: scriptTestGoal, Script: "e2e/other.sh", Command: scriptTestCmd}}
	d.recordScriptsAfterFinish(sess.ID, p)
	if got := d.repoE2EScripts(context.Background(), repo); len(got) != 0 {
		t.Fatalf("recorded a script under another path: %+v", got)
	}
	p.E2EScripts[0].Script = scriptTestScript
	d.recordScriptsAfterFinish(sess.ID, p)
	if got := d.repoE2EScripts(context.Background(), repo); len(got) != 1 {
		t.Fatalf("scripts = %+v", got)
	}
}

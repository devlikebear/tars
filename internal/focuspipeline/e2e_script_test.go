package focuspipeline

import (
	"path/filepath"
	"strings"
	"testing"
)

const scriptCommand = "npx playwright test e2e/list.spec.ts"

func passedGoal(r VerificationResult) *Verification {
	r.Command, r.E2E, r.Passed = browserGoal, true, true
	return &Verification{Passed: true, Results: []VerificationResult{{Command: "make test", Passed: true}, r}}
}

func passedByAside() *Verification {
	return passedGoal(VerificationResult{Checker: CheckerAside, Excerpt: "Steps:\nopened the list\n\nAnswer:\nVERDICT: PASS"})
}

func scriptReview(t *testing.T, tool string) Pipeline {
	p := inDelegatedReview(t)
	p.E2EScriptTool = tool
	return p
}

func cardTitles(p Pipeline, title string) []Card {
	var out []Card
	for _, c := range p.Cards {
		if c.Title == title {
			out = append(out, c)
		}
	}
	return out
}

func TestScriptTurnIsOwedAfterAPassedDelegatedGoal(t *testing.T) {
	p, act := verify(scriptReview(t, ScriptToolPlaywright), t, passedByAside())
	if act.Kind != ActionSendTurn || !p.ScriptTurnRunning() || p.CurrentKind() != StageReview {
		t.Fatalf("no script turn: %s %+v", p.Current, act)
	}
	for _, want := range []string{"Playwright", "http://127.0.0.1:5199/", "opened the list", E2EScriptsFile, "<checker-steps>"} {
		if !strings.Contains(act.Prompt, want) {
			t.Fatalf("prompt lacks %q:\n%s", want, act.Prompt)
		}
	}
	if got := p.ScriptOwedGoals(); len(got) != 1 || got[0] != browserGoal {
		t.Fatalf("owed = %v", got)
	}
	// The turn reports; the next verification looks at the scripts.
	p, act = turn(p, t, &Report{Summary: "wrote the spec"})
	if act.Kind != ActionRunVerification || !p.ScriptCheckDue() || p.Review.Fixed || p.ScriptTurnRunning() {
		t.Fatalf("after the script turn: %+v %+v", p.Review, act)
	}
}

func TestScriptTurnPromptForAgentBrowser(t *testing.T) {
	p := scriptReview(t, ScriptToolAgentBrowser)
	p.BrowserCheck = "/opt/tools/agent-browser"
	_, act := verify(p, t, passedByAside())
	for _, want := range []string{"agent-browser", "AGENT_BROWSER='/opt/tools/agent-browser'", "CHECK FAILED", "--session"} {
		if !strings.Contains(act.Prompt, want) {
			t.Fatalf("prompt lacks %q:\n%s", want, act.Prompt)
		}
	}
	if strings.Contains(act.Prompt, "Playwright spec") {
		t.Fatalf("agent-browser prompt asks for Playwright:\n%s", act.Prompt)
	}
}

func TestAcceptedScriptIsAddedAndGetsAnUncountedRound(t *testing.T) {
	p, _ := verify(scriptReview(t, ScriptToolPlaywright), t, passedByAside())
	p, _ = turn(p, t, &Report{Summary: "wrote the spec"})
	v := passedByAside()
	v.ScriptAdds = []E2EScript{{Goal: browserGoal, Script: "e2e/list.spec.ts", Command: scriptCommand}}
	v.Results = append(v.Results, VerificationResult{Command: scriptCommand, Passed: true})
	p, act := verify(p, t, v)
	if len(p.E2EScripts) != 1 || p.E2EScripts[0].Command != scriptCommand || p.E2EScripts[0].AddedAt.IsZero() {
		t.Fatalf("scripts = %+v", p.E2EScripts)
	}
	if !contains(p.Plan.Verify, scriptCommand) || !contains(p.pinList("verify", nil), scriptCommand) {
		t.Fatalf("the script is not a verify command: %v", p.Plan.Verify)
	}
	if len(cardTitles(p, NoticeE2EScriptAdded)) != 1 || p.ScriptCheckDue() {
		t.Fatalf("cards = %+v", p.Cards)
	}
	if act.Kind != ActionSendTurn || act.Prompt != scriptRoundPrompt(nil) || stageOf(p, StageReview).Iteration != 1 {
		t.Fatalf("the extra round: %+v iteration %d", act, stageOf(p, StageReview).Iteration)
	}
	// The round has no findings; verification passes and the goal is not
	// asked about again: the stage ends.
	p, act = reviewTurn(t, p, []Finding{})
	if act.Kind != ActionRunVerification {
		t.Fatalf("round end: %+v", act)
	}
	p, act = verify(p, t, passedByAside())
	if p.CurrentKind() != StagePR || act.Kind != ActionSendTurn || p.ScriptTurnRunning() {
		t.Fatalf("not past review: %s %+v", p.Current, act)
	}
	if len(p.E2EScriptAsked) != 1 {
		t.Fatalf("asked = %v", p.E2EScriptAsked)
	}
}

func TestRefusedScriptLeavesANoticeAndAnUncountedRound(t *testing.T) {
	for _, reason := range []string{ScriptMissing, ScriptNotNew, ScriptNoURL, ScriptFailed} {
		p, _ := verify(scriptReview(t, ScriptToolPlaywright), t, passedByAside())
		p, _ = turn(p, t, &Report{Summary: "wrote the spec"})
		v := passedByAside()
		v.ScriptRefused = []ScriptRefusal{{Goal: browserGoal, Reason: reason, Script: "e2e/list.spec.ts"}}
		p, act := verify(p, t, v)
		notes := cardTitles(p, NoticeE2EScriptNotLeft)
		if len(notes) != 1 || !strings.Contains(string(notes[0].Payload), reason) || len(p.E2EScripts) != 0 {
			t.Fatalf("%s: notes = %+v scripts = %+v", reason, notes, p.E2EScripts)
		}
		// The round after the script turn reads the diff even though
		// nothing was kept, and is told what to remove.
		if p.CurrentKind() != StageReview || act.Kind != ActionSendTurn || stageOf(p, StageReview).Iteration != 1 ||
			!strings.Contains(act.Prompt, "e2e/list.spec.ts ("+reason+")") || !strings.Contains(act.Prompt, E2EScriptsFile) {
			t.Fatalf("%s: stage = %s %+v", reason, p.Current, act)
		}
		p, _ = reviewTurn(t, p, []Finding{})
		p, act = verify(p, t, passedByAside())
		if p.CurrentKind() != StagePR || act.Kind != ActionSendTurn {
			t.Fatalf("%s: not past review: %s %+v", reason, p.Current, act)
		}
	}
}

func TestTrustedE2EScriptsKeepsOnlyAccepted(t *testing.T) {
	ok := E2EScript{Goal: browserGoal, Script: "e2e/a.spec.ts", Command: "npx playwright test e2e/a.spec.ts", Hash: "h1"}
	accepted := []E2EScript{ok}
	listed := []E2EScript{
		ok,
		{Goal: "other", Script: "e2e/b.spec.ts", Command: "x", Hash: "h2"},                    // never accepted
		{Goal: browserGoal, Script: ok.Script, Command: ok.Command, Hash: "changed"},          // edited since
		{Goal: browserGoal, Script: ok.Script, Command: "npx playwright test", Hash: ok.Hash}, // another command
		{Goal: browserGoal, Script: ok.Script, Command: ok.Command},                           // no hash
	}
	got := TrustedE2EScripts(listed, accepted)
	if len(got) != 1 || got[0] != ok {
		t.Fatalf("trusted = %+v", got)
	}
	if TrustedE2EScripts(listed, nil) != nil {
		t.Fatal("trusted without a ledger")
	}
}

func TestE2EScriptLedger(t *testing.T) {
	lib, err := OpenHarnessLibrary(t.TempDir(), filepath.Join(t.TempDir(), "app")) // absolute on every OS
	if err != nil {
		t.Fatal(err)
	}
	if got, err := lib.AcceptedE2EScripts(); err != nil || got != nil {
		t.Fatalf("empty ledger: %+v %v", got, err)
	}
	if err := lib.RecordE2EScript(E2EScript{Goal: browserGoal, Command: "c"}); err == nil {
		t.Fatal("a script without a hash was recorded")
	}
	for _, h := range []string{"h1", "h2"} {
		if err := lib.RecordE2EScript(E2EScript{Goal: browserGoal, Script: "s", Command: "c", Hash: h}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := lib.AcceptedE2EScripts()
	if err != nil || len(got) != 1 || got[0].Hash != "h2" {
		t.Fatalf("ledger = %+v %v", got, err)
	}
}

func TestScriptCommandFrom(t *testing.T) {
	for _, tc := range []struct{ rel, want string }{
		{".", "sh e2e/a.sh"}, {"", "sh e2e/a.sh"}, {"..", "cd '..' && sh e2e/a.sh"},
		{"../..", "cd '../..' && sh e2e/a.sh"}, {"it's", "sh e2e/a.sh"},
	} {
		if got := ScriptCommandFrom(tc.rel, "sh e2e/a.sh"); got != tc.want {
			t.Fatalf("%q: %q", tc.rel, got)
		}
	}
}

func TestScriptNeverOwed(t *testing.T) {
	covered := scriptReview(t, ScriptToolPlaywright)
	covered.RepoE2EScripts = []E2EScript{{Goal: "  " + browserGoal, Script: "s", Command: scriptCommand}}
	skipped := scriptReview(t, ScriptToolPlaywright)
	unchecked := scriptReview(t, ScriptToolPlaywright)
	for name, tc := range map[string]struct {
		p Pipeline
		v *Verification
	}{
		"goal already has a script": {covered, passedByAside()},
		"skipped goal":              {skipped, passedGoal(VerificationResult{Skipped: true, Checker: CheckerAside, Excerpt: "unavailable"})},
		"computer_use goal":         {unchecked, passedGoal(VerificationResult{Excerpt: "done"})},
	} {
		p, act := verify(tc.p, t, tc.v)
		if p.ScriptTurnRunning() || p.CurrentKind() != StagePR || act.Kind != ActionSendTurn || len(cardTitles(p, NoticeE2EScriptNotLeft)) != 0 {
			t.Fatalf("%s: %s %+v", name, p.Current, act)
		}
	}
	// Not delegated: nothing is owed, nothing is said.
	plain := inDelegatedReview(t)
	plain.E2EChecker = ""
	plain.E2EScriptTool = ScriptToolPlaywright
	p, _ := verify(plain, t, passedByAside())
	if p.ScriptTurnRunning() || len(cardTitles(p, NoticeE2EScriptNotLeft)) != 0 {
		t.Fatalf("a pipeline without delegated checks was asked: %+v", p.Review)
	}
}

func TestNoToolLeavesTheCheckersPassAndANotice(t *testing.T) {
	p, act := verify(scriptReview(t, ""), t, passedByAside())
	notes := cardTitles(p, NoticeE2EScriptNotLeft)
	if len(notes) != 1 || !strings.Contains(string(notes[0].Payload), ScriptNoTool) {
		t.Fatalf("notes = %+v", notes)
	}
	if p.CurrentKind() != StagePR || act.Kind != ActionSendTurn || p.ScriptTurnRunning() {
		t.Fatalf("the pass did not stand: %s %+v", p.Current, act)
	}
	ev, ok := evidenceOf(t, p)
	if !ok || ev.Items[len(ev.Items)-1].Kind != TemplateEvidenceE2ENoScript || ev.Items[len(ev.Items)-1].Reason != ScriptNoTool {
		t.Fatalf("evidence = %+v", ev.Items)
	}
}

func TestAppendCheckByServerOnlyAdds(t *testing.T) {
	p := scriptReview(t, ScriptToolPlaywright)
	before := len(p.Plan.Verify)
	p = AppendCheckByServer(p, 3, browserGoal, scriptCommand, "e2e/list.spec.ts", t0)
	again := AppendCheckByServer(p, 4, browserGoal, scriptCommand, "e2e/list.spec.ts", t0)
	empty := AppendCheckByServer(again, 4, browserGoal, "  ", "x", t0)
	if len(p.Plan.Verify) != before+1 || len(again.E2EScripts) != 1 || len(again.Cards) != len(p.Cards) || len(empty.E2EScripts) != 1 {
		t.Fatalf("verify = %v scripts = %+v", again.Plan.Verify, again.E2EScripts)
	}
	for _, c := range []string{"make test"} {
		if !contains(again.Plan.Verify, c) {
			t.Fatalf("a command left the list: %v", again.Plan.Verify)
		}
	}
	if _, ok := again.ScriptFor("  " + browserGoal + "  "); !ok {
		t.Fatal("the goal is not found by its folded text")
	}
}

func TestRepoScriptsArePinnedIntoThePlan(t *testing.T) {
	p := New("s1", "goal", t0)
	p.RepoE2EScripts = []E2EScript{{Goal: browserGoal, Command: scriptCommand}}
	if got := p.pinList("verify", []string{"make test"}); len(got) != 2 || got[1] != scriptCommand {
		t.Fatalf("verify = %v", got)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func evidenceOf(t *testing.T, p Pipeline) (TemplateEvidence, bool) {
	t.Helper()
	p, _, err := Apply(p, Event{Kind: EventStop}, t0)
	if err != nil {
		t.Fatal(err)
	}
	return CollectTemplateEvidence(p)
}

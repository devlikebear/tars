package tarsserver

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/focusprobe"
	"github.com/rs/zerolog"
)

// secretBranchRepo is a clone whose task branch adds a line shaped like a
// secret on top of origin/main. The value is built at run time so the
// repository's own scan does not flag this file.
func secretBranchRepo(t *testing.T) string {
	t.Helper()
	isolateGitEnv(t)
	root := t.TempDir()
	remote, clone := filepath.Join(root, "remote.git"), filepath.Join(root, "clone")
	gitRun(t, root, "init", "-q", "--bare", "-b", "main", remote)
	gitRun(t, root, "init", "-q", "-b", "main", clone)
	gitRun(t, clone, "remote", "add", "origin", remote)
	commit := func(name, body string) {
		if err := os.WriteFile(filepath.Join(clone, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		gitRun(t, clone, "add", "-A")
		gitRun(t, clone, "commit", "-q", "-m", name)
	}
	commit("readme.txt", "hello\n")
	gitRun(t, clone, "push", "-q", "origin", "main")
	gitRun(t, clone, "remote", "set-head", "origin", "main")
	gitRun(t, clone, "switch", "-q", "-c", "feat/x")
	commit("config.txt", "Authorization: "+"Bear"+"er "+strings.Repeat("k3Yx", 8)+"\n")
	return clone
}

// Before goal mode approves the PR gate it scans the branch: a secret
// holds at C2; "Not a secret" allows it for the rest of the task.
func TestFocusSecretAtGate(t *testing.T) {
	repo := secretBranchRepo(t)
	d, _, store, id := goalDriver(t, stageReply, &fakeVerifier{result: passAll})
	d.findGitleaks = func() string { return "" }
	h := newFocusPipelineHandler(store, nil, d, zerolog.Nop())
	if err := store.SetWorkDirs(id, []string{repo}, repo); err != nil {
		t.Fatal(err)
	}
	startCriticalGoal(t, d, store, id, 0)
	d.unwatchGoal(id)
	waitDriverIdle(t, d, id)
	p := pipelineOf(t, store, id)

	step := focuspipeline.GoalStep{Kind: focuspipeline.GoalGate, Gate: focuspipeline.GatePR, Action: focuspipeline.GateApprove}
	if d.secretAtGate(id, p, focuspipeline.GoalStep{Kind: focuspipeline.GoalGate, Gate: focuspipeline.GatePlan, Action: focuspipeline.GateApprove}) {
		t.Fatal("the plan gate was scanned")
	}
	if !d.secretAtGate(id, p, step) {
		t.Fatal("not held on a secret")
	}
	p = pipelineOf(t, store, id)
	c := p.Critical
	if c == nil || c.Kind != focuspipeline.CriticalSecret || c.Reason != focuspipeline.SecretAtGate || c.Detail != "config.txt:1" || len(c.Hits) != 1 {
		t.Fatalf("critical = %+v", c)
	}
	if strings.Contains(c.Hits[0].Fingerprint, "k3Yx") || strings.Contains(c.Text.EN.Why, "k3Yx") {
		t.Fatal("the value was recorded")
	}

	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+id+"/critical", `{"action":"not_secret"}`, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("not a secret = %d %s", rec.Code, rec.Body.String())
	}
	p = pipelineOf(t, store, id)
	if p.Critical != nil || len(p.SecretsAllowed) != 1 {
		t.Fatalf("after: critical=%+v allowed=%v", p.Critical, p.SecretsAllowed)
	}
	if got := focusprobe.ReadSecretsOK(d.pushMarksDir(id)); len(got) != 1 {
		t.Fatalf("hook's allowed list = %v", got)
	}
	if d.secretAtGate(id, p, step) {
		t.Fatal("held again on an allowed hit")
	}
}

// A push the hook refused for a secret holds at C2; "Remove it, go on"
// sends a turn that says so.
func TestFocusSecretPushRefused(t *testing.T) {
	d, turns, store, id := goalDriver(t, stageReply, &fakeVerifier{result: passAll})
	h := newFocusPipelineHandler(store, nil, d, zerolog.Nop())
	startCriticalGoal(t, d, store, id, 0)
	d.unwatchGoal(id)
	waitDriverIdle(t, d, id)
	hits := []focuspipeline.SecretHit{{File: "config.txt", Line: 1, Rule: "redact", Fingerprint: "abc"}}
	if err := focusprobe.WritePushMarks(d.pushMarksDir(id), []focusprobe.PushRefusal{{Kind: focuspipeline.PushSecret, Ref: "refs/heads/feat/x", Hits: hits}}, nil, d.now()); err != nil {
		t.Fatal(err)
	}
	d.irreversibleAfterTurn(id, nil)
	p := pipelineOf(t, store, id)
	if p.Critical == nil || p.Critical.Kind != focuspipeline.CriticalSecret || p.Critical.Reason != focuspipeline.SecretPushRefused || p.Critical.Command != "refs/heads/feat/x" {
		t.Fatalf("critical = %+v", p.Critical)
	}
	before := len(turns.seen())
	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines/"+id+"/critical", `{"action":"retry"}`, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("retry = %d %s", rec.Code, rec.Body.String())
	}
	waitFor(t, "the remove turn", func() bool {
		seen := turns.seen()
		return len(seen) > before && strings.Contains(seen[before], "Remove it") && strings.Contains(seen[before], "config.txt:1")
	})
	if p := pipelineOf(t, store, id); p.Critical != nil || len(p.SecretsAllowed) != 0 {
		t.Fatalf("after: %+v %v", p.Critical, p.SecretsAllowed)
	}
	if secretStopTakes(nil, "retry") || secretStopTakes(&focuspipeline.Critical{Kind: focuspipeline.CriticalRepetition}, "retry") {
		t.Fatal("secretStopTakes")
	}
}

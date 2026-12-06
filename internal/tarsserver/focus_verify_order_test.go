package tarsserver

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/rs/zerolog"
)

// orderVerifier records the commands it runs and fails those in failing.
type orderVerifier struct {
	mu      sync.Mutex
	ran     []string
	failing map[string]bool
}

func (v *orderVerifier) verify(_ context.Context, _ string, command string) (focuspipeline.VerificationResult, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.ran = append(v.ran, command)
	if v.failing[command] {
		return focuspipeline.VerificationResult{Command: command, ExitCode: 1, Excerpt: command + " failed"}, nil
	}
	return focuspipeline.VerificationResult{Command: command, Passed: true}, nil
}

func (v *orderVerifier) take() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	out := v.ran
	v.ran = nil
	return out
}

// verifyOrderDriver is a driver on a build-stage pipeline whose plan
// verifies lint, unit and console (in that order), with e2e on and the tree
// state answered by tree.
func verifyOrderDriver(t *testing.T, verifier *orderVerifier, tree *string) (*focusDriver, string) {
	t.Helper()
	d, _, store, id := testFocusDriver(t, asking, &fakeVerifier{result: passAll})
	d.verify = verifier.verify
	d.e2e = verifier.verify
	d.treeState = func(context.Context, string) (string, error) {
		if *tree == "" {
			return "", errors.New("not a git repository")
		}
		return *tree, nil
	}
	if _, _, err := focusStoreFor(store).Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		p.Plan.Verify = []string{"lint", "unit", "console"}
		return p, nil
	}); err != nil {
		t.Fatal(err)
	}
	return d, id
}

// verifyOnce marks the pipeline as awaiting verification and runs it.
func runVerificationOnce(t *testing.T, d *focusDriver, id string) (focuspipeline.Pipeline, focuspipeline.Action) {
	t.Helper()
	store := focusStoreFor(d.sessions)
	if _, _, err := store.Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		p.AwaitingVerification = true
		return p, nil
	}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	act, claimed := d.runVerification(&focusRun{sessionID: id, ctx: ctx, cancel: cancel}, zerolog.Nop())
	if !claimed {
		t.Fatal("verification did not claim the session")
	}
	return pipelineOf(t, d.sessions, id), act
}

func lastFailureResults(t *testing.T, p focuspipeline.Pipeline) []focuspipeline.VerificationResult {
	t.Helper()
	if p.LastFailure == nil {
		t.Fatal("no failure recorded")
	}
	return p.LastFailure.Results
}

func TestFocusVerificationFirstRunsEveryCommand(t *testing.T) {
	verifier := &orderVerifier{failing: map[string]bool{"lint": true, "unit": true}}
	tree := "t1"
	d, id := verifyOrderDriver(t, verifier, &tree)
	p, act := runVerificationOnce(t, d, id)
	if got := verifier.take(); !slices.Equal(got, []string{"lint", "unit", "console"}) {
		t.Fatalf("first verification ran %q, want every command in order", got)
	}
	if act.Kind != focuspipeline.ActionSendTurn || !strings.Contains(act.Prompt, "`lint`") {
		t.Fatalf("action = %+v, want the fix turn for lint", act)
	}
	for _, r := range lastFailureResults(t, p) {
		if r.NotRun || r.Reused != "" {
			t.Fatalf("a first verification has no not-run or reused results: %+v", r)
		}
	}
}

func TestFocusReverificationStopsWhenLastFailureStillFails(t *testing.T) {
	verifier := &orderVerifier{failing: map[string]bool{"unit": true}}
	tree := "t1"
	d, id := verifyOrderDriver(t, verifier, &tree)
	runVerificationOnce(t, d, id)
	verifier.take()

	tree = "t2" // the fix turn changed the tree, but unit still fails
	verifier.failing = map[string]bool{"unit": true}
	verifier.mu.Lock()
	verifier.failing["unit"] = true
	verifier.mu.Unlock()
	// A different output, so the loop sees a new attempt, not a repeat.
	d.verify = func(ctx context.Context, sid, command string) (focuspipeline.VerificationResult, error) {
		r, err := verifier.verify(ctx, sid, command)
		if !r.Passed {
			r.Excerpt = "still broken in another way"
		}
		return r, err
	}
	p, act := runVerificationOnce(t, d, id)
	if got := verifier.take(); !slices.Equal(got, []string{"unit"}) {
		t.Fatalf("re-verification ran %q, want only last time's failure", got)
	}
	if act.Kind != focuspipeline.ActionSendTurn || !strings.Contains(act.Prompt, "`unit`") {
		t.Fatalf("action = %+v, want the fix turn at once", act)
	}
	results := lastFailureResults(t, p)
	want := map[string]bool{"lint": true, "console": true}
	for _, r := range results {
		if want[r.Command] && (!r.NotRun || r.Passed || r.Reason != focuspipeline.VerifyStoppedEarly) {
			t.Fatalf("%s = %+v, want not run (stopped early), never passed", r.Command, r)
		}
	}
	if p.LastFailure.Command != "unit" {
		t.Fatalf("failure names %q, want unit", p.LastFailure.Command)
	}
}

func TestFocusReverificationRunsTheRestOnceTheFailuresPass(t *testing.T) {
	verifier := &orderVerifier{failing: map[string]bool{"console": true}}
	tree := "t1"
	d, id := verifyOrderDriver(t, verifier, &tree)
	runVerificationOnce(t, d, id)
	verifier.take()

	tree = "t2"
	verifier.failing = nil
	p, _ := runVerificationOnce(t, d, id)
	if got := verifier.take(); !slices.Equal(got, []string{"console", "lint", "unit"}) {
		t.Fatalf("re-verification ran %q, want console first, then the rest in order", got)
	}
	if p.LastFailure != nil {
		t.Fatalf("every command passed, yet a failure is recorded: %+v", p.LastFailure)
	}
}

func TestFocusReverificationSkipsPassesOnAnUnchangedTree(t *testing.T) {
	verifier := &orderVerifier{failing: map[string]bool{"unit": true}}
	tree := "t1"
	d, id := verifyOrderDriver(t, verifier, &tree)
	runVerificationOnce(t, d, id)
	verifier.take()

	// Nothing changed the tree (a goal-mode retry); unit passes now.
	verifier.failing = nil
	p, _ := runVerificationOnce(t, d, id)
	if got := verifier.take(); !slices.Equal(got, []string{"unit"}) {
		t.Fatalf("re-verification on the same tree ran %q, want only unit", got)
	}
	if p.LastFailure != nil {
		t.Fatalf("a reused pass on an unchanged tree counts: %+v", p.LastFailure)
	}
	// The passing verification forgot the passes: the next round runs all.
	if got := d.verifyPasses.on(id, "t1"); got != nil {
		t.Fatalf("passes kept after a passing verification: %v", got)
	}
}

func TestFocusReverificationRunsPassesAgainOnAChangedTree(t *testing.T) {
	verifier := &orderVerifier{failing: map[string]bool{"unit": true}}
	tree := "t1"
	d, id := verifyOrderDriver(t, verifier, &tree)
	runVerificationOnce(t, d, id)
	verifier.take()

	tree = "t2"
	verifier.failing = nil
	runVerificationOnce(t, d, id)
	if got := verifier.take(); !slices.Equal(got, []string{"unit", "lint", "console"}) {
		t.Fatalf("re-verification on a changed tree ran %q, want every command", got)
	}
}

func TestFocusReverificationNeverReusesOnAnUnreadableTree(t *testing.T) {
	verifier := &orderVerifier{failing: map[string]bool{"unit": true}}
	tree := ""
	d, id := verifyOrderDriver(t, verifier, &tree)
	runVerificationOnce(t, d, id)
	verifier.take()

	verifier.failing = nil
	runVerificationOnce(t, d, id)
	if got := verifier.take(); !slices.Equal(got, []string{"unit", "lint", "console"}) {
		t.Fatalf("re-verification on an unknown tree ran %q, want every command", got)
	}
}

func TestFocusReverificationKeepsEndToEndGoalsAndSetup(t *testing.T) {
	verifier := &orderVerifier{failing: map[string]bool{"@App the page loads": true}}
	tree := "t1"
	d, _, store, _ := testFocusDriver(t, asking, &fakeVerifier{result: passAll})
	d.verify = verifier.verify
	d.e2e = verifier.verify
	d.treeState = func(context.Context, string) (string, error) { return tree, nil }
	sess := reviewingFocusSession(t, store, "", "")
	id := sess.ID
	if _, _, err := focusStoreFor(store).Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		p.E2E = true
		p.Plan.Verify = []string{"lint", "unit"}
		p.Plan.E2E = []string{"@App the page loads"}
		p.Plan.E2ESetup = []string{"serve"}
		return p, nil
	}); err != nil {
		t.Fatal(err)
	}
	runVerificationOnce(t, d, id)
	if got := verifier.take(); !slices.Equal(got, []string{"lint", "unit", "serve", "@App the page loads"}) {
		t.Fatalf("first verification ran %q", got)
	}

	// The same tree: the shell passes are reused, the setup and goal never.
	verifier.failing = nil
	p, _ := runVerificationOnce(t, d, id)
	if got := verifier.take(); !slices.Equal(got, []string{"serve", "@App the page loads"}) {
		t.Fatalf("re-verification ran %q, want the setup and the goal again", got)
	}
	if p.LastFailure != nil {
		t.Fatalf("re-verification failed: %+v", p.LastFailure)
	}
}

func TestFocusReverificationStopsBeforeEndToEndGoals(t *testing.T) {
	verifier := &orderVerifier{failing: map[string]bool{"unit": true}}
	tree := "t1"
	d, _, store, _ := testFocusDriver(t, asking, &fakeVerifier{result: passAll})
	d.verify = verifier.verify
	d.e2e = verifier.verify
	d.treeState = func(context.Context, string) (string, error) { return tree, nil }
	sess := reviewingFocusSession(t, store, "", "")
	id := sess.ID
	if _, _, err := focusStoreFor(store).Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		p.E2E = true
		p.Plan.Verify = []string{"lint", "unit"}
		p.Plan.E2E = []string{"@App the page loads"}
		p.Plan.E2ESetup = []string{"serve"}
		return p, nil
	}); err != nil {
		t.Fatal(err)
	}
	runVerificationOnce(t, d, id)
	verifier.take()
	tree = "t2"
	d.verify = func(ctx context.Context, sid, command string) (focuspipeline.VerificationResult, error) {
		r, err := verifier.verify(ctx, sid, command)
		if !r.Passed {
			r.Excerpt = "another failure"
		}
		return r, err
	}
	runVerificationOnce(t, d, id)
	if got := verifier.take(); !slices.Equal(got, []string{"unit"}) {
		t.Fatalf("re-verification ran %q, want unit only — no setup, no goal", got)
	}
}

// A blocked gate's retry — goal mode's usual retry — clears the last
// failure, so its verification is a first one: every command that did not
// pass on this tree runs, in order, and what passed on it is reused.
func TestFocusBlockedRetryReusesPassesOnAnUnchangedTree(t *testing.T) {
	verifier := &orderVerifier{failing: map[string]bool{"unit": true}}
	tree := "t1"
	d, id := verifyOrderDriver(t, verifier, &tree)
	runVerificationOnce(t, d, id)
	p, _ := runVerificationOnce(t, d, id) // the same failure again: blocked as repeated
	if p.OpenGate != focuspipeline.GateBlocked {
		t.Fatalf("open gate = %q, want the blocked gate after the same failure twice", p.OpenGate)
	}
	verifier.take()

	store := focusStoreFor(d.sessions)
	if _, _, err := store.Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		next, _, err := focuspipeline.Apply(p, focuspipeline.Event{Kind: focuspipeline.EventGate, Gate: focuspipeline.GateBlocked, Action: focuspipeline.GateRetry}, time.Now())
		return next, err
	}); err != nil {
		t.Fatal(err)
	}
	if p := pipelineOf(t, d.sessions, id); p.LastFailure != nil {
		t.Fatalf("the retry kept the last failure: %+v", p.LastFailure)
	}

	// Nothing changed the tree; unit passes now.
	verifier.failing = nil
	p, _ = runVerificationOnce(t, d, id)
	if got := verifier.take(); !slices.Equal(got, []string{"unit"}) {
		t.Fatalf("the retry's verification ran %q, want only unit — lint and console passed on this tree", got)
	}
	if p.LastFailure != nil || p.OpenGate != focuspipeline.GateNone {
		t.Fatalf("the retry's verification failed: gate %q, failure %+v", p.OpenGate, p.LastFailure)
	}
	for _, c := range []string{"lint", "console"} {
		if got := d.verifyPasses.on(id, "t1"); got[c] {
			t.Fatalf("passes kept after a passing verification: %v", got)
		}
	}
}

// A changed tree after a blocked gate's retry runs every command again.
func TestFocusBlockedRetryRunsEverythingOnAChangedTree(t *testing.T) {
	verifier := &orderVerifier{failing: map[string]bool{"unit": true}}
	tree := "t1"
	d, id := verifyOrderDriver(t, verifier, &tree)
	runVerificationOnce(t, d, id)
	runVerificationOnce(t, d, id)
	verifier.take()
	if _, _, err := focusStoreFor(d.sessions).Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		next, _, err := focuspipeline.Apply(p, focuspipeline.Event{Kind: focuspipeline.EventGate, Gate: focuspipeline.GateBlocked, Action: focuspipeline.GateRetry}, time.Now())
		return next, err
	}); err != nil {
		t.Fatal(err)
	}
	tree = "t2"
	verifier.failing = nil
	runVerificationOnce(t, d, id)
	if got := verifier.take(); !slices.Equal(got, []string{"lint", "unit", "console"}) {
		t.Fatalf("the retry's verification on a changed tree ran %q, want every command in order", got)
	}
}

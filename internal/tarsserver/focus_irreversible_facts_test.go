package tarsserver

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/focusprobe"
	"github.com/devlikebear/tars/internal/session"
)

// factsDriver is a goal-mode driver whose session works in a checkout with
// a bare remote that already has main, and whose hook lets every push
// through (the facts, not the hook, are what these tests look at).
func factsDriver(t *testing.T) (d *focusDriver, store *session.Store, id, repo, remote string) {
	t.Helper()
	isolateGitEnv(t)
	d, _, store, id = goalDriver(t, stageReply, &fakeVerifier{result: passAll})
	repo, remote = hookTestRepo(t)
	gitRun(t, repo, "push", "-q", "origin", "main")
	bin := filepath.Join(t.TempDir(), "tars")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	d.hookBin = func() (string, error) { return bin, nil }
	startCriticalGoal(t, d, store, id, 0)
	d.unwatchGoal(id)
	waitDriverIdle(t, d, id)
	return d, store, id, repo, remote
}

func noticesNamed(p focuspipeline.Pipeline, title string) int {
	n := 0
	for _, c := range p.Cards {
		if c.Kind == focuspipeline.CardNotice && c.Title == title {
			n++
		}
	}
	return n
}

// The 2026-12-06 false stop: one command pushes the task's own branch and
// opens a pull request against main. Nothing about it is a push to main.
func TestFocusPushThenPRCreateAgainstMainIsNotAStop(t *testing.T) {
	d, store, id, repo, _ := factsDriver(t)
	gitRun(t, repo, "switch", "-q", "-c", "tars/session-1")
	d.irreversibleGuard(context.Background(), id, repo)
	d.irreversibleAfterTurn(id, []ToolCallRecord{bashCall(`git push -u origin HEAD 2>&1 | tail -4 && gh pr create --base main --title x`, "ok", false)})
	p := pipelineOf(t, store, id)
	if p.GoalHeld() {
		t.Fatalf("held: %+v", p.Critical)
	}
	if noticesNamed(p, focuspipeline.NoticeCriticalNotRaised) != 0 {
		t.Fatal("a notice for a command that is not a push to main")
	}
}

// A push the agent named to main while the remote's main did not move (it
// failed, or had nothing to send): the facts show nothing irreversible
// happened, so no stop is raised and a notice says why — once.
func TestFocusDefaultBranchUnmovedIsNotAStop(t *testing.T) {
	d, store, id, repo, _ := factsDriver(t)
	ctx := context.Background()
	command := "git push origin main"
	for i := 0; i < 2; i++ {
		d.irreversibleGuard(ctx, id, repo)
		d.irreversibleAfterTurn(id, []ToolCallRecord{bashCall(command, "Everything up-to-date", false)})
		if p := pipelineOf(t, store, id); p.GoalHeld() {
			t.Fatalf("round %d: held although main did not move: %+v", i, p.Critical)
		}
	}
	p := pipelineOf(t, store, id)
	if n := noticesNamed(p, focuspipeline.NoticeCriticalNotRaised); n != 1 {
		t.Fatalf("notices = %d, want one for the same facts", n)
	}
	for _, c := range p.Cards {
		if c.Title == focuspipeline.NoticeCriticalNotRaised {
			text := string(c.Payload)
			for _, want := range []string{focuspipeline.NotRaisedDefaultUnmoved, `"branch":"main"`, `"remote":"origin"`, "head_before", "head_after", command} {
				if !strings.Contains(text, want) {
					t.Errorf("payload lacks %q: %s", want, text)
				}
			}
		}
	}
}

// The remote's main moved during the turn: the stop is raised, and the same
// moved head does not raise it a second time.
func TestFocusDefaultBranchMovedIsAStop(t *testing.T) {
	d, store, id, repo, _ := factsDriver(t)
	ctx := context.Background()
	d.irreversibleGuard(ctx, id, repo)
	gitRun(t, repo, "commit", "-q", "--allow-empty", "-m", "second")
	gitRun(t, repo, "push", "-q", "origin", "main")
	d.irreversibleAfterTurn(id, []ToolCallRecord{bashCall("git push origin HEAD", "done", false)})
	p := pipelineOf(t, store, id)
	if !p.GoalHeld() || p.Critical.Kind != focuspipeline.CriticalIrreversible || p.Critical.Reason != focuspipeline.IrreversibleRan {
		t.Fatalf("critical = %+v", p.Critical)
	}
	if noticesNamed(p, focuspipeline.NoticeCriticalNotRaised) != 0 {
		t.Fatal("a not-raised notice next to a raised stop")
	}
	if len(p.CriticalSeen) != 1 {
		t.Fatalf("seen = %v", p.CriticalSeen)
	}

	// The person answers "go on"; the same event read again raises nothing.
	if _, ok := d.releaseCritical(id, focuspipeline.CriticalRetry); !ok {
		t.Fatal("release")
	}
	d.irreversibleAfterTurn(id, []ToolCallRecord{bashCall("git push origin HEAD", "done", false)})
	if p := pipelineOf(t, store, id); p.GoalHeld() {
		t.Fatalf("raised again for the same facts: %+v", p.Critical)
	}
}

// Facts that cannot be read fail closed: the stop is raised as before.
func TestFocusUnreadableRemoteFailsClosed(t *testing.T) {
	d, store, id, repo, _ := factsDriver(t)
	gitRun(t, repo, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "gone.git"))
	d.irreversibleGuard(context.Background(), id, repo)
	d.irreversibleAfterTurn(id, []ToolCallRecord{bashCall("git push origin main", "fatal", false)})
	p := pipelineOf(t, store, id)
	if !p.GoalHeld() || p.Critical.Reason != focuspipeline.IrreversibleRan {
		t.Fatalf("critical = %+v", p.Critical)
	}
	if noticesNamed(p, focuspipeline.NoticeCriticalNotRaised) != 0 {
		t.Fatal("a not-raised notice although nothing could be read")
	}
}

// A force push to another branch has no default-branch fact to look at: it
// stops as before.
func TestFocusForcePushStillStopsWithoutAFact(t *testing.T) {
	d, store, id, repo, _ := factsDriver(t)
	d.irreversibleGuard(context.Background(), id, repo)
	d.irreversibleAfterTurn(id, []ToolCallRecord{bashCall("git push --force origin feat/x", "ok", false)})
	if p := pipelineOf(t, store, id); !p.GoalHeld() || p.Critical.Reason != focuspipeline.IrreversibleRan {
		t.Fatalf("critical = %+v", p.Critical)
	}
}

// A refusal mark from another repository is dropped with a notice (once).
func TestFocusForeignRefusalLeavesANotice(t *testing.T) {
	d, store, id, repo, _ := factsDriver(t)
	d.irreversibleGuard(context.Background(), id, repo)
	marks := d.pushMarksDir(id)
	foreign, _ := hookTestRepo(t)
	if err := writeForeignMark(d, marks, foreign); err != nil {
		t.Fatal(err)
	}
	d.irreversibleAfterTurn(id, nil)
	p := pipelineOf(t, store, id)
	if p.GoalHeld() {
		t.Fatalf("held: %+v", p.Critical)
	}
	if n := noticesNamed(p, focuspipeline.NoticeCriticalNotRaised); n != 1 {
		t.Fatalf("notices = %d", n)
	}
}

func writeForeignMark(d *focusDriver, marks, foreign string) error {
	return focusprobe.WritePushMarksFrom(marks, focusprobe.PushOrigin{Repo: foreign, URL: filepath.Join(os.TempDir(), "elsewhere.git")},
		[]focusprobe.PushRefusal{{Kind: focuspipeline.PushDefaultBranch, Ref: "refs/heads/main"}}, nil, d.now())
}

// A push to the unmoved default branch is cleared, but it never hides a
// later push or command in the same line that no fact clears.
func TestFocusClearedPushDoesNotHideALaterOne(t *testing.T) {
	cases := []struct {
		command string
		rule    string
	}{
		{"git push origin main; git push --force origin other", "Bash(*git push*--force *)"},
		{"git push origin main && gh pr close 3", "Bash(*gh pr close*)"},
	}
	for _, tc := range cases {
		t.Run(tc.rule, func(t *testing.T) {
			d, store, id, repo, _ := factsDriver(t)
			d.irreversibleGuard(context.Background(), id, repo)
			d.irreversibleAfterTurn(id, []ToolCallRecord{bashCall(tc.command, "Everything up-to-date", false)})
			p := pipelineOf(t, store, id)
			if !p.GoalHeld() || p.Critical.Reason != focuspipeline.IrreversibleRan || p.Critical.Detail != tc.rule {
				t.Fatalf("critical = %+v", p.Critical)
			}
		})
	}
}

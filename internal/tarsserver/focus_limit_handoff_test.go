package tarsserver

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/ops"
	"github.com/devlikebear/tars/pkg/session"
)

const limitErr = "claude-code-cli request: You've hit your session limit · resets 2:40pm (UTC)"

// limitDriver is a goal driver whose turn 2 hits a subscription's usage
// limit, on engineTestConfig's engines (the task on Auto runs on claude),
// with the limit handoff turned on. The engine each turn saw is recorded.
type limitDriver struct {
	d       *focusDriver
	turns   *fakeFocusTurns
	store   *session.Store
	id      string
	mu      sync.Mutex
	engines []string
	audits  []string
}

func newLimitDriver(t *testing.T, failAt ...int) *limitDriver {
	t.Helper()
	l := &limitDriver{}
	l.d, l.turns, l.store, l.id = goalDriver(t, func(p focuspipeline.Pipeline, n int, prompt string) string {
		ref, _ := p.TurnEngine()
		l.mu.Lock()
		l.engines = append(l.engines, ref)
		l.mu.Unlock()
		return stageReply(p, n, prompt)
	}, &fakeVerifier{result: passAll})
	l.turns.fail = func(n int) error {
		for _, at := range failAt {
			if n == at {
				return errors.New(limitErr)
			}
		}
		return nil
	}
	var minutes atomic.Int64
	base := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	l.d.now = func() time.Time { return base.Add(time.Duration(minutes.Add(1)) * time.Minute) }
	l.d.engineReg = testEngineRegistry(t)
	l.d.engines = newFocusEngineSetup(engineTestConfig())
	l.d.limitCfg = focusLimitHandoff{Enabled: true}
	l.d.audit = func(e ops.AutomationAuditEntry) {
		l.mu.Lock()
		l.audits = append(l.audits, e.Result)
		l.mu.Unlock()
	}
	dir := t.TempDir()
	if err := l.store.SetWorkDirs(l.id, []string{dir}, dir); err != nil {
		t.Fatal(err)
	}
	return l
}

func (l *limitDriver) allow(t *testing.T, vendor string) {
	t.Helper()
	l.d.recordEngineConsent(context.Background(), l.id, vendor)
}

func (l *limitDriver) seen() ([]string, []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.engines...), append([]string(nil), l.audits...)
}

func countOf(list []string, s string) int {
	n := 0
	for _, x := range list {
		if x == s {
			n++
		}
	}
	return n
}

// Turned on and allowed: the limit is not waited out; the next
// subscription takes the retry and keeps the task to the end, once.
func TestFocusGoalHandsTheLimitToAnotherSubscription(t *testing.T) {
	l := newLimitDriver(t, 2)
	l.allow(t, "openai")
	startCriticalGoal(t, l.d, l.store, l.id, 0)
	waitFor(t, "the pipeline to finish", func() bool { return focuspipeline.Finished(pipelineOf(t, l.store, l.id)) })
	p := pipelineOf(t, l.store, l.id)
	engines, audits := l.seen()
	// Three turns, the one the limit refused included (it records no
	// engine): the plan on Auto, then the retry and the rest on Codex.
	if len(l.turns.seen()) != 3 || len(engines) != 2 || engines[0] != "" || engines[1] != "codex:gpt-5.5" {
		t.Fatalf("turns = %d, engines per answered turn = %q", len(l.turns.seen()), engines)
	}
	if countOf(audits, "engine_limit_handoff") != 1 || countOf(audits, "waiting") != 0 {
		t.Fatalf("audits = %q", audits)
	}
	if m := atomic.LoadInt32(&l.turns.maxSeen); m > 1 {
		t.Fatalf("%d turns ran at once", m)
	}
	if p.Engine == nil || p.Engine.Ref != "codex:gpt-5.5" || p.EngineGen() != 1 || p.GoalMode.Pushes != 0 {
		t.Fatalf("engine %+v goal %+v", p.Engine, p.GoalMode)
	}
	n := 0
	for _, sw := range p.EngineLog {
		if sw.Kind == focuspipeline.EngineSwitchLimit {
			n++
			if sw.FromRef != "claude:sonnet" || sw.ToRef != "codex:gpt-5.5" {
				t.Fatalf("switch = %+v", sw)
			}
		}
	}
	if n != 1 {
		t.Fatalf("limit switches = %d", n)
	}
	// Confirmed by the real runTurn after the new engine's first turn
	// (TestHandoffWaitsForItsBoundaryThenRunsTheNextGeneration); this
	// driver's turns are fakes, so it stays applying here.
	if p.EngineReservation == nil || p.EngineReservation.State != focuspipeline.ReservationApplying || p.EngineReservation.Reason != focuspipeline.LimitHandoffReason {
		t.Fatalf("reservation = %+v", p.EngineReservation)
	}
}

// Off, not allowed, or the budget spent: the existing wait, with why.
func TestFocusGoalLimitHandoffWaitsWhenItMayNot(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*testing.T, *limitDriver)
		note  string
	}{
		{"off", func(t *testing.T, l *limitDriver) { l.allow(t, "openai"); l.d.limitCfg.Enabled = false }, ""},
		{"not allowed", func(*testing.T, *limitDriver) {}, focuspipeline.LimitHandoffNoEngine},
		{"stuck switch used", func(t *testing.T, l *limitDriver) {
			l.allow(t, "openai")
			if _, _, err := focusStoreFor(l.store).Update(l.id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
				p.EngineSwitched = &focuspipeline.EngineSwitch{Kind: focuspipeline.EngineSwitchStuck, Stage: focuspipeline.StagePlan, At: time.Now()}
				return p, nil
			}); err != nil {
				t.Fatal(err)
			}
		}, focuspipeline.LimitHandoffUsed},
		{"engine chosen", func(t *testing.T, l *limitDriver) {
			l.allow(t, "openai")
			if _, _, err := focusStoreFor(l.store).Update(l.id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
				p.Engine = focuspipeline.NewEngineChoice("claude:opus", focuspipeline.EngineSourceTask, time.Now())
				return p, nil
			}); err != nil {
				t.Fatal(err)
			}
		}, focuspipeline.LimitHandoffPinned},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			l := newLimitDriver(t, 2)
			tc.setup(t, l)
			startCriticalGoal(t, l.d, l.store, l.id, 0)
			waitFor(t, "the wait", func() bool { return pipelineOf(t, l.store, l.id).GoalMode.ResumeAt != nil })
			waitFor(t, "the note", func() bool { return pipelineOf(t, l.store, l.id).GoalMode.LimitNote == tc.note })
			p := pipelineOf(t, l.store, l.id)
			for _, sw := range p.EngineLog {
				if sw.Kind == focuspipeline.EngineSwitchLimit {
					t.Fatalf("handed over: %+v", sw)
				}
			}
			if _, audits := l.seen(); countOf(audits, "engine_limit_handoff") != 0 {
				t.Fatalf("audits = %q", audits)
			}
		})
	}
}

// The engine it was handed to hits its limit too: never handed over again
// and never back by itself; it waits with "auto handoff already used".
func TestFocusGoalSecondLimitAfterAHandoffWaits(t *testing.T) {
	l := newLimitDriver(t, 2, 3)
	l.allow(t, "openai")
	startCriticalGoal(t, l.d, l.store, l.id, 0)
	waitFor(t, "the second wait", func() bool {
		p := pipelineOf(t, l.store, l.id)
		return p.GoalMode.LimitNote == focuspipeline.LimitHandoffUsed && p.GoalMode.ResumeAt != nil
	})
	p := pipelineOf(t, l.store, l.id)
	if p.Engine == nil || p.Engine.Ref != "codex:gpt-5.5" || p.EngineGen() != 1 {
		t.Fatalf("engine = %+v", p.Engine)
	}
	if _, audits := l.seen(); countOf(audits, "engine_limit_handoff") != 1 {
		t.Fatalf("audits = %q", audits)
	}
	// After the reset the retry goes to the same (handed-to) engine.
	waitFor(t, "the pipeline to finish", func() bool { return focuspipeline.Finished(pipelineOf(t, l.store, l.id)) })
	engines, _ := l.seen()
	if last := engines[len(engines)-1]; last != "codex:gpt-5.5" {
		t.Fatalf("engines = %q", engines)
	}
}

func TestEngineConsentStore(t *testing.T) {
	ws := t.TempDir()
	c := newFocusEngineConsent(ws)
	if c.Allowed("/repo", "openai") {
		t.Fatal("allowed before consent")
	}
	if err := c.Allow("/repo", "openai"); err != nil {
		t.Fatal(err)
	}
	if err := c.Allow("/repo", "openai"); err != nil {
		t.Fatal(err)
	}
	if !c.Allowed("/repo", "openai") || c.Allowed("/other", "openai") || c.Allowed("/repo", "google") {
		t.Fatal("consent is per repository and company")
	}
	// An unreadable file allows nothing and is never overwritten.
	path := filepath.Join(ws, "_shared", "focus", focusEngineConsentFile)
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if c.Allowed("/repo", "openai") || c.Allow("/repo", "google") == nil {
		t.Fatal("broken file")
	}
	if raw, _ := os.ReadFile(path); string(raw) != "{broken" {
		t.Fatal("overwritten")
	}
	var none *focusEngineConsent
	if none.Allowed("/repo", "openai") || none.Allow("/repo", "openai") != nil || newFocusEngineConsent("") != nil {
		t.Fatal("nil store")
	}
}

func TestLastTurnLeftToolUnconfirmed(t *testing.T) {
	store := session.NewStore(t.TempDir())
	sess, _ := store.Create("x")
	path := store.TranscriptPath(sess.ID)
	write := func(msgs ...session.Message) {
		for _, m := range msgs {
			if err := session.AppendMessage(path, m); err != nil {
				t.Fatal(err)
			}
		}
	}
	if lastTurnLeftToolUnconfirmed(path) {
		t.Fatal("empty transcript")
	}
	write(session.Message{Role: "user", Content: "go"}, session.Message{Role: "tool", Content: providerToolInterruptedResult})
	if !lastTurnLeftToolUnconfirmed(path) {
		t.Fatal("the cut tool call")
	}
	write(session.Message{Role: "user", Content: "again"}, session.Message{Role: "tool", Content: "ok"})
	if lastTurnLeftToolUnconfirmed(path) {
		t.Fatal("an earlier turn's")
	}
}

package focuspipeline

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func planAttempt(id, worker string) Attempt {
	return Attempt{ID: id, TurnID: "turn-" + id, Worker: worker, Stage: StagePlan, Iteration: 1}
}

// A bot's turn starts as an attempt and its result is recorded only by
// that attempt, for the stage and round it started in: the cards it adds
// name the bot, and the attempt ends.
func TestABotTurnsResultIsRecordedOnlyByItsAttempt(t *testing.T) {
	p := teamPipeline(t, map[StageID]string{StagePlan: "planner"})
	started, err := StartAttempt(p, planAttempt("a1", "planner"), wt0)
	if err != nil || started.Attempt == nil || started.Attempt.ID != "a1" || started.Attempt.StartedAt.IsZero() {
		t.Fatalf("start = %+v, %v", started.Attempt, err)
	}
	if len(started.TurnLog) != 1 || started.TurnLog[0] != (TurnLogEntry{TurnID: "turn-a1", Bot: "planner", Stage: StagePlan, Iteration: 1, At: wt0.UTC()}) {
		t.Fatalf("turn log = %+v", started.TurnLog)
	}
	done := Event{Kind: EventTurnCompleted, Turn: 1, Blocks: Blocks{Plan: testPlan()}}
	for name, id := range map[string]string{"another attempt": "a0", "no attempt": ""} {
		if _, _, err := ApplyBotTurn(started, id, done, wt0); !errors.Is(err, ErrStaleAttempt) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	got, _, err := ApplyBotTurn(started, "a1", done, wt0)
	if err != nil || got.Attempt != nil || got.OpenGate != GatePlan {
		t.Fatalf("result = %v, attempt %+v, gate %q", err, got.Attempt, got.OpenGate)
	}
	added := got.Cards[len(started.Cards):]
	if len(added) == 0 {
		t.Fatal("the turn added no card")
	}
	for _, c := range added {
		if c.Bot != "planner" {
			t.Fatalf("card %s has bot %q", c.ID, c.Bot)
		}
	}
	// The same reply again records nothing: its attempt has ended.
	if _, _, err := ApplyBotTurn(got, "a1", done, wt0); !errors.Is(err, ErrStaleAttempt) {
		t.Fatalf("a repeated result: %v", err)
	}
	// A result for a stage or round that moved on records nothing.
	moved := started.clone()
	moved.stageRef(StagePlan).Iteration = 2
	if _, _, err := ApplyBotTurn(moved, "a1", done, wt0); !errors.Is(err, ErrStaleAttempt) {
		t.Fatalf("a moved round: %v", err)
	}
}

// An attempt starts only in a bot pipeline, for one of its bots, in the
// current stage and round; the log keeps the newest MaxTurnLog turns.
func TestStartAttemptRules(t *testing.T) {
	p := teamPipeline(t, map[StageID]string{StagePlan: "planner"})
	for name, c := range map[string]struct {
		p    Pipeline
		a    Attempt
		want error
	}{
		"a plain pipeline": {New("s1", "goal", wt0), planAttempt("a1", "planner"), ErrNotABotTurn},
		"a bot it lacks":   {p, planAttempt("a1", "stranger"), ErrNotABotTurn},
		"no id":            {p, planAttempt("", "planner"), ErrNotABotTurn},
		"another stage":    {p, Attempt{ID: "a1", Worker: "maker", Stage: StageBuild, Iteration: 1}, ErrStaleAttempt},
		"another round":    {p, Attempt{ID: "a1", Worker: "planner", Stage: StagePlan, Iteration: 2}, ErrStaleAttempt},
	} {
		if got, err := StartAttempt(c.p, c.a, wt0); !errors.Is(err, c.want) || got.Attempt != nil {
			t.Fatalf("%s: %v %+v", name, err, got.Attempt)
		}
	}
	for i := range MaxTurnLog + 5 {
		var err error
		if p, err = StartAttempt(p, planAttempt(fmt.Sprint(i), "planner"), wt0); err != nil {
			t.Fatal(err)
		}
	}
	if len(p.TurnLog) != MaxTurnLog || p.TurnLog[0].TurnID != "turn-5" || p.TurnLog[MaxTurnLog-1].TurnID != fmt.Sprintf("turn-%d", MaxTurnLog+4) {
		t.Fatalf("turn log %d, first %s", len(p.TurnLog), p.TurnLog[0].TurnID)
	}
	// Without a turn id it starts, but logs nothing.
	q, err := StartAttempt(teamPipeline(t, map[StageID]string{StagePlan: "planner"}), Attempt{ID: "x", Worker: "planner", Stage: StagePlan, Iteration: 1}, wt0)
	if err != nil || len(q.TurnLog) != 0 {
		t.Fatalf("no turn id: %v %+v", err, q.TurnLog)
	}
}

// A restart that finds a started attempt raises the interrupted gate with
// it, and the retry warns that the earlier attempt may have changed files;
// one owed but never started, a failed turn and a stop do not.
func TestAStartedAttemptCutOffWarnsOnRetry(t *testing.T) {
	p := teamPipeline(t, map[StageID]string{StagePlan: "planner"})
	p.PendingTurn, p.Worker = "plan it", "planner"
	started, err := StartAttempt(p, planAttempt("a1", "planner"), wt0)
	if err != nil {
		t.Fatal(err)
	}
	cut, ok := Interrupt(started, wt0)
	var fact BlockedFact
	_ = json.Unmarshal(cut.Cards[len(cut.Cards)-1].Payload, &fact)
	if !ok || fact.Attempt != "a1" || cut.Attempt != nil {
		t.Fatalf("interrupt: %+v, attempt %+v", fact, cut.Attempt)
	}
	_, act, err := Apply(cut, Event{Kind: EventGate, Gate: GateBlocked, Action: GateRetry}, wt0)
	if err != nil || act.Kind != ActionSendTurn || act.Prompt != AttemptRetryNote+"\n\nplan it" || act.Worker != "planner" {
		t.Fatalf("retry = %+v %v", act, err)
	}

	// Owed but never started: no warning.
	owed, _ := Interrupt(p, wt0)
	_, act, _ = Apply(owed, Event{Kind: EventGate, Gate: GateBlocked, Action: GateRetry}, wt0)
	if strings.Contains(act.Prompt, AttemptRetryNote) || act.Prompt != "plan it" {
		t.Fatalf("an attempt never started: %q", act.Prompt)
	}
	// A failed turn ends its attempt without the warning.
	failed, _ := FailTurn(started, "boom", wt0)
	_, act, _ = Apply(failed, Event{Kind: EventGate, Gate: GateBlocked, Action: GateRetry}, wt0)
	if failed.Attempt != nil || strings.Contains(act.Prompt, AttemptRetryNote) {
		t.Fatalf("failed: attempt %+v, prompt %q", failed.Attempt, act.Prompt)
	}
	// A stop ends it: no result of it is recorded afterwards.
	stopped, _, err := Apply(started, Event{Kind: EventStop}, wt0)
	if err != nil || stopped.Attempt != nil {
		t.Fatalf("stop: %v %+v", err, stopped.Attempt)
	}
}

// A pipeline's attempt, turn log and card bots make it a bot pipeline's
// file: a plain pipeline can never carry them.
func TestAttemptDataIsBotData(t *testing.T) {
	for name, set := range map[string]func(*Pipeline){
		"an attempt": func(p *Pipeline) { p.Attempt = &Attempt{ID: "a"} },
		"a turn log": func(p *Pipeline) { p.TurnLog = []TurnLogEntry{{TurnID: "t"}} },
		"a card bot": func(p *Pipeline) { p.Cards = append(p.Cards, Card{ID: "c", Bot: "maker"}) },
	} {
		p := New("s1", "goal", wt0)
		set(&p)
		if !p.hasBots() {
			t.Fatalf("%s: not bot data", name)
		}
	}
}

// Two attempts started from the same pipeline never share its log.
func TestAttemptsFromOnePipelineKeepTheirOwnLogs(t *testing.T) {
	p := teamPipeline(t, map[StageID]string{StagePlan: "planner"})
	for i := range 3 {
		p, _ = StartAttempt(p, planAttempt(fmt.Sprint(i), "planner"), wt0)
	}
	b, _ := StartAttempt(p, planAttempt("b", "planner"), wt0)
	c, _ := StartAttempt(p, planAttempt("c", "planner"), wt0)
	if last := b.TurnLog[len(b.TurnLog)-1].TurnID; last != "turn-b" || c.TurnLog[len(c.TurnLog)-1].TurnID != "turn-c" || len(p.TurnLog) != 3 {
		t.Fatalf("b's last %s, c's last %s, base %d", last, c.TurnLog[len(c.TurnLog)-1].TurnID, len(p.TurnLog))
	}
}

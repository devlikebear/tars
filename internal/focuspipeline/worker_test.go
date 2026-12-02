package focuspipeline

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/bots"
)

var wt0 = time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)

// devWith is the development template with bots named on some stages.
func devWith(named map[StageID]string) Template {
	tpl := DevTemplate()
	for i, s := range tpl.Stages {
		tpl.Stages[i].Bot = named[s.ID]
	}
	return tpl
}

// teamPipeline is a development pipeline with its defaults and copies.
func teamPipeline(t *testing.T, named map[StageID]string) Pipeline {
	t.Helper()
	p, err := WithDefaultBots(NewFromTemplate("s1", "goal", devWith(named), wt0))
	if err != nil {
		t.Fatal(err)
	}
	var records []bots.Record
	for _, id := range p.BotIDs() {
		records = append(records, botRecord(id))
	}
	if p, err = WithBots(p, records); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDefaultBotsFillEveryUnnamedStage(t *testing.T) {
	p, err := WithDefaultBots(NewFromTemplate("s1", "goal", devWith(map[StageID]string{StagePlan: "planner"}), wt0))
	if err != nil {
		t.Fatal(err)
	}
	want := map[StageID]struct {
		bot       string
		byDefault bool
	}{
		StagePlan: {"planner", false}, StageBuild: {"maker", true}, StageReview: {"reviewer", true},
		StagePR: {"maker", true}, StagePRReview: {"reviewer", true}, StageMerge: {"maker", true},
	}
	for _, s := range p.Stages {
		if w := want[s.ID]; s.Bot != w.bot || s.BotDefault != w.byDefault {
			t.Errorf("%s = %q default %v, want %+v", s.ID, s.Bot, s.BotDefault, w)
		}
	}
	if got := p.BotIDs(); fmt.Sprint(got) != "[planner maker reviewer]" {
		t.Fatalf("bot ids = %v", got)
	}

	// A pipeline that names no bot is left exactly as it is.
	plain := NewFromTemplate("s1", "goal", DevTemplate(), wt0)
	if got, err := WithDefaultBots(plain); err != nil || got.hasBots() || fmt.Sprint(got) != fmt.Sprint(plain) {
		t.Fatalf("plain = %+v, %v", got, err)
	}
	// The template is never changed.
	tpl := devWith(map[StageID]string{StagePlan: "planner"})
	_, _ = WithDefaultBots(NewFromTemplate("s1", "goal", tpl, wt0))
	if tpl.Stages[1].Bot != "" {
		t.Fatal("the template was changed")
	}
}

func TestDefaultBotsNeverMakeABuiltinReviewItsOwnWork(t *testing.T) {
	for name, named := range map[string]map[StageID]string{
		"reviewer builds, review gets the reviewer": {StageBuild: "reviewer"},
		"maker reviews, build gets the maker":       {StageReview: "maker"},
		"maker on PR review, PR gets the maker":     {StagePRReview: "maker"},
	} {
		if _, err := WithDefaultBots(NewFromTemplate("s1", "goal", devWith(named), wt0)); !errors.Is(err, ErrDefaultConflict) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// No build stage: the maker comes in by default only on the PR stage.
	noBuild := Template{ID: "t", Stages: []TemplateStage{
		{ID: StagePlan, Bot: "planner"}, {ID: StageReview, Bot: "maker"}, {ID: StagePR},
	}}
	if _, err := WithDefaultBots(NewFromTemplate("s1", "goal", noBuild, wt0)); !errors.Is(err, ErrDefaultConflict) {
		t.Errorf("the maker by default on PR only: %v", err)
	}
	// A person may choose it for every such stage themselves.
	chosen := map[StageID]string{StageBuild: "maker", StageReview: "maker", StagePR: "maker", StagePRReview: "maker", StageMerge: "maker"}
	if _, err := WithDefaultBots(NewFromTemplate("s1", "goal", devWith(chosen), wt0)); err != nil {
		t.Fatalf("a person's own choice: %v", err)
	}
}

func TestBotLimits(t *testing.T) {
	stages := func(named, defaults int) Pipeline {
		p := New("s1", "goal", wt0)
		p.Stages = nil
		kinds := []StageID{StagePlan, StageBuild, StageReview}
		for i := range named {
			p.Stages = append(p.Stages, Stage{ID: StageID(fmt.Sprintf("n%d", i)), Kind: StageBuild, Bot: fmt.Sprintf("b%d", i)})
		}
		for i := range defaults {
			k := kinds[i]
			p.Stages = append(p.Stages, Stage{ID: StageID(fmt.Sprintf("d%d", i)), Kind: k, Bot: DefaultBotFor(k), BotDefault: true})
		}
		var records []bots.Record
		for _, id := range p.BotIDs() {
			records = append(records, botRecord(id))
		}
		p.botSnapshot = &botSnapshot{Records: records}
		p.Bots = publicBots(records)
		return p
	}
	if err := stages(MaxNamedBots, 3).checkBots(); err != nil {
		t.Fatalf("six named and three built-ins: %v", err)
	}
	if err := stages(MaxNamedBots+1, 0).checkBots(); !errors.Is(err, ErrBotData) {
		t.Fatalf("seven named: %v", err)
	}
}

func TestCheckBotsWantsABotOnEveryStage(t *testing.T) {
	good := teamPipeline(t, map[StageID]string{StagePlan: "planner"})
	if err := good.checkBots(); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Pipeline){
		"a stage without a bot": func(p *Pipeline) { p.Stages[1].Bot, p.Stages[1].BotDefault = "", false },
		// The last stage: changing it keeps the order bots are first named in.
		"a default that is not its kind's": func(p *Pipeline) { p.Stages[len(p.Stages)-1].Bot = "reviewer" },
		"a default with no bot":            func(p *Pipeline) { p.Stages[1].Bot = "" },
	} {
		p := good.clone()
		change(&p)
		if err := p.checkBots(); !errors.Is(err, ErrBotData) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Telling a default from a person's choice of the same bot is part of
	// the data: changing it is a change to the pipeline's bots.
	changed := good.clone()
	changed.Stages[1].BotDefault = false
	if sameBots(good, changed) {
		t.Fatal("sameBots missed a changed default")
	}
	if !sameBots(good, good.clone()) {
		t.Fatal("sameBots differs on a copy")
	}
	// A default without its bot still says the pipeline has bots.
	marked := New("s1", "goal", wt0)
	marked.Stages[0].BotDefault = true
	if !marked.hasBots() {
		t.Fatal("a default alone is not a bot pipeline")
	}
}

func TestWorkerFor(t *testing.T) {
	named := map[StageID]string{StagePlan: "planner", StageBuild: "coder", StageReview: "critic", StagePR: "opener", StagePRReview: "checker2", StageMerge: "merger"}
	p := teamPipeline(t, named)
	at := func(stage StageID, edit func(*Pipeline)) string {
		q := p.clone()
		q.Current = stage
		if edit != nil {
			edit(&q)
		}
		return WorkerFor(q)
	}
	for _, row := range []struct {
		name  string
		stage StageID
		edit  func(*Pipeline)
		want  string
	}{
		{"plan", StagePlan, nil, "planner"},
		{"build", StageBuild, nil, "coder"},
		{"review", StageReview, nil, "critic"},
		{"review's fixes go to the builder", StageReview, func(q *Pipeline) { q.Review.Fixing = true }, "coder"},
		{"PR", StagePR, nil, "opener"},
		{"PR review", StagePRReview, nil, "checker2"},
		{"PR review's fixes go to the builder", StagePRReview, func(q *Pipeline) { q.PRWait = PRWaitFix }, "coder"},
		{"merge", StageMerge, nil, "merger"},
		{"a skipped build: the reviewer fixes", StageReview, func(q *Pipeline) {
			q.Review.Fixing = true
			q.setStatus(StageBuild, StatusSkipped)
		}, "critic"},
	} {
		if got := at(row.stage, row.edit); got != row.want {
			t.Errorf("%s = %q, want %q", row.name, got, row.want)
		}
	}
	// Two build stages: the latest one not skipped built the work.
	two := Template{ID: "two", Stages: []TemplateStage{
		{ID: StagePlan, Bot: "planner"}, {ID: "first", Kind: StageBuild, Bot: "a"},
		{ID: "second", Kind: StageBuild, Bot: "b"}, {ID: "check", Kind: StageReview, Bot: "critic"},
	}}
	q, _ := WithDefaultBots(NewFromTemplate("s1", "goal", two, wt0))
	q.Current, q.Review.Fixing = "check", true
	if got := WorkerFor(q); got != "b" {
		t.Fatalf("latest build = %q", got)
	}
	q.setStatus("second", StatusSkipped)
	if got := WorkerFor(q); got != "a" {
		t.Fatalf("latest not skipped = %q", got)
	}
	// A pipeline without bots has no workers.
	if got := WorkerFor(New("s1", "goal", wt0)); got != "" {
		t.Fatalf("plain = %q", got)
	}
}

// Every way a turn becomes owed saves its worker, and a blocked gate keeps
// it for the retry, whatever changed meanwhile. A pipeline without bots
// saves none.
func TestTheWorkerIsSavedWhenATurnBecomesOwed(t *testing.T) {
	p := teamPipeline(t, map[StageID]string{StagePlan: "planner", StageBuild: "coder"})
	p = owe(p, Action{Kind: ActionSendTurn, Prompt: "plan it"})
	if p.Worker != "planner" || p.PendingTurn != "plan it" {
		t.Fatalf("owed in plan: %q %q", p.Worker, p.PendingTurn)
	}

	// Cut off, then retried: the same bot, even when the pipeline moved
	// on meanwhile.
	moved := p.clone()
	moved.Current = StageBuild
	moved.setStatus(StageBuild, StatusActive)
	blocked, ok := FailTurn(moved, "boom", wt0)
	if !ok {
		t.Fatal("not blocked")
	}
	fact := lastBlockedFact(t, blocked)
	if fact.Worker != "planner" {
		t.Fatalf("blocked fact worker = %q", fact.Worker)
	}
	blocked.Current = StageBuild // what the worker would now be worked out as
	retried, act, err := Apply(blocked, Event{Kind: EventGate, Gate: GateBlocked, Action: GateRetry}, wt0)
	if err != nil {
		t.Fatal(err)
	}
	if act.Kind != ActionSendTurn || act.Prompt != "plan it" || retried.Worker != "planner" {
		t.Fatalf("retry: %+v, worker %q", act, retried.Worker)
	}

	interrupted, ok := Interrupt(owe(p, Action{Kind: ActionSendTurn, Prompt: "again"}), wt0)
	if !ok || lastBlockedFact(t, interrupted).Worker != "planner" {
		t.Fatalf("interrupted: %v", ok)
	}

	// Goal mode's nudge.
	nudged := p.clone()
	nudged.PendingTurn, nudged.Worker = "", ""
	nudged.GoalMode = &GoalMode{Enabled: true, MaxPushes: 5}
	nudged = GoalApplied(nudged, GoalStep{Kind: GoalNudge, Prompt: "keep going"}, wt0)
	if nudged.Worker != "planner" {
		t.Fatalf("goal nudge worker = %q", nudged.Worker)
	}

	plain := owe(New("s1", "goal", wt0), Action{Kind: ActionSendTurn, Prompt: "x"})
	if plain.Worker != "" {
		t.Fatalf("a plain pipeline got a worker %q", plain.Worker)
	}
	if b, _ := FailTurn(plain, "boom", wt0); lastBlockedFact(t, b).Worker != "" {
		t.Fatal("a plain pipeline's blocked fact got a worker")
	}
}

func lastBlockedFact(t *testing.T, p Pipeline) BlockedFact {
	t.Helper()
	for i := len(p.Cards) - 1; i >= 0; i-- {
		var fact BlockedFact
		if json.Unmarshal(p.Cards[i].Payload, &fact) == nil && fact.Reason != "" {
			return fact
		}
	}
	t.Fatal("no blocked fact")
	return BlockedFact{}
}

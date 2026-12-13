package devmemory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	fp "github.com/devlikebear/tars/internal/focuspipeline"
)

var it0 = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

// approvedTask is a pipeline whose plan (written by the model: it keeps
// the API) was approved by a person, with the note given, then stopped.
func approvedTask(t *testing.T, id, note string, by string) fp.Pipeline {
	t.Helper()
	p := fp.New(id, "Refactor the TARS server", it0)
	plan := &fp.Plan{
		Goal:   "Split run management out of the server",
		Tasks:  []fp.PlanTask{{Title: "Move run management into its own package and keep the external API", Done: "builds"}},
		Verify: []string{"make test"},
	}
	p, _, err := fp.Apply(p, fp.Event{Kind: fp.EventTurnCompleted, Turn: 1, Blocks: fp.Blocks{Plan: plan}}, it0)
	if err != nil {
		t.Fatal(err)
	}
	p, _, err = fp.Apply(p, fp.Event{Kind: fp.EventGate, Gate: fp.GatePlan, Action: fp.GateApprove, Note: note, By: by}, it0.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	p, _, err = fp.Apply(p, fp.Event{Kind: fp.EventStop}, it0.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func factsByKind(facts []InternalFact) map[string][]InternalFact {
	out := map[string][]InternalFact{}
	for _, f := range facts {
		out[f.Fact] = append(out[f.Fact], f)
	}
	return out
}

func TestPipelineFactsWaitForTheEnd(t *testing.T) {
	p := fp.New("s1", "goal", it0)
	if _, ok := PipelineFacts(p); ok {
		t.Fatal("a running pipeline has no facts yet")
	}
}

func TestPipelineFactsTellThePersonFromTheModel(t *testing.T) {
	p := approvedTask(t, "s1", "Keep the API so the existing mobile app still works", fp.AnswerDesk)
	facts, ok := PipelineFacts(p)
	if !ok {
		t.Fatal("a stopped pipeline has ended")
	}
	by := factsByKind(facts)
	notes := by[FactApprovalNote]
	if len(notes) != 1 || notes[0].Origin != OriginPerson || notes[0].Quote != "Keep the API so the existing mobile app still works" ||
		notes[0].Context != fp.GatePlan || notes[0].By != fp.AnswerDesk || notes[0].Ref == "" {
		t.Fatalf("approval note = %+v", notes)
	}
	plan := by[FactPlan]
	if len(plan) != 2 || plan[0].Origin != OriginModel || plan[0].By != fp.AnswerDesk {
		t.Fatalf("plan facts = %+v", plan)
	}
	if !strings.Contains(plan[1].Text, "keep the external API") {
		t.Fatalf("plan task = %+v", plan[1])
	}

	// Goal mode's approval: the plan is there, approved by nobody.
	goal := approvedTask(t, "s2", "", fp.AnswerGoal)
	gf, _ := PipelineFacts(goal)
	gby := factsByKind(gf)
	if len(gby[FactApprovalNote]) != 0 || len(gby[FactPlan]) != 2 || gby[FactPlan][0].By != fp.AnswerGoal {
		t.Fatalf("goal facts = %+v", gf)
	}
}

func TestPipelineFactsReadFindingsAnswersAndCardNotes(t *testing.T) {
	p := approvedTask(t, "s1", "", fp.AnswerDesk)
	finding, _ := json.Marshal(fp.Finding{ID: "f1", Title: "The retry loop never backs off", Source: fp.FindingSourceDeveloper, File: "a.go", Line: 3})
	agentFinding, _ := json.Marshal(fp.Finding{ID: "f2", Title: "Rename a variable"})
	decided := it0.Add(3 * time.Minute)
	reversed := it0.Add(4 * time.Minute)
	p.Cards = append(p.Cards,
		fp.Card{ID: "dev", Kind: fp.CardFinding, Stage: fp.StageReview, Title: "The retry loop never backs off", Payload: finding, State: fp.CardDecided, Decision: "fix", DecidedBy: fp.AnswerDesk, DecidedAt: &decided},
		fp.Card{ID: "agent", Kind: fp.CardFinding, Stage: fp.StageReview, Title: "Rename a variable", Payload: agentFinding, State: fp.CardDecided, Decision: "dismiss", DecidedBy: fp.AnswerDesk, DecidedAt: &decided},
		fp.Card{ID: "q1", Kind: fp.CardDecision, Stage: fp.StagePlan, Title: "Which database should the cache use?", State: fp.CardDecided, Decision: "SQLite", DecidedBy: fp.AnswerPhone, DecidedAt: &decided},
		fp.Card{ID: "q2", Kind: fp.CardDecision, Stage: fp.StagePlan, Title: "Which port?", State: fp.CardDecided, Decision: fp.DecisionYouDecide, DecidedBy: fp.AnswerDesk, DecidedAt: &decided},
		fp.Card{ID: "q3", Kind: fp.CardDecision, Stage: fp.StagePlan, Title: "Which logger?", State: fp.CardDecided, Decision: "zerolog", DecidedBy: fp.AnswerGoal, DecidedAt: &decided},
		fp.Card{ID: "q4", Kind: fp.CardDecision, Stage: fp.StagePlan, Title: "Which queue?", State: fp.CardDecided, Decision: "NATS", DecidedBy: fp.AnswerDesk, DecidedAt: &decided, ReversedBy: fp.AnswerDesk, ReversedAt: &reversed},
	)
	p.Said = append(p.Said,
		fp.SaidNote{Kind: fp.SaidInstruct, Stage: fp.StageReview, CardID: "agent", Note: "Dismissed because the name matches the protocol spec", By: fp.AnswerDesk, At: decided},
		fp.SaidNote{Kind: fp.SaidInstruct, Stage: fp.StageBuild, Note: "Also run it on Windows", By: fp.AnswerPhone, At: decided},
	)
	facts, _ := PipelineFacts(p)
	by := factsByKind(facts)
	if f := by[FactDeveloperFinding]; len(f) != 1 || f[0].Quote != "The retry loop never backs off" || f[0].Origin != OriginPerson || f[0].Kind != "pitfall" {
		t.Fatalf("developer findings = %+v", f)
	}
	if a := by[FactAnswer]; len(a) != 1 || a[0].Quote != "SQLite" || a[0].Context != "Which database should the cache use?" || a[0].Origin != OriginPerson {
		t.Fatalf("answers = %+v", a)
	}
	if r := by[FactReviewReason]; len(r) != 1 || r[0].Quote != "Dismissed because the name matches the protocol spec" || r[0].Context != "Rename a variable" {
		t.Fatalf("review reasons = %+v", r)
	}
	if i := by[FactInstruction]; len(i) != 1 || i[0].Quote != "Also run it on Windows" {
		t.Fatalf("instructions = %+v", i)
	}
}

func repoRoot(f fixture) string { return filepath.Join(f.root, "repos", "tars") }

func record(t *testing.T, f fixture, p fp.Pipeline, now time.Time) RecordResult {
	t.Helper()
	facts, ok := PipelineFacts(p)
	if !ok {
		t.Fatal("pipeline has not ended")
	}
	res, err := RecordPipeline(f.workspace, repoRoot(f), TaskInfo{SessionID: p.SessionID, Title: "TARS server refactor"}, facts, 0, now)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func memoriesOf(t *testing.T, f fixture) []Memory {
	t.Helper()
	m, err := LoadMemory(f.workspace, RepoKey(repoRoot(f)))
	if err != nil {
		t.Fatal(err)
	}
	return m.Memories
}

func memoryWithText(ms []Memory, sub string) (Memory, bool) {
	for _, m := range ms {
		if strings.Contains(m.Text, sub) {
			return m, true
		}
	}
	return Memory{}, false
}

func TestAPersonsWordsAreConfirmedOnceThePlanStaysACandidate(t *testing.T) {
	f := newFixture(t)
	p := approvedTask(t, "s1", "Keep the API so the existing mobile app still works", fp.AnswerDesk)
	res := record(t, f, p, it0.Add(time.Hour))
	if res.Added == 0 {
		t.Fatalf("result = %+v", res)
	}
	ms := memoriesOf(t, f)
	note, ok := memoryWithText(ms, "mobile app")
	if !ok || note.State != StateConfirmed || note.TextOrigin != OriginPerson || note.TextTool != ToolTARS || len(note.Sources) != 1 {
		t.Fatalf("person memory = %+v", note)
	}
	src := note.Sources[0]
	if src.Origin != OriginPerson || src.Fact != FactApprovalNote || src.SessionID != "s1" || src.Task != "TARS server refactor" || src.Version == "" || src.Ref == "" {
		t.Fatalf("source = %+v", src)
	}
	plan, ok := memoryWithText(ms, "keep the external API")
	if !ok || plan.State != StateCandidate || plan.TextOrigin != OriginModel {
		t.Fatalf("plan memory = %+v", plan)
	}

	// Recording the same pipeline again adds nothing.
	if again := record(t, f, p, it0.Add(2*time.Hour)); again.Added != 0 || again.Removed != 0 {
		t.Fatalf("again = %+v", again)
	}
	if len(memoriesOf(t, f)) != len(ms) {
		t.Fatal("recording again changed the memories")
	}
}

func TestThePlanNeedsTwoDistinctTasks(t *testing.T) {
	f := newFixture(t)
	record(t, f, approvedTask(t, "s1", "", fp.AnswerDesk), it0)
	// The same task again (a rerun, another engine) is the same session.
	record(t, f, approvedTask(t, "s1", "", fp.AnswerDesk), it0)
	plan, _ := memoryWithText(memoriesOf(t, f), "keep the external API")
	if plan.State != StateCandidate {
		t.Fatalf("one task confirmed the plan: %+v", plan)
	}
	record(t, f, approvedTask(t, "s2", "", fp.AnswerDesk), it0)
	plan, _ = memoryWithText(memoriesOf(t, f), "keep the external API")
	if plan.State != StateConfirmed || DistinctSessions(plan.Sources) != 2 {
		t.Fatalf("two tasks: %+v", plan)
	}
}

func TestACorrectedOrDeletedSourceIsCheckedAgain(t *testing.T) {
	f := newFixture(t)
	p := approvedTask(t, "s1", "Keep the API so the existing mobile app still works", fp.AnswerDesk)
	record(t, f, p, it0)

	// The note is gone from the task (corrected): its memory goes.
	p.Said = nil
	res := record(t, f, p, it0)
	if res.Removed == 0 {
		t.Fatalf("result = %+v", res)
	}
	if _, ok := memoryWithText(memoriesOf(t, f), "mobile app"); ok {
		t.Fatal("a memory without its source stayed")
	}
	if _, ok := memoryWithText(memoriesOf(t, f), "keep the external API"); !ok {
		t.Fatal("the plan's memory went with the note")
	}

	// The task is deleted: everything it gave goes.
	n, err := DropPipeline(f.workspace, "s1")
	if err != nil || n == 0 {
		t.Fatalf("drop = %d %v", n, err)
	}
	if ms := memoriesOf(t, f); len(ms) != 0 {
		t.Fatalf("left = %+v", ms)
	}
}

func TestADroppedPlanSourceUnconfirmsThePlan(t *testing.T) {
	f := newFixture(t)
	record(t, f, approvedTask(t, "s1", "", fp.AnswerDesk), it0)
	record(t, f, approvedTask(t, "s2", "", fp.AnswerDesk), it0)
	if _, err := DropPipeline(f.workspace, "s2"); err != nil {
		t.Fatal(err)
	}
	plan, ok := memoryWithText(memoriesOf(t, f), "keep the external API")
	if !ok || plan.State != StateCandidate || !plan.ConfirmedAt.IsZero() {
		t.Fatalf("plan = %+v", plan)
	}
}

func TestForgottenInternalFactsAreNeverRecorded(t *testing.T) {
	f := newFixture(t)
	p := approvedTask(t, "s1", "Keep the API so the existing mobile app still works", fp.AnswerDesk)
	record(t, f, p, it0)
	note, _ := memoryWithText(memoriesOf(t, f), "mobile app")
	if _, err := ForgetIn(f.workspace, RepoKey(repoRoot(f)), note.ID); err != nil {
		t.Fatal(err)
	}
	record(t, f, p, it0)
	if _, ok := memoryWithText(memoriesOf(t, f), "mobile app"); ok {
		t.Fatal("a forgotten fact came back")
	}
}

func TestAnotherRepositorysTaskOfTheSameNameStaysApart(t *testing.T) {
	f := newFixture(t)
	p := approvedTask(t, "s1", "Keep the API so the existing mobile app still works", fp.AnswerDesk)
	record(t, f, p, it0)
	other := filepath.Join(f.root, "repos", "archive", "tars")
	facts, _ := PipelineFacts(approvedTask(t, "s9", "Drop the API, nobody uses it", fp.AnswerDesk))
	if _, err := RecordPipeline(f.workspace, other, TaskInfo{SessionID: "s9", Title: "TARS server refactor"}, facts, 0, it0); err != nil {
		t.Fatal(err)
	}
	if _, ok := memoryWithText(memoriesOf(t, f), "Drop the API"); ok {
		t.Fatal("another repository's fact landed here")
	}
	o, _ := LoadMemory(f.workspace, RepoKey(other))
	if _, ok := memoryWithText(o.Memories, "mobile app"); ok {
		t.Fatal("this repository's fact landed in the other")
	}
}

func TestInternalMemoriesNeverGoToAModel(t *testing.T) {
	f := newFixture(t)
	record(t, f, approvedTask(t, "s1", "Keep the API so the existing mobile app still works", fp.AnswerDesk), it0)
	record(t, f, approvedTask(t, "s2", "", fp.AnswerDesk), it0)
	ms := memoriesOf(t, f)
	// Matching offers only memories whose text came from the note's tool.
	if c := MatchCandidates(ms, "decision", ToolClaudeCode); len(c) != 0 {
		t.Fatalf("match candidates = %+v", c)
	}
	// The first turn gets the person's words, never the model's plan text
	// (its vendor is not recorded).
	sel := SelectMemory("tars", RepoKey(repoRoot(f)), MemoryFile{Memories: ms}, MemoryFile{})
	if !strings.Contains(sel.Block, "mobile app") || strings.Contains(sel.Block, "keep the external API") {
		t.Fatalf("selection = %q", sel.Block)
	}
}

// Session retention removing a task is not a person taking their words
// back: the memory stays with its quote, its sources say when the task
// was removed, and a later drop of the task (the delete hook, the start
// sweep) leaves them.
func TestARetentionRemovedTaskKeepsAPersonsWords(t *testing.T) {
	f := newFixture(t)
	record(t, f, approvedTask(t, "s1", "Keep the API so the existing mobile app still works", fp.AnswerDesk), it0)
	at := it0.Add(40 * 24 * time.Hour)
	n, err := MarkTaskRemoved(f.workspace, "s1", at)
	if err != nil || n == 0 {
		t.Fatalf("mark = %d %v", n, err)
	}
	if n, err := DropPipeline(f.workspace, "s1"); err != nil || n != 0 {
		t.Fatalf("drop after retention = %d %v", n, err)
	}
	note, ok := memoryWithText(memoriesOf(t, f), "mobile app")
	if !ok || note.State != StateConfirmed {
		t.Fatalf("note = %+v", note)
	}
	for _, src := range note.Sources {
		if src.TaskRemovedAt == nil || !src.TaskRemovedAt.Equal(at) || src.Quote == "" {
			t.Fatalf("source = %+v", src)
		}
	}
	// The start sweep has no task left to look up.
	if tasks, err := InternalTasks(f.workspace); err != nil || len(tasks) != 0 {
		t.Fatalf("tasks = %v %v", tasks, err)
	}
	// Marking again changes nothing; an unknown task marks nothing.
	if n, err := MarkTaskRemoved(f.workspace, "s1", at.Add(time.Hour)); err != nil || n != 0 {
		t.Fatalf("again = %d %v", n, err)
	}
	if n, err := MarkTaskRemoved(f.workspace, "nope", at); err != nil || n != 0 {
		t.Fatalf("unknown = %d %v", n, err)
	}
}

// With no memory at all, marking writes nothing (not even a lock file).
func TestMarkingATaskWithNoMemoryWritesNothing(t *testing.T) {
	ws := t.TempDir()
	if n, err := MarkTaskRemoved(ws, "s1", it0); err != nil || n != 0 {
		t.Fatalf("mark = %d %v", n, err)
	}
	if entries, _ := os.ReadDir(ws); len(entries) != 0 {
		t.Fatalf("wrote %v", entries)
	}
}

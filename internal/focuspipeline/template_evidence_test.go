package focuspipeline

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func evidenceKinds(ev TemplateEvidence) map[string][]TemplateEvidenceItem {
	out := map[string][]TemplateEvidenceItem{}
	for _, it := range ev.Items {
		out[it.Kind] = append(out[it.Kind], it)
	}
	return out
}

func TestCollectTemplateEvidenceOfAStoppedTask(t *testing.T) {
	p := blocked(t)
	p.TemplateVersion = &TemplateRef{ID: "mine", Version: 3, Hash: "h3"}
	if _, ok := CollectTemplateEvidence(p); ok {
		t.Fatal("a blocked pipeline waiting on a person has not ended")
	}
	// Retried once by the person; the same command fails again.
	p, _, err := Apply(p, Event{Kind: EventGate, Gate: GateBlocked, Action: GateRetry, By: AnswerDesk}, t0)
	if err != nil {
		t.Fatal(err)
	}
	p, _ = turn(p, t, &Report{Summary: "t1 again"})
	p, _ = verify(p, t, failed("make test", "--- FAIL: TestX"))
	if p.OpenGate != GateBlocked {
		t.Fatalf("gate = %q", p.OpenGate)
	}
	// The person instructs with words; goal mode's own words are not theirs.
	p, _, err = Apply(p, Event{Kind: EventGate, Gate: GateBlocked, Action: GateInstruct, Note: "use ~1, not ^", By: AnswerDesk}, t0)
	if err != nil {
		t.Fatal(err)
	}
	p, _ = QueueNote(p, QueuedNote{Note: "also check Windows", By: AnswerPhone}, t0)
	p, _ = TakeNotes(p, t0)
	// A critical stop on the way, released.
	p = StartGoal(p, 0, t0)
	p = HoldGoal(p, Critical{Kind: CriticalRepetition, Reason: GoalEndExhausted, Count: 6}, t0)
	p = ReleaseCritical(p, t0)
	p.GoalMode.Pushes = 2
	// A decision taken back.
	reversedAt := t0
	p.Cards[0].ReversedBy, p.Cards[0].ReversedAt = AnswerDesk, &reversedAt
	p, _, err = Apply(p, Event{Kind: EventStop}, t0)
	if err != nil {
		t.Fatal(err)
	}

	ev, ok := CollectTemplateEvidence(p)
	if !ok || ev.End != EvidenceEndStopped || ev.Template.Version != 3 || ev.SessionID != p.SessionID {
		t.Fatalf("evidence = %+v %v", ev, ok)
	}
	build := ev.Stages[1]
	if build.Stage != StageBuild || build.Retries != 2 || build.Failures != 2 || ev.Retries != 2 {
		t.Fatalf("build = %+v, retries %d", build, ev.Retries)
	}
	kinds := evidenceKinds(ev)
	if rep := kinds[TemplateEvidenceRepeatedFail]; len(rep) != 1 || rep[0].Command != "make test" || rep[0].Count != 2 || rep[0].ExitCode != 2 {
		t.Fatalf("repeated failure = %+v", rep)
	}
	said := kinds[TemplateEvidenceSaid]
	if len(said) != 2 || said[0].Text != "use ~1, not ^" || said[0].Reason != SaidGate || said[1].By != AnswerPhone || said[1].Reason != SaidInstruct {
		t.Fatalf("said = %+v", said)
	}
	if c := kinds[TemplateEvidenceCritical]; len(c) != 1 || c[0].Critical != CriticalRepetition || ev.Criticals != 1 {
		t.Fatalf("critical = %+v", c)
	}
	if ev.GoalPushes != 8 {
		t.Fatalf("goal pushes = %d, want 6 given back + 2", ev.GoalPushes)
	}
	if r := kinds[TemplateEvidenceReversed]; len(r) != 1 || r[0].CardID != p.Cards[0].ID {
		t.Fatalf("reversed = %+v", r)
	}
	for i, it := range ev.Items {
		if it.ID != "E"+string(rune('1'+i)) && i < 9 {
			t.Fatalf("item %d id = %q", i, it.ID)
		}
		if strings.Contains(it.Text+it.Command, "--- FAIL") {
			t.Fatalf("output leaked into evidence: %+v", it)
		}
	}
}

func TestGoalModeAnswersAreNotSaid(t *testing.T) {
	p := blocked(t)
	p, _, err := Apply(p, Event{Kind: EventGate, Gate: GateBlocked, Action: GateInstruct, Note: "decide yourself", By: AnswerGoal}, t0)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Said) != 0 {
		t.Fatalf("said = %+v", p.Said)
	}
}

func TestSaidKeepsTheNewestAndClipsLongWords(t *testing.T) {
	p := New("s1", "goal", t0)
	long := strings.Repeat("x", 500)
	for range SaidMax + 3 {
		p, _ = QueueNote(p, QueuedNote{Note: long}, t0)
		p, _ = TakeNotes(p, t0)
	}
	if len(p.Said) != SaidMax || len([]rune(p.Said[0].Note)) > templateEvidenceRunes+1 {
		t.Fatalf("said = %d, first %d runes", len(p.Said), len([]rune(p.Said[0].Note)))
	}
}

func TestTemplateEvidenceEnds(t *testing.T) {
	p := New("s1", "goal", t0)
	if end, _ := TemplateEvidenceEnd(p); end != "" {
		t.Fatalf("a new pipeline ended: %q", end)
	}
	p = StartGoal(p, 0, t0)
	p, _ = EndGoal(p, GoalEndExhausted, t0)
	if end, reason := TemplateEvidenceEnd(p); end != EvidenceEndGoalEnded || reason != GoalEndExhausted {
		t.Fatalf("given up = %q %q", end, reason)
	}
	// An old pipeline names its template by id only.
	if ref := TemplateRefOf(p); ref.ID != DevTemplateID || !ref.Builtin || ref.Version != 0 {
		t.Fatalf("ref = %+v", ref)
	}
}

func TestEvidenceOfAMergedDevelopmentTask(t *testing.T) {
	p := New("s1", "goal\nmore", t0)
	for i := range p.Stages {
		p.Stages[i].Status = StatusDone
	}
	p.PR = &PRInfo{Number: 1, State: PRStateMerged}
	ev, ok := CollectTemplateEvidence(p)
	if !ok || ev.End != EvidenceEndMerged || ev.Goal != "goal" || len(ev.Items) != 0 || ev.Retries != 0 {
		t.Fatalf("evidence = %+v %v", ev, ok)
	}
	raw, _ := json.Marshal(ev)
	if !strings.Contains(string(raw), `"items":[]`) {
		t.Fatalf("items should be an empty list: %s", raw)
	}
}

func TestTemplateEvidenceRedacted(t *testing.T) {
	ev := TemplateEvidence{Goal: "g", Items: []TemplateEvidenceItem{{Text: "token abc", Command: "cmd abc", Title: "t abc"}}}
	got := ev.Redacted(func(s string) string { return strings.ReplaceAll(s, "abc", "[x]") })
	if it := got.Items[0]; it.Text != "token [x]" || it.Command != "cmd [x]" || it.Title != "t [x]" || ev.Items[0].Text != "token abc" {
		t.Fatalf("redacted = %+v, original %+v", got.Items[0], ev.Items[0])
	}
	if same := ev.Redacted(nil); same.Items[0].Text != "token abc" {
		t.Fatal("nil redact changed the text")
	}
}

func TestTemplateStatsByVersion(t *testing.T) {
	at := func(h int) TemplateEvidence { return TemplateEvidence{Ended: t0.Add(time.Duration(h) * time.Hour)} }
	mk := func(n int, hash, end string, retries, criticals, h int) TemplateEvidence {
		ev := at(h)
		ev.Template = TemplateRef{ID: "mine", Version: n, Hash: hash}
		ev.End, ev.Retries, ev.Criticals = end, retries, criticals
		return ev
	}
	rows := TemplateStats([]TemplateEvidence{
		mk(1, "a", EvidenceEndMerged, 4, 1, 1),
		mk(2, "b", EvidenceEndMerged, 1, 0, 2),
		mk(1, "a", EvidenceEndStopped, 2, 0, 3),
		mk(2, "b", EvidenceEndGoalEnded, 2, 1, 4),
		mk(2, "b", EvidenceEndFinished, 0, 0, 5),
	})
	if len(rows) != 2 || rows[0].Version != 2 || rows[1].Version != 1 {
		t.Fatalf("rows = %+v", rows)
	}
	v2, v1 := rows[0], rows[1]
	if v2.Tasks != 3 || v2.Merged != 1 || v2.Finished != 2 || v2.GoalEnded != 1 || v2.MeanRetries != 1 || v2.Criticals != 1 || v2.Hash != "b" {
		t.Fatalf("v2 = %+v", v2)
	}
	if v1.Tasks != 2 || v1.Stopped != 1 || v1.MeanRetries != 3 {
		t.Fatalf("v1 = %+v", v1)
	}
	// A built-in template is grouped by the hash of each build, newest first.
	builtin := TemplateStats([]TemplateEvidence{mk(0, "old", EvidenceEndMerged, 1, 0, 1), mk(0, "new", EvidenceEndMerged, 3, 0, 9)})
	if len(builtin) != 2 || builtin[0].Hash != "new" || builtin[1].Hash != "old" {
		t.Fatalf("builtin = %+v", builtin)
	}
	if got := TemplateStats(nil); len(got) != 0 {
		t.Fatalf("empty = %+v", got)
	}
}

func TestAnApprovalNoteIsSaidAndReachesTheAgent(t *testing.T) {
	p := planned(t)
	got, act, err := Apply(p, Event{Kind: EventGate, Gate: GatePlan, Action: GateApprove, Note: " keep the API for the mobile app ", By: AnswerDesk}, t0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Said) != 1 || got.Said[0].Kind != SaidGate || got.Said[0].Action != GateApprove || got.Said[0].Gate != GatePlan ||
		got.Said[0].Note != "keep the API for the mobile app" || got.Said[0].By != AnswerDesk || got.Said[0].Stage != StagePlan {
		t.Fatalf("said = %+v", got.Said)
	}
	if !strings.HasPrefix(act.Prompt, "Plan approved.") || !strings.Contains(act.Prompt, "Note from the developer: keep the API for the mobile app") {
		t.Fatalf("prompt = %q", act.Prompt)
	}
	// Without a note nothing is said and the prompt is as before.
	plain, act2, err := Apply(p, Event{Kind: EventGate, Gate: GatePlan, Action: GateApprove, By: AnswerDesk}, t0)
	if err != nil || len(plain.Said) != 0 || strings.Contains(act2.Prompt, "Note") {
		t.Fatalf("plain = %+v %q %v", plain.Said, act2.Prompt, err)
	}
	// Goal mode's approvals are not a person's words.
	goal, _, err := Apply(p, Event{Kind: EventGate, Gate: GatePlan, Action: GateApprove, Note: "x", By: AnswerGoal}, t0)
	if err != nil || len(goal.Said) != 0 {
		t.Fatalf("goal said = %+v %v", goal.Said, err)
	}
}

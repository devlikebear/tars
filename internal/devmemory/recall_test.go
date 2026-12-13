package devmemory

import (
	"errors"
	"strings"
	"testing"

	fp "github.com/devlikebear/tars/internal/focuspipeline"
)

func TestRecallTermsDropQuestionWordsAndEndings(t *testing.T) {
	got := RecallTerms("왜 API를 유지했지?")
	if strings.Join(got, ",") != "api,유지" {
		t.Fatalf("terms = %v", got)
	}
	if got := RecallTerms("Why did we keep the API?"); strings.Join(got, ",") != "keep,api" {
		t.Fatalf("terms = %v", got)
	}
}

func koTask(t *testing.T, id, note string) fp.Pipeline {
	t.Helper()
	p := fp.New(id, "TARS 서버 리팩터링", it0)
	plan := &fp.Plan{Goal: "실행 관리 분리", Tasks: []fp.PlanTask{{Title: "실행 관리만 분리하고 외부 API는 유지", Done: "ok"}}, Verify: []string{"make test"}}
	for _, ev := range []fp.Event{
		{Kind: fp.EventTurnCompleted, Turn: 1, Blocks: fp.Blocks{Plan: plan}},
		{Kind: fp.EventGate, Gate: fp.GatePlan, Action: fp.GateApprove, Note: note, By: fp.AnswerDesk},
		{Kind: fp.EventStop},
	} {
		var err error
		if p, _, err = fp.Apply(p, ev, it0); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func TestRecallGivesThePersonsReasonWithItsSource(t *testing.T) {
	f := newFixture(t)
	record(t, f, koTask(t, "s1", "기존 모바일 앱과 호환되도록 API 유지"), it0)
	ans, err := Recall(f.workspace, repoRoot(f), "왜 API를 유지했지?")
	if err != nil {
		t.Fatal(err)
	}
	if ans.Kind != RecallReason || len(ans.Hits) == 0 {
		t.Fatalf("answer = %+v", ans)
	}
	hit := ans.Hits[0]
	if hit.Quote != "기존 모바일 앱과 호환되도록 API 유지" || hit.Origin != OriginPerson || hit.Fact != FactApprovalNote ||
		hit.Task != "TARS server refactor" || hit.SessionID != "s1" || hit.State != StateConfirmed {
		t.Fatalf("hit = %+v", hit)
	}
	ko := RecallText(ans, "ko")
	if !strings.Contains(ko, "승인 메모에 “기존 모바일 앱과 호환되도록 API 유지”라고 남겼어요") {
		t.Fatalf("ko = %q", ko)
	}
}

func TestRecallWithOnlyThePlanSaysTheReasonIsNotRecorded(t *testing.T) {
	f := newFixture(t)
	record(t, f, koTask(t, "s1", ""), it0)
	ans, err := Recall(f.workspace, repoRoot(f), "왜 API를 유지했지?")
	if err != nil {
		t.Fatal(err)
	}
	if ans.Kind != RecallDecisionOnly || len(ans.Hits) == 0 || ans.Hits[0].Origin != OriginModel || ans.Hits[0].State != StateCandidate {
		t.Fatalf("answer = %+v", ans)
	}
	if ko := RecallText(ans, "ko"); !strings.Contains(ko, "결정은 확인되지만 이유는 기록되지 않았어요") {
		t.Fatalf("ko = %q", ko)
	}
	if en := RecallText(ans, "en"); !strings.Contains(en, "no reason was written down") {
		t.Fatalf("en = %q", en)
	}
}

func TestRecallFindsNothingAndNeverInvents(t *testing.T) {
	f := newFixture(t)
	record(t, f, koTask(t, "s1", "기존 모바일 앱과 호환되도록 API 유지"), it0)
	for _, q := range []string{"왜 데이터베이스를 바꿨지?", "", "왜?"} {
		ans, err := Recall(f.workspace, repoRoot(f), q)
		if err != nil || ans.Kind != RecallNone || len(ans.Hits) != 0 {
			t.Fatalf("%q: %+v %v", q, ans, err)
		}
	}
	// Another repository knows nothing of it.
	ans, _ := Recall(f.workspace, repoRoot(f)+"-other", "왜 API를 유지했지?")
	if ans.Kind != RecallNone {
		t.Fatalf("other repo: %+v", ans)
	}
	if ko := RecallText(RecallAnswer{Kind: RecallNone}, "ko"); !strings.Contains(ko, "찾지 못했어요") {
		t.Fatalf("ko = %q", ko)
	}
}

func TestRevalidationMarksMemoriesWhoseFilesChanged(t *testing.T) {
	f := newFixture(t)
	p := koTask(t, "s1", "기존 모바일 앱과 호환되도록 API 유지")
	facts, _ := PipelineFacts(p)
	task := TaskInfo{SessionID: "s1", Title: "TARS server refactor", Commit: "c1", Files: []string{"api/server.go"}}
	if _, err := RecordPipeline(f.workspace, repoRoot(f), task, facts, 0, it0); err != nil {
		t.Fatal(err)
	}
	var asked []string
	changed := true
	diff := func(root, commit string, files []string) (bool, error) {
		asked = append(asked, root+"|"+commit+"|"+strings.Join(files, ","))
		return changed, nil
	}
	n, err := CheckRevalidation(f.workspace, diff)
	if err != nil || n == 0 {
		t.Fatalf("marked %d %v", n, err)
	}
	if len(asked) == 0 || asked[0] != repoRoot(f)+"|c1|api/server.go" {
		t.Fatalf("asked %v", asked)
	}
	for _, m := range memoriesOf(t, f) {
		if !m.Revalidate {
			t.Fatalf("not marked: %+v", m)
		}
	}
	// Marked memories are never put before the code on a first turn.
	sel := SelectMemory("tars", RepoKey(repoRoot(f)), MemoryFile{Memories: memoriesOf(t, f)}, MemoryFile{})
	if sel.Block != "" {
		t.Fatalf("selection = %q", sel.Block)
	}
	ans, _ := Recall(f.workspace, repoRoot(f), "왜 API를 유지했지?")
	if len(ans.Hits) == 0 || !ans.Hits[0].Revalidate || !strings.Contains(RecallText(ans, "ko"), "재검증") {
		t.Fatalf("answer = %+v", ans)
	}
	// The code matches again: the mark goes.
	changed = false
	if _, err := CheckRevalidation(f.workspace, diff); err != nil {
		t.Fatal(err)
	}
	for _, m := range memoriesOf(t, f) {
		if m.Revalidate {
			t.Fatalf("still marked: %+v", m)
		}
	}
	// A check that cannot run counts as not verified.
	_, _ = CheckRevalidation(f.workspace, func(string, string, []string) (bool, error) { return false, errors.New("unknown commit") })
	if ms := memoriesOf(t, f); !ms[0].Revalidate {
		t.Fatalf("unknown commit: %+v", ms[0])
	}
}

func TestRevalidationLeavesMemoriesWithoutFiles(t *testing.T) {
	f := newFixture(t)
	record(t, f, koTask(t, "s1", "기존 모바일 앱과 호환되도록 API 유지"), it0)
	calls := 0
	n, err := CheckRevalidation(f.workspace, func(string, string, []string) (bool, error) { calls++; return true, nil })
	if err != nil || n != 0 || calls != 0 {
		t.Fatalf("n %d calls %d err %v", n, calls, err)
	}
}

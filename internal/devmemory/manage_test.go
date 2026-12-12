package devmemory

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devlikebear/tars/internal/focuspipeline"
)

func seedManage(t *testing.T) (fixture, string, string) {
	t.Helper()
	f := newFixture(t)
	root := filepath.Join(f.root, "app")
	key := RepoKey(root)
	cand := confirmed("m_cand", "pitfall", "A candidate pitfall.", 1, 1)
	cand.State = StateCandidate
	inRepo := confirmed("m_in", "convention", "Already in CLAUDE.md.", 2, 1)
	inRepo.InRepo = true
	codex := confirmed("m_codex", "pitfall", "From Codex.", 2, 1)
	for i := range codex.Sources {
		codex.Sources[i].Tool = ToolCodex
	}
	mems := []Memory{
		confirmed("m_pit", "pitfall", "Run make test before pushing.", 3, 1),
		confirmed("m_conv", "convention", "Branch names are kebab-case.", 2, 2),
		confirmed("m_fact", "fact", "Uses Go.", 2, 2),
		cand, inRepo, codex,
	}
	if err := SaveMemory(f.workspace, key, MemoryFile{Version: 1, Memories: mems}); err != nil {
		t.Fatal(err)
	}
	if err := SaveMemory(f.workspace, DeveloperKey, MemoryFile{Version: 1, Memories: []Memory{developerMem("d_a", "preference", "Short replies.", key)}}); err != nil {
		t.Fatal(err)
	}
	return f, root, key
}

func TestSetPinnedChecksTheRepository(t *testing.T) {
	f, _, key := seedManage(t)
	m, err := SetPinned(f.workspace, key, "m_cand", true, selNow)
	if err != nil || !m.Pinned || m.State != StateConfirmed {
		t.Fatalf("pin %+v %v", m, err)
	}
	m, err = SetPinned(f.workspace, key, "m_cand", false, selNow)
	if err != nil || m.Pinned || m.State != StateConfirmed {
		t.Fatalf("unpin keeps confirmed: %+v %v", m, err)
	}
	if got, _ := FindMemory(f.workspace, key, "m_cand"); got.Pinned {
		t.Fatal("unpin was not saved")
	}
	if _, err := SetPinned(f.workspace, DeveloperKey, "m_pit", true, selNow); !errors.Is(err, ErrMemoryNotFound) {
		t.Fatalf("wrong file: %v", err)
	}
	if _, err := SetPinned(f.workspace, "", "m_pit", true, selNow); !errors.Is(err, ErrMemoryNotFound) {
		t.Fatalf("no key: %v", err)
	}
	if _, err := SetPinned(f.workspace, DeveloperKey, "d_a", true, selNow); err != nil {
		t.Fatalf("developer pin: %v", err)
	}
}

func TestForgetInChecksTheRepositoryAndWritesFingerprints(t *testing.T) {
	f, _, key := seedManage(t)
	if _, err := ForgetIn(f.workspace, DeveloperKey, "m_pit"); !errors.Is(err, ErrMemoryNotFound) {
		t.Fatalf("wrong file: %v", err)
	}
	if _, err := ForgetIn(f.workspace, "", "m_pit"); !errors.Is(err, ErrMemoryNotFound) {
		t.Fatalf("no key: %v", err)
	}
	if _, err := FindMemory(f.workspace, key, "m_pit"); err != nil {
		t.Fatal("a refused forget removed the memory")
	}
	res, err := ForgetIn(f.workspace, key, "m_pit")
	if err != nil || res.Memories != 1 || res.Fingerprints < 1 {
		t.Fatalf("forget %+v %v", res, err)
	}
	forgotten, _ := LoadForgotten(f.workspace)
	if !forgotten[Fingerprint("Run make test before pushing.")] {
		t.Fatal("no fingerprint")
	}
	if _, err := FindMemory(f.workspace, key, "m_pit"); !errors.Is(err, ErrMemoryNotFound) {
		t.Fatalf("still there: %v", err)
	}
}

func TestPromotionOnceAndInRepo(t *testing.T) {
	f, root, key := seedManage(t)
	open := map[string]bool{}
	isOpen := func(id string) bool { return open[id] }
	m, _ := FindMemory(f.workspace, key, "m_pit")
	if err := CanPromote(key, m, isOpen); err != nil {
		t.Fatal(err)
	}
	cand, _ := FindMemory(f.workspace, key, "m_cand")
	in, _ := FindMemory(f.workspace, key, "m_in")
	dev, _ := FindMemory(f.workspace, DeveloperKey, "d_a")
	for _, tc := range []struct {
		key string
		m   Memory
	}{{key, cand}, {key, in}, {DeveloperKey, dev}} {
		if err := CanPromote(tc.key, tc.m, isOpen); !errors.Is(err, ErrNotPromotable) {
			t.Fatalf("%s: %v", tc.m.ID, err)
		}
	}
	got, err := RecordPromotion(f.workspace, key, "m_pit", "s_promo", isOpen, selNow)
	if err != nil || got.Promoted == nil || got.Promoted.PipelineSessionID != "s_promo" {
		t.Fatalf("record %+v %v", got, err)
	}
	open["s_promo"] = true
	if _, err := RecordPromotion(f.workspace, key, "m_pit", "s_two", isOpen, selNow); !errors.Is(err, ErrPromotionOpen) {
		t.Fatalf("second promotion: %v", err)
	}
	// A stopped attempt lets the memory be promoted again.
	open["s_promo"] = false
	if _, err := RecordPromotion(f.workspace, key, "m_pit", "s_three", isOpen, selNow); err != nil {
		t.Fatalf("after the first ended: %v", err)
	}
	if _, err := RecordPromotion(f.workspace, key, "m_none", "s", isOpen, selNow); !errors.Is(err, ErrMemoryNotFound) {
		t.Fatalf("unknown: %v", err)
	}

	sel, _ := SelectForRepo(f.workspace, root)
	if !strings.Contains(sel.Block, "Run make test before pushing.") {
		t.Fatalf("selected before merge: %q", sel.Block)
	}
	if n, err := MarkInRepo(f.workspace, "s_other"); err != nil || n != 0 {
		t.Fatalf("other session %d %v", n, err)
	}
	if n, err := MarkInRepo(f.workspace, ""); err != nil || n != 0 {
		t.Fatalf("empty %d %v", n, err)
	}
	if n, err := MarkInRepo(f.workspace, "s_three"); err != nil || n != 1 {
		t.Fatalf("mark %d %v", n, err)
	}
	sel, _ = SelectForRepo(f.workspace, root)
	if strings.Contains(sel.Block, "Run make test before pushing.") {
		t.Fatalf("an in-repo memory is still injected: %q", sel.Block)
	}
	if m, _ := FindMemory(f.workspace, key, "m_pit"); !m.InRepo {
		t.Fatal("in_repo not saved")
	}
}

func TestPromotionGoal(t *testing.T) {
	m := confirmed("m_pit", "pitfall", "Run  make test\nbefore pushing.", 7, 1)
	for i := range m.Sources {
		m.Sources[i].Quote = "quote number " + string(rune('a'+i))
		m.Sources[i].SessionEnd = selNow
	}
	m.Sources[1].Quote = " "
	goal := PromotionGoal(m)
	for _, want := range []string{"Memory (pitfall): Run make test before pushing.", "CLAUDE.md", "AGENTS.md", "Change nothing else", `"quote number a" (claude_code 2026-12-10)`} {
		if !strings.Contains(goal, want) {
			t.Fatalf("goal lacks %q:\n%s", want, goal)
		}
	}
	if strings.Count(goal, "quote number") != promotionQuotes || strings.Contains(goal, "quote number b") {
		t.Fatalf("quotes:\n%s", goal)
	}
	bare := confirmed("m_bare", "convention", "Tabs.", 2, 1)
	if got := PromotionGoal(bare); !strings.Contains(got, "said in 2 sessions") {
		t.Fatalf("no quotes:\n%s", got)
	}
}

func TestMarkPromotedInRepoWithoutARecord(t *testing.T) {
	f, root, key := seedManage(t)
	// No Promoted record (it was never saved): the pipeline's own record
	// still marks the memory.
	if n, err := MarkPromotedInRepo(f.workspace, "s_lost", "m_conv", root); err != nil || n != 1 {
		t.Fatalf("mark %d %v", n, err)
	}
	if m, _ := FindMemory(f.workspace, key, "m_conv"); !m.InRepo {
		t.Fatal("in_repo not set from the pipeline's record")
	}
	// Another repository's memory with that id is not touched, and a
	// second mark changes nothing.
	if n, _ := MarkPromotedInRepo(f.workspace, "", "m_pit", filepath.Join(f.root, "other")); n != 0 {
		t.Fatalf("another repository marked %d", n)
	}
	if n, _ := MarkPromotedInRepo(f.workspace, "s_lost", "m_conv", root); n != 0 {
		t.Fatalf("marked twice %d", n)
	}
	if n, err := MarkPromotedInRepo(f.workspace, "", "", ""); n != 0 || err != nil {
		t.Fatalf("nothing to match %d %v", n, err)
	}
}

func TestEvidenceItems(t *testing.T) {
	f, root, _ := seedManage(t)
	items, err := EvidenceItems(f.workspace, root, func(tool Tool) bool { return tool == ToolClaudeCode })
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]focuspipeline.TemplateEvidenceItem{}
	for _, it := range items {
		ids[it.ID] = it
	}
	if len(items) != 2 || ids["memory:m_pit"].Count != 3 || ids["memory:m_conv"].Reason != "convention" {
		t.Fatalf("items %+v", items)
	}
	if it := ids["memory:m_pit"]; it.Kind != focuspipeline.TemplateEvidenceMemory || it.Text != "Run make test before pushing." {
		t.Fatalf("item %+v", it)
	}
	all, _ := EvidenceItems(f.workspace, root, nil)
	if len(all) != 3 {
		t.Fatalf("without a vendor filter: %+v", all)
	}
	if none, err := EvidenceItems(f.workspace, "", nil); none != nil || err != nil {
		t.Fatalf("no root: %v %v", none, err)
	}
	line := focuspipeline.TemplateEvidenceLine(ids["memory:m_pit"], false)
	if !strings.Contains(line, "Run make test before pushing.") || !strings.Contains(line, "said in 3 sessions") {
		t.Fatalf("line %q", line)
	}
}

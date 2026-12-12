package tarsserver

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/devmemory"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/session"
	"github.com/rs/zerolog"
)

const memoryEditReply = `{"edits":[{"stage":"edit","field":"instructions","text":"Check the facts.\nRun make test before you report.","evidence":["memory:m_pit"],"why":"the developer keeps saying so"}],"summary":"Test first."}`

// memoryEvidenceFixture is a proposal fixture whose evidence names a
// repository with one confirmed pitfall memory.
func memoryEvidenceFixture(t *testing.T) (*proposalFixture, string) {
	t.Helper()
	isolateGitEnv(t)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(t.TempDir(), "claude"))
	f := newProposalFixture(t)
	f.saveBlog(t)
	repo := filepath.Join(t.TempDir(), "app")
	pit := devmemory.Memory{ID: "m_pit", Kind: "pitfall", Text: "Run make test before pushing.", State: devmemory.StateConfirmed,
		Sources: []devmemory.MemorySource{memorySource("m_pit", 1), memorySource("m_pit", 2)}}
	if err := devmemory.SaveMemory(f.workspace, devmemory.RepoKey(repo), devmemory.MemoryFile{Version: 1, Memories: []devmemory.Memory{pit}}); err != nil {
		t.Fatal(err)
	}
	f.proposer.memoryEvidence = func(r string) []focuspipeline.TemplateEvidenceItem {
		items, _ := devmemory.EvidenceItems(f.workspace, r, nil)
		return items
	}
	ev := focuspipeline.TemplateEvidence{
		SessionID: "s1", Template: blogRef(t, f.dir), Repo: repo, Goal: "a task", End: focuspipeline.EvidenceEndStopped, Ended: f.proposer.now(),
		Items: []focuspipeline.TemplateEvidenceItem{{ID: "E1", Kind: focuspipeline.TemplateEvidenceVerifyFailure, Stage: "edit", Command: "make lint", ExitCode: 1}},
	}
	dir := templateEvidenceDir(f.workspace, "blog")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(ev)
	if err := os.WriteFile(filepath.Join(dir, "s1.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return f, repo
}

func TestTemplateProposalAcceptsAnExistingMemory(t *testing.T) {
	f, _ := memoryEvidenceFixture(t)
	f.reply(memoryEditReply)
	f.proposer.check(context.Background(), "blog")
	if len(f.prompts) != 1 || !strings.Contains(f.prompts[0], "memory:m_pit memory") || !strings.Contains(f.prompts[0], "Run make test before pushing.") {
		t.Fatalf("prompt %v", f.prompts)
	}
	b := f.book(t)
	if len(b.Proposals) != 1 || len(b.Proposals[0].Evidence) != 1 || b.Proposals[0].Evidence[0].ID != "memory:m_pit" ||
		b.Proposals[0].Evidence[0].Count != 2 {
		t.Fatalf("book %+v", b)
	}
}

func TestTemplateProposalRefusesAMemoryGoneBeforeValidation(t *testing.T) {
	f, repo := memoryEvidenceFixture(t)
	llm := f.proposer.llm
	f.proposer.llm = func(ctx context.Context, prompt string) (string, error) {
		// The memory is forgotten while the model is asked.
		if _, err := devmemory.ForgetIn(f.workspace, devmemory.RepoKey(repo), "m_pit"); err != nil {
			t.Error(err)
		}
		return llm(ctx, prompt)
	}
	f.reply(memoryEditReply)
	f.proposer.check(context.Background(), "blog")
	b := f.book(t)
	if len(b.Proposals) != 0 || !b.WasConsidered("blog", "s1") {
		t.Fatalf("a revision citing a forgotten memory was kept: %+v", b)
	}
	if len(f.audited) == 0 || f.audited[len(f.audited)-1] != "no_edits" {
		t.Fatalf("audited %v", f.audited)
	}
}

func TestEvidenceRecorderRecordsTheRepoOnlyWhenAsked(t *testing.T) {
	ws := t.TempDir()
	r := newTemplateEvidenceRecorder(session.NewStore(ws), zerolog.Nop())
	r.record(endedPipeline(t, "s1", "blog", 0, ""))
	if got := readTemplateEvidence(ws, "blog"); len(got) != 1 || got[0].Repo != "" {
		t.Fatalf("without repoOf: %+v", got)
	}
	raw, _ := os.ReadFile(filepath.Join(templateEvidenceDir(ws, "blog"), "s1.json"))
	if strings.Contains(string(raw), `"repo"`) {
		t.Fatalf("a file without a repo changed: %s", raw)
	}
	r.repoOf = func(focuspipeline.Pipeline) string { return "/repo/app" }
	r.record(endedPipeline(t, "s1", "blog", 0, ""))
	if got := readTemplateEvidence(ws, "blog"); len(got) != 1 || got[0].Repo != "/repo/app" {
		t.Fatalf("with repoOf: %+v", got)
	}
}

func TestDevMemoryEvidenceFollowsTheSwitchAndVendor(t *testing.T) {
	isolateGitEnv(t)
	ws := t.TempDir()
	repo := filepath.Join(t.TempDir(), "app")
	pit := devmemory.Memory{ID: "m_pit", Kind: "pitfall", Text: "Run make test.", State: devmemory.StateConfirmed,
		Sources: []devmemory.MemorySource{memorySource("m_pit", 1)}}
	if err := devmemory.SaveMemory(ws, devmemory.RepoKey(repo), devmemory.MemoryFile{Version: 1, Memories: []devmemory.Memory{pit}}); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{}
	cfg.LLMConfig = config.LLMConfig{
		LLMProviders: map[string]config.LLMProviderSettings{
			"a": {Kind: "anthropic", APIKey: "k"},
			"o": {Kind: "openai-codex"},
		},
		LLMTiers: map[string]config.LLMTierBinding{
			"heavy":    {Provider: "a", Model: "m"},
			"standard": {Provider: "o", Model: "m"},
		},
		LLMDefaultTier: "heavy",
	}
	turns := newDevMemoryTurns(ws, false, zerolog.Nop())
	get := devMemoryEvidence(turns, cfg)
	if got := get(repo); got != nil {
		t.Fatalf("off: %v", got)
	}
	turns.enabled.Store(true)
	if got := get(repo); len(got) != 1 || got[0].ID != "memory:m_pit" {
		t.Fatalf("on, same vendor (heavy by default): %v", got)
	}
	if got := get(""); got != nil {
		t.Fatalf("no repo: %v", got)
	}
	cfg.LLMRoleDefaults = map[string]string{"focus_harness": "standard"}
	if got := devMemoryEvidence(turns, cfg)(repo); len(got) != 0 {
		t.Fatalf("a Claude Code memory went to another vendor: %v", got)
	}
	cfg.LLMRoleDefaults = map[string]string{"focus_harness": "missing"}
	if got := devMemoryEvidence(turns, cfg)(repo); got != nil {
		t.Fatalf("unresolved tier: %v", got)
	}

	store := session.NewStore(ws)
	sess, err := store.Create("focus")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := store.SetWorkDirs(sess.ID, []string{repo}, repo); err != nil {
		t.Fatal(err)
	}
	turns.topLevel = func(dir string) (string, bool) { return repo, filepath.Base(dir) == "app" }
	repoOf := devMemoryEvidenceRepo(turns, store)
	p := focuspipeline.Pipeline{SessionID: sess.ID}
	if got := repoOf(p); got != repo {
		t.Fatalf("repo %q", got)
	}
	if got := repoOf(focuspipeline.Pipeline{SessionID: "missing"}); got != "" {
		t.Fatalf("missing session %q", got)
	}
	turns.enabled.Store(false)
	if got := repoOf(p); got != "" {
		t.Fatalf("off %q", got)
	}
}

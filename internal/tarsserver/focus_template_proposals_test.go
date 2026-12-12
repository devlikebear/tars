package tarsserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/ops"
	"github.com/devlikebear/tars/internal/session"
	"github.com/rs/zerolog"
)

type proposalFixture struct {
	workspace string
	dir       string
	proposer  *templateProposer
	handler   http.Handler
	mu        sync.Mutex
	replies   []string
	prompts   []string
	notified  []string
	audited   []string
}

func newProposalFixture(t *testing.T) *proposalFixture {
	t.Helper()
	workspace := filepath.Join(t.TempDir(), "workspace")
	f := &proposalFixture{workspace: workspace, dir: filepath.Join(workspace, focuspipeline.TemplateDirName)}
	f.proposer = newTemplateProposer(workspace, func(_ context.Context, prompt string) (string, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.prompts = append(f.prompts, prompt)
		if len(f.replies) == 0 {
			return "", errors.New("no reply")
		}
		r := f.replies[0]
		f.replies = f.replies[1:]
		return r, nil
	}, zerolog.Nop())
	f.proposer.now = func() time.Time { return time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC) }
	f.proposer.notify = func(_ context.Context, e notificationEvent) {
		f.mu.Lock()
		f.notified = append(f.notified, e.Title)
		f.mu.Unlock()
	}
	f.proposer.audit = func(e ops.AutomationAuditEntry) {
		f.mu.Lock()
		f.audited = append(f.audited, e.Result)
		f.mu.Unlock()
	}
	f.handler = newFocusTemplateEditHandler(session.NewStore(workspace), nil, zerolog.Nop(), f.proposer)
	return f
}

func (f *proposalFixture) reply(r ...string) {
	f.mu.Lock()
	f.replies = append(f.replies, r...)
	f.mu.Unlock()
}

func (f *proposalFixture) saveBlog(t *testing.T) focuspipeline.Template {
	t.Helper()
	saved, err := focuspipeline.SaveTemplate(f.dir, "", focuspipeline.Template{ID: "blog", Name: "Blog", Stages: []focuspipeline.TemplateStage{
		{ID: "plan", Instructions: "Plan the post."},
		{ID: "edit", Kind: focuspipeline.StageReview, Instructions: "Check the facts."},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return saved
}

// evidence writes one ended pipeline's evidence for ref.
func (f *proposalFixture) evidence(t *testing.T, session string, ref focuspipeline.TemplateRef) {
	t.Helper()
	ev := focuspipeline.TemplateEvidence{
		SessionID: session, Template: ref, Goal: "a task", End: focuspipeline.EvidenceEndStopped, Ended: f.proposer.now(),
		Items: []focuspipeline.TemplateEvidenceItem{
			{ID: "E1", Kind: focuspipeline.TemplateEvidenceVerifyFailure, Stage: "edit", Command: "make lint", ExitCode: 1},
			{ID: "E2", Kind: focuspipeline.TemplateEvidenceSaid, Text: "use ~1"},
		},
	}
	dir := templateEvidenceDir(f.workspace, ref.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(ev)
	if err := os.WriteFile(filepath.Join(dir, session+".json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (f *proposalFixture) book(t *testing.T) focuspipeline.TemplateProposalBook {
	t.Helper()
	b, err := f.proposer.store().Read()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

const editReply = `{"edits":[{"stage":"edit","field":"instructions","text":"Check the facts.\nRun make lint before you report.","evidence":["E1"],"why":"lint failed"}],"summary":"Lint first."}`

func blogRef(t *testing.T, dir string) focuspipeline.TemplateRef {
	t.Helper()
	tpl, _ := focuspipeline.FindTemplate(dir, "blog")
	return focuspipeline.TemplateRef{ID: "blog", Version: focuspipeline.CurrentTemplateVersion(dir, tpl), Hash: focuspipeline.TemplateHash(tpl)}
}

func TestTemplateProposalApplyAndRollBack(t *testing.T) {
	f := newProposalFixture(t)
	f.saveBlog(t)
	f.evidence(t, "s1", blogRef(t, f.dir))
	f.reply(editReply)
	f.proposer.check(context.Background(), "blog")

	b := f.book(t)
	if len(b.Proposals) != 1 || !b.Proposals[0].Pending() || len(b.Proposals[0].Evidence) != 1 || !b.WasConsidered("blog", "s1") {
		t.Fatalf("book = %+v", b)
	}
	if len(f.notified) != 1 || !strings.Contains(f.notified[0], "Blog (blog)") {
		t.Fatalf("notified = %v", f.notified)
	}
	if strings.Contains(f.prompts[0], "use ~1") {
		t.Fatal("the person's words went to a model on another provider")
	}
	// Pending: no second call.
	f.evidence(t, "s2", blogRef(t, f.dir))
	f.proposer.check(context.Background(), "blog")
	if len(f.prompts) != 1 {
		t.Fatalf("a pending proposal must stop the next call: %d", len(f.prompts))
	}

	id := b.Proposals[0].ID
	rec := focusRequest(t, f.handler, http.MethodGet, "/v1/focus/templates/proposals", "", false)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin list: %d", rec.Code)
	}
	rec = focusRequest(t, f.handler, http.MethodGet, "/v1/focus/templates/proposals", "", true)
	var view focusTemplateProposalsView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil || view.Pending["blog"] != 1 || view.Default != "dev" {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	if rec := focusRequest(t, f.handler, http.MethodPost, "/v1/focus/templates/proposals/"+id+"/apply", `{"edits":[{"stage":"plan","field":"instructions","text":"x"}]}`, true); rec.Code != http.StatusBadRequest {
		t.Fatalf("override of no edit: %d %s", rec.Code, rec.Body.String())
	}
	body := `{"edits":[{"stage":"edit","field":"instructions","text":"Check the facts.\nRun make lint first."}]}`
	rec = focusRequest(t, f.handler, http.MethodPost, "/v1/focus/templates/proposals/"+id+"/apply", body, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("apply: %d %s", rec.Code, rec.Body.String())
	}
	tpl, _ := focuspipeline.FindTemplate(f.dir, "blog")
	if tpl.Stages[1].Instructions != "Check the facts.\nRun make lint first." {
		t.Fatalf("applied = %+v", tpl.Stages[1])
	}
	versions, _ := focuspipeline.TemplateVersions(f.dir, "blog")
	if last := versions[len(versions)-1]; last.Reason != focuspipeline.VersionProposal || last.Proposal != id || last.N != 2 {
		t.Fatalf("versions = %+v", versions)
	}
	p := f.book(t).Proposals[0]
	if p.State != focuspipeline.ProposalApplied || p.AppliedVersion != 2 || p.RollbackTo != 1 || !p.Edited || p.DecidedBy != focuspipeline.ProposalByDesk {
		t.Fatalf("applied proposal = %+v", p)
	}
	if rec := focusRequest(t, f.handler, http.MethodPost, "/v1/focus/templates/proposals/"+id+"/apply", "", true); rec.Code != http.StatusConflict {
		t.Fatalf("apply twice: %d", rec.Code)
	}
	if rec := focusRequest(t, f.handler, http.MethodPost, "/v1/focus/templates/proposals/"+id+"/dismiss", "", true); rec.Code != http.StatusConflict {
		t.Fatalf("dismiss applied: %d", rec.Code)
	}

	rec = focusRequest(t, f.handler, http.MethodPost, "/v1/focus/templates/proposals/"+id+"/rollback", "", true)
	if rec.Code != http.StatusOK {
		t.Fatalf("rollback: %d %s", rec.Code, rec.Body.String())
	}
	tpl, _ = focuspipeline.FindTemplate(f.dir, "blog")
	if tpl.Stages[1].Instructions != "Check the facts." {
		t.Fatalf("rolled back = %+v", tpl.Stages[1])
	}
	if p := f.book(t).Proposals[0]; p.State != focuspipeline.ProposalRolledBack || p.RolledBackVersion != 3 {
		t.Fatalf("rolled back proposal = %+v", p)
	}
	if rec := focusRequest(t, f.handler, http.MethodPost, "/v1/focus/templates/proposals/"+id+"/rollback", "", true); rec.Code != http.StatusConflict {
		t.Fatalf("rollback twice: %d", rec.Code)
	}
	if rec := focusRequest(t, f.handler, http.MethodPost, "/v1/focus/templates/proposals/nope/dismiss", "", true); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown: %d", rec.Code)
	}
	// The same lesson on the new version is not proposed again.
	f.evidence(t, "s3", blogRef(t, f.dir))
	f.reply(editReply)
	f.proposer.check(context.Background(), "blog")
	if b := f.book(t); len(b.Proposals) != 1 {
		t.Fatalf("the same lesson came back: %+v", b.Proposals)
	}
}

func TestTemplateProposalDismissStaleAndOutcomes(t *testing.T) {
	f := newProposalFixture(t)
	f.saveBlog(t)
	f.evidence(t, "s1", blogRef(t, f.dir))
	f.reply("not json", "still not json")
	f.proposer.check(context.Background(), "blog")
	b := f.book(t)
	if len(b.Proposals) != 0 || b.Considered[0].Outcome != focuspipeline.ConsideredFailed {
		t.Fatalf("failed = %+v", b)
	}
	f.evidence(t, "s2", blogRef(t, f.dir))
	f.reply(`{"edits":[{"stage":"edit","field":"instructions","text":"x","evidence":["E7"]}]}`)
	f.proposer.check(context.Background(), "blog")
	if b := f.book(t); len(b.Proposals) != 0 || b.Considered[1].Outcome != focuspipeline.ConsideredNoEdits {
		t.Fatalf("no edits = %+v", b)
	}

	f.evidence(t, "s3", blogRef(t, f.dir))
	f.reply(editReply)
	f.proposer.check(context.Background(), "blog")
	id := f.book(t).Proposals[0].ID
	// The template moves on before the proposal is applied.
	tpl, _ := focuspipeline.FindTemplate(f.dir, "blog")
	tpl.Stages[1].Instructions = "Something else."
	if _, err := focuspipeline.SaveTemplate(f.dir, "blog", tpl); err != nil {
		t.Fatal(err)
	}
	rec := focusRequest(t, f.handler, http.MethodPost, "/v1/focus/templates/proposals/"+id+"/apply", "", true)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "template_changed") {
		t.Fatalf("stale apply: %d %s", rec.Code, rec.Body.String())
	}
	rec = focusRequest(t, f.handler, http.MethodPost, "/v1/focus/templates/proposals/"+id+"/dismiss", "", true)
	if rec.Code != http.StatusOK || f.book(t).Proposals[0].State != focuspipeline.ProposalDismissed {
		t.Fatalf("dismiss: %d %s", rec.Code, rec.Body.String())
	}
	if rec := focusRequest(t, f.handler, http.MethodPost, "/v1/focus/templates/proposals/"+id+"/rollback", "", true); rec.Code != http.StatusConflict {
		t.Fatalf("rollback a dismissed one: %d", rec.Code)
	}
}

func TestTemplateProposalOnBuiltinMakesACopy(t *testing.T) {
	f := newProposalFixture(t)
	dev := focuspipeline.DevTemplate()
	f.evidence(t, "s1", focuspipeline.TemplateRef{ID: "dev", Hash: focuspipeline.TemplateHash(dev), Builtin: true})
	f.reply(`{"edits":[{"stage":"review","field":"fix_instructions","text":"Fix only the findings. Never write ^ in a revision.","evidence":["E2"]}]}`)
	f.proposer.sendText = func() bool { return true }
	f.proposer.check(context.Background(), "dev")
	if !strings.Contains(f.prompts[0], "use ~1") {
		t.Fatal("the same provider gets the person's words")
	}
	id := f.book(t).Proposals[0].ID
	rec := focusRequest(t, f.handler, http.MethodPost, "/v1/focus/templates/proposals/"+id+"/apply", "", true)
	var got struct {
		Copied   bool                           `json:"copied"`
		Template focuspipeline.Template         `json:"template"`
		Proposal focuspipeline.TemplateProposal `json:"proposal"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK || !got.Copied || got.Template.ID != "dev-custom" {
		t.Fatalf("apply: %d %s", rec.Code, rec.Body.String())
	}
	if got.Proposal.CopiedFrom != "dev" || got.Proposal.RollbackTo != 1 || got.Proposal.AppliedVersion != 2 {
		t.Fatalf("proposal = %+v", got.Proposal)
	}
	if builtin, _ := focuspipeline.FindTemplate(f.dir, "dev"); !builtin.Builtin || builtin.Stages[2].FixInstructions != "" {
		t.Fatal("the built-in template changed")
	}
	if rec := focusRequest(t, f.handler, http.MethodPut, "/v1/focus/template-default", `{"id":"dev-custom"}`, true); rec.Code != http.StatusOK {
		t.Fatalf("default: %d %s", rec.Code, rec.Body.String())
	}
	if focuspipeline.DefaultTemplateID(f.dir) != "dev-custom" {
		t.Fatal("default not set")
	}
	if rec := focusRequest(t, f.handler, http.MethodPut, "/v1/focus/template-default", `{"id":"nope"}`, true); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown default: %d", rec.Code)
	}

	// A second proposal about dev lands on the existing copy.
	f.evidence(t, "s2", focuspipeline.TemplateRef{ID: "dev", Hash: focuspipeline.TemplateHash(dev), Builtin: true})
	f.reply(`{"edits":[{"stage":"plan","field":"instructions","text":"Plan small.","evidence":["E1"]}]}`)
	f.proposer.check(context.Background(), "dev")
	b := f.book(t)
	second := b.Proposals[len(b.Proposals)-1]
	rec = focusRequest(t, f.handler, http.MethodPost, "/v1/focus/templates/proposals/"+second.ID+"/apply", "", true)
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK || got.Copied || got.Template.ID != "dev-custom" || got.Proposal.RollbackTo != 2 {
		t.Fatalf("second apply: %d %s", rec.Code, rec.Body.String())
	}
}

func TestTemplateProposalAutoApply(t *testing.T) {
	f := newProposalFixture(t)
	f.saveBlog(t)
	if rec := focusRequest(t, f.handler, http.MethodPut, "/v1/focus/templates/dev/auto-apply", `{"enabled":true}`, true); rec.Code != http.StatusBadRequest {
		t.Fatalf("built-in auto: %d", rec.Code)
	}
	if rec := focusRequest(t, f.handler, http.MethodPut, "/v1/focus/templates/nope/auto-apply", `{"enabled":true}`, true); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown auto: %d", rec.Code)
	}
	if rec := focusRequest(t, f.handler, http.MethodPut, "/v1/focus/templates/blog/auto-apply", `{"enabled":true}`, false); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin auto: %d", rec.Code)
	}
	if rec := focusRequest(t, f.handler, http.MethodPut, "/v1/focus/templates/blog/auto-apply", `{"enabled":true}`, true); rec.Code != http.StatusOK {
		t.Fatalf("auto: %d %s", rec.Code, rec.Body.String())
	}
	f.evidence(t, "s1", blogRef(t, f.dir))
	f.reply(editReply)
	f.proposer.check(context.Background(), "blog")
	p := f.book(t).Proposals[0]
	if p.State != focuspipeline.ProposalApplied || p.DecidedBy != focuspipeline.ProposalByAuto {
		t.Fatalf("auto proposal = %+v", p)
	}
	if len(f.notified) != 1 || !strings.Contains(f.notified[0], "is now v2") {
		t.Fatalf("notified = %v", f.notified)
	}
	rec := focusRequest(t, f.handler, http.MethodGet, "/v1/focus/templates/proposals", "", true)
	if !strings.Contains(rec.Body.String(), `"auto":{"blog":true}`) {
		t.Fatalf("list: %s", rec.Body.String())
	}
}

func TestTemplateProposerStartAndKick(t *testing.T) {
	f := newProposalFixture(t)
	f.saveBlog(t)
	f.evidence(t, "s1", blogRef(t, f.dir))
	f.reply(editReply)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.proposer.start(ctx)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if b, _ := f.proposer.store().Read(); len(b.Proposals) == 1 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the start-up look made no proposal")
}

func TestTemplateProposalRoutesWithoutProposer(t *testing.T) {
	h, _, _ := newFocusTemplateEditFixture(t, nil)
	for _, path := range []string{"/v1/focus/templates/proposals/x/apply", "/v1/focus/templates/proposals/x/dismiss", "/v1/focus/templates/proposals/x/rollback"} {
		if rec := focusRequest(t, h, http.MethodPost, path, "", true); rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s: %d", path, rec.Code)
		}
	}
	if rec := focusRequest(t, h, http.MethodGet, "/v1/focus/templates/proposals", "", true); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("list: %d", rec.Code)
	}
}

func TestFocusHarnessSendsText(t *testing.T) {
	cfg := config.Config{}
	cfg.LLMConfig = config.LLMConfig{
		LLMProviders: map[string]config.LLMProviderSettings{
			"a": {Kind: "anthropic", APIKey: "k"},
			"b": {Kind: "openai", APIKey: "k"},
		},
		LLMTiers: map[string]config.LLMTierBinding{
			"heavy":    {Provider: "a", Model: "m"},
			"standard": {Provider: "b", Model: "m"},
		},
		LLMDefaultTier:  "heavy",
		LLMRoleDefaults: map[string]string{"focus_harness": "heavy"},
	}
	if !focusHarnessSendsText(cfg)() {
		t.Fatal("same alias sends text")
	}
	cfg.LLMRoleDefaults["focus_harness"] = "standard"
	if focusHarnessSendsText(cfg)() {
		t.Fatal("another alias keeps the words back")
	}
	cfg.LLMRoleDefaults = map[string]string{}
	if focusHarnessSendsText(cfg)() {
		t.Fatal("no role tier keeps the words back")
	}
}

func TestFocusCreateUsesTheDefaultTemplate(t *testing.T) {
	f := newWorktreeFixture(t)
	h := newFocusPipelineHandler(f.store, f.c, nil, zerolog.Nop())
	dir := focusTemplateDir(f.store)
	copyOfDev := focuspipeline.DevTemplate()
	copyOfDev.ID, copyOfDev.Builtin = "dev-custom", false
	if _, err := focuspipeline.SaveTemplate(dir, "", copyOfDev); err != nil {
		t.Fatal(err)
	}
	if err := focuspipeline.SetDefaultTemplate(dir, "dev-custom"); err != nil {
		t.Fatal(err)
	}
	create := func(body string) focuspipeline.Pipeline {
		t.Helper()
		rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", body, true)
		var out struct {
			Pipeline focuspipeline.Pipeline `json:"pipeline"`
		}
		decodeInto(t, rec, &out)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
		}
		return out.Pipeline
	}
	if p := create(`{"goal":"g","cwd":` + jsonString(f.repo) + `}`); p.Template != "dev-custom" {
		t.Fatalf("no template named: %q", p.Template)
	}
	if p := create(`{"goal":"g","cwd":` + jsonString(f.repo) + `,"template":"dev"}`); p.Template != "dev" && p.Template != "" {
		t.Fatalf("dev named: %q", p.Template)
	}
	rec := focusRequest(t, h, http.MethodGet, "/v1/focus/templates", "", true)
	var listed struct {
		Default string `json:"default"`
	}
	decodeInto(t, rec, &listed)
	if listed.Default != "dev-custom" {
		t.Fatalf("templates list default = %q", listed.Default)
	}
}

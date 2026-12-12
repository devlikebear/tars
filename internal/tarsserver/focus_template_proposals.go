package tarsserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/devmemory"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/ops"
	"github.com/devlikebear/tars/internal/session"
	"github.com/devlikebear/tars/pkg/llm"
	"github.com/rs/zerolog"
)

// Template proposals (focuspipeline/template_proposal.go,
// docs/decisions/focus-first-autonomy.md §7b, phase 3b):
//
//	GET  /v1/focus/templates/proposals                      → {proposals: newest first, pending: {template: n}, auto: {template: bool}, default}
//	POST /v1/focus/templates/proposals/{id}/apply           {edits?: [{stage, field, text}]} → {proposal, template, version, copied?}
//	POST /v1/focus/templates/proposals/{id}/dismiss         → {proposal}
//	POST /v1/focus/templates/proposals/{id}/rollback        → {proposal, template, version}
//	PUT  /v1/focus/templates/{id}/auto-apply                {enabled} → {id, auto_apply}
//	PUT  /v1/focus/default-template                         {id} → {default}
//
// All are admin routes (none is in the user or phone table): applying writes
// a template, and reading shows the person's words.
//
// When 3a's recorder writes an ended pipeline's evidence, the proposer looks
// at that template. Go decides whether a proposal is due
// (focuspipeline.TemplateProposalDue: the evidence has items, ran the
// template's current version, was never read before, and no proposal of the
// template waits for a person). Only then the focus_harness role is asked
// one decision-only question; the server keeps the edits
// ValidateTemplateEdits accepts and checks the result with
// PrepareTemplateSave. A template set to apply its proposals automatically
// gets the new version at once and the person one line.

// focusTemplateProposalSource names the model call in usage and the audit.
const focusTemplateProposalSource = "focus_template_proposal"

// templateProposalMaxAge is how old evidence may be and still be proposed
// from.
const templateProposalMaxAge = 30 * 24 * time.Hour

// templateProposalCallsPerPass bounds the model calls one look at a
// template makes (evidence that teaches nothing is read and passed over).
const templateProposalCallsPerPass = 3

// templateProposer proposes template edits from evidence and applies them.
type templateProposer struct {
	workspace string
	llm       focusHarnessLLM
	// sendText says whether the person's words may go to the model: only
	// when the focus_harness role runs on the provider chat uses (their
	// words already went there).
	sendText func() bool
	// memoryEvidence is the confirmed development memory of a repository
	// as evidence items (memory:<id>, decision M9); nil, or nil items while
	// development memory is off.
	memoryEvidence func(repo string) []focuspipeline.TemplateEvidenceItem
	notify         func(context.Context, notificationEvent)
	audit          func(ops.AutomationAuditEntry)
	logger         zerolog.Logger
	now            func() time.Time
	timeout        time.Duration

	ctx     context.Context
	mu      sync.Mutex
	queued  map[string]bool
	wake    chan struct{}
	applyMu sync.Mutex
}

func newTemplateProposer(workspace string, harness focusHarnessLLM, logger zerolog.Logger) *templateProposer {
	return &templateProposer{
		workspace: workspace, llm: harness, logger: logger, now: time.Now, timeout: focusHarnessTimeout,
		queued: map[string]bool{}, wake: make(chan struct{}, 1), ctx: context.Background(),
	}
}

func (tp *templateProposer) templatesDir() string {
	return filepath.Join(tp.workspace, focuspipeline.TemplateDirName)
}

func (tp *templateProposer) store() focuspipeline.TemplateProposalStore {
	return focuspipeline.OpenTemplateProposals(filepath.Join(tp.workspace, "_shared"))
}

// kick asks for a look at template id. It never blocks.
func (tp *templateProposer) kick(id string) {
	if tp == nil || id == "" {
		return
	}
	tp.mu.Lock()
	tp.queued[id] = true
	tp.mu.Unlock()
	select {
	case tp.wake <- struct{}{}:
	default:
	}
}

func (tp *templateProposer) take() []string {
	tp.mu.Lock()
	defer tp.mu.Unlock()
	out := make([]string, 0, len(tp.queued))
	for id := range tp.queued {
		out = append(out, id)
	}
	sort.Strings(out)
	tp.queued = map[string]bool{}
	return out
}

// start looks at every template with evidence once, then at each one
// kicked, one at a time, until ctx ends.
func (tp *templateProposer) start(ctx context.Context) {
	if tp == nil || tp.workspace == "" {
		return
	}
	tp.ctx = ctx
	entries, _ := os.ReadDir(filepath.Join(tp.workspace, "_shared", focusTemplateEvidenceDirName))
	for _, e := range entries {
		if e.IsDir() {
			tp.kick(e.Name())
		}
	}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-tp.wake:
			}
			for _, id := range tp.take() {
				if ctx.Err() != nil {
					return
				}
				tp.check(ctx, id)
			}
		}
	}()
}

// currentRef is what a template is now: a user template's recorded
// version, a built-in one's present build.
func (tp *templateProposer) currentRef(t focuspipeline.Template) focuspipeline.TemplateRef {
	ref := focuspipeline.TemplateRef{ID: t.ID, Hash: focuspipeline.TemplateHash(t), Builtin: t.Builtin}
	if !t.Builtin {
		ref.Version = focuspipeline.CurrentTemplateVersion(tp.templatesDir(), t)
	}
	return ref
}

// check proposes from template id's newest due evidence, passing over
// evidence that teaches nothing, up to templateProposalCallsPerPass calls.
func (tp *templateProposer) check(ctx context.Context, id string) {
	if tp.llm == nil {
		return
	}
	tpl, ok := focuspipeline.FindTemplate(tp.templatesDir(), id)
	if !ok || tpl.ID != id {
		return
	}
	evidence := readTemplateEvidence(tp.workspace, id)
	sort.SliceStable(evidence, func(i, j int) bool { return evidence[i].Ended.After(evidence[j].Ended) })
	stats := focuspipeline.TemplateStats(evidence)
	for calls := 0; calls < templateProposalCallsPerPass; {
		book, err := tp.store().Read()
		if err != nil {
			tp.logger.Warn().Err(err).Msg("focus: read template proposals")
			return
		}
		current := tp.currentRef(tpl)
		pending := book.PendingFor(id)
		var due *focuspipeline.TemplateEvidence
		for i := range evidence {
			ev := evidence[i]
			if tp.now().Sub(ev.Ended) > templateProposalMaxAge {
				break
			}
			if focuspipeline.TemplateProposalDue(ev, current, book.WasConsidered(id, ev.SessionID), pending) {
				due = &ev
				break
			}
		}
		if due == nil {
			return
		}
		calls++
		created, err := tp.propose(ctx, tpl, *due, rowFor(stats, due.Template), book)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			tp.logger.Info().Err(err).Str("template", id).Msg("focus: template proposal not made")
		}
		if created {
			return
		}
	}
}

func rowFor(stats []focuspipeline.TemplateVersionStats, ref focuspipeline.TemplateRef) *focuspipeline.TemplateVersionStats {
	for i := range stats {
		if stats[i].Version == ref.Version && (ref.Version > 0 || stats[i].Hash == ref.Hash) {
			row := stats[i]
			return &row
		}
	}
	return nil
}

// propose asks the model about one pipeline's evidence and records what
// came of it. It reports whether a proposal was made.
func (tp *templateProposer) propose(ctx context.Context, tpl focuspipeline.Template, ev focuspipeline.TemplateEvidence, stats *focuspipeline.TemplateVersionStats, book focuspipeline.TemplateProposalBook) (bool, error) {
	callCtx, cancel := context.WithTimeout(ctx, tp.timeout)
	defer cancel()
	known, lines := book.Known(tpl.ID)
	sendText := tp.sendText != nil && tp.sendText()
	recorded := ev
	ev = tp.withMemory(recorded)
	prompt := focuspipeline.TemplateProposalPrompt(tpl.WithoutBots(), ev, stats, sendText, lines)
	consider := func(outcome string) {
		_, _ = tp.store().Update(func(b *focuspipeline.TemplateProposalBook) error {
			b.Consider(tpl.ID, ev.SessionID, outcome, tp.now())
			return nil
		})
	}
	edits, summary, err := tp.ask(callCtx, prompt)
	if err != nil {
		if ctx.Err() == nil {
			consider(focuspipeline.ConsideredFailed)
			tp.auditProposal(tpl.ID, "", "failed", map[string]any{"session": ev.SessionID})
		}
		return false, err
	}
	// A memory: id counts only when the memory is still in the store now
	// (one forgotten or put in the repository during the call is gone).
	ev = tp.withMemory(recorded)
	kept, dropped := focuspipeline.ValidateTemplateEdits(edits, ev, tpl, known)
	if len(kept) > 0 {
		if err := tp.checkSavable(tpl, kept); err != nil {
			kept, dropped = nil, append(dropped, focuspipeline.TemplateEditDrop{Reason: "invalid_template"})
		}
	}
	details := map[string]any{"session": ev.SessionID, "proposed": len(edits), "dropped": len(dropped)}
	if len(kept) == 0 {
		consider(focuspipeline.ConsideredNoEdits)
		tp.auditProposal(tpl.ID, "", "no_edits", details)
		return false, nil
	}
	now := tp.now().UTC()
	proposal := focuspipeline.TemplateProposal{
		ID: focuspipeline.TemplateProposalID(tpl.ID, ev.SessionID), TemplateID: tpl.ID, Base: ev.Template,
		SessionID: ev.SessionID, Goal: ev.Goal, Summary: clipText(summary, 300), Edits: kept,
		Evidence: focuspipeline.CitedEvidence(ev, kept), Stats: stats, State: focuspipeline.ProposalPending, CreatedAt: now,
	}
	if _, err := tp.store().Update(func(b *focuspipeline.TemplateProposalBook) error {
		if b.Find(proposal.ID) >= 0 || b.PendingFor(tpl.ID) {
			return errors.New("a proposal of this template is already waiting")
		}
		b.Proposals = append(b.Proposals, proposal)
		b.Consider(tpl.ID, ev.SessionID, proposal.ID, now)
		return nil
	}); err != nil {
		return false, err
	}
	details["edits"] = len(kept)
	tp.auditProposal(tpl.ID, proposal.ID, "proposed", details)
	if !tpl.Builtin && focuspipeline.TemplateAutoApply(tp.templatesDir(), tpl.ID) {
		applied, _, version, _, err := tp.apply(proposal.ID, focuspipeline.ProposalByAuto, nil)
		if err == nil {
			tp.tell(fmt.Sprintf("Template %s is now v%d", applied.AppliedTo, version.N), applied.Summary)
			return true, nil
		}
		tp.logger.Info().Err(err).Str("proposal", proposal.ID).Msg("focus: automatic template proposal not applied")
	}
	tp.tell("Template proposal for "+templateDisplayName(tpl), proposal.Summary)
	return true, nil
}

// withMemory is ev with its repository's development memory added as
// evidence items, read now. ev itself is not changed.
func (tp *templateProposer) withMemory(ev focuspipeline.TemplateEvidence) focuspipeline.TemplateEvidence {
	if tp.memoryEvidence == nil || ev.Repo == "" {
		return ev
	}
	items := tp.memoryEvidence(ev.Repo)
	if len(items) == 0 {
		return ev
	}
	ev.Items = append(append([]focuspipeline.TemplateEvidenceItem(nil), ev.Items...), items...)
	return ev
}

// devMemoryEvidence is the proposer's memoryEvidence: nothing while
// development memory is off; else the repository's confirmed pitfall and
// convention memories whose text came from a tool of the focus_harness
// model's vendor (decision M3: a memory goes to its own vendor only).
func devMemoryEvidence(turns *devMemoryTurns, cfg config.Config) func(repo string) []focuspipeline.TemplateEvidenceItem {
	return func(repo string) []focuspipeline.TemplateEvidenceItem {
		if turns == nil || !turns.enabled.Load() || repo == "" {
			return nil
		}
		tier := strings.TrimSpace(cfg.LLMRoleDefaults[string(llm.RoleFocusHarness)])
		if tier == "" {
			tier = "heavy"
		}
		resolved, err := config.ResolveLLMTier(&cfg, tier)
		if err != nil {
			return nil
		}
		items, err := devmemory.EvidenceItems(turns.workspace, repo, func(tool devmemory.Tool) bool {
			return devmemory.SameVendor(tool, resolved.Kind, resolved.BaseURL)
		})
		if err != nil {
			return nil
		}
		return items
	}
}

// devMemoryEvidenceRepo is the evidence recorder's repoOf: the main
// checkout of the pipeline's folder while development memory is on, ""
// otherwise (the evidence file stays as it was).
func devMemoryEvidenceRepo(turns *devMemoryTurns, sessions *session.Store) func(p focuspipeline.Pipeline) string {
	return func(p focuspipeline.Pipeline) string {
		if turns == nil || !turns.enabled.Load() || sessions == nil || turns.topLevel == nil {
			return ""
		}
		sess, err := sessions.Get(p.SessionID)
		if err != nil {
			return ""
		}
		dir := sess.CurrentDir
		if sess.Worktree != nil && sess.Worktree.SourceDir != "" {
			dir = sess.Worktree.SourceDir
		}
		if strings.TrimSpace(dir) == "" {
			return ""
		}
		root, ok := turns.topLevel(dir)
		if !ok {
			return ""
		}
		return root
	}
}

func templateDisplayName(t focuspipeline.Template) string {
	if t.Name != "" {
		return fmt.Sprintf("%s (%s)", t.Name, t.ID)
	}
	return t.ID
}

func clipText(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + "…"
}

// checkSavable applies edits to the template that applying would write and
// checks the result as a save would, writing nothing.
func (tp *templateProposer) checkSavable(tpl focuspipeline.Template, edits []focuspipeline.TemplateEdit) error {
	next, err := focuspipeline.ApplyTemplateEdits(tpl, edits)
	if err != nil {
		return err
	}
	if !focuspipeline.SameShape(tpl, next) {
		return errors.New("the edits change the template's shape")
	}
	original := tpl.ID
	if tpl.Builtin {
		original, next.ID = "", tpl.ID+"-custom"
		if existing, ok := focuspipeline.FindTemplate(tp.templatesDir(), next.ID); ok && !existing.Builtin {
			original = existing.ID
		}
	}
	_, err = focuspipeline.PrepareTemplateSave(tp.templatesDir(), original, next)
	return err
}

// ask asks for the edits, and once more when the reply is not the JSON
// asked for.
func (tp *templateProposer) ask(ctx context.Context, prompt string) ([]focuspipeline.TemplateEditReply, string, error) {
	reply, err := tp.llm(ctx, prompt)
	if err != nil {
		return nil, "", err
	}
	edits, summary, err := focuspipeline.ParseTemplateProposalReply(reply)
	if err == nil {
		return edits, summary, nil
	}
	if reply, err = tp.llm(ctx, prompt+fmt.Sprintf(focusHarnessReask, err)); err != nil {
		return nil, "", err
	}
	return focuspipeline.ParseTemplateProposalReply(reply)
}

func (tp *templateProposer) tell(title, message string) {
	if tp.notify == nil {
		return
	}
	evt := newNotificationEvent(focusNotifyCategory, "info", title, message)
	evt.OpenPath = "/console/focus/templates"
	tp.notify(tp.ctx, evt)
}

func (tp *templateProposer) auditProposal(template, proposal, result string, details map[string]any) {
	if tp.audit == nil {
		return
	}
	if details == nil {
		details = map[string]any{}
	}
	details["template"] = template
	if proposal != "" {
		details["proposal"] = proposal
	}
	tp.audit(ops.AutomationAuditEntry{
		Actor: focusTemplateProposalSource, Action: "focus_template_proposal", Result: result, Details: details,
	})
}

// Errors the routes answer with 409.
var (
	errProposalNotPending = errors.New("the proposal is not waiting for a decision")
	errProposalNotApplied = errors.New("the proposal is not applied")
	errProposalMovedOn    = errors.New("the template has a newer version than this proposal made; restore a version from the versions list instead")
	errProposalNoPrevious = errors.New("there is no version before this proposal to go back to")
)

// editOverride is a person's own text for one edit ("edit and apply").
type editOverride struct {
	Stage focuspipeline.StageID `json:"stage"`
	Field string                `json:"field"`
	Text  string                `json:"text"`
}

// apply writes proposal id's edits (with the person's own text where given)
// as a new version. A proposal about a built-in template is written to its
// copy, <id>-custom, made first when there is none (copied reports that).
func (tp *templateProposer) apply(id, by string, overrides []editOverride) (focuspipeline.TemplateProposal, focuspipeline.Template, focuspipeline.TemplateVersion, bool, error) {
	tp.applyMu.Lock()
	defer tp.applyMu.Unlock()
	var none focuspipeline.TemplateProposal
	book, err := tp.store().Read()
	if err != nil {
		return none, focuspipeline.Template{}, focuspipeline.TemplateVersion{}, false, err
	}
	i := book.Find(id)
	if i < 0 {
		return none, focuspipeline.Template{}, focuspipeline.TemplateVersion{}, false, errProposalNotFound
	}
	p := book.Proposals[i]
	if !p.Pending() {
		return none, focuspipeline.Template{}, focuspipeline.TemplateVersion{}, false, errProposalNotPending
	}
	edits, edited, err := withOverrides(p.Edits, overrides)
	if err != nil {
		return none, focuspipeline.Template{}, focuspipeline.TemplateVersion{}, false, err
	}
	dir := tp.templatesDir()
	tpl, ok := focuspipeline.FindTemplate(dir, p.TemplateID)
	if !ok {
		return none, focuspipeline.Template{}, focuspipeline.TemplateVersion{}, false, fmt.Errorf("%w: the template is gone", focuspipeline.ErrProposalStale)
	}
	target, original, copiedFrom, copied, rollbackTo := tpl, tpl.ID, "", false, 0
	if tpl.Builtin {
		copiedFrom = tpl.ID
		copyID := tpl.ID + "-custom"
		if existing, ok := focuspipeline.FindTemplate(dir, copyID); ok && !existing.Builtin {
			target, original = existing, existing.ID
		} else {
			fresh := tpl
			fresh.ID, fresh.Builtin, fresh.Source = copyID, false, ""
			saved, v, err := focuspipeline.SaveTemplateVersioned(dir, "", fresh)
			if err != nil {
				return none, focuspipeline.Template{}, focuspipeline.TemplateVersion{}, false, err
			}
			target, original, copied, rollbackTo = saved, saved.ID, true, v.N
		}
	}
	if rollbackTo == 0 {
		if ref, err := focuspipeline.EnsureTemplateVersion(dir, target, tp.now()); err == nil {
			rollbackTo = ref.Version
		}
	}
	next, err := focuspipeline.ApplyTemplateEdits(target, edits)
	if err != nil {
		return none, focuspipeline.Template{}, focuspipeline.TemplateVersion{}, copied, err
	}
	if !focuspipeline.SameShape(target, next) {
		return none, focuspipeline.Template{}, focuspipeline.TemplateVersion{}, copied, errors.New("the edits change the template's shape")
	}
	saved, version, err := focuspipeline.SaveTemplateFromProposal(dir, original, next, p.ID)
	if err != nil {
		return none, focuspipeline.Template{}, focuspipeline.TemplateVersion{}, copied, err
	}
	now := tp.now().UTC()
	updated, err := tp.store().Update(func(b *focuspipeline.TemplateProposalBook) error {
		j := b.Find(id)
		if j < 0 {
			return errProposalNotFound
		}
		q := &b.Proposals[j]
		q.State, q.DecidedAt, q.DecidedBy = focuspipeline.ProposalApplied, &now, by
		q.AppliedTo, q.AppliedVersion, q.RollbackTo, q.CopiedFrom, q.Edited = saved.ID, version.N, rollbackTo, copiedFrom, edited
		q.Edits = edits
		return nil
	})
	if err != nil {
		return none, saved, version, copied, err
	}
	out := updated.Proposals[updated.Find(id)]
	tp.auditProposal(p.TemplateID, id, "applied", map[string]any{"by": by, "applied_to": saved.ID, "version": version.N, "edited": edited, "copied": copied})
	tp.kick(p.TemplateID)
	return out, saved, version, copied, nil
}

var errProposalNotFound = errors.New("unknown template proposal")

// withOverrides puts a person's own text into the edits it names. The text
// keeps the rules a model's does, citations aside: they stay the model's.
func withOverrides(edits []focuspipeline.TemplateEdit, overrides []editOverride) ([]focuspipeline.TemplateEdit, bool, error) {
	out := append([]focuspipeline.TemplateEdit(nil), edits...)
	edited := false
	for _, o := range overrides {
		found := false
		for i := range out {
			if out[i].Stage != o.Stage || out[i].Field != o.Field {
				continue
			}
			found = true
			text := strings.TrimSpace(o.Text)
			switch {
			case text == "":
				return nil, false, errors.New("an edit's text cannot be empty")
			case len(text) > 4000:
				return nil, false, errors.New("an edit's text is longer than 4000 bytes")
			case strings.Contains(text, "<focus-") || strings.Contains(text, "</focus-"):
				return nil, false, errors.New(`an edit's text cannot contain "<focus-"`)
			}
			if text != out[i].After {
				out[i].After, edited = text, true
			}
		}
		if !found {
			return nil, false, fmt.Errorf("the proposal has no edit of stage %q %s", o.Stage, o.Field)
		}
	}
	return out, edited, nil
}

// dismiss records that a person turned proposal id down; its lesson stays
// known, so it is not proposed again.
func (tp *templateProposer) dismiss(id string) (focuspipeline.TemplateProposal, error) {
	tp.applyMu.Lock()
	defer tp.applyMu.Unlock()
	now := tp.now().UTC()
	var out focuspipeline.TemplateProposal
	_, err := tp.store().Update(func(b *focuspipeline.TemplateProposalBook) error {
		i := b.Find(id)
		if i < 0 {
			return errProposalNotFound
		}
		if !b.Proposals[i].Pending() {
			return errProposalNotPending
		}
		b.Proposals[i].State, b.Proposals[i].DecidedAt, b.Proposals[i].DecidedBy = focuspipeline.ProposalDismissed, &now, focuspipeline.ProposalByDesk
		out = b.Proposals[i]
		return nil
	})
	if err != nil {
		return out, err
	}
	tp.auditProposal(out.TemplateID, id, "dismissed", nil)
	tp.kick(out.TemplateID)
	return out, nil
}

// rollback restores the version before applied proposal id as a new
// version, while the template is still at the version applying made.
func (tp *templateProposer) rollback(id string) (focuspipeline.TemplateProposal, focuspipeline.Template, focuspipeline.TemplateVersion, error) {
	tp.applyMu.Lock()
	defer tp.applyMu.Unlock()
	var none focuspipeline.TemplateProposal
	book, err := tp.store().Read()
	if err != nil {
		return none, focuspipeline.Template{}, focuspipeline.TemplateVersion{}, err
	}
	i := book.Find(id)
	if i < 0 {
		return none, focuspipeline.Template{}, focuspipeline.TemplateVersion{}, errProposalNotFound
	}
	p := book.Proposals[i]
	if p.State != focuspipeline.ProposalApplied {
		return none, focuspipeline.Template{}, focuspipeline.TemplateVersion{}, errProposalNotApplied
	}
	if p.RollbackTo < 1 {
		return none, focuspipeline.Template{}, focuspipeline.TemplateVersion{}, errProposalNoPrevious
	}
	dir := tp.templatesDir()
	if cur, ok := focuspipeline.FindTemplate(dir, p.AppliedTo); !ok || focuspipeline.CurrentTemplateVersion(dir, cur) != p.AppliedVersion {
		return none, focuspipeline.Template{}, focuspipeline.TemplateVersion{}, errProposalMovedOn
	}
	saved, version, err := focuspipeline.RestoreTemplateVersion(dir, p.AppliedTo, p.RollbackTo, nil)
	if err != nil {
		return none, focuspipeline.Template{}, focuspipeline.TemplateVersion{}, err
	}
	now := tp.now().UTC()
	updated, err := tp.store().Update(func(b *focuspipeline.TemplateProposalBook) error {
		j := b.Find(id)
		if j < 0 {
			return errProposalNotFound
		}
		b.Proposals[j].State, b.Proposals[j].RolledBackVersion = focuspipeline.ProposalRolledBack, version.N
		b.Proposals[j].DecidedAt = &now
		return nil
	})
	if err != nil {
		return none, saved, version, err
	}
	tp.auditProposal(p.TemplateID, id, "rolled_back", map[string]any{"applied_to": p.AppliedTo, "version": version.N})
	return updated.Proposals[updated.Find(id)], saved, version, nil
}

// focusHarnessSendsText reports whether the focus_harness role runs on the
// provider pool alias chat uses: only then may the person's words go to it
// (they already went there in chat). The same rule as initiative's text.
func focusHarnessSendsText(cfg config.Config) func() bool {
	return func() bool {
		chat := chatProviderAlias(cfg)
		tier := strings.TrimSpace(cfg.LLMRoleDefaults[string(llm.RoleFocusHarness)])
		if tier == "" || chat == "" {
			return false
		}
		resolved, err := config.ResolveLLMTier(&cfg, tier)
		return err == nil && resolved.ProviderAlias == chat
	}
}

// --- routes ---

type focusTemplateProposalsView struct {
	Proposals []focuspipeline.TemplateProposal `json:"proposals"`
	Pending   map[string]int                   `json:"pending"`
	Auto      map[string]bool                  `json:"auto"`
	Default   string                           `json:"default"`
}

func (a *focusTemplateEditAPI) proposals(w http.ResponseWriter, r *http.Request) {
	if !requireFocusTemplateAdmin(w, r) {
		return
	}
	if a.proposer == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "template proposals are unavailable"})
		return
	}
	book, err := a.proposer.store().Read()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	view := focusTemplateProposalsView{
		Proposals: []focuspipeline.TemplateProposal{}, Pending: map[string]int{}, Auto: map[string]bool{},
		Default: focuspipeline.DefaultTemplateID(a.dir()),
	}
	for i := len(book.Proposals) - 1; i >= 0; i-- {
		p := book.Proposals[i]
		view.Proposals = append(view.Proposals, p)
		if p.Pending() {
			view.Pending[p.TemplateID]++
		}
	}
	templates, _ := focuspipeline.LoadTemplates(a.dir())
	for _, t := range templates {
		if !t.Builtin && focuspipeline.TemplateAutoApply(a.dir(), t.ID) {
			view.Auto[t.ID] = true
		}
	}
	writeJSON(w, http.StatusOK, view)
}

func writeProposalError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errProposalNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
	case errors.Is(err, errProposalNotPending), errors.Is(err, errProposalNotApplied):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error(), "code": "not_pending"})
	case errors.Is(err, errProposalMovedOn):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error(), "code": "moved_on"})
	case errors.Is(err, errProposalNoPrevious):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error(), "code": "no_previous"})
	case errors.Is(err, focuspipeline.ErrProposalStale):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error(), "code": "template_changed"})
	default:
		writeTemplateError(w, err)
	}
}

type focusProposalApplyRequest struct {
	Edits []editOverride `json:"edits,omitempty"`
}

func (a *focusTemplateEditAPI) applyProposal(w http.ResponseWriter, r *http.Request) {
	if !requireFocusTemplateAdmin(w, r) || !a.proposerReady(w) {
		return
	}
	var req focusProposalApplyRequest
	if r.ContentLength != 0 && !decodeJSONBody(w, r, &req) {
		return
	}
	p, saved, version, copied, err := a.proposer.apply(r.PathValue("id"), focuspipeline.ProposalByDesk, req.Edits)
	if err != nil {
		writeProposalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"proposal": p, "template": saved, "version": version, "copied": copied})
}

func (a *focusTemplateEditAPI) dismissProposal(w http.ResponseWriter, r *http.Request) {
	if !requireFocusTemplateAdmin(w, r) || !a.proposerReady(w) {
		return
	}
	p, err := a.proposer.dismiss(r.PathValue("id"))
	if err != nil {
		writeProposalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"proposal": p})
}

func (a *focusTemplateEditAPI) rollbackProposal(w http.ResponseWriter, r *http.Request) {
	if !requireFocusTemplateAdmin(w, r) || !a.proposerReady(w) {
		return
	}
	p, saved, version, err := a.proposer.rollback(r.PathValue("id"))
	if err != nil {
		writeProposalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"proposal": p, "template": saved, "version": version})
}

func (a *focusTemplateEditAPI) proposerReady(w http.ResponseWriter) bool {
	if a.proposer != nil {
		return true
	}
	writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "template proposals are unavailable"})
	return false
}

type focusAutoApplyRequest struct {
	Enabled bool `json:"enabled"`
}

func (a *focusTemplateEditAPI) autoApply(w http.ResponseWriter, r *http.Request) {
	if !requireFocusTemplateAdmin(w, r) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	tpl, ok := focuspipeline.FindTemplate(a.dir(), id)
	if !ok || id == "" {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown focus template"})
		return
	}
	if tpl.Builtin {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "a built-in template cannot apply proposals by itself: its first proposal makes a copy"})
		return
	}
	var req focusAutoApplyRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if err := focuspipeline.SetTemplateAutoApply(a.dir(), id, req.Enabled); err != nil {
		writeTemplateError(w, err)
		return
	}
	if a.proposer != nil {
		a.proposer.auditProposal(id, "", "auto_apply", map[string]any{"enabled": req.Enabled})
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "auto_apply": req.Enabled})
}

type focusDefaultTemplateRequest struct {
	ID string `json:"id"`
}

func (a *focusTemplateEditAPI) setDefaultTemplate(w http.ResponseWriter, r *http.Request) {
	if !requireFocusTemplateAdmin(w, r) {
		return
	}
	var req focusDefaultTemplateRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	if err := focuspipeline.SetDefaultTemplate(a.dir(), req.ID); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"default": focuspipeline.DefaultTemplateID(a.dir())})
}

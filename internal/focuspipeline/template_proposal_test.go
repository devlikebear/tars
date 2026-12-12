package focuspipeline

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func proposalTemplate() Template {
	return Template{ID: "blog", Name: "Blog", Stages: []TemplateStage{
		{ID: "plan", Instructions: "Plan the post."},
		{ID: "draft", Kind: StageBuild},
		{ID: "edit", Kind: StageReview, Instructions: "Check the facts."},
	}}
}

func proposalEvidence() TemplateEvidence {
	return TemplateEvidence{
		SessionID: "s1", Template: TemplateRef{ID: "blog", Version: 2, Hash: "h2"}, Goal: "write a post", End: EvidenceEndStopped,
		Retries: 3, Items: []TemplateEvidenceItem{
			{ID: "E1", Kind: TemplateEvidenceVerifyFailure, Stage: "draft", Command: "make lint", ExitCode: 2},
			{ID: "E2", Kind: TemplateEvidenceSaid, Text: "use ~1, never ^"},
			{ID: "E3", Kind: TemplateEvidenceDevFinding, Title: "my own words", Stage: "edit"},
		},
	}
}

func TestParseTemplateProposalReply(t *testing.T) {
	edits, summary, err := ParseTemplateProposalReply("```json\n" +
		`{"edits":[{"stage":"edit","field":"instructions","text":"x","evidence":["E1"],"why":"w","kind":"build"}],"summary":" s "}` + "\n```")
	if err != nil || summary != "s" || len(edits) != 1 || edits[0].Extra["kind"] == nil {
		t.Fatalf("parse = %+v %q %v", edits, summary, err)
	}
	for _, bad := range []string{"no json", `{"summary":"x"}`, `{"edits":"x"}`} {
		if _, _, err := ParseTemplateProposalReply(bad); !errors.Is(err, ErrInvalidProposalReply) {
			t.Fatalf("%q: %v", bad, err)
		}
	}
}

func TestValidateTemplateEdits(t *testing.T) {
	tpl, ev := proposalTemplate(), proposalEvidence()
	long := strings.Repeat("a", maxTemplateInstruction+1)
	known := map[string]bool{TemplateEditKey("plan", FieldInstructions, "Plan the post.", "Plan the post.\nOld lesson."): true}
	edits := []TemplateEditReply{
		{Stage: "edit", Field: FieldInstructions, Text: "Check the facts.\nRun make lint first.", Evidence: []string{"E1", "E9", "E1"}, Why: "lint\nfailed"},
		{Stage: "edit", Field: FieldInstructions, Text: "again", Evidence: []string{"E1"}},                                            // duplicate
		{Stage: "draft", Field: FieldFixInstructions, Text: "fix", Evidence: []string{"E1"}},                                          // build kind has no fix
		{Stage: "draft", Field: "label", Text: "x", Evidence: []string{"E1"}},                                                         // not instructions
		{Stage: "gone", Field: FieldInstructions, Text: "x", Evidence: []string{"E1"}},                                                // unknown stage
		{Stage: "plan", Field: FieldInstructions, Text: "x", Evidence: []string{"E9"}},                                                // no evidence
		{Stage: "plan", Field: FieldInstructions, Text: long, Evidence: []string{"E1"}},                                               // too long
		{Stage: "plan", Field: FieldInstructions, Text: "<focus-plan>", Evidence: []string{"E1"}},                                     // markup
		{Stage: "plan", Field: FieldInstructions, Text: " Plan the post. ", Evidence: []string{"E1"}},                                 // unchanged
		{Stage: "plan", Field: FieldInstructions, Text: "plan the post.\nold   LESSON.", Evidence: []string{"E1"}},                    // known
		{Stage: "plan", Field: FieldInstructions, Text: "x", Evidence: []string{"E1"}, Extra: map[string]json.RawMessage{"bot": nil}}, // extra key
		{Stage: "draft", Field: FieldInstructions, Text: "Write it. Never use ^.", Evidence: []string{"E2"}},
		{Stage: "edit", Field: FieldFixInstructions, Text: "Fix only facts.", Evidence: []string{"E3"}},
		{Stage: "plan", Field: FieldInstructions, Text: "Plan it.", Evidence: []string{"E1"}}, // too many
	}
	// Extra is map[string]json.RawMessage; nil bytes still count as a key.
	kept, dropped := ValidateTemplateEdits(toReplies(edits), ev, tpl, known)
	if len(kept) != 3 {
		t.Fatalf("kept = %+v", kept)
	}
	if kept[0].Before != "Check the facts." || kept[0].BeforeDefault || strings.Join(kept[0].Evidence, ",") != "E1" || kept[0].Why != "lint failed" {
		t.Fatalf("kept[0] = %+v", kept[0])
	}
	if !kept[1].BeforeDefault || kept[1].Before != stageInstructions[StageBuild] {
		t.Fatalf("draft before = %+v", kept[1])
	}
	if kept[2].Before != defaultFixInstructions || !kept[2].BeforeDefault {
		t.Fatalf("fix before = %+v", kept[2])
	}
	want := []string{DropDuplicate, DropNotInstructions, DropNotInstructions, DropUnknownStage, DropNoEvidence, DropTooLong, DropMarkup, DropUnchanged, DropProposedBefore, DropNotInstructions, DropTooMany}
	if len(dropped) != len(want) {
		t.Fatalf("dropped = %+v", dropped)
	}
	for i, d := range dropped {
		if d.Reason != want[i] {
			t.Fatalf("drop %d = %s, want %s (%+v)", i, d.Reason, want[i], dropped)
		}
	}
}

// toReplies only exists to keep the table above readable.
func toReplies(in []TemplateEditReply) []TemplateEditReply { return in }

func TestTemplateEditKeyIgnoresMovedText(t *testing.T) {
	a := TemplateEditKey("edit", FieldInstructions, "One.", "One.\nUse ~1.")
	b := TemplateEditKey("edit", FieldInstructions, "One. Two.", "One. Two.\n  use   ~1.")
	if a != b {
		t.Fatalf("keys differ: %s %s", a, b)
	}
	if a == TemplateEditKey("plan", FieldInstructions, "One.", "One.\nUse ~1.") {
		t.Fatal("stage must count")
	}
	removed := TemplateEditKey("edit", FieldInstructions, "One.\nTwo.", "One.")
	if removed == TemplateEditKey("edit", FieldInstructions, "One.", "One.\nTwo.") {
		t.Fatal("removing and adding the same line must differ")
	}
}

func TestApplyTemplateEditsAndShape(t *testing.T) {
	tpl := proposalTemplate()
	edits := []TemplateEdit{
		{Stage: "edit", Field: FieldInstructions, Before: "Check the facts.", After: "Check the facts and links."},
		{Stage: "edit", Field: FieldFixInstructions, Before: defaultFixInstructions, After: "Fix facts."},
	}
	next, err := ApplyTemplateEdits(tpl, edits)
	if err != nil || next.Stages[2].Instructions != "Check the facts and links." || next.Stages[2].FixInstructions != "Fix facts." {
		t.Fatalf("apply = %+v %v", next, err)
	}
	if tpl.Stages[2].Instructions != "Check the facts." {
		t.Fatal("apply changed its input")
	}
	if !SameShape(tpl, next) {
		t.Fatal("instructions-only change must keep the shape")
	}
	moved := next
	moved.Stages = append([]TemplateStage(nil), next.Stages...)
	moved.Stages[1].Label = "Draft it"
	if SameShape(tpl, moved) || SameShape(tpl, Template{ID: "blog"}) || SameShape(tpl, Template{Stages: tpl.Stages, WebUI: true}) {
		t.Fatal("a label, count or setting change must change the shape")
	}
	if _, err := ApplyTemplateEdits(next, edits); !errors.Is(err, ErrProposalStale) {
		t.Fatalf("stale = %v", err)
	}
	if _, err := ApplyTemplateEdits(tpl, []TemplateEdit{{Stage: "gone", Field: FieldInstructions}}); !errors.Is(err, ErrProposalStale) {
		t.Fatalf("gone stage = %v", err)
	}
	if _, err := ApplyTemplateEdits(tpl, []TemplateEdit{{Stage: "plan", Field: "label", Before: "Plan the post."}}); !errors.Is(err, ErrInvalidTemplate) {
		t.Fatalf("bad field = %v", err)
	}
	if DefaultStageText(StageBuild, FieldFixInstructions) != "" || DefaultStageText(StageBuild, "x") != "" {
		t.Fatal("only a review kind has fix text")
	}
}

func TestTemplateProposalDue(t *testing.T) {
	ev := proposalEvidence()
	cur := TemplateRef{ID: "blog", Version: 2}
	if !TemplateProposalDue(ev, cur, false, false) {
		t.Fatal("due")
	}
	for name, got := range map[string]bool{
		"considered":  TemplateProposalDue(ev, cur, true, false),
		"pending":     TemplateProposalDue(ev, cur, false, true),
		"old version": TemplateProposalDue(ev, TemplateRef{ID: "blog", Version: 3}, false, false),
		"unrecorded":  TemplateProposalDue(ev, TemplateRef{ID: "blog"}, false, false),
		"other id":    TemplateProposalDue(ev, TemplateRef{ID: "x", Version: 2}, false, false),
		"no items":    TemplateProposalDue(TemplateEvidence{Template: ev.Template}, cur, false, false),
		"old build":   TemplateProposalDue(TemplateEvidence{Template: TemplateRef{ID: "dev", Hash: "a"}, Items: ev.Items}, TemplateRef{ID: "dev", Hash: "b", Builtin: true}, false, false),
	} {
		if got {
			t.Fatalf("%s: due", name)
		}
	}
	if !TemplateProposalDue(TemplateEvidence{Template: TemplateRef{ID: "dev", Hash: "a"}, Items: ev.Items}, TemplateRef{ID: "dev", Hash: "a", Builtin: true}, false, false) {
		t.Fatal("built-in at its build: due")
	}
}

func TestTemplateProposalPromptKeepsWordsBack(t *testing.T) {
	stats := &TemplateVersionStats{Tasks: 4, Merged: 2, Stopped: 1, MeanRetries: 1.5}
	ev := proposalEvidence()
	ev.Reason, ev.Criticals = "exhausted", 1
	ev.Items = append(ev.Items, TemplateEvidenceItem{ID: "E4", Kind: TemplateEvidenceCIFailure, Check: "lint", Count: 2, Command: "go test", TimedOut: true,
		Decision: "fix", Severity: "high", Critical: "repetition", Reason: "exhausted", By: "desk", Title: "CI"})
	hidden := TemplateProposalPrompt(proposalTemplate(), ev, stats, false, []string{"edit instructions: use ~1"})
	for _, want := range []string{`stage "edit", kind review`, "fix_instructions (the built-in text", "E2 said: the developer's words (not sent)",
		"a title the developer wrote (not sent)", "4 tasks, 2 merged", "Already proposed before", "use ~1", "timed out", `check "lint"`, "(exhausted)", "1 critical stops"} {
		if !strings.Contains(hidden, want) {
			t.Fatalf("prompt lacks %q:\n%s", want, hidden)
		}
	}
	ev.Goal = "my secret goal"
	hidden = TemplateProposalPrompt(proposalTemplate(), ev, stats, false, nil)
	if strings.Contains(hidden, "my secret goal") || !strings.Contains(hidden, "The task: (not sent)") {
		t.Fatalf("goal leaked:\n%s", hidden)
	}
	if !strings.Contains(TemplateProposalPrompt(proposalTemplate(), ev, stats, true, nil), "The task: my secret goal") {
		t.Fatal("goal missing when the provider is the same")
	}
	if strings.Contains(hidden, "never ^") || strings.Contains(hidden, "my own words") {
		t.Fatalf("words leaked:\n%s", hidden)
	}
	shown := TemplateProposalPrompt(proposalTemplate(), ev, nil, true, nil)
	if !strings.Contains(shown, "never ^") || !strings.Contains(shown, "my own words") {
		t.Fatalf("words missing:\n%s", shown)
	}
	if got := CitedEvidence(ev, []TemplateEdit{{Evidence: []string{"E3", "E1"}}}); len(got) != 2 || got[0].ID != "E1" {
		t.Fatalf("cited = %+v", got)
	}
}

func TestTemplateProposalBook(t *testing.T) {
	store := OpenTemplateProposals(t.TempDir())
	if _, err := (TemplateProposalStore{}).Read(); err == nil {
		t.Fatal("no workspace must fail")
	}
	now := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	b, err := store.Update(func(b *TemplateProposalBook) error {
		b.Consider("dev", "s1", ConsideredNoEdits, now)
		b.Consider("dev", "s1", "tp-1", now)
		b.Proposals = append(b.Proposals,
			TemplateProposal{ID: "tp-1", TemplateID: "dev", State: ProposalApplied, AppliedTo: "dev-custom",
				Edits: []TemplateEdit{{Stage: "review", Field: FieldInstructions, Before: "a", After: "a\nUse ~1.", Key: "k1"}}},
			TemplateProposal{ID: "tp-2", TemplateID: "dev-custom", State: ProposalPending,
				Edits: []TemplateEdit{{Stage: "plan", Field: FieldInstructions, Before: "x\ny", After: "x", Key: "k2"}}},
			TemplateProposal{ID: "tp-3", TemplateID: "other", State: ProposalDismissed, Edits: []TemplateEdit{{Key: "k3"}}},
		)
		return nil
	})
	if err != nil || len(b.Considered) != 1 || b.Considered[0].Outcome != "tp-1" {
		t.Fatalf("book = %+v %v", b, err)
	}
	b, _ = store.Read()
	if !b.WasConsidered("dev", "s1") || b.WasConsidered("dev", "s2") {
		t.Fatal("considered")
	}
	if !b.PendingFor("dev-custom") || b.PendingFor("dev") || b.PendingFor("other") {
		t.Fatal("pending")
	}
	keys, lines := b.Known("dev")
	if !keys["k1"] || !keys["k2"] || keys["k3"] || len(lines) != 2 || !strings.Contains(lines[0], "use ~1.") || !strings.Contains(lines[1], "removes y") {
		t.Fatalf("known = %v %v", keys, lines)
	}
	if b.Find("tp-2") != 1 || b.Find("nope") != -1 {
		t.Fatal("find")
	}
	if TemplateProposalID("dev", "s1") == TemplateProposalID("dev", "s2") || !strings.HasPrefix(TemplateProposalID("dev", "s1"), "tp-") {
		t.Fatal("ids")
	}
	if _, err := store.Update(func(*TemplateProposalBook) error { return errors.New("no") }); err == nil {
		t.Fatal("a refused update must fail")
	}
}

func TestTemplateProposalBookTrims(t *testing.T) {
	b := TemplateProposalBook{}
	for i := 0; i < maxConsidered+5; i++ {
		b.Considered = append(b.Considered, ConsideredEvidence{Session: string(rune('a' + i%26))})
	}
	b.Proposals = append(b.Proposals, TemplateProposal{ID: "keep", State: ProposalPending})
	for i := 0; i < maxProposals+2; i++ {
		b.Proposals = append(b.Proposals, TemplateProposal{ID: "old", State: ProposalDismissed})
	}
	b.trim()
	if len(b.Considered) != maxConsidered || len(b.Proposals) != maxProposals || b.Proposals[0].ID != "keep" {
		t.Fatalf("trim: %d %d %s", len(b.Considered), len(b.Proposals), b.Proposals[0].ID)
	}
	all := TemplateProposalBook{}
	for i := 0; i < maxProposals+1; i++ {
		all.Proposals = append(all.Proposals, TemplateProposal{State: ProposalPending})
	}
	all.trim()
	if len(all.Proposals) != maxProposals+1 {
		t.Fatal("pending proposals are never dropped")
	}
}

func TestSaveTemplateFromProposalAutoApplyAndDefault(t *testing.T) {
	dir := filepath.Join(t.TempDir(), TemplateDirName)
	tpl := proposalTemplate()
	saved, v1, err := SaveTemplateVersioned(dir, "", tpl)
	if err != nil || v1.N != 1 || v1.Reason != VersionSaved {
		t.Fatalf("save: %+v %v", v1, err)
	}
	saved.Stages[0].Instructions = "Plan the post with sources."
	_, v2, err := SaveTemplateFromProposal(dir, "blog", saved, "tp-1")
	if err != nil || v2.N != 2 || v2.Reason != VersionProposal || v2.Proposal != "tp-1" {
		t.Fatalf("proposal save: %+v %v", v2, err)
	}
	if TemplateAutoApply(dir, "blog") {
		t.Fatal("auto apply is off by default")
	}
	if err := SetTemplateAutoApply(dir, "blog", true); err != nil || !TemplateAutoApply(dir, "blog") {
		t.Fatalf("auto apply: %v", err)
	}
	// A later save keeps the setting.
	saved.Stages[0].Instructions = "Plan."
	if _, err := SaveTemplate(dir, "blog", saved); err != nil || !TemplateAutoApply(dir, "blog") {
		t.Fatalf("auto apply after save: %v", err)
	}
	if versions, _ := TemplateVersions(dir, "blog"); len(versions) != 3 {
		t.Fatalf("versions = %+v", versions)
	}
	if err := SetTemplateAutoApply(dir, "dev", true); err == nil {
		t.Fatal("a built-in template cannot auto apply")
	}
	if err := SetTemplateAutoApply(dir, "Bad/id", true); err == nil {
		t.Fatal("a bad id must fail")
	}
	if _, _, err := SaveTemplateFromProposal("", "", saved, "x"); err == nil {
		t.Fatal("no dir")
	}
	if _, _, err := SaveTemplateVersioned("", "", saved); err == nil {
		t.Fatal("no dir")
	}

	if DefaultTemplateID(dir) != DevTemplateID || DefaultTemplateID("") != DevTemplateID {
		t.Fatal("default is dev")
	}
	if err := SetDefaultTemplate(dir, "nope"); err == nil {
		t.Fatal("unknown template")
	}
	if err := SetDefaultTemplate("", "blog"); err == nil {
		t.Fatal("no dir")
	}
	if err := SetDefaultTemplate(dir, "blog"); err != nil || DefaultTemplateID(dir) != "blog" {
		t.Fatalf("default: %v %s", err, DefaultTemplateID(dir))
	}
	if templates, diags := LoadTemplates(dir); len(diags) != 0 || len(templates) != len(BuiltinTemplates())+1 {
		t.Fatalf("the default file must not read as a template: %+v %+v", templates, diags)
	}
	if err := DeleteTemplate(dir, "blog"); err != nil || DefaultTemplateID(dir) != DevTemplateID {
		t.Fatal("a deleted default falls back to dev")
	}
	if err := SetDefaultTemplate(dir, DevTemplateID); err != nil || DefaultTemplateID(dir) != DevTemplateID {
		t.Fatal("dev clears the choice")
	}
}

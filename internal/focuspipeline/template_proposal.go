package focuspipeline

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Template proposals (docs/decisions/focus-first-autonomy.md §7b, phase 3b).
//
// When a pipeline ends, 3a writes its template evidence (template_evidence.go).
// Go decides from that evidence whether a proposal is due
// (TemplateProposalDue); only then one decision-only model call
// (TemplateProposalPrompt) reads the evidence and the template's stage
// instructions and replies with edits. The server keeps only the edits
// ValidateTemplateEdits accepts: an edit changes one stage's instructions or
// fix_instructions and nothing else — no stage, kind, id, label, bot or
// count — cites at least one evidence id, stays under the instruction limit
// and was never proposed before. A person applies a proposal (a new template
// version), dismisses it, or rolls an applied one back (the version before
// it, restored as a new one). Running pipelines copied their stages when
// they started and are untouched.
//
// Nothing in a pipeline changes: proposals live in their own file
// (template_proposal_book.go), so a pipeline or template that never gets one
// is byte-identical.

// The fields a proposal may change.
const (
	FieldInstructions    = "instructions"
	FieldFixInstructions = "fix_instructions"
)

// A proposal's states.
const (
	ProposalPending    = "pending"
	ProposalApplied    = "applied"
	ProposalDismissed  = "dismissed"
	ProposalRolledBack = "rolled_back"
)

// Who decided a proposal.
const (
	ProposalByDesk = "desk"
	ProposalByAuto = "auto"
)

// MaxProposalEdits bounds one proposal.
const MaxProposalEdits = 3

// ErrInvalidProposalReply is a reply that is not the JSON object asked for.
var ErrInvalidProposalReply = errors.New("the proposal reply is not the JSON object asked for")

// TemplateEdit is one kept edit: one stage's field, the text before and
// after, and the evidence it cites.
type TemplateEdit struct {
	Stage StageID `json:"stage"`
	Field string  `json:"field"`
	// Before is the field's text when the proposal was made. BeforeDefault
	// says the stage had none of its own: Before is its kind's built-in
	// text, which the stage then used.
	Before        string   `json:"before"`
	BeforeDefault bool     `json:"before_default,omitempty"`
	After         string   `json:"after"`
	Evidence      []string `json:"evidence"`
	Why           string   `json:"why,omitempty"`
	// Key names the lesson (TemplateEditKey), so it is never proposed again.
	Key string `json:"key"`
}

// TemplateEditDrop is an edit the server did not keep, and why (a code).
type TemplateEditDrop struct {
	Stage  StageID `json:"stage,omitempty"`
	Field  string  `json:"field,omitempty"`
	Reason string  `json:"reason"`
}

// Reasons an edit is dropped.
const (
	DropNoEvidence      = "no_evidence"
	DropNotInstructions = "not_instructions"
	DropUnknownStage    = "unknown_stage"
	DropTooLong         = "too_long"
	DropMarkup          = "markup"
	DropUnchanged       = "unchanged"
	DropDuplicate       = "duplicate"
	DropProposedBefore  = "proposed_before"
	DropTooMany         = "too_many"
)

// TemplateProposal is one proposal and what became of it.
type TemplateProposal struct {
	ID string `json:"id"`
	// TemplateID is the template the evidence ran; Base the version it ran.
	TemplateID string      `json:"template_id"`
	Base       TemplateRef `json:"base"`
	// SessionID is the ended pipeline whose evidence this cites.
	SessionID string         `json:"session_id"`
	Goal      string         `json:"goal,omitempty"`
	Summary   string         `json:"summary,omitempty"`
	Edits     []TemplateEdit `json:"edits"`
	// Evidence holds the cited items only.
	Evidence []TemplateEvidenceItem `json:"evidence"`
	// Stats are the base version's numbers when the proposal was made.
	Stats     *TemplateVersionStats `json:"stats,omitempty"`
	State     string                `json:"state"`
	CreatedAt time.Time             `json:"created_at"`
	DecidedAt *time.Time            `json:"decided_at,omitempty"`
	DecidedBy string                `json:"decided_by,omitempty"`
	// AppliedTo is the template the applied edits were saved to: the same
	// id, or the copy of a built-in template (CopiedFrom). AppliedVersion is
	// the version applying made, RollbackTo the version before it (0: none).
	AppliedTo      string `json:"applied_to,omitempty"`
	AppliedVersion int    `json:"applied_version,omitempty"`
	RollbackTo     int    `json:"rollback_to,omitempty"`
	CopiedFrom     string `json:"copied_from,omitempty"`
	// Edited says the person changed the text before applying it.
	Edited bool `json:"edited,omitempty"`
	// RolledBackVersion is the version rolling back made.
	RolledBackVersion int `json:"rolled_back_version,omitempty"`
}

// Pending reports whether the proposal waits for a person.
func (p TemplateProposal) Pending() bool { return p.State == ProposalPending }

// Touches reports whether the proposal is about template id: the template its
// evidence ran, or the one it was applied to.
func (p TemplateProposal) Touches(id string) bool {
	return p.TemplateID == id || (p.AppliedTo != "" && p.AppliedTo == id)
}

// DefaultStageText is the text a stage of kind uses for field when it has
// none of its own, or "" when the field means nothing for the kind
// (fix_instructions outside review). The review kind's default is the
// generic review (its turn adds the diff to read and the report format).
func DefaultStageText(kind StageID, field string) string {
	switch field {
	case FieldInstructions:
		return stageInstructions[kind]
	case FieldFixInstructions:
		if kind == StageReview {
			return defaultFixInstructions
		}
	}
	return ""
}

// defaultFixInstructions is what a review-kind stage's fix turn is told
// when its template gives none (review.go adds the same words).
const defaultFixInstructions = "Fix only the findings listed in this message (or the verification failure it quotes); " +
	"do not change anything else. Run the verification commands yourself before you finish."

// stageField is a stage's own text for field, or its kind's default.
func stageField(s TemplateStage, field string) (text string, isDefault bool) {
	own := s.Instructions
	if field == FieldFixInstructions {
		own = s.FixInstructions
	}
	if own != "" {
		return own, false
	}
	return DefaultStageText(s.KindOf(), field), true
}

// KindOf is the stage's kind: its kind, or its id when none is given.
func (s TemplateStage) KindOf() StageID { return s.kind() }

// proposalReply is the JSON object the model is asked for.
type proposalReply struct {
	Edits   []TemplateEditReply `json:"edits"`
	Summary string              `json:"summary"`
}

// TemplateEditReply is one edit as the model wrote it.
type TemplateEditReply struct {
	Stage    StageID  `json:"stage"`
	Field    string   `json:"field"`
	Text     string   `json:"text"`
	Evidence []string `json:"evidence"`
	Why      string   `json:"why"`
	// Anything else the model writes (a new stage, a kind, a bot) is not a
	// field here, and a reply that tries is dropped by Extra.
	Extra map[string]json.RawMessage `json:"-"`
}

// ParseTemplateProposalReply reads the model's reply. A fenced or padded
// object is accepted; anything else is ErrInvalidProposalReply.
func ParseTemplateProposalReply(raw string) ([]TemplateEditReply, string, error) {
	text := jsonObjectText(raw)
	var generic map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &generic); err != nil {
		return nil, "", fmt.Errorf("%w: %v", ErrInvalidProposalReply, err)
	}
	if _, ok := generic["edits"]; !ok {
		return nil, "", fmt.Errorf("%w: no edits array", ErrInvalidProposalReply)
	}
	var reply proposalReply
	if err := json.Unmarshal([]byte(text), &reply); err != nil {
		return nil, "", fmt.Errorf("%w: %v", ErrInvalidProposalReply, err)
	}
	// Keys an edit may not carry: any other field of a stage.
	var rawEdits []map[string]json.RawMessage
	_ = json.Unmarshal(generic["edits"], &rawEdits)
	for i := range reply.Edits {
		if i >= len(rawEdits) {
			break
		}
		for k, v := range rawEdits[i] {
			switch k {
			case "stage", "field", "text", "evidence", "why":
			default:
				if reply.Edits[i].Extra == nil {
					reply.Edits[i].Extra = map[string]json.RawMessage{}
				}
				reply.Edits[i].Extra[k] = v
			}
		}
	}
	return reply.Edits, strings.TrimSpace(reply.Summary), nil
}

// jsonObjectText pulls a JSON object out of a reply, tolerating a fence or
// words around it.
func jsonObjectText(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		s = strings.TrimPrefix(s, "```")
		if nl := strings.IndexByte(s, '\n'); nl >= 0 {
			s = s[nl+1:]
		}
		if i := strings.LastIndex(s, "```"); i >= 0 {
			s = s[:i]
		}
	}
	if i := strings.IndexByte(s, '{'); i > 0 {
		s = s[i:]
	}
	if j := strings.LastIndexByte(s, '}'); j >= 0 && j < len(s)-1 {
		s = s[:j+1]
	}
	return strings.TrimSpace(s)
}

// TemplateEditKey names a lesson: the stage, the field and the lines the
// edit adds (or, for an edit that only removes, the lines it removes),
// normalized, so the same advice is recognized again on a template whose
// text moved on.
func TemplateEditKey(stage StageID, field, before, after string) string {
	beforeLines, afterLines := normLines(before), normLines(after)
	added := lineSetDiff(afterLines, beforeLines)
	sign := "+"
	if len(added) == 0 {
		added, sign = lineSetDiff(beforeLines, afterLines), "-"
	}
	sort.Strings(added)
	sum := sha256.Sum256([]byte(string(stage) + "\n" + field + "\n" + sign + "\n" + strings.Join(added, "\n")))
	return hex.EncodeToString(sum[:])[:16]
}

func normLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		line = strings.ToLower(strings.Join(strings.Fields(line), " "))
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

func lineSetDiff(a, b []string) []string {
	in := map[string]bool{}
	for _, l := range b {
		in[l] = true
	}
	var out []string
	for _, l := range a {
		if !in[l] {
			out = append(out, l)
		}
	}
	return out
}

// ValidateTemplateEdits keeps the model's edits that change only a stage's
// instructions (any kind) or fix_instructions (review kind), cite at least
// one id of ev, fit the instruction limit, change the text, are the first
// for their stage and field, and teach nothing known names. A cited id ev
// does not hold is left out; an edit left with none is dropped. Pure.
func ValidateTemplateEdits(edits []TemplateEditReply, ev TemplateEvidence, t Template, known map[string]bool) ([]TemplateEdit, []TemplateEditDrop) {
	ids := map[string]bool{}
	for _, it := range ev.Items {
		ids[it.ID] = true
	}
	stages := map[StageID]TemplateStage{}
	for _, s := range t.Stages {
		stages[s.ID] = s
	}
	var kept []TemplateEdit
	var dropped []TemplateEditDrop
	seen := map[string]bool{}
	for _, e := range edits {
		field := strings.TrimSpace(e.Field)
		drop := func(reason string) {
			dropped = append(dropped, TemplateEditDrop{Stage: e.Stage, Field: field, Reason: reason})
		}
		var cites []string
		for _, id := range e.Evidence {
			id = strings.TrimSpace(id)
			if ids[id] && !containsString(cites, id) {
				cites = append(cites, id)
			}
		}
		stage, ok := stages[e.Stage]
		text := strings.TrimSpace(e.Text)
		switch {
		case len(e.Extra) > 0:
			drop(DropNotInstructions)
		case field != FieldInstructions && field != FieldFixInstructions:
			drop(DropNotInstructions)
		case !ok:
			drop(DropUnknownStage)
		case field == FieldFixInstructions && stage.KindOf() != StageReview:
			drop(DropNotInstructions)
		case len(cites) == 0:
			drop(DropNoEvidence)
		case len(text) > maxTemplateInstruction:
			drop(DropTooLong)
		case strings.Contains(text, "<focus-") || strings.Contains(text, "</focus-"):
			drop(DropMarkup)
		case seen[string(e.Stage)+"/"+field]:
			drop(DropDuplicate)
		case len(kept) >= MaxProposalEdits:
			drop(DropTooMany)
		default:
			before, isDefault := stageField(stage, field)
			if text == "" || text == strings.TrimSpace(before) {
				drop(DropUnchanged)
				continue
			}
			key := TemplateEditKey(e.Stage, field, before, text)
			if known[key] {
				drop(DropProposedBefore)
				continue
			}
			seen[string(e.Stage)+"/"+field] = true
			kept = append(kept, TemplateEdit{
				Stage: e.Stage, Field: field, Before: before, BeforeDefault: isDefault, After: text,
				Evidence: cites, Why: clipRunes(oneLine(e.Why), 300), Key: key,
			})
		}
	}
	return kept, dropped
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// ErrProposalStale is an edit whose field no longer holds the text the
// proposal was made against.
var ErrProposalStale = errors.New("the template changed since the proposal was made")

// ApplyTemplateEdits returns t with each edit's After written to its stage's
// field. Every field must still hold the edit's Before (its kind's default
// counts when the field is empty), else ErrProposalStale. Pure.
func ApplyTemplateEdits(t Template, edits []TemplateEdit) (Template, error) {
	out := t
	out.Stages = append([]TemplateStage(nil), t.Stages...)
	for _, e := range edits {
		i := -1
		for j, s := range out.Stages {
			if s.ID == e.Stage {
				i = j
				break
			}
		}
		if i < 0 {
			return Template{}, fmt.Errorf("%w: stage %q is gone", ErrProposalStale, e.Stage)
		}
		current, _ := stageField(out.Stages[i], e.Field)
		if strings.TrimSpace(current) != strings.TrimSpace(e.Before) {
			return Template{}, fmt.Errorf("%w: stage %q %s", ErrProposalStale, e.Stage, e.Field)
		}
		switch e.Field {
		case FieldInstructions:
			out.Stages[i].Instructions = e.After
		case FieldFixInstructions:
			out.Stages[i].FixInstructions = e.After
		default:
			return Template{}, fmt.Errorf("%w: field %q", ErrInvalidTemplate, e.Field)
		}
	}
	return out, nil
}

// SameShape reports whether b has a's stages — ids, kinds, labels and bots,
// in order — and a's settings: what an instructions-only change keeps.
func SameShape(a, b Template) bool {
	if len(a.Stages) != len(b.Stages) || a.WebUI != b.WebUI || a.Blueprint != b.Blueprint {
		return false
	}
	for i := range a.Stages {
		x, y := a.Stages[i], b.Stages[i]
		if x.ID != y.ID || x.KindOf() != y.KindOf() || x.Label != y.Label || x.Bot != y.Bot {
			return false
		}
	}
	return true
}

// TemplateProposalDue reports whether ev should be proposed from: it holds
// at least one item, it ran current (the version a user template has now,
// or a built-in template's present build), its pipeline was not considered
// before, and template has no proposal waiting for a person. Pure.
func TemplateProposalDue(ev TemplateEvidence, current TemplateRef, considered bool, pending bool) bool {
	if len(ev.Items) == 0 || considered || pending {
		return false
	}
	if ev.Template.ID != current.ID {
		return false
	}
	if current.Builtin {
		return ev.Template.Hash != "" && ev.Template.Hash == current.Hash
	}
	return current.Version > 0 && ev.Template.Version == current.Version
}

// TemplateProposalPrompt is the decision-only question: the template's
// stages with the text each uses, the ended pipeline's evidence, the
// version's numbers and the lessons proposed before. sendText false keeps
// the person's words out (only that they were there is said).
func TemplateProposalPrompt(t Template, ev TemplateEvidence, stats *TemplateVersionStats, sendText bool, known []string) string {
	var b strings.Builder
	b.WriteString("You improve a TARS focus pipeline template from the facts of one task that ran it.\n")
	b.WriteString("A template is a list of stages. You may change only the text a stage's turns are told: its \"instructions\", " +
		"or for a review-kind stage its \"fix_instructions\". You may not add, remove, rename or reorder stages, change a kind, a label or a bot, or change anything else.\n")
	b.WriteString("Every edit must cite the ids of the evidence below (E1, E2, …) that it answers; an edit citing none is thrown away. " +
		"Write the field's complete new text (it replaces the old one), keep what still holds, add a concrete rule the evidence teaches, " +
		"and keep it under 4000 bytes. Do not write vague advice such as \"be more careful\". Never write \"<focus-\". " +
		"Propose at most 3 edits; propose none when the evidence teaches nothing about the instructions.\n")
	b.WriteString("Reply with one JSON object only, no prose and no code fence: " +
		`{"edits":[{"stage":"<stage id>","field":"instructions|fix_instructions","text":"<the complete new text>","evidence":["E1"],"why":"<one sentence>"}],"summary":"<one sentence>"}` + "\n\n")
	fmt.Fprintf(&b, "Template %q (%s):\n", t.ID, orNone(t.Name))
	for _, s := range t.Stages {
		fmt.Fprintf(&b, "- stage %q, kind %s", s.ID, s.KindOf())
		if s.Label != "" {
			fmt.Fprintf(&b, ", label %q", s.Label)
		}
		b.WriteString("\n")
		text, isDefault := stageField(s, FieldInstructions)
		writeStageText(&b, FieldInstructions, text, isDefault)
		if s.KindOf() == StageReview {
			text, isDefault = stageField(s, FieldFixInstructions)
			writeStageText(&b, FieldFixInstructions, text, isDefault)
		}
	}
	// The goal is the person's words too: only under the same rule.
	goal := orNone(ev.Goal)
	if !sendText && strings.TrimSpace(ev.Goal) != "" {
		goal = "(not sent)"
	}
	fmt.Fprintf(&b, "\nThe task: %s\nIt ended: %s", goal, ev.End)
	if ev.Reason != "" {
		fmt.Fprintf(&b, " (%s)", ev.Reason)
	}
	fmt.Fprintf(&b, ", with %d retries", ev.Retries)
	if ev.Criticals > 0 {
		fmt.Fprintf(&b, " and %d critical stops", ev.Criticals)
	}
	b.WriteString(".\n")
	if stats != nil && stats.Tasks > 0 {
		fmt.Fprintf(&b, "This version so far: %d tasks, %d merged, %d stopped, %.1f retries on average.\n",
			stats.Tasks, stats.Merged, stats.Stopped, stats.MeanRetries)
	}
	b.WriteString("\nEvidence:\n")
	for _, it := range ev.Items {
		b.WriteString("- " + TemplateEvidenceLine(it, sendText) + "\n")
	}
	if len(known) > 0 {
		b.WriteString("\nAlready proposed before (do not propose these again):\n")
		for _, k := range known {
			b.WriteString("- " + k + "\n")
		}
	}
	return b.String()
}

func writeStageText(b *strings.Builder, field, text string, isDefault bool) {
	note := ""
	if isDefault {
		note = " (the built-in text; the stage sets none)"
	}
	if text == "" {
		fmt.Fprintf(b, "  %s: (none)\n", field)
		return
	}
	fmt.Fprintf(b, "  %s%s:\n%s\n", field, note, indentBlock(text, "    "))
}

func indentBlock(s, prefix string) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = prefix + lines[i]
	}
	return strings.Join(lines, "\n")
}

// TemplateEvidenceLine is one item as the model reads it. Without sendText
// the person's own words (what they said, the title of a finding they
// added) are replaced by the fact that there were some.
func TemplateEvidenceLine(it TemplateEvidenceItem, sendText bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s", it.ID, it.Kind)
	if it.Stage != "" {
		fmt.Fprintf(&b, " in stage %s", it.Stage)
	}
	memory := it.Kind == TemplateEvidenceMemory
	if it.Count > 0 && memory {
		fmt.Fprintf(&b, ", said in %d sessions", it.Count)
	} else if it.Count > 0 {
		fmt.Fprintf(&b, ", %d times", it.Count)
	}
	if it.Command != "" {
		fmt.Fprintf(&b, ", command `%s`", oneLine(it.Command))
		if it.TimedOut {
			b.WriteString(" timed out")
		} else {
			fmt.Fprintf(&b, " exited %d", it.ExitCode)
		}
	}
	if it.Check != "" {
		fmt.Fprintf(&b, ", check %q", oneLine(it.Check))
	}
	personal := it.Kind == TemplateEvidenceSaid || it.Kind == TemplateEvidenceDevFinding
	if it.Title != "" {
		if personal && !sendText {
			b.WriteString(", a title the developer wrote (not sent)")
		} else {
			fmt.Fprintf(&b, ", %q", oneLine(it.Title))
		}
	}
	if it.Decision != "" {
		fmt.Fprintf(&b, ", decided %s", it.Decision)
	}
	if it.Severity != "" {
		fmt.Fprintf(&b, ", severity %s", it.Severity)
	}
	if it.Critical != "" {
		fmt.Fprintf(&b, ", critical stop %s", it.Critical)
	}
	if it.Reason != "" {
		fmt.Fprintf(&b, " (%s)", it.Reason)
	}
	if it.Text != "" {
		// A memory is added only when the model is of the vendor its text
		// came from (decision M3), so it is always sent.
		if sendText || memory {
			fmt.Fprintf(&b, ": %q", oneLine(it.Text))
		} else {
			b.WriteString(": the developer's words (not sent)")
		}
	}
	if it.By != "" {
		fmt.Fprintf(&b, " [by %s]", it.By)
	}
	return b.String()
}

// CitedEvidence is the items of ev that edits cite, in ev's order.
func CitedEvidence(ev TemplateEvidence, edits []TemplateEdit) []TemplateEvidenceItem {
	cited := map[string]bool{}
	for _, e := range edits {
		for _, id := range e.Evidence {
			cited[id] = true
		}
	}
	var out []TemplateEvidenceItem
	for _, it := range ev.Items {
		if cited[it.ID] {
			out = append(out, it)
		}
	}
	return out
}

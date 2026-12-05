package focuspipeline

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Templates (ADR §4, "Templates"). A template is an ordered list of stages,
// each running with one of the development stages' behaviours (its kind):
//
//	plan       proposes the plan; G1 approves it
//	build      does the work task by task; verification decides the exit
//	review     reports findings; triage, a fix turn, verification
//	pr, pr_review, merge   the pull request stages
//
// So a template changes what the stages are called, how many work and
// review stages there are, and what each is told to do, while every
// transition stays decided by the same facts. The development template is
// the six stages every pipeline had before templates.

// DevTemplateID is the default template: the development loop.
const DevTemplateID = "dev"

// TemplateDirName is the workspace folder user templates are read from.
const TemplateDirName = "focus-templates"

// Limits on a template file.
const (
	maxTemplateStages      = 12
	maxTemplateInstruction = 4000
	maxTemplateFileBytes   = 64 << 10
)

// ErrInvalidTemplate is a template that cannot run.
var ErrInvalidTemplate = errors.New("invalid focus template")

// Template is a pipeline's shape.
type Template struct {
	ID          string          `json:"id" yaml:"id"`
	Name        string          `json:"name" yaml:"name"`
	Description string          `json:"description,omitempty" yaml:"description"`
	Stages      []TemplateStage `json:"stages" yaml:"stages"`
	// WebUI marks a template whose work is a web page someone uses: its
	// plan stage is taught scripted browser checks (browser_check.go) even
	// though it ends without a pull request. A template with a pr stage is
	// taught them anyway.
	WebUI bool `json:"web_ui,omitempty" yaml:"web_ui"`
	// Blueprint marks a template whose plan is a blueprint for someone who
	// cannot read code (blueprint.go): plain-language checks, screens, what
	// is saved and left out, and up to three questions before the plan.
	Blueprint bool `json:"blueprint,omitempty" yaml:"blueprint"`
	// Builtin marks the templates shipped with the server; Source is the
	// file a user template was read from.
	Builtin bool   `json:"builtin" yaml:"-"`
	Source  string `json:"source,omitempty" yaml:"-"`
}

// TemplateStage is one stage of a template.
type TemplateStage struct {
	ID StageID `json:"id" yaml:"id"`
	// Kind is the behaviour the stage runs with; empty means the id.
	Kind  StageID `json:"kind,omitempty" yaml:"kind"`
	Label string  `json:"label,omitempty" yaml:"label"`
	// Instructions replace the kind's default instructions for the stage's
	// turns; FixInstructions those of a review-kind stage's fix turn.
	Instructions    string `json:"instructions,omitempty" yaml:"instructions"`
	FixInstructions string `json:"fix_instructions,omitempty" yaml:"fix_instructions"`
	// Bot is the id of the bot that does the stage; empty names none. Only
	// a person at the desk sets it (template_bots.go). Whether that bot can
	// be used is checked when a pipeline is created.
	Bot string `json:"bot,omitempty" yaml:"bot,omitempty"`
}

// TemplateDiagnostic is a template file that was not loaded, and why.
type TemplateDiagnostic struct {
	Source string `json:"source"`
	Error  string `json:"error"`
}

var (
	templateIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)
	stageIDPattern    = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
)

// fixedKinds are the kinds a pipeline holds at most once, under their own
// id: the machine addresses them by that id.
var fixedKinds = map[StageID]bool{StagePlan: true, StagePR: true, StagePRReview: true, StageMerge: true}

// Validate reports why a template cannot run: wrapped ErrInvalidTemplate.
func (t Template) Validate() error {
	fail := func(format string, args ...any) error {
		return fmt.Errorf("%w: %s", ErrInvalidTemplate, fmt.Sprintf(format, args...))
	}
	if !templateIDPattern.MatchString(t.ID) {
		return fail("id %q must be lower-case letters, digits, - or _ (at most 32)", t.ID)
	}
	if strings.TrimSpace(t.Name) == "" {
		return fail("name is required")
	}
	if len(t.Stages) < 2 {
		return fail("a template needs the plan stage and at least one more")
	}
	if len(t.Stages) > maxTemplateStages {
		return fail("at most %d stages", maxTemplateStages)
	}
	seen := map[StageID]int{}
	for i, s := range t.Stages {
		if !stageIDPattern.MatchString(string(s.ID)) {
			return fail("stage id %q must be lower-case letters, digits or _ (at most 32)", s.ID)
		}
		if _, dup := seen[s.ID]; dup {
			return fail("stage %q is listed twice", s.ID)
		}
		seen[s.ID] = i
		kind := s.Kind
		if kind == "" {
			kind = s.ID
		}
		switch kind {
		case StagePlan, StageBuild, StageReview, StagePR, StagePRReview, StageMerge:
		default:
			return fail("stage %q: kind %q is not one of plan, build, review, pr, pr_review, merge", s.ID, kind)
		}
		if (fixedKinds[kind] || fixedKinds[s.ID]) && kind != s.ID {
			return fail("stage %q: the %s stage keeps its own id and kind", s.ID, kindOrID(kind, s.ID))
		}
		if len(s.Instructions) > maxTemplateInstruction || len(s.FixInstructions) > maxTemplateInstruction {
			return fail("stage %q: instructions are longer than %d bytes", s.ID, maxTemplateInstruction)
		}
		if strings.Contains(s.Instructions+s.FixInstructions, "<focus-") || strings.Contains(s.Instructions+s.FixInstructions, "</focus-") {
			return fail("stage %q: instructions must not contain <focus-…> tags", s.ID)
		}
		if !s.checkBotID() {
			return fail("stage %q: bot %q cannot do a stage", s.ID, s.Bot)
		}
	}
	if t.Stages[0].ID != StagePlan {
		return fail("the first stage must be plan")
	}
	pr, hasPR := seen[StagePR]
	for _, id := range []StageID{StagePRReview, StageMerge} {
		at, ok := seen[id]
		if !ok {
			continue
		}
		if !hasPR || at < pr {
			return fail("the %s stage needs the pr stage before it", id)
		}
	}
	if review, ok := seen[StagePRReview]; ok {
		if merge, ok := seen[StageMerge]; ok && merge < review {
			return fail("the merge stage comes after pr_review")
		}
	}
	return nil
}

func kindOrID(kind, id StageID) StageID {
	if fixedKinds[kind] {
		return kind
	}
	return id
}

// devPlanInstructions is the dev template's plan stage: the generic plan
// instructions plus how wide the verification must be.
const devPlanInstructions = stagePlanInstructions + devVerifyScopeInstructions

// devVerifyScopeInstructions widen the verification only for a change that
// reaches past its own files: a plan that listed just the tests it edited
// passed locally and in review, then failed the pull request's full suite
// (#1197). It is conditional on purpose — the commands run after every
// build turn, so asking every plan for the full CI scope would slow them all.
const devVerifyScopeInstructions = " Match the verification to what the change can break: when it touches code other " +
	"parts share (an app shell or layout, a component or style present on every screen, a shared helper), list the " +
	"full suite the repository's CI runs on pull requests — its instructions usually name the preflight commands — " +
	"not only the tests you edit."

// DevTemplate is the development loop: plan → build → review → pr →
// pr_review → merge, with each kind's default instructions.
//
// It ends at merge on purpose. It had a seventh stage, "release", for a few
// days (#1166): every pipeline then cut its own release, five in two days.
// Merged work is released in batches by the release train instead
// (tarsserver/focus_release.go), which starts a pipeline of this same
// template whose build stage is the release. A repository that does want a
// release per task can say so with a user template: a build-kind stage after
// merge works as it did.
func DevTemplate() Template {
	stages := make([]TemplateStage, 0, len(StageOrder))
	for _, id := range StageOrder {
		stage := TemplateStage{ID: id}
		if id == StagePlan {
			stage.Instructions = devPlanInstructions
		}
		stages = append(stages, stage)
	}
	return Template{
		ID: DevTemplateID, Name: "Development", Builtin: true, Stages: stages,
		Description: "Plan, build, review, pull request, CI review, merge.",
	}
}

// BuiltinTemplates are the templates shipped with the server, the
// development one first.
func BuiltinTemplates() []Template {
	return []Template{DevTemplate(), writingTemplate(), researchTemplate(), WebAppTemplate()}
}

func writingTemplate() Template {
	return Template{
		ID: "writing", Name: "Writing", Builtin: true,
		Description: "Fiction and long-form writing: outline, draft, revise.",
		Stages: []TemplateStage{
			{ID: StagePlan, Label: "Outline", Instructions: "Do not write the manuscript yet. Read what already exists in the folder, then propose a plan: " +
				"the premise, point of view and tone in the goal line; one task per chapter or scene in order, " +
				"each with what \"done\" means (the file it is written to, what happens in it, a rough length). " +
				"Verification commands are optional (a word count, a spell check); leave them empty when none apply. " +
				"The author approves or edits the plan before anything is written."},
			{ID: "draft", Kind: StageBuild, Label: "Draft", Instructions: "Write the approved chapters or scenes in order, each to the file its task names. " +
				"Keep to the outline, the point of view and the tone; do not summarize where a scene should be written. " +
				"If the story needs a decision only the author can make, ask it as a decision in the report instead of guessing."},
			{ID: "revise", Kind: StageReview, Label: "Revise", Instructions: "Read the whole draft as an editor. " +
				"Each finding names the file and line and says what fails the reader there and why: " +
				"a continuity error, a character acting against what was established, a scene that drags or is skipped, " +
				"an unclear sentence, a change of tone or point of view.",
				FixInstructions: "Revise only the passages the listed findings name; keep everything else as written."},
		},
	}
}

func researchTemplate() Template {
	return Template{
		ID: "research", Name: "Research", Builtin: true,
		Description: "Research a question: scope, investigate, write the report, check it.",
		Stages: []TemplateStage{
			{ID: StagePlan, Label: "Scope", Instructions: "Do not start the research yet. Propose a plan: the question and what is out of scope in the goal line; " +
				"tasks for the research stage (one per sub-question, each naming the kind of source that would answer it) with \"stage\":\"research\", " +
				"and tasks for the report stage (the report file and its sections) with \"stage\":\"report\". " +
				"Verification commands are optional; leave them empty when none apply. " +
				"The requester approves or edits the plan before the research starts."},
			{ID: "research", Kind: StageBuild, Label: "Research", Instructions: "Answer the approved sub-questions in order. " +
				"Use the sources you can actually reach (files in the folder, web search and fetch when available) and write what you find to a notes file: " +
				"each claim with its source (URL or file) and, for anything dated, the date. " +
				"Record what you could not find or verify as open, never as fact."},
			{ID: "report", Kind: StageBuild, Label: "Report", Instructions: "Write the report from the notes, to the file the plan names: " +
				"the answer first, then the evidence for it, the open questions, and the list of sources. " +
				"Every claim in the report must trace to a source in the notes; mark estimates and inferences as such."},
			{ID: "check", Kind: StageReview, Label: "Check", Instructions: "Check the report against the notes and the sources. " +
				"Each finding names the file and line of the report and says what is wrong there: " +
				"a claim with no source, a claim its source does not support, a number or date copied wrong, a conclusion the evidence does not carry, " +
				"a sub-question left unanswered.",
				FixInstructions: "Correct only what the listed findings name: fix the claim, add its source, or mark it as open. Keep the rest of the report as written."},
		},
	}
}

// LoadTemplates returns the built-in templates followed by the valid user
// templates of dir (<workspace>/focus-templates/*.yaml|*.yml|*.json, by file
// name), and a diagnostic for each file that was not loaded. A user template
// never replaces a built-in one. A missing folder is no error.
func LoadTemplates(dir string) ([]Template, []TemplateDiagnostic) {
	out := BuiltinTemplates()
	taken := map[string]bool{}
	for _, t := range out {
		taken[t.ID] = true
	}
	if strings.TrimSpace(dir) == "" {
		return out, nil
	}
	// Stat first: reading a file as a folder reports "not found" on Windows.
	info, err := os.Stat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil
		}
		return out, []TemplateDiagnostic{{Source: TemplateDirName, Error: err.Error()}}
	}
	if !info.IsDir() {
		return out, []TemplateDiagnostic{{Source: TemplateDirName, Error: "not a folder"}}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out, []TemplateDiagnostic{{Source: TemplateDirName, Error: err.Error()}}
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		switch strings.ToLower(filepath.Ext(e.Name())) {
		case ".yaml", ".yml", ".json":
			if !e.IsDir() {
				names = append(names, e.Name())
			}
		}
	}
	sort.Strings(names)
	var diags []TemplateDiagnostic
	for _, name := range names {
		t, err := readTemplateFile(filepath.Join(dir, name))
		if err == nil && taken[t.ID] {
			err = fmt.Errorf("%w: id %q is already taken", ErrInvalidTemplate, t.ID)
		}
		if err != nil {
			diags = append(diags, TemplateDiagnostic{Source: name, Error: err.Error()})
			continue
		}
		t.Source = name
		taken[t.ID] = true
		out = append(out, t)
	}
	return out, diags
}

// FindTemplate returns the template with id among the built-in ones and
// dir's; an empty id is the development template.
func FindTemplate(dir, id string) (Template, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return DevTemplate(), true
	}
	templates, _ := LoadTemplates(dir)
	for _, t := range templates {
		if t.ID == id {
			return t, true
		}
	}
	return Template{}, false
}

// normalizeTemplate trims every text field of t, whether it came from a
// file on disk or an API request; it never touches Builtin or Source.
func normalizeTemplate(t Template) Template {
	t.ID = strings.TrimSpace(t.ID)
	t.Name = strings.TrimSpace(t.Name)
	t.Description = strings.TrimSpace(t.Description)
	for i := range t.Stages {
		s := &t.Stages[i]
		s.ID = StageID(strings.TrimSpace(string(s.ID)))
		s.Kind = StageID(strings.TrimSpace(string(s.Kind)))
		s.Label = strings.TrimSpace(s.Label)
		s.Instructions = strings.TrimSpace(s.Instructions)
		s.FixInstructions = strings.TrimSpace(s.FixInstructions)
		s.Bot = strings.TrimSpace(s.Bot)
	}
	return t
}

func readTemplateFile(path string) (Template, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Template{}, err
	}
	if info.Size() > maxTemplateFileBytes {
		return Template{}, fmt.Errorf("%w: file is larger than %d bytes", ErrInvalidTemplate, maxTemplateFileBytes)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return Template{}, err
	}
	base := filepath.Base(path)
	return ParseTemplate(raw, filepath.Ext(path), strings.TrimSuffix(base, filepath.Ext(base)))
}

// ParseTemplate decodes the bytes of a user template file — JSON when ext
// is ".json", YAML otherwise — then normalizes and validates it the way
// LoadTemplates does. fallbackID is the id of a file that declares none.
// The hub installer uses it to check a downloaded template before it is
// written to the workspace.
func ParseTemplate(raw []byte, ext, fallbackID string) (Template, error) {
	if len(raw) > maxTemplateFileBytes {
		return Template{}, fmt.Errorf("%w: file is larger than %d bytes", ErrInvalidTemplate, maxTemplateFileBytes)
	}
	var t Template
	var err error
	if strings.EqualFold(ext, ".json") {
		err = json.Unmarshal(raw, &t)
	} else {
		err = yaml.Unmarshal(raw, &t)
	}
	if err != nil {
		return Template{}, fmt.Errorf("%w: %v", ErrInvalidTemplate, err)
	}
	t = normalizeTemplate(t)
	if t.ID == "" {
		t.ID = strings.TrimSpace(fallbackID)
	}
	t.Builtin, t.Source = false, ""
	if err := t.Validate(); err != nil {
		return Template{}, err
	}
	return t, nil
}

// RenderTemplateYAML renders t as the YAML a saved user template file
// holds: normalized, never built-in, never carrying a source path.
func RenderTemplateYAML(t Template) ([]byte, error) {
	t = normalizeTemplate(t)
	t.Builtin, t.Source = false, ""
	raw, err := yaml.Marshal(t)
	if err != nil {
		return nil, fmt.Errorf("%w: render yaml: %v", ErrInvalidTemplate, err)
	}
	return raw, nil
}

// templateFilePath is the file a template this package writes lives at:
// always its id plus .yaml, so a later SaveTemplate or DeleteTemplate can
// find it without reading every file in dir.
func templateFilePath(dir, id string) string {
	return filepath.Join(dir, id+".yaml")
}

// removeTemplateFiles removes id's template file under every extension
// LoadTemplates reads, reporting whether any file existed. This is a
// fallback for when existingTemplateSource found no recorded file (the id
// never existed) — once a template has been loaded at least once, its
// real Source is known and that exact file is removed instead of this
// guess, because a hand-authored template is never required to be named
// after its own id.
//
// id is re-checked against templateIDPattern right here, next to the
// filesystem calls it guards (a caller's Template.Validate already
// guarantees this for a saved template, but a static path-injection
// scanner cannot see across that call boundary, and a future caller might
// not go through Validate at all): the pattern allows no "/" or "..", so
// it is a complete guard against filepath.Join(dir, id+ext) ever
// resolving outside dir.
func removeTemplateFiles(dir, id string) bool {
	if !templateIDPattern.MatchString(id) {
		return false
	}
	removed := false
	for _, ext := range []string{".yaml", ".yml", ".json"} {
		if err := os.Remove(filepath.Join(dir, id+ext)); err == nil {
			removed = true
		}
	}
	return removed
}

// existingTemplateSource returns the file name id's current, already-saved
// user template is actually stored under (LoadTemplates' Source), or ""
// when id is not a loaded user template. SaveTemplate and DeleteTemplate
// use this instead of assuming "<id>.yaml": a hand-authored template file
// can declare any id regardless of its own filename, so guessing the name
// orphans the real file (left on disk under its old name, permanently
// failing to load as a duplicate id) and, for a delete, can even let the
// orphan's stale content reappear once the newer file is gone.
func existingTemplateSource(dir, id string) string {
	if id == "" {
		return ""
	}
	existing, _ := LoadTemplates(dir)
	for _, e := range existing {
		if !e.Builtin && e.ID == id {
			return e.Source
		}
	}
	return ""
}

// PrepareTemplateSave normalizes and validates t as a candidate to save to
// dir under originalID (see SaveTemplate's rules on built-in and taken
// ids), without writing anything. A draft endpoint uses this to check an
// AI-proposed template before it is shown to the user, so a bad draft
// fails before any file is touched.
func PrepareTemplateSave(dir, originalID string, t Template) (Template, error) {
	originalID = strings.TrimSpace(originalID)
	t = normalizeTemplate(t)
	t.Builtin, t.Source = false, ""
	if err := t.Validate(); err != nil {
		return Template{}, err
	}
	for _, b := range BuiltinTemplates() {
		if b.ID == t.ID {
			return Template{}, fmt.Errorf("%w: id %q is a built-in template and cannot be replaced", ErrInvalidTemplate, t.ID)
		}
	}
	existing, _ := LoadTemplates(dir)
	for _, e := range existing {
		if e.Builtin || e.ID == originalID {
			continue
		}
		if e.ID == t.ID {
			return Template{}, fmt.Errorf("%w: id %q is already taken", ErrInvalidTemplate, t.ID)
		}
	}
	return t, nil
}

// SaveTemplate validates t and writes it to dir as a user template
// (<workspace>/focus-templates/<id>.yaml), creating dir if needed. t's id
// can never be a built-in one or another user template's. originalID is
// the id of the template being edited ("" for a new one); once the new
// file is written, SaveTemplate removes originalID's previous file — by
// its recorded Source, not a guessed "<id>.yaml" (existingTemplateSource)
// — whenever that differs from the file just written, whether because the
// id changed (a rename) or because the template was hand-authored under a
// different file name to begin with. It returns the normalized template
// actually saved.
//
// It never changes which bot does a stage (ErrBotAssignments);
// SaveTemplateWith does, when its caller allows it.
func SaveTemplate(dir, originalID string, t Template) (Template, error) {
	return SaveTemplateWith(dir, originalID, t, nil)
}

// SaveTemplateWith is SaveTemplate that calls allow before it changes which
// bot does a stage. allow's error is returned as is and nothing is written.
func SaveTemplateWith(dir, originalID string, t Template, allow func(BotEdit) error) (Template, error) {
	if strings.TrimSpace(dir) == "" {
		return Template{}, fmt.Errorf("%w: no workspace to save templates in", ErrInvalidTemplate)
	}
	defer lockTemplates(dir)()
	saved, err := saveTemplateLocked(dir, originalID, t, allow)
	if err != nil {
		return Template{}, err
	}
	// The file is written: a version that cannot be recorded now is
	// recorded as found the next time a pipeline starts from it
	// (EnsureTemplateVersion), so the save itself stands.
	_, _ = recordTemplateVersionLocked(dir, saved, VersionSaved, 0, templateNow())
	return saved, nil
}

// saveTemplateLocked is SaveTemplateWith with dir's template lock held.
func saveTemplateLocked(dir, originalID string, t Template, allow func(BotEdit) error) (Template, error) {
	originalID = strings.TrimSpace(originalID)
	// Looked up before anything is written: once the new file exists, an
	// id shared with a hand-authored file (same id, mismatched name) would
	// make LoadTemplates report the old one as a diagnostic instead of
	// resolving it, hiding the very file this needs to remove.
	oldSource := existingTemplateSource(dir, originalID)
	t, err := PrepareTemplateSave(dir, originalID, t)
	if err != nil {
		return Template{}, err
	}
	raw, err := RenderTemplateYAML(t)
	if err != nil {
		return Template{}, err
	}
	if len(raw) > maxTemplateFileBytes {
		return Template{}, fmt.Errorf("%w: file is larger than %d bytes", ErrInvalidTemplate, maxTemplateFileBytes)
	}
	replaced := []string{t.ID + ".yaml"}
	if oldSource == "" && originalID != t.ID {
		replaced = append(replaced, templateFileNames(originalID)...)
	}
	if err := allowBotEdit(dir, originalID, t, replaced, allow); err != nil {
		return Template{}, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Template{}, fmt.Errorf("create %s: %w", TemplateDirName, err)
	}
	// t.Validate() (via PrepareTemplateSave above) already guarantees
	// t.ID matches templateIDPattern — no "/" or "..", so this can never
	// resolve outside dir. Re-checked right here, next to the writes it
	// guards, the same reasoning as removeTemplateFiles's local check.
	if !templateIDPattern.MatchString(t.ID) {
		return Template{}, fmt.Errorf("%w: id %q is not safe to save", ErrInvalidTemplate, t.ID)
	}
	path := templateFilePath(dir, t.ID)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return Template{}, fmt.Errorf("write template: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return Template{}, fmt.Errorf("write template: %w", err)
	}
	if oldSource != "" {
		if oldPath := filepath.Join(dir, oldSource); oldPath != path {
			_ = os.Remove(oldPath)
		}
	} else if originalID != "" && originalID != t.ID {
		// No recorded source (e.g. the id was never actually loaded) but
		// still a rename by the caller's account: fall back to the old
		// convention-based guess rather than leaving nothing cleaned up.
		removeTemplateFiles(dir, originalID)
	}
	t.Source = t.ID + ".yaml"
	return t, nil
}

// DeleteTemplate removes a user template of dir by id. A built-in or
// unknown id is an error. The file removed is the one LoadTemplates
// actually read it from (existingTemplateSource), not a guessed
// "<id>.yaml" — the same reasoning as SaveTemplate's cleanup.
//
// It never deletes a template that names bots (ErrBotAssignments);
// DeleteTemplateWith does, when its caller allows it.
func DeleteTemplate(dir, id string) error {
	return DeleteTemplateWith(dir, id, nil)
}

// DeleteTemplateWith is DeleteTemplate that calls allow before it deletes a
// template that names bots. allow's error is returned as is and nothing is
// deleted.
func DeleteTemplateWith(dir, id string, allow func(BotEdit) error) error {
	defer lockTemplates(dir)()
	id = strings.TrimSpace(id)
	for _, b := range BuiltinTemplates() {
		if b.ID == id {
			return fmt.Errorf("%w: id %q is a built-in template and cannot be deleted", ErrInvalidTemplate, id)
		}
	}
	source := existingTemplateSource(dir, id)
	var replaced []string
	if source == "" {
		replaced = templateFileNames(id)
	}
	if err := allowBotEdit(dir, id, Template{}, replaced, allow); err != nil {
		return err
	}
	if source != "" {
		if err := os.Remove(filepath.Join(dir, source)); err != nil {
			return fmt.Errorf("%w: id %q not found", ErrInvalidTemplate, id)
		}
		return nil
	}
	if !removeTemplateFiles(dir, id) {
		return fmt.Errorf("%w: id %q not found", ErrInvalidTemplate, id)
	}
	return nil
}

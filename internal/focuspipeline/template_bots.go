package focuspipeline

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/devlikebear/tars/internal/bots"
	"gopkg.in/yaml.v3"
)

// Which bot does a stage is a person's choice (bots.go). SaveTemplate and
// DeleteTemplate refuse to add, change or remove one, whoever calls them.
// SaveTemplateWith and DeleteTemplateWith ask their caller first, under the
// folder's lock, so what was asked about is what is written.
//
// A template file is not approved the way a bot record is: anyone who can
// write the file can change it. Saves and deletes by another process (the
// CLI, a text editor) do not take this lock.

var (
	// ErrBotAssignments is a save or delete that would change which bot
	// does a stage, with nobody to allow it.
	ErrBotAssignments = errors.New("this would change which bots do the template's stages; change them on the templates page at this computer")
	// ErrTemplateInTheWay is a save or delete that would replace a file
	// that is not a loaded template and names bots, or may name them: they
	// cannot be shown to anyone first.
	ErrTemplateInTheWay = errors.New("a template file that could not be loaded may name bots; fix or remove that file first")
)

// Why an assignment changes (BotChange.Reason).
const (
	BotAdded        = "added"
	BotReplaced     = "replaced"
	BotCleared      = "cleared"
	BotStageRemoved = "stage_removed"
	BotKindChanged  = "kind_changed"
)

// BotChange is one change to which bot does a stage. Before is empty when
// the stage named none, After when it will name none.
type BotChange struct {
	Stage  StageID `json:"stage"`
	Before string  `json:"before,omitempty"`
	After  string  `json:"after,omitempty"`
	Reason string  `json:"reason"`
}

// BotEdit is what a save or delete would do to the bots. Version identifies
// the content of the saved file it replaces, empty when there is none.
type BotEdit struct {
	Changes []BotChange
	Version string
}

// NamesBots reports whether any stage names a bot.
func (t Template) NamesBots() bool {
	return slices.ContainsFunc(t.Stages, func(s TemplateStage) bool { return s.Bot != "" })
}

// BotIDs lists the different bots the stages name, in stage order.
func (t Template) BotIDs() []string {
	var out []string
	for _, s := range t.Stages {
		if s.Bot != "" && !slices.Contains(out, s.Bot) {
			out = append(out, s.Bot)
		}
	}
	return out
}

// WithoutBots is a copy of t whose stages name no bot.
func (t Template) WithoutBots() Template {
	t.Stages = slices.Clone(t.Stages)
	for i := range t.Stages {
		t.Stages[i].Bot = ""
	}
	return t
}

// KeepBots is t with the bots of base: a stage with the same id and kind
// keeps its bot, and every other stage names none. Whatever bots t had are
// ignored. A renamed stage is a new one: the server does not guess.
func (t Template) KeepBots(base Template) Template {
	t = t.WithoutBots()
	for i, s := range t.Stages {
		if j := templateStageIndex(base.Stages, s.ID); j >= 0 && base.Stages[j].kind() == s.kind() {
			t.Stages[i].Bot = base.Stages[j].Bot
		}
	}
	return t
}

func (s TemplateStage) kind() StageID {
	if s.Kind != "" {
		return s.Kind
	}
	return s.ID
}

func templateStageIndex(stages []TemplateStage, id StageID) int {
	return slices.IndexFunc(stages, func(s TemplateStage) bool { return s.ID == id })
}

// BotChanges lists how after's bots differ from before's: after's stages in
// order, then the ones it dropped. A stage whose kind changed is a new
// stage, so keeping its bot is a change too. Order alone changes nothing.
func BotChanges(before, after Template) []BotChange {
	var out []BotChange
	for _, s := range after.Stages {
		was := ""
		sameKind := true
		if i := templateStageIndex(before.Stages, s.ID); i >= 0 {
			was, sameKind = before.Stages[i].Bot, before.Stages[i].kind() == s.kind()
		}
		change := BotChange{Stage: s.ID, Before: was, After: s.Bot}
		switch {
		case was == "" && s.Bot == "":
			continue
		case was == "":
			change.Reason = BotAdded
		case !sameKind:
			change.Reason = BotKindChanged
		case was == s.Bot:
			continue
		case s.Bot == "":
			change.Reason = BotCleared
		default:
			change.Reason = BotReplaced
		}
		out = append(out, change)
	}
	for _, s := range before.Stages {
		if s.Bot != "" && templateStageIndex(after.Stages, s.ID) < 0 {
			out = append(out, BotChange{Stage: s.ID, Before: s.Bot, Reason: BotStageRemoved})
		}
	}
	return out
}

// checkBotID is the part of Validate that needs no workspace.
func (s TemplateStage) checkBotID() bool {
	return s.Bot == "" || (bots.ValidID(s.Bot) && s.Bot != bots.CheckerID)
}

// templateLocks serializes the saves and deletes of one templates folder in
// this process.
var templateLocks sync.Map // clean dir → *sync.Mutex

func lockTemplates(dir string) func() {
	mu, _ := templateLocks.LoadOrStore(filepath.Clean(dir), &sync.Mutex{})
	m := mu.(*sync.Mutex)
	m.Lock()
	return m.Unlock
}

// ErrTemplateChanged is a template file that changed while it was read.
var ErrTemplateChanged = errors.New("the template changed while it was being read; try again")

// SavedTemplate is the user template saved under id and the version of its
// file, from one read. The version is empty when there is none.
func SavedTemplate(dir, id string) (Template, string, error) {
	id = strings.TrimSpace(id)
	source := existingTemplateSource(dir, id)
	if source == "" {
		return Template{}, "", nil
	}
	raw, err := os.ReadFile(filepath.Join(dir, source))
	if err != nil {
		return Template{}, "", ErrTemplateChanged
	}
	t, err := ParseTemplate(raw, filepath.Ext(source), strings.TrimSuffix(source, filepath.Ext(source)))
	if err != nil || t.ID != id {
		return Template{}, "", ErrTemplateChanged
	}
	t.Source = source
	sum := sha256.Sum256(raw)
	return t, hex.EncodeToString(sum[:]), nil
}

// allowBotEdit asks allow about a change from saved to next. The folder's
// lock is held. alsoReplaced are the other files that would be written over
// or removed.
func allowBotEdit(dir, id string, next Template, alsoReplaced []string, allow func(BotEdit) error) error {
	saved, version, err := SavedTemplate(dir, id)
	if err != nil {
		return err
	}
	for _, name := range alsoReplaced {
		if name != saved.Source && TemplateFileMayNameBots(dir, name) {
			return ErrTemplateInTheWay
		}
	}
	changes := BotChanges(saved, next)
	if len(changes) == 0 {
		return nil
	}
	if allow == nil {
		return ErrBotAssignments
	}
	return allow(BotEdit{Changes: changes, Version: version})
}

// botKey finds a stage's bot field in text that does not parse.
var botKey = regexp.MustCompile(`(?m)["']?\bbot\b["']?\s*:`)

// templateFilePattern is what SaveTemplate and removeTemplateFiles name
// files: an id that templateIDPattern allows, so no separator or "..".
var templateFilePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}\.(yaml|yml|json)$`)

// TemplateFileMayNameBots reports whether the file name of dir names a bot,
// or cannot be ruled out. Unlike LoadTemplates it accepts a template that
// could not run. A missing file names none.
func TemplateFileMayNameBots(dir, name string) bool {
	if !templateFilePattern.MatchString(name) {
		return true
	}
	path := filepath.Join(dir, name)
	raw, err := os.ReadFile(path)
	if err != nil {
		return confirmFileMissing(path, err) != nil
	}
	var t Template
	if strings.EqualFold(filepath.Ext(name), ".json") {
		err = json.Unmarshal(raw, &t)
	} else {
		err = yaml.Unmarshal(raw, &t)
	}
	return t.NamesBots() || (err != nil && botKey.Match(raw))
}

// templateFileNames are the names removeTemplateFiles looks under.
func templateFileNames(id string) []string {
	if !templateIDPattern.MatchString(id) {
		return nil
	}
	return []string{id + ".yaml", id + ".yml", id + ".json"}
}

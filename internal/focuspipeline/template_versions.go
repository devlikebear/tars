package focuspipeline

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Template versions (docs/decisions/focus-first-autonomy.md §7a). Every
// save of a user template makes a version; old ones are kept; a pipeline
// records the template id and version it started from (Pipeline.
// TemplateVersion). A rollback is a new version made from an old one: the
// history is never rewritten.
//
// A version's content is the template as RenderTemplateYAML writes it, so
// the hash does not depend on whether the file is YAML or JSON, or how it
// was spaced. Versions live next to the templates:
//
//	<workspace>/focus-templates/.versions/<id>/index.json
//	<workspace>/focus-templates/.versions/<id>/v<n>.yaml
//
// LoadTemplates never reads the folder (it is a folder, and has no
// template extension). Built-in templates are in the binary and cannot be
// edited: they have no stored versions, and a pipeline started from one
// records version 0 and the hash of the binary's copy.
//
// A file changed outside SaveTemplate — by hand, or by the TARS Hub
// installer, which writes its own file and keeps its own sha256 — is
// recorded as a version with reason "found" the next time a pipeline
// starts from it (EnsureTemplateVersion). The template file itself is never
// rewritten for a version, so the hub's own check is unaffected.

// TemplateVersionsDirName is the folder under the templates folder that
// holds every user template's versions.
const TemplateVersionsDirName = ".versions"

// Why a version was made.
const (
	VersionSaved    = "saved"    // SaveTemplate: the screen, the API, a draft saved
	VersionRestored = "restored" // RestoreTemplateVersion, from RestoredFrom
	VersionFound    = "found"    // the file changed outside SaveTemplate
	VersionProposal = "proposal" // a template proposal applied (template_proposal.go), Proposal names it
	VersionBuiltin  = "builtin"  // a built-in template: the binary's copy, never stored
)

// ErrTemplateVersionNotFound is a version a template does not have.
var ErrTemplateVersionNotFound = errors.New("focus template version not found")

// TemplateVersion is one recorded version of a user template.
type TemplateVersion struct {
	N    int       `json:"n"`
	Hash string    `json:"hash"`
	At   time.Time `json:"at"`
	// Reason is VersionSaved, VersionRestored or VersionFound (VersionBuiltin
	// only on the single, unstored entry a built-in template reports).
	Reason       string `json:"reason"`
	RestoredFrom int    `json:"restored_from,omitempty"`
	// Proposal is the id of the template proposal a VersionProposal applied.
	Proposal string `json:"proposal,omitempty"`
}

// TemplateRef is the template a pipeline started from: its id, the version
// (0 for a built-in template, or when it could not be recorded) and the
// hash of the content the stages were copied from.
type TemplateRef struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
	Hash    string `json:"hash"`
	Builtin bool   `json:"builtin,omitempty"`
}

type templateVersionIndex struct {
	ID       string            `json:"id"`
	Versions []TemplateVersion `json:"versions"`
	// AutoApply applies this template's proposals as they come (§7b, D3).
	// Kept here, never in the template file, so a template shared or
	// installed from the hub does not turn it on by itself.
	AutoApply bool `json:"auto_apply,omitempty"`
}

// templateNow is the clock versions are stamped with; tests replace it.
var templateNow = time.Now

// TemplateHash is the sha256 (hex) of t as a saved file holds it.
func TemplateHash(t Template) string {
	raw, err := RenderTemplateYAML(t)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// versionsDir is id's versions folder, or "" when id is not a template id
// (re-checked here, next to the paths it builds, as removeTemplateFiles
// does: the pattern allows no separator or "..").
func versionsDir(dir, id string) string {
	if strings.TrimSpace(dir) == "" || !templateIDPattern.MatchString(id) {
		return ""
	}
	return filepath.Join(dir, TemplateVersionsDirName, id)
}

func isBuiltinTemplateID(id string) bool {
	for _, b := range BuiltinTemplates() {
		if b.ID == id {
			return true
		}
	}
	return false
}

// TemplateVersions returns id's recorded versions, oldest first. A
// template with none recorded (built-in, never saved through TARS, or an
// unknown id) has none; that is no error.
func TemplateVersions(dir, id string) ([]TemplateVersion, error) {
	idx, err := readVersionIndex(dir, strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	return idx.Versions, nil
}

func readVersionIndex(dir, id string) (templateVersionIndex, error) {
	vdir := versionsDir(dir, id)
	if vdir == "" {
		return templateVersionIndex{ID: id}, nil
	}
	raw, err := os.ReadFile(filepath.Join(vdir, "index.json"))
	if errors.Is(err, os.ErrNotExist) {
		return templateVersionIndex{ID: id}, nil
	}
	if err != nil {
		return templateVersionIndex{}, err
	}
	var idx templateVersionIndex
	if err := json.Unmarshal(raw, &idx); err != nil {
		return templateVersionIndex{}, fmt.Errorf("read template versions of %q: %w", id, err)
	}
	idx.ID = id
	return idx, nil
}

func writeFileAtomic(path string, raw []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// recordTemplateVersionLocked records t as id's next version unless the
// latest version already has its content. The caller holds dir's template
// lock. It returns the version that now matches t.
func recordTemplateVersionLocked(dir string, t Template, reason string, from int, now time.Time) (TemplateVersion, error) {
	return recordTemplateVersionWith(dir, t, TemplateVersion{Reason: reason, RestoredFrom: from}, now)
}

// recordTemplateVersionWith is recordTemplateVersionLocked with the new
// version's reason, origin and proposal given in v.
func recordTemplateVersionWith(dir string, t Template, v TemplateVersion, now time.Time) (TemplateVersion, error) {
	reason := v.Reason
	vdir := versionsDir(dir, t.ID)
	if vdir == "" {
		return TemplateVersion{}, fmt.Errorf("%w: id %q has no versions folder", ErrInvalidTemplate, t.ID)
	}
	raw, err := RenderTemplateYAML(t)
	if err != nil {
		return TemplateVersion{}, err
	}
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	idx, err := readVersionIndex(dir, t.ID)
	if err != nil {
		return TemplateVersion{}, err
	}
	if n := len(idx.Versions); n > 0 && idx.Versions[n-1].Hash == hash && reason != VersionRestored {
		return idx.Versions[n-1], nil
	}
	next := 1
	for _, v := range idx.Versions {
		if v.N >= next {
			next = v.N + 1
		}
	}
	v.N, v.Hash, v.At = next, hash, now.UTC()
	if err := os.MkdirAll(vdir, 0o755); err != nil {
		return TemplateVersion{}, fmt.Errorf("create template versions folder: %w", err)
	}
	if err := writeFileAtomic(filepath.Join(vdir, "v"+strconv.Itoa(next)+".yaml"), raw); err != nil {
		return TemplateVersion{}, fmt.Errorf("write template version: %w", err)
	}
	idx.Versions = append(idx.Versions, v)
	out, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return TemplateVersion{}, err
	}
	if err := writeFileAtomic(filepath.Join(vdir, "index.json"), out); err != nil {
		return TemplateVersion{}, fmt.Errorf("write template versions: %w", err)
	}
	return v, nil
}

// EnsureTemplateVersion returns the reference a pipeline started from t
// records. A built-in template is version 0 with the binary's hash. A user
// template's content is matched with its latest version; content no
// version has yet (a file edited by hand, installed from the hub, or saved
// before versions existed) is recorded first, as found. When that cannot be
// written the reference still names the id and hash, with version 0, and
// the error says why.
func EnsureTemplateVersion(dir string, t Template, now time.Time) (TemplateRef, error) {
	ref := TemplateRef{ID: t.ID, Hash: TemplateHash(t)}
	if ref.ID == "" {
		ref.ID = DevTemplateID
	}
	if t.Builtin || isBuiltinTemplateID(ref.ID) {
		ref.Builtin = true
		return ref, nil
	}
	if strings.TrimSpace(dir) == "" {
		return ref, nil
	}
	defer lockTemplates(dir)()
	v, err := recordTemplateVersionLocked(dir, t, VersionFound, 0, now)
	if err != nil {
		return ref, err
	}
	ref.Version, ref.Hash = v.N, v.Hash
	return ref, nil
}

// CurrentTemplateVersion is the recorded version whose content is t's, or
// 0 when none is (built-in, or changed since its last version). It reads,
// never records.
func CurrentTemplateVersion(dir string, t Template) int {
	if t.Builtin || isBuiltinTemplateID(t.ID) {
		return 0
	}
	versions, err := TemplateVersions(dir, t.ID)
	if err != nil || len(versions) == 0 {
		return 0
	}
	last := versions[len(versions)-1]
	if last.Hash != TemplateHash(t) {
		return 0
	}
	return last.N
}

// TemplateAtVersion reads version n of user template id as it was saved.
func TemplateAtVersion(dir, id string, n int) (Template, error) {
	id = strings.TrimSpace(id)
	vdir := versionsDir(dir, id)
	if vdir == "" || n < 1 {
		return Template{}, ErrTemplateVersionNotFound
	}
	versions, err := TemplateVersions(dir, id)
	if err != nil {
		return Template{}, err
	}
	known := false
	for _, v := range versions {
		if v.N == n {
			known = true
			break
		}
	}
	if !known {
		return Template{}, ErrTemplateVersionNotFound
	}
	raw, err := os.ReadFile(filepath.Join(vdir, "v"+strconv.Itoa(n)+".yaml"))
	if err != nil {
		return Template{}, fmt.Errorf("%w: %v", ErrTemplateVersionNotFound, err)
	}
	t, err := ParseTemplate(raw, ".yaml", id)
	if err != nil {
		return Template{}, err
	}
	if t.ID != id {
		return Template{}, fmt.Errorf("%w: version %d is of template %q", ErrInvalidTemplate, n, t.ID)
	}
	return t, nil
}

// RestoreTemplateVersion makes version n of user template id the current
// one by saving its content again as a new version (reason restored, from
// n). It is a save in every other way — SaveTemplateWith's rules on ids and
// bots apply, and a template deleted since is written back — so allow is
// called when the old content names other bots. Pipelines that are running
// copied their stages when they started and are untouched.
func RestoreTemplateVersion(dir, id string, n int, allow func(BotEdit) error) (Template, TemplateVersion, error) {
	if strings.TrimSpace(dir) == "" {
		return Template{}, TemplateVersion{}, fmt.Errorf("%w: no workspace to save templates in", ErrInvalidTemplate)
	}
	id = strings.TrimSpace(id)
	if isBuiltinTemplateID(id) {
		return Template{}, TemplateVersion{}, fmt.Errorf("%w: id %q is a built-in template and cannot be replaced", ErrInvalidTemplate, id)
	}
	defer lockTemplates(dir)()
	old, err := TemplateAtVersion(dir, id, n)
	if err != nil {
		return Template{}, TemplateVersion{}, err
	}
	saved, err := saveTemplateLocked(dir, id, old, allow)
	if err != nil {
		return Template{}, TemplateVersion{}, err
	}
	v, err := recordTemplateVersionLocked(dir, saved, VersionRestored, n, templateNow())
	if err != nil {
		return saved, TemplateVersion{}, err
	}
	return saved, v, nil
}

// SaveTemplateFromProposal saves t (a proposal's edits applied) under
// originalID ("" for a new copy) and records the version it makes with
// reason proposal and the proposal's id. It never changes which bot does a
// stage. It returns the saved template and its version.
func SaveTemplateFromProposal(dir, originalID string, t Template, proposalID string) (Template, TemplateVersion, error) {
	if strings.TrimSpace(dir) == "" {
		return Template{}, TemplateVersion{}, fmt.Errorf("%w: no workspace to save templates in", ErrInvalidTemplate)
	}
	defer lockTemplates(dir)()
	saved, err := saveTemplateLocked(dir, originalID, t, nil)
	if err != nil {
		return Template{}, TemplateVersion{}, err
	}
	v, err := recordTemplateVersionWith(dir, saved, TemplateVersion{Reason: VersionProposal, Proposal: proposalID}, templateNow())
	if err != nil {
		return saved, TemplateVersion{}, err
	}
	return saved, v, nil
}

// SaveTemplateVersioned is SaveTemplate that also returns the version the
// save made (or the version whose content it already was).
func SaveTemplateVersioned(dir, originalID string, t Template) (Template, TemplateVersion, error) {
	if strings.TrimSpace(dir) == "" {
		return Template{}, TemplateVersion{}, fmt.Errorf("%w: no workspace to save templates in", ErrInvalidTemplate)
	}
	defer lockTemplates(dir)()
	saved, err := saveTemplateLocked(dir, originalID, t, nil)
	if err != nil {
		return Template{}, TemplateVersion{}, err
	}
	v, err := recordTemplateVersionLocked(dir, saved, VersionSaved, 0, templateNow())
	return saved, v, err
}

// TemplateAutoApply reports whether id's proposals are applied as they come.
func TemplateAutoApply(dir, id string) bool {
	idx, err := readVersionIndex(dir, strings.TrimSpace(id))
	return err == nil && idx.AutoApply
}

// SetTemplateAutoApply turns id's automatic application on or off. A
// built-in template has no versions and cannot be: its first proposal makes
// a copy, which a person chooses to make.
func SetTemplateAutoApply(dir, id string, on bool) error {
	id = strings.TrimSpace(id)
	if isBuiltinTemplateID(id) {
		return fmt.Errorf("%w: id %q is a built-in template", ErrInvalidTemplate, id)
	}
	vdir := versionsDir(dir, id)
	if vdir == "" {
		return fmt.Errorf("%w: id %q has no versions folder", ErrInvalidTemplate, id)
	}
	defer lockTemplates(dir)()
	idx, err := readVersionIndex(dir, id)
	if err != nil {
		return err
	}
	idx.ID, idx.AutoApply = id, on
	if idx.Versions == nil {
		idx.Versions = []TemplateVersion{}
	}
	out, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(vdir, 0o755); err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(vdir, "index.json"), out)
}

// defaultTemplateFile holds the template new tasks start from when they
// name none. It sits in the versions folder, which LoadTemplates never
// reads, and no template id can name it.
const defaultTemplateFile = "default.json"

// DefaultTemplateID is the template new tasks start from when they name
// none: the one chosen with SetDefaultTemplate while it still exists,
// else the development template.
func DefaultTemplateID(dir string) string {
	if strings.TrimSpace(dir) == "" {
		return DevTemplateID
	}
	raw, err := os.ReadFile(filepath.Join(dir, TemplateVersionsDirName, defaultTemplateFile))
	if err != nil {
		return DevTemplateID
	}
	var v struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(raw, &v) != nil || v.ID == "" {
		return DevTemplateID
	}
	if _, ok := FindTemplate(dir, v.ID); !ok {
		return DevTemplateID
	}
	return v.ID
}

// SetDefaultTemplate makes id the template new tasks start from when they
// name none. The development template clears the choice.
func SetDefaultTemplate(dir, id string) error {
	id = strings.TrimSpace(id)
	if strings.TrimSpace(dir) == "" {
		return fmt.Errorf("%w: no workspace", ErrInvalidTemplate)
	}
	if _, ok := FindTemplate(dir, id); !ok || id == "" {
		return fmt.Errorf("%w: unknown template %q", ErrInvalidTemplate, id)
	}
	path := filepath.Join(dir, TemplateVersionsDirName, defaultTemplateFile)
	if id == DevTemplateID {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, _ := json.Marshal(map[string]string{"id": id})
	return writeFileAtomic(path, raw)
}

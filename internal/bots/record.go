package bots

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/devlikebear/tars/internal/secrets"
	"github.com/devlikebear/tars/pkg/llm"
	"gopkg.in/yaml.v3"
)

// Limits on a record.
const (
	MaxFileBytes        = 64 << 10
	MaxNameRunes        = 60
	MaxRoleRunes        = 160
	MaxInstructionRunes = 8000
	MaxNames            = 64
	MaxEntryRunes       = 128
)

// Code says what is wrong. A screen turns it into words, so the set is
// fixed, and it never holds a path or any of a record's text.
type Code string

const (
	CodeNotFound            Code = "not_found"
	CodeBuiltin             Code = "builtin"
	CodeNotAssignable       Code = "not_assignable"
	CodeInvalidID           Code = "invalid_id"
	CodeInvalidFile         Code = "invalid_file"
	CodeUnknownField        Code = "unknown_field"
	CodeInvalidField        Code = "invalid_field"
	CodeTooLarge            Code = "too_large"
	CodeSecret              Code = "looks_like_secret"
	CodeMissingNames        Code = "missing_names"
	CodeFileName            Code = "bad_file_name"
	CodeIDMismatch          Code = "id_mismatch"
	CodeNotAFile            Code = "not_a_file"
	CodeUnreadable          Code = "unreadable"
	CodeFolder              Code = "folder_unsafe"
	CodeFileMissing         Code = "file_missing"
	CodeNotApproved         Code = "not_approved"
	CodeChanged             Code = "changed"
	CodeApprovalsUnreadable Code = "approvals_unreadable"
	CodeVersionConflict     Code = "version_conflict"
	// CodeExistingUnreadable: a save found a file it cannot read in its
	// place. Every other code a save gives about content is about the
	// content that was sent.
	CodeExistingUnreadable Code = "existing_unreadable"
	CodeTooMany            Code = "too_many"
	CodeSaveFailed         Code = "save_failed"
	CodeApprovalNotSaved   Code = "approval_not_saved"
	CodeDeleteFailed       Code = "delete_failed"
	CodeFileNotRemoved     Code = "file_not_removed"
	CodeDraftInvalid       Code = "draft_invalid"
	CodeDraftUsedTool      Code = "draft_used_tool"
	CodeDraftFailed        Code = "draft_failed"
)

// Error is every error this package returns. Field, when set, is one of a
// record's own field names.
type Error struct {
	Code  Code
	Field string
}

func (e *Error) Error() string {
	if e.Field != "" {
		return "bots: " + string(e.Code) + " (" + e.Field + ")"
	}
	return "bots: " + string(e.Code)
}

func fail(code Code) error            { return &Error{Code: code} }
func invalidField(field string) error { return &Error{Code: CodeInvalidField, Field: field} }

// List is a list of names a record may leave out. What each state asks for
// (nothing applies it yet):
//
//   - Not set (the zero value, the field left out of the file): the record
//     says nothing. Whoever applies it must give the bot what the same stage
//     has without it, never more.
//   - Set and empty (`[]`, "none"): none of them.
//   - Set with names: these and no others.
//
// It covers what TARS hands out. A list of skills cannot hide the skills the
// owner installed in Claude Code itself.
//
// Its fields are private so that copying one cannot turn "none" into "not
// set", which would give the bot more, and so that nobody who was handed a
// record can change it.
type List struct {
	set   bool
	names []string
}

// NewList is a set list; with no names it is "none".
func NewList(names ...string) List {
	return List{set: true, names: append([]string(nil), names...)}
}

// IsSet reports whether the record says anything.
func (l List) IsSet() bool { return l.set }

// Names is a copy. It is empty both for "none" and for "not set": ask IsSet.
func (l List) Names() []string { return append([]string{}, l.names...) }

// IsZero makes both encoders leave out a list that is not set (and keep one
// that is empty).
func (l List) IsZero() bool { return !l.set }

func (l List) MarshalJSON() ([]byte, error) { return json.Marshal(l.Names()) }

// UnmarshalJSON refuses null: it could mean either "not set" or "none".
func (l *List) UnmarshalJSON(raw []byte) error {
	var names []string
	if err := json.Unmarshal(raw, &names); err != nil {
		return err
	}
	if names == nil {
		return errors.New("a list cannot be null")
	}
	*l = NewList(names...)
	return nil
}

func (l List) MarshalYAML() (any, error) { return l.Names(), nil }

// Record is one bot. An empty PermissionCeiling is no ceiling (ceiling.go).
// Only the built-in bots have no tier or instructions.
type Record struct {
	ID                string `json:"id" yaml:"id"`
	Name              string `json:"name" yaml:"name"`
	Role              string `json:"role" yaml:"role"`
	Tier              string `json:"tier,omitempty" yaml:"tier,omitempty"`
	Instructions      string `json:"instructions,omitempty" yaml:"instructions,omitempty"`
	Skills            List   `json:"skills,omitzero" yaml:"skills,omitempty"`
	Tools             List   `json:"tools,omitzero" yaml:"tools,omitempty"`
	MCPServers        List   `json:"mcp_servers,omitzero" yaml:"mcp_servers,omitempty"`
	PermissionCeiling string `json:"permission_ceiling,omitempty" yaml:"permission_ceiling,omitempty"`
}

// field reads and writes one of a record's fields; exactly one of text and
// list is set. Every check, encoding and comparison goes through fields, so
// a field added there is covered by all of them (Version and the encoders
// read the struct itself).
type field struct {
	name string
	text func(*Record) *string
	list func(*Record) *List
}

var fields = []field{
	{name: "id", text: func(r *Record) *string { return &r.ID }},
	{name: "name", text: func(r *Record) *string { return &r.Name }},
	{name: "role", text: func(r *Record) *string { return &r.Role }},
	{name: "tier", text: func(r *Record) *string { return &r.Tier }},
	{name: "instructions", text: func(r *Record) *string { return &r.Instructions }},
	{name: "skills", list: func(r *Record) *List { return &r.Skills }},
	{name: "tools", list: func(r *Record) *List { return &r.Tools }},
	{name: "mcp_servers", list: func(r *Record) *List { return &r.MCPServers }},
	{name: "permission_ceiling", text: func(r *Record) *string { return &r.PermissionCeiling }},
}

func fieldNamed(name string) (field, bool) {
	for _, f := range fields {
		if f.name == name {
			return f, true
		}
	}
	return field{}, false
}

// idPattern is the focus templates' rule. It allows no separator or dot, so
// "<id>.yaml" is always a file directly in the folder.
var idPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}\z`)

// deviceNames are not files on Windows, whatever their extension.
var deviceNames = regexp.MustCompile(`^(con|prn|aux|nul|com[0-9]|lpt[0-9])\z`)

// ValidID reports whether id can be a bot's id.
func ValidID(id string) bool { return idPattern.MatchString(id) && !deviceNames.MatchString(id) }

// Version identifies a record's whole content. Comments and layout in its
// file do not change it.
func (r Record) Version() string {
	raw, _ := json.Marshal(r) // strings and lists of strings always encode
	sum := sha256.Sum256(append([]byte("tars-bot-1\n"), raw...))
	return hex.EncodeToString(sum[:])
}

func (r Record) normalized() Record {
	for _, f := range fields {
		if f.text != nil {
			text := f.text(&r)
			*text = strings.TrimSpace(strings.ReplaceAll(*text, "\r\n", "\n"))
		}
	}
	return r
}

// Validate checks everything about an added bot's record except whether the
// names it uses are configured (Catalog.Missing).
func (r Record) Validate() error {
	if !ValidID(r.ID) {
		return invalidField("id")
	}
	if IsBuiltin(r.ID) {
		return fail(CodeBuiltin)
	}
	for _, text := range []struct {
		field, value string
		max          int
		lines        bool
	}{
		{"name", r.Name, MaxNameRunes, false},
		{"role", r.Role, MaxRoleRunes, false},
		{"instructions", r.Instructions, MaxInstructionRunes, true},
	} {
		if strings.TrimSpace(text.value) == "" || utf8.RuneCountInString(text.value) > text.max ||
			!plainText(text.value, text.lines) || holdsReportTag(text.value) {
			return invalidField(text.field)
		}
	}
	if !llm.Tier(r.Tier).Valid() {
		return invalidField("tier")
	}
	if r.PermissionCeiling != "" && modeRank(r.PermissionCeiling) < 0 {
		return invalidField("permission_ceiling")
	}
	for _, f := range fields {
		if f.list != nil && !validNames(f.list(&r).names) {
			return invalidField(f.name)
		}
	}
	return nil
}

func validNames(names []string) bool {
	if len(names) > MaxNames {
		return false
	}
	seen := map[string]bool{}
	for _, name := range names {
		if name == "" || name != strings.TrimSpace(name) || seen[name] ||
			utf8.RuneCountInString(name) > MaxEntryRunes || strings.ContainsAny(name, `/\`) || !plainText(name, false) {
			return false
		}
		seen[name] = true
	}
	return true
}

// plainText refuses characters a person reading the record would not see, or
// would see in another order: they could approve text that is not what the
// model reads. The zero-width joiners stay, because emoji and some scripts
// are written with them.
func plainText(text string, lines bool) bool {
	if !utf8.ValidString(text) {
		return false
	}
	for _, r := range text {
		switch {
		case r == '\n' || r == '\t':
			if !lines {
				return false
			}
		case r == '\u200c' || r == '\u200d':
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r), r == '\u2028', r == '\u2029',
			r >= 0xE0100 && r <= 0xE01EF: // variation selectors that can spell out hidden text
			return false
		}
	}
	return true
}

// holdsReportTag: the pipeline reads <focus-…> tags as a turn's report, as
// the same rule for templates says.
func holdsReportTag(text string) bool {
	return strings.Contains(text, "<focus-") || strings.Contains(text, "</focus-")
}

// checkSecrets runs the log redaction rules over the record's text and
// refuses a record they would change. They catch secrets TARS already knows
// (values registered from the config and the environment), "key: …"-like
// pairs whose name has key, token, secret, private or password in it, bearer
// tokens, flags such as --token, and private key blocks. They do not catch
// a credential that looks like any other word, one that was split up or
// encoded, or a personal detail. They can also refuse harmless text ("Key:
// keep it short"), which then has to be reworded.
func (r Record) checkSecrets() error {
	for _, f := range fields {
		if f.text != nil {
			if text := *f.text(&r); secrets.RedactText(text) != text {
				return &Error{Code: CodeSecret, Field: f.name}
			}
		}
	}
	return nil
}

// fromFields builds a record from decoded values, where text is a string and
// a list is a []any of strings. It is the one way in for every format, so
// all of them refuse the same things.
func fromFields(values map[string]any) (Record, error) {
	for name := range values {
		if _, ok := fieldNamed(name); !ok {
			return Record{}, fail(CodeUnknownField)
		}
	}
	var r Record
	for _, f := range fields {
		value, given := values[f.name]
		if !given {
			continue
		}
		if f.text != nil {
			text, ok := value.(string)
			// Left out is the only way to say "no ceiling".
			if !ok || text == "" {
				return Record{}, invalidField(f.name)
			}
			*f.text(&r) = text
			continue
		}
		items, ok := value.([]any)
		if !ok {
			return Record{}, invalidField(f.name)
		}
		names := make([]string, 0, len(items))
		for _, item := range items {
			name, ok := item.(string)
			if !ok {
				return Record{}, invalidField(f.name)
			}
			names = append(names, name)
		}
		*f.list(&r) = NewList(names...)
	}
	r = r.normalized()
	return r, r.Validate()
}

// ParseJSON reads and checks one record.
func ParseJSON(raw []byte) (Record, error) {
	values, err := decodeObject(raw)
	if err != nil {
		return Record{}, err
	}
	return fromFields(values)
}

// decodeObject reads exactly one JSON object of at most MaxFileBytes.
func decodeObject(raw []byte) (map[string]any, error) {
	if len(raw) > MaxFileBytes {
		return nil, fail(CodeTooLarge)
	}
	if !utf8.Valid(raw) {
		return nil, fail(CodeInvalidFile)
	}
	var values map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := dec.Decode(&values); err != nil || values == nil {
		return nil, fail(CodeInvalidFile)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, fail(CodeInvalidFile)
	}
	return values, nil
}

// ParseYAML reads and checks the content of a record file: one document, one
// mapping, each field once, no anchors, aliases or merge keys.
func ParseYAML(raw []byte) (Record, error) {
	if len(raw) > MaxFileBytes {
		return Record{}, fail(CodeTooLarge)
	}
	if !utf8.Valid(raw) {
		return Record{}, fail(CodeInvalidFile)
	}
	var doc, more yaml.Node
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	if err := dec.Decode(&doc); err != nil || len(doc.Content) != 1 {
		return Record{}, fail(CodeInvalidFile)
	}
	if err := dec.Decode(&more); !errors.Is(err, io.EOF) {
		return Record{}, fail(CodeInvalidFile)
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode || hasAnchor(root) {
		return Record{}, fail(CodeInvalidFile)
	}
	values := map[string]any{}
	for i := 0; i+1 < len(root.Content); i += 2 {
		key := root.Content[i]
		if _, twice := values[key.Value]; twice || key.Kind != yaml.ScalarNode || key.ShortTag() != "!!str" {
			return Record{}, fail(CodeInvalidFile)
		}
		values[key.Value] = yamlValue(root.Content[i+1])
	}
	return fromFields(values)
}

// yamlValue is a string, a []any of them, or nil for anything a record
// cannot hold.
func yamlValue(node *yaml.Node) any {
	switch {
	case node.Kind == yaml.ScalarNode && node.ShortTag() == "!!str":
		return node.Value
	case node.Kind == yaml.SequenceNode:
		items := make([]any, 0, len(node.Content))
		for _, item := range node.Content {
			if item.Kind != yaml.ScalarNode {
				return nil
			}
			items = append(items, yamlValue(item))
		}
		return items
	default:
		return nil
	}
}

func hasAnchor(node *yaml.Node) bool {
	if node.Anchor != "" || node.Kind == yaml.AliasNode {
		return true
	}
	for _, child := range node.Content {
		if hasAnchor(child) {
			return true
		}
	}
	return false
}

// RenderYAML is what a saved record's file holds. It reads the result back,
// so a record that would not load as the same one is never written.
func RenderYAML(r Record) ([]byte, error) {
	raw, err := yaml.Marshal(r)
	if err != nil {
		return nil, fail(CodeInvalidFile)
	}
	back, err := ParseYAML(raw)
	if err != nil {
		return nil, err
	}
	if back.Version() != r.Version() {
		return nil, fail(CodeInvalidFile)
	}
	return raw, nil
}

// Change is one field that differs. A nil Before or After is a field that is
// not set; an empty list is "none".
type Change struct {
	Field  string `json:"field"`
	Before any    `json:"before"`
	After  any    `json:"after"`
}

// Diff lists every field that differs, in the record's order. From a zero
// Record it lists every field that is set.
func Diff(before, after Record) []Change {
	changes := []Change{}
	for _, f := range fields {
		b, a := f.value(before), f.value(after)
		rawB, _ := json.Marshal(b)
		rawA, _ := json.Marshal(a)
		if !bytes.Equal(rawB, rawA) {
			changes = append(changes, Change{Field: f.name, Before: b, After: a})
		}
	}
	return changes
}

// value is the field as Change and fromFields hold it, nil when not set.
func (f field) value(r Record) any {
	if f.text != nil {
		if text := *f.text(&r); text != "" {
			return text
		}
		return nil
	}
	list := f.list(&r)
	if !list.IsSet() {
		return nil
	}
	items := []any{}
	for _, name := range list.names {
		items = append(items, name)
	}
	return items
}

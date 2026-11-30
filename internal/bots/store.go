package bots

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/devlikebear/tars/internal/atomicwrite"
)

const (
	// DirName is the workspace folder the records are in.
	DirName = "bots"
	// MaxBots is how many record files a save may leave in it. Reading has
	// no such limit, so extra files cannot hide a bot.
	MaxBots = 100

	maxApprovalsBytes = 16 << 20
	approvalsSchema   = 1
)

// Status is whether a bot can be used now. Bot.Reason says why it cannot.
type Status string

const (
	StatusReady Status = "ready"
	// StatusNeedsApproval: a person has to look at the file and approve it.
	StatusNeedsApproval Status = "needs_approval"
	StatusUnusable      Status = "unusable"
)

// Bot is one bot as a person sees it. Version is what Save, Approve and
// Delete need back. It is empty when the bot has no readable file.
type Bot struct {
	ID      string
	Builtin bool
	// Assignable is whether a stage could be given this bot now.
	Assignable bool
	Status     Status
	Reason     Code
	// Field is the record's field Reason is about, if it is about one.
	Field   string
	Version string
	// Record is the file's content, approved or not. It is nil when there is
	// no readable file.
	Record *Record
	// Approved is what was last approved, when the file does not say the same.
	Approved *Record
	Missing  Missing
}

// FileProblem is a file in the folder that is no bot. File is its name
// without a folder, made safe to show.
type FileProblem struct {
	File   string `json:"file"`
	Reason Code   `json:"reason"`
}

// Store reads and writes the records of one workspace and what was approved.
// See the package comment for what the approval does not stop.
//
// All Stores of a workspace in this process share one lock. Two server
// processes on one workspace do not. A person's editor takes no lock either:
// an edit in the moment between a save's version check and its write is
// overwritten.
type Store struct {
	dir          string
	approvalsDir string
	mu           *sync.Mutex
	// The rest are replaced only by tests.
	write        func(path string, data []byte) error
	remove       func(path string) error
	maxApprovals int
}

var workspaceLocks sync.Map // the records' folder -> *sync.Mutex

// NewStore is the store of workspaceDir. Nothing is created until a save.
func NewStore(workspaceDir string) *Store {
	s := &Store{write: atomicwrite.Write, remove: os.Remove, maxApprovals: maxApprovalsBytes}
	if workspaceDir = strings.TrimSpace(workspaceDir); workspaceDir != "" {
		if abs, err := filepath.Abs(workspaceDir); err == nil {
			workspaceDir = abs
		}
		s.dir = filepath.Join(workspaceDir, DirName)
		s.approvalsDir = filepath.Join(workspaceDir, "_shared", DirName)
	}
	lock, _ := workspaceLocks.LoadOrStore(s.dir, &sync.Mutex{})
	s.mu = lock.(*sync.Mutex)
	return s
}

// Resolve is how a bot is taken into use. It returns exactly the content
// that was checked: the file is read once, compared with what was approved,
// and its names are looked up in what available says is configured now. A
// later change to the file cannot reach the returned copy. Every other case
// is an error and gives out nothing.
func (s *Store) Resolve(id string, available func() Catalog) (Record, error) {
	if !ValidID(id) {
		return Record{}, fail(CodeInvalidID)
	}
	if id == CheckerID {
		return Record{}, fail(CodeNotAssignable)
	}
	if r, ok := builtin(id); ok {
		return r, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	approved, approvalsErr := s.readApprovals()
	bot, err := s.look(id, approved, approvalsErr, available)
	if err != nil {
		return Record{}, err
	}
	if bot.Status != StatusReady {
		return Record{}, &Error{Code: bot.Reason, Field: bot.Field}
	}
	return *bot.Record, nil
}

// Get returns one bot, usable or not.
func (s *Store) Get(id string, available func() Catalog) (Bot, error) {
	if !ValidID(id) {
		return Bot{}, fail(CodeInvalidID)
	}
	if r, ok := builtin(id); ok {
		return builtinBot(r), nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	approved, err := s.readApprovals()
	return s.look(id, approved, err, available)
}

// List returns the built-in bots, then the others by id, usable or not, and
// the files that are no bot. An approved bot whose file is gone is listed.
func (s *Store) List(available func() Catalog) ([]Bot, []FileProblem) {
	out := make([]Bot, 0, len(Builtins()))
	for _, r := range Builtins() {
		out = append(out, builtinBot(r))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	approved, approvalsErr := s.readApprovals()
	ids := map[string]bool{}
	for id := range approved {
		ids[id] = true
	}
	problems := []FileProblem{}
	names, err := s.fileNames()
	if err != nil {
		problems = append(problems, FileProblem{File: DirName, Reason: codeOf(err)})
	}
	for _, name := range names {
		id, isYAML := strings.CutSuffix(name, ".yaml")
		switch {
		case !isYAML || !ValidID(id):
			problems = append(problems, FileProblem{File: shownFileName(name), Reason: CodeFileName})
		case IsBuiltin(id):
			problems = append(problems, FileProblem{File: shownFileName(name), Reason: CodeBuiltin})
		default:
			ids[id] = true
		}
	}
	sorted := make([]string, 0, len(ids))
	for id := range ids {
		sorted = append(sorted, id)
	}
	sort.Strings(sorted)
	// One look at what is configured serves the whole list.
	catalog := available()
	for _, id := range sorted {
		// The only error is "not found": a file that has just gone.
		if bot, err := s.look(id, approved, approvalsErr, func() Catalog { return catalog }); err == nil {
			out = append(out, bot)
		}
	}
	return out, problems
}

// Save checks r, writes its file and approves it: the person who sends it
// has seen it. version is the Version of the bot it replaces, or "" for a
// new one.
//
// The file is written before the approval. A crash or a failed write in
// between leaves a file that does not match what was approved, so it needs
// approval. A save that failed after its file was written says
// CodeApprovalNotSaved, and never puts the old file back.
func (s *Store) Save(r Record, version string, available func() Catalog) (Bot, error) {
	r = r.normalized()
	if err := r.Validate(); err != nil {
		return Bot{}, err
	}
	raw, err := RenderYAML(r)
	if err != nil {
		return Bot{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	approved, err := s.readApprovals()
	if err != nil {
		return Bot{}, err
	}
	current, err := s.readRecord(r.ID)
	if err != nil {
		if codeOf(err) == CodeFolder {
			return Bot{}, err
		}
		return Bot{}, fail(CodeExistingUnreadable)
	}
	if versionOf(current) != version {
		return Bot{}, fail(CodeVersionConflict)
	}
	if current == nil {
		names, err := s.fileNames()
		if err != nil {
			return Bot{}, err
		}
		if len(names) >= MaxBots {
			return Bot{}, fail(CodeTooMany)
		}
	}
	if err := s.checkForApproval(r, available); err != nil {
		return Bot{}, err
	}
	approved[r.ID] = r
	approvals, err := s.renderApprovals(approved)
	if err != nil {
		return Bot{}, err
	}
	path, err := s.path(r.ID)
	if err != nil {
		return Bot{}, err
	}
	if err := s.write(path, raw); err != nil {
		return Bot{}, fail(CodeSaveFailed)
	}
	if err := s.write(s.approvalsPath(), approvals); err != nil {
		return Bot{}, fail(CodeApprovalNotSaved)
	}
	return s.look(r.ID, approved, nil, available)
}

// Approve approves the file as it is now, if that is still the version the
// person saw.
func (s *Store) Approve(id, version string, available func() Catalog) (Bot, error) {
	if err := changeable(id); err != nil {
		return Bot{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	approved, err := s.readApprovals()
	if err != nil {
		return Bot{}, err
	}
	current, err := s.readRecord(id)
	if err != nil {
		return Bot{}, err
	}
	if current == nil {
		if _, ok := approved[id]; ok {
			return Bot{}, fail(CodeFileMissing)
		}
		return Bot{}, fail(CodeNotFound)
	}
	if current.Version() != version {
		return Bot{}, fail(CodeVersionConflict)
	}
	if err := s.checkForApproval(*current, available); err != nil {
		return Bot{}, err
	}
	// What was read and checked above, whatever the file says by now.
	approved[id] = *current
	raw, err := s.renderApprovals(approved)
	if err != nil {
		return Bot{}, err
	}
	if err := s.write(s.approvalsPath(), raw); err != nil {
		return Bot{}, fail(CodeApprovalNotSaved)
	}
	return s.look(id, approved, nil, available)
}

// Delete removes a bot's approval, then its file. In that order, whatever
// happens in between leaves a file nobody approved, and the same content
// added again later needs approval. version is the one the list gave: "" for
// a file that cannot be read or is gone.
func (s *Store) Delete(id, version string) error {
	if err := changeable(id); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	approved, err := s.readApprovals()
	if err != nil {
		return err
	}
	path, err := s.path(id)
	if err != nil {
		return err
	}
	info, statErr := os.Lstat(path)
	hasFile := statErr == nil
	if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return fail(CodeUnreadable)
	}
	if hasFile && info.IsDir() {
		return fail(CodeNotAFile)
	}
	_, hasApproval := approved[id]
	if !hasFile && !hasApproval {
		return fail(CodeNotFound)
	}
	current, _ := s.readRecord(id)
	if versionOf(current) != version {
		return fail(CodeVersionConflict)
	}
	if hasApproval {
		delete(approved, id)
		raw, err := s.renderApprovals(approved)
		if err != nil {
			return err
		}
		if err := s.write(s.approvalsPath(), raw); err != nil {
			return fail(CodeDeleteFailed)
		}
	}
	if hasFile {
		// A link is removed itself, never what it points to.
		if err := s.remove(path); err != nil {
			return fail(CodeFileNotRemoved)
		}
	}
	return nil
}

func changeable(id string) error {
	if !ValidID(id) {
		return fail(CodeInvalidID)
	}
	if IsBuiltin(id) {
		return fail(CodeBuiltin)
	}
	return nil
}

func (s *Store) checkForApproval(r Record, available func() Catalog) error {
	if err := r.checkSecrets(); err != nil {
		return err
	}
	return available().Missing(r).err()
}

func builtinBot(r Record) Bot {
	return Bot{ID: r.ID, Builtin: true, Assignable: r.ID != CheckerID, Status: StatusReady, Version: r.Version(), Record: &r}
}

// look reads id's file once and judges that one reading.
func (s *Store) look(id string, approved map[string]Record, approvalsErr error, available func() Catalog) (Bot, error) {
	bot := Bot{ID: id, Status: StatusUnusable}
	was, hasApproval := approved[id]
	current, err := s.readRecord(id)
	if err != nil {
		var problem *Error
		if errors.As(err, &problem) {
			bot.Reason, bot.Field = problem.Code, problem.Field
		}
		if hasApproval {
			bot.Approved = &was
		}
		return bot, nil
	}
	if current == nil {
		if !hasApproval {
			return Bot{}, fail(CodeNotFound)
		}
		bot.Reason, bot.Approved = CodeFileMissing, &was
		return bot, nil
	}
	bot.Record, bot.Version = current, current.Version()
	bot.Missing = available().Missing(*current)
	switch {
	case approvalsErr != nil:
		bot.Reason = CodeApprovalsUnreadable
	case !hasApproval:
		bot.Status, bot.Reason = StatusNeedsApproval, CodeNotApproved
	case was.Version() != bot.Version:
		bot.Status, bot.Reason, bot.Approved = StatusNeedsApproval, CodeChanged, &was
	case !bot.Missing.IsZero():
		bot.Reason, bot.Field = CodeMissingNames, bot.Missing.field()
	default:
		bot.Status, bot.Assignable = StatusReady, true
	}
	return bot, nil
}

func versionOf(r *Record) string {
	if r == nil {
		return ""
	}
	return r.Version()
}

func codeOf(err error) Code {
	var problem *Error
	if errors.As(err, &problem) {
		return problem.Code
	}
	return CodeUnreadable
}

// path is id's file. The folder itself must be a real one: a link could
// point into a repository.
func (s *Store) path(id string) (string, error) {
	if s.dir == "" || !realFolder(s.dir) {
		return "", fail(CodeFolder)
	}
	// Checked again here, next to the file calls it protects: this leaves
	// no way to write a separator or "..".
	if !idPattern.MatchString(id) {
		return "", fail(CodeInvalidID)
	}
	return filepath.Join(s.dir, id+".yaml"), nil
}

// realFolder is true for a folder that is not a link, and for one that does
// not exist yet.
func realFolder(dir string) bool {
	info, err := os.Lstat(dir)
	if err != nil {
		return errors.Is(err, os.ErrNotExist)
	}
	return info.IsDir()
}

// readRecord reads id's file. It returns nil and no error when there is none.
func (s *Store) readRecord(id string) (*Record, error) {
	path, err := s.path(id)
	if err != nil {
		return nil, err
	}
	raw, err := readPlainFile(path, MaxFileBytes)
	if err != nil || raw == nil {
		return nil, err
	}
	r, err := ParseYAML(raw)
	if err != nil {
		return nil, err
	}
	if r.ID != id {
		return nil, fail(CodeIDMismatch)
	}
	return &r, nil
}

// readPlainFile reads a regular file of at most limit bytes without
// following a link. It returns nil and no error when there is none.
func readPlainFile(path string, limit int) ([]byte, error) {
	before, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fail(CodeUnreadable)
	}
	if !before.Mode().IsRegular() {
		return nil, fail(CodeNotAFile)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fail(CodeUnreadable)
	}
	defer func() { _ = f.Close() }()
	// What was opened must be what was just looked at.
	opened, err := f.Stat()
	if err != nil || !os.SameFile(before, opened) {
		return nil, fail(CodeUnreadable)
	}
	raw, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return nil, fail(CodeUnreadable)
	}
	if len(raw) > limit {
		return nil, fail(CodeTooLarge)
	}
	return raw, nil // not nil, even when the file is empty
}

// fileNames lists what looks like a record in the folder, or was probably
// meant as one, by name.
func (s *Store) fileNames() ([]string, error) {
	if s.dir == "" || !realFolder(s.dir) {
		return nil, fail(CodeFolder)
	}
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fail(CodeUnreadable)
	}
	var names []string
	for _, entry := range entries {
		switch strings.ToLower(filepath.Ext(entry.Name())) {
		case ".yaml", ".yml", ".json":
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

// shownFileName is a file name without characters that could mislead.
func shownFileName(name string) string {
	var shown strings.Builder
	for i, r := range []rune(name) {
		if i == 60 {
			shown.WriteString("…")
			break
		}
		if plainText(string(r), false) {
			shown.WriteRune(r)
		} else {
			shown.WriteRune('?')
		}
	}
	return shown.String()
}

// approvalsFile holds a full copy of each approved record, so that a screen
// can show what changed since.
type approvalsFile struct {
	Schema   int                        `json:"schema"`
	Approved map[string]json.RawMessage `json:"approved"`
}

func (s *Store) approvalsPath() string { return filepath.Join(s.approvalsDir, "approvals.json") }

// readApprovals returns what was approved. No file means nothing was. If any
// part cannot be read, none of it is used, and since Save, Approve and
// Delete all read it first, none of them writes over it. To start over, a
// person moves the file away and approves each bot again.
//
// A future release must keep accepting the records this one does, or every
// approval here becomes unreadable at once.
func (s *Store) readApprovals() (map[string]Record, error) {
	if s.approvalsDir == "" {
		return nil, fail(CodeFolder)
	}
	if !realFolder(s.approvalsDir) {
		return nil, fail(CodeApprovalsUnreadable)
	}
	raw, err := readPlainFile(s.approvalsPath(), s.maxApprovals)
	if err != nil {
		return nil, fail(CodeApprovalsUnreadable)
	}
	if raw == nil {
		return map[string]Record{}, nil
	}
	return parseApprovals(raw)
}

func parseApprovals(raw []byte) (map[string]Record, error) {
	var file approvalsFile
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil || file.Schema != approvalsSchema || file.Approved == nil {
		return nil, fail(CodeApprovalsUnreadable)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, fail(CodeApprovalsUnreadable)
	}
	approved := map[string]Record{}
	for id, entry := range file.Approved {
		r, err := ParseJSON(entry)
		if err != nil || r.ID != id {
			return nil, fail(CodeApprovalsUnreadable)
		}
		approved[id] = r
	}
	return approved, nil
}

// renderApprovals never gives what readApprovals could not read back, since
// that would stop every bot. The file is not indented: the spaces would
// count towards a record's size limit.
func (s *Store) renderApprovals(approved map[string]Record) ([]byte, error) {
	file := approvalsFile{Schema: approvalsSchema, Approved: map[string]json.RawMessage{}}
	for id, r := range approved {
		raw, err := json.Marshal(r)
		if err != nil || len(raw) > MaxFileBytes {
			return nil, fail(CodeTooLarge)
		}
		file.Approved[id] = raw
	}
	raw, err := json.Marshal(file)
	if err != nil {
		return nil, fail(CodeSaveFailed)
	}
	raw = append(raw, '\n')
	if len(raw) > s.maxApprovals {
		return nil, fail(CodeTooMany)
	}
	if _, err := parseApprovals(raw); err != nil {
		return nil, fail(CodeSaveFailed)
	}
	return raw, nil
}

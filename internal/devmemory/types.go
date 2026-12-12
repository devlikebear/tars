// Package devmemory reads the developer's own coding-agent session logs
// (Claude Code, Codex, and the Gemini CLI when asked) for development memory
// (docs/decisions/focus-first-autonomy.md §8).
//
// Reading (phase 1) parses the logs from a saved byte position into plain
// sessions, drops what TARS itself ran, keeps only the repositories on the
// target list, and reduces and redacts what is left. Extraction (phase 2,
// Run) sends each kept session once to a same-vendor model (PickModel) and
// keeps only the notes Go can check against the sent text (Verify). It is
// off by default (dev_memory.enabled). It writes read positions, notes,
// counts and its own state under <workspace>/_shared/dev-memory — never a
// copy of a log.
package devmemory

import "time"

// Tool names a coding agent whose logs are read.
type Tool string

const (
	ToolClaudeCode Tool = "claude_code"
	ToolCodex      Tool = "codex"
	// ToolGemini is the Gemini CLI's chat files (off unless
	// dev_memory.sources.gemini is set).
	ToolGemini Tool = "gemini"
)

// Role is who an entry came from.
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

// Entry is one ordered step of a session. A tool entry is the call (Tool)
// and, once its result line is read, the output (Text) and whether it
// failed.
type Entry struct {
	Role   Role
	Text   string
	Tool   string
	Failed bool
	At     time.Time
}

// Session is one agent session as read from one log file, from the file's
// saved position on.
type Session struct {
	Tool   Tool
	ID     string
	CWD    string
	Branch string
	Start  time.Time
	End    time.Time
	// Entries are the session's steps in log order.
	Entries []Entry
	// TARSRun is set when the log itself says TARS ran it: a Claude Code
	// line from `claude -p` (entrypoint sdk-cli), or a Codex session started
	// by `codex exec`. Such lines carry no entries.
	TARSRun bool
	// Offset is the byte position of the first line read for this session
	// in this read: a scan that must read the session again later (it may
	// still grow) saves no position past it.
	Offset int64
}

// Reason is why a session or a file was not read further.
type Reason string

const (
	// ReasonTARSRun: TARS ran it (sdk-cli, codex exec, a session worktree,
	// a temporary folder).
	ReasonTARSRun Reason = "tars_run"
	// ReasonNotTarget: its repository is not on the target list.
	ReasonNotTarget Reason = "not_target"
	// ReasonTooShort: fewer than MinUserMessages user messages.
	ReasonTooShort Reason = "too_short"
	// ReasonTooOld: first read of the file and the session's last entry is
	// older than the backfill window.
	ReasonTooOld Reason = "too_old"
	// ReasonUnreadable: the file could not be read or parsed at all.
	ReasonUnreadable Reason = "unreadable"
)

// Reasons lists every reason in report order.
var Reasons = []Reason{ReasonTARSRun, ReasonNotTarget, ReasonTooShort, ReasonTooOld, ReasonUnreadable}

// FileRead is what a reader returns for one file.
type FileRead struct {
	Sessions []Session
	// Offset is the byte position after the last complete line: a cut last
	// line (a session still being written) is left for the next read.
	Offset int64
}

// sessionBuilder groups lines by session id, keeping first-seen order.
type sessionBuilder struct {
	tool  Tool
	order []string
	byID  map[string]*Session
	// calls maps a session's tool call id to its entry index.
	calls map[string]map[string]int
}

func newSessionBuilder(tool Tool) *sessionBuilder {
	return &sessionBuilder{tool: tool, byID: map[string]*Session{}, calls: map[string]map[string]int{}}
}

// get returns the session id, made at start (the position of its first
// line) when it is new.
func (b *sessionBuilder) get(id string, start int64) *Session {
	if s, ok := b.byID[id]; ok {
		return s
	}
	s := &Session{Tool: b.tool, ID: id, Offset: start}
	b.byID[id] = s
	b.calls[id] = map[string]int{}
	b.order = append(b.order, id)
	return s
}

func (b *sessionBuilder) touch(s *Session, at time.Time) {
	if at.IsZero() {
		return
	}
	if s.Start.IsZero() || at.Before(s.Start) {
		s.Start = at
	}
	if at.After(s.End) {
		s.End = at
	}
}

func (b *sessionBuilder) add(s *Session, e Entry) {
	s.Entries = append(s.Entries, e)
	b.touch(s, e.At)
}

// call records a tool call so its result can find it.
func (b *sessionBuilder) call(s *Session, callID string, e Entry) {
	b.add(s, e)
	if callID != "" {
		b.calls[s.ID][callID] = len(s.Entries) - 1
	}
}

// result fills the output of the call callID; a result with no known call
// (its call was before the saved position) becomes a tool entry of its own.
func (b *sessionBuilder) result(s *Session, callID, text string, failed bool, at time.Time) {
	if i, ok := b.calls[s.ID][callID]; ok && callID != "" {
		s.Entries[i].Text = text
		s.Entries[i].Failed = failed
		b.touch(s, at)
		return
	}
	b.add(s, Entry{Role: RoleTool, Text: text, Failed: failed, At: at})
}

func (b *sessionBuilder) sessions() []Session {
	out := make([]Session, 0, len(b.order))
	for _, id := range b.order {
		out = append(out, *b.byID[id])
	}
	return out
}

func parseTime(raw string) time.Time {
	if raw == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}
	}
	return t
}

// Package focuschat keeps the record of focus chats: board items with no
// stages, each one plain visible chat session (docs/plans/focus-chat §4).
//
// The record is small on purpose. A chat's title, folder, tier and
// permission mode live on its session; this file keeps only what the
// session does not: who started it, the tasks made from it, and when it
// was last seen. It is stored at <workspace>/_shared/focus/chats.json.
package focuschat

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/devlikebear/tars/internal/session"
)

// Who started a chat.
const (
	CreatedByDesk  = "desk"
	CreatedByPhone = "phone"
)

// PreviewMax is how many runes of the last message the list shows.
const PreviewMax = 200

// ErrNotFound is a session that is not a focus chat.
var ErrNotFound = errors.New("not a focus chat")

// Task is a pipeline started from a chat.
type Task struct {
	PipelineSessionID string    `json:"pipeline_session_id"`
	At                time.Time `json:"at"`
}

// Chat is one focus chat's record.
type Chat struct {
	SessionID string `json:"session_id"`
	CreatedBy string `json:"created_by"`
	// DeviceID is the paired phone that started the chat, when one did.
	DeviceID string `json:"device_id,omitempty"`
	Tasks    []Task `json:"tasks"`
	// Engine is the engine ref the chat's turns run on, chosen when it was
	// made; "" is Auto, the tiers.
	Engine string `json:"engine,omitempty"`
	// SeenAt is when someone last had the chat open; a reply after it is
	// unread.
	SeenAt *time.Time `json:"seen_at,omitempty"`
	// Board marks the focus board input's chat (Focus v3 phase 4): one
	// per server, where the board's plain questions go. At most one record
	// carries it.
	Board bool `json:"board,omitempty"`
}

type file struct {
	Chats []Chat `json:"chats"`
}

// Store reads and writes one workspace's chats.json.
type Store struct {
	path string
}

// fileLocks makes every read-modify-write of one chats.json one step, for
// all stores over the same file (stores are cheap and made per request).
var fileLocks sync.Map

func (s *Store) lock() func() {
	mu, _ := fileLocks.LoadOrStore(s.path, &sync.Mutex{})
	m := mu.(*sync.Mutex)
	m.Lock()
	return m.Unlock
}

// New returns the store of the workspace at dir.
func New(workspaceDir string) *Store {
	return &Store{path: filepath.Join(workspaceDir, "_shared", "focus", "chats.json")}
}

// Path is the file the store keeps.
func (s *Store) Path() string { return s.path }

func (s *Store) read() (file, error) {
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return file{}, nil
	}
	if err != nil {
		return file{}, err
	}
	var f file
	if err := json.Unmarshal(raw, &f); err != nil {
		return file{}, fmt.Errorf("read focus chats: %w", err)
	}
	for i := range f.Chats {
		if f.Chats[i].Tasks == nil {
			f.Chats[i].Tasks = []Task{}
		}
	}
	return f, nil
}

func (s *Store) write(f file) error {
	if f.Chats == nil {
		f.Chats = []Chat{}
	}
	raw, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".chats-*.json")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(append(raw, '\n')); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, s.path); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

// List returns every chat's record, in the order they were added.
func (s *Store) List() ([]Chat, error) {
	unlock := s.lock()
	defer unlock()
	f, err := s.read()
	return f.Chats, err
}

// Get returns one chat's record; ok is false when the session is not a
// focus chat.
func (s *Store) Get(sessionID string) (Chat, bool, error) {
	unlock := s.lock()
	defer unlock()
	f, err := s.read()
	if err != nil {
		return Chat{}, false, err
	}
	i := index(f, sessionID)
	if i < 0 {
		return Chat{}, false, nil
	}
	return f.Chats[i], true, nil
}

// Add records a new chat. A record for the same session is replaced.
func (s *Store) Add(c Chat) error {
	c.SessionID = strings.TrimSpace(c.SessionID)
	if c.SessionID == "" {
		return errors.New("focus chat needs a session id")
	}
	if c.CreatedBy != CreatedByPhone {
		c.CreatedBy = CreatedByDesk
		c.DeviceID = ""
	}
	if c.Tasks == nil {
		c.Tasks = []Task{}
	}
	return s.update(func(f *file) error {
		if i := index(*f, c.SessionID); i >= 0 {
			f.Chats[i] = c
			return nil
		}
		f.Chats = append(f.Chats, c)
		return nil
	})
}

// MarkSeen records that the chat was seen at at. A time before the one
// already recorded is ignored.
func (s *Store) MarkSeen(sessionID string, at time.Time) (Chat, error) {
	var out Chat
	err := s.update(func(f *file) error {
		i := index(*f, sessionID)
		if i < 0 {
			return ErrNotFound
		}
		at := at.UTC()
		if seen := f.Chats[i].SeenAt; seen == nil || at.After(*seen) {
			f.Chats[i].SeenAt = &at
		}
		out = f.Chats[i]
		return nil
	})
	return out, err
}

// AddTask records a pipeline started from the chat.
func (s *Store) AddTask(sessionID, pipelineSessionID string, at time.Time) (Chat, error) {
	var out Chat
	err := s.update(func(f *file) error {
		i := index(*f, sessionID)
		if i < 0 {
			return ErrNotFound
		}
		f.Chats[i].Tasks = append(f.Chats[i].Tasks, Task{PipelineSessionID: pipelineSessionID, At: at.UTC()})
		out = f.Chats[i]
		return nil
	})
	return out, err
}

// Board is the board input's chat record, when one carries the mark.
func (s *Store) Board() (Chat, bool, error) {
	chats, err := s.List()
	if err != nil {
		return Chat{}, false, err
	}
	for _, c := range chats {
		if c.Board {
			return c, true, nil
		}
	}
	return Chat{}, false, nil
}

// MarkBoard makes the chat the board input's, taking the mark off any
// other.
func (s *Store) MarkBoard(sessionID string) error {
	return s.update(func(f *file) error {
		i := index(*f, sessionID)
		if i < 0 {
			return ErrNotFound
		}
		for j := range f.Chats {
			f.Chats[j].Board = j == i
		}
		return nil
	})
}

// Remove drops a chat's record; it reports whether there was one.
func (s *Store) Remove(sessionID string) (bool, error) {
	removed := false
	err := s.update(func(f *file) error {
		i := index(*f, sessionID)
		if i < 0 {
			return errUnchanged
		}
		f.Chats = slices.Delete(f.Chats, i, i+1)
		removed = true
		return nil
	})
	return removed, err
}

// errUnchanged tells update there is nothing to write.
var errUnchanged = errors.New("unchanged")

func (s *Store) update(apply func(*file) error) error {
	unlock := s.lock()
	defer unlock()
	f, err := s.read()
	if err != nil {
		return err
	}
	if err := apply(&f); err != nil {
		if errors.Is(err, errUnchanged) {
			return nil
		}
		return err
	}
	if err := s.write(f); err != nil {
		return err
	}
	// Outside the file lock would be nicer, but watchers only poke.
	s.Changed()
	return nil
}

func index(f file, sessionID string) int {
	id := strings.TrimSpace(sessionID)
	for i, c := range f.Chats {
		if c.SessionID == id {
			return i
		}
	}
	return -1
}

// Unread reports whether a reply came after the chat was last seen.
func Unread(lastReplyAt time.Time, seenAt *time.Time) bool {
	if lastReplyAt.IsZero() {
		return false
	}
	if seenAt == nil {
		return true
	}
	return lastReplyAt.After(*seenAt)
}

// hiddenBlocks are the blocks the server adds to a message that the person
// did not write (console context, initiative context, review notes, the
// instructions a resumed turn carries).
var hiddenBlocks = regexp.MustCompile(`(?s)<(console-context|initiative-context|review-notes|session-instructions)>.*?</(console-context|initiative-context|review-notes|session-instructions)>`)

var spaces = regexp.MustCompile(`\s+`)

// Summary is what the list shows of a chat's transcript.
type Summary struct {
	// Preview is the last message's text on one line, at most PreviewMax
	// runes.
	Preview string
	// LastReplyAt is when the last assistant reply was written; zero
	// before the first.
	LastReplyAt time.Time
}

// Summarize reads a transcript for the list: the last user or assistant
// message with text, and the time of the last assistant reply. Tool and
// system messages and interim text are skipped.
func Summarize(messages []session.Message) Summary {
	var out Summary
	for i := len(messages) - 1; i >= 0; i-- {
		m := messages[i]
		if m.Interim || (m.Role != "user" && m.Role != "assistant") {
			continue
		}
		if m.Role == "assistant" && out.LastReplyAt.IsZero() {
			out.LastReplyAt = m.Timestamp
		}
		if out.Preview == "" {
			out.Preview = previewOf(m.Content)
		}
		if out.Preview != "" && !out.LastReplyAt.IsZero() {
			break
		}
	}
	return out
}

func previewOf(content string) string {
	text := strings.TrimSpace(spaces.ReplaceAllString(hiddenBlocks.ReplaceAllString(content, " "), " "))
	runes := []rune(text)
	if len(runes) > PreviewMax {
		return string(runes[:PreviewMax-1]) + "…"
	}
	return text
}

// watchers are the change callbacks of each chats.json, by path.
var (
	watchMu  sync.Mutex
	watchers = map[string]map[int]func(){}
	watchSeq int
)

// WatchChanges calls fn after every change to the workspace's chats: a
// record written, or Changed called for an edit to a chat's session. fn
// must not block. The returned func stops it.
func WatchChanges(workspaceDir string, fn func()) func() {
	path := New(workspaceDir).path
	watchMu.Lock()
	defer watchMu.Unlock()
	watchSeq++
	id := watchSeq
	if watchers[path] == nil {
		watchers[path] = map[int]func(){}
	}
	watchers[path][id] = fn
	return func() {
		watchMu.Lock()
		defer watchMu.Unlock()
		delete(watchers[path], id)
		if len(watchers[path]) == 0 {
			delete(watchers, path)
		}
	}
}

// Changed tells the watchers that a chat changed outside its record (its
// session's title, mode or archive).
func (s *Store) Changed() {
	watchMu.Lock()
	fns := make([]func(), 0, len(watchers[s.path]))
	for _, fn := range watchers[s.path] {
		fns = append(fns, fn)
	}
	watchMu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

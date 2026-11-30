package focuspipeline

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/devlikebear/tars/internal/atomicwrite"
)

// fileSuffix names a pipeline file next to its session's transcript.
const fileSuffix = ".pipeline.json"

// ErrInvalidSessionID is a session id that could name a path outside the
// sessions folder.
var ErrInvalidSessionID = errors.New("invalid session id")

// Store keeps one pipeline per session as <sessions>/<id>.pipeline.json:
// a JSON object, or the array format when the pipeline has bots (bots.go).
//
// A file that exists but cannot be read is an error from Get, never "no
// pipeline". List skips it (Unreadable names it), so code that has to know
// whether a session has a pipeline asks Get or Exists.
type Store struct {
	dir string
}

// dirLocks serializes read-modify-write cycles per sessions folder, so two
// Store values over the same folder (one per request) still agree.
var dirLocks sync.Map // dir → *sync.Mutex

// NewStore keeps pipelines in sessionsDir (<workspace>/sessions).
func NewStore(sessionsDir string) *Store {
	return &Store{dir: sessionsDir}
}

// Dir is the sessions folder the store keeps pipelines in.
func (s *Store) Dir() string {
	return s.dir
}

func (s *Store) lock() func() {
	mu, _ := dirLocks.LoadOrStore(filepath.Clean(s.dir), &sync.Mutex{})
	m := mu.(*sync.Mutex)
	m.Lock()
	return m.Unlock
}

// safeSessionID is the allowlist a session id must match before it names a
// file: the same anchored pattern internal/checkpoint uses, which code
// scanning recognises as a path sanitizer (a hand-written separator check is
// not). It admits the store's UUID-style ids and nothing with a separator,
// space, NUL, or non-ASCII character.
var safeSessionID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// path is the pipeline file of sessionID, validated against safeSessionID
// before any path is built.
func (s *Store) path(sessionID string) (string, error) {
	if !safeSessionID.MatchString(sessionID) || sessionID == "." || sessionID == ".." {
		return "", ErrInvalidSessionID
	}
	return filepath.Join(s.dir, sessionID+fileSuffix), nil
}

// Get reads a session's pipeline; false when it has none.
func (s *Store) Get(sessionID string) (Pipeline, bool, error) {
	path, err := s.path(sessionID)
	if err != nil {
		return Pipeline{}, false, err
	}
	return readPipeline(path)
}

func readPipeline(path string) (Pipeline, bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Pipeline{}, false, nil
		}
		return Pipeline{}, false, err
	}
	name := filepath.Base(path)
	p, err := decodePipeline(raw, strings.TrimSuffix(name, fileSuffix))
	if err != nil {
		return Pipeline{}, false, fmt.Errorf("read pipeline %s: %w", name, err)
	}
	if p.Cards == nil {
		p.Cards = []Card{}
	}
	return p, true, nil
}

// Save writes a pipeline atomically.
func (s *Store) Save(p Pipeline) error {
	unlock := s.lock()
	defer unlock()
	return s.save(p)
}

func (s *Store) save(p Pipeline) error {
	path, err := s.path(p.SessionID)
	if err != nil {
		return err
	}
	if p.Cards == nil {
		p.Cards = []Card{}
	}
	raw, err := encodePipeline(p)
	if err != nil {
		return err
	}
	if err := mayReplace(path, p); err != nil {
		return err
	}
	if err := atomicwrite.Write(path, raw); err != nil {
		return err
	}
	s.changed(p.SessionID)
	return nil
}

// mayReplace reports why p must not be written over the file at path. A
// pipeline keeps the bots it was created with: a file in the bot format is
// replaced only by a pipeline with the same bots, and not at all when this
// TARS cannot read it, and a plain file never becomes one with bots. It
// covers a caller whose Pipeline did not come from this store, such as one
// decoded from a response, which has no copies.
func mayReplace(path string, p Pipeline) error {
	botFile, exists, err := startsAsBotFile(path)
	if err != nil {
		return err
	}
	if !exists {
		return nil
	}
	if !botFile {
		if p.hasBots() {
			return ErrBotData
		}
		return nil
	}
	current, _, err := readPipeline(path)
	if err != nil {
		return err
	}
	if !sameBots(current, p) {
		return ErrBotData
	}
	return nil
}

// startsAsBotFile reads just enough of the file at path to tell its format.
func startsAsBotFile(path string) (botFile, exists bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, false, nil
		}
		return false, false, err
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, 64)
	for {
		n, err := f.Read(head)
		if trimmed := bytes.TrimLeft(head[:n], " \t\r\n"); len(trimmed) > 0 {
			return isBotFile(trimmed), true, nil
		}
		if errors.Is(err, io.EOF) {
			return false, true, nil
		}
		if err != nil {
			return false, true, err
		}
	}
}

// Exists reports whether a session has a pipeline file, readable or not. An
// error means that it could not tell. An id that cannot name a file has none.
func (s *Store) Exists(sessionID string) (bool, error) {
	path, err := s.path(sessionID)
	if err != nil {
		return false, nil
	}
	if _, err := os.Lstat(path); err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// Update reads a session's pipeline, applies fn and saves the result, all
// under the folder's lock, so a turn's hook and a gate action cannot lose
// each other's change. fn must not call into the session store (or anything
// else that takes a lock): the session store's delete path calls into this
// package with its index lock held. fn's error is returned as is and nothing is saved;
// the pipeline fn returned is returned either way. ok is false when the
// session has no pipeline (fn is not called).
func (s *Store) Update(sessionID string, fn func(Pipeline) (Pipeline, error)) (Pipeline, bool, error) {
	unlock := s.lock()
	defer unlock()
	current, ok, err := s.Get(sessionID)
	if err != nil || !ok {
		return current, ok, err
	}
	// Every mutation path goes through here, so a legacy finished pipeline
	// gets its FinishedAt before fn moves UpdatedAt.
	next, err := fn(backfillFinished(current))
	if err != nil {
		return next, true, err
	}
	if err := s.save(next); err != nil {
		return current, true, err
	}
	return next, true, nil
}

// Delete removes a session's pipeline; a missing one is not an error.
//
// It deliberately does not take the folder lock: it runs from the session
// store's delete hook with the session index lock held, and waiting for an
// Update there could deadlock. Removing the file is atomic on its own; an
// Update racing a delete can at worst rewrite the file of a session that is
// gone, which List callers skip and the startup sweep removes.
func (s *Store) Delete(sessionID string) error {
	path, err := s.path(sessionID)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	s.changed(sessionID)
	return nil
}

// Unreadable lists the sessions whose pipeline file exists but cannot be
// read: the ones List leaves out.
func (s *Store) Unreadable() ([]string, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), fileSuffix) {
			continue
		}
		if _, _, err := readPipeline(filepath.Join(s.dir, e.Name())); err != nil {
			out = append(out, strings.TrimSuffix(e.Name(), fileSuffix))
		}
	}
	return out, nil
}

// List returns every pipeline, most recently updated first. Unreadable
// files are skipped.
func (s *Store) List() ([]Pipeline, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []Pipeline{}, nil
		}
		return nil, err
	}
	out := []Pipeline{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), fileSuffix) {
			continue
		}
		p, ok, err := readPipeline(filepath.Join(s.dir, e.Name()))
		if err != nil || !ok {
			continue
		}
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out, nil
}

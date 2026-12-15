package devmemory

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/devlikebear/tars/internal/atomicwrite"
	"github.com/devlikebear/tars/internal/focuspipeline"
)

// Memory states (decision M5).
const (
	StateCandidate = "candidate"
	StateConfirmed = "confirmed"
)

const (
	memoryFile     = "memory.json"
	memoryLockFile = "memory.lock"
	// DeveloperKey is the folder of developer memory (L3). A repository's
	// key is always <name>-<hash>, so it never collides.
	DeveloperKey = "_developer"
	// memoryLockWait is how long a writer waits for another to finish;
	// memoryLockStale is when a left-over lock is taken over (a writer
	// holds it only for one read-modify-write, never across a model call).
	memoryLockWait  = 15 * time.Second
	memoryLockStale = 10 * time.Minute
	memoryLockPoll  = 20 * time.Millisecond
)

// MemorySource is one note behind a memory: where it came from and its
// quote (never more of the session).
type MemorySource struct {
	NoteID     string    `json:"note_id"`
	Tool       Tool      `json:"tool"`
	SessionID  string    `json:"session_id"`
	SessionEnd time.Time `json:"session_end"`
	Quote      string    `json:"quote"`
	// RepoKey is the repository a developer memory's source came from
	// (empty in a repository's own memory).
	RepoKey string `json:"repo_key,omitempty"`

	// The internal source's own fields (Tool ToolTARS, internal_source.go;
	// empty on a log's source). SessionID is then the task's pipeline
	// session and SessionEnd when the fact was written.
	//
	// Origin is who wrote the quote (OriginPerson, OriginModel); Fact what
	// it is (FactApprovalNote, …); Ref where in the pipeline it is and
	// Version a hash of its text, so the same fact is stored once and a
	// changed one replaces it; Context what it is about (the gate, the
	// card's title, the question); Task the task's title; By who answered
	// or approved; Stage the pipeline stage.
	Origin  string `json:"origin,omitempty"`
	Fact    string `json:"fact,omitempty"`
	Ref     string `json:"ref,omitempty"`
	Version string `json:"version,omitempty"`
	Context string `json:"context,omitempty"`
	Task    string `json:"task,omitempty"`
	By      string `json:"by,omitempty"`
	Stage   string `json:"stage,omitempty"`
	// Root is the repository's main checkout, Commit its HEAD when the
	// fact was recorded and Files what the task changed (at most
	// MaxTaskFiles): after a restart the server compares them with HEAD
	// (CheckRevalidation).
	Root   string   `json:"root,omitempty"`
	Commit string   `json:"commit,omitempty"`
	Files  []string `json:"files,omitempty"`
	// TaskRemovedAt is when session retention removed the task. The
	// source then stands on its own quote: no person took it back, so
	// the task's later drop (DropPipeline, the start sweep) leaves it
	// (MarkTaskRemoved).
	TaskRemovedAt *time.Time `json:"task_removed_at,omitempty"`
}

// MemoryLink points a developer memory at one repository memory.
type MemoryLink struct {
	RepoKey  string `json:"repo_key"`
	MemoryID string `json:"memory_id"`
}

// Memory is one consolidated memory: a group of notes that say the same
// thing. Go decides its state; the model only proposed the grouping.
type Memory struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Text string `json:"text"`
	// TextTool is the tool whose session the current text came from: a
	// matching call goes to that tool's vendor only, so a memory is shown
	// only to a model of the same vendor (decision M3).
	TextTool Tool `json:"text_tool,omitempty"`
	// TextOrigin is who wrote the text of a memory from the internal
	// source (OriginPerson, OriginModel); empty for a log's.
	TextOrigin  string         `json:"text_origin,omitempty"`
	State       string         `json:"state"`
	Pinned      bool           `json:"pinned"`
	Stale       bool           `json:"stale,omitempty"`
	Sources     []MemorySource `json:"sources"`
	FirstSeen   time.Time      `json:"first_seen"`
	LastSeen    time.Time      `json:"last_seen"`
	ConfirmedAt time.Time      `json:"confirmed_at,omitzero"`
	// Developer is the developer memory a repository preference was
	// linked to (set once, so it is compared only once).
	Developer string `json:"developer,omitempty"`
	// Links and RepoKeys are a developer memory's repository memories.
	Links    []MemoryLink `json:"links,omitempty"`
	RepoKeys []string     `json:"repo_keys,omitempty"`
	// InRepo marks a memory a merged "promote to rule" change has put in
	// the repository itself (MarkInRepo). The first-turn selection and the
	// template evidence skip it, since the repository already says it.
	InRepo bool `json:"in_repo,omitempty"`
	// Revalidate marks a memory from the internal source whose task's
	// files changed since it was recorded, or that could not be checked
	// (CheckRevalidation): the code now may say otherwise, so a first turn
	// leaves it out and recall says so.
	Revalidate bool `json:"revalidate,omitempty"`
	// Promoted is the latest "promote to rule" pipeline opened for this
	// memory (RecordPromotion).
	Promoted *Promotion `json:"promoted,omitempty"`
}

// Promotion is a "promote to rule" pipeline opened for a memory.
type Promotion struct {
	PipelineSessionID string    `json:"pipeline_session_id"`
	At                time.Time `json:"at"`
}

// MemoryFile is a memory.json.
type MemoryFile struct {
	Version  int      `json:"version"`
	Memories []Memory `json:"memories"`
}

// MemoryPath is <workspace>/_shared/dev-memory/<key>/memory.json; key is a
// repository key or DeveloperKey.
func MemoryPath(workspace, key string) string {
	return filepath.Join(DirPath(workspace), key, memoryFile)
}

// RepoKey is the key a repository's files live under.
func RepoKey(repo string) string {
	return focuspipeline.HarnessLibraryKey(repo)
}

// MemoryID names a repository memory by its repository and first note.
func MemoryID(key, noteID string) string {
	sum := sha256.Sum256([]byte(key + "\x00" + noteID))
	return "m_" + hex.EncodeToString(sum[:8])
}

// DeveloperMemoryID names a developer memory by the repository memory it
// started from.
func DeveloperMemoryID(repoKey, memoryID string) string {
	sum := sha256.Sum256([]byte(DeveloperKey + "\x00" + repoKey + "\x00" + memoryID))
	return "d_" + hex.EncodeToString(sum[:8])
}

// LoadMemory reads a memory file; a missing file is empty. Callers that
// write hold the memory lock (WithMemoryLock).
func LoadMemory(workspace, key string) (MemoryFile, error) {
	raw, err := os.ReadFile(MemoryPath(workspace, key))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return MemoryFile{Version: 1}, nil
		}
		return MemoryFile{}, err
	}
	var f MemoryFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return MemoryFile{}, fmt.Errorf("devmemory: read %s: %w", MemoryPath(workspace, key), err)
	}
	if f.Version == 0 {
		f.Version = 1
	}
	return f, nil
}

// SaveMemory writes a memory file atomically. Call it under the memory
// lock.
func SaveMemory(workspace, key string, f MemoryFile) error {
	f.Version = 1
	if f.Memories == nil {
		f.Memories = []Memory{}
	}
	raw, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	path := MemoryPath(workspace, key)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return atomicwrite.Write(path, append(raw, '\n'))
}

// ErrMemoryLocked: another writer held the memory lock past the wait.
var ErrMemoryLocked = errors.New("devmemory: memory files are busy; try again")

// WithMemoryLock runs fn while holding <dev-memory>/memory.lock, the lock
// every writer of memory.json, notes.jsonl and forgotten.json takes (the
// nightly run, tars memory dev forget/pin, a later screen). It waits up
// to memoryLockWait and takes over a lock older than memoryLockStale.
func WithMemoryLock(workspace string, fn func() error) error {
	if err := os.MkdirAll(DirPath(workspace), 0o700); err != nil {
		return err
	}
	path := filepath.Join(DirPath(workspace), memoryLockFile)
	deadline := time.Now().Add(memoryLockWait)
	for {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_, _ = f.WriteString(time.Now().UTC().Format(time.RFC3339Nano))
			_ = f.Close()
			defer func() { _ = os.Remove(path) }()
			return fn()
		}
		if !lockHeld(err, runtime.GOOS) {
			return err
		}
		if time.Now().After(deadline) && !errors.Is(err, os.ErrExist) {
			return err
		}
		if info, statErr := os.Stat(path); statErr == nil && time.Since(info.ModTime()) > memoryLockStale {
			_ = os.Remove(path)
			continue
		}
		if time.Now().After(deadline) {
			return ErrMemoryLocked
		}
		time.Sleep(memoryLockPoll)
	}
}

// lockHeld reports whether creating the lock file failed because another
// writer holds it. On Windows a lock file the previous writer has just
// removed stays in a delete-pending state for a moment, and creating it
// then fails with "Access is denied" instead of "file exists", so there
// a permission error also means "held" and is retried until the wait ends.
func lockHeld(err error, goos string) bool {
	if errors.Is(err, os.ErrExist) {
		return true
	}
	return goos == "windows" && errors.Is(err, os.ErrPermission)
}

// updateMemory loads key's memory under the lock, lets fn change it and
// saves it when fn reports a change.
func updateMemory(workspace, key string, fn func(*MemoryFile) (bool, error)) error {
	return WithMemoryLock(workspace, func() error {
		f, err := LoadMemory(workspace, key)
		if err != nil {
			return err
		}
		changed, err := fn(&f)
		if err != nil || !changed {
			return err
		}
		return SaveMemory(workspace, key, f)
	})
}

// memoryKeys lists the repository keys with a memory or notes file,
// sorted; DeveloperKey is never among them.
func memoryKeys(workspace string) ([]string, error) {
	entries, err := os.ReadDir(DirPath(workspace))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var keys []string
	for _, e := range entries {
		if !e.IsDir() || e.Name() == DeveloperKey || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		for _, name := range []string{memoryFile, notesFile} {
			if _, err := os.Stat(filepath.Join(DirPath(workspace), e.Name(), name)); err == nil {
				keys = append(keys, e.Name())
				break
			}
		}
	}
	sort.Strings(keys)
	return keys, nil
}

func (f *MemoryFile) find(id string) int {
	for i, m := range f.Memories {
		if m.ID == id {
			return i
		}
	}
	return -1
}

// MemoryCount is one memory file's counts.
type MemoryCount struct {
	Key        string `json:"key"`
	Confirmed  int    `json:"confirmed"`
	Candidates int    `json:"candidates"`
	Stale      int    `json:"stale"`
}

// MemoryCounts counts every repository's memories and the developer
// memory (Key DeveloperKey, last when it has any). Counts only.
func MemoryCounts(workspace string) ([]MemoryCount, error) {
	keys, err := memoryKeys(workspace)
	if err != nil {
		return nil, err
	}
	keys = append(keys, DeveloperKey)
	var out []MemoryCount
	for _, key := range keys {
		f, err := LoadMemory(workspace, key)
		if err != nil {
			return out, err
		}
		if key == DeveloperKey && len(f.Memories) == 0 {
			continue
		}
		c := MemoryCount{Key: key}
		for _, m := range f.Memories {
			if m.State == StateConfirmed {
				c.Confirmed++
			} else {
				c.Candidates++
			}
			if m.Stale {
				c.Stale++
			}
		}
		out = append(out, c)
	}
	return out, nil
}

// FormatMemoryCounts is the counts on one line ("app-1a2b 3 confirmed, 2
// candidates; …"), or "no memories yet".
func FormatMemoryCounts(counts []MemoryCount) string {
	var parts []string
	for _, c := range counts {
		if c.Confirmed == 0 && c.Candidates == 0 {
			continue
		}
		name := c.Key
		if c.Key == DeveloperKey {
			name = "developer"
		}
		s := fmt.Sprintf("%s %d confirmed, %d candidates", name, c.Confirmed, c.Candidates)
		if c.Stale > 0 {
			s += fmt.Sprintf(" (%d stale)", c.Stale)
		}
		parts = append(parts, s)
	}
	if len(parts) == 0 {
		return "no memories yet"
	}
	return strings.Join(parts, "; ")
}

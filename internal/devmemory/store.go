package devmemory

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/devlikebear/tars/internal/atomicwrite"
	"github.com/devlikebear/tars/internal/focuspipeline"
)

const (
	notesFile = "notes.jsonl"
	runsFile  = "runs.jsonl"
	stateFile = "state.json"
	lockFile  = "run.lock"
	// NoteMaxAge: notes older than this are pruned on every run.
	NoteMaxAge = 30 * 24 * time.Hour
	// maxRuns is how many run records runs.jsonl keeps.
	maxRuns = 200
	// staleLock: a lock older than this was left by a run that died.
	staleLock = 6 * time.Hour
)

// StoredNote is one kept note: what the model wrote (after checks), where
// it came from, and nothing else from the session.
type StoredNote struct {
	ID          string    `json:"id"`
	Kind        string    `json:"kind"`
	Text        string    `json:"text"`
	Quote       string    `json:"quote"`
	Scope       string    `json:"scope"`
	Tool        Tool      `json:"tool"`
	SessionID   string    `json:"session_id"`
	SessionEnd  time.Time `json:"session_end"`
	ExtractedAt time.Time `json:"extracted_at"`
}

// NoteID names a note by its source session and text, so reading the same
// session again does not store it twice.
func NoteID(tool Tool, sessionID, text string) string {
	sum := sha256.Sum256([]byte(string(tool) + "\x00" + sessionID + "\x00" + NormalizeSpace(text)))
	return "n_" + hex.EncodeToString(sum[:8])
}

// RepoDir is <workspace>/_shared/dev-memory/<repo-key>: the repository's
// folder name and a short hash of its path (the harness library's key).
func RepoDir(workspace, repo string) string {
	return filepath.Join(DirPath(workspace), focuspipeline.HarnessLibraryKey(repo))
}

// NotesPath is a repository's notes file.
func NotesPath(workspace, repo string) string {
	return filepath.Join(RepoDir(workspace, repo), notesFile)
}

// ReadNotes reads a notes file; a missing file is none, a broken line is
// skipped.
func ReadNotes(path string) ([]StoredNote, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []StoredNote
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		var n StoredNote
		if json.Unmarshal(sc.Bytes(), &n) == nil && n.ID != "" {
			out = append(out, n)
		}
	}
	return out, sc.Err()
}

func writeNotes(path string, notes []StoredNote) error {
	var buf bytes.Buffer
	for _, n := range notes {
		line, err := json.Marshal(n)
		if err != nil {
			return err
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	return atomicwrite.Write(path, buf.Bytes())
}

// AddNotes stores notes under repo, skipping ids already there, and
// returns how many it added.
func AddNotes(workspace, repo string, notes []StoredNote) (int, error) {
	if len(notes) == 0 {
		return 0, nil
	}
	path := NotesPath(workspace, repo)
	existing, err := ReadNotes(path)
	if err != nil {
		return 0, err
	}
	seen := map[string]bool{}
	for _, n := range existing {
		seen[n.ID] = true
	}
	added := 0
	for _, n := range notes {
		if seen[n.ID] {
			continue
		}
		seen[n.ID] = true
		existing = append(existing, n)
		added++
	}
	if added == 0 {
		return 0, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return 0, err
	}
	return added, writeNotes(path, existing)
}

// PruneNotes removes notes extracted more than NoteMaxAge before now from
// every repository's notes file and returns how many it removed.
func PruneNotes(workspace string, now time.Time) (int, error) {
	paths, err := filepath.Glob(filepath.Join(DirPath(workspace), "*", notesFile))
	if err != nil {
		return 0, err
	}
	cutoff := now.Add(-NoteMaxAge)
	removed := 0
	for _, path := range paths {
		notes, err := ReadNotes(path)
		if err != nil {
			return removed, err
		}
		kept := notes[:0]
		for _, n := range notes {
			if n.ExtractedAt.Before(cutoff) {
				continue
			}
			kept = append(kept, n)
		}
		if len(kept) == len(notes) {
			continue
		}
		removed += len(notes) - len(kept)
		if err := writeNotes(path, kept); err != nil {
			return removed, err
		}
	}
	return removed, nil
}

// RunRecord is one run's counts — never any text from a session.
type RunRecord struct {
	At      time.Time `json:"at"`
	Trigger string    `json:"trigger"`
	// SessionsRead are the sessions that passed the reading rules.
	SessionsRead int `json:"sessions_read"`
	Calls        int `json:"calls"`
	FailedCalls  int `json:"failed_calls"`
	NotesKept    int `json:"notes_kept"`
	NotesPruned  int `json:"notes_pruned"`
	// Dropped are notes the checks dropped, by reason.
	Dropped map[DropReason]int `json:"dropped"`
	// Skipped are sessions not sent, by reason (the reading rules', plus
	// no_matching_model).
	Skipped map[Reason]int `json:"skipped"`
	// StoppedAtCap: the daily call cap stopped the run with sessions left.
	StoppedAtCap bool `json:"stopped_at_cap"`
	// Stopped is why the run ended early: cap, backoff, deadline,
	// cancelled; empty when it read everything.
	Stopped string `json:"stopped,omitempty"`
	// Error is a short code when the run could not finish.
	Error string `json:"error,omitempty"`

	// Consolidation counts (phase 3): notes matched to a memory, new
	// candidate memories, memories confirmed in this run, candidates
	// removed by age, confirmed memories marked stale, and developer
	// memories confirmed in this run.
	Matched             int `json:"matched,omitempty"`
	NewCandidates       int `json:"new_candidates,omitempty"`
	ConfirmedNow        int `json:"confirmed_now,omitempty"`
	RemovedByAge        int `json:"removed_by_age,omitempty"`
	StaleNow            int `json:"stale_now,omitempty"`
	PromotedToDeveloper int `json:"promoted_to_developer,omitempty"`
}

// consolidated reports whether the run changed any memory.
func (r RunRecord) consolidated() bool {
	return r.Matched+r.NewCandidates+r.ConfirmedNow+r.RemovedByAge+r.StaleNow+r.PromotedToDeveloper > 0
}

// Changed reports whether the run stored, pruned or consolidated anything.
func (r RunRecord) Changed() bool {
	return r.NotesKept > 0 || r.NotesPruned > 0 || r.consolidated()
}

// RunsPath is <workspace>/_shared/dev-memory/runs.jsonl.
func RunsPath(workspace string) string {
	return filepath.Join(DirPath(workspace), runsFile)
}

// AppendRun adds a run record, keeping the latest maxRuns.
func AppendRun(workspace string, rec RunRecord) error {
	runs, err := ReadRuns(workspace)
	if err != nil {
		return err
	}
	runs = append(runs, rec)
	if len(runs) > maxRuns {
		runs = runs[len(runs)-maxRuns:]
	}
	var buf bytes.Buffer
	for _, r := range runs {
		line, err := json.Marshal(r)
		if err != nil {
			return err
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	if err := os.MkdirAll(DirPath(workspace), 0o700); err != nil {
		return err
	}
	return atomicwrite.Write(RunsPath(workspace), buf.Bytes())
}

// ReadRuns reads every run record, oldest first; a missing file is none.
func ReadRuns(workspace string) ([]RunRecord, error) {
	raw, err := os.ReadFile(RunsPath(workspace))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []RunRecord
	for _, line := range bytes.Split(raw, []byte("\n")) {
		var r RunRecord
		if len(bytes.TrimSpace(line)) > 0 && json.Unmarshal(line, &r) == nil {
			out = append(out, r)
		}
	}
	return out, nil
}

// LastRun is the latest run record, if any.
func LastRun(workspace string) (RunRecord, bool, error) {
	runs, err := ReadRuns(workspace)
	if err != nil || len(runs) == 0 {
		return RunRecord{}, false, err
	}
	return runs[len(runs)-1], true, nil
}

// FormatRun is a run record on one line, counts only.
func FormatRun(r RunRecord) string {
	line := fmt.Sprintf("%s %s: %d sessions read, %d calls (%d failed), %d notes kept, %d pruned",
		r.At.Local().Format("2006-01-02 15:04"), r.Trigger, r.SessionsRead, r.Calls, r.FailedCalls, r.NotesKept, r.NotesPruned)
	if s := formatCounts(r.Dropped); s != "" {
		line += "; dropped " + s
	}
	if r.consolidated() {
		line += fmt.Sprintf("; memory: %d matched, %d new, %d confirmed, %d removed by age, %d stale, %d to developer",
			r.Matched, r.NewCandidates, r.ConfirmedNow, r.RemovedByAge, r.StaleNow, r.PromotedToDeveloper)
	}
	if s := formatCounts(r.Skipped); s != "" {
		line += "; skipped " + s
	}
	if r.StoppedAtCap {
		line += "; stopped at the daily cap"
	} else if r.Stopped != "" {
		line += "; stopped: " + r.Stopped
	}
	if r.Error != "" {
		line += "; error: " + r.Error
	}
	return line
}

func formatCounts[K ~string](m map[K]int) string {
	keys := make([]string, 0, len(m))
	for k, v := range m {
		if v > 0 {
			keys = append(keys, string(k))
		}
	}
	sort.Strings(keys)
	out := ""
	for i, k := range keys {
		if i > 0 {
			out += ", "
		}
		out += fmt.Sprintf("%s %d", k, m[K(k)])
	}
	return out
}

// State carries the daily cap, the failure streak and the files that
// failed today across runs (the nightly job and tars memory dev run).
type State struct {
	// Day is the local date (2006-01-02) Calls and FailedFiles belong to.
	Day         string   `json:"day"`
	Calls       int      `json:"calls"`
	FailCount   int      `json:"fail_count"`
	FailedFiles []string `json:"failed_files,omitempty"`
	// RetryAfter: no call before this time (the backoff after FailCount
	// consecutive failures).
	RetryAfter time.Time `json:"retry_after,omitempty"`
}

// StatePath is <workspace>/_shared/dev-memory/state.json.
func StatePath(workspace string) string {
	return filepath.Join(DirPath(workspace), stateFile)
}

// LoadState reads the state for day: a missing file, or a file of another
// day, starts the day's calls and failed files at zero (the failure
// streak carries over).
func LoadState(workspace, day string) (State, error) {
	raw, err := os.ReadFile(StatePath(workspace))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return State{Day: day}, nil
		}
		return State{}, err
	}
	var s State
	if err := json.Unmarshal(raw, &s); err != nil {
		return State{}, fmt.Errorf("devmemory: read %s: %w", StatePath(workspace), err)
	}
	if s.Day != day {
		s = State{Day: day, FailCount: s.FailCount, RetryAfter: s.RetryAfter}
	}
	return s, nil
}

// SaveState writes the state atomically.
func SaveState(workspace string, s State) error {
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(DirPath(workspace), 0o700); err != nil {
		return err
	}
	return atomicwrite.Write(StatePath(workspace), append(raw, '\n'))
}

func (s State) failedToday(path string) bool {
	for _, p := range s.FailedFiles {
		if p == path {
			return true
		}
	}
	return false
}

// ErrBusy: another run holds the lock.
var ErrBusy = errors.New("devmemory: another run is in progress")

// acquireLock takes the run lock; a lock older than staleLock is taken
// over. The returned func releases it.
func acquireLock(workspace string, now time.Time) (func(), error) {
	if err := os.MkdirAll(DirPath(workspace), 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(DirPath(workspace), lockFile)
	for attempt := 0; attempt < 2; attempt++ {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_, _ = f.WriteString(now.UTC().Format(time.RFC3339))
			_ = f.Close()
			return func() { _ = os.Remove(path) }, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		info, statErr := os.Stat(path)
		if statErr != nil || now.Sub(info.ModTime()) < staleLock {
			return nil, ErrBusy
		}
		_ = os.Remove(path)
	}
	return nil, ErrBusy
}

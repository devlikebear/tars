package devmemory

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"

	"github.com/devlikebear/tars/internal/atomicwrite"
)

// headBytes is how much of a log's start identifies the file: when it
// changes the file was replaced and is read again from the start.
const headBytes = 4096

// Cursor is the read position of one log file. HeadLen is how many bytes
// HeadHash covers (less than headBytes while the file is shorter), so a
// file that only grew still matches.
type Cursor struct {
	Path     string `json:"path"`
	Offset   int64  `json:"offset"`
	HeadHash string `json:"head_hash"`
	HeadLen  int    `json:"head_len"`
}

type cursorFile struct {
	Version int      `json:"version"`
	Files   []Cursor `json:"files"`
}

// CursorsPath is <workspace>/_shared/dev-memory/cursors.json.
func CursorsPath(workspace string) string {
	return filepath.Join(workspace, "_shared", "dev-memory", "cursors.json")
}

// LoadCursors reads the saved positions by path; a missing file is none.
func LoadCursors(workspace string) (map[string]Cursor, error) {
	raw, err := os.ReadFile(CursorsPath(workspace))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]Cursor{}, nil
		}
		return nil, err
	}
	var file cursorFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("devmemory: read %s: %w", CursorsPath(workspace), err)
	}
	out := make(map[string]Cursor, len(file.Files))
	for _, c := range file.Files {
		if c.Path != "" {
			out[c.Path] = c
		}
	}
	return out, nil
}

// SaveCursors writes the positions atomically, sorted by path.
func SaveCursors(workspace string, cursors map[string]Cursor) error {
	file := cursorFile{Version: 1, Files: make([]Cursor, 0, len(cursors))}
	for _, c := range cursors {
		file.Files = append(file.Files, c)
	}
	sort.Slice(file.Files, func(i, j int) bool { return file.Files[i].Path < file.Files[j].Path })
	raw, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}
	return atomicwrite.Write(CursorsPath(workspace), append(raw, '\n'))
}

// CommitCursors saves the given positions over the saved ones and returns
// how many it saved. A first read held at the very start saves nothing, as
// in Scan, so the file keeps its first-read backfill rule; a file that can
// no longer be read keeps its old position.
func CommitCursors(workspace string, positions []FilePos) (int, error) {
	if len(positions) == 0 {
		return 0, nil
	}
	cursors, err := LoadCursors(workspace)
	if err != nil {
		return 0, err
	}
	saved := 0
	for _, p := range positions {
		if !p.Had && p.Hold <= 0 {
			continue
		}
		c, err := cursorFor(p.Tool, p.Path, p.Hold)
		if err != nil {
			continue
		}
		cursors[p.Path] = c
		saved++
	}
	if saved == 0 {
		return 0, nil
	}
	return saved, SaveCursors(workspace, cursors)
}

// headHash hashes up to the first n bytes of path (at most headBytes) and
// returns how many it read.
func headHash(path string, n int) (string, int, error) {
	if n < 0 || n > headBytes {
		n = headBytes
	}
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = f.Close() }()
	buf := make([]byte, n)
	read, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return "", 0, err
	}
	sum := sha256.Sum256(buf[:read])
	return hex.EncodeToString(sum[:]), read, nil
}

// startFrom decides where to read path from: the saved offset when its
// head still matches and the file is at least that long, else 0. first is
// true when there was no saved position (the backfill window applies).
func startFrom(path string, size int64, saved Cursor, ok bool) (offset int64, first bool) {
	if !ok {
		return 0, true
	}
	if saved.Offset > size {
		return 0, false
	}
	hash, read, err := headHash(path, saved.HeadLen)
	if err != nil || read != saved.HeadLen || hash != saved.HeadHash {
		return 0, false
	}
	return saved.Offset, false
}

// cursorAt is the position to save after reading path up to offset.
func cursorAt(path string, offset int64) (Cursor, error) {
	hash, read, err := headHash(path, headBytes)
	if err != nil {
		return Cursor{}, err
	}
	return Cursor{Path: path, Offset: offset, HeadHash: hash, HeadLen: read}, nil
}

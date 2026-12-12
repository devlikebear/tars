package devmemory

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"sort"
	"time"
)

// Options configure one scan.
type Options struct {
	// Workspace is the TARS workspace: its session worktrees are excluded
	// and the read positions live under it.
	Workspace string
	// ClaudeDir is Claude Code's projects folder (ClaudeProjectsDir) and
	// CodexDir Codex's sessions folder (CodexSessionsDir).
	ClaudeDir string
	CodexDir  string
	// GeminiDir is the Gemini CLI's per-project folder (GeminiTmpDir).
	GeminiDir string
	// ClaudeCode, Codex and Gemini turn each source on.
	ClaudeCode bool
	Codex      bool
	Gemini     bool
	// Targets are the repositories (git top levels) whose sessions are
	// read (TargetRepos).
	Targets []string
	// BackfillDays: on the first read of a file, sessions whose last entry
	// is older than this many days are skipped (≤ 0: no limit).
	BackfillDays int
	// TempDirs are the temporary folders; nil is DefaultTempDirs.
	TempDirs []string
	// TopLevel finds a cwd's repository; nil is GitTopLevel.
	TopLevel TopLevelFunc
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// DryRun reads and counts but saves no position.
	DryRun bool
	// DeferCursors saves no position either, but reports in Report.Files
	// where each file would be saved, so a caller that sends the kept
	// sessions somewhere can save a file only past what it finished
	// (CommitCursors).
	DeferCursors bool
}

// FilePos is where a scan would save one file's read position: Hold is
// the scan's own position (past every session it read, or at the first
// session that may still grow) and Had is whether the file had a saved
// position before.
type FilePos struct {
	Tool Tool
	Path string
	Hold int64
	Had  bool
}

// SourceReport counts one source.
type SourceReport struct {
	Tool    Tool `json:"tool"`
	Enabled bool `json:"enabled"`
	Files   int  `json:"files"`
	// Sessions and Chars are what would be sent: kept sessions and their
	// reduced length.
	Sessions int            `json:"sessions"`
	Chars    int            `json:"chars"`
	Skipped  map[Reason]int `json:"skipped"`
}

// RepoReport counts the kept sessions of one repository from one source.
type RepoReport struct {
	Repo     string `json:"repo"`
	Tool     Tool   `json:"tool"`
	Sessions int    `json:"sessions"`
	Chars    int    `json:"chars"`
}

// FileSkip is a log file that could not be read, with a reason code.
type FileSkip struct {
	Tool   Tool   `json:"tool"`
	Path   string `json:"path"`
	Reason Reason `json:"reason"`
	Code   string `json:"code"`
}

// Kept is a session that passed every rule, reduced.
type Kept struct {
	// Path is the log file the session was read from.
	Path    string
	Repo    string
	Session Session
	Reduced Reduced
}

// Report is what a scan found. It holds counts only; the kept sessions'
// text is in Kept, which is never serialized.
type Report struct {
	DryRun     bool           `json:"dry_run"`
	Targets    []string       `json:"targets"`
	Sources    []SourceReport `json:"sources"`
	Repos      []RepoReport   `json:"repos"`
	Unreadable []FileSkip     `json:"unreadable,omitempty"`
	// CursorsSaved is how many read positions a real scan saved.
	CursorsSaved int    `json:"cursors_saved"`
	Kept         []Kept `json:"-"`
	// Files are the positions a DeferCursors scan did not save, in read
	// order.
	Files []FilePos `json:"-"`
}

type sourceSpec struct {
	tool    Tool
	enabled bool
	files   func() []string
	read    func(path string, offset int64) (FileRead, error)
}

// startAt is where a scan reads path from (startFrom, or for a Gemini chat
// file, which the CLI rewrites whole, geminiStartFrom).
func startAt(tool Tool, path string, size int64, saved Cursor, ok bool) (int64, bool) {
	if tool == ToolGemini {
		return geminiStartFrom(path, saved, ok)
	}
	return startFrom(path, size, saved, ok)
}

// cursorFor is the position to save for path after reading it up to hold.
func cursorFor(tool Tool, path string, hold int64) (Cursor, error) {
	if tool == ToolGemini {
		return geminiCursorAt(path, hold)
	}
	return cursorAt(path, hold)
}

// Scan reads every enabled source's logs from their saved positions and
// applies the rules: TARS's own runs, repositories off the target list,
// sessions outside the backfill window on a first read and short sessions
// are skipped and counted. A real scan (not DryRun) saves the new positions
// atomically; a dry run writes nothing.
func Scan(ctx context.Context, opts Options) (Report, error) {
	now := time.Now
	if opts.Now != nil {
		now = opts.Now
	}
	temps := opts.TempDirs
	if temps == nil {
		temps = DefaultTempDirs()
	}
	topLevel := opts.TopLevel
	if topLevel == nil {
		topLevel = GitTopLevel(ctx)
	}
	var cutoff time.Time
	if opts.BackfillDays > 0 {
		cutoff = now().Add(-time.Duration(opts.BackfillDays) * 24 * time.Hour)
	}
	cursors, err := LoadCursors(opts.Workspace)
	if err != nil {
		return Report{}, err
	}
	excluder := NewExcluder(opts.Workspace, temps)
	targets := map[string]bool{}
	for _, t := range opts.Targets {
		targets[t] = true
	}
	repoOf := func(cwd string) (string, bool) {
		if cwd == "" {
			return "", false
		}
		if top, ok := topLevel(cwd); ok {
			return top, targets[top]
		}
		// Outside git: a configured folder still claims what is under it.
		for _, form := range pathForms(cwd) {
			for t := range targets {
				if under(form, t) {
					return t, true
				}
			}
		}
		return "", false
	}

	report := Report{DryRun: opts.DryRun, Targets: append([]string{}, opts.Targets...)}
	repos := map[[2]string]*RepoReport{}
	saved := 0
	specs := []sourceSpec{
		{tool: ToolClaudeCode, enabled: opts.ClaudeCode, files: func() []string { return ClaudeCodeFiles(opts.ClaudeDir) }, read: ReadClaudeCode},
		{tool: ToolCodex, enabled: opts.Codex, files: func() []string { return CodexFiles(opts.CodexDir) }, read: ReadCodex},
	}
	if opts.Gemini {
		roots := GeminiRoots(opts.Targets)
		specs = append(specs, sourceSpec{tool: ToolGemini, enabled: true, files: func() []string { return GeminiFiles(opts.GeminiDir) }, read: func(path string, offset int64) (FileRead, error) {
			return ReadGemini(path, offset, roots)
		}})
	}
	for _, spec := range specs {
		src := SourceReport{Tool: spec.tool, Enabled: spec.enabled, Skipped: map[Reason]int{}}
		for _, r := range Reasons {
			src.Skipped[r] = 0
		}
		if !spec.enabled {
			report.Sources = append(report.Sources, src)
			continue
		}
		for _, path := range spec.files() {
			if err := ctx.Err(); err != nil {
				return report, err
			}
			src.Files++
			info, err := os.Stat(path)
			if err != nil {
				src.Skipped[ReasonUnreadable]++
				report.Unreadable = append(report.Unreadable, FileSkip{Tool: spec.tool, Path: path, Reason: ReasonUnreadable, Code: "stat_failed"})
				continue
			}
			prev, had := cursors[path]
			offset, first := startAt(spec.tool, path, info.Size(), prev, had)
			if first && !cutoff.IsZero() && info.ModTime().Before(cutoff) {
				// Nothing in a file last written before the window can be
				// inside it: count it as one old session without parsing.
				src.Skipped[ReasonTooOld]++
				continue
			}
			read, err := spec.read(path, offset)
			if err != nil {
				src.Skipped[ReasonUnreadable]++
				report.Unreadable = append(report.Unreadable, FileSkip{Tool: spec.tool, Path: path, Reason: ReasonUnreadable, Code: readErrorCode(err)})
				continue
			}
			// hold is the position to save: a session skipped as too short
			// may still be growing, so the next read starts at its first line
			// again rather than past it.
			hold := read.Offset
			for _, s := range read.Sessions {
				switch {
				case s.TARSRun || excluder.Excluded(s.CWD):
					src.Skipped[ReasonTARSRun]++
					continue
				case first && !cutoff.IsZero() && !s.End.IsZero() && s.End.Before(cutoff):
					src.Skipped[ReasonTooOld]++
					continue
				}
				repo, ok := repoOf(s.CWD)
				if !ok {
					src.Skipped[ReasonNotTarget]++
					continue
				}
				reduced := Reduce(s)
				if reduced.UserMessages < MinUserMessages {
					src.Skipped[ReasonTooShort]++
					if s.Offset < hold {
						hold = s.Offset
					}
					continue
				}
				src.Sessions++
				src.Chars += reduced.Chars
				key := [2]string{repo, string(spec.tool)}
				rr := repos[key]
				if rr == nil {
					rr = &RepoReport{Repo: repo, Tool: spec.tool}
					repos[key] = rr
				}
				rr.Sessions++
				rr.Chars += reduced.Chars
				report.Kept = append(report.Kept, Kept{Path: path, Repo: repo, Session: s, Reduced: reduced})
			}
			if opts.DeferCursors && !opts.DryRun {
				report.Files = append(report.Files, FilePos{Tool: spec.tool, Path: path, Hold: hold, Had: had})
				continue
			}
			// A first read that held at the very start saves nothing, so the
			// file keeps its first-read backfill rule.
			if !opts.DryRun && (had || hold > 0) {
				if c, err := cursorFor(spec.tool, path, hold); err == nil {
					cursors[path] = c
					saved++
				}
			}
		}
		report.Sources = append(report.Sources, src)
	}
	for _, rr := range repos {
		report.Repos = append(report.Repos, *rr)
	}
	sort.Slice(report.Repos, func(i, j int) bool {
		if report.Repos[i].Repo != report.Repos[j].Repo {
			return report.Repos[i].Repo < report.Repos[j].Repo
		}
		return report.Repos[i].Tool < report.Repos[j].Tool
	})
	if !opts.DryRun && saved > 0 {
		if err := SaveCursors(opts.Workspace, cursors); err != nil {
			return report, err
		}
		report.CursorsSaved = saved
	}
	return report, nil
}

func readErrorCode(err error) string {
	switch {
	case errors.Is(err, errNoSessionMeta):
		return "no_session_meta"
	case errors.Is(err, errNoGeminiSession):
		return "no_session_id"
	case errors.Is(err, errNoLines):
		return "no_readable_line"
	case errors.Is(err, fs.ErrPermission):
		return "permission_denied"
	case errors.Is(err, fs.ErrNotExist):
		return "missing"
	default:
		return "read_failed"
	}
}

package focusprobe

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/devlikebear/tars/internal/focuspipeline"
)

// Facts a pipeline decides on when a passed delegated end-to-end check is
// written down as a script (focuspipeline/e2e_script.go). Read-only: the
// engine writes the files, the server only looks at them.

const (
	// e2eScriptsMax caps the entries read from the repository's list.
	e2eScriptsMax = 40
	// e2eScriptCommandRunes caps one command, like a verify command.
	e2eScriptCommandRunes = 300
	// e2eScriptReadBytes is the most of a script read for its URL.
	e2eScriptReadBytes = 1 << 20
)

// playwrightConfigs are the file names that say a repository has Playwright.
var playwrightConfigs = []string{
	"playwright.config.ts", "playwright.config.js", "playwright.config.mjs",
	"playwright.config.cjs", "playwright.config.mts", "playwright.config.cts",
}

// E2EScriptTool says how a new end-to-end script is written in the
// repository of dir: Playwright when it has a playwright.config, otherwise
// agent-browser when the CLI is found (FindAgentBrowser), otherwise "" —
// there is nothing to write a script with.
func E2EScriptTool(ctx context.Context, dir string) string {
	if strings.TrimSpace(dir) == "" {
		return ""
	}
	roots := []string{dir}
	if top, err := RunGit(ctx, GitTimeout, dir, nil, "rev-parse", "--show-toplevel"); err == nil && top != "" && top != dir {
		roots = append(roots, top)
	}
	for _, root := range roots {
		for _, name := range playwrightConfigs {
			if isRegularFile(filepath.Join(root, name)) {
				return focuspipeline.ScriptToolPlaywright
			}
		}
	}
	if inv, _ := FindAgentBrowser(dir); inv != "" {
		return focuspipeline.ScriptToolAgentBrowser
	}
	return ""
}

// ReadE2EScripts reads the repository's list of end-to-end scripts
// (focuspipeline.E2EScriptsFile at its top level) and the top level itself.
// A missing, unreadable or malformed file is no list. An entry is kept
// only when its goal and command are one line each, the command is not too
// long, and its script is a regular file inside the repository (a link
// pointing out of it does not count). The file is read without following a
// symbolic link.
func ReadE2EScripts(ctx context.Context, dir string) (scripts []focuspipeline.E2EScript, top string) {
	if strings.TrimSpace(dir) == "" {
		return nil, ""
	}
	top, err := RunGit(ctx, GitTimeout, dir, nil, "rev-parse", "--show-toplevel")
	if err != nil || top == "" {
		return nil, ""
	}
	text, ok := readRegular(filepath.Join(top, filepath.FromSlash(focuspipeline.E2EScriptsFile)))
	if !ok {
		return nil, top
	}
	var file struct {
		Scripts []focuspipeline.E2EScript `json:"scripts"`
	}
	if err := json.Unmarshal([]byte(text), &file); err != nil {
		return nil, top
	}
	seen := map[string]bool{}
	for _, s := range file.Scripts {
		s.Goal, s.Command = strings.TrimSpace(s.Goal), strings.TrimSpace(s.Command)
		rel, okPath := cleanScriptPath(s.Script)
		switch {
		case s.Goal == "" || s.Command == "" || !okPath,
			strings.ContainsAny(s.Goal+s.Command, "\r\n"),
			utf8.RuneCountInString(s.Command) > e2eScriptCommandRunes,
			seen[focuspipeline.E2EGoalKey(s.Goal)]:
			continue
		}
		hash := ScriptHash(top, rel)
		if hash == "" {
			continue
		}
		// The hash is the server's, never the list's.
		s.Script, s.AddedAt, s.Hash = rel, s.AddedAt.UTC(), hash
		seen[focuspipeline.E2EGoalKey(s.Goal)] = true
		scripts = append(scripts, s)
		if len(scripts) == e2eScriptsMax {
			break
		}
	}
	return scripts, top
}

// ReadRepoE2EScripts is ReadE2EScripts' list: what a new pipeline records
// as Pipeline.RepoE2EScripts.
func ReadRepoE2EScripts(ctx context.Context, dir string) []focuspipeline.E2EScript {
	scripts, _ := ReadE2EScripts(ctx, dir)
	return scripts
}

// cleanScriptPath is a script path as a slash-separated path inside the
// repository: relative, with no .. and not in .git.
func cleanScriptPath(raw string) (string, bool) {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if raw == "" || path.IsAbs(raw) || strings.ContainsAny(raw, "\r\n\x00") {
		return "", false
	}
	clean := path.Clean(raw)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", false
	}
	for _, part := range strings.Split(clean, "/") {
		if part == ".git" {
			return "", false
		}
	}
	return clean, true
}

// WorkTreeFiles is the set of files in dir's working tree as git sees
// them: tracked files and untracked ones that are not ignored. Taken before
// a script turn, it is what a new script is told apart from.
func WorkTreeFiles(ctx context.Context, dir string) (map[string]bool, error) {
	out, err := RunGit(ctx, GitTimeout, dir, nil, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	files := map[string]bool{}
	for _, name := range strings.Split(out, "\x00") {
		if name = strings.TrimSpace(name); name != "" {
			files[name] = true
		}
	}
	return files, nil
}

// ScriptNew reports whether script (a repository-relative path) is a new
// file in the working tree of the repository at top: absent from before,
// listed by git now (so not ignored) and a regular file that is not a
// link. A script that was already there, or is hidden from git, is not
// new work of the turn.
func ScriptNew(ctx context.Context, top string, before map[string]bool, script string) bool {
	rel, ok := cleanScriptPath(script)
	if !ok || before == nil || before[rel] {
		return false
	}
	now, err := WorkTreeFiles(ctx, top)
	if err != nil || !now[rel] {
		return false
	}
	info, err := os.Lstat(filepath.Join(top, filepath.FromSlash(rel)))
	return err == nil && info.Mode().IsRegular()
}

// ScriptMentions reports whether the script's text contains needle as
// plain text.
func ScriptMentions(top, script, needle string) bool {
	rel, ok := cleanScriptPath(script)
	needle = strings.TrimSpace(needle)
	if !ok || needle == "" {
		return false
	}
	real, ok := focusInsideRepo(top, filepath.Join(top, filepath.FromSlash(rel)))
	if !ok {
		return false
	}
	f, err := os.Open(real)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	buf := make([]byte, e2eScriptReadBytes)
	n, _ := f.Read(buf)
	return strings.Contains(string(buf[:n]), needle)
}

// ScriptHash is the sha256 of a script's content: a regular file inside the
// repository at top (a link pointing out of it does not count). Empty when
// it cannot be read.
func ScriptHash(top, script string) string {
	rel, ok := cleanScriptPath(script)
	if !ok {
		return ""
	}
	real, ok := focusInsideRepo(top, filepath.Join(top, filepath.FromSlash(rel)))
	if !ok {
		return ""
	}
	f, err := os.Open(real)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, io.LimitReader(f, e2eScriptReadBytes*8)); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

// ScriptRunFolder is the path from dir to its repository's top level, as
// a script command written for the top level is run from dir
// (focuspipeline.ScriptCommandFrom). "." when dir is the top level or the
// path cannot be told.
func ScriptRunFolder(dir, top string) string {
	if strings.TrimSpace(dir) == "" || strings.TrimSpace(top) == "" {
		return "."
	}
	realDir, err1 := filepath.EvalSymlinks(dir)
	realTop, err2 := filepath.EvalSymlinks(top)
	if err1 != nil || err2 != nil {
		return "."
	}
	rel, err := filepath.Rel(realDir, realTop)
	if err != nil {
		return "."
	}
	return filepath.ToSlash(rel)
}

package devmemory

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/pkg/session"
)

// SessionWorktreesDir is where TARS keeps its session worktrees; a session
// whose cwd is under it is TARS's own run.
func SessionWorktreesDir(workspace string) string {
	return filepath.Join(workspace, "_shared", "session-worktrees")
}

// DefaultTempDirs are the temporary folders a session in which is not the
// developer's own work.
func DefaultTempDirs() []string {
	return []string{os.TempDir(), "/private/tmp", "/tmp"}
}

// Excluder says whether a cwd is under a folder whose sessions TARS ran.
type Excluder struct {
	roots []string
}

// NewExcluder excludes the workspace's session worktrees and temps.
func NewExcluder(workspace string, temps []string) Excluder {
	var roots []string
	add := func(dir string) {
		if strings.TrimSpace(dir) == "" {
			return
		}
		roots = append(roots, pathForms(dir)...)
	}
	if strings.TrimSpace(workspace) != "" {
		add(SessionWorktreesDir(workspace))
	}
	for _, t := range temps {
		add(t)
	}
	return Excluder{roots: roots}
}

// Excluded reports whether cwd is under one of the excluded folders, as
// written or with symlinks resolved.
func (e Excluder) Excluded(cwd string) bool {
	if strings.TrimSpace(cwd) == "" {
		return false
	}
	for _, form := range pathForms(cwd) {
		for _, root := range e.roots {
			if under(form, root) {
				return true
			}
		}
	}
	return false
}

// pathForms is the cleaned path and, when it differs, the path with its
// symlinks resolved (/tmp → /private/tmp on macOS). A session's folder may
// be gone by now, so the nearest existing ancestor is resolved and the rest
// joined back on.
func pathForms(p string) []string {
	clean := filepath.Clean(p)
	forms := []string{clean}
	if resolved := resolveExisting(clean); resolved != clean {
		forms = append(forms, resolved)
	}
	return forms
}

func resolveExisting(p string) string {
	rest := ""
	for dir := p; ; {
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			if rest == "" {
				return resolved
			}
			return filepath.Join(resolved, rest)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return p
		}
		if rest == "" {
			rest = filepath.Base(dir)
		} else {
			rest = filepath.Join(filepath.Base(dir), rest)
		}
		dir = parent
	}
}

func under(p, root string) bool {
	if p == root {
		return true
	}
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// TopLevelFunc returns the git top level of a folder, or false outside a
// repository.
type TopLevelFunc func(dir string) (string, bool)

// GitTopLevel runs `git rev-parse --show-toplevel` in dir, with symlinks
// resolved in the answer, and caches each folder's answer.
func GitTopLevel(ctx context.Context) TopLevelFunc {
	var mu sync.Mutex
	cache := map[string]string{}
	return func(dir string) (string, bool) {
		dir = filepath.Clean(dir)
		mu.Lock()
		top, ok := cache[dir]
		mu.Unlock()
		if ok {
			return top, top != ""
		}
		top = gitTopLevel(ctx, dir)
		mu.Lock()
		cache[dir] = top
		mu.Unlock()
		return top, top != ""
	}
}

func gitTopLevel(ctx context.Context, dir string) string {
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--show-toplevel", "--git-common-dir")
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	top := strings.TrimSpace(lines[0])
	if len(lines) > 1 {
		if main := mainCheckout(dir, strings.TrimSpace(lines[1])); main != "" {
			return canonical(main)
		}
	}
	return canonical(top)
}

// mainCheckout is the main working tree a linked worktree belongs to: its
// common git dir is <main>/.git. A session in the developer's own worktree
// (<repo>/.claude/worktrees/<branch> or anywhere else) so belongs to <repo>,
// as it does once that folder is gone. "" when common is not a .git folder
// (a submodule's modules/<name>, a bare repository): the top level stands.
func mainCheckout(dir, common string) string {
	if common == "" {
		return ""
	}
	if !filepath.IsAbs(common) {
		common = filepath.Join(dir, common)
	}
	common = filepath.Clean(common)
	if filepath.Base(common) != ".git" {
		return ""
	}
	return filepath.Dir(common)
}

func canonical(p string) string {
	if p == "" {
		return ""
	}
	clean := filepath.Clean(p)
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		return resolved
	}
	return clean
}

// PipelineFolders lists the folders focus pipelines ran in: for each
// pipeline's session, its worktree source (an isolated session) and its
// folders outside the session worktrees.
func PipelineFolders(workspace string) ([]string, error) {
	pipelines, err := focuspipeline.NewStore(filepath.Join(workspace, "sessions")).List()
	if err != nil {
		return nil, err
	}
	sessions := session.NewStore(workspace)
	worktrees := NewExcluder(workspace, nil)
	seen := map[string]bool{}
	var out []string
	add := func(dir string) {
		dir = strings.TrimSpace(dir)
		if dir == "" || seen[dir] || worktrees.Excluded(dir) {
			return
		}
		seen[dir] = true
		out = append(out, dir)
	}
	for _, p := range pipelines {
		sess, err := sessions.Get(p.SessionID)
		if err != nil {
			continue
		}
		if sess.Worktree != nil {
			add(sess.Worktree.SourceDir)
		}
		add(sess.CurrentDir)
		for _, dir := range sess.WorkDirs {
			add(dir)
		}
	}
	return out, nil
}

// TargetRepos is the target list (decision M2): the git top level of every
// pipeline folder, plus the configured extra repositories (absolute paths
// only; a configured folder that is not in a repository counts as its own
// top level). Sorted and without duplicates.
func TargetRepos(pipelineFolders, extra []string, topLevel TopLevelFunc) []string {
	set := map[string]bool{}
	for _, dir := range pipelineFolders {
		if top, ok := topLevel(dir); ok {
			set[top] = true
		}
	}
	for _, dir := range extra {
		dir = strings.TrimSpace(dir)
		if dir == "" || !filepath.IsAbs(dir) {
			continue
		}
		if top, ok := topLevel(dir); ok {
			set[top] = true
			continue
		}
		set[canonical(dir)] = true
	}
	out := make([]string, 0, len(set))
	for repo := range set {
		out = append(out, repo)
	}
	sort.Strings(out)
	return out
}

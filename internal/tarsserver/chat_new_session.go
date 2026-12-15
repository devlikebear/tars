package tarsserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/devlikebear/tars/internal/focusprobe"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/devlikebear/tars/internal/session"
	"github.com/devlikebear/tars/internal/sessionworktree"
)

// A new chat in a folder, isolated or not, in one call.
//
// POST /v1/admin/sessions takes three optional fields besides title:
//
//	{"title": "...", "cwd": "/abs/or/~/path", "isolate": true, "extra_dirs": ["/abs/or/~/other", ...]}
//
// With cwd the session starts working in that folder (it becomes the
// session's active cwd); with isolate it also moves into a worktree of its
// own before the first turn, as the header's ⑂ chip would. extra_dirs adds
// more folders the session can reach (registered work dirs) without making
// any of them the active cwd or isolating them — only the primary (cwd)
// folder is ever isolated. The request fails before anything is created
// when any folder (cwd or an extra) does not exist, isolate names a cwd
// outside a git repository, or the folder count (cwd + extra_dirs) exceeds
// maxSessionFolders, and a worktree that cannot be made removes the session
// again, so a caller never gets half of what it asked for. Without cwd,
// isolate and extra_dirs the request goes to the session handler as it
// always has.
//
// Choosing an arbitrary folder is what PUT .../workdirs does, which only the
// admin token may; so does a create that carries one, even though a plain
// create is open to a browser user session.
//
// GET /v1/admin/session-folders lists the folders recent sessions worked in
// (what the console offers first), and ?path= checks one folder the way a
// create would, reporting its repository.

const (
	// worktreeReasonNewChat marks a worktree asked for when the chat began.
	worktreeReasonNewChat = "new_chat"
	// recentFolderLimit is how many recent folders the picker offers.
	recentFolderLimit = 8
	// maxSessionFolders caps a session's folder count (cwd + extra_dirs):
	// each one gets its own --add-dir for CLI providers and a path-policy
	// entry, so an unbounded list would grow every chat turn's process args.
	maxSessionFolders = 8
)

var (
	errFolderRequired      = errors.New("a folder is required")
	errFolderNotAbsolute   = errors.New("folder must be an absolute path")
	errFolderNotFound      = errors.New("folder not found")
	errFolderNotDirectory  = errors.New("path is not a folder")
	errFolderNotRepository = errors.New("folder is not in a git repository, so it cannot be isolated")
	errIsolateNeedsFolder  = errors.New("isolate needs a cwd")
	errExtraDirNeedsCwd    = errors.New("extra_dirs needs a cwd")
	errTooManyFolders      = fmt.Errorf("too many folders (max %d)", maxSessionFolders)
)

// chatFolder is a folder a chat can start in.
type chatFolder struct {
	Path string `json:"path"`
	// RepoRoot is the top level of the git repository the folder is in;
	// empty outside one. Only such folders can be isolated.
	RepoRoot string `json:"repo_root,omitempty"`
	// NoCommit marks a repository with no commit yet (a fresh `git init`):
	// a worktree has nothing to branch from, so a focus task that leaves
	// isolate out works in the folder (focusIsolation). Set only by the
	// session-folders handler, which the New task screen reads.
	NoCommit   bool       `json:"no_commit,omitempty"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

// repoHasCommit reports whether the repository dir is in has a commit at
// HEAD. Anything git cannot tell counts as none.
func repoHasCommit(ctx context.Context, dir string) bool {
	_, err := focusprobe.RunGit(ctx, focusprobe.GitTimeout, dir, nil, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
	return err == nil
}

// markNoCommit fills NoCommit for a folder in a repository.
func markNoCommit(ctx context.Context, folder *chatFolder) {
	folder.NoCommit = folder.RepoRoot != "" && !repoHasCommit(ctx, folder.Path)
}

// resolveChatFolder checks a folder someone typed or picked: "~" means the
// home folder, anything else must be absolute, exist, and be a folder. The
// result has symlinks resolved, as the session store keeps them.
func resolveChatFolder(ctx context.Context, raw string) (chatFolder, error) {
	dir := strings.TrimSpace(raw)
	if dir == "" {
		return chatFolder{}, errFolderRequired
	}
	if dir == "~" || strings.HasPrefix(dir, "~/") || strings.HasPrefix(dir, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return chatFolder{}, err
		}
		dir = filepath.Join(home, dir[1:])
	}
	if err := assertFilesystemBrowsePathShape(dir); err != nil {
		return chatFolder{}, errFolderNotAbsolute
	}
	dir = filepath.Clean(dir)
	info, err := os.Stat(dir)
	if err != nil {
		return chatFolder{}, errFolderNotFound
	}
	if !info.IsDir() {
		return chatFolder{}, errFolderNotDirectory
	}
	dir = resolvedDir(dir)
	folder := chatFolder{Path: dir}
	if root, err := sessionworktree.RepoRoot(ctx, dir); err == nil {
		folder.RepoRoot = root
	}
	return folder, nil
}

func folderErrorStatus(err error) int {
	switch {
	case errors.Is(err, errFolderNotFound):
		return http.StatusNotFound
	case errors.Is(err, errFolderRequired), errors.Is(err, errFolderNotAbsolute),
		errors.Is(err, errFolderNotDirectory), errors.Is(err, errFolderNotRepository),
		errors.Is(err, errIsolateNeedsFolder), errors.Is(err, errExtraDirNeedsCwd),
		errors.Is(err, errTooManyFolders):
		return http.StatusBadRequest
	case errors.Is(err, sessionworktree.ErrCarryStale), errors.Is(err, sessionworktree.ErrCarryApply):
		return http.StatusConflict
	default:
		return http.StatusInternalServerError
	}
}

type newSessionRequest struct {
	Title   string `json:"title,omitempty"`
	Cwd     string `json:"cwd,omitempty"`
	Isolate bool   `json:"isolate,omitempty"`
	// ExtraDirs adds more folders the session can reach (registered work
	// dirs) besides Cwd, which stays the only active/isolated one.
	ExtraDirs []string `json:"extra_dirs,omitempty"`
	// isolateBaseRemoteDefault asks Isolate to branch from the fetched
	// origin remote's default branch instead of HEAD (#1 of the focus
	// dogfooding fixes). Unexported: only a feature-kind focus pipeline's
	// own call sets it (focus_pipeline.go); JSON requests (a plain chat
	// session in a folder, or a release pipeline) can never set it and
	// keep branching from HEAD.
	isolateBaseRemoteDefault bool
	// isolateBaseHead branches from the folder's HEAD with no fetch, and
	// isolateCarry (a `git stash create` commit made on that HEAD) is
	// applied, uncommitted, in the new worktree. Unexported like the field
	// above: only a focus pipeline's own call sets them.
	isolateBaseHead bool
	isolateCarry    string
}

// withSessionCreateIn handles POST /v1/admin/sessions when it names a folder
// and passes every other request to next.
func withSessionCreateIn(next http.Handler, c *chatWorktrees) http.Handler {
	if c == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/admin/sessions" {
			next.ServeHTTP(w, r)
			return
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, defaultJSONBodyLimitBytes))
		if err != nil {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "request body too large"})
			return
		}
		var req newSessionRequest
		if len(bytes.TrimSpace(raw)) > 0 {
			if err := json.Unmarshal(raw, &req); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
				return
			}
		}
		if strings.TrimSpace(req.Cwd) == "" && !req.Isolate && len(req.ExtraDirs) == 0 {
			r.Body = io.NopCloser(bytes.NewReader(raw))
			next.ServeHTTP(w, r)
			return
		}
		if serverauth.RoleFromRequest(r) != serverauth.RoleAdmin {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "starting a chat in a folder needs the admin token"})
			return
		}
		sess, _, err := c.createIn(r.Context(), req)
		if err != nil {
			writeJSON(w, folderErrorStatus(err), map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusCreated, sess)
	})
}

// createIn makes a session working in req.Cwd, reaching req.ExtraDirs too,
// isolated (req.Cwd only) when asked, or nothing at all. The returned
// notice is non-nil only when req.Isolate moved the new session into a
// worktree; it reports what commit that worktree actually branched from
// (req.isolateBaseRemoteDefault, or HEAD).
func (c *chatWorktrees) createIn(ctx context.Context, req newSessionRequest) (session.Session, *worktreeNotice, error) {
	if strings.TrimSpace(req.Cwd) == "" {
		if len(req.ExtraDirs) > 0 {
			return session.Session{}, nil, errExtraDirNeedsCwd
		}
		return session.Session{}, nil, errIsolateNeedsFolder
	}
	folder, err := resolveChatFolder(ctx, req.Cwd)
	if err != nil {
		return session.Session{}, nil, err
	}
	if req.Isolate && folder.RepoRoot == "" {
		return session.Session{}, nil, errFolderNotRepository
	}
	dirs, err := resolveSessionFolders(ctx, folder.Path, req.ExtraDirs)
	if err != nil {
		return session.Session{}, nil, err
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = "New Chat"
	}
	created, err := c.store.Create(title)
	if err != nil {
		return session.Session{}, nil, err
	}
	undo := func(cause error) (session.Session, *worktreeNotice, error) {
		_ = c.store.Delete(created.ID)
		return session.Session{}, nil, cause
	}
	if err := c.store.SetWorkDirs(created.ID, dirs, folder.Path); err != nil {
		return undo(err)
	}
	var notice *worktreeNotice
	if req.Isolate {
		current, err := c.store.Get(created.ID)
		if err != nil {
			return undo(err)
		}
		base := ""
		if req.isolateBaseHead {
			base = sessionworktree.BaseHead
		} else if req.isolateBaseRemoteDefault {
			base = sessionworktree.BaseRemoteDefault
		}
		notice, err = c.isolateCarrying(ctx, current, worktreeReasonNewChat, "", base, req.isolateCarry)
		if err != nil {
			return undo(err)
		}
	}
	sess, err := c.store.Get(created.ID)
	return sess, notice, err
}

// resolveSessionFolders checks primary and every extra dir with
// resolveChatFolder (so a typo or missing folder fails before anything is
// created), dedupes extras against the primary and each other in the order
// given, and caps the total at maxSessionFolders. The primary is always
// first, so callers can rely on dirs[0] being the active cwd.
func resolveSessionFolders(ctx context.Context, primary string, extraDirs []string) ([]string, error) {
	dirs := []string{primary}
	seen := map[string]bool{primary: true}
	for _, raw := range extraDirs {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		extra, err := resolveChatFolder(ctx, raw)
		if err != nil {
			return nil, err
		}
		if seen[extra.Path] {
			continue
		}
		seen[extra.Path] = true
		dirs = append(dirs, extra.Path)
	}
	if len(dirs) > maxSessionFolders {
		return nil, errTooManyFolders
	}
	return dirs, nil
}

// sessionArtifactFolder reports whether cwd is still sess's own artifact
// folder, where every new session starts; such a session works in no project.
func sessionArtifactFolder(store *session.Store, sess session.Session, cwd string) bool {
	return sameDir(cwd, filepath.Join(store.WorkspaceDir(), "artifacts", sess.ID))
}

// sessionSourceFolder is the project folder a session works in: the folder
// its worktree was made from when isolated, otherwise its active cwd.
func sessionSourceFolder(sess session.Session) string {
	if sess.Worktree != nil && strings.TrimSpace(sess.Worktree.SourceDir) != "" {
		return strings.TrimSpace(sess.Worktree.SourceDir)
	}
	return strings.TrimSpace(sess.CurrentDir)
}

// recentFolders lists the folders visible sessions work in, most recently
// used first, without duplicates or folders that no longer exist.
func recentFolders(list []session.Session, inArtifacts func(session.Session) bool) []chatFolder {
	sorted := slices.Clone(list)
	slices.SortStableFunc(sorted, func(a, b session.Session) int { return b.UpdatedAt.Compare(a.UpdatedAt) })
	seen := map[string]bool{}
	out := []chatFolder{}
	for _, s := range sorted {
		if s.Hidden || (s.Kind != "" && s.Kind != "main") {
			continue
		}
		dir := sessionSourceFolder(s)
		if dir == "" || seen[dir] || inArtifacts(s) {
			continue
		}
		seen[dir] = true
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			continue
		}
		used := s.UpdatedAt
		out = append(out, chatFolder{Path: dir, LastUsedAt: &used})
		if len(out) == recentFolderLimit {
			break
		}
	}
	return out
}

// newSessionFoldersHandler serves GET /v1/admin/session-folders.
func newSessionFoldersHandler(c *chatWorktrees) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeMethodNotAllowed(w)
			return
		}
		if path, ok := r.URL.Query()["path"]; ok {
			folder, err := resolveChatFolder(r.Context(), strings.Join(path, ""))
			if err != nil {
				writeJSON(w, folderErrorStatus(err), map[string]string{"error": err.Error()})
				return
			}
			markNoCommit(r.Context(), &folder)
			writeJSON(w, http.StatusOK, map[string]any{"folder": folder})
			return
		}
		list, err := c.store.List()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		recent := recentFolders(list, func(s session.Session) bool {
			return s.Worktree == nil && sessionArtifactFolder(c.store, s, s.CurrentDir)
		})
		for i := range recent {
			if root, err := sessionworktree.RepoRoot(r.Context(), recent[i].Path); err == nil {
				recent[i].RepoRoot = root
				markNoCommit(r.Context(), &recent[i])
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"recent": recent})
	})
}

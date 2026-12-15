package focusprobe

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// The git facts and removals archiving or deleting a focus task needs
// (focuspipeline/cleanup.go decides; tarsserver/focus_task_cleanup.go
// acts). Branch names come from the pipeline file and gh's JSON, so each
// one is checked before it reaches git as an argument.

// cleanupRemoteTimeout bounds a call that reaches the remote (ls-remote, push).
var cleanupRemoteTimeout = 30 * time.Second

// branchName is the subset of git branch names a cleanup touches: no
// leading "-" (an option), no whitespace, no "..", no control characters.
var branchName = regexp.MustCompile(`^[A-Za-z0-9._/@+-]+$`)

// IsBranchName says name is safe to hand git as a branch.
func IsBranchName(name string) bool {
	return name != "" && !strings.HasPrefix(name, "-") && !strings.HasPrefix(name, "/") &&
		!strings.HasSuffix(name, "/") && !strings.Contains(name, "..") && !strings.HasSuffix(name, ".lock") &&
		branchName.MatchString(name)
}

// IsRemoteName says name is safe to hand git as a remote.
func IsRemoteName(name string) bool {
	return name != "" && !strings.HasPrefix(name, "-") && !strings.Contains(name, "/") && branchName.MatchString(name)
}

// DefaultBranch is the repository's default branch by origin/HEAD, or "".
func DefaultBranch(ctx context.Context, repo string) string {
	ref, err := RunGit(ctx, GitTimeout, repo, nil, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(ref, "origin/")
}

// BranchExists says refs/heads/name is in repo.
func BranchExists(ctx context.Context, repo, name string) bool {
	if !IsBranchName(name) {
		return false
	}
	_, err := RunGit(ctx, GitTimeout, repo, nil, "rev-parse", "--verify", "--quiet", "refs/heads/"+name)
	return err == nil
}

// BranchCheckedOutElsewhere says a working tree other than except has
// name checked out (git refuses to delete such a branch).
func BranchCheckedOutElsewhere(ctx context.Context, repo, name, except string) bool {
	out, err := RunGit(ctx, GitTimeout, repo, nil, "worktree", "list", "--porcelain")
	if err != nil {
		return false
	}
	except = cleanPath(except)
	path := ""
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			path = cleanPath(strings.TrimPrefix(line, "worktree "))
		case line == "branch refs/heads/"+name:
			if except == "" || path != except {
				return true
			}
		}
	}
	return false
}

func cleanPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return resolved
	}
	return filepath.Clean(p)
}

// UnpushedCommits counts the branch's commits no remote-tracking branch
// has (-1 when it cannot be read).
func UnpushedCommits(ctx context.Context, repo, name string) int {
	if !IsBranchName(name) {
		return -1
	}
	out, err := RunGit(ctx, GitTimeout, repo, nil, "rev-list", "--count", "refs/heads/"+name, "--not", "--remotes")
	if err != nil {
		return -1
	}
	n, err := strconv.Atoi(out)
	if err != nil {
		return -1
	}
	return n
}

// DirtyFiles counts dir's uncommitted and untracked files (-1 when unread).
func DirtyFiles(ctx context.Context, dir string) int {
	out, err := RunGit(ctx, GitTimeout, dir, nil, "status", "--porcelain")
	if err != nil {
		return -1
	}
	if out == "" {
		return 0
	}
	return len(strings.Split(out, "\n"))
}

// RemoteBranchExists asks remote whether it has the branch. known is false
// when the remote could not be asked (offline, no such remote).
func RemoteBranchExists(ctx context.Context, repo, remote, name string) (exists, known bool) {
	if !IsRemoteName(remote) || !IsBranchName(name) {
		return false, false
	}
	out, err := RunGit(ctx, cleanupRemoteTimeout, repo, []string{"GIT_SSH_COMMAND=" + batchSSHCommand(ctx, repo)},
		"ls-remote", "--heads", remote, "refs/heads/"+name)
	if err != nil {
		return false, false
	}
	return strings.TrimSpace(out) != "", true
}

// DeleteLocalBranch deletes refs/heads/name, unmerged or not.
func DeleteLocalBranch(ctx context.Context, repo, name string) error {
	if !IsBranchName(name) {
		return errors.New("not a branch name")
	}
	_, err := RunGit(ctx, GitTimeout*5, repo, nil, "branch", "-D", name)
	return err
}

// DeleteRemoteBranch deletes the branch on remote.
func DeleteRemoteBranch(ctx context.Context, repo, remote, name string) error {
	if !IsRemoteName(remote) || !IsBranchName(name) {
		return errors.New("not a remote branch name")
	}
	_, err := RunGit(ctx, cleanupRemoteTimeout, repo, []string{"GIT_SSH_COMMAND=" + batchSSHCommand(ctx, repo)},
		"push", "--quiet", remote, ":refs/heads/"+name)
	return err
}

// DirUsage counts the regular files under dir and their bytes. ok is false
// when dir is not a folder.
func DirUsage(dir string) (files int, bytes int64, ok bool) {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return 0, 0, false
	}
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type().IsRegular() {
			files++
			if fi, err := d.Info(); err == nil {
				bytes += fi.Size()
			}
		}
		return nil
	})
	return files, bytes, true
}

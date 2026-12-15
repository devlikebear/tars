package focusprobe

import (
	"context"
	"strings"

	"github.com/devlikebear/tars/internal/focuspipeline"
)

// FolderState reads what a pipeline that works directly in dir needs to
// know (focuspipeline.InFolderNoticeDue): the branch the checkout is on,
// the repository's default branch — origin/HEAD's target when git knows
// it, else a local main, else a local master — and how many files have
// uncommitted changes (`git status --porcelain`, untracked included).
// Anything git cannot tell is left empty or zero, which never adds a
// notice by itself.
func FolderState(ctx context.Context, dir string) focuspipeline.FolderState {
	state := focuspipeline.FolderState{Branch: CurrentBranch(ctx, dir), DefaultBranch: defaultBranchName(ctx, dir)}
	if out, err := RunGit(ctx, GitTimeout, dir, nil, "status", "--porcelain", "--untracked-files=all"); err == nil {
		for _, line := range strings.Split(out, "\n") {
			if strings.TrimSpace(line) != "" {
				state.Dirty++
			}
		}
	}
	return state
}

// defaultBranchName is origin/HEAD's branch, else the first of main and
// master that exists locally, else "".
func defaultBranchName(ctx context.Context, dir string) string {
	if head, err := RunGit(ctx, GitTimeout, dir, nil, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD"); err == nil {
		if name, ok := strings.CutPrefix(head, "origin/"); ok && name != "" {
			return name
		}
	}
	for _, name := range []string{"main", "master"} {
		if _, err := RunGit(ctx, GitTimeout, dir, nil, "rev-parse", "--verify", "--quiet", "refs/heads/"+name); err == nil {
			return name
		}
	}
	return ""
}

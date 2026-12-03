package focusprobe

import (
	"context"
	"strings"
)

// ChangedFilesMax bounds ChangedFiles.
const ChangedFilesMax = 100

// ChangedFiles lists the files changed in dir since base, committed or not
// (`git diff --name-only <base>`), then the files git does not track yet:
// names only, never content, at most ChangedFilesMax. A base the server did
// not record as a commit id is HEAD. false when dir is not a repository or
// git cannot answer.
func ChangedFiles(ctx context.Context, dir, base string) ([]string, bool) {
	if strings.TrimSpace(dir) == "" {
		return nil, false
	}
	top, err := RunGit(ctx, GitTimeout, dir, nil, "rev-parse", "--show-toplevel")
	if err != nil || top == "" {
		return nil, false
	}
	if base = strings.TrimSpace(base); !IsGitObjectID(base) {
		base = "HEAD"
	}
	changed, err := RunGit(ctx, reviewDiffTimeout, top, nil, "diff", "--name-only", "--no-color", base, "--")
	if err != nil {
		return nil, false
	}
	untracked, _ := RunGit(ctx, reviewDiffTimeout, top, nil, "ls-files", "--others", "--exclude-standard")
	var out []string
	for _, f := range strings.Split(changed+"\n"+untracked, "\n") {
		if f = strings.TrimSpace(f); f != "" && len(out) < ChangedFilesMax {
			out = append(out, f)
		}
	}
	return out, true
}

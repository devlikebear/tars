package focusprobe

import (
	"context"
	"errors"
	"strings"
	"time"
)

// RemoteTimeout bounds a `git ls-remote`: it reaches the network, unlike the
// local reads that use GitTimeout.
const RemoteTimeout = 10 * time.Second

// ErrRemoteUnreadable means a remote's branch heads could not be read
// (offline, no such remote, git failing). Callers treat it as "unknown".
var ErrRemoteUnreadable = errors.New("remote branch heads unreadable")

// DefaultBranchNames are the names a push must not go to on remote: the
// remote's own default branch when git knows it, else main and master.
func DefaultBranchNames(ctx context.Context, dir, remote string) []string {
	names := defaultBranches(ctx, dir, remote)
	out := make([]string, 0, len(names))
	for _, name := range []string{"main", "master"} {
		if names[name] {
			out = append(out, name)
			delete(names, name)
		}
	}
	for name := range names {
		out = append(out, name)
	}
	return out
}

// CurrentBranch is the branch dir's checkout is on, "" when detached or
// not a repository.
func CurrentBranch(ctx context.Context, dir string) string {
	out, err := RunGit(ctx, GitTimeout, dir, nil, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return ""
	}
	return out
}

// RemoteNames are the names of dir's remotes.
func RemoteNames(ctx context.Context, dir string) []string {
	out, err := RunGit(ctx, GitTimeout, dir, nil, "remote")
	if err != nil {
		return nil
	}
	var names []string
	for _, line := range strings.Split(out, "\n") {
		if name := strings.TrimSpace(line); name != "" {
			names = append(names, name)
		}
	}
	return names
}

// RemoteBranchHeads reads, with `git ls-remote`, the commit each of branches
// points to on remote. A branch the remote does not have maps to "" (known
// to be absent). Any failure to read returns ErrRemoteUnreadable: nothing
// is guessed.
func RemoteBranchHeads(ctx context.Context, dir, remote string, branches []string) (map[string]string, error) {
	remote = strings.TrimSpace(remote)
	if remote == "" || strings.HasPrefix(remote, "-") || len(branches) == 0 {
		return nil, ErrRemoteUnreadable
	}
	args := []string{"ls-remote", "--heads", remote}
	for _, b := range branches {
		if b == "" || strings.HasPrefix(b, "-") {
			return nil, ErrRemoteUnreadable
		}
		args = append(args, "refs/heads/"+b)
	}
	out, err := RunGit(ctx, RemoteTimeout, dir, nil, args...)
	if err != nil {
		return nil, ErrRemoteUnreadable
	}
	heads := make(map[string]string, len(branches))
	for _, b := range branches {
		heads[b] = ""
	}
	for _, line := range strings.Split(out, "\n") {
		oid, ref, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if !ok {
			continue
		}
		if name, ok := strings.CutPrefix(ref, "refs/heads/"); ok {
			if _, want := heads[name]; want {
				heads[name] = oid
			}
		}
	}
	return heads, nil
}

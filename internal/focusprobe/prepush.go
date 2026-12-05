package focusprobe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
)

// The push guard of a goal-mode task (docs/decisions/focus-first-autonomy.md
// phase 1b, C1). A turn of a pipeline that opted in runs with git's
// core.hooksPath pointed at TARS's hooks (HookEnv): every hook there runs
// the repository's own hook of the same name, and pre-push first runs
// `tars focus pre-push`, which calls PrePush. A refusal ends the push and
// leaves a marker the server reads (WritePushMark, TakePushRefusals); a
// rewrite of the task's own branch goes through and is recorded, so the
// pull request's later head change is not taken for a force push nobody
// saw (PushRewriteSeen).
//
// A guardrail, not a security boundary: `git push --no-verify` skips the
// hook (Claude Code's deny rules refuse that spelling), and a push from
// another checkout is not seen at all.

// PushRef is one line git hands a pre-push hook on its standard input.
type PushRef struct {
	LocalRef  string `json:"local_ref"`
	LocalSHA  string `json:"local_sha"`
	RemoteRef string `json:"remote_ref"`
	RemoteSHA string `json:"remote_sha"`
}

// ParsePushRefs reads the lines git hands a pre-push hook ("<local ref>
// <local sha> <remote ref> <remote sha>"); other lines are ignored.
func ParsePushRefs(input string) []PushRef {
	var refs []PushRef
	for _, line := range strings.Split(input, "\n") {
		f := strings.Fields(line)
		if len(f) != 4 || !IsGitObjectID(f[1]) || !IsGitObjectID(f[3]) {
			continue
		}
		refs = append(refs, PushRef{LocalRef: f[0], LocalSHA: f[1], RemoteRef: f[2], RemoteSHA: f[3]})
	}
	return refs
}

// zeroID reports whether id is git's all-zero object id (a ref that does
// not exist on one side).
func zeroID(id string) bool { return id != "" && strings.Trim(id, "0") == "" }

// PushRefusal is one ref a push was refused for. Kind is one of the
// focuspipeline Push… names (delete, default_branch, rewrite).
type PushRefusal struct {
	Kind string `json:"kind"`
	Ref  string `json:"ref"`
	// Hits are where a refused secret push found secrets: file and line.
	Hits []focuspipeline.SecretHit `json:"hits,omitempty"`
}

// PushRewrite is a rewrite of the task's own branch the hook let through.
type PushRewrite struct {
	Ref string `json:"ref"`
	Old string `json:"old"`
	New string `json:"new"`
}

// PrePush decides a push from dir to remote: the refs it refuses, and the
// rewrites of the checked-out branch it lets through. allow is the one
// kind a person let through once ("" for none). Facts only: git's own
// answers about ancestry and the remote's default branch.
func PrePush(ctx context.Context, dir, remote string, refs []PushRef, allow string) ([]PushRefusal, []PushRewrite) {
	defaults := defaultBranches(ctx, dir, remote)
	current, _ := RunGit(ctx, GitTimeout, dir, nil, "symbolic-ref", "--quiet", "--short", "HEAD")
	var refusals []PushRefusal
	var rewrites []PushRewrite
	refuse := func(kind, ref string) {
		if kind != allow {
			refusals = append(refusals, PushRefusal{Kind: kind, Ref: ref})
		}
	}
	for _, r := range refs {
		branch, isBranch := strings.CutPrefix(r.RemoteRef, "refs/heads/")
		switch {
		case zeroID(r.LocalSHA):
			refuse(focuspipeline.PushDelete, r.RemoteRef)
			continue
		case isBranch && defaults[branch]:
			refuse(focuspipeline.PushDefaultBranch, r.RemoteRef)
			continue
		}
		if zeroID(r.RemoteSHA) || !IsGitObjectID(r.RemoteSHA) || !IsGitObjectID(r.LocalSHA) {
			continue // a new branch, or nothing to compare
		}
		if fastForward(ctx, dir, r.RemoteSHA, r.LocalSHA) {
			continue
		}
		if isBranch && current != "" && branch == current {
			// The task's own branch after a rebase (--force-with-lease):
			// allowed, and recorded so the later head change is known.
			rewrites = append(rewrites, PushRewrite{Ref: r.RemoteRef, Old: r.RemoteSHA, New: r.LocalSHA})
			continue
		}
		refuse(focuspipeline.PushRewrite, r.RemoteRef)
	}
	return refusals, rewrites
}

// fastForward reports whether new contains old. A remote commit this
// checkout does not have counts as a rewrite: git itself would refuse the
// push without --force.
func fastForward(ctx context.Context, dir, old, new string) bool {
	_, err := RunGit(ctx, GitTimeout, dir, nil, "merge-base", "--is-ancestor", old, new)
	return err == nil
}

// IsAncestor reports whether old is an ancestor of new in dir: known is
// false when git could not tell (an object it does not have).
func IsAncestor(ctx context.Context, dir, old, new string) (ancestor, known bool) {
	if !IsGitObjectID(old) || !IsGitObjectID(new) {
		return false, false
	}
	_, err := RunGit(ctx, GitTimeout, dir, nil, "merge-base", "--is-ancestor", old, new)
	if err == nil {
		return true, true
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false, true
	}
	return false, false
}

// defaultBranches are the branch names a push must not go to: the
// remote's own default branch when git knows it, else main and master.
func defaultBranches(ctx context.Context, dir, remote string) map[string]bool {
	if remote != "" && !strings.HasPrefix(remote, "-") {
		if head, err := RunGit(ctx, GitTimeout, dir, nil, "symbolic-ref", "--quiet", "--short", "refs/remotes/"+remote+"/HEAD"); err == nil {
			if name, ok := strings.CutPrefix(head, remote+"/"); ok && name != "" {
				return map[string]bool{name: true}
			}
		}
	}
	return map[string]bool{"main": true, "master": true}
}

// PushMark is a refusal the hook recorded for the server.
type PushMark struct {
	PushRefusal
	At time.Time `json:"at"`
}

// WritePushMarks records the hook's refusals and rewrites in marks (one
// session's folder). Each is its own file, so the hook and the server
// never write the same one.
func WritePushMarks(marks string, refusals []PushRefusal, rewrites []PushRewrite, now time.Time) error {
	if len(refusals) == 0 && len(rewrites) == 0 {
		return nil
	}
	if err := os.MkdirAll(marks, 0o700); err != nil {
		return err
	}
	for i, r := range refusals {
		name := fmt.Sprintf("refused-%d-%d.json", now.UnixNano(), i)
		if err := writeMarkFile(filepath.Join(marks, name), PushMark{PushRefusal: r, At: now.UTC()}); err != nil {
			return err
		}
	}
	for _, r := range rewrites {
		if !IsGitObjectID(r.New) {
			continue
		}
		if err := writeMarkFile(filepath.Join(marks, "rewrite-"+r.New+".json"), r); err != nil {
			return err
		}
	}
	return nil
}

func writeMarkFile(path string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp := path + ".tmp-" + strconv.Itoa(os.Getpid())
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// TakePushRefusals reads and removes the refusals recorded in marks,
// oldest first. A file that cannot be read is removed too: it would be
// read again every tick.
func TakePushRefusals(marks string) []PushMark {
	entries, err := os.ReadDir(marks)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "refused-") && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	var out []PushMark
	for _, name := range names {
		path := filepath.Join(marks, name)
		data, err := os.ReadFile(path)
		_ = os.Remove(path)
		var m PushMark
		if err != nil || json.Unmarshal(data, &m) != nil || m.Kind == "" {
			continue
		}
		out = append(out, m)
	}
	return out
}

// PushRewriteSeen reports whether the hook let through a rewrite to head.
func PushRewriteSeen(marks, head string) bool {
	if !IsGitObjectID(head) {
		return false
	}
	_, err := os.Stat(filepath.Join(marks, "rewrite-"+head+".json"))
	return err == nil
}

// Environment the hooks read. HookEnv sets them on a turn.
const (
	HookEnvBin   = "TARS_FOCUS_HOOK_BIN"   // the tars binary that runs the check
	HookEnvChain = "TARS_FOCUS_HOOK_CHAIN" // the repository's own hooks folder
	HookEnvMarks = "TARS_FOCUS_HOOK_MARKS" // where this session's marks go
	HookEnvAllow = "TARS_FOCUS_HOOK_ALLOW" // the one kind allowed once
)

// gitHookNames are the hooks git runs from core.hooksPath. Every one of
// them gets a script, or pointing core.hooksPath at TARS's folder would
// silently skip the repository's own hooks.
var gitHookNames = []string{
	"applypatch-msg", "pre-applypatch", "post-applypatch", "pre-commit", "pre-merge-commit",
	"prepare-commit-msg", "commit-msg", "post-commit", "pre-rebase", "post-checkout", "post-merge",
	"pre-push", "pre-receive", "update", "proc-receive", "post-receive", "post-update",
	"reference-transaction", "push-to-checkout", "pre-auto-gc", "post-rewrite", "sendemail-validate",
	"fsmonitor-watchman", "p4-changelist", "p4-prepare-changelist", "p4-post-changelist", "p4-pre-submit",
	"post-index-change",
}

// hookScript runs the repository's own hook of the same name; pre-push
// first hands git's ref lines to `tars focus pre-push`. It fails closed:
// a check that cannot run refuses the push.
const hookScript = `#!/bin/sh
# Written by TARS for a goal-mode focus task. It runs this repository's own
# hook of the same name; pre-push first asks TARS whether the push may go.
name=${0##*/}
chain=
if [ -n "$` + HookEnvChain + `" ] && [ -x "$` + HookEnvChain + `/$name" ]; then
  chain="$` + HookEnvChain + `/$name"
fi
if [ "$name" = pre-push ] && [ -n "$` + HookEnvBin + `" ]; then
  input=$(cat)
  printf '%s\n' "$input" | "$` + HookEnvBin + `" focus pre-push "$@" || exit 1
  if [ -n "$chain" ]; then
    printf '%s\n' "$input" | "$chain" "$@"
    exit $?
  fi
  exit 0
fi
if [ -n "$chain" ]; then
  exec "$chain" "$@"
fi
exit 0
`

// InstallHooks writes TARS's hook scripts into dir (once; a script with
// the same content is left alone) and returns dir.
func InstallHooks(dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	for _, name := range gitHookNames {
		path := filepath.Join(dir, name)
		if data, err := os.ReadFile(path); err == nil && string(data) == hookScript {
			continue
		}
		tmp := path + ".tmp-" + strconv.Itoa(os.Getpid())
		if err := os.WriteFile(tmp, []byte(hookScript), 0o700); err != nil {
			return "", err
		}
		if err := os.Rename(tmp, path); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// RepoHooksDir is the folder git runs dir's own hooks from (core.hooksPath
// when set, husky's included, else the common git dir's hooks), absolute;
// "" when dir is not in a repository.
func RepoHooksDir(ctx context.Context, dir string) string {
	out, err := RunGit(ctx, GitTimeout, dir, nil, "rev-parse", "--git-path", "hooks")
	if err != nil || out == "" {
		return ""
	}
	if !filepath.IsAbs(out) {
		out = filepath.Join(dir, out)
	}
	return filepath.Clean(out)
}

// HookEnv is the environment that puts a turn's git on TARS's hooks:
// core.hooksPath through GIT_CONFIG_COUNT (after any the server itself
// runs with), and what the hooks read. base is the server's environment.
func HookEnv(base []string, hooks, bin, chain, marks, allow string) []string {
	count := 0
	for _, kv := range base {
		if v, ok := strings.CutPrefix(kv, "GIT_CONFIG_COUNT="); ok {
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
				count = n
			}
		}
	}
	n := strconv.Itoa(count)
	return []string{
		"GIT_CONFIG_COUNT=" + strconv.Itoa(count+1),
		"GIT_CONFIG_KEY_" + n + "=core.hooksPath",
		"GIT_CONFIG_VALUE_" + n + "=" + hooks,
		HookEnvBin + "=" + bin,
		HookEnvChain + "=" + chain,
		HookEnvMarks + "=" + marks,
		HookEnvAllow + "=" + allow,
	}
}

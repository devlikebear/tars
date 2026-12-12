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
// phase 1b, C1). While a turn of a pipeline that opted in runs, the
// session's own worktree has core.hooksPath pointed at the session's TARS
// hooks in its worktree-scoped config (ArmWorktreeHooks, `git config
// --worktree`) — never in the environment, so a repository a test creates
// in a temporary folder never runs them, and unsetting a variable does not
// turn them off. Every hook there runs the repository's own hook of the
// same name, and pre-push first runs `tars focus pre-push`, which calls
// PrePush. A refusal ends the push and leaves a marker the server reads
// (WritePushMarksFrom, TakePushRefusals, MarkFromSession); a rewrite of the
// task's own branch goes through and is recorded, so the pull request's
// later head change is not taken for a force push nobody saw
// (PushRewriteSeen).
//
// A guardrail, not a security boundary: `git push --no-verify` and `git -c
// core.hooksPath=…` skip the hook (Claude Code's deny rules refuse the
// first spelling), and a push from another checkout is not seen at all.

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
	// Repo is the top folder of the checkout that pushed, URL the remote
	// URL git handed the hook. The server drops a refusal from a repository
	// that is not the session's (MarkFromSession). Marks written before
	// these fields have neither.
	Repo string    `json:"repo,omitempty"`
	URL  string    `json:"url,omitempty"`
	At   time.Time `json:"at"`
}

// PushOrigin is where a push the hook saw came from and went to.
type PushOrigin struct {
	Repo string // top folder of the pushing checkout
	URL  string // the remote's URL as git handed it to the hook
}

// MarkFromSession reports whether a refusal belongs to the session whose
// checkout is top and whose remotes' URLs are urls: pushed from that
// checkout, or to one of its remotes. A mark that does not say where it
// came from (written before it could) counts.
func MarkFromSession(m PushMark, top string, urls []string) bool {
	if m.Repo == "" && m.URL == "" {
		return true
	}
	if SameRepository(m.Repo, top) {
		return true
	}
	if m.URL != "" {
		for _, u := range urls {
			if u == m.URL || (localPath(u) && localPath(m.URL) && SameRepository(u, m.URL)) {
				return true
			}
		}
	}
	return false
}

// localPath reports whether a remote URL is a local folder.
func localPath(url string) bool { return filepath.IsAbs(url) }

// WritePushMarks records the hook's refusals and rewrites in marks (one
// session's folder). Each is its own file, so the hook and the server
// never write the same one.
func WritePushMarks(marks string, refusals []PushRefusal, rewrites []PushRewrite, now time.Time) error {
	return WritePushMarksFrom(marks, PushOrigin{}, refusals, rewrites, now)
}

// WritePushMarksFrom is WritePushMarks with where the push came from.
func WritePushMarksFrom(marks string, origin PushOrigin, refusals []PushRefusal, rewrites []PushRewrite, now time.Time) error {
	if len(refusals) == 0 && len(rewrites) == 0 {
		return nil
	}
	if err := os.MkdirAll(marks, 0o700); err != nil {
		return err
	}
	for i, r := range refusals {
		name := fmt.Sprintf("refused-%d-%d.json", now.UnixNano(), i)
		if err := writeMarkFile(filepath.Join(marks, name), PushMark{PushRefusal: r, Repo: origin.Repo, URL: origin.URL, At: now.UTC()}); err != nil {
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

// Names of the settings a session's hook script carries. The script sets
// them itself (InstallSessionHooks); `tars focus pre-push` reads marks and
// allow from its environment, which only the script gives it.
const (
	HookEnvBin   = "TARS_FOCUS_HOOK_BIN"   // the tars binary that runs the check
	HookEnvChain = "TARS_FOCUS_HOOK_CHAIN" // the repository's own hooks folder
	HookEnvMarks = "TARS_FOCUS_HOOK_MARKS" // where this session's marks go
	HookEnvAllow = "TARS_FOCUS_HOOK_ALLOW" // the one kind allowed once
)

// HookSettings is what one session's hook scripts are written with.
type HookSettings struct {
	Bin   string // the tars binary that runs `tars focus pre-push`
	Chain string // the repository's own hooks folder ("" for none)
	Marks string // the session's marks folder
	Allow string // the one push kind allowed once ("" for none)
}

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

// hookScriptBody runs the repository's own hook of the same name; pre-push
// first hands git's ref lines to `tars focus pre-push`. It fails closed: a
// check that cannot run (no binary, or one that fails) refuses the push.
const hookScriptBody = `name=${0##*/}
chain=
if [ -n "$` + HookEnvChain + `" ] && [ -x "$` + HookEnvChain + `/$name" ]; then
  chain="$` + HookEnvChain + `/$name"
fi
if [ "$name" = pre-push ]; then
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

// hookScript is a session's hook script: its settings are written into it,
// so nothing in the environment of the agent's commands turns the hook on
// or off.
func hookScript(s HookSettings) string {
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("# Written by TARS for a goal-mode focus task. It runs this repository's own\n")
	b.WriteString("# hook of the same name; pre-push first asks TARS whether the push may go.\n")
	for _, kv := range [][2]string{{HookEnvBin, s.Bin}, {HookEnvChain, s.Chain}, {HookEnvMarks, s.Marks}, {HookEnvAllow, s.Allow}} {
		b.WriteString(kv[0] + "=" + shellQuote(kv[1]) + "\n")
	}
	b.WriteString("export " + HookEnvMarks + " " + HookEnvAllow + "\n")
	b.WriteString(hookScriptBody)
	return b.String()
}

// shellQuote quotes s for a POSIX shell.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// InstallSessionHooks writes one session's hook scripts into dir (a script
// with the same content is left alone) and returns dir. A chain that is dir
// itself is dropped: a hook must never call itself.
func InstallSessionHooks(dir string, s HookSettings) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if s.Chain != "" && sameDir(s.Chain, dir) {
		s.Chain = ""
	}
	script := hookScript(s)
	for _, name := range gitHookNames {
		path := filepath.Join(dir, name)
		if data, err := os.ReadFile(path); err == nil && string(data) == script {
			continue
		}
		tmp := path + ".tmp-" + strconv.Itoa(os.Getpid())
		if err := os.WriteFile(tmp, []byte(script), 0o700); err != nil {
			return "", err
		}
		if err := os.Rename(tmp, path); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// sameDir reports whether a and b name the same folder, symlinks resolved.
func sameDir(a, b string) bool {
	return canonicalDir(a) == canonicalDir(b)
}

// canonicalDir is dir made absolute with its symlinks resolved (as far as
// they resolve).
func canonicalDir(dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	return filepath.Clean(dir)
}

// SameRepository reports whether a and b are the same folder, symlinks
// resolved; "" is never the same as anything.
func SameRepository(a, b string) bool {
	if strings.TrimSpace(a) == "" || strings.TrimSpace(b) == "" {
		return false
	}
	return sameDir(a, b)
}

// The worktree's own config holds TARS's core.hooksPath (ArmWorktreeHooks),
// so only git run in that worktree sees it: a repository a test makes in a
// temporary folder, even one inside the worktree, has a config of its own.
// A worktree-scoped core.hooksPath the person had is kept under this key
// and put back by DisarmWorktreeHooks.
const savedHooksPathKey = "tars.focusSavedHooksPath"

// ArmWorktreeHooks points core.hooksPath of dir's worktree (and only that
// worktree) at hooks, through `git config --worktree`. It turns on
// extensions.worktreeConfig when it is off: that flag is the one setting
// shared with the repository's other worktrees, and it changes nothing for
// a worktree without a config.worktree file. Call RepoHooksDir before it:
// that is the chain the hooks run after TARS's check.
func ArmWorktreeHooks(ctx context.Context, dir, hooks string) error {
	if strings.TrimSpace(dir) == "" || strings.TrimSpace(hooks) == "" {
		return errors.New("focusprobe: arm hooks: empty folder")
	}
	if err := enableWorktreeConfig(ctx, dir); err != nil {
		return err
	}
	current, _ := RunGit(ctx, GitTimeout, dir, nil, "config", "--worktree", "--get", "core.hooksPath")
	if current == hooks {
		return nil
	}
	// Another session's TARS hooks (two tasks in one checkout) are never
	// the person's to get back: the saved value stays what that session
	// saved, so whichever turn ends last restores the person's own.
	if insideDir(current, filepath.Dir(hooks)) {
		_, err := RunGit(ctx, GitTimeout, dir, nil, "config", "--worktree", "core.hooksPath", hooks)
		return err
	}
	// Keep exactly what this replaces: a saved value left from an earlier
	// arm the person has since changed is no longer theirs to get back.
	if current != "" {
		if _, err := RunGit(ctx, GitTimeout, dir, nil, "config", "--worktree", savedHooksPathKey, current); err != nil {
			return err
		}
	} else {
		_, _ = RunGit(ctx, GitTimeout, dir, nil, "config", "--worktree", "--unset", savedHooksPathKey)
	}
	_, err := RunGit(ctx, GitTimeout, dir, nil, "config", "--worktree", "core.hooksPath", hooks)
	return err
}

// enableWorktreeConfig turns extensions.worktreeConfig on in dir's
// repository unless it already is. Until it is on, `git config --worktree`
// would write the repository's shared config.
func enableWorktreeConfig(ctx context.Context, dir string) error {
	if on, _ := RunGit(ctx, GitTimeout, dir, nil, "config", "--local", "--type=bool", "--get", "extensions.worktreeConfig"); on == "true" {
		return nil
	}
	_, err := RunGit(ctx, GitTimeout, dir, nil, "config", "--local", "extensions.worktreeConfig", "true")
	return err
}

// DisarmWorktreeHooks takes TARS's core.hooksPath out of dir's worktree
// config and puts back the one the person had there. A value that is not
// hooks (the person changed it) is left alone. Nothing to do is no error.
func DisarmWorktreeHooks(ctx context.Context, dir, hooks string) error {
	if strings.TrimSpace(dir) == "" || strings.TrimSpace(hooks) == "" {
		return nil
	}
	if on, _ := RunGit(ctx, GitTimeout, dir, nil, "config", "--local", "--type=bool", "--get", "extensions.worktreeConfig"); on != "true" {
		return nil // never armed: --worktree would mean the shared config
	}
	current, _ := RunGit(ctx, GitTimeout, dir, nil, "config", "--worktree", "--get", "core.hooksPath")
	if current != hooks {
		return nil
	}
	saved, _ := RunGit(ctx, GitTimeout, dir, nil, "config", "--worktree", "--get", savedHooksPathKey)
	if saved != "" {
		if _, err := RunGit(ctx, GitTimeout, dir, nil, "config", "--worktree", "core.hooksPath", saved); err != nil {
			return err
		}
		_, err := RunGit(ctx, GitTimeout, dir, nil, "config", "--worktree", "--unset", savedHooksPathKey)
		return err
	}
	_, err := RunGit(ctx, GitTimeout, dir, nil, "config", "--worktree", "--unset", "core.hooksPath")
	return err
}

// insideDir reports whether path is root or a folder under it, symlinks
// resolved; "" is inside nothing.
func insideDir(path, root string) bool {
	if strings.TrimSpace(path) == "" || strings.TrimSpace(root) == "" || !filepath.IsAbs(path) {
		return false
	}
	rel, err := filepath.Rel(canonicalDir(root), canonicalDir(path))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// ChainHooksDir is the repository's own hooks folder for dir — what a
// session's hooks run after TARS's check — never one of TARS's session
// hook folders under root. When another session's TARS hooks are armed in
// dir's worktree, it is the person's value that session saved, else their
// core.hooksPath outside the worktree config, else the repository's hooks
// folder. "" when dir is not in a repository.
func ChainHooksDir(ctx context.Context, dir, root string) string {
	own := RepoHooksDir(ctx, dir)
	if own == "" || !insideDir(own, root) {
		return own
	}
	if saved, _ := RunGit(ctx, GitTimeout, dir, nil, "config", "--worktree", "--get", savedHooksPathKey); saved != "" && !insideDir(saved, root) {
		return absHooksPath(ctx, dir, saved)
	}
	value := ""
	if out, err := RunGit(ctx, GitTimeout, dir, nil, "config", "--show-scope", "--get-all", "core.hooksPath"); err == nil {
		for _, line := range strings.Split(out, "\n") {
			scope, v, ok := strings.Cut(line, "\t")
			if ok && scope != "worktree" && strings.TrimSpace(v) != "" && !insideDir(v, root) {
				value = v // the last one wins, as in git
			}
		}
	}
	if value != "" {
		return absHooksPath(ctx, dir, value)
	}
	common, err := RunGit(ctx, GitTimeout, dir, nil, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil || common == "" {
		return ""
	}
	return filepath.Join(common, "hooks")
}

// absHooksPath makes a core.hooksPath value absolute the way git reads it:
// a relative one from the top of the working tree, ~ from home.
func absHooksPath(ctx context.Context, dir, value string) string {
	if rest, ok := strings.CutPrefix(value, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	if filepath.IsAbs(value) {
		return filepath.Clean(value)
	}
	top, err := RunGit(ctx, GitTimeout, dir, nil, "rev-parse", "--show-toplevel")
	if err != nil || top == "" {
		top = dir
	}
	return filepath.Join(top, value)
}

// RepoTopLevel is the top folder of dir's checkout, symlinks resolved; ""
// when dir is not in one.
func RepoTopLevel(ctx context.Context, dir string) string {
	out, err := RunGit(ctx, GitTimeout, dir, nil, "rev-parse", "--show-toplevel")
	if err != nil || out == "" {
		return ""
	}
	return canonicalDir(out)
}

// RemoteURLs are the fetch and push URLs of every remote of dir's
// repository.
func RemoteURLs(ctx context.Context, dir string) []string {
	out, err := RunGit(ctx, GitTimeout, dir, nil, "config", "--get-regexp", `^remote\..*\.(url|pushurl)$`)
	if err != nil {
		return nil
	}
	var urls []string
	for _, line := range strings.Split(out, "\n") {
		if _, url, ok := strings.Cut(strings.TrimSpace(line), " "); ok && strings.TrimSpace(url) != "" {
			urls = append(urls, strings.TrimSpace(url))
		}
	}
	return urls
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

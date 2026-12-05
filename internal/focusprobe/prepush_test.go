package focusprobe

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
)

// pushRepos is a bare remote whose default branch is main and a clone with
// a task branch pushed to it.
func pushRepos(t *testing.T) (remote, clone string) {
	t.Helper()
	root := t.TempDir()
	isolateGitConfig(t, root)
	remote = filepath.Join(root, "remote.git")
	clone = filepath.Join(root, "clone")
	gitRun(t, root, "init", "-q", "--bare", "-b", "main", remote)
	gitRun(t, root, "init", "-q", "-b", "main", clone)
	gitRun(t, clone, "config", "user.email", "t@example.com")
	gitRun(t, clone, "config", "user.name", "t")
	gitRun(t, clone, "config", "commit.gpgsign", "false")
	gitRun(t, clone, "remote", "add", "origin", remote)
	commitRepoFile(t, clone, "a.txt", "first")
	gitRun(t, clone, "push", "-q", "origin", "main")
	gitRun(t, clone, "remote", "set-head", "origin", "main")
	gitRun(t, clone, "switch", "-q", "-c", "feat/x")
	commitRepoFile(t, clone, "b.txt", "second")
	gitRun(t, clone, "push", "-q", "origin", "feat/x")
	return remote, clone
}

// isolateGitConfig keeps the person's own git configuration out of a
// test: a global core.hooksPath would make RepoHooksDir answer their
// global hooks folder.
func isolateGitConfig(t *testing.T, root string) {
	t.Helper()
	global := filepath.Join(root, "gitconfig")
	if err := os.WriteFile(global, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

func head(t *testing.T, dir, rev string) string {
	t.Helper()
	return strings.TrimSpace(gitRun(t, dir, "rev-parse", rev))
}

const zero = "0000000000000000000000000000000000000000"

func TestParsePushRefs(t *testing.T) {
	in := "refs/heads/a 1111111 refs/heads/a 2222222\n\nnot a ref line\nrefs/heads/b 3333333 refs/heads/c " + zero + "\n"
	got := ParsePushRefs(in)
	if len(got) != 2 || got[0].LocalRef != "refs/heads/a" || got[1].RemoteRef != "refs/heads/c" || got[1].RemoteSHA != zero {
		t.Fatalf("got %+v", got)
	}
}

func TestPrePushDecidesEachRef(t *testing.T) {
	_, clone := pushRepos(t)
	ctx := context.Background()
	old := head(t, clone, "HEAD")
	main := head(t, clone, "main")
	commitRepoFile(t, clone, "c.txt", "third")
	ahead := head(t, clone, "HEAD")

	// A fast-forward of the task's own branch, and a new branch: pass.
	refusals, rewrites := PrePush(ctx, clone, "origin", []PushRef{
		{"refs/heads/feat/x", ahead, "refs/heads/feat/x", old},
		{"refs/heads/feat/x", ahead, "refs/heads/feat/new", zero},
	}, "")
	if len(refusals) != 0 || len(rewrites) != 0 {
		t.Fatalf("fast-forward: %+v %+v", refusals, rewrites)
	}

	// The default branch, a deletion and a rewrite of another branch.
	refusals, _ = PrePush(ctx, clone, "origin", []PushRef{
		{"refs/heads/feat/x", ahead, "refs/heads/main", main},
		{"(delete)", zero, "refs/heads/feat/old", old},
		{"refs/heads/feat/x", main, "refs/heads/other", ahead},
	}, "")
	kinds := []string{}
	for _, r := range refusals {
		kinds = append(kinds, r.Kind)
	}
	want := []string{focuspipeline.PushDefaultBranch, focuspipeline.PushDelete, focuspipeline.PushRewrite}
	if !slices.Equal(kinds, want) {
		t.Fatalf("kinds = %v, want %v", kinds, want)
	}

	// Allowed once: that kind passes, the others do not.
	refusals, _ = PrePush(ctx, clone, "origin", []PushRef{
		{"refs/heads/feat/x", ahead, "refs/heads/main", main},
		{"(delete)", zero, "refs/heads/feat/old", old},
	}, focuspipeline.PushDefaultBranch)
	if len(refusals) != 1 || refusals[0].Kind != focuspipeline.PushDelete {
		t.Fatalf("allow once: %+v", refusals)
	}
}

// --force-with-lease after a rebase of the task's own branch goes through
// and is recorded as a rewrite the hook saw.
func TestPrePushLetsTheTasksOwnBranchBeRewritten(t *testing.T) {
	_, clone := pushRepos(t)
	old := head(t, clone, "HEAD")
	gitRun(t, clone, "commit", "-q", "--amend", "-m", "second, amended")
	amended := head(t, clone, "HEAD")
	refusals, rewrites := PrePush(context.Background(), clone, "origin", []PushRef{{"refs/heads/feat/x", amended, "refs/heads/feat/x", old}}, "")
	if len(refusals) != 0 || len(rewrites) != 1 || rewrites[0].Old != old || rewrites[0].New != amended {
		t.Fatalf("refusals %+v rewrites %+v", refusals, rewrites)
	}
}

// Without a known remote HEAD, main and master are the default branches.
func TestDefaultBranchesFallBack(t *testing.T) {
	_, clone := pushRepos(t)
	gitRun(t, clone, "remote", "set-head", "origin", "--delete")
	got := defaultBranches(context.Background(), clone, "origin")
	if !got["main"] || !got["master"] || len(got) != 2 {
		t.Fatalf("got %v", got)
	}
	if got := defaultBranches(context.Background(), clone, "-evil"); !got["main"] {
		t.Fatalf("an option-like remote: %v", got)
	}
}

func TestIsAncestor(t *testing.T) {
	_, clone := pushRepos(t)
	ctx := context.Background()
	main, feat := head(t, clone, "main"), head(t, clone, "feat/x")
	if a, known := IsAncestor(ctx, clone, main, feat); !a || !known {
		t.Fatalf("main→feat: %v %v", a, known)
	}
	if a, known := IsAncestor(ctx, clone, feat, main); a || !known {
		t.Fatalf("feat→main: %v %v", a, known)
	}
	if _, known := IsAncestor(ctx, clone, strings.Repeat("ab", 20), feat); known {
		t.Fatal("a missing object is known")
	}
	if _, known := IsAncestor(ctx, clone, "--all", feat); known {
		t.Fatal("not an object id is known")
	}
}

func TestPushMarksRoundTrip(t *testing.T) {
	marks := filepath.Join(t.TempDir(), "s1")
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	newHead := strings.Repeat("c", 40)
	if err := WritePushMarks(marks, []PushRefusal{{Kind: focuspipeline.PushDelete, Ref: "refs/heads/x"}}, []PushRewrite{{Ref: "refs/heads/y", Old: strings.Repeat("b", 40), New: newHead}}, now); err != nil {
		t.Fatal(err)
	}
	if err := WritePushMarks(marks, nil, nil, now); err != nil {
		t.Fatal(err)
	}
	if !PushRewriteSeen(marks, newHead) || PushRewriteSeen(marks, strings.Repeat("d", 40)) || PushRewriteSeen(marks, "../x") {
		t.Fatal("rewrite seen")
	}
	if err := os.WriteFile(filepath.Join(marks, "refused-0-bad.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := TakePushRefusals(marks)
	if len(got) != 1 || got[0].Kind != focuspipeline.PushDelete || got[0].Ref != "refs/heads/x" || !got[0].At.Equal(now) {
		t.Fatalf("got %+v", got)
	}
	if again := TakePushRefusals(marks); len(again) != 0 {
		t.Fatalf("taken twice: %+v", again)
	}
	if TakePushRefusals(filepath.Join(marks, "missing")) != nil {
		t.Fatal("a missing folder has refusals")
	}
}

func TestHookEnvAppendsAfterTheServersOwnConfig(t *testing.T) {
	env := HookEnv([]string{"PATH=/bin", "GIT_CONFIG_COUNT=2"}, "/h", "/bin/tars", "/repo/.git/hooks", "/m", "rewrite")
	want := []string{
		"GIT_CONFIG_COUNT=3", "GIT_CONFIG_KEY_2=core.hooksPath", "GIT_CONFIG_VALUE_2=/h",
		HookEnvBin + "=/bin/tars", HookEnvChain + "=/repo/.git/hooks", HookEnvMarks + "=/m", HookEnvAllow + "=rewrite",
	}
	if !slices.Equal(env, want) {
		t.Fatalf("env = %v", env)
	}
	if env := HookEnv(nil, "/h", "b", "c", "m", ""); env[0] != "GIT_CONFIG_COUNT=1" || env[1] != "GIT_CONFIG_KEY_0=core.hooksPath" {
		t.Fatalf("env = %v", env)
	}
}

func TestRepoHooksDirFollowsCoreHooksPath(t *testing.T) {
	_, clone := pushRepos(t)
	ctx := context.Background()
	if got := RepoHooksDir(ctx, clone); !strings.HasSuffix(filepath.ToSlash(got), ".git/hooks") || !filepath.IsAbs(got) {
		t.Fatalf("default = %q", got)
	}
	gitRun(t, clone, "config", "core.hooksPath", ".husky/_")
	if got := RepoHooksDir(ctx, clone); !strings.HasSuffix(filepath.ToSlash(got), ".husky/_") || !filepath.IsAbs(got) {
		t.Fatalf("husky = %q", got)
	}
	if got := RepoHooksDir(ctx, t.TempDir()); got != "" {
		t.Fatalf("outside a repository = %q", got)
	}
}

func TestInstallHooksWritesEveryHookOnce(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "hooks")
	if _, err := InstallHooks(dir); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "pre-push"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := InstallHooks(dir); err != nil {
		t.Fatal(err)
	}
	again, _ := os.Stat(filepath.Join(dir, "pre-push"))
	if !again.ModTime().Equal(info.ModTime()) {
		t.Fatal("an unchanged script was written again")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != len(gitHookNames) {
		t.Fatalf("%d scripts for %d hooks", len(entries), len(gitHookNames))
	}
}

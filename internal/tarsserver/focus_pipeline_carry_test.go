package tarsserver

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
)

type carryResponse struct {
	SessionID    string `json:"session_id"`
	WorktreeBase struct {
		Ref      string `json:"ref"`
		Commit   string `json:"commit"`
		Fallback string `json:"fallback"`
		Carried  string `json:"carried"`
	} `json:"worktree_base"`
}

func TestFocusCreateWorktreeBaseAndCarryRefusals(t *testing.T) {
	f := newWorktreeFixture(t)
	h := newFocusPipelineHandler(f.store, f.c, nil, zerolog.Nop())
	sha := strings.Repeat("a", 40)
	cases := map[string]string{
		"unknown base":         `"isolate":true,"worktree_base":"main"`,
		"bad shape":            `"isolate":true,"worktree_base":"head","carry":"abc123"`,
		"uppercase":            `"isolate":true,"worktree_base":"head","carry":"` + strings.ToUpper(sha) + `"`,
		"carry no isolate":     `"worktree_base":"head","carry":"` + sha + `"`,
		"carry default base":   `"isolate":true,"carry":"` + sha + `"`,
		"carry remote default": `"isolate":true,"worktree_base":"","carry":"` + sha + `"`,
	}
	for name, extra := range cases {
		rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":"g","cwd":`+jsonString(f.repo)+`,`+extra+`}`, true)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d %s, want 400", name, rec.Code, rec.Body.String())
		}
	}
	if list, _ := f.store.List(); len(list) != 0 {
		t.Fatalf("a refused request left sessions behind: %d", len(list))
	}
}

func TestFocusCreateCarryHappyPath(t *testing.T) {
	f := newWorktreeFixture(t)
	focusRemoteFixture(t, f)
	h := newFocusPipelineHandler(f.store, f.c, nil, zerolog.Nop())
	head := gitStdout(t, f.repo, "rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(f.repo, "a.txt"), []byte("a\nedited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	carry := gitStdout(t, f.repo, "stash", "create")
	status := gitRun(t, f.repo, "status", "--porcelain")
	stashes := gitRun(t, f.repo, "stash", "list")

	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines",
		`{"goal":"g","cwd":`+jsonString(f.repo)+`,"isolate":true,"worktree_base":"head","carry":"`+carry+`"}`, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	var out carryResponse
	decodeInto(t, rec, &out)
	if out.WorktreeBase.Commit != head || out.WorktreeBase.Carried != carry || out.WorktreeBase.Ref != "" || out.WorktreeBase.Fallback != "" {
		t.Fatalf("worktree_base = %+v, want HEAD %s carrying %s", out.WorktreeBase, head, carry)
	}
	sess, err := f.store.Get(out.SessionID)
	if err != nil || sess.Worktree == nil {
		t.Fatalf("session = %+v, err %v", sess, err)
	}
	if b, _ := os.ReadFile(filepath.Join(sess.Worktree.Path, "a.txt")); strings.ReplaceAll(string(b), "\r\n", "\n") != "a\nedited\n" {
		t.Fatalf("worktree a.txt = %q", b)
	}
	if gitRun(t, f.repo, "status", "--porcelain") != status || gitRun(t, f.repo, "stash", "list") != stashes {
		t.Fatal("the source checkout changed")
	}
}

func TestFocusCreateStaleCarryIs409AndLeavesNothing(t *testing.T) {
	f := newWorktreeFixture(t)
	h := newFocusPipelineHandler(f.store, f.c, nil, zerolog.Nop())
	if err := os.WriteFile(filepath.Join(f.repo, "a.txt"), []byte("a\nedited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	carry := gitStdout(t, f.repo, "stash", "create")
	gitRun(t, f.repo, "commit", "-q", "--allow-empty", "-m", "moves HEAD")

	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines",
		`{"goal":"g","cwd":`+jsonString(f.repo)+`,"isolate":true,"worktree_base":"head","carry":"`+carry+`"}`, true)
	if rec.Code != http.StatusConflict {
		t.Fatalf("create: %d %s, want 409", rec.Code, rec.Body.String())
	}
	if list, _ := f.store.List(); len(list) != 0 {
		t.Fatalf("sessions left behind: %d", len(list))
	}
	if out := gitRun(t, f.repo, "branch", "--list", "tars/session-*"); strings.TrimSpace(out) != "" {
		t.Fatalf("branch left behind: %s", out)
	}
	if out := gitRun(t, f.repo, "worktree", "list", "--porcelain"); strings.Count(out, "worktree ") != 1 {
		t.Fatalf("worktree left behind: %s", out)
	}
}

func TestNewSessionInFolderIgnoresCarryFields(t *testing.T) {
	f := newWorktreeFixture(t)
	h := withSessionCreateIn(http.NotFoundHandler(), f.c)
	sha := strings.Repeat("b", 40)
	rec := focusRequest(t, h, http.MethodPost, "/v1/admin/sessions",
		`{"cwd":`+jsonString(f.repo)+`,"isolate":true,"worktree_base":"head","carry":"`+sha+`","isolateCarry":"`+sha+`"}`, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
}

// gitStdout runs git and returns its trimmed stdout only: on Windows git also
// prints CRLF warnings on stderr, which must never end up in a sha.
func gitStdout(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

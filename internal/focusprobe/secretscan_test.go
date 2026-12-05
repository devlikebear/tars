package focusprobe

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/devlikebear/tars/internal/focuspipeline"
)

// fakeBearer is a line the fallback flags. Built at run time, so the
// repository's own secret scan does not flag this file.
func fakeBearer() string {
	return "Authorization: " + "Bear" + "er " + strings.Repeat("k3Yx", 8)
}

// fakeGitHubToken is a token-shaped value gitleaks' rules know, built at
// run time for the same reason.
func fakeGitHubToken() string {
	return "gh" + "p_" + "aB3dE5gH7jK9mN1pQ3rS5tU7vW9xY1zA2cD4"
}

func TestRedactHitsNamesAddedLines(t *testing.T) {
	diff := strings.Join([]string{
		"diff --git a/conf.txt b/conf.txt",
		"--- a/conf.txt",
		"+++ b/conf.txt",
		"@@ -3,0 +4,2 @@",
		"+name = demo",
		"+" + fakeBearer(),
		"diff --git a/gone.txt b/gone.txt",
		"--- a/gone.txt",
		"+++ /dev/null",
		"@@ -1 +0,0 @@",
		"-" + fakeBearer(),
	}, "\n")
	hits := redactHits(diff)
	if len(hits) != 1 || hits[0].File != "conf.txt" || hits[0].Line != 5 || hits[0].Rule != "redact" || hits[0].Fingerprint == "" {
		t.Fatalf("hits = %+v", hits)
	}
	if strings.Contains(hits[0].Fingerprint, "k3Yx") {
		t.Fatal("the fingerprint holds the value")
	}
	for header, want := range map[string]int{"@@ -1 +2 @@": 2, "@@ -1,3 +10,4 @@ func": 10, "@@ bad": 0} {
		if got := hunkStart(header); got != want {
			t.Errorf("hunkStart(%q) = %d", header, got)
		}
	}
}

// secretRepo is a clone whose task branch adds a line with a secret on
// top of the remote's main.
func secretRepo(t *testing.T, line string) (clone, base, head string) {
	t.Helper()
	_, clone = pushRepos(t)
	gitRun(t, clone, "fetch", "-q", "origin")
	base = head0(t, clone, "origin/main")
	writeRepoFile(t, clone, "config.txt", "name = demo\n"+line+"\n")
	gitRun(t, clone, "add", "-A")
	gitRun(t, clone, "commit", "-q", "-m", "config")
	return clone, base, head0(t, clone, "HEAD")
}

func head0(t *testing.T, dir, rev string) string {
	t.Helper()
	return strings.TrimSpace(gitRun(t, dir, "rev-parse", rev))
}

func TestScanOutgoingFallback(t *testing.T) {
	clone, base, head := secretRepo(t, fakeBearer())
	ctx := context.Background()
	hits, err := ScanOutgoing(ctx, clone, base, head, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].File != "config.txt" || hits[0].Line != 2 {
		t.Fatalf("hits = %+v", hits)
	}
	// The task branch's own earlier commit adds nothing secret.
	if hits, err := ScanOutgoing(ctx, clone, base, head0(t, clone, "HEAD~1"), ""); err != nil || len(hits) != 0 {
		t.Fatalf("clean range: %+v %v", hits, err)
	}
	if _, err := ScanOutgoing(ctx, clone, "--all", head, ""); err == nil {
		t.Fatal("an option as base was scanned")
	}
	if _, err := ScanOutgoing(ctx, t.TempDir(), base, head, ""); err == nil {
		t.Fatal("a folder that is no repository scanned clean")
	}
}

func TestScanOutgoingGitleaks(t *testing.T) {
	bin := FindGitleaks()
	if bin == "" {
		t.Skip("gitleaks is not installed")
	}
	clone, base, head := secretRepo(t, "token = \""+fakeGitHubToken()+"\"")
	hits, err := ScanOutgoing(context.Background(), clone, base, head, bin)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) == 0 || hits[0].File != "config.txt" || hits[0].Line != 2 || hits[0].Rule == "" {
		t.Fatalf("hits = %+v", hits)
	}
	if _, err := ScanOutgoing(context.Background(), clone, base, head, filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("a missing gitleaks scanned clean")
	}
}

func TestFindGitleaksHonorsTheEnvironment(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("executable bits are not how Windows marks a program")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "gitleaks")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv(GitleaksEnv, bin)
	if got := FindGitleaks(); got != bin {
		t.Fatalf("got %q", got)
	}
	t.Setenv(GitleaksEnv, filepath.Join(dir, "missing"))
	if got := FindGitleaks(); got != "" {
		t.Fatalf("a wrong path was replaced by a guess: %q", got)
	}
}

func TestPrePushSecrets(t *testing.T) {
	clone, base, head := secretRepo(t, fakeBearer())
	ctx := context.Background()
	old := head0(t, clone, "origin/feat/x")
	refs := []PushRef{
		{"refs/heads/feat/x", head, "refs/heads/feat/x", old},
		{"refs/heads/feat/x", head, "refs/heads/feat/new", zero},
		{"(delete)", zero, "refs/heads/old", old},
		{"refs/heads/feat/x", head, "refs/heads/skipped", old},
	}
	got := PrePushSecrets(ctx, clone, "origin", refs, map[string]bool{"refs/heads/skipped": true}, nil, "")
	if len(got) != 2 || got[0].Ref != "refs/heads/feat/x" || got[1].Ref != "refs/heads/feat/new" || got[0].Kind != focuspipeline.PushSecret || len(got[0].Hits) != 1 {
		t.Fatalf("refusals = %+v", got)
	}
	// A new branch is measured from where it leaves main.
	if b := OutgoingBase(ctx, clone, "origin", refs[1]); b != base {
		t.Fatalf("base of a new branch = %s, want %s", b, base)
	}
	// Allowed by the person: nothing refused.
	allowed := []string{got[0].Hits[0].Fingerprint}
	if again := PrePushSecrets(ctx, clone, "origin", refs[:1], nil, allowed, ""); len(again) != 0 {
		t.Fatalf("allowed: %+v", again)
	}
	// A scan that cannot run refuses with no hits.
	if refused := PrePushSecrets(ctx, clone, "origin", []PushRef{{"refs/heads/x", strings.Repeat("e", 40), "refs/heads/x", old}}, nil, nil, ""); len(refused) != 1 || len(refused[0].Hits) != 0 {
		t.Fatalf("unscanned: %+v", refused)
	}
	if b := OutgoingBase(ctx, clone, "-evil", refs[1]); b != "" {
		t.Fatalf("an option-like remote: %q", b)
	}
	if b := GateBase(ctx, clone); b != base {
		t.Fatalf("gate base = %s, want %s", b, base)
	}
}

func TestSecretsOKRoundTrip(t *testing.T) {
	marks := filepath.Join(t.TempDir(), "s")
	if err := WriteSecretsOK(marks, []string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	if got := ReadSecretsOK(marks); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("got %v", got)
	}
	if ReadSecretsOK("") != nil || ReadSecretsOK(filepath.Join(marks, "missing")) != nil || WriteSecretsOK("", nil) != nil {
		t.Fatal("empty marks")
	}
	if err := os.WriteFile(filepath.Join(marks, secretsOKFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if ReadSecretsOK(marks) != nil {
		t.Fatal("an unreadable file allowed something")
	}
}

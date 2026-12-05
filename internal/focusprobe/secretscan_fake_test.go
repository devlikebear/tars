//go:build !windows

package focusprobe

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/devlikebear/tars/internal/focuspipeline"
)

// fakeGitleaks is a stand-in gitleaks that prints body and exits with code.
func fakeGitleaks(t *testing.T, body string, code int) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "gitleaks")
	script := "#!/bin/sh\ncat <<'JSON'\n" + body + "\nJSON\nexit " + string(rune('0'+code)) + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return bin
}

// gitleaks' report is read for file, line and rule only, and the same
// secret in several commits of the range is one hit.
func TestScanOutgoingReadsTheGitleaksReport(t *testing.T) {
	clone, base, head := secretRepo(t, "name = other")
	ctx := context.Background()
	report := `[{"RuleID":"github-pat","File":"config.txt","StartLine":2,"Commit":"a","Secret":"REDACTED"},
{"RuleID":"github-pat","File":"config.txt","StartLine":2,"Commit":"b","Secret":"REDACTED"},
{"RuleID":"generic","File":"other.txt","StartLine":7,"Commit":"b"}]`
	hits, err := ScanOutgoing(ctx, clone, base, head, fakeGitleaks(t, report, 0))
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 2 || hits[0].File != "config.txt" || hits[0].Line != 2 || hits[0].Rule != "github-pat" || hits[1].File != "other.txt" {
		t.Fatalf("hits = %+v", hits)
	}
	if hits, err := ScanOutgoing(ctx, clone, base, head, fakeGitleaks(t, "", 0)); err != nil || len(hits) != 0 {
		t.Fatalf("an empty report: %+v %v", hits, err)
	}
	if _, err := ScanOutgoing(ctx, clone, base, head, fakeGitleaks(t, "not json", 0)); err == nil {
		t.Fatal("an unreadable report scanned clean")
	}
	if _, err := ScanOutgoing(ctx, clone, base, "HEAD", fakeGitleaks(t, "[]", 1)); err == nil {
		t.Fatal("a gitleaks that failed scanned clean")
	}
}

// A push whose gitleaks fails is scanned by the fallback instead.
func TestPrePushSecretsFallsBackWhenGitleaksFails(t *testing.T) {
	clone, base, head := secretRepo(t, fakeBearer())
	ref := PushRef{LocalRef: "refs/heads/feat/x", LocalSHA: head, RemoteRef: "refs/heads/feat/x", RemoteSHA: base}
	out := PrePushSecrets(context.Background(), clone, "origin", []PushRef{ref}, nil, nil, fakeGitleaks(t, "[]", 1))
	if len(out) != 1 || out[0].Kind != focuspipeline.PushSecret || len(out[0].Hits) != 1 {
		t.Fatalf("refusals = %+v", out)
	}
}

// Without the environment variable gitleaks is looked up on PATH.
func TestFindGitleaksOnPath(t *testing.T) {
	bin := fakeGitleaks(t, "[]", 0)
	t.Setenv(GitleaksEnv, "")
	t.Setenv("PATH", filepath.Dir(bin))
	if got := FindGitleaks(); got != bin {
		t.Fatalf("got %q", got)
	}
}

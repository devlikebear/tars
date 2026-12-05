package focusprobe

import (
	"fmt"
	"strings"
	"testing"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/secrets"
)

func TestActionsRun(t *testing.T) {
	tests := []struct {
		url, run, job string
		ok            bool
	}{
		{"https://github.com/o/r/actions/runs/99812/job/4455", "99812", "4455", true},
		{"https://github.com/o/r/actions/runs/99812", "99812", "", true},
		{"https://ghe.example.test/o/r/actions/runs/7/jobs/8?pr=1", "7", "8", true},
		{"https://sonarcloud.io/dashboard?id=x", "", "", false},
		{"", "", "", false},
	}
	for _, tt := range tests {
		run, job, ok := ActionsRun(tt.url)
		if run != tt.run || job != tt.job || ok != tt.ok {
			t.Errorf("ActionsRun(%q) = %q %q %v", tt.url, run, job, ok)
		}
	}
}

const ghFailedLog = "\ufefftest\tRun make test\t2026-12-05T01:02:03.1234567Z ##[group]Run make test\n" +
	"test\tRun make test\t2026-12-05T01:02:03.1234567Z ok  \tgithub.com/x/y/a\t0.2s\n" +
	"test\tRun make test\t2026-12-05T01:02:04.1234567Z \x1b[31m--- FAIL: TestBaseHeadCarry (0.41s)\x1b[0m\n" +
	"test\tRun make test\t2026-12-05T01:02:04.1234567Z     worktree_test.go:212: fatal: unknown revision\n" +
	"test\tRun make test\t2026-12-05T01:02:05.1234567Z --- FAIL: TestWorktreeFromStash (0.38s)\n" +
	"test\tRun make test\t2026-12-05T01:02:05.1234567Z --- FAIL: TestBaseHeadCarry (0.41s)\n" +
	"test\tRun make test\t2026-12-05T01:02:06.1234567Z FAIL\tgithub.com/x/y/sessionworktree\t3.2s\n" +
	"test\tRun make test\t2026-12-05T01:02:07.1234567Z ##[error]Process completed with exit code 1.\n"

func TestParseCheckLog(t *testing.T) {
	got := ParseCheckLog(ghFailedLog)
	if got.Unavailable != "" || got.Pending {
		t.Fatalf("log = %+v", got)
	}
	if fmt.Sprint(got.FailedTests) != "[TestBaseHeadCarry TestWorktreeFromStash]" {
		t.Fatalf("failed tests = %v", got.FailedTests)
	}
	for _, want := range []string{"--- FAIL: TestBaseHeadCarry (0.41s)\n    worktree_test.go:212: fatal: unknown revision", "Process completed with exit code 1."} {
		if !strings.Contains(got.Excerpt, want) {
			t.Fatalf("excerpt lacks %q:\n%s", want, got.Excerpt)
		}
	}
	for _, not := range []string{"2026-12-05T", "\x1b", "##[", "Run make test", "\ufeff"} {
		if strings.Contains(got.Excerpt, not) {
			t.Fatalf("excerpt keeps %q:\n%s", not, got.Excerpt)
		}
	}
	if got := ParseCheckLog(" \n\n"); got.Unavailable != focuspipeline.CheckLogEmpty {
		t.Fatalf("empty log = %+v", got)
	}
}

func TestParseCheckLogBounds(t *testing.T) {
	// No failure line: the tail, within the line and byte limits.
	var b strings.Builder
	for i := range 500 {
		fmt.Fprintf(&b, "step\tname\t2026-12-05T01:02:03Z line %d %s\n", i, strings.Repeat("x", 150))
	}
	got := ParseCheckLog(b.String())
	if n := strings.Count(got.Excerpt, "\n") + 1; n > focuspipeline.CheckLogMaxLines || len(got.Excerpt) > focuspipeline.CheckLogMaxBytes {
		t.Fatalf("tail: %d lines, %d bytes", n, len(got.Excerpt))
	}
	if !strings.Contains(got.Excerpt, "line 499 ") || strings.Contains(got.Excerpt, "line 0 ") {
		t.Fatal("the tail is not the end of the log")
	}
	// Many failures: the first ones, bounded, and at most ten names.
	b.Reset()
	for i := range 60 {
		fmt.Fprintf(&b, "--- FAIL: Test%d (0.1s)\n    f_test.go:%d: %s\n", i, i, strings.Repeat("y", 90))
	}
	got = ParseCheckLog(b.String())
	if len(got.FailedTests) != focuspipeline.CheckLogMaxTests || got.FailedTests[0] != "Test0" {
		t.Fatalf("failed tests = %v", got.FailedTests)
	}
	if n := strings.Count(got.Excerpt, "\n") + 1; n > focuspipeline.CheckLogMaxLines || len(got.Excerpt) > focuspipeline.CheckLogMaxBytes {
		t.Fatalf("failures: %d lines, %d bytes", n, len(got.Excerpt))
	}
	if !strings.HasPrefix(got.Excerpt, "--- FAIL: Test0 ") {
		t.Fatalf("excerpt starts %q", got.Excerpt[:40])
	}
}

func TestParseCheckLogNamesOtherRunners(t *testing.T) {
	log := "FAILED tests/test_api.py::test_login - AssertionError\n" +
		"not ok 3 - parses the header\n" +
		"  ✘  12 [chromium] › e2e/focus.spec.ts:40:1 › opens the board (3.1s)\n"
	got := ParseCheckLog(log).FailedTests
	want := "[tests/test_api.py::test_login parses the header [chromium] › e2e/focus.spec.ts:40:1 › opens the board]"
	if fmt.Sprint(got) != want {
		t.Fatalf("failed tests = %v", got)
	}
}

func TestParseCheckLogRedacts(t *testing.T) {
	secrets.ResetForTests()
	t.Cleanup(secrets.ResetForTests)
	secrets.RegisterForced("deploy", "s3cr3t-value-for-the-test")
	got := ParseCheckLog("--- FAIL: TestX (0s)\n    token was s3cr3t-value-for-the-test\n")
	if strings.Contains(got.Excerpt, "s3cr3t-value-for-the-test") {
		t.Fatalf("excerpt keeps the secret:\n%s", got.Excerpt)
	}
}

func TestTailBuffer(t *testing.T) {
	b := &tailBuffer{limit: 5}
	for _, s := range []string{"abc", "defg", "h"} {
		if n, err := b.Write([]byte(s)); n != len(s) || err != nil {
			t.Fatalf("write = %d %v", n, err)
		}
	}
	if b.String() != "defgh" {
		t.Fatalf("tail = %q", b.String())
	}
}

func TestCheckLogWithoutARunOrGH(t *testing.T) {
	if got := runCheckLog(t.Context(), t.TempDir(), "gh", "https://ci.example.test/build/1"); got.Unavailable != focuspipeline.CheckLogNotActions {
		t.Fatalf("not actions = %+v", got)
	}
	if got := runCheckLog(t.Context(), t.TempDir(), "no-such-gh-binary", "https://x.test/o/r/actions/runs/1"); got.Unavailable != focuspipeline.CheckLogFailed {
		t.Fatalf("no gh = %+v", got)
	}
}

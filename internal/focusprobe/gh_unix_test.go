//go:build !windows

package focusprobe

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
)

// stubGH writes a POSIX shell script standing in for gh and returns its path.
func stubGH(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestFocusGHProbeStub(t *testing.T) {
	fixture := filepath.Join(t.TempDir(), "view.json")
	if err := os.WriteFile(fixture, []byte(ghViewFixture), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		script  string
		want    string
		errPart string
	}{
		{"found", `[ "$1 $2 $3 $4" = "pr view 42 --json" ] || exit 9
[ "$GH_PROMPT_DISABLED" = "1" ] || exit 8
pwd > "$(dirname "$0")/cwd"
cat "` + fixture + `"`, focuspipeline.ProbeFound, ""},
		{"no PR on the branch", `echo 'no pull requests found for branch "x"' >&2; exit 1`, focuspipeline.ProbeNone, ""},
		{"not logged in", `echo 'To get started with GitHub CLI, please run:  gh auth login' >&2; exit 4`, focuspipeline.ProbeUnavailable, "gh auth login"},
		{"malformed output", `echo '{nope'`, focuspipeline.ProbeUnavailable, "json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bin := stubGH(t, tt.script)
			dir := t.TempDir()
			got := runFocusGH(t.Context(), dir, bin, 42)
			if got.Status != tt.want || !strings.Contains(got.Error, tt.errPart) {
				t.Fatalf("probe = %+v", got)
			}
			if tt.want == focuspipeline.ProbeFound {
				cwd, _ := os.ReadFile(filepath.Join(filepath.Dir(bin), "cwd"))
				resolved, _ := filepath.EvalSymlinks(dir)
				if got := strings.TrimSpace(string(cwd)); got != dir && got != resolved {
					t.Fatalf("ran in %q, want %q", got, dir)
				}
			}
		})
	}
}

func TestFocusGHProbeTimeout(t *testing.T) {
	old := focusGHTimeout
	focusGHTimeout = 200 * time.Millisecond
	t.Cleanup(func() { focusGHTimeout = old })
	bin := stubGH(t, "sleep 5 & wait")
	start := time.Now()
	got := runFocusGH(t.Context(), t.TempDir(), bin, 0)
	if got.Status != focuspipeline.ProbeUnavailable || !strings.Contains(got.Error, "timed out") {
		t.Fatalf("probe = %+v", got)
	}
	if elapsed := time.Since(start); elapsed > 4*time.Second {
		t.Fatalf("probe took %v: the process group was not killed", elapsed)
	}
}

func TestFocusGHProbeByBranchHasNoNumber(t *testing.T) {
	bin := stubGH(t, `[ "$1 $2 $3" = "pr view --json" ] || { echo "args: $*" >&2; exit 9; }
echo '{"number":5,"state":"OPEN"}'`)
	if got := runFocusGH(t.Context(), t.TempDir(), bin, 0); got.Status != focuspipeline.ProbeFound || got.Number != 5 {
		t.Fatalf("probe = %+v", got)
	}
}

func TestFailedCheckLogStub(t *testing.T) {
	old := focusGHTimeout
	t.Cleanup(func() { focusGHTimeout = old })
	tests := []struct {
		name, url, script string
		check             func(focuspipeline.CheckLog) bool
	}{
		{"a job's log", "https://x.test/o/r/actions/runs/11/job/22", `[ "$*" = "run view --job 22 --log-failed" ] || exit 9
[ "$GH_PROMPT_DISABLED" = "1" ] || exit 8
printf 'test\tstep\t2026-12-05T01:02:03Z --- FAIL: TestA (0s)\n'`,
			func(l focuspipeline.CheckLog) bool { return len(l.FailedTests) == 1 && l.FailedTests[0] == "TestA" }},
		{"a run's log", "https://x.test/o/r/actions/runs/11", `[ "$*" = "run view 11 --log-failed" ] || exit 9
echo 'FAIL pkg'`,
			func(l focuspipeline.CheckLog) bool { return l.Excerpt == "FAIL pkg" }},
		{"still running", "https://x.test/o/r/actions/runs/11", `echo 'run 11 is still in progress; logs will be available when it is complete' >&2; exit 1`,
			func(l focuspipeline.CheckLog) bool { return l.Pending && l.Unavailable == "" }},
		{"gh fails", "https://x.test/o/r/actions/runs/11", `echo 'HTTP 404' >&2; exit 1`,
			func(l focuspipeline.CheckLog) bool { return l.Unavailable == focuspipeline.CheckLogFailed }},
		{"no output", "https://x.test/o/r/actions/runs/11", `exit 0`,
			func(l focuspipeline.CheckLog) bool { return l.Unavailable == focuspipeline.CheckLogEmpty }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := runCheckLog(t.Context(), t.TempDir(), stubGH(t, tt.script), tt.url); !tt.check(got) {
				t.Fatalf("log = %+v", got)
			}
		})
	}
	t.Run("timeout", func(t *testing.T) {
		focusGHTimeout = 200 * time.Millisecond
		got := runCheckLog(t.Context(), t.TempDir(), stubGH(t, `sleep 5`), "https://x.test/o/r/actions/runs/11")
		if got.Unavailable != focuspipeline.CheckLogTimeout {
			t.Fatalf("log = %+v", got)
		}
	})
}

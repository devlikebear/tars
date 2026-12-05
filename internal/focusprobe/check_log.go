package focusprobe

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/secrets"
)

// A failing check's job log (focus-first-autonomy.md §4, A10): one
// read-only `gh run view --log-failed` in the session's folder, bounded in
// time (focusGHTimeout) and size, redacted, and cut down to the failing
// test names and the lines around the failures. Everything that goes wrong
// is a reason on the result, never an error: the fix turn then gets the
// check's name and link as before.

// checkLogReadBytes is how much of gh's output is kept: its end. A failed
// job's log can be megabytes, and the failure is at the end of its step.
const checkLogReadBytes = 64 << 10

// CheckLogReader reads the failing job's log of the check whose details
// link is url, in dir.
type CheckLogReader func(ctx context.Context, dir, url string) focuspipeline.CheckLog

// FailedCheckLog is the server's reader: gh from the person's PATH, or the
// binary TARS_FOCUS_GH_PATH names.
func FailedCheckLog(ctx context.Context, dir, url string) focuspipeline.CheckLog {
	return runCheckLog(ctx, dir, focusGHBinary(), url)
}

// actionsRunURL matches a GitHub Actions run link, with its job when the
// link names one: …/actions/runs/<run>[/job/<job>].
var actionsRunURL = regexp.MustCompile(`/actions/runs/(\d+)(?:/jobs?/(\d+))?`)

// ActionsRun reads the run and job ids from a check's details link. ok is
// false for a link that names no Actions run (another service's status).
func ActionsRun(url string) (run, job string, ok bool) {
	m := actionsRunURL.FindStringSubmatch(url)
	if m == nil {
		return "", "", false
	}
	return m[1], m[2], true
}

func runCheckLog(ctx context.Context, dir, bin, url string) focuspipeline.CheckLog {
	run, job, ok := ActionsRun(url)
	if !ok {
		return focuspipeline.CheckLog{Unavailable: focuspipeline.CheckLogNotActions}
	}
	path, err := exec.LookPath(bin)
	if err != nil || strings.TrimSpace(dir) == "" {
		return focuspipeline.CheckLog{Unavailable: focuspipeline.CheckLogFailed}
	}
	ctx, cancel := context.WithTimeout(ctx, focusGHTimeout)
	defer cancel()
	args := []string{"run", "view", run, "--log-failed"}
	if job != "" {
		// The job's own log: a run's holds every failed job of the workflow.
		args = []string{"run", "view", "--job", job, "--log-failed"}
	}
	cmd := exec.CommandContext(ctx, path, args...) // NOSONAR: gh is the person's own toolchain; the arguments are fixed words and digits read from a link.
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "GIT_TERMINAL_PROMPT=0", "NO_COLOR=1")
	cmd.WaitDelay = KillGrace
	KillProcessGroupOnCancel(cmd, KillGrace)
	stdout := &tailBuffer{limit: checkLogReadBytes}
	var stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = stdout, &stderr
	err = cmd.Run()
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return focuspipeline.CheckLog{Unavailable: focuspipeline.CheckLogTimeout}
	case ctx.Err() != nil:
		return focuspipeline.CheckLog{Unavailable: focuspipeline.CheckLogFailed}
	case err != nil:
		if strings.Contains(strings.ToLower(stderr.String()), "still in progress") {
			return focuspipeline.CheckLog{Pending: true}
		}
		return focuspipeline.CheckLog{Unavailable: focuspipeline.CheckLogFailed}
	}
	return ParseCheckLog(stdout.String())
}

// tailBuffer keeps the last limit bytes written to it.
type tailBuffer struct {
	limit int
	buf   []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)
	if over := len(t.buf) - t.limit; over > 0 {
		t.buf = append(t.buf[:0], t.buf[over:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string { return string(t.buf) }

var (
	// checkLogStamp is the timestamp gh prints before every log line.
	checkLogStamp = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T[\d:.]+Z ?`)
	checkLogANSI  = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]")
	// checkLogTests match the lines test runners print for one failing
	// test; group 1 is its name. Go, pytest, node:test, Playwright/vitest.
	checkLogTests = []*regexp.Regexp{
		regexp.MustCompile(`--- FAIL: (\S+)`),
		regexp.MustCompile(`^FAILED (\S+)`),
		regexp.MustCompile(`^not ok \d+ -? ?(.+)$`),
		regexp.MustCompile(`^\s*(?:✘|✕|×)\s+(?:\d+\s+)?(.+?)(?:\s+\(\d[\d.]*m?s\))?$`),
	}
)

// ParseCheckLog turns `gh run view --log-failed` output into what a card
// carries: gh's job, step and timestamp columns and colour codes removed,
// secrets redacted, the failing tests named, and the lines around the
// failure lines (the tail when there are none) within CheckLogMaxLines and
// CheckLogMaxBytes.
func ParseCheckLog(raw string) focuspipeline.CheckLog {
	var lines []string
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		// "<job>\t<step>\t<timestamp> <text>"
		if parts := strings.SplitN(line, "\t", 3); len(parts) == 3 {
			line = parts[2]
		}
		line = strings.TrimPrefix(line, "\xef\xbb\xbf")
		line = checkLogStamp.ReplaceAllString(line, "")
		line = checkLogANSI.ReplaceAllString(line, "")
		line = strings.TrimRight(line, " \t\r")
		if strings.HasPrefix(line, "##[group]") || strings.HasPrefix(line, "##[endgroup]") {
			continue
		}
		lines = append(lines, strings.TrimPrefix(line, "##[error]"))
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return focuspipeline.CheckLog{Unavailable: focuspipeline.CheckLogEmpty}
	}
	lines = strings.Split(secrets.RedactText(strings.Join(lines, "\n")), "\n")
	return focuspipeline.CheckLog{
		Excerpt:     checkLogExcerpt(lines),
		FailedTests: failedTests(lines),
	}
}

func failedTests(lines []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range lines {
		for _, re := range checkLogTests {
			m := re.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			name := strings.TrimSpace(m[1])
			if r := []rune(name); len(r) > 120 {
				name = string(r[:120]) + "…"
			}
			if name != "" && !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
			break
		}
		if len(out) == focuspipeline.CheckLogMaxTests {
			break
		}
	}
	return out
}

// checkLogExcerpt keeps the lines around each failure line, from the first
// one on, or the tail of a log that has none.
func checkLogExcerpt(lines []string) string {
	keep := make([]bool, len(lines))
	found := false
	for i, line := range lines {
		if !focusFailureMarker.MatchString(line) {
			continue
		}
		found = true
		for j := max(0, i-focusExcerptBefore); j <= min(len(lines)-1, i+focusExcerptAfter); j++ {
			keep[j] = true
		}
	}
	var picked []string
	if !found {
		picked = lines[max(0, len(lines)-focuspipeline.CheckLogMaxLines):]
		// The tail's end matters most: drop from the front to fit.
		for len(picked) > 1 && len(strings.Join(picked, "\n")) > focuspipeline.CheckLogMaxBytes {
			picked = picked[1:]
		}
		return tailBytes(strings.Join(picked, "\n"), focuspipeline.CheckLogMaxBytes)
	}
	size, gap := 0, false
	for i, line := range lines {
		if !keep[i] {
			gap = true
			continue
		}
		if gap && len(picked) > 0 {
			line = "…\n" + line
		}
		gap = false
		if len(picked) == focuspipeline.CheckLogMaxLines || size+len(line)+1 > focuspipeline.CheckLogMaxBytes {
			break
		}
		picked = append(picked, line)
		size += len(line) + 1
	}
	return strings.Join(picked, "\n")
}

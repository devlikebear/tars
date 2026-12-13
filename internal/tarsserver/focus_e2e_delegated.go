package tarsserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/devlikebear/tars/internal/aside"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/pkg/llm"
)

// Delegated end-to-end checks (focuspipeline/e2e_delegated.go, ADR §5
// phase 5a): a pipeline with an E2EChecker sends its @Browser goals to a
// checker in turn —
//
//  1. Aside: `aside exec --incognito --json --permission guard --timeout`,
//     a private window on a local address (aside.Client.VerifyDelegated);
//     without --incognito when the pipeline opted in to the regular
//     window (focus_e2e_window.go);
//  2. Claude Code with Chrome (`claude -p --chrome`), when Aside is not
//     installed or gave no verdict. It uses the developer's own signed-in
//     Chrome, and the origin limit is only the prompt's, so it is second.
//
// Each checker gets two retries of a run with no verdict (after 20s and
// 60s). A verdict from either is the result; no verdict from any — none
// installed included — is Incomplete, never a pass: the review stops on it
// (C6 in goal mode with critical stops).
//
// A goal that is not @Browser on such a pipeline still goes to
// computer_use (next): the native-app checker is not built yet.

// delegatedCheckTimeout bounds one checker run.
const delegatedCheckTimeout = 10 * time.Minute

// delegatedCheckExcerptRunes bounds what a delegated result carries.
const delegatedCheckExcerptRunes = 6000

// delegatedCheckFunc runs one check on one checker. aside.ErrNotFound
// means the checker is not installed; any other error is a run with no
// verdict.
type delegatedCheckFunc func(ctx context.Context, check aside.Check) (aside.CheckResult, error)

type delegatedChecker struct {
	name  string
	check delegatedCheckFunc
}

// withDelegatedE2E builds the driver's runner for pipelines with delegated
// checks: @Browser goals go to the checkers in order, other goals to next.
func withDelegatedE2E(checkers []delegatedChecker, next focusE2ERunner) focusE2ERunner {
	return func(ctx context.Context, sessionID, goal string) (focuspipeline.VerificationResult, error) {
		app, text := splitE2EGoal(goal)
		if !strings.EqualFold(app, browserE2EApp) {
			return next(ctx, sessionID, goal)
		}
		r := runDelegatedE2E(ctx, checkers, goal, text)
		if regularE2EWindow(ctx) && r.Checker == checkerAside {
			r.Window = focuspipeline.E2EWindowRegular
		}
		return r, nil
	}
}

func runDelegatedE2E(ctx context.Context, checkers []delegatedChecker, goal, text string) focuspipeline.VerificationResult {
	startURL, rest, _ := strings.Cut(strings.TrimSpace(text), " ")
	rest = strings.TrimSpace(rest)
	if _, err := aside.LocalStartURL(startURL); err != nil || rest == "" {
		return focuspipeline.VerificationResult{Command: goal, ExitCode: -1, E2E: true, Reason: "the goal is not run: " + browserE2EPlanExcerpt}
	}
	check := aside.Check{StartURL: startURL, Goal: rest}
	last := focuspipeline.VerificationResult{
		Command: goal, ExitCode: -1, E2E: true, Incomplete: true,
		Reason: "no end-to-end checker is installed (Aside's CLI or Claude Code)",
	}
	// Aside's "no incognito window" refusal is what the developer can fix:
	// it stays in the reason even when a later checker gives no verdict too.
	noIncognito := false
	for _, c := range checkers {
		res, err := checkWithRetries(ctx, c.check, check)
		if errors.Is(err, aside.ErrNotFound) {
			continue
		}
		if ctx.Err() != nil {
			last.Checker, last.Reason = c.name, "the check was cancelled"
			return last
		}
		if err != nil {
			res = aside.CheckResult{Incomplete: true, Reason: "the checker could not run: " + firstLineOf(err.Error()), Steps: res.Steps}
		}
		if !res.Incomplete {
			return delegatedResult(goal, c.name, res)
		}
		last.Checker = c.name
		last.Excerpt = delegatedExcerpt(res)
		if res.Code == aside.NoIncognitoWindowCode {
			// Refused once and not retried: it cannot change until a
			// person opens a window.
			noIncognito = true
			last.Reason = res.Reason
			continue
		}
		last.Reason = fmt.Sprintf("%s, %d times", res.Reason, 1+len(browserE2ERetryWaits))
		if noIncognito {
			last.Reason += "; " + aside.NoIncognitoWindowReason
		}
	}
	return last
}

// checkWithRetries runs a check, and again after each wait while it ends
// with no verdict — except Aside's "no incognito window" refusal, which a
// retry cannot change.
func checkWithRetries(ctx context.Context, run delegatedCheckFunc, check aside.Check) (aside.CheckResult, error) {
	res, err := delegatedOnce(ctx, run, check)
	for _, wait := range browserE2ERetryWaits {
		if errors.Is(err, aside.ErrNotFound) || (err == nil && (!res.Incomplete || res.Code == aside.NoIncognitoWindowCode)) {
			break
		}
		select {
		case <-ctx.Done():
			return res, ctx.Err()
		case <-time.After(wait):
		}
		res, err = delegatedOnce(ctx, run, check)
	}
	return res, err
}

func delegatedOnce(ctx context.Context, run delegatedCheckFunc, check aside.Check) (aside.CheckResult, error) {
	// A little longer than the checker's own time-out, so Aside stops by
	// itself and says so.
	runCtx, cancel := context.WithTimeout(ctx, delegatedCheckTimeout+30*time.Second)
	defer cancel()
	return run(runCtx, check)
}

func delegatedResult(goal, checker string, res aside.CheckResult) focuspipeline.VerificationResult {
	r := focuspipeline.VerificationResult{Command: goal, E2E: true, Checker: checker, Passed: res.Passed, Excerpt: delegatedExcerpt(res)}
	if !res.Passed {
		r.ExitCode, r.Reason = -1, res.Reason
	}
	return r
}

// delegatedExcerpt is a run's steps, then its answer last: the end is what
// every later reader keeps when it is cut.
func delegatedExcerpt(res aside.CheckResult) string {
	var parts []string
	if s := strings.TrimSpace(res.Steps); s != "" {
		parts = append(parts, "Steps:\n"+s)
	}
	if a := strings.TrimSpace(res.Transcript); a != "" {
		parts = append(parts, "Answer:\n"+a)
	}
	out := []rune(strings.Join(parts, "\n\n"))
	if len(out) > delegatedCheckExcerptRunes {
		out = append([]rune("…"), out[len(out)-delegatedCheckExcerptRunes:]...)
	}
	return string(out)
}

func firstLineOf(s string) string {
	return strings.TrimSpace(strings.SplitN(strings.TrimSpace(s), "\n", 2)[0])
}

// asideDelegatedCheck is the Aside checker: an incognito window unless the
// pipeline opted in to the regular one (focus_e2e_window.go).
func asideDelegatedCheck(client aside.Client) delegatedCheckFunc {
	return asideDelegatedCheckWith(client.VerifyDelegated)
}

// asideVerifyFunc is aside.Client.VerifyDelegated, swapped in tests.
type asideVerifyFunc func(ctx context.Context, check aside.Check, timeout time.Duration, opts aside.VerifyOptions) (aside.CheckResult, error)

func asideDelegatedCheckWith(verify asideVerifyFunc) delegatedCheckFunc {
	return func(ctx context.Context, check aside.Check) (aside.CheckResult, error) {
		regular := regularE2EWindow(ctx)
		res, err := verify(ctx, check, delegatedCheckTimeout, aside.VerifyOptions{Incognito: !regular})
		if regular && !errors.Is(err, aside.ErrNotFound) {
			noteRegularWindowRun(ctx, check, res, err)
		}
		return res, err
	}
}

// claudeChromeTurn runs one Claude Code turn with Chrome on, in dir.
type claudeChromeTurn func(ctx context.Context, dir, prompt string) (llm.ChatResponse, error)

// runClaudeChromeTurn is the real turn: `claude -p --chrome` with no
// built-in tools (no shell, no file edits), only TARS's MCP servers (none),
// the CLI's own default model, nothing saved.
func runClaudeChromeTurn(ctx context.Context, dir, prompt string) (llm.ChatResponse, error) {
	client, err := llm.NewClaudeCodeCLIClient(dir, "")
	if err != nil {
		return llm.ChatResponse{}, fmt.Errorf("%w: %s", aside.ErrNotFound, err.Error())
	}
	return client.Chat(ctx, []llm.ChatMessage{{Role: "user", Content: prompt}}, llm.ChatOptions{
		ClaudeCodePermissionMode: "auto",
		ClaudeCodeHarness: &llm.ClaudeCodeHarnessOptions{
			EnableChrome: true,
			StrictMCP:    true,
			Tools:        []string{},
			MaxTurns:     80,
		},
	})
}

// claudeChromeDelegatedCheck is the Claude Code checker. It runs in an
// empty folder of its own, so no project's settings or files are near it.
// A run that used no tool never looked at the page: whatever it answered,
// that is no verdict. A run that used tools but never loaded the start
// URL's origin (only listed tabs or browsers, say, because the extension
// was not connected) did not look either: anything but PASS from it is no
// verdict. A PASS is never changed here.
func claudeChromeDelegatedCheck(turn claudeChromeTurn) delegatedCheckFunc {
	return func(ctx context.Context, check aside.Check) (aside.CheckResult, error) {
		u, err := aside.LocalStartURL(check.StartURL)
		if err != nil {
			return aside.CheckResult{}, err
		}
		dir, err := os.MkdirTemp("", "tars-check-")
		if err != nil {
			return aside.CheckResult{}, err
		}
		defer func() { _ = os.RemoveAll(dir) }()
		resp, err := turn(ctx, dir, aside.CheckPrompt(check, u.Scheme+"://"+u.Host))
		if errors.Is(err, aside.ErrNotFound) {
			return aside.CheckResult{}, err
		}
		steps := claudeChromeSteps(resp.ProviderExecutedTools)
		if err != nil {
			return aside.CheckResult{Incomplete: true, Reason: "the checker ended without a verdict: " + firstLineOf(err.Error()), Steps: steps}, nil
		}
		res := aside.ParseVerdict(resp.Message.Content)
		res.Steps = steps
		if len(resp.ProviderExecutedTools) == 0 {
			return aside.CheckResult{Incomplete: true, Reason: "the checker used no browser tool", Transcript: res.Transcript}, nil
		}
		if !res.Passed && !res.Incomplete && !claudeChromeReachedPage(resp.ProviderExecutedTools, u) {
			return aside.CheckResult{Incomplete: true, Reason: "the checker never opened the page", Transcript: res.Transcript, Steps: steps}, nil
		}
		return res, nil
	}
}

// claudeChromeToolPrefix is how Claude Code names Claude in Chrome's tools.
const claudeChromeToolPrefix = "mcp__claude-in-chrome__"

// claudeChromeOpensPage names the Claude-in-Chrome tools that load a page
// at a URL given in their "url" argument. It is the one list the page-reach
// rule reads: tab and browser listing (tabs_context_mcp,
// list_connected_browsers, …) never opens the app, and reading or acting
// on a tab (read_page, computer, find, …) only looks at the app once one of
// these has loaded it.
var claudeChromeOpensPage = []string{"navigate"}

// claudeChromeReachedPage reports whether a run loaded the start URL's
// origin: a page-opening tool whose url is on that origin (a loopback name
// for a loopback host counts, with the same port) or is a path on it. A
// run that did not reach it never looked at the app, so a FAIL from it — or
// no verdict — says nothing about the app.
func claudeChromeReachedPage(tools []llm.ToolCall, start *url.URL) bool {
	for _, t := range tools {
		name, ok := strings.CutPrefix(t.Name, claudeChromeToolPrefix)
		if !ok || !slices.Contains(claudeChromeOpensPage, name) {
			continue
		}
		var args struct {
			URL string `json:"url"`
		}
		if json.Unmarshal([]byte(t.Arguments), &args) != nil {
			continue
		}
		if onStartOrigin(args.URL, start) {
			return true
		}
	}
	return false
}

// onStartOrigin reports whether raw, as an agent writes a URL to open, is
// on start's origin: a path ("/login"), a URL with or without a scheme
// ("localhost:3199/x"), loopback names standing for each other.
func onStartOrigin(raw string, start *url.URL) bool {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//") {
		return true
	}
	if !strings.Contains(raw, "://") {
		raw = start.Scheme + "://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	if effectivePort(u) != effectivePort(start) {
		return false
	}
	host, want := strings.ToLower(u.Hostname()), strings.ToLower(start.Hostname())
	return host == want || (isLoopbackName(host) && isLoopbackName(want))
}

// effectivePort is u's port, with the scheme's default filled in when it is
// left out, so http://localhost/ and http://localhost:80/ are the same.
func effectivePort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	switch strings.ToLower(u.Scheme) {
	case "http":
		return "80"
	case "https":
		return "443"
	}
	return ""
}

func isLoopbackName(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func claudeChromeSteps(tools []llm.ToolCall) string {
	lines := make([]string, 0, len(tools))
	for _, t := range tools {
		args := strings.TrimSpace(t.Arguments)
		if r := []rune(args); len(r) > 200 {
			args = string(r[:200]) + "…"
		}
		lines = append(lines, strings.TrimSpace(t.Name+" "+args))
	}
	return strings.Join(lines, "\n")
}

// readE2E reads the request's "e2e": true, false or "auto".
func (r *focusCreateRequest) readE2E() error {
	r.E2E, r.e2eAuto = false, false
	raw := strings.TrimSpace(string(r.E2ERaw))
	switch raw {
	case "", "null", "false":
		return nil
	case "true":
		r.E2E = true
		return nil
	case `"auto"`:
		r.e2eAuto = true
		return nil
	}
	return errors.New(`e2e is true, false or "auto"`)
}

// e2eAsked reports whether the request asks for end-to-end checks in any
// form (a phone may not: they run commands on the desk).
func (r focusCreateRequest) e2eAsked() bool {
	switch strings.TrimSpace(string(r.E2ERaw)) {
	case "", "null", "false":
		return r.E2E
	}
	return true
}

// focusAvailableChecker is the checker a new pipeline's delegated checks
// go to first: Aside when its CLI is found, else Claude Code, else none.
func focusAvailableChecker(asidePath string) string {
	if _, err := (aside.Client{Path: asidePath}).Resolve(); err == nil {
		return focuspipeline.CheckerAside
	}
	if _, err := llm.FindClaudeCodeCLIPath(); err == nil {
		return focuspipeline.CheckerClaudeChrome
	}
	return ""
}

const (
	checkerAside        = focuspipeline.CheckerAside
	checkerClaudeChrome = focuspipeline.CheckerClaudeChrome
)

// availableChecker is e2eCheckers' answer, "" without a driver.
func (d *focusDriver) availableChecker() string {
	if d == nil || d.e2eCheckers == nil {
		return ""
	}
	return d.e2eCheckers()
}

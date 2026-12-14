package aside

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
)

// Delegated end-to-end checks (docs/decisions/focus-first-autonomy.md
// §5, phase 5a) call `aside exec` differently from the @Browser goals of a
// pipeline that opted in to computer_use goals:
//
//   - --incognito (the default, VerifyOptions.Incognito): a private window,
//     so the check never sees the developer's signed-in sessions. Aside
//     uses only an incognito window already open in the profile; with none
//     it refuses the run (NoIncognitoWindowReason). A pipeline may opt in
//     to the profile's regular window instead (e2e_window: regular), which
//     drops this flag and nothing else.
//   - --json: stdout is one JSON object with the session, its outcome and
//     the agent's answer; the verdict is read from the answer.
//   - --timeout: Aside stops waiting by itself, and a run that times out is
//     no verdict, never a pass.
//
// The agent's steps (thinking, tool calls) go to stderr; they are kept as
// the run's report, which a failure finding quotes and a passed check
// records.

// delegatedStepsBytes bounds the stderr kept as a run's steps.
const delegatedStepsBytes = 16 << 10

// VerifyOptions says how a delegated check runs.
type VerifyOptions struct {
	// Incognito runs the check in a private window (--incognito). Off is
	// the profile's regular window, signed in to the developer's accounts:
	// only a pipeline that opted in asks for it.
	Incognito bool
}

// NoIncognitoWindowCode and NoIncognitoWindowReason are the result of a run
// Aside refused because the profile has no incognito window open. The
// fixed text replaces Aside's own message, which names the account.
const (
	NoIncognitoWindowCode   = "no_incognito_window"
	NoIncognitoWindowReason = "Aside has no incognito window open in this profile: open one in the Aside browser, or start the task with a regular window (e2e_window: regular)"
)

// VerifyDelegated runs one delegated check through `aside exec
// [--incognito] --json --permission guard --timeout <timeout>`. A run with
// no verdict — a non-zero exit, Aside's own model error, a time-out, JSON
// that says the run failed — is Incomplete, never a pass and never a
// failure of the app. A run that completed and printed no verdict is a
// failure, as in ParseVerdict. ErrNotFound and ErrNotLocal come back as
// errors.
func (c Client) VerifyDelegated(ctx context.Context, check Check, timeout time.Duration, opts VerifyOptions) (CheckResult, error) {
	u, err := LocalStartURL(check.StartURL)
	if err != nil {
		return CheckResult{}, err
	}
	bin, err := c.Resolve()
	if err != nil {
		return CheckResult{}, err
	}
	run := c.run
	if run == nil {
		run = runCommand
	}
	args := []string{"exec"}
	if opts.Incognito {
		args = append(args, "--incognito")
	}
	args = append(args, "--json", "--permission", "guard")
	if timeout > 0 {
		args = append(args, "--timeout", asideDuration(timeout))
	}
	args = append(args, CheckPrompt(check, u.Scheme+"://"+u.Host))
	stdout, stderr, runErr := run(ctx, bin, args)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return CheckResult{Incomplete: true, Reason: "the checker did not finish: " + ctxErr.Error(), Steps: tailBytes(StripANSI(string(stderr)))}, nil
	}
	return ParseDelegated(stdout, stderr, runErr), nil
}

// delegatedOutput is the part of `aside exec --json`'s object TARS reads.
// The rest is ignored, and so is a field of another shape: the format is
// Aside's, and an answer that cannot be read is no verdict.
type delegatedOutput struct {
	Answer  json.RawMessage `json:"answer"`
	Outcome json.RawMessage `json:"outcome"`
}

// ParseDelegated reads one delegated run: stdout (JSON, or plain text from
// an Aside that ignored --json), stderr (the steps) and how the process
// ended.
//
// "VERDICT: UNABLE" (the agent could not reach a browser or open the start
// URL) is Incomplete through ParseVerdict. Unlike the Claude-in-Chrome
// checker, whose tool calls come back as structured records, Aside's steps
// are free text on stderr, so whether it ever opened the page cannot be
// read from them reliably: for Aside, that line is the only signal.
func ParseDelegated(stdout, stderr []byte, runErr error) CheckResult {
	steps := tailBytes(StripANSI(string(stderr)))
	answer, outcome := delegatedAnswer(StripANSI(string(stdout)))
	res := ParseVerdict(answer)
	res.Steps = steps
	if res.Passed || res.Incomplete {
		return res
	}
	if strings.HasPrefix(strings.ToUpper(lastVerdictLine(answer)), "VERDICT:") {
		return res // a FAIL verdict stands, however the process ended
	}
	// No verdict line.
	if runErr != nil && noIncognitoWindow(StripANSI(string(stderr))+"\n"+StripANSI(string(stdout))) {
		// Aside's message names the account; only the fixed reason is kept.
		return CheckResult{Incomplete: true, Code: NoIncognitoWindowCode, Reason: NoIncognitoWindowReason}
	}
	if exitCode(runErr) == asideUsageExit {
		// Aside refused how TARS called it (a flag value it does not take):
		// say so, so a bug in the arguments is not mistaken for a flaky run.
		reason := RefusedArgumentsReason
		if line := firstNonEmpty(StripANSI(string(stderr))); line != "" {
			reason += ": " + clipLine(line)
		}
		return CheckResult{Incomplete: true, Reason: reason, Transcript: res.Transcript, Steps: steps}
	}
	if checkerErr := lastCheckerError(strings.Split(strings.TrimSpace(steps), "\n")); checkerErr != "" {
		return CheckResult{Incomplete: true, Reason: "the checker stopped on an error: " + checkerErr, Transcript: res.Transcript, Steps: steps}
	}
	if runErr != nil || outcomeFailed(outcome) {
		reason := "the checker ended without a verdict"
		if line := lastNonEmpty(steps); line != "" {
			reason += ": " + clipLine(line)
		} else if runErr != nil {
			reason += ": " + clipLine(runErr.Error())
		}
		return CheckResult{Incomplete: true, Reason: reason, Transcript: res.Transcript, Steps: steps}
	}
	return res
}

// noIncognitoWindow reports Aside's refusal of an --incognito run in a
// profile with no incognito window open. Aside 2.26 says the profile "is
// not connected to the daemon" and asks to "Open an incognito window in
// that profile"; both must be there, so another connection error keeps
// its own reason.
func noIncognitoWindow(out string) bool {
	lower := strings.ToLower(out)
	return strings.Contains(lower, "open an incognito window") && strings.Contains(lower, "not connected to the daemon")
}

// delegatedAnswer is the answer text and outcome word of a --json run; a
// stdout that is not that JSON is the answer itself.
func delegatedAnswer(stdout string) (answer, outcome string) {
	var out delegatedOutput
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout)), &out); err != nil || (out.Answer == nil && out.Outcome == nil) {
		return stdout, ""
	}
	return jsonText(out.Answer, "text", "content", "answer"), jsonText(out.Outcome, "status", "state", "result")
}

// jsonText is raw as a string, or the first of keys that is a string when
// raw is an object.
func jsonText(raw json.RawMessage, keys ...string) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) == nil {
		for _, k := range keys {
			if v, ok := m[k].(string); ok {
				return v
			}
		}
	}
	return ""
}

// outcomeFailed reports an outcome word that says the run did not
// complete. An unknown word is not read as a failure.
func outcomeFailed(outcome string) bool {
	switch strings.ToLower(strings.TrimSpace(outcome)) {
	case "failed", "failure", "error", "errored", "timeout", "timed_out", "timedout", "cancelled", "canceled", "aborted", "incomplete":
		return true
	}
	return false
}

func lastVerdictLine(answer string) string {
	lines := strings.Split(strings.TrimSpace(answer), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(strings.Trim(lines[i], "*`_ "))
		if strings.HasPrefix(strings.ToUpper(line), "VERDICT:") {
			return line
		}
	}
	return ""
}

// RefusedArgumentsReason starts the reason of a run Aside refused with its
// usage exit code (2); Aside's first stderr line follows it.
const RefusedArgumentsReason = "the checker refused its arguments"

// asideUsageExit is the exit code Aside gives for invalid usage.
const asideUsageExit = 2

// exitCode is the process exit code carried by err, or -1.
func exitCode(err error) int {
	var coded interface{ ExitCode() int }
	if errors.As(err, &coded) {
		return coded.ExitCode()
	}
	return -1
}

// asideDuration formats d for Aside's --timeout, which takes one unit
// only ("30s", "5m", "1h" — not Go's "10m0s"): whole hours as Nh, else
// whole minutes as Nm, else seconds rounded up as Ns, never "0s". Callers
// pass no flag for a non-positive d.
func asideDuration(d time.Duration) string {
	switch {
	case d >= time.Hour && d%time.Hour == 0:
		return strconv.FormatInt(int64(d/time.Hour), 10) + "h"
	case d >= time.Minute && d%time.Minute == 0:
		return strconv.FormatInt(int64(d/time.Minute), 10) + "m"
	}
	secs := int64((d + time.Second - 1) / time.Second)
	if secs < 1 {
		secs = 1
	}
	return strconv.FormatInt(secs, 10) + "s"
}

func firstNonEmpty(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

func lastNonEmpty(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

func clipLine(s string) string {
	s = strings.TrimSpace(strings.SplitN(strings.TrimSpace(s), "\n", 2)[0])
	if r := []rune(s); len(r) > 160 {
		return string(r[:160]) + "…"
	}
	return s
}

func tailBytes(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > delegatedStepsBytes {
		s = s[len(s)-delegatedStepsBytes:]
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			s = s[i+1:]
		}
	}
	return s
}

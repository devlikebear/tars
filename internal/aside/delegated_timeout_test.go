package aside

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"
)

func TestAsideDuration(t *testing.T) {
	for _, tt := range []struct {
		in   time.Duration
		want string
	}{
		{10 * time.Minute, "10m"},
		{90 * time.Second, "90s"},
		{2 * time.Hour, "2h"},
		{time.Minute + 30*time.Second, "90s"},
		{1500 * time.Millisecond, "2s"},
		{time.Millisecond, "1s"},
		{61 * time.Minute, "61m"},
		{3600 * time.Second, "1h"},
		{30 * time.Second, "30s"},
	} {
		if got := asideDuration(tt.in); got != tt.want {
			t.Errorf("asideDuration(%v) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestVerifyZeroTimeoutPassesNoFlag(t *testing.T) {
	for _, timeout := range []time.Duration{0, -time.Second} {
		f := &fakeRun{stdout: `{"outcome":"completed","answer":"VERDICT: PASS"}`}
		c := Client{Path: fakeBinary(t), run: f.run}
		if _, err := c.VerifyDelegated(context.Background(), Check{StartURL: "http://127.0.0.1:5199/", Goal: "x"}, timeout, VerifyOptions{}); err != nil {
			t.Fatal(err)
		}
		if slices.Contains(f.gotArgs, "--timeout") {
			t.Fatalf("timeout %v: args = %q", timeout, f.gotArgs)
		}
	}
}

// exitErr stands in for *exec.ExitError.
type exitErr int

func (e exitErr) Error() string { return "exit status " + strconv.Itoa(int(e)) }
func (e exitErr) ExitCode() int { return int(e) }

func TestVerifyUsageExitSaysArgumentsWereRefused(t *testing.T) {
	stderr := "\n\x1b[31mError: Option '--timeout <DURATION>' argument '10m0s' is invalid. Use a duration like 30s, 5m, or 1h.\x1b[0m\nsee --help"
	f := &fakeRun{stderr: stderr, err: exitErr(2)}
	c := Client{Path: fakeBinary(t), run: f.run}
	res, err := c.VerifyDelegated(context.Background(), Check{StartURL: "http://127.0.0.1:5199/", Goal: "x"}, 10*time.Minute, VerifyOptions{Incognito: true})
	want := RefusedArgumentsReason + ": Error: Option '--timeout <DURATION>' argument '10m0s' is invalid. Use a duration like 30s, 5m, or 1h."
	if err != nil || !res.Incomplete || res.Passed || res.Reason != want {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	// No stderr: the fixed text alone.
	if r := ParseDelegated(nil, nil, exitErr(2)); !r.Incomplete || r.Reason != RefusedArgumentsReason {
		t.Fatalf("res = %+v", r)
	}
	// Another exit code keeps the generic reason.
	if r := ParseDelegated(nil, []byte("boom"), exitErr(1)); !r.Incomplete || r.Reason != "the checker ended without a verdict: boom" {
		t.Fatalf("res = %+v", r)
	}
	// A verdict wins over the exit code.
	if r := ParseDelegated([]byte(`{"answer":"VERDICT: PASS"}`), []byte("x"), exitErr(2)); !r.Passed {
		t.Fatalf("res = %+v", r)
	}
	// The no-incognito-window refusal keeps its own fixed reason.
	noWin := "Error: profile is not connected to the daemon. Open an incognito window in that profile."
	if r := ParseDelegated(nil, []byte(noWin), exitErr(2)); r.Code != NoIncognitoWindowCode {
		t.Fatalf("res = %+v", r)
	}
}

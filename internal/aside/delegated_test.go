package aside

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestVerifyRegularWindowArgs(t *testing.T) {
	f := &fakeRun{stdout: `{"outcome":"completed","answer":"VERDICT: PASS"}`}
	c := Client{Path: fakeBinary(t), run: f.run}
	res, err := c.VerifyDelegated(context.Background(), Check{StartURL: "http://app.localhost:5199/", Goal: "press shows Clicked"}, 10*time.Minute, VerifyOptions{})
	if err != nil || !res.Passed {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	want := []string{"exec", "--json", "--permission", "guard", "--timeout", "10m0s"}
	if len(f.gotArgs) != len(want)+1 || !slices.Equal(f.gotArgs[:len(want)], want) {
		t.Fatalf("args = %q", f.gotArgs)
	}
	if !strings.Contains(f.gotArgs[len(want)], "Stay on http://app.localhost:5199") {
		t.Fatalf("prompt = %q", f.gotArgs[len(want)])
	}
	// A regular window still takes only a local start address.
	if _, err := c.VerifyDelegated(context.Background(), Check{StartURL: "https://example.com/", Goal: "x"}, time.Minute, VerifyOptions{}); !errors.Is(err, ErrNotLocal) {
		t.Fatalf("err = %v", err)
	}
}

func TestVerifyNoIncognitoWindowIsIncompleteWithFixedReason(t *testing.T) {
	email := "dev" + "@" + "example.test"
	stderr := "Error: Aside Browser profile for account u0 (" + email + ") (\"Profile 0\") is not connected to the daemon. Open an incognito window in that profile and make sure Aside is up to date; regular windows will not be used."
	f := &fakeRun{stderr: stderr, err: errors.New("exit status 1")}
	c := Client{Path: fakeBinary(t), run: f.run}
	res, err := c.VerifyDelegated(context.Background(), Check{StartURL: "http://127.0.0.1:5199/", Goal: "x"}, time.Minute, VerifyOptions{Incognito: true})
	if err != nil || !res.Incomplete || res.Passed || res.Code != NoIncognitoWindowCode || res.Reason != NoIncognitoWindowReason {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if strings.Contains(res.Reason+res.Steps+res.Transcript, email) || strings.Contains(res.Reason, "u0") {
		t.Fatalf("the account leaked: %+v", res)
	}
	// The same words with a zero exit are not a refusal.
	if r := ParseDelegated([]byte(`{"answer":"VERDICT: PASS"}`), []byte(stderr), nil); !r.Passed || r.Code != "" {
		t.Fatalf("res = %+v", r)
	}
}

func TestVerifyIncognitoArgs(t *testing.T) {
	f := &fakeRun{stdout: `{"session":"s1","outcome":"completed","answer":"Clicked it.\nVERDICT: PASS"}`, stderr: "opened page\nclicked Press"}
	c := Client{Path: fakeBinary(t), run: f.run}
	res, err := c.VerifyDelegated(context.Background(), Check{StartURL: "http://127.0.0.1:5199/", Goal: "press shows Clicked"}, 10*time.Minute, VerifyOptions{Incognito: true})
	if err != nil || !res.Passed || res.Incomplete {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if !strings.Contains(res.Steps, "clicked Press") {
		t.Fatalf("steps = %q", res.Steps)
	}
	want := []string{"exec", "--incognito", "--json", "--permission", "guard", "--timeout", "10m0s"}
	if len(f.gotArgs) != len(want)+1 || !slices.Equal(f.gotArgs[:len(want)], want) {
		t.Fatalf("args = %q", f.gotArgs)
	}
	if !strings.Contains(f.gotArgs[len(want)], "Stay on http://127.0.0.1:5199") {
		t.Fatalf("prompt = %q", f.gotArgs[len(want)])
	}
}

func TestVerifyIncognitoRefusesNonLocal(t *testing.T) {
	f := &fakeRun{}
	c := Client{Path: fakeBinary(t), run: f.run}
	_, err := c.VerifyDelegated(context.Background(), Check{StartURL: "https://example.com/", Goal: "x"}, time.Minute, VerifyOptions{Incognito: true})
	if !errors.Is(err, ErrNotLocal) || f.gotArgs != nil {
		t.Fatalf("err = %v, ran = %v", err, f.gotArgs)
	}
}

func TestParseDelegated(t *testing.T) {
	exit1 := errors.New("exit status 1")
	cases := []struct {
		name             string
		stdout, stderr   string
		err              error
		pass, incomplete bool
		reasonHas        string
	}{
		{name: "json pass", stdout: `{"answer":"VERDICT: PASS","outcome":"completed"}`, pass: true},
		{name: "json fail", stdout: `{"answer":"saw nothing\nVERDICT: FAIL: home: expected a list, saw an empty page","outcome":"completed"}`, reasonHas: "expected a list"},
		{name: "fail stands on non-zero exit", stdout: `{"answer":"VERDICT: FAIL: broken"}`, err: exit1, reasonHas: "broken"},
		{name: "answer object", stdout: `{"answer":{"text":"VERDICT: PASS"},"outcome":{"status":"completed"}}`, pass: true},
		{name: "plain text", stdout: "done\nVERDICT: PASS\n", pass: true},
		{name: "rate limit in steps", stdout: `{"answer":""}`, stderr: "thinking\n• Error 429 {rate_limit_error}", err: exit1, incomplete: true, reasonHas: "Error 429"},
		{name: "profile not connected", stdout: "", stderr: "Error: Aside Browser profile is not connected to the daemon.", err: exit1, incomplete: true, reasonHas: "not connected"},
		{name: "no incognito window", stderr: "Error: profile is not connected to the daemon. Open an incognito window in that profile.", err: exit1, incomplete: true, reasonHas: "no incognito window open"},
		{name: "timeout outcome", stdout: `{"answer":"","outcome":"timeout"}`, incomplete: true},
		{name: "completed without verdict fails", stdout: `{"answer":"I looked around.","outcome":"completed"}`, reasonHas: "no verdict"},
		{name: "json unable", stdout: `{"answer":"no window\nVERDICT: UNABLE: the browser profile is not connected","outcome":"completed"}`, incomplete: true, reasonHas: UnableReason + ": the browser profile is not connected"},
		{name: "unable on failed outcome", stdout: `{"answer":"VERDICT: UNABLE: no browser","outcome":"failed"}`, err: exit1, incomplete: true, reasonHas: UnableReason + ": no browser"},
		{name: "plain text unable", stdout: "VERDICT: UNABLE\n", incomplete: true, reasonHas: UnableReason},
		{name: "refused connection is the app's failure", stdout: `{"answer":"VERDICT: FAIL: the start URL refused the connection","outcome":"completed"}`, reasonHas: "refused the connection"},
		{name: "prose only, clean run, fails", stdout: `{"answer":"I could not open the page.","outcome":"completed"}`, reasonHas: "no verdict"},
		{name: "prose only, run error, incomplete", stdout: `{"answer":"I could not open the page."}`, err: exit1, incomplete: true, reasonHas: "without a verdict"},
		{name: "prose only, failed outcome, incomplete", stdout: `{"answer":"I could not open the page.","outcome":"error"}`, incomplete: true, reasonHas: "without a verdict"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := ParseDelegated([]byte(tc.stdout), []byte(tc.stderr), tc.err)
			if res.Passed != tc.pass || res.Incomplete != tc.incomplete || !strings.Contains(res.Reason, tc.reasonHas) {
				t.Fatalf("res = %+v", res)
			}
		})
	}
}

func TestVerifyIncognitoTimeoutIsIncomplete(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f := &fakeRun{err: context.Canceled}
	c := Client{Path: fakeBinary(t), run: f.run}
	res, err := c.VerifyDelegated(ctx, Check{StartURL: "http://app.localhost/", Goal: "x"}, time.Minute, VerifyOptions{Incognito: true})
	if err != nil || !res.Incomplete || res.Passed {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
}

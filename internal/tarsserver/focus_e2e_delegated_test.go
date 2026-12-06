package tarsserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/aside"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/pkg/llm"
	"github.com/rs/zerolog"
)

func noRetryWaits(t *testing.T) {
	original := browserE2ERetryWaits
	t.Cleanup(func() { browserE2ERetryWaits = original })
	browserE2ERetryWaits = []time.Duration{0, 0}
}

type scriptedChecker struct {
	calls   int
	answers []aside.CheckResult
	err     error
}

func (s *scriptedChecker) check(ctx context.Context, _ aside.Check) (aside.CheckResult, error) {
	if _, ok := ctx.Deadline(); !ok {
		panic("a delegated check must run with a deadline")
	}
	s.calls++
	if s.err != nil {
		return aside.CheckResult{}, s.err
	}
	return s.answers[min(s.calls-1, len(s.answers)-1)], nil
}

const delegatedGoal = "@Browser http://127.0.0.1:5199/ the list shows three items"

func TestDelegatedE2EOrder(t *testing.T) {
	noRetryWaits(t)
	pass := aside.CheckResult{Passed: true, Transcript: "VERDICT: PASS", Steps: "opened\nclicked"}
	fail := aside.CheckResult{Reason: "home: expected three, saw none", Transcript: "VERDICT: FAIL: home: expected three, saw none"}
	none := aside.CheckResult{Incomplete: true, Reason: "the checker stopped on an error: Error 429"}
	notFound := &scriptedChecker{err: aside.ErrNotFound}

	t.Run("aside passes", func(t *testing.T) {
		a := &scriptedChecker{answers: []aside.CheckResult{pass}}
		c := &scriptedChecker{answers: []aside.CheckResult{fail}}
		r := runDelegatedE2E(context.Background(), []delegatedChecker{{"aside", a.check}, {"claude_chrome", c.check}}, delegatedGoal, strings.TrimPrefix(delegatedGoal, "@Browser "))
		if !r.Passed || r.Checker != "aside" || c.calls != 0 || !strings.Contains(r.Excerpt, "clicked") {
			t.Fatalf("r = %+v", r)
		}
	})
	t.Run("aside without a verdict three times goes to claude", func(t *testing.T) {
		a := &scriptedChecker{answers: []aside.CheckResult{none}}
		c := &scriptedChecker{answers: []aside.CheckResult{fail}}
		r := runDelegatedE2E(context.Background(), []delegatedChecker{{"aside", a.check}, {"claude_chrome", c.check}}, delegatedGoal, strings.TrimPrefix(delegatedGoal, "@Browser "))
		if a.calls != 3 || c.calls != 1 || r.Passed || r.Incomplete || r.Checker != "claude_chrome" || !strings.Contains(r.Reason, "expected three") {
			t.Fatalf("r = %+v aside calls = %d", r, a.calls)
		}
	})
	t.Run("no verdict anywhere is incomplete", func(t *testing.T) {
		a := &scriptedChecker{answers: []aside.CheckResult{none}}
		c := &scriptedChecker{err: errors.New("exit status 1")}
		r := runDelegatedE2E(context.Background(), []delegatedChecker{{"aside", a.check}, {"claude_chrome", c.check}}, delegatedGoal, strings.TrimPrefix(delegatedGoal, "@Browser "))
		if r.Passed || !r.Incomplete || r.Checker != "claude_chrome" || c.calls != 3 {
			t.Fatalf("r = %+v", r)
		}
	})
	t.Run("nothing installed is incomplete, not a pass", func(t *testing.T) {
		r := runDelegatedE2E(context.Background(), []delegatedChecker{{"aside", notFound.check}}, delegatedGoal, strings.TrimPrefix(delegatedGoal, "@Browser "))
		if r.Passed || !r.Incomplete || !strings.Contains(r.Reason, "no end-to-end checker") {
			t.Fatalf("r = %+v", r)
		}
	})
	t.Run("a non-local address is never checked", func(t *testing.T) {
		a := &scriptedChecker{answers: []aside.CheckResult{pass}}
		r := runDelegatedE2E(context.Background(), []delegatedChecker{{"aside", a.check}}, "@Browser https://example.com/ x", "https://example.com/ x")
		if r.Passed || r.Incomplete || a.calls != 0 {
			t.Fatalf("r = %+v", r)
		}
	})
	t.Run("other goals go to computer_use", func(t *testing.T) {
		called := false
		next := func(context.Context, string, string) (focuspipeline.VerificationResult, error) {
			called = true
			return focuspipeline.VerificationResult{Passed: true}, nil
		}
		if _, err := withDelegatedE2E(nil, next)(context.Background(), "s1", "@Calculator add"); err != nil || !called {
			t.Fatal("an @App goal did not go to computer_use")
		}
	})
}

func TestClaudeChromeCheck(t *testing.T) {
	check := aside.Check{StartURL: "http://127.0.0.1:5199/", Goal: "x"}
	run := func(resp llm.ChatResponse, err error) (aside.CheckResult, error) {
		return claudeChromeDelegatedCheck(func(_ context.Context, dir, prompt string) (llm.ChatResponse, error) {
			if dir == "" || !strings.Contains(prompt, "Stay on http://127.0.0.1:5199") {
				t.Fatalf("dir = %q prompt = %q", dir, prompt)
			}
			return resp, err
		})(context.Background(), check)
	}
	tools := []llm.ToolCall{{Name: "mcp__claude-in-chrome__navigate", Arguments: `{"url":"http://127.0.0.1:5199/"}`}}
	if res, _ := run(llm.ChatResponse{Message: llm.ChatMessage{Content: "VERDICT: PASS"}, ProviderExecutedTools: tools}, nil); !res.Passed || !strings.Contains(res.Steps, "navigate") {
		t.Fatalf("pass = %+v", res)
	}
	if res, _ := run(llm.ChatResponse{Message: llm.ChatMessage{Content: "VERDICT: FAIL: could not open"}}, nil); !res.Incomplete {
		t.Fatalf("a run that used no tool gave a verdict: %+v", res)
	}
	if res, _ := run(llm.ChatResponse{}, errors.New("cli timed out")); !res.Incomplete {
		t.Fatalf("an error gave a verdict: %+v", res)
	}
	if _, err := run(llm.ChatResponse{}, aside.ErrNotFound); !errors.Is(err, aside.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	if _, err := claudeChromeDelegatedCheck(nil)(context.Background(), aside.Check{StartURL: "https://example.com/"}); !errors.Is(err, aside.ErrNotLocal) {
		t.Fatalf("non-local: %v", err)
	}
}

func TestReadE2E(t *testing.T) {
	for raw, want := range map[string][3]bool{ // E2E, auto, asked
		``: {false, false, false}, `false`: {false, false, false}, `true`: {true, false, true}, `"auto"`: {false, true, true},
	} {
		r := focusCreateRequest{E2ERaw: json.RawMessage(raw)}
		if err := r.readE2E(); err != nil || r.E2E != want[0] || r.e2eAuto != want[1] || r.e2eAsked() != want[2] {
			t.Fatalf("%q: %+v err = %v", raw, r, err)
		}
	}
	r := focusCreateRequest{E2ERaw: json.RawMessage(`"always"`)}
	if r.readE2E() == nil {
		t.Fatal("an unknown e2e value was accepted")
	}
}

func TestFocusCreateE2EAuto(t *testing.T) {
	f := newWorktreeFixture(t)
	driver := newFocusDriver(zerolog.Nop())
	checker := ""
	driver.e2eCheckers = func() string { return checker }
	h := newFocusPipelineHandler(f.store, f.c, driver, zerolog.Nop())
	create := func(body string) focuspipeline.Pipeline {
		t.Helper()
		rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", body, true)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
		}
		var out struct {
			Pipeline focuspipeline.Pipeline `json:"pipeline"`
		}
		decodeInto(t, rec, &out)
		return out.Pipeline
	}
	cwd := `,"cwd":` + jsonString(f.repo)
	if p := create(`{"goal":"no checker","e2e":"auto"` + cwd + `}`); p.E2E || p.E2EChecker != "" {
		t.Fatalf("auto with no checker: %+v", p)
	}
	checker = focuspipeline.CheckerAside
	if p := create(`{"goal":"web","e2e":"auto"` + cwd + `}`); !p.E2E || p.E2EChecker != focuspipeline.CheckerAside {
		t.Fatalf("auto on dev: e2e = %v checker = %q", p.E2E, p.E2EChecker)
	}
	if p := create(`{"goal":"words","template":"writing","e2e":"auto"` + cwd + `}`); p.E2E || p.E2EChecker != "" {
		t.Fatalf("auto on writing: %+v", p)
	}
	if p := create(`{"goal":"old","e2e":true` + cwd + `}`); !p.E2E || p.E2EChecker != "" {
		t.Fatalf("e2e true stays computer_use: %+v", p)
	}
	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":"x","e2e":"yes"`+cwd+`}`, true); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad e2e: %d", rec.Code)
	}
}

func TestFocusVerifyCommandsSkipsDelegatedChecksOnceSkipped(t *testing.T) {
	p := focuspipeline.New("s1", "g", time.Now())
	p.E2E, p.E2EChecker = true, focuspipeline.CheckerAside
	p.Plan = &focuspipeline.Plan{Verify: []string{"make test"}, E2E: []string{delegatedGoal}}
	p.Current = focuspipeline.StageReview
	if _, e2e := focusVerifyCommands(p); len(e2e) != 1 {
		t.Fatalf("e2e = %v", e2e)
	}
	p.E2ESkipped = []focuspipeline.StageID{focuspipeline.StageReview}
	if verify, e2e := focusVerifyCommands(p); len(e2e) != 0 || len(verify) != 1 {
		t.Fatalf("verify = %v e2e = %v", verify, e2e)
	}
}

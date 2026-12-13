package tarsserver

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/aside"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/ops"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/rs/zerolog"
)

func e2eWindowDriver(t *testing.T, f *worktreeFixture, checker string) (*focusDriver, http.Handler) {
	t.Helper()
	d := newFocusDriver(zerolog.Nop())
	t.Cleanup(func() { d.Close(context.Background()) })
	d.sessions = f.store
	d.e2eCheckers = func() string { return checker }
	return d, newFocusPipelineHandler(f.store, f.c, d, zerolog.Nop())
}

func TestFocusCreateRegularE2EWindow(t *testing.T) {
	f := newWorktreeFixture(t)
	_, h := e2eWindowDriver(t, f, focuspipeline.CheckerAside)
	desk := newFocusDesk(t, h)
	body := func(e2e any, window string) map[string]any {
		out := map[string]any{"goal": "web", "cwd": f.repo}
		if e2e != nil {
			out["e2e"] = e2e
		}
		if window != "" {
			out["e2e_window"] = window
		}
		return out
	}

	code, out, text := desk.send(t, http.MethodPost, "/v1/focus/pipelines", body("auto", "regular"), nil)
	if code != http.StatusCreated {
		t.Fatalf("regular at the desk: %d %s", code, text)
	}
	if p := pipelineOf(t, f.store, out["session_id"].(string)); p.E2EWindow != focuspipeline.E2EWindowRegular || !p.RegularE2EWindow() {
		t.Fatalf("window = %q", p.E2EWindow)
	}
	code, out, text = desk.send(t, http.MethodPost, "/v1/focus/pipelines", body("auto", "incognito"), nil)
	if code != http.StatusCreated {
		t.Fatalf("incognito: %d %s", code, text)
	}
	if p := pipelineOf(t, f.store, out["session_id"].(string)); p.E2EWindow != "" {
		t.Fatalf("incognito stored as %q", p.E2EWindow)
	}

	before, _ := f.store.List()
	for _, tc := range []struct {
		name   string
		e2e    any
		window string
		change func(*http.Request)
		want   int
	}{
		{"unknown window", "auto", "private", nil, http.StatusBadRequest},
		{"no end-to-end checks", nil, "regular", nil, http.StatusBadRequest},
		{"computer_use checks", true, "regular", nil, http.StatusBadRequest},
		{"not at the desk", "auto", "regular", notDesk, http.StatusForbidden},
	} {
		if code, _, text := desk.send(t, http.MethodPost, "/v1/focus/pipelines", body(tc.e2e, tc.window), tc.change); code != tc.want {
			t.Fatalf("%s: %d %s, want %d", tc.name, code, text, tc.want)
		}
	}
	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":"g","e2e":"auto","e2e_window":"regular","cwd":`+jsonString(f.repo)+`}`, true); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "at this computer") {
		t.Fatalf("admin away from the desk: %d %s", rec.Code, rec.Body.String())
	}
	if after, _ := f.store.List(); len(after) != len(before) {
		t.Fatalf("a refused window left a session: %d → %d", len(before), len(after))
	}
}

func TestFocusCreateRegularE2EWindowWithoutAChecker(t *testing.T) {
	f := newWorktreeFixture(t)
	_, h := e2eWindowDriver(t, f, "")
	desk := newFocusDesk(t, h)
	code, out, text := desk.send(t, http.MethodPost, "/v1/focus/pipelines", map[string]any{"goal": "web", "cwd": f.repo, "e2e": "auto", "e2e_window": "regular"}, nil)
	if code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, text)
	}
	if p := pipelineOf(t, f.store, out["session_id"].(string)); p.E2EWindow != "" || p.E2E {
		t.Fatalf("no checker kept a window: %+v", p.E2EWindow)
	}
}

func TestFocusCreateRegularE2EWindowIsNeverAPhones(t *testing.T) {
	f := newWorktreeFixture(t)
	_, h := e2eWindowDriver(t, f, focuspipeline.CheckerAside)
	registerDeviceFolders(t, f, f.repo)
	for _, body := range []string{
		`{"goal":"g","cwd":` + jsonString(f.repo) + `,"e2e_window":"regular"}`,
		`{"goal":"g","cwd":` + jsonString(f.repo) + `,"e2e_window":"incognito"}`,
	} {
		rec := focusRequestAs(t, h, http.MethodPost, "/v1/focus/pipelines", body, serverauth.RoleFocus)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), errDeviceCreateOption.Error()) {
			t.Fatalf("phone with a window: %d %s", rec.Code, rec.Body.String())
		}
	}
}

func TestFocusQueueCarriesTheE2EWindow(t *testing.T) {
	f := newWorktreeFixture(t)
	d, _, h := queueDriver(t, f, 1)
	d.e2eCheckers = func() string { return focuspipeline.CheckerAside }
	desk := newFocusDesk(t, h)

	if first := queueAdd(t, h, f, "first task"); first.Queued {
		t.Fatalf("the first task starts at once: %+v", first)
	}
	add := map[string]any{"goal": "second task", "cwd": f.repo, "isolate": true, "worktree_base": "head", "start": true, "e2e": "auto", "e2e_window": "regular"}
	if code, _, text := desk.send(t, http.MethodPost, "/v1/focus/queue", map[string]any{"goal": "x", "cwd": f.repo, "e2e_window": "regular"}, nil); code != http.StatusBadRequest {
		t.Fatalf("window without delegated checks queued: %d %s", code, text)
	}
	if code, _, text := desk.send(t, http.MethodPost, "/v1/focus/queue", add, notDesk); code != http.StatusForbidden {
		t.Fatalf("window away from the desk queued: %d %s", code, text)
	}
	code, out, text := desk.send(t, http.MethodPost, "/v1/focus/queue", add, nil)
	if code != http.StatusAccepted || out["queued"] != true {
		t.Fatalf("second task: %d %s", code, text)
	}
	rec := focusRequest(t, h, http.MethodPost, "/v1/focus/queue/"+out["queue_id"].(string)+"/start", "", true)
	if rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
		t.Fatalf("start now: %d %s", rec.Code, rec.Body.String())
	}
	var started queueAddResponse
	decodeInto(t, rec, &started)
	if p := pipelineOf(t, f.store, started.SessionID); p.E2EWindow != focuspipeline.E2EWindowRegular {
		t.Fatalf("queued task's window = %q", p.E2EWindow)
	}
}

func TestAsideDelegatedCheckPassesTheWindow(t *testing.T) {
	var got []aside.VerifyOptions
	verify := func(_ context.Context, _ aside.Check, timeout time.Duration, opts aside.VerifyOptions) (aside.CheckResult, error) {
		if timeout != delegatedCheckTimeout {
			t.Fatalf("timeout = %v", timeout)
		}
		got = append(got, opts)
		return aside.CheckResult{Passed: true}, nil
	}
	check := asideDelegatedCheckWith(verify)
	if _, err := check(context.Background(), aside.Check{}); err != nil {
		t.Fatal(err)
	}
	if _, err := check(withRegularE2EWindow(context.Background()), aside.Check{}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !got[0].Incognito || got[1].Incognito {
		t.Fatalf("options = %+v", got)
	}
}

func TestDelegatedE2EMarksARegularWindow(t *testing.T) {
	noRetryWaits(t)
	pass := &scriptedChecker{answers: []aside.CheckResult{{Passed: true}}}
	runner := withDelegatedE2E([]delegatedChecker{{checkerAside, pass.check}}, nil)
	p := focuspipeline.Pipeline{E2E: true, E2EChecker: focuspipeline.CheckerAside}
	r, err := runner(e2eRunContext(context.Background(), p), "s1", delegatedGoal)
	if err != nil || !r.Passed || r.Window != "" {
		t.Fatalf("incognito result = %+v, %v", r, err)
	}
	p.E2EWindow = focuspipeline.E2EWindowRegular
	r, err = runner(e2eRunContext(context.Background(), p), "s1", delegatedGoal)
	if err != nil || !r.Passed || r.Window != focuspipeline.E2EWindowRegular {
		t.Fatalf("regular result = %+v, %v", r, err)
	}

	// Claude Code with Chrome never ran in Aside's window.
	chrome := &scriptedChecker{answers: []aside.CheckResult{{Passed: true}}}
	notFound := &scriptedChecker{err: aside.ErrNotFound}
	runner = withDelegatedE2E([]delegatedChecker{{checkerAside, notFound.check}, {checkerClaudeChrome, chrome.check}}, nil)
	if r, _ := runner(withRegularE2EWindow(context.Background()), "s1", delegatedGoal); r.Window != "" || r.Checker != checkerClaudeChrome {
		t.Fatalf("chrome result = %+v", r)
	}
}

func TestAuditRegularWindowCheck(t *testing.T) {
	d := newFocusDriver(zerolog.Nop())
	t.Cleanup(func() { d.Close(context.Background()) })
	var entries []ops.AutomationAuditEntry
	d.audit = func(e ops.AutomationAuditEntry) { entries = append(entries, e) }
	d.auditRegularWindowCheck("s1", focuspipeline.VerificationResult{Command: delegatedGoal, Checker: checkerAside})
	for _, r := range []focuspipeline.VerificationResult{
		{Command: delegatedGoal, Checker: checkerAside, Window: focuspipeline.E2EWindowRegular, Passed: true},
		{Command: delegatedGoal, Checker: checkerAside, Window: focuspipeline.E2EWindowRegular, Incomplete: true},
		{Command: delegatedGoal, Checker: checkerAside, Window: focuspipeline.E2EWindowRegular},
	} {
		d.auditRegularWindowCheck("s1", r)
	}
	if len(entries) != 3 {
		t.Fatalf("entries = %+v", entries)
	}
	for i, want := range []string{"passed", "incomplete", "failed"} {
		if e := entries[i]; e.Action != "focus_e2e_regular_window" || e.Result != want || e.SessionID != "s1" {
			t.Fatalf("entry %d = %+v", i, e)
		}
	}
}

package tarsserver

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/rs/zerolog"
)

func sessionTierDriver(t *testing.T, f *worktreeFixture) (*focusDriver, http.Handler) {
	t.Helper()
	d := newFocusDriver(zerolog.Nop())
	t.Cleanup(func() { d.Close(context.Background()) })
	d.sessions = f.store
	d.tierKind = execTierKinds(map[string]string{"chat": "anthropic", "heavy": "anthropic", "standard": "anthropic"})
	return d, newFocusPipelineHandler(f.store, f.c, d, zerolog.Nop())
}

func tierPinOf(t *testing.T, f *worktreeFixture, id string) string {
	t.Helper()
	sess, err := f.store.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return sess.TierPin
}

func TestFocusCreateTierPinsTheSession(t *testing.T) {
	f := newWorktreeFixture(t)
	_, h := sessionTierDriver(t, f)
	desk := newFocusDesk(t, h)
	body := func(extra string) map[string]any {
		out := map[string]any{"goal": "g", "cwd": f.repo}
		if extra != "" {
			out["tier"] = extra
		}
		return out
	}

	code, out, text := desk.send(t, http.MethodPost, "/v1/focus/pipelines", body(" Heavy "), nil)
	if code != http.StatusCreated {
		t.Fatalf("tier at the desk: %d %s", code, text)
	}
	if pin := tierPinOf(t, f, out["session_id"].(string)); pin != "heavy" {
		t.Fatalf("tier pin = %q, want heavy", pin)
	}

	code, out, text = desk.send(t, http.MethodPost, "/v1/focus/pipelines", body(""), nil)
	if code != http.StatusCreated {
		t.Fatalf("no tier: %d %s", code, text)
	}
	if pin := tierPinOf(t, f, out["session_id"].(string)); pin != "" {
		t.Fatalf("a task without a tier was pinned to %q", pin)
	}

	before, _ := f.store.List()
	for _, tc := range []struct {
		name   string
		tier   string
		change func(*http.Request)
		want   int
	}{
		{"unknown tier", "huge", nil, http.StatusBadRequest},
		{"unconfigured tier", "light", nil, http.StatusBadRequest},
		{"not at the desk", "heavy", notDesk, http.StatusForbidden},
	} {
		if code, _, text := desk.send(t, http.MethodPost, "/v1/focus/pipelines", body(tc.tier), tc.change); code != tc.want {
			t.Fatalf("%s: %d %s, want %d", tc.name, code, text, tc.want)
		}
	}
	// A plain admin request through httptest is not at the desk either.
	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":"g","cwd":`+jsonString(f.repo)+`,"tier":"heavy"}`, true); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "at this computer") {
		t.Fatalf("admin away from the desk: %d %s", rec.Code, rec.Body.String())
	}
	if after, _ := f.store.List(); len(after) != len(before) {
		t.Fatalf("a refused tier left a session: %d → %d", len(before), len(after))
	}
}

func TestFocusCreateTierIsNeverAPhones(t *testing.T) {
	f := newWorktreeFixture(t)
	_, h := sessionTierDriver(t, f)
	registerDeviceFolders(t, f, f.repo)
	rec := focusRequestAs(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":"g","cwd":`+jsonString(f.repo)+`,"tier":"heavy"}`, serverauth.RoleFocus)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("phone with a tier: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), errDeviceCreateOption.Error()) {
		t.Fatalf("phone refusal = %s", rec.Body.String())
	}
}

func TestFocusQueueCarriesTheTierToTheSession(t *testing.T) {
	f := newWorktreeFixture(t)
	d, _, h := queueDriver(t, f, 1)
	d.tierKind = execTierKinds(map[string]string{"chat": "anthropic", "heavy": "anthropic"})
	desk := newFocusDesk(t, h)

	first := queueAdd(t, h, f, "first task")
	if first.Queued {
		t.Fatalf("the first task starts at once: %+v", first)
	}
	add := map[string]any{"goal": "second task", "cwd": f.repo, "isolate": true, "worktree_base": "head", "start": true, "tier": "heavy"}
	if code, _, text := desk.send(t, http.MethodPost, "/v1/focus/queue", map[string]any{"goal": "x", "cwd": f.repo, "tier": "huge"}, nil); code != http.StatusBadRequest {
		t.Fatalf("unknown tier queued: %d %s", code, text)
	}
	if code, _, text := desk.send(t, http.MethodPost, "/v1/focus/queue", add, notDesk); code != http.StatusForbidden {
		t.Fatalf("tier away from the desk queued: %d %s", code, text)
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
	if started.SessionID == "" {
		t.Fatalf("start now opened nothing: %s", rec.Body.String())
	}
	if pin := tierPinOf(t, f, started.SessionID); pin != "heavy" {
		t.Fatalf("queued task's tier pin = %q, want heavy", pin)
	}
}

// The execution tier's resume check compares with the task's tier, which
// the other turns run on, not with the chat's.
func TestFocusExecTierChecksAgainstTheTasksTier(t *testing.T) {
	f := newWorktreeFixture(t)
	d, h := sessionTierDriver(t, f)
	d.tierKind = execTierKinds(map[string]string{"chat": "anthropic", "standard": "claude-code-cli", "light": "claude-code-cli"})
	desk := newFocusDesk(t, h)
	code, out, text := desk.send(t, http.MethodPost, "/v1/focus/pipelines", map[string]any{"goal": "g", "cwd": f.repo, "tier": "standard", "exec_tier": "light"}, nil)
	if code != http.StatusCreated || out["exec_tier_warning"] != nil {
		t.Fatalf("same kind as the task's tier: %d %s", code, text)
	}
	code, out, text = desk.send(t, http.MethodPost, "/v1/focus/pipelines", map[string]any{"goal": "g", "cwd": f.repo, "exec_tier": "light"}, nil)
	if code != http.StatusCreated || out["exec_tier_warning"] != focusExecTierResumeWarning {
		t.Fatalf("against the chat's tier: %d %s", code, text)
	}
}

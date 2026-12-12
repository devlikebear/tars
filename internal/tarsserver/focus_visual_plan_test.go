package tarsserver

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"

	"github.com/devlikebear/tars/internal/focuspipeline"
)

func TestFocusCreateVisualPlan(t *testing.T) {
	f := newWorktreeFixture(t)
	d := newFocusDriver(zerolog.Nop())
	t.Cleanup(func() { d.Close(context.Background()) })
	h := newFocusPipelineHandler(f.store, f.c, d, zerolog.Nop())
	create := func(body string) (int, map[string]any) {
		rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", body, true)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	cwd := jsonString(f.repo)

	code, out := create(`{"goal":"g","cwd":` + cwd + `,"visual_plan":"Wireframe"}`)
	if code != http.StatusCreated {
		t.Fatalf("create: %d %v", code, out)
	}
	if p := pipelineOf(t, f.store, out["session_id"].(string)); p.VisualPlan != focuspipeline.VisualPlanWireframe {
		t.Fatalf("stored = %q", p.VisualPlan)
	}

	if code, out := create(`{"goal":"g","cwd":` + cwd + `,"visual_plan":"mockup"}`); code != http.StatusBadRequest || !strings.Contains(out["error"].(string), "visual_plan") {
		t.Fatalf("unknown kind: %d %v", code, out)
	}

	code, out = create(`{"goal":"g","cwd":` + cwd + `}`)
	if code != http.StatusCreated {
		t.Fatalf("plain: %d", code)
	}
	raw, _ := os.ReadFile(filepath.Join(f.store.WorkspaceDir(), "sessions", out["session_id"].(string)+".pipeline.json"))
	if strings.Contains(string(raw), "visual_plan") {
		t.Fatalf("a pipeline that did not ask records nothing:\n%s", raw)
	}
}

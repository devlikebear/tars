package tarsserver

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/devlikebear/tars/internal/focuspipeline"
)

func TestFocusTemplateVersionsAndRestore(t *testing.T) {
	h, _, dir := newFocusTemplateEditFixture(t, nil)
	for _, words := range []string{"one", "two"} {
		body := `{"template":{"name":"Blog","stages":[{"id":"plan","instructions":"` + words + `"},{"id":"d","kind":"build"}]},"original_id":"blog"}`
		if rec := focusRequest(t, h, http.MethodPut, "/v1/focus/templates/blog", body, true); rec.Code != http.StatusOK {
			t.Fatalf("save %s: %d %s", words, rec.Code, rec.Body.String())
		}
	}
	type listed struct {
		Current  int  `json:"current"`
		Builtin  bool `json:"builtin"`
		Versions []struct {
			N            int    `json:"n"`
			Reason       string `json:"reason"`
			Current      bool   `json:"current"`
			RestoredFrom int    `json:"restored_from"`
		} `json:"versions"`
	}
	var got listed
	rec := focusRequest(t, h, http.MethodGet, "/v1/focus/templates/blog/versions", "", false)
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("versions: %d %s", rec.Code, rec.Body.String())
	}
	if got.Current != 2 || len(got.Versions) != 2 || got.Versions[0].N != 2 || !got.Versions[0].Current || got.Versions[1].Current {
		t.Fatalf("versions = %+v", got)
	}

	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/templates/blog/versions/1/restore", "", false); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin restore: %d", rec.Code)
	}
	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/templates/blog/versions/x/restore", "", true); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad version: %d", rec.Code)
	}
	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/templates/blog/versions/7/restore", "", true); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown version: %d %s", rec.Code, rec.Body.String())
	}
	if rec := focusRequest(t, h, http.MethodPost, "/v1/focus/templates/dev/versions/1/restore", "", true); rec.Code != http.StatusBadRequest {
		t.Fatalf("built-in restore: %d %s", rec.Code, rec.Body.String())
	}
	rec = focusRequest(t, h, http.MethodPost, "/v1/focus/templates/blog/versions/1/restore", "", true)
	if rec.Code != http.StatusOK {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body.String())
	}
	tpl, _ := focuspipeline.FindTemplate(dir, "blog")
	if tpl.Stages[0].Instructions != "one" {
		t.Fatalf("restored = %+v", tpl)
	}
	rec = focusRequest(t, h, http.MethodGet, "/v1/focus/templates/blog/versions", "", false)
	got = listed{}
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if got.Current != 3 || len(got.Versions) != 3 || got.Versions[0].Reason != focuspipeline.VersionRestored || got.Versions[0].RestoredFrom != 1 {
		t.Fatalf("after restore = %+v", got)
	}
}

func TestFocusTemplateVersionsOfABuiltinAndUnknown(t *testing.T) {
	h, _, _ := newFocusTemplateEditFixture(t, nil)
	rec := focusRequest(t, h, http.MethodGet, "/v1/focus/templates/dev/versions", "", false)
	var got struct {
		Builtin  bool   `json:"builtin"`
		Hash     string `json:"hash"`
		Versions []struct {
			N      int    `json:"n"`
			Reason string `json:"reason"`
		} `json:"versions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("dev versions: %d %s", rec.Code, rec.Body.String())
	}
	if !got.Builtin || got.Hash != focuspipeline.TemplateHash(focuspipeline.DevTemplate()) || len(got.Versions) != 1 || got.Versions[0].Reason != focuspipeline.VersionBuiltin {
		t.Fatalf("dev = %+v", got)
	}
	if rec := focusRequest(t, h, http.MethodGet, "/v1/focus/templates/nope/versions", "", false); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown: %d", rec.Code)
	}
}

func TestFocusTemplateRestoreConfirmsABotChange(t *testing.T) {
	h, _, dir := newFocusTemplateEditFixture(t, nil)
	desk := newFocusDesk(t, h)
	withBot := map[string]any{"template": teamTemplate("coder")}
	code, shown, text := desk.send(t, http.MethodPut, "/v1/focus/templates/team", withBot, nil)
	if code != http.StatusConflict {
		t.Fatalf("add bot: %d %s", code, text)
	}
	withBot["bot_changes"], withBot["base_version"] = shown["bot_changes"], shown["base_version"]
	if code, _, text := desk.send(t, http.MethodPut, "/v1/focus/templates/team", withBot, nil); code != http.StatusOK {
		t.Fatalf("save with bot: %d %s", code, text)
	}
	// v2 drops the bot (confirmed), then restoring v1 brings it back.
	without := map[string]any{"template": teamTemplate("coder").WithoutBots(), "original_id": "team"}
	_, shown, _ = desk.send(t, http.MethodPut, "/v1/focus/templates/team", without, nil)
	without["bot_changes"], without["base_version"] = shown["bot_changes"], shown["base_version"]
	if code, _, text := desk.send(t, http.MethodPut, "/v1/focus/templates/team", without, nil); code != http.StatusOK {
		t.Fatalf("save without bot: %d %s", code, text)
	}
	code, shown, text = desk.send(t, http.MethodPost, "/v1/focus/templates/team/versions/1/restore", nil, nil)
	if code != http.StatusConflict || shown["code"] != focusBotChangesUnconfirmed {
		t.Fatalf("unconfirmed restore: %d %s", code, text)
	}
	if code, out, text := desk.send(t, http.MethodPost, "/v1/focus/templates/team/versions/1/restore", map[string]any{}, notDesk); code != http.StatusForbidden || out["code"] != focusBotsDeskOnly {
		t.Fatalf("remote restore: %d %s", code, text)
	}
	confirm := map[string]any{"bot_changes": shown["bot_changes"], "base_version": shown["base_version"]}
	if code, _, text := desk.send(t, http.MethodPost, "/v1/focus/templates/team/versions/1/restore", confirm, nil); code != http.StatusOK {
		t.Fatalf("confirmed restore: %d %s", code, text)
	}
	tpl, _ := focuspipeline.FindTemplate(dir, "team")
	if !tpl.NamesBots() {
		t.Fatalf("restored = %+v", tpl)
	}
}

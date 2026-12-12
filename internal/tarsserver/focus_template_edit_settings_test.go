package tarsserver

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/llm"
	"github.com/rs/zerolog"
)

// A template's web_ui and blueprint settings are not part of what the model
// writes: a draft takes them from the server's copy of the template.

// draftStagesJSON is a model answer's stages; none of the answers below say
// anything about the settings unless the test is about that.
const draftStagesJSON = `"stages":[{"id":"plan"},{"id":"make","kind":"build","instructions":"Make it small."},{"id":"check","kind":"review"}]`

func settingsTemplate(id string, webUI, blueprint bool) focuspipeline.Template {
	return focuspipeline.Template{
		ID: id, Name: "Mine", WebUI: webUI, Blueprint: blueprint,
		Stages: []focuspipeline.TemplateStage{{ID: focuspipeline.StagePlan}, {ID: "make", Kind: focuspipeline.StageBuild}},
	}
}

func draftBody(t *testing.T, baseID string, draft *focuspipeline.Template) string {
	t.Helper()
	raw, err := json.Marshal(focusTemplateDraftRequest{Request: "make smaller things", BaseID: baseID, Draft: draft})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestFocusTemplateDraft_KeepsSettings(t *testing.T) {
	const silent = `{"action":"save","name":"Mine",` + draftStagesJSON + `,"summary":"s"}`
	const namedSilent = `{"action":"save","id":"fresh","name":"Fresh",` + draftStagesJSON + `,"summary":"s"}`
	const turnsOff = `{"action":"save","name":"Mine","web_ui":false,"blueprint":false,` + draftStagesJSON + `,"summary":"s"}`
	const turnsOn = `{"action":"save","name":"Mine","web_ui":true,"blueprint":true,` + draftStagesJSON + `,"summary":"s"}`
	const newTurnsOn = `{"action":"save","id":"fresh","name":"Fresh","web_ui":true,"blueprint":true,` + draftStagesJSON + `,"summary":"s"}`

	mine := func(webUI, blueprint bool) *focuspipeline.Template {
		tpl := settingsTemplate("mine", webUI, blueprint)
		return &tpl
	}
	fresh := func(webUI, blueprint bool) *focuspipeline.Template {
		tpl := settingsTemplate("fresh", webUI, blueprint)
		return &tpl
	}
	cases := []struct {
		name                 string
		saved                *focuspipeline.Template // the user template on disk
		baseID               string
		draft                *focuspipeline.Template // the unsaved draft being refined
		answer               string
		wantWebUI, wantBluep bool
	}{
		{name: "copy of the built-in web app", baseID: focuspipeline.WebAppTemplateID, answer: silent, wantWebUI: true, wantBluep: true},
		{name: "copy of a built-in with neither", baseID: "writing", answer: silent},
		{name: "user template with web_ui", saved: mine(true, false), baseID: "mine", answer: silent, wantWebUI: true},
		{name: "user template with blueprint", saved: mine(false, true), baseID: "mine", answer: silent, wantBluep: true},
		{name: "user template with neither", saved: mine(false, false), baseID: "mine", answer: silent},
		{name: "new template", answer: namedSilent},
		{name: "the model cannot turn them off", saved: mine(true, true), baseID: "mine", answer: turnsOff, wantWebUI: true, wantBluep: true},
		{name: "the model cannot turn them on", saved: mine(false, false), baseID: "mine", answer: turnsOn},
		{name: "the model cannot turn them on in a new template", answer: newTurnsOn},
		{name: "refining a draft of a new template keeps the draft's", draft: fresh(true, true), answer: namedSilent, wantWebUI: true, wantBluep: true},
		{name: "refining an edit: the saved template wins when the draft lost them", saved: mine(true, true), baseID: "mine", draft: mine(false, false), answer: silent, wantWebUI: true, wantBluep: true},
		{name: "refining an edit: the saved template wins when the draft adds them", saved: mine(false, false), baseID: "mine", draft: mine(true, true), answer: silent},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, _, dir := newFocusTemplateEditFixture(t, &sequencedChatClient{responses: []llm.ChatResponse{chatResponse(tc.answer)}})
			if tc.saved != nil {
				if _, err := focuspipeline.SaveTemplate(dir, "", *tc.saved); err != nil {
					t.Fatal(err)
				}
			}
			rec := focusRequest(t, h, http.MethodPost, "/v1/focus/templates/draft", draftBody(t, tc.baseID, tc.draft), true)
			if rec.Code != http.StatusOK {
				t.Fatalf("draft: %d %s", rec.Code, rec.Body.String())
			}
			var resp focusTemplateDraftResponse
			decodeInto(t, rec, &resp)
			got := resp.Template
			if got == nil || got.WebUI != tc.wantWebUI || got.Blueprint != tc.wantBluep {
				t.Fatalf("template = %+v, want web_ui %v, blueprint %v", got, tc.wantWebUI, tc.wantBluep)
			}
			// Everything else is still the model's, and a draft never
			// claims to be built in or read from a file.
			if got.Description != "" || len(got.Stages) != 3 || got.Stages[1].Instructions != "Make it small." || got.Builtin || got.Source != "" {
				t.Fatalf("template = %+v", got)
			}
		})
	}
}

// The whole route for a copy of the built-in web app template: draft,
// refine, save, read back from disk, list, start a pipeline.
func TestFocusTemplateEdit_WebAppCopyStartsTheSamePipeline(t *testing.T) {
	const first = `{"action":"save","id":"webapp","name":"My web app",` + draftStagesJSON + `,"summary":"s"}`
	const second = `{"action":"save","id":"webapp-custom","name":"My small web app",` + draftStagesJSON + `,"summary":"s"}`
	f := newWorktreeFixture(t)
	router := focusTemplateEditRouter(t, &sequencedChatClient{responses: []llm.ChatResponse{chatResponse(first), chatResponse(second)}})
	edit := newFocusTemplateEditHandler(f.store, router, zerolog.Nop(), nil)
	focus := newFocusPipelineHandler(f.store, f.c, nil, zerolog.Nop())

	var resp focusTemplateDraftResponse
	decodeInto(t, focusRequest(t, edit, http.MethodPost, "/v1/focus/templates/draft", draftBody(t, focuspipeline.WebAppTemplateID, nil), true), &resp)
	if resp.Template == nil || !resp.CopiedFromBuiltin {
		t.Fatalf("draft = %+v", resp)
	}
	refined := draftBody(t, focuspipeline.WebAppTemplateID, resp.Template)
	resp = focusTemplateDraftResponse{}
	decodeInto(t, focusRequest(t, edit, http.MethodPost, "/v1/focus/templates/draft", refined, true), &resp)
	if resp.Template == nil || resp.Template.ID != "webapp-custom" || resp.Template.Name != "My small web app" {
		t.Fatalf("refined draft = %+v", resp)
	}

	body, err := json.Marshal(map[string]any{"template": resp.Template})
	if err != nil {
		t.Fatal(err)
	}
	rec := focusRequest(t, edit, http.MethodPut, "/v1/focus/templates/webapp-custom", string(body), true)
	var saved focuspipeline.Template
	decodeInto(t, rec, &saved)
	if rec.Code != http.StatusOK || !saved.WebUI || !saved.Blueprint {
		t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
	}
	dir := filepath.Join(f.store.WorkspaceDir(), focuspipeline.TemplateDirName)
	if tpl, ok := focuspipeline.FindTemplate(dir, "webapp-custom"); !ok || !tpl.WebUI || !tpl.Blueprint || tpl.Builtin {
		t.Fatalf("template on disk = %+v %v", tpl, ok)
	}
	var listed struct {
		Templates []focuspipeline.Template `json:"templates"`
	}
	decodeInto(t, focusRequest(t, focus, http.MethodGet, "/v1/focus/templates", "", false), &listed)
	if last := listed.Templates[len(listed.Templates)-1]; last.ID != "webapp-custom" || !last.WebUI || !last.Blueprint {
		t.Fatalf("listed = %+v", last)
	}

	var created struct {
		Pipeline focuspipeline.Pipeline `json:"pipeline"`
	}
	rec = focusRequest(t, focus, http.MethodPost, "/v1/focus/pipelines", `{"goal":"a book list","cwd":`+jsonString(f.repo)+`,"template":"webapp-custom"}`, true)
	decodeInto(t, rec, &created)
	p := created.Pipeline
	if rec.Code != http.StatusCreated || p.Template != "webapp-custom" || !p.WebUI || !p.Blueprint {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	// What the settings are for: the plan is asked for as a blueprint, and
	// on a desk with the CLI for scripted browser checks.
	p.BrowserCheck = focuspipeline.BrowserCheckCLIName
	if g := focuspipeline.Guidance(p); !strings.Contains(g, `"not_now"`) || !strings.Contains(g, "Scripted browser checks") {
		t.Fatalf("plan guidance:\n%s", g)
	}
}

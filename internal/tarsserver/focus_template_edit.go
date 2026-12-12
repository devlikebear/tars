package tarsserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/llm"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/devlikebear/tars/internal/session"
	"github.com/rs/zerolog"
)

// Natural-language focus template editing (ADR §4.1 follow-up):
//
//	POST   /v1/focus/templates/draft   {request, base_id?, draft?} → {action, template?, original_id?, summary, warnings?, copied_from_builtin?, bot_changes?, base_version?}
//	PUT    /v1/focus/templates/{id}    {template, original_id?, base_version?, bot_changes?} → the saved template
//	DELETE /v1/focus/templates/{id}                                 → {deleted: true}
//
// The draft route only asks an LLM for a proposal and validates it; it
// never writes a file. The user reviews the draft (the console shows a
// preview), then PUT or DELETE actually changes
// <workspace>/focus-templates/. Editing a built-in template always drafts
// a copy under a new id — a built-in template is never replaced or
// deleted. All three routes need the admin token, like starting a
// pipeline in a folder (focus_pipeline.go's create).
//
// Which bot does a stage (focuspipeline/template_bots.go) is never the
// model's choice: it is not shown any, and a draft takes them from the saved
// base template. A save that changes one, and a delete of a template that
// names one, need focusBotsAtDesk. Such a save must also send back the exact
// changes the person was shown and the version of the template they were
// shown for, or it is 409 bot_changes_unconfirmed: a client that does not
// know the field would otherwise remove a bot by leaving it out. A save that
// changes no bot works as it always has.
type focusTemplateEditAPI struct {
	sessions *session.Store
	router   llm.Router
	logger   zerolog.Logger
	// proposer proposes and applies template edits from evidence
	// (focus_template_proposals.go); nil answers its routes 503.
	proposer *templateProposer
}

func newFocusTemplateEditHandler(sessions *session.Store, router llm.Router, logger zerolog.Logger, proposer *templateProposer) http.Handler {
	api := &focusTemplateEditAPI{sessions: sessions, router: router, logger: logger, proposer: proposer}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/focus/templates/draft", api.draft)
	mux.HandleFunc("PUT /v1/focus/templates/{id}", api.save)
	mux.HandleFunc("DELETE /v1/focus/templates/{id}", api.delete)
	mux.HandleFunc("GET /v1/focus/templates/{id}/versions", api.versions)
	mux.HandleFunc("POST /v1/focus/templates/{id}/versions/{n}/restore", api.restore)
	mux.HandleFunc("GET /v1/focus/templates/proposals", api.proposals)
	mux.HandleFunc("POST /v1/focus/templates/proposals/{id}/apply", api.applyProposal)
	mux.HandleFunc("POST /v1/focus/templates/proposals/{id}/dismiss", api.dismissProposal)
	mux.HandleFunc("POST /v1/focus/templates/proposals/{id}/rollback", api.rollbackProposal)
	mux.HandleFunc("PUT /v1/focus/templates/{id}/auto-apply", api.autoApply)
	mux.HandleFunc("PUT /v1/focus/template-default", api.setDefaultTemplate)
	return mux
}

func (a *focusTemplateEditAPI) dir() string { return focusTemplateDir(a.sessions) }

type focusTemplateDraftRequest struct {
	// Request is the natural-language instruction: what to create, change
	// or remove.
	Request string `json:"request"`
	// BaseID is the template being edited or deleted; empty asks for a
	// new template.
	BaseID string `json:"base_id,omitempty"`
	// Draft, when set, is a previous draft response's template: a
	// follow-up refinement ("make the review stage stricter") adjusts it
	// instead of BaseID's saved template. Its settings (web_ui,
	// blueprint) count only without a BaseID (focusTemplateDraftStart).
	Draft *focuspipeline.Template `json:"draft,omitempty"`
}

type focusTemplateDraftResponse struct {
	// Action is "save" (Template holds the proposed template) or
	// "delete" (OriginalID names what would be removed).
	Action            string                  `json:"action"`
	Template          *focuspipeline.Template `json:"template,omitempty"`
	OriginalID        string                  `json:"original_id,omitempty"`
	Summary           string                  `json:"summary,omitempty"`
	Warnings          []string                `json:"warnings,omitempty"`
	CopiedFromBuiltin bool                    `json:"copied_from_builtin,omitempty"`
	// BotChanges is what saving (or deleting) would do to the stages' bots,
	// for the person to confirm, and BaseVersion the saved template it was
	// worked out from. Both are left out when no bot changes.
	BotChanges  []focuspipeline.BotChange `json:"bot_changes,omitempty"`
	BaseVersion string                    `json:"base_version,omitempty"`
}

const focusTemplateDraftSystemPrompt = `You edit TARS focus-mode pipeline templates from a natural-language request.
Return only a json object, no prose and no code fence: {"action":"save"|"delete","id":"...","name":"...","description":"...","stages":[{"id":"...","kind":"plan|build|review|pr|pr_review|merge","label":"...","instructions":"...","fix_instructions":"..."}],"summary":"one sentence of what changed"}.
Rules: the first stage must have id "plan" and kind "plan". A stage's kind is one of plan, build, review, pr, pr_review, merge; omit kind only when the id already is one of those words. The kinds plan, pr, pr_review and merge may each appear at most once and must keep their own id as their id; build and review may repeat under any other lower-case id. Ids are lower-case ASCII letters, digits, "_" or "-", at most 32 characters, and unique within the template. At most 12 stages total. instructions and fix_instructions must never contain the text "<focus-" or "</focus-". Never call a tool, never claim you ran one, and never describe taking an action outside this json object.
Action "delete" removes an existing template: set id to the one being deleted and omit name, description and stages.
Action "save" creates a new template or replaces the "base" given to you; when "base" is a built-in template (its "builtin" field is true), you may not reuse its id — choose a new one, since built-in templates are never changed in place. When a "previous_draft" is given, refine that draft instead of starting over.`

// requireFocusTemplateAdmin writes the 403 all three routes share and
// reports false when the caller is not admin, so each handler can just
// "if !requireFocusTemplateAdmin(w, r) { return }" instead of repeating
// the check and its message.
func requireFocusTemplateAdmin(w http.ResponseWriter, r *http.Request) bool {
	if serverauth.RoleFromRequest(r) == serverauth.RoleAdmin {
		return true
	}
	writeJSON(w, http.StatusForbidden, map[string]string{"error": "editing focus templates needs the admin token"})
	return false
}

func (a *focusTemplateEditAPI) draft(w http.ResponseWriter, r *http.Request) {
	if !requireFocusTemplateAdmin(w, r) {
		return
	}
	var req focusTemplateDraftRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	request := strings.TrimSpace(req.Request)
	if request == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "request is required"})
		return
	}
	if a.router == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "no LLM configured for template drafting"})
		return
	}
	dir := a.dir()
	templates, _ := focuspipeline.LoadTemplates(dir)
	var base *focuspipeline.Template
	baseID := strings.TrimSpace(req.BaseID)
	if baseID != "" {
		for i := range templates {
			if templates[i].ID == baseID {
				base = &templates[i]
				break
			}
		}
		if base == nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "template not found"})
			return
		}
	}
	// The base and its version come from one read, so a save that follows
	// is about the template this draft was made from.
	version := ""
	if base != nil && !base.Builtin {
		saved, at, err := focuspipeline.SavedTemplate(dir, base.ID)
		if err != nil || at == "" {
			writeJSON(w, http.StatusConflict, map[string]string{"error": focuspipeline.ErrTemplateChanged.Error()})
			return
		}
		base, version = &saved, at
	}
	resp, err := draftFocusTemplateWithLLM(r.Context(), a.router, req, request, dir, templates, base)
	if err != nil {
		if errors.Is(err, errFocusTemplateDraftInvalid) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	if len(resp.BotChanges) > 0 {
		resp.BaseVersion = version
	}
	writeJSON(w, http.StatusOK, resp)
}

type focusTemplateSaveRequest struct {
	Template focuspipeline.Template `json:"template"`
	// OriginalID is the template being replaced (a draftFocusTemplateWithLLM
	// response's original_id); empty saves a new template.
	OriginalID string `json:"original_id,omitempty"`
	// BotChanges and BaseVersion confirm a change of bots, as the draft (or
	// the 409) gave them. Not needed when no bot changes.
	BotChanges  []focuspipeline.BotChange `json:"bot_changes,omitempty"`
	BaseVersion string                    `json:"base_version,omitempty"`
}

// writeTemplateError answers a save or delete that was refused.
func writeTemplateError(w http.ResponseWriter, err error) {
	var refused *focusBotError
	switch {
	case errors.As(err, &refused):
		writeJSON(w, refused.status, refused.body())
	case errors.Is(err, focuspipeline.ErrTemplateInTheWay):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error(), "code": focusTemplateInTheWay})
	case errors.Is(err, focuspipeline.ErrTemplateChanged):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	}
}

func (a *focusTemplateEditAPI) save(w http.ResponseWriter, r *http.Request) {
	if !requireFocusTemplateAdmin(w, r) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	var req focusTemplateSaveRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	tpl := req.Template
	if strings.TrimSpace(tpl.ID) == "" {
		tpl.ID = id
	} else if strings.TrimSpace(tpl.ID) != id {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the path id and the template's id must match"})
		return
	}
	saved, err := focuspipeline.SaveTemplateWith(a.dir(), req.OriginalID, tpl, func(edit focuspipeline.BotEdit) error {
		if refused := focusBotsAtDesk(r); refused != nil {
			return refused
		}
		if req.BaseVersion != edit.Version || !slices.Equal(req.BotChanges, edit.Changes) {
			return &focusBotError{
				status: http.StatusConflict, code: focusBotChangesUnconfirmed, edit: &edit,
				text: "saving this would change which bots do the stages; look at the changes and confirm them first",
			}
		}
		return nil
	})
	if err != nil {
		writeTemplateError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (a *focusTemplateEditAPI) delete(w http.ResponseWriter, r *http.Request) {
	if !requireFocusTemplateAdmin(w, r) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	err := focuspipeline.DeleteTemplateWith(a.dir(), id, func(focuspipeline.BotEdit) error {
		if refused := focusBotsAtDesk(r); refused != nil {
			return refused
		}
		return nil
	})
	if err != nil {
		writeTemplateError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

// errFocusTemplateDraftInvalid marks a draft that is still not a valid,
// savable (or deletable) template after one retry — the caller's request
// was understood but the result fails Template.Validate or the id rules,
// so a 400 (not a 502) is the right answer.
var errFocusTemplateDraftInvalid = errors.New("focus template draft: invalid")

// focusTemplateLLMDraft is the json object the model is asked to return:
// only what a draft may change. A template's settings (web_ui, blueprint)
// and its stages' bots are left out on purpose, so a model can neither drop
// nor set them — focusTemplateDraftStart and KeepBots carry them over
// instead.
type focusTemplateLLMDraft struct {
	Action      string                  `json:"action"`
	ID          string                  `json:"id"`
	Name        string                  `json:"name"`
	Description string                  `json:"description"`
	Stages      []focusTemplateLLMStage `json:"stages"`
	Summary     string                  `json:"summary"`
}

// focusTemplateLLMStage is a stage as the model writes it. A field added to
// a template stage later is not the model's until it is added here too.
type focusTemplateLLMStage struct {
	ID              focuspipeline.StageID `json:"id"`
	Kind            focuspipeline.StageID `json:"kind"`
	Label           string                `json:"label"`
	Instructions    string                `json:"instructions"`
	FixInstructions string                `json:"fix_instructions"`
}

func (d focusTemplateLLMDraft) templateStages() []focuspipeline.TemplateStage {
	out := make([]focuspipeline.TemplateStage, 0, len(d.Stages))
	for _, s := range d.Stages {
		out = append(out, focuspipeline.TemplateStage{
			ID: s.ID, Kind: s.Kind, Label: s.Label, Instructions: s.Instructions, FixInstructions: s.FixInstructions,
		})
	}
	return out
}

// draftFocusTemplateWithLLM asks the model for one draft, retrying once
// with the previous failure's message when the response cannot be decoded
// or does not pass normalizeFocusTemplateDraft. The call never allows the
// model to use a tool: ToolChoiceNone, an empty Claude Code harness tool
// list, and the read-only "plan" permission mode, mirroring
// internal/computeruse's decision-only calls.
func draftFocusTemplateWithLLM(
	ctx context.Context,
	router llm.Router,
	req focusTemplateDraftRequest,
	request, dir string,
	templates []focuspipeline.Template,
	base *focuspipeline.Template,
) (focusTemplateDraftResponse, error) {
	client, _, err := router.ClientFor(llm.RoleChatMain)
	if err != nil {
		return focusTemplateDraftResponse{}, fmt.Errorf("focus template draft: %w", err)
	}
	ids := make([]string, 0, len(templates))
	for _, t := range templates {
		ids = append(ids, t.ID)
	}
	basePayload := map[string]any{"request": request, "existing_ids": ids}
	if base != nil {
		basePayload["base"] = base.WithoutBots()
	}
	if req.Draft != nil {
		basePayload["previous_draft"] = req.Draft.WithoutBots()
	}

	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		payload := basePayload
		if attempt > 0 && lastErr != nil {
			retry := map[string]any{}
			for k, v := range basePayload {
				retry[k] = v
			}
			retry["previous_attempt_error"] = lastErr.Error()
			payload = retry
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			return focusTemplateDraftResponse{}, fmt.Errorf("focus template draft: encode request: %w", err)
		}
		messages := []llm.ChatMessage{
			{Role: "system", Content: focusTemplateDraftSystemPrompt},
			{Role: "user", Content: string(raw)},
		}
		callCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
		resp, err := client.Chat(callCtx, messages, llm.ChatOptions{
			ToolChoice:               llm.ToolChoiceNone(),
			ResponseFormat:           &llm.ResponseFormat{Type: llm.ResponseFormatJSONObject},
			ClaudeCodePermissionMode: "plan",
			ClaudeCodeHarness:        &llm.ClaudeCodeHarnessOptions{Tools: []string{}, SafeMode: true, StrictMCP: true, DisableChrome: true, MaxTurns: 1},
		})
		cancel()
		if err != nil {
			return focusTemplateDraftResponse{}, fmt.Errorf("focus template draft: %w", err)
		}
		if len(resp.Message.ToolCalls) > 0 || len(resp.ProviderExecutedTools) > 0 {
			return focusTemplateDraftResponse{}, fmt.Errorf("focus template draft: the model attempted to use a tool")
		}
		var llmDraft focusTemplateLLMDraft
		if err := json.Unmarshal([]byte(extractJSONObjectText(resp.Message.Content)), &llmDraft); err != nil {
			lastErr = fmt.Errorf("decode draft: %w", err)
			continue
		}
		result, verr := normalizeFocusTemplateDraft(dir, templates, base, req.Draft, llmDraft)
		if verr != nil {
			lastErr = verr
			continue
		}
		return result, nil
	}
	return focusTemplateDraftResponse{}, fmt.Errorf("%w: %v", errFocusTemplateDraftInvalid, lastErr)
}

// normalizeFocusTemplateDraft turns the model's json object into a
// focusTemplateDraftResponse, validating a "save" action with
// focuspipeline.PrepareTemplateSave (no file is written) and a "delete"
// action against the loaded templates. Editing a built-in template always
// assigns a new id — base.Builtin is never the originalID a save reports.
func normalizeFocusTemplateDraft(dir string, templates []focuspipeline.Template, base, previous *focuspipeline.Template, d focusTemplateLLMDraft) (focusTemplateDraftResponse, error) {
	action := strings.ToLower(strings.TrimSpace(d.Action))
	id := strings.TrimSpace(d.ID)
	if id == "" && base != nil {
		id = base.ID
	}
	switch action {
	case "delete":
		return normalizeFocusTemplateDeleteDraft(templates, id, d.Summary)
	case "save":
		return normalizeFocusTemplateSaveDraft(dir, templates, base, previous, id, d)
	default:
		return focusTemplateDraftResponse{}, fmt.Errorf("action must be save or delete, got %q", d.Action)
	}
}

// normalizeFocusTemplateDeleteDraft validates a "delete" action's id
// against the loaded templates: known, and not a built-in.
func normalizeFocusTemplateDeleteDraft(templates []focuspipeline.Template, id, summary string) (focusTemplateDraftResponse, error) {
	if id == "" {
		return focusTemplateDraftResponse{}, fmt.Errorf("delete needs an id")
	}
	found, builtin := false, false
	var target focuspipeline.Template
	for _, t := range templates {
		if t.ID == id {
			found, builtin, target = true, t.Builtin, t
		}
	}
	if !found {
		return focusTemplateDraftResponse{}, fmt.Errorf("id %q not found", id)
	}
	if builtin {
		return focusTemplateDraftResponse{}, fmt.Errorf("id %q is a built-in template and cannot be deleted", id)
	}
	return focusTemplateDraftResponse{
		Action: "delete", OriginalID: id, Summary: strings.TrimSpace(summary),
		BotChanges: focuspipeline.BotChanges(target, focuspipeline.Template{}),
	}, nil
}

// focusTemplateDraftStart is the template a "save" draft starts from, before
// the model's id, name, description and stages replace its own: whatever the
// model does not write (web_ui, blueprint, any template setting added later)
// stays as it was. PrepareTemplateSave clears Builtin and Source.
//
// The base wins over the draft being refined. The base is the server's own
// copy, read for this request; the previous draft went through the client,
// and no step of drafting changes a setting, so where they differ the draft
// is the stale or altered one. Only a draft of a new template has no base:
// then its own settings are kept.
func focusTemplateDraftStart(base, previous *focuspipeline.Template) focuspipeline.Template {
	switch {
	case base != nil:
		return *base
	case previous != nil:
		return *previous
	default:
		return focuspipeline.Template{}
	}
}

// normalizeFocusTemplateSaveDraft validates a "save" action with
// focuspipeline.PrepareTemplateSave (no file is written), copying rather
// than replacing when base is a built-in template.
func normalizeFocusTemplateSaveDraft(dir string, templates []focuspipeline.Template, base, previous *focuspipeline.Template, id string, d focusTemplateLLMDraft) (focusTemplateDraftResponse, error) {
	tpl := focusTemplateDraftStart(base, previous)
	tpl.ID, tpl.Name, tpl.Description, tpl.Stages = id, d.Name, d.Description, d.templateStages()
	originalID, copied := "", false
	if base != nil {
		originalID = base.ID
		if base.Builtin {
			originalID, copied = "", true
			if tpl.ID == "" || tpl.ID == base.ID {
				tpl.ID = uniqueFocusTemplateID(templates, base.ID)
			}
		}
	}
	saved, err := focuspipeline.PrepareTemplateSave(dir, originalID, tpl)
	if err != nil {
		return focusTemplateDraftResponse{}, err
	}
	// Only the server's own copy of the base says which bots do the stages;
	// the previous draft came through the client. Worked out again on every
	// draft, so a removed bot is still listed after a refinement. After
	// PrepareTemplateSave, which trims the ids the stages are matched by.
	var botBase focuspipeline.Template
	if base != nil {
		botBase = *base
	}
	saved = saved.KeepBots(botBase)
	replaces := botBase
	if base != nil && base.Builtin {
		replaces = focuspipeline.Template{} // a copy replaces nothing
	}
	var warnings []string
	if copied {
		warnings = append(warnings, fmt.Sprintf("%q is a built-in template, so the edit was saved as a new template %q instead of replacing it.", base.ID, saved.ID))
	}
	return focusTemplateDraftResponse{
		Action: "save", Template: &saved, OriginalID: originalID,
		Summary: strings.TrimSpace(d.Summary), Warnings: warnings, CopiedFromBuiltin: copied,
		BotChanges: focuspipeline.BotChanges(replaces, saved),
	}, nil
}

// uniqueFocusTemplateID returns an id derived from base that none of
// templates already use, for a draft that must copy rather than replace a
// built-in template.
func uniqueFocusTemplateID(templates []focuspipeline.Template, base string) string {
	taken := map[string]bool{}
	for _, t := range templates {
		taken[t.ID] = true
	}
	clamp := func(id string) string {
		if len(id) <= 32 {
			return id
		}
		return id[:32]
	}
	candidate := clamp(base + "-custom")
	for n := 2; taken[candidate]; n++ {
		candidate = clamp(fmt.Sprintf("%s-custom-%d", base, n))
	}
	return candidate
}

// extractJSONObjectText pulls a json object out of s, tolerating a
// ```json-fenced block or stray text around it the model added despite
// being asked not to.
func extractJSONObjectText(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		s = strings.TrimPrefix(s, "```")
		if nl := strings.IndexByte(s, '\n'); nl >= 0 {
			head := strings.TrimSpace(s[:nl])
			if head == "" || strings.EqualFold(head, "json") {
				s = s[nl+1:]
			}
		}
		if idx := strings.LastIndex(s, "```"); idx >= 0 {
			s = s[:idx]
		}
		s = strings.TrimSpace(s)
	}
	if start := strings.IndexByte(s, '{'); start > 0 {
		s = s[start:]
	}
	if end := strings.LastIndexByte(s, '}'); end >= 0 && end < len(s)-1 {
		s = s[:end+1]
	}
	return strings.TrimSpace(s)
}

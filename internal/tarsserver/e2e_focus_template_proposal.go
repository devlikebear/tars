//go:build e2e

package tarsserver

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"

	"github.com/devlikebear/tars/internal/focuspipeline"
)

// init registers POST /v1/e2e/focus/template-proposal, which only exists in
// a `-tags e2e` build: a spec cannot run a real task to its end just to
// collect evidence, so the route writes one ended task's evidence for a
// template and runs the proposer's check on it at once (phase 3b).
func init() {
	e2eRouteHooks = append(e2eRouteHooks, registerE2ETemplateProposalRoute)
}

type e2eTemplateProposalRequest struct {
	Template string `json:"template"`
	Session  string `json:"session"`
	Goal     string `json:"goal"`
}

func registerE2ETemplateProposalRoute(mux *http.ServeMux, deps e2eRouteDeps) {
	tp := deps.TemplateProposals
	if mux == nil || tp == nil {
		return
	}
	mux.HandleFunc("/v1/e2e/focus/template-proposal", func(w http.ResponseWriter, r *http.Request) {
		if !requireMethod(w, r, http.MethodPost) {
			return
		}
		var req e2eTemplateProposalRequest
		if !decodeJSONBody(w, r, &req) {
			return
		}
		tpl, ok := focuspipeline.FindTemplate(tp.templatesDir(), req.Template)
		if !ok || tp.llm == nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unknown template or no model"})
			return
		}
		ev := focuspipeline.TemplateEvidence{
			SessionID: req.Session, Template: tp.currentRef(tpl), Goal: req.Goal,
			End: focuspipeline.EvidenceEndMerged, Ended: tp.now(), Retries: 2,
			Items: []focuspipeline.TemplateEvidenceItem{
				{ID: "E1", Kind: focuspipeline.TemplateEvidenceCIFailure, Stage: "review", Check: "windows-test"},
				{ID: "E2", Kind: focuspipeline.TemplateEvidenceRetries, Stage: "review", Count: 2},
			},
		}
		dir := templateEvidenceDir(tp.workspace, tpl.ID)
		raw, _ := json.Marshal(ev)
		if dir == "" || !evidenceFilePattern.MatchString(req.Session) || os.MkdirAll(dir, 0o755) != nil ||
			os.WriteFile(filepath.Join(dir, req.Session+".json"), raw, 0o600) != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "cannot write the evidence"})
			return
		}
		tp.check(r.Context(), tpl.ID)
		book, err := tp.store().Read()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"pending": book.PendingFor(tpl.ID)})
	})
}

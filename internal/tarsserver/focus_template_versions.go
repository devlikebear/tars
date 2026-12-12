package tarsserver

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/devlikebear/tars/internal/focuspipeline"
)

// Template versions (focuspipeline/template_versions.go,
// docs/decisions/focus-first-autonomy.md §7a):
//
//	GET  /v1/focus/templates/{id}/versions               → {id, builtin, current, hash, versions: newest first, each with stats?}
//	POST /v1/focus/templates/{id}/versions/{n}/restore   {base_version?, bot_changes?} → {template, version}
//
// Reading needs a user token, like the template list. Restoring is a save
// (admin, and a change of bots needs the desk and the same confirmation as
// PUT). A built-in template reports one unstored entry, version 0 with the
// binary's hash, and cannot be restored.

type focusTemplateVersionView struct {
	focuspipeline.TemplateVersion
	Current bool `json:"current,omitempty"`
	// Stats are the numbers of the ended tasks that ran this version
	// (focus_template_evidence.go); nil when none has.
	Stats *focuspipeline.TemplateVersionStats `json:"stats,omitempty"`
}

func (a *focusTemplateEditAPI) versions(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	tpl, ok := focuspipeline.FindTemplate(a.dir(), id)
	if !ok || id == "" {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown focus template"})
		return
	}
	hash := focuspipeline.TemplateHash(tpl)
	stats := focuspipeline.TemplateStats(readTemplateEvidence(a.sessions.WorkspaceDir(), tpl.ID))
	if tpl.Builtin {
		// One row per build the template ran in, this build's first.
		out := []focusTemplateVersionView{{
			TemplateVersion: focuspipeline.TemplateVersion{Hash: hash, Reason: focuspipeline.VersionBuiltin},
			Current:         true,
		}}
		for i := range stats {
			row := stats[i]
			if row.Version != 0 {
				continue
			}
			if row.Hash == hash {
				out[0].Stats = &row
				continue
			}
			out = append(out, focusTemplateVersionView{
				TemplateVersion: focuspipeline.TemplateVersion{Hash: row.Hash, Reason: focuspipeline.VersionBuiltin},
				Stats:           &row,
			})
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"id": tpl.ID, "builtin": true, "current": 0, "hash": hash, "versions": out,
		})
		return
	}
	recorded, err := focuspipeline.TemplateVersions(a.dir(), tpl.ID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	current := focuspipeline.CurrentTemplateVersion(a.dir(), tpl)
	out := make([]focusTemplateVersionView, 0, len(recorded))
	byVersion := map[int]*focuspipeline.TemplateVersionStats{}
	var unrecorded []focuspipeline.TemplateVersionStats
	for i := range stats {
		if stats[i].Version == 0 {
			unrecorded = append(unrecorded, stats[i])
			continue
		}
		byVersion[stats[i].Version] = &stats[i]
	}
	for _, v := range slices.Backward(recorded) {
		out = append(out, focusTemplateVersionView{TemplateVersion: v, Current: v.N == current, Stats: byVersion[v.N]})
	}
	// Tasks from before versions were recorded: one row, no version.
	if len(unrecorded) > 0 {
		all := unrecorded[0]
		retries := all.MeanRetries * float64(all.Tasks)
		for _, row := range unrecorded[1:] {
			all.Tasks += row.Tasks
			all.Merged += row.Merged
			all.Finished += row.Finished
			all.Stopped += row.Stopped
			all.GoalEnded += row.GoalEnded
			all.Criticals += row.Criticals
			retries += row.MeanRetries * float64(row.Tasks)
		}
		all.Hash, all.MeanRetries = "", retries/float64(all.Tasks)
		out = append(out, focusTemplateVersionView{Stats: &all})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": tpl.ID, "builtin": false, "current": current, "hash": hash, "versions": out,
	})
}

type focusTemplateRestoreRequest struct {
	BotChanges  []focuspipeline.BotChange `json:"bot_changes,omitempty"`
	BaseVersion string                    `json:"base_version,omitempty"`
}

func (a *focusTemplateEditAPI) restore(w http.ResponseWriter, r *http.Request) {
	if !requireFocusTemplateAdmin(w, r) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	n, err := strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(r.PathValue("n")), "v"))
	if err != nil || n < 1 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the version must be a number from 1"})
		return
	}
	var req focusTemplateRestoreRequest
	if r.ContentLength != 0 && !decodeJSONBody(w, r, &req) {
		return
	}
	saved, version, err := focuspipeline.RestoreTemplateVersion(a.dir(), id, n, func(edit focuspipeline.BotEdit) error {
		if refused := focusBotsAtDesk(r); refused != nil {
			return refused
		}
		if req.BaseVersion != edit.Version || !slices.Equal(req.BotChanges, edit.Changes) {
			return &focusBotError{
				status: http.StatusConflict, code: focusBotChangesUnconfirmed, edit: &edit,
				text: "restoring this version would change which bots do the stages; look at the changes and confirm them first",
			}
		}
		return nil
	})
	if errors.Is(err, focuspipeline.ErrTemplateVersionNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	if err != nil {
		writeTemplateError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"template": saved, "version": version})
}

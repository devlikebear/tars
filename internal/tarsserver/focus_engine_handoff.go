package tarsserver

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/focusprobe"
	"github.com/devlikebear/tars/internal/llmengine"
)

// A person hands a task to another engine (focus v3 phase 1,
// focuspipeline/engine_handoff.go):
//
//	POST /v1/focus/pipelines/{id}/engine        {request_id, expect_gen, to, consent?} → 202 (200 for the same request)
//	POST /v1/focus/pipelines/{id}/engine/cancel {request_id}
//
// Only an admin at this computer, never a phone. A task with bots, or one
// on a pinned tier or execution tier, keeps its path. Handing over to an
// engine of another company needs consent: the 409 consent_required says
// who receives what. The handoff is applied at the start of the next turn
// the pipeline sends after its boundary (applyDueHandoff), never during a
// turn; the new generation's first completed turn confirms it.

// focusHandoffSends is what a handoff sends to the next engine: the
// server's record, never a conversation.
var focusHandoffSends = []string{"goal", "approved_plan", "person_notes", "open_questions", "failed_attempts", "remaining_checks", "git_state", "working_tree"}

type focusEngineReserveRequest struct {
	RequestID string `json:"request_id"`
	ExpectGen int    `json:"expect_gen"`
	To        string `json:"to"`
	Consent   bool   `json:"consent,omitempty"`
}

func (a *focusAPI) engineReserve(w http.ResponseWriter, r *http.Request) {
	if !focusTierAllowed(r) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "an engine can only be chosen at this computer, with the admin token"})
		return
	}
	var req focusEngineReserveRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	req.RequestID, req.To = strings.TrimSpace(req.RequestID), strings.TrimSpace(req.To)
	if req.RequestID == "" || req.To == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "request_id and to are required"})
		return
	}
	id := r.PathValue("id")
	p, ok := a.load(w, id)
	if !ok {
		return
	}
	sess, err := a.sessions.Get(id)
	if (err == nil && strings.TrimSpace(sess.TierPin) != "") || p.ExecTier != nil {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "a task on a chosen tier keeps its tier", "code": "tier_task", "pipeline": focusView(p)})
		return
	}
	to, err := a.driver.engineReg.Check(req.To)
	if err != nil {
		status := http.StatusConflict
		if errors.Is(err, llmengine.ErrUnknownEngine) {
			status = http.StatusBadRequest
		}
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	if from := a.driver.taskVendor(p); from != to.Vendor && !req.Consent {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "handing the task to another company's engine needs consent", "code": "consent_required",
			"from_vendor": from, "to_vendor": to.Vendor, "to": to, "sends": focusHandoffSends,
		})
		return
	}
	var same bool
	next, _, err := a.store().Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		out, s, err := focuspipeline.ReserveEngine(p, req.RequestID, req.ExpectGen, req.To, a.driver.now())
		same = s
		return out, err
	})
	if err != nil {
		resp := map[string]any{"error": err.Error(), "code": reserveErrorCode(err)}
		if cur, ok, getErr := a.store().Get(id); getErr == nil && ok {
			resp["pipeline"] = focusView(cur)
		}
		writeJSON(w, reserveErrorStatus(err), resp)
		return
	}
	if req.Consent {
		if from := a.driver.taskVendor(p); from != to.Vendor {
			a.driver.recordEngineConsent(r.Context(), id, to.Vendor)
		}
	}
	if !same {
		a.driver.auditGoal(id, "engine_reserved", map[string]any{"request_id": req.RequestID, "to_ref": req.To, "expect_gen": req.ExpectGen})
	}
	status := http.StatusAccepted
	if same {
		status = http.StatusOK
	}
	writeJSON(w, status, focusView(next))
}

type focusEngineCancelRequest struct {
	RequestID string `json:"request_id"`
}

func (a *focusAPI) engineCancel(w http.ResponseWriter, r *http.Request) {
	if !focusTierAllowed(r) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "an engine can only be chosen at this computer, with the admin token"})
		return
	}
	var req focusEngineCancelRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	id := r.PathValue("id")
	if _, ok := a.load(w, id); !ok {
		return
	}
	next, _, err := a.store().Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		return focuspipeline.CancelReservation(p, req.RequestID, a.driver.now())
	})
	if err != nil {
		resp := map[string]any{"error": err.Error(), "code": reserveErrorCode(err)}
		if cur, ok, getErr := a.store().Get(id); getErr == nil && ok {
			resp["pipeline"] = focusView(cur)
		}
		writeJSON(w, http.StatusConflict, resp)
		return
	}
	a.driver.auditGoal(id, "engine_reservation_cancelled", map[string]any{"request_id": req.RequestID})
	writeJSON(w, http.StatusOK, focusView(next))
}

func reserveErrorStatus(err error) int {
	if errors.Is(err, focuspipeline.ErrReserveSame) || errors.Is(err, focuspipeline.ErrReserveBots) {
		return http.StatusBadRequest
	}
	return http.StatusConflict
}

func reserveErrorCode(err error) string {
	for code, e := range map[string]error{
		"finished": focuspipeline.ErrReserveFinished, "stale": focuspipeline.ErrReserveStale,
		"same_engine": focuspipeline.ErrReserveSame, "busy": focuspipeline.ErrReserveBusy,
		"conflict": focuspipeline.ErrReserveConflict, "not_pending": focuspipeline.ErrReserveNotPending,
		"bots": focuspipeline.ErrReserveBots,
	} {
		if errors.Is(err, e) {
			return code
		}
	}
	return ""
}

// taskEngineRef is the engine p's turns run on now: its engine, or on
// Auto the chat tier's ("" when unknown).
func (d *focusDriver) taskEngineRef(p focuspipeline.Pipeline) string {
	if ref, _ := p.TurnEngine(); ref != "" {
		return ref
	}
	if d.engines == nil {
		return ""
	}
	return d.engines.refs[d.engines.chatTier]
}

// taskVendor is the company of the engine p runs on now.
func (d *focusDriver) taskVendor(p focuspipeline.Pipeline) string {
	if e, ok := d.engineReg.Get(d.taskEngineRef(p)); ok {
		return e.Vendor
	}
	if d.engines != nil {
		return llmengine.VendorOf(d.engines.tiers[d.engines.chatTier])
	}
	return ""
}

// applyDueHandoff applies p's reserved handoff when its boundary came,
// before the turn about to run: it returns the pipeline as stored. An
// engine that cannot run now fails the handoff and the task stays where it
// was.
func (d *focusDriver) applyDueHandoff(ctx context.Context, sessionID string, p focuspipeline.Pipeline) focuspipeline.Pipeline {
	if !focuspipeline.HandoffDue(p) || d.sessions == nil {
		return p
	}
	log := d.logger.With().Str("session_id", sessionID).Logger()
	store := focusStoreFor(d.sessions)
	to := p.EngineReservation.To
	if _, err := d.engineReg.Check(to); err != nil {
		next, _, uerr := store.Update(sessionID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
			return focuspipeline.FailHandoff(p, "engine_unavailable", d.now()), nil
		})
		log.Warn().Err(err).Str("to_ref", to).Msg("focus: the reserved engine cannot run; the task stays on its engine")
		d.auditGoal(sessionID, "engine_handoff_failed", map[string]any{"to_ref": to, "reason": "engine_unavailable"})
		if uerr != nil {
			return p
		}
		return next
	}
	from := d.taskEngineRef(p)
	facts := d.handoffFacts(ctx, sessionID, p)
	next, _, err := store.Update(sessionID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		if !focuspipeline.HandoffDue(p) {
			return p, nil
		}
		return focuspipeline.ApplyHandoff(p, from, facts, d.now()), nil
	})
	if err != nil {
		log.Warn().Err(err).Msg("focus: apply the engine handoff")
		return p
	}
	log.Info().Str("from_ref", from).Str("to_ref", to).Int("gen", next.EngineGen()).Msg("focus: handed the task to another engine")
	d.auditGoal(sessionID, "engine_handed_over", map[string]any{"from_ref": from, "to_ref": to, "gen": next.EngineGen()})
	return next
}

// handoffFacts reads the working tree for a handoff: HEAD, how many
// uncommitted changes, the files changed since the task began. Anything
// it cannot read is left out.
func (d *focusDriver) handoffFacts(ctx context.Context, sessionID string, p focuspipeline.Pipeline) focuspipeline.HandoffFacts {
	var facts focuspipeline.HandoffFacts
	dir, err := d.sessions.GetCurrentDir(sessionID)
	if err != nil || strings.TrimSpace(dir) == "" {
		return facts
	}
	if head, err := focusprobe.RunGit(ctx, focusprobe.GitTimeout, dir, nil, "rev-parse", "--short=12", "HEAD"); err == nil {
		facts.Head = strings.TrimSpace(head)
	}
	if status, err := focusprobe.RunGit(ctx, focusprobe.GitTimeout, dir, nil, "status", "--porcelain"); err == nil {
		for _, line := range strings.Split(status, "\n") {
			if strings.TrimSpace(line) != "" {
				facts.Uncommitted++
			}
		}
	}
	facts.Files, _ = focusprobe.ChangedFiles(ctx, dir, p.BaseCommit)
	return facts
}

// confirmHandoff marks the handoff applied after a turn of generation gen
// completed.
func (d *focusDriver) confirmHandoff(sessionID string, gen int) {
	if d == nil || gen == 0 || d.sessions == nil {
		return
	}
	next, _, err := focusStoreFor(d.sessions).Update(sessionID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		return focuspipeline.ConfirmHandoff(p, gen, d.now()), nil
	})
	if err == nil && next.EngineReservation != nil && next.EngineReservation.State == focuspipeline.ReservationApplied && next.EngineReservation.Gen == gen {
		d.auditGoal(sessionID, "engine_handoff_applied", map[string]any{"gen": strconv.Itoa(gen)})
	}
}

// endReservation ends the reservation of a pipeline that finished first.
func (d *focusDriver) endReservation(sessionID string, p focuspipeline.Pipeline) {
	if !p.EngineReservation.Pending() || d.sessions == nil {
		return
	}
	if _, _, err := focusStoreFor(d.sessions).Update(sessionID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		return focuspipeline.EndReservation(p, d.now()), nil
	}); err != nil {
		d.logger.Warn().Err(err).Str("session_id", sessionID).Msg("focus: end the engine reservation")
	}
}

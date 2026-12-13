package tarsserver

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/llmengine"
)

// The task's engine (POST /v1/focus/pipelines and /v1/focus/queue
// "engine", focus v3 phase 1): "auto" (or no default) runs the task on the
// tiers as before; an engine ref runs every turn of the task on that
// engine; empty takes the development role default (focus.engine_defaults
// .dev) when one is set. A task that asks for a tier or an execution tier
// keeps the tier path: naming an engine too is refused, and the role
// default does not apply to it. Bot pipelines run on their bots' engines.
// Like a tier, an engine is chosen only by an admin at this computer and
// never by a phone. The chosen engine is copied into the pipeline, so a
// later change of the default never moves a task that was already made.

// focusEngineAuto is the explicit Auto choice.
const focusEngineAuto = "auto"

var (
	errEngineAndTier = errors.New("engine and tier cannot both be chosen: pick one")
	errEngineBots    = errors.New("a task with bots runs on its bots' engines")
)

// checkTaskEngine is the engine req's task runs on: nil for Auto. status
// is the HTTP status of a refusal.
func (d *focusDriver) checkTaskEngine(req focusCreateRequest, bots bool) (*focuspipeline.EngineChoice, int, error) {
	tiered := strings.TrimSpace(req.Tier) != "" || strings.TrimSpace(req.ExecTier) != ""
	if strings.TrimSpace(req.Engine) != "" && !strings.EqualFold(strings.TrimSpace(req.Engine), focusEngineAuto) && bots && !tiered {
		return nil, http.StatusBadRequest, errEngineBots
	}
	def := ""
	if d != nil && !bots {
		def = d.engineDefaults.Dev
	}
	ref, source, status, err := d.chooseEngine(req.Engine, tiered, def, "development")
	if err != nil || ref == "" {
		return nil, status, err
	}
	now := time.Now()
	if d != nil && d.now != nil {
		now = d.now()
	}
	return focuspipeline.NewEngineChoice(ref, source, now), 0, nil
}

// checkChatEngine is the engine ref a new focus chat runs on ("" for
// Auto): the same rules as a task's, with the general chat default
// (focus.engine_defaults.chat).
func (d *focusDriver) checkChatEngine(raw, tier string) (string, int, error) {
	def := ""
	if d != nil {
		def = d.engineDefaults.Chat
	}
	ref, _, status, err := d.chooseEngine(raw, strings.TrimSpace(tier) != "", def, "chat")
	return ref, status, err
}

// chooseEngine applies the rules above: raw is what was asked for, tiered
// whether a tier was too, def the role default (which of them, for the
// error). ref is "" for Auto.
func (d *focusDriver) chooseEngine(raw string, tiered bool, def, role string) (ref, source string, status int, err error) {
	raw = strings.TrimSpace(raw)
	switch {
	case strings.EqualFold(raw, focusEngineAuto):
		return "", "", 0, nil
	case raw != "":
		if tiered {
			return "", "", http.StatusBadRequest, errEngineAndTier
		}
		if status, err := d.checkEngineRef(raw); err != nil {
			return "", "", status, err
		}
		return raw, focuspipeline.EngineSourceTask, 0, nil
	}
	def = strings.TrimSpace(def)
	if tiered || def == "" {
		return "", "", 0, nil
	}
	if status, err := d.checkEngineRef(def); err != nil {
		// The person chose this default: never run elsewhere.
		return "", "", status, fmt.Errorf("the %s default engine cannot run: %w; choose another in Settings or send engine: auto", role, err)
	}
	return def, focuspipeline.EngineSourceDefault, 0, nil
}

// checkEngineRef refuses a ref no task can run on now.
func (d *focusDriver) checkEngineRef(ref string) (int, error) {
	var reg *llmengine.Registry
	if d != nil {
		reg = d.engineReg
	}
	if reg == nil {
		return http.StatusServiceUnavailable, errors.New("engines are unavailable")
	}
	if _, err := reg.Check(ref); err != nil {
		if errors.Is(err, llmengine.ErrUnknownEngine) {
			return http.StatusBadRequest, err
		}
		return http.StatusConflict, err
	}
	return 0, nil
}

// refuseFocusEngine writes the 403 and returns true when req names an
// engine r may not choose (anyone but an admin at this computer).
func refuseFocusEngine(w http.ResponseWriter, r *http.Request, req focusCreateRequest) bool {
	raw := strings.TrimSpace(req.Engine)
	if raw == "" || strings.EqualFold(raw, focusEngineAuto) || focusTierAllowed(r) {
		return false
	}
	writeJSON(w, http.StatusForbidden, map[string]string{"error": "an engine can only be chosen at this computer, with the admin token"})
	return true
}

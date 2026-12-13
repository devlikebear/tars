package tarsserver

import (
	"net/http"
	"strings"

	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/llmengine"
	"github.com/devlikebear/tars/pkg/llm"
)

// Engines a focus task can run on (focus v3 phase 1). Next to the three
// tiers, the server registers engines — a provider connection and a model
// each — addressed by an opaque engine ref (internal/llmengine). Auto keeps
// the tiers; a task or role default that names an engine runs on exactly
// that one, and a ref that is no longer registered stops the task instead
// of running it elsewhere.
//
//	GET /v1/focus/engines → {engines: [llmengine.Engine], defaults: {dev, chat}, default_problems?: {dev|chat: reason}}

// focusEngineDefaults are the role defaults: the engine ref a new focus
// task (dev) or a new focus chat (chat) runs on, "" for Auto.
type focusEngineDefaults struct {
	Dev  string `json:"dev"`
	Chat string `json:"chat"`
}

func newFocusEngineDefaults(cfg config.Config) focusEngineDefaults {
	return focusEngineDefaults{Dev: strings.TrimSpace(cfg.FocusEngineDev), Chat: strings.TrimSpace(cfg.FocusEngineChat)}
}

// defaultProblems says, for each role default that names an engine a task
// cannot run on now, why: "unknown" (not registered) or the engine's own
// reason (unverified, missing).
func defaultProblems(reg *llmengine.Registry, d focusEngineDefaults) map[string]string {
	out := map[string]string{}
	for role, ref := range map[string]string{"dev": d.Dev, "chat": d.Chat} {
		if ref == "" {
			continue
		}
		e, ok := reg.Get(ref)
		switch {
		case !ok:
			out[role] = "unknown"
		case !e.Selectable:
			out[role] = e.Reason
		}
	}
	return out
}

func (a *focusAPI) engines(w http.ResponseWriter, r *http.Request) {
	var reg *llmengine.Registry
	var defaults focusEngineDefaults
	if a.driver != nil {
		reg, defaults = a.driver.engineReg, a.driver.engineDefaults
	}
	list := reg.List()
	if list == nil {
		list = []llmengine.Engine{}
	}
	body := map[string]any{"engines": list, "defaults": defaults}
	if problems := defaultProblems(reg, defaults); len(problems) > 0 {
		body["default_problems"] = problems
	}
	writeJSON(w, http.StatusOK, body)
}

// resolveChatClientForEngine is the client of the engine ref names: a
// turn that asked for an engine runs on it or not at all.
func (d chatHandlerDeps) resolveChatClientForEngine(ref string) (llm.Client, llm.TierResolution, error) {
	if d.tooling.Engines == nil {
		return nil, llm.TierResolution{}, llmengine.ErrUnknownEngine
	}
	return d.tooling.Engines.ClientForEngine(ref)
}

package tarsserver

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/focuschat"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/llmengine"
	"github.com/devlikebear/tars/internal/session"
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

// chatTurnEngine is the engine ref a chat turn in sessionID runs on, ""
// for the tiers: the server turn's own engine; else, for a turn in a
// focus task's own session that asks for no tier and has no pin, the
// engine that session was started on, or a focus chat's engine. A
// handoff's conversation always gets its engine from the server turn,
// never from here.
func chatTurnEngine(store *session.Store, sessionID string, conv *botConversation, req chatRequestPayload, pinnedTier llm.Tier) (string, error) {
	if ref := strings.TrimSpace(req.engineRef); ref != "" {
		return ref, nil
	}
	if conv != nil || req.TierRecommendation != nil || pinnedTier != "" {
		return "", nil
	}
	p, ok, err := readTurnPipeline(store, sessionID)
	if err != nil {
		return "", err
	}
	if ok {
		return p.SessionEngine(), nil
	}
	// A focus chat runs on the engine it was made with.
	rec, ok, err := focuschat.New(store.WorkspaceDir()).Get(sessionID)
	if err != nil || !ok {
		return "", err
	}
	return strings.TrimSpace(rec.Engine), nil
}

// engineGenKey names generation gen's private conversation among the
// task's engine conversations.
func engineGenKey(gen int) string { return fmt.Sprintf("gen-%d", gen) }

// focusGenTurnContext is ctx for a turn of p's current engine generation:
// its own private conversation, made the first time. Each generation
// starts a new conversation, so no engine ever resumes another's.
func focusGenTurnContext(ctx context.Context, store *session.Store, p focuspipeline.Pipeline) (context.Context, error) {
	if p.Engine == nil || p.Engine.Gen == 0 {
		return ctx, errBotConversation
	}
	conv, err := focusPrivateConversation(store, p.SessionID, session.PrivateEngine, engineGenKey(p.Engine.Gen), true)
	if err != nil {
		return ctx, errBotConversation
	}
	conv.gen = p.Engine.Gen
	return withBotConversation(ctx, conv), nil
}

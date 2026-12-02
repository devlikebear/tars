package tarsserver

import (
	"strings"

	"github.com/devlikebear/tars/internal/tool"
)

// noRecall is the memory cache a private session's turn uses: it reads and
// writes none, and the turn searches nothing (prepareChatContextDetailsWithCache).
var noRecall = &memoryCache{}

// privateTurnTools are left out of a private session's turn: shared memory,
// standing workspace text, skills, other sessions, subagents and cron, so
// nothing it says becomes shared or reaches another session through them.
var privateTurnTools = map[string]bool{
	"memory": true, "workspace": true, "project_skill": true,
	"session": true, "subagents_run": true, "subagents_orchestrate": true, "subagents_plan": true,
}

func withoutPrivateTurnTools(registry *tool.Registry) *tool.Registry {
	kept := tool.NewRegistryWithScope(tool.RegistryScopeUser)
	for _, t := range registry.All() {
		if privateTurnTools[t.Name] || t.Name == "cron" || strings.HasPrefix(t.Name, "cron_") {
			continue
		}
		kept.Register(t)
	}
	return kept
}

// prefetchNextTurn warms the recall cache for the next turn, never for a
// private session, which reads no recall.
func prefetchNextTurn(state chatRunState, message string, deps chatHandlerDeps) {
	if state.privateMemory {
		return
	}
	startMemoryPrefetchForNextTurn(state.requestWorkspaceDir, message, state.sessionID,
		deps.tooling.MemorySemanticConfig, deps.tooling.MemoryCache, deps.tooling.PlanClarifyMode)
}

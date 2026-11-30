package tarsserver

import (
	"net/http"
	"strings"

	"github.com/devlikebear/tars/internal/bots"
	"github.com/devlikebear/tars/internal/extensions"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/devlikebear/tars/internal/tool"
)

// registerBotRoutes adds the bot record routes (apihandlers/bots.go says who
// may call which).
func registerBotRoutes(mux *http.ServeMux, handler http.Handler) {
	if handler == nil {
		return
	}
	mux.Handle("/v1/admin/bots", handler)
	mux.Handle("/v1/admin/bots/", handler)
}

// newBotCatalog tells what a bot record may name right now: the enabled
// skills and MCP servers, and the tools an admin's turn gets by default
// (one that is off by default could give a bot more than its stage has).
//
// An MCP server's tools are left out. They come with the server, and they
// are missing while it starts, which would make a bot that named one
// unusable after each restart. Nothing from a session's .tars/ is included.
func newBotCatalog(deps chatHandlerDeps) func() bots.Catalog {
	return func() bots.Catalog {
		registry := buildChatToolRegistry(deps.store, "", "", deps.workspaceDir, tool.SingleDirPolicy(deps.workspaceDir), nil, deps)
		policy := resolveInjectedToolPolicyFor(registry, serverauth.RoleAdmin, deps.tooling.ToolsAllowHighRiskUser, deps.tooling.WorkScheduler != nil)
		catalog := bots.Catalog{}
		for _, schema := range policy.Schemas {
			if !strings.HasPrefix(tool.CanonicalToolName(schema.Function.Name), "mcp.") {
				catalog.Tools = append(catalog.Tools, bots.Choice{Name: schema.Function.Name, Description: schema.Function.Description})
			}
		}
		if deps.tooling.Extensions == nil {
			return catalog
		}
		return withExtensionChoices(catalog, deps.tooling.Extensions.Snapshot())
	}
}

// withExtensionChoices adds names and descriptions only, never a file path,
// a command or a server's settings.
func withExtensionChoices(catalog bots.Catalog, snapshot extensions.Snapshot) bots.Catalog {
	for _, def := range snapshot.Skills {
		if strings.TrimSpace(def.Name) != "" {
			catalog.Skills = append(catalog.Skills, bots.Choice{Name: def.Name, Description: def.Description})
		}
	}
	for _, server := range snapshot.MCPServers {
		if strings.TrimSpace(server.Name) != "" {
			catalog.MCPServers = append(catalog.MCPServers, bots.Choice{Name: server.Name})
		}
	}
	return catalog
}

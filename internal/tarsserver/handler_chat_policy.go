package tarsserver

import (
	"context"
	"strings"

	"github.com/devlikebear/tars/internal/apptool"
	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/extensions"
	"github.com/devlikebear/tars/internal/llm"
	"github.com/devlikebear/tars/internal/mcp"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/devlikebear/tars/internal/session"
	"github.com/devlikebear/tars/internal/skill"
	"github.com/devlikebear/tars/internal/tool"
)

func buildChatToolRegistry(
	reqStore *session.Store,
	workspaceID string,
	sessionID string,
	requestWorkspaceDir string,
	policy tool.PathPolicy,
	history []session.Message,
	deps chatHandlerDeps,
) *tool.Registry {
	registry := newBaseToolRegistryWithOptions(
		requestWorkspaceDir,
		policy,
		deps.tooling.ProcessManager,
		deps.tooling.UsageTracker,
		baseToolRegistryOptions{
			ExecMaxTimeoutMS:           deps.tooling.ExecMaxTimeoutMS,
			ExecMaxBackgroundTimeoutMS: deps.tooling.ExecMaxBackgroundTimeoutMS,
			ExecSandbox:                deps.tooling.ExecSandbox,
		},
		deps.tooling.MemorySemanticConfig,
	)

	// The tasks tools note a replaced plan in MEMORY.md, in this folder. A
	// private session or a bot pipeline's own keeps no shared memory: its
	// tasks hold text the bots wrote, so no note.
	noteDir := requestWorkspaceDir
	if noSharedMemory(reqStore, sessionID) {
		noteDir = ""
	}

	// Tasks aggregator (session-scoped plan + tasks)
	registry.Register(apptool.NewTasksTool(reqStore, noteDir, func() string { return sessionID }))

	// Focus mode: the approved plan's edit tool, only for a session that
	// has one (focus_plan_edit.go).
	if focusPlanEditable(reqStore, sessionID) {
		registry.Register(apptool.NewFocusPlanEditTool(newFocusPlanEditor(reqStore, sessionID, deps.tooling.Focus, deps.logger)))
	}

	// Focus tasks: list, archive, restore and delete focus tasks with what
	// they left behind — only on the main session and focus chats
	// (focus_task_cleanup.go).
	if focusTasksToolWanted(reqStore, sessionID) {
		registry.Register(apptool.NewFocusTasksTool(newFocusTaskTool(reqStore, deps.tooling.Worktrees, deps.tooling.Focus, deps.logger)))
	}

	// Session aggregator + subagents
	registry.Register(apptool.NewSessionTool(reqStore, deps.tooling.AgentRuntime, func(_ context.Context) (tool.SessionStatus, error) {
		return tool.SessionStatus{
			SessionID:       sessionID,
			HistoryMessages: len(history) + 1,
		}, nil
	}))
	registry.Register(apptool.NewSubagentsRunTool(deps.tooling.AgentRuntime))
	subagentsTaskMirror := apptool.SubagentsTaskMirrorConfig{
		Store:        reqStore,
		WorkspaceDir: noteDir,
		GetSessionID: func() string { return sessionID },
	}
	if deps.tooling.WorkScheduler != nil {
		registry.Register(apptool.NewDurableSubagentsOrchestrateTool(deps.tooling.AgentRuntime, deps.tooling.WorkScheduler, subagentsTaskMirror))
	} else {
		registry.Register(apptool.NewSubagentsOrchestrateTool(deps.tooling.AgentRuntime, subagentsTaskMirror))
	}
	if deps.router != nil {
		registry.Register(apptool.NewSubagentsPlanTool(deps.tooling.AgentRuntime, deps.router, subagentsTaskMirror))
	}

	// Automation (cron aggregator; pulse/reflection live on the system surface)
	if deps.tooling.AutomationToolsForWorkspace != nil {
		for _, autoTool := range deps.tooling.AutomationToolsForWorkspace(workspaceID) {
			registry.Register(autoTool)
		}
	}

	// Extra tools + extensions
	for _, extra := range deps.extraTools {
		registry.Register(extra)
	}
	if deps.tooling.Extensions != nil {
		for _, extra := range deps.tooling.Extensions.ChatTools() {
			registry.Register(extra)
		}
	}
	return registry
}

type injectedToolPolicy struct {
	Schemas []llm.ToolSchema
	Blocked map[string]tool.BlockedToolError
}

func resolveInjectedToolPolicy(
	registry *tool.Registry,
	authRole string,
	allowHighRiskUser bool,
	sessionConfig ...session.SessionToolConfig,
) injectedToolPolicy {
	return resolveInjectedToolPolicyFor(registry, authRole, allowHighRiskUser, false, sessionConfig...)
}

// resolveInjectedToolPolicyFor is resolveInjectedToolPolicy for a turn that
// knows whether the durable work scheduler is running. With it,
// subagents_orchestrate submits durable work and is offered without the
// session having to enable it; without it the tool stays off by default.
func resolveInjectedToolPolicyFor(
	registry *tool.Registry,
	authRole string,
	allowHighRiskUser bool,
	durableFlows bool,
	sessionConfig ...session.SessionToolConfig,
) injectedToolPolicy {
	if registry == nil {
		return injectedToolPolicy{}
	}

	names := toolNamesFromSchemas(registry.Schemas())
	blocked := map[string]tool.BlockedToolError{}
	var activeSessionConfig *session.SessionToolConfig

	// Apply session-level tool config (if provided)
	if len(sessionConfig) > 0 {
		activeSessionConfig = &sessionConfig[0]
		resolved := resolveSessionToolPolicy(names, *activeSessionConfig, "session")
		names = resolved.Allowed
		mergeBlockedToolErrors(blocked, resolved.Blocked)
	}

	var deprecatedBlocked map[string]tool.BlockedToolError
	names, deprecatedBlocked = filterDefaultDeprecatedToolNames(names, activeSessionConfig, durableFlows)
	mergeBlockedToolErrors(blocked, deprecatedBlocked)

	var highRiskBlocked map[string]tool.BlockedToolError
	names, highRiskBlocked = filterHighRiskToolNamesForRoleDetailed(names, authRole, allowHighRiskUser)
	mergeBlockedToolErrors(blocked, highRiskBlocked)
	if len(names) == 0 {
		return injectedToolPolicy{Blocked: blocked}
	}
	return injectedToolPolicy{
		Schemas: registry.SchemasForNames(names),
		Blocked: blocked,
	}
}

func resolveSessionToolPolicy(names []string, config session.SessionToolConfig, source string) tool.PolicyResolution {
	useAllowTools := len(config.ToolsEnabled) > 0 || (config.ToolsCustom && len(config.ToolsAllowGroups) == 0)
	policy := tool.Policy{
		AllowTools:     config.ToolsEnabled,
		DenyTools:      config.ToolsDisabled,
		AllowGroups:    config.ToolsAllowGroups,
		DenyGroups:     config.ToolsDenyGroups,
		UseAllowTools:  useAllowTools,
		UseAllowGroups: len(config.ToolsAllowGroups) > 0,
	}
	resolved := policy.Resolve(names, source)
	if config.MCPCustom || len(config.MCPEnabled) > 0 {
		var blocked map[string]tool.BlockedToolError
		resolved.Allowed, blocked = filterMCPToolNamesForSession(resolved.Allowed, config, source)
		mergeBlockedToolErrors(resolved.Blocked, blocked)
	}
	return resolved
}

func applySessionSkillConfig(skills []skill.Definition, config session.SessionToolConfig) []skill.Definition {
	if !config.SkillsCustom && len(config.SkillsEnabled) == 0 {
		return append([]skill.Definition(nil), skills...)
	}
	allowed := map[string]struct{}{}
	for _, name := range config.SkillsEnabled {
		normalized := strings.TrimSpace(strings.ToLower(name))
		if normalized == "" {
			continue
		}
		allowed[normalized] = struct{}{}
	}
	filtered := make([]skill.Definition, 0, len(skills))
	for _, def := range skills {
		normalized := strings.TrimSpace(strings.ToLower(def.Name))
		if normalized == "" {
			continue
		}
		if _, ok := allowed[normalized]; !ok {
			continue
		}
		filtered = append(filtered, def)
	}
	return filtered
}

func applySessionCommandConfig(commands []skill.Definition, config session.SessionToolConfig) []skill.Definition {
	if !config.CommandsCustom && len(config.CommandsEnabled) == 0 {
		return append([]skill.Definition(nil), commands...)
	}
	allowed := map[string]struct{}{}
	for _, name := range config.CommandsEnabled {
		normalized := strings.TrimSpace(strings.ToLower(name))
		if normalized == "" {
			continue
		}
		allowed[normalized] = struct{}{}
	}
	filtered := make([]skill.Definition, 0, len(commands))
	for _, def := range commands {
		normalized := strings.TrimSpace(strings.ToLower(def.Name))
		if normalized == "" {
			continue
		}
		if _, ok := allowed[normalized]; !ok {
			continue
		}
		filtered = append(filtered, def)
	}
	return filtered
}

func applySessionMCPConfig(servers []config.MCPServer, toolConfig session.SessionToolConfig) []config.MCPServer {
	if !toolConfig.MCPCustom && len(toolConfig.MCPEnabled) == 0 {
		return append([]config.MCPServer(nil), servers...)
	}
	allowed := map[string]struct{}{}
	for _, name := range toolConfig.MCPEnabled {
		normalized := strings.TrimSpace(strings.ToLower(name))
		if normalized == "" {
			continue
		}
		allowed[normalized] = struct{}{}
	}
	filtered := make([]config.MCPServer, 0, len(servers))
	for _, server := range servers {
		normalized := strings.TrimSpace(strings.ToLower(server.Name))
		if normalized == "" {
			continue
		}
		if _, ok := allowed[normalized]; !ok {
			continue
		}
		filtered = append(filtered, server)
	}
	return filtered
}

func filterMCPToolNamesForSession(names []string, config session.SessionToolConfig, source string) ([]string, map[string]tool.BlockedToolError) {
	allowedPrefixes := map[string]struct{}{}
	for _, serverName := range config.MCPEnabled {
		serverName = strings.TrimSpace(serverName)
		if serverName == "" {
			continue
		}
		allowedPrefixes[mcpToolPrefix(serverName)] = struct{}{}
	}
	allowed := make([]string, 0, len(names))
	blocked := map[string]tool.BlockedToolError{}
	for _, name := range names {
		canonical := tool.CanonicalToolName(name)
		if !strings.HasPrefix(canonical, "mcp.") {
			allowed = append(allowed, name)
			continue
		}
		if hasMCPToolPrefix(canonical, allowedPrefixes) {
			allowed = append(allowed, name)
			continue
		}
		blocked[canonical] = tool.BlockedToolError{
			Tool:   canonical,
			Rule:   "mcp_allow",
			Source: source,
		}
	}
	return allowed, blocked
}

func mcpToolPrefix(serverName string) string {
	return strings.TrimSuffix(mcp.MCPToolName(serverName, "x"), "x")
}

func hasMCPToolPrefix(name string, prefixes map[string]struct{}) bool {
	for prefix := range prefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func filterExtensionsSnapshotForSession(snapshot extensions.Snapshot, sessionConfig ...session.SessionToolConfig) extensions.Snapshot {
	if len(sessionConfig) == 0 {
		return snapshot
	}
	out := snapshot
	out.Skills = applySessionSkillConfig(snapshot.Skills, sessionConfig[0])
	out.MCPServers = applySessionMCPConfig(snapshot.MCPServers, sessionConfig[0])
	out.SkillPrompt = skill.FormatAvailableSkills(out.Skills)
	return out
}

func shouldFilterHighRiskTools(authRole string, allowHighRiskUser bool) bool {
	if allowHighRiskUser {
		return false
	}
	return strings.TrimSpace(strings.ToLower(authRole)) != serverauth.RoleAdmin
}

func filterHighRiskToolNamesForRoleDetailed(names []string, authRole string, allowHighRiskUser bool) ([]string, map[string]tool.BlockedToolError) {
	if !shouldFilterHighRiskTools(authRole, allowHighRiskUser) {
		return names, nil
	}
	filtered := make([]string, 0, len(names))
	blocked := map[string]tool.BlockedToolError{}
	for _, name := range names {
		canonical := tool.CanonicalToolName(name)
		if isHighRiskToolName(name) {
			blocked[canonical] = tool.BlockedToolError{
				Tool:   canonical,
				Rule:   "risk_deny",
				Group:  tool.ToolGroupForName(canonical),
				Source: "config_default",
			}
			continue
		}
		filtered = append(filtered, name)
	}
	return filtered, blocked
}

func isHighRiskToolName(name string) bool {
	return tool.IsHighRiskToolName(name)
}

func filterDefaultDeprecatedToolNames(names []string, sessionConfig *session.SessionToolConfig, durableFlows bool) ([]string, map[string]tool.BlockedToolError) {
	filtered := make([]string, 0, len(names))
	blocked := map[string]tool.BlockedToolError{}
	// process is the other half of a background exec: without it the command
	// can be started but never waited for, read or stopped. It was taken out
	// of the default set when nothing called it (#510); nine days later
	// `process wait` arrived and the system prompt began telling the model
	// to use it (#813), with the tool still hidden. It now comes with exec.
	withExec := false
	for _, name := range names {
		withExec = withExec || tool.CanonicalToolName(name) == "exec"
	}
	for _, name := range names {
		canonical := tool.CanonicalToolName(name)
		offered := (durableFlows && canonical == "subagents_orchestrate") || (withExec && canonical == "process")
		if offered || !isDefaultDeprecatedToolName(canonical) || sessionExplicitlyAllowsTool(sessionConfig, canonical) {
			filtered = append(filtered, name)
			continue
		}
		blocked[canonical] = tool.BlockedToolError{
			Tool:   canonical,
			Rule:   "deprecated_default",
			Group:  tool.ToolGroupForName(canonical),
			Source: "config_default",
		}
	}
	if len(blocked) == 0 {
		return filtered, nil
	}
	return filtered, blocked
}

func isDefaultDeprecatedToolName(name string) bool {
	switch tool.CanonicalToolName(name) {
	case "process", "subagents_plan", "subagents_orchestrate":
		return true
	default:
		return false
	}
}

func sessionExplicitlyAllowsTool(config *session.SessionToolConfig, name string) bool {
	if config == nil {
		return false
	}
	canonical := tool.CanonicalToolName(name)
	if canonical == "" {
		return false
	}
	for _, item := range config.ToolsEnabled {
		if tool.CanonicalToolName(item) == canonical {
			return true
		}
	}
	group := tool.ToolGroupForName(canonical)
	if group == "" {
		return false
	}
	for _, item := range config.ToolsAllowGroups {
		if tool.NormalizeToolGroupName(item) == group {
			return true
		}
	}
	return false
}

func normalizeToolNames(names []string) []string {
	out := make([]string, 0, len(names))
	seen := map[string]struct{}{}
	for _, item := range names {
		name := tool.CanonicalToolName(item)
		if name == "" {
			continue
		}
		if _, exists := seen[name]; exists {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	return out
}

func mergeBlockedToolErrors(dst map[string]tool.BlockedToolError, src map[string]tool.BlockedToolError) {
	if len(src) == 0 {
		return
	}
	for key, value := range src {
		dst[key] = value
	}
}

package tarsserver

import (
	"context"
	"fmt"
	"strings"

	"github.com/devlikebear/tars/internal/agent"
	"github.com/devlikebear/tars/internal/agentruntime"
	"github.com/devlikebear/tars/internal/apptool"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/devlikebear/tars/internal/usage"
)

type cronExecutionContext struct {
	SessionID string
}

type cronExecutionContextKey struct{}

func withCronExecutionContext(ctx context.Context, cfg cronExecutionContext) context.Context {
	if strings.TrimSpace(cfg.SessionID) == "" {
		return ctx
	}
	return context.WithValue(ctx, cronExecutionContextKey{}, cronExecutionContext{
		SessionID: strings.TrimSpace(cfg.SessionID),
	})
}

func cronExecutionContextFromContext(ctx context.Context) cronExecutionContext {
	if ctx == nil {
		return cronExecutionContext{}
	}
	cfg, _ := ctx.Value(cronExecutionContextKey{}).(cronExecutionContext)
	cfg.SessionID = strings.TrimSpace(cfg.SessionID)
	return cfg
}

func newCronPromptRunnerWithSessionContext(fallback agentRuntimePromptRunner, deps chatHandlerDeps) agentRuntimePromptRunner {
	if fallback == nil && deps.client == nil && deps.router == nil {
		return nil
	}
	return func(ctx context.Context, runLabel string, promptText string, allowedTools []string, tier string, providerOverride *agentruntime.ProviderOverride) (string, error) {
		cfg := cronExecutionContextFromContext(ctx)
		if cfg.SessionID == "" {
			if fallback == nil {
				return "", fmt.Errorf("cron runner is not configured")
			}
			return fallback(ctx, runLabel, promptText, allowedTools, tier, providerOverride)
		}

		requestWorkspaceDir := strings.TrimSpace(deps.workspaceDir)
		if deps.store == nil || requestWorkspaceDir == "" {
			return "", fmt.Errorf("session-bound cron runner is not configured")
		}

		// Before the lease, which can move the session into a worktree.
		if err := checkCronSessions(deps.store, cfg.SessionID); err != nil {
			return "", err
		}
		// An unattended run works in a worktree of its own (#971).
		_, endLease := deps.tooling.Worktrees.beginTurn(ctx, cfg.SessionID, true)
		defer endLease()

		transcriptPath := deps.store.TranscriptPath(cfg.SessionID)
		if _, err := maybeAutoCompactSession(requestWorkspaceDir, transcriptPath, cfg.SessionID, deps.store, deps.router, deps.logger, deps.tooling.Compaction, deps.tooling.MemorySemanticConfig); err != nil {
			return "", err
		}

		state, err := buildSessionChatRunState(
			requestWorkspaceDir,
			defaultWorkspaceID,
			deps.store,
			cfg.SessionID,
			promptText,
			nil,
			nil,
			nil,
			false,
			serverauth.RoleAdmin,
			deps,
		)
		if err != nil {
			return "", err
		}

		tools := state.injectedSchemas
		if len(allowedTools) > 0 {
			allowedSet := map[string]struct{}{}
			for _, name := range toolNamesFromSchemas(state.injectedSchemas) {
				allowedSet[strings.TrimSpace(name)] = struct{}{}
			}
			filtered := make([]string, 0, len(allowedTools))
			for _, name := range normalizeToolNames(allowedTools) {
				if _, ok := allowedSet[name]; ok {
					filtered = append(filtered, name)
				}
			}
			tools = state.registry.SchemasForNames(filtered)
		}

		runCtx := usage.WithCallMeta(ctx, usage.CallMeta{Source: "cron", SessionID: state.sessionID})
		runCtx = apptool.WithCurrentSessionInfo(runCtx, state.sessionID, state.sessionKind)
		loop, _ := setupAgentLoop(state.llmClient, state.registry, state.sessionID, len(state.history), deps.tooling.UsageTracker, deps.logger, func(string, string, string, string, string, string, ...bool) {}, nil)
		runOptions := agent.RunOptions{
			MaxIterations: deps.maxIters,
			Tools:         tools,
			// Only the publish guard: a cron run takes no .tars deny rules.
			ClaudeCodePermissionDeny: easyPublishDeny(nil, deps.store, deps.logger, state.cwd, state.sessionID),
		}
		deps.tooling.Unattended.options(state.sessionID, state.cwd, "cron", runLabel).apply(&runOptions)
		// A claude-code-cli run sees the session's skills and MCP servers,
		// and its TARS tools over the bridge, as a console turn does.
		bridge := openChatToolBridge(runCtx, deps, state, tools, nil)
		defer bridge.close()
		bridge.apply(&runOptions)
		runOptions.ClaudeCodeSkills = state.claudeCodeSkills
		resp, err := loop.Run(runCtx, state.llmMessages, runOptions)
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(resp.Message.Content), nil
	}
}

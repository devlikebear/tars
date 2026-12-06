package tarsserver

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/devlikebear/tars/internal/agent"
	"github.com/devlikebear/tars/internal/agentruntime"
	"github.com/devlikebear/tars/internal/apptool"
	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/llm"
	"github.com/devlikebear/tars/internal/memory"
	"github.com/devlikebear/tars/internal/prompt"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/devlikebear/tars/internal/tool"
	"github.com/devlikebear/tars/internal/usage"
	"github.com/devlikebear/tars/pkg/session"
	"github.com/devlikebear/tars/pkg/tools/sessiontranscripts"
	"github.com/rs/zerolog"
)

type agentPromptTelemetry struct {
	SystemPromptTokens int
	UserPromptTokens   int
	ToolCount          int
}

type agentPromptTelemetryKey struct{}

func withAgentPromptTelemetry(ctx context.Context, telemetry *agentPromptTelemetry) context.Context {
	if telemetry == nil {
		return ctx
	}
	return context.WithValue(ctx, agentPromptTelemetryKey{}, telemetry)
}

func agentPromptTelemetryFromContext(ctx context.Context) *agentPromptTelemetry {
	if ctx == nil {
		return nil
	}
	telemetry, _ := ctx.Value(agentPromptTelemetryKey{}).(*agentPromptTelemetry)
	return telemetry
}

// baseToolRegistryOptions tunes optional knobs used by the base tool
// registry. The zero value reproduces legacy defaults.
type baseToolRegistryOptions struct {
	// ExecMaxTimeoutMS caps the per-call timeout for foreground exec
	// calls. 0 → tool package default (5 min).
	ExecMaxTimeoutMS int
	// ExecMaxBackgroundTimeoutMS caps background (process-managed)
	// commands. 0 → tool package default (30 min).
	ExecMaxBackgroundTimeoutMS int
	// ExecSandbox runs exec commands inside an OS sandbox; nil runs them
	// unrestricted (execSandboxFromConfig).
	ExecSandbox *tool.ExecSandbox
}

func newBaseToolRegistry(workspaceDir string) *tool.Registry {
	return newBaseToolRegistryWithProcess(workspaceDir, tool.SingleDirPolicy(workspaceDir), nil)
}

func newBaseToolRegistryWithProcess(workspaceDir string, policy tool.PathPolicy, processManager *tool.ProcessManager, semanticCfg ...memory.SemanticConfig) *tool.Registry {
	return newBaseToolRegistryWithProcessAndUsage(workspaceDir, policy, processManager, nil, semanticCfg...)
}

func newBaseToolRegistryWithProcessAndUsage(
	workspaceDir string,
	policy tool.PathPolicy,
	processManager *tool.ProcessManager,
	usageTracker *usage.Tracker,
	semanticCfg ...memory.SemanticConfig,
) *tool.Registry {
	return newBaseToolRegistryWithOptions(workspaceDir, policy, processManager, usageTracker, baseToolRegistryOptions{}, semanticCfg...)
}

func newBaseToolRegistryWithOptions(
	workspaceDir string,
	policy tool.PathPolicy,
	processManager *tool.ProcessManager,
	usageTracker *usage.Tracker,
	opts baseToolRegistryOptions,
	semanticCfg ...memory.SemanticConfig,
) *tool.Registry {
	registry := tool.NewRegistryWithScope(tool.RegistryScopeUser)
	semantic := firstSemanticConfig(semanticCfg...)
	backend := buildMemoryBackend(workspaceDir, semantic)

	// Memory & workspace aggregators
	// The app is the one place with a transcript store, so it is the one place
	// conversation search is switched on; pkg/tools itself stays session-free.
	registry.Register(tool.NewMemoryToolWithTranscripts(workspaceDir, backend, nil, sessiontranscripts.New(session.NewStore(workspaceDir))))
	registry.Register(apptool.NewWorkspaceTool(workspaceDir))

	// Standalone tools
	if usageTracker == nil {
		if tracker, err := usage.NewTracker(workspaceDir, usage.TrackerOptions{}); err == nil {
			usageTracker = tracker
		}
	}
	if usageTracker != nil {
		registry.Register(apptool.NewUsageReportTool(usageTracker))
	}

	// File I/O (no aliases — canonical names only)
	registry.Register(tool.NewReadFileToolWithPolicy(policy))
	registry.Register(tool.NewWriteFileToolWithPolicy(policy))
	registry.Register(tool.NewEditFileToolWithPolicy(policy))
	registry.Register(tool.NewProjectSkillToolWithPolicy(policy))
	registry.Register(tool.NewListDirToolWithPolicy(policy))
	registry.Register(tool.NewGlobToolWithPolicy(policy))

	// Exec / process
	execOpts := tool.ExecToolOptions{
		MaxTimeoutMS:           opts.ExecMaxTimeoutMS,
		MaxBackgroundTimeoutMS: opts.ExecMaxBackgroundTimeoutMS,
		Sandbox:                opts.ExecSandbox,
	}
	if processManager != nil {
		registry.Register(tool.NewProcessTool(processManager))
		registry.Register(tool.NewExecToolWithOptions(policy, processManager, execOpts))
	} else {
		registry.Register(tool.NewExecToolWithOptions(policy, nil, execOpts))
	}
	return registry
}

func newAgentPromptRunnerWithToolsAndMemory(
	cfg config.Config,
	workspaceDir string,
	client llm.Client,
	router llm.Router,
	tracker *usage.Tracker,
	maxIterations int,
	logger zerolog.Logger,
	semanticCfg memory.SemanticConfig,
	extraTools ...tool.Tool,
) agentRuntimePromptRunner {
	if client == nil && router == nil {
		return nil
	}
	maxIters := resolveAgentMaxIterations(maxIterations)
	return func(ctx context.Context, runLabel string, promptText string, allowedTools []string, tier string, providerOverride *agentruntime.ProviderOverride) (string, error) {
		label := strings.TrimSpace(runLabel)
		if label == "" {
			label = "agent"
		}
		workspaceID := normalizeWorkspaceID(serverauth.WorkspaceIDFromContext(ctx))
		targetWorkspaceDir := resolveWorkspaceDir(workspaceDir, workspaceID)
		sessions := session.NewStore(targetWorkspaceDir)
		if executionRoot := agentruntime.ExecutionRootFromContext(ctx); executionRoot != "" {
			targetWorkspaceDir = executionRoot
		}
		if err := memory.EnsureWorkspace(targetWorkspaceDir); err != nil {
			return "", err
		}

		// Resolve the LLM client for this run. When a tier is set (from
		// the SpawnRequest) AND a router is available, select that tier's
		// client; otherwise fall back to the default chat client.
		runClient := client
		execInfo := agentruntime.PromptExecutionFromContext(ctx)
		activeOverride := agentruntime.CloneProviderOverride(providerOverride)
		if activeOverride == nil {
			activeOverride = agentruntime.CloneProviderOverride(execInfo.ProviderOverride)
		}
		overrideSource := strings.TrimSpace(execInfo.OverrideSource)
		if overrideSource == "" {
			if activeOverride != nil {
				overrideSource = "task"
			} else {
				overrideSource = "tier"
			}
		}
		selection := llm.SelectionMetadata{}
		if activeOverride != nil {
			resolved, err := resolveProviderOverrideClient(cfg, targetWorkspaceDir, tracker, tier, activeOverride)
			if err != nil {
				return "", err
			}
			runClient = resolved.client
			selection.Tier = llm.ParseTierOrKeep(llm.Tier(resolved.tier))
			selection.Provider = resolved.provider
			selection.Model = resolved.model
			selection.Source = overrideSource
			if execInfo.Metadata != nil {
				execInfo.Metadata.ResolvedAlias = strings.TrimSpace(activeOverride.Alias)
				execInfo.Metadata.ResolvedKind = resolved.provider
				execInfo.Metadata.ResolvedModel = resolved.model
				execInfo.Metadata.OverrideSource = overrideSource
			}
		}
		if router != nil {
			tierNorm := strings.ToLower(strings.TrimSpace(tier))
			resolved, execMeta, err := agentruntime.ResolveOverride(&cfg, tierNorm, activeOverride, overrideSource)
			if err != nil {
				return "", err
			}
			if execInfo.Metadata != nil {
				*execInfo.Metadata = execMeta
			}
			parsedTier, _ := llm.ParseTier(resolved.Tier)
			selection.Tier = parsedTier
			selection.Provider = resolved.Kind
			selection.Model = resolved.Model
			selection.Source = execMeta.OverrideSource
			if execMeta.OverrideSource == "tier" {
				if tierNorm != "" {
					if parsed, err := llm.ParseTier(tierNorm); err == nil {
						if c, resolution, err := router.ClientForTier(parsed); err == nil {
							runClient = c
							selection.Tier = resolution.Tier
							selection.Provider = resolution.Provider
							selection.Model = resolution.Model
							selection.Source = resolution.Source
						}
					}
				} else if c, resolution, err := router.ClientFor(llm.RoleAgentRuntimeDefault); err == nil {
					runClient = c
					selection.Role = llm.RoleAgentRuntimeDefault
					selection.Tier = resolution.Tier
					selection.Provider = resolution.Provider
					selection.Model = resolution.Model
					selection.Source = resolution.Source
				}
			} else {
				overrideClient, err := llm.NewProvider(llm.ProviderOptions{
					Provider:        resolved.Kind,
					AuthMode:        resolved.AuthMode,
					OAuthProvider:   resolved.OAuthProvider,
					BaseURL:         resolved.BaseURL,
					WorkDir:         targetWorkspaceDir,
					Model:           resolved.Model,
					APIKey:          resolved.APIKey,
					ReasoningEffort: resolved.ReasoningEffort,
					ThinkingBudget:  resolved.ThinkingBudget,
					ServiceTier:     resolved.ServiceTier,
					MaxTokens:       resolved.MaxTokens,
					BetaFeatures:    resolved.BetaFeatures,

					ClaudeCodeInheritMCP:   cfg.ClaudeCodeCLIInheritMCP,
					ClaudeCodeFileEditHook: claudeCodeFileEditHook(cfg.ClaudeCodeCLIFileEditHook),
				})
				if err != nil {
					return "", err
				}
				if tracker != nil {
					runClient = usage.NewTrackedClient(overrideClient, tracker, resolved.Kind, resolved.Model, parsedTier)
				} else {
					runClient = overrideClient
				}
			}
		}
		ctx = llm.WithSelectionMetadata(ctx, llm.SelectionMetadata{
			Role:      selection.Role,
			Tier:      selection.Tier,
			Provider:  selection.Provider,
			Model:     selection.Model,
			Source:    selection.Source,
			AgentName: agentNameFromRunLabel(label),
		})

		profile := agentPromptProfileForLabel(label)
		systemPrompt, instructions := buildAgentSystemPrompt(targetWorkspaceDir, profile, semanticCfg)
		if appendBlock := agentruntime.SystemPromptAppendFromContext(ctx); appendBlock != "" {
			systemPrompt += "\n" + appendBlock + "\n"
			instructions = append(instructions, instructionSection{name: instructionAgentRole, text: appendBlock})
		}
		var instructionPrints map[string]string
		if providerResumesUpstream(selection.Provider) {
			instructionPrints = instructionFingerprints(instructionKey(resolveWorkspaceDir(workspaceDir, workspaceID), logger), instructions)
		}
		baseRegistry := newBaseToolRegistryWithOptions(targetWorkspaceDir, tool.SingleDirPolicy(targetWorkspaceDir), nil, tracker, baseToolRegistryOptions{ExecSandbox: execSandboxFromConfig(cfg)}, semanticCfg)
		for _, extra := range extraTools {
			if strings.TrimSpace(extra.Name) == "" {
				continue
			}
			baseRegistry.Register(extra)
		}
		allowed := normalizeAllowedToolsForRegistry(allowedTools, baseRegistry)
		registry := filterToolRegistryForAgentProfile(baseRegistry, profile, allowed)
		for _, extra := range extraTools {
			if strings.TrimSpace(extra.Name) == "" {
				continue
			}
			registry.Register(extra)
		}
		tools := registry.Schemas()
		if len(allowed) > 0 {
			tools = registry.SchemasForNames(allowed)
		}
		if telemetry := agentPromptTelemetryFromContext(ctx); telemetry != nil {
			telemetry.SystemPromptTokens = promptTokenEstimate(systemPrompt)
			telemetry.UserPromptTokens = promptTokenEstimate(promptText)
			telemetry.ToolCount = len(tools)
		}
		runtimeToolRecorder := agentruntime.RuntimeToolCallRecorderFromContext(ctx)
		runtimeExecutionRecorder := agentruntime.RuntimeExecutionRecorderFromContext(ctx)
		recoveryPlan := agentruntime.RecoveryExecutionFromContext(ctx)
		runSessionID := usage.CallMetaFromContext(ctx).SessionID
		meta := usage.CallMeta{Source: "agent_run"}
		lowerLabel := strings.ToLower(label)
		if strings.HasPrefix(lowerLabel, "cron") {
			meta.Source = "cron"
		}
		if idx := strings.Index(label, ":"); idx >= 0 && idx+1 < len(label) {
			meta.RunID = strings.TrimSpace(label[idx+1:])
		}
		ctx = usage.WithCallMeta(ctx, meta)
		loop, _ := setupAgentLoop(runClient, registry, label, 0, tracker, logger, func(string, string, string, string, string, string, ...bool) {}, func(_ context.Context, evt agent.Event) {
			if runtimeExecutionRecorder != nil {
				return
			}
			if runtimeToolRecorder == nil {
				return
			}
			runtimeToolRecorder(agentruntime.RuntimeToolCall{
				ToolName:    evt.ToolName,
				ToolCallID:  evt.ToolCallID,
				ToolArgs:    evt.ToolArgs,
				ToolIsError: evt.ToolIsError,
			})
		})
		runOptions := agent.RunOptions{
			MaxIterations: resolveAgentMaxIterations(profile.maxIterations(maxIters)),
			Tools:         tools,
			// Only the publish guard: a subagent takes no .tars deny rules.
			ClaudeCodePermissionDeny: easyPublishDeny(nil, sessions, logger, targetWorkspaceDir,
				runSessionID, agentruntime.ParentSessionFromContext(ctx)),
		}
		subagentRunOptions(ctx, targetWorkspaceDir, label).apply(&runOptions)
		// A claude-code-cli subagent gets the tools it was allowed over the
		// bridge; without it only Claude Code's own tools exist for it.
		bridge := openToolBridge(ctx, toolBridgeRun{
			bridge:   toolBridgeFor(cfg),
			provider: selection.Provider,
			registry: registry,
			schemas:  tools,
			owner:    label,
			tracker:  tracker,
			logger:   logger,
		})
		defer bridge.close()
		bridge.apply(&runOptions)
		if runtimeExecutionRecorder != nil {
			runOptions.BeforeTool = func(_ context.Context, evt agent.Event) error {
				return runtimeExecutionRecorder(runtimeToolCallFromAgentEvent(agentruntime.RuntimeToolPhaseBefore, evt))
			}
			runOptions.AfterTool = func(_ context.Context, evt agent.Event) error {
				return runtimeExecutionRecorder(runtimeToolCallFromAgentEvent(agentruntime.RuntimeToolPhaseAfter, evt))
			}
			runOptions.AfterLLM = func(_ context.Context, evt agent.Event) error {
				return runtimeExecutionRecorder(agentruntime.RuntimeToolCall{
					Phase: agentruntime.RuntimeToolPhaseAfterLLM, Iteration: evt.Iteration,
					ContinuationID: evt.SessionID, ContinuationProvider: selection.Provider,
					ContinuationInstructions: instructionPrints,
				})
			}
			runOptions.ProviderTool = func(_ context.Context, evt agent.Event) error {
				return runtimeExecutionRecorder(runtimeToolCallFromAgentEvent(agentruntime.RuntimeToolPhaseProvider, evt))
			}
		}
		if recoveryPlan != nil {
			// A restart may run on another provider, and only the kind that
			// made the continuation can resume it. Otherwise the prompt, which
			// carries the recorded results, starts a fresh session.
			if recoveryPlan.Mode == agentruntime.RecoveryModeResumeFromCheckpoint &&
				recoveryPlan.ContinuationProvider == selection.Provider {
				given := recoveryPlan.ContinuationInstructions
				if recoveryPlan.ContinuationReused {
					given = undelivered(given)
				}
				// Like a chat turn: what changed goes in the message, and what
				// must not linger means a fresh session.
				if plan := planInstructions(given, instructions, instructionPrints); !plan.fresh {
					runOptions.ResumeSessionID = strings.TrimSpace(recoveryPlan.ContinuationID)
					promptText = appendToTurnContext(promptText, plan.block)
				}
			}
			if recoveryPlan.Mode == agentruntime.RecoveryModeReplayFromCheckpoint {
				runOptions.ReplayToolResult = func(_ context.Context, request agent.ToolReplayRequest) (agent.ToolReplayResult, bool) {
					result, ok := agentruntime.ConsumeRecoveryToolResult(recoveryPlan, request.ToolName, request.ToolArgs)
					if !ok {
						return agent.ToolReplayResult{}, false
					}
					return agent.ToolReplayResult{Result: result.Result, IsError: result.IsError, ReceiptID: result.ReceiptID}, true
				}
			}
		}
		resp, err := loop.Run(ctx, []llm.ChatMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: promptText},
		}, runOptions)
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(resp.Message.Content), nil
	}
}

func runtimeToolCallFromAgentEvent(phase agentruntime.RuntimeToolPhase, evt agent.Event) agentruntime.RuntimeToolCall {
	return agentruntime.RuntimeToolCall{
		Phase: phase, Iteration: evt.Iteration, ToolName: evt.ToolName,
		ToolCallID: evt.ToolCallID, ToolArgs: evt.ToolArgs, ToolResult: evt.ToolResult,
		ToolIsError: evt.ToolIsError, ToolEffectClass: evt.ToolEffectClass,
		ToolIdempotencyKeyArgument: evt.ToolIdempotencyKeyArgument,
		ToolReplayed:               evt.ToolReplayed, ToolReceiptID: evt.ToolReceiptID,
	}
}

type providerOverrideClient struct {
	client   llm.Client
	provider string
	model    string
	tier     string
}

func resolveProviderOverrideClient(cfg config.Config, workspaceDir string, tracker *usage.Tracker, tier string, override *agentruntime.ProviderOverride) (providerOverrideClient, error) {
	if override == nil {
		return providerOverrideClient{}, fmt.Errorf("provider override is required")
	}
	alias := strings.TrimSpace(override.Alias)
	if alias == "" {
		return providerOverrideClient{}, fmt.Errorf("provider override alias is required")
	}
	provider, ok := cfg.LLMProviders[alias]
	if !ok {
		return providerOverrideClient{}, fmt.Errorf("unknown provider alias %q", alias)
	}
	resolvedTier := strings.ToLower(strings.TrimSpace(tier))
	if resolvedTier == "" {
		resolvedTier = strings.ToLower(strings.TrimSpace(cfg.LLMDefaultTier))
	}
	model := strings.TrimSpace(override.Model)
	if model == "" {
		if binding, ok := cfg.LLMTiers[resolvedTier]; ok {
			model = strings.TrimSpace(binding.Model)
		}
	}
	if model == "" {
		return providerOverrideClient{}, fmt.Errorf("provider override model is required")
	}
	// The override replaces the provider, not the tier's request shape, so
	// the tier's per-call knobs still apply. MaxTokens stays at 0 when the
	// tier omits it, which lets the provider default from the override's
	// own model rather than the tier's.
	tierServiceTier := ""
	tierMaxTokens := 0
	var tierBetaFeatures []string
	if binding, ok := cfg.LLMTiers[resolvedTier]; ok {
		tierServiceTier = strings.TrimSpace(binding.ServiceTier)
		tierMaxTokens = binding.MaxTokens
		tierBetaFeatures = binding.BetaFeatures
	}
	client, err := llm.NewProvider(llm.ProviderOptions{
		Provider:     strings.TrimSpace(provider.Kind),
		AuthMode:     strings.TrimSpace(provider.AuthMode),
		BaseURL:      strings.TrimSpace(provider.BaseURL),
		WorkDir:      workspaceDir,
		Model:        model,
		APIKey:       strings.TrimSpace(provider.APIKey),
		ServiceTier:  tierServiceTier,
		MaxTokens:    tierMaxTokens,
		BetaFeatures: tierBetaFeatures,

		ClaudeCodeInheritMCP:   cfg.ClaudeCodeCLIInheritMCP,
		ClaudeCodeFileEditHook: claudeCodeFileEditHook(cfg.ClaudeCodeCLIFileEditHook),
	})
	if err != nil {
		return providerOverrideClient{}, err
	}
	tracked := usage.NewTrackedClient(client, tracker, strings.TrimSpace(provider.Kind), model, llm.ParseTierOrKeep(llm.Tier(resolvedTier)))
	return providerOverrideClient{client: tracked, provider: strings.TrimSpace(provider.Kind), model: model, tier: resolvedTier}, nil
}

func agentNameFromRunLabel(label string) string {
	trimmed := strings.TrimSpace(label)
	if trimmed == "" {
		return ""
	}
	parts := strings.Split(trimmed, ":")
	if len(parts) == 0 {
		return ""
	}
	return strings.TrimSpace(parts[len(parts)-1])
}

type agentPromptProfile struct {
	minimalPrompt  bool
	includeMemory  bool
	allowedToolIDs []string
	maxIters       int
}

func (p agentPromptProfile) maxIterations(fallback int) int {
	if p.maxIters > 0 {
		return p.maxIters
	}
	return fallback
}

func agentPromptProfileForLabel(label string) agentPromptProfile {
	lower := strings.ToLower(strings.TrimSpace(label))
	if strings.HasPrefix(lower, "cron") {
		return agentPromptProfile{
			minimalPrompt: true,
			includeMemory: false,
			allowedToolIDs: []string{
				"read_file", "write_file", "edit_file", "list_dir", "glob",
			},
			maxIters: 4,
		}
	}
	return agentPromptProfile{includeMemory: true}
}

// buildAgentSystemPrompt returns the system prompt and, as sections, the
// instructions in it: everything but the clock and recall.
func buildAgentSystemPrompt(workspaceDir string, profile agentPromptProfile, semanticCfg ...memory.SemanticConfig) (string, []instructionSection) {
	if profile.minimalPrompt {
		const layout = "You are TARS running an automated background job.\nCurrent time: %s\nKeep output minimal and action-oriented.\nNever echo tool calls, JSON arguments, or pseudo-tool syntax in your final answer.\nIf no durable project change is needed, return a short plain-text summary only.\nIf telegram_send is available and the prompt includes CRON_TELEGRAM_CONTEXT with a default paired chat, you may call telegram_send without chat_id to notify that paired Telegram chat."
		return strings.TrimSpace(fmt.Sprintf(layout, time.Now().UTC().Format(time.RFC3339))) + "\n",
			[]instructionSection{{name: prompt.SectionGeneral, text: strings.Replace(layout, "Current time: %s\n", "", 1)}}
	}
	result := prompt.BuildResultFor(prompt.BuildOptions{
		WorkspaceDir:   workspaceDir,
		MemorySearcher: buildSemanticMemoryService(workspaceDir, firstSemanticConfig(semanticCfg...)),
	})
	systemPrompt := result.Prompt
	instructions := staticInstructions(result.StaticSections)
	if profile.includeMemory {
		rules := "\n" + strings.TrimSpace(memoryToolSystemRule) + "\n"
		systemPrompt += rules
		instructions = append(instructions, instructionSection{name: instructionToolRules, text: rules})
	}
	return systemPrompt, instructions
}

func newToolRegistryForAgentProfile(workspaceDir string, profile agentPromptProfile, extraAllowed []string, semanticCfg ...memory.SemanticConfig) *tool.Registry {
	registry := newBaseToolRegistryWithProcess(workspaceDir, tool.SingleDirPolicy(workspaceDir), nil, semanticCfg...)
	return filterToolRegistryForAgentProfile(registry, profile, extraAllowed)
}

func filterToolRegistryForAgentProfile(registry *tool.Registry, profile agentPromptProfile, extraAllowed []string) *tool.Registry {
	if registry == nil {
		return nil
	}
	names := normalizeToolNames(append(append([]string(nil), profile.allowedToolIDs...), extraAllowed...))
	if len(names) == 0 {
		return registry
	}
	filtered := tool.NewRegistry()
	for _, name := range names {
		if tl, ok := registry.Get(name); ok {
			filtered.Register(tl)
		}
	}
	return filtered
}

func firstSemanticConfig(values ...memory.SemanticConfig) memory.SemanticConfig {
	if len(values) == 0 {
		return memory.SemanticConfig{}
	}
	return values[0]
}

func normalizeAllowedToolsForRegistry(raw []string, registry *tool.Registry) []string {
	if registry == nil || len(raw) == 0 {
		return nil
	}
	out := make([]string, 0, len(raw))
	seen := map[string]struct{}{}
	for _, item := range raw {
		name := tool.CanonicalToolName(item)
		if name == "" {
			continue
		}
		if _, exists := seen[name]; exists {
			continue
		}
		if _, ok := registry.Get(name); !ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	return out
}

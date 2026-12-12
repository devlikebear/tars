package config

import (
	"path/filepath"
	"strings"

	"github.com/devlikebear/tars/internal/llmdefaults"
)

func applyDefaults(cfg *Config) {
	if cfg == nil {
		return
	}
	defaults := defaultConfigValues()
	applyCoreDefaults(cfg, defaults)
	applyMemoryDefaults(cfg, defaults)
	applyCompactionDefaults(cfg, defaults)
	applyToolDefaults(cfg, defaults)
	applyAgentRuntimeDefaults(cfg, defaults)
	applyLLMPoolDefaults(cfg)
}

func applyCoreDefaults(cfg *Config, defaults Config) {
	if strings.TrimSpace(cfg.WorkspaceDir) == "" {
		cfg.WorkspaceDir = defaults.WorkspaceDir
	}
	cfg.PlanClarifyMode = strings.TrimSpace(strings.ToLower(cfg.PlanClarifyMode))
	switch cfg.PlanClarifyMode {
	case PlanClarifyModeSmart, PlanClarifyModeAuto, PlanClarifyModeAsk:
	default:
		cfg.PlanClarifyMode = defaults.PlanClarifyMode
	}
	cfg.APIAuthMode = strings.TrimSpace(strings.ToLower(cfg.APIAuthMode))
	switch cfg.APIAuthMode {
	case "off", "external-required", "required":
	default:
		cfg.APIAuthMode = defaults.APIAuthMode
	}
	cfg.DashboardAuthMode = strings.TrimSpace(strings.ToLower(cfg.DashboardAuthMode))
	switch cfg.DashboardAuthMode {
	case "inherit", "off":
	default:
		cfg.DashboardAuthMode = defaults.DashboardAuthMode
	}
	cfg.APIAuthToken = strings.TrimSpace(cfg.APIAuthToken)
	cfg.APIUserToken = strings.TrimSpace(cfg.APIUserToken)
	cfg.APIAdminToken = strings.TrimSpace(cfg.APIAdminToken)
	if cfg.APIMaxInflightChat <= 0 {
		cfg.APIMaxInflightChat = defaults.APIMaxInflightChat
	}
	if cfg.APIMaxInflightAgentRuns <= 0 {
		cfg.APIMaxInflightAgentRuns = defaults.APIMaxInflightAgentRuns
	}
	cfg.SessionDefaultID = strings.TrimSpace(cfg.SessionDefaultID)
	cfg.SessionTelegramScope = strings.TrimSpace(strings.ToLower(cfg.SessionTelegramScope))
	switch cfg.SessionTelegramScope {
	case "main", "per-user":
	default:
		cfg.SessionTelegramScope = defaults.SessionTelegramScope
	}
	cfg.StyleDirectnessDefault = normalizeStyleDefault(cfg.StyleDirectnessDefault, defaults.StyleDirectnessDefault)
	cfg.StyleHumorDefault = normalizeStyleDefault(cfg.StyleHumorDefault, defaults.StyleHumorDefault)
	cfg.StyleCautionDefault = normalizeStyleDefault(cfg.StyleCautionDefault, defaults.StyleCautionDefault)
	cfg.StyleAutonomyDefault = normalizeStyleDefault(cfg.StyleAutonomyDefault, defaults.StyleAutonomyDefault)
	cfg.ChannelsTelegramDMPolicy = strings.TrimSpace(strings.ToLower(cfg.ChannelsTelegramDMPolicy))
	switch cfg.ChannelsTelegramDMPolicy {
	case "pairing", "allowlist", "open", "disabled":
	default:
		cfg.ChannelsTelegramDMPolicy = defaults.ChannelsTelegramDMPolicy
	}
	cfg.TelegramBotToken = strings.TrimSpace(cfg.TelegramBotToken)
	if cfg.AgentMaxIterations <= 0 {
		cfg.AgentMaxIterations = defaults.AgentMaxIterations
	}
	if cfg.ToolsExecMaxTimeoutMS <= 0 {
		cfg.ToolsExecMaxTimeoutMS = defaults.ToolsExecMaxTimeoutMS
	}
	if cfg.ToolsProcessMaxTimeoutMS <= 0 {
		cfg.ToolsProcessMaxTimeoutMS = defaults.ToolsProcessMaxTimeoutMS
	}
	if cfg.UsageLimitDailyUSD <= 0 {
		cfg.UsageLimitDailyUSD = defaults.UsageLimitDailyUSD
	}
	if cfg.UsageLimitWeeklyUSD <= 0 {
		cfg.UsageLimitWeeklyUSD = defaults.UsageLimitWeeklyUSD
	}
	if cfg.UsageLimitMonthlyUSD <= 0 {
		cfg.UsageLimitMonthlyUSD = defaults.UsageLimitMonthlyUSD
	}
	if cfg.UsageDailyTokenBudget < 0 {
		cfg.UsageDailyTokenBudget = defaults.UsageDailyTokenBudget
	}
	cfg.UsageLimitMode = strings.TrimSpace(strings.ToLower(cfg.UsageLimitMode))
	switch cfg.UsageLimitMode {
	case "soft", "hard":
	default:
		cfg.UsageLimitMode = defaults.UsageLimitMode
	}
	if cfg.UsagePriceOverrides == nil {
		cfg.UsagePriceOverrides = map[string]UsagePrice{}
	}
	if cfg.CronRunHistoryLimit <= 0 {
		cfg.CronRunHistoryLimit = defaults.CronRunHistoryLimit
	}
}

func normalizeStyleDefault(value int, fallback int) int {
	if value < 0 {
		return fallback
	}
	if value > 100 {
		return 100
	}
	return value
}

func normalizeLLMReasoningEffort(raw string) string {
	switch strings.TrimSpace(strings.ToLower(raw)) {
	case "":
		return ""
	case "none", "off", "disabled":
		return "none"
	case "minimal", "min":
		return "minimal"
	case "low":
		return "low"
	case "medium", "med":
		return "medium"
	case "high":
		return "high"
	case "veryhigh", "very-high", "very_high", "xhigh":
		return "high"
	default:
		return ""
	}
}

func normalizeLLMServiceTier(raw string) string {
	switch strings.TrimSpace(strings.ToLower(raw)) {
	case "":
		return ""
	case "auto", "default", "flex", "priority":
		return strings.TrimSpace(strings.ToLower(raw))
	default:
		return ""
	}
}

// localEmbedProvider is the memory_embed_provider value for the embedding
// sidecar TARS manages itself (internal/localembed).
const localEmbedProvider = "local"

func applyMemoryDefaults(cfg *Config, defaults Config) {
	cfg.MemoryEmbedProvider = strings.TrimSpace(strings.ToLower(cfg.MemoryEmbedProvider))
	if cfg.MemoryEmbedProvider == "" {
		cfg.MemoryEmbedProvider = defaults.MemoryEmbedProvider
	}
	// The default endpoint and model belong to the default provider; another
	// provider must not inherit Gemini's URL or model name. Load seeds the
	// config with Default() before the file is merged, so a field the file
	// leaves out arrives here holding Gemini's value: treat that value as
	// unset. 768 is cleared for local only — it is not one of the default
	// local model's sizes (1024/512/256/128), while it is a valid choice for
	// an OpenAI model.
	sameAsDefault := cfg.MemoryEmbedProvider == defaults.MemoryEmbedProvider
	cfg.MemoryEmbedBaseURL = strings.TrimSpace(cfg.MemoryEmbedBaseURL)
	cfg.MemoryEmbedModel = strings.TrimSpace(cfg.MemoryEmbedModel)
	if !sameAsDefault {
		if cfg.MemoryEmbedBaseURL == defaults.MemoryEmbedBaseURL {
			cfg.MemoryEmbedBaseURL = ""
		}
		if cfg.MemoryEmbedModel == defaults.MemoryEmbedModel {
			cfg.MemoryEmbedModel = ""
		}
		if cfg.MemoryEmbedProvider == localEmbedProvider && cfg.MemoryEmbedDimensions == defaults.MemoryEmbedDimensions {
			cfg.MemoryEmbedDimensions = 0
		}
	}
	if cfg.MemoryEmbedBaseURL == "" {
		switch {
		case sameAsDefault:
			cfg.MemoryEmbedBaseURL = defaults.MemoryEmbedBaseURL
		case cfg.MemoryEmbedProvider == llmdefaults.ProviderOpenAI:
			cfg.MemoryEmbedBaseURL = llmdefaults.OpenAIBaseURL
		case cfg.MemoryEmbedProvider == localEmbedProvider:
			cfg.MemoryEmbedBaseURL = DefaultLocalEmbedBaseURL
		}
	}
	cfg.MemoryEmbedAPIKey = strings.TrimSpace(cfg.MemoryEmbedAPIKey)
	if cfg.MemoryEmbedModel == "" {
		switch {
		case sameAsDefault:
			cfg.MemoryEmbedModel = defaults.MemoryEmbedModel
		case cfg.MemoryEmbedProvider == localEmbedProvider:
			cfg.MemoryEmbedModel = DefaultLocalEmbedModel
		}
	}
	if cfg.MemoryEmbedDimensions <= 0 {
		cfg.MemoryEmbedDimensions = defaults.MemoryEmbedDimensions
		if cfg.MemoryEmbedProvider == localEmbedProvider {
			cfg.MemoryEmbedDimensions = DefaultLocalEmbedDimensions
		}
	}
}

func applyCompactionDefaults(cfg *Config, defaults Config) {
	if cfg.CompactionTriggerTokens <= 0 {
		cfg.CompactionTriggerTokens = defaults.CompactionTriggerTokens
	}
	if cfg.CompactionKeepRecentTokens <= 0 {
		cfg.CompactionKeepRecentTokens = defaults.CompactionKeepRecentTokens
	}
	if cfg.CompactionKeepRecentFraction <= 0 {
		cfg.CompactionKeepRecentFraction = defaults.CompactionKeepRecentFraction
	}
	cfg.CompactionLLMMode = strings.TrimSpace(strings.ToLower(cfg.CompactionLLMMode))
	switch cfg.CompactionLLMMode {
	case "", "auto":
		cfg.CompactionLLMMode = defaults.CompactionLLMMode
	case "deterministic":
	default:
		cfg.CompactionLLMMode = defaults.CompactionLLMMode
	}
	if cfg.CompactionLLMTimeoutSeconds <= 0 {
		cfg.CompactionLLMTimeoutSeconds = defaults.CompactionLLMTimeoutSeconds
	}
}

func applyToolDefaults(cfg *Config, defaults Config) {
	cfg.ToolsWebSearchProvider = strings.TrimSpace(strings.ToLower(cfg.ToolsWebSearchProvider))
	if cfg.ToolsWebSearchProvider == "" {
		cfg.ToolsWebSearchProvider = defaults.ToolsWebSearchProvider
	}
	cfg.ToolsDefaultSet = strings.TrimSpace(strings.ToLower(cfg.ToolsDefaultSet))
	switch cfg.ToolsDefaultSet {
	case "", "standard":
		cfg.ToolsDefaultSet = defaults.ToolsDefaultSet
	case "minimal":
	default:
		cfg.ToolsDefaultSet = defaults.ToolsDefaultSet
	}
	if cfg.ToolsWebSearchPerplexityModel == "" {
		cfg.ToolsWebSearchPerplexityModel = defaults.ToolsWebSearchPerplexityModel
	}
	if cfg.ToolsWebSearchPerplexityBaseURL == "" {
		cfg.ToolsWebSearchPerplexityBaseURL = defaults.ToolsWebSearchPerplexityBaseURL
	}
	if cfg.ToolsWebSearchRustXNGBaseURL == "" {
		cfg.ToolsWebSearchRustXNGBaseURL = defaults.ToolsWebSearchRustXNGBaseURL
	}
	if cfg.ToolsWebSearchAsideEngine == "" {
		cfg.ToolsWebSearchAsideEngine = defaults.ToolsWebSearchAsideEngine
	}
	if cfg.ToolsWebSearchCacheTTLSeconds <= 0 {
		cfg.ToolsWebSearchCacheTTLSeconds = defaults.ToolsWebSearchCacheTTLSeconds
	}
}

func applyAgentRuntimeDefaults(cfg *Config, defaults Config) {
	if cfg.AgentRuntimeAgentsWatchDebounceMS <= 0 {
		cfg.AgentRuntimeAgentsWatchDebounceMS = defaults.AgentRuntimeAgentsWatchDebounceMS
	}
	if cfg.AgentRuntimeRunsMaxRecords <= 0 {
		cfg.AgentRuntimeRunsMaxRecords = defaults.AgentRuntimeRunsMaxRecords
	}
	if cfg.AgentRuntimeChannelsMaxMessagesPerChannel <= 0 {
		cfg.AgentRuntimeChannelsMaxMessagesPerChannel = defaults.AgentRuntimeChannelsMaxMessagesPerChannel
	}
	if cfg.AgentRuntimeSubagentsMaxThreads <= 0 {
		cfg.AgentRuntimeSubagentsMaxThreads = defaults.AgentRuntimeSubagentsMaxThreads
	}
	if cfg.AgentRuntimeSubagentsMaxDepth <= 0 {
		cfg.AgentRuntimeSubagentsMaxDepth = defaults.AgentRuntimeSubagentsMaxDepth
	}
	if cfg.AgentRuntimeConsensusMaxFanout <= 0 {
		cfg.AgentRuntimeConsensusMaxFanout = defaults.AgentRuntimeConsensusMaxFanout
	}
	if cfg.AgentRuntimeConsensusBudgetTokens <= 0 {
		cfg.AgentRuntimeConsensusBudgetTokens = defaults.AgentRuntimeConsensusBudgetTokens
	}
	if cfg.AgentRuntimeConsensusBudgetUSD <= 0 {
		cfg.AgentRuntimeConsensusBudgetUSD = defaults.AgentRuntimeConsensusBudgetUSD
	}
	if cfg.AgentRuntimeConsensusTimeoutSeconds <= 0 {
		cfg.AgentRuntimeConsensusTimeoutSeconds = defaults.AgentRuntimeConsensusTimeoutSeconds
	}
	if cfg.AgentRuntimeConsensusAllowedAliases == nil {
		cfg.AgentRuntimeConsensusAllowedAliases = append([]string{}, defaults.AgentRuntimeConsensusAllowedAliases...)
	}
	if cfg.AgentRuntimeConsensusConcurrentRuns <= 0 {
		cfg.AgentRuntimeConsensusConcurrentRuns = defaults.AgentRuntimeConsensusConcurrentRuns
	}
	if strings.TrimSpace(cfg.AgentRuntimePersistenceDir) == "" {
		cfg.AgentRuntimePersistenceDir = defaultAgentRuntimePersistenceDir(cfg.WorkspaceDir)
	}
	if cfg.AgentRuntimeArchiveRetentionDays <= 0 {
		cfg.AgentRuntimeArchiveRetentionDays = defaults.AgentRuntimeArchiveRetentionDays
	}
	if cfg.AgentRuntimeArchiveMaxFileBytes <= 0 {
		cfg.AgentRuntimeArchiveMaxFileBytes = defaults.AgentRuntimeArchiveMaxFileBytes
	}
	if strings.TrimSpace(cfg.AgentRuntimeArchiveDir) == "" {
		cfg.AgentRuntimeArchiveDir = defaultAgentRuntimeArchiveDir(cfg.WorkspaceDir)
	}
	if cfg.MCPCommandAllowlist == nil {
		cfg.MCPCommandAllowlist = append([]string{}, defaults.MCPCommandAllowlist...)
	}
}

func defaultAgentRuntimePersistenceDir(workspaceDir string) string {
	return filepath.Join(strings.TrimSpace(workspaceDir), "_shared", "agentruntime")
}

func defaultAgentRuntimeArchiveDir(workspaceDir string) string {
	return filepath.Join(defaultAgentRuntimePersistenceDir(workspaceDir), "archive")
}

// SetWorkspaceDir points a loaded config at another workspace, as the
// --workspace-dir flag does after Load has filled in defaults. Paths whose
// defaults were derived from the old workspace move with it; paths the
// config set explicitly stay where they are. Assigning cfg.WorkspaceDir
// directly would leave the derived paths under the old workspace.
func SetWorkspaceDir(cfg *Config, workspaceDir string) {
	if cfg == nil {
		return
	}
	previous := cfg.WorkspaceDir
	cfg.WorkspaceDir = workspaceDir
	if cfg.AgentRuntimePersistenceDir == defaultAgentRuntimePersistenceDir(previous) {
		cfg.AgentRuntimePersistenceDir = defaultAgentRuntimePersistenceDir(workspaceDir)
	}
	if cfg.AgentRuntimeArchiveDir == defaultAgentRuntimeArchiveDir(previous) {
		cfg.AgentRuntimeArchiveDir = defaultAgentRuntimeArchiveDir(workspaceDir)
	}
}

// applyLLMPoolDefaults fills in Kind-specific defaults for each entry in
// cfg.LLMProviders and normalizes per-tier knobs in cfg.LLMTiers.
//
// For each provider pool entry:
//   - AuthMode defaults based on Kind (openai-codex → oauth,
//     claude-code-cli and antigravity-cli → cli, everything else → api-key)
//   - BaseURL defaults to the canonical endpoint for the Kind
//   - APIKey defaults to the conventional env var for the Kind
//     when the user did not set one explicitly
//
// OAuth token source is derived from Kind at resolution time via
// llmdefaults.OAuthProvider — see ResolveLLMTier.
//
// For each tier binding:
//   - ReasoningEffort is normalized (aliases like "med" → "medium")
//   - ServiceTier is normalized to a canonical value
//   - negative ThinkingBudget, MaxTokens, and ContextWindow are clamped to 0
//   - BetaFeatures is trimmed, de-duplicated, and emptied to nil
//
// This function is the new-schema equivalent of the deleted
// applyProviderDefaults + the LLM section of applyCoreDefaults.
//
// Validation of tier-to-provider references and missing tiers happens
// at router build time via ResolveAllLLMTiers — this function never
// errors, it only fills in blanks.
func applyLLMPoolDefaults(cfg *Config) {
	for alias, p := range cfg.LLMProviders {
		p.Kind = strings.ToLower(strings.TrimSpace(p.Kind))
		p.AuthMode = strings.ToLower(strings.TrimSpace(p.AuthMode))
		p.BaseURL = strings.TrimSpace(p.BaseURL)
		p.APIKey = strings.TrimSpace(p.APIKey)

		defaults, ok := llmdefaults.ForKind(p.Kind)
		if p.AuthMode == "" {
			if ok && defaults.AuthMode != "" {
				p.AuthMode = defaults.AuthMode
			} else {
				p.AuthMode = "api-key"
			}
		}
		if ok {
			if p.BaseURL == "" {
				p.BaseURL = defaults.BaseURL
			}
			if p.APIKey == "" {
				p.APIKey = llmdefaults.APIKeyFromEnv(defaults)
			}
			// Preserve the existing behavior for providers that cannot satisfy
			// explicit api-key mode without a key.
			if p.AuthMode == "api-key" && p.APIKey == "" && defaults.AuthModeWhenAPIKeyAbsent != "" {
				p.AuthMode = defaults.AuthModeWhenAPIKeyAbsent
			}
		}

		cfg.LLMProviders[alias] = p
	}

	for tier, b := range cfg.LLMTiers {
		b.Provider = strings.TrimSpace(b.Provider)
		b.Model = strings.TrimSpace(b.Model)
		b.ReasoningEffort = normalizeLLMReasoningEffort(b.ReasoningEffort)
		if b.ThinkingBudget < 0 {
			b.ThinkingBudget = 0
		}
		if b.MaxTokens < 0 {
			b.MaxTokens = 0
		}
		if b.ContextWindow < 0 {
			b.ContextWindow = 0
		}
		b.ServiceTier = normalizeLLMServiceTier(b.ServiceTier)
		b.BetaFeatures = normalizeLLMBetaFeatures(b.BetaFeatures)
		cfg.LLMTiers[tier] = b
	}

	cfg.LLMDefaultTier = strings.ToLower(strings.TrimSpace(cfg.LLMDefaultTier))
	if cfg.LLMDefaultTier == "" {
		cfg.LLMDefaultTier = "standard"
	}

	cfg.LLMRoleDefaults = normalizeLLMRoleDefaults(cfg.LLMRoleDefaults)
	if cfg.LLMRoleDefaults == nil {
		cfg.LLMRoleDefaults = map[string]string{}
	}
	// Roles whose calls are small classifications run on the light tier
	// unless the config says otherwise; without this they fell through to
	// the default tier (standard).
	for _, role := range []string{"computer_use", "pulse_decider", "initiative", "dev_memory"} {
		if cfg.LLMRoleDefaults[role] == "" {
			cfg.LLMRoleDefaults[role] = "light"
		}
	}
	// A focus pipeline's harness lessons (tars#1291) outlive it: heavy
	// unless the config says otherwise.
	if cfg.LLMRoleDefaults["focus_harness"] == "" {
		cfg.LLMRoleDefaults["focus_harness"] = "heavy"
	}
}

// normalizeLLMRoleDefaults lowercases + trims both keys and values and
// drops empty entries. Unknown role names are NOT rejected here —
// validation happens at router build time via llm.ParseRole so that
// this package does not import internal/llm.
func normalizeLLMRoleDefaults(src map[string]string) map[string]string {
	if len(src) == 0 {
		return src
	}
	out := make(map[string]string, len(src))
	for role, tier := range src {
		role = strings.ToLower(strings.TrimSpace(role))
		tier = strings.ToLower(strings.TrimSpace(tier))
		if role == "" || tier == "" {
			continue
		}
		out[role] = tier
	}
	return out
}

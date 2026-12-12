package config

import (
	"os"
	"path/filepath"

	"github.com/devlikebear/tars/internal/llmdefaults"
)

// TarsHomeDir returns the base directory for TARS data (~/.tars).
func TarsHomeDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".", ".tars")
	}
	return filepath.Join(home, ".tars")
}

// FixedConfigPath returns the fixed config file path (~/.tars/config/config.yaml).
// This path is not user-overridable; all commands use it.
func FixedConfigPath() string {
	return filepath.Join(TarsHomeDir(), "config", "config.yaml")
}

// DefaultWorkspaceDir returns the default workspace directory (~/.tars/workspace).
func DefaultWorkspaceDir() string {
	return filepath.Join(TarsHomeDir(), "workspace")
}

// Plan clarify mode constants — keep in sync with the values rendered by
// the Settings dropdown and the prompt branches in internal/prompt/builder.go.
const (
	PlanClarifyModeSmart = "smart"
	PlanClarifyModeAuto  = "auto"
	PlanClarifyModeAsk   = "ask"
)

const (
	defaultPlanClarifyMode                     = PlanClarifyModeSmart
	defaultSessionTelegramScope                = "main"
	defaultStyleDirectness                     = 70
	defaultStyleHumor                          = 20
	defaultStyleCaution                        = 60
	defaultStyleAutonomy                       = 40
	defaultAPIAuthMode                         = "required"
	defaultDashboardAuthMode                   = "inherit"
	defaultAPIMaxInflightChat                  = 2
	defaultAPIMaxInflightAgentRuns             = 4
	defaultRemoteAccessTailscaleServeHTTPSPort = 443
	defaultMemoryEmbedProvider                 = "gemini"
	defaultMemoryEmbedModel                    = "gemini-embedding-2-preview"
	defaultMemoryEmbedDimensions               = 768

	// DefaultLocalEmbedBaseURL, DefaultLocalEmbedModel and
	// defaultLocalEmbedDimensions apply when memory_embed_provider is
	// "local": the embedding sidecar TARS installs and runs itself.
	DefaultLocalEmbedBaseURL                   = "http://127.0.0.1:43181/v1"
	DefaultLocalEmbedModel                     = "kakaocorp/kanana-2-1.3b-embedding"
	DefaultLocalEmbedDimensions                = 1024
	defaultUsageLimitDailyUSD                  = 10.0
	defaultUsageLimitWeeklyUSD                 = 50.0
	defaultUsageLimitMonthlyUSD                = 150.0
	defaultUsageDailyTokenBudget               = 0
	defaultUsageLimitMode                      = "soft"
	defaultAgentMaxIterations                  = 200
	defaultExecMaxTimeoutMS                    = 300000
	defaultProcessMaxTimeoutMSConfig           = 1800000
	defaultCronRunHistoryLimit                 = 200
	defaultCompactionTriggerTokens             = 100000
	defaultCompactionKeepRecentTokens          = 12000
	defaultCompactionKeepRecentFraction        = 0.30
	defaultCompactionLLMMode                   = "auto"
	defaultCompactionLLMTimeoutSeconds         = 15
	defaultToolsDefaultSet                     = "standard"
	defaultToolsWebSearchProvider              = "brave"
	defaultPerplexityModel                     = "sonar"
	defaultPerplexityBaseURL                   = "https://api.perplexity.ai/chat/completions"
	defaultRustXNGBaseURL                      = "http://127.0.0.1:29483"
	defaultAsideSearchEngine                   = "google"
	defaultToolsWebSearchCacheTTLSeconds       = 60
	defaultAgentRuntimeWatchDebounceMS         = 200
	defaultAgentRuntimeRunsMaxRecords          = 2000
	defaultAgentRuntimeChannelsMaxMessages     = 500
	defaultAgentRuntimeSubagentsMaxThreads     = 4
	defaultAgentRuntimeSubagentsMaxDepth       = 1
	defaultAgentRuntimeConsensusMaxFanout      = 3
	defaultAgentRuntimeConsensusBudgetTokens   = 20000
	defaultAgentRuntimeConsensusBudgetUSD      = 0.50
	defaultAgentRuntimeConsensusTimeoutSecs    = 120
	defaultAgentRuntimeConsensusConcurrentRuns = 1
	defaultAgentRuntimeArchiveRetentionDays    = 30
	defaultAgentRuntimeArchiveMaxFileBytes     = 10485760
	defaultWorkSchedulerMaxWorkers             = 4
	defaultWorkSchedulerLeaseSeconds           = 60
	defaultWorkSchedulerHeartbeatSeconds       = 20
	defaultWorkSchedulerPollMilliseconds       = 250
	defaultChannelsTelegramDMPolicy            = "pairing"
	defaultSkillsBundledDir                    = "./skills"
	defaultPluginsBundledDir                   = "./plugins"
)

// DefaultDevMemoryBackfillDays is how far back development memory reads on
// the first read of a log (decision M12).
const DefaultDevMemoryBackfillDays = 14

// DefaultDevMemoryDailyCalls caps development memory's extraction calls a
// day (decision M6).
const DefaultDevMemoryDailyCalls = 40

// DefaultDevMemoryConfirmSessions is how many distinct sessions confirm a
// development memory (decision M5).
const DefaultDevMemoryConfirmSessions = 2

func defaultConfigValues() Config {
	return Config{
		RuntimeConfig: RuntimeConfig{
			WorkspaceDir:           DefaultWorkspaceDir(),
			SessionTelegramScope:   defaultSessionTelegramScope,
			SessionAutoArchiveDays: 7,
			SessionAutoDeleteDays:  30,
			StyleDirectnessDefault: defaultStyleDirectness,
			StyleHumorDefault:      defaultStyleHumor,
			StyleCautionDefault:    defaultStyleCaution,
			StyleAutonomyDefault:   defaultStyleAutonomy,
			PlanClarifyMode:        defaultPlanClarifyMode,
		},
		APIConfig: APIConfig{
			APIAuthMode:             defaultAPIAuthMode,
			DashboardAuthMode:       defaultDashboardAuthMode,
			APIMaxInflightChat:      defaultAPIMaxInflightChat,
			APIMaxInflightAgentRuns: defaultAPIMaxInflightAgentRuns,
		},
		RemoteAccessConfig: RemoteAccessConfig{
			RemoteAccessTailscaleServeHTTPSPort: defaultRemoteAccessTailscaleServeHTTPSPort,
		},
		// LLMConfig: left empty here. Defaults live in applyLLMPoolDefaults
		// (base_url / api_key / auth_mode auto-fill per Kind) and the
		// checked-in config/default.yaml provides a minimal pool +
		// tiers so first-run works without any local config.
		LLMConfig: LLMConfig{ClaudeCodeCLITarsTools: true, ClaudeCodeCLIFileEditHook: true},
		MemoryConfig: MemoryConfig{
			MemorySemanticEnabled:    false,
			MemoryEmbedProvider:      defaultMemoryEmbedProvider,
			MemoryEmbedBaseURL:       llmdefaults.GeminiNativeBaseURL,
			MemoryEmbedModel:         defaultMemoryEmbedModel,
			MemoryEmbedDimensions:    defaultMemoryEmbedDimensions,
			DevMemoryClaudeCode:      true,
			DevMemoryCodex:           true,
			DevMemoryBackfillDays:    DefaultDevMemoryBackfillDays,
			DevMemoryDailyCalls:      DefaultDevMemoryDailyCalls,
			DevMemoryConfirmSessions: DefaultDevMemoryConfirmSessions,
		},
		UsageConfig: UsageConfig{
			UsageLimitDailyUSD:    defaultUsageLimitDailyUSD,
			UsageLimitWeeklyUSD:   defaultUsageLimitWeeklyUSD,
			UsageLimitMonthlyUSD:  defaultUsageLimitMonthlyUSD,
			UsageDailyTokenBudget: defaultUsageDailyTokenBudget,
			UsageLimitMode:        defaultUsageLimitMode,
		},
		AutomationConfig: AutomationConfig{
			AgentMaxIterations:  defaultAgentMaxIterations,
			CronRunHistoryLimit: defaultCronRunHistoryLimit,
			NotifyWhenNoClients: true,

			// Pulse watchdog defaults — see internal/pulse for semantics.
			PulseEnabled:                    true,
			PulseInterval:                   "1m",
			PulseTimeout:                    "2m",
			PulseActiveHours:                "00:00-24:00",
			PulseTimezone:                   "Local",
			PulseMinSeverity:                "warn",
			PulseDecider:                    "rules",
			PulseAllowedAutofixes:           []string{"compress_old_logs", "auto_continue_chat"},
			PulseNotifyTelegram:             false,
			PulseNotifySessionEvents:        true,
			PulseCronFailureThreshold:       3,
			PulseStuckRunMinutes:            60,
			PulseDiskWarnPercent:            85,
			PulseDiskCriticalPercent:        95,
			PulseDeliveryFailureThreshold:   3,
			PulseDeliveryFailureWindow:      "10m",
			PulseReflectionFailureThreshold: 3,

			// Reflection nightly batch defaults — see internal/reflection.
			ReflectionEnabled:             true,
			ReflectionSleepWindow:         "02:00-05:00",
			ReflectionTimezone:            "Local",
			ReflectionTickInterval:        "5m",
			ReflectionEmptySessionAge:     "24h",
			ReflectionMemoryLookbackHours: 24,
			ReflectionMaxTurnsPerSession:  20,
		},
		CompactionConfig: CompactionConfig{
			CompactionTriggerTokens:      defaultCompactionTriggerTokens,
			CompactionKeepRecentTokens:   defaultCompactionKeepRecentTokens,
			CompactionKeepRecentFraction: defaultCompactionKeepRecentFraction,
			CompactionLLMMode:            defaultCompactionLLMMode,
			CompactionLLMTimeoutSeconds:  defaultCompactionLLMTimeoutSeconds,
		},
		ToolConfig: ToolConfig{
			ToolsDefaultSet:                     defaultToolsDefaultSet,
			ToolsWebSearchProvider:              defaultToolsWebSearchProvider,
			ToolsWebSearchPerplexityModel:       defaultPerplexityModel,
			ToolsWebSearchPerplexityBaseURL:     defaultPerplexityBaseURL,
			ToolsWebSearchRustXNGBaseURL:        defaultRustXNGBaseURL,
			ToolsWebSearchAsideEngine:           defaultAsideSearchEngine,
			ToolsWebSearchCacheTTLSeconds:       defaultToolsWebSearchCacheTTLSeconds,
			ToolsExecMaxTimeoutMS:               defaultExecMaxTimeoutMS,
			ToolsComputerUseEnabled:             true,
			ToolsComputerUseBackend:             "llm",
			ToolsComputerUseDriver:              "cua-driver",
			ToolsComputerUseMaxSteps:            25,
			ToolsComputerUseStepTimeoutSeconds:  15,
			ToolsComputerUseTotalTimeoutSeconds: 300,
			ToolsComputerUseExposeValues:        true,
			ToolsProcessMaxTimeoutMS:            defaultProcessMaxTimeoutMSConfig,
		},
		AgentRuntimeConfig: AgentRuntimeConfig{
			AgentRuntimeAgentsWatch:                   true,
			AgentRuntimeAgentsWatchDebounceMS:         defaultAgentRuntimeWatchDebounceMS,
			AgentRuntimePersistenceEnabled:            true,
			AgentRuntimeRunsPersistenceEnabled:        true,
			AgentRuntimeChannelsPersistenceEnabled:    true,
			AgentRuntimeRunsMaxRecords:                defaultAgentRuntimeRunsMaxRecords,
			AgentRuntimeChannelsMaxMessagesPerChannel: defaultAgentRuntimeChannelsMaxMessages,
			AgentRuntimeSubagentsMaxThreads:           defaultAgentRuntimeSubagentsMaxThreads,
			AgentRuntimeSubagentsMaxDepth:             defaultAgentRuntimeSubagentsMaxDepth,
			AgentRuntimeConsensusEnabled:              false,
			AgentRuntimeConsensusMaxFanout:            defaultAgentRuntimeConsensusMaxFanout,
			AgentRuntimeConsensusBudgetTokens:         defaultAgentRuntimeConsensusBudgetTokens,
			AgentRuntimeConsensusBudgetUSD:            defaultAgentRuntimeConsensusBudgetUSD,
			AgentRuntimeConsensusTimeoutSeconds:       defaultAgentRuntimeConsensusTimeoutSecs,
			AgentRuntimeConsensusAllowedAliases:       []string{},
			AgentRuntimeConsensusConcurrentRuns:       defaultAgentRuntimeConsensusConcurrentRuns,
			AgentRuntimeRestoreOnStartup:              true,
			AgentRuntimeReportSummaryEnabled:          true,
			AgentRuntimeArchiveEnabled:                false,
			AgentRuntimeArchiveRetentionDays:          defaultAgentRuntimeArchiveRetentionDays,
			AgentRuntimeArchiveMaxFileBytes:           defaultAgentRuntimeArchiveMaxFileBytes,
		},
		WorkLedger: WorkLedgerConfig{
			Enabled:                   true,
			SchedulerEnabled:          true,
			SchedulerMaxWorkers:       defaultWorkSchedulerMaxWorkers,
			SchedulerLeaseSeconds:     defaultWorkSchedulerLeaseSeconds,
			SchedulerHeartbeatSeconds: defaultWorkSchedulerHeartbeatSeconds,
			SchedulerPollMilliseconds: defaultWorkSchedulerPollMilliseconds,
			enabledSet:                true,
			schedulerEnabledSet:       true,
		},
		ChannelConfig: ChannelConfig{
			ChannelsTelegramDMPolicy:       defaultChannelsTelegramDMPolicy,
			ChannelsTelegramPollingEnabled: true,
		},
		Initiative: InitiativeConfig{
			Mode:                    "shadow",
			Backend:                 "llm",
			Tick:                    "1m",
			QuietHours:              "23:00-07:00",
			DailyCap:                6,
			Cooldown:                "45m",
			DailyTextCalls:          60,
			DailySpeakCalls:         12,
			ReplyWindow:             "30m",
			ArrivalBrief:            true,
			arrivalBriefSet:         true,
			CheckInButtons:          true,
			checkInButtonsSet:       true,
			QuietRequestedThreshold: 0.55,
			UserStrainedThreshold:   0.60,
			SpecialDayThreshold:     0.55,
		},
		Jev: JevConfig{TimeoutSeconds: 10},
		Companion: CompanionConfig{
			Enabled:    true,
			enabledSet: true,
		},
		ExtensionConfig: ExtensionConfig{
			SkillsEnabled:          true,
			SkillsWatch:            true,
			SkillsWatchDebounceMS:  defaultAgentRuntimeWatchDebounceMS,
			SkillsBundledDir:       defaultSkillsBundledDir,
			PluginsEnabled:         true,
			PluginsWatch:           true,
			PluginsWatchDebounceMS: defaultAgentRuntimeWatchDebounceMS,
			PluginsBundledDir:      defaultPluginsBundledDir,
			MCPCommandAllowlist:    []string{},
		},
	}
}

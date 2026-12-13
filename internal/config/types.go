package config

type MCPServer struct {
	Name          string            `json:"name"`
	Command       string            `json:"command,omitempty"`
	Args          []string          `json:"args,omitempty"`
	Env           map[string]string `json:"env,omitempty"`
	Transport     string            `json:"transport,omitempty"`
	URL           string            `json:"url,omitempty"`
	Headers       map[string]string `json:"headers,omitempty"`
	AuthMode      string            `json:"auth_mode,omitempty"`
	AuthTokenEnv  string            `json:"auth_token_env,omitempty"`
	OAuthProvider string            `json:"oauth_provider,omitempty"`
	Source        string            `json:"source,omitempty"`
}

type UsagePrice struct {
	InputPer1MUSD      float64 `json:"input_per_1m_usd"`
	OutputPer1MUSD     float64 `json:"output_per_1m_usd"`
	CacheReadPer1MUSD  float64 `json:"cache_read_per_1m_usd,omitempty"`
	CacheWritePer1MUSD float64 `json:"cache_write_per_1m_usd,omitempty"`
}

type AgentRuntimeAgent struct {
	Name           string            `json:"name"`
	Description    string            `json:"description,omitempty"`
	Command        string            `json:"command"`
	Args           []string          `json:"args,omitempty"`
	Env            map[string]string `json:"env,omitempty"`
	WorkingDir     string            `json:"working_dir,omitempty"`
	TimeoutSeconds int               `json:"timeout_seconds,omitempty"`
	Enabled        bool              `json:"enabled,omitempty"`
}

type RuntimeConfig struct {
	WorkspaceDir     string
	SessionDefaultID string
	// SessionAutoArchiveDays archives a session not updated for this many
	// days; SessionAutoDeleteDays deletes one archived and untouched for
	// this many more. 0 turns that step off.
	SessionAutoArchiveDays int
	SessionAutoDeleteDays  int
	// Whether each was set explicitly, so an explicit 0 survives merging.
	sessionAutoArchiveDaysSet bool
	sessionAutoDeleteDaysSet  bool
	SessionTelegramScope      string
	StyleDirectnessDefault    int
	StyleHumorDefault         int
	StyleCautionDefault       int
	StyleAutonomyDefault      int
	LogLevel                  string
	LogFile                   string
	LogRotateMaxSizeMB        int
	LogRotateMaxDays          int
	LogRotateMaxBackups       int
	// PlanClarifyMode controls whether the LLM asks clarifying questions
	// before drafting a plan. One of "smart" (default), "auto", or "ask".
	// See internal/prompt/builder.go for behavior per mode.
	PlanClarifyMode string
}

type APIConfig struct {
	APIAuthMode               string
	DashboardAuthMode         string
	APIAuthToken              string
	APIUserToken              string
	APIAdminToken             string
	APIAllowInsecureLocalAuth bool
	APIMaxInflightChat        int
	APIMaxInflightAgentRuns   int
}

type RemoteAccessConfig struct {
	RemoteAccessTailscaleServeEnabled   bool
	RemoteAccessTailscaleServeHTTPSPort int
}

// LLMConfig holds the named provider pool + tier bindings that together
// describe every LLM endpoint TARS will call. See the llm section of
// config/tars.config.example.yaml for the annotated schema.
//
// Legacy flat fields (LLMProvider, LLMAuthMode, ..., LLMTierHeavy/Standard/
// Light) were removed in the cutover commit — user configs must migrate
// to llm_providers + llm_tiers.
type LLMConfig struct {
	// LLMProviders is the named provider pool. Each entry describes
	// "where to call + how to authenticate" — credentials, base URL,
	// auth mode. It does NOT carry a model; models are bound at the
	// tier level via LLMTierBinding. One provider can therefore serve
	// multiple models by being referenced from multiple tiers.
	LLMProviders map[string]LLMProviderSettings

	// LLMTiers binds each tier name (typically "heavy"/"standard"/"light")
	// to a provider alias (key in LLMProviders) + a concrete model + the
	// optional per-call knobs. A tier's binding.Provider must exist in
	// LLMProviders or resolution errors.
	LLMTiers map[string]LLMTierBinding

	// LLMDefaultTier is the tier used when a role has no explicit
	// mapping in LLMRoleDefaults. Must be a key in LLMTiers.
	LLMDefaultTier string

	// LLMRoleDefaults maps a canonical role name (e.g. "chat_main",
	// "pulse_decider") to a tier name ("heavy"|"standard"|"light"). Roles
	// absent from the map fall back to LLMDefaultTier. Role names are
	// validated at router build time via llm.ParseRole — this package
	// does not import internal/llm.
	LLMRoleDefaults map[string]string

	// LLMEngines registers more engines — a provider alias and a model —
	// than the tiers name (docs/plans focus v3 phase 1). Every tier binding
	// is an engine already; an entry here adds one a task can be moved to
	// without becoming a fourth tier. Each is addressed by an engine ref the
	// server assigns (llmengine.RefOf), never by a token, command or URL.
	LLMEngines []LLMEngineBinding

	// ClaudeCodeCLIPermissionMode selects the value passed to
	// `claude -p --permission-mode` when the active tier uses the
	// claude-code-cli provider. Allowed values: "auto" (default), "default",
	// "acceptEdits", "plan", "dontAsk", "bypassPermissions".
	// Empty/unknown values degrade to "auto" inside the provider. Other
	// providers ignore this.
	ClaudeCodeCLIPermissionMode string
	// ClaudeCodeCLITarsTools serves the session's TARS tools (memory, cron,
	// sessions, tasks, ...) to a claude-code-cli chat turn as an MCP server
	// named "tars". On by default; an explicit false leaves such a turn with
	// Claude Code's own tools only. Tools Claude Code already has (files,
	// shell, web) are never served. Other providers ignore this.
	ClaudeCodeCLITarsTools    bool
	claudeCodeCLITarsToolsSet bool
	// ClaudeCodeCLIInheritMCP lets claude-code-cli runs also load the MCP
	// servers Claude Code is configured with outside TARS: user and project
	// scope, plugins, and the connectors of the signed-in claude.ai account
	// (mail, calendar, drive). Off by default: a run loads only the MCP
	// servers TARS is configured with (extensions.mcp, a session's
	// mcp_servers_extra) and the TARS tool bridge.
	ClaudeCodeCLIInheritMCP bool
	// LLMLogPayloads (llm.log_payloads) writes the text a model is sent and
	// answers — conversations, file contents, the person's own words — into
	// the log at debug level, redacted for secret-shaped strings and cut to a
	// fixed length. Off by default and off when absent: at debug level the
	// payload logs keep only metadata.
	LLMLogPayloads bool
	// ClaudeCodeCLIFileEditHook gives every claude-code-cli call that can
	// use file tools a PreToolUse hook on Bash (`tars claude-hook bash`)
	// that refuses file edits made through the shell — sed -i, heredocs
	// into files, inline scripts that write — and a leading cd into the
	// folder the command already runs in, telling the model to use
	// Edit/Write. On by default; an explicit false turns it off.
	ClaudeCodeCLIFileEditHook    bool
	claudeCodeCLIFileEditHookSet bool
}

// LLMProviderSettings is one entry in the named provider pool. It holds
// "where to call + how to authenticate" but NOT "what model to call".
// Models are bound at the tier level (LLMTierBinding.Model) so that one
// provider can serve multiple models.
//
// Kind identifies the provider type ("anthropic", "openai", "openai-codex",
// "gemini", "gemini-native", "kimi", "claude-code-cli",
// "antigravity-cli") and maps
// to the value passed to llm.NewProvider.Provider. The config package does not
// validate Kind against a closed list — llm.NewProvider returns a clear
// error for unknown kinds, keeping the config package free of an
// internal/llm import.
//
// OAuth token source (formerly the user-facing oauth_provider field) is
// derived internally from Kind via llmdefaults.OAuthProvider — there is
// no per-config override. ServiceTier is set per tier binding only
// (LLMTierBinding.ServiceTier) — there is no provider-level default.
type LLMProviderSettings struct {
	Kind     string `json:"kind"      yaml:"kind"`
	AuthMode string `json:"auth_mode" yaml:"auth_mode"`
	BaseURL  string `json:"base_url"  yaml:"base_url"`
	APIKey   string `json:"api_key"   yaml:"api_key"`
}

// LLMTierBinding binds a tier to a provider alias + concrete model +
// per-call knobs. Provider must be a key in cfg.LLMProviders — the
// resolver rejects unknown aliases with a loud error.
//
// ReasoningEffort, ThinkingBudget, ServiceTier, MaxTokens, and BetaFeatures
// are per-tier knobs; they are not configurable at the provider level.
//
// MaxTokens caps the response length. Zero means "unset" — the provider
// applies a per-model default (llmdefaults.MaxOutputTokens) and falls back
// to a conservative floor for models it does not recognize. Set it
// explicitly on gateway-hosted models, which never match that table.
//
// BetaFeatures opts the tier into provider beta features. The values are
// passed through verbatim (Anthropic joins them into one anthropic-beta
// header) and are deliberately not validated against a closed list, so a
// newly announced flag needs no TARS release. The field is named
// provider-agnostically: other providers may adopt the same mechanism.
// Empty means no beta header is sent at all, which is what a third-party
// Anthropic-compatible gateway wants.
//
// ContextWindow is how much input+output the model can hold. Zero means
// "unset" — the model's documented window applies, and a model with no
// documented window (every gateway-hosted one) leaves history budgeting on
// the global compaction settings.
type LLMTierBinding struct {
	Provider        string   `json:"provider"         yaml:"provider"`
	Model           string   `json:"model"            yaml:"model"`
	ReasoningEffort string   `json:"reasoning_effort" yaml:"reasoning_effort"`
	ThinkingBudget  int      `json:"thinking_budget"  yaml:"thinking_budget"`
	ServiceTier     string   `json:"service_tier"     yaml:"service_tier"`
	MaxTokens       int      `json:"max_tokens"       yaml:"max_tokens"`
	BetaFeatures    []string `json:"beta_features"    yaml:"beta_features"`
	ContextWindow   int      `json:"context_window"   yaml:"context_window"`
}

// LLMEngineBinding is one llm_engines entry: the same binding a tier
// has, plus a label the console shows.
type LLMEngineBinding struct {
	LLMTierBinding `yaml:",inline"`
	Label          string `json:"label" yaml:"label"`
}

type MemoryConfig struct {
	MemorySemanticEnabled bool
	MemoryEmbedProvider   string
	MemoryEmbedBaseURL    string
	MemoryEmbedAPIKey     string
	MemoryEmbedModel      string
	MemoryEmbedDimensions int

	// Development memory (docs/decisions/focus-first-autonomy.md §8):
	// reading the developer's own Claude Code and Codex session logs.
	// Phase 1 only reads; nothing runs unless DevMemoryEnabled.
	DevMemoryEnabled bool
	// DevMemoryClaudeCode and DevMemoryCodex turn each source on (both
	// default true; an explicit false wins over the default).
	DevMemoryClaudeCode    bool
	devMemoryClaudeCodeSet bool
	DevMemoryCodex         bool
	devMemoryCodexSet      bool
	// DevMemoryGemini reads the Gemini CLI's chat files (default false,
	// also when development memory is on).
	DevMemoryGemini bool
	// DevMemoryRepos are extra repositories to read (absolute paths), on
	// top of every repository a focus pipeline ran in.
	DevMemoryRepos []string
	// DevMemoryBackfillDays: on the first read of a log, only sessions
	// whose last entry is within this many days are read (default 14).
	DevMemoryBackfillDays int
	// DevMemoryDailyCalls caps the extraction calls a day (decision M6,
	// default 40); at the cap the run stops and the rest waits a night.
	DevMemoryDailyCalls int
	// DevMemoryConfirmSessions is how many distinct sessions confirm a
	// memory (decision M5, default 2).
	DevMemoryConfirmSessions int
}

type UsageConfig struct {
	UsageLimitDailyUSD    float64
	UsageLimitWeeklyUSD   float64
	UsageLimitMonthlyUSD  float64
	UsageDailyTokenBudget int
	UsageLimitMode        string
	UsagePriceOverrides   map[string]UsagePrice
}

type AutomationConfig struct {
	AgentMaxIterations  int
	CronRunHistoryLimit int
	NotifyCommand       string
	NotifyWhenNoClients bool

	// Pulse is the system-surface watchdog. All fields default to
	// conservative values so it runs silently until signals appear.
	PulseEnabled bool
	// pulseEnabledSet records that a config layer named pulse_enabled, so
	// an explicit false overrides the default true when layers merge.
	pulseEnabledSet  bool
	PulseInterval    string // duration string, e.g. "1m"
	PulseTimeout     string // duration string, e.g. "2m"
	PulseActiveHours string
	PulseTimezone    string
	PulseMinSeverity string
	// PulseDecider is "rules" (default: classify from the signals' own
	// facts, no model) or "llm" (ask the pulse_decider role's tier).
	PulseDecider          string
	PulseAllowedAutofixes []string
	// FocusCriticalExtraCommands are the person's own command patterns
	// (Claude Code Bash rule globs) a focus pipeline in goal mode may not
	// run without asking, added to TARS's irreversible list (focus-first 1b).
	FocusCriticalExtraCommands []string
	// FocusSecondEngine is the tier a focus pipeline with critical stops
	// switches to, once, after repeated failures on one step (focus-first
	// phase 4): "" picks a codex-cli tier when Codex is installed and
	// signed in, else a fresh conversation on the session's own engine;
	// "off" never switches.
	FocusSecondEngine string
	// FocusEngineDev and FocusEngineChat are the role defaults (focus v3
	// phase 1): the engine ref a new focus task or a new focus chat runs
	// on, "" for Auto (the tiers). A task keeps the one it was made with.
	FocusEngineDev  string
	FocusEngineChat string
	// FocusLimitHandoff hands an Auto focus task to another subscription
	// once when its own hits a usage limit (focus v3 phase 2, off by
	// default), and FocusLimitHandoffOrder is the order of engine refs it
	// tries (empty: the registry's order).
	FocusLimitHandoff      bool
	FocusLimitHandoffOrder []string
	// FocusMaxRunning is how many focus tasks the queue runs at once
	// (focus-first phase 6): 0 is the default 2, and 1 to 4 is used.
	FocusMaxRunning int
	// FocusMaxVerifying is how many focus verification runs this machine
	// runs at once (the verification slot): 0 is the default 1, and 1 to 4
	// is used.
	FocusMaxVerifying int
	// FocusMainEnabled shows the input line above the focus board (Focus v3
	// phase 4): off by default; off, the board and its records are as before.
	FocusMainEnabled              bool
	PulseNotifyTelegram           bool
	PulseNotifySessionEvents      bool
	PulseCronFailureThreshold     int
	PulseStuckRunMinutes          int
	PulseDiskWarnPercent          float64
	PulseDiskCriticalPercent      float64
	PulseDeliveryFailureThreshold int
	PulseDeliveryFailureWindow    string // duration string, e.g. "10m"
	// PulseReflectionFailureThreshold is the number of consecutive
	// reflection run failures that causes pulse to emit a reflection-
	// failure signal.
	PulseReflectionFailureThreshold int

	// Reflection is the nightly batch runner (memory + KB cleanup).
	ReflectionEnabled bool
	// reflectionEnabledSet: as pulseEnabledSet, for reflection_enabled.
	reflectionEnabledSet          bool
	ReflectionSleepWindow         string // "HH:MM-HH:MM" in ReflectionTimezone
	ReflectionTimezone            string
	ReflectionTickInterval        string // duration string, e.g. "5m"
	ReflectionEmptySessionAge     string // duration string, e.g. "24h"
	ReflectionMemoryLookbackHours int
	ReflectionMaxTurnsPerSession  int
}

type CompactionConfig struct {
	CompactionTriggerTokens      int
	CompactionKeepRecentTokens   int
	CompactionKeepRecentFraction float64
	CompactionLLMMode            string
	CompactionLLMTimeoutSeconds  int
}

type ToolConfig struct {
	ToolsWebSearchEnabled             bool
	ToolsWebFetchEnabled              bool
	ToolsDefaultSet                   string
	ToolsAllowHighRiskUser            bool
	ToolsWebSearchAPIKey              string
	ToolsWebSearchProvider            string
	ToolsWebSearchPerplexityAPIKey    string
	ToolsWebSearchPerplexityModel     string
	ToolsWebSearchPerplexityBaseURL   string
	ToolsWebSearchRustXNGBaseURL      string
	ToolsWebSearchAsideEngine         string
	ToolsAsidePath                    string
	ToolsWebSearchCacheTTLSeconds     int
	ToolsWebFetchPrivateHostAllowlist []string
	ToolsWebFetchAllowPrivateHosts    bool
	ToolsApplyPatchEnabled            bool
	ToolsMessageEnabled               bool
	ToolsAgentRuntimeEnabled          bool
	// ToolsComputerUse* configure the computer_use chat tool (#973): a GUI
	// loop over a window's accessibility tree, decided by the configured LLM
	// role (default: light) or optional Jev and driven through cua-driver.
	ToolsComputerUseEnabled       bool
	ToolsComputerUseBackend       string
	computerUseEnabledSet         bool
	computerUseExposeValuesSet    bool
	ToolsComputerUseCuaDriverPath string
	// ToolsComputerUseDriver selects the GUI automation binary: cua-driver
	// (default) or agent-desktop.
	ToolsComputerUseDriver              string
	ToolsComputerUseAgentDesktopPath    string
	ToolsComputerUseMaxSteps            int
	ToolsComputerUseStepTimeoutSeconds  int
	ToolsComputerUseTotalTimeoutSeconds int
	// ToolsComputerUseExposeValues sends element values (text field contents,
	// checkbox state) to the decision backend. Secure fields are never sent.
	ToolsComputerUseExposeValues bool
	// ToolsExecMaxTimeoutMS caps the per-call timeout the LLM can pass to
	// the exec tool. Long-running commands (`make build`, `gh pr checks
	// --watch`, `npm install`) need more than the historical 30s default;
	// raise this to give them headroom while still preventing infinite
	// hangs. 0 falls back to defaults.go.
	ToolsExecMaxTimeoutMS int
	// ToolsProcessMaxTimeoutMS caps background (process-managed)
	// commands started via `exec background:true`, plus the per-call
	// timeout for the `process` tool's `wait` action. Independent of the
	// foreground cap so watchers like `gh pr checks --watch` can run for
	// tens of minutes. 0 falls back to defaults.go.
	ToolsProcessMaxTimeoutMS int
	// ToolsExecSandbox* run the native exec tool's commands inside an OS
	// sandbox (#1310): Seatbelt on macOS, bubblewrap on Linux. Off by
	// default; when on and the host has no sandbox, commands are refused.
	ToolsExecSandboxEnabled       bool
	ToolsExecSandboxNetwork       bool
	ToolsExecSandboxWritablePaths []string
	ToolsExecSandboxReadOnlyPaths []string
	ToolsExecSandboxDenyReadPaths []string
}

type AgentRuntimeConfig struct {
	AgentRuntimeEnabled                       bool
	AgentRuntimeDefaultAgent                  string
	AgentRuntimeAgents                        []AgentRuntimeAgent
	AgentRuntimeTaskOverride                  AgentRuntimeTaskOverrideConfig
	AgentRuntimeAgentsWatch                   bool
	AgentRuntimeAgentsWatchDebounceMS         int
	AgentRuntimePersistenceEnabled            bool
	AgentRuntimeRunsPersistenceEnabled        bool
	AgentRuntimeChannelsPersistenceEnabled    bool
	AgentRuntimeRunsMaxRecords                int
	AgentRuntimeChannelsMaxMessagesPerChannel int
	AgentRuntimeSubagentsMaxThreads           int
	AgentRuntimeSubagentsMaxDepth             int
	AgentRuntimeConsensusEnabled              bool
	AgentRuntimeConsensusMaxFanout            int
	AgentRuntimeConsensusBudgetTokens         int
	AgentRuntimeConsensusBudgetUSD            float64
	AgentRuntimeConsensusTimeoutSeconds       int
	AgentRuntimeConsensusAllowedAliases       []string
	AgentRuntimeConsensusConcurrentRuns       int
	AgentRuntimePersistenceDir                string
	AgentRuntimeRestoreOnStartup              bool
	AgentRuntimeReportSummaryEnabled          bool
	AgentRuntimeArchiveEnabled                bool
	AgentRuntimeArchiveDir                    string
	AgentRuntimeArchiveRetentionDays          int
	AgentRuntimeArchiveMaxFileBytes           int
}

// WorkLedgerConfig controls the additive durable work projection. The
// unexported presence bit lets an explicit YAML false override the enabled
// default without changing the legacy bool-field merge behavior.
type WorkLedgerConfig struct {
	Enabled                   bool
	SchedulerEnabled          bool
	SchedulerMaxWorkers       int
	SchedulerLeaseSeconds     int
	SchedulerHeartbeatSeconds int
	SchedulerPollMilliseconds int
	enabledSet                bool
	schedulerEnabledSet       bool
}

type AgentRuntimeTaskOverrideConfig struct {
	Enabled        bool     `json:"enabled,omitempty" yaml:"enabled,omitempty"`
	AllowedAliases []string `json:"allowed_aliases,omitempty" yaml:"allowed_aliases,omitempty"`
	AllowedModels  []string `json:"allowed_models,omitempty" yaml:"allowed_models,omitempty"`
}

type ChannelConfig struct {
	ChannelsLocalEnabled           bool
	ChannelsWebhookEnabled         bool
	ChannelsTelegramEnabled        bool
	ChannelsTelegramDMPolicy       string
	ChannelsTelegramPollingEnabled bool
	TelegramBotToken               string
}

// ConsoleConfig holds console-wide settings the browser console and the
// desktop shell both read.
type ConsoleConfig struct {
	// DefaultMode is the console mode /console opens in with every screen
	// shown: "focus", "easy" or "advanced". Empty means advanced. A new
	// install writes focus.
	DefaultMode string
	// ExpertMode is "Show all screens": it makes the workbench, vibe mode and
	// the system screens reachable. Off (the default, also when the field is
	// absent) the console is focus mode only: every other route opens
	// /console/focus and nothing links out of it (focus-first-autonomy.md §2;
	// until 2026-12 off meant vibe mode only).
	ExpertMode bool
}

type CompanionConfig struct {
	Enabled    bool
	enabledSet bool
}

type EmbodimentConfig struct {
	Enabled   bool
	Providers []EmbodimentProviderConfig
}

type EmbodimentProviderConfig struct {
	Name                  string   `json:"name" yaml:"name"`
	Enabled               bool     `json:"enabled" yaml:"enabled"`
	Transport             string   `json:"transport" yaml:"transport"`
	Endpoint              string   `json:"endpoint" yaml:"endpoint"`
	Capabilities          []string `json:"capabilities" yaml:"capabilities"`
	SessionID             string   `json:"session_id" yaml:"session_id"`
	Agent                 string   `json:"agent" yaml:"agent"`
	OwnerOnlyDirective    bool     `json:"owner_only_directive" yaml:"owner_only_directive"`
	SalienceMinSoundLevel float64  `json:"salience_min_sound_level" yaml:"salience_min_sound_level"`
	MinTriggerInterval    string   `json:"min_trigger_interval" yaml:"min_trigger_interval"`
	MaxTriggersPerHour    int      `json:"max_triggers_per_hour" yaml:"max_triggers_per_hour"`
	TriggerObservations   bool     `json:"trigger_observations" yaml:"trigger_observations"`
}

type ExtensionConfig struct {
	SkillsEnabled          bool
	SkillsWatch            bool
	SkillsWatchDebounceMS  int
	SkillsExtraDirs        []string
	SkillsBundledDir       string
	PluginsEnabled         bool
	PluginsWatch           bool
	PluginsWatchDebounceMS int
	PluginsExtraDirs       []string
	PluginsBundledDir      string
	PluginsAllowMCPServers bool
	MCPServers             []MCPServer
	MCPCommandAllowlist    []string
}

// InitiativeConfig controls when TARS speaks first (tars#997).
type InitiativeConfig struct {
	Enabled bool
	// Mode is "shadow" (record decisions only, never speak) or "live"
	// (actually compose and deliver greet/check_in through the console).
	// Any other value is a load error (see Load/LoadFile). Enabled false
	// means nothing happens regardless of Mode. tars#1220.
	Mode string
	// Backend selects the text-signal reader: "llm" (the configured
	// initiative role, light tier by default) or "jev" (jev.base_url). See
	// tars#1219.
	Backend      string
	Tick         string
	QuietHours   string
	Timezone     string
	DailyCap     int
	Cooldown     string
	BodyProvider string
	// DailyTextCalls caps how many text-signal calls either backend makes
	// per local day, independent of DailyCap (which counts spoken
	// initiatives, not reads).
	DailyTextCalls int
	// DailySpeakCalls caps how many System 2 (speak composer) LLM calls live
	// mode makes per local day, independent of DailyCap: a call that fails
	// to deliver still counts here, so a stuck backend cannot be retried
	// without bound even while cooldown/daily-cap (which count delivered
	// speech only) stay open. tars#1220.
	DailySpeakCalls int
	// ReplyWindow is how long after a delivered speak a main-session user
	// message still counts as a reply to it, for reply tracking's
	// replied/ignored/stopped outcome (tars#1221).
	ReplyWindow string
	// Telegram opts in to delivering a live-mode speak over Telegram's
	// default paired chat when the console is not connected (tars#1221
	// P2c). Default false: a real message goes to the user's phone, so
	// this is never turned on silently. Off (the default), delivery
	// behaves exactly as before Telegram existed as a channel — console
	// or nothing.
	Telegram bool
	// Remind routes cron reminders through initiative's speak path in live
	// mode (tars#1001): a natural assistant message on the console, or the
	// opt-in Telegram channel, instead of cron's [REMINDER] note. A reminder
	// initiative cannot deliver within 10 minutes falls back to cron's own
	// delivery. Default false.
	Remind bool
	// ConfirmMemory lets initiative ask "should I remember this?" about one
	// pending reflection inbox candidate a day, answered with buttons in the
	// console (tars#1001). Default false.
	ConfirmMemory bool
	// ShareResult reports, in live mode, background results that left no
	// conversational trace — an agent run nobody waited for, a cron job
	// with no session note, a cron failure — as a natural assistant
	// message (tars#1002). An agent run's main-session [RUN SUMMARY] note
	// is replaced by the report and written back if it is not said within
	// two hours. Default false.
	ShareResult bool
	// FollowUp suggests picking up work left unfinished on an earlier day
	// (an active session goal, an unfinished focus pipeline or its pull
	// request) at the first console arrival of the day, in place of that
	// day's greet (tars#1002). Default false.
	FollowUp bool
	// ArrivalBrief adds up to three "what changed while you were away"
	// lines to an arrival greet's bubble on the console (case-companion
	// phase 3): a pipeline now waiting at a gate, a cron job that failed,
	// a pipeline that finished. Built in Go from snapshots, never by a
	// model. Default true; arrivalBriefSet records an explicit value.
	ArrivalBrief    bool
	arrivalBriefSet bool
	// CheckInButtons adds "I'm fine", "Again in 20 minutes" and "Quiet for
	// today" buttons to a check-in's bubble on the console (case-companion
	// phase 3). Default true; checkInButtonsSet records an explicit value.
	CheckInButtons    bool
	checkInButtonsSet bool
	// MorningBrief adds the morning brief to the day's first arrival
	// greeting (or the follow-up in its place) in CASE's bubble on the
	// console: the rest of today's cron runs, yesterday's daily log in
	// counts, and the work still open (tars#1001). Built in Go, never by a
	// model. Default false.
	MorningBrief bool
	// EveningRecap writes, once a day inside EveningRecapWindow, what
	// finished, what failed and what is still open today — fixed words
	// built in Go, never by a model (tars#1001). Default false.
	EveningRecap bool
	// EveningRecapWindow is the "HH:MM-HH:MM" window the evening recap may
	// go out in. Empty: the hour before quiet_hours starts.
	EveningRecapWindow      string
	QuietRequestedThreshold float64
	UserStrainedThreshold   float64
	SpecialDayThreshold     float64
}

// JevConfig points at a System One server speaking /v1/systemone.
type JevConfig struct {
	BaseURL        string
	APIKey         string
	Model          string
	TimeoutSeconds int
}

// Config holds top-level runtime settings grouped by concern.
type Config struct {
	RuntimeConfig
	APIConfig
	RemoteAccessConfig
	LLMConfig
	MemoryConfig
	UsageConfig
	AutomationConfig
	CompactionConfig
	ToolConfig
	AgentRuntimeConfig
	WorkLedger WorkLedgerConfig
	ChannelConfig
	Companion  CompanionConfig
	Console    ConsoleConfig
	Embodiment EmbodimentConfig
	Initiative InitiativeConfig
	Jev        JevConfig
	ExtensionConfig
}

const DefaultConfigFilename = "config/default.yaml"

// Default returns safe baseline settings for local execution.
func Default() Config {
	return defaultConfigValues()
}

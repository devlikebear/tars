package config

import (
	"os"
	"strings"
)

type configInputField struct {
	yamlKey  string
	yamlPath string
	envKeys  []string
	apply    func(*Config, string)
	merge    func(*Config, Config)
}

var configInputFields = []configInputField{
	stringField("workspace_dir", []string{"TARS_WORKSPACE_DIR"}, func(cfg *Config) *string { return &cfg.WorkspaceDir }, identityString),
	stringField("plan_clarify_mode", []string{"PLAN_CLARIFY_MODE", "TARS_PLAN_CLARIFY_MODE"}, func(cfg *Config) *string { return &cfg.PlanClarifyMode }, lowerTrimmedString),
	stringField("session_default_id", []string{"SESSION_DEFAULT_ID", "TARS_SESSION_DEFAULT_ID"}, func(cfg *Config) *string { return &cfg.SessionDefaultID }, strings.TrimSpace),
	nonNegativeIntFieldWithPresence("session_auto_archive_days", []string{"SESSION_AUTO_ARCHIVE_DAYS", "TARS_SESSION_AUTO_ARCHIVE_DAYS"}, func(cfg *Config) *int { return &cfg.SessionAutoArchiveDays }, func(cfg *Config) *bool { return &cfg.sessionAutoArchiveDaysSet }),
	nonNegativeIntFieldWithPresence("session_auto_delete_days", []string{"SESSION_AUTO_DELETE_DAYS", "TARS_SESSION_AUTO_DELETE_DAYS"}, func(cfg *Config) *int { return &cfg.SessionAutoDeleteDays }, func(cfg *Config) *bool { return &cfg.sessionAutoDeleteDaysSet }),
	stringField("session_telegram_scope", []string{"SESSION_TELEGRAM_SCOPE", "TARS_SESSION_TELEGRAM_SCOPE"}, func(cfg *Config) *string { return &cfg.SessionTelegramScope }, lowerTrimmedString),
	withYAMLPath(styleDefaultField("style_directness_default", []string{"STYLE_DIRECTNESS_DEFAULT", "TARS_STYLE_DIRECTNESS_DEFAULT"}, func(cfg *Config) *int { return &cfg.StyleDirectnessDefault }), "runtime.style.directness_default"),
	withYAMLPath(styleDefaultField("style_humor_default", []string{"STYLE_HUMOR_DEFAULT", "TARS_STYLE_HUMOR_DEFAULT"}, func(cfg *Config) *int { return &cfg.StyleHumorDefault }), "runtime.style.humor_default"),
	withYAMLPath(styleDefaultField("style_caution_default", []string{"STYLE_CAUTION_DEFAULT", "TARS_STYLE_CAUTION_DEFAULT"}, func(cfg *Config) *int { return &cfg.StyleCautionDefault }), "runtime.style.caution_default"),
	withYAMLPath(styleDefaultField("style_autonomy_default", []string{"STYLE_AUTONOMY_DEFAULT", "TARS_STYLE_AUTONOMY_DEFAULT"}, func(cfg *Config) *int { return &cfg.StyleAutonomyDefault }), "runtime.style.autonomy_default"),
	stringField("log_level", []string{"LOG_LEVEL", "TARS_LOG_LEVEL"}, func(cfg *Config) *string { return &cfg.LogLevel }, lowerTrimmedString),
	stringField("log_file", []string{"LOG_FILE", "TARS_LOG_FILE"}, func(cfg *Config) *string { return &cfg.LogFile }, strings.TrimSpace),
	intField("log_rotate_max_size_mb", []string{"LOG_ROTATE_MAX_SIZE_MB", "TARS_LOG_ROTATE_MAX_SIZE_MB"}, func(cfg *Config) *int { return &cfg.LogRotateMaxSizeMB }, parsePositiveInt),
	intField("log_rotate_max_days", []string{"LOG_ROTATE_MAX_DAYS", "TARS_LOG_ROTATE_MAX_DAYS"}, func(cfg *Config) *int { return &cfg.LogRotateMaxDays }, parsePositiveInt),
	intField("log_rotate_max_backups", []string{"LOG_ROTATE_MAX_BACKUPS", "TARS_LOG_ROTATE_MAX_BACKUPS"}, func(cfg *Config) *int { return &cfg.LogRotateMaxBackups }, parsePositiveInt),
	stringField("api_auth_mode", []string{"API_AUTH_MODE", "TARS_API_AUTH_MODE"}, func(cfg *Config) *string { return &cfg.APIAuthMode }, strings.TrimSpace),
	stringField("dashboard_auth_mode", []string{"DASHBOARD_AUTH_MODE", "TARS_DASHBOARD_AUTH_MODE"}, func(cfg *Config) *string { return &cfg.DashboardAuthMode }, strings.TrimSpace),
	stringField("api_auth_token", []string{"API_AUTH_TOKEN", "TARS_API_AUTH_TOKEN"}, func(cfg *Config) *string { return &cfg.APIAuthToken }, strings.TrimSpace),
	stringField("api_user_token", []string{"API_USER_TOKEN", "TARS_API_USER_TOKEN"}, func(cfg *Config) *string { return &cfg.APIUserToken }, strings.TrimSpace),
	stringField("api_admin_token", []string{"API_ADMIN_TOKEN", "TARS_API_ADMIN_TOKEN"}, func(cfg *Config) *string { return &cfg.APIAdminToken }, strings.TrimSpace),
	boolField("api_allow_insecure_local_auth", []string{"API_ALLOW_INSECURE_LOCAL_AUTH", "TARS_API_ALLOW_INSECURE_LOCAL_AUTH"}, func(cfg *Config) *bool { return &cfg.APIAllowInsecureLocalAuth }),
	withYAMLPath(intField("api_max_inflight_chat", []string{"API_MAX_INFLIGHT_CHAT", "TARS_API_MAX_INFLIGHT_CHAT"}, func(cfg *Config) *int { return &cfg.APIMaxInflightChat }, parsePositiveInt), "api.max_inflight.chat"),
	withYAMLPath(intField("api_max_inflight_agent_runs", []string{"API_MAX_INFLIGHT_AGENT_RUNS", "TARS_API_MAX_INFLIGHT_AGENT_RUNS"}, func(cfg *Config) *int { return &cfg.APIMaxInflightAgentRuns }, parsePositiveInt), "api.max_inflight.agent_runs"),
	withYAMLPath(boolField("remote_access_tailscale_serve_enabled", []string{"REMOTE_ACCESS_TAILSCALE_SERVE_ENABLED", "TARS_REMOTE_ACCESS_TAILSCALE_SERVE_ENABLED"}, func(cfg *Config) *bool { return &cfg.RemoteAccessTailscaleServeEnabled }), "remote_access.tailscale_serve.enabled"),
	withYAMLPath(intField("remote_access_tailscale_serve_https_port", []string{"REMOTE_ACCESS_TAILSCALE_SERVE_HTTPS_PORT", "TARS_REMOTE_ACCESS_TAILSCALE_SERVE_HTTPS_PORT"}, func(cfg *Config) *int { return &cfg.RemoteAccessTailscaleServeHTTPSPort }, parsePositiveInt), "remote_access.tailscale_serve.https_port"),
	// Named provider pool + tier bindings. See the llm section of
	// config/tars.config.example.yaml and internal/config/llm_resolve.go.
	withYAMLPath(llmProvidersField("llm_providers", []string{"LLM_PROVIDERS_JSON", "TARS_LLM_PROVIDERS_JSON"}), "llm.providers"),
	withYAMLPath(llmTiersField("llm_tiers", []string{"LLM_TIERS_JSON", "TARS_LLM_TIERS_JSON"}), "llm.tiers"),
	withYAMLPath(stringField("llm_default_tier", []string{"LLM_DEFAULT_TIER", "TARS_LLM_DEFAULT_TIER"}, func(cfg *Config) *string { return &cfg.LLMDefaultTier }, lowerTrimmedString), "llm.default_tier"),
	withYAMLPath(llmEnginesField("llm_engines", []string{"LLM_ENGINES_JSON", "TARS_LLM_ENGINES_JSON"}), "llm.engines"),
	withYAMLPath(llmRoleDefaultsField("llm_role_defaults", []string{"LLM_ROLE_DEFAULTS_JSON", "TARS_LLM_ROLE_DEFAULTS_JSON"}), "llm.role_defaults"),
	withYAMLPath(stringField("claude_code_cli_permission_mode", []string{"CLAUDE_CODE_CLI_PERMISSION_MODE", "TARS_CLAUDE_CODE_CLI_PERMISSION_MODE"}, func(cfg *Config) *string { return &cfg.ClaudeCodeCLIPermissionMode }, strings.TrimSpace), "llm.claude_code_cli.permission_mode"),
	withYAMLPath(boolFieldWithPresence("claude_code_cli_tars_tools", []string{"CLAUDE_CODE_CLI_TARS_TOOLS", "TARS_CLAUDE_CODE_CLI_TARS_TOOLS"}, func(cfg *Config) *bool { return &cfg.ClaudeCodeCLITarsTools }, func(cfg *Config) *bool { return &cfg.claudeCodeCLITarsToolsSet }), "llm.claude_code_cli.tars_tools"),
	withYAMLPath(boolFieldWithPresence("claude_code_cli_file_edit_hook", []string{"CLAUDE_CODE_CLI_FILE_EDIT_HOOK", "TARS_CLAUDE_CODE_CLI_FILE_EDIT_HOOK"}, func(cfg *Config) *bool { return &cfg.ClaudeCodeCLIFileEditHook }, func(cfg *Config) *bool { return &cfg.claudeCodeCLIFileEditHookSet }), "llm.claude_code_cli.file_edit_hook"),
	withYAMLPath(boolField("claude_code_cli_inherit_mcp", []string{"CLAUDE_CODE_CLI_INHERIT_MCP", "TARS_CLAUDE_CODE_CLI_INHERIT_MCP"}, func(cfg *Config) *bool { return &cfg.ClaudeCodeCLIInheritMCP }), "llm.claude_code_cli.inherit_mcp"),
	withYAMLPath(boolField("llm_log_payloads", []string{"LLM_LOG_PAYLOADS", "TARS_LLM_LOG_PAYLOADS"}, func(cfg *Config) *bool { return &cfg.LLMLogPayloads }), "llm.log_payloads"),
	boolField("memory_semantic_enabled", []string{"MEMORY_SEMANTIC_ENABLED", "TARS_MEMORY_SEMANTIC_ENABLED"}, func(cfg *Config) *bool { return &cfg.MemorySemanticEnabled }),
	stringField("memory_embed_provider", []string{"MEMORY_EMBED_PROVIDER", "TARS_MEMORY_EMBED_PROVIDER"}, func(cfg *Config) *string { return &cfg.MemoryEmbedProvider }, lowerTrimmedString),
	stringField("memory_embed_base_url", []string{"MEMORY_EMBED_BASE_URL", "TARS_MEMORY_EMBED_BASE_URL"}, func(cfg *Config) *string { return &cfg.MemoryEmbedBaseURL }, strings.TrimSpace),
	stringField("memory_embed_api_key", []string{"MEMORY_EMBED_API_KEY", "TARS_MEMORY_EMBED_API_KEY"}, func(cfg *Config) *string { return &cfg.MemoryEmbedAPIKey }, strings.TrimSpace),
	stringField("memory_embed_model", []string{"MEMORY_EMBED_MODEL", "TARS_MEMORY_EMBED_MODEL"}, func(cfg *Config) *string { return &cfg.MemoryEmbedModel }, strings.TrimSpace),
	intField("memory_embed_dimensions", []string{"MEMORY_EMBED_DIMENSIONS", "TARS_MEMORY_EMBED_DIMENSIONS"}, func(cfg *Config) *int { return &cfg.MemoryEmbedDimensions }, parsePositiveInt),
	withYAMLPath(boolField("dev_memory_enabled", []string{"DEV_MEMORY_ENABLED", "TARS_DEV_MEMORY_ENABLED"}, func(cfg *Config) *bool { return &cfg.DevMemoryEnabled }), "dev_memory.enabled"),
	withYAMLPath(boolFieldWithPresence("dev_memory_sources_claude_code", []string{"DEV_MEMORY_SOURCES_CLAUDE_CODE", "TARS_DEV_MEMORY_SOURCES_CLAUDE_CODE"}, func(cfg *Config) *bool { return &cfg.DevMemoryClaudeCode }, func(cfg *Config) *bool { return &cfg.devMemoryClaudeCodeSet }), "dev_memory.sources.claude_code"),
	withYAMLPath(boolFieldWithPresence("dev_memory_sources_codex", []string{"DEV_MEMORY_SOURCES_CODEX", "TARS_DEV_MEMORY_SOURCES_CODEX"}, func(cfg *Config) *bool { return &cfg.DevMemoryCodex }, func(cfg *Config) *bool { return &cfg.devMemoryCodexSet }), "dev_memory.sources.codex"),
	withYAMLPath(boolField("dev_memory_sources_gemini", []string{"DEV_MEMORY_SOURCES_GEMINI", "TARS_DEV_MEMORY_SOURCES_GEMINI"}, func(cfg *Config) *bool { return &cfg.DevMemoryGemini }), "dev_memory.sources.gemini"),
	withYAMLPath(stringListField("dev_memory_repos_json", []string{"DEV_MEMORY_REPOS_JSON", "TARS_DEV_MEMORY_REPOS_JSON"}, func(cfg *Config) *[]string { return &cfg.DevMemoryRepos }, parseJSONStringList), "dev_memory.repos"),
	withYAMLPath(intField("dev_memory_backfill_days", []string{"DEV_MEMORY_BACKFILL_DAYS", "TARS_DEV_MEMORY_BACKFILL_DAYS"}, func(cfg *Config) *int { return &cfg.DevMemoryBackfillDays }, parsePositiveInt), "dev_memory.backfill_days"),
	withYAMLPath(intField("dev_memory_daily_calls", []string{"DEV_MEMORY_DAILY_CALLS", "TARS_DEV_MEMORY_DAILY_CALLS"}, func(cfg *Config) *int { return &cfg.DevMemoryDailyCalls }, parsePositiveInt), "dev_memory.daily_calls"),
	withYAMLPath(intField("dev_memory_confirm_sessions", []string{"DEV_MEMORY_CONFIRM_SESSIONS", "TARS_DEV_MEMORY_CONFIRM_SESSIONS"}, func(cfg *Config) *int { return &cfg.DevMemoryConfirmSessions }, parsePositiveInt), "dev_memory.confirm_sessions"),
	floatField("usage_limit_daily_usd", []string{"USAGE_LIMIT_DAILY_USD", "TARS_USAGE_LIMIT_DAILY_USD"}, func(cfg *Config) *float64 { return &cfg.UsageLimitDailyUSD }, parsePositiveFloat),
	floatField("usage_limit_weekly_usd", []string{"USAGE_LIMIT_WEEKLY_USD", "TARS_USAGE_LIMIT_WEEKLY_USD"}, func(cfg *Config) *float64 { return &cfg.UsageLimitWeeklyUSD }, parsePositiveFloat),
	floatField("usage_limit_monthly_usd", []string{"USAGE_LIMIT_MONTHLY_USD", "TARS_USAGE_LIMIT_MONTHLY_USD"}, func(cfg *Config) *float64 { return &cfg.UsageLimitMonthlyUSD }, parsePositiveFloat),
	withYAMLPath(intField("usage_daily_token_budget", []string{"USAGE_DAILY_TOKEN_BUDGET", "TARS_USAGE_DAILY_TOKEN_BUDGET"}, func(cfg *Config) *int { return &cfg.UsageDailyTokenBudget }, parseNonNegativeInt), "usage.limits.daily_tokens"),
	stringField("usage_limit_mode", []string{"USAGE_LIMIT_MODE", "TARS_USAGE_LIMIT_MODE"}, func(cfg *Config) *string { return &cfg.UsageLimitMode }, lowerTrimmedString),
	usagePriceOverridesField("usage_price_overrides_json", []string{"USAGE_PRICE_OVERRIDES_JSON", "TARS_USAGE_PRICE_OVERRIDES_JSON"}),
	intField("agent_max_iterations", []string{"AGENT_MAX_ITERATIONS", "TARS_AGENT_MAX_ITERATIONS"}, func(cfg *Config) *int { return &cfg.AgentMaxIterations }, parsePositiveInt),
	// With presence: the default is true, and boolField's merge drops a
	// false, so `pulse.enabled: false` in YAML was silently ignored.
	boolFieldWithPresence("pulse_enabled", []string{"PULSE_ENABLED", "TARS_PULSE_ENABLED"}, func(cfg *Config) *bool { return &cfg.PulseEnabled }, func(cfg *Config) *bool { return &cfg.pulseEnabledSet }),
	stringField("pulse_interval", []string{"PULSE_INTERVAL", "TARS_PULSE_INTERVAL"}, func(cfg *Config) *string { return &cfg.PulseInterval }, strings.TrimSpace),
	stringField("pulse_timeout", []string{"PULSE_TIMEOUT", "TARS_PULSE_TIMEOUT"}, func(cfg *Config) *string { return &cfg.PulseTimeout }, strings.TrimSpace),
	stringField("pulse_active_hours", []string{"PULSE_ACTIVE_HOURS", "TARS_PULSE_ACTIVE_HOURS"}, func(cfg *Config) *string { return &cfg.PulseActiveHours }, strings.TrimSpace),
	stringField("pulse_timezone", []string{"PULSE_TIMEZONE", "TARS_PULSE_TIMEZONE"}, func(cfg *Config) *string { return &cfg.PulseTimezone }, strings.TrimSpace),
	stringField("pulse_min_severity", []string{"PULSE_MIN_SEVERITY", "TARS_PULSE_MIN_SEVERITY"}, func(cfg *Config) *string { return &cfg.PulseMinSeverity }, lowerTrimmedString),
	stringField("pulse_decider", []string{"PULSE_DECIDER", "TARS_PULSE_DECIDER"}, func(cfg *Config) *string { return &cfg.PulseDecider }, lowerTrimmedString),
	withYAMLPath(intField("focus_max_running", []string{"FOCUS_MAX_RUNNING", "TARS_FOCUS_MAX_RUNNING"}, func(cfg *Config) *int { return &cfg.FocusMaxRunning }, parsePositiveInt), "focus.max_running"),
	withYAMLPath(intField("focus_max_verifying", []string{"FOCUS_MAX_VERIFYING", "TARS_FOCUS_MAX_VERIFYING"}, func(cfg *Config) *int { return &cfg.FocusMaxVerifying }, parsePositiveInt), "focus.max_verifying"),
	withYAMLPath(boolField("focus_main_enabled", []string{"FOCUS_MAIN_ENABLED", "TARS_FOCUS_MAIN_ENABLED"}, func(cfg *Config) *bool { return &cfg.FocusMainEnabled }), "focus.main_enabled"),
	withYAMLPath(stringField("focus_second_engine", []string{"FOCUS_SECOND_ENGINE", "TARS_FOCUS_SECOND_ENGINE"}, func(cfg *Config) *string { return &cfg.FocusSecondEngine }, lowerTrimmedString), "focus.second_engine"),
	withYAMLPath(stringField("focus_engine_dev", []string{"FOCUS_ENGINE_DEV", "TARS_FOCUS_ENGINE_DEV"}, func(cfg *Config) *string { return &cfg.FocusEngineDev }, strings.TrimSpace), "focus.engine_defaults.dev"),
	withYAMLPath(stringField("focus_engine_chat", []string{"FOCUS_ENGINE_CHAT", "TARS_FOCUS_ENGINE_CHAT"}, func(cfg *Config) *string { return &cfg.FocusEngineChat }, strings.TrimSpace), "focus.engine_defaults.chat"),
	withYAMLPath(boolField("focus_limit_handoff_enabled", []string{"FOCUS_LIMIT_HANDOFF_ENABLED", "TARS_FOCUS_LIMIT_HANDOFF_ENABLED"}, func(cfg *Config) *bool { return &cfg.FocusLimitHandoff }), "focus.limit_handoff.enabled"),
	withYAMLPath(stringListField("focus_limit_handoff_order_json", []string{"FOCUS_LIMIT_HANDOFF_ORDER_JSON", "TARS_FOCUS_LIMIT_HANDOFF_ORDER_JSON"}, func(cfg *Config) *[]string { return &cfg.FocusLimitHandoffOrder }, parseJSONStringList), "focus.limit_handoff.order"),
	withYAMLPath(stringListField("focus_critical_extra_commands_json", []string{"FOCUS_CRITICAL_EXTRA_COMMANDS_JSON", "TARS_FOCUS_CRITICAL_EXTRA_COMMANDS_JSON"}, func(cfg *Config) *[]string { return &cfg.FocusCriticalExtraCommands }, parseJSONStringList), "focus.critical.extra_commands"),
	withYAMLPath(stringListField("pulse_allowed_autofixes_json", []string{"PULSE_ALLOWED_AUTOFIXES_JSON", "TARS_PULSE_ALLOWED_AUTOFIXES_JSON"}, func(cfg *Config) *[]string { return &cfg.PulseAllowedAutofixes }, parseJSONStringList), "automation.pulse.allowed_autofixes"),
	boolField("pulse_notify_telegram", []string{"PULSE_NOTIFY_TELEGRAM", "TARS_PULSE_NOTIFY_TELEGRAM"}, func(cfg *Config) *bool { return &cfg.PulseNotifyTelegram }),
	boolField("pulse_notify_session_events", []string{"PULSE_NOTIFY_SESSION_EVENTS", "TARS_PULSE_NOTIFY_SESSION_EVENTS"}, func(cfg *Config) *bool { return &cfg.PulseNotifySessionEvents }),
	intField("pulse_cron_failure_threshold", []string{"PULSE_CRON_FAILURE_THRESHOLD", "TARS_PULSE_CRON_FAILURE_THRESHOLD"}, func(cfg *Config) *int { return &cfg.PulseCronFailureThreshold }, parsePositiveInt),
	intField("pulse_stuck_run_minutes", []string{"PULSE_STUCK_RUN_MINUTES", "TARS_PULSE_STUCK_RUN_MINUTES"}, func(cfg *Config) *int { return &cfg.PulseStuckRunMinutes }, parsePositiveInt),
	floatField("pulse_disk_warn_percent", []string{"PULSE_DISK_WARN_PERCENT", "TARS_PULSE_DISK_WARN_PERCENT"}, func(cfg *Config) *float64 { return &cfg.PulseDiskWarnPercent }, parsePositiveFloat),
	floatField("pulse_disk_critical_percent", []string{"PULSE_DISK_CRITICAL_PERCENT", "TARS_PULSE_DISK_CRITICAL_PERCENT"}, func(cfg *Config) *float64 { return &cfg.PulseDiskCriticalPercent }, parsePositiveFloat),
	intField("pulse_delivery_failure_threshold", []string{"PULSE_DELIVERY_FAILURE_THRESHOLD", "TARS_PULSE_DELIVERY_FAILURE_THRESHOLD"}, func(cfg *Config) *int { return &cfg.PulseDeliveryFailureThreshold }, parsePositiveInt),
	stringField("pulse_delivery_failure_window", []string{"PULSE_DELIVERY_FAILURE_WINDOW", "TARS_PULSE_DELIVERY_FAILURE_WINDOW"}, func(cfg *Config) *string { return &cfg.PulseDeliveryFailureWindow }, strings.TrimSpace),
	intField("pulse_reflection_failure_threshold", []string{"PULSE_REFLECTION_FAILURE_THRESHOLD", "TARS_PULSE_REFLECTION_FAILURE_THRESHOLD"}, func(cfg *Config) *int { return &cfg.PulseReflectionFailureThreshold }, parsePositiveInt),
	boolFieldWithPresence("reflection_enabled", []string{"REFLECTION_ENABLED", "TARS_REFLECTION_ENABLED"}, func(cfg *Config) *bool { return &cfg.ReflectionEnabled }, func(cfg *Config) *bool { return &cfg.reflectionEnabledSet }),
	stringField("reflection_sleep_window", []string{"REFLECTION_SLEEP_WINDOW", "TARS_REFLECTION_SLEEP_WINDOW"}, func(cfg *Config) *string { return &cfg.ReflectionSleepWindow }, strings.TrimSpace),
	stringField("reflection_timezone", []string{"REFLECTION_TIMEZONE", "TARS_REFLECTION_TIMEZONE"}, func(cfg *Config) *string { return &cfg.ReflectionTimezone }, strings.TrimSpace),
	stringField("reflection_tick_interval", []string{"REFLECTION_TICK_INTERVAL", "TARS_REFLECTION_TICK_INTERVAL"}, func(cfg *Config) *string { return &cfg.ReflectionTickInterval }, strings.TrimSpace),
	stringField("reflection_empty_session_age", []string{"REFLECTION_EMPTY_SESSION_AGE", "TARS_REFLECTION_EMPTY_SESSION_AGE"}, func(cfg *Config) *string { return &cfg.ReflectionEmptySessionAge }, strings.TrimSpace),
	intField("reflection_memory_lookback_hours", []string{"REFLECTION_MEMORY_LOOKBACK_HOURS", "TARS_REFLECTION_MEMORY_LOOKBACK_HOURS"}, func(cfg *Config) *int { return &cfg.ReflectionMemoryLookbackHours }, parsePositiveInt),
	intField("reflection_max_turns_per_session", []string{"REFLECTION_MAX_TURNS_PER_SESSION", "TARS_REFLECTION_MAX_TURNS_PER_SESSION"}, func(cfg *Config) *int { return &cfg.ReflectionMaxTurnsPerSession }, parsePositiveInt),
	intField("cron_run_history_limit", []string{"CRON_RUN_HISTORY_LIMIT", "TARS_CRON_RUN_HISTORY_LIMIT"}, func(cfg *Config) *int { return &cfg.CronRunHistoryLimit }, parsePositiveInt),
	stringField("notify_command", []string{"TARS_NOTIFY_COMMAND", "NOTIFY_COMMAND"}, func(cfg *Config) *string { return &cfg.NotifyCommand }, strings.TrimSpace),
	boolField("notify_when_no_clients", []string{"TARS_NOTIFY_WHEN_NO_CLIENTS", "NOTIFY_WHEN_NO_CLIENTS"}, func(cfg *Config) *bool { return &cfg.NotifyWhenNoClients }),
	intField("compaction_trigger_tokens", []string{"COMPACTION_TRIGGER_TOKENS", "TARS_COMPACTION_TRIGGER_TOKENS"}, func(cfg *Config) *int { return &cfg.CompactionTriggerTokens }, parsePositiveInt),
	intField("compaction_keep_recent_tokens", []string{"COMPACTION_KEEP_RECENT_TOKENS", "TARS_COMPACTION_KEEP_RECENT_TOKENS"}, func(cfg *Config) *int { return &cfg.CompactionKeepRecentTokens }, parsePositiveInt),
	floatField("compaction_keep_recent_fraction", []string{"COMPACTION_KEEP_RECENT_FRACTION", "TARS_COMPACTION_KEEP_RECENT_FRACTION"}, func(cfg *Config) *float64 { return &cfg.CompactionKeepRecentFraction }, parsePositiveFloat),
	stringField("compaction_llm_mode", []string{"COMPACTION_LLM_MODE", "TARS_COMPACTION_LLM_MODE"}, func(cfg *Config) *string { return &cfg.CompactionLLMMode }, lowerTrimmedString),
	intField("compaction_llm_timeout_seconds", []string{"COMPACTION_LLM_TIMEOUT_SECONDS", "TARS_COMPACTION_LLM_TIMEOUT_SECONDS"}, func(cfg *Config) *int { return &cfg.CompactionLLMTimeoutSeconds }, parsePositiveInt),
	mcpServersField("mcp_servers_json", []string{"MCP_SERVERS_JSON", "TARS_MCP_SERVERS_JSON"}),
	boolField("tools_web_search_enabled", []string{"TOOLS_WEB_SEARCH_ENABLED", "TARS_TOOLS_WEB_SEARCH_ENABLED"}, func(cfg *Config) *bool { return &cfg.ToolsWebSearchEnabled }),
	boolField("tools_web_fetch_enabled", []string{"TOOLS_WEB_FETCH_ENABLED", "TARS_TOOLS_WEB_FETCH_ENABLED"}, func(cfg *Config) *bool { return &cfg.ToolsWebFetchEnabled }),
	stringField("tools_default_set", []string{"TOOLS_DEFAULT_SET", "TARS_TOOLS_DEFAULT_SET"}, func(cfg *Config) *string { return &cfg.ToolsDefaultSet }, lowerTrimmedString),
	boolField("tools_allow_high_risk_user", []string{"TOOLS_ALLOW_HIGH_RISK_USER", "TARS_TOOLS_ALLOW_HIGH_RISK_USER"}, func(cfg *Config) *bool { return &cfg.ToolsAllowHighRiskUser }),
	stringField("tools_web_search_api_key", []string{"TOOLS_WEB_SEARCH_API_KEY", "TARS_TOOLS_WEB_SEARCH_API_KEY"}, func(cfg *Config) *string { return &cfg.ToolsWebSearchAPIKey }, strings.TrimSpace),
	stringField("tools_web_search_provider", []string{"TOOLS_WEB_SEARCH_PROVIDER", "TARS_TOOLS_WEB_SEARCH_PROVIDER"}, func(cfg *Config) *string { return &cfg.ToolsWebSearchProvider }, lowerTrimmedString),
	stringField("tools_web_search_perplexity_api_key", []string{"TOOLS_WEB_SEARCH_PERPLEXITY_API_KEY", "TARS_TOOLS_WEB_SEARCH_PERPLEXITY_API_KEY"}, func(cfg *Config) *string { return &cfg.ToolsWebSearchPerplexityAPIKey }, strings.TrimSpace),
	stringField("tools_web_search_perplexity_model", []string{"TOOLS_WEB_SEARCH_PERPLEXITY_MODEL", "TARS_TOOLS_WEB_SEARCH_PERPLEXITY_MODEL"}, func(cfg *Config) *string { return &cfg.ToolsWebSearchPerplexityModel }, strings.TrimSpace),
	stringField("tools_web_search_perplexity_base_url", []string{"TOOLS_WEB_SEARCH_PERPLEXITY_BASE_URL", "TARS_TOOLS_WEB_SEARCH_PERPLEXITY_BASE_URL"}, func(cfg *Config) *string { return &cfg.ToolsWebSearchPerplexityBaseURL }, strings.TrimSpace),
	stringField("tools_web_search_rustxng_base_url", []string{"TOOLS_WEB_SEARCH_RUSTXNG_BASE_URL", "TARS_TOOLS_WEB_SEARCH_RUSTXNG_BASE_URL"}, func(cfg *Config) *string { return &cfg.ToolsWebSearchRustXNGBaseURL }, strings.TrimSpace),
	stringField("tools_web_search_aside_engine", []string{"TOOLS_WEB_SEARCH_ASIDE_ENGINE", "TARS_TOOLS_WEB_SEARCH_ASIDE_ENGINE"}, func(cfg *Config) *string { return &cfg.ToolsWebSearchAsideEngine }, lowerTrimmedString),
	stringField("tools_aside_path", []string{"TOOLS_ASIDE_PATH", "TARS_TOOLS_ASIDE_PATH"}, func(cfg *Config) *string { return &cfg.ToolsAsidePath }, strings.TrimSpace),
	intField("tools_web_search_cache_ttl_seconds", []string{"TOOLS_WEB_SEARCH_CACHE_TTL_SECONDS", "TARS_TOOLS_WEB_SEARCH_CACHE_TTL_SECONDS"}, func(cfg *Config) *int { return &cfg.ToolsWebSearchCacheTTLSeconds }, parsePositiveInt),
	intField("tools_exec_max_timeout_ms", []string{"TOOLS_EXEC_MAX_TIMEOUT_MS", "TARS_TOOLS_EXEC_MAX_TIMEOUT_MS"}, func(cfg *Config) *int { return &cfg.ToolsExecMaxTimeoutMS }, parsePositiveInt),
	withYAMLPath(boolField("tools_exec_sandbox_enabled", []string{"TOOLS_EXEC_SANDBOX_ENABLED", "TARS_TOOLS_EXEC_SANDBOX_ENABLED"}, func(cfg *Config) *bool { return &cfg.ToolsExecSandboxEnabled }), "tools.exec.sandbox.enabled"),
	withYAMLPath(boolField("tools_exec_sandbox_network", []string{"TOOLS_EXEC_SANDBOX_NETWORK", "TARS_TOOLS_EXEC_SANDBOX_NETWORK"}, func(cfg *Config) *bool { return &cfg.ToolsExecSandboxNetwork }), "tools.exec.sandbox.network"),
	withYAMLPath(stringListField("tools_exec_sandbox_writable_paths_json", []string{"TOOLS_EXEC_SANDBOX_WRITABLE_PATHS_JSON", "TARS_TOOLS_EXEC_SANDBOX_WRITABLE_PATHS_JSON"}, func(cfg *Config) *[]string { return &cfg.ToolsExecSandboxWritablePaths }, parseJSONStringList), "tools.exec.sandbox.writable_paths"),
	withYAMLPath(stringListField("tools_exec_sandbox_read_only_paths_json", []string{"TOOLS_EXEC_SANDBOX_READ_ONLY_PATHS_JSON", "TARS_TOOLS_EXEC_SANDBOX_READ_ONLY_PATHS_JSON"}, func(cfg *Config) *[]string { return &cfg.ToolsExecSandboxReadOnlyPaths }, parseJSONStringList), "tools.exec.sandbox.read_only_paths"),
	withYAMLPath(stringListField("tools_exec_sandbox_deny_read_paths_json", []string{"TOOLS_EXEC_SANDBOX_DENY_READ_PATHS_JSON", "TARS_TOOLS_EXEC_SANDBOX_DENY_READ_PATHS_JSON"}, func(cfg *Config) *[]string { return &cfg.ToolsExecSandboxDenyReadPaths }, parseJSONStringList), "tools.exec.sandbox.deny_read_paths"),
	intField("tools_process_max_timeout_ms", []string{"TOOLS_PROCESS_MAX_TIMEOUT_MS", "TARS_TOOLS_PROCESS_MAX_TIMEOUT_MS"}, func(cfg *Config) *int { return &cfg.ToolsProcessMaxTimeoutMS }, parsePositiveInt),
	stringListField("tools_web_fetch_private_host_allowlist_json", []string{"TOOLS_WEB_FETCH_PRIVATE_HOST_ALLOWLIST_JSON", "TARS_TOOLS_WEB_FETCH_PRIVATE_HOST_ALLOWLIST_JSON"}, func(cfg *Config) *[]string { return &cfg.ToolsWebFetchPrivateHostAllowlist }, parseJSONStringList),
	boolField("tools_web_fetch_allow_private_hosts", []string{"TOOLS_WEB_FETCH_ALLOW_PRIVATE_HOSTS", "TARS_TOOLS_WEB_FETCH_ALLOW_PRIVATE_HOSTS"}, func(cfg *Config) *bool { return &cfg.ToolsWebFetchAllowPrivateHosts }),
	boolField("tools_apply_patch_enabled", []string{"TOOLS_APPLY_PATCH_ENABLED", "TARS_TOOLS_APPLY_PATCH_ENABLED"}, func(cfg *Config) *bool { return &cfg.ToolsApplyPatchEnabled }),
	boolField("agentruntime_enabled", []string{"AGENTRUNTIME_ENABLED", "TARS_AGENTRUNTIME_ENABLED"}, func(cfg *Config) *bool { return &cfg.AgentRuntimeEnabled }),
	stringField("agentruntime_default_agent", []string{"AGENTRUNTIME_DEFAULT_AGENT", "TARS_AGENTRUNTIME_DEFAULT_AGENT"}, func(cfg *Config) *string { return &cfg.AgentRuntimeDefaultAgent }, strings.TrimSpace),
	agentRuntimeTaskOverrideField("agentruntime_task_override", []string{"AGENTRUNTIME_TASK_OVERRIDE_JSON", "TARS_AGENTRUNTIME_TASK_OVERRIDE_JSON"}),
	agentRuntimeAgentsField("agentruntime_agents_json", []string{"AGENTRUNTIME_AGENTS_JSON", "TARS_AGENTRUNTIME_AGENTS_JSON"}),
	boolField("agentruntime_agents_watch", []string{"AGENTRUNTIME_AGENTS_WATCH", "TARS_AGENTRUNTIME_AGENTS_WATCH"}, func(cfg *Config) *bool { return &cfg.AgentRuntimeAgentsWatch }),
	intField("agentruntime_agents_watch_debounce_ms", []string{"AGENTRUNTIME_AGENTS_WATCH_DEBOUNCE_MS", "TARS_AGENTRUNTIME_AGENTS_WATCH_DEBOUNCE_MS"}, func(cfg *Config) *int { return &cfg.AgentRuntimeAgentsWatchDebounceMS }, parsePositiveInt),
	boolField("agentruntime_persistence_enabled", []string{"AGENTRUNTIME_PERSISTENCE_ENABLED", "TARS_AGENTRUNTIME_PERSISTENCE_ENABLED"}, func(cfg *Config) *bool { return &cfg.AgentRuntimePersistenceEnabled }),
	boolField("agentruntime_runs_persistence_enabled", []string{"AGENTRUNTIME_RUNS_PERSISTENCE_ENABLED", "TARS_AGENTRUNTIME_RUNS_PERSISTENCE_ENABLED"}, func(cfg *Config) *bool { return &cfg.AgentRuntimeRunsPersistenceEnabled }),
	boolField("agentruntime_channels_persistence_enabled", []string{"AGENTRUNTIME_CHANNELS_PERSISTENCE_ENABLED", "TARS_AGENTRUNTIME_CHANNELS_PERSISTENCE_ENABLED"}, func(cfg *Config) *bool { return &cfg.AgentRuntimeChannelsPersistenceEnabled }),
	intField("agentruntime_runs_max_records", []string{"AGENTRUNTIME_RUNS_MAX_RECORDS", "TARS_AGENTRUNTIME_RUNS_MAX_RECORDS"}, func(cfg *Config) *int { return &cfg.AgentRuntimeRunsMaxRecords }, parsePositiveInt),
	intField("agentruntime_channels_max_messages_per_channel", []string{"AGENTRUNTIME_CHANNELS_MAX_MESSAGES_PER_CHANNEL", "TARS_AGENTRUNTIME_CHANNELS_MAX_MESSAGES_PER_CHANNEL"}, func(cfg *Config) *int { return &cfg.AgentRuntimeChannelsMaxMessagesPerChannel }, parsePositiveInt),
	intField("agentruntime_subagents_max_threads", []string{"AGENTRUNTIME_SUBAGENTS_MAX_THREADS", "TARS_AGENTRUNTIME_SUBAGENTS_MAX_THREADS"}, func(cfg *Config) *int { return &cfg.AgentRuntimeSubagentsMaxThreads }, parsePositiveInt),
	intField("agentruntime_subagents_max_depth", []string{"AGENTRUNTIME_SUBAGENTS_MAX_DEPTH", "TARS_AGENTRUNTIME_SUBAGENTS_MAX_DEPTH"}, func(cfg *Config) *int { return &cfg.AgentRuntimeSubagentsMaxDepth }, parsePositiveInt),
	boolField("agentruntime_consensus_enabled", []string{"AGENTRUNTIME_CONSENSUS_ENABLED", "TARS_AGENTRUNTIME_CONSENSUS_ENABLED"}, func(cfg *Config) *bool { return &cfg.AgentRuntimeConsensusEnabled }),
	intField("agentruntime_consensus_max_fanout", []string{"AGENTRUNTIME_CONSENSUS_MAX_FANOUT", "TARS_AGENTRUNTIME_CONSENSUS_MAX_FANOUT"}, func(cfg *Config) *int { return &cfg.AgentRuntimeConsensusMaxFanout }, parsePositiveInt),
	intField("agentruntime_consensus_budget_tokens", []string{"AGENTRUNTIME_CONSENSUS_BUDGET_TOKENS", "TARS_AGENTRUNTIME_CONSENSUS_BUDGET_TOKENS"}, func(cfg *Config) *int { return &cfg.AgentRuntimeConsensusBudgetTokens }, parsePositiveInt),
	floatField("agentruntime_consensus_budget_usd", []string{"AGENTRUNTIME_CONSENSUS_BUDGET_USD", "TARS_AGENTRUNTIME_CONSENSUS_BUDGET_USD"}, func(cfg *Config) *float64 { return &cfg.AgentRuntimeConsensusBudgetUSD }, parsePositiveFloat),
	intField("agentruntime_consensus_timeout_seconds", []string{"AGENTRUNTIME_CONSENSUS_TIMEOUT_SECONDS", "TARS_AGENTRUNTIME_CONSENSUS_TIMEOUT_SECONDS"}, func(cfg *Config) *int { return &cfg.AgentRuntimeConsensusTimeoutSeconds }, parsePositiveInt),
	stringListField("agentruntime_consensus_allowed_aliases_json", []string{"AGENTRUNTIME_CONSENSUS_ALLOWED_ALIASES_JSON", "TARS_AGENTRUNTIME_CONSENSUS_ALLOWED_ALIASES_JSON"}, func(cfg *Config) *[]string { return &cfg.AgentRuntimeConsensusAllowedAliases }, parseJSONStringList),
	intField("agentruntime_consensus_concurrent_runs", []string{"AGENTRUNTIME_CONSENSUS_CONCURRENT_RUNS", "TARS_AGENTRUNTIME_CONSENSUS_CONCURRENT_RUNS"}, func(cfg *Config) *int { return &cfg.AgentRuntimeConsensusConcurrentRuns }, parsePositiveInt),
	stringField("agentruntime_persistence_dir", []string{"AGENTRUNTIME_PERSISTENCE_DIR", "TARS_AGENTRUNTIME_PERSISTENCE_DIR"}, func(cfg *Config) *string { return &cfg.AgentRuntimePersistenceDir }, strings.TrimSpace),
	boolField("agentruntime_restore_on_startup", []string{"AGENTRUNTIME_RESTORE_ON_STARTUP", "TARS_AGENTRUNTIME_RESTORE_ON_STARTUP"}, func(cfg *Config) *bool { return &cfg.AgentRuntimeRestoreOnStartup }),
	boolField("agentruntime_report_summary_enabled", []string{"AGENTRUNTIME_REPORT_SUMMARY_ENABLED", "TARS_AGENTRUNTIME_REPORT_SUMMARY_ENABLED"}, func(cfg *Config) *bool { return &cfg.AgentRuntimeReportSummaryEnabled }),
	boolField("agentruntime_archive_enabled", []string{"AGENTRUNTIME_ARCHIVE_ENABLED", "TARS_AGENTRUNTIME_ARCHIVE_ENABLED"}, func(cfg *Config) *bool { return &cfg.AgentRuntimeArchiveEnabled }),
	stringField("agentruntime_archive_dir", []string{"AGENTRUNTIME_ARCHIVE_DIR", "TARS_AGENTRUNTIME_ARCHIVE_DIR"}, func(cfg *Config) *string { return &cfg.AgentRuntimeArchiveDir }, strings.TrimSpace),
	intField("agentruntime_archive_retention_days", []string{"AGENTRUNTIME_ARCHIVE_RETENTION_DAYS", "TARS_AGENTRUNTIME_ARCHIVE_RETENTION_DAYS"}, func(cfg *Config) *int { return &cfg.AgentRuntimeArchiveRetentionDays }, parsePositiveInt),
	intField("agentruntime_archive_max_file_bytes", []string{"AGENTRUNTIME_ARCHIVE_MAX_FILE_BYTES", "TARS_AGENTRUNTIME_ARCHIVE_MAX_FILE_BYTES"}, func(cfg *Config) *int { return &cfg.AgentRuntimeArchiveMaxFileBytes }, parsePositiveInt),
	withYAMLPath(workLedgerEnabledField("work_ledger_enabled", []string{"WORK_LEDGER_ENABLED", "TARS_WORK_LEDGER_ENABLED"}), "work_ledger.enabled"),
	withYAMLPath(workSchedulerEnabledField("work_scheduler_enabled", []string{"WORK_SCHEDULER_ENABLED", "TARS_WORK_SCHEDULER_ENABLED"}), "work_ledger.scheduler.enabled"),
	withYAMLPath(intField("work_scheduler_max_workers", []string{"WORK_SCHEDULER_MAX_WORKERS", "TARS_WORK_SCHEDULER_MAX_WORKERS"}, func(cfg *Config) *int { return &cfg.WorkLedger.SchedulerMaxWorkers }, parsePositiveInt), "work_ledger.scheduler.max_workers"),
	withYAMLPath(intField("work_scheduler_lease_seconds", []string{"WORK_SCHEDULER_LEASE_SECONDS", "TARS_WORK_SCHEDULER_LEASE_SECONDS"}, func(cfg *Config) *int { return &cfg.WorkLedger.SchedulerLeaseSeconds }, parsePositiveInt), "work_ledger.scheduler.lease_seconds"),
	withYAMLPath(intField("work_scheduler_heartbeat_seconds", []string{"WORK_SCHEDULER_HEARTBEAT_SECONDS", "TARS_WORK_SCHEDULER_HEARTBEAT_SECONDS"}, func(cfg *Config) *int { return &cfg.WorkLedger.SchedulerHeartbeatSeconds }, parsePositiveInt), "work_ledger.scheduler.heartbeat_seconds"),
	withYAMLPath(intField("work_scheduler_poll_milliseconds", []string{"WORK_SCHEDULER_POLL_MILLISECONDS", "TARS_WORK_SCHEDULER_POLL_MILLISECONDS"}, func(cfg *Config) *int { return &cfg.WorkLedger.SchedulerPollMilliseconds }, parsePositiveInt), "work_ledger.scheduler.poll_milliseconds"),
	boolField("channels_local_enabled", []string{"CHANNELS_LOCAL_ENABLED", "TARS_CHANNELS_LOCAL_ENABLED"}, func(cfg *Config) *bool { return &cfg.ChannelsLocalEnabled }),
	boolField("channels_webhook_enabled", []string{"CHANNELS_WEBHOOK_ENABLED", "TARS_CHANNELS_WEBHOOK_ENABLED"}, func(cfg *Config) *bool { return &cfg.ChannelsWebhookEnabled }),
	boolField("channels_telegram_enabled", []string{"CHANNELS_TELEGRAM_ENABLED", "TARS_CHANNELS_TELEGRAM_ENABLED"}, func(cfg *Config) *bool { return &cfg.ChannelsTelegramEnabled }),
	stringField("channels_telegram_dm_policy", []string{"CHANNELS_TELEGRAM_DM_POLICY", "TARS_CHANNELS_TELEGRAM_DM_POLICY"}, func(cfg *Config) *string { return &cfg.ChannelsTelegramDMPolicy }, lowerTrimmedString),
	boolField("channels_telegram_polling_enabled", []string{"CHANNELS_TELEGRAM_POLLING_ENABLED", "TARS_CHANNELS_TELEGRAM_POLLING_ENABLED"}, func(cfg *Config) *bool { return &cfg.ChannelsTelegramPollingEnabled }),
	stringField("telegram_bot_token", []string{"TELEGRAM_BOT_TOKEN", "TARS_TELEGRAM_BOT_TOKEN"}, func(cfg *Config) *string { return &cfg.TelegramBotToken }, strings.TrimSpace),
	withYAMLPath(stringField("console_default_mode", []string{"CONSOLE_DEFAULT_MODE", "TARS_CONSOLE_DEFAULT_MODE"}, func(cfg *Config) *string { return &cfg.Console.DefaultMode }, consoleModeString), "console.default_mode"),
	withYAMLPath(boolField("console_expert_mode", []string{"CONSOLE_EXPERT_MODE", "TARS_CONSOLE_EXPERT_MODE"}, func(cfg *Config) *bool { return &cfg.Console.ExpertMode }), "console.expert_mode"),
	withYAMLPath(companionEnabledField("companion_enabled", []string{"COMPANION_ENABLED", "TARS_COMPANION_ENABLED"}), "companion.enabled"),
	withYAMLPath(boolField("embodiment_enabled", []string{"EMBODIMENT_ENABLED", "TARS_EMBODIMENT_ENABLED"}, func(cfg *Config) *bool { return &cfg.Embodiment.Enabled }), "embodiment.enabled"),
	withYAMLPath(embodimentProvidersField("embodiment_providers_json", []string{"EMBODIMENT_PROVIDERS_JSON", "TARS_EMBODIMENT_PROVIDERS_JSON"}), "embodiment.providers"),
	withYAMLPath(boolField("initiative_enabled", []string{"INITIATIVE_ENABLED", "TARS_INITIATIVE_ENABLED"}, func(cfg *Config) *bool { return &cfg.Initiative.Enabled }), "initiative.enabled"),
	withYAMLPath(stringField("initiative_mode", []string{"INITIATIVE_MODE", "TARS_INITIATIVE_MODE"}, func(cfg *Config) *string { return &cfg.Initiative.Mode }, lowerTrimmedString), "initiative.mode"),
	withYAMLPath(stringField("initiative_backend", []string{"INITIATIVE_BACKEND", "TARS_INITIATIVE_BACKEND"}, func(cfg *Config) *string { return &cfg.Initiative.Backend }, lowerTrimmedString), "initiative.backend"),
	withYAMLPath(stringField("initiative_tick", []string{"INITIATIVE_TICK", "TARS_INITIATIVE_TICK"}, func(cfg *Config) *string { return &cfg.Initiative.Tick }, strings.TrimSpace), "initiative.tick"),
	withYAMLPath(stringField("initiative_quiet_hours", []string{"INITIATIVE_QUIET_HOURS", "TARS_INITIATIVE_QUIET_HOURS"}, func(cfg *Config) *string { return &cfg.Initiative.QuietHours }, strings.TrimSpace), "initiative.quiet_hours"),
	withYAMLPath(stringField("initiative_timezone", []string{"INITIATIVE_TIMEZONE", "TARS_INITIATIVE_TIMEZONE"}, func(cfg *Config) *string { return &cfg.Initiative.Timezone }, strings.TrimSpace), "initiative.timezone"),
	withYAMLPath(intField("initiative_daily_cap", []string{"INITIATIVE_DAILY_CAP", "TARS_INITIATIVE_DAILY_CAP"}, func(cfg *Config) *int { return &cfg.Initiative.DailyCap }, parsePositiveInt), "initiative.daily_cap"),
	withYAMLPath(stringField("initiative_cooldown", []string{"INITIATIVE_COOLDOWN", "TARS_INITIATIVE_COOLDOWN"}, func(cfg *Config) *string { return &cfg.Initiative.Cooldown }, strings.TrimSpace), "initiative.cooldown"),
	withYAMLPath(stringField("initiative_body_provider", []string{"INITIATIVE_BODY_PROVIDER", "TARS_INITIATIVE_BODY_PROVIDER"}, func(cfg *Config) *string { return &cfg.Initiative.BodyProvider }, strings.TrimSpace), "initiative.body_provider"),
	withYAMLPath(intField("initiative_daily_text_calls", []string{"INITIATIVE_DAILY_TEXT_CALLS", "TARS_INITIATIVE_DAILY_TEXT_CALLS"}, func(cfg *Config) *int { return &cfg.Initiative.DailyTextCalls }, parsePositiveInt), "initiative.daily_text_calls"),
	withYAMLPath(intField("initiative_daily_speak_calls", []string{"INITIATIVE_DAILY_SPEAK_CALLS", "TARS_INITIATIVE_DAILY_SPEAK_CALLS"}, func(cfg *Config) *int { return &cfg.Initiative.DailySpeakCalls }, parsePositiveInt), "initiative.daily_speak_calls"),
	withYAMLPath(stringField("initiative_reply_window", []string{"INITIATIVE_REPLY_WINDOW", "TARS_INITIATIVE_REPLY_WINDOW"}, func(cfg *Config) *string { return &cfg.Initiative.ReplyWindow }, strings.TrimSpace), "initiative.reply_window"),
	withYAMLPath(boolField("initiative_telegram", []string{"INITIATIVE_TELEGRAM", "TARS_INITIATIVE_TELEGRAM"}, func(cfg *Config) *bool { return &cfg.Initiative.Telegram }), "initiative.telegram"),
	withYAMLPath(boolField("initiative_remind", []string{"INITIATIVE_REMIND", "TARS_INITIATIVE_REMIND"}, func(cfg *Config) *bool { return &cfg.Initiative.Remind }), "initiative.remind"),
	withYAMLPath(boolField("initiative_confirm_memory", []string{"INITIATIVE_CONFIRM_MEMORY", "TARS_INITIATIVE_CONFIRM_MEMORY"}, func(cfg *Config) *bool { return &cfg.Initiative.ConfirmMemory }), "initiative.confirm_memory"),
	withYAMLPath(boolField("initiative_share_result", []string{"INITIATIVE_SHARE_RESULT", "TARS_INITIATIVE_SHARE_RESULT"}, func(cfg *Config) *bool { return &cfg.Initiative.ShareResult }), "initiative.share_result"),
	withYAMLPath(boolField("initiative_follow_up", []string{"INITIATIVE_FOLLOW_UP", "TARS_INITIATIVE_FOLLOW_UP"}, func(cfg *Config) *bool { return &cfg.Initiative.FollowUp }), "initiative.follow_up"),
	withYAMLPath(boolFieldWithPresence("initiative_arrival_brief", []string{"INITIATIVE_ARRIVAL_BRIEF", "TARS_INITIATIVE_ARRIVAL_BRIEF"}, func(cfg *Config) *bool { return &cfg.Initiative.ArrivalBrief }, func(cfg *Config) *bool { return &cfg.Initiative.arrivalBriefSet }), "initiative.arrival_brief"),
	withYAMLPath(boolFieldWithPresence("initiative_check_in_buttons", []string{"INITIATIVE_CHECK_IN_BUTTONS", "TARS_INITIATIVE_CHECK_IN_BUTTONS"}, func(cfg *Config) *bool { return &cfg.Initiative.CheckInButtons }, func(cfg *Config) *bool { return &cfg.Initiative.checkInButtonsSet }), "initiative.check_in_buttons"),
	withYAMLPath(boolField("initiative_morning_brief", []string{"INITIATIVE_MORNING_BRIEF", "TARS_INITIATIVE_MORNING_BRIEF"}, func(cfg *Config) *bool { return &cfg.Initiative.MorningBrief }), "initiative.morning_brief"),
	withYAMLPath(boolField("initiative_evening_recap", []string{"INITIATIVE_EVENING_RECAP", "TARS_INITIATIVE_EVENING_RECAP"}, func(cfg *Config) *bool { return &cfg.Initiative.EveningRecap }), "initiative.evening_recap"),
	withYAMLPath(stringField("initiative_evening_recap_window", []string{"INITIATIVE_EVENING_RECAP_WINDOW", "TARS_INITIATIVE_EVENING_RECAP_WINDOW"}, func(cfg *Config) *string { return &cfg.Initiative.EveningRecapWindow }, strings.TrimSpace), "initiative.evening_recap_window"),
	withYAMLPath(floatField("initiative_threshold_quiet_requested", []string{"INITIATIVE_THRESHOLD_QUIET_REQUESTED", "TARS_INITIATIVE_THRESHOLD_QUIET_REQUESTED"}, func(cfg *Config) *float64 { return &cfg.Initiative.QuietRequestedThreshold }, parsePositiveFloat), "initiative.thresholds.quiet_requested"),
	withYAMLPath(floatField("initiative_threshold_user_strained", []string{"INITIATIVE_THRESHOLD_USER_STRAINED", "TARS_INITIATIVE_THRESHOLD_USER_STRAINED"}, func(cfg *Config) *float64 { return &cfg.Initiative.UserStrainedThreshold }, parsePositiveFloat), "initiative.thresholds.user_strained"),
	withYAMLPath(floatField("initiative_threshold_special_day", []string{"INITIATIVE_THRESHOLD_SPECIAL_DAY", "TARS_INITIATIVE_THRESHOLD_SPECIAL_DAY"}, func(cfg *Config) *float64 { return &cfg.Initiative.SpecialDayThreshold }, parsePositiveFloat), "initiative.thresholds.special_day"),
	withYAMLPath(stringField("jev_base_url", []string{"JEV_BASE_URL", "TARS_JEV_BASE_URL"}, func(cfg *Config) *string { return &cfg.Jev.BaseURL }, strings.TrimSpace), "jev.base_url"),
	withYAMLPath(stringField("jev_api_key", []string{"JEV_API_KEY", "TARS_JEV_API_KEY", "TYPESAFE_API_KEY"}, func(cfg *Config) *string { return &cfg.Jev.APIKey }, strings.TrimSpace), "jev.api_key"),
	withYAMLPath(stringField("jev_model", []string{"JEV_MODEL", "TARS_JEV_MODEL"}, func(cfg *Config) *string { return &cfg.Jev.Model }, strings.TrimSpace), "jev.model"),
	withYAMLPath(intField("jev_timeout_seconds", []string{"JEV_TIMEOUT_SECONDS", "TARS_JEV_TIMEOUT_SECONDS"}, func(cfg *Config) *int { return &cfg.Jev.TimeoutSeconds }, parsePositiveInt), "jev.timeout_seconds"),
	boolField("tools_message_enabled", []string{"TOOLS_MESSAGE_ENABLED", "TARS_TOOLS_MESSAGE_ENABLED"}, func(cfg *Config) *bool { return &cfg.ToolsMessageEnabled }),
	boolField("tools_agentruntime_enabled", []string{"TOOLS_AGENTRUNTIME_ENABLED", "TARS_TOOLS_AGENTRUNTIME_ENABLED"}, func(cfg *Config) *bool { return &cfg.ToolsAgentRuntimeEnabled }),
	stringField("tools_computer_use_backend", []string{"TOOLS_COMPUTER_USE_BACKEND", "TARS_TOOLS_COMPUTER_USE_BACKEND"}, func(cfg *Config) *string { return &cfg.ToolsComputerUseBackend }, func(s string) string { return strings.ToLower(strings.TrimSpace(s)) }),
	boolFieldWithPresence("tools_computer_use_enabled", []string{"TOOLS_COMPUTER_USE_ENABLED", "TARS_TOOLS_COMPUTER_USE_ENABLED"}, func(cfg *Config) *bool { return &cfg.ToolsComputerUseEnabled }, func(cfg *Config) *bool { return &cfg.computerUseEnabledSet }),
	stringField("tools_computer_use_cua_driver_path", []string{"TOOLS_COMPUTER_USE_CUA_DRIVER_PATH", "TARS_TOOLS_COMPUTER_USE_CUA_DRIVER_PATH"}, func(cfg *Config) *string { return &cfg.ToolsComputerUseCuaDriverPath }, strings.TrimSpace),
	stringField("tools_computer_use_driver", []string{"TOOLS_COMPUTER_USE_DRIVER", "TARS_TOOLS_COMPUTER_USE_DRIVER"}, func(cfg *Config) *string { return &cfg.ToolsComputerUseDriver }, func(s string) string { return strings.ToLower(strings.TrimSpace(s)) }),
	stringField("tools_computer_use_agent_desktop_path", []string{"TOOLS_COMPUTER_USE_AGENT_DESKTOP_PATH", "TARS_TOOLS_COMPUTER_USE_AGENT_DESKTOP_PATH"}, func(cfg *Config) *string { return &cfg.ToolsComputerUseAgentDesktopPath }, strings.TrimSpace),
	intField("tools_computer_use_max_steps", []string{"TOOLS_COMPUTER_USE_MAX_STEPS", "TARS_TOOLS_COMPUTER_USE_MAX_STEPS"}, func(cfg *Config) *int { return &cfg.ToolsComputerUseMaxSteps }, parsePositiveInt),
	intField("tools_computer_use_step_timeout_seconds", []string{"TOOLS_COMPUTER_USE_STEP_TIMEOUT_SECONDS", "TARS_TOOLS_COMPUTER_USE_STEP_TIMEOUT_SECONDS"}, func(cfg *Config) *int { return &cfg.ToolsComputerUseStepTimeoutSeconds }, parsePositiveInt),
	intField("tools_computer_use_total_timeout_seconds", []string{"TOOLS_COMPUTER_USE_TOTAL_TIMEOUT_SECONDS", "TARS_TOOLS_COMPUTER_USE_TOTAL_TIMEOUT_SECONDS"}, func(cfg *Config) *int { return &cfg.ToolsComputerUseTotalTimeoutSeconds }, parsePositiveInt),
	boolFieldWithPresence("tools_computer_use_expose_values", []string{"TOOLS_COMPUTER_USE_EXPOSE_VALUES", "TARS_TOOLS_COMPUTER_USE_EXPOSE_VALUES"}, func(cfg *Config) *bool { return &cfg.ToolsComputerUseExposeValues }, func(cfg *Config) *bool { return &cfg.computerUseExposeValuesSet }),
	boolField("skills_enabled", []string{"SKILLS_ENABLED", "TARS_SKILLS_ENABLED"}, func(cfg *Config) *bool { return &cfg.SkillsEnabled }),
	boolField("skills_watch", []string{"SKILLS_WATCH", "TARS_SKILLS_WATCH"}, func(cfg *Config) *bool { return &cfg.SkillsWatch }),
	intField("skills_watch_debounce_ms", []string{"SKILLS_WATCH_DEBOUNCE_MS", "TARS_SKILLS_WATCH_DEBOUNCE_MS"}, func(cfg *Config) *int { return &cfg.SkillsWatchDebounceMS }, parsePositiveInt),
	stringListField("skills_extra_dirs_json", []string{"SKILLS_EXTRA_DIRS_JSON", "TARS_SKILLS_EXTRA_DIRS_JSON"}, func(cfg *Config) *[]string { return &cfg.SkillsExtraDirs }, parseJSONStringList),
	stringField("skills_bundled_dir", []string{"SKILLS_BUNDLED_DIR", "TARS_SKILLS_BUNDLED_DIR"}, func(cfg *Config) *string { return &cfg.SkillsBundledDir }, strings.TrimSpace),
	boolField("plugins_enabled", []string{"PLUGINS_ENABLED", "TARS_PLUGINS_ENABLED"}, func(cfg *Config) *bool { return &cfg.PluginsEnabled }),
	boolField("plugins_watch", []string{"PLUGINS_WATCH", "TARS_PLUGINS_WATCH"}, func(cfg *Config) *bool { return &cfg.PluginsWatch }),
	intField("plugins_watch_debounce_ms", []string{"PLUGINS_WATCH_DEBOUNCE_MS", "TARS_PLUGINS_WATCH_DEBOUNCE_MS"}, func(cfg *Config) *int { return &cfg.PluginsWatchDebounceMS }, parsePositiveInt),
	stringListField("plugins_extra_dirs_json", []string{"PLUGINS_EXTRA_DIRS_JSON", "TARS_PLUGINS_EXTRA_DIRS_JSON"}, func(cfg *Config) *[]string { return &cfg.PluginsExtraDirs }, parseJSONStringList),
	stringField("plugins_bundled_dir", []string{"PLUGINS_BUNDLED_DIR", "TARS_PLUGINS_BUNDLED_DIR"}, func(cfg *Config) *string { return &cfg.PluginsBundledDir }, strings.TrimSpace),
	boolField("plugins_allow_mcp_servers", []string{"PLUGINS_ALLOW_MCP_SERVERS", "TARS_PLUGINS_ALLOW_MCP_SERVERS"}, func(cfg *Config) *bool { return &cfg.PluginsAllowMCPServers }),
	stringListField("mcp_command_allowlist_json", []string{"MCP_COMMAND_ALLOWLIST_JSON", "TARS_MCP_COMMAND_ALLOWLIST_JSON"}, func(cfg *Config) *[]string { return &cfg.MCPCommandAllowlist }, parseJSONStringList),
}

var configInputFieldsByYAMLKey = func() map[string]configInputField {
	index := make(map[string]configInputField, len(configInputFields))
	for _, field := range configInputFields {
		if strings.TrimSpace(field.yamlPath) == "" {
			field.yamlPath = inferPreferredYAMLPathForKey(field.yamlKey)
		}
		index[field.yamlKey] = field
	}
	return index
}()

func applyConfigInputFieldsFromEnv(cfg *Config, fields []configInputField) {
	for _, field := range fields {
		if value := firstDefinedEnv(field.envKeys); value != "" {
			field.apply(cfg, value)
		}
	}
}

func mergeConfigInputFields(dst *Config, src Config, fields []configInputField) {
	for _, field := range fields {
		field.merge(dst, src)
	}
}

type EnvOverrideMeta struct {
	EnvKey string `json:"env_key"`
}

func ActiveEnvOverrides() map[string]EnvOverrideMeta {
	overrides := map[string]EnvOverrideMeta{}
	for _, field := range configInputFields {
		if key, _, ok := firstDefinedEnvKey(field.envKeys); ok {
			overrides[field.yamlKey] = EnvOverrideMeta{EnvKey: key}
		}
	}
	return overrides
}

func configInputFieldByYAMLKey(key string) (configInputField, bool) {
	field, ok := configInputFieldsByYAMLKey[strings.TrimSpace(strings.ToLower(key))]
	return field, ok
}

func withYAMLPath(field configInputField, path string) configInputField {
	field.yamlPath = strings.TrimSpace(path)
	return field
}

func firstDefinedEnv(keys []string) string {
	_, value, ok := firstDefinedEnvKey(keys)
	if !ok {
		return ""
	}
	return value
}

func firstDefinedEnvKey(keys []string) (string, string, bool) {
	for _, key := range keys {
		if value := os.Getenv(key); value != "" {
			return key, value, true
		}
	}
	return "", "", false
}

func stringField(yamlKey string, envKeys []string, accessor func(*Config) *string, normalize func(string) string) configInputField {
	return configInputField{
		yamlKey: yamlKey,
		envKeys: envKeys,
		apply: func(cfg *Config, raw string) {
			*accessor(cfg) = normalize(raw)
		},
		merge: func(dst *Config, src Config) {
			value := *accessor(&src)
			if value != "" {
				*accessor(dst) = value
			}
		},
	}
}

func boolField(yamlKey string, envKeys []string, accessor func(*Config) *bool) configInputField {
	return configInputField{
		yamlKey: yamlKey,
		envKeys: envKeys,
		apply: func(cfg *Config, raw string) {
			ptr := accessor(cfg)
			*ptr = parseBool(raw, *ptr)
		},
		merge: func(dst *Config, src Config) {
			if *accessor(&src) {
				*accessor(dst) = true
			}
		},
	}
}

func companionEnabledField(yamlKey string, envKeys []string) configInputField {
	return configInputField{
		yamlKey: yamlKey,
		envKeys: envKeys,
		apply: func(cfg *Config, raw string) {
			cfg.Companion.Enabled = parseBool(raw, cfg.Companion.Enabled)
			cfg.Companion.enabledSet = true
		},
		merge: func(dst *Config, src Config) {
			if src.Companion.enabledSet {
				dst.Companion.Enabled = src.Companion.Enabled
				dst.Companion.enabledSet = true
			}
		},
	}
}

func workLedgerEnabledField(yamlKey string, envKeys []string) configInputField {
	return configInputField{
		yamlKey: yamlKey,
		envKeys: envKeys,
		apply: func(cfg *Config, raw string) {
			cfg.WorkLedger.Enabled = parseBool(raw, cfg.WorkLedger.Enabled)
			cfg.WorkLedger.enabledSet = true
		},
		merge: func(dst *Config, src Config) {
			if src.WorkLedger.enabledSet {
				dst.WorkLedger.Enabled = src.WorkLedger.Enabled
				dst.WorkLedger.enabledSet = true
			}
		},
	}
}

func workSchedulerEnabledField(yamlKey string, envKeys []string) configInputField {
	return configInputField{
		yamlKey: yamlKey,
		envKeys: envKeys,
		apply: func(cfg *Config, raw string) {
			cfg.WorkLedger.SchedulerEnabled = parseBool(raw, cfg.WorkLedger.SchedulerEnabled)
			cfg.WorkLedger.schedulerEnabledSet = true
		},
		merge: func(dst *Config, src Config) {
			if src.WorkLedger.schedulerEnabledSet {
				dst.WorkLedger.SchedulerEnabled = src.WorkLedger.SchedulerEnabled
				dst.WorkLedger.schedulerEnabledSet = true
			}
		},
	}
}

func intField(yamlKey string, envKeys []string, accessor func(*Config) *int, parse func(string, int) int) configInputField {
	return configInputField{
		yamlKey: yamlKey,
		envKeys: envKeys,
		apply: func(cfg *Config, raw string) {
			ptr := accessor(cfg)
			*ptr = parse(raw, *ptr)
		},
		merge: func(dst *Config, src Config) {
			value := *accessor(&src)
			if value > 0 {
				*accessor(dst) = value
			}
		},
	}
}

func styleDefaultField(yamlKey string, envKeys []string, accessor func(*Config) *int) configInputField {
	return configInputField{
		yamlKey: yamlKey,
		envKeys: envKeys,
		apply: func(cfg *Config, raw string) {
			ptr := accessor(cfg)
			*ptr = parseNonNegativeInt(raw, *ptr)
		},
		merge: func(dst *Config, src Config) {
			value := *accessor(&src)
			if value >= 0 {
				*accessor(dst) = value
			}
		},
	}
}

func floatField(yamlKey string, envKeys []string, accessor func(*Config) *float64, parse func(string, float64) float64) configInputField {
	return configInputField{
		yamlKey: yamlKey,
		envKeys: envKeys,
		apply: func(cfg *Config, raw string) {
			ptr := accessor(cfg)
			*ptr = parse(raw, *ptr)
		},
		merge: func(dst *Config, src Config) {
			value := *accessor(&src)
			if value > 0 {
				*accessor(dst) = value
			}
		},
	}
}

func usagePriceOverridesField(yamlKey string, envKeys []string) configInputField {
	return configInputField{
		yamlKey: yamlKey,
		envKeys: envKeys,
		apply: func(cfg *Config, raw string) {
			cfg.UsagePriceOverrides = parseUsagePriceOverridesJSON(raw, cfg.UsagePriceOverrides)
		},
		merge: func(dst *Config, src Config) {
			if len(src.UsagePriceOverrides) == 0 {
				return
			}
			dst.UsagePriceOverrides = cloneUsagePriceOverrides(src.UsagePriceOverrides)
		},
	}
}

func stringListField(yamlKey string, envKeys []string, accessor func(*Config) *[]string, parse func(string, []string) []string) configInputField {
	return configInputField{
		yamlKey: yamlKey,
		envKeys: envKeys,
		apply: func(cfg *Config, raw string) {
			ptr := accessor(cfg)
			*ptr = parse(raw, *ptr)
		},
		merge: func(dst *Config, src Config) {
			value := *accessor(&src)
			if len(value) == 0 {
				return
			}
			*accessor(dst) = append([]string(nil), value...)
		},
	}
}

func mcpServersField(yamlKey string, envKeys []string) configInputField {
	return configInputField{
		yamlKey: yamlKey,
		envKeys: envKeys,
		apply: func(cfg *Config, raw string) {
			cfg.MCPServers = parseMCPServersJSON(raw, cfg.MCPServers)
		},
		merge: func(dst *Config, src Config) {
			if len(src.MCPServers) == 0 {
				return
			}
			dst.MCPServers = src.MCPServers
		},
	}
}

func agentRuntimeAgentsField(yamlKey string, envKeys []string) configInputField {
	return configInputField{
		yamlKey: yamlKey,
		envKeys: envKeys,
		apply: func(cfg *Config, raw string) {
			cfg.AgentRuntimeAgents = parseAgentRuntimeAgentsJSON(raw, cfg.AgentRuntimeAgents)
		},
		merge: func(dst *Config, src Config) {
			if len(src.AgentRuntimeAgents) == 0 {
				return
			}
			dst.AgentRuntimeAgents = append([]AgentRuntimeAgent(nil), src.AgentRuntimeAgents...)
		},
	}
}

func cloneUsagePriceOverrides(src map[string]UsagePrice) map[string]UsagePrice {
	cloned := make(map[string]UsagePrice, len(src))
	for key, value := range src {
		cloned[key] = value
	}
	return cloned
}

func identityString(value string) string {
	return value
}

// Console modes accepted by console_default_mode.
const (
	ConsoleModeFocus    = "focus"
	ConsoleModeAdvanced = "advanced"
	// ConsoleModeEasy opens the beginner's screens (vibe-coder-identity.md
	// §4). New installs get it from the skeleton config and easy setup;
	// a workspace that set no mode stays advanced.
	ConsoleModeEasy = "easy"
)

// consoleModeString keeps a known console mode, lower-cased; anything else
// becomes empty, which the console reads as advanced.
func consoleModeString(value string) string {
	switch mode := lowerTrimmedString(value); mode {
	case ConsoleModeFocus, ConsoleModeAdvanced, ConsoleModeEasy:
		return mode
	default:
		return ""
	}
}

func lowerTrimmedString(value string) string {
	return strings.TrimSpace(strings.ToLower(value))
}

// boolFieldWithPresence preserves explicit false for default-enabled settings.
// nonNegativeIntFieldWithPresence is an int field whose explicit 0 means
// something (off) and so must win over a non-zero default: intField's merge
// drops zeros, which would turn "0" back into the default.
func nonNegativeIntFieldWithPresence(key string, env []string, accessor func(*Config) *int, presence func(*Config) *bool) configInputField {
	return configInputField{yamlKey: key, envKeys: env,
		apply: func(cfg *Config, raw string) {
			*accessor(cfg) = parseNonNegativeInt(raw, *accessor(cfg))
			*presence(cfg) = true
		},
		merge: func(dst *Config, src Config) {
			if *presence(&src) {
				*accessor(dst) = *accessor(&src)
				*presence(dst) = true
			}
		},
	}
}

func boolFieldWithPresence(key string, env []string, accessor, presence func(*Config) *bool) configInputField {
	return configInputField{yamlKey: key, envKeys: env,
		apply: func(cfg *Config, raw string) { *accessor(cfg) = parseBool(raw, *accessor(cfg)); *presence(cfg) = true },
		merge: func(dst *Config, src Config) {
			if *presence(&src) {
				*accessor(dst) = *accessor(&src)
				*presence(dst) = true
			}
		},
	}
}

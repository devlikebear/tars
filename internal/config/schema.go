package config

import "github.com/devlikebear/tars/internal/memory"

// FieldMeta describes a single configuration field for UI rendering.
type FieldMeta struct {
	Key             string   `json:"key"`
	Path            string   `json:"path"`
	Section         string   `json:"section"`
	Type            string   `json:"type"` // "string", "int", "float", "bool", "json"
	Label           string   `json:"label"`
	Description     string   `json:"description"`
	Impact          []string `json:"impact,omitempty"`
	DefaultValue    any      `json:"default_value,omitempty"`
	RequiresRestart bool     `json:"requires_restart"`
	Sensitive       bool     `json:"sensitive,omitempty"`
	Options         []string `json:"options,omitempty"`
	// Tier is basic, advanced, file or remove; see schema_tier.go.
	Tier     string           `json:"tier"`
	ShowWhen []FieldCondition `json:"show_when,omitempty"`
}

func f(key, section, typ, label, desc string) FieldMeta {
	return FieldMeta{Key: key, Path: preferredYAMLPathForKey(key), Section: section, Type: typ, Label: label, Description: desc}
}

func fs(key, section, label, desc string, sensitive bool) FieldMeta {
	return FieldMeta{Key: key, Path: preferredYAMLPathForKey(key), Section: section, Type: "string", Label: label, Description: desc, Sensitive: sensitive}
}

func fsel(key, section, label, desc string, options []string) FieldMeta {
	return FieldMeta{Key: key, Path: preferredYAMLPathForKey(key), Section: section, Type: "select", Label: label, Description: desc, Options: options}
}

func fjson(key, section, label, desc string) FieldMeta {
	return FieldMeta{Key: key, Path: preferredYAMLPathForKey(key), Section: section, Type: "json", Label: label, Description: desc}
}

// Schema returns metadata for all configuration fields, grouped for UI display.
func Schema() []FieldMeta {
	return withConfigFieldTiers(withConfigFieldMeta(withConfigImpactHints([]FieldMeta{
		// ── Runtime ──────────────────────────────
		f("workspace_dir", "Runtime", "string", "Workspace Directory", "Directory for workspace data and sessions"),
		fsel("plan_clarify_mode", "Runtime", "Plan Clarify Mode", "How TARS handles ambiguous multi-step requests before drafting a plan: smart = LLM evaluates ambiguity itself; auto = always plan immediately; ask = always ask 1–3 clarifying questions first.", []string{"smart", "auto", "ask"}),
		f("session_default_id", "Runtime", "string", "Default Session ID", "Override the default session identifier"),
		f("session_auto_archive_days", "Runtime", "int", "Auto-archive Sessions (days)", "Archive a session not updated for this many days; 0 turns it off"),
		f("session_auto_delete_days", "Runtime", "int", "Auto-delete Archived Sessions (days)", "Delete a session archived and untouched for this many days, with everything kept beside it; 0 turns it off"),
		fsel("session_telegram_scope", "Runtime", "Telegram Session Scope", "Session scoping for Telegram messages", []string{"main", "per-user"}),
		f("style_directness_default", "Runtime", "int", "Style Directness Default", "Global default for the directness slider used in session style controls"),
		f("style_humor_default", "Runtime", "int", "Style Humor Default", "Global default for the humor slider used in session style controls"),
		f("style_caution_default", "Runtime", "int", "Style Caution Default", "Global default for the caution slider used in session style controls"),
		f("style_autonomy_default", "Runtime", "int", "Style Autonomy Default", "Global default for the autonomy slider used in session style controls"),
		fsel("log_level", "Runtime", "Log Level", "Logging verbosity", []string{"debug", "info", "warn", "error"}),
		f("log_file", "Runtime", "string", "Log File", "Path to log file (empty for stderr)"),
		f("log_rotate_max_size_mb", "Runtime", "int", "Log Rotate Max Size (MB)", "Max log file size before rotation"),
		f("log_rotate_max_days", "Runtime", "int", "Log Rotate Max Days", "Max days to retain rotated log files"),
		f("log_rotate_max_backups", "Runtime", "int", "Log Rotate Max Backups", "Max number of rotated log files to retain"),

		// ── API ──────────────────────────────────
		fsel("api_auth_mode", "API", "Auth Mode", "API authentication mode", []string{"off", "required", "external-required"}),
		fsel("dashboard_auth_mode", "API", "Dashboard Auth Mode", "Dashboard auth mode. 'off' disables dashboard auth while keeping /v1/* protected", []string{"inherit", "off"}),
		fs("api_auth_token", "API", "Auth Token (Legacy)", "Legacy single bearer token for API authentication", true),
		fs("api_user_token", "API", "User Token", "User-tier bearer token (read/chat/general operations)", true),
		fs("api_admin_token", "API", "Admin Token", "Admin-tier bearer token (control operations, agent runtime, config)", true),
		f("api_allow_insecure_local_auth", "API", "bool", "Allow Insecure Local Auth", "Allow loopback (127.0.0.1) requests without auth token"),
		f("api_max_inflight_chat", "API", "int", "Max Inflight Chat", "Maximum concurrent chat requests"),
		f("api_max_inflight_agent_runs", "API", "int", "Max Inflight Agent Runs", "Maximum concurrent agent run requests"),

		// ── Remote Access ────────────────────────
		f("remote_access_tailscale_serve_enabled", "Remote Access", "bool", "Tailscale Serve Enabled", "Expose the local console through a TARS-owned Tailscale Serve target"),
		f("remote_access_tailscale_serve_https_port", "Remote Access", "int", "Tailscale Serve HTTPS Port", "HTTPS port Tailscale Serve should publish inside the tailnet"),

		// ── LLM ──────────────────────────────────
		fjson("llm_providers", "LLM", "Providers", "Named provider pool keyed by alias. Each entry defines kind/auth/base_url/api_key at the provider level."),
		fjson("llm_engines", "LLM", "Engines", "More provider + model pairs a focus task can be moved to, besides the tiers. Each entry binds provider/model/reasoning settings and an optional label."),
		fjson("llm_tiers", "LLM", "Tiers", "Tier bindings keyed by heavy/standard/light (or custom tiers). Each entry binds provider/model/reasoning settings."),
		f("llm_default_tier", "LLM", "string", "Default Tier", "Tier used when a role has no explicit override in llm.role_defaults"),
		fjson("llm_role_defaults", "LLM", "Role Defaults", "Map of runtime role name to tier alias (for example chat_main -> standard)"),

		// ── Memory ───────────────────────────────
		f("memory_semantic_enabled", "Memory", "bool", "Semantic Memory", "Enable semantic memory with vector embeddings"),
		fsel("memory_embed_provider", "Memory", "Embed Provider", "Embedding provider", memory.SupportedEmbedProviders()),
		f("memory_embed_base_url", "Memory", "string", "Embed Base URL", "Base URL for embedding API"),
		fs("memory_embed_api_key", "Memory", "Embed API Key", "API key for the embedding provider", true),
		f("memory_embed_model", "Memory", "string", "Embed Model", "Embedding model identifier"),
		f("memory_embed_dimensions", "Memory", "int", "Embed Dimensions", "Vector dimensions for embeddings"),
		f("dev_memory_enabled", "Memory", "bool", "Development Memory", "Read your own Claude Code and Codex session logs for development memory: a nightly model call per session writes note candidates whose quote is checked against the session (off by default)"),
		f("dev_memory_sources_claude_code", "Memory", "bool", "Read Claude Code Logs", "Read Claude Code session logs for development memory"),
		f("dev_memory_sources_codex", "Memory", "bool", "Read Codex Logs", "Read Codex session logs for development memory"),
		f("dev_memory_sources_gemini", "Memory", "bool", "Read Gemini CLI Logs", "Read Gemini CLI chat files for development memory (off by default; sent only to a gemini or gemini-native tier)"),
		f("dev_memory_repos_json", "Memory", "string_list", "Development Memory Repositories", "Extra repositories (absolute paths) besides those a focus pipeline ran in"),
		f("dev_memory_backfill_days", "Memory", "int", "Development Memory Backfill (days)", "On the first read of a log, read only sessions this recent"),
		f("dev_memory_daily_calls", "Memory", "int", "Development Memory Daily Calls", "Most extraction calls a day; the rest waits for the next night"),
		f("dev_memory_confirm_sessions", "Memory", "int", "Development Memory Confirm Sessions", "How many distinct sessions must say the same thing before a memory is confirmed"),

		// ── Usage ────────────────────────────────
		f("usage_limit_daily_usd", "Usage", "float", "Daily Limit (USD)", "Maximum daily LLM spend in USD"),
		f("usage_limit_weekly_usd", "Usage", "float", "Weekly Limit (USD)", "Maximum weekly LLM spend in USD"),
		f("usage_limit_monthly_usd", "Usage", "float", "Monthly Limit (USD)", "Maximum monthly LLM spend in USD"),
		f("usage_daily_token_budget", "Usage", "int", "Daily Token Budget", "Daily input+output token budget for the console usage indicator; 0 disables the chip"),
		fsel("usage_limit_mode", "Usage", "Limit Mode", "Enforcement mode", []string{"soft", "hard"}),
		fjson("usage_price_overrides_json", "Usage", "Price Overrides", "Optional per-model usage price override map"),

		// ── Automation ───────────────────────────
		f("agent_max_iterations", "Automation", "int", "Max Iterations", "Runaway backstop: the most tool rounds one turn may take. Stuck turns stop earlier on repeated calls or a streak of tool errors"),
		f("cron_run_history_limit", "Automation", "int", "Cron History Limit", "Maximum run records kept per cron job"),
		// Pulse (system watchdog) schema entries
		f("pulse_enabled", "Automation", "bool", "Pulse Enabled", "Enable the pulse system watchdog"),
		f("pulse_interval", "Automation", "string", "Pulse Interval", "Pulse tick interval (e.g. 1m, 5m)"),
		f("pulse_timeout", "Automation", "string", "Pulse Timeout", "Per-tick LLM call timeout"),
		f("pulse_active_hours", "Automation", "string", "Pulse Active Hours", "Pulse active hours window (HH:MM-HH:MM)"),
		f("pulse_timezone", "Automation", "string", "Pulse Timezone", "Timezone for pulse active hours"),
		fsel("pulse_min_severity", "Automation", "Pulse Min Severity", "Minimum severity for notifications", []string{"info", "warn", "error", "critical"}),
		fsel("pulse_decider", "Automation", "Pulse Decider", "How a tick with signals is classified: rules (no model) or llm", []string{"rules", "llm"}),
		f("focus_max_running", "Automation", "int", "Focus Tasks At Once", "How many queued focus tasks run at once, 1 to 4 (empty: 2)"),
		f("focus_max_verifying", "Automation", "int", "Focus Verifications At Once", "How many focus verifications run at once on this computer, 1 to 4 (empty: 1)"),
		f("focus_engine_dev", "Automation", "string", "Focus Engine (development)", "Engine ref a new focus task runs on (empty: Auto, the tiers)"),
		f("focus_engine_chat", "Automation", "string", "Focus Engine (chat)", "Engine ref a new focus chat runs on (empty: Auto, the tiers)"),
		f("focus_limit_handoff_enabled", "Automation", "bool", "Focus Limit Handoff", "Hand an Auto focus task to another allowed subscription once when its own hits a usage limit (off: wait for the reset)"),
		f("focus_limit_handoff_order_json", "Automation", "string_list", "Focus Limit Handoff Order", "Engine refs a limit handoff tries, in order (empty: the registered order)"),
		f("focus_main_enabled", "Automation", "bool", "Focus Board Input", "Show one input line above the focus board: status questions, plain questions and task drafts (off by default)"),
		f("focus_second_engine", "Automation", "string", "Focus Second Engine", "Tier a focus task switches to once after repeated failures on one step (empty: Codex when installed, else a fresh conversation; off: never)"),
		f("focus_critical_extra_commands_json", "Automation", "string_list", "Focus Irreversible Commands", "Extra command patterns a focus pipeline in goal mode stops to ask about"),
		f("pulse_allowed_autofixes_json", "Automation", "string_list", "Pulse Autofix Allowlist", "Autofixes the decider may invoke"),
		f("pulse_notify_telegram", "Automation", "bool", "Pulse Notify Telegram", "Forward pulse notifications to telegram"),
		f("pulse_notify_session_events", "Automation", "bool", "Pulse Notify Session Events", "Forward pulse notifications to the session event stream"),
		f("pulse_cron_failure_threshold", "Automation", "int", "Pulse Cron Failure Threshold", "Consecutive cron failures before pulse reacts"),
		f("pulse_stuck_run_minutes", "Automation", "int", "Pulse Stuck Run Minutes", "Minutes a agent runtime run may be running before pulse flags it"),
		f("pulse_disk_warn_percent", "Automation", "float", "Pulse Disk Warn %", "Disk usage percent that triggers a warn signal"),
		f("pulse_disk_critical_percent", "Automation", "float", "Pulse Disk Critical %", "Disk usage percent that triggers a critical signal"),
		f("pulse_delivery_failure_threshold", "Automation", "int", "Pulse Delivery Failure Threshold", "Telegram delivery failures in window before pulse reacts"),
		f("pulse_delivery_failure_window", "Automation", "string", "Pulse Delivery Failure Window", "Rolling window for counting delivery failures (e.g. 10m)"),
		f("pulse_reflection_failure_threshold", "Automation", "int", "Pulse Reflection Failure Threshold", "Consecutive nightly reflection failures before pulse reacts"),
		f("reflection_enabled", "Automation", "bool", "Reflection Enabled", "Enable the nightly reflection batch runner"),
		f("reflection_sleep_window", "Automation", "string", "Reflection Sleep Window", "HH:MM-HH:MM window during which reflection is allowed to run"),
		f("reflection_timezone", "Automation", "string", "Reflection Timezone", "Timezone for reflection sleep-window evaluation"),
		f("reflection_tick_interval", "Automation", "string", "Reflection Tick Interval", "How often reflection checks whether to run (e.g. 5m)"),
		f("reflection_empty_session_age", "Automation", "string", "Empty Session Age", "Minimum age a zero-message session must reach before removal (e.g. 24h)"),
		f("reflection_memory_lookback_hours", "Automation", "int", "Memory Lookback Hours", "How far back reflection reads session history for experience extraction"),
		f("reflection_max_turns_per_session", "Automation", "int", "Max Turns Per Session", "Cap on turns reflection processes per session per run"),
		f("notify_command", "Automation", "string", "Notify Command", "Shell command executed for notifications"),
		f("notify_when_no_clients", "Automation", "bool", "Notify When No Clients", "Send notifications even when no SSE clients connected"),

		// ── Compaction ───────────────────────────
		f("compaction_trigger_tokens", "Compaction", "int", "Trigger Tokens", "Estimated transcript tokens that trigger auto-compaction"),
		f("compaction_keep_recent_tokens", "Compaction", "int", "Keep Recent Tokens", "Minimum recent transcript tokens to preserve during compaction"),
		f("compaction_keep_recent_fraction", "Compaction", "float", "Keep Recent Fraction", "Fraction of recent transcript tokens preserved during compaction"),
		fsel("compaction_llm_mode", "Compaction", "LLM Mode", "Whether compaction may call the LLM or stay deterministic", []string{"auto", "deterministic"}),
		f("compaction_llm_timeout_seconds", "Compaction", "int", "LLM Timeout (sec)", "Timeout for LLM-assisted compaction before deterministic fallback"),

		// ── Tools ────────────────────────────────
		f("tools_web_search_enabled", "Tools", "bool", "Web Search", "Enable web search tool"),
		f("tools_web_fetch_enabled", "Tools", "bool", "Web Fetch", "Enable web fetch tool"),
		f("tools_default_set", "Tools", "string", "Default Tool Set", "Default tool policy/profile for chat sessions"),
		f("tools_allow_high_risk_user", "Tools", "bool", "Allow High-Risk Tools", "Allow user-level access to high-risk tools"),
		fs("tools_web_search_api_key", "Tools", "Search API Key", "API key for web search provider", true),
		fsel("tools_web_search_provider", "Tools", "Search Provider", "Web search backend", []string{"brave", "perplexity", "rustxng", "aside"}),
		fs("tools_web_search_perplexity_api_key", "Tools", "Perplexity API Key", "API key when the web search provider is perplexity", true),
		f("tools_web_search_perplexity_model", "Tools", "string", "Perplexity Model", "Model name used for Perplexity-backed search"),
		f("tools_web_search_perplexity_base_url", "Tools", "string", "Perplexity Base URL", "Override URL for the Perplexity chat completions API"),
		f("tools_web_search_rustxng_base_url", "Tools", "string", "RustXNG Base URL", "Address of a self-hosted RustXNG server"),
		fsel("tools_web_search_aside_engine", "Tools", "Aside Search Engine", "Search engine the aside provider reads in your own signed-in browser", []string{"google", "naver", "duckduckgo"}),
		f("tools_aside_path", "Tools", "string", "Aside CLI Path", "Path to the aside CLI (empty: ASIDE_CLI_PATH, then PATH, then ~/.local/bin). Used by the aside search provider and focus @Browser checks"),
		f("tools_web_search_cache_ttl_seconds", "Tools", "int", "Search Cache TTL", "Cache duration for search results in seconds"),
		f("tools_exec_max_timeout_ms", "Tools", "int", "Exec Max Timeout (ms)", "Upper bound on per-call exec tool timeout (ms). Long-running commands like builds and CI waits use this cap."),
		f("tools_exec_sandbox_enabled", "Tools", "bool", "Exec Sandbox", "Run exec tool commands inside an OS sandbox (Seatbelt on macOS, bubblewrap on Linux): writes only to the session folders, temp dirs, git dirs and build caches; credential folders unreadable. When the host has no sandbox, commands are refused, not run unsandboxed"),
		f("tools_exec_sandbox_network", "Tools", "bool", "Exec Sandbox Network", "Allow sandboxed exec commands to use the network. Off blocks everything but localhost"),
		f("tools_exec_sandbox_writable_paths_json", "Tools", "string_list", "Exec Sandbox Writable Paths", "Extra paths sandboxed exec commands may write (~/ is the home dir)"),
		f("tools_exec_sandbox_read_only_paths_json", "Tools", "string_list", "Exec Sandbox Read-only Paths", "Paths that stay unwritable even inside a writable folder"),
		f("tools_exec_sandbox_deny_read_paths_json", "Tools", "string_list", "Exec Sandbox Hidden Paths", "Extra paths sandboxed exec commands can neither read nor write, on top of the default credential folders"),
		f("tools_process_max_timeout_ms", "Tools", "int", "Process Max Timeout (ms)", "Upper bound on per-call timeout for background commands (exec background:true) and the process tool's wait action."),
		f("tools_web_fetch_allow_private_hosts", "Tools", "bool", "Allow Private Hosts", "Allow fetching from private/internal hosts"),
		f("tools_web_fetch_private_host_allowlist_json", "Tools", "string_list", "Private Host Allowlist", "Explicit private hosts allowed for web fetch requests"),
		f("tools_apply_patch_enabled", "Tools", "bool", "Apply Patch", "Enable apply-patch tool"),
		f("tools_message_enabled", "Tools", "bool", "Message Tool", "Enable message/notification tool"),
		f("tools_agentruntime_enabled", "Tools", "bool", "Agent Runtime Tool", "Enable agent runtime dispatch tool"),
		f("tools_computer_use_backend", "Tools", "string", "Computer Use Backend", "Decision backend: llm (configured light tier by default) or jev (jev.base_url)"),
		f("tools_computer_use_enabled", "Tools", "bool", "Computer Use", "Enable the computer_use tool: drives a desktop app through its accessibility tree. Screen text is sent to the configured LLM provider by default, or jev.base_url with backend: jev"),
		f("tools_computer_use_cua_driver_path", "Tools", "string", "cua-driver Path", "Path to the cua-driver binary; empty uses CUA_DRIVER_PATH, then PATH"),
		f("tools_computer_use_driver", "Tools", "string", "Computer Use Driver", "GUI automation binary: cua-driver (default) or agent-desktop"),
		f("tools_computer_use_agent_desktop_path", "Tools", "string", "agent-desktop Path", "Path to the native agent-desktop binary; empty uses AGENT_DESKTOP_PATH, then PATH"),
		f("tools_computer_use_max_steps", "Tools", "int", "Computer Use Max Steps", "Default step budget of one computer_use call (hard cap 50)"),
		f("tools_computer_use_step_timeout_seconds", "Tools", "int", "Computer Use Step Timeout (sec)", "Timeout of each driver call"),
		f("tools_computer_use_total_timeout_seconds", "Tools", "int", "Computer Use Total Timeout (sec)", "Wall-clock budget of one computer_use call"),
		f("tools_computer_use_expose_values", "Tools", "bool", "Computer Use Sends Values", "Send element values (field contents) with the screen text; secure fields are never sent"),

		// ── MCP ──────────────────────────────────
		f("mcp_command_allowlist_json", "MCP", "string_list", "Command Allowlist", "Commands that bundled or installed MCP servers may execute"),
		fjson("mcp_servers_json", "MCP", "Servers", "Optional MCP server catalog entries configured directly in YAML"),

		// ── Agent Runtime ───────────────────────
		f("agentruntime_enabled", "Agent Runtime", "bool", "Enabled", "Enable agent runtime for multi-agent orchestration"),
		f("agentruntime_default_agent", "Agent Runtime", "string", "Default Agent", "Default agent name for dispatched tasks"),
		fjson("agentruntime_agents_json", "Agent Runtime", "Agent Catalog", "Agent runtime agent catalog configured directly in YAML"),
		fjson("agentruntime_task_override", "Agent Runtime", "Task Override", "Optional provider/model allowlist for agent runtime task overrides"),
		f("agentruntime_agents_watch", "Agent Runtime", "bool", "Watch Agent Files", "Auto-reload agents when definition files change"),
		f("agentruntime_agents_watch_debounce_ms", "Agent Runtime", "int", "Watch Debounce (ms)", "Debounce window for agent runtime agent catalog reloads"),
		f("agentruntime_persistence_enabled", "Agent Runtime", "bool", "Persistence", "Enable agent runtime state persistence"),
		f("agentruntime_persistence_dir", "Agent Runtime", "string", "Persistence Dir", "Directory used for persisted agent runtime state"),
		f("agentruntime_runs_persistence_enabled", "Agent Runtime", "bool", "Runs Persistence", "Persist agent run records"),
		f("agentruntime_channels_persistence_enabled", "Agent Runtime", "bool", "Channels Persistence", "Persist channel message history"),
		f("agentruntime_runs_max_records", "Agent Runtime", "int", "Max Run Records", "Maximum stored run records"),
		f("agentruntime_channels_max_messages_per_channel", "Agent Runtime", "int", "Max Messages/Channel", "Maximum messages retained per channel"),
		f("agentruntime_subagents_max_threads", "Agent Runtime", "int", "Max Subagent Threads", "Maximum concurrent subagent threads"),
		f("agentruntime_subagents_max_depth", "Agent Runtime", "int", "Max Subagent Depth", "Maximum subagent nesting depth"),
		f("agentruntime_consensus_enabled", "Agent Runtime", "bool", "Consensus Enabled", "Advanced opt-in: expose mode=consensus in subagents_run and allow consensus executions"),
		f("agentruntime_consensus_max_fanout", "Agent Runtime", "int", "Consensus Max Fanout", "Advanced opt-in maximum variants launched for a single consensus task"),
		f("agentruntime_consensus_budget_tokens", "Agent Runtime", "int", "Consensus Token Budget", "Advanced opt-in hard token ceiling for one consensus execution"),
		f("agentruntime_consensus_budget_usd", "Agent Runtime", "float", "Consensus Budget (USD)", "Advanced opt-in cost ceiling for one consensus execution"),
		f("agentruntime_consensus_timeout_seconds", "Agent Runtime", "int", "Consensus Timeout Seconds", "Advanced opt-in maximum wall time for a single consensus execution"),
		f("agentruntime_consensus_allowed_aliases_json", "Agent Runtime", "string_list", "Consensus Allowed Aliases", "Advanced opt-in provider alias allowlist for consensus variants"),
		f("agentruntime_consensus_concurrent_runs", "Agent Runtime", "int", "Consensus Concurrent Runs", "Advanced opt-in maximum number of consensus runs allowed at once"),
		f("agentruntime_restore_on_startup", "Agent Runtime", "bool", "Restore on Startup", "Restore persisted runs when server starts"),
		f("agentruntime_report_summary_enabled", "Agent Runtime", "bool", "Report Summary Enabled", "Emit summarized run reports for agent runtime tasks"),
		f("agentruntime_archive_enabled", "Agent Runtime", "bool", "Archive Enabled", "Enable run archival to disk"),
		f("agentruntime_archive_dir", "Agent Runtime", "string", "Archive Dir", "Directory for archived run files"),
		f("agentruntime_archive_retention_days", "Agent Runtime", "int", "Archive Retention (days)", "Days to retain archived runs"),
		f("agentruntime_archive_max_file_bytes", "Agent Runtime", "int", "Archive Max File Bytes", "Maximum archive file size before rollover"),

		// ── Work Ledger ──────────────────────────
		f("work_ledger_enabled", "Work Ledger", "bool", "Enabled", "Enable the additive durable Work Ledger and its read-only projections"),
		f("work_scheduler_enabled", "Work Scheduler", "bool", "Enabled", "Run durable Work Ledger steps independently of chat requests"),
		f("work_scheduler_max_workers", "Work Scheduler", "int", "Max Workers", "Maximum concurrent durable step executions"),
		f("work_scheduler_lease_seconds", "Work Scheduler", "int", "Lease Seconds", "Claim lease duration before an unresponsive worker can be reclaimed"),
		f("work_scheduler_heartbeat_seconds", "Work Scheduler", "int", "Heartbeat Seconds", "Interval used to renew active step leases"),
		f("work_scheduler_poll_milliseconds", "Work Scheduler", "int", "Poll Milliseconds", "Interval used to promote and claim ready steps"),

		// ── Channels ─────────────────────────────
		f("channels_local_enabled", "Channels", "bool", "Local Channel", "Enable local channel for CLI dispatch"),
		f("channels_webhook_enabled", "Channels", "bool", "Webhook Channel", "Enable inbound webhook channel"),
		f("channels_telegram_enabled", "Channels", "bool", "Telegram Channel", "Enable Telegram bot channel"),
		fsel("channels_telegram_dm_policy", "Channels", "Telegram DM Policy", "DM access policy", []string{"open", "pairing", "deny"}),
		f("channels_telegram_polling_enabled", "Channels", "bool", "Telegram Polling", "Enable Telegram long-polling for updates"),
		fs("telegram_bot_token", "Channels", "Telegram Bot Token", "Bot token from @BotFather", true),

		// ── Console ──────────────────────────────
		fsel("console_default_mode", "Console", "Default Mode", "Console mode /console opens in: easy (say what to make), focus (development pipeline) or advanced (workbench); empty means advanced", []string{ConsoleModeAdvanced, ConsoleModeFocus, ConsoleModeEasy}),
		f("console_expert_mode", "Console", "bool", "Show all screens", "Make the workbench, vibe mode and the system screens reachable; off, the console shows focus mode only"),

		// ── Companion ────────────────────────────
		f("companion_enabled", "Companion", "bool", "Enabled", "Show the floating TARS companion in the Console"),

		// ── Embodiment ───────────────────────────
		f("embodiment_enabled", "Embodiment", "bool", "Enabled", "Enable the dormant embodiment subsystem"),
		fjson("embodiment_providers_json", "Embodiment", "Providers", "Body provider descriptors and declared capabilities"),
		// ── Initiative ───────────────────────────
		f("initiative_enabled", "Initiative", "bool", "Enabled", "Let TARS decide when to speak first (shadow mode records decisions only)"),
		fsel("initiative_mode", "Initiative", "Mode", "shadow records decisions without speaking; live composes and delivers greet/check_in through the console", []string{"shadow", "live"}),
		fsel("initiative_backend", "Initiative", "Text-Signal Backend", "llm asks the configured initiative role (light tier by default); jev asks jev.base_url", []string{"llm", "jev"}),
		f("initiative_tick", "Initiative", "string", "Tick", "How often to evaluate (e.g. 1m)"),
		f("initiative_quiet_hours", "Initiative", "string", "Quiet Hours", "HH:MM-HH:MM window with no initiatives"),
		f("initiative_timezone", "Initiative", "string", "Timezone", "IANA timezone for quiet hours (empty = server local)"),
		f("initiative_daily_cap", "Initiative", "int", "Daily Cap", "Maximum spoken initiatives per day"),
		f("initiative_cooldown", "Initiative", "string", "Cooldown", "Minimum gap between spoken initiatives"),
		f("initiative_body_provider", "Initiative", "string", "Body Provider", "Embodiment provider for silent expressions"),
		f("initiative_daily_text_calls", "Initiative", "int", "Daily Text-Signal Calls", "Maximum text-signal backend calls (llm or jev) per local day"),
		f("initiative_daily_speak_calls", "Initiative", "int", "Daily Speak Calls", "Maximum live-mode speak-composer LLM calls per local day"),
		f("initiative_reply_window", "Initiative", "string", "Reply Window", "How long after a delivered speak a reply still counts (e.g. 30m)"),
		f("initiative_telegram", "Initiative", "bool", "Deliver Over Telegram", "When the console is not connected, deliver a live-mode speak to Telegram's default paired chat instead — a real message goes to the user's phone"),
		f("initiative_remind", "Initiative", "bool", "Deliver Reminders", "Live mode: say cron reminders as a natural message instead of cron's [REMINDER] note; cron delivers any it cannot say within 10 minutes"),
		f("initiative_confirm_memory", "Initiative", "bool", "Ask About Memory", "Ask once a day whether to remember a pending reflection candidate, answered with buttons in the console"),
		f("initiative_share_result", "Initiative", "bool", "Report Background Results", "Live mode: tell you when an agent run nobody waited for, or a cron job that left no session note, finishes or fails"),
		f("initiative_follow_up", "Initiative", "bool", "Suggest Unfinished Work", "On the first arrival of the day, suggest picking up a session goal or focus pipeline left unfinished on an earlier day, in place of the greeting"),
		f("initiative_arrival_brief", "Initiative", "bool", "Arrival Brief", "Live mode: add up to three lines on what changed while you were away (a pipeline waiting at a gate, a failed cron job, a finished pipeline) to the arrival greeting in CASE's bubble"),
		f("initiative_check_in_buttons", "Initiative", "bool", "Check-in Buttons", "Live mode: answer a check-in in CASE's bubble with I'm fine, Again in 20 minutes or Quiet for today"),
		f("initiative_morning_brief", "Initiative", "bool", "Morning Brief", "Live mode: add the rest of today's cron runs, yesterday's activity in counts and the work still open to the first greeting of the day in CASE's bubble"),
		f("initiative_evening_recap", "Initiative", "bool", "Evening Recap", "Once a day, in the evening window, say what finished, what failed and what is still open today"),
		f("initiative_evening_recap_window", "Initiative", "string", "Evening Recap Window", "HH:MM-HH:MM window for the evening recap; empty means the hour before quiet hours start"),
		f("initiative_threshold_quiet_requested", "Initiative", "float", "Quiet Requested Threshold", "System One probability that counts as a quiet request"),
		f("initiative_threshold_user_strained", "Initiative", "float", "User Strained Threshold", "System One probability that counts as strain"),
		f("initiative_threshold_special_day", "Initiative", "float", "Special Day Threshold", "System One probability that counts as a special day"),
		f("jev_base_url", "Initiative", "string", "System One URL", "Base URL of a /v1/systemone server; user text is sent only to a loopback host"),
		fs("jev_api_key", "Initiative", "System One API Key", "Bearer token for a hosted System One", true),
		f("jev_model", "Initiative", "string", "System One Model", "Model name sent with each request"),
		f("jev_timeout_seconds", "Initiative", "int", "System One Timeout", "Per-request timeout in seconds"),

		// ── Extensions ───────────────────────────
		f("skills_enabled", "Extensions", "bool", "Skills Enabled", "Load and serve skill definitions"),
		f("skills_watch", "Extensions", "bool", "Watch Skills", "Auto-reload skills when files change"),
		f("skills_watch_debounce_ms", "Extensions", "int", "Skills Watch Debounce (ms)", "Debounce window for skill reload events"),
		f("skills_extra_dirs_json", "Extensions", "string_list", "Skills Extra Dirs", "Additional directories searched for user skill definitions"),
		f("skills_bundled_dir", "Extensions", "string", "Skills Directory", "Directory for bundled skill files"),
		f("plugins_enabled", "Extensions", "bool", "Plugins Enabled", "Load and serve plugin definitions"),
		f("plugins_watch", "Extensions", "bool", "Watch Plugins", "Auto-reload plugins when files change"),
		f("plugins_watch_debounce_ms", "Extensions", "int", "Plugins Watch Debounce (ms)", "Debounce window for plugin reload events"),
		f("plugins_extra_dirs_json", "Extensions", "string_list", "Plugins Extra Dirs", "Additional directories searched for user plugin definitions"),
		f("plugins_bundled_dir", "Extensions", "string", "Plugins Directory", "Directory for bundled plugin files"),
		f("plugins_allow_mcp_servers", "Extensions", "bool", "Allow MCP in Plugins", "Allow plugins to register MCP servers"),
	})))
}

// ConfigToMap converts a Config to a flat map keyed by YAML keys.
//
// Values are read from cfg itself. They used to be read after merging each
// field into an empty Config, but a presence field's merge copies only an
// explicitly set value, so defaults such as session_auto_archive_days (7)
// and tools_computer_use_enabled (true) came out as 0/false (#1237).
func ConfigToMap(cfg Config) map[string]any {
	m := map[string]any{}
	for _, field := range configInputFields {
		if field.yamlKey == "" {
			continue
		}
		m[field.yamlKey] = extractValue(field.yamlKey, cfg)
	}
	return m
}

func extractValue(yamlKey string, cfg Config) any {
	switch yamlKey {
	// Runtime
	case "workspace_dir":
		return cfg.WorkspaceDir
	case "plan_clarify_mode":
		return cfg.PlanClarifyMode
	case "session_default_id":
		return cfg.SessionDefaultID
	case "session_auto_archive_days":
		return cfg.SessionAutoArchiveDays
	case "session_auto_delete_days":
		return cfg.SessionAutoDeleteDays
	case "session_telegram_scope":
		return cfg.SessionTelegramScope
	case "style_directness_default":
		return cfg.StyleDirectnessDefault
	case "style_humor_default":
		return cfg.StyleHumorDefault
	case "style_caution_default":
		return cfg.StyleCautionDefault
	case "style_autonomy_default":
		return cfg.StyleAutonomyDefault
	case "log_level":
		return cfg.LogLevel
	case "log_file":
		return cfg.LogFile
	case "log_rotate_max_size_mb":
		return cfg.LogRotateMaxSizeMB
	case "log_rotate_max_days":
		return cfg.LogRotateMaxDays
	case "log_rotate_max_backups":
		return cfg.LogRotateMaxBackups
	// API
	case "api_auth_mode":
		return cfg.APIAuthMode
	case "dashboard_auth_mode":
		return cfg.DashboardAuthMode
	case "api_auth_token":
		return cfg.APIAuthToken
	case "api_user_token":
		return cfg.APIUserToken
	case "api_admin_token":
		return cfg.APIAdminToken
	case "api_allow_insecure_local_auth":
		return cfg.APIAllowInsecureLocalAuth
	case "api_max_inflight_chat":
		return cfg.APIMaxInflightChat
	case "api_max_inflight_agent_runs":
		return cfg.APIMaxInflightAgentRuns
	// Remote Access
	case "remote_access_tailscale_serve_enabled":
		return cfg.RemoteAccessTailscaleServeEnabled
	case "remote_access_tailscale_serve_https_port":
		return cfg.RemoteAccessTailscaleServeHTTPSPort
	// LLM
	case "llm_providers":
		return sparseProvidersMap(cfg.LLMProviders)
	case "llm_tiers":
		return cloneLLMTiers(cfg.LLMTiers)
	case "llm_default_tier":
		return cfg.LLMDefaultTier
	case "llm_role_defaults":
		return cloneStringMap(cfg.LLMRoleDefaults)
	case "llm_engines":
		return cloneLLMEngines(cfg.LLMEngines)
	// Memory
	case "memory_semantic_enabled":
		return cfg.MemorySemanticEnabled
	case "memory_embed_provider":
		return cfg.MemoryEmbedProvider
	case "memory_embed_base_url":
		return cfg.MemoryEmbedBaseURL
	case "memory_embed_api_key":
		return cfg.MemoryEmbedAPIKey
	case "memory_embed_model":
		return cfg.MemoryEmbedModel
	case "memory_embed_dimensions":
		return cfg.MemoryEmbedDimensions
	case "dev_memory_enabled":
		return cfg.DevMemoryEnabled
	case "dev_memory_sources_claude_code":
		return cfg.DevMemoryClaudeCode
	case "dev_memory_sources_codex":
		return cfg.DevMemoryCodex
	case "dev_memory_sources_gemini":
		return cfg.DevMemoryGemini
	case "dev_memory_repos_json":
		return cfg.DevMemoryRepos
	case "dev_memory_backfill_days":
		return cfg.DevMemoryBackfillDays
	case "dev_memory_daily_calls":
		return cfg.DevMemoryDailyCalls
	case "dev_memory_confirm_sessions":
		return cfg.DevMemoryConfirmSessions
	// Usage
	case "usage_limit_daily_usd":
		return cfg.UsageLimitDailyUSD
	case "usage_limit_weekly_usd":
		return cfg.UsageLimitWeeklyUSD
	case "usage_limit_monthly_usd":
		return cfg.UsageLimitMonthlyUSD
	case "usage_daily_token_budget":
		return cfg.UsageDailyTokenBudget
	case "usage_limit_mode":
		return cfg.UsageLimitMode
	case "usage_price_overrides_json":
		return cloneUsagePriceOverrides(cfg.UsagePriceOverrides)
	// Automation
	case "agent_max_iterations":
		return cfg.AgentMaxIterations
	case "cron_run_history_limit":
		return cfg.CronRunHistoryLimit
	case "pulse_enabled":
		return cfg.PulseEnabled
	case "pulse_interval":
		return cfg.PulseInterval
	case "pulse_timeout":
		return cfg.PulseTimeout
	case "pulse_active_hours":
		return cfg.PulseActiveHours
	case "pulse_timezone":
		return cfg.PulseTimezone
	case "pulse_min_severity":
		return cfg.PulseMinSeverity
	case "pulse_decider":
		return cfg.PulseDecider
	case "focus_max_running":
		return cfg.FocusMaxRunning
	case "focus_max_verifying":
		return cfg.FocusMaxVerifying
	case "focus_main_enabled":
		return cfg.FocusMainEnabled
	case "focus_second_engine":
		return cfg.FocusSecondEngine
	case "focus_engine_dev":
		return cfg.FocusEngineDev
	case "focus_engine_chat":
		return cfg.FocusEngineChat
	case "focus_limit_handoff_enabled":
		return cfg.FocusLimitHandoff
	case "focus_limit_handoff_order_json":
		return cfg.FocusLimitHandoffOrder
	case "focus_critical_extra_commands_json":
		return cfg.FocusCriticalExtraCommands
	case "pulse_allowed_autofixes_json":
		return cfg.PulseAllowedAutofixes
	case "pulse_notify_telegram":
		return cfg.PulseNotifyTelegram
	case "pulse_notify_session_events":
		return cfg.PulseNotifySessionEvents
	case "pulse_cron_failure_threshold":
		return cfg.PulseCronFailureThreshold
	case "pulse_stuck_run_minutes":
		return cfg.PulseStuckRunMinutes
	case "pulse_disk_warn_percent":
		return cfg.PulseDiskWarnPercent
	case "pulse_disk_critical_percent":
		return cfg.PulseDiskCriticalPercent
	case "pulse_delivery_failure_threshold":
		return cfg.PulseDeliveryFailureThreshold
	case "pulse_delivery_failure_window":
		return cfg.PulseDeliveryFailureWindow
	case "pulse_reflection_failure_threshold":
		return cfg.PulseReflectionFailureThreshold
	case "reflection_enabled":
		return cfg.ReflectionEnabled
	case "reflection_sleep_window":
		return cfg.ReflectionSleepWindow
	case "reflection_timezone":
		return cfg.ReflectionTimezone
	case "reflection_tick_interval":
		return cfg.ReflectionTickInterval
	case "reflection_empty_session_age":
		return cfg.ReflectionEmptySessionAge
	case "reflection_memory_lookback_hours":
		return cfg.ReflectionMemoryLookbackHours
	case "reflection_max_turns_per_session":
		return cfg.ReflectionMaxTurnsPerSession
	case "notify_command":
		return cfg.NotifyCommand
	case "notify_when_no_clients":
		return cfg.NotifyWhenNoClients
	// Compaction
	case "compaction_trigger_tokens":
		return cfg.CompactionTriggerTokens
	case "compaction_keep_recent_tokens":
		return cfg.CompactionKeepRecentTokens
	case "compaction_keep_recent_fraction":
		return cfg.CompactionKeepRecentFraction
	case "compaction_llm_mode":
		return cfg.CompactionLLMMode
	case "compaction_llm_timeout_seconds":
		return cfg.CompactionLLMTimeoutSeconds
	// Tools
	case "tools_web_search_enabled":
		return cfg.ToolsWebSearchEnabled
	case "tools_web_fetch_enabled":
		return cfg.ToolsWebFetchEnabled
	case "tools_default_set":
		return cfg.ToolsDefaultSet
	case "tools_allow_high_risk_user":
		return cfg.ToolsAllowHighRiskUser
	case "tools_web_search_api_key":
		return cfg.ToolsWebSearchAPIKey
	case "tools_web_search_provider":
		return cfg.ToolsWebSearchProvider
	case "tools_web_search_perplexity_api_key":
		return cfg.ToolsWebSearchPerplexityAPIKey
	case "tools_web_search_perplexity_model":
		return cfg.ToolsWebSearchPerplexityModel
	case "tools_web_search_perplexity_base_url":
		return cfg.ToolsWebSearchPerplexityBaseURL
	case "tools_web_search_rustxng_base_url":
		return cfg.ToolsWebSearchRustXNGBaseURL
	case "tools_web_search_aside_engine":
		return cfg.ToolsWebSearchAsideEngine
	case "tools_aside_path":
		return cfg.ToolsAsidePath
	case "tools_web_search_cache_ttl_seconds":
		return cfg.ToolsWebSearchCacheTTLSeconds
	case "tools_exec_max_timeout_ms":
		return cfg.ToolsExecMaxTimeoutMS
	case "tools_exec_sandbox_enabled":
		return cfg.ToolsExecSandboxEnabled
	case "tools_exec_sandbox_network":
		return cfg.ToolsExecSandboxNetwork
	case "tools_exec_sandbox_writable_paths_json":
		return cfg.ToolsExecSandboxWritablePaths
	case "tools_exec_sandbox_read_only_paths_json":
		return cfg.ToolsExecSandboxReadOnlyPaths
	case "tools_exec_sandbox_deny_read_paths_json":
		return cfg.ToolsExecSandboxDenyReadPaths
	case "tools_process_max_timeout_ms":
		return cfg.ToolsProcessMaxTimeoutMS
	case "tools_web_fetch_private_host_allowlist_json":
		return append([]string(nil), cfg.ToolsWebFetchPrivateHostAllowlist...)
	case "tools_web_fetch_allow_private_hosts":
		return cfg.ToolsWebFetchAllowPrivateHosts
	case "tools_apply_patch_enabled":
		return cfg.ToolsApplyPatchEnabled
	case "tools_computer_use_backend":
		return cfg.ToolsComputerUseBackend
	case "tools_computer_use_enabled":
		return cfg.ToolsComputerUseEnabled
	case "tools_computer_use_cua_driver_path":
		return cfg.ToolsComputerUseCuaDriverPath
	case "tools_computer_use_driver":
		return cfg.ToolsComputerUseDriver
	case "tools_computer_use_agent_desktop_path":
		return cfg.ToolsComputerUseAgentDesktopPath
	case "tools_computer_use_max_steps":
		return cfg.ToolsComputerUseMaxSteps
	case "tools_computer_use_step_timeout_seconds":
		return cfg.ToolsComputerUseStepTimeoutSeconds
	case "tools_computer_use_total_timeout_seconds":
		return cfg.ToolsComputerUseTotalTimeoutSeconds
	case "tools_computer_use_expose_values":
		return cfg.ToolsComputerUseExposeValues
	case "tools_message_enabled":
		return cfg.ToolsMessageEnabled
	case "tools_agentruntime_enabled":
		return cfg.ToolsAgentRuntimeEnabled
	// MCP
	case "mcp_command_allowlist_json":
		return append([]string(nil), cfg.MCPCommandAllowlist...)
	case "mcp_servers_json":
		return append([]MCPServer(nil), cfg.MCPServers...)
	// AgentRuntime
	case "agentruntime_enabled":
		return cfg.AgentRuntimeEnabled
	case "agentruntime_default_agent":
		return cfg.AgentRuntimeDefaultAgent
	case "agentruntime_agents_json":
		return append([]AgentRuntimeAgent(nil), cfg.AgentRuntimeAgents...)
	case "agentruntime_task_override":
		return AgentRuntimeTaskOverrideConfig{
			Enabled:        cfg.AgentRuntimeTaskOverride.Enabled,
			AllowedAliases: append([]string(nil), cfg.AgentRuntimeTaskOverride.AllowedAliases...),
			AllowedModels:  append([]string(nil), cfg.AgentRuntimeTaskOverride.AllowedModels...),
		}
	case "agentruntime_agents_watch":
		return cfg.AgentRuntimeAgentsWatch
	case "agentruntime_agents_watch_debounce_ms":
		return cfg.AgentRuntimeAgentsWatchDebounceMS
	case "agentruntime_persistence_enabled":
		return cfg.AgentRuntimePersistenceEnabled
	case "agentruntime_persistence_dir":
		return cfg.AgentRuntimePersistenceDir
	case "agentruntime_runs_persistence_enabled":
		return cfg.AgentRuntimeRunsPersistenceEnabled
	case "agentruntime_channels_persistence_enabled":
		return cfg.AgentRuntimeChannelsPersistenceEnabled
	case "agentruntime_runs_max_records":
		return cfg.AgentRuntimeRunsMaxRecords
	case "agentruntime_channels_max_messages_per_channel":
		return cfg.AgentRuntimeChannelsMaxMessagesPerChannel
	case "agentruntime_subagents_max_threads":
		return cfg.AgentRuntimeSubagentsMaxThreads
	case "agentruntime_subagents_max_depth":
		return cfg.AgentRuntimeSubagentsMaxDepth
	case "agentruntime_consensus_enabled":
		return cfg.AgentRuntimeConsensusEnabled
	case "agentruntime_consensus_max_fanout":
		return cfg.AgentRuntimeConsensusMaxFanout
	case "agentruntime_consensus_budget_tokens":
		return cfg.AgentRuntimeConsensusBudgetTokens
	case "agentruntime_consensus_budget_usd":
		return cfg.AgentRuntimeConsensusBudgetUSD
	case "agentruntime_consensus_timeout_seconds":
		return cfg.AgentRuntimeConsensusTimeoutSeconds
	case "agentruntime_consensus_allowed_aliases_json":
		return append([]string(nil), cfg.AgentRuntimeConsensusAllowedAliases...)
	case "agentruntime_consensus_concurrent_runs":
		return cfg.AgentRuntimeConsensusConcurrentRuns
	case "agentruntime_restore_on_startup":
		return cfg.AgentRuntimeRestoreOnStartup
	case "agentruntime_report_summary_enabled":
		return cfg.AgentRuntimeReportSummaryEnabled
	case "agentruntime_archive_enabled":
		return cfg.AgentRuntimeArchiveEnabled
	case "agentruntime_archive_dir":
		return cfg.AgentRuntimeArchiveDir
	case "agentruntime_archive_retention_days":
		return cfg.AgentRuntimeArchiveRetentionDays
	case "agentruntime_archive_max_file_bytes":
		return cfg.AgentRuntimeArchiveMaxFileBytes
	// Work Ledger
	case "work_ledger_enabled":
		return cfg.WorkLedger.Enabled
	case "work_scheduler_enabled":
		return cfg.WorkLedger.SchedulerEnabled
	case "work_scheduler_max_workers":
		return cfg.WorkLedger.SchedulerMaxWorkers
	case "work_scheduler_lease_seconds":
		return cfg.WorkLedger.SchedulerLeaseSeconds
	case "work_scheduler_heartbeat_seconds":
		return cfg.WorkLedger.SchedulerHeartbeatSeconds
	case "work_scheduler_poll_milliseconds":
		return cfg.WorkLedger.SchedulerPollMilliseconds
	// Channels
	case "channels_local_enabled":
		return cfg.ChannelsLocalEnabled
	case "channels_webhook_enabled":
		return cfg.ChannelsWebhookEnabled
	case "channels_telegram_enabled":
		return cfg.ChannelsTelegramEnabled
	case "channels_telegram_dm_policy":
		return cfg.ChannelsTelegramDMPolicy
	case "channels_telegram_polling_enabled":
		return cfg.ChannelsTelegramPollingEnabled
	case "telegram_bot_token":
		return cfg.TelegramBotToken
	// Console
	case "console_default_mode":
		return cfg.Console.DefaultMode
	case "console_expert_mode":
		return cfg.Console.ExpertMode
	// Companion
	case "companion_enabled":
		return cfg.Companion.Enabled
	// Embodiment
	case "embodiment_enabled":
		return cfg.Embodiment.Enabled
	case "embodiment_providers_json":
		return cloneEmbodimentProviders(cfg.Embodiment.Providers)
	// Initiative
	case "initiative_enabled":
		return cfg.Initiative.Enabled
	case "initiative_mode":
		return cfg.Initiative.Mode
	case "initiative_backend":
		return cfg.Initiative.Backend
	case "initiative_tick":
		return cfg.Initiative.Tick
	case "initiative_quiet_hours":
		return cfg.Initiative.QuietHours
	case "initiative_timezone":
		return cfg.Initiative.Timezone
	case "initiative_daily_cap":
		return cfg.Initiative.DailyCap
	case "initiative_cooldown":
		return cfg.Initiative.Cooldown
	case "initiative_body_provider":
		return cfg.Initiative.BodyProvider
	case "initiative_daily_text_calls":
		return cfg.Initiative.DailyTextCalls
	case "initiative_daily_speak_calls":
		return cfg.Initiative.DailySpeakCalls
	case "initiative_reply_window":
		return cfg.Initiative.ReplyWindow
	case "initiative_telegram":
		return cfg.Initiative.Telegram
	case "initiative_remind":
		return cfg.Initiative.Remind
	case "initiative_confirm_memory":
		return cfg.Initiative.ConfirmMemory
	case "initiative_share_result":
		return cfg.Initiative.ShareResult
	case "initiative_follow_up":
		return cfg.Initiative.FollowUp
	case "initiative_arrival_brief":
		return cfg.Initiative.ArrivalBrief
	case "initiative_check_in_buttons":
		return cfg.Initiative.CheckInButtons
	case "initiative_morning_brief":
		return cfg.Initiative.MorningBrief
	case "initiative_evening_recap":
		return cfg.Initiative.EveningRecap
	case "initiative_evening_recap_window":
		return cfg.Initiative.EveningRecapWindow
	case "initiative_threshold_quiet_requested":
		return cfg.Initiative.QuietRequestedThreshold
	case "initiative_threshold_user_strained":
		return cfg.Initiative.UserStrainedThreshold
	case "initiative_threshold_special_day":
		return cfg.Initiative.SpecialDayThreshold
	case "jev_base_url":
		return cfg.Jev.BaseURL
	case "jev_api_key":
		return cfg.Jev.APIKey
	case "jev_model":
		return cfg.Jev.Model
	case "jev_timeout_seconds":
		return cfg.Jev.TimeoutSeconds
	// Extensions
	case "skills_enabled":
		return cfg.SkillsEnabled
	case "skills_watch":
		return cfg.SkillsWatch
	case "skills_watch_debounce_ms":
		return cfg.SkillsWatchDebounceMS
	case "skills_extra_dirs_json":
		return append([]string(nil), cfg.SkillsExtraDirs...)
	case "skills_bundled_dir":
		return cfg.SkillsBundledDir
	case "plugins_enabled":
		return cfg.PluginsEnabled
	case "plugins_watch":
		return cfg.PluginsWatch
	case "plugins_watch_debounce_ms":
		return cfg.PluginsWatchDebounceMS
	case "plugins_extra_dirs_json":
		return append([]string(nil), cfg.PluginsExtraDirs...)
	case "plugins_bundled_dir":
		return cfg.PluginsBundledDir
	case "plugins_allow_mcp_servers":
		return cfg.PluginsAllowMCPServers
	default:
		return nil
	}
}

// sparseProvidersMap converts an LLMProviders map to a two-level
// map[string]map[string]any that only includes non-empty string fields.
// This is used by extractValue so that PatchYAML's nested-map merge can
// preserve existing fields (especially api_key) that the patch omits.
func sparseProvidersMap(providers map[string]LLMProviderSettings) map[string]map[string]any {
	out := make(map[string]map[string]any, len(providers))
	for alias, p := range providers {
		m := make(map[string]any)
		if p.Kind != "" {
			m["kind"] = p.Kind
		}
		if p.AuthMode != "" {
			m["auth_mode"] = p.AuthMode
		}
		if p.BaseURL != "" {
			m["base_url"] = p.BaseURL
		}
		if p.APIKey != "" {
			m["api_key"] = p.APIKey
		}
		out[alias] = m
	}
	return out
}

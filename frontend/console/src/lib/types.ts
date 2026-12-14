import type { ToolFileChangeHunk } from './toolFileChanges'

// --- Pulse (system watchdog) ---

export type PulseDecision = {
  action: 'ignore' | 'notify' | 'autofix'
  severity: 'info' | 'warn' | 'error' | 'critical'
  title?: string
  summary?: string
  details?: Record<string, unknown>
  autofix_name?: string
}

export type PulseSignal = {
  kind: string
  severity: 'info' | 'warn' | 'error' | 'critical'
  summary: string
  details?: Record<string, unknown>
  at: string
}

export type PulseTickOutcome = {
  at: string
  skipped?: boolean
  skip_reason?: string
  signals?: PulseSignal[]
  decider_invoked?: boolean
  decision?: PulseDecision
  autofix_attempt?: string
  autofix_ok?: boolean
  autofix_err?: string
  notify_delivered?: boolean
  err?: string
}

export type PulseSnapshot = {
  last_tick_at: string
  last_decision?: PulseDecision
  last_err?: string
  total_ticks: number
  total_skipped: number
  total_decisions: number
  total_autofixes: number
  total_notifies: number
  recent: PulseTickOutcome[]
}

export type PulseConfigView = {
  enabled: boolean
  interval_seconds: number
  timeout_seconds: number
  active_hours: string
  timezone: string
  min_severity: string
  allowed_autofixes: string[]
  notify_telegram: boolean
  notify_session_events: boolean
  cron_failure_threshold: number
  stuck_run_minutes: number
  disk_warn_percent: number
  disk_critical_percent: number
}

export type UsageToday = {
  date: string
  reset_at: string
  input_tokens: number
  output_tokens: number
  total_tokens: number
  budget_tokens: number
  budget_enabled: boolean
  usage_percent: number
  level: 'disabled' | 'default' | 'warning' | 'error'
}

export type LogFileOption = {
  id: string
  label: string
  path: string
  exists: boolean
  size_bytes: number
  updated_at?: string
}

export type LogLineView = {
  raw: string
  level?: string
  component?: string
  message?: string
  time?: string
  fields?: Record<string, unknown>
}

export type LogsResponse = {
  files: LogFileOption[]
  selected_file: string
  lines: LogLineView[]
  count: number
  lines_requested: number
  level: string
  component: string
}

export type AnalyticsTotals = {
  calls: number
  sessions: number
  input_tokens: number
  output_tokens: number
  total_tokens: number
  cost_usd: number
  // Calls with no known price, left out of cost_usd. Absent before 0.45.6.
  unpriced_calls?: number
  avg_tokens_per_session: number
}

export type AnalyticsDailyRow = {
  day: string
  calls: number
  sessions: number
  input_tokens: number
  output_tokens: number
  total_tokens: number
  cost_usd: number
  // Calls with no known price, left out of cost_usd. Absent before 0.45.6.
  unpriced_calls?: number
}

export type AnalyticsModelRow = {
  provider: string
  model: string
  calls: number
  sessions: number
  input_tokens: number
  output_tokens: number
  total_tokens: number
  cost_usd: number
  // Calls with no known price, left out of cost_usd. Absent before 0.45.6.
  unpriced_calls?: number
}

export type AnalyticsSkillRow = {
  name: string
  source?: string
  calls: number
  first_at?: string
  last_at?: string
}

export type AnalyticsResponse = {
  days: number
  totals: AnalyticsTotals
  daily: AnalyticsDailyRow[]
  models: AnalyticsModelRow[]
  skills: AnalyticsSkillRow[]
}

// --- Reflection (nightly batch runner) ---

export type ReflectionJobResult = {
  name: string
  success: boolean
  changed?: boolean
  summary?: string
  details?: Record<string, unknown>
  err?: string
  duration_ms: number
}

export type ReflectionRunSummary = {
  started_at: string
  finished_at: string
  results: ReflectionJobResult[]
  success: boolean
  err?: string
}

export type ReflectionSnapshot = {
  last_run_at: string
  last_run_success: boolean
  last_run_summary?: ReflectionRunSummary
  last_successful_run_at?: string
  consecutive_failures: number
  total_runs: number
  total_successes: number
  total_failures: number
  recent: ReflectionRunSummary[]
}

export type ReflectionConfigView = {
  enabled: boolean
  sleep_window: string
  timezone: string
  tick_interval_seconds: number
  empty_session_age_seconds: number
  memory_lookback_hours: number
  max_turns_per_session: number
}

export type CronJob = {
  id: string
  name: string
  prompt: string
  schedule: string
  enabled: boolean
  delete_after_run?: boolean
  session_id?: string
  session_target?: string
  wake_mode?: string
  delivery_mode?: string
  last_run_at?: string
  last_run_error?: string
}

export type CronRunRecord = {
  job_id: string
  ran_at: string
  response?: string
  error?: string
}

export type NotificationMessage = {
  id?: number
  type: string
  category: string
  severity: string
  title: string
  message: string
  timestamp: string
  occurrences?: number
  last_seen?: string
  coalesced?: boolean
  job_id?: string
  session_id?: string
  open_path?: string
  // One of lib/companion.ts's COMPANION_EXPRESSIONS, set only on a
  // category "companion" event (#1192). The console ignores the whole
  // event when this holds a value it does not recognize.
  expression?: string
  // Case-companion phase 3, category "companion" only: an arrival greet's
  // "what changed while you were away" lines (the server writes each in
  // both console languages and builds its link), a check-in's answer
  // buttons, and the initiative entry those buttons answer.
  brief?: CompanionBriefWire[]
  actions?: string[]
  entry_id?: string
}

export type CompanionBriefWire = {
  kind: string
  severity: string
  text: Record<string, string>
  href: string
}

export type ConsensusVariantRecord = {
  variant_idx: number
  alias?: string
  kind?: string
  model?: string
  status?: string
  response?: string
  error?: string
  tokens_in?: number
  tokens_out?: number
  cost_usd?: number
  started_at?: string
  finished_at?: string
}

export type FileAttentionSummary = {
  path: string
  total: number
  reads?: number
  edits?: number
  lists?: number
  writes?: number
  first_at?: string
  last_at?: string
  sparkline?: number[]
}

export type AgentRuntimeDiffSummary = {
  files: number
  additions: number
  deletions: number
}

export type AgentRuntimeDiffFileChange = {
  path: string
  status: string
  additions?: number
  deletions?: number
  patch?: string
  git_inspector_url?: string
}

export type AgentRuntimeDiffTimelineEntry = {
  id: string
  run_id: string
  session_id?: string
  session_kind?: string
  agent?: string
  prompt?: string
  parent_run_id?: string
  root_run_id?: string
  flow_id?: string
  step_id?: string
  started_at?: string
  completed_at?: string
  repo_root?: string
  git_inspector_url?: string
  summary: AgentRuntimeDiffSummary
  files?: AgentRuntimeDiffFileChange[]
}

export type AgentRuntimeRun = {
  run_id: string
  session_id?: string
  session_kind?: string
  agent?: string
  prompt?: string
  parent_run_id?: string
  root_run_id?: string
  parent_session_id?: string
  depth?: number
  restarted_from_run_id?: string
  restarted_from_checkpoint_id?: string
  restart_attempt?: number
  restart_reason?: string
  recovery_mode?: AgentRuntimeRecoveryMode
  status: string
  accepted?: boolean
  response?: string
  error?: string
  tier?: string
  resolved_alias?: string
  resolved_kind?: string
  resolved_model?: string
  override_source?: string
  provider_override?: AgentRuntimeProviderOverride
  consensus_mode?: string
  consensus_variants?: ConsensusVariantRecord[]
  consensus_cost_usd?: number
  consensus_budget_usd?: number
  consensus_decision?: ConsensusDecisionRecord
  file_attention?: FileAttentionSummary[]
  file_ops_total?: number
  diff_timeline?: AgentRuntimeDiffTimelineEntry[]
  checkpoints?: AgentRuntimeRunCheckpoint[]
  created_at?: string
  started_at?: string
  completed_at?: string
  updated_at?: string
}

export type ConsensusDecisionRecord = {
  automatic: boolean
  baseline_id?: string
  decision_reason?: string
  expected_quality_delta?: number
  expected_tokens: number
  expected_cost_usd: number
  token_budget: number
  cost_budget_usd: number
  fanout: number
  observed_completed: number
  observed_failed: number
  observed_tokens: number
  observed_cost_usd: number
  observed_outcome?: string
  recorded_at: string
  observed_at?: string
}

export type AgentRuntimeRunCheckpoint = {
  schema_version: number
  checkpoint_id: string
  run_id?: string
  kind: string
  format: 'prompt_checkpoint_v0' | 'step_checkpoint_v1'
  capability: 'retry_only' | 'replay' | 'resumable_step' | 'environment_rehydratable'
  resumable: boolean
  resume_reason: string
  recovery_modes: AgentRuntimeRecoveryMode[]
  recovery_approval_required?: boolean
  recovery_approval_reason?: string
  next_action?: string
  state_refs?: AgentRuntimeCheckpointReference[]
  tool_request_refs?: AgentRuntimeCheckpointReference[]
  tool_result_refs?: AgentRuntimeCheckpointReference[]
  effect_receipt_refs?: AgentRuntimeCheckpointReference[]
  workspace_snapshot_refs?: AgentRuntimeCheckpointReference[]
  environment_snapshot_refs?: AgentRuntimeCheckpointReference[]
  continuation?: AgentRuntimeCheckpointContinuation
  label?: string
  status?: string
  agent?: string
  prompt?: string
  tier?: string
  provider_override?: AgentRuntimeProviderOverride
  allowed_tools?: string[]
  error?: string
  created_at?: string
}

export type AgentRuntimeRecoveryMode = 'retry_from_prompt' | 'replay_from_checkpoint' | 'resume_from_checkpoint'

export type AgentRuntimeCheckpointReference = {
  kind: string
  id: string
  digest?: string
  uri?: string
}

export type AgentRuntimeCheckpointContinuation = {
  kind: string
  id: string
  executor?: string
  recorded_at?: string
}

export type AgentRuntimeRunEvent = {
  type: string
  run_id: string
  timestamp?: string
  agent?: string
  status?: string
  tier?: string
  resolved_alias?: string
  resolved_kind?: string
  resolved_model?: string
  error?: string
  message?: string
  response?: string
  variant_count?: number
  variant_idx?: number
  alias?: string
  kind?: string
  model?: string
  strategy?: string
  token_budget?: number
  tokens_in?: number
  tokens_out?: number
  final_tokens?: number
  cost_usd_estimate?: number
  cost_usd_actual?: number
  tool_name?: string
  tool_call_id?: string
  path?: string
  action?: string
  tool_is_error?: boolean
  checkpoint_id?: string
  checkpoint_kind?: string
}

export type AgentRuntimeTierOption = {
  name: string
  provider_alias?: string
  kind?: string
  model?: string
  reasoning_effort?: string
  thinking_budget?: number
  service_tier?: string
  max_tokens?: number
  beta_features?: string[]
  context_window?: number
  error?: string
}

export type AgentRuntimeSubagentRunSummary = {
  run_id: string
  status: string
  tier?: string
  created_at?: string
  updated_at?: string
  completed_at?: string
}

export type AgentRuntimeProviderOverride = {
  alias?: string
  model?: string
}

export type AgentRuntimeSubagent = {
  name: string
  description?: string
  enabled: boolean
  kind?: string
  source?: string
  entry?: string
  default: boolean
  policy_mode?: string
  tools_allow: string[]
  tools_allow_count: number
  tools_deny: string[]
  tools_deny_count: number
  tools_risk_max?: string
  tools_allow_groups: string[]
  tools_deny_groups: string[]
  tools_allow_patterns: string[]
  session_routing_mode?: string
  session_fixed_id?: string
  default_tier?: string
  effective_tier?: string
  tier_source?: string
  tier_missing: boolean
  tier_error?: string
  tier_editable: boolean
  provider_override?: AgentRuntimeProviderOverride
  resolved_alias?: string
  resolved_kind?: string
  resolved_model?: string
  run_count: number
  last_run?: AgentRuntimeSubagentRunSummary
  recent_runs: AgentRuntimeSubagentRunSummary[]
}

export type AgentRuntimeSubagentDraft = {
  action: 'create' | 'update'
  name: string
  description: string
  default_tier: string
  prompt: string
  tools_allow: string[]
  tools_deny: string[]
  tools_risk_max?: string
  session_routing_mode?: string
  session_fixed_id?: string
  provenance?: AgentRuntimeSubagentDraftProvenance[]
}

export type AgentRuntimeSubagentDraftProvenance = {
  run_id: string
  agent?: string
  status?: string
  tier?: string
  prompt?: string
  created_at?: string
  completed_at?: string
}

export type AgentRuntimeSubagentDraftResponse = {
  draft: AgentRuntimeSubagentDraft
  draft_source: string
  warnings?: string[]
  tiers: AgentRuntimeTierOption[]
  resolved_tier?: AgentRuntimeTierOption
}

export type AgentRuntimeSubagentArchiveResponse = {
  archived: boolean
  name: string
  archived_path?: string
  run_count: number
}

export type AgentRuntimeSubagentsResponse = {
  count: number
  agents: AgentRuntimeSubagent[]
  tiers: AgentRuntimeTierOption[]
  default_tier?: string
  agentruntime_default_tier?: string
  agentruntime_default_tier_source?: string
}

export type AgentRuntimeSubagentRecommendation = {
  id: string
  title: string
  reason: string
  confidence: number
  run_count: number
  recent_run_ids: string[]
  keywords: string[]
  draft: AgentRuntimeSubagentDraft
  resolved_tier?: AgentRuntimeTierOption
}

export type AgentRuntimeSubagentRecommendationsResponse = {
  count: number
  analyzed_run_count: number
  recommendations: AgentRuntimeSubagentRecommendation[]
  tiers: AgentRuntimeTierOption[]
  warnings?: string[]
}

export type EventsHistoryInfo = {
  items: NotificationMessage[]
  unread_count: number
  read_cursor: number
  last_id: number
}

export type Approval = {
  id: string
  type: string
  status: string
  requested_at: string
  updated_at: string
  reviewed_at?: string
  note?: string
  plan?: {
    approval_id: string
    created_at: string
    total_bytes: number
    candidates: Array<{
      path: string
      size_bytes: number
      reason?: string
    }>
  }
  git_mutation?: GitMutationPlan
  tool_permission?: ToolPermissionRequest
}

// A tool call an unattended turn (cron, Telegram, subagent) waits to run,
// queued because its session's permission mode asks (#970).
export type ToolPermissionRequest = {
  session_id: string
  source: string
  run_label?: string
  tool_name: string
  preview?: string
  reason?: string
  cwd?: string
  mode?: string
}

export type AutomationAuditEntry = {
  id: string
  timestamp: string
  actor: string
  action: string
  reason?: string
  session_id?: string
  cwd?: string
  result: string
  details?: Record<string, unknown>
}

export type AutomationAuditListResponse = {
  count: number
  items: AutomationAuditEntry[]
}

export type SessionAutomationConsent = {
  auto_resume?: boolean
  auto_resume_enabled?: boolean
  auto_resume_after_minutes?: number
  allowed_resume_modes?: string[]
  git_mutations?: boolean
  autonomous_mutations?: boolean
  updated_at?: string
}

export type SessionStyleValues = {
  directness: number
  humor: number
  caution: number
  autonomy: number
}

export type SessionStyleControl = Partial<SessionStyleValues> & {
  updated_at?: string
}

export type SessionStyleResponse = {
  style_control?: SessionStyleControl
  effective: SessionStyleValues
  defaults: SessionStyleValues
  preview: string[]
}

export type SessionGoalStatus = 'active' | 'satisfied' | 'exhausted'

export type SessionGoal = {
  description: string
  created_at: string
  max_auto_continues: number
  auto_continue_count: number
  last_judged_at?: string
  status: SessionGoalStatus
  // Tool permission mode approved together with the goal; the session gets
  // its previous mode back when the goal ends.
  permission_mode?: string
}

export type SessionCriticStatus = 'idle' | 'reviewing' | 'satisfied' | 'exhausted'

export type SessionCritic = {
  enabled: boolean
  max_iterations?: number
  current_iteration?: number
  status?: SessionCriticStatus
  last_feedback?: string
  last_trigger?: string
  last_reviewed_plan_sig?: string
  last_reviewed_turn_sig?: string
  pending_feedback?: string
  pending_feedback_trigger?: string
  pending_feedback_round?: number
  pending_feedback_at?: string
  updated_at?: string
}

export type Session = {
  id: string
  title: string
  kind?: string
  hidden?: boolean
  parent_session_id?: string
  root_session_id?: string
  forked_from_message_id?: string
  forked_from_index?: number
  fork_reason?: string
  automation_consent?: SessionAutomationConsent
  style_control?: SessionStyleControl
  archived_at?: string
  pinned_at?: string
  goal?: SessionGoal | null
  critic?: SessionCritic | null
  // Set while the session works in a worktree of its own (#971).
  worktree?: SessionWorktree | null
  // 'off' turns automatic worktrees off for the session.
  isolation?: string
  // The tier every turn of the session uses; absent means auto.
  tier_pin?: string
  // The CLI provider's own session that turns resume (claude-code-cli,
  // antigravity-cli); absent until one has been captured.
  upstream_session_id?: string
  // The provider kind that made upstream_session_id and the only one that
  // resumes it; absent for one saved before it was recorded.
  upstream_session_kind?: string
  // The folders the session may work in and the active one.
  work_dirs?: string[]
  current_dir?: string
  created_at: string
  updated_at: string
}

export type SessionWorktree = {
  path: string
  dir: string
  branch: string
  base_commit: string
  repo_root: string
  source_dir: string
  reason?: string
  created_at: string
}

// GET /v1/admin/sessions/{id}/worktree
export type SessionWorktreeView = {
  worktree: SessionWorktree | null
  isolation: string
  status?: { files: string[]; commits: number }
  repo_root?: string
  lease_holder?: string
  lease_holder_title?: string
  running: boolean
}

export type SessionWorktreeAction = 'isolate' | 'apply' | 'keep' | 'discard'

export type SessionCleanupMode = 'archive' | 'delete'

export type SessionCleanupSuggestion = {
  session_id: string
  title: string
  action: SessionCleanupMode
  confidence: number
  reason: string
  updated_at?: string
  archived_at?: string
}

export type SessionCleanupSuggestionResponse = {
  mode: SessionCleanupMode
  action: SessionCleanupMode
  source: string
  llm_tier?: string
  llm_provider?: string
  llm_model?: string
  suggestions: SessionCleanupSuggestion[]
  count: number
  analyzed_count: number
  excluded_count: number
  warnings?: string[]
}

export type SessionMessage = {
  id: string
  role: string
  content: string
  timestamp: string
  tool_name?: string
  tool_call_id?: string
  tool_args?: string
  tool_is_error?: boolean
  // Assistant text said partway through a turn, before the tool calls that
  // follow it; the turn's reply is its last assistant message without it.
  interim?: boolean
  // Set when TARS wrote this message on its own, not in reply to a chat
  // turn (tars#1220's live mode). intent is "greet", "check_in", "remind"
  // or "confirm_memory"; entry_id correlates it with the initiative ledger
  // and names a confirm_memory question to the answer route (tars#1001),
  // whose ref is the memory candidate it asks about.
  initiative?: { intent: string; entry_id?: string; ref?: string }
}

export type OpsStatus = {
  timestamp: string
  disk_total_bytes: number
  disk_free_bytes: number
  disk_used_percent: number
  process_count: number
}

export type CleanupPlan = {
  approval_id: string
  created_at: string
  total_bytes: number
  candidates: Array<{
    path: string
    size_bytes: number
    reason?: string
  }>
}

export type APIErrorPayload = {
  error?: string
  code?: string
  checks?: unknown
  sandbox_report?: SkillSandboxReport
  // A refused change of a template's bots (code bot_changes_unconfirmed):
  // what would change, to confirm and send back.
  bot_changes?: FocusBotChange[]
  base_version?: string
}

export type ChatEvent = {
  type: string
  // worktree: the turn moved into a worktree of its own (#971).
  branch?: string
  lease_holder?: string
  // permission_request / permission_resolved: a Claude Code tool call
  // waiting on the user's decision (#970). reason is shared with goal_event.
  request_id?: string
  tool_use_id?: string
  input?: unknown
  title?: string
  description?: string
  agent_id?: string
  session_rule?: string
  outcome?: string
  // turn_started, checkpoint, done: the server's ID for the turn's user
  // message, which keys its checkpoint.
  user_message_id?: string
  // checkpoint: what the turn changed on disk (#969)
  files?: number
  additions?: number
  deletions?: number
  skipped?: string
  text?: string
  error?: string
  session_id?: string
  message?: string
  phase?: string
  mode?: string
  tool_name?: string
  tool_call_id?: string
  tool_args_preview?: string
  tool_result_preview?: string
  tool_is_error?: boolean
  // tool_output_line — streamed stdout/stderr lines from running tools
  // (currently emitted by exec). One event per line.
  stream?: string
  // file_change: one file a TARS-run tool changed (#1032), keyed by
  // tool_call_id; additions/deletions are shared with checkpoint.
  path?: string
  op?: string
  binary?: boolean
  truncated?: boolean
  hunks?: ToolFileChangeHunk[]
  skill_name?: string
  skill_reason?: string
  // context_info fields
  system_prompt_tokens?: number
  history_tokens?: number
  history_messages?: number
  tool_count?: number
  tool_names?: string[]
  skill_count?: number
  skill_names?: string[]
  command_count?: number
  command_names?: string[]
  memory_count?: number
  memory_tokens?: number
  compaction_trigger_tokens?: number
  compaction_keep_recent_tokens?: number
  compaction_keep_recent_fraction?: number
  compaction_last_mode?: string
  original_count?: number
  final_count?: number
  compacted_count?: number
  trigger_tokens?: number
  estimated_tokens_before?: number
  used_tool_names?: string[]
  selected_skill_name?: string
  selected_skill_reason?: string
  command_name?: string
  command_reason?: string
  selected_command_name?: string
  selected_command_reason?: string
  mentioned_path_count?: number
  mentioned_paths?: string[]
  mentioned_subagent_count?: number
  mentioned_subagents?: string[]
  llm_tier?: string
  // context_info also reports which provider and model served the turn.
  llm_provider?: string
  llm_model?: string
  llm_tier_source?: string
  tier_recommendation?: ChatTierRecommendationRequest
  style_effective?: SessionStyleValues
  // tasks_changed event fields (live count for chat pulse-bar Tasks badge)
  task_total?: number
  task_pending?: number
  task_in_progress?: number
  task_completed?: number
  task_cancelled?: number
  plan_goal?: string
  // goal_event fields — emitted by the chat goal hook to keep the session
  // goal chip in sync (auto_continue/satisfied/exhausted/judge_error/cleared).
  reason?: string
  goal?: SessionGoal | null
  // pipeline: the session's focus pipeline after a turn changed it, and the
  // turn the server suggests sending next ('' when none).
  pipeline?: FocusPipeline
  // focus_progress: the focus driver's verification step (P2) — phase
  // "verifying" before command index/total runs, "verified" after it,
  // "not_run" for a command a re-verification stopped before, "reused" for
  // one that passed on this unchanged work tree already.
  command?: string
  index?: number
  total?: number
  passed?: boolean
  exit_code?: number
  // e2e_skipped (focus_progress, "verified" phase only): an end-to-end
  // goal that never ran at all — no computer_use backend or driver
  // configured. Distinct from checkpoint's unrelated `skipped` (a reason
  // string) above.
  e2e_skipped?: boolean
  next_prompt?: string
  // done event usage
  usage?: {
    input_tokens: number
    output_tokens: number
    cached_tokens: number
    cache_read_tokens: number
    cache_write_tokens: number
  }
}

export type ChatAttachment = {
  name: string
  mime_type: string
  data: string // base64
}

export type ChatFileMention = {
  kind: 'file' | 'directory'
  root: string
  path: string
}

export type ChatSubagentMention = {
  name: string
  token?: string
}

export type ChatTier = 'heavy' | 'standard' | 'light'

export type ChatTierRecommendationRequest = {
  task_type: string
  recommended_tier: ChatTier
  chosen_tier: ChatTier
  reason: string
  confidence: number
  accepted: boolean
  source?: string
  // Keep chosen_tier for every later turn of the session (session tier_pin).
  pin?: boolean
}

// Per-turn context snapshot ChatPanel derives from the stream's status events
// and publishes to the session store for the context monitor and health panel.
export type ChatContextInfo = {
  system_prompt_tokens?: number
  history_tokens?: number
  history_messages?: number
  tool_count?: number
  tool_names?: string[]
  skill_count?: number
  skill_names?: string[]
  command_count?: number
  command_names?: string[]
  memory_count?: number
  memory_tokens?: number
  compaction_trigger_tokens?: number
  compaction_keep_recent_tokens?: number
  compaction_keep_recent_fraction?: number
  compaction_last_mode?: string
  used_tool_names?: string[]
  selected_skill_name?: string
  selected_skill_reason?: string
  selected_command_name?: string
  selected_command_reason?: string
  mentioned_path_count?: number
  mentioned_paths?: string[]
  mentioned_subagent_count?: number
  mentioned_subagents?: string[]
  llm_tier?: string
  llm_provider?: string
  llm_model?: string
  tier_recommendation?: ChatTierRecommendationRequest
}

export type ChatRequest = {
  message: string
  session_id?: string
  attachments?: ChatAttachment[]
  mentions?: ChatFileMention[]
  subagent_mentions?: ChatSubagentMention[]
  tier_recommendation?: ChatTierRecommendationRequest
  // The console answers permission_request events, so tool prompts may
  // wait for it (#970).
  interactive_permissions?: boolean
  // Comments on and reverts of earlier turns' changes (#969).
  review_notes?: import('./api/checkpoints').ReviewNote[]
  // Guidance the user did not type (the companion handoff); the server
  // appends it as a <console-context> block the console hides.
  console_context?: string
}

export type MemoryAsset = {
  path: string
  kind: string
  editable: boolean
  size_bytes: number
  updated_at?: string
}

export type MemoryFile = {
  path: string
  kind: string
  editable: boolean
  content: string
  size_bytes?: number
  updated_at?: string
}

export type MemoryCandidateStatus = 'pending' | 'approved' | 'rejected' | 'merged'

export type MemoryCandidateAction = 'approve' | 'reject' | 'merge'

export type MemoryCandidateProvenance = {
  source?: string
  session_id?: string
  message_range?: string
  source_summary?: string
  extracted_at?: string
}

export type MemoryCandidateHint = {
  kind: 'similar' | 'conflict' | string
  category: string
  summary: string
  source_session?: string
  score?: number
  reason?: string
}

export type MemoryCandidate = {
  id: string
  status: MemoryCandidateStatus
  category: string
  summary: string
  tags?: string[]
  source_session?: string
  importance?: number
  auto?: boolean
  created_at: string
  updated_at: string
  reviewed_at?: string
  merged_into?: string
  provenance?: MemoryCandidateProvenance
  similar?: MemoryCandidateHint[]
  conflicts?: MemoryCandidateHint[]
}

export type MemoryCandidateListResponse = {
  count: number
  items: MemoryCandidate[]
}

export type MemoryCandidateReviewResponse = {
  candidate: MemoryCandidate
}

export type SyspromptScope = 'workspace' | 'agent'

export type SyspromptPromptImpact = {
  section: string
  role: string
  max_chars: number
  chars: number
  estimated_tokens: number
  will_truncate: boolean
  truncated_chars?: number
}

export type SyspromptFile = {
  scope: SyspromptScope
  path: string
  title: string
  description: string
  exists: boolean
  editable: boolean
  size_bytes?: number
  updated_at?: string
  content?: string
  starter_content?: string
  prompt_targets?: string[]
  prompt_impact?: SyspromptPromptImpact
}

export type SyspromptPreview = {
  target: 'main_agent' | 'sub_agent'
  prompt: string
  static_tokens: number
  relevant_tokens: number
  relevant_memory_count: number
  total_tokens: number
}

export type MemorySearchMatch = {
  source: string
  date: string
  line: number
  snippet: string
}

export type MemorySearchResult = {
  query: string
  limit: number
  results: MemorySearchMatch[]
  message?: string
}

export type MemoryPrefetchItem = {
  source: string
  source_tag: string
  snippet: string
  tokens: number
}

export type MemoryPrefetchResult = {
  session_id: string
  query: string
  section: string
  items: MemoryPrefetchItem[]
  relevant_tokens: number
  relevant_memory_count: number
  relevant_budget_tokens: number
  budget_percent: number
  message?: string
  generated_at: string
}

export type CreateCronJobRequest = {
  name?: string
  prompt: string
  schedule?: string
  enabled?: boolean
  session_id?: string
  session_target?: string
  wake_mode?: string
  delivery_mode?: string
  payload?: Record<string, unknown>
  delete_after_run?: boolean
}

export type UpdateCronJobRequest = {
  name?: string
  prompt?: string
  schedule?: string
  enabled?: boolean
  session_id?: string
  session_target?: string
  wake_mode?: string
  delivery_mode?: string
  payload?: Record<string, unknown>
  delete_after_run?: boolean
}

export type CronRunResult = {
  job_id: string
  job_name: string
  response?: string
  error?: string
}

// --- Hub / Extensions ---

export type HubQualityMetadata = {
  score: number
  last_updated?: string
  tests_passing?: boolean
  required_tools?: string[]
  permissions?: string[]
  companion_cli?: boolean
  install_count?: number
}

export type HubRegistryEntry = {
  name: string
  description: string
  version: string
  author: string
  tags: string[]
  path: string
  user_invocable?: boolean
  requires_plugin?: string
  files?: string[] | { path: string; sha256: string }[]
  manifest?: string
  quality?: HubQualityMetadata
}

export type HubRegistry = {
  version: number
  skills: HubRegistryEntry[]
  plugins: HubRegistryEntry[]
  mcp_servers: HubRegistryEntry[]
  focus_templates: HubRegistryEntry[]
  packs: HubPackEntry[]
}

export type HubPackEntry = {
  name: string
  description: string
  version: string
  author: string
  tags?: string[]
  skills?: string[]
  plugins?: string[]
  mcp_servers?: string[]
  focus_templates?: string[]
  quality?: HubQualityMetadata
}

// HubPackageType is the type POST /v1/hub/install and /v1/hub/uninstall take.
export type HubPackageType = 'skill' | 'plugin' | 'mcp' | 'focus_template'

export type HubPackPlanItem = {
  type: HubPackageType
  name: string
  version: string
  description?: string
  action: 'install' | 'update' | 'already_installed'
}

export type HubPackPlan = {
  pack: HubPackEntry
  items: HubPackPlanItem[]
}

export type SkillSandboxCheck = {
  name: string
  command?: string
  status: 'passed' | 'failed'
  output?: string
  error?: string
  duration_ms?: number
}

export type SkillSandboxReport = {
  package_type?: 'skill' | 'plugin' | 'mcp'
  package_name?: string
  skill_name: string
  workspace_dir?: string
  skill_dir?: string
  plugin_dir?: string
  mcp_dir?: string
  passed: boolean
  checks: SkillSandboxCheck[]
}

export type HubInstallResponse = {
  ok: string
  type: string
  name: string
  dry_run?: boolean
  requires_plugin?: string
  sandbox_report?: SkillSandboxReport
  preview?: HubDryRunResult
  // A pack dry run's plan, and a pack install's result.
  plan?: HubPackPlan
  result?: { installed?: HubPackPlanItem[]; skipped?: HubPackPlanItem[]; sandbox_reports?: SkillSandboxReport[] }
  // The package is on disk but the extensions reload after it failed.
  reload_error?: string
}

export type HubUpdateDiagnostic = { name: string; reason?: string; error?: string }
export type HubUpdateKindResult = { updated: string[] | null; skipped: HubUpdateDiagnostic[]; failed: HubUpdateDiagnostic[] }

export type HubUpdateResponse = {
  skill_update_result: HubUpdateKindResult
  plugin_update_result: HubUpdateKindResult
  mcp_update_result: HubUpdateKindResult
  focus_template_update_result: HubUpdateKindResult
  error?: string
  reload_error?: string
}

export type HubSource = {
  id: string
  label: string
  default?: boolean
  external?: boolean
}

export type HubSkillSearchResult = {
  SourceID?: string
  source_id?: string
  Entry?: HubRegistryEntry
  entry?: HubRegistryEntry
}

export type HubSkillPreview = {
  name: string
  description: string
  author?: string
  version?: string
  tags?: string[]
  user_invocable?: boolean
}

export type HubFilePreview = {
  path: string
  size: number
  sha256: string
  expected_sha256?: string
}

export type HubDryRunResult = {
  source_id: string
  ref?: string
  original_name: string
  original_path?: string
  original_url?: string
  commit_sha?: string
  target_dir: string
  converted_skill: HubSkillPreview
  files: HubFilePreview[]
  adapter_warnings?: string[]
  license_label?: string
  license_source?: string
  checksum_warnings?: string[]
}

export type HubInstalledItem = {
  name: string
  version: string
  source: string
  dir?: string
  manifest?: string
  // Focus templates: the file under focus-templates.
  file?: string
}

export type HubInstalled = {
  skills: HubInstalledItem[]
  plugins: HubInstalledItem[]
  mcps: HubInstalledItem[]
  focus_templates: HubInstalledItem[]
}

export type SkillDef = {
  name: string
  description: string
  slash?: string
  aliases?: string[]
  source?: string
  file_path?: string
  runtime_path?: string
  user_invocable?: boolean
  available?: boolean
}

export type CommandDef = SkillDef

export type MCPServerStatus = {
  name: string
  command?: string
  url?: string
  transport?: string
  source?: string
  auth_mode?: string
  connected?: boolean
  tool_count?: number
  error?: string
}

export type ExtensionHealthStatus = 'pass' | 'warn' | 'fail' | 'unknown'

export type ExtensionHealthCheck = {
  name: string
  status: ExtensionHealthStatus
  message?: string
  detail?: string
}

export type ExtensionHealthItem = {
  kind: 'skill' | 'mcp' | string
  name: string
  status: ExtensionHealthStatus
  summary?: string
  repairable?: boolean
  checks?: ExtensionHealthCheck[]
}

export type ExtensionHealthResponse = {
  skills: ExtensionHealthItem[]
  mcp_servers: ExtensionHealthItem[]
}

export type ExtensionRepairResponse = {
  repaired: boolean
  kind: string
  name: string
  actions?: ExtensionHealthCheck[]
  reloaded?: boolean
}

export type SkillCreatorFile = {
  path: string
  content: string
}

export type SkillCreatorDraftRequest = {
  name: string
  description: string
  category?: string
  language: 'python' | 'typescript' | 'shell'
  layout: 'single_file' | 'directory'
  use_case: string
  recommended_tools: string[]
}

export type SkillCreatorDraftResponse = SkillCreatorDraftRequest & {
  files: SkillCreatorFile[]
  warnings?: string[]
}

export type SkillCreatorSaveResponse = {
  saved: boolean
  path: string
  files: string[]
}

export type SkillCreatorToolTrail = {
  tool: string
  command: string
  cwd: string
  status: string
  exit_code: number
  duration_ms: number
}

export type SkillCreatorTestResponse = {
  success: boolean
  exit_code: number
  stdout: string
  stderr: string
  sandbox_path: string
  session_kind: string
  hidden: boolean
  duration_ms: number
  tool_trail: SkillCreatorToolTrail[]
}

export type SkillCreatorSubmitResponse = {
  submitted: boolean
  ready: boolean
  message: string
  commands?: string[]
}

export type SkillExtractionCandidateStatus = 'pending' | 'approved' | 'rejected'

export type SkillExtractionCandidateAction = 'evaluate' | 'approve' | 'promote' | 'rollback' | 'reject'

export type CapabilityState =
  | 'candidate'
  | 'draft'
  | 'sandbox'
  | 'offline_eval'
  | 'shadow'
  | 'approved'
  | 'canary'
  | 'promoted'
  | 'rolled_back'
  | 'rejected'

export type CapabilityVersion = {
  schema_version: number
  id: string
  workspace_id: string
  work_id: string
  candidate_id: string
  capability_name: string
  version: number
  state: CapabilityState
  content_digest: string
  snapshot?: Record<string, unknown>
  provenance?: Record<string, unknown>
  permissions?: string[]
  approval_id?: string
  previous_version_id?: string
  rollback_target_id?: string
  rollout?: {
    mode?: string
    percent?: number
    rollback?: string
    review_required?: boolean
    regression_detected?: boolean
    regression_outcome_id?: string
  }
  actor_id: string
  created_at: string
  updated_at: string
  promoted_at?: string
  rolled_back_at?: string
}

export type EvaluationRun = {
  schema_version: number
  id: string
  workspace_id: string
  work_id: string
  capability_version_id: string
  idempotency_key: string
  stage: 'sandbox' | 'offline' | 'shadow' | 'canary'
  status: 'pending' | 'passed' | 'failed'
  baseline_version_id?: string
  metrics?: {
    success_rate?: number
    verification_rate?: number
    cost_usd?: number
    latency_ms?: number
  }
  delta?: {
    success_rate?: number
    verification_rate?: number
    cost_usd?: number
    latency_ms?: number
  }
  report?: {
    content_diff?: string
    permission_expansion?: string[]
    error?: string
  }
  proof_id?: string
  actor_id: string
  created_at: string
  updated_at: string
}

export type CapabilityOutcome = {
  schema_version: number
  id: string
  workspace_id: string
  capability_version_id: string
  work_id: string
  attempt_id?: string
  idempotency_key: string
  status: 'succeeded' | 'failed' | 'cancelled'
  verifier_status: 'reported' | 'pending' | 'passed' | 'failed' | 'stale'
  cost_usd: number
  latency_ms: number
  actor_id: string
  created_at: string
}

export type SkillExtractionEvidence = {
  message_id?: string
  index: number
  role: string
  snippet: string
}

export type SkillExtractionSignal = {
  kind: 'success' | 'failure' | 'dead_end' | 'user_correction'
  message_id?: string
  index: number
  role: string
  snippet: string
}

export type SkillExtractionProvenance = {
  source?: string
  session_id?: string
  message_range?: string
  source_summary?: string
  extracted_at?: string
}

export type SkillExtractionCandidate = {
  id: string
  status: SkillExtractionCandidateStatus
  name: string
  title: string
  trigger: string
  summary: string
  use_case: string
  recommended_tools?: string[]
  source_session?: string
  message_range?: string
  repeated_count?: number
  evidence?: SkillExtractionEvidence[]
  signals?: SkillExtractionSignal[]
  provenance?: SkillExtractionProvenance
  created_at: string
  updated_at: string
  reviewed_at?: string
  draft_path?: string
  draft_name?: string
}

export type SkillExtractionListResponse = {
  count: number
  candidates: SkillExtractionCandidate[]
  capabilities?: CapabilityVersion[]
  evaluations?: EvaluationRun[]
  outcomes?: CapabilityOutcome[]
}

export type SkillExtractionReviewResponse = {
  candidate: SkillExtractionCandidate
  capability: CapabilityVersion
  evaluations: EvaluationRun[]
  outcomes?: CapabilityOutcome[]
  diff?: string
  draft?: SkillCreatorDraftResponse
  saved?: SkillCreatorSaveResponse
}

export type SessionLocalSkillKind = 'skill' | 'command'

export type SessionLocalSkillItem = {
  name: string
  slash?: string
  description?: string
  kind: SessionLocalSkillKind
  file_path: string
  has_workspace_collision: boolean
}

export type SessionLocalSkillListResponse = {
  cwd: string
  items: SessionLocalSkillItem[]
  counts: {
    skills: number
    commands: number
  }
}

export type SessionLocalSkillPromoteMode = 'copy' | 'move'
export type SessionLocalSkillPromoteConflict = 'rename' | 'overwrite' | 'abort'
export type SessionLocalSkillPromoteAction = 'created' | 'overwritten' | 'renamed'

export type SessionLocalSkillPromoteOutcome = {
  requested_name: string
  target_name?: string
  target_path?: string
  action?: SessionLocalSkillPromoteAction
  source_deleted?: boolean
  error?: string
}

export type SessionLocalSkillPromoteRequest = {
  items: { name: string }[]
  mode: SessionLocalSkillPromoteMode
  on_conflict: SessionLocalSkillPromoteConflict
}

export type SessionLocalSkillPromoteResponse = {
  promoted: SessionLocalSkillPromoteOutcome[]
  failed: SessionLocalSkillPromoteOutcome[]
}

export type MCPServerCreatorToolSpec = {
  name: string
  description: string
  input_schema?: Record<string, unknown>
  output_schema?: Record<string, unknown>
}

export type MCPServerCreatorFile = {
  path: string
  content: string
}

export type MCPServerCreatorConversationMessage = {
  role: 'user' | 'assistant'
  content: string
}

export type MCPServerCreatorDraftRequest = {
  prompt?: string
  conversation?: MCPServerCreatorConversationMessage[]
  use_llm?: boolean
  name?: string
  description?: string
  language: 'python' | 'node'
  use_case?: string
  tools?: MCPServerCreatorToolSpec[]
}

export type MCPServerCreatorDraftResponse = {
  name: string
  description: string
  language: 'python' | 'node'
  use_case: string
  tools: MCPServerCreatorToolSpec[]
  files: MCPServerCreatorFile[]
  draft_source?: string
  assistant_message?: string
  warnings?: string[]
}

export type MCPServerCreatorSaveResponse = {
  saved: boolean
  path: string
  files: string[]
}

export type MCPServerCreatorToolTrail = {
  tool: string
  command: string
  cwd: string
  status: string
  exit_code: number
  duration_ms: number
}

export type MCPServerCreatorTestResponse = {
  success: boolean
  exit_code: number
  stdout?: string
  stderr?: string
  tools: string[]
  call_result?: string
  protocol_steps: string[]
  sandbox_path: string
  session_kind: string
  hidden: boolean
  duration_ms: number
  tool_trail: MCPServerCreatorToolTrail[]
}

export type MCPServerCreatorSubmitResponse = {
  submitted: boolean
  ready: boolean
  message: string
  commands?: string[]
}

export type ConfigFile = {
  path: string
  content: string
}

export type ConfigFieldMeta = {
  key: string
  path: string
  section: string
  type: string
  label: string
  description: string
  impact?: string[]
  default_value?: unknown
  requires_restart?: boolean
  sensitive?: boolean
  options?: string[]
  // basic | advanced | file | remove (#1240, docs/config-field-tiers.md)
  tier?: string
  // Shown when any condition holds; values compare as strings ("true"/"false" for bools)
  show_when?: { key: string; values: string[] }[]
}

export type ConfigEnvOverride = {
  env_key: string
}

export type ConfigSchema = {
  runtime_started_at?: string
  runtime_values?: Record<string, unknown>
  pending_restart_keys?: string[]
  process_id?: number
  path: string
  updated_at?: string
  fields: ConfigFieldMeta[]
  values: Record<string, unknown>
  effective_values?: Record<string, unknown>
  env_overrides?: Record<string, ConfigEnvOverride>
}

export type ProviderModelsInfo = {
  provider: string
  current_model: string
  source: string
  stale: boolean
  fetched_at?: string
  expires_at?: string
  models: string[]
  warning?: string
  // Set when source is "cli": the local binary a CLI-backed provider runs.
  cli_path?: string
}

// POST /v1/admin/providers/test: one result per provider alias, the default
// tier's alias first. CLI providers are checked without a model call.
export type ProviderProbeStatus = 'ok' | 'info' | 'warn' | 'error'

export type ProviderProbeProblem =
  | ''
  | 'cli_missing'
  | 'not_logged_in'
  | 'auth_unknown'
  | 'auth_check_failed'
  | 'version_old'
  | 'models_failed'
  | 'models_warning'
  | 'models_empty'

export type ProviderProbeResult = {
  alias: string
  kind: string
  default: boolean
  status: ProviderProbeStatus
  problem?: ProviderProbeProblem
  detail?: string
  cli_path?: string
  version?: string
  min_version?: string
  auth_method?: string
  model_count?: number
}

export type ProviderProbeResponse = {
  results: ProviderProbeResult[]
}

// --- Browser auth / remote access ---

export type AuthWhoamiResponse = {
  authenticated: boolean
  auth_role: '' | 'admin' | 'user' | string
  is_admin: boolean
  auth_mode: string
  admin_configured?: boolean
  user_configured?: boolean
}

export type AuthLoginRequest = {
  username?: 'admin' | 'user'
  role?: 'admin' | 'user'
  password: string
}

export type AuthPairingLoginRequest = {
  code: string
}

export type RemoteAccessStatus = {
  Installed?: boolean
  LoggedIn?: boolean
  HostName?: string
  TailnetURL?: string
  ServeActive?: boolean
  ServePort?: number
  OwnedByTARS?: boolean
  installed?: boolean
  logged_in?: boolean
  host_name?: string
  tailnet_url?: string
  serve_active?: boolean
  serve_port?: number
  owned_by_tars?: boolean
  // The old Tailscale name TARS's handler is still under after the machine
  // was renamed (remoteaccess.Status.StaleHost); serve_active is false then.
  stale_host?: string
  StaleHost?: string
}

export type RemoteAccessCheck = {
  key: string
  ok: boolean
  message: string
}

export type RemoteAccessResponse = {
  desired_enabled: boolean
  desired_https_port: number
  target_url: string
  url?: string
  status: RemoteAccessStatus
  checks: RemoteAccessCheck[]
}

// --- Onboarding (Phase 1+2 backend, Phase 3 wizard) ---

export type HealthzResponse = {
  ok: boolean
  component: string
  time: string
  needs_setup: boolean
  // The server runs without an engine: nothing is set up (needs_setup), or
  // what is set up could not start, such as a CLI that is not installed.
  setup_only?: boolean
  dashboard_auth?: Record<string, unknown>
  // console_build (tars#1257) identifies the console bundle the server
  // is currently serving — unlike version, it goes to every caller,
  // loopback or remote, since it's already derivable from the public
  // /console/ index.html. Absent for the Vite dev proxy and the unbuilt
  // placeholder (see lib/consoleUpdate.ts's shouldShowUpdateNotice).
  console_build?: string
  // console_default_mode, sent only while the server needs setup (the
  // console cannot read the config then): easy on a new install.
  console_default_mode?: string
  // console_expert_mode, sent to every caller: only true makes the
  // workbench and focus mode reachable (lib/focus.ts expertModeFromHealth).
  console_expert_mode?: boolean
}

export type SetupTierStatus = {
  configured: boolean
  provider?: string
  model?: string
}

export type SetupCheck = {
  id: string
  ok: boolean
  message: string
}

export type SetupCapabilityStatus = {
  web_search_enabled: boolean
  web_search_api_key_set: boolean
  web_fetch_enabled: boolean
  memory_embed_api_key_set: boolean
  telegram_enabled: boolean
  telegram_bot_token_set: boolean
  webhook_enabled: boolean
  tools_configured: boolean
  integrations_configured: boolean
  channels_configured: boolean
}

export type SetupStatusResponse = {
  needs_setup: boolean
  config_path?: string
  config_exists: boolean
  providers: {
    configured: string[]
    missing: boolean
  }
  tiers: Record<string, SetupTierStatus>
  capabilities?: SetupCapabilityStatus
  checks: SetupCheck[]
}

export type PlanStatus =
  | 'drafting'
  | 'proposed'
  | 'executing'
  | 'paused'
  | 'completed'
  | 'aborted'

export type SessionPlan = {
  goal: string
  constraints?: string
  created_at: string
  status?: PlanStatus
  updated_at?: string
}

export type ContractStatus = 'draft' | 'approved'

export type TaskContract = {
  goal?: string
  scope?: string
  done_criteria?: string[]
  verification_commands?: string[]
  artifacts?: string[]
  proof_policy?: TaskProofPolicy
  status?: ContractStatus
  created_at?: string
  updated_at?: string
}

export type TaskProofPolicy = {
  required: boolean
  verifier?: string
  failure_state?: 'review' | 'blocked'
  allow_llm_fallback?: boolean
  max_llm_tokens?: number
  max_llm_cost_usd?: number
}

export type TaskEvidenceType =
  | 'test_result'
  | 'image'
  | 'log_excerpt'
  | 'pr_link'
  | 'release_tag'
  | 'command_output_summary'

export type TaskEvidence = {
  id: string
  type: TaskEvidenceType | string
  title?: string
  summary?: string
  url?: string
  command?: string
  path?: string
  status?: string
  proof_state?: 'reported' | 'pending' | 'passed' | 'failed' | 'stale' | string
  proof_origin?: 'worker_report' | 'independent_verifier' | 'legacy' | string
  reporter_id?: string
  verifier_id?: string
  verifier?: string
  environment?: Record<string, unknown>
  input?: Record<string, unknown>
  artifact_digests?: Array<Record<string, unknown> | string>
  subject_digest?: string
  rationale?: string
  observed_at?: string
  created_at?: string
  updated_at?: string
}

export type TaskVerificationResult = {
  command: string
  status: 'passed' | 'failed' | string
  exit_code: number
  timed_out?: boolean
  evidence_id: string
  summary?: string
  proof_state: string
  proof_origin: string
  verifier_id: string
}

export type TaskVerificationResponse = {
  ok: boolean
  task_id: string
  results: TaskVerificationResult[]
  plan?: SessionPlan
  contract?: TaskContract
  summary?: Record<string, number>
}

export type SessionTask = {
  id: string
  title: string
  status: string
  description?: string
  evidence?: TaskEvidence[]
}

export type SessionTasks = {
  plan?: SessionPlan
  contract?: TaskContract
  tasks: SessionTask[]
}

export type WorkLedgerState =
  | 'triage'
  | 'backlog'
  | 'todo'
  | 'ready'
  | 'running'
  | 'review'
  | 'blocked'
  | 'done'
  | 'cancelled'

export type WorkLedgerWork = {
  schema_version: number
  id: string
  workspace_id: string
  kind: string
  source?: string
  source_id?: string
  idempotency_key: string
  causation_id?: string
  parent_work_id?: string
  title: string
  objective?: string
  contract: Record<string, unknown> | null
  metadata: Record<string, unknown> | null
  state: WorkLedgerState
  priority: number
  actor_id: string
  version: number
  created_at: string
  updated_at: string
  completed_at?: string
}

export type WorkLedgerStep = {
  schema_version: number
  id: string
  workspace_id: string
  work_id: string
  parent_step_id?: string
  idempotency_key: string
  causation_id?: string
  title: string
  description?: string
  state: WorkLedgerState
  position: number
  actor_id: string
  version: number
  created_at: string
  updated_at: string
  completed_at?: string
}

export type WorkLedgerAttempt = {
  schema_version: number
  id: string
  workspace_id: string
  work_id: string
  step_id?: string
  idempotency_key: string
  causation_id?: string
  number: number
  adapter: string
  status: string
  actor_id: string
  input: unknown
  output: unknown
  error?: string
  started_at: string
  finished_at?: string
  created_at: string
  updated_at: string
}

export type WorkLedgerStepSchedulePolicy = {
  max_attempts: number
  retry_limit: number
  replan_limit: number
  decompose_limit: number
  max_iterations?: number
  max_tokens?: number
  max_cost_usd?: number
  escalation_state: 'review' | 'blocked'
}

export type WorkLedgerStepSchedule = {
  schema_version: number
  workspace_id: string
  work_id: string
  step_id: string
  policy: WorkLedgerStepSchedulePolicy
  lease_owner?: string
  lease_expires_at?: string
  last_heartbeat_at?: string
  active_attempt_id?: string
  attempt_count: number
  cycle_attempt_count: number
  consumed_iterations: number
  consumed_tokens: number
  consumed_cost_usd: number
  next_action: 'execute' | 'retry' | 'replan' | 'decompose'
  last_disposition?: 'done' | 'retry' | 'replan' | 'decompose' | 'review' | 'blocked'
  blocked_reason?: string
  human_resume_required: boolean
  updated_at: string
}

export type WorkLedgerEvent = {
  schema_version: number
  sequence: number
  id: string
  workspace_id: string
  work_id: string
  step_id?: string
  attempt_id?: string
  type: string
  from_state?: WorkLedgerState
  to_state?: WorkLedgerState
  actor_id: string
  causation_id?: string
  idempotency_key?: string
  payload: Record<string, unknown> | null
  created_at: string
}

export type WorkLedgerProof = {
  schema_version: number
  id: string
  workspace_id: string
  work_id: string
  step_id?: string
  attempt_id?: string
  idempotency_key: string
  causation_id?: string
  kind: string
  status: string
  origin: 'worker_report' | 'independent_verifier' | 'legacy' | string
  summary: string
  reporter_id?: string
  verifier_id?: string
  verifier?: string
  command?: string
  artifact_id?: string
  environment: Record<string, unknown>
  input: Record<string, unknown>
  artifact_digests: Array<Record<string, unknown> | string>
  subject_digest?: string
  rationale?: string
  actor_id: string
  observed_at?: string
  created_at: string
  updated_at: string
}

export type WorkLedgerArtifact = {
  schema_version: number
  id: string
  workspace_id: string
  work_id: string
  step_id?: string
  attempt_id?: string
  idempotency_key: string
  causation_id?: string
  kind: string
  name: string
  uri: string
  digest: string
  media_type?: string
  size_bytes: number
  actor_id: string
  created_at: string
}

export type WorkLedgerApproval = {
  schema_version: number
  id: string
  workspace_id: string
  work_id: string
  step_id?: string
  attempt_id?: string
  idempotency_key: string
  causation_id?: string
  authority: string
  status: string
  request: string
  reason?: string
  actor_id: string
  reviewer_id?: string
  expires_at?: string
  decided_at?: string
  created_at: string
  updated_at: string
}

export type WorkLedgerDependency = {
  workspace_id: string
  work_id: string
  step_id: string
  depends_on_id: string
  actor_id: string
  created_at: string
}

export type WorkLedgerProjection = {
  work: WorkLedgerWork
  steps: WorkLedgerStep[]
  schedules: WorkLedgerStepSchedule[]
  dependencies: WorkLedgerDependency[]
  attempts: WorkLedgerAttempt[]
  events: WorkLedgerEvent[]
  proofs: WorkLedgerProof[]
  artifacts: WorkLedgerArtifact[]
  approvals: WorkLedgerApproval[]
  capability_versions?: CapabilityVersion[]
  evaluation_runs?: EvaluationRun[]
  capability_outcomes?: CapabilityOutcome[]
}

export type WorkLedgerWorksResponse = {
  works: WorkLedgerWork[]
  limit: number
  offset: number
}

export type GitRemote = {
  name: string
  fetch_url?: string
  push_url?: string
}

export type GitStatusFile = {
  path: string
  old_path?: string
  index?: string
  worktree?: string
  status: string
  staged: boolean
  unstaged: boolean
  untracked?: boolean
}

export type GitStatus = {
  is_git: boolean
  root: string
  branch?: string
  head?: string
  upstream?: string
  remotes?: GitRemote[]
  files?: GitStatusFile[]
}

export type GitDiff = {
  is_git: boolean
  root: string
  path?: string
  staged: boolean
  hash?: string
  patch: string
}

export type GitCommitFile = {
  path: string
  old_path?: string
  status: string
  additions: number
  deletions: number
  binary?: boolean
}

export type GitCommitDetail = {
  is_git: boolean
  root: string
  hash: string
  short_hash: string
  author?: string
  email?: string
  date?: string
  parents?: string[]
  subject: string
  body?: string
  files: GitCommitFile[]
}

export type GitWorktree = {
  path: string
  head?: string
  branch?: string
  detached?: boolean
  locked?: boolean
  lock_reason?: string
  prunable?: boolean
  prune_reason?: string
  bare?: boolean
  current?: boolean
}

export type GitWorktreesResponse = {
  is_git: boolean
  root: string
  worktrees: GitWorktree[]
}

export type GitCommit = {
  hash: string
  short_hash: string
  author?: string
  date?: string
  subject: string
}

export type GitLogResponse = {
  is_git: boolean
  root: string
  commits: GitCommit[]
}

export type GitBranch = {
  name: string
  current?: boolean
  upstream?: string
  remote?: boolean
  head?: string
}

export type GitBranchesResponse = {
  is_git: boolean
  root: string
  branches: GitBranch[]
}

export type GitMutationPlan = {
  approval_id: string
  type: string
  created_at: string
  session_id?: string
  root: string
  action: string
  path?: string
  branch?: string
  message?: string
  reason?: string
  command: string
  destructive?: boolean
}

export type GlobalPlanItem = {
  session: Session
  plan: SessionPlan
  contract?: TaskContract
  tasks: SessionTask[]
  summary: Record<string, number>
  updated_at: string
  stale_completed?: boolean
}

export type GlobalPlansResponse = {
  items: GlobalPlanItem[]
  count: number
}

export type PlanArchiveItem = {
  id: string
  session_id?: string
  goal: string
  archived_at: string
  created_at?: string
  summary: string
}

export type PlanArchiveResponse = {
  items: PlanArchiveItem[]
  count: number
}

export type SessionWorkDirs = {
  work_dirs: string[]
  current_dir: string
}

export type SessionCwd = {
  current: string
  eligible: string[]
}

export type EffectiveConfigSource = 'base' | 'shared' | 'local'

export type SessionEffectiveConfigDiagnostic = {
  path: string
  severity: 'warn' | 'error'
  message: string
  file: string
}

export type SessionEffectiveConfig = {
  session_id: string
  cwd: string
  effective: {
    tool_config: {
      tools_enabled?: string[]
      tools_custom?: boolean
      tools_disabled?: string[]
      tools_allow_groups?: string[]
      tools_deny_groups?: string[]
      skills_enabled?: string[]
      skills_custom?: boolean
      commands_enabled?: string[]
      commands_custom?: boolean
      mcp_enabled?: string[]
      mcp_custom?: boolean
    }
    prompt_override: string
    mcp_servers_extra?: Array<{ name: string; command: string; args?: string[]; env?: Record<string, string> }>
    model_tier_override?: string
    // The session's .tars override only; absent means the global setting.
    claude_code_cli_permission_mode?: string
  }
  sources: Record<string, EffectiveConfigSource>
  diagnostics?: SessionEffectiveConfigDiagnostic[]
}

export type TelegramPairingEntry = {
  code: string
  user_id: number
  chat_id: string
  username?: string
  created_at: string
  expires_at: string
}

export type TelegramAllowedUser = {
  user_id: number
  chat_id: string
  username?: string
  approved_at: string
}

export type TelegramPairingsResponse = {
  dm_policy: string
  polling_enabled: boolean
  pending: TelegramPairingEntry[]
  allowed: TelegramAllowedUser[]
}

export type CodexRateLimitWindow = {
  used_percent: number
  window_minutes?: number
  reset_after_seconds?: number
}

export type CodexRateLimitSnapshot = {
  primary?: CodexRateLimitWindow
  secondary?: CodexRateLimitWindow
  raw_headers?: Record<string, string>
  captured_at: string
}

export type CodexUsageTier = {
  tier: string
  provider?: string
  model?: string
  snapshot?: CodexRateLimitSnapshot
}

export type CodexUsageResponse = {
  tiers: CodexUsageTier[]
}

// --- Focus mode (docs/decisions/focus-mode.md) ---
// Mirrors internal/focuspipeline's JSON.

// The development stages. Every stage runs with one of them as its kind; a
// template's own stages (a novel's "draft") keep their own id.
export type FocusStageKind = 'plan' | 'build' | 'review' | 'pr' | 'pr_review' | 'merge'
export type FocusStageId = FocusStageKind | (string & {})
export type FocusStageStatus = 'pending' | 'active' | 'done' | 'skipped' | 'blocked'
export type FocusCardKind = 'gate' | 'decision' | 'finding' | 'failure' | 'report' | 'change' | 'notice'
export type FocusCardState = 'unseen' | 'seen' | 'decided'
export type FocusGate = '' | 'plan' | 'triage' | 'pr' | 'merge' | 'blocked'
// retry and instruct answer only the blocked gate.
export type FocusGateAction = 'approve' | 'request_changes' | 'stop' | 'retry' | 'instruct' | 'skip_check'

export type FocusStage = {
  id: FocusStageId
  status: FocusStageStatus
  iteration: number
  limit?: number
  turns?: number
  // A template's stage: the behaviour it runs with (absent = its id) and
  // the template's name for it.
  kind?: FocusStageKind
  label?: string
  // A pipeline with bots: the stage's bot, and whether the server gave it
  // the built-in because no one named one.
  bot?: string
  bot_default?: boolean
}

// A pipeline's bot, as people see it.
export type FocusPipelineBot = { id: string; name: string; role?: string; tier?: string }
// Which bot ran a turn of a pipeline with bots, by the turn's id.
export type FocusTurnLogEntry = { turn_id: string; bot: string; stage: FocusStageId; iteration: number; at: string }

// stage is the work stage a task belongs to, in a template with several.
export type FocusPlanTask = { title: string; done: string; stage?: FocusStageId }

// A pipeline's shape (GET /v1/focus/templates): the built-in ones and the
// workspace's focus-templates/*.yaml.
export type FocusTemplateStage = {
  id: FocusStageId
  kind?: FocusStageKind
  label?: string
  // instructions replace the kind's default guidance for the stage's
  // turns; fix_instructions those of a review-kind stage's fix turn. Both
  // are absent on GET /v1/focus/templates' built-in list unless drafting
  // or editing a template (focus_template_edit.go).
  instructions?: string
  fix_instructions?: string
  // The bot that does the stage. Send it back as it came: leaving it out
  // removes the bot, which the server refuses unless it was confirmed.
  bot?: string
}
// One change to which bot does a stage. before is absent when it had none,
// after when it will have none.
export type FocusBotChange = {
  stage: string
  before?: string
  after?: string
  reason: 'added' | 'replaced' | 'cleared' | 'stage_removed' | 'kind_changed'
}
export type FocusTemplate = {
  id: string
  name: string
  description?: string
  stages: FocusTemplateStage[]
  // web_ui (the work is a web page) and blueprint (the plan is a blueprint)
  // are settings a draft keeps from the template it edits or copies. Send
  // them back as they came: saving a template without them turns them off.
  web_ui?: boolean
  blueprint?: boolean
  builtin: boolean
  source?: string
}
export type FocusTemplateList = {
  templates: FocusTemplate[]
  diagnostics: { source: string; error: string }[]
  // hub maps the id of each template installed from the TARS Hub to its
  // version; dir is the workspace focus-templates folder.
  hub?: Record<string, string>
  dir?: string
  // versions maps each user template's id to the version its current
  // content is; 0 when not recorded yet (focuspipeline/template_versions.go).
  versions?: Record<string, number>
  // The template a new task starts from when it names none.
  default?: string
}

// One template version's numbers, from the evidence of the ended tasks
// that ran it (GET /v1/focus/templates/{id}/versions).
export type FocusTemplateVersionStats = {
  version: number
  hash?: string
  tasks: number
  merged: number
  finished: number
  stopped: number
  goal_ended: number
  mean_retries: number
  criticals: number
}
// A recorded version of a template. A built-in template has one row per
// build it ran in (n 0, reason "builtin"); n 0 on a user template is the
// tasks from before versions were recorded.
export type FocusTemplateVersion = {
  n: number
  hash?: string
  at?: string
  reason?: 'saved' | 'restored' | 'found' | 'builtin' | 'proposal'
  restored_from?: number
  // The proposal a "proposal" version applied.
  proposal?: string
  current?: boolean
  stats?: FocusTemplateVersionStats
}
export type FocusTemplateVersions = {
  id: string
  builtin: boolean
  current: number
  hash: string
  versions: FocusTemplateVersion[]
}

// A proposed change to one stage's instructions (focus-first 3b,
// focuspipeline/template_proposal.go). before is the field's text when the
// proposal was made — the kind's default guidance when before_default.
export type FocusTemplateEdit = {
  stage: string
  field: 'instructions' | 'fix_instructions'
  before: string
  before_default?: boolean
  after: string
  evidence: string[]
  why?: string
  key: string
}
// A fact the server collected from an ended task (template_evidence.go).
export type FocusTemplateEvidenceItem = {
  id: string
  kind: string
  stage?: string
  card_id?: string
  count?: number
  command?: string
  exit_code?: number
  timed_out?: boolean
  check?: string
  title?: string
  decision?: string
  severity?: string
  text?: string
  by?: string
  critical?: string
  reason?: string
}
export type FocusTemplateProposalState = 'pending' | 'applied' | 'dismissed' | 'rolled_back'
export type FocusTemplateProposal = {
  id: string
  template_id: string
  base: { id: string; version: number; hash: string; builtin?: boolean }
  session_id: string
  goal?: string
  summary?: string
  edits: FocusTemplateEdit[]
  evidence: FocusTemplateEvidenceItem[]
  stats?: FocusTemplateVersionStats
  state: FocusTemplateProposalState
  created_at: string
  decided_at?: string
  decided_by?: 'desk' | 'auto'
  // The template the edits went into (a built-in's -custom copy), the
  // version they made, and the version a rollback restores.
  applied_to?: string
  applied_version?: number
  rollback_to?: number
  copied_from?: string
  edited?: boolean
  rolled_back_version?: number
}
export type FocusTemplateProposals = {
  // Newest first.
  proposals: FocusTemplateProposal[]
  // Pending proposals by template id; templates that apply by themselves;
  // the template a new task starts from when it names none.
  pending: Record<string, number>
  auto: Record<string, boolean>
  default: string
}
export type FocusTemplateProposalApplied = {
  proposal: FocusTemplateProposal
  template: FocusTemplate
  version: FocusTemplateVersion
  // The edits went into a new copy of a built-in template.
  copied?: boolean
}

// AI-assisted template editing (natural language → draft → PUT/DELETE,
// internal/tarsserver/focus_template_edit.go). The draft route never
// writes a file; the console shows the proposal and asks the user to save
// or delete it.
export type FocusTemplateDraftRequest = {
  request: string
  // The template being edited or deleted; absent asks for a new one.
  base_id?: string
  // A previous draft response's template, for a follow-up refinement
  // ("tighten the review stage") instead of starting over from base_id.
  draft?: FocusTemplate
}
export type FocusTemplateDraftResponse = {
  action: 'save' | 'delete'
  template?: FocusTemplate
  // The template a "save" replaces (base_id, unless that was a built-in
  // template — see copied_from_builtin) or a "delete" removes.
  original_id?: string
  summary?: string
  warnings?: string[]
  // True when base_id named a built-in template: the draft is a new,
  // separate template rather than a replacement of the built-in one.
  copied_from_builtin?: boolean
  // What saving or deleting would do to the stages' bots, and the saved
  // template it was worked out from. The person confirms the changes, and
  // the save sends both back. Absent when no bot changes.
  bot_changes?: FocusBotChange[]
  base_version?: string
}

// Goal mode: the server decides every gate and pushes the pipeline to its
// end; pushes of max_pushes are the retries it has spent.
export type FocusGoalMode = {
  enabled: boolean
  pushes: number
  max_pushes: number
  decisions?: number
  started_at?: string
  ended_at?: string
  end_reason?: 'finished' | 'stopped' | 'exhausted' | 'pr_closed' | 'e2e_failed' | 'usage_limit' | 'bot_unavailable' | 'bot_session_missing' | 'repeated_question' | 'no_progress' | 'cancelled' | 'disabled'
  // Held at a critical stop (the pipeline's `critical`): on, deciding
  // nothing until it is answered.
  held?: boolean
  // When goal mode retries by itself after a subscription's usage limit.
  resume_at?: string
  // Why that limit is waited out instead of handed to another
  // subscription, when the limit handoff is on (focus v3 phase 2).
  limit_note?: string
}

// A critical stop's three lines in one language, written by the server:
// what stopped, why, and the answers' button labels in `actions` order.
export type FocusCriticalLines = { what: string; why: string; labels: string[] }
export type FocusCriticalAction = 'instruct' | 'retry' | 'approve' | 'stop'

// The one thing a held pipeline waits on a person for (critical.go).
export type FocusCritical = {
  kind: 'repetition' | 'pr_closed' | 'no_means' | 'spend_limit' | 'unchecked_merge' | 'irreversible' | 'secret' | 'checker' | string
  reason: string
  actions: FocusCriticalAction[]
  card_id?: string
  at: string
  text?: { en: FocusCriticalLines; ko: FocusCriticalLines }
  notified_at?: string
}

export type FocusPlan = {
  goal: string
  tasks: FocusPlanTask[]
  stages: FocusStageId[]
  verify: string[]
  e2e?: string[]
  // Shell commands the server runs before and after the e2e goals.
  e2e_setup?: string[]
  e2e_teardown?: string[]
  limits?: Record<string, number>
  // The blueprint (focuspipeline/blueprint.go), only on a template marked
  // blueprint (webapp): checks in plain words with the verify command each
  // stands for, rough screen sketches, what is kept and what is left out.
  checks?: FocusPlanCheck[]
  screens?: FocusPlanScreen[]
  saved?: string[]
  not_now?: string[]
  // The visual plan (focuspipeline/visual_plan.go), only on a pipeline
  // that asked for one: Mermaid source. A wireframe uses screens above.
  diagram?: string
}

export type FocusPlanCheck = { label: string; command: string }
// kind is one of heading, text, field, button, list, image, link.
export type FocusScreenPart = { kind: string; text?: string }
export type FocusPlanScreen = { name: string; line?: string; parts?: FocusScreenPart[] }
// A blueprint check with its latest result: the verification result of its
// command. check is the CHECK FAILED block the command printed.
export type FocusCheckResult = {
  label: string
  command: string
  state: 'not_run' | 'passed' | 'failed'
  timed_out?: boolean
  check?: { screen?: string; expected: string; seen: string }
  at?: string
}

// you_decide: the server marks a blueprint question to offer "you decide"
// besides its options (lib/easy.ts EASY_YOU_DECIDE is that answer).
export type FocusDecision = { id: string; question: string; options: string[]; you_decide?: boolean }
export type FocusReport = { summary: string; decisions?: FocusDecision[]; risks?: string[]; tasks_done?: boolean }

// One verification command's outcome, and a failure card's payload (P2).
// skipped is an end-to-end goal (computer_use) that never ran at all — no
// backend or driver configured — rather than one that ran and failed; it
// counts as passed.
export type FocusVerificationResult = { command: string; exit_code: number; passed: boolean; timed_out?: boolean; excerpt?: string; skipped?: boolean }
// FocusVerifyWait is a verification waiting its turn on this machine:
// behind verifications are queued ahead of it, or outside says a
// console-e2e run outside TARS holds the machine-wide lock.
export type FocusVerifyWait = {
  since: string
  behind: number
  outside?: boolean
  outside_pid?: number
}

export type FocusFailure = {
  command: string
  exit_code: number
  timed_out?: boolean
  excerpt?: string
  iteration: number
  results?: FocusVerificationResult[]
}
// The blocked gate card's payload: why the build loop stopped.
export type FocusBlocked = {
  reason: 'limit' | 'repeated' | 'no_progress' | 'interrupted' | 'turn_failed' | string
  iteration: number
  limit: number
  failure?: FocusFailure
  // interrupted / turn_failed: the turn that was owed, or the verification
  // that was running, and the error that ended a failed turn.
  prompt?: string
  verify?: boolean
  // interrupted: the second opinion review the round waited for.
  second_opinion?: boolean
  error?: string
  // turn_failed: the provider's usage limit refused the turn, and when it
  // comes back — in the provider's words, or as a time.
  usage_limit?: boolean
  resets?: string
  resets_at?: string
  // A bot's turn: its engine could not be used, its own conversation is
  // gone (the bot), or a started attempt was cut off.
  bot_unavailable?: boolean
  bot_session_missing?: string
  attempt?: string
  // pr_fix_limit: how many of the held round's findings are the developer's.
  developer_findings?: number
}
// excerpt: the diff around file:line since the pipeline's base commit, set
// by the server (P3). key and url are set on findings from the PR's checks
// and comments, trusted on comments by the PR author or a collaborator (P4).
export type FocusFinding = {
  id: string
  severity: string
  file: string
  line: number
  title: string
  scenario: string
  excerpt?: string
  key?: string
  url?: string
  trusted?: boolean
  // 'developer' on a finding the developer added (POST …/findings),
  // 'second_opinion' on one the second opinion review reported.
  source?: string
  // The other reviews that reported it too ('second_opinion').
  confirmed_by?: string[]
}

// POST /v1/focus/pipelines/{id}/findings: the developer's own finding.
// decision 'fix' adds it decided; absent, it is decided on its card.
export type FocusFindingInput = {
  title: string
  scenario?: string
  file?: string
  line?: number
  severity?: string
  decision?: 'fix'
}

// The review loop's round (P3): the finding cards of the open triage gate
// (or, while none is open, the developer's findings waiting for the next),
// whether a fix turn is owed, whether fixes landed this round, and the
// round's verification failures.
// second_opinion_owed: the round waits for its second opinion review.
export type FocusReviewState = { triage?: string[]; fixing?: boolean; fixed?: boolean; failures?: number; second_opinion_owed?: boolean }
// The opt-in second opinion review: its tier, its hidden worker session, and
// the review-kind stages whose first round already had one.
export type FocusSecondOpinion = { tier: string; session_id?: string; done?: FocusStageId[] }
export type FocusPRDraft = { title: string; body: string }

// A change card's payload: one file of a turn's checkpoint diff. The console
// builds these from /v1/admin/sessions/{id}/checkpoints; the server has none.
export type FocusChangePayload = {
  turn_id: string
  path: string
  status: string
  additions: number
  deletions: number
  binary?: boolean
  patch?: string
}

// A change card's payload (U1): one turn's checkpoint diff, every file of
// it, shown one file at a time and acknowledged together.
export type FocusChangeTurnPayload = {
  turn_id: string
  additions: number
  deletions: number
  files: FocusChangePayload[]
}

export type FocusCard = {
  id: string
  kind: FocusCardKind
  stage: FocusStageId
  // 1-based count of user messages when the card's turn completed; 0 when
  // it came from no turn.
  turn: number
  title: string
  payload?: unknown
  state: FocusCardState
  decision?: string
  created_at: string
  // Where and when the developer decided it: 'phone', 'desk' or 'goal'.
  decided_by?: 'phone' | 'desk' | 'goal'
  decided_at?: string
  // The bot whose turn added the card; turn is then that bot's own turn.
  bot?: string
  // The developer took the decision back (POST …/reopen): the decision
  // stays, these say who and when. reopens, on a finding, is the reversed
  // card whose new decision this one carries.
  reversed_by?: 'phone' | 'desk' | 'goal'
  reversed_at?: string
  reopens?: string
  // What the developer said about the card; each went with the next turn.
  notes?: FocusCardNote[]
}

export type FocusCardNote = { note: string; by?: string; at: string }

// Why the server refuses to take a decided card back (CanReopen).
export type FocusReopenReason =
  | 'not_found' | 'not_decided' | 'already_reversed' | 'not_active' | 'not_a_decision'
  | 'stage_passed' | 'fix_sent' | 'gate_open' | 'pr_opened' | 'merged' | 'note_required'

// The PR stages (P4): the latest gh probe's checks, normalized by the server.
export type FocusPRCheckState = 'pass' | 'fail' | 'pending' | 'skipped'
export type FocusPRCheck = { name: string; state: FocusPRCheckState; url?: string; started_at?: string }
export type FocusPRInfo = {
  number: number
  url: string
  state: string
  merge_state?: string
  checks?: FocusPRCheck[]
  head_oid?: string
  head_ref?: string
  head_since?: string
  no_ci?: boolean
}
// How a finished pipeline's session worktree ended, as the server recorded it.
export type FocusWorktreeEnd = { action: 'discard' | 'keep' | 'none' | 'left'; reason?: string }
export type FocusCICounts = { passed: number; failed: number; pending: number }
// The G4 merge gate card's payload: facts only.
export type FocusMergeSummary = {
  pr?: FocusPRInfo
  title?: string
  checks: FocusCICounts
  fixed: number
  dismissed: number
  undecided: number
  merge_state?: string
  // Findings goal mode itself dismissed, in any stage; absent when none.
  goal_dismissed?: number
}

// A note the developer sent while a turn ran (POST …/instruct): it rides on
// the next turn the pipeline sends. cut says the turn was stopped for it.
export type FocusQueuedNote = {
  note: string
  card_id?: string
  by?: string
  cut?: boolean
  at: string
}

export type FocusInstructWhen = 'after_turn' | 'now'

// One development memory a pipeline's first turn was given
// (GET /v1/focus/pipelines/{id}/memory). sessions is the number of
// sessions behind it, or of repositories for a developer memory.
export type FocusMemoryItem = {
  id: string
  kind: string
  text: string
  sessions: number
  last_seen: string
}

export type FocusMemoryList = { items: FocusMemoryItem[] }

export type FocusPipeline = {
  version: number
  session_id: string
  goal: string
  stages: FocusStage[]
  current: FocusStageId
  plan?: FocusPlan
  open_gate?: FocusGate
  cards: FocusCard[]
  pr?: FocusPRInfo
  // The draft G3 approved and what the pipeline waits for after a write
  // turn: the PR to appear, a fix to be pushed, the merge.
  pr_draft?: FocusPRDraft
  pr_wait?: 'open' | 'fix' | 'merge'
  // The latest probe's error while gh cannot run; cleared by a probe that runs.
  pr_unavailable?: string
  // The turn the server owes the pipeline (sent, not yet completed).
  pending_turn?: string
  worktree_end?: FocusWorktreeEnd
  // Set once the person archived the task (focus_task_cleanup.go).
  archived_at?: string
  tasks_done?: boolean
  awaiting_verification?: boolean
  // Set while the verification waits for this machine's verification slot
  // (one at a time, focus.max_verifying) or for a console-e2e run outside
  // TARS (focus_verify_slot.go).
  verify_waiting?: FocusVerifyWait
  last_failure?: FocusFailure
  // The commit the review diff starts from, and the review round (P3).
  base_commit?: string
  review?: FocusReviewState
  // The hidden Q&A session (ADR §8) and, per card id, its turns about it.
  qa_session_id?: string
  qa_turns?: Record<string, number[]>
  updated_at: string
  // Set once the pipeline runs to its end.
  finished_at?: string
  // 'release' for a pipeline started from the release train.
  kind?: string
  // The first turn when it says more than the goal.
  kickoff?: string
  // The template the stages came from; absent is the development one.
  template?: string
  // True when the pipeline opted in to end-to-end goals (computer use).
  e2e_enabled?: boolean
  // 'regular' when the delegated checks run in Aside's regular, signed-in
  // window; absent for an incognito window.
  e2e_window?: 'regular'
  goal_mode?: FocusGoalMode
  // Critical stops: the opt-in, and the stop goal mode is held at.
  critical_stops?: boolean
  critical?: FocusCritical
  // What the developer said while a turn ran, waiting for the next turn.
  queued_notes?: FocusQueuedNote[]
  // For each decided card the server read: "" when it can be taken back
  // now, else why not. Computed on every read, never stored.
  reopen?: Record<string, FocusReopenReason | ''>
  second_opinion?: FocusSecondOpinion
  // The visual plan the task asked for; absent when it asked for none.
  visual_plan?: 'wireframe' | 'diagram'
  // The harness proposal (tars#1291): the opt-in and how it ended, and on a
  // pipeline that is itself a proposal, where it came from.
  harness?: FocusHarnessOptIn
  harness_from?: { session_id: string; repo: string }
  // Verify promotion (tars#1292): the opt-in and how it ended.
  verify_promotion?: FocusPromotionOptIn
  // The repository's default verify (.tars/verify.json), carried into every plan.
  repo_verify?: string[]
  // The execution tier (tars#1293): build and fix turns run on it, and the
  // label the execution tier report groups by.
  exec_tier?: FocusExecTier
  // The focus chat the task was made from (its session id).
  from_chat?: string
  // The development memories the server put on the first turn (ids).
  memory_used?: string[]
  // A blueprint pipeline (webapp) and its checks' latest results.
  blueprint?: boolean
  check_results?: FocusCheckResult[]
  // A pipeline with bots: its bots, the bot the owed turn goes to, and which
  // bot ran each of the newest turns.
  bots?: FocusPipelineBot[]
  worker?: string
  turn_log?: FocusTurnLogEntry[]
  // The engine the task runs on by ref (focus v3; absent on Auto), every
  // switch between engines, and a person's handoff waiting for its stage
  // boundary or what became of it.
  engine?: FocusEngineChoice
  engine_log?: FocusEngineSwitch[]
  engine_reservation?: FocusEngineReservation
  // The automatic switch to a second engine, which works while its stage is
  // current.
  engine_switched?: FocusEngineSwitch & { to_tier?: string }
}

export type FocusEngineChoice = { ref: string; session_ref: string; gen?: number; source: 'task' | 'default' | string; at: string }

export type FocusEngineSwitch = {
  kind?: 'stuck' | 'manual' | 'limit' | string
  reason?: string
  from?: string
  to?: string
  from_ref?: string
  to_ref?: string
  gen?: number
  stage?: string
  at?: string
}

export type FocusEngineReservationState = 'reserved' | 'applying' | 'applied' | 'cancelled' | 'ended' | 'failed'

export type FocusEngineReservation = {
  request_id: string
  expect_gen: number
  to: string
  state: FocusEngineReservationState
  stage: string
  at: string
  gen?: number
  reason?: string
  done_at?: string
}

// A registered engine (GET /v1/focus/engines): a connection and a model,
// addressed by ref.
export type FocusEngine = {
  ref: string
  label?: string
  provider: string
  kind: string
  vendor: string
  model: string
  tiers?: string[]
  context_window?: number
  max_tokens?: number
  selectable: boolean
  reason?: string
}

export type FocusEngineList = {
  engines: FocusEngine[]
  defaults: { dev?: string; chat?: string }
  default_problems?: { dev?: string; chat?: string }
}

// outcome: proposed | no_candidates | no_checks | failed | unavailable; absent until it ran.
export type FocusPromotionOptIn = { repo: string; outcome?: string; proposal?: string; at?: string }

// lessons: adopted harness lessons in the repository's library at creation.
export type FocusExecTier = { tier: string; repo?: string; lessons?: number; at: string }

// outcome: proposed | no_evidence | no_edits | failed | unavailable; absent until it ran.
export type FocusHarnessOptIn = { repo: string; outcome?: string; proposal?: string; at?: string }

export type FocusListItem = {
  session_id: string
  title: string
  goal: string
  current: FocusStageId
  open_gate: FocusGate
  needs_input: number
  updated_at: string
  current_label?: string
  template?: string
  goal_mode?: boolean
  // What waits on the developer, by the phone alert's rule: the open gate
  // and the undecided decision and finding cards. Absent only from servers
  // before the phone inbox.
  waiting?: { gate?: FocusGate; cards: number }
  // The hidden Q&A session, whose queued tool calls belong to this pipeline.
  qa_session_id?: string
  // active | blocked | stopped | finished, by lib/focus pipelinePhase's
  // rule. Absent from servers before the phone's pipeline list.
  phase?: 'active' | 'blocked' | 'stopped' | 'finished'
  // The critical stop goal mode is held at.
  critical?: FocusCritical
  // The pull request the task found, with its latest check counts. Absent
  // before one is found, and from servers before focus-first phase 2.
  pr?: { number: number; url?: string; state?: string; checks: { passed: number; failed: number; pending: number } }
  // What a task the queue started does with a running slot; absent for
  // a task created without the queue.
  slot?: FocusSlot
  // Set on an archived task (listed with ?archived=1).
  archived_at?: string
  // What the board's card names as the task's engine: its engine ref, else
  // its execution tier; absent is Auto.
  engine?: string
}

// Archiving or deleting a focus task (GET …/cleanup-plan): what it removes,
// what it keeps and why, and the warnings. Acting needs the plan's token.
export type FocusCleanupAction = 'archive' | 'delete'
export type FocusCleanupItem = {
  id: string
  kind: 'worktree' | 'local_branch' | 'remote_branch' | 'temp_dir' | 'artifacts' | string
  target: string
  detail?: string
  skip?: string
}
export type FocusCleanupPlan = {
  action: FocusCleanupAction
  items: FocusCleanupItem[]
  warnings?: { code: string; detail: string }[]
  needs_force?: boolean
  token: string
}
export type FocusCleanupResult = { id: string; kind: string; target: string; status: 'done' | 'failed'; error?: string }
export type FocusCleanupOutcome = { results: FocusCleanupResult[]; deleted?: boolean; pipeline?: FocusPipeline }

// GET /v1/focus/answer-report: gate and card answers by where they were
// given, since a time. Only answers that recorded a source count.
export type FocusAnswerCounts = { phone: number; desk: number; goal: number }
export type FocusAnswerReport = {
  since: string
  gates: FocusAnswerCounts
  cards: FocusAnswerCounts
  pipelines: number
  phone_pipelines: number
}

// The release train (GET /v1/focus/release-train): pipelines finished since
// the latest v* tag of their repository. last_tag/since are missing when the
// repository has no release tag yet.
export type ReleaseTrainItem = {
  session_id: string
  title: string
  goal: string
  pr?: FocusPRInfo
  finished_at: string
  updated_at: string
}

export type ReleaseTrainGroup = {
  repo: string
  last_tag?: string
  since?: string
  // Fetching tags from the remote failed: a newer release tag may be missing.
  tags_stale?: boolean
  // The session of a release pipeline still running for this repository.
  active_release?: string
  items: ReleaseTrainItem[]
}

export type ReleaseTrain = { groups: ReleaseTrainGroup[] }

// Every mutating focus route answers this; next_prompt is the turn the
// server started for it ('' when none), shown, never sent by the console
// (P2). conflict marks a 409, whose pipeline is the server's current state.
export type FocusActionResult = {
  pipeline: FocusPipeline
  next_prompt: string
  warning?: string
  conflict?: boolean
}

// POST /v1/focus/pipelines/{id}/qa: the question runs as Q&A turn `turn`
// of the hidden session.
export type FocusQAResult = { qa_session_id: string; turn: number }

export type LocalEmbedAction = 'install' | 'remove' | 'remove-all' | 'enable' | 'disable' | 'reindex' | 'cancel'

export interface LocalEmbedState {
  enabled: boolean
  restart_required: boolean
  reindex_pending: number
  status: {
    model: string
    base_url: string
    dir: string
    uv_path?: string
    env_ready: boolean
    model_installed: boolean
    model_bytes: number
    running: boolean
    running_model?: string
  }
  job?: {
    action: string
    running: boolean
    error?: string
    log?: string[]
    done?: number
    total?: number
  }
}

// --- The focus task queue (focus-first phase 6) ---
export type FocusSlot = 'running' | 'waiting_slot' | 'waiting_facts' | 'held' | 'done'

export type FocusQueueItem = {
  id: string
  state: 'queued' | 'failed'
  // 1 = next to start; absent for a task that failed to start.
  position?: number
  goal: string
  title: string
  cwd: string
  template?: string
  queued_at: string
  error?: string
}

export type FocusQueue = {
  max_running: number
  // Tasks the queue started that hold a slot, and those waiting for one.
  running: number
  waiting_slot: number
  resting_limit: boolean
  entries: FocusQueueItem[]
}

// POST /v1/focus/queue: started at once (as creating a task answers) or
// queued.
export type FocusQueueAddResult = {
  queued: boolean
  queue_id: string
  session_id?: string
  pipeline?: FocusPipeline
  entry?: FocusQueueItem
}

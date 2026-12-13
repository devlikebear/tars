# LLM Provider Capability Matrix

How each `internal/llm` provider handles the fields in `llm.ChatOptions`. Caller-side reference so you don't have to grep the wire-format converter to know whether a knob takes effect.

> **Source of truth: `internal/llm/capabilities.go`.** That file declares what each provider supports, and the conformance suite in `conformance_test.go` verifies each declaration against real client behavior with a stub transport. A wrong declaration is a failing test, not a stale table.
>
> This page stays hand-written because it carries the *wire-level* detail — exact JSON shapes, error codes, CLI flags — that a boolean matrix cannot. Where the two disagree, `capabilities.go` and its tests win.
>
> Requesting a capability a provider does not declare now produces a warning at provider construction naming the setting and the provider (`reportUnsupportedCapabilities`). Nothing is dropped in silence any more.

## Providers

| Alias (`kind`)    | Wire API                   | File                                |
|-------------------|----------------------------|-------------------------------------|
| `anthropic`       | Anthropic Messages         | `anthropic.go`                      |
| `openai`          | OpenAI Chat Completions    | `openai_compat_client.go`           |
| `kimi`            | OpenAI Chat Completions    | `openai_compat_client.go` (label)   |
| `openai-codex`    | OpenAI Responses           | `openai_codex_client.go`            |
| `gemini`          | Gemini OpenAI-compat       | `openai_compat_client.go` (label)   |
| `gemini-native`   | Google Gemini REST         | `gemini_native*.go`                 |
| `claude-code-cli` | local `claude` CLI         | `claude_code_cli.go`                |
| `antigravity-cli` | local `agy` CLI            | `antigravity_cli.go`                |
| `antigravity-acp` | local `agy acp` (ACP)      | `antigravity_acp.go`                |

## ChatOptions × Provider

| Field                        | anthropic | openai | kimi  | openai-codex | gemini (compat) | gemini-native | claude-code-cli | antigravity-cli |
|------------------------------|-----------|--------|------|--------------|-----------------|---------------|-----------------|-----------------|
| `OnDelta` (streaming)        | ✅        | ✅     | ✅   | ✅           | ✅              | ✅            | ✅              | ✅ |
| `Tools`                      | ✅        | ✅     | ✅   | ✅           | ✅              | ✅            | ❌ (silent)     | ❌ (silent) |
| `ToolChoice` auto/none/required | ✅     | ✅     | ✅   | ✅           | ✅              | ✅            | ❌ (silent)     | ❌ (silent) |
| `ToolChoice` specific        | ✅        | ✅     | ✅   | ✅           | ✅              | ✅            | ❌ (silent)     | ❌ (silent) |
| `ResponseFormat` text        | ✅ (default) | ✅  | ✅   | ✅           | ✅              | ❌ (silent)   | ❌ (silent)     | ✅ (default) |
| `ResponseFormat` json_object | ❌ (silent) | ✅  | ✅   | ✅           | ✅              | ❌ (silent)   | ❌ (silent)     | ❌ (silent) |
| `ResponseFormat` json_schema | ❌ (silent) | ✅  | ✅   | ✅           | ✅              | ❌ (silent)   | ❌ (silent)     | ✅ `--json-schema` |
| `ReasoningEffort`            | ✅⁴       | ✅     | ✅⁵  | ❌ (dropped)⁶ | ❌ (warned)    | partial¹      | ❌ (warned)     | ✅ `--effort` |
| `ThinkingBudget`             | ✅⁴       | ❌     | ❌   | ❌           | ❌              | ✅            | ❌ (silent)     | ❌ (silent) |
| `ServiceTier`                | ❌ (warned) | ✅  | ✅⁵  | ❌ (dropped)⁶ | ❌ (warned)    | ❌ (warned)   | ❌ (warned)     | ❌ (warned) |
| `ResumeSessionID`            | ❌ (silent) | ❌  | ❌   | ❌           | ❌              | ❌            | ✅ `--resume`   | ✅ `--conversation` |
| `ClaudeCodeMCPServers`       | ❌ (silent) | ❌  | ❌   | ❌           | ❌              | ❌            | ✅ temporary config | ❌ (silent) |
| `ClaudeCodePermissionMode`   | ❌ (silent) | ❌  | ❌   | ❌           | ❌              | ❌            | ✅ validated mode | ❌ (silent) |
| `ClaudeCodeSkills`           | ❌ (silent) | ❌  | ❌   | ❌           | ❌              | ❌            | ✅ temporary plugin | ❌ (silent) |
| `ClaudeCodePermissionDeny`   | ❌ (silent) | ❌  | ❌   | ❌           | ❌              | ❌            | ✅ tightening-only settings | ❌ (silent) |
| `ClaudeCodeHarness`          | ❌ (silent) | ❌  | ❌   | ❌           | ❌              | ❌            | ✅ safe/tool/budget controls | ❌ (silent) |
| `ContentBlocks` text         | ✅        | ✅     | ✅   | ✅           | ✅              | ✅            | ❌               | ❌ |
| `ContentBlocks` image        | ✅        | ✅     | ✅   | ✅           | ✅              | ✅            | ❌               | ❌ |
| `ContentBlocks` document/PDF | ✅        | ⛔ error² | ⛔ error² | ⛔ error²  | ⛔ error²       | partial³      | ❌ (silent)     | ❌ (silent) |

¹ Gemini-native maps `ReasoningEffort` to `thinkingBudget` heuristically; explicit `ThinkingBudget` overrides.
² Returns a `pdf_unsupported_by_provider` ProviderError at build time (RF-046). Convert PDFs to text/images before sending.
³ Gemini-native accepts inline base64 PDFs but currently has no caching path — large PDFs are re-uploaded each turn.
⁴ Anthropic renders reasoning depth by model generation (#943): adaptive-thinking models take `output_config.effort`, budget-generation models take `thinking.budget_tokens`. `ThinkingBudget` is rejected at config-resolve time on an adaptive model — it cannot be expressed there.
⁵ Kimi drops both on tool-calling turns; the Moonshot endpoint rejects the pair alongside `tools`.
⁶ `openai-codex` is constructed with `DefaultClientConfig()` in `NewProvider`, which discards `MaxTokens`, `ReasoningEffort`, `ServiceTier`, and `BetaFeatures` before they reach the client — the codex client implements `reasoning_effort` and `service_tier`, but nothing hands them to it. Declared unsupported so the settings warn rather than vanish; wiring the tier's knobs through is separate work, tracked outside this epic.

"(warned)" means the setting is accepted by config, found unsupported at provider construction, and logged — see `reportUnsupportedCapabilities`. "(silent)" marks the fields that still have no capability entry because they are provider-specific request plumbing rather than portable knobs.

## Adding a provider

1. Add the construction case to `NewProvider` in `internal/llm/provider.go`.
2. Add a `providerCapabilities` entry in `internal/llm/capabilities.go`. **This is not optional** — `TestEveryProviderKindDeclaresCapabilities` fails the build for a constructible kind with no declaration, and for a declaration naming a kind that cannot be built.
3. If the provider speaks HTTP, add a `conformanceProvider` row to `conformanceProviders()` in `conformance_test.go` with its chat path, base-URL suffix, and three canned response bodies (plain, tool call, usage). The whole scenario table then runs against it.
4. Run the suite. Declarations are verified against real behavior, so a capability you claimed but did not implement fails immediately — as does one you implemented but did not declare (`TestConformance_ServiceTierReachesTheRequestOnlyWhereDeclared` checks both directions).

CLI-backed providers are declared but not run through the scenario table: driving them needs a process stub, and `internal/llm` must stay Windows-clean. Cover their conversion logic with pure-function tests instead, the way `antigravity_cli_test.go` parses its NDJSON stream without a subprocess.

The suite makes no network calls. Live tests live behind `//go:build integration` and skip without credentials.

## Wire format details

### `ToolChoice` specific tool name

| Provider     | Wire shape                                                      |
|--------------|-----------------------------------------------------------------|
| anthropic    | `{"type":"tool","name":"<n>"}`                                  |
| openai (Chat)| `{"type":"function","function":{"name":"<n>"}}`                 |
| kimi (Chat)  | `{"type":"function","function":{"name":"<n>"}}`                 |
| openai-codex | `{"type":"function","function":{"name":"<n>"}}` (Responses API) |
| gemini-native| `functionCallingConfig.{mode:"ANY", allowedFunctionNames:["<n>"]}` |

### `ResponseFormat` json_schema

| Provider     | Wire shape                                                      |
|--------------|-----------------------------------------------------------------|
| openai (Chat)| `response_format: {type:"json_schema", json_schema:{name,schema,strict}}` |
| kimi (Chat)  | `response_format: {type:"json_schema", json_schema:{name,schema,strict}}` |
| openai-codex | `text.format: {type:"json_schema", name, schema, strict}` (Responses API flattens) |
| antigravity-cli | `--json-schema '<schema>'` (applies to terminal `result`) |

The two OpenAI surfaces use different envelopes — `internal/llm` exposes a single `ResponseFormat` struct and each client serializes accordingly.

### Claude Code working directory and sessions

- **The CLI runs in the session's directory.** A chat turn passes the session's current directory as `ChatOptions.WorkDir`, which becomes the process working directory. Claude Code therefore reads that project's `CLAUDE.md`, `.claude/settings.json` (hooks included), and `.mcp.json`, just as running `claude` there would. The configured workspace stays reachable through `--add-dir`. Calls without a `WorkDir` still run in the workspace.
- **Chat turns save their session.** A fresh call normally runs with `--no-session-persistence`, so one-shot calls leave nothing in `~/.claude`. That also left nothing to resume: before this change, every chat's second turn failed its `--resume` with "No conversation found". Chat turns now set `ChatOptions.PersistSession`, so the fresh call saves its session.
- **A missing session falls back to a fresh one.** If `--resume` still finds nothing, the provider does not retry the resume. That happens with a session saved before this change, or one Claude Code cleaned up. The provider starts a fresh session with the whole transcript instead, and the caller stores the new session ID.
- **A changed directory does not force a fresh session.** Resuming works from a different directory (checked with Claude Code 2.1.270).

### Claude Code execution-harness controls

Normal `claude-code-cli` chat keeps the existing session MCP, skill, permission,
and resume behavior. `ClaudeCodeHarness` is a separate caller-only control used
by the Execution Plane. It can enable safe mode, strict MCP discovery, Chrome
disablement, an isolated child environment, explicit tool/allow lists, and
turn/USD limits; it cannot inject arbitrary arguments, environment variables,
settings, plugins, MCP servers, or credentials. Stream result events also map
`num_turns` and `total_cost_usd` into `ChatResponse.Turns` and
`ChatResponse.Usage.CostUSD` so the durable scheduler can enforce and report
actual usage.

### Antigravity CLI

`antigravity-cli` shells out to a locally installed `agy` the same way
`claude-code-cli` shells out to `claude`, via
`agy --output-format stream-json --print <text>`.

**Minimum CLI version: 1.1.12.** `stream-json` itself arrived in 1.1.8, but the
`tool_info` object this provider reads for the tool audit trail and the
`cache_read_tokens` field it maps into `llm.Usage` were both added in 1.1.12.
On 1.1.8-1.1.11 the turn still succeeds but those two lose their data
silently. Verified end to end against 1.1.13.

- **No credential passes through TARS.** `agy` owns its Google login and reads
  cached credentials from the system keyring. Authenticate once in an
  interactive `agy` session before using this provider. The kind takes no
  `api_key` and no `base_url`.
- **Model selection is explicit.** Use a slug reported by `agy models` in each
  TARS tier. TARS does not hard-code a default slug because the available set
  changes with the account and CLI release.
- **No system-prompt flag.** System messages are folded into a leading prompt
  block. On resumed turns that block and the old transcript are not replayed.
- **Resumable sessions.** The stream's `conversation_id` becomes
  `ChatResponse.SessionID`; subsequent turns pass it through
  `--conversation`, avoiding transcript replay.
- **Execution mode fails safe.** `AGY_CLI_MODE` may select `accept-edits` or
  `plan`. Unknown values omit `--mode`, leaving the CLI's own permission policy
  in force. TARS deliberately exposes no path to
  `--dangerously-skip-permissions`.
- **Tools are the CLI's, not TARS'.** `ChatOptions.Tools` and `ToolChoice` are
  ignored. Calls already executed by `agy` are reported on
  `ChatResponse.ProviderExecutedTools` for audit only and are never
  re-dispatched through TARS. The effective file/command authority comes from
  the user's Antigravity permission settings.
- **Structured output and reasoning.** `ResponseFormat` `json_schema` maps to
  `--json-schema`; `ReasoningEffort` maps to `--effort low|medium|high`.
- **Usage** comes from the terminal result's `usage` object. Input, output, and
  cache-read tokens map into `llm.Usage`; `thinking_tokens` and `total_tokens`
  have no provider-neutral destination today. The CLI reports no cost, so
  `Usage.CostUSD` stays 0.
- `AGY_CLI_PATH`, `AGY_CLI_TIMEOUT`, and `AGY_CLI_MODE` are the provider's
  environment overrides.

### Antigravity ACP

`antigravity-acp` is the same `agy` and the same Google sign-in as
`antigravity-cli`, reached through the CLI's Agent Client Protocol server
(`agy acp`, JSON-RPC over stdin and stdout) instead of `--print`. One `Chat`
is one process: `initialize`, `session/new` (or `session/resume` for
`ChatOptions.ResumeSessionID`), `session/set_model`, `session/prompt`.
Verified end to end against agy 1.5.20.

Use it instead of `antigravity-cli` when the caller needs a say in what the
agent does:

- **Your own tools.** `ChatOptions.ClaudeCodeMCPServers` are given to the
  session (stdio or HTTP, with headers), so a caller can serve tools to the
  agent for one turn.
- **Permission requests come to you.** Every tool call agy's rules do not
  already allow is answered by `ChatOptions.ClaudeCodePermissionHandler`, once
  per call (an "always allow" option is never chosen). An MCP tool is named
  `mcp__<server>__<tool>`, as with `claude-code-cli`; agy's own tools keep
  their names (`run_command`, `read_file`, `write_file`, `search_web`, ...).
  With no handler every request is refused.
- **A settings directory of its own.** `ProviderOptions.AntigravitySettingsDir`
  starts agy on `--gemini-dir ~/.gemini/<name> --cli_dir_name <name>`. The
  person's `settings.json` — which may say "always proceed" — the MCP servers
  they added (`~/.gemini/config/mcp_config.json`) and their `GEMINI.md` are
  then not loaded; the sign-in is in the system keyring and still works.
  `--cli_dir_name` alone is not enough: agy still starts the person's MCP
  servers, and an agent that sees two copies of a server may reach for a shell
  to tell them apart. Without it, their rules decide what is asked and what
  just runs.

What it cannot do:

- **agy's built-in tools cannot be removed**, only refused. Reading a file
  inside the work dir is not asked about at all, so give it an empty `WorkDir`
  if the agent must not read anything.
- **A refusal ends agy's turn**, usually with no reply text: `StopReason` is
  still `end_turn` and `Message.Content` may be empty.
- No reasoning-effort option (the model id carries it, e.g.
  `gemini-4-neon-high`) and no JSON-schema result.
  `ListAntigravityModels` returns the ids the signed-in account can use.

The only timeout is an idle one: `AGY_CLI_TIMEOUT` (default 5m) of silence
from the agent ends the call. Time spent in the permission handler does not
count.

### `ReasoningEffort` and `ServiceTier` (OpenAI)

Both Chat Completions and Responses API surface these:

| Provider     | Reasoning wire shape                | Service tier wire shape |
|--------------|-------------------------------------|--------------------------|
| openai (Chat)| `reasoning_effort: "<value>"` (top-level) | `service_tier: "<value>"` |
| kimi (Chat)  | `reasoning_effort: "<value>"` (top-level) | `service_tier: "<value>"` |
| openai-codex | `reasoning: {effort: "<value>"}` (object) | `service_tier: "<value>"` |
| gemini compat| skipped (label-gated in openai_compat) | skipped |

### System messages and in-stream errors (OpenAI-compatible)

Applies to the `openai`, `kimi` and `gemini` labels, including local servers
(LM Studio, llama.cpp) reached through `kind: openai` with a `base_url`.

- **The system messages a request opens with are sent as one**, joined with a
  blank line. Chat sends the stable prompt and the per-turn tail as two system
  messages so the Anthropic client can cache the first; the chat templates of
  Qwen-family models raise "System message must be at the beginning" on a
  second one.
- **A system message later in the conversation stays where it is** (a cron
  note in the transcript, critic feedback before the last user message). It is
  not moved to the front. A template that accepts a system message only at
  the start rejects such a request, and that now surfaces as an error.
- **An error sent inside a 200 event stream fails the call**: a `data:` chunk
  with a top-level `error`, or any chunk of an SSE `event: error`. It comes
  back as a `ProviderError` with operation `stream`.

## Subscription engines as installed (Focus v3 survey, 2026-12-13)

Focus v3 (`focus-first-autonomy.md` §11) moves one task between subscription engines. Before any engine is offered for that, this is what each CLI does on the desk where it was surveyed, from the installed version's help, its sign-in status, and TARS's own provider code. Only short version, help and status calls were made (plus one `agy acp` `initialize` + `session/new`, no prompt). **Anything marked unverified stays unselectable until a live check confirms it.**

| | Claude Code (`claude-code-cli`) | Codex (`codex-cli`) | Antigravity CLI (`antigravity-cli`) | Antigravity ACP (`antigravity-acp`) | Grok Build |
| --- | --- | --- | --- | --- | --- |
| Installed version | 2.1.331 | 0.147.0 (= `CodexCLIMinVersion`) | `agy` 1.5.30 | `agy acp` 1.5.30 (docs above verified on 1.5.20) | **Not installed** (`grok` not on PATH): not selectable |
| Sign-in | `claude auth login`; claude.ai OAuth. TARS reads only `claude auth status --json` | `codex login`; ChatGPT account or API key. TARS reads only `codex login status` | `agy login`; Google account in the system keyring | Same keyring sign-in; `initialize` also lists `gemini-api-key` and `agent-platform` methods | — |
| Uses the subscription | Yes: counts against the plan's usage limit | Yes when signed in with ChatGPT; an API-key sign-in is billed separately (must not be a handover target) | Yes: `agy usage` shows separate pools ("Gemini models", "Claude and GPT models"), weekly and five-hour, with reset times | Same pools as the CLI | — |
| Model choice | `--model` alias (`opus`/`sonnet`/`haiku`) or full id | `-m`; the tier must name a model the account accepts | `--model` slug from `agy models` | `session/set_model`; `session/new` lists Gemini, Orchestrator and `claude-opus-5-5`/`claude-sonnet-5-5` | — |
| Working folder | Process cwd = `WorkDir`; `--add-dir` per extra folder | Process cwd = `WorkDir`; extra folders as sandbox `writable_roots` | Process cwd; `--add-dir` | `session/new` `cwd`; capability `additionalDirectories` | — |
| Cancel | Own process group, killed whole (`Setpgid` + SIGKILL) | Same | Same | `session/cancel`, then the process ends with the call | — |
| Tool approval | `--permission-mode` (`manual`, `acceptEdits`, `auto`, `dontAsk`, `plan`, `bypassPermissions`), deny rules through `--settings`, per call through the stdio `can_use_tool` control protocol | None per call: TARS runs `approval_policy="never"`; the sandbox (`read-only`/`workspace-write`) is the only boundary | `--mode` (`accept-edits`, `auto`, `plan`; TARS passes only the first and last); no per-call answer in `--print` | Every unlisted tool call asks the client (`session/request_permission`); built-in tools can be refused, not removed. Modes `default`/`accept-edits`/`auto`/`plan` exist (`session/set_mode`); TARS does not set one | — |
| Usage-limit signal | Error text "You've hit your session limit · resets 2:40pm (Zone)" / "Claude AI usage limit reached\|<epoch>"; `UsageLimitError` and `UsageLimitResets` read both | `turn.failed` text "You've hit your usage limit" (`UsageLimitError` matches it); no reset time read. Unverified live | No known error wording; `agy usage` gives remaining % and reset time as a pre-check. **Unverified** | Same as the CLI. **Unverified** | — |
| Can be held in plan mode (V3) | Yes: `--permission-mode plan`; also decision-only (empty tool list, `SupportsDecisionOnly`) | Partly: plan maps to the `read-only` sandbox, which blocks writes, but commands still run; not decision-only | `--mode plan` exists; whether it blocks every write is **unverified**; not decision-only | `plan` mode exists ("Plan carefully before executing"), unused and **unverified**; not decision-only | — |
| Resume | `--resume <id>`, same kind only (`UpstreamSessionKind`) | `codex exec resume <thread_id>` | `--conversation <id>` | `session/resume` | — |

What this means for Focus v3:

- **Phase 1–2 handover pair**: Claude Code ↔ Codex is the first pair. Both run on subscriptions, both have a usage-limit wording TARS already reads (Codex's reset time is not read), and a new conversation is started on every handover (V2).
- **Board-proposed tasks (V3)** may run only on Claude Code until another engine's plan mode is shown to block writes; Codex's read-only sandbox blocks writes but is not a plan mode.
- **The board's classifier** (phase 4) may use only a kind `SupportsDecisionOnly` accepts: Claude Code and the API providers. Measured on that desk, a light-tier Claude Code decision-only call takes p50 1.29 s and p95 1.56 s (40 calls), above phase 4's 1.5 s budget, so phase 4 ships without it.
- **Antigravity** stays out of the automatic handover until its limit signal and plan mode are checked live; **Grok Build** is not installed and cannot be chosen.

## System One (not an LLM provider)

`internal/jev` talks to a `/v1/systemone` server (hosted TypeSafe Jev, or a
local compatible server such as Kev). It answers typed `choice`/`noul`/`score`
questions with probabilities and generates no text, so it is configured under
`jev.*`, not `llm_providers`, and never appears in a tier. Two features can use
it, both via an opt-in `backend: jev`: the initiative loop's text signals
(`initiative.backend`, default `llm`) and `computer_use` (`tools.computer_use.backend`,
default `llm`).

Both features default to an LLM role instead: `computer_use` (tier light by
default) and, since tars#1219, `initiative` (tier light by default) for the
initiative loop's three atomic text signals — `quiet_requested`,
`user_strained`, `special_day`, answered as strict JSON booleans, never a
probability (the jev-only `initiative.thresholds` do not apply to the llm
backend). Both LLM roles reuse existing credentials and the tracked router,
and share the same decision-only isolation (`pkg/llm.DecisionOnlyChatOptions`):
`ToolChoiceNone`, and on Claude Code an explicit empty harness tool list
(`--tools ""`) with `plan` permission mode, strict MCP and Chrome disabled.
`pkg/llm.SupportsDecisionOnly` excludes antigravity-cli from both roles
because it cannot disable its native tools for a single call. For
`computer_use`, the driven window's text is sent to whichever backend is
selected; for initiative, the user's own words (recent messages, USER.md) are
sent only when `backend: jev` and `jev.base_url` is loopback, or `backend: llm`
and the `initiative` role resolves to the exact same provider pool alias as
chat — otherwise the three text signals are skipped entirely (`GET
/v1/initiative/status` and `tars doctor` report which and why). LLM decisions
do not claim calibrated confidence; for computer_use, action validation,
confirmation and subsequent observation gate them.

## Forward-looking gaps (out of scope for ID-004)

- Gemini-native structured output (`responseSchema`) and prompt caching — Phase 4 (not selected from #366 option matrix; revisit if Gemini usage grows).
- `gemini-compat` deprecation — duplicates `gemini-native` capability with worse fidelity. Phase 5 of #366; pending separate decision.
- Provider registry refactor (RF-066) and `yaml_paths` DRY (RF-065) — independent of capability work.

## How to update this matrix

When you change a provider's wire-format converter (any of: `toAnthropicToolChoice`, `toOpenAIToolChoice`, `toOpenAIResponseFormat`, `toCodexTextFormat`, `toGeminiNativeToolConfig`, `containsPDFDocumentBlock`), update the corresponding row here in the same PR. The ChatOptions struct in `internal/llm/provider.go` should never gain a field whose support is undocumented.

---
version: alpha
name: Graphite Signal
description: TARS Console — cool graphite base, one signal-green accent, engineering type, tight corners for a tool you work in all day.
colors:
  # Brand
  primary: "#3ee07f"
  primary-hover: "#2fc56b"
  primary-muted: "#192f26"
  primary-text: "#7cf0a8"
  primary-contrast: "#06140c"

  # Surface
  surface-base: "#0d0f11"
  surface: "#14171a"
  surface-elevated: "#1b1f23"
  surface-hover: "#21262b"
  surface-active: "#282e34"
  surface-inset: "#0a0c0e"

  # Border
  border-subtle: "#1f2428"
  border-default: "#2b3137"
  border-strong: "#3a4148"

  # Text
  text-primary: "#e6e9ec"
  text-secondary: "#9aa4ad"
  text-tertiary: "#6b757e"
  text-ghost: "#454d55"

  # Semantic
  success: "#3fd4b4"
  success-muted: "#192e2c"
  warning: "#f5c542"
  warning-muted: "#2f2c1f"
  error: "#ff5d5d"
  error-muted: "#2c1e21"
  info: "#5cb8ff"
  info-muted: "#1b2731"

typography:
  h1:
    fontFamily: IBM Plex Sans
    fontSize: 1.75rem
    fontWeight: 600
    lineHeight: 1.25
    letterSpacing: -0.01em
  h2:
    fontFamily: IBM Plex Sans
    fontSize: 1.375rem
    fontWeight: 600
    lineHeight: 1.25
    letterSpacing: -0.01em
  h3:
    fontFamily: IBM Plex Sans
    fontSize: 1.125rem
    fontWeight: 600
    lineHeight: 1.25
  h4:
    fontFamily: IBM Plex Sans
    fontSize: 1rem
    fontWeight: 600
    lineHeight: 1.25
  body-md:
    fontFamily: IBM Plex Sans
    fontSize: 0.875rem
    fontWeight: 400
    lineHeight: 1.55
  body-sm:
    fontFamily: IBM Plex Sans
    fontSize: 0.8125rem
    fontWeight: 400
    lineHeight: 1.5
  label-caps:
    fontFamily: IBM Plex Mono
    fontSize: 0.6875rem
    fontWeight: 500
    lineHeight: 1.5
    letterSpacing: 0.06em
  code:
    fontFamily: IBM Plex Mono
    fontSize: 0.875rem
    fontWeight: 400
    lineHeight: 1.5

rounded:
  sm: 2px
  md: 4px
  lg: 6px

spacing:
  xs: 4px
  sm: 8px
  md: 12px
  lg: 16px
  xl: 20px
  "2xl": 24px
  "3xl": 32px
  "4xl": 40px

components:
  card:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.text-primary}"
    rounded: "{rounded.lg}"
    padding: "{spacing.xl}"

  button-primary:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.primary-contrast}"
    typography: "{typography.label-caps}"
    rounded: "{rounded.md}"
    padding: "{spacing.sm}"
  button-primary-hover:
    backgroundColor: "{colors.primary-hover}"

  button-secondary:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.text-primary}"
    typography: "{typography.label-caps}"
    rounded: "{rounded.md}"
    padding: "{spacing.sm}"
  button-secondary-hover:
    backgroundColor: "{colors.surface-elevated}"

  button-ghost:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.text-secondary}"
    typography: "{typography.label-caps}"
    rounded: "{rounded.md}"
    padding: "{spacing.sm}"
  button-ghost-hover:
    backgroundColor: "{colors.surface-elevated}"
    textColor: "{colors.text-primary}"

  button-danger:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.error}"
    typography: "{typography.label-caps}"
    rounded: "{rounded.md}"
    padding: "{spacing.sm}"
  button-danger-hover:
    backgroundColor: "{colors.error-muted}"

  button-warning:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.warning}"
    typography: "{typography.label-caps}"
    rounded: "{rounded.md}"
    padding: "{spacing.sm}"
  button-warning-hover:
    backgroundColor: "{colors.warning-muted}"

  button-sm:
    padding: "{spacing.xs}"

  badge-default:
    backgroundColor: "{colors.surface-elevated}"
    textColor: "{colors.text-secondary}"
    typography: "{typography.label-caps}"
    rounded: "{rounded.sm}"
    padding: "{spacing.xs}"
  badge-accent:
    backgroundColor: "{colors.primary-muted}"
    textColor: "{colors.primary-text}"
    typography: "{typography.label-caps}"
    rounded: "{rounded.sm}"
    padding: "{spacing.xs}"
  badge-success:
    backgroundColor: "{colors.success-muted}"
    textColor: "{colors.success}"
    typography: "{typography.label-caps}"
    rounded: "{rounded.sm}"
    padding: "{spacing.xs}"
  badge-warning:
    backgroundColor: "{colors.warning-muted}"
    textColor: "{colors.warning}"
    typography: "{typography.label-caps}"
    rounded: "{rounded.sm}"
    padding: "{spacing.xs}"
  badge-error:
    backgroundColor: "{colors.error-muted}"
    textColor: "{colors.error}"
    typography: "{typography.label-caps}"
    rounded: "{rounded.sm}"
    padding: "{spacing.xs}"
  badge-info:
    backgroundColor: "{colors.info-muted}"
    textColor: "{colors.info}"
    typography: "{typography.label-caps}"
    rounded: "{rounded.sm}"
    padding: "{spacing.xs}"

  input:
    backgroundColor: "{colors.surface-inset}"
    textColor: "{colors.text-primary}"
    typography: "{typography.body-md}"
    rounded: "{rounded.md}"
    padding: "{spacing.md}"
  input-focus:
    backgroundColor: "{colors.surface-inset}"
    textColor: "{colors.text-primary}"

  empty-state:
    textColor: "{colors.text-tertiary}"
    typography: "{typography.body-sm}"
    padding: "{spacing.3xl}"

  error-banner:
    backgroundColor: "{colors.error-muted}"
    textColor: "{colors.error}"
    typography: "{typography.body-sm}"
    rounded: "{rounded.md}"
    padding: "{spacing.md}"
---

# TARS Console — Graphite Signal

A canonical specification of the TARS Console design system. The YAML front matter is the normative source of truth for tokens; the prose below explains intent and application.

## Overview

The TARS Console is the maintainer's primary AI development workbench, and it is also the operator surface for the runtime behind it. It is where you run and review agent sessions, and where you read system signals, edit memory, and run jobs. The workbench direction is recorded in [`docs/decisions/console-workbench.md`](../../docs/decisions/console-workbench.md) (#967). It should feel like a well-kept instrument: dark, exact, quiet until something needs you. Not a chat product and not a SaaS dashboard, closer to the editors and terminals it sits next to.

The aesthetic resists three temptations:

- **Decoration for its own sake.** Borders are thin, shadows are absent, accents are rationed. Visual noise distracts from signal.
- **Assistant-product styling.** Warm terracotta or amber accents on beige-tinted greys, soft rounded humanist type, and roomy chat bubbles read as a consumer AI chat app. This is a development tool: cool graphite neutrals, one signal-green accent, and engineering type (IBM Plex). Until 2026-09 the console used exactly that warm styling ("Warm Workshop"); the maintainer retired it because it looked like Claude.
- **Density theatre.** Spacing is generous because most surfaces (memory, sessions, pulse) involve reading prose, not packing rows.

The system is dark-first. There is no light theme; the green accent and the tonal graphite steps are tuned for dark backgrounds.

## Console Purpose & Surface Policy (#931)

Decision recorded in the console-narrowing first cut (`refactor/console-narrow-surface`, Refs #931, Part of epic #919 LP-012). The surface policy is still normative, with one change: working with agents is now a first-class pillar (see below). When a proposed feature does not fit one of the pillars below, it belongs in a skill, a CLI command, or the YAML file, not a new console route.

### Freeze — superseded (2026-09, #967)

The 2026-08 freeze is lifted by [`docs/decisions/console-workbench.md`](../../docs/decisions/console-workbench.md). What changed:

- **Reversed:** the nav slimmed to chat, approvals, logs, pulse, and config; "no new console routes"; no new investment in the console surface. The workbench IA below replaces them.
- **Kept, then reversed again (#1154, 2026-10):** `/console/config` stayed Quick Start checks only until #1154 opened direct per-field editing for the whole schema. That grew into a single 16,600px "Quick Start" grid of 181 fields with no structure (#1243); #1238/#1239/#1241/#1242 replaced it with the tabbed, searchable settings page in "Settings page structure" below. The "Config policy: file-first, inspection-not-editing" and "Config surface audit" sections further down are **historical record of a decision #1154 already reversed** — read "Settings page structure" for what is actually built.
- **Kept:** the long-tail internal packages (embodiment, workstore, workscheduler, skillhub, plugin, remoteaccess) stay frozen. The workbench decision concerns the console surface only.
- **Outdated line, removed:** the freeze listed #930 layering as not being implemented. It has since landed; see `docs/decisions/repository-layering.md` and `make arch-check`.

The nav now follows the Work · Build · System groups below (`lib/navGroups.ts`, tested by `tests/navGroups.test.ts`).

### Workbench IA (#967 — target)

This describes the target. Each item names the phase that delivers it.

- **Home is the session board** (P3, #971, shipped). `/console` shows every visible chat session grouped by repository (the git top level of the active cwd; sessions still in their own artifact folder form a last "No working folder" group) with a status badge: `needs input`, `running`, `done · unread`, or `idle`. The dashboard that used to be home is **Overview** at `/console/system`, first in System. See Components → Session board.
- **Three-column working layout** (P0). The session sidebar, the conversation, and a dock that shows more than one panel at once for Changes, Terminal, Git, Tasks, and Files. Tabs shipped (see Dock tabs below). A vertical split inside one zone was not built, because the three zones already show three panels side by side.
- **Nav groups** (P0, shipped):

  | Group | Items |
  |---|---|
  | Work | Vibe code mode (easy mode), Sessions (the board), Focus, Chat |
  | Build | Agent Runtime, Memory, Extensions, System Prompt |
  | System | Overview, Approvals, Pulse, Reflection, Cron, Logs, Analytics, Settings |

- **Diffs and approvals stay in the conversation** (P1 #969, P2 #970). Reviewing a change or approving a tool call never requires leaving the chat. The UI does not branch on provider; one event shape serves every provider. Shipped so far: turn checkpoints for every provider, the Changes panel with revert and undo, the change card under each turn (see Components), and approval cards for tool calls — Claude Code's own prompts on `claude-code-cli`, and high-risk TARS tools (`exec`, file writes and edits) on native providers, and review notes that carry comments and reverts back to the agent (see Components).

  Nav paths and role gating come from the palette's page table (`lib/commands.ts`), so the nav, the palette, and `App.svelte`'s gating cannot drift apart. The `user` role sees only the pages it can open (Sessions, Chat, Agent Runtime, Memory, System Prompt, Overview), and groups left empty are dropped. The active item is the one whose view the router resolves for the current path, so aliases such as `/console/ops` highlight Approvals. Lineage, Plans, Channels, and the setup wizard keep their routes and are reached through `⌘K` and in-context links.
- **Chat header budget** (P0, shipped). The header above the conversation now holds the title, health and goal chips, the session menu, and one **work strip** (plan progress on the left, workbench jumps on the right; hidden when both are empty). The pulse mini-dashboard is gone; Pulse has its own page.
- **Panel rail** (P0, shipped, `ChatRail.svelte`). The eleven text toggles became a 44px icon rail on the workbench's right edge: one icon per dock panel with an `aria-label` and tooltip, count badges for files, tasks, and health issues, and the active panel marked like the palette's selected row (`surface-active` plus a 2px `primary` edge). `⌘K` leads the rail, and the palette reaches everything the rail omits. The rail's width is the `--chat-rail-width` token. On the workbench the floating companion pet (CASE, `CompanionPet.svelte`) sits just left of the rail (`.beside-rail`), never over it: its bubble opens by itself on a new approval wait or a new failure and closes itself again once that is resolved, and would otherwise cover the rail's lower icons (and any other dock panel) while it is open. The session the chat route has on screen leaves its own pending approval and running turn out of CASE's lines — its thread already shows them — so CASE never pops open over the very panel the user is using in that session. The focus pipeline screen does the same for its own session plus its hidden Q&A session (tars#1247, below) — `companionState` takes either a single session id or a set. Below 900px the rail becomes a scrolling row above the chat.
- **Dock tabs** (P0, shipped, `lib/dock/layout.ts`). A zone keeps every panel opened in it as a tab instead of replacing one panel with the next, so opening Git no longer closes Tasks. With two or more tabs, the panel header shows them as a strip in place of the title. The top tab takes the active-tab border (Elevation rule 3), and each closeable tab has its own ×. A rail icon or palette entry brings a covered tab to the front and closes only a panel that is already on screen, so the rail marks what is visible, not what is open. Tabs and the top tab of each zone survive a reload, except the terminal: its shells end with the page, so it is not restored. A covered terminal stays mounted under `visibility: hidden`, which keeps its shell running and its size unchanged.
- **Composer status bar** (P0, shipped, `ChatStatusBar.svelte`), in mono `text-xs`:
  - **Tier**: Auto, or a pinned `heavy`/`standard`/`light`. A pin is per session and rides on every turn as `tier_recommendation.chosen_tier` with `source: user`, because the server accepts a per-turn tier only through that field. Custom tiers show disabled until the server can take them. After a turn the bar shows which tier and model served it (`context_info.llm_tier`/`llm_model`).
  - **Permissions** (#970): a select per session with `Default (…)`, `Ask`, `Accept edits`, `Plan`, `Auto`, saved through `PUT /v1/admin/sessions/{id}/permission-mode`. `Default` names what the session inherits for its provider: `Ask` on native providers, the `.tars` override or `llm.claude_code_cli.permission_mode` on `claude-code-cli`. `Plan` takes an `info` tint and `Auto` a `warning` tint so the modes that change what runs stand out. On `antigravity-cli` the select is replaced by a dim `CLI policy` chip, because that CLI's own settings decide. `⇧Tab` in the composer steps Ask → Accept edits → Plan → Auto. A mode change from the server (plan approval) arrives as a `permission_mode` event and updates the select without a reload.
  - **cwd**: the chip moved here from the header; its dropdown opens upward.
  - **Cost**: this session's usage this month from `GET /v1/usage/summary?session_id=` (the usage tracker's estimate), with total tokens.

- **Background turns** (#971). Leaving a session does not stop its turn. Opening a session whose turn is still running attaches to it: the reply bubble, tool cards and any open approval card are rebuilt from the turn's events, the composer shows Stop, and the turn finishes in place. Nothing marks a replayed turn as different from a live one. Stop is the only control that ends a turn.

- **Side session** (#971, `SideSessionPanel.svelte`, rail icon `◫`, dock panel `side`, right zone by default). A second session next to the active one, so two can be worked without switching. The head is a session select (styled like the tier select, on `surface-inset`), a ghost `Open` that makes it the main session, and ×. The log is compact: user messages right-aligned on `surface-active`, replies as markdown on `surface-inset`, one dim mono `⚙ tool` line per tool call, and the same approval cards as the main thread. It follows the side session's running turn through the turn feed and re-reads the history when it ends. The composer is a textarea with `Send` under it on the left, because the companion pet floats over the panel's bottom-right corner. The chosen session is remembered in `localStorage`; the side never shows the active session.

- **Worktree chip** (#971, `SessionWorktreeChip.svelte`), in the header's title row after the goal chip. When the session's folder is in a git repository and the session is not isolated, it is a ghost `⑂ Isolate` button whose tooltip says which session holds the repository, if any. When isolated, it is a mono `text-xs` chip with an `info` outline on `info-muted`: `⑂ worktree · 3 files`, with the branch in the tooltip. It never shrinks below its label; the title row wraps instead. Its popover spans the header (the header is `position: relative`) on `surface-elevated`: a bold count line, branch / worktree / source facts, why it was isolated, the changed files in a `surface-inset` list (8, then "and N more"), then primary `Apply to checkout`, secondary `Keep branch`, and a red ghost `Discard` that turns into a danger `Discard for good` on the first click. A checkbox under the actions turns automatic isolation on or off. Actions are disabled while a turn runs. When the server moves a turn into a worktree, the feedback line says `Now working on <branch>`.

- **New chat in a folder** (`NewChatFolderMenu.svelte`). A caret button (`▾`, `aria-label` "New chat in a folder…") sits right after the board's primary **New chat** and the sidebar's **+ New Chat**, in the same button style, so the plain click still starts a chat at once. It opens a popover on `surface-elevated` with a `border-strong` edge — right-aligned under the board's actions, spanning the sidebar header in the dock — holding: **Recent folders** (a `surface-inset` list, mono `text-xs` paths, a small `info` `git` tag on repositories, the picked one marked like a selected palette row), a mono **Folder** field that the server checks as you type (`Checking…`, then `Git repository · <root>`, the not-a-repository note, or a red reason), and, only for a repository, a `⑂ Isolate in a worktree` checkbox whose hint appears when ticked. Actions are a ghost `Cancel` and a primary `Start chat`, disabled until there is a usable folder; Enter in the field starts, Esc closes. Errors stay in the popover. `/new [path] [--isolate]` does the same from the composer; without a path it uses this chat's folder (the checkout, for an isolated chat), and the feedback line names where the chat started.

### Command palette and shortcuts (#968)

The palette is the universal way in. Every route, including ones not in the nav, is reachable from `⌘K`: typing the first letters of its name makes it the top result (at most four letters where names share a prefix, like Chat and Channels). A new route or panel is not done until the palette lists it. In code, `lib/commands.ts` derives the page list from the router's `Route` views, and `tests/commands.test.ts` fails when a view has no entry or its admin gating drifts from `App.svelte`.

| Shortcut | Action | Scope |
|---|---|---|
| `⌘K` | Command palette: actions, pages, panel toggles, sessions, slash commands (slash commands only on the chat route) | Everywhere, including text fields |
| `⌘⇧O` | New session | Everywhere; opens the chat route |
| `⌥1` … `⌥9` | Switch to the Nth session as the sidebar lists it | Chat route |
| `⌘J` | Toggle the terminal: close it, reopen this session's tabs, or open one at the active cwd (without a cwd, the Files panel opens instead) | Chat route |
| `⌘B` | Toggle the session sidebar | Chat route |
| `⌘.` | Toggle focus (zen) mode | Chat route |
| `?` | Shortcut help overlay | Everywhere, outside text fields |
| `⇧Tab` | Cycle permission mode (Ask → Accept edits → Plan → Auto) | Composer |

Rules:

- `⌘` means `Ctrl` on Windows and Linux and `⌥` means `Alt`. The help overlay and palette hints show the platform's glyphs (`lib/shortcuts.ts`).
- Never bind a key the browser keeps for itself. Chrome delivers neither `⌘N`/`⌘T`/`⌘W` nor `⌘1…9` (tab switching) to the page, so `preventDefault` cannot help. That is why a new session is `⌘⇧O` (the convention web chat apps use) and switching is `⌥1…9`, where the original plan had `⌘N` and `⌘1…9`. The desktop shell (P4) may add native bindings through its bridge.
- A panel toggle, whether from the rail, the palette, `⌘B`, or `⌘J`, acts on what is on screen: a panel covered by another dock tab comes to the front, and only a visible panel closes.
- Shortcuts yield to whatever consumed the key first. A focused terminal keeps `Ctrl+K`, `Ctrl+B`, and `Ctrl+J` for readline. To toggle the terminal from the keyboard, move focus out of it first.
- Single-key shortcuts (`?`, and `y`/`s`/`a`/`n` on approval cards in P2) fire only when focus is outside text inputs.
- While the palette or help overlay is open, it owns the keyboard; only `⌘K` (close) passes through. Closing returns focus to where it was.
- The palette uses the `surface-elevated` background and a `border-default` outline, with no shadow (see Elevation). The selected row takes `surface-active` plus a 2px `primary` left edge, which is the same accent rule as focused inputs.

### Purpose

The TARS Console exists for exactly three things:

1. **Conversation** — run and steer agent sessions: chat, review the changes a turn made, approve tool calls inline, manage sessions (title/archive/pin/fork, goal/critic, prompt override, isolation), switch active cwd, and inspect transcripts and work timelines.
2. **Observability** — read system signals: pulse findings, reflection runs, ops health and cleanup plans, memory state, agent-runtime runs/subagents/costs, logs, analytics, event stream.
3. **Targeted control** — the small set of mutations that genuinely need UI: onboarding (provider/tier setup), credential entry, approvals (approve/reject destructive ops), cron job CRUD, extension install/enable/disable, channel pairing, remote access, restart/reset.

Configuration is owned by `workspace/config/tars.config.yaml` (documented in `config/tars.config.example.yaml`, validated server-side at load) — the YAML file and `config/tars.config.example.yaml` are the source of truth for every field, including the ones the console never shows. But `/console/config` now **edits** the fields it shows (basic + advanced tier, #1240/#1154), not just inspects them; see "Settings page structure" below. A `file`-tier field (storage paths, retention limits, internal tuning — 66 of 174 fields) still has no console surface at all and is YAML-only.

### Route inventory

Every route must map to a pillar. Rows marked *(target)* describe the #967 workbench and are not built yet.

| Route | Pillar | Rationale |
|---|---|---|
| `/console` (home) | Conversation | Session board (#971): sessions by repository with live status |
| `/console/system` | Observability | Overview: dashboard summary of all signals (was home until #971) |
| Changes panel (dock, in chat) *(target, P1)* | Conversation | Turn/session checkpoint diffs, file and hunk revert, hunk comments |
| Inline approval cards (in chat) *(P2)* | Conversation + Control | Approve/deny tool calls without leaving the session; `/console/approvals` stays for unattended runs |
| `/console/focus`, `/console/focus/<session>`, `/console/focus/release` | Conversation | Focus mode (#1068): pipelines, one task's stepper, card deck and graph over the same session, and the release train |
| `/console/easy`, `/console/easy/<project>` | Conversation | Easy mode (`vibe-coder-identity.md` §4): say what to make, watch the bot team, approve the plan. Where `/console` lands for a new install (`console_default_mode: easy`) |
| `/console/chat`, `/console/sessions` | Conversation | Chat transcript, session list |
| `/console/tasks` | Conversation | Work timeline / task contracts |
| `/console/sysprompt`, `/console/workspace` | Conversation | System-prompt authoring (adjacent to chat behavior) |
| `/console/memory` | Observability | Memory assets, inbox review |
| `/console/agentruntime` | Observability | Runs, subagents, cost flow, replay |
| `/console/pulse`, `/console/heartbeat` | Observability | Watchdog findings |
| `/console/reflection` | Observability | Nightly batch results |
| `/console/ops`, `/console/approvals` | Observability + Control | Health/cleanup plus approve/reject |
| `/console/logs` | Observability | Log tail/filter |
| `/console/analytics` | Observability | Usage trends (consolidation candidate: overlaps home cards) |
| `/console/cron` | Control | Cron CRUD + run history |
| `/console/extensions` | Control | Skill/plugin/MCP management |
| `/console/channels` | Control | Telegram pairing |
| `/console/config` | Control + Inspection | Tabbed settings editor (see "Settings page structure" below); `file`-tier fields stay YAML-only |
| `/console/onboarding` | Control (setup) | Provider/tier wizard; capability-preserving reentry |

### Settings page structure (#1238/#1239/#1241/#1242, 2026-10)

`/console/config`'s 181-field "Quick Start" grid (shipped by #1154, grown unreviewed since) is gone. The current page:

- **Tabs, not one long page.** The 19 schema sections (`internal/config/schema.go`) group into 8 tabs (`lib/configSections.ts` `CONFIG_TABS`): General (Runtime/API/Console), LLM, Chat & Tools (Tools/Memory/Compaction), Automation (Automation/Work Scheduler/Work Ledger/Usage/Initiative), Channels & Remote (Channels/Remote Access), Agents (Agent Runtime/Companion/Embodiment), Extensions (Extensions/MCP), and Advanced — which carries no schema section of its own, only the server-restart and danger-zone cards that used to sit at the bottom of the 16,600px page. The open tab is reflected in the URL (`/console/config/<tab>`) via the existing `onNavigate` callback, so a refresh or a deep link lands back on it; the route itself still matches any `/console/config*` path (`lib/router.ts`), so no router change was needed.
- **Basic shown, advanced collapsed.** Within a tab, `tier: basic` fields (30 across the schema) render as a flat list; `tier: advanced` fields (78) sit behind a collapsed "Advanced (N)" toggle, closed by default per tab. `tier: file`/`tier: remove` fields (66 — storage paths, retention limits, internal tuning, the dormant embodiment subsystem) never reach the console at all; `lib/configSections.ts` `isFieldConsoleVisible` is the single gate, and `isFieldShown` additionally evaluates a field's `show_when` (a condition on another field, e.g. the Telegram session-scope field only shows once the Telegram channel is on) against the live, dirty-aware value map — not just the saved one, so toggling a switch immediately reveals or hides what depends on it.
- **One row per field**, not a two-column card grid: label + description + YAML path on the left (`ConfigFieldRow.svelte`), one control on the right (`ConfigControl.svelte`). The control is picked by the field's `type` (`bool` → a switch, `select` → a dropdown, `json`/`string_list` → a textarea, everything else → a text/number/password input) and is **always a visible, editable control** — there is no more click-to-reveal "value" button or separate edit mode. A field's value commits on blur or Enter (⌘/Ctrl+Enter for the multi-line json/string_list controls); invalid JSON or a non-numeric int/float shows an inline error and does not commit. A sensitive field's control starts empty (never echoes a stored secret) with a masked placeholder (`••••••••`) when a value exists; leaving it empty on blur keeps the current value rather than clearing it.
- **One sticky save bar** (`ConfigSaveBar.svelte`), not a per-field "requires restart" badge repeated 181 times (`configLiveApplyFields` is empty server-side, so that badge said the same thing on every field). It shows only when there are pending edits: a changed-count link that opens the existing diff panel (`ConfigPendingChanges.svelte`), Discard, Save, and Save-and-apply (same two-step restart confirmation as before — `handleRestart`'s `restartConfirm` flag). Because a save can happen from any tab, the restart confirmation renders in this same sticky bar regardless of which tab is active, not only in the Advanced tab's dedicated Restart Server card.
- **Per-field badges are down to two** (`buildConfigMetaBadges`, `lib/configMetaBadges.ts`): "Changed" (dirty, or saved but different from the field's default) with an adjacent "Reset to default" action, and "Secret". The old "default" (173/181 fields) and "requires restart" (181/181 fields) badges are gone — they never discriminated between fields; the save bar's one restart notice replaces the latter.
- **Cross-tab search** (`lib/configSearch.ts` `searchConfigFields`) sits above the tabs and searches every console-visible field regardless of the active tab: the current-language label, the English label, the description, the YAML path, the internal key, the section name, and (when one is set) the overriding environment variable's name. Results group by section with a count, support three toggle filters (changed from default / env-overridden / unsaved) with no text needed, and highlight the matched substring (`highlightConfigText`). A result is a read-only preview (label, description, path, current value) — not an embedded editable control, to avoid nesting form controls inside the result's clickable button — and clicking it switches to that field's tab and scrolls to the real, editable row (`id="config-field-<key>"`). `/` focuses the search box from anywhere on the page (unless a text field already has focus); Escape clears it.
- **One editor per setting.** The Tailscale remote-access card (`RemoteAccessCard.svelte`) lives only on the Channels & Remote tab (it used to sit pinned above the field grid on every tab, while the same two fields it edits also had plain-JSON rows further down); the two `remote_access.*` fields are hidden from the generic field grid (their own fields map entries excluded from the Channels & Remote tab's field list render) so there is exactly one editor for that setting. `llm_providers`/`llm_tiers`/`llm_role_defaults` get the same treatment: `ConfigLLMEditor.svelte` is the one editor for all three (tars#1286), replacing the raw-JSON-textarea-plus-wizard-link they used to fall back on (see "LLM pool editor" below) — their three fields map entries are excluded from the LLM tab's generic field-row render (`LLM_POOL_FIELD_KEYS`) the same way the remote-access pair is.
- **Phones card** (`PhonesCard.svelte`, mobile remote pairing) sits under the Tailscale card on the Channels & Remote tab, in the same card recipe (kicker, title, bordered `--surface` block, inset rows for each phone and folder). Its QR code is the one surface that ignores the theme: black modules on a white square in both themes, because phone cameras read dark on light most reliably. The code is drawn as a single SVG `<path>` (`lib/devicePairing.ts` `qrPicture`), never injected HTML. Pairing is disabled, with a warning note, until Tailscale serve points at TARS, since the code carries that address. Its last section is a single checkbox, "stay awake while plugged in and a phone is paired" (`.phones-check`, 16px box in `--primary`), with a muted hint and one status line under it: muted for "kept awake now" and "no phone is paired", `.phones-warn` only when holding failed. On a system that cannot stay awake the box is disabled and the line says so.
- **Shared control styling, not per-component CSS.** `.config-control-input`/`.config-control-select`/`.config-control-textarea`/`.config-control-toggle` live in `app.css` as global utility classes (next to `.btn`/`.card`), not scoped inside `ConfigControl.svelte` — Svelte scopes a component's `<style>` to only the markup that component renders, so a class defined there would not reach `RemoteAccessCard.svelte`'s port/password inputs or the settings search box, which both opt into the same classes explicitly. Font sizes follow the same tokens as everywhere else: `--text-sm` for labels, `--text-xs` Mono for paths/values/descriptions — no field-level styling is a bare pixel value.
- **i18n.** `src/i18n/sections/config.ts` holds the page's own strings (tabs, section names, search, save bar, badges) plus a `fields: Record<key, {label, description}>` map of Korean overrides for every basic/advanced field — the server schema (`internal/config/schema.go`) stays English-only; `lib/configI18n.ts` `localizeConfigField` falls back to the server's own label/description when a key has no override (which is every `en` entry: the server text already *is* the English copy, so `configEn.fields` is intentionally empty). `tests/configFieldCoverage.test.ts` reads the generated `docs/config-field-tiers.md` (its `Key` column was added for this) and fails if a basic/advanced field has no Korean override, or if an override refers to a field that is no longer basic/advanced — so adding a field to the schema without translating it, or forgetting to delete a stale translation, both fail CI without a running server. `RemoteAccessCard.svelte`'s own strings, including the server's remote-access check messages, live in `src/i18n/sections/remoteAccess.ts`, keyed by the check's existing stable `key` (`admin_password_configured`, `tailscale_installed`, …) — no new server field was needed; that key already was the "error code" the issue asked for, the server's `message` prose was just never translated. `e2e/settings-ko.spec.ts` fails if a Korean settings screen (every tab's basic fields with Advanced expanded, the remote-access card, search) leaves an untranslated English phrase on screen, the same convention as `e2e/workbench-ko.spec.ts`.
- **Quick Start is gone**, not reworked into a checklist: `lib/quickStartFields.ts` and its grid are deleted. The fields it curated (`api_auth_mode`, `llm_providers`/`llm_tiers`/`llm_default_tier`, `workspace_dir`, `pulse_enabled`, `reflection_enabled`, `log_level`, …) are still reachable — they are `tier: basic` and show in their tab's flat list — but first-run readiness is no longer summarized as a progress fraction anywhere in the console.
- **LLM pool editor (tars#1286).** `llm_providers`/`llm_tiers`/`llm_role_defaults` are row-based tables (`ConfigLLMEditor.svelte`), not JSON textboxes, on the LLM tab (one instance, placed above the generic field list, since `llm_role_defaults` is `tier: advanced` but the editor always shows all three sections together — a tier binding a provider renamed in the same editor would otherwise go stale behind a collapsed toggle). Providers are add/remove rows (alias, kind, auth mode, API key, base URL); tiers are exactly the three fixed rows `pkg/llm/tier.go`'s `AllTiers()` allows (heavy/standard/light — never a variable-length list) with a provider dropdown sourced from the provider rows above, a model text input with a datalist of `lib/llm-catalog.ts`'s per-kind suggestions, reasoning effort, and max tokens; role defaults are add/remove rows (role, tier) with a role datalist from `lib/llmConfigEditor.ts`'s `llmKnownRoles` (mirrors `pkg/llm/role.go`'s `AllRoles()`). Renaming a provider alias rewrites any tier row that pointed at the old alias (`renameLLMProviderAlias`); removing a provider clears (not just orphans) the tiers that pointed at it, so the error reads "provider is required" rather than a stale alias. Validation is pure and tested headless (`lib/llmConfigEditor.ts`, `tests/llmConfigEditor.test.ts`): a section's edited value only reaches `Config.svelte`'s `dirtyFields` (via `setFieldValue`, same path as every other field) when that section currently has zero errors — an in-progress bad edit stays local, shown as a list under that section, same spirit as `ConfigControl`'s inline error but one list per section rather than per character typed. Each section keeps an "Edit as JSON"/"Edit as table" toggle that falls back to the same raw-object editing the field used to be stuck with, so a shape the table UI does not expose (a stray key, a future `LLMTierBinding` field) is never silently dropped — `buildLLMTiersValue` round-trips those fields through each row's `extra` bag precisely so the table UI does not need to expose them to preserve them. The same masked-api_key dance as the onboarding wizard's re-entry path applies: `GET /v1/admin/config/schema` masks every non-empty `llm_providers` `api_key` unconditionally (`internal/apihandlers/config.go`'s `maskSensitiveConfigValues`/`maskString` — first 4 chars + asterisks + last 4), so a loaded row never shows or resubmits that text. `keepExistingApiKey` (mirrors `onboarding.ts`'s field of the same name) blanks the control instead of showing the mask, and `buildLLMProvidersValue` omits `api_key` from the built entry while it stays true, which `internal/config/patch_raw_providers.go`'s `mergeRawProviderEdit` reads as "leave the on-disk secret alone." Typing anything in the field (`ConfigLLMEditor.svelte`'s `handleApiKeyInput`) clears the flag and the typed text becomes the submitted value — there is no UI path to explicitly clear an existing key to empty, the same limitation the onboarding wizard already has.

### Config policy: file-first, inspection-not-editing (historical — see "Settings page structure" above)

**This section and "Config surface audit" below describe the #931 decision, which #1154 already reversed by opening full per-field editing; #1238/#1239/#1241/#1242 then restructured that editing surface.** Kept as the record of why the long tail was ever UI-invisible and which fields were deliberately excluded — `file`/`remove`-tier fields today are the same long tail this section names, just reclassified in `internal/config/schema_tier.go` instead of absent from `Config.svelte` entirely.

- Source of truth: `workspace/config/tars.config.yaml`. Reference doc: `config/tars.config.example.yaml`. Server validates on load and reports via `/v1/admin/config/schema`.
- Console **keeps UI editing** only for: onboarding flows (wizard), credential entry (API keys/tokens marked sensitive), and Quick Start basics that gate first-run readiness.
- Console **stops editing** the long tail. First cut: the Fields tab became a validated read view (current value, effective value under env override, default/restart/secret badges) with pointers to the documented YAML key instead of inline editors. Structured LLM provider/tier editing remains available through the onboarding wizard reentry.
- The raw YAML tab became a read view; editing happens in an editor against the real file, then restart applies it. **Freeze update:** both the Fields tab and the YAML tab are gone — the page renders Quick Start only, and inspecting the long tail means reading `workspace/config/tars.config.yaml`.
- Server write routes (`PUT /v1/admin/config`, `PATCH /v1/admin/config/values`) remain part of the HTTP API for CLI/scripting use even where the console stops calling them.

### Config surface audit (#931, first cut)

Server schema exposes 165 fields (`internal/config/schema.go`) grouped into 15 sections. Audit of `Config.svelte` and `SessionConfigPanel.svelte` against actual usage classifies them as follows:

**(a) Keep UI editing** — onboarding, credentials, session control:

- Quick Start set (13 curated gates in `lib/quickStartFields.ts`): `api_auth_mode`, `llm_providers`, `llm_tiers`, `llm_default_tier`, `workspace_dir`, `telegram_bot_token`, `companion_enabled`, `embodiment_enabled`, `embodiment_providers_json`, `pulse_enabled`, `reflection_enabled`, `log_level`, `session_telegram_scope`. These gate first-run readiness and stay interactive — **except `embodiment_providers_json`**, which is a `json` field and follows the (c) rule below: its Quick Start card reports readiness but the value is edited in YAML. `llm_providers` / `llm_tiers` stay interactive via the wizard deep link (next bullet), not via a local editor.
- Credential/sensitive fields render masked and never echo a stored secret back. Only two still have a console input, both in the wizard: `memory_embed_api_key` (`OnboardingIntegrations.svelte`) and `tools_web_search_api_key` (`OnboardingTools.svelte`). The rest — `api_auth_token`, `api_user_token`, `api_admin_token`, `tools_web_search_perplexity_api_key` — are read-only in the console and rotated in YAML under the (c) policy. This is a deliberate consequence of the file-first cut, and it means **token rotation requires filesystem access to the host**; a console-only operator (remote/Tailscale) cannot rotate them. Revisit as a follow-up if that proves too strict.
- Structured LLM provider/tier editing stays in the console product — but lives in the onboarding wizard reentry (`/console/onboarding?reentry=1&section=provider|tiers`), which already implements alias-replace saves with masked-key preservation. `Config.svelte` links there instead of hosting duplicate editors.
- Quick Start cards are a wrapping flex row, not a two-column grid: the text block keeps at least 9rem, and when the control does not fit beside it the control drops under it (right-aligned) instead of squeezing the title to a word per line. Lines pack to the top (`align-content: flex-start`), so a card stretched to its row's height never pushes a wrapped control to the bottom.
- The `llm_providers` card's ghost **Test connection** probes every provider alias (`POST /v1/admin/providers/test`, `lib/providerProbe.ts`). Results sit in a full-width section under both columns (top `border-subtle` rule), one row per alias, the default tier's first: mono alias, tertiary mono kind, a `default` badge, and a status badge on the right — `success` OK, `info` Unverified (a CLI too old to report its sign-in), `warning` Warning, `error` Failed — with a 2px left rule in the same hue. Under it a `text-secondary` summary and, when there is one, a mono `text-tertiary` detail (the CLI path or the provider's own error) that wraps anywhere. CLI providers are never reported as failing just because they have no model list.
- `SessionConfigPanel.svelte` (session-scoped tools/skills/commands/MCP allowlists, automation consent, style controls) is session/cwd control — core purpose. Unchanged.

**(b) Read-only inspection candidates** — validated read view + YAML key pointer. **Superseded by the freeze:** the read view described here was the first cut's Fields tab, which no longer exists. These fields have no console surface at all now; inspect them in `workspace/config/tars.config.yaml` against `config/tars.config.example.yaml`. The classification is kept as the record of which fields were never editing candidates.

- Operational tuning long-tail across sections: Runtime logging/rotation, API inflight caps, Remote Access, Memory embedding tuning, Usage limits/budgets, Pulse thresholds/windows, Reflection windows, Compaction numbers, Tools toggles/timeouts/providers, MCP allowlist, Agent Runtime persistence/archive/watch/consensus knobs, Work Ledger / Work Scheduler internals (leases, polling, A2A), Channels enables, Assistant binaries, notify/schedule settings.
- First cut: these rendered value + effective-value-under-env-override + default/restart/secret badges, and editing happened in the YAML file. Since the freeze only the Quick Start cards render those badges; everything in this list is file-only.

**(c) YAML-first removals** — editors deleted from `Config.svelte` in this cut (values remain visible read-only):

- All four heavyweight modal editors: generic JSON editor, LLM tier editor, LLM provider editor, embodiment provider preset editor.
- Consequence table: `llm_providers` / `llm_tiers` → deep link to onboarding wizard sections (capability preserved). `embodiment_providers_json`, `llm_role_defaults`, `usage_price_overrides_json`, `mcp_servers_json`, `agentruntime_agents_json`, `agentruntime_task_override`, and every other `json`/`string_list` field → read-only summary plus documented YAML key (`config/tars.config.example.yaml`). If a dedicated UI for embodiment presets proves necessary later, it should be a follow-up issue scoped against this policy.
- **Retained but currently unreferenced:** deleting the modal editors left `lib/configStructured.ts`'s draft builders (`makeLLMTierDrafts`, `buildLLMTiersFromDrafts`, `makeLLMProviderDrafts`, `buildLLMProvidersFromDrafts`, `makeEmbodimentProviderDrafts`, `makeEmbodimentProviderPresetDraft`, `buildEmbodimentProvidersFromDrafts`) and their constant tables with no component consumer — `Config.svelte` imports only the four display helpers. They are kept, still unit-tested, for the embodiment-preset follow-up named above; the client wrappers `saveConfig` and `getProviders` in `lib/api/config.ts` are unreferenced for the same reason. Treat this list as the inventory to delete if that follow-up is declined, rather than as code to quietly reuse.

### Shared form primitives (#931)

**`FormField` — extracted, onboarding migrated.** `src/components/onboarding/FormField.svelte` owns the label + optional hint shell that every wizard control sits in. The control is passed as a snippet child rather than described by props: the wizard's fields bind, dispatch, and validate in too many different ways for a control-generating component to cover without growing a prop per variant. Owning only the shell keeps every `bind:value` and `oninput` handler untouched.

All 18 call sites across the five section components now use it. The styles moved with it: `Onboarding.svelte` previously carried five `:global(.onboarding-field …)` rule blocks purely because the markup was duplicated across children, and those are gone.

Two consequences worth knowing before adding a field:

- **Controls carry the caller's style scope, not `FormField`'s.** Svelte scopes a snippet's markup to the component that wrote it, so `FormField`'s control rules must stay `:global()`, nested under `.onboarding-field` so they cannot leak. A per-control override — like the monospace treatment on the web-fetch allowlist textarea — belongs in the calling component, on a class attached to the control itself.
- **A conditional hint becomes a ternary prop.** The old markup inlined `{#if …}<em>…</em>{/if}` inside the label span; the equivalent is `hint={condition ? text : undefined}`.

**Still to do:** `Config.svelte`'s Quick Start controls are a *different* primitive — a schema-driven type dispatch (`bool` toggle / `select` / inline edit / sensitive button / `json` readonly) rather than a label shell — so they do not share `FormField` and want their own extraction. `bool-toggle` appears only in `Config.svelte`, so there is nothing to share yet. `SessionConfigPanel.svelte` has not been audited against `FormField`. Per the original plan these stay separate PRs with their own visual verification.

**Known issue found during the extraction:** the wizard's styles reference `var(--border-soft)` 16 times and that token is never defined, so every onboarding input, select, and textarea has silently rendered with no border. `FormField` preserves the broken token verbatim so the extraction is provably behavior-identical; fixing it is #948, because making borders appear across the whole wizard is a real visual change that wants its own review.

### CLI deprecation candidates (#931 — analysis only, nothing removed)

The 37 CLI subcommands overlap with console-only paths in a few places. Candidates marked for a future deprecation decision; each has a working replacement path today:

| Command | Why candidate | Replacement path |
|---|---|---|
| `tars approve list / run / reject` | Mirrors Ops page approvals workflow one-to-one (`/v1/ops/approvals`) | Console Ops page |
| `tars cron list / get / runs / run` | Mirrors Cron page CRUD + run history (`/v1/cron/*`) | Console Cron page |
| `tars auth passwd` | Mirrors RemoteAccessCard password change (`PATCH /v1/auth/users/{role}/password`) | Console Remote Access card |
| `tars remote status / enable / disable / url` | Mirrors RemoteAccessCard Tailscale controls (`/v1/admin/remote-access/*`) | Console Remote Access card (CLI keeps `url` value for scripts) |
| `tars skill / plugin / mcp search · install · uninstall · update · info` | Hub operations duplicated by Extensions page (`/v1/hub/*`) | Console Extensions page |

Keep-list rationale: `serve/service/status/health/doctor/init/version/worker/assistant/pack/reset/auth init|pairing-code` have no console equivalent or are needed when the console is unavailable (headless recovery, scripting, CI). Deprecation of any candidate above should be its own issue with an exit survey of scripts using them.

### Orphaned-route check (#931 first cut)

Endpoints the console stopped calling in this cut:

- `PUT /v1/admin/config` (was YAML-tab save): no longer called from any component. Server route retained at `internal/tarsserver/main_serve_api.go`; reachable via HTTP API for scripts/tooling. No CLI equivalent exists (`tars serve --config-check` only validates). Follow-up candidate if it stays uncalled, not removed now.
- `GET /v1/providers` (was tier-editor provider metadata): no longer called from any component. Route retained; useful as a raw API for integrations. Same disposition.
- `PATCH /v1/admin/config/values`: still called (Quick Start saves). Unchanged.
- All other endpoints previously called by the console remain called; nothing was deleted server-side.

## Colors

The palette is rooted in cool graphite neutrals, a single signal-green accent, and four semantic states.

- **Primary (`#3ee07f`):** Signal green, like a terminal's ready light. The sole driver of interaction: primary buttons, focus rings, the selected row, link emphasis, focused borders. Used sparingly so that when it appears, it commands attention. Pair `primary-hover` (`#2fc56b`) for hover/pressed, `primary-muted` (alpha 0.12) for accent backgrounds, and `primary-text` (`#7cf0a8`) for text on muted accent surfaces. Text on a solid green fill is always `primary-contrast` (`#06140c`), never white: white on this green fails contrast. In CSS, tint with `rgba(var(--primary-rgb), α)`; never hard-code the accent (a test fails on the retired amber). Canvas and Mermaid colors, which cannot read CSS variables, come from `src/lib/themeColors.ts`, tested against these tokens.
- **Surfaces (`surface-base` → `surface-active`):** A six-step neutral elevation ladder. `surface-base` (`#141414`) is the page; `surface` (`#1c1c1c`) is a card; `surface-elevated` (`#242424`) is hover/header; `surface-inset` (`#111111`) is for inputs and code. Steps are tonal, not shadow-driven.
- **Borders (`border-subtle` → `border-strong`):** Three weights of grey for separation. `border-subtle` divides cards from background; `border-default` outlines secondary buttons and inputs; `border-strong` is reserved for hover/focus states on outlined surfaces.
- **Text (`text-primary` → `text-ghost`):** Four levels of cool, neutral off-white. `text-primary` for body, `text-secondary` for labels and metadata, `text-tertiary` for placeholders and inactive captions, `text-ghost` for nearly-decorative micro-labels (code-block lang badges, etc.).
- **Semantic (`success`, `warning`, `error`, `info`):** Each ships with a `*-muted` tinted-background variant. Use the muted variant as the background and the solid variant as the text — never the reverse, and never solid-on-solid.

> **On muted tokens.** The DESIGN.md spec requires opaque sRGB hex values, so each `*-muted` token (including `primary-muted`) is the pre-blended result of the corresponding tint at low alpha (`primary` 12%, semantic states 10–12%) composited over `surface` (`#14171a`). The runtime CSS in `src/app.css` still expresses these as `rgba()` so they remain translucent on whatever surface they sit on; the design tokens here are the canonical *flat* values for tooling that requires opaque colors (Tailwind, Figma, DTCG export). If you change the runtime alpha, recompute the hex here.

### Pairings to avoid

- `text-ghost` on `surface-base` — readable only as decoration; do not use for any meaningful copy.
- Solid `success`/`warning`/`error`/`info` as a backgroundColor for body text — saturated; always reach for the muted variant.

### Brand mark

The mark is a T on graphite: a pale bar (`#dfe3e8`) across the top and, under a gap, a stem in signal green (`#3ee07f`). The T is the name; the stem is a terminal's block cursor, the place where the agent is working. It replaced an earlier photorealistic robot icon, which looked out of step with the rest of the console and lost all detail below ~32px. Two flat marks were tried and dropped on the way: a four-point spark (the generic "AI" glyph, it said nothing about TARS) and four upright slabs (they read as an equaliser or a bar chart).

- **Source of truth**: `desktop/internal/icon/icon.go` (`mark`, called by `App`/`Mobile`/`Launch`/`Tray`/`Template`/`Maskable`). Every shipped icon file is a rendering of this one Go function — there is no hand-edited raster source. `desktop/tools/appicon`'s header comment has the full list of `go run ./tools/appicon -kind … -size … -out …` commands that regenerate every committed file (console public assets, `docs/brand/`, `mobile/ios/` app icon and launch image, the desktop app icon). The README header PNGs are `docs/brand/tars-readme-header*.svg` (which embed `tars-icon.png`) rendered at 760×220 on a transparent background. The iOS launch cover (`LaunchMarkView` in `mobile/ios/App/App/SceneDelegate.swift`) draws the same proportions natively and must change with `markRects`.
- **Shape**: two rounded rectangles only (`markRects`): the bar 53% of the mark's box wide, the stem 17% wide and about two and a half times the bar's height, a gap of under 5% between them. Only the stem is green — a green bar as well reads as a plain letter, and the cursor is lost.
- **Size rule**: at 48px and below every edge snaps to a whole pixel, both widths are even (so the stem sits exactly under the middle of the bar), corners are square, and the stem thickens to a fifth of the box. Re-tune by rendering 16, 32, 64 and 512px side by side, not by eye on one size.
- **Tray state**: the Windows/Linux tray icon shows its state as a badge in the bottom-right corner (`Tray`, colour from `DotColour`), cut out of the mark so the two never merge; idle has no badge, offline greys the whole mark. The macOS menu bar icon (`Template`) is the black mark alone; the state is the text beside it.
- **Maskable PWA icon**: `Maskable` shrinks the mark so its farthest point stays inside the W3C maskable-icon safe zone (a circle of radius 40% of the icon size from centre) — a host may crop anything outside that circle.
- **One mark everywhere**: the former robot mascot is retired from every surface that used it, including the chat avatar (`tars-avatar.png`) and the README header — `tars-icon.png` and `tars-avatar.png` are now the same rendering, since a single flat glyph has no separate "avatar angle" the way a 3D mascot render did. The `Nav`/`ChatMessageItem` avatar frames dropped the warm peach gradient and brightness/contrast/saturate filter that existed to make the photorealistic robot pop — a flat vector mark needs neither.
- **Out of scope**: CASE, the floating companion's animated sprite body (`src/assets/case/case-bot.webp`, see the Motion section below), is a separate, hand-animated character on its own art pipeline (`scripts/case_sprites.py`, `docs/plans/case-companion/design/v2/`) and was not redrawn as part of this mark change.

## Typography

Three families, each with one job:

- **IBM Plex Sans** handles headings (`h1`–`h4`, 600) and running prose (`body-md`, `body-sm`, 400). It is an engineering grotesque: neutral, compact, readable at small sizes, with none of the friendly roundness of consumer chat apps.
- **IBM Plex Mono** handles code (`code`) and `label-caps`: inline code, code blocks, log output, and every small uppercase label (card titles, badges, group labels). Mono labels are what make the UI read as a tool.

Headings step down narrowly (1.75 → 1.375 → 1.125 → 1 rem) because most of the UI is mid-density list/card surfaces — large hero type would feel out of register. `label-caps` (IBM Plex Mono 0.6875rem, uppercase, 0.06em tracking) is reserved for slot labels above editable fields, card section titles, group labels, and badges.

### Rules

- Do not introduce a fourth font family.
- Do not use weights below 400 or above 600 — the scale only exercises 400/500/600.
- Do not set `text-transform: uppercase` outside of `label-caps`-derived classes.

## Layout

Spacing follows an 8-rooted scale with a 4-unit half-step (`xs`) for micro-adjustments. The default rhythm of a card is `lg` (16px) inside `lg` (16px) outside; the default gap between siblings is `md` (12px). Larger pages use `xl`/`2xl` for outer page padding.

The console uses a fixed left navigation (`220px`) and a fixed top header (`52px`); the remainder is a single content column with a max-readable width on long-form views (memory, sysprompt). On viewports below 768px the nav collapses to zero width and a header-driven menu is expected to take over.

The chat route is moving to a three-column workbench (#967): the session sidebar, then the conversation, then the dock. The conversation column keeps its max-readable width. The dock and sidebar give up width first, and each can be collapsed with `⌘J` and `⌘B`. Below 768px only the conversation shows, and the sidebar and dock open as overlays.

Don't crowd. The system has so much spacing tokenized because the worst failure mode of a dark dense UI is a panel of 12 cards with 4-pixel gaps that read as a single grey wall.

## Elevation & Depth

There are no shadows. Depth is conveyed entirely through:

1. **Tonal layering.** Stack `surface-base` → `surface` → `surface-elevated` to suggest hierarchy.
2. **Border subtlety.** A single `border-subtle` (`#282828`) line is enough to separate a card from its background — anything heavier reads as a heavy outline.
3. **Accent borders for focus.** Focused inputs and active tabs get a 1px `primary` border. This is the only place pure accent appears as an outline.

Reasoning: shadows on dark surfaces tend to either disappear (low contrast) or look like halos (high contrast). Tonal stepping reads cleanly at every brightness setting.

## Shapes

Three corner radii: `sm` (2px), `md` (4px), `lg` (6px). Buttons, inputs, and badges use `md` or smaller; cards and elevated surfaces use `lg`. Nothing is fully pill-shaped — the system has no `full` radius.

Rationale: generous rounding reads as approachable consumer software. Tight 2–6px corners read as a precise tool and keep dense rows aligned.

## Motion

Motion is decoration, never the only signal. Every repeating or decorative animation (floating, blinking, pulses, enter animations) stops under `prefers-reduced-motion: reduce`; the state it hints at must still read from text, colour or position. A reduced-motion block must name every animated selector on its own, not lean on a bare base selector that a more specific rule would otherwise outrank. `tests/companionPet.test.ts` checks this for the companion pet (CASE).

### CASE's expressions

CASE is a companion robot, TARS's counterpart (case-companion phase 1.5, which replaced the phase 1 meerkat): a small two-panel slab with a screen for a face and an antenna LED for its state. It is drawn in two layers (`CaseFigure.svelte`):

- **Body**: one raster sprite sheet, `src/assets/case/case-bot.webp` — one row of 128px cells shown at 64×64. The frames were drawn with codex CLI image generation and built by `scripts/case_sprites.py`, which also writes `lib/caseSprite.generated.ts` (frame order, the screen rectangle, the LED per frame). `lib/caseFigure.ts` turns that layout into custom properties on `.companion-body`, so a regenerated sheet needs no hand-edited pixel values. This sheet is the only image CASE may use: no `<img>`, inline SVG, external URL, data URI, font icon, GIF/APNG/Lottie or JS frame loop (`tests/companionPet.test.ts` checks the source and a 150 KB budget). The sources, prompts and pipeline notes live in `docs/plans/case-companion/design/v2/`.
- **Face and LED**: CSS spans on top of the sprite. The face sits inside the screen rectangle and is sized in percent of it; the LED (`.companion-gem`) sits over the sprite's own grey LED.

Every part is always in the DOM. One class on `.companion-body`, `expr-<name>`, picks both the face shape and the pose frame — CSS only, nothing from JS — so a clone with another `expr-*` class draws that expression (the e2e galleries rely on this). That class comes from the pure function `companionExpression` in `lib/companion.ts`. `CompanionPet.svelte` owns the state, timers and listeners and only mounts `CaseFigure`.

Parts: the sprite (`.companion-sprite`), the screen (`.companion-screen` holding brows, eyes and working's progress line), the antenna LED (`.companion-gem`) and sleepy's `z`. CASE's colours are local custom properties on `.companion-body` (`--case-*`), never global tokens.

Pose frames: `base` (most expressions), `alert` (antenna shoots up, arms swing out), `working` (arms forward), `wave`/`wave2` (greeting's raised arm), `off` (antenna folded flat, arms tucked: asleep, and the first beat of booting). Every pose is an edit of the blank-screen master, and only its arm or antenna region is composited onto the master, so the body and screen are pixel-identical in every frame and a pose change does not shimmer.

A state colour rides only on the antenna LED. The eyes are always the one signal green (`--case-eye`), so nothing on the face carries colour as its only difference: two expressions that differed only in LED colour would be one expression, not two. `tests/companionPet.test.ts` checks that no other selector uses a `--case-gem-*` colour and that no eye or brow rule sets another colour. Brows stay invisible unless they carry meaning (`alert`/`upset`/`wary`); elsewhere a brow line is just noise. Brows are at least 2px tall so they still read at 64px.

Eight expressions:

| Expression | Eyes (on the screen) | Brows | Pose | LED |
|---|---|---|---|---|
| `neutral` | rounded rectangles, blinking | hidden | base | grey |
| `working` | narrowed, glancing down at a running progress line | hidden | arms forward | amber, pulsing |
| `alert` | big, stop blinking | both lift | antenna up, arms out | orange |
| `happy` | ∩ arcs | hidden | base | green |
| `upset` | small dots | both furrow down toward the middle | base | orange |
| `wary` | one squinted, both glancing sideways | one raised, one lowered | base | amber |
| `sleepy` | shut to dim lines | hidden | leans (static `rotate`), a `z` floats | dark grey |
| `greeting` | a wink (one arc, one wide) | hidden | one arm raised | green |

Each expression differs from its nearest neighbour in at least two shapes, not just a small nudge. `alert` and `upset` share the LED colour, so they differ in eye size, brow direction and pose all at once.

What picks the expression — `companionExpression(snapshot, cues?)`, pure, tested in `tests/companionPet.test.ts`:

1. `snapshot.lines` (from `companionState`, i.e. real waiting/running/failed state) always wins over a cue: a failure line → `upset`, a pending/queued approval line → `alert`, a running-turn line → `working`.
2. Only when there is no such line, an optional `cues` argument picks the rest, in order: `warning` → `wary`, `justFinished` → `happy`, `justArrived` → `greeting`, `longQuiet` → `sleepy`.
3. Nothing at all → `neutral`.

The six old moods (`idle`/`spark`/`focus`/`warn`/`error`/`success`) are gone; they mapped onto these eight one-to-one or were never produced (`spark`, `success`) and would otherwise be dead code sitting next to the real thing.

`prefers-reduced-motion: reduce` stops the float and blink, same as any other decorative animation here — the expression itself is read from shape alone, not from the motion that goes with it. Sleepy's lean is a static `rotate`, separate from its breathing `transform`, so it holds with motion off.

### Cues (#1191)

`CompanionPet.svelte` fills in the `cues` argument from real events and timers, each a pure function in `lib/companion.ts` the component calls on a real clock:

- **`warning`**: a warn-severity SSE event (`companionWarningFromEvent`) — something is off, but not yet a failure. Never opens the bubble.
- **`justFinished`**: another session's running turn disappears from `GET /v1/chat/activity` without landing in a recent failure (`companionTurnsJustFinished`/`companionFailedSessionIds`) — it finished, not failed. The session the chat route has on screen (or, on the focus pipeline screen, its session plus its Q&A session, tars#1247) is left out, same rule as `companionState`'s lines.
- **`justArrived`**: the console is opened, or a tab hidden for ten minutes or more (`COMPANION_JUST_ARRIVED_HIDDEN_MS`) becomes visible again (`companionJustArrived`). A quick tab switch is not an arrival.
- **`longQuiet`**: no input for five minutes (`COMPANION_LONG_QUIET_MS`) with nothing waiting (`companionIsLongQuiet`) — level state, not an edge, so it clears the instant an input event arrives, before the next timer tick even runs. "Input" is a click, a keystroke, a drifting pointer, or a scroll (`pointerdown`/`keydown`/`pointermove`/`wheel`) — a reader who is only looking, not clicking, must not have CASE doze off under them. `pointermove`/`wheel` fire far more than once a second, so the write to `lastInputAt` is throttled to at most once a second (`companionShouldRecordInput`, pure, injected clock) rather than on every event; the first input after a long quiet stretch always passes the throttle, which is what wakes a sleeping CASE immediately. This tracking is a separate listener set from cursor gaze's own `pointermove` (`startInputTracking`/`stopInputTracking`, not `startGaze`/`stopGaze`): it runs under `prefers-reduced-motion: reduce` too (a longQuiet→`sleepy` transition is a shape change, not a motion) and only stops while the tab is hidden.

`warning`/`justFinished`/`justArrived` are edges, not level state: `companionCueTick` holds at most one of the three at a time (a higher-priority signal — in that same order — replaces a still-showing lower one; a same-or-lower one never interrupts) and each expires on its own after a few seconds (`COMPANION_CUE_DURATIONS_MS`), falling back to whatever `snapshot.lines` or `longQuiet` says next. `companionCuesFor` assembles the `CompanionExpressionCues` `companionExpression` reads. None of this ever outranks a real line — `snapshot.lines` still wins, as above.

### Server-driven cue (#1192)

A `category: "companion"` SSE event lets the server (initiative, #1000, out of scope here) tell CASE what to show, through the same cue machine above rather than a separate path: it is a fifth `CompanionCueKind`, `'server'`, outranking `warning`/`justFinished`/`justArrived`/`longQuiet` — real waiting/failure/running state in `snapshot.lines` still outranks it.

Wire format — one optional field added to the shared notification shape (`notify.go`'s `notificationEvent`, the same pattern `job_id`/`open_path` already use), carried over `/v1/events/stream` only:

| Field | Meaning |
|---|---|
| `category` | `"companion"` |
| `expression` | one of `COMPANION_EXPRESSIONS` — an unrecognized value drops the *whole* event, not just the face |
| `message` | optional. The bubble's one line, shown as plain text only (never `{@html}`), clipped to 140 chars |
| `session_id` | optional. Where clicking that line goes (`/console/chat/<id>`) |

The console validates every field on receipt (`companionServerCueFromEvent`, pure): besides an unknown `expression`, an event older than 60s (`COMPANION_SERVER_EVENT_MAX_AGE_MS` — a reconnect/replay guard) or a `coalesced` replay is dropped outright, and a `session_id` matching a session already on screen (the chat route's active session, or — tars#1247 — the focus pipeline screen's own session or its Q&A session) keeps only the expression — that screen already shows the message, so the line is suppressed (same rule `companionState` applies to a viewed session's own pending/running lines).

A body_only event (no `message`) only changes the face: it never opens the bubble or touches the badge, and the cue fades after `COMPANION_SERVER_CUE_NO_LINE_MS` (6s). An event with a line opens the bubble by itself, same trigger as a new approval wait or failure, and the line sits above the "waiting on you" list — tinted with the brand colour (`.companion-line-server`), not the neutral/failure borders those use, so it reads as CASE talking rather than another queue item. It holds for up to `COMPANION_SERVER_CUE_LINE_MS` (5 minutes), until the user dismisses it — closing the bubble, or clicking the line when it has a `session_id` (which also navigates there) — or until a *newer line* replaces it, whichever comes first; a later body_only companion event never cuts a still-showing line short (`companionCueTick`'s server sub-rule, #1192 review). A line with no `session_id` is a static row (`.companion-line-server-static`) that only closing removes.

Server-side, this category never reaches the general notification path: `notificationDispatcher.Emit` special-cases `category: "companion"` to publish straight to the live broker, skipping the notification store (`/v1/events/history`, unread count) and the desktop notifier — it is CASE's own face, not a general alert. The console mirrors this on receipt: `companionFailureFromEvent`/`companionWarningFromEvent` return nothing for a companion event regardless of the `severity` it happens to carry, and `App.svelte`/`Home.svelte` route it to the cue machine instead of their "recent notifications" list or unread counter.

### Arrival brief and check-in answers (case-companion phase 3)

Two additions to a server line (#1192 above), both carried on the same `category: "companion"` event and both only ever shown *with* the line they came with — when the line is suppressed (its session already on screen), so are they.

| Field | Meaning |
|---|---|
| `brief` | brief lines, at most 6: `{kind, severity, text: {en, ko}, href}`. An arrival greet's "while you were away" lines (at most 3, `kind` waiting/failed/finished/recovered/advanced), then the morning brief (tars#1001, at most 3: schedule/yesterday/open); or an evening recap's lines (done/failed/open). `severity` block/info |
| `actions` | a check-in's answer buttons: `ok`, `snooze`, `quiet_today` |
| `entry_id` | the initiative entry the buttons answer |

- **Brief lines.** Under the greeting line, one full-width row per item (`.companion-brief-line`, the waiting-line button recipe): a mono uppercase chip with the urgency in words ("Needs you" in signal green for block, "Update" muted for info) and the server's sentence in the console's language (`companionBriefText`). A block row also gets the signal-green border tint; colour never carries the urgency alone. Clicking a row goes to its `href` and closes the bubble, like the server line. The server writes every word and every link (`internal/initiative/brief.go`); the console validates them (`companionBriefFromWire`: known kind and severity, both languages present, a `/console/` path only — an outside URL drops that row, never the greeting) and builds nothing itself.
- **Morning brief and evening recap (tars#1001).** Same rows, same recipe, no new styling: the morning brief's lines (the cron runs left today, yesterday in counts, the work in progress, all "Update") follow the arrival lines under the day's first greeting or follow-up, and an evening recap's line carries its own rows ("Update" for done and open, "Needs you" for a failure). The list's label reads "Brief" / "브리핑" since it is no longer only "while you were away". The server dedups (a pipeline an arrival line names is not listed again), so the console only renders.
- **Check-in answers.** A row of three small buttons under the check-in line (`.companion-checkin`, wraps on a narrow bubble): **I'm fine** / **Again in 20 min** / **Quiet for today** (괜찮아 / 20분 뒤 다시 / 오늘은 조용히). Each posts to `POST /v1/initiative/checkin/answer` — the button is the answer, nothing reads the user's words. "I'm fine" closes the bubble at once; the other two close it once the server has the answer, and otherwise keep it open with one line in the error red ("Couldn't save that") so a lost "quiet for today" is never silently dropped. The buttons are disabled while an answer is in flight.
- Both are pure layout on top of the server line: no new expression, action or animation, so nothing new to stop under reduced motion.

### Asking CASE a question (#1236)

Typing into CASE's own input and sending no longer opens a new session: the words become a normal chat turn on the **main session** (`session_id: "main"`, the server resolves it — `handler_chat.go`'s `resolveChatSession`), the same session initiative (#997) speaks into, so a greeting answered from the bubble lands as a reply in the same thread the reply-tracking (#1221) already watches. No new server endpoint — the existing `POST /v1/chat` and its stream carry the turn, through `lib/stores/companionAskStore.svelte.ts` (`companionAsk`, a module-level singleton like `chatSession`). The console sends the same `console_context` guidance the old handoff carried (`lib/companion.ts`'s `companionAskContext`, renamed from `companionHandoffForAsk`): the companion tone, the console area, and no tools unless asked.

The turn runs on the **light tier**, this turn only — `tier_recommendation.chosen_tier: "light"` with no `pin`, so the session's own `tier_pin` is untouched (`resolveChatTierRecommendation` only pins when asked to). `lib/companionAsk.ts`'s `companionAskTierRecommendation` skips light — falling back to the session's own tier instead — only when that tier would resume the main session's CLI session (`upstream_session_id` made by its kind, claude-code-cli/antigravity-cli) and light is another kind, native or CLI. The server never hands a CLI's session to another kind; a turn on another kind makes it drop that session (`chat_upstream_session.go`), so one small question would cost the next turn a fresh start from the whole transcript. Same-kind CLI resume (a different model, same CLI) is unaffected.

The bubble shows the question and the streamed answer as plain text only — never `{@html}` — in a `.companion-qa` block that sits above the waiting lines, the same position the server line (#1192) uses; the two can show together, independent signals. The answer reads in the normal body text colour (`--text-primary`), not `--primary-text` (the signal-green accent tint badges and links use) — it is prose, not a signal; the question above it is a muted, bold label, clamped to 2 lines (`-webkit-line-clamp`) with the full text as its `title` tooltip rather than pushing the answer down the bubble. It holds the bubble open the same way a server line does (`companionShouldAutoClose`'s extra boolean, now `hasServerLine || holdOpenForAsk`) and survives other lines coming and going — the last question/answer stays until the user dismisses it (`.companion-qa-dismiss`) or asks again, never auto-closed or pushed out on its own. A long answer is capped in the bubble (`lib/companionAsk.ts`'s `truncateCompanionAnswer`, cut at a word/line boundary near 480 characters) with a **Continue in chat** link to the main session — the full answer is already in its transcript regardless, since only the *bubble's own display* is capped, not what the server saved. Refused/failed sends (`busy`/`network`/`limit`/generic `error`, `lib/companionAsk.ts`'s `classifyCompanionAskError`) show a short note in the same block and leave the typed text in the input — nothing is cleared until a send actually succeeds. While CASE's own turn streams, the expression is forced to `working` unless a real failure or approval wait already outranks it (`companionAskExpressionOverride`, the same priority order `companionExpression` uses for its own lines), and the main session's own "running" line is left out of what the bubble *renders* (`suppressRunningLine`) — the Q&A block already shows that; a pending tool approval still shows the ordinary waiting-list line, unsuppressed. The same turn finishing is also left out of the `justFinished` cue (`companionTurnsJustFinished`'s extra excluded-id argument) and of a browser notification (`sessionActivity.svelte.ts`'s one-shot `suppressNextDoneNotify`, armed right before the send) — both would otherwise read CASE's own answer as some unrelated session finishing; a successful send also calls `sessionActivity.markSeen` on the main session so the board does not show it `done_unread` either. The ask input and its submit button both refuse a second question while the first is still streaming (`companionAsk.busy`) — `CompanionAskStore.ask` itself also refuses a second, overlapping call as a backstop, since two concurrent sends would otherwise mutate the same `question`/`answer`/`status` fields through two live `streamChat` callbacks and corrupt each other's display.

Asking while the main session is already on screen (`activeChatSessionId === companionAsk.mainSessionId`) does not duplicate the stream in the bubble: CASE pushes `{ kind: 'companion-ask', text, context }` onto `lib/stores/chatCommandQueue.svelte.ts` (the same cross-component queue other global commands use), `Chat.svelte` drains it into `ChatPanel.sendCompanionMessage`, which calls `submitChat`'s own `companion` option — the same send path, and the same stopped/refused/dropped handling (including dropped-turn reattach), every other turn gets, rather than a second, separately-written one: Stop reads as the turn simply ending, not a failure, and a connection drop still reattaches instead of showing a false error. It bypasses the composer draft entirely (not `chatInput`, not the attachment/mention/review-notes state), so a message the user was mid-typing there is never clobbered, and reports back through `companionAsk.beginInThread`/`finishInThread` rather than the bubble's own `question`/`answer` fields, so the bubble shows only a short "answering in this chat" note while the thread streams the real reply. Two independent connections (the bubble's own `streamChat` call when asking from elsewhere, `ChatPanel`'s own call when already on the main session) never run at once for the same question — the routing decision picks exactly one.

Before sending (either path), the console checks `GET /v1/chat/activity` for the main session's own `running` state (`lib/companionAsk.ts`'s `isMainSessionBusy`, the same snapshot `sessionActivity.svelte.ts` polls) and refuses locally rather than round-tripping — a stale read still falls back to the server's own 409. A refusal shows "the main session is busy" plus a link to it (omitted when already there, since navigating would be a no-op) and keeps the typed text. The link and the busy check both need the main session's real id, resolved once from `listSessions()` (`kind === "main"`) and cached (`companionAskStore.svelte.ts`'s `mainSessionId`) — but the turn itself always addresses `session_id: "main"` on the wire regardless, which the server resolves on its own (it already has a real main session by the time it serves any request, `main_serve_api.go`'s one-time `resolveMainSessionID`/`EnsureMain`), so a `listSessions()` hiccup only costs the id for the busy check and the link, never the send itself; the id is retried once more after a successful turn.

Removed: the old handoff (`navigateWithPrompt`'s `context` argument, `aiContext`, `initialContext` on `Chat.svelte`/`ChatPanel.svelte`, `pendingConsoleContext`, the "Companion context attached" chip) that opened a new session and copied the words into its composer. `navigateWithPrompt(prompt)` itself stays — `MemoryCenter.svelte`'s "Ask AI" still uses it, now prompt-only.

### CASE's Bridge (case-companion phase 2)

A panel for asking CASE about TARS as a whole (`CaseBridge.svelte`, `lib/stores/caseBridgeStore.svelte.ts`, decision record `docs/decisions/case-bridge.md`). Mod+/ toggles it on every screen; the palette and **Ask about TARS** in the bubble's options menu (⋯) open it too — a menu item, not a line under the input, so the bubble that opens by itself never grows over the needs-input bar's buttons. It goes with CASE: when the companion is off (config, zen mode, setup, login) the panel and its shortcut are off.

- **Place.** A panel on the right edge, 480px wide, `top/right/bottom: --space-4`, z-index 95 — above the page and CASE (90), below the palette and help. Full screen below 900px. Same surface recipe as CASE's bubble (signal-green border tint, elevated surface, the bubble's shadow). Opening the Bridge from the bubble closes the bubble so the two never stack in one corner. Escape closes the panel.
- **Header.** CASE's own figure at 64px (`CaseFigure`) — neutral at rest, `working` with the thinking/speaking overlay while an answer streams — then "Bridge" and a one-line subtitle, and a close button.
- **Context row.** "Looking at: <screen>" and a two-button scope toggle (All of TARS / This screen). "This screen" is enabled only where a chat or a focus pipeline is on screen; elsewhere a question is about all of TARS.
- **Conversation.** This page's questions (muted, bold, small) and answers (body text, `pre-wrap`), plain text only — never HTML. While an answer streams, the `<case-cards>` block is never shown, not even half-typed (`caseBridgeVisibleText`). Before the first text, "Reading the status...". An error is one line in `--error`.
- **Cards.** Up to four under an answer, each a full-width button: a mono severity label ("Needs you" in `--error` with an error-tinted border, or "Info"), the title, and a muted second line. Clicking goes to the card's screen and closes the panel. The server builds every link; the console never takes a URL from the model.
- **Follow-up chips.** Up to three pill buttons under the conversation when nothing is streaming: one per kind of card the last answer pointed at, then "Is anything stuck?" and "What changed in the last hour?" (`caseBridgeFollowUps`). A chip sends its text as the next question.
- **Input.** One line and an Ask button; disabled while an answer streams. The panel keeps the last 20 exchanges of this page; the first open on a page brings back the last answer the server holds.

### Actions (#1191)

A one-shot animation plays exactly once when the expression *changes* into one of five, and does not replay while that expression holds (`companionActionFor(previousExpression, expression)` in `lib/companion.ts`, a pure table lookup; the component tracks `previousExpression` and clears the action on its own CSS `animationend`, matched by name so an unrelated animation bubbling up — blink, breathe — never clears it early):

| Expression | Action | Where it plays |
|---|---|---|
| `alert` | bounce | `.companion-body` |
| `happy` | nod | `.companion-body` (a short dip) |
| `upset` | shake | `.companion-body` |
| `wary` | tilt | `.companion-body` |
| `greeting` | wave | `.companion-sprite`, flipping between the `wave` and `wave2` frames (`step-end`, so the arm jumps between two positions instead of the sheet sliding) |

`working` and `sleepy` have no one-shot action; they are the two *continuous* states instead, repeating for as long as they hold: working's LED pulses and its progress line runs, sleepy's body breathes (a slow scale) alongside a drifting `z` (`.companion-zzz`, hidden everywhere else, CSS only).

### Changing shape (case-companion phase 1.5)

An expression change morphs the face instead of snapping it: the eyes and brows transition their position, size, corner radius, opacity and tilt over 180ms on one easing token, `--case-ease` (a small overshoot, so the change reads as the robot reacting). A pose change cross-fades: the CSS switches the sprite frame at once and a second layer, `.companion-sprite-prev`, showing the frame from a moment ago fades out on top over 180ms. `CaseFigure` adds that layer when `caseFrameFor(expression, talk, asleep)` (`lib/caseFigure.ts`, a mirror of the CSS's frame choice that `tests/companionPet.test.ts` checks against the stylesheet) changes, and drops it on its own `animationend`. Under reduced motion the transitions are off and the layer is not shown — the new shape and pose appear at once.

### Talking (case-companion phase 1.5)

While CASE's own bubble answer streams, its face is forced to `working` (above) and `companionTalk(expression, asking, answer, inThread)` (`lib/companion.ts`, pure) adds an overlay class: `talk-thinking` until the first text arrives, then `talk-speaking` (from the start when the answer goes into the main session's own thread, where the bubble never sees the text). It is an overlay, not a ninth expression: `companionExpression`'s table and the override's priority are unchanged, and a failure or approval wait that outranks the override shows its own face with no overlay. Both states stand up straight (`base` pose) and drop the progress line; thinking glances up and sways the eyes, speaking shows three sound-wave bars under the eyes (`.companion-wave`). The LED keeps working's amber pulse.

### Sleep and boot (case-companion phase 1.5)

The bubble header's options button (`.companion-menu-toggle`, "CASE options") opens two choices: sleep for an hour, or sleep until something needs CASE (`companionSleepFor`). The choice is a per-viewer convenience, kept in `localStorage` under `tars.case.sleep` (`companionSleepToStorage`/`companionSleepFromStorage`, every access in try/catch; a malformed or expired value reads as awake). Asleep (`.is-asleep`): the `off` pose, the face, LED and `z` hidden, no lean or breathing, and the screen's light collapses to a dot once (`.companion-screen::after`). No actions, idle play or gaze run, and a server line does not open the bubble. The badge stays. A screen reader hears "CASE is asleep" from the status line.

It wakes when an hour's sleep runs out, when a new approval wait or failure arrives (the same edge that opens the bubble by itself, in both modes), or when the user clicks it (which also opens the bubble). Waking, and every arrival (opening the console, or a tab coming back after ten minutes), plays a one-shot boot (`.is-booting`): the `off` pose for a beat, a scan line sweeping down the screen, then the face and LED coming on; greeting's wave waits until the boot is done. The component clears the class on `companionBootFrame`'s `animationend`, and never sets it under reduced motion.

### Idle play (#1191)

While CASE is `neutral`, nothing is waiting, and the bubble is closed (`companionIdleEligible`), it plays a short look-around, yawn, wink or scan (the eyes sweep left and right and the LED blinks once) every 60–180 seconds (`companionNextIdle(random)`, pure — the delay and the kind both come from an injected `() => number` so the schedule is deterministic under test; the component injects `Math.random`). Purely decorative: it never changes the expression or the badge. A real event can still move `expression` off neutral while a look/yawn/wink is mid-flight, and unlike the one-shot actions above, these animate the same eye shape an expr-* rule also sets (look and scan move the eyes, yawn squeezes them flat, wink closes one) — so staying alongside `expr-neutral` is enforced twice, not just intended: the CSS itself is scoped (`.companion-body.expr-neutral.play-look .companion-eye`, and so on), and the component clears `idlePlay` the instant `expression` leaves neutral rather than waiting for the animation's own end (which would not come anyway — losing `.expr-neutral` cancels it instead of finishing it).

### Cursor gaze (#1191)

When the pointer is within 200px of CASE's centre, the eyes lean up to 3px toward it, scaling linearly with distance and clamped at both ends (`companionGazeOffset`, pure geometry — no DOM). `CompanionPet.svelte` batches `pointermove` into one `requestAnimationFrame` via a `passive` listener and writes `--eye-x`/`--eye-y` custom properties on `.companion-eyes`; the eyes consume them with the separate `translate` property (not `transform`), so the lean composes with whatever an expression's own `transform` already does (working's downward glance, wary's side-eye) instead of replacing it; the blink animates `scale`, a third independent property. The eyes sit on a screen about 23px wide, so the stylesheet scales the lean to 60% to keep them on it. Four expressions whose eyes are not open shapes — `happy`, `upset`, `sleepy`, `greeting` (arcs, small dots, closed lines, a wink) — never get a lean; that is a CSS selector guarantee (`.companion-body:not(.expr-happy):not(.expr-upset):not(.expr-sleepy):not(.expr-greeting) .companion-eye`), not just the component's own `companionGazeApplies` check, so a stale offset can never leak onto one of those four.

### Stop conditions (#1191)

- **Hidden tab** (`document.hidden`): every timer (the cue/long-quiet tick, the idle schedule) and listener (cursor gaze's `pointermove`, and the input-tracking `pointerdown`/`keydown`/`pointermove`/`wheel` set) stops. The idle schedule resumes from the same absolute fire time it had before pausing, not a freshly rolled delay, so hiding the tab never resets how soon CASE plays next; the cue/long-quiet tick just restarts, since cue expiry is computed from wall-clock timestamps that stay valid regardless of whether anything was ticking while hidden.
- **`prefers-reduced-motion: reduce`**: actions, idle play and cursor gaze are off, and their timers/listeners are never even started — not merely hidden by CSS. Cue-driven expression changes (`happy`/`wary`/`greeting`/`sleepy`) still happen; only the motion that would otherwise go with them does not. Every new `animation`/`transition` selector this adds is named, one for one, in the `prefers-reduced-motion: reduce` block — `tests/companionPet.test.ts` checks this for the whole stylesheet, including these.
- **Unmount**: every timer and listener started in `onMount` is cleared in its cleanup.

### Hit area (#1191)

`.companion-button` — the clickable element — has no animation or transform of its own and never changes size: the float, every action, idle play, boot and the LED/breathing loops all live on `.companion-figure` inside it, which is `pointer-events: none`. A `z` or any other decoration is `pointer-events: none` too. This is the same hazard #1194 hit with the bubble covering a neighbouring button, applied to motion: nothing CASE does to itself may grow or move its own hit area over a screen element next to it.

## Components

### Buttons

Five variants — `primary`, `secondary`, `ghost`, `danger`, `warning` — plus a `sm` size modifier.

- `button-primary` is the only filled button. Use it once per screen for the main commit/run/save action. Background is the green accent; text is `primary-contrast` at weight 600, which passes WCAG AA comfortably. (The old amber/white pair failed at about 2.5:1.)
- `button-secondary` is the workhorse outlined button. Transparent background, `border-default`, `text-primary`. Most actions land here.
- `button-ghost` removes the border entirely. Use for tertiary or in-table actions where outlines would multiply visual weight.
- `button-danger` is a ghost variant tinted red. Always confirm the destructive action with a second affordance (modal, inline confirmation) before letting the click do work.
- `button-warning` mirrors `button-danger` but uses the `warning` color. Reserved for "this is reversible but unusual" actions (e.g., "Run pulse now" out of cadence).

`button-sm` reduces padding to `xs`. Use for inline actions inside dense rows; never for a primary CTA.

### Badges

Six tonal tints (`default`, `accent`, `success`, `warning`, `error`, `info`). Each pairs a muted background with a solid foreground from the same hue.

- Badges are read-only. Do not attach click handlers — if a label needs to be interactive, it's a button.
- Keep badge copy under 18 characters. Longer text breaks the rhythm of the row.
- Do not use more than two distinct badge tints in a single dense list — it overwhelms the row.

### Card

The default container. `surface` background, `border-subtle` outline, `lg` rounded, `xl` internal padding. A card may have a header row (`card-header` / `card-title`) using `label-caps` for the title.

Cards are the primary chunking device. When you want users to perceive "these things go together", put them in a card. When you don't, leave them on `surface-base`.

### CWD chip (composer status bar)

Sits in the status bar under the composer (it lived in the session header until #968). Compact mono chip (3px / `space-2` padding, `radius-sm`) that shrinks and truncates before crowding the bar. The active path renders in **`primary` (green)** with `font-mono`, prefixed by the dimmed label `cwd`. Click toggles a `position: absolute` dropdown that opens upward from the chip's right edge, listing every eligible cwd; the active row also reads in green with a small bullet marker. Disabled state uses `opacity 0.7` while a transition is in flight. The chip is hidden until the session has loaded (no eligible-cwd payload → no chip), so empty states never show a phantom widget.

### Folder picker (shared `FolderPickerDialog.svelte`)

A server-backed folder browser over `GET/POST /v1/filesystem/browse` (helpers in `lib/folderPicker.ts`). One component, two homes: the Files panel's "+" shows it inline, filling the panel at the server's home folder (`ArtifactPanel.svelte`); Focus mode's new-task form (below) opens it in a modal via the **Browse…** button next to the folder field and next to each extra-folder row, starting at that field's checked folder, else the primary folder, else home. Top to bottom: the `label-caps` title with `Select Here` / `Cancel`; the **path field** — a full-width mono `10px` input on `surface-inset` that reads as the old path strip until focused, then takes the 1px `primary` border (the Input fields rule). Typing or pasting a path and pressing Enter opens it: a leading `~` expands to the home folder the picker opened in, surrounding quotes and trailing slashes are dropped, and relative or `~user` paths are refused before any request. Escape puts back the folder being shown (and, with nothing to put back, is left for an enclosing modal to close on). Then `New Folder`, the error line (`error`, `role="alert"`), and a **filter** input (`Filter by name`, part-of-name, case-insensitive; Enter opens the first match, Escape clears it) that appears once a folder has subfolders and resets on every navigation.

As a modal (Focus mode): a `rgba(0,0,0,0.6)` backdrop centers a `surface-elevated` panel (`radius-md`, `border-subtle`, fixed `70vh` up to 640px) that clips the dialog's own border-top to its rounded corners. It closes on a backdrop click (the dialog's inner click stops the event so clicking inside it doesn't close) or on Escape. Escape is handled on the window, not the panel: opening a folder replaces the list and drops focus to `<body>`, where a panel handler would never hear it; a field that uses Escape for itself (a typed path to put back, a filter to clear, the new-folder prompt) stops the event first. `role="dialog"` `aria-modal="true"` on the focusable (`tabindex="-1"`) panel, focused on open; closing returns focus to the Browse… button that opened it.

A failed browse — missing path, a file, an unreadable folder — shows the console's own wording (by status, not the server's English message) with the path, and **keeps the current listing**, so a typo never loses the user's place.

**Dot folders are folded, not dropped.** Folders starting with `.` (`.cache`, `.config`, `.claude`, …) usually outnumber the ones people pick and pushed them below the fold, but some are real destinations (`.claude/worktrees/…`). So the list shows ordinary folders first and ends with a mono `text-secondary` toggle row, `▸ Hidden folders (N)` (`aria-expanded`, caret turns on open), collapsed each time the picker opens and kept open while navigating. While a filter is active the dot-folder matches are listed directly after the others — typing is intent enough — and an empty result reads `No folders match "…"`.

### "TARS spoke first" badge (chat thread, #1220)

Initiative's live mode (`initiative.mode: live`) can write a real assistant message to the main session on its own — a greet or check-in nobody asked for. The bubble that message lands in (`ChatMessageItem.svelte`) carries one small marker so the user can tell it from a reply: a mono `10px` pill (`.chat-spoke-first-badge`) right after the role label in the bubble's heading row, signal-green on a `rgba(var(--primary-rgb), 0.12)` tint with a matching `0.28`-alpha 1px border — quieter than the usage badge's neutral grey, since this is provenance, not metering, but still restrained: the message text is the point, not the badge. Text comes from `$t.chatThread.spokeFirst` (`TARS spoke first` / `TARS가 먼저 말함`). Shown only on an `assistant` message whose transcript entry carries `Initiative` metadata (`ChatMessage.spokeFirst`); every other message — including a normal reply that happens to follow one — has no badge.

### Memory question buttons (chat thread, #1001)

When initiative asks "should I remember this?" (`confirm_memory`), the bubble (`ChatMemoryQuestion.svelte`, under the message text) carries two small buttons — **Remember** (signal-green tint, the same `0.12`/`0.4` alpha recipe as the badge) and **Don't remember** (neutral: `--surface-elevated` on a `--border-default` border), `--text-xs`, `--radius-sm`. Once answered — here or on the Memory screen — the buttons give way to one `--text-secondary` line saying what happened (saved / won't remember / already handled). A failed request keeps the buttons with a short retry note. Text comes from `$t.chatThread.memoryQuestion`.

### Turn change card (chat thread, #969)

Sits under the last message of each turn that changed files, in the thread column (not inside a message bubble, since the Korean E2E reads the card's chrome). It is a `surface` box with a `border-subtle` outline and `radius-md`. Collapsed, it is one line: a caret and the mono `text-xs` summary `3 files +6 −2`, plus a ghost `Open in Changes` button on the right. Expanded, it lists each file as a header row (mono path, status word in `text-tertiary`, `+n` in `success`, `−n` in `error`) above a unified `DiffView`. The body scrolls past 480px. A turn whose recording was skipped shows one dim mono line instead (`± Not recorded: too many files changed`), and a turn that changed nothing shows no card at all. The card is keyed by the turn's user-message ID, so it returns when history reloads.

### Tool call changes (chat thread, #1032)

On native providers, a file tool's card (`write_file`, `edit_file`, `apply_patch`) learns what the call changed as it finishes, from the stream's `file_change` event. The collapsed card's header gains a mono `text-xs` `+n −m` (`success` / `error`) between the call preview and the elapsed time. Expanded, a `ToolCallChanges` block sits between the output and the result: the dim mono label `2 files changed`, then one foldable row per file laid out like the turn change card's file header (caret, mono path, status word in `text-tertiary`, `+n −m`), opening to the same unified `DiffView`, which scrolls past 360px. Binary and over-long files show the change card's dim notes instead of a diff. CLI providers send no event, so their cards stay as they were and only the turn change card shows their edits; a reloaded history shows tool cards without these rows, the turn card covering the same files.

The chat log is one `minmax(0, 1fr)` grid column, so a wide diff line or tool call scrolls or truncates inside its own box instead of pushing the whole log sideways.

### Tool approval card (chat thread, #970)

Appears in the thread where a tool call waits on the user — a `claude-code-cli` prompt or a high-risk TARS tool on a native provider, in the same event shape — at the point the prompt arrived; a bubble that already holds text is frozen and the turn continues in a new one after the card, as tool cards do. While pending it is a `warning-muted` box with a `warning` outline and `radius-md`: a bold heading (`Allow Bash?`, or Claude Code's own title), an `info` badge when a subagent asked, the mono `label-caps` kind (`COMMAND`, `FILE`, `URL`, `INPUT`) over the command, path, URL or JSON in a `surface-inset` block that scrolls past 240px, and the reason line. The actions are a secondary `Allow once`, a ghost `Allow Bash(npm test:*) for this session` (only when the server offers a rule — never for compound commands, `rm` or `sudo`), a ghost `Always allow Bash(npm test:*) in this folder` (when the server also offers a folder; its tooltip names the folder), and a danger `Deny`, with the dim mono key hint `y allow · s this session · a always · n deny` on the right. The card takes focus when it appears, so the keys work at once; they are read only while focus is inside the card, never from the composer. Answered, the card settles to a `surface` box with one mono outcome line (`success` for allowed, `error` for denied, `text-secondary` when the turn ended first). It settles from the server's `permission_resolved` event rather than the click, so a cancelled turn closes it too. Cards are not persisted: a reloaded history shows the tool calls, not the prompts. Always-allow rules are listed per folder in Session Config → Permissions (`PermissionRulesList`): one row per rule — mono rule text, dim provider label, danger `Remove` — and they can only be added from a card.

**Plan approval card** (#970). When Claude Code calls `ExitPlanMode`, the card shows the plan through `MarkdownContent` in place of the command preview, with three actions: primary `Approve · accept edits`, secondary `Approve · auto`, and ghost `Keep planning` (keys `y` / `n`). Approving saves the mode on the session and switches the running CLI at once. **Plan bar**: while the session is in `Plan`, no turn is running and the last message is the assistant's, an `info-muted` bar with an `info` outline above the composer says `Plan mode: read-only` and offers the same two approvals; each sets the mode and sends "The plan is approved. Go ahead and carry it out." as the next message. On native providers plan mode refuses high-risk tools without a card, so the bar is how a plan gets approved there.

**Needs-input bar** (#970, `ChatUnattendedApprovals.svelte`). When an unattended run of the open session (cron, Telegram, a subagent) waits on a tool call its permission mode asks about, a `warning-muted` bar with a `warning` outline sits above the composer, one per question, oldest first: bold `warning` `A cron run needs input`, the tool, and the mono preview (command, path or URL), with secondary `Approve` and danger `Reject`. It polls the ops approvals every 3s while the session is open. The Ops page lists the same questions as `tool call: exec` approvals: preview, reason and folder, an `Open session` link, and a dim note that the run skips the call after 30 minutes. Answered or expired questions keep their status badge (`expired` uses the default badge).

### Changes panel (dock, #969)

A right-zone dock panel (`±` on the rail) that reads the same store as the cards (`lib/stores/changes.svelte.ts`). From top to bottom:

- The heading (the Git Inspector's small caps `section-title`), a two-button segment (`This turn` / `Session so far`), and Refresh.
- The turns that changed files, newest first. Each is a row with the prompt preview on top and a mono meta line below (summary on the left, time on the right). Skipped turns show their reason in `warning`. Next to each recorded turn a narrow `↺` button (`surface`, `border-subtle`, `warning` on hover) reverts that whole turn through the same preview bar as `Revert turn`, without selecting it first.
- The recorded folder.
- The selected turn's files as a folder tree: folder rows (caret, mono `name/`, file count and summed counts, `text-secondary`, no border) fold and unfold, a folder holding only one folder shows as one row (`src/lib/`), and file rows keep their bordered style with the file name, status and counts. Rows indent 14px per level. Folded folders stay folded across turns.
- The selected file's `DiffView`, with the same Unified/Split toggle as the Git Inspector.

Selected rows take the `primary` border on `surface-elevated`, as in the Git Inspector.

Reverting (P1 PR6) happens in the panel, never in the thread's card:

- **Where the actions sit.** Under the folder line, the selected turn offers `Revert turn` (secondary) and `Restore to before this turn` (ghost, with a title that says later turns' edits go too). The diff header has `Revert file`. In `This turn` scope, each hunk header row has a small outlined `Revert hunk` button. `Session so far` hides the hunk and file buttons, because its hunks span turns.
- **Preview, then confirm.** Every action first asks the server for a preview. A bar under the header (`surface-elevated`, `border-default`, `radius-md`) states what will happen ("Revert 1 hunk in base.txt?") and lists each file with its outcome word (revert, merge with later edits, delete, already reverted). `Revert` is the panel's one primary button; `Cancel` is ghost.
- **Conflicts.** When later edits overlap, the bar says so in `warning` and each conflicting file has a "Show the overlap" disclosure with the merge markers in a `surface-inset` block. The only way forward is the danger button `Overwrite anyway`.
- **Undo.** After an apply, the bar turns into a status line with a `success`-tinted border ("Reverted 1 file.") and a secondary `Undo` button. Undo can conflict too, and then offers `Undo anyway`. Only the last revert has an Undo.
- **Marks.** A turn's diff never changes after a revert, so reverted hunks and files carry a small caps `reverted` badge (`surface-active`, 10px mono), read from the session's revert list.
- **Review notes (P1 PR7).** In `This turn` scope, each hunk header also has `Comment`, and the diff header has `Comment on file`. Either opens a small form above the diff (`surface-elevated`, `border-default`) with a textarea and `Add note`. Notes wait above the composer as chips: mono `text-xs`, a `primary` tint for comments and a neutral `surface-elevated` chip for reverts (each applied revert adds one per hunk or file; undoing it takes them back), each with a × to drop it. The panel says how many notes will go with the next message, in `primary-text`. Sending a message (not a slash command) attaches them; the server appends one `<review-notes>` block with each note's code, and the thread folds it under the message as a mono `Review notes (n)` disclosure.
- **Waiting.** Revert buttons are disabled while a turn streams. A server that is still running a turn answers "A turn is running. Try again when it finishes."

### Session board (home, #971)

`SessionBoard.svelte` on `/console`. One request, `GET /v1/chat/board`, returns every visible main session with its server status, pending approvals, last turn time, working folder, repository top level, branch, the latest turn that changed files (from its checkpoint), and this month's cost; the board refreshes every 15 seconds and whenever the activity store sees a change.

- **Header**: title and subtitle on the left; on the right a ghost **Notify me** toggle (hidden without the Notification API, replaced by a dim note when the browser blocks it) and the screen's one `button-primary`, **New chat**.
- **Controls**: filter chips (All, Needs input, Running, Done · unread, Idle), each with a mono count; the active chip takes the accent border and `primary-muted` fill. A search field (title, repository, branch, folder) and a Sort select (Recent, Status, Title, Cost). Filter and sort persist per browser.
- **Groups**: one section per repository, headed by the folder name in mono `text-sm` and a session count; groups with sessions waiting for input come first, then the most recently active; "No working folder" comes last.
- **Cards**: a `surface` card per session in an auto-fill grid (min 260px): title and status badge (`warning` needs input, `accent` running, `info` done · unread, `default` idle); branch in mono; then mono `text-xs` facts: approvals waiting and unattended approvals waiting in the ops queue (both in `warning`; the second has a title saying where to answer), the latest change `n files +a −d` (`success`/`error`), running time or time since the last turn, and this month's cost. A card waiting for input takes a `warning` border. Pinned sessions lead their group. Clicking a card opens its chat.
- **Done · unread** is per browser: the console remembers in localStorage when each session was last on screen (and, for sessions never opened here, when it started keeping track). A finished turn after that reads as unread.
- **Live state elsewhere**: the chat sidebar shows the same `running` / `needs input` states as tiny mono badges on each row, from the activity store (`lib/stores/sessionActivity.svelte.ts`), which polls `GET /v1/chat/activity` every 4 seconds and at once on an `approval` event. With notifications on, it sends a browser notification when a session starts waiting for input or finishes, unless that session is on screen; clicking it opens the chat.

### Easy mode (`docs/decisions/vibe-coder-identity.md` §4–§5, phase 2)

For someone who cannot read code. Routes `/console/easy` (home), `/console/easy/projects` (board), `/console/easy/archive`, `/console/easy/settings` and `/console/easy/<project>` (the workspace); components in `src/components/easy/`, the whole view decided by the pure `easyView` in `lib/easy.ts`, strings in `src/i18n/sections/easy.ts`. The workbench navigation is hidden (`focusChromeHidden`); the vibe shell's **Expert mode** link (and the workspace's own) is the way out, and the way back is the **Vibe code mode** item (바이브코드 모드) first in the sidebar's Work group, as Focus is reached from the same group. It is where `/console` lands for a new install (phase 4-4, `console_default_mode: easy`): the landing follows the mode, and the expert mode link reaches the board without leaving it again. A workspace that set no mode opens on the board as before.

- **Vibe mode is frozen** (focus-first phase 2, `docs/decisions/focus-first-autonomy.md` §2): `console_expert_mode` off now means focus mode only (see Focus → *Focus mode only*). Vibe mode still opens at its own address and keeps every rule below, but nothing links to it and an alert's link opens its pipeline, not its project. Until 2026-12 the same setting off meant vibe mode only: every workbench and focus address opened `/console/easy`. Vibe-mode screens still read `consoleMode.expert` to leave out the **expert mode** link, **Set it up by hand**, and the stuck and preview-failed sentences that point to expert mode (`stuckAlone`, `failedAlone`).
- **Settings** (`/console/easy/settings`, `EasySettings.svelte`, `e2e/easy-settings.spec.ts`): the vibe shell's **Settings** link (right of the AI dot) opens the one settings screen vibe mode has, three bordered blocks in a 760px column. **Your phone**: phone access in plain words from `GET /v1/admin/remote-access/status` (`lib/easySettings.ts` `phoneAccess` — no Tailscale, not signed in, port taken, off, on — and `phoneAccessBlocker` for the checks that refuse a turn-on; the password/auth checks point to expert mode), **Turn on phone access** (the same enable route as `RemoteAccessCard`, port 443), then `PhonesCard` with `vibe` (vibe-mode words over `$t.phones`, no folders and no answer-share line). **The AI**: the engine's name and a radio list of the config's tiers in plain words (Most careful / Balanced / Fastest + the model), saved through `PATCH /v1/admin/config/values` (`thinkingUpdate`: `llm_default_tier`, or the chat role's tier when one is set). **Expert mode**: turns `console_expert_mode` on or off. A saved change that the server lists in `pending_restart_keys` shows one warning bar with **Restart TARS** (asks once more, never restarts by itself), then waits for a new `runtime_started_at` and reloads. Every route is admin-only: a 401/403 shows a single sentence instead of the blocks. The header's auth chip is not drawn in vibe mode when it would hold nothing (auth off: no role shown, no Sign out) — it was an empty box.

- **Words**: no easy-mode string may contain a word in `EASY_HIDDEN_WORDS` (git, commit, branch, worktree, pull request, PR, merge, tier, permission mode, verify, triage, gate, pipeline, and their Korean forms). `tests/easy.test.ts` checks every string in the section; `e2e/easy.spec.ts` checks the rendered `easy-root` on every screen of a real run. Content the team writes (the plan's goal and task titles, a check's screen/expected/seen) is shown as written — the webapp template asks for plain words.
- **First run frame** (`docs/plans/vibe-mode-redesign` unit 5, screens/D-Start, `EasyStartFrame.svelte`): setting TARS up and the Start screen share one frame (`surface-base`, `border-subtle`, `radius-lg`): a 320px left column (`surface`, `border-subtle` right) with the TARS mark (a `primary` ring), the `font-display` `text-2xl` title *Three things and you can start making*, a dim line, and the three steps — **Install the AI program**, **Sign in to the AI**, **Install the making tools** — each a row with a 24px circle (✓ on solid `primary` when done, a mono number in a 2px `primary` ring on a `surface-elevated` row with a `primary` border when it is the one to do now, a `border-strong` ring when still to come) and a `text-xs` word (*Done*, *Now*, *Next*). Which step is which is the pure `startSteps(readiness)`. The right side holds the one thing to do now. Under 820px the columns stack.
- **First run** (phase 4-2, `EasySetup.svelte`): on a server with no AI set up, easy mode shows the frame with every step still to come and, on the right, **Getting TARS ready** (`text-2xl`), one dim line with a pulsing `primary` dot (static under reduced motion) and a dim line on what follows. The setup-only banner is hidden here, and the vibe shell is not drawn yet. The screen sets Claude Code up and reloads once the server is back. If setup fails or the restart takes longer than 90 seconds, an `error` line appears with **Try again** (`button-primary`) and, in expert mode only, a ghost **Set it up by hand**.
- **Start screen** (phase 4, `EasyStart.svelte`, redrawn in unit 5): replaces the make box while `GET /v1/easy/readiness` says this computer is not ready, inside the vibe shell (the design draws it without the shell; the shell's AI dot already says *AI needs setting up*, and **My projects** stays reachable). In the frame's right side: a `primary-text` label-caps line *One thing to do now · 2 / 3*, the step's `text-2xl` title, a dim line, then — for installing or signing in to Claude Code — the paid-plan notice (`warning-muted` fill, `warning` border, `radius-md`: *You need a paid Claude plan (Pro or Max)* and a `warning` link to the plans), then the numbered steps in a `surface` card (`border-default`, `radius-md`, 26px `surface-active` number circles). Installing shows its Terminal line inside its step (mono on `surface-inset`, a secondary **Copy**). Signing in to Claude Code has a 44px `button-primary` inside step 1, **Open the sign-in window**, only when the readiness answer says `sign_in_window` (macOS, someone at this computer) and the console is not in a frame: it opens Claude Code's own sign-in in Terminal. Under the card a dim `text-sm` line says the person signs in to Claude directly and TARS only opens the window. After a press a `primary-text` line says a window opened and the screen moves on by itself, and the button is off until another may open, then reads **Open it again**; a failure is one `error` line that unfolds **If the window does not open** — the written steps and the line to copy, folded there otherwise. The words never offer a TARS login. Without the button the written steps say to type `claude` in Terminal, and the line to copy sits in the folded **If it does not work**. Node.js has one 44px `button-primary` to nodejs.org; choosing an AI one to the settings. The footer: a 7px `primary` dot, *TARS is checking by itself every few seconds* and a secondary **Check now**. In expert mode the left column ends in *Set it up myself (expert)*. The screen reads the answer every 5 seconds and when the tab comes back, and the make box appears as soon as it is ready; the project list stays below.
- **Vibe shell** (`docs/plans/vibe-mode-redesign` unit 2, `EasyShell.svelte`): every easy route but first-run setup sits under one bar, edge to edge below the console header (it cancels `.shell-content`'s padding), `surface` with a `border-subtle` bottom. Left, the navigation (`aria-label` *Vibe mode*): **New** (home) and **My projects** (board), the current one `surface-hover` with `aria-current="page"`; **My projects** carries a mono `warning-muted` count of projects waiting on the person (the server's `your_turn` count) and nothing when there are none. Right, a 7px dot and **AI connected** (`primary`), **AI needs setting up** (`warning`) or **Checking the AI…** (`text-ghost`), from `GET /v1/easy/readiness` (on home the home screen's own reading, shared through `lib/stores/easyReadiness.svelte.ts`, so readiness is read once per screen); then **Expert mode** only when `console.expert_mode` is on. Both are read every 15 s, when the tab comes back, and after the board changes a project. Under 640px the AI word folds away and only the dot stays.
- **Home** (`/console/easy`, `EasyHome.svelte`, screens/D-Home): a 960px column. The `font-display` `text-2xl` question; the idea box (`surface`, a `primary` border with a 4px `primary` 8% ring, `radius-lg`): a dim line that is the textarea's label, a borderless `text-lg` textarea, then above a `border-subtle` rule the fixed scope line (*web pages and web apps · usually 10 to 20 minutes* — fixed words, not an estimate) and the screen's one `button-primary`, **Hand it to the team** (44px tall). Under it the team strip: four bot chips (`surface`, `border-default`, a 20px `surface-active` square with the name's first letter, the name, the part in dim `text-xs`) joined by `text-ghost` ›. Then **Start from one of these**: four example tiles (`surface`, `radius-lg`, idea and a dim tag) that fill the box and focus it. Then **Recent projects** with **See all (n) →** on the right: three cards (`homeRecent` — one waiting on the person first, then the newest), each with the name, a pill (`warning-muted` your turn, `primary-muted` being made, `error-muted` a problem, `surface-hover` otherwise) and the card's line; a waiting card takes a `warning` border. Kicker headings are `text-xs` semibold with 0.08em tracking. The Start screen still takes the idea box's place while the computer is not ready.
- **Board** (`/console/easy/projects`, `EasyBoard.svelte`, screens/D-Projects): a toolbar (`text-xl` **My projects**, the mono total, a 240px search box, and **Archive n** on the right as a bordered link), then four equal columns (`surface`, `border-subtle`, `radius-lg`): **Your turn** (a `warning` dot; the whole column takes a `warning` border while it holds anything), **The team is making** (`primary` dot), **Stopped** (a hollow ring), **Finished** (a light square). Each head has the mono count from the server's counts. The column a project sits in is the server's board state (`lib/easyBoard.ts` `COLUMN_STATES`: *starting* joins the team's column, *paused*, *stuck* and *failed* share **Stopped**) — the console never works a state out. Each column reads its states five cards at a time (`?state=&limit=5`, merged newest first by `columnNeeds`/`columnView`) and ends in a dashed **Show more**; an empty column shows a dashed box with its own sentence. Search reads the whole side once and filters by name. The board reads again every 15 s, so cards move by themselves (the footer line says so). Under 1100px the columns wrap; under 640px they stack.
- **Project card** (`EasyProjectCard.svelte`): `surface-elevated`, `border-default`, `radius-md`; the name (semibold, one line) is a link that covers the card; under it one `text-xs` line from `cardLine` — `warning` for the person's turn (*Please check the blueprint*, *The leader has a question*), `primary-text` while the team works, `error` for *The team got stuck*, *Could not start* and a failed save, dim otherwise (a pause with its time, *You stopped the team*, *Finished · yesterday*). On the board a ⋯ button (top right, `aria-haspopup="menu"`) opens the menu (`surface-elevated`, `border-strong`, `radius-lg`, a deep shadow): **Open**, **Rename**, a rule, **Archive** (or **Bring back** in the archive), **Delete…** in `error`. Archive and Delete are disabled with a hint while the team is at work (`manageable`); the server still decides, and a 409 *busy* shows its plain sentence in an `error-muted` banner above the columns. **Rename** turns the card into an input with **Save** and **Cancel** (Enter and Escape); an empty name is refused in words. **Delete…** opens a confirm dialog (`alertdialog`, `surface-elevated`, a dimmed backdrop) that names the project, says the folder moves into `.deleted` beside the projects, and offers **Keep it** and a solid `error` **Delete**, focused.
- **Archive** (`/console/easy/archive`): **← My projects**, **Archive** and its count, the same search, then the archived cards in a wrapping grid, 20 at a time, each with **Bring back** in its menu. Left out of v1 on purpose: the design's list view toggle and its *move projects not opened for 30 days* suggestion (the server records no "last opened").
- **Workspace** (`/console/easy/<project>`, `EasyProject.svelte`, `docs/plans/vibe-mode-redesign` unit 4, screens/D-Plan, D-Make, D-Check): it fills the shell's body. A header bar (`surface`, `border-subtle` bottom): the project's name (`font-display` `text-lg`, one line, ellipsis at 320px), the three steps centred (`EasySteps.svelte`: **Plan**, **Make**, **Check**, numbered 20px circles joined by 28px rules — `primary` 2px ring and semibold text for the step it is in, a ✓ on a `primary` 12% fill for a done one, `border-strong` for one to come), then the status pill (`warning-muted` while it waits on the person or needs a look, `primary-muted` while the team works, `error-muted` when it could not start, `success-muted` when finished). Below, a 360px team column (`surface`, `border-subtle` right) beside the step's own content (max 980px), whose bar (`surface`, `border-subtle` top) sticks to the bottom and holds one dim sentence and at most one `button-primary`; the bar's right padding keeps that button clear of CASE's when expert mode shows CASE. Under 900px the column stacks above the content and the steps wrap under the name, with only the current step named under 640px.
  - **Team column** (`EasyTeam.svelte`): the four bots in a row, each a 32px tile with its initial (✓ once done) over its name and a `text-xs` word — `primary` border and 12% fill, pulsing unless reduced motion is on, while working; `warning` while it needs the person. Then the team's log: the person's idea (or change) in a right-aligned `surface-active` bubble, and fixed sentences per bot (the bot's name in `primary-text` `text-xs` semibold over the sentence). The log is built by `easyView` from what the server keeps — question cards, stages, the checks' results — never from the model's own words or the session transcript, which carries the machinery's words. The leader's questions sit in the log under *Before I draw the blueprint…*: one bordered box each (`surface-base`, `border-default`, `radius-md`), the question dim, then its choices as small bordered buttons plus the server's **You decide** (`EASY_YOU_DECIDE`); the chosen one fills solid `primary` and the box locks. On the blueprint the column ends in **Tell the team** (an input and a secondary **Send**), which sends the plan's request for changes; an empty one is refused in words.
  - **Plan**: while the leader asks or draws, a dashed placeholder titled **Blueprint**. The blueprint (`EasyBlueprint.svelte`): **Blueprint** (`text-xl`) and a dim line, the plan's goal in semibold, the screens as sketches in a grid (`EasySketch.svelte`: a `surface-inset` frame drawing each part of the fixed vocabulary as a simple shape with its words — a title in semibold, a field as a bordered box, a button as a `primary` 55% chip, a list as three bars, a picture as a dashed box, a link underlined in `primary-text` — over the screen's name and line), then **How we will check it** (numbered, mono numbers) beside **What is kept**, **Not this time** and **What the team will do** (`surface` boxes, `border-default`, `radius-md`). The bar: *Usually 10 to 20 minutes…* and **Make it like this**.
  - **Make** (`EasyMaking.svelte`): a card for the bot at work (`primary` 45% border, `radius-lg`, its 44px pulsing tile, *The maker is making it* in `text-lg` and that there is nothing to do), **Who does what** (four tiles — plan, make, find problems, try it out — each with its bot and *Done*, *Now* in `primary-text` with a `primary` border, or *Next*), the blueprint's sketches small, and **What counts as done** with each check not tried yet.
  - **Check** (`EasyChecks.svelte`): **Check results**, a dim line, and on the right the mono count passed *of n passed*; one row per check (`surface`, `border-subtle`, `radius-md`) with a 22px mark (✓ on `primary` 15%, ✕ on `warning-muted`, an empty ring when not tried yet), its label and the server's word (*Passed* in `primary-text`, *Not as expected* in `warning`, *Not tried yet* dim). A failed row gets a `warning` left rule and, when the check printed its report, the screen's name and an **Expected / Seen** list on `surface-inset` in the check's own words; otherwise *It took too long to finish* or *It did not pass*. Under the rows, *The maker is fixing it…* while the team works. The console never decides a check: every state is the server's `check_results`. The step is **Check** while the reviewer works, the checks run or a check has a result.
  - **Left out of v1**: the per-project time estimate (the fixed sentence stands), per-feature progress, a live preview while the team builds, screenshots per check, timestamps in the log, the note for later during work and the saved notes offered on the result (they need a server field on the project), and **Stop** — stopping ends goal mode, and resuming does not bring it back for an easy project, so the team would then wait at every step with no button.
  - **States** (unit 5, screens/D-States, `EasyState.svelte`): when the team is not at work, the right side is one card (`surface`, `border-default`, `radius-md`, max 640px) with a `text-xl` title and one dim sentence, and the one thing to press sits in the bar. *Getting your project ready*: a spinning `primary` ring and the three steps of setting up as plain rows with empty rings — the server records no progress inside them, so none is marked. *The project could not be set up* (`error` border): the failure code's sentence (`node_missing`, `scaffold_failed`, `git_failed`, `pipeline_failed`, `interrupted`); the bar's **Try again** starts the same idea as a new project and drops the failed record (`recreateEasyProject`). *The team is taking a short break* (`warning` border): the sentence, then a `surface-base` box with *It can work again at* over the time in mono `text-2xl` (or *It can usually work again within a few hours* when the provider gave none) and *Stopped at: Make · Maker*; the bar says pressing too early shows this again and holds **Continue**. *The team got stuck here* (`error` border): the failed check in a `surface-base` box — ✕ in `error`, its label, **Expected / Seen** side by side on `surface`, *2 of 3 checks passed* — then an optional textarea to explain again and the bar's **Try again** (`easyStuck`, `easyRetryAction`: a retry, or the person's words as the blocked step's instruction; the server then puts goal mode back on with a new budget). A stuck project with no blocked step to try again shows no button. While goal mode is still on and retries by itself, a blocked step reads as the team at work, not stuck.
  - **Result** (unit 5, screens/D-Result): see *Result*, *Change it like this* and *Versions* below.
- **Paused on the usage limit** (phase 4-3, drawn in unit 5 as above): when the AI's usage limit refused a turn, the pill reads **Paused** (`warning-muted`) instead of **Needs a look**. The time is the provider's own words ("2:40pm (Asia/Seoul)"), a time it gave shown as a local clock time (with the day when not today, `easyLimitResets`), or the "usually within a few hours" line. The error itself is never shown. **Continue** sends the refused turn again and the team goes on by itself. There is no "continue by itself at that time" checkbox (cut from v1).
- **Reading**: the project, then its focus pipeline, every 2 seconds while the view is still changing on its own (`easyLive`) and every 5 seconds while it waits (its questions, its blueprint, stuck, paused, finished), because the answer may come from the phone or another window. A read that started before the one on screen is dropped. After the plan is approved the server runs on goal mode's policy, so the screen never asks again.
- **Result** (unit 5, `EasyPreview.svelte`, screens/D-Result): on a finished project the step header shows Plan, Make and Check done and the pill *Finished*. The right side starts with **Your app** (`text-xl`), a mono version pill (`border-strong`, *Version 3* — the number of the version the folder holds, `currentVersion`), and on the right a two-way **Computer / Phone** switch (bordered, the chosen one `surface-active`), ghost **Reload** and **Open in a new window**. The app runs in an iframe (`border-subtle`, `radius-lg`, white because the app paints its own page): full column width and 560px tall, or 390 × 720 centred as on a phone. The screen starts the preview when it appears and reads it every second while it starts and every 30 seconds while it shows (`previewPollMs`). A preview that failed says so in `error` colour with **Try again**; one the server closed after ten idle minutes offers **Open my app**. A console reached from another computer says the app runs on the computer TARS is on instead of showing a frame (`previewReachable`). The bar holds one sentence and no button: *Your app runs on this computer. Going back never removes a version. What people entered into your app does not go back.* (or *Finished. Saving this version…* / the not-saved sentence). Vibe mode has no publishing. On the phone the bar is **Change it like this** at full width over its hint, or just the saving or not-saved sentence.
- **Change it like this** (phase 3-2, moved in unit 5): once the version is saved (`easyCanChange`), the team column ends in a sticky box (`border-subtle` top): the label **Change it like this** (semibold `text-sm`), a textarea on `surface-inset`, then a dim `text-xs` *You can keep using this version while it changes* and a secondary **Change**. Sending it starts the next run in the same project — a plan to approve, then goal mode, as before — and the workspace goes back to following the team; while that run works the content shows **What you asked to change** with the person's words on a `primary`-tinted left rule.
- **Versions** (phase 3-3, `EasyVersions.svelte`, redrawn in unit 5): under the app, the newest three versions in a three-column strip (one column under 900px): each a `surface` box (`border-default`, `radius-md`) with **Version n** (numbered from the oldest saved one, `versionRows`; the start is *The empty starting project*) and, on the current one, a **Now** pill (`primary-muted`, `primary-text`, the box's border `primary`), over a dim line with the version's own words and how long ago. Every other version has a secondary **Go back**; more than three adds an underlined **All versions (n)** that shows the rest. **Go back** asks first in an `alertdialog` (`surface-elevated`, `border-strong`, a dimmed backdrop): *Go back to Version 1?*, that its files come back as a new version and nothing is removed, that what people entered stays, a ghost **Keep this one** and a focused `button-primary` **Go back**. A refusal is told in an `error` line (`restoreErrorKey`: the team at work — 409 `busy` — or the version gone). Going back remounts the preview so the app starts again on the old files.

### Focus mode (#1068, `docs/decisions/focus-mode.md`)

A second console mode next to the workbench (Advanced): one development pipeline per chat session, shown as where we are, what the AI did, and what the developer must decide. Routes `/console/focus` (home) and `/console/focus/<session>`; components in `src/components/focus/`, pure helpers in `lib/focus.ts` (PR stages in `lib/focusPR.ts`), screen state in `lib/stores/focusStore.svelte.ts`, strings in `src/i18n/sections/focus.ts`.

- **Default mode**: `console_default_mode` (`focus` | `advanced`, empty = advanced). With `focus`, the *landing* on `/console` goes to the focus home; the board stays in the nav. Finishing the onboarding wizard (not re-entry) writes `focus`. In the English UI the workbench's distraction-free toggle is "zen mode" so the two never share a name.
- **Focus mode only** (focus-first phase 2, `docs/decisions/focus-first-autonomy.md` §2): with `console_expert_mode` (**Show all screens**) off — the default, also when absent — the console is focus mode alone. `/console` and every workbench or system address open `/console/focus` (`focusOnlyRedirect`, also on back/forward); the wizard and vibe mode's own addresses stay; a chat address naming a session opens its pipeline, or the board (`lib/focusChatLink.ts`). The sidebar is hidden on every route, the command palette, shortcut help and keyboard shortcuts are off, CASE does not show (`shouldShowCompanion`'s `focusOnly`), and the header keeps the title, the language toggle and **Sign out** (`Header.svelte` `focusOnly`). Focus screens leave out *Open the board*, **View in Advanced** and the templates screen's *Find on the hub*. A server that needs setup shows the first run on the board (see **Focus first run** below). The setup-only banner is hidden on focus routes. `e2e/focus-only.spec.ts` covers it off; the e2e server runs with it on.
- **Focus first run** (`FocusSetup.svelte`, `lib/focusSetup.ts`; 880px column like the home): a row of four steps on top — *Choose an AI · Install <engine> · Sign in · GitHub (optional)* — each a 3px top rule (`border-strong`; `primary` when done or current), a mono number (a `✓` when done) and `body-sm` text; the current one is `text-primary` semibold. Two per row under 640px. Below it one panel (max 720px) for the current step only, `text-2xl` title and dim lines: **Choose** — two cards side by side (the recommended one has a `primary` border and `surface-elevated`): Claude Code with `button-primary` **Use Claude Code**, and *Another AI* with `button-secondary` **Choose another AI** (the wizard); while it works, one pulsing `primary` dot line; a failure is one `error` line and the button reads **Try again**. **Install** — the one-line command for the server's operating system (readiness `os`) in a `surface-inset` box with **Copy**; every command box starts with a small bordered `text-xs` label naming its shell (**PowerShell** on a Windows server, **Terminal** elsewhere), and on Windows a dim line says where PowerShell is, a dim line on the paid plan, and a waiting line with the dot. **Sign in** — `button-primary` **Open the sign-in window** where the server offers it (else the command box), a bordered note that TARS stays out of the sign-in, and the waiting line. **GitHub** — a fact row with a `warning` ring (not installed / not signed in), the command box(es), `button-primary` **Check again** and `button-secondary` **Later**. Restarting and "could not start the AI" are a title plus one line (the latter with **Open the setup wizard**). The screen never offers a way round a step and never names a step done that the server has not confirmed. An empty board with no chats then shows the **first-run card** in place of the empty line: `text-2xl` *Ready. What first?*, two cards (*Hand over a task* with `button-primary`, *Ask first* with `button-secondary`), and `body-sm` lines with text links for GitHub (only when it was put off) and pairing a phone.
- **The focus board** (focus-first phase 2, W1, `FocusHome.svelte`, `lib/focusBoard.ts`): the home lists every task in groups, in this order — **Waiting on you** (a critical stop, a tool call to answer, or a gate or card while goal mode is off), **Running** (a turn on the task or its Q&A session, from `/v1/chat/activity`), **Waiting on GitHub** (`pr`/`pr_review`/`merge` with no open gate; a dim hint says TARS reads it every minute), **In progress**, **Stopped**, **Finished today**, and **Finished earlier**, folded behind a ghost button. Each group is a `text-sm` `text-secondary` heading with a `text-tertiary` mono count, then the usual task rows (`warning` border on waiting rows). A row adds `PR #n` and the check counts (`✓ ✗ …`, the failed count in `error`) in mono `text-xs`, the tool calls to answer in `warning`, and "turn running" when a turn runs outside the Running group. The subtitle becomes the summary line (*N running · N waiting on you · N finished today*). Critical stops keep their answer-in-place cards above the groups (`focus-waiting`). The header adds a ghost **Settings** button. With focus mode only, a workspace that has vibe mode projects shows one dismissable notice row (surface, subtle border) that says where they went; dismissing it is kept in `localStorage`. The console decides no group itself.
- **The task queue on the board** (focus-first phase 6, W1 ④, `FocusQueue.svelte`, `lib/focusQueue.ts`): while the queue has work the summary line ends with ` · Running n/max` (mono). A **Queue** section sits before **Finished today** (or last when nothing finished): the same `text-sm` heading and mono count, a `text-xs` `text-tertiary` hint, `warning` when nothing starts because of a usage limit. Its rows are surface cards with a **dashed** subtle border (not yet a task) — mono position, title, folder name in mono `text-xs`, then ghost `btn-sm` ↑ ↓ **Start now** **Remove**; a task that could not start has an `error` border and its reason in `error`, with **Try again**. A task row the queue started that waits for a slot carries a default badge *waiting for a slot*. New task shows one status line about the slots above its buttons, and the primary button reads **Add to queue** when every slot is busy. The console decides nothing: the server's queue answer is shown as it is.
- **Focus chats** (`docs/plans/focus-chat` W1–W3, `FocusChat.svelte`, `FocusNewChat.svelte`, `lib/focusChat.ts`, strings in `focusChat`): a board item with no stages — one plain chat session. On the board the chats are a group of their own after the task groups and before *earlier* (`focus-group-chats`; never counted in a task group or the running slots), drawn only when a chat exists: each row is the task row's recipe with an 8px `primary` dot in front when a reply came after the last look, the title, the last message on one `text-xs` secondary line, and `default` badges for the folder (mono), *Read only* / *Asks before edits*, the engine (an `accent` mono tier, only when it is not the chat tier) and the task count; archived chats fold under a ghost *Show N earlier chats*. The header gains a `secondary` **New chat** beside **New task** (shortcut `C`): the sheet is message first — a plain question needs nothing else: the message box (focused; Enter sends, Shift+Enter is a new line) and **Send** (`button-primary`; off with one `error` line when readiness says the model is missing). Between them one secondary `text-sm` line (`▸ No folder · standard (default) · Read only`) folds the rest open, indented behind a `border-subtle` rule: recent folders, the checked folder field with Browse… (empty is fine; a typed path must check out before Send), an **Engine** select (the chat tier first, marked *(default)*) and *Files may be changed* (off = plan, on = Ask; auto is never offered; disabled without a folder). A chat with no folder shows no folder badge and its permission select keeps *Asks before edits* disabled. The chat screen (`/console/focus/chat/<id>`, 880px) has a head line — ghost *← Board*, the title as a text button that turns into an input to rename — then a facts line: folder and tier badges, a small permission select (*Read only*, *Asks before edits*, a disabled *Automatic* whose hint says to make a task), a ghost *Archive*/*Restore* and a secondary **Make a task** (it reads *Writing the task…* while the draft turn runs). The feed is the side session panel's: user bubbles `surface-active` on the right, replies `surface-inset` with Markdown, tool calls as one mono `text-xs` tertiary line with paths relative to the chat's folder, permission cards as in chat but without *Always allow* and without a plan card's mode buttons (*Allow … for this chat*). The composer stays open while a turn runs: what is sent then waits (one secondary line counts it) and goes after the reply; a ghost **Stop** cancels; a 409 says in one line that a reply is already being written. **Make a task** (W4, W6): one draft turn in the chat shows as a single *Make a task* bubble and its reply as *Task drafted: <goal>* (never the raw block); the New task card then opens above the feed (scrolls within 70vh) filled in — the chat's folder, the goal, a folding **Background from the chat** textarea (2,000 characters, sent once with the first turn) and a `default` badge *From the chat: <title>*; when the chat had no usable draft one secondary line says the last message was put in. The person starts it, and the task's screen opens. The chat then lists its tasks under *Tasks from this chat*: one line each — the title, the stage badge while it runs, a status badge (`success` *Merged #N*/*Done*, `warning` *Waiting on you*/*Stuck*, else `default`) and a ghost *Open task*. A task made from a chat shows an `accent` *Started from a chat ↗* badge under its title that opens the chat, or a dimmed `default` *Chat deleted* without a link.
- **Focus settings** (`/console/focus/settings`): vibe mode's settings screen (`EasySettings.svelte`) with `focus` — focus mode's title and subtitle, a `← Back to the board` link above the title, the full phone card (with the folders a phone may start a task in), the team's tier, and **Show all screens** in place of expert mode. The restart bar and admin-only rules are the same.
- **Home**: header with the screen's one `button-primary`, **New task** (folder — recent folders, a typed/pasted path, or **Browse…** opening the shared folder picker dialog (see above) at the checked folder or home, also on every extra-folder row; the same rules as New chat in a folder — a one-line goal, and *Isolate in a worktree* in a git repository). The form's first view is only what a first task needs: recent folders, the folder field with **Browse…**, the goal and **Start task**. Everything else — more folders, the template, *Isolate in a worktree*, **How much it decides by itself** and every opt-in below — folds under one `options-toggle` line (the New chat recipe: secondary `text-sm`, `▸`/`▾`, a real button with `aria-expanded`) reading *More options* and then, in `text-tertiary`, what Start does with them now (`Development · Run to the end`, plus `· 2 changed` once options differ). Opened, the options sit indented behind a `border-subtle` rule. The section opens by itself when an option holds another value than its default or something inside it keeps Start disabled (an extra folder that does not check out, a tier missing, images a bot team cannot take), and the person's own open/closed choice is remembered per browser (`localStorage` `tars.focus.newTask.options`, `lib/focusNewTaskOptions.ts`). Folding changes nothing that is sent. One `surface` row per pipeline: title and goal, then a `default` badge for the current stage, `success` *finished*, `warning` *waiting for you* while a gate is open, and a mono `warning` count of cards needing input. A row waiting for input takes a `warning` border.
- **Chrome**: focus routes hide the app sidebar; the top header stays, and the companion (CASE) shows here too (tars#1247) — only its own settings/onboarding/login/zen rule hides it. Each focus screen leads back out: the home has *Open the board*, the pipeline screen *All tasks*, **View in Advanced** and *Open the board*. Every focus screen's max-880px column reserves only as much of CASE's own corner as the column's own centering would otherwise land under (`App.svelte`'s `.focus-companion-space`): `padding-right: max(0, 880px + 2×share − 100vw)`, where `share` is CASE's actual button-offset + bubble-width + gap (`app.css`'s `--case-button-width`/`--case-bubble-width` tokens, also what `CompanionPet.svelte` itself sizes off, so the two cannot drift apart). A window wide enough to center the column clear of the bubble on its own (≈1552px+) pays nothing; narrower ones pay a little (≈112px at 1440px — half that, 56px, of actual leftward shift). Below ≈1216px that same formula would squeeze the column under 880px, so there the reservation drops to just the button's own footprint and an open bubble free-floats over content instead, same as every non-focus route — a row whose own button sits at the column's right edge (the stage instruction's **Send**, the Q&A drawer's **Ask**) can be covered there; a left-aligned row (a gate's Approve/Request changes/Stop, a finding's Fix/Dismiss, Add finding, New task's Start) never reaches that edge and stays clear at any width. Closing the bubble clears whatever it covers either way — the reservation itself never changes while the bubble opens/closes, so a self-opened bubble cannot move a button out from under a click already in flight. The pipeline screen's own session, plus its hidden Q&A session (below), counts as "already on screen" for CASE the same way the chat route's active session always has.
- **Screen**, top to bottom, max-readable width (880px, `min-width: 0` so wide content never widens the page): header (← All tasks, title, mono cwd and — for an isolated pipeline — an `accent` `⑂ branch` chip for the session worktree, secondary **View in Advanced**, *Open the board*, ⋯ menu with *Stop pipeline* behind a confirm; a stopped pipeline shows the plain *The pipeline is stopped.* banner with a secondary small **Resume** at its end, disabled while a turn runs on the session, which reopens the gate it stopped at or continues the stage), the stepper with a ghost *Mark stage done* when the current stage has no open gate (never for plan), one progress line while a turn runs, the card deck, and the stage instruction input (disabled while a turn runs on the session, wherever it was started). Hidden here: dock, tool cards, sidebar, tier/cost/permission details.
- **Critical stop** (focus-first 1a, `FocusCritical.svelte`): a task that goal mode holds for its developer shows one card — `surface`, `md` radius, `border-default` with a 3px `warning` left rule — with a `badge-warning` *Critical stop*, the server's first line (what stopped, semibold `text-base`), its second (why, `text-sm` secondary) and one small button per answer in the server's order: the first is `button-primary`, **Stop** is ghost, the rest secondary. **Send instructions** swaps the buttons for a textarea on `surface-inset` with **Send** (disabled while empty) and **Cancel**. The lines are shown as written, never reworded. On the pipeline screen the card sits above the stepper, where the goal-mode banner sits; on the home it leads the list under a label-caps *Waiting on you N* (longest-waiting first) with a ghost **Open**, and the task's row carries a `badge-warning` *Critical stop* instead of the goal-mode badge. The phone app answers it the same way on its Tasks tab (the card above the groups, 48px rows below) and on a task's screen; only against a desk too old for the phone route do the buttons give way to one secondary sentence, *Answer this at the desk* (or, after a refused answer, the same advice as the card's error line). A task waiting out a usage limit shows a plain banner in the same place with the time it continues.
- **Dismissed by goal mode**: findings goal mode itself dismissed (a `low` one in a review's last fix round) are never only in the decided list. A section above *What TARS decided* lists each, with its severity, `file:line` and title and **Take back** when the server allows it. It uses a `--warning` border on `--warning-muted`. The finding's card has a `badge-warning` *Dismissed by goal mode* label, and G4's summary has a `--warning` line with the count.
- **Memory used** (focus-first §8 phase 4, `FocusMemoryUsed.svelte`, `lib/focusMemory.ts`, strings in `focus.memory`): when the pipeline recorded `memory_used` (the development memories its first turn was given), the plan stage — current, or opened from the stepper — shows one line between the stage bar and the deck: a borderless `text-xs` `text-secondary` button with a `text-tertiary` ▸/▾ caret, *Memory: N notes used* / *기억 N개 사용*. A click reads `GET /v1/focus/pipelines/{id}/memory` once and opens a `surface-inset` box (`radius-md`, `border-subtle`, `text-sm`) listing each memory: a mono `badge-default` kind, the text, and its facts in mono `text-xs` `text-tertiary` (*2 sessions · last 12-01*, or *3 repositories* for a developer memory). A memory no longer stored is not listed; when none is, one dim line says so. Nothing shows when `memory_used` is empty.
- **Who decided**: a decided card's line starts with who decided it — *TARS decided* (goal mode), *You decided*, *You decided on the phone* — then the decision, in the same muted `text-sm` as before; a card with no recorded source keeps *Decided: …*.
- **Stepper**: mono chips joined by 1px lines. Done ✓ in `primary`; current takes the accent border and `primary-muted` fill with a `↻N` badge from round 2; pending ○; skipped dashed and struck through; blocked in `warning`. Clicking a stage shows its card history, with *Back to the current stage*. The strip never wraps: when the stages do not fit (phone width) it scrolls sideways inside its own width (`min-width: 0`, never widening the page), the current stage is scrolled into view when the screen opens and when the stage changes (the strip only, never the page), and the side with hidden stages fades out over `space-6` (`mask-image`).
- **Nothing runs past a card**: at any width every part of a focus card stays inside it. A decision option is a sentence, so its button wraps (`white-space: normal`, never wider than the card, a long unbroken word broken anywhere), left-aligned with the number badge at the top left of the first line; the selected option keeps `button-primary`. A gate or finding button whose label is longer than the card's line wraps the same way; the free answer's input shrinks (`min-width: 0`) so **Send** stays on the card; the title stays one line with an ellipsis. `.btn` itself stays nowrap — only the card overrides it. The header's button group shrinks to the screen's width and wraps. `e2e/focus-card-wrap.spec.ts` checks it at 390px.
- **Deck**: exactly one card, `←`/`→` and `n / m` in mono. The order on screen holds while the same cards stay (`deckOrder`; a card marked seen does not move), so each arrow is one card; cards arriving or leaving re-sort it, and a newcomer takes the screen only when it outranks the card being read — a gate over a report, a new report over one already seen, anything over a handled card — never because change cards finished loading under it (`deckCursor`); a handled card hands over to the next one. While the current stage has no cards yet (its first turn runs), the deck keeps showing the last stage that has some. Order: gate, decision, finding, failure, notice, report, change; unseen before seen; gates, decisions and findings oldest first (the order asked), informational cards newest first (the latest report leads even once both are seen); decided last. Gates, decisions and findings are handled one by one (accent border while open); reports, changes, failures and notices offer *Acknowledge* and, together, *Acknowledge the remaining n* (failure/notice cards take a `warning` border). Keys: `1`–`9` choose a decision option, `?` asks about the card, `o` toggles **View raw** — the source turn read-only, drawn by `ChatMessageItem`; long lines wrap, code blocks and tables scroll inside the slice.
- **Cards** are `surface`, `lg` radius, `xl` padding, a `default` kind badge, the title (sentence case in Plex Sans, one line with an ellipsis — not the label-caps `.card-title`), the turn in mono and an `accent` *new* / `default` state badge. G1 (plan gate) lists tasks with their done criteria, the optional stages as toggle chips (unticked = dashed, struck through), the verification commands in an editable mono textarea, and Approve (`button-primary`) / Request changes (secondary, opens a note) / Stop (danger). A decision lists its options as numbered buttons plus a free answer. A change card is one turn's checkpoint diff ("Changes in turn N"): a mono summary (file count, +/−), the turn's files as a compact list (current file with an accent border), and one file's diff at a time in `DiffView` (max 420px tall) with ‹ › and `n / m`; it is acknowledged as a whole, so a busy build adds one card per turn, not one per file.
- **Progress line**: mono `text-sm`, a pulsing `primary` dot (static under reduced motion): stage verb · files changed · what runs now ("Implementing · 3 files changed · running tests"). From P2 the server drives the loop: between turns it runs the plan's verification commands on the same feed, so the line reads "Implementing · verifying make test (1/2)". Under it, while the server's turn runs, one `text-xs` tertiary line labelled *Sent by the pipeline* shows that turn's prompt (one line, ellipsis) — the console never sends it.
- **Build loop cards (P2)**: a *Verification failed* card shows `$ command → exit` in mono, the round in muted text, and the output excerpt in a mono `pre`; it is informational (the next turn fixes it). The **blocked gate** ("Build blocked") states the reason in one sentence (loop limit, same failure twice, or no progress), repeats the failing command and excerpt, and offers **Try once more** (`button-primary`), **Give an instruction** (secondary, opens a note sent with *Send instruction*) and **Stop** (danger). The stepper shows the stage `blocked` (`warning`) while it is open.
- **Interrupted and failed steps (P2 review)**: a server restart that cut a step off raises the same blocked gate titled *Pipeline interrupted*, and a server turn that failed (provider timeout) raises *Turn failed* with the error in a mono `pre`; both show the owed turn's prompt in muted text, and **Try once more** resumes exactly that step (the turn, or the verification) in the same round. Nothing resumes on its own.
- **Review loop cards (P3)**: a review turn's findings open the triage gate and arrive one card each, handled one at a time like decisions. A finding card shows a severity chip (`error` high, `warning` medium, `default` low, label localized), `file:line` in mono, the failure scenario, and — when the server found it — the diff since the stage started around that line in a mono `pre` (added lines `primary-text` on a faint `primary` tint, removed lines `error` on `error-muted`, hunk headers tertiary, the finding's own line marked by a 2px `warning` left rule and semibold). Actions: **Fix** (`button-primary`, small), **Dismiss** (secondary), and a ghost **Ask** with a `?` key hint that opens the card's Q&A drawer. While triage is open the deck bar shows a mono `warning` *k / n decided*; the last decision closes the gate — accepted findings go to one fix turn, and verification (verify and end-to-end commands) runs after it. A review that keeps needing fixes past its limit raises the blocked gate titled *Review blocked*, whose retry starts a new review round.
- **Your own finding (#1196, `FocusAddFinding.svelte`)**: between the deck and the stage input, only where a round takes it (`lib/focus.ts` `findingEntry`: a review stage with no gate or triage open, or pr_review with no gate open, on the current stage's deck) — a ghost small **+ Add a finding**. It opens a `surface` box (`md` radius, `border-subtle`) with the shared input visual: a one-line title (required, focused on open), a two-row scenario textarea, then one wrapping row of a mono file path, a narrow mono line number and a severity select (medium by default). Actions: **Add to fix** (`button-primary`, small; also Enter in a field) adds it already decided as fix, **Add, decide later** (secondary) adds an open card to decide like the agent's, Cancel (ghost) closes the box; one `text-xs` tertiary line says which round it joins. Adding closes and clears the box; a refusal (the stage moved on) shows the *changed elsewhere* banner. The card is an ordinary finding card with an `accent` *added by you* badge after the location, counts in triage progress, and gets the same diff excerpt when it names a file. It stays available while a turn runs — a card is not a turn.
- **Q&A drawer (P2)**: under the card, a ghost *Ask about this card* toggle (a mono count of questions when closed) opens a `surface-inset` box with `md` radius: the card's questions oldest first, each answer indented behind a 2px `primary`-tinted rule with a ghost **Promote to instruction** that puts *About "card": answer* into the stage input as an editable draft; then a question box with a secondary **Ask**. `?` opens the drawer and focuses the box (on this screen the global shortcut help yields `?`; it stays on every other route). Questions thread by card and survive reloads (the server keeps the card → turn map); answers come from a hidden plan-mode session and never change the pipeline. While one is being answered the row shows *Answering…* and a second question waits.
- **PR stages (P4)**: facts come from the server's read-only `gh pr view` probe (`lib/focusPR.ts`). **G3** (*Open the pull request*, `FocusPRGate.svelte`) shows the agent's draft as an editable title input and body textarea (`surface-inset`, accent border on focus, a `warning` hint when the title is empty) and **Open PR** (`button-primary`, disabled without a title) / Request changes / Stop; decided, it shows the text read-only. Approving has the agent push and open the PR; until the probe finds it, one mono line with the pulsing dot reads *Waiting for the pull request to appear* (likewise *for the fix to be pushed*, *for the merge*). The stepper's pr, pr_review and merge chips gain a mono `#N` link to the PR beside the chip and, inside the chip on pr_review/merge, **CI chips** (`FocusCIChips.svelte`): `✓n` on `primary` at 15%, `✕n` on `error-muted`, `…n` on `surface-elevated`, each titled with the full count. CI failures and review comments arrive as ordinary finding cards. **G4** (*Merge the pull request*, `FocusMergeSummary.svelte`) is a summary of facts — the `#N` link and title, the CI chips (or *No checks reported*), *Findings: n fixed, n dismissed, n open*, the merge state in mono — with **Merge** (`button-primary`) / Request changes / Stop. When the latest probe could not run gh, a `warning-muted` banner names gh's error and offers a secondary **Pass by hand** (the same manual pass as *Mark stage done*, refused while a turn runs); the next probe that runs takes the banner down (the stage's notice card stays in the deck). A finding from a commenter who is not the PR's author or a repository owner, member or collaborator carries a muted line saying the fix turn links to it but does not quote it. A finished pipeline with a merge stage says only what the server recorded, in the `done` banner: *Merged. The session worktree was removed.*, *Merged.* plus *The session worktree is kept on its branch: <reason>.* (uncommitted changes, commits the PR does not hold, a merge passed by hand), *…was left as it is: <reason>.*, or just *Merged.* / *The pipeline is complete.* when there was no worktree. A PR stage that waits too long, a PR closed unmerged, or fix rounds at their limit raise the blocked gate titled *Pull request blocked*.
- **Templates and goal mode**: the New task form's *More options* holds a **Template** select (`surface-inset`, the input's border and focus rule) listing the built-in templates in the console's language and workspace ones as written (suffixed *from focus-templates*), with one `text-xs` tertiary line under it — the description and *Stages: Outline → Draft → Revise* — and a radio list **How much it decides by itself** (native radios in the form's `check` rows): **Run to the end** (the default: goal mode from the start, the plan gate included), **I approve the plan** (goal mode from the approved plan on) and **Ask at every step**, with one `status` hint line under the list for the chosen level. Both goal-mode levels send `critical_stops`, so the task holds and calls its developer instead of ending goal mode. A template pipeline's stepper, graph, plan gate and history label use the template's stage names; its blocked gate is titled *<Stage> blocked*. On the pipeline screen the header carries a **◎ Goal mode** toggle (`aria-pressed`): ghost when off, `button-primary` when on, with the retries used of the budget (`3/20`, mono `text-xs`, the button's own colour at 80%) once any are spent. Turning it on asks for confirmation, since it approves the merge too. When goal mode ended without finishing (retries used up, PR closed, turn cancelled) a plain banner above the stepper says why. The home list marks such tasks with an accent *Goal mode* badge.
- **Changes to a template's bots** (`FocusTemplates.svelte`): when a draft would change which bot does a stage, the preview shows a `warning` banner above the refine box. It has one line per change (*Make: coder → no bot.*, plus why when a stage was removed or its kind changed) and an *I have checked these changes* checkbox in `text-primary`. Save, or Confirm delete, stays disabled until it is ticked, and every new draft clears it. A quick delete lists the bots beside its confirm text. A template that names no bots looks as it did.
- **Template versions** (`FocusTemplateVersions.svelte`, strings in `focus.templateEditor.versions`): each template row on the templates screen carries a mono `badge-default` *v3* beside its name once its content is a recorded version, and a ghost **Versions** button that opens a panel under the row (the share panel's recipe: `surface`, `border-subtle`, `radius-md`). The panel lists versions newest first, one row each: the mono name (*v3*, or for a built-in *this build of TARS* / *an earlier build of TARS*, or *tasks from before versions were kept*), an accent *current* badge, a `text-xs` secondary *date · why* (saved, changed outside TARS, went back to v1), and one `text-sm` secondary line of numbers — *3 tasks · mean retries 1.3 · 1 critical stop · 2 merged, 1 stopped*, or *no task has ended on it yet*. A recorded user version that is not current has a ghost **Go back to this version**, confirmed inline (one hint line, Cancel, primary **Go back**); a restore that changes bots lists the changes and the button reads **Go back and change the bots**. A built-in template's panel opens with one hint line saying it cannot be edited.
- **Template proposals** (focus-first 3b, `FocusTemplateProposals.svelte`, `lib/focusTemplateProposals.ts`, strings in `focus.templateEditor.proposals`): above the editor, a **Proposals** section (`surface`, a `primary` border, `radius-lg`) appears only when a proposal waits or one was decided, and only for the admin token. Each waiting proposal is a `surface-elevated` card: the template's name and a hint *From the task "…"*, the server's one-line summary, then per edit a mono `text-xs` *Stage · instructions* line and the text as a line diff in a `surface-inset` block — added lines in `success` on `success-muted`, removed lines `error` struck through, kept lines secondary — with the model's *why* in secondary under it, and an **Evidence** list of the cited items as the server recorded them (*E1 CI failed: review · windows-test*). A built-in template's card says the copy it will make; a hub-installed one gets a `warning` banner. Buttons right-aligned: ghost **Dismiss**, secondary **Edit and apply** (turns each diff into a mono textarea with a *n of 4000 bytes* counter, `error` past the limit) and primary **Apply to …**. A user template's card ends with an **Apply proposals for this template by themselves** checkbox and its hint. Decisions show one `success` or `error` banner; applying to a new copy offers **Make it the default** in an inline banner. **Earlier proposals** (ghost, collapsed) lists decided ones with a state badge, an accent *applied by itself*, the version made and a ghost **Roll back** on applied ones. Template rows add an accent *default* badge to the template new tasks start from and a `badge-warning` *1 proposal* while one waits. A user template row also has a ghost **Edit directly** that opens a panel under the row with one mono textarea per stage (and a review stage's fix turn), each with its byte counter; **Save as a new version** stays disabled until something changed and every text fits.
- **A pipeline with bots** (`lib/focusBots.ts`, strings in `focus.bots`): on **New task**, a template that names bots adds one `text-xs` tertiary *Team:* line under its stages, each stage with its bot or *Same team as usual (…)*; with images attached it adds one `error` line saying the first message cannot take them yet, and Start stays disabled while the images stay in the form. A refused create shows the server's reason in plain words (`focus.bots.refusals`). On the pipeline screen every stage names its bot, so the stepper adds one `text-xs` `text-secondary` line under each chip's label: the bot's name, or *Same team as usual (Maker)* for a built-in the server chose because no one named one. Above the progress line, plain `text-sm` `text-secondary` lines say *Working now: Maker* (the bot the owed turn goes to, the builder during fixes, only while the task runs) and, for each reviewing stage with no build stage before it that is not skipped, *its bot makes the fixes and then reviews them*. Under the stage instruction's label, the same line says who a typed message goes to (*Your message goes to Maker. It cannot move the task forward, and "remember" will not save it.*) or that no bot can take one; the server decides, the line only repeats its rule. On the blocked gate, a bot whose engine cannot be used and a bot whose own conversation is gone each get one more `prose` sentence, and a cut-off attempt a muted line saying the retry asks the bot to check the folder first. Only the gone-conversation gate adds a secondary small **Start over in a fresh conversation** below the gate's buttons, behind a confirm naming the bot (it never happens by itself). **View raw** on a bot's card shows that bot's own conversation, read through the pipeline (`?bot=`), and a change card takes its bot and stage from the server's turn log. A pipeline without bots shows none of this.
- **Second opinion review** (opt-in, `docs/decisions/focus-mode.md` §5.1): below the end-to-end checkbox, New task has a **Second opinion review** checkbox, off by default. Ticked, it shows its `text-xs` tertiary hint and a **Second opinion tier** select (same recipe as Template) listing heavy/standard/light as `tier · provider · model`, the first one that is not the chat default's own model chosen; picking one that is shows a one-line `warning`-coloured status under it (it still starts). With no usable tier the line says so in `error` and Start stays disabled. On the deck, a finding the second opinion reported carries an `accent` *second opinion* badge, and one both reviews reported an `accent` *both reviews* badge, in the same place as *added by you*. While it runs, the progress line reads *Reviewing · second opinion review · heavy*. Its notices (not received, findings capped) are ordinary notice cards with a localized title and one prose line.
- **Visual plan** (opt-in, `focuspipeline/visual_plan.go`): above the screen-checks checkbox, New task has a **Visual plan** checkbox, off by default. Ticked, it shows two radios indented one step under it — **Wireframe** and **Diagram**, preselected from the template (a template with a pull request stage or a web page is development work: wireframe; anything else: diagram) until one is picked — and its `text-xs` tertiary hint. Ticking it moves **Run to the end** to **I approve the plan** and says so in one `status` line; unticking gives the level back only if the checkbox moved it, and choosing **Run to the end** again shows one `warning` line that the picture will only be a record. On the plan gate card, between the tasks and the stages: **Screens (rough sketch)** is a grid (`minmax(200px, 1fr)`) of the vibe blueprint's `EasySketch` frames, and **Diagram** is the plan's Mermaid source drawn by the chat's Markdown renderer (code/preview toggle and copy included), with node text kept in the plan's own case. A plan that carries neither shows neither section. The picture is only shown; nothing on the card decides from it.
- **Hidden blocks**: user messages carry the server's `<focus-stage>` guidance and replies carry `<focus-plan|report|findings|pr>` blocks. Every chat surface (thread, side session, auto titles, view raw) folds them away; a block inside a code fence stays.
- **Advanced**: a session with a pipeline shows a secondary **Focus view** button in the chat header.
- **Release train** (`/console/focus/release`, `FocusReleaseTrain.svelte`, P5): reached from a ghost *Release train* button on the home. One `surface` group per repository (mono short path, a `default` badge *since vX* or *no release tag yet*, a mono count), listing the pipelines finished since the latest `v*` tag oldest first: `#PR title` linked to the PR when there is one, else the session title opening its pipeline, the goal's first line in `text-secondary`, the finish date in mono. When the server could not fetch tags from the remote, the group shows a `warning-muted` banner naming `git fetch --tags` (the list may hold released work). Release pipelines are never listed. While a repository's release pipeline runs, its group shows mono `primary-text` *release in progress* and a secondary **Open release** in place of Start release; a Start from a stale tab that the server refuses (409) opens the running release. Each group's **Start release** (`button-primary`, small) opens an inline gate — accent border on `primary-muted`, the fixed plan in one sentence, Cancel / Start release — and nothing starts until it is confirmed. Starting creates an isolated focus pipeline of kind `release` with a one-line goal and a first turn (`kickoff`) carrying the fixed plan and the merged list (`lib/focusRelease.ts`); its plan gate still runs. Empty state is the dashed `.empty`; a load failure is the error banner.
- **Pipeline graph** (`FocusGraph.svelte`, P5): a ghost *Graph* toggle beside the stepper opens a read-only `@xyflow/svelte` canvas (`surface-inset`, `colorMode="dark"`, no attribution, no drag/select/connect) under the stage bar, as tall as its content. Readability first: node text is 13px and the view never zooms below 0.85, so text is at least 11px on screen; when one row of stages would need a smaller zoom (a pane under about 900px), the stages wrap into rows that snake (the next row turns back under the last stage, so the wrap edge is a short drop — `focusGraphColumns`). Stages use the stepper's colours (done `primary` at half strength, current accent border on `primary-muted`, blocked `warning`, skipped dashed at 0.6 opacity); forward edges are `border-strong` and dashed into or out of a skipped stage. Each looping stage (build, review, PR) has a U-shaped self-loop under it labelled in mono `↻N` or `↻N/limit`, `primary` from the second round. Plan tasks sit inside the build node as numbered `surface` rows. The horizontal zoom controls sit bottom-left under the last row, on `surface-elevated` with `border-default` (xyflow's light defaults are overridden through its `--xy-*` variables). Nodes come from the pure `lib/focusGraph.ts`.

### Local embeddings (Memory tab)

`LocalEmbedPanel.svelte`, the fourth Memory tab, admin only (`authRole !== 'user'`, the API is `/v1/admin/local-embed`). One `.card`: title and one-line subtitle on the left, the on/off control on the right (`role="switch"`, `button-primary` to turn on, `button-secondary` to turn off), then a definition list of plain facts (status, model and paths in mono, disk, Python environment, server). Turning it on or off only changes the config, so a neutral `surface-elevated` notice offers **Restart TARS** with a click-again confirm; it is never automatic, since a restart cuts running turns. The same notice shape carries the reindex backlog (**Update now**, only while the server runs), and `warning-muted` carries the two blockers (uv missing, a foreign server on the port). A job shows its name, count, a 4px `primary` bar when it has a total, the last output lines in a `surface-inset` mono block, and a ghost Cancel. Delete actions are `btn-danger` with a click-again confirm in the button's own label.

### Follow-up queue (composer, #971)

While a turn runs, the composer queues instead of sending (`lib/stores/messageQueue.svelte.ts`, per session). The placeholder says so, Enter queues, and a `button-secondary` **Queue** appears beside **Stop** once something is typed. A slash command picked from the menu mid-turn queues too, since running `/compact` or `/new` then would cut the turn off.

Queued messages sit in a `surface` box above the composer: a mono `text-xs` count, a hint (or a `warning` **Paused** badge), and **Clear** on the right; then one row per message, with the text truncated to a line, a file count when it carries attachments, and ghost **Send now**, **Edit**, and **×** buttons. A paused queue takes a `warning` border.

- When a turn ends on its own, the next message sends, one turn each; the draft in the composer is never swept in.
- **Stop**, a failed turn, or reopening a chat with messages still queued pauses the queue; **Resume** sends again.
- **Send now** moves a message first and stops the running turn so it goes next.
- **Edit** moves a message back into the composer; anything already typed takes its place at the end of the queue.
- Queues live in memory for the page's lifetime. Text, files, and mentions are kept, so a queued message sends exactly as typed.

### Goal chip (chat session header)

Sits after the health badge in `.session-title-row` whenever the session has a `SessionGoal` set via `/goal <description>`. Same dimensions as the cwd chip (3px / `space-2` padding, `radius-sm`, `font-mono` body). Default state is **tinted green** — `border` and `text` use `primary` mixed with the muted accent, signaling that the session is steering itself toward an autonomous target. The label `goal` reads in a dim caps font, the truncated description in green, and a small `0/3` style counter at the trailing edge shows auto-continue progress (`auto_continue_count / max_auto_continues`). The chip flips to neutral grey when the goal is cleared after a `satisfied` verdict and to a warning tint when the budget is `exhausted`. Click invokes the same handler as `/goal status` and prints the full description plus remaining budget into the chat feedback strip. The chip is hidden when no goal is set.

### Source badges (Session Config panel)

Tools and skills that the session inherited from a `.tars/settings*.json` override file are tagged with a tiny `source-badge` chip on the right side of `.config-item`. The badge uses 9px display-font caps with 4–5px padding so it fits inside the existing config row without breaking layout. **`shared`** entries (from `.tars/settings.json`, the team-shared file) render in the accent color so the user immediately spots project-level overrides; **`local`** entries (from `.tars/settings.local.json`, the per-user gitignored file) use a neutral grey to avoid implying parity with shared. Items whose value comes from the session base (`sessions.json`) render no badge — keeping the row visually quiet for the common case. Hovering a badge reveals the full file path the override came from via the native `title` attribute.

### Input fields

Text inputs and textareas share a single visual: `surface-inset` background, `border-default` outline, `body-md` text. On focus the border switches to `primary`. There is no fill change on focus — the accent border carries the affordance.

### Empty state

A centered `text-tertiary` block with `body-sm` typography, padded `3xl`. Always include both a one-line "what's missing" headline and a follow-up sentence with the next action ("Run a pulse to start collecting signals"). Empty states without action guidance feel like dead ends.

### Error banner

`error-muted` background, `error` text, full-width inline. Use for synchronous form validation errors and API failure surfacing. Do not use a banner for confirmation messages — that's what `success`-tinted toasts/badges are for.

### Update notice (Shell, tars#1257)

A small, closable, full-width inline line inside `.shell-main` (`Shell.svelte`), same recipe as the setup-only banner above it — `rgba(primary, 0.12)` background, 1px `primary` border-bottom, `primary-text` text, `space-2`/`space-4` padding, `body-sm` — but informational rather than a warning: it tells the tab that the server is now serving a different console build than the one it loaded. The entire message doubles as the action button ("TARS was updated — Reload" / "TARS가 업데이트됐어요 — 새로고침") on the left, `primary-text`, underlines on hover; a plain `text-secondary` `×` sits on the right. In flow (not fixed), inside `.shell-main`, so it never overlays Nav (fixed, outside `.shell-main`) or any button on the route content below it — the thing #1194's bubble-over-a-button regression taught this feature to avoid. Clicking the message reloads the page at once (never automatic — it would discard whatever the user is mid-typing); clicking `×` hides it and remembers that build for the tab so the same build never shows again, but a newer one still will. Never shown under the Vite dev server (`make dev-console`) — a dev server has no stable bundle to track.

### Open in app (mobile remote)

On an iPhone or iPad only, a pipeline's page (`/console/focus/<session>`, where a Telegram alert leads) at an https address shows one line offering the TARS app (`AppHandoff.svelte`): the update notice's recipe — `rgba(primary, 0.12)` background, 1px `primary` border-bottom, `primary-text` text, `space-2`/`space-4` padding, 13px — with the question on the left, a small `button-primary` link **Open in app** (`tars-mobile://focus?…`) and a `text-secondary` `×` (36px touch targets). In flow, never fixed: inside `.shell-main` under the header when signed in, at the top of the page above the login panel otherwise (there it also clears the status bar with `safe-area-inset-top`). `×` hides it for the tab. On a vibe page that names a run (`/console/easy/…?session=<id>`, frozen vibe mode) it asks about *this project*; everywhere else about *this task*. Desktop browsers, other pages and loopback addresses never show it.

## Onboarding wizard

The wizard (`src/components/Onboarding.svelte`) is a section-router shell that delegates each section to a child component under `src/components/onboarding/`. The shell owns the form state and the cross-section orchestration; each child owns its own UI and emits navigation callbacks (`onNext`, `onBack`, `onSkip`).

### Modes

- **Quick** — first-run default. Sections: Provider → Tiers → Review → Complete. Fastest path to a working console.
- **Full** — reentry default and the path users opt into via the "Configure more" CTA on the completion screen. Adds **Tools & Permissions**, **Integrations**, and **Channels** between Tiers and Review. Each new section can be skipped without writing.

The mode badge appears in the header. Switching from Quick to Full only adds sections after Tiers; previously-saved provider+tier values are kept.

### Deep links

`/console/onboarding?section=<id>` deep-links into a section on reentry. Supported ids: `provider`, `tiers`, `tools`, `integrations`, `channels`, `review`. The shell rejects an optional-section deep-link when no provider is configured (would write a useless partial config) and falls back to the Provider step.

### Section save semantics

Provider/Tiers/Review save the LLM block via the existing alias-replace `buildConfigPayload`, which preserves untouched providers. Tools/Integrations/Channels each save their own keys via `buildSectionPayload(section, form)` — a partial PATCH that does not touch other sections. This makes per-section reentry safe (editing Channels never disturbs Tools).

Secrets follow the existing `keepExistingApiKey` pattern: when the schema endpoint returns a masked value, the wizard sets a `keep*Key` flag and drops the field from the patch payload, preserving the on-disk credential.

### Completion matrix

`OnboardingComplete.svelte` renders a row per capability — LLM provider, tier bindings, web_search, web_fetch, memory embeddings, telegram, webhook — with a ✓ / ✗ / — glyph and a contextual "Edit <section>" jump-back link. Status derives from in-memory form state first (so it reflects what the user just edited) with `setupStatus.capabilities` as a fallback for refresh-after-save scenarios.

The matrix surfaces a "restart required to activate Telegram/Webhook" notice when those workers were saved during the current run — they only start after a server restart per the setup-only-mode constraints in `internal/tarsserver/main_serve_api_setup.go`.

## Do's and Don'ts

- **Do** use `primary` (green) only once per screen, for the single most consequential action.
- **Do** layer surfaces tonally (`surface-base` → `surface` → `surface-elevated`) instead of reaching for shadows or thicker borders.
- **Do** pair muted-background semantic tokens (`success-muted`) with solid foreground (`success`) — never the reverse.
- **Do** keep the two font families (IBM Plex Sans / IBM Plex Mono); each has a defined role.
- **Don't** introduce a light theme. The tonal palette and green accent are calibrated for dark backgrounds.
- **Don't** bring back warm accents (amber, terracotta, orange) or warm-tinted greys. That styling was retired because it read as a consumer AI chat app.
- **Don't** mix sharp corners and pill shapes in the same view; use the `sm`/`md`/`lg` radii consistently.
- **Don't** use `text-ghost` for any copy that the user is meant to read — it's for purely decorative micro-labels.
- **Don't** add another button variant before exhausting the existing five; new variants dilute meaning.
- **Don't** stack two muted semantic backgrounds (e.g. `success-muted` over `warning-muted`) — they fight for attention.

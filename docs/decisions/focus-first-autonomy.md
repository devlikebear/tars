# Decision: TARS is a focus-mode orchestrator that runs on its own and remembers

- Status: proposed (draft, 2026-12-05; revised the same day after reading the code, with the open decisions settled). Written for the 2026-12-31 review in `product-focus.md` rule 5. Amended 2026-12-13 for Focus v3 (§11, V1–V9)
- Supersedes: `beside-claude-code.md` (proposed 2026-12-04, never accepted)
- Amends, if accepted: `product-focus.md` (audience, classification), `vibe-coder-identity.md` (audience, console mode), `bot-mode.md` (bots as engines in a pipeline), `focus-mode.md` (goal mode as the default)

## Context

### What the maintainer said, after using all three modes

On 2026-12-05 the maintainer compared the console's modes from their own use:

- **Vibe mode was abandoned** because a run cannot be steered: there is no way to step in mid-run, take back a decision card, or add a word to one.
- **Focus mode was better**, and its templates are its best part. Its problems:
  1. **It spins.** When something fails for a reason the agent cannot see, it retries the same way until the budget runs out.
  2. **It waits unseen.** A gate or a question waits for a person who does not know it is there.
  3. **Its results are hard to trust**, because its end-to-end checking is weaker than what a developer gets from Claude Code or Codex directly.
  4. **It is slow**, because a task's stages run one after another and nothing limits or orders the tasks.
  5. **Its templates do not learn.** What one run teaches has to be typed into the template by hand, if at all.
- **TARS should be more aggressively autonomous than other products**: approvals and confirmations run by themselves, and the person is asked only when it is critical, in a message that says the issue at a glance.
- **TARS should not grow its own editor, terminal and agent loop** to become a main development tool. Claude Code and Codex already are those. TARS drives them.

### What `beside-claude-code.md` got wrong

It made the door from a Claude Code session the product. The maintainer's next point (2026-12-05) was that Claude Code already does most of what that door offered (`/ship`, `/steward`, hooks, scheduled and remote sessions). The handoff stays useful (`tars task`, `/tars`, merged in #1470 to #1472) but it is a side door, not the reason to use TARS.

### What already exists

| Need | Already in TARS |
| --- | --- |
| Engines | `claude-code-cli` and `antigravity-cli` providers; bots as records with a **tier** (no engine field: the engine is the provider that tier resolves to), assigned to focus stages (`bot-mode.md`, #1465, #1467) |
| Finishing on facts | Focus pipeline, verify exit codes, pinned checks, CI and `gh` probes |
| Running alone | Goal mode, push budget, `GoalCheckRetry`, unattended approvals, phone and Telegram alerts. Several pipelines already run at once, with no cap and no order |
| Learning | Harness proposals (`.tars/skills`, `CLAUDE.md` via a new pipeline), verify promotion, natural-language template editing |
| Memory | Hybrid recall, semantic memory, nightly reflection, memory inbox |

### What is missing

The first draft of this record said some of these existed. Reading the code showed they do not:

- **Taking a decision back, and stepping in.** A decided card cannot be reopened (`ErrCardDecided`). The instruction box is locked while a turn runs, and cancelling a turn ends goal mode. `Card.DecidedBy` is recorded but no screen draws it.
- **Seeing what a goal-mode agent runs.** Goal mode sets the session's permission mode to `auto`, so no command reaches the server (`chat_unattended.go`). `OnProviderTool` only observes. The publish deny rules are attached to easy projects only; nothing refuses a force push or a branch delete.
- **Secrets on the way out.** `secrets.RedactText` covers tool results and screens. It is not on the path of a commit, a push or a pull request body.
- **A spend limit per task.** Limits are workspace-wide (`usage.Limits`). A subscription's usage limit is a different thing (it lifts at a known time) and today both end goal mode.
- **A Codex CLI engine.** `openai-codex` is an HTTP API provider, not the agent.
- **CI failure logs in fix turns.** A failed check carries only its name and link.
- **A cap and an order for tasks.** A plan task has a title, a done criterion and a stage; it names no files.
- **Template versions.** A pipeline records only the template's id. Built-in templates cannot be edited. Instruct notes are saved only on pipelines with bots. Evidence is collected only from merged pipelines.
- **An alert when the means to continue are gone.** `gh` signed out, an engine that cannot start and a lost bot conversation end goal mode without any notification.

## Decision

### 1. Who it is for

**A developer who wants to start a task and get it back finished and checked, with TARS deciding everything it safely can.** The first is the maintainer, who develops TARS with TARS from now on.

### 2. One mode: focus

The console has one mode, focus. `/console` opens the focus board.

- **Hidden, not removed**: vibe mode, the chat workbench, CASE and initiative screens, memory/sysprompt/pulse/reflection/ops/extension screens. Hidden screens keep their routes and keep working, and the features behind them keep running.
- **The setting is the existing `console.expert_mode`**, shown as "Show all screens". **Its meaning changes**: today `false` means vibe mode only; it will mean focus only, and `true` stays everything. A workspace that used only vibe mode opens in focus after the upgrade and reaches its projects by turning the setting on. The desktop shell reads the same field and changes with it. `/v1/healthz` sends `console_default_mode` always, not only during setup. The skeleton config stops writing `default_mode: easy`.
- **Stays visible**: the focus board and pipeline screens, the new-task screen, templates, focus chats (§10), a focus settings screen (engines, tiers, phones, remote access, autonomy defaults), and readiness.
- **The phone app changes tabs.** Its Projects tab reads vibe projects only today, and a pipeline opens only from a link. The tab becomes a task list (pipelines, what waits on the person first); vibe projects stay readable from the desk where they were made.
- No new mode switch is built: the vibe-only redirect is replaced by a focus-only one with the same allow-list rule.

What vibe mode taught becomes work to do: **every automatic decision can be taken back or added to.** This is built, not kept (§3.1).

### 3. Autonomous by default, critical only to the person

- **Goal mode is on by default, and the clients send it.** The console's new-task screen and `tars task start` send `goal_mode: true`. The server's default for a request without the field does not change, so a pipeline without opt-ins stays byte-identical. Turning goal mode on still needs admin. The new-task screen offers three levels: all the way, plan first (`goal_mode_after_plan`), ask at every gate.
- **The plan gate is answered automatically too**, and can be taken back until the first build stage ends. Measured rule: if the plan is taken back in 3 of 10 tasks, the default drops to plan first.
- **From the phone**: a task started in a folder the owner registered may run in goal mode. A phone still cannot send check commands.
- **Merge is automatic when checks are green. A pull request with no checks at all needs one tap**, because today it counts as green after 60 seconds (`PRSettle`) with nothing proven.
- **A subscription's usage limit is not critical.** The pipeline rests until the reset time and continues by itself.
- Everything else that used to wait (plan, PR and merge gates, decision cards, finding triage) is answered by goal mode's fixed policy and recorded with `DecidedBy: goal`. The console draws who decided, when, and by which rule.

**What is critical is a fixed list in Go** (`focuspipeline.CriticalOf`, a pure function), never a model's judgment. Seven kinds:

| # | Kind | The fact Go reads | What it cannot see |
| --- | --- | --- | --- |
| C1 | An irreversible action | A denied tool call that matches the deny list; a push the `pre-push` hook refused; a pull request head that is not a descendant of the previous head | Deploy commands inside a script; `--no-verify` and `gh api` deletes on engines other than Claude Code (seen only afterwards); changes outside the repository, unless the developer adds a pattern |
| C2 | A secret about to leave | `focusprobe.ScanOutgoing` on the commits being pushed (in the hook) and on the diff, title and body before the PR and merge gates. gitleaks when installed, else the built-in patterns | Formats no pattern knows; encoded values; a push that skipped the hook |
| C3 | A money limit | Workspace limits in hard mode; an optional per-task budget against `SessionCostsSince` | A subscription engine's real charge (the number is an estimate); cost another tool spends on its own account |
| C4 | Spinning it cannot leave | `no_progress`, `BlockedRepeated` or a fix limit after the one engine switch; an exhausted budget; a question asked again after "you decide" | Slow spinning with a different failure each time; a fix that passes and is wrong |
| C5 | A closed pull request | The probe's `CLOSED`. The probe cannot tell who closed it, so `gh pr close` is on the deny list | — |
| C6 | A checker that gave no answer | `Incomplete` after two retries with no other checker (§5) | A verdict about the wrong screen |
| C7 | No means to continue | The PR probe `unavailable` three times in a row; an engine that cannot start with none to switch to; a lost bot conversation | A sleeping computer |

- **A critical stop holds goal mode; it does not end it.** One button continues with the same budget.
- **A critical stop is three lines**: what stopped, why, and two or three buttons. Same text on the desk, the phone and Telegram. No transcript, no excerpt longer than one line.
- **Critical alerts have their own send conditions.** The existing Telegram alert needs a paired phone and reports nothing in goal mode (`WaitingOf`); a critical stop is sent without either.
- A turn the developer stopped is not critical and sends nothing.

How C1 is prevented, in three layers, **a guardrail and not a security boundary**:

1. Claude Code deny rules on goal-mode turns (force push, remote branch delete, `--no-verify`, `gh pr close`, deploy, release publish, and patterns the developer adds in workspace config), attached the way `easyPublishDeny` is.
2. A `pre-push` hook on the pipeline's worktree that refuses a force push, a branch delete, a push to the default branch, and a secret, for any engine and any script. It is installed without writing into the repository's shared hooks folder, and it calls a hook the repository already has. A pipeline in goal mode is always isolated, so there is a worktree to hook.
3. The fact afterwards: the new head is not a descendant of the old one.

#### 3.1 Taking back and stepping in (new)

- **Reopen**: a server event reopens a decided card when the kind of decision and the current stage allow it (`focuspipeline.CanReopen`). A plan approval until the first build stage ends; a dismissed finding while its review stage lives; a "fix" until the fix turn is sent. Opening a pull request and merging cannot be undone, and the screen offers what can be done instead. The original decision stays on the card with who reversed it.
- **Add a word**: a note on a card goes into the next turn with the card's title, and is saved on every pipeline (today only on pipelines with bots).
- **Step in**: the instruction box stays open while a turn runs. "After this turn" queues the note; "cut in now" cancels the turn and sends it. Neither ends goal mode.

### 4. Stop spinning by knowing why

- **A fix turn gets the failure, not just its name.** For a failed GitHub Actions check the server reads the run id from the check's details URL and fetches the failing job's log (`gh run view --log-failed`, read-only, bounded, redacted). The fix prompt carries the failing test names and the last lines. A check that is not an Actions run has no log; the card says so.
- **Fix limits count agent and CI findings only.** A round made only of findings the developer added never trips `pr_fix_limit` (dogfooding note #13).
- **Switch engine once.** `GoalCheckRetry` covers local verify retries only; CI spinning is caught by the fix limit and `BlockedRepeated`. When any of these, or an engine that cannot start, would end goal mode, and the pipeline has not switched yet, the next fix turn goes to the second engine. One CLI kind cannot follow another inside a resumed session (`ExecTierSwitchSafe`), so the second engine works in its own hidden conversation and gets the goal, the plan, the failure and the retry history in its first turn. It works until the blocked stage passes. If it fails too, that is C4.
- **The second engine** is a tier that resolves to another provider: Codex CLI when installed, which needs a new `codex-cli` provider. Without one, the same engine in a new conversation, on a higher tier if there is one.

### 5. End-to-end checks are delegated, and a pass leaves a script behind

TARS does not rebuild computer use. Its own `computer_use` reads accessibility trees with a light model; what makes Claude's and Aside's agents good is their models and their browsers, which TARS reaches by calling them. So end-to-end checking is **delegated to a checker**, chosen by what is checked:

| Target | Checker | How it is called |
| --- | --- | --- |
| A web app on a local address | **Aside** (first choice) | `aside exec --incognito --json --permission guard`, the start URL limited to loopback, `*.localhost`, `*.test` (`aside.LocalStartURL`, as `@Browser` goals already do). Today the call has neither `--incognito` nor `--json` |
| A web app, no Aside | Claude Code | `claude -p --chrome` with the same origin limit in the prompt. The provider only has the flag that turns Chrome off today. This uses the developer's signed-in Chrome and the origin limit is only a prompt, so it is the weaker second choice |
| A native app | Claude Code or Codex with computer use | A checker bot turn; never the TARS `computer_use` loop, which stays for chat |

A checker answers with a fixed last line, `VERDICT: PASS` or `VERDICT: FAIL: <screen>: expected …, saw …`, as `@Browser` goals do today. It runs in the review stage after the shell checks pass, so a plan for a web UI cannot skip the review stage. What changes from `focus-mode.md`'s "no model decides", in two steps:

**5a. Find and fix.**

- **FAIL blocks.** It becomes a finding card with the checker's reproduction steps, and the fix turn gets them. Goal mode fixes it instead of ending (`GoalEndE2EFailed` today).
- **No answer is not a pass.** A rate limit, an Aside model error or a timeout is `Incomplete`: retried twice, handed to another checker if there is one, then C6. Today it is skipped and counted as passed.
- **It runs by default** for pipelines whose template touches a web UI (`touchesWebUI`) when a checker is installed. The old reasons for keeping e2e off (driving the developer's real desktop, accessibility trees blind to images, goal mode retrying an impossible goal) do not hold for an incognito Aside window on a local address with a retry cap.
- **The incognito window is the default; a regular window is an opt-in** (2026-12-13). Aside uses only an incognito window already open in the profile and refuses the run otherwise ("Open an incognito window in that profile … regular windows will not be used"), so with none open every check fell through to Claude Code and the pipeline waited for a person. That refusal (a non-zero exit with Aside's "not connected to the daemon" + "Open an incognito window" wording) is now `Incomplete` with the fixed reason "Aside has no incognito window open in this profile" (code `no_incognito_window`), never Aside's text, which names the account. A pipeline may opt in to the profile's regular, signed-in window with `e2e_window: regular` on `POST /v1/focus/pipelines` / `POST /v1/focus/queue` (with `"e2e": "auto"`, else 400): admin at the desk only (403 otherwise), never a phone, never from `.tars`, a repository file or config. Aside then runs without `--incognito` and nothing else changes — the local start URL and the prompt's origin rule stay. Each such check carries `window: regular` on its result and writes `focus_e2e_regular_window` to the automation audit.

**5b. A pass leaves a script.** Built (2026-12-06). Started only after 5a's false-alarm count and run time are measured; not built if 5a is enough.

- Aside is a browser agent and cannot write into the repository. After a PASS the server sends **the implementing engine** one turn with the checker's recorded steps, asking for a Playwright test or agent-browser script.
- The server adds the script to the pipeline's check list through a server-only append (tightening-only, like `RepoVerify`; there is no such API today), runs it, and only its exit code passes the stage. The next review round reads the script as part of the diff.
- A goal that has a script runs the script alone afterwards.
- Known gap: the server cannot prove the script checks what the checker saw. Who writes it is confirmed again when 5b starts.
- As built: the engine also writes `.tars/e2e-scripts.json` (goal → script → command); the server accepts a script only if its file is new in the work tree, names the goal's start URL and its command exits 0 when run once, then adds it with `AppendCheckByServer`. The next task reads the file like `.tars/verify.json`, keeps only entries the server accepted before (a server-side ledger of goal, script, command and content hash in the repository's harness library folder, written when the accepting task finishes so a later fix to the script is what gets trusted), and runs those scripts instead of asking the checker. Every script turn is followed by one uncounted review round, which is told to have refused scripts removed. No Playwright and no agent-browser: the checker's PASS stands and a notice says the script was not left.

Verify promotion (ADR §5.4) keeps deciding which recurring checks become permanent.

### 6. Several tasks at once, not several agents in one task

Splitting one task across agents costs context and money and often time. Pipelines already run side by side; what is missing is a cap and an order:

- A **task queue** holds tasks the developer started. Up to N hold a running slot (default 2, setting 1 to 4), each in its own worktree and session.
- A slot is held by a task whose turn or checks run. A task waiting on CI, held on a critical stop, or resting on a usage limit frees its slot. When it needs a turn again it goes ahead of new tasks.
- **A focus chat takes no slot** (§10, C3). Its turns are short and a person waits on them; a chat never makes a task wait, and several can run beside the running tasks.
- **Two tasks that touch the same files are not ordered in the first version.** A plan names no files. The later merge gets the existing conflict finding and merges the base. How often that happens is measured before the plan format grows a file list.

### 7. Templates that learn

**7a. Versions and evidence** (no model call; built early so samples exist):

- Templates get **versions**. Each save makes one; old ones are kept; a pipeline records the id and version it started from. Pipelines already copy their stages at start, so running ones are untouched. A rollback makes a new version from an old one.
- When a pipeline ends, **merged or stopped**, Go collects its evidence: retries and repeated failures per stage, an engine switch, failed checks, decisions the developer reversed, words the developer added, findings the developer added, critical stops. This is `CollectHarnessEvidence` widened; today it reads merged pipelines only.

**7b. Proposals:**

- A model proposes **edits to the template's stage instructions only**: no new stages, no new transitions, no bots, no TARS code. Every edit must cite evidence ids, or the server drops it (same rule as harness proposals). A proposal is made once.
- Evidence beyond the pipeline: while development memory (§8) is on, confirmed `pitfall` and `convention` memories of the template's repositories are items too, as `memory:<id>`. Candidates, memories already promoted into the repository, and memories whose text came from another vendor are never included. They are read again after the model replies, so a memory forgotten in between no longer counts.
- Applying: one tap by default; `auto` per template applies it and says so in one line.
- **A built-in template cannot be edited.** The first proposal applied to `dev` makes a copy (`dev-custom`) and offers it as the default template for new tasks.
- The developer can edit any stage's instructions directly, in words or by hand. Editing by hand and a text diff are new: today the screen shows only stage badges.

### 8. Memory

Built in six phases (2026-12-12/13, `internal/devmemory`). **Off by default** (`dev_memory.enabled`). Off, or with no memory yet, prompts, pipeline files and template evidence are byte for byte what they were.

**Four layers:**

| Layer | What it is | Where |
| --- | --- | --- |
| L0 | The developer's own coding-agent logs. Read from a saved position, **never copied** | Claude Code's and Codex's own folders |
| L1 | Note candidates: kind, one line, a verbatim quote, the session they came from. Pruned after 30 days | `<repo>/notes.jsonl` |
| L2 | Repository memory: notes merged into memories, `candidate` or `confirmed` | `<repo>/memory.json` |
| L3 | Developer memory: a confirmed `preference` seen in more than one repository | `_developer/memory.json` |

All under `<workspace>/_shared/dev-memory`.

**Decisions M1–M13:**

- **M1, sources.** Claude Code and Codex, each with its own switch. TARS's own runs are dropped: `claude -p`, `codex exec`, session worktrees, temporary folders. The Gemini CLI is a third source, off even when memory is on (`dev_memory.sources.gemini`). Antigravity is not read (below).
- **M2, targets.** Only sessions in a target repository are read: the git top level of a focus pipeline's folders, plus `dev_memory.repos`.
- **M3, same vendor.** A session's text goes only to a model of the vendor it already went to:
  - Claude Code to `anthropic` or `claude-code-cli`
  - Codex to `openai-codex`, or `openai` at its own address
  - Gemini CLI to `gemini` or `gemini-native`

  A kind that cannot make a decision-only call never matches. With no match nothing is sent (`no_matching_model`), and the log keeps its position.
- **M4, quote check.** A model writes the notes, at most six per session, as strict JSON. Each must quote the session verbatim. Go drops a note whose quote is not in the text that was sent; only whitespace is collapsed before comparing. **No model is asked whether a note is true or useful.**
- **M5, confirmation and ageing, in Go.**
  - A memory is confirmed at 2 distinct sessions (`dev_memory.confirm_sessions`) or when pinned.
  - A candidate unseen for 30 days is removed.
  - A confirmed memory is never removed. Past 90 days it is marked `stale`.
  - When a new note arrives, a model may only propose which existing memory it matches. Everything after that is Go.
- **M6, cost.** Runs nightly in the reflection window, or with `tars memory dev run --once`.
  - Each session is sent once, decision-only.
  - At most 40 calls a day (`dev_memory.daily_calls`).
  - Failures back off from 5 minutes, doubling, to 60 minutes.
- **M7, selection, in Go.** One `<repo-memory>` block, built from confirmed repository memories plus confirmed developer memories. Ordered by kind (pitfall, convention, decision, preference, fact), then distinct sessions, then recency, with stale ones last. Whole lines only, within 1,500 characters.
- **M8, where it goes.** The block is turn context on the **first turn** of a conversation only: the plan stage of a focus pipeline, a bot's conversation, or a focus chat with a folder. It never goes into the system prompt or the stored message. A pipeline records which memories it used (`memory_used`; the plan stage shows "Memory: N notes used").
- **M9, evidence for §7.** Confirmed `pitfall` and `convention` memories become `memory:<id>` items in template proposals, sent only when they pass the same-vendor rule.
- **M10, promote to rule.** A confirmed repository memory can be turned into one line in `CLAUDE.md` (else `AGENTS.md`). This goes through a `dev` pipeline and its PR; once that PR merges, the memory is `in_repo` and no longer selected.
- **M11, the desk only.** `/console/focus/memory` and its routes are admin only and never in the phone's table.
- **M12, backfill.** The first read of a log reads only the last 14 days.
- **M13, forgetting.** `tars memory dev forget` (or **Forget** on the screen) removes a memory and its notes. It also records fingerprints of their text, so the same memory is **never extracted again**.

**Gemini and Antigravity (M1, decided in phase 6).**

- **Gemini CLI chat files are read** (`~/.gemini/tmp/<hash>/chats/session-*.json`).
  - Each file is one session written as a single JSON document, which the CLI rewrites whole as the session grows. Fields: `sessionId`, `projectHash`, `startTime`, `lastUpdated`, `messages[]`.
  - Each message has `type` (`user`, `gemini`, `info`, `error`), `content` (a string or a list of parts) and `toolCalls[]`. `info` and `error` messages are dropped.
  - The folder is recorded only as `projectHash`, the sha256 of the folder the CLI started in. A session is matched to a target repository by hashing the repository's root, so a session started in a subfolder is skipped.
  - The read position is a count of messages, tied to the file's `sessionId`.
  - TARS runs no Gemini CLI: its `gemini` providers call the API. So every chat file is the developer's own.
  - The older `logs.json` holds the user's prompts only and is not read.
- **Antigravity CLI conversations are not read.**
  - Each conversation is a SQLite database. Its tables are `trajectory_meta` (`trajectory_id`, `cascade_id`, `trajectory_type`, `source`), `steps` (`idx`, `step_type`, `status`, `step_payload`, `step_format`, …) and several metadata blob tables. The turns and their folder are in undocumented protobuf blobs.
  - Every conversation carries the same `trajectory_type` and `source`, so a run TARS started with `agy --print` cannot be told from the developer's own.
  - The side file `history.jsonl` (`display`, `timestamp`, `workspace`, `conversationId`) holds the developer's prompts only, with no answers.
  - Even if it were read, `antigravity-cli` cannot make a decision-only call, so under M3 its text could go only to a `gemini` tier.

**What it does not do:**

- No raw log text is stored.
- No model judges whether a memory is useful.
- No memory search tool is added to any session.
- The old memory and reflection screens stay hidden (§9). Development memory has its own screen on the focus board.

Next milestone after the queue: a **daily summary** in three lines, morning and evening (merged, critical stops, automatic decisions worth a second look), built on the existing fixed-text morning brief and evening recap, also sent to Telegram.

### 9. What stays, what is hidden

| Area | Class |
| --- | --- |
| Focus pipeline, goal mode, checks, templates, bots on stages, second opinion, execution tier, harness and verify promotion | Core |
| Task queue, critical list, reopen and step in, push guard and outgoing secret scan, CI log fetch, Codex CLI engine and engine switch, delegated end-to-end checks, template versions, focus chats, development memory (§8, its screen on the focus board) | Core (new) |
| `tars task`, `/tars` | Core: the side door |
| Unattended approvals, desktop tray, phone app, Telegram | Core |
| Settings, readiness, onboarding, `tars doctor` | Maintained |
| Chat workbench, vibe mode, CASE, initiative, the old memory and reflection screens, system screens | **Hidden**. Code stays, tests stay, nothing new |

### 10. Focus chats

Added 2026-12-11 (plan: `docs/plans/focus-chat`, six steps). A developer often wants to ask and argue before there is a task: why does this warn twice, is the same bug elsewhere. The board gets a **Chats** group: each item is one plain visible chat session with no stages, gates, checks or goal mode. It works the same on the desk (`/console/focus/chat/<id>`) and the phone (the Tasks tab's Chats group, + New's task/chat switch).

**Why not a template.** A template is a stage machine that moves on facts: the first stage is a plan with a gate, a stage ends on an approved plan, an exit code, a triage or a PR probe, and goal mode pushes turns into a stage that has nothing left to do. A conversation has no fact that says it is over. A "chat" stage kind would be exactly the new kind of transition §7 and the template rules forbid. So a chat is its own board item, and it meets the template world in one place only.

**The only way to a task is a button a person presses.** **Make a task** sends one read-only draft turn in the same chat (resumed, so it is cheap) and opens the New task sheet filled with a goal and a short background; the person edits it and starts it. The draft is **writing, not judging**: no model ever decides that a chat has become a task, and nothing starts by itself. The task carries `from_chat`; its first turn gets the background once, as a `<from-chat>` block, never the whole transcript. The chat stays open with a card for each task it made.

Decisions (C1–C12, all taken as recommended):

| | Decision |
| --- | --- |
| C1 | A chat reads by default (session permission mode `plan`); turning edits on makes it Ask (`manual`). `auto` is never offered. |
| C2 | A chat never isolates itself: it works in its folder, and only the usual write-lease rule moves it into a worktree. |
| C3 | A chat takes no task-queue slot (§6). |
| C4 | The task's goal comes from one draft turn in the same chat, edited by the person; with no usable draft, the person's last message is the goal. |
| C5 | A task gets the goal and up to 2,000 characters of background, once, on its first turn. |
| C6 | Making a task leaves the chat open; one chat can make several tasks, each shown as a card. |
| C7 | A paired phone reaches every focus chat, whoever started it — like pipelines — but never deletes one. |
| C8 | A phone answers a permission question with once / for this chat / deny; never always, never a plan-mode switch. |
| C9 | A reply is shown only as an unread dot on the board and the phone's Tasks tab; no Telegram message. |
| C10 | The ordinary session retention applies (archive after 7 idle days, delete 30 days after archiving); pinning keeps one. |
| C11 | The older one-per-device "Phone · <device>" chat sessions are moved into focus chats once, at server start. |
| C12 | A new chat picks its tier; during a chat only an engine of the same kind can take over, because a CLI engine cannot resume another kind's conversation. |

### 11. Focus v3: one task, more than one engine (amendments, 2026-12-13)

Plan: `docs/plans/focus-main` (roadmap and phases 0–5). Focus v3 lets one task move from one engine to another without editing the same thing twice: by hand (phase 1), once when a subscription's limit is hit (phase 2). It keeps the reasons a person wrote as development memory (phase 3), and puts one input box on the focus board for questions, status and task drafts (phase 4).

The principles do not change: Go decides from facts, never a model; new behavior is off by default; starting, approving and stopping are a person's buttons. Two switches gate the new parts, both off by default: `focus.main_enabled` controls only the board's input box, and automatic handover at a usage limit has its own. Turning either off keeps the board and every record; an engine a task already ran on, and its records, are never rewritten by a flag change.

These amendments were approved before any of it is built. Each row names the decision it touches and what holds from now on.

| # | Decision touched | From now on |
| --- | --- | --- |
| V1 | §10: a person makes a task | **Kept.** On the board too, a person opens the draft and presses Start. A draft written automatically, or a task started without that press, needs a new decision. |
| V2 | C12: a chat continues only on an engine of the same kind | **Kept.** A new default engine applies from a new conversation on. Handing a development task to another engine opens a new conversation in that engine; another kind's conversation is never resumed. |
| V3 | D5: the plan gate is answered automatically | **One exception:** a task proposed from the board's input box. The server runs it as `goal_mode_after_plan` with `critical_stops`, keeps the session in plan mode until a person approves the plan, and switches the mode in the same update as the approval (a mode the person changed in between is left alone). An engine that cannot be held in plan mode is not offered for these tasks, and a template with no plan gate is excluded. Every other task keeps D5. |
| V4 | §4: switch engine once per task | **The stall switch and the usage-limit handover share one automatic switch per task.** A stall switch holds for the blocked stage only, then the task returns to its engine as before; a limit handover holds for the later stages too. Once the switch is spent, an engine the task was switched to that then hits its own limit is not switched again: the task rests until that engine's reset, and does not return to the first engine by itself. A handover a person asks for takes precedence and does not spend the automatic switch. |
| V5 | Bot pipelines run on their bots' engines | **Kept.** A pipeline with bots gets neither the new manual handover nor the automatic one. |
| V6 | §3 and phase 1a: a subscription limit rests until the reset | **The default is kept.** The one exception is an Auto task (no pinned engine or tier) the person allowed to hand over, with the automatic switch unspent, stopped at a point where the last run has ended and its last tool result is known. It moves once to the next subscription allowed for that project, in the order the person set; an engine on the same limit pool, without the tools the task needs, or billed separately is never a candidate. Anything else (a bot, a pinned engine, a spent switch, a project not allowed), or no candidate left, rests as before. |
| V7 | §8 M1–M4: what memory reads | **Kept for outside logs:** TARS's own runs are dropped, text goes only to the same vendor, every note carries a verified quote. **Added:** structured facts TARS itself recorded on a task are a separate, internal source, read from the pipeline's own records. TARS's runs are never read back out of an engine's logs. |
| V8 | §8 M5: a memory is confirmed at two distinct sessions | **Kept for outside logs and for text a model wrote** (a plan's sentences included). Words a person wrote on a task directly, meaning approval and gate notes, findings they added and answers to questions, confirm at **one**, with the source shown as the person. Re-running a task or switching its engine never counts as another session. |
| V9 | §4: the second engine is named by a tier | **Switch records name one `engine_ref`.** A manual handover, a stall switch and a limit handover write the same record: from and to `engine_ref`, the reason, the run generation and the time. A target picked by tier is written as the `engine_ref` that tier resolves to. The tier fields in records saved before this are only read, never written. |

What the amendments do not change: a person answers every critical stop (§3), engine choice is never a model's judgment (D4), and no paid API is used to get around a subscription's limit.

## Phases

In build order. The numbers follow the sections above, so they are not consecutive.

| Order | Phase | Scope |
| --- | --- | --- |
| 1 | **1a. Stop spinning and waiting** | CI log fetch, developer findings outside the fix limit, goal mode sent by default, the critical list (C3, C4, C5, C7 at first), three-line alerts, usage-limit rest, who decided |
| 2 | **1b. Take back, step in, guard** | Reopen, notes on cards, stepping in, deny rules, the `pre-push` hook, outgoing secret scan (C1, C2) |
| 3 | **Stop and use it for two weeks** | No new features. At least ten tasks. Counted: merged untouched, critical stops and false ones, plans taken back, secret-scan false alarms. If fewer than half merge untouched, fix 1a and 1b before going on |
| 4 | **2. Focus only** | The setting's new meaning, console redirect, grouped board, focus settings, the phone's task tab, desktop shell |
| 5 | **3a. Template versions and evidence** | §7a |
| 6 | **4. Codex CLI engine and engine switch** | §4. C4 gets its full meaning here |
| 7 | **6. Task queue** | §6 |
| 8 | **3b. Template proposals** | §7b, once ten tasks of evidence exist |
| 9 | **5a. Delegated checks: find and fix** | §5a. C6 starts here |
| 10 | **5b. A pass leaves a script** | §5b, if 5a's numbers call for it |

About thirty pull requests in all.

Done for phase 1a: the maintainer starts a TARS task in the morning and finds it merged or stopped with a three-line reason, without having been asked anything else.

To check before building: how the hook is attached (an environment variable for `core.hooksPath` on the turns the server starts, or per-worktree config), and whether Codex's sandbox allows a push from a worktree.

## Success criteria and review

Review on 2027-02-28.

**Held if:**

1. In the four weeks before the review, the maintainer started most of their development tasks in TARS, and most ended merged without the maintainer taking over.
2. Critical stops averaged fewer than one per task, and none of the merged work was reverted for a reason a check could have caught.
3. At least one template changed from evidence and its next runs had fewer retries.

**Reconsider if:**

1. The maintainer keeps opening Claude Code to finish work TARS stopped on. Then the stops are in the wrong place, or the checks are.
2. Merged work is reverted more than once a month. Then autonomy is ahead of the checks.

## Decisions settled on 2026-12-05

The first four were open in the draft. The rest came up while reading the code.

| # | Question | Settled |
| --- | --- | --- |
| D1 | Merge without a tap | Yes. Only a pull request with no checks at all needs one tap |
| D2 | Tasks at once | 2 |
| D3 | Applying template proposals | One tap, `auto` per template |
| D4 | The second engine | Codex CLI when installed, else the same engine in a new conversation |
| D5 | The plan gate | Automatic, reversible until the first build stage ends. Plan first becomes the default if 3 of 10 plans are taken back |
| D6 | Stopping irreversible actions | Deny rules, the `pre-push` hook, and the fact afterwards |
| D7 | Secret scan tool | gitleaks when installed, else the built-in patterns |
| D8 | Spend limit per task | None by default, optional on the new-task screen. A subscription limit rests and resumes |
| D9 | The "Show all screens" setting | The existing `console.expert_mode`, with its new meaning |
| D10 | Tasks started from the phone | Goal mode allowed in registered folders, with critical stops forced on. Built: the + New sheet's **Finish by itself** switch (`checkDeviceCreate`) |
| D11 | Tasks touching the same files | Left to the conflict fix in the first version |
| D12 | Who writes the script after a PASS | The implementing engine, from the checker's steps. Confirmed again when 5b starts |
| D13 | Proposals for the built-in `dev` | The first one applied makes a copy that becomes the default |
| D14 | Build order | The table under Phases |

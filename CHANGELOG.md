# Changelog

All notable changes to this project will be documented in this file.

The format is based on Keep a Changelog and the project follows Semantic Versioning.

## [Unreleased]

### Added

- **Send now in chat.** While a reply is being written, **Send now** (or ⌘/Ctrl+Enter) stops it and sends what you typed at once; plain Enter still queues it for after the reply. Works in the workbench chat, focus chats and the phone app's chats.
- **Delegated screen checks can run in a regular Aside window, as an opt-in.** Aside only runs `--incognito` checks in an incognito window already open in the profile, so with none open every check fell through and the task waited. A task can now ask for the profile's regular, signed-in window: `e2e_window: regular` on `POST /v1/focus/pipelines` and `POST /v1/focus/queue` (needs `"e2e": "auto"`), the New task screen's "Use a regular Aside window (signed-in browser)" box, or `tars task start --e2e-window regular`. Admin at this computer only; a phone gets 403; never read from `.tars` or config. The incognito window stays the default. Such checks are marked `window: regular`, recorded in the automation audit (`focus_e2e_regular_window`), and shown by `tars task status` and the task screen.

### Changed

- **With the board input on, the focus board is two columns, as the board-input wireframe drew it.** Phase 4 added the input line on top of the old board, which left the board as crowded as before. With `focus.main_enabled` on (off by default; off, the board is unchanged), the left column is the input, one line per unfinished task (state dot, title without markdown, stage, engine, PR, one badge), one folded line for finished work, chats, the queue and search ("Finished today N · Chats N · Queue N"), and the board conversation: this tab's rule answers and the board chat's transcript, oldest first, the newest six shown. The right column stacks every critical stop over the selected task: its stages, engine, PR, an archive/delete menu and **Open task**. A card click selects; it never leaves the board. The head keeps Settings and folds the other tools into a More menu. The focus list item gains `engine` (the task's engine ref, else its execution tier; absent is Auto). The first run keeps its illustrated welcome.
- **Focus verifications on one computer run one at a time.** On 2026-12-13 three tasks ran `make console-e2e` side by side: a suite that takes 13.6 minutes alone took 16.9, 22.4 and 40.8 minutes, ran past the 15-minute command limit and opened fix turns for code that was fine. A pipeline's whole verification (verify commands, end-to-end setup, goals and teardown) now takes a machine-wide slot first and waits its turn, in order, when none is free. The new setting `focus.max_verifying` (1 to 4, default 1; `TARS_FOCUS_MAX_VERIFYING`) sets how many run at once. Waiting happens before any command starts, so it never counts against a command's time limit, and it is never a verification result. Cancelling, stopping and shutting down end the wait and hold nothing. The pipeline shows the wait as `verify_waiting {since, behind, outside}` in its JSON and list item, `tars task status` prints `verify: waiting to verify since … (N ahead)`, `tars task watch` adds `verify=waiting(…)`, and the console's progress line says it in English and Korean.
- **`make console-e2e` and `npm run test:e2e` take a machine-wide lock.** `frontend/console/scripts/e2e-lock.mjs` holds a lock folder (`<temp>/tars-console-e2e.lock`, or `TARS_E2E_LOCK_DIR`) and prints `waiting for another console-e2e run (pid …)` while another run holds it. A lock whose process is gone is taken over. TARS's focus verifications hold the same lock and pass their holder (`TARS_E2E_LOCK_HOLDER`) to their commands, so a `make console-e2e` inside a verification never waits on its own lock, and an agent's or a person's own run waits for the verification. A bare `npx playwright test` takes no lock.
- **"No incognito window" says so.** When Aside refuses a check because the profile has no incognito window open, the check is incomplete with the fixed reason "Aside has no incognito window open in this profile" instead of Aside's message, which named the account.

### Fixed

- **The two-column focus board's loose ends from its review.** With `focus.main_enabled` on:
  - **Conversation.** It now follows the board chat whoever asked: a reload in the middle of an answer, or a question from another tab, shows under its own line as it is answered. A line sent before the transcript has loaded waits for it. A question that could not be sent stays in the conversation with the reason. **Show only the latest** folds it back, and screen readers announce it (`role="log"`).
  - **Task titles.** Cards drop list, quote, task-box and emphasis marks from a title.
  - **Fold line.** The queue count includes queue entries that failed to start, and a search that matched only unfinished tasks says they are on the cards.
  - **Detail panel.** It says when it cannot read a task and offers **Try again**. It reads the task only when its list item changes.
  - **Right column.** It scrolls on its own instead of running past the window.
  - **⋯ menus.** They close on Escape and on a click outside, the arrow keys move through their items, and the head's menu keeps one line per item on narrow windows.

- **Aside delegated checks run again.** TARS passed the 10-minute limit to `aside exec` as `--timeout 10m0s`, which Aside refuses (exit 2: "Use a duration like 30s, 5m, or 1h"), so every Aside check failed before it started, was retried twice and fell through to the Claude-in-Chrome checker. The limit is now written in one unit Aside takes (`10m`; whole hours as `Nh`, whole minutes as `Nm`, else seconds rounded up). When Aside exits 2 with no verdict, the check is incomplete with the reason "the checker refused its arguments" followed by Aside's first error line, so a wrong argument shows up as one.

## [0.79.0] - 2026-12-13

### Added

- **Focus board input (opt-in, `focus.main_enabled`).** A line above the focus board answers status questions from the board itself, points a bare "yes" or "stop" at the tasks' own buttons, sends plain questions to one folderless focus chat without touching any task's turn, and turns a request for work into a New task draft. A task drafted there is held in plan mode until its plan is approved, and held again if that approved plan is taken back. The question chat is one per server, shared by every browser and replaced when it is archived or deleted. With the setting off, the board is unchanged.
- **Opt-in limit handoff (`focus.limit_handoff.enabled`, off by default).** An Auto focus task in goal mode that hits its subscription's usage limit continues once on another subscription its project allowed, from the task's recorded facts. Otherwise it waits for the reset and says why it was not handed over. The stuck-task engine switch and the limit handoff share one automatic switch per task. Focus settings have the switch.
- **The focus console can choose an engine for one task.** Pick it on the New task screen, or switch it on a task's screen at the next stage, with consent before another company gets the work. Focus settings set the default engines for new tasks and chats.
- **Development memory answers "why did we…?"** from a person's own words on focus tasks, quoting where they wrote it, or says the decision has no recorded reason; it never makes one up. Approving a focus plan takes an optional reason, which the agent gets and memory keeps as yours. The memory screen marks your own words "person", opens the task a memory came from, and has an **Ask why** box.
- **Engine survey.** `docs/llm-providers.md` describes the Claude Code, Codex and Antigravity CLIs as installed: sign-in, subscription use, cancel, approvals, limit signals and plan mode.

### Changed

- **After a restart, a memory whose code has changed since is marked "needs a re-check"** and kept out of the first turn until the code matches it again.
- **When session cleanup removes an old focus task, development memory keeps the words you wrote in it** and marks the source "task removed" with the date. Deleting or editing a task yourself still takes them back.

### Fixed

- **After a focus task is handed to another engine, messages you type in it go to the engine working on it now**, never to the one it left; the task screen says which.
- **The console e2e test for an iPhone alert link no longer hangs in its cleanup** when a proxied request is dropped as the test ends. It had been failing CI on unrelated pull requests.
- **A browser check that never reached the page no longer counts as a failure of the app.** When the end-to-end checker could not open the app (Claude in Chrome with no extension connected, say), it used to explain in prose and print no verdict. That was read as a failed check, so goal mode opened fix turns for code nobody had looked at, until the review blocked. The check prompt now offers a third answer, `VERDICT: UNABLE: <why>`, which counts as incomplete. It is only for a checker that could not reach or drive a browser at all: a page the browser tried to load and could not (connection refused, timeout, error page) is still a `FAIL`. A Claude-in-Chrome run that never loaded the start URL's origin is also incomplete, whatever it answered, unless it answered PASS. Incomplete checks are retried, handed to the next checker, and then stop the review as before. A `FAIL` after the page was opened is still a failure. For Aside, only the `UNABLE` line counts, because its steps are free text.

## [0.78.0] - 2026-12-13

### Added

- **Focus tasks and focus chats can run on a chosen engine.** An engine is a provider connection plus a model, referred to as `<alias>:<model>`. Every tier binding is one, and the new optional `llm.engines` list (`TARS_LLM_ENGINES_JSON`) registers more. `GET /v1/focus/engines` lists them, says whether each can be used and why not, and shows the role defaults. `POST /v1/focus/pipelines` and `POST /v1/focus/chats` take `engine` (a ref or `auto`); empty means the new role defaults `focus.engine_defaults.dev` / `.chat`, and an empty default means Auto, which keeps them on the tiers as before. An unregistered or unusable engine is refused, never replaced by another. Every engine switch is recorded with its from/to engine, reason and generation. Choosing an engine is admin at the desk only; a phone gets 403. Pipelines without an engine are unchanged.
- **A focus task can be handed to another engine from its screen.** The switch waits for the current stage to end (`POST /v1/focus/pipelines/{id}/engine`, cancel with `…/engine/cancel`). Handing it to another company asks first and names what is sent. The next engine starts a fresh conversation from the task's recorded facts (goal, approved plan, the person's notes, failures and the checks still to pass), never from another vendor's session.
- **A task proposed from the board waits in plan mode until its plan is approved.** `POST /v1/focus/board/tasks` (admin only) then runs it in goal mode with critical stops; a repeated request id opens the same task instead of a second one.
- **Development memory learns from focus tasks (when it is on).** When a task ends or stops, what you wrote to it (the note given with an approval, gate notes, instructions, answers and findings you added) becomes a confirmed memory marked as yours, and the approved plan becomes a candidate. A corrected or deleted source takes its memory back. The plan gate's approve now passes your note to the agent.
- **Focus tasks can be archived and deleted, with what they left behind.** A task on the focus board now has **Archive** and **Delete** (on the row, and in the pipeline screen's ⋯ menu). Both first show a plan from the server: the task's worktree, its local branches (`tars/session-<id>` and its PR's head), its PR's remote branch, its temporary hook and push-mark folders and its artifacts. Each item can be unticked. The plan also warns about anything that would be lost: a task still working, uncommitted changes, unpushed commits, an open PR. A task that is still working is stopped first, and only once the person ticks that. Protected branches (`main`, `master`, the default branch), branches another task uses, a branch checked out elsewhere and an open PR's remote branch are never removed. Archived tasks leave the board and can be restored from **Archived tasks**; deleting also removes the conversation. Routes: `GET /v1/focus/pipelines/{id}/cleanup-plan`, `POST …/archive|delete|unarchive` (admin only, never from a phone). Acting needs the plan's token, so nothing is removed that was not shown. `GET /v1/focus/pipelines` leaves archived tasks out (`?archived=1` lists them).
- **The `focus_tasks` chat tool** lists, archives, restores and deletes focus tasks through the same plan and token. It is registered only on the main session and focus chats, never on a task's own session, and counts as a high-risk tool, so permission rules ask before it runs.

### Changed

- **Focus tasks that open a pull request now get their own worktree by default.** On 2026-12-13 a goal-mode task ran directly in the developer's own checkout, on `main`, and left more than 15 uncommitted files there. Three things caused it: `POST /v1/focus/pipelines` treated a missing `isolate` as "not isolated", the console's New task screen sent `false` by default, and a paired phone never sent the field at all.
  - `isolate` now has three states. Left out, the server decides: the task gets a worktree when its folder is in a git repository with at least one commit and its template has a `pr` stage. An explicit `true` or `false` is used as given. `POST /v1/focus/queue` follows the same rule when it opens the task.
  - Release pipelines, easy-mode projects and `tars task start` behave as before. `carry` still requires an explicit `isolate: true`.
  - The creation response and the pipeline say who decided, as `isolation: auto|explicit`, and `tars task status` prints it.
  - A phone that sends `isolate: false` gets 403: a task started from the phone runs while nobody is at the desk.
  - The New task screen's checkbox shows the server's default for the chosen folder and template, and the request carries `isolate` only if the person changes the box. When unchecked, the screen says the task will work in the folder directly.
  - A goal-mode task with a `pr` stage that was explicitly told not to isolate gets one notice card when its folder is on the default branch or has uncommitted changes. The card states the facts; creation is not refused.

- **Debug logging no longer writes what a model is sent and answers.** At debug level the HTTP providers (anthropic, openai-compatible, openai-codex, gemini-native) used to log every request, response and stream payload, plus each streamed piece of the answer. That put conversations, file contents and the person's own words into the log, redacted only for secret-shaped strings. They now log only metadata: provider, status and length. The text goes into the log only when the owner turns on the new `llm.log_payloads` setting (env `TARS_LLM_LOG_PAYLOADS`). It is off by default and off when absent. Even then the text is redacted and length-capped, and written only at debug level. `tars doctor` and the server's start-up log warn when the setting is on.
- **Bot drafting works with debug logging on.** Drafting (`POST /v1/admin/bots/draft`) is now refused with `draft_would_be_logged` only when `llm.log_payloads` is on and the log level is debug. With debug alone, drafting works on every decision-only provider.
- **The console's CI test list no longer causes merge conflicts.** `npm run test:ci` reads its files from `frontend/console/tests/ci-tests.txt` instead of one long line in `package.json`. The file has one path per line in sorted order, so two branches that each add a test change different lines. The new runner `scripts/test-ci.mjs` refuses a list with a missing file, a path listed twice, a path outside `tests/` or a line out of order. The same tests run as before; a test that is not listed still stays out of CI.

### Fixed

- **`pulse.enabled: false` and `reflection.enabled: false` now turn them off.** Both default to on, and the config loader dropped an explicit `false` from the config file, so pulse and reflection kept running. That held for the YAML and for Settings, which writes the file. Environment variables (`TARS_PULSE_ENABLED`, `TARS_REFLECTION_ENABLED`) already worked. The console e2e server relied on this setting, so its pulse read the developer's real disk: on a nearly full disk it raised a critical alert, and `companion-events` failed only on that machine. A new e2e spec checks that both are off on the test server.
- **Opening a task that was stopped or archived before its first turn no longer starts it.** The pipeline screen used to send the goal as the first turn whenever it found an empty transcript.
- **Development memory on Windows no longer fails when two writers meet.** After one writer released the memory lock, Windows keeps the file in a delete-pending state for a moment. The next writer's attempt to create it got "Access is denied" and failed. On Windows that error now counts as "still held", and the writer waits for the lock as usual.

## [0.77.1] - 2026-12-13

### Fixed

- **Waiting on durable work no longer gives the wrong answer when a read is slow.** Two timing bugs made the work ledger tests flaky, and the API answered wrongly under the same conditions:
  - `GET /v1/work/works/{id}/wait` against a scheduler that had already shut down answered `202` ("still running") instead of an error. This happened whenever reading the work took longer than the wait's timeout. `Scheduler.Wait` now reports a closed scheduler first, before it reads anything.
  - When the wait's deadline passed while it was reading a work that had already finished (for example one just cancelled), the route answered `202 {"terminal": false}` without looking at the state it had read. It now answers `200` with the finished work, and `202` only when the work is really still running.
  - A durable subagent flow with `wait_for_completion` had the same problem: it told the model the work "continues in the durable scheduler" when the flow had already finished. It now reads the work once more and returns the flow's result.
- **`antigravity-acp`: a settings directory of its own now also leaves out the person's MCP servers and `GEMINI.md`.** agy reads MCP servers from `~/.gemini/config/mcp_config.json`, which `--cli_dir_name` does not cover, so with `ProviderOptions.AntigravitySettingsDir` set agy still started them. A caller serving its own copy of the same server got two to choose from, and the agent tried a shell command to tell them apart; the refusal ended the turn with no reply. agy now also gets `--gemini-dir ~/.gemini/<name>`. The sign-in is in the system keyring and still works; conversations and logs move to that directory.

## [0.77.0] - 2026-12-13

### Added

- **Observatory console.** Start a task with **N** or a chat with **C** on the Focus board. Switching between the two editors keeps both drafts until you close them or leave the board.
- Search tasks by title, goal or PR number, including earlier work. Critical decisions and live totals stay visible during a search.
- Move directly between releases, templates, memory and settings. Settings shortcuts take keyboard focus to the selected section.

- **Development memory, phase 6: Gemini CLI chats as a third source (off by default), and the decision record.**
  - **Gemini CLI.** With `dev_memory.sources.gemini` on, development memory also reads the Gemini CLI's chat files (`~/.gemini/tmp/*/chats/session-*.json`). The switch is off even when development memory is on; it is on the Memory screen (**Gemini CLI**) and in `tars memory dev status`, and `scan --dry-run` lists the source only when it is on.
    - A chat file records only a hash of the folder the CLI started in, so only sessions started at a target repository's top level are read.
    - Their text goes only to a `gemini` or `gemini-native` tier (the same-vendor rule), else nothing is sent.
    - Because the CLI rewrites a chat file whole, its read position is a count of messages tied to the session.
    - The older `logs.json` (prompts only) is not read.
  - **Antigravity CLI conversations are not read.** They are SQLite files with undocumented protobuf turns, and TARS's own `agy` runs cannot be told from yours.
  - **The decision record.** `docs/decisions/focus-first-autonomy.md` §8 now records what was built and decided (M1–M13): the four layers, the quote check, Go-decided confirmation, selection and ageing, the same-vendor rule, the nightly cap, forgetting, promote to rule, and what development memory does not do. §7b lists `memory:<id>` evidence, and §9 lists development memory as core.
- **Development memory, phase 5: a Memory screen, "Promote to rule", and memory as template evidence (off by default).** The focus board's new **Memory** (**기억**) button opens `/console/focus/memory`. It shows switches for development memory and each source (Claude Code, Codex), with one line saying what is read (your own sessions in the target repositories), where it goes (only to the same vendor's model) and when (nightly). Saving writes `dev_memory.*` to the config file and says when TARS must restart; it never restarts by itself. Below that are the last run's counts, a repository picker (the target repositories and **Developer**), and the confirmed memories: kind, text, *N sessions · last MM-DD*, a stale mark, sources shown as plain text, **Pin**, **Forget** (asks first; it cannot be undone) and **Promote to rule**. Candidates are folded below, each with **Pin**. Promoting opens a development task in the repository, through the same opener as harness proposals, with goal mode off: it adds the memory as one line to the right section of `CLAUDE.md` (or `AGENTS.md` when there is no `CLAUDE.md`), quotes the memory's sources as the reason, and changes nothing else. The memory shows **Promotion open** with a link, and cannot be promoted twice while that task runs. When the task's pull request merges, the memory is marked in the repository and is no longer put on first turns. Template revision proposals can cite the repository's confirmed `pitfall` and `convention` memories as `memory:<id>` evidence. They are only offered when the proposing model is the same vendor as the memory's text, and an id that is no longer stored when the reply is checked does not count. Routes (admin only, never on a phone): `GET /v1/focus/memory`, `GET /v1/focus/memory/items?repo=&all=`, `PATCH`/`DELETE /v1/focus/memory/items/{id}` and `POST …/{id}/promote`, `PUT /v1/focus/memory/settings`. With memory off, prompts, pipelines and template evidence files are unchanged.
- **Development memory, phase 4: confirmed memory on the first turn (off by default).** With `dev_memory.enabled` on, the first turn of a focus pipeline (its plan stage), of each bot's own conversation in a pipeline, and of a focus chat with a folder in a repository gets one `<repo-memory repo="…" notes="N" developer="M">` block in its turn context — never the system prompt or the stored message. It holds that repository's confirmed memories and the confirmed developer memories, one line each (`- [kind] text (sessions N, last MM-DD)`, or `(repos N)` for a developer memory), ordered by kind (pitfall, convention, decision, preference, fact), then distinct sessions, then last seen, stale ones last, cut at 1,500 characters on whole lines, and a closing line asking the model to follow them unless the task says otherwise and to say so when one looks wrong. Go picks them: no model, no embeddings. The repository is the git top level of the session's folder (an isolated session's source checkout). A later turn, a resumed claude-code-cli turn and a repository with no confirmed memory get nothing, and with it off every prompt and pipeline file is exactly as before. The pipeline records the ids once as `memory_used`; the plan stage shows **Memory: N notes used** (**기억 N개 사용**), which opens the notes through the new read-only `GET /v1/focus/pipelines/{id}/memory` (user and phone roles; only the ids that pipeline recorded and that are still stored).

### Changed

- The console now uses a midnight palette, lavender controls and a new illustrated welcome screen. The layout adapts to narrow screens and gives more room to ongoing work.

### Security

- **Development tools moved off vulnerable dependencies.** The mobile shell's Capacitor packages (`@capacitor/cli`, `@capacitor/core`, `@capacitor/ios`, and the iOS `capacitor-swift-pm` pin) are now 8.7.1, whose CLI uses `tar` 8 instead of 7.5.23 and so closes 19 node-tar advisories (path escapes through symlinks and PAX header parsing, memory exhaustion). The `tools` module's `github.com/klauspost/compress`, pulled in by gitleaks, is now 1.20.2, which fixes a zstd panic on two-block frames (GHSA-fpmh-frq8-7rj8). Neither package is part of the `tars` binary or the app bundle.

## [0.76.0] - 2026-12-12

### Added

- **Development memory, phase 3: notes become confirmed memories (off by default).** Right after extraction, in the same nightly run (and in `tars memory dev run --once`), each repository's new notes are grouped into memories in `<workspace>/_shared/dev-memory/<repo>/memory.json` (id, kind, text, state, pinned, stale, sources `{note_id, tool, session_id, session_end, quote}`, first/last seen, confirmed at). For each note a model is asked once, decision-only and under the same vendor rule, whether it says the same thing as one of up to 40 memories of the same kind in that repository whose text came from the same tool (so no session-derived text goes to another vendor) (`{"match":"<id>"}` or `{"match":null}`). There is no call when the repository has no memory of that kind yet. An id that was not sent counts as no match, and a broken reply or a tool attempt leaves the note for the next run. These calls share `dev_memory.daily_calls` and the backoff. Everything else Go decides. A memory is **confirmed** once at least `dev_memory.confirm_sessions` (2) distinct sessions are behind it, or when it is pinned; several notes from one session count once. A match keeps the memory's text unless the new note comes from a later session. A candidate not seen for 30 days (counted from when its notes were extracted, not when their sessions ended) is removed with its notes; a confirmed memory is never removed by age, but after 90 days it is marked stale. A confirmed `preference` is compared once with developer memory (`_developer/memory.json`, linked back to the repository memories) and is confirmed there once 2 repositories share it. `tars memory dev list [--repo <path>] [--all] [--json]` shows memories (never quotes), `tars memory dev pin <id>` pins and confirms, and `tars memory dev forget <id>` removes a memory and its notes for good, adding their fingerprints to `forgotten.json` so they are never made again. Writers share a lock (`memory.lock`). Run records add matched, new, confirmed, removed by age, stale and promoted counts, and `tars memory dev status` and `tars doctor` show confirmed and candidate counts per repository. Nothing is added to any turn yet.
- **The first run on a Windows server.** The install step shows Claude Code's PowerShell installer (`irm https://claude.ai/install.ps1 | iex`) and the GitHub step `winget install --id GitHub.cli --source winget`, each command labeled with the shell it is for (**PowerShell** or **Terminal**). The sign-in step shows `claude` to run by hand: the sign-in window still opens only on macOS. The commands follow the computer TARS runs on, not the one showing the page: `GET /v1/easy/readiness` now says the server's `os`.
- **Development memory, phase 2: nightly note candidates (off by default).** With `dev_memory.enabled` on, the nightly reflection run (02:00–05:00) sends each new session that phase 1 keeps, reduced and redacted, once to a model, decision-only (no tools, no resume, no saved session), and keeps the notes it writes: `{kind, text, quote, scope}`, at most 6, kind `pitfall`/`convention`/`decision`/`preference`/`fact`. A session goes only to a model of the vendor it already went to: Claude Code sessions to an `anthropic` or `claude-code-cli` tier, Codex sessions to `openai-codex` or `openai` with no custom base URL — the new `dev_memory` role's tier (light by default) first, then the chat tier; otherwise the source is skipped (`no_matching_model`) and nothing is sent. Go keeps a note only when its kind and scope are known, its text is 1–200 characters, its quote is 20–300 characters and really appears in the text that was sent (whitespace runs aside), and it is not on the forgotten list (`<workspace>/_shared/dev-memory/forgotten.json`, written by a later phase). Kept notes go to `<workspace>/_shared/dev-memory/<repo>/notes.jsonl` (id, kind, text, quote, scope, tool, session id, session end, extracted at; pruned after 30 days). A broken reply, unknown keys or a tool attempt is a failed call: the file keeps its read position and is retried the next night, never twice in one night; consecutive failures back off 5 minutes, doubling to 60. `dev_memory.daily_calls` (40) caps calls a day and leaves the rest for the next night. Each run appends counts only to `runs.jsonl`. `tars memory dev run --once` runs it now (same rules and cap; it stops at a backoff instead of waiting), `tars memory dev status` prints the last run, and `tars doctor` has a dev memory line. Nothing is added to any turn yet.
- **`pkg/llm`: a new `antigravity-acp` provider drives `agy` over the Agent Client Protocol.** Same CLI and Google sign-in as `antigravity-cli`, but through `agy acp`, so a caller can give the session its own MCP servers (`ChatOptions.ClaudeCodeMCPServers`), answer every permission request (`ChatOptions.ClaudeCodePermissionHandler`; with none, every request is refused) and start agy on a settings directory of its own so the person's "always proceed" rules and MCP servers do not apply (`ProviderOptions.AntigravitySettingsDir`). Sessions resume, tool calls are reported live, and `ListAntigravityModels` lists the account's models. agy's built-in tools can be refused but not removed. See `docs/llm-providers.md`.
- **A task made from a chat on the phone can ask for a visual plan.** The **Make a task** sheet has the same **Show a picture of the plan** switch as the **+ New** tab, with the same rule: turning it on turns **Finish by itself** off.
- **Development memory, phase 1: reading your own coding-agent logs (off by default).** The new package `internal/devmemory` reads Claude Code logs (`$CLAUDE_CONFIG_DIR/projects/*/*.jsonl`, else `~/.claude/projects`) and Codex logs (`~/.codex/sessions/**/*.jsonl`, or `$CODEX_HOME/sessions`) from a saved byte position. It turns them into plain sessions: tool, id, folder, branch, start and end, and the user, assistant and tool entries in order. It skips what TARS ran itself (`claude -p` lines, `codex exec` sessions, and sessions in TARS's session worktrees or a temporary folder), sidechain lines, unknown line types and fields, and a last line still being written. A file it cannot read is counted, never fatal. Only sessions in a target repository are read further. A target is the git top level of a folder where a focus pipeline ran, or a folder in `dev_memory.repos`. The kept sessions are reduced for a later phase: user messages, assistant text and tool names stay; a failed tool keeps the first and last 5 lines of its output; tool output such as file contents is dropped. Everything passes `secrets.RedactText`, and each session is capped at 24,000 characters, keeping the start and the end. Sessions with fewer than 4 user messages are skipped. On the first read of a log, only sessions from the last `dev_memory.backfill_days` (14) are read. Read positions (path, offset and a hash of the first 4 KB, so a replaced file is read from the start) go to `<workspace>/_shared/dev-memory/cursors.json`, written atomically and only by a real scan. No log text is copied. `tars memory dev scan --dry-run [--json]` prints, per source and per repository, how many sessions and characters would be sent, and why the rest were skipped (`tars_run`, `not_target`, `too_short`, `too_old`, `unreadable`). It prints no message text, writes nothing and calls no model. `tars memory dev status` shows whether it is on, the sources, the target repositories and the number of read positions. Config: `dev_memory.enabled` (false), `dev_memory.sources.claude_code` and `.codex` (true), `dev_memory.repos`, `dev_memory.backfill_days` (14). Nothing calls a model or changes a turn yet.
- **`tars task start --visual-plan wireframe|diagram`.** A task handed off from the command line can ask for its plan as a picture too. Without `--goal-mode` the task then waits for approval of the plan and runs by itself after it; with `--goal-mode on` it runs straight through and says the plan is approved unseen.
- **Visual plan from the phone.** The app's **+ New** tab has a **Show a picture of the plan** switch (wireframe or diagram, preselected from the template) on a computer that supports it. Turning it on turns **Finish by itself** off, so the plan waits for approval with its picture; the demo desk answers it too.
- **A new install is walked through its first run.** The desktop app now starts the server by itself when nothing answers (once per launch; `-autostart=false` turns it off), and its start page, in English and Korean, says what is happening. When the start fails it says why in one line (the `tars` program was not found, the start command failed, or no answer came in time) with **Try again** and the command's output under **Details**. The focus board's setup is now four steps: choose an AI, install its program, sign in, and GitHub, which is optional and can wait (**Later**). Each step moves on by itself when the server sees it done (checked every 5 seconds). The install step shows the one line to paste, the sign-in step opens Claude Code's own sign-in window, and the GitHub step says whether `gh` is missing or signed out. A board with nothing on it then shows a card with two ways to start: hand over a first task, or ask in a chat first. `GET /v1/focus/readiness?fresh=1` reads the checks again within 5 seconds instead of 2 minutes.
- **Visual plan: see a task's plan as a picture before approving it.** New task has a **Visual plan** checkbox, off by default, with two kinds: **Wireframe** (rough sketches of the screens the work changes, preselected for development templates) and **Diagram** (a Mermaid diagram of how the work fits together, preselected for the rest). The plan gate card shows the picture; a wireframe of work that changes no screen falls back to a diagram. Turning it on moves **Run to the end** to **I approve the plan**, so the picture is seen before work starts. API: `visual_plan: wireframe|diagram` on `POST /v1/focus/pipelines`. The picture is only shown: checks stay the plan's verify commands.

### Changed

- **New task opens light.** The form's first view is the folder (recent folders and **Browse…**), the goal and **Start task**. More folders, the template, worktree isolation, **How much it decides by itself** and every opt-in fold under one **More options** line that says what Start will do (for example *Development · Run to the end*, plus how many options were changed). It opens by itself when an option is changed or something inside keeps Start disabled, and remembers per browser whether you keep it open. Starting without opening it sends the same request as before.

### Fixed

- **A read-only chat also lists sessions and reads a session's history without asking.** The session tool's `list` and `history` used the store's normal reads, which save a normalized session index and create (or move) a session's artifact folder. They now read through `session.Store.ListReadOnly` and `GetReadOnly`, which return the same normalized records and write nothing; `List` and `Get` keep saving and migrating as before. With that, both actions join the read actions allowed without asking. `session runs` still asks, because it can also cancel a run.
- **A read-only chat also lists schedules, tasks and system-prompt files without asking.** The same per-call rule as the memory search now covers the read actions of TARS's other multi-action tools on Claude Code: `cron` list, get and runs; `tasks` plan_get and list; `workspace` list and get; `session` status and agents. Each was checked to change nothing. `session` list and history stay asked about (reading a session can rewrite the session index and create its folder), and so does `session` runs (it also cancels runs). Every write action is asked about (or refused) as before.
- **A read-only chat searches memory without asking.** On Claude Code, TARS's `memory` tool saves, searches and gets under one name, so it was never marked read-only and plan mode asked about every call: a new read-only chat stopped on an approval to search memory. The server now decides per call: a `memory` search or get on the run's own TARS tool bridge is allowed, in the console and in the approval queue alike; a save is asked about (or refused) exactly as before.
- **A visual plan's wireframe shows every part, with the words the screen shows.** The plan gate clipped a sketch after about six parts, and the planner sometimes wrote a description into a button's label; the sketch now grows with its parts and the plan is asked for short on-screen labels.
- **A new chat no longer waits silently for an approval nobody can give.** A focus chat's first turn is sent by the server, so a tool call its mode asks about (a memory search in a read-only chat, for one) waits in the approval queue, and the chat screen did not show that queue: with "Show all screens" off there was nowhere to answer, and the chat read "writing" until the question expired 30 minutes later. The chat screen now shows the waiting call with **Approve** and **Reject**.
- **Choosing Claude Code on a computer without it no longer leaves a console where every request fails.** The server started without its engine and answered only the setup routes, while `/v1/healthz` said nothing was left to set up, so the board opened and every request was a 503. `/v1/healthz` now says `setup_only: true` whenever the server runs without an engine, the readiness routes answer in that state, and the setup screen shows the install step and starts the server again, once, when the program is there.

## [0.75.0] - 2026-12-12

### Added

- **Focus chats: a plain chat on the focus board.** A chat is a board item with no stages, template, gate, check or goal mode. It reads by default (plan permission mode) and **edit** lets it ask before changing files. The board has a **Chats** group and a **New chat** sheet, and `/console/focus/chat/<id>` shows the conversation. API: `GET|POST /v1/focus/chats`, `GET|PATCH|DELETE /v1/focus/chats/{id}`, `…/seen`, `…/history`, `…/draft-task`. **Make a task** drafts a goal and background from the chat in one read-only turn, then starts a task with `from_chat`; the chat stays open with a card per task. A reply is only an unread dot, never a Telegram message (#1519, #1521, #1522).
- **A paired phone reaches focus chats.** The phone's Tasks tab has a **Chats** group (unread dot, last message, desk name), **+ New** switches between task and chat, and the chat screen streams, cancels and answers permissions (once, for this chat or deny; never always-allow or a mode change). **Make a task** works from the phone. `GET /v1/focus/events` names a changed chat. The old one-per-device phone chat is moved into focus chats once at server start, and the older `/v1/remote/chat/*` routes keep working (#1520, #1523, #1524).
- **A task sent from the phone can finish by itself.** The phone's **+ New** sheet has a **Finish by itself (goal mode)** switch, on by default, with one line under it: it goes on without asking, and stops and tells you only for a critical stop. The desk now accepts `goal_mode` (and `goal_max_pushes`) from a paired phone's `POST /v1/focus/pipelines` when the task's folder and every extra folder are registered for phones, and always turns critical stops on for such a task; the phone cannot turn them off. The automation audit `focus_goal_mode` records `by: phone` for it. The switch shows only on a desk that says it takes goal mode (`GET /v1/focus/folders` answers `goal_mode: true`). If an older desk refuses goal mode, the phone sends the task again without it and says the computer will wait for approval of the plan. A phone still cannot turn goal mode on for an existing task, start one in goal mode only after the plan, or send e2e checks, a release, a harness proposal, verify promotion, pinned check commands, a tier, an execution tier or a second opinion. The last two were not refused before and now are. The demo desk runs the same flow: a goal-mode task goes from plan to merged without asking the phone, and each answer is recorded as goal mode's.
- **claude-code-cli turns are refused Bash file edits.** The guidance added in #1502 was not enough: a resumed Opus focus build turn still made 25 Bash calls, each starting with `cd` into the folder it already ran in, with 6 python heredoc edits and 9 `sed` calls. Every claude-code-cli call that can use file tools now gets a Claude Code `PreToolUse` hook on Bash in its own `--settings` file. The hook runs TARS's hidden `tars claude-hook bash`. It refuses `sed -i` and `perl -i`, writing a file with `cat`, `tee`, `echo` or `printf` through a heredoc or redirect, and inline `python`, `perl`, `node` or `ruby` scripts that open a file for writing, and tells the model to use Edit or Write. It also refuses a command that starts with a `cd` into its own working directory, and says to run the rest without it. Heredocs that feed a command (`git commit -F -`, `gh pr create --body-file -`, `psql`), redirects to `/dev/null` or temporary paths, and build, test and git commands go through, and so does anything it cannot read. Commands are read with a shell parser (`internal/bashedithook`). It is a guardrail for tool choice, not a security boundary. Decision-only calls get no hook, and nothing is written to `~/.claude`. `llm.claude_code_cli.file_edit_hook: false` turns it off.
- **`tars task watch` follows every task in one place.** It prints one line per task that is running, blocked or stopped: id, phase, stage, gate, goal mode, the critical stop it is held at (kind and reason), the pull request (number and state) and its CI (passed and pending counts, failing check names). Then it waits for the server's focus events (and reads every 30 seconds anyway) and prints, with the time, only the lines that changed, plus `<id>  gone` once when a task leaves. It reads only what the server recorded: it runs no `gh` and asks no model, and a fact the server does not have prints as `-`. `--all` includes finished tasks, `--json` prints one JSON object per line, `--once` prints the current lines and exits, and Ctrl-C stops it. A dropped event stream is opened again, and polling continues meanwhile.
- **A focus check after a fix runs last time's failures first.** When the last verification of a focus task failed, the next one first runs the commands that failed, in their order in the list. If one of them still fails, the verification stops there and the fix turn starts at once. The commands it did not reach are recorded as not run (`not_run`, reason `stopped_early`), never as passed, and the progress line says "not run (stopped early)". Only when they all pass does the rest of the list run. A verification passes only when every command ran and passed in it. A command that already passed on exactly the same working tree (`focusprobe.WorkTreeState`, kept in memory only after a failed verification) is not run again and records why (`reused: unchanged_tree`) — also on the retry of a blocked step, goal mode's usual retry. End-to-end goals and their setup and teardown always run. The first verification of a round runs every command, as before.
- **`tars task start --tier` and `--exec-tier`.** `--tier heavy|standard|light` runs every turn of the task, plan and review included, on that tier. It is stored as the task session's tier pin through the new `tier` field of `POST /v1/focus/pipelines` and `POST /v1/focus/queue`. Only an admin at this computer may send it, and a phone never can. `--exec-tier` sends the existing `exec_tier`.
- **A passed web-screen check leaves a script in the repository, and the next task runs only that script.** After a review round whose delegated end-to-end goals passed, the task owes one more turn: the implementation engine writes each new goal's checker steps down as a Playwright spec (when the repository has a `playwright.config`) or an `agent-browser` script, and lists it in `.tars/e2e-scripts.json` (`{"scripts":[{"goal","script","command"}]}`). The server keeps a script only when the file is new in the work tree, contains the goal's start address as plain text, and its command exits 0 when the server runs it once (`focuspipeline.AppendCheckByServer`, which only ever adds; the card is `end-to-end script added`). Otherwise a notice, `end-to-end script not left`, says why, and the stage goes on. After every script turn one more review round, not counted against the limit, reads the scripts in the diff, and is told to have any refused script and its list entry removed. Commands in the list run from the repository's top level, also when the task works in a subfolder. A task created later in the same repository reads that file like `.tars/verify.json`, but trusts an entry only when the server accepted that same script before (recorded when the task finishes, with a hash of the file as it ships, in the repository's harness library folder): a goal with such a script runs the script as a verify command whose exit code decides, and the checker runs only for goals without one. With neither Playwright nor agent-browser in the repository the checker's pass stands and the card says the script was not left. Tasks that do not use delegated end-to-end checks are unchanged. The pipeline screen shows both notices in English and Korean, and the template evidence lists a check that left no script.
- **Focus tasks check web screens with a separate checker, in a private window.** A task whose template changes a web screen (a pull request stage or `web_ui`) can ask for delegated end-to-end checks: `POST /v1/focus/pipelines` takes `e2e: "auto"`, and the server turns them on when such a checker is installed. New task asks for it by default (**Check web screens in a private browser**, which can be turned off). The plan writes `@Browser <local URL> <goal>` goals. After the shell checks pass, each goal runs in Aside's incognito window (`aside exec --incognito --json --permission guard`), or in Claude Code with Chrome when Aside is not installed, against loopback, `*.localhost` or `*.test` addresses only. Go reads the verdict from the fixed last line, `VERDICT: PASS` or `VERDICT: FAIL: <reason>`. A failed goal becomes a high-severity finding (source `e2e`) that carries the checker's steps, and goal mode fixes it. A checker that gives no verdict is never taken as a pass: it is tried twice more, then the next checker is tried, and then the step stops at a blocked gate with **Check again** and **Go on without the check**. In goal mode with critical stops, that is a C6 stop ("No checker gave an end-to-end verdict"). A passed check keeps its checker, steps and summary on the **end-to-end checks passed** card. `@App` goals and `e2e: true` still run through computer use, and tasks without delegated checks behave exactly as before. Template evidence adds `e2e_finding` and `e2e_no_verdict`.
- **The focus templates screen shows template proposals.** A **Proposals** section lists each waiting proposal with its stage text as a line diff and the evidence it cites, with **Apply**, **Edit and apply** and **Dismiss**, an auto-apply checkbox for your own templates, and **Roll back** on applied ones. Applying to a copy of a built-in template offers it as the default for new tasks; template rows mark the default and waiting proposals. Your own templates also get **Edit directly**, to change each stage's instructions by hand into a new version. New tasks now always name their template and preselect the default (`GET /v1/focus/templates` says which, as `default`).
- **Focus templates propose their own edits from evidence.** When a task ends with evidence about the template version it ran, Go decides whether a proposal is due: the evidence has facts, it ran the template's current version, it was not read before, and no proposal of that template is waiting. Only then is the `focus_harness` role asked one decision-only question. The server keeps an edit only when it changes one stage's `instructions` (or a review stage's `fix_instructions`) and nothing else, cites at least one evidence id, stays under 4000 bytes and was never proposed before, dismissed ones included. Your own words go to the model only when that role runs on the provider chat uses. `GET /v1/focus/templates/proposals` lists them; `POST …/proposals/{id}/apply` (optionally with your own text), `…/dismiss` and `…/rollback` decide them. Applying makes a new template version (reason `proposal`), and rolling back restores the version before it as a new one. A proposal about a built-in template is applied to its copy, `<id>-custom`, made on the first one, and `PUT /v1/focus/template-default` makes a template the one new tasks start from when they name none. `PUT /v1/focus/templates/{id}/auto-apply` lets one of your templates apply its proposals as they come, with one notification line. Running tasks keep the stages they copied. Proposals live in `_shared/focus-template-proposals.json`. Admin only, and not reachable from a phone.
- **The focus board shows the task queue, and New task goes through it.** The board's summary line adds *Running n/max* while the queue has work, a **Queue** section before the finished tasks lists the waiting tasks in their order with up/down, **Start now** (past the limit once) and **Remove**, and a task that could not start with its reason and **Try again**. A task the queue started that waits for a slot says so on its row. New task sends its task through the queue: with a slot free it starts as before (images included); with every slot busy the button reads **Add to queue**, the form says so, and a queued task starts later without images. A desk without the queue is used as before.
- **Focus tasks can wait in a queue, and at most a few run at once.** `POST /v1/focus/queue` takes the same body as creating a task. When a running slot is free and nothing waits ahead, the task starts at once; otherwise it waits in `<workspace>/_shared/focus-queue.json` and starts, with the server sending its first turn, when a slot frees. `focus.max_running` sets the number of slots (1 to 4, default 2). A queued task holds a slot while a turn or a check runs or is about to, and in goal mode between steps. It gives the slot up while it waits on its pull request or CI, is held at a critical stop, waits on you, rests on a usage limit or is done. When it needs a turn again and every slot is taken, it waits ahead of tasks still in the queue. While a queued task rests on a usage limit, no new task starts. Go decides all of this from the pipeline's facts; no model is asked. `GET /v1/focus/queue` lists the queue and the slots, `PATCH /v1/focus/queue/{id} {position}` reorders it, `DELETE` takes a task out and `POST …/{id}/start` starts one now past the limit. Changing the queue needs the admin token. The queue survives a restart. The task list's items carry `slot` for tasks the queue started. `tars task start --queue` queues a task from the CLI. Tasks created without the queue run exactly as before.
- **A focus task switches engines once before it stops on a step that keeps failing.** A task with critical stops in goal mode whose step fails the same way again, reaches its fix-round limit, retries without changing anything or spends its retry budget now switches to a second engine before the C4 stop. The step's next turns run on that engine in a new conversation. That conversation starts with the goal, the plan's tasks and checks, what failed and how many retries were spent. Nothing from the earlier conversation is carried over. When the step passes, the original engine takes the next stages. If the step fails again on the second engine, the task holds at C4 ("Fails on the second engine too"). A task switches at most once. The pipeline shows an **Engine switched** card. The switch is recorded as `engine_switched` on the pipeline, in the automation audit and in the template evidence. `focus.second_engine` picks the engine: empty means a `codex-cli` tier when Codex is installed and signed in, otherwise the same engine in a new conversation, on its heavy tier when the session runs another tier of that engine. A tier name picks that tier, and `off` never switches. Focus mode's settings can change it. Go picks the engine from configured facts and no model is asked. Tasks with bots and tasks without critical stops behave as before.
- **TARS reports the Codex CLI.** `tars doctor` has a `codex` line: installed or not, its version, and whether it is signed in. TARS asks `codex login status` and never reads Codex's credentials. A missing Codex is fine unless a provider uses it. `GET /v1/focus/readiness` adds `engines` with Codex's state (`ok`, `missing`, `signed_out`, `unknown`), apart from the checks a phone shows as problems. The setup wizard and the provider settings list `codex-cli`, and **Test connection** checks its sign-in and version.
- **Codex CLI is a provider: `codex-cli`.** A tier can name a provider of kind `codex-cli`, which runs the locally installed `codex` (`codex exec --json`) the way `claude-code-cli` runs `claude`. Codex keeps its own sign-in; TARS never reads it. Turns resume the same Codex thread (`codex exec resume`), and each call is charged its own share of the tokens Codex reports (Codex reports the thread's running total). Codex runs in its own `workspace-write` sandbox with network access on, so it can push and use `gh`; a plan turn runs read-only; TARS never lifts the sandbox. Name a model in the tier: the account decides which models answer. `CODEX_CLI_PATH`, `CODEX_CLI_TIMEOUT` (time without output, default 15 minutes) and `CODEX_CLI_NETWORK=off` override it. It cannot be used for decision-only roles (computer use, initiative), like antigravity-cli. `openai-codex` (the HTTP provider) is unchanged.
- **Focus templates keep their versions.** Every save of one of your templates records a version: a number, the time, why it was made and a hash of its content. Old versions are kept under `focus-templates/.versions/<id>/` and a template can go back to one; going back makes a new version from the old content, so nothing is erased. A focus task now records the template and version it started from (`template_version` on the pipeline). A built-in template records the hash of the copy in the binary as version 0 and still cannot be edited. A template file changed by hand or installed from the TARS Hub is recorded as a new version the next time a task starts from it; the file itself is not rewritten. Routes: `GET /v1/focus/templates/{id}/versions` and `POST /v1/focus/templates/{id}/versions/{n}/restore` (admin); the template list carries `versions`.
- **Every ended focus task leaves evidence for its template version.** When a task is merged, finishes, is stopped or goal mode gives it back, the server writes `_shared/focus-template-evidence/<template>/<session>.json`: the template version it ran, how it ended, retries and failures per stage, repeated failures, critical stops, decisions a person took back, words a person added (clipped and with secrets removed), findings a person added and CI checks that failed. Go builds it from the pipeline; no model is asked. The templates screen has a **Versions** panel on each template that lists its versions with the number of ended tasks, the mean retries and the critical stops for each, and can go back to an earlier version; the list shows each template's current version.
- **The focus pipeline screen lists what TARS decided.** Every card goal mode decided on the task, newest first, with its time, its decision and the fixed rule goal mode applied (gates approved, a blocked step retried, findings fixed unless low, the agent's own questions left to it). A row can be taken back or noted as on its card, or says why it cannot. A card the person took back stays, marked. The phone shows the newest three until asked for all, without the buttons.
- **`tars task` hands a task to TARS from a Claude Code session.** `tars task start` starts a focus task from the current folder's commit, with its uncommitted changes, the checks that must pass and a short note of what was already done. Goal mode takes it to a merged pull request, the plan included; `--goal-mode after-plan` keeps the plan for you to approve. `tars task status` and `tars task result` show what TARS recorded: stage, pull request, CI, each check's exit code and what waits for you. `--json` is for scripts. The `/tars` skill in tars-skills calls it from Claude Code or Claude Desktop.
- **A fix turn for a failed CI check gets the failing job's log.** When a check fails in a focus task's pull request review, TARS reads the job's log with a read-only `gh run view --log-failed` and puts the failing test names (up to 10) and the lines around the failures (up to 40 lines) on the finding card and in the fix turn, as read. A check that is not a GitHub Actions job, or a log that cannot be read in 20 seconds, goes as before: the name and the link. While other checks of the pull request still run and the job's log is not readable yet, the finding waits for it.
- **Your own findings no longer use up a pull request's fix rounds.** A fix round that holds only findings you added in the pull request review is not counted toward the stage's limit and is not stopped by it. When a mixed round stops at the limit, the gate records how many of its findings are yours.
- **A focus task in goal mode can hold at a critical stop instead of ending goal mode.** A task created with `critical_stops` (with `goal_mode` or `goal_mode_after_plan`) no longer hands every later gate back to you when goal mode cannot go on. It holds, records what stopped it and which answers it takes, and continues in goal mode after one answer at `POST /v1/focus/pipelines/{id}/critical`. Four kinds are raised now: repetition it cannot solve (budget spent, retries that change nothing, a question asked again, a failing end-to-end goal), a pull request closed without merging, nothing to proceed with (`gh` unavailable three probes in a row, a bot's engine or conversation gone) and TARS's own spend limit. Go code classifies them from recorded facts. Tasks created without the option behave as before.
- **A critical stop is announced in three lines.** When a focus task holds at a critical stop, TARS sends one desk notification and one Telegram message: what stopped, why (one line, from recorded facts such as the failing command, its exit code and the retry count), and the answers it takes. Go code writes the lines in English and Korean, within fixed lengths. The Telegram message needs the Telegram channel on and exactly one paired chat. It does not need a paired phone, and it is sent in goal mode. Each stop is announced once.
- **A focus task waits out a subscription usage limit and continues by itself.** On a task with critical stops, a turn refused by the provider's usage limit no longer ends goal mode. TARS reads when the limit lifts from the provider's message, waits, and retries the turn without using the retry budget. When the message gives no time, it retries after 30 minutes and doubles the wait each time, up to 4 hours. TARS's own spend limit is a critical stop instead.
- **A pull request with no checks at all is merged only after you confirm.** On a task with critical stops, goal mode holds at the merge gate when no check ever ran on the pull request, and merges it on your one answer. Pull requests with checks are merged by goal mode when they are green, as before.
- **The focus screens show a critical stop and who decided each card.** A task held at a critical stop leads the focus home under *Waiting on you*, with its three lines and one button per answer, and its own screen shows the same card above the stages. **Send instructions** asks for your words first. A task waiting out a usage limit shows when it continues. A decided card now says who decided it: TARS in goal mode, you at the desk, or you on the phone. The phone app shows the stop's lines and says to answer at the desk.
- **A focus task in goal mode stops before an action that cannot be undone.** On a task with critical stops, Claude Code turns may not force-push, delete a remote branch, push the default branch, push with `--mirror` or `--no-verify`, close a pull request, publish a package or release, or deploy (`npm run deploy`, `vercel --prod`, `terraform apply` and the like). `git push --force-with-lease` of the task's own branch still goes through. While the turn runs, git calls TARS's own pre-push hook through the turn's environment, without changing any repository's settings, and the repository's own hooks still run after it. The hook refuses a deletion, a push to the default branch or a rewrite of another branch, however the push was started. The pull request poller also stops on a head rewritten from elsewhere. A refused action holds goal mode at a critical stop with **Allow once**, **Don't, keep going** and **Stop**. Add your own patterns with `focus.critical.extra_commands`. This is a guardrail, not a security boundary.
- **You can tell a focus task something while its turn runs, without ending goal mode.** The instruction box on a pipeline screen stays open during a turn and offers **Send after this turn**, which keeps your note for the next turn the task sends, and **Stop and send now**, which stops the running turn and sends the note at once. Goal mode stays on either way. Notes waiting for the next turn are listed under the box. A note sent while a gate is open waits for the gate's answer. The route is `POST /v1/focus/pipelines/{id}/instruct {note, when: after_turn|now}`; the phone app does not offer it yet.
- **You can take a focus task's decision back, and add a note to a card.** A decided card on a pipeline screen offers **Take back** when the server allows it. A plan approval can be taken back until the first stage after the plan ends: the running turn stops, goal mode stays on, and the plan is written again, while files already changed stay as they are. A dismissed finding can be taken back while its review or pull request review stage runs, and goes into the next fix round. A finding marked for fixing can be taken back until its fix turn is sent. A question someone else decided can be answered yourself, and your answer goes with the question on the next turn. Opening a pull request and merging cannot be taken back, and the card says what to do instead. The card keeps its original decision and says it was taken back. **Add a note** on any decided card sends your words with the next turn, titled with the card, and the card keeps them. The routes are `POST /v1/focus/pipelines/{id}/cards/{card}/reopen {note?}` and `card_id` on `…/instruct`. Pipeline reads now carry `reopen`: for each decided card, whether it can be taken back now or why not.
- **A focus task in goal mode stops before a secret goes out.** On a task with critical stops, TARS's pre-push hook scans what each push adds. Goal mode scans the task's branch again right before it approves the pull request or merge gate. The scan uses gitleaks when it is installed (with the repository's own gitleaks configuration), else the lines TARS's own redaction would change. A hit holds goal mode at a critical stop that names the file and line, never the value, with **Remove it, go on**, **Not a secret** (kept for the rest of the task) and **Stop**. A push that could not be scanned is refused.

### Changed

- **Goal mode no longer dismisses low-severity findings while a fix round is left, and never dismisses one silently.** Severity is the model's own label, and a safety-relevant review finding labelled `low` was dismissed with nobody told. Goal mode now fixes a `low` finding in a review stage like any other while the stage has fix rounds left, and dismisses it only in the last allowed round, where fixing it would exceed the stage's loop limit — and even then only when nothing else in that round is fixed, since a fix turn that goes out anyway takes it along. It is still a fixed Go rule; no model is asked whether a finding matters. Pull request findings are still fixed, and questions, gates, retries and the push budget are unchanged. Every finding goal mode dismissed is shown: one line each in `tars task status` (severity, file:line, title, and `goal_dismissed` in `--json`), a `dismissed=N` count in `tars task watch`, a **Dismissed by goal mode** section and a card label on the console's pipeline screen (English and Korean), with **Take back**, a line on the merge gate's summary (`goal_dismissed`), and a count in the "Goal reached" and "Pipeline finished" notifications. A person can still take such a finding back, or raise it again with `POST /v1/focus/pipelines/{id}/findings`. Pipelines without goal mode are unchanged.

- **A queued focus task's short finishing turns no longer wait for a running slot.** With `focus.max_running` 2, two tasks whose PR gate was approved waited over 30 minutes behind other tasks' long build turns, though all they had left was one push and `gh pr create`. Turns in the `pr`, `pr_review` and `merge` stages now go on at once, and so does the first turn after a person (at the desk or on the phone) answers a gate or card. Plan, build and review turns still wait, including the ones that follow that first turn. Go decides from the stage kind (`focuspipeline.SlotWaitSkip`), and the server logs one line with the reason each time a turn skips the wait. Goal mode's own answers wait as before. How the queue counts running tasks is unchanged, and tasks created without the queue are not affected.
- **Claude Code turns edit files with Read, Edit and Write again, not Bash.** TARS's system prompt replaces Claude Code's own, which held its file-tool guidance, and Claude Code's auto permission mode adds a block that recommends `cat`, `sed` and heredocs. A focus build turn made all 60 of its tool calls in Bash, writing files with heredocs and Python string replacement and starting every command with `cd` into the folder it was already in, so no file-change cards appeared. The prompt TARS gives a `claude-code-cli` call that can edit files now asks for Read/Edit/Write/Grep/Glob and no `cd` into the working folder. On a measured rename task (haiku, auto mode), Bash-only runs dropped from 5 of 6 to 0 of 6. Decision-only calls (no tools) do not get the paragraph, and resume is unchanged.
- **The desktop app follows focus mode.** With **Show all screens** off, the tray lists **Recent tasks** and **Focus board** instead of vibe projects, and running work, approval notifications and `tars://session/` links open the session's focus task, or the focus board when no task matches. A dropped folder or `tars://new` points to **New task** on the focus board.
- **The iPhone app shows your focus tasks.** The first tab lists every focus task on every paired computer, grouped as on the desk's board, and a task held at a critical stop is answered right there. A paired phone can now also answer a critical stop, send an instruction while a turn runs and take a decision back on a task's screen; a computer still on an older TARS refuses them and the app says to answer at the desk. **+ New** sends a task to a computer: a goal, one of the folders registered for phones, and a template; it stops for plan approval. With no computer on, the goal is kept on the phone. Vibe projects are no longer listed in the app. The demo desk adds a task held at a critical stop.
- **The focus home is a board of every task, grouped by what it waits on.** Waiting on you, running, waiting on GitHub, in progress, stopped, finished today, and finished earlier (folded away). A line under the title counts what runs, what waits on you and what finished today. A row in a pull request stage shows the pull request number and its check counts. Focus mode has its own settings screen, from the board's **Settings** button: phone access and pairing, the AI the team works with, and **Show all screens**. With focus mode only, a workspace that still has vibe mode projects says once where they went.
- **A new focus task runs to the end by default.** The console's New task form replaces the goal mode checkbox with three levels: **Run to the end** (the default: goal mode from the start, the plan included), **I approve the plan** and **Ask at every step**. `tars task start` now defaults to `--goal-mode on` (it was `after-plan`) with `--critical-stops`. Both goal-mode levels create the task with critical stops. Tasks created through the API without these fields behave as before.
- **The console opens on the focus board, and "Show all screens" brings the rest back.** `console.expert_mode`, now shown as **Show all screens**, used to mean "vibe mode only" when off. Off (the default) now means focus mode only: every workbench and system address opens the focus board, a chat address opens its session's pipeline (or the board), an alert's link opens its pipeline, and the sidebar, command palette, shortcuts and CASE are not drawn. Vibe mode still opens at its own address but nothing links to it. **A workspace that used vibe mode opens in focus mode after this upgrade; turn on Show all screens to reach its projects.** A new install starts with `console.default_mode: focus` and sets itself up on the focus board (one button for Claude Code, or the wizard for another AI). `/v1/healthz` now sends `console_default_mode` to every caller, not only while setup is needed.

### Fixed

- **A focus decision's long options wrap instead of running off the card.** On a phone (and on a narrow console window) each option button stayed on one line and ran past the right edge of the card and the screen, so the end of an option could not be read before choosing it. Options now wrap onto several lines inside the card, left-aligned, with the number badge at the top left of the text; the selected option keeps its style. In the same card, a long gate or finding button label wraps and the free answer's input shrinks so **Send** stays on the card. The pipeline screen's header buttons wrap at phone width instead of widening the page. The stage strip stays one line and scrolls sideways when the stages do not fit: it no longer grows past the screen, the current stage is scrolled into view, and the side with hidden stages fades out. The shared button style is unchanged. `e2e/focus-card-wrap.spec.ts` checks a long and an unbroken option at 390px.
- **The phone app no longer zooms in when a text field gets focus.** iOS zooms the page into any focused field whose text is smaller than 16px, and the page stayed wider than the screen after the keyboard closed. The phone bundle's own stylesheet (`mobile.css`) now gives every input, textarea and select at least 16px, so the pairing form, **+ New**, the project screens and the task screen are all covered. Pinch zoom stays on, and the desktop console is unchanged. On **+ New**, VoiceOver now reads each computer, folder and the goal-mode switch by its visible text, not the computer's address or "on". The section header says **Computer** / **컴퓨터**, like the phone's other screens, instead of "Desktop" / "데스크톱".
- **`tars task watch` no longer goes silent after a request that never answers.** The client has no timeout, and a watch read every task on the watch's own long-lived context, so one request that hung stopped it for good: the 30-second poll and the focus events were never served again, and a task that moved from build to review printed nothing for half an hour. Each request of a read now ends after 20 seconds. A read that runs out is reported once on stderr, like other read errors, and the watch keeps going. A task whose own read runs out fails the whole read instead of printing the list's shorter line as a change. `--once` fails the same way instead of waiting forever. The focus event stream is closed and opened again with the usual backoff when it sends nothing for 45 seconds, not even the server's 15-second keepalive, since a connection can go quiet without ever closing.
- **A command a claude-code-cli turn backgrounds no longer outlives the turn.** `nohup cmd &`, `cmd &` and `(cmd &)` in a Bash command were left running: Claude Code runs each command in a shell that leads its own process group and exits within milliseconds, before the turn's process scope looked at the process tree again, and on macOS the server cannot read its children's environment, so the `TARS_PROC_SCOPE` marker found nothing either. claude-code-cli turns now set `CLAUDE_CODE_SHELL_PREFIX` to a script in the scope's private folder that runs the hidden `tars claude-hook shell`. It joins the scope over a private unix socket before the command runs: the kernel names the connecting process, and the scope admits it only when that process descends from one the turn started, with the start time it was recorded with. It then becomes the command's shell under the same pid, so whatever the command leaves in its group is stopped when the turn ends. A process that is not the turn's, even one that knows the socket, is refused and never signalled. If joining fails the command runs as before. Other providers get nothing new, and a `CLAUDE_CODE_SHELL_PREFIX` already set in the server's environment is left alone. A shell that has exited keeps vouching for what it left in its process group only while that group still exists: once the scope finds the group empty, a later process in a group that got the same pid (a user's own `nohup x &` from a terminal) is never stopped.
- **What a turn or a check starts no longer outlives it.** A focus verify command that left a server or a test runner running in the background (`make console-e2e`, say) kept its ports, and the next task's checks failed with "port already used". Now each verify command's process group and every process it started are stopped when the command returns. A focus verification run shares one scope across its commands, so an `e2e_setup` server keeps running through the end-to-end goals and the teardown, and is stopped when the run ends. The same goes for chat and focus turns on `claude-code-cli`, `codex-cli` and `antigravity-cli`: what the CLI started is stopped when the turn ends, completed, failed or cancelled. TARS follows the process tree while the run lasts, so a process that left its group and was reparented is still found. It never signals anything outside the run or the server itself. Timeouts work as before. Windows is unchanged. `llm.ChatOptions` and `agentloop.RunOptions` gain `OnProcessStart`.
- **Console e2e runs no longer collide on ports.** When `TARS_E2E_PORT` or `TARS_E2E_MOCK_LLM_PORT` is unset, `make console-e2e` picks free loopback ports instead of 43290/43291, so several runs on one machine do not fight. Explicit values are used exactly as before.
- **A claude-code-cli turn waiting on its own background Bash is no longer cut by the no-output timeout.** A focus review turn ran `make test` and `make console-e2e` with Claude Code's background Bash (`run_in_background`) and waited for them. The CLI printed nothing for 15 minutes, `CLAUDE_CODE_CLI_TIMEOUT` fired, and goal mode retried the round although the work was done. Measured on Claude Code 2.1.331, the stream reports a background task with `task_started` (`is_backgrounded: true`) and `background_tasks_changed`, and its end with `task_updated`, `task_notification` and an empty `background_tasks_changed`. The CLI is silent in between. The idle clock now follows those events. While a background task is running, a turn may stay silent for up to **60 minutes**, a hard ceiling (or the idle limit, if that is set longer). After the last task ends, the usual idle limit applies again. A silent turn with no background task still times out as before, and the timeout error says which limit fired.
- **The Bash edit hook catches more ways of running a file-writing script.** It now looks through wrapper commands (`env`, `timeout`, `nice`, `nohup`, `command`, `exec`, `uv run`). It reads a script given on `/dev/stdin`, a heredoc or `echo` piped into an interpreter (`cat <<'EOF' | python3 -`), and the script of `sh`/`bash`/`zsh -c` (up to three levels deep). The helper-function edit reported from dogfooding (`def edit(p, old, new): … open(p,'w').write(…)` in a `python3 - <<'EOF'` heredoc) was already refused when run directly. It and its close variants (`open(p,"w")`, `open(p, mode='w')`, `Path(p).write_text`, `with open(p,'w') as f`) are now pinned in the tests. Scripts that only read files still pass.
- **`tars` exits non-zero again on macOS when a command fails.** The macOS main-thread wrapper ended the process with code 0 as soon as the command returned, so every failing command exited 0. That included `tars focus pre-push`, whose refusal therefore did not stop the push. The exit code is now set before the wrapper can end the process.
- **A focus task no longer stops on "irreversible" when its push did not go to the default branch.** A `git push` that ran in a goal-mode turn is now read for its remote and refspecs (quotes, `&&`/`||`/`;`/`|`, `git -C dir`, `HEAD`, `-u`, force, delete and mirror kinds), and only a push whose destination is the default branch, or a force, delete, mirror or `--no-verify` push, counts. `git push -u origin HEAD && gh pr create --base main` is not a push to main. Before a stop for a push to the default branch calls you, the server compares the remote's default branch head with the one it recorded when the turn started (`git ls-remote`): when it did not move, or the refused push came from another repository, no stop is raised and a `critical stop not raised` notice card says why. When the facts cannot be read, the task stops as before, and the same facts never raise the stop twice.
- **A goal-mode focus task no longer stops on a push its tests made.** TARS's pre-push guard used to be turned on through the turn's environment, which every command of the turn inherited. When the agent ran a repository's tests, a test that pushed to `main` in a temporary repository ran TARS's hook, and the task stopped on a false "cannot be undone" critical stop. The guard is now set in the session worktree's own git config (`git config --worktree core.hooksPath`) while a turn runs and taken out when the turn ends, so repositories created elsewhere never run it, and unsetting an environment variable no longer turns it off. Its settings are written into the session's hook scripts. A push from the session worktree to its default branch is still refused, and the repository's own hooks still run after TARS's check. As a second guard, a refusal counts only when it came from the session's worktree or went to one of its remotes. The guard turns on `extensions.worktreeConfig` in a repository where it is off. That is the only setting shared with the repository's other worktrees, and it changes nothing for a worktree that has no worktree config. Tasks without critical stops and sessions without a focus task are unchanged.
- **The console e2e no longer leaves preview servers running.** The e2e stand-in for an easy project's development server (`frontend/console/e2e/fake-preview.mjs`) runs in its own process group, so when the e2e server was killed or its shutdown was cut short, nothing stopped it, and hundreds piled up from runs in worktrees that had already been deleted. The stand-in now exits when the server that started it is gone, and the Playwright teardown stops any that are left from its own run. Previews outside the e2e harness are unchanged.

## [0.74.0] - 2026-12-04

A focus task's stages can be run by bots, each in its own private conversation. Vibe mode follows the phone, and the desktop app opens projects when expert mode is off.

### Added

- **A button at the Mac opens Claude Code's sign-in** (#1440). On vibe mode's first-run screen, it opens a Terminal window that runs only the official `claude auth login`. You sign in with your own account, and TARS does not see what you type or handle your sign-in details. A paired phone cannot use it, and forwarded web requests (for example through Tailscale) are refused. A plain tunnel such as `ssh -L` can look the same as a request from the Mac itself. The written steps are still there.
- **The phone app mentions keyboard dictation** (#1439), under the idea and change request fields. The app needs no new permission. The hint reaches phones with the next app update.
- **Bots on a focus task's stages** (#1446, #1447, #1452–#1467). An admin can add bots and approve them at the desk (`/v1/admin/bots`). A focus template's stages can name them. A task made from such a template, on the console's own page at this computer, runs each stage's turns in that bot's own private conversation, with the bot's instructions and tier.
  - **Defaults:** stages left unnamed get a built-in bot: leader to plan; maker to build, open the pull request and merge; reviewer to review. Fixes go to the bot that built the work. With no build stage, the reviewing bot makes the fixes and then reviews them.
  - **Between bots:** each bot gets a handoff of the task's saved facts: stages, checks, findings, answers, notes, changed file names and the pull request. It never sees another bot's conversation.
  - **On the screen:** the task screen shows each stage's bot, which bot is working, and which bot a typed message goes to. A bot's own conversation can be opened from its cards.
  - **No shared memory:** a bot's conversation writes nothing to TARS memory and gets no recall. "remember" is not saved. TARS asks Claude Code to turn its auto-memory off for those runs, but managed settings can still win. The task's own session writes no memory either, and cannot be forked or compacted.
  - **Still refused:** vibe projects; starting from a phone; bots that set a permission ceiling or any tool, skill or MCP list; an execution tier; harness proposals and verify promotion; antigravity-cli bots; and images in the first message.
  - **Not a security boundary.** Bots run as the same macOS user. Files, tools and the shell can still reach every conversation.
  - **An older TARS** cannot read or change a task with bots. It still deletes such a task's session, with the task, when its own cleanup or retention deletes that session.

### Changed

- **At launch, the desktop app waits for the server before it opens chats** (#1436), in expert mode too. Saved chat windows, chat links and dropped folders are handled after the server's first answer. If several links or folders arrive before that, only the last one is used.

### Fixed

- **The desktop app opens projects when expert mode is off** (#1436). The tray, approval notifications and session links used to open the home screen. They now open the project, or the project list if none matches. The tray offers recent projects, a new project and all projects instead of chats. Dropping a folder on the app no longer starts a chat you cannot see.
- **A Telegram alert opens its vibe project when expert mode is off** (#1438), including from alerts already sent. If no project is found, My projects opens. **Open in app** is still offered on an iPhone or iPad.
- **A focus task whose saved file cannot be read is never run as an ordinary chat** (#1449–#1451). A chat message, an agent run or a cron prompt in its session is refused with the reason, and nothing is saved. A refused cron prompt keeps its job and tries again every 15 minutes, with one notice. Reminders are still delivered.
- **Template drafts keep the template's web UI and blueprint settings** (#1443).
- **A resumed Claude Code session continues only after a turn of the same provider kind** (#1444), and it is told when its instructions changed (#1445).
- **A vibe project open on the computer follows what is done on the phone.** An answer, an approval, **Continue**, **Try again** or a change request made on the phone or in another window now shows within about five seconds. Before, the page had to be reloaded.

## [0.73.0] - 2026-11-29

Vibe mode makes, checks and changes an app on your own computer. Putting the app online is not part of it, and the screens no longer promise it.

### Removed

- **Publishing is gone from vibe mode's screens** (#1434). It was never built: the Publish button was always disabled. The button, the Publish step, the publisher bot and the board's Online column are removed, and a finished project now says **Finished** instead of "not online yet". This changes the console. An iPhone app already installed keeps its own screens until it is updated. If a vibe-mode board was open during the update, reload it.

### Security

- **A vibe project's team is kept from putting the app online** (#1433). After the plan is approved, the team runs without asking. The server now adds Claude Code deny rules to its runs in a vibe project, existing projects included. They block the usual commands that deploy, sign in to Cloudflare or change anything in an account. Normal builds and local data keep working, but some harmless commands that look similar, such as `wrangler deploy --dry-run`, are refused too. New runs of the team are also told never to deploy to any host.
  This is a guardrail, not a security boundary. For example, it does not stop commands hidden in scripts, or the project's own check and preview scripts, which the server runs. Engines other than Claude Code get only the instructions. `docs/decisions/vibe-publish.md` lists the limits.

## [0.72.0] - 2026-11-28

Vibe mode is now the product, on the desk and on the iPhone. This release gathers what shipped in 0.71.1 through 0.71.4 since 0.71.0; the details are in those entries below.

### Highlights

- **Vibe mode by default.** The workbench and focus mode appear only when `console.expert_mode` is on (#1413). Vibe mode has its own shell, home and project board (#1415, #1412), a workspace with the leader's questions, the blueprint, making and checking (#1414, #1416), the finished app with versions, and plain-words paused, stuck and could-not-start states (#1417).
- **Settings in vibe mode**: pair the iPhone, choose how the team thinks, turn expert mode on (#1428).
- **The iPhone app is vibe mode on the phone**: Projects, + New and Computers; a project opened on the phone drives the desk (#1418, #1421, #1424). **Try it** opens a finished project's app in Safari through the preview relay on Tailscale port 8443 (#1420, #1422). Checked on a real iPhone: pairing, a project from the phone, plan approval, Try it, change, go back, rename and archive.
- **TARS tools in claude-code-cli runs** (#1425, #1427).

### Changed

- **A claude-code-cli run loads only the MCP servers TARS names** (#1427). MCP servers set up for your own Claude Code work (including claude.ai connectors) no longer ride along. Configure an MCP server in TARS to give it to TARS runs, or set `llm.claude_code_cli.inherit_mcp: true` for the old behavior.

### Fixed

- Goal mode ends when retries change nothing, instead of spending its whole budget (#1426).
- Verification no longer fails when the work deleted a tracked file (#1423).
- Phone access after renaming the machine in Tailscale (#1429). Phones paired before a rename need pairing again.
- A console page a server restart left blank reloads in the desktop app (#1410).

## [0.71.4] - 2026-11-28

### Changed

- **A claude-code-cli run loads only the MCP servers TARS names.** The provider now passes `--strict-mcp-config` on every call. Without it the CLI also loaded every MCP server its user had set up for their own work — user and project scope, plugins, and the connectors of their claude.ai account (Gmail, Calendar, Drive, Notion) — into every TARS run, the ones nobody watches (cron, Telegram, subagents) included: 17 servers and 302 tools on one account. To give TARS runs an MCP server, configure it in TARS (`extensions.mcp.servers`, or a session's `mcp_servers_extra`). `llm.claude_code_cli.inherit_mcp: true` restores the old behavior. Installed Claude Code plugins, skills, hooks and CLAUDE.md are not affected.

### Added

- **TARS tools reach every claude-code-cli run, not only console turns.** Cron prompts that run in their session, Telegram turns, pulse auto-resume and subagent runs now open the tool bridge too, and the first three also pass the session's skills and MCP servers, which only console turns did.
- **Tools of MCP servers Claude Code cannot mount** (websocket transport) are served to a claude-code-cli run through the tool bridge, as `mcp__tars__<server>__<tool>`.

### Fixed

- **Phone access after renaming the machine in Tailscale.** Tailscale serve keeps a handler under the name it was added with, so after a rename TARS's 443 handler stayed under the old name while the current name answered nothing (TLS failed). TARS still counted it as serving: the vibe Settings screen said the phone could reach this computer, the pairing QR carried the dead address, and `tars remote status` said "serving". A serve handler (443 and the preview relay's 8443) now counts only under the machine's current MagicDNS name. One left under an old name is reported as `stale_host`: the console's Tailscale card shows **Old name**, the vibe Settings screen says the name changed and offers **Fix phone access**, and `tars remote status` / `tars doctor` say what is wrong and how to fix it. Turning remote access on (and the start-up reconcile) now adds the handler under the current name instead of skipping it as already served. The handler under the old name is never removed. Phones paired before the rename need pairing again.

## [0.71.3] - 2026-11-28

### Added

- **Settings in vibe mode.** With expert mode off (the default) there was no settings screen at all, so a vibe-mode person could neither pair the iPhone app nor change the AI. The vibe shell now has a **Settings** link (`/console/easy/settings`): **Your phone** says in plain words whether the phone can reach this computer (Tailscale missing, not signed in, its port taken, off, on) and why turning it on cannot work yet, turns phone access on, and shows the existing phone card (pairing QR, paired phones, keep awake) in vibe-mode words; **The AI** names the engine and picks how the team thinks (most careful / balanced / fastest, with the model each uses); **Expert mode** turns the full workbench on or off. Changes that need a restart offer **Restart TARS** and never restart by themselves. A console without the owner role is told it cannot change these.

### Fixed

- The vibe-mode header no longer shows an empty box next to the language toggle: with auth off the account chip had neither a role nor **Sign out** to show.

## [0.71.2] - 2026-11-27

### Added

- **TARS tools in claude-code-cli chats.** A claude-code-cli turn ran only Claude Code's own tools: the provider never read the tool schemas TARS hands a native provider, so `memory`, `cron`, `tasks`, `session`, `subagents_run`, `usage_report` and the rest did not exist for it. Each chat turn now serves its TARS tools to the CLI as an MCP server named `tars` (`mcp__tars__<name>`), on a loopback port behind a token that lives only as long as the turn. Tools Claude Code already has (files, shell, web) and the tools of the session's MCP servers are not served a second time. Claude Code's permission system asks about these calls like any other MCP tool. `llm.claude_code_cli.tars_tools: false` turns it off.

### Fixed

- **Goal mode stops retrying when the retries change nothing.** Before retrying a gate blocked on a failed check, goal mode reads the project's working tree (the same git fingerprint that proves a review fix changed nothing). When two retries in a row come back blocked on the same failed check with the tree exactly as before, and that run has lasted at least five minutes (so a check that fails briefly while a server starts or a port frees still gets retried), goal mode ends (`no_progress`) instead of spending the rest of its 20 retries on the same nothing; the gate is left to the person with a notice and a notification, as when the budget runs out. In vibe mode the project shows as stuck, and **Try again** turns goal mode back on with a fresh budget.
- `llm.claude_code_cli.permission_mode` in the config file was never read from its documented nested path (only the flat key and the environment variable worked).

## [0.71.1] - 2026-11-27

### Fixed

- **Vibe mode on the iPhone**, from testing on a real phone:
  - **+ New** lists every paired computer that answers when two or more are on (the picker was blank), with the ones not ready shown as such.
  - The pairing sheet says "computer" (컴퓨터) like the rest of the app, not "desktop" (데스크톱).
  - Forgetting a computer and removing a saved idea ask in the app's own sheet, in the phone's language, instead of the system dialog's English Cancel / OK.
  - Back from a project opened through + New returns to Projects.
  - A project goal mode is retrying reads "being made" in the Projects list, as on its own screen, instead of "stuck". The desk's board state (`easyproject.BoardOf`) and the screen's (`easyView`) are held to one shared set of cases (`internal/easyproject/testdata/board_states.json`).
  - A finished project's bar is one row (the change box opens when asked for), and its version list shows once, on the Versions tab.
  - Korean sentences with a computer's or project's name no longer show "이(가)" or "을(를)": they are written so the name needs no particle.
- **Korean project folders keep their name.** An idea in Korean (or any other script) gives a folder of its own words, such as `~/TARS Projects/동네-독서모임-신청-페이지`, instead of `project`. Cloudflare's scaffolder accepts only ASCII names, so such a folder is scaffolded under an ASCII name and moved into place.

## [0.71.0] - 2026-11-24

### Added

- **Vibe code mode in the sidebar.** Easy mode (바이브코드 모드 in Korean) leads the sidebar's Work group, the way Focus is reached, so a workspace that opens elsewhere can switch into it in one click ([#1408](https://github.com/devlikebear/tars/pull/1408)).

## [0.70.0] - 2026-11-24

### Added

- **Easy mode: say what to make, and TARS builds it, checks it and shows it** (`/console/easy`, `docs/decisions/vibe-coder-identity.md`). It is for someone who cannot read code, so no easy-mode screen names git, branches, pull requests, tiers or pipelines ([#1390](https://github.com/devlikebear/tars/pull/1390), [#1391](https://github.com/devlikebear/tars/pull/1391), [#1393](https://github.com/devlikebear/tars/pull/1393)):
  - One sentence makes a project: a new folder under `~/TARS Projects`, the web app stack (React, Vite, Hono, D1, Tailwind on Cloudflare) scaffolded by a pinned `create-cloudflare`, version control, and a run of the new built-in `webapp` template (plan, make, review, no pull request) ([#1394](https://github.com/devlikebear/tars/pull/1394), [#1395](https://github.com/devlikebear/tars/pull/1395)).
  - The progress screen shows the bot team and asks only one thing: approve the plan. After that the project runs by itself on goal mode ([#1398](https://github.com/devlikebear/tars/pull/1398), [#1399](https://github.com/devlikebear/tars/pull/1399)).
  - Each finished run is saved as a version ([#1396](https://github.com/devlikebear/tars/pull/1396)).
  - The result screen runs the app and shows it in place ([#1400](https://github.com/devlikebear/tars/pull/1400)).
  - "Change it like this" starts the next run in the same project, in the person's own words ([#1401](https://github.com/devlikebear/tars/pull/1401)).
  - A project's versions are listed, and going back to one saves it as the newest version, so nothing is rewritten ([#1402](https://github.com/devlikebear/tars/pull/1402)).
  - A Start screen shows what the computer still needs (Claude Code installed and signed in, Node.js) before the first project ([#1403](https://github.com/devlikebear/tars/pull/1403)).
  - On the first run, easy mode sets TARS up with Claude Code by itself instead of opening the setup wizard ([#1404](https://github.com/devlikebear/tars/pull/1404)).
  - When the subscription's usage limit is spent, the project pauses with the time the AI comes back, and **Continue** goes on ([#1405](https://github.com/devlikebear/tars/pull/1405)).
- **Focus: scripted browser checks for web UI work.** Web screen changes are proven by a `verify` command that drives a real browser (a Playwright spec, or an `agent-browser` script). A failed check is told as the screen, what was expected and what was seen ([#1392](https://github.com/devlikebear/tars/pull/1392)).
- **Focus: checks the pipeline's creator pins** (`checks` on `POST /v1/focus/pipelines`). They are added to the plan's `verify` and `e2e`, and no plan edit can drop them ([#1368](https://github.com/devlikebear/tars/pull/1368)).
- **Focus: clean up a stopped pipeline's worktree by hand** ([#1388](https://github.com/devlikebear/tars/pull/1388)).
- **Mobile: one chat session per paired phone**, for a question outside any focus task ([#1385](https://github.com/devlikebear/tars/pull/1385)).
- **Mobile: a demo desk inside the iOS app** for trying it with nothing paired. TARS Remote is on the App Store ([#1379](https://github.com/devlikebear/tars/pull/1379), [#1380](https://github.com/devlikebear/tars/pull/1380), [#1381](https://github.com/devlikebear/tars/pull/1381), [#1382](https://github.com/devlikebear/tars/pull/1382)).
- **Mobile: keep the desk awake on AC power while a phone is paired** (opt-in, Settings → Phones; macOS) ([#1364](https://github.com/devlikebear/tars/pull/1364)).

### Changed

- **A new install opens in easy mode.** The config a new install starts from sets `console.default_mode: easy`, so `/console` opens easy mode, and a first run sets itself up there instead of the wizard. An existing workspace opens where it did before ([#1406](https://github.com/devlikebear/tars/pull/1406)).
- **Brand mark redesign: a T whose stem is a cursor replaces the robot mascot.** `desktop/internal/icon` draws a pale bar over a signal-green stem on graphite instead of the old photorealistic robot: the T is the name, the stem a terminal's block cursor. It stays legible from a 16px favicon to a desktop app tile (below 48px the two blocks snap to whole pixels and the stem thickens). It now covers every icon surface: the desktop app and tray icons (tray state now a corner badge), the iOS app icon, launch image and the native launch cover, the console favicon/PWA icons (including a new 32px favicon and maskable variants with a proper safe zone), the chat avatar, and the README header. ([#1378](https://github.com/devlikebear/tars/pull/1378), [#1384](https://github.com/devlikebear/tars/pull/1384), [#1387](https://github.com/devlikebear/tars/pull/1387))

### Fixed

- **Focus: a stopped pipeline can be resumed**, and a chat turn in it no longer runs the plan on its own ([#1383](https://github.com/devlikebear/tars/pull/1383)).
- **Focus: goal mode ends when the agent repeats a question it already answered**, and the agent is told such a question is settled ([#1366](https://github.com/devlikebear/tars/pull/1366), [#1373](https://github.com/devlikebear/tars/pull/1373)).
- **Focus: passing end-to-end goals are recorded on the pipeline and in the server log**, build and review turns are told those goals are the server's checks, and a rate-limited `@Browser` checker is no longer a failed check ([#1369](https://github.com/devlikebear/tars/pull/1369), [#1372](https://github.com/devlikebear/tars/pull/1372), [#1374](https://github.com/devlikebear/tars/pull/1374), [#1376](https://github.com/devlikebear/tars/pull/1376)).
- **Focus: a format notice with no parse errors says which block was missing** ([#1367](https://github.com/devlikebear/tars/pull/1367)).
- **Focus: retention cleans up a pipeline stopped while its PR was awaited** ([#1377](https://github.com/devlikebear/tars/pull/1377)).
- **Chat: a queued unattended tool call runs once its session switches to auto**, instead of waiting for a hand approval ([#1370](https://github.com/devlikebear/tars/pull/1370)).
- **Checkpoints keep sweeping when a session's folder was deleted** ([#1371](https://github.com/devlikebear/tars/pull/1371)).
- **Auth: new device ids never start with a dash**, so `tars auth devices revoke <id>` works for every new phone ([#1397](https://github.com/devlikebear/tars/pull/1397)).

## [0.69.0] - 2026-11-15

### Security

- **`tars --help` no longer prints API tokens.** The `--api-token` and `--admin-api-token` flags took `TARS_API_TOKEN` / `TARS_ADMIN_API_TOKEN` as their default, which help and usage errors printed. Help now names the variable instead. ([#1362](https://github.com/devlikebear/tars/pull/1362))
- **The assistant LaunchAgent no longer carries the API token as an argument**, where `ps` and the world-readable plist showed it. `tars assistant install-launchagent` now stores it in `<user config dir>/tars-assistant/api-token` (0600) and passes `--api-token-file`. Run it again to move an existing install's token. ([#1363](https://github.com/devlikebear/tars/pull/1363))

### Added

- **Mobile remote for focus mode (iOS app, phase 1–3).** A phone pairs with a desktop for a focus-only bearer token and can do only focus work there ([#1340](https://github.com/devlikebear/tars/pull/1340), [#1344](https://github.com/devlikebear/tars/pull/1344)):
  - Pairing is set up from Settings → Channels & Remote → Phones, with a QR code, a list of paired phones, and the folders phones may start pipelines in ([#1346](https://github.com/devlikebear/tars/pull/1346)).
  - The phone can start pipelines only in those folders. It cannot turn on goal mode, releases, e2e, harness proposals or verify promotion ([#1342](https://github.com/devlikebear/tars/pull/1342)).
  - The app (`mobile/`, Capacitor) has one waiting-on-you inbox across every paired desktop and the console's own focus screen for each pipeline ([#1347](https://github.com/devlikebear/tars/pull/1347), [#1348](https://github.com/devlikebear/tars/pull/1348), [#1349](https://github.com/devlikebear/tars/pull/1349)).
  - Ideas are kept on the phone and can be sent to a desktop as a focus task ([#1350](https://github.com/devlikebear/tars/pull/1350)).
  - Each desktop shows whether it can run a focus task end to end (`GET /v1/focus/readiness`) ([#1351](https://github.com/devlikebear/tars/pull/1351)).
  - The app updates from a session-only focus event stream (`GET /v1/focus/events`) ([#1359](https://github.com/devlikebear/tars/pull/1359), [#1361](https://github.com/devlikebear/tars/pull/1361)).
  - The app has the TARS icon and launch screen ([#1352](https://github.com/devlikebear/tars/pull/1352), [#1353](https://github.com/devlikebear/tars/pull/1353)).
- **Focus: Telegram alert when a pipeline starts waiting**, once per new gate or card, linking to the pipeline. On an iPhone the page offers **Open in app** ([#1345](https://github.com/devlikebear/tars/pull/1345), [#1357](https://github.com/devlikebear/tars/pull/1357)).
- **Focus: each gate and card answer records whether it came from a phone, the desk or goal mode** (`decided_by`, `decided_at`), set by the server, never by the request ([#1355](https://github.com/devlikebear/tars/pull/1355)).
- **`web_search`: Aside provider.** `tools.web_search.provider: aside` searches Google (default), Naver or DuckDuckGo in your own signed-in Aside browser through the `aside` CLI. There is no API key and no model call. It runs only when it is the configured provider, and a bot check fails the search instead of being answered ([#1358](https://github.com/devlikebear/tars/pull/1358)).
- **Focus: `@Browser <local URL> <goal>` end-to-end checks.** In a pipeline with e2e opted in, these run through Aside's browser agent, which sees the rendered page, images included. The URL must be loopback, `*.localhost` or `*.test`. Without the CLI the check is skipped. `tools.aside.path` sets the binary ([#1358](https://github.com/devlikebear/tars/pull/1358)).
- **`pkg/llm`: `ChatOptions.OnToolCallStart`** reports a streamed tool call by name as soon as it starts, before its arguments finish ([#1356](https://github.com/devlikebear/tars/pull/1356)).

### Fixed

- **`claude-haiku-5-5` works on the `anthropic` provider.** It was sent `thinking: enabled` and every call returned a 400. `claude-opus-5-5` and `claude-sonnet-5-5` no longer try to disable thinking, which both refuse. Usage costs use the published prices for Haiku 5.5, Sonnet 5/5.5, Opus 5.5 and Fable/Mythos 5.1/5.2. Before, Haiku 5.5 was counted at 10x and Fable 5.2 far too low ([#1360](https://github.com/devlikebear/tars/pull/1360)).
- **Focus keeps the early PR notice when verification finishes first** ([#1341](https://github.com/devlikebear/tars/pull/1341)), and a flaky second-opinion test no longer fails under load ([#1343](https://github.com/devlikebear/tars/pull/1343)).

## [0.68.0] - 2026-11-11

### Added

- **`web_search`: RustXNG provider** — set `tools.web_search.provider: rustxng` to search through a self-hosted [RustXNG](https://github.com/sahenjp/RustXNG) server (`tools.web_search.rustxng.base_url`, default `http://127.0.0.1:29483`). No API key. Snippets only — page text stays off. TARS does not install or start the server, and queries go to the upstream engines that server uses. ([#1323](https://github.com/devlikebear/tars/pull/1323))
- **Run native `exec` commands in an OS sandbox, off by default.** `tools.exec.sandbox.enabled` runs foreground and background shell commands under Seatbelt on macOS or bubblewrap on Linux. It fails closed: when the sandbox is on but unavailable (Windows, missing `bwrap`), the command is refused rather than run unsandboxed. `tars doctor` reports it. ([#1329](https://github.com/devlikebear/tars/pull/1329))
- **agent-desktop as a computer use driver.** `tools.computer_use.driver: agent-desktop` (with `agent_desktop_path` / `AGENT_DESKTOP_PATH`) selects it instead of the default `cua-driver`; no new tool. ([#1324](https://github.com/devlikebear/tars/pull/1324))
- **Focus: harness proposals, opt-in per pipeline.** A pipeline created with `harness_proposal: true` turns the facts it ran into (findings fixed, failed verify commands, failed CI checks) into proposed skill and `CLAUDE.md`/`AGENTS.md` changes, opened as a new focus pipeline for a person to approve. Proposals that cite no evidence are dropped. ([#1328](https://github.com/devlikebear/tars/pull/1328))
- **Focus: execution tier, opt-in per pipeline.** `exec_tier: heavy|standard|light` sends build and fix turns on that tier while plan, review, PR and merge turns stay on the session's tier. `GET /v1/focus/exec-report` compares completion rate and cost per pipeline by tier. ([#1331](https://github.com/devlikebear/tars/pull/1331))
- **Focus: verify promotion, opt-in per pipeline, and a repository verify list.** With `verify_promotion: true`, a defect that recurs across pipelines gets a check the server replays in a sandbox (it must fail before the fix and pass after) and proposes as a new pipeline. Every pipeline now also reads `.tars/verify.json` and appends its commands to the plan's verify list; a plan edit cannot remove them. ([#1332](https://github.com/devlikebear/tars/pull/1332))
- **Initiative: offline tuning loop.** `tars initiative export|scenarios|calibrate|adapt` read the ledger only, never call the server and never change config; they print suggestions. A fixed eval set now gates `Decide` in tests. ([#1327](https://github.com/devlikebear/tars/pull/1327))
- **Initiative: `remind` and `confirm_memory`, off by default.** Reminders bound for the main session can be spoken by CASE instead of posted as a note (falling back to the old path after 10 minutes), and a pending preference memory can be confirmed with approve/reject buttons. ([#1330](https://github.com/devlikebear/tars/pull/1330))
- **Initiative: `share_result` and `follow_up`, off by default.** Results of unattended runs and failed cron jobs can be reported in conversation, and the day's first arrival can mention unfinished goals or focus pipelines instead of a plain greeting. ([#1333](https://github.com/devlikebear/tars/pull/1333))
- **CASE: arrival brief and check-in answers.** In live mode, a greeting lists up to three "while you were away" lines that each open their screen, and a check-in offers I'm fine / Again in 20 min / Quiet for today buttons. The lines are built by the server, not the model. On by default in live mode (`initiative.arrival_brief`, `initiative.check_in_buttons`). ([#1334](https://github.com/devlikebear/tars/pull/1334))
- **Initiative: morning brief and evening recap, off by default.** `initiative.morning_brief` adds cron runs left today, yesterday's activity counts and work in progress to the first arrival bubble; `initiative.evening_recap` posts one end-of-day message listing done, failed and still-open work. Every line is a fixed English/Korean frame built in Go — no model writes or summarizes them. ([#1335](https://github.com/devlikebear/tars/pull/1335))

### Fixed

- **Cron expressions run in the job's timezone, not UTC.** New jobs are stamped `Local`; a `CRON_TZ=` prefix still wins. Jobs saved before this keep running on UTC until their schedule is edited, so upgrades do not shift run times. Natural-language schedules ("내일 오후 3시") are read in the server's local zone instead of UTC. ([#1325](https://github.com/devlikebear/tars/pull/1325))
- **Goal mode no longer lets the agent change the plan's checks.** In goal mode an agent edit (the `focus_plan_edit` tool or a `<focus-plan-edit>` block) that changes `verify` or `e2e*` is rejected whole; edits from the console or API are unchanged. ([#1326](https://github.com/devlikebear/tars/pull/1326))
- **Computer use asks before typing into a password field driven by cua-driver 0.34**, which reports secure fields as plain text fields. ([#1324](https://github.com/devlikebear/tars/pull/1324))
- **The Claude Code CLI no longer opens a console window on Windows** when TARS runs without a console. ([#1322](https://github.com/devlikebear/tars/pull/1322))
- **Focus no longer warns about plan tasks that say they will not push or open a PR** ("push/PR 없음", "no push"). ([#1321](https://github.com/devlikebear/tars/pull/1321))

## [0.67.0] - 2026-10-31

### Added

- **Semantic memory can use any OpenAI-compatible embedding server.** `memory_embed_provider: openai` sends `POST {memory_embed_base_url}/embeddings`; the API key is optional, so a local server works without one. ([#1315](https://github.com/devlikebear/tars/pull/1315))
- **A local embedding model that TARS installs and runs itself, off by default.** Selecting the `local` provider runs kanana-2 (or another Hugging Face model) in a private Python environment under `<workspace>/_shared/local-embed`, served on a loopback port. `tars serve` starts it in the background and stops it on shutdown; until it answers, recall stays keyword-only. `tars embed install|enable|disable|remove|status` manage it and `tars doctor` reports it. ([#1317](https://github.com/devlikebear/tars/pull/1317))
- **Reindex memories, and manage the local model from the console.** `tars embed reindex` and the console's Memory → Local embeddings tab embed existing memories after a model change. The tab installs, re-downloads and removes the model, shows progress, cancels a run, and turns the feature on or off (admin only; on and off take effect after a restart, which is never automatic). ([#1318](https://github.com/devlikebear/tars/pull/1318))

### Changed

- **Memory recall merges semantic and keyword hits by rank.** Chat recall and `memory_search` combine both with reciprocal rank fusion, instead of a semantic result crowding out MEMORY.md, daily logs and other sources it does not index. ([#1316](https://github.com/devlikebear/tars/pull/1316))

## [0.66.1] - 2026-10-26

### Security

- **Builds use Go 1.27.3.** `go.mod` pins `toolchain go1.27.3`, so local builds and CI pick up the October 2026 standard-library security fixes (crypto/tls, html/template, net/http, os, and crypto/x509 blocking eight compromised intermediate CA keys). The `go` directive is unchanged. ([#1300](https://github.com/devlikebear/tars/pull/1300))

### Fixed

- **A feature pipeline's isolated worktree branches from the remote's default branch, not the checkout's own HEAD.** `isolate: true` on a focus pipeline (kind `""`) now fetches `origin` and branches from its default branch (`origin/HEAD`'s target, else `origin/main`, else `origin/master`); a checkout sitting on an unrelated feature branch with local commits no longer carries them into the review diff or the PR. A missing/unreachable remote, or no default branch resolving, falls back to the checkout's HEAD as before; the create response's `worktree_base` always says which, and a notice card too when a *configured* remote could not be fetched or resolved (no remote at all is ordinary and stays silent). A release pipeline and a plain chat session's own isolation (the ⑂ chip, folder-based new chat) are unchanged.
- **An instruct turn at the review blocked gate that changes nothing no longer reopens the same limit block.** The server now checks the session folder's git state (HEAD plus a working-tree fingerprint) before and after an instruct-driven fix turn; only a turn proven to have changed something counts as fixed. A turn that truly changed nothing (e.g. "double check only, report nothing if clean") leaves a "fix turn changed nothing" notice and lets a passing verification end the review stage, instead of consuming another round and reblocking on the same iteration limit. A fix turn from an accepted finding or a verification failure is unaffected — it still trusts its own report, as before. The console's instruct field on a review-stage blocked gate explains the new behavior.
- **Pushing and opening the pull request outside the pr stage is now flagged.** Plan and build guidance (in any template with a pr stage) say push and `gh pr create` belong to the pr stage's own write turn, after the developer approves the PR draft gate — a plan whose last task did it itself used to open the PR before the pipeline ever reached that gate. The plan gate also warns (a dismissable notice card, never a block) when a task's title or done criteria reads like it pushes or opens the PR itself. As a safety net, one PR probe after each build/review turn notices (once per PR number) when this branch's PR is already open before the pipeline reached its own pr stage.

## [0.66.0] - 2026-10-25

### Added

- **claude-code-cli tiers can pin a full model id such as `claude-opus-5-5`, and the pickers list them.** The Claude Code CLI has no model-list command, so `/v1/models`, the setup wizard and Settings → LLM now assemble the list from the live Anthropic Models API (only when the provider pool has an `anthropic` entry with an `api_key`; the CLI's own login is never read), the model options the CLI cached in `~/.claude.json` (read-only, ids only), and a built-in catalog (`llmdefaults.ClaudeCodeCLIModels`), plus the models the tiers already use. The `opus`/`sonnet`/`haiku` aliases still lead the list and stay the recommended defaults.
- **Focus templates on the TARS Hub.** The registry gains `focus_templates` (and packs a `focus_templates` list); `tars template search|install|list|update|uninstall|info` and the console's Extensions → Hub install them into `<workspace>/focus-templates`, validated with the same rules as the focus page. A local template of the same id is never replaced, and an update skips a template you have edited since installing it. The focus templates page marks hub templates, links to the hub, and its **Share** button prints the steps that publish a template to devlikebear/tars-skills.
- **Extensions → Hub lists plugins and packs**, and a pack's install plan can be reviewed and installed from the console (`POST /v1/hub/install` with `type: "pack"`, `dry_run` for the plan).
- **`pkg/llm` exports the claude-code-cli model list pieces** so an app that drives the CLI through the library offers the same picker as the server: `ClaudeCodeCLIModelCatalog` (the built-in catalog, a copy), `ReadClaudeCodeCLIModelCache` (the ids the CLI cached in `~/.claude.json`, nothing else from that file), `ClaudeModelIDs` (the `claude-` ids of a live Anthropic Models API list) and `MergeClaudeCodeCLIModels` (aliases first, no duplicates). The server's `/v1/models` and setup wizard now use them.

### Changed

- **The new focus task form's goal field now takes multiple lines.** It is a `<textarea>` (4 rows) instead of a single-line text input: Enter inserts a newline instead of submitting, and ⌘/Ctrl+Enter starts the task (same as clicking Start). Pasting an image and the field's test id are unchanged; the guidance text no longer says "one line" and now mentions ⌘/Ctrl+Enter. The server already accepted multi-line goals as-is (trimmed, first line only for the auto title), so nothing changed there. ([#1305](https://github.com/devlikebear/tars/pull/1305))

### Fixed

- **A disabled MCP server or plugin no longer runs.** The disabled set was applied after the MCP runtime had started every server and built its tools, and after a disabled plugin had contributed its skills and MCP servers. A disabled skill or MCP server also stays listed in Extensions so it can be switched back on.
- **Hub installs and updates are safer and report what happened.** Package names from external hubs must be safe directory names; `skillhub.json` is written atomically under a lock, so concurrent installs no longer drop rows; skill and plugin updates carry on past a failing package; "Update all" also updates MCP servers and focus templates, counts them, and keeps the results when one fails; uninstall keeps the record when the files cannot be removed and clears the package's disabled state; a broken `skillhub.json`, an unreachable hub and a failed extensions reload are reported instead of hidden. `tars skill install` no longer requires `--yes` for a TARS Hub skill in a non-interactive shell, and the console installs TARS Hub skills from that hub explicitly, so a name another hub also has is not ambiguous.
- **Goal mode no longer loops on an agent that keeps asking questions.** Answering an agent's questions with "decide yourself" now draws on the push budget (once per answer turn), so an agent that asks again after every answer ends goal mode at the budget instead of running unbounded. The answers of one turn are grouped by the pipeline's own turn count, so an answer turn no longer re-sends every answer the stage ever got when the transcript turn count stays put. A build turn that only asks questions now counts toward the build turn cap, which blocks the stage. A turn refused by the model provider's usage limit (Claude Code's "You've hit your session limit", Codex's "usage limit") ends goal mode at once with the new `usage_limit` reason instead of retrying until the limit resets and spending the next allowance on the same loop. ([#1297](https://github.com/devlikebear/tars/pull/1297))

## [0.65.0] - 2026-10-19

### Changed

- **Settings → LLM no longer requires hand-editing raw JSON.** Providers, the three fixed tiers, and role defaults each get a row-based table — add/edit/delete a provider (alias, kind, auth mode, API key, base URL), a tier (provider, model, reasoning effort, max tokens), or a role default (role, tier) — with an "Edit as JSON" fallback still available per section for anything the table doesn't expose. Renaming a provider alias propagates to the tiers that reference it; removing a provider clears those tiers' reference instead of leaving it dangling. A loaded provider's API key shows blank with a "leave blank to keep the existing key" hint rather than ever displaying or resubmitting the server's masked value. `antigravity-cli` is now selectable as a provider kind in the console. ([#1285](https://github.com/devlikebear/tars/pull/1285))

## [0.64.0] - 2026-10-18

### Added

- **Focus mode can ask a second model to review the change before merge.** A task started with the new *Second opinion review* box (off by default; `second_opinion: {tier}` on `POST /v1/focus/pipelines`) has the first round of each review stage reviewed once more on the tier you pick — read-only, in a hidden worker session, from the diff the server reads, without seeing the first review's findings. Its findings join the same triage with a *second opinion* badge, and one both reviews reported becomes a single card marked *both reviews* (decided by file, title and line, not by asking a model). It never changes a stage transition or goal mode's policy: a failed review leaves a notice and the round goes on, and a restart mid-review raises the interrupted gate, whose retry runs it again. Creating refuses a tier that does not resolve or runs on antigravity-cli, and warns when the tier is chat's own model. ([#1281](https://github.com/devlikebear/tars/issues/1281))

### Changed

- **The config screen is now organized into tabs with search and Korean translations.** `/console/config` no longer lays all 181 fields out on one "Quick Start" grid; fields are grouped into 8 tabs (General/LLM/Chat & Tools/Automation/Channels & Remote/Agents/Extensions/Advanced) with a Basic/Advanced split inside each, one row per field (label, description, path) with a single control, and a sticky save bar that appears only when something changed and shows the restart notice once. The open tab is reflected in the URL (`/console/config/<tab>`). A new search box matches across all categories by label, description, YAML path, key, category name or env var name, grouped by category with match counts and highlighting, with filters for changed-from-default, env-overridden and unsaved changes (`/` to focus, Esc to clear). 108 basic/advanced field labels and descriptions are translated into Korean, falling back to the server's English text when missing, and `<html lang>` follows the chosen language. Badges are down to two (changed/secret). Closes the settings epic #1243 and issues #1238, #1239, #1241, #1242. ([#1283](https://github.com/devlikebear/tars/pull/1283))

## [0.63.0] - 2026-10-17

### Added

- **An open console tab now notices when the server starts serving a new console build and offers to reload.** `/v1/healthz`'s new `console_build` (the embedded `index.html`'s content hash, not the version — stable across two `main` builds only when the bundle itself hasn't changed) goes to every caller, unlike the loopback-only `version`. The server injects it into every served `index.html` as a meta tag so a tab learns its own value from the page it loaded; on the next SSE stream reconnect or the tab becoming visible again, a changed value shows a small, dismissible "TARS was updated — Reload" banner that never reloads on its own. Never shown under the Vite dev server. ([#1257](https://github.com/devlikebear/tars/issues/1257))

### Fixed

- **Initiative in live mode could greet twice in one evening.** A greet only required a presence gap followed by a fresh arrival, so coming back to the desk more than once after being away — even for a few minutes — re-triggered "welcome back" every time, each one usually ignored. A greet now delivers at most once per local calendar day; a second same-day arrival falls through to whatever else the tick would otherwise decide (a check-in, a silent body expression, or nothing) instead of being replaced with a new "nothing happened" reason, and a greet that was never actually delivered (console unreachable, speak composer unavailable) does not count, so the next arrival still greets. Restores correctly after a restart; no new LLM calls. ([#1269](https://github.com/devlikebear/tars/issues/1269))

### Changed

- **CASE is now an on-call meerkat.** The companion keeps its eight expressions, its one-shot actions (alert bounces, happy nods with its head, upset shakes, wary tilts, greeting waves a raised paw), its idle play and its cursor gaze, but they are drawn on a meerkat instead of the antenna robot: ears, eye patches, a nose, a torso, a laptop while a turn runs, and a chest chip that is now the only place a state colour shows (grey, amber, orange, green, dark grey). Still CSS and spans only, the same button size, and the same expression logic. All motion still stops under `prefers-reduced-motion: reduce`.

## [0.62.0] - 2026-10-15

### Added

- **`ClaudeCodeHarnessOptions.Restricted` passes Claude Code's `--restricted`.** It ignores the person's user, project and local settings files (their hooks and enabled plugins with them), drops the command-running built-ins and WebFetch unless `Tools` names them, and confines file tools to the working directories — while, unlike `SafeMode`, keeping the MCP servers given with `--mcp-config`. An embedding app that hands Claude Code its own tools over MCP (Linetta's built-in agent) can now switch the person's own setup off without losing those tools; `SafeMode` there leaves the model with no tools at all.

### Fixed

- **A focus pipeline's merge gate (G4) could open on a pull request with a merge conflict.** `gh` runs no `pull_request` workflow on a PR conflicting with its base, so it always has zero checks, which used to look exactly like a repository with no CI and go green after settling. A `mergeStateStatus: DIRTY` probe now gets a "Merge conflict with the base branch" finding (one per head commit, fixed with a merge — not a rebase or force push — and resolved by a dismissal) instead of green; `UNKNOWN` waits for the next probe rather than judging on stale information. A conflict that appears on an already-open G4's head (the base moved) closes it and returns to pr_review for the same finding, matching the existing request-changes flow. The pr_review and merge stepper chips and the G4 summary now show the conflict. ([#1253](https://github.com/devlikebear/tars/issues/1253))
- **gemini-native streaming no longer fails after 30 seconds, no longer passes a cut-off stream as a finished turn, and keeps parallel tool calls.** A streamed turn whose first chunk took longer than `HTTPTimeout` (30s by default) failed with a request error — common when the model composes a long function call, since Gemini does not stream function-call arguments. Streaming now drops the client timeout like the Anthropic and OpenAI providers do and is bounded by the caller's context. A stream that ends with a read error (connection reset, deadline, a line over the 1MB buffer) now returns a `stream` provider error instead of a partial or empty response. Two function calls without server IDs in separate chunks no longer both become `tool_call_0` with the second dropped: synthesized IDs count across the whole stream, and only server-provided IDs are deduplicated.
- **Initiative in live mode can go a full day without ever speaking.** Two causes: it read "console arrived"/"console is here" from the SSE event stream's subscriber count, which a tab left open (or the desktop tray's own subscription) keeps nonzero for hours with nobody actually there, so a real overnight return never re-triggered an arrival greeting; and a turn the focus driver or a pulse auto-resume sent on its own looked exactly like a typed message in the transcript, so a pipeline running unattended kept `LastUserAt` fresh and `Busy` on. The console now tells the server directly that a person is at the keyboard (`POST /v1/console/presence`, sent on open, on returning to a tab hidden 10+ minutes, and at most every 2 minutes of real input after that — independent of the CASE companion setting) and the server reads that instead of the subscriber count, with a 10-minute staleness window; a role `user` message the server wrote itself (`session.Message.Origin`: `focus`, `focus_qa`, `pulse`, `agent_run`) is excluded from `LastUserAt`, typing-detection `Busy`, the text signals' recent-message window, and reply tracking — a standalone notice like a cron reminder (role `system`) is unaffected and still counts, regardless of what kind of message came before it. `GET /v1/initiative/status` and `tars doctor` now also report the last presence signal's age and whether the console reads as present right now. None of this adds LLM calls: presence only feeds the existing Go signals, and the text-signal cache key is unaffected. ([#1249](https://github.com/devlikebear/tars/issues/1249))

### Changed

- **On macOS the desktop app is the whole install.** `TARS.app` now carries the tars server (`Contents/Helpers/tars`, the same binary as the release's `tars_*_darwin_*` archive), so `brew install --cask devlikebear/tap/tars-desktop` installs one thing instead of the app plus the `devlikebear/tap/tars` formula it depended on; the cask links the app's server to `bin/tars` so the `tars` command still works. Updating the app updates the server with it: when the running server is older than the app, the app restarts the service on the server it ships once no chat is running, instead of running `brew upgrade` and warning about an outdated server. Start server takes over a LaunchAgent an earlier install left (new `tars service start --adopt`, which keeps the plist's `--api-addr`), and `tars update` refuses the binary inside the app, whose signature a swap would break. The formula stays as the command-line install for machines without the app; when it is installed the cask leaves its `bin/tars` in place (the app still runs its own server). ([#1259](https://github.com/devlikebear/tars/issues/1259))
- **CASE now shows on the focus screens too.** The companion button and bubble appear on the focus home, pipeline, new-task and template screens (the sidebar stays hidden there); the focus pipeline screen's own session and its hidden Q&A session count as "already on screen" the same way the chat route's active session always has, so their pending/running lines and finished-turn cue stay out of CASE. Each focus screen's column only gives up as much of its own centering as CASE's bubble would otherwise land under — nothing above ≈1552px wide, scaling down to none at all below ≈1216px, where an open bubble free-floats over content like it already does everywhere else (a left-aligned row like a gate's Approve or a finding's Fix/Dismiss stays clear regardless; a right-aligned one like the stage instruction's Send can be covered there — closing the bubble clears it). ([#1247](https://github.com/devlikebear/tars/issues/1247))

## [0.61.0] - 2026-10-11

### Added

- **Initiative's text signals read the configured LLM instead of a local Kev/Laya server.** `initiative.backend: llm | jev` (default `llm`) answers the same atomic questions (`quiet_requested`, `user_strained`, `special_day`) through a new `initiative` LLM role (light tier by default), as strict JSON booleans — never a probability — with the same tool-free isolation `computer_use` uses (`pkg/llm.DecisionOnlyChatOptions`/`SupportsDecisionOnly`; antigravity-cli is excluded). The user's own words go with the call only when `backend: jev` is loopback or `backend: llm` resolves to the exact same provider pool alias as chat; otherwise only metadata is sent and the signals are skipped. A tick calls the backend only when some combination of text signals could change its actual decision, under a new daily call cap (`initiative.daily_text_calls`, default 60); `GET /v1/initiative/status` and `tars doctor` report the backend, model, whether it sends text and why, and today's call count. `jev` remains available for a local System One server. ([#1219](https://github.com/devlikebear/tars/issues/1219))
- **Initiative can actually speak.** `initiative.mode: live` (still off by default; enabling it still defaults to `mode: shadow`) lets a `greet`/`check_in` decision compose 1-3 lines through a new tool-free `initiative_speak` LLM role — unlike every other automation role, unmapped it falls back to chat's own tier, not light — and writes them as a real `assistant` message to the main session (never a synthetic user message), tagged with `intent`/`entry_id` metadata. Delivery is console-only: TARS speaks only while the console is connected, announced through the existing `category: "companion"` event (#1192) so CASE's bubble shows the first line and a click goes to the message, which the console marks "TARS spoke first". A resuming CLI provider (claude-code-cli/antigravity-cli) gets a one-time hidden `<initiative-context>` note on the next user turn so a reply to the greeting isn't read out of context, without resending the whole transcript. A failed compose or write backs off (5m doubling to 60m) instead of retrying every tick, under a new daily call cap (`initiative.daily_speak_calls`, default 12); the cooldown and daily spoken-count only count an actually delivered speak. The ledger never stores the words, only the delivery outcome. ([#1220](https://github.com/devlikebear/tars/issues/1220))
- **Initiative tracks whether a delivered speak got a reply.** Every live-mode speak that is actually delivered now resolves to `replied` (a main-session message arrives within `initiative.reply_window`, default 30m), `ignored` (the window elapses with none), or `stopped` (a reply within the window reads as a quiet request — the same `quiet_requested` text signal already read that tick, no new keyword match or LLM call) — judged in Go and recorded as a separate, textless ledger line. Consecutive `ignored` outcomes double the cooldown in force (capped at 8x, reset by one `replied`); `stopped` silences the rest of that local day. `GET /v1/initiative/status` and `tars doctor` report today's and the recent replied/ignored/stopped counts, the cooldown now in force, and whether today is stopped. Separately, IDENTITY.md's "When I speak first" / "먼저 말할 때" section (when present) is the speak-composer's tone guidance instead of the whole file, and USER.md's "Speaking first" / "먼저 말하기" section carries the user's own free-form preferences into the text-signal read and the composer's context, prioritized so it survives truncation; `tars init`'s templates now include both sections. ([#1221](https://github.com/devlikebear/tars/issues/1221))
- **Initiative can deliver a live-mode speak over Telegram when the console is away.** New opt-in `initiative.telegram` (default `false` — turning it on sends a real message to your phone) lets a decided greet/check_in that the console cannot show go to Telegram's default paired chat instead, once the main-session write has already succeeded (delivered either way; a Telegram send failure only leaves a textless `channel`/`channel_error` on the entry, never changing delivery or the cooldown/daily-cap pacing). Console and Telegram never both receive the same speak — console wins whenever connected. `tars doctor` reports the opt-in state, bot-token/pairing readiness, and the last delivery's channel. ([#1221](https://github.com/devlikebear/tars/issues/1221))
- **Add your own finding to a Focus review.** In the review and PR review stages the pipeline screen has an "Add a finding" input: a title, and optionally a scenario, file, line and severity. The finding becomes a card marked as yours in the round already running — the open triage, or the next one when a turn is still working — and is listed in the same fix turn as the agent's accepted findings. "Add to fix" adds it already decided, so it needs no second click; in PR review that sends the fix round at once when nothing else waits for a decision. Until now a problem you found reading the diff had to go through a decision card's answer (which the fix prompt left out) or a typed instruction (which only produced findings to decide again). Also `POST /v1/focus/pipelines/{id}/findings`; goal mode treats these like any finding. ([#1196](https://github.com/devlikebear/tars/issues/1196))
- **CASE can take a server-sent cue.** A `category: "companion"` SSE event now carries an `expression` (and optionally a one-line `message` and `session_id`); CASE shows that face, and — when there is a line — opens its bubble with it above the "waiting on you" list, navigating there on click. The sender (initiative, #1000) is not wired up yet — this is the receiving side and wire format only. An unrecognized expression, a stale (60s+) or replayed event, or one about the session already on screen is ignored or suppressed, and the event never reaches the general notification list, unread count, or desktop notifications. ([#1192](https://github.com/devlikebear/tars/issues/1192))

### Changed

- **Asking CASE a question answers in the bubble, not a new session.** Typing into CASE's own input used to open a new session and copy the words into its composer, stacking a session for every "anything new?". It now sends a normal chat turn to the main session (no new session, no new server endpoint) on the light tier for that turn only — the session's own pinned tier is untouched — and streams the answer into the bubble as plain text, capped with a "Continue in chat" link to the full turn. Asking while already looking at the main session answers in that thread instead of duplicating it in the bubble; asking while it is busy elsewhere refuses to send and keeps the typed text. ([#1236](https://github.com/devlikebear/tars/issues/1236))
- **CASE's e2e coverage and docs catch up with what it actually does.** New Playwright specs cover a pending approval in another session badging CASE and opening its bubble (clearing once answered), the active session's own pending approval staying out of CASE (#1194 regression guard), the empty-state bubble, and a server-pushed failure line with its own dismiss; the Korean workbench check now also reads CASE's bubble. `README.md` and `config/tars.config.example.yaml` no longer describe the removed Poke/Suggest/Feedback buttons or call CASE "visual-only". ([#1193](https://github.com/devlikebear/tars/issues/1193))
- **CASE plays, instead of just sitting there.** `happy`/`wary`/`greeting`/`sleepy` now actually trigger — on a turn finishing, a warning event, returning after the console was hidden ten minutes or more, and five quiet minutes with nothing waiting (a drifting pointer or a scroll counts as being there, same as a click or a keystroke, so reading without clicking does not put CASE to sleep under you) — and every expression change into `alert`/`happy`/`upset`/`wary`/`greeting` plays a one-shot bounce/nod/shake/tilt/antenna-wave; `working` pulses its antenna tip and `sleepy` breathes with a drifting `z` for as long as they hold. Idle and ignored, CASE looks around, yawns or winks every 60–180 seconds, and its eyes lean a few px toward a nearby pointer — both are decoration only, never changing the expression or badge. All of it is off under `prefers-reduced-motion: reduce` (the cue-driven expression changes still happen; only the motion does not) and pauses while the tab is hidden. The float, actions and idle play all live on an inner, `pointer-events: none` layer now, so none of them can grow or move CASE's own clickable area over a neighbouring button, the same hazard #1194 hit with the bubble. ([#1191](https://github.com/devlikebear/tars/issues/1191))

### Fixed

- **A session with one long message can run again.** The transcript was read line by line with a 64KB limit per line, so a single longer message — a tool result, a pasted file, a pull request body inside a focus prompt — made every read fail with `bufio.Scanner: token too long`: no chat turn, no compaction, no history, and a focus pipeline stuck on a "Turn failed" gate that failed the same way on each retry. Transcript lines are now read at any length, and the same goes for the other files TARS appends to: the initiative ledger (a corrupt or oversized line is skipped and the rest still restores the cooldown and today's counts), cron run history, the automation audit log, usage and signal logs, the memory inbox, experiences and notes, the skill extraction inbox, and the console auth stores. The focus gate for a turn that could not be prepared now shows the cause (`auto compaction failed: …`) instead of only the summary. ([#1231](https://github.com/devlikebear/tars/issues/1231))
- **Qwen-family models on LM Studio (and other local OpenAI-compatible servers) answer instead of returning an empty reply.** Chat sends its prompt as two system messages, and the chat templates of these models reject a second one ("System message must be at the beginning"), so every turn failed. The `openai`, `kimi` and `gemini` providers now send the system messages a request opens with as one, joined with a blank line; a system message later in the conversation stays where it is. ([#1211](https://github.com/devlikebear/tars/pull/1211))
- **An error a server reports inside a streamed reply fails the turn.** LM Studio answers 200 and then sends `event: error` with the reason. That chunk was read as an empty one, so the turn ended with an empty assistant message, zero tokens and no error. A streamed chunk with a top-level `error`, or one belonging to an SSE `error` event, is now returned as a provider error with the server's message. ([#1211](https://github.com/devlikebear/tars/pull/1211))
- **On Windows, a server started by the desktop app or `tars init` no longer flashes a terminal window on every turn.** Both started `tars serve` with `DETACHED_PROCESS`, which leaves the server with no console, so Windows opened a new console window for each console program the server ran (the claude CLI, the exec tool's shell, git, gh) — 34 in one chat turn. The server is now started with `CREATE_NO_WINDOW`: it owns a console that has no window and its child processes inherit it. The desktop fix needs the new `tars-desktop`; a server started from a terminal was never affected. ([#1244](https://github.com/devlikebear/tars/pull/1244))

## [0.60.0] - 2026-10-10

### Added

- **`POST /v1/focus/pipelines` takes `start: true` to have the server send the first turn.** A pipeline created outside the console (API, script, desktop) used to sit at `plan:active` with no turn, because the first turn is a chat request the console sends. With `start: true` the server driver sends the kickoff (or the goal) like every later turn, the response says `started: true`, and the pipeline holds the text as `pending_turn` until the turn completes — a first turn that fails raises the blocked gate instead of leaving the pipeline idle. Without `start` nothing changes: the caller sends the first turn, as the console still does so pasted images ride along. The console sends no kickoff to a pipeline whose `pending_turn` is set, so a server-started pipeline never gets two. ([#1195](https://github.com/devlikebear/tars/issues/1195))

### Changed

- **The console companion bot (CASE) tells you what is waiting on you, instead of showing fixed scripted buttons.** The Poke/Suggest/Feedback buttons and their canned replies are gone; the bubble is now a list of lines (approvals waiting, unattended approvals waiting, running turns, recent failures) built from `GET /v1/chat/activity` and the event stream — clicking a line opens that session or Ops. With nothing waiting, the bubble is empty and only the input stays, which still hands a typed question off to the full chat. The bubble opens by itself only for a new approval wait or a new failure, closes itself again once that is resolved, and leaves out the pending approval and running turn of the session the chat route already has on screen (its thread shows those on its own). ([#1189](https://github.com/devlikebear/tars/issues/1189))
- **CASE got a mouth, and eight expressions that actually look different from each other.** Eyes, mouth, eyebrows and the antenna tip change shape for `neutral`, `working`, `alert`, `happy`, `upset`, `wary`, `sleepy` and `greeting` (`working`'s eyes glance up and its antenna tip becomes a ring, `greeting`'s eyes sparkle into a four-point star), all in CSS (no new image/font/library asset). The old colour dot next to the mouth is gone — it read as a second mouth; a state colour, when one is useful, now rides only on the antenna tip, and eyebrows stay hidden unless they carry meaning (`alert`/`upset`/`wary`). A pure `companionExpression` function in `lib/companion.ts` picks one from CASE's current waiting/running/failed state, replacing the old six-mood model; `happy`/`wary`/`sleepy`/`greeting` are drawn now but only wired up to their triggering events in a follow-up. The shapes read correctly under `prefers-reduced-motion: reduce`. ([#1190](https://github.com/devlikebear/tars/issues/1190))
- **README and the tars-site docs refreshed for the current console.** README was still tracking `v0.54.0` and describing the pre-#971 console (Mission Control at `/console`, no Focus mode). It now tracks `v0.57.0`, drops notes that no longer apply, rebuilds the Console Pages table from the live navigation (session board at `/console`, the old dashboard moved to `/console/system`, Focus added), documents Focus Mode / Session Worktrees & Permissions / background turns / the `claude-code-cli` and `antigravity-cli` providers, and adds a Winget install block. A new `make console-screenshots` (Playwright, its own ports/workspace, excluded from `console-e2e` and CI) drives a real server + mock LLM through a scripted demo to capture 6 reproducible screenshots replacing the August-2026 set, and scrolls the Settings page's Remote Access card out of frame so it does not shell out to the real `tailscale status` and leak the capturing machine's device name into a public screenshot. ([#1187](https://github.com/devlikebear/tars/pull/1187))

## [0.59.0] - 2026-10-09

### Added

- **Old sessions are archived, then deleted, by themselves.** A session not touched for 7 days is archived: hidden from the lists, nothing removed, and unarchiving brings it back. A session that stays archived and untouched for 30 more days is deleted. Pinned sessions and the main session are never touched, nor is a Focus pipeline still running in goal mode or waiting on its pull request, and a session used again after it was archived is not deleted. You get a notification three days before a deletion, and after upgrading nothing is deleted for the first three days, so a session you archived by hand long ago is not gone the moment the server starts. Set `runtime.session.auto_archive_days` / `auto_delete_days` to change the ages; 0 turns that step off. Every step is in the automation audit (`session_retention`). ([#1185](https://github.com/devlikebear/tars/pull/1185))

### Fixed

- **Deleting a session removes everything kept beside it.** Its task file and its work ledger records used to stay behind; they now go with the transcript, checkpoints and pipeline. Files a session wrote under `artifacts/` are left, and worktree changes are committed to the session's branch before the folder is removed. ([#1185](https://github.com/devlikebear/tars/pull/1185))

## [0.58.1] - 2026-10-09

### Changed

- **The work ledger keeps only the newest revision of a session**, as it already did for agent runs. Every save of a session's tasks used to be stored as a new full copy; one workspace had 851 revisions of 99 sessions in an 11.8 GB ledger. A revision with something attached to it afterwards (an attempt, approval, schedule, receipt, or child work) is kept. ([#1183](https://github.com/devlikebear/tars/pull/1183))
- **Evidence for a check over the whole workspace records one tree digest** instead of a digest per file. The digest still changes when any file does; a check with declared paths lists them as before, up to 256 files. ([#1183](https://github.com/devlikebear/tars/pull/1183))

### Fixed

- **The server starts in seconds on a workspace with Focus sessions.** `tars serve` took about two and a half minutes to listen, and starting it again during the wait began the wait over, so the desktop window sat on "Waiting for the TARS server". Startup read the whole work ledger before listening, and the ledger had grown because every verification command stored a digest of every file in the workspace and every task save was kept. Startup now waits only for the ledger's structural checks; the content check and the one-time cleanup of old revisions run after the server is up. Measured on a copy of the affected workspace: 80 s before listening became 4.7 s on the first start (plus about 38 s of background cleanup, once) and 0.4 s after that, and the ledger went from 11.8 GB to 266 MB. ([#1183](https://github.com/devlikebear/tars/pull/1183))
- **The work ledger no longer leaks a file handle when a query is cancelled.** A ledger query whose context was cancelled just as it returned its first row left its statement unfinalized in the sqlite driver, and a connection with an unfinalized statement keeps the database file open even after it is closed. The scheduler polls with a context that is cancelled on shutdown and chat turns cancel theirs, so a long-running server slowly collected open handles on `ledger.db` (and such a query could hold a read transaction that keeps the write-ahead log from being checkpointed); on Windows the file could not be removed or replaced after the store was closed. Fixed by moving `modernc.org/sqlite` from 1.39.1 to 1.42.2, which closes those rows. ([#1182](https://github.com/devlikebear/tars/pull/1182))

## [0.58.0] - 2026-10-09

### Changed

- **Focus end-to-end goals are off unless a task turns them on.** A plan's checks are now its `verify` shell commands only; a check of the running app goes there as a script (a Playwright spec, `curl` against the build). The New task screen has an "End-to-end goals" checkbox (`e2e: true` on `POST /v1/focus/pipelines`) for work that wants TARS's `computer_use` to drive the screen after them. Without it a pipeline is not told about `e2e`, drops the fields from a plan that lists them, and never runs a goal. They were on for every task, and two days of runs showed why that was wrong as a default: a goal costs a model call per step, runs on your own desktop, reads only the accessibility tree (so it could not confirm what a screenshot or a video shows, and lost everything past the first few hundred elements of a long page), and kept a review looping on failures no code change could fix. ([#1179](https://github.com/devlikebear/tars/pull/1179))
- **An end-to-end goal must name its app.** A goal has to start with `@AppName`; one that does not fails without touching the screen. Before, it acted on whatever window was in front — in real runs that was an unrelated browser tab. ([#1179](https://github.com/devlikebear/tars/pull/1179))
- **Goal mode stops at a review blocked on an end-to-end goal** instead of retrying it until the retries or the usage limit run out, and says so on the pipeline. ([#1179](https://github.com/devlikebear/tars/pull/1179))

### Fixed

- **Session cost on `claude-code-cli` is no longer counted many times over.** The CLI reports a session's running total on every resumed turn, and TARS added that total to the ledger each time, so a ten-turn session showed the sum of ten growing totals — about $440 for a session that cost $19. Each turn is now recorded with what it added. The status bar, the board's monthly cost, usage limits and analytics all read the corrected figure; rows already in the ledger keep their old values, and the first resumed turn after a server restart is recorded without a cost. ([#1180](https://github.com/devlikebear/tars/pull/1180))
- **Pulse no longer calls a model every minute.** While any session sat stalled or failed, the watchdog asked the LLM to classify the same signals on every tick — on a `claude-code-cli` setup that was a full Claude Code run per minute on the standard tier (about 870 calls in 16 hours), and every one failed because a CLI provider cannot be handed the `pulse_decide` tool. Pulse now decides in Go from what the signals already say (run the allowed autofix that is ready, compress logs on a disk warning, notify at or above the minimum severity, otherwise ignore) and acts on a situation once: unchanged signals are left alone for 6 hours, with a short doubling retry after a tick that failed or fixed nothing. `automation.pulse.decider: llm` brings the model back for those who want it — on the light tier by default (`pulse_decider` used to fall through to the default tier), asked only when the signals change, and with a JSON reply on CLI providers so it works there. ([#1178](https://github.com/devlikebear/tars/pull/1178))

## [0.57.1] - 2026-10-09

### Fixed

- **Plans come back in the language you asked in.** A Korean request got an English plan, in Focus mode (plan card, reports, findings) and in ordinary chats (`tasks` plan and contract): the instructions around the request are English and nothing said which language the answer is for. Focus stage guidance and the system prompt now say to write replies and plan fields in the language of the request; code, commands and paths stay as they are, and a pull request draft follows the repository's own language. ([#1176](https://github.com/devlikebear/tars/pull/1176))

## [0.57.0] - 2026-10-08

### Added

- **An approved Focus plan can be edited.** After the plan gate, the goal and the check lists (`verify`, `e2e`, `e2e_setup`, `e2e_teardown`) can still change; tasks, stages and limits cannot, and no stage moves. Ask in the chat — the agent uses the new `focus_plan_edit` tool, or a `<focus-plan-edit>` block on CLI providers — or call `POST /v1/focus/pipelines/{id}/plan`. Each edit leaves a "plan edited" card listing what changed. ([#1173](https://github.com/devlikebear/tars/pull/1173))
- **Focus end-to-end goals check the work's own build.** `computer_use` only drives what is on screen, so a plan can now list `e2e_setup` shell commands, run in the working folder before the goals on every verification to build and launch the change, and `e2e_teardown` to stop it afterwards. A plan with goals but no setup is flagged on the plan card. ([#1173](https://github.com/devlikebear/tars/pull/1173))
- **Pick a folder from a dialog in Focus mode's New task.** A Browse button next to the folder field opens the folder dialog the Files panel uses; typing a path and the recent-folder chips work as before. ([#1172](https://github.com/devlikebear/tars/pull/1172))

### Changed

- **End-to-end goals no longer run after a failed verification or setup command** in a Focus review: the failed command is the failure, instead of a goal reporting on a stale screen. ([#1173](https://github.com/devlikebear/tars/pull/1173))

## [0.56.0] - 2026-10-08

### Added

- **A Focus task can reach more than one folder.** Focus mode (and folder-scoped chat creation) now accepts extra folders alongside the primary one. The primary folder stays the only *active* one — it's the one isolation, the git/PR probe, and the release train work from — while the extra folders are registered as reachable work dirs: read/write access for the session's tools and, for claude-code-cli, an extra `--add-dir` per folder. The New Task form gains an "Add folder" list (up to 7 extras) below the primary folder field. ([#1170](https://github.com/devlikebear/tars/pull/1170))
- **Release jobs submit TARS and TARS Desktop to winget.** The Windows zips are rendered into `microsoft/winget-pkgs` manifests as portable packages `Devlikebear.TARS` (`tars.exe` plus `share/`) and `Devlikebear.TARS.Desktop` (depends on the server). A new `update-winget` release job opens one pull request per package from the `WINGET_TOKEN` owner's fork, and only warns when that secret is missing. `releasectl winget-manifests --out DIR` renders the same manifests for a manual submission. ([#1169](https://github.com/devlikebear/tars/pull/1169))

### Changed

- **A winget install is upgraded by winget only.** `tars update` refuses a `tars.exe` under `Microsoft\WinGet\Packages` and points to `winget upgrade Devlikebear.TARS`; the desktop app skips its own update and the server's there, as it does for Homebrew, and looks for `tars.exe` in winget's package folder. ([#1169](https://github.com/devlikebear/tars/pull/1169))

## [0.55.0] - 2026-10-08

### Added

- **Focus mode's `dev` template ends with a release stage, and its end-to-end checks now run through `computer_use`.** The built-in `dev` template now ends `… → merge → release`: the agent checks out the latest default branch, bumps the version the repository's own way, and follows its release process. A plan's `e2e` list is now plain-language goals (`"@App do the thing"`) run through the same engine as the `computer_use` chat tool, rather than shell commands — a missing backend or driver now skips the check instead of failing the stage.

## [0.54.0] - 2026-10-08

### Added

- **Edit Focus templates in plain language.** A new page, `/console/focus/templates`, lists the Focus mode templates and lets you describe a change in words ("add a security review stage after build"). TARS drafts the result, shows a per-stage before/after, and writes nothing until you save; you can keep refining the draft, discard it, or delete a template of your own. Editing a built-in template always produces a copy under a new id, so built-ins are never replaced or removed. Saving and deleting need the admin role. `POST /v1/focus/templates/draft`, `PUT`/`DELETE /v1/focus/templates/{id}`.

### Fixed

- **Sign out no longer traps you on a server with auth off.** With `api.auth_mode: off`, **Sign out** switched the console to the login form although no password account exists in that mode, so no password could pass and repeated tries hit "Too many attempts"; only reloading the window got you back. The console now asks the server after signing out and shows the login form only when a login is required, and the header offers no sign-out while auth is off.

## [0.53.0] - 2026-10-07

### Added

- **Paste images into a focus task's goal.** Pasting a screenshot into the goal field of Focus mode's New task form attaches it to the pipeline's first turn, as pasting into the chat composer does. Up to five images, each shown as a thumbnail that can be removed before starting.

- **The macOS desktop app now updates the server.** Updating the desktop app left a Homebrew-installed server at its old version, with only a dialog telling you to run `brew upgrade`. The app now does it: two minutes after it starts and every six hours (and at once from **Check for updates…**) it runs `brew update` and asks Homebrew whether `devlikebear/tap/tars` is outdated; if so, and no chat is running and nothing waits on an approval, it runs `brew upgrade` and restarts the launchd service onto the new version. A server that launchd does not run is updated but not restarted, and the notification says so. A formula pinned with `brew pin` is left alone. A macOS install made with `install.sh` is updated with `tars update`, as on Windows. This works against servers of any version, since the app drives Homebrew itself.

## [0.52.0] - 2026-10-07

### Added

- **Focus 템플릿** — 포커스 파이프라인이 개발 워크플로(계획 → 구현 → 리뷰 → PR → PR 리뷰 → 머지) 하나만 지원하던 것을 템플릿으로 넓혔다. 템플릿은 단계 목록이고 각 단계는 여섯 개발 단계 중 하나의 동작(kind)으로 돈다: 이름·개수·단계별 지시문은 템플릿이 정하고, 단계 전환은 지금처럼 사실(계획 승인, 검증 명령 종료 코드, 지적 triage, PR 상태)로만 결정된다. 내장 템플릿은 `dev`(기본, 기존과 동일), `writing`(구상 → 초고 → 퇴고), `research`(범위 → 조사 → 보고서 → 검증). 자기 템플릿은 `<workspace>/focus-templates/*.yaml`(또는 `.yml`, `.json`)로 추가한다 — `name`, `stages[].{id, kind, label, instructions, fix_instructions}`; 첫 단계는 `plan`, `build`·`review` kind는 원하는 id로 여러 개 둘 수 있다. 잘못된 파일은 건너뛰고 새 작업 화면에 개수를 알린다. 새 작업 화면에 템플릿 선택이 생겼고 스테퍼·그래프·계획 게이트가 템플릿의 단계를 보여 준다. `GET /v1/focus/templates`, `POST /v1/focus/pipelines`의 `template`.
- **Focus 목표 모드** — 목표를 한 번 주면 끝까지 간다. 목표 모드인 파이프라인은 서버가 게이트를 스스로 결정한다: 계획·PR 초안·머지를 승인하고(머지 게이트는 지금처럼 CI가 초록일 때만 열린다), 리뷰 지적은 `low`만 dismiss하고 나머지는 고치게 하며, CI 실패·리뷰 코멘트는 고치게 하고, 에이전트의 질문에는 "스스로 정하라"고 답한다. 반복 한도·같은 실패 반복·실패한 턴·서버 재시작·형식 없는 응답으로 멈추면 다시 민다. 재시도는 예산(기본 20회)에서 빠지고, 다 쓰면 그 자리에서 멈춰 알림을 보낸다. 실패한 턴은 30초부터 두 배씩(최대 15분) 기다렸다 다시 시도한다. 목표 모드 동안 세션 권한 모드는 `auto`이고 끝나면 이전 값으로 돌아간다. 새 작업 화면의 체크박스나 파이프라인 헤더의 **◎ 목표 모드** 토글로 켜고(admin 권한 필요), 토글·파이프라인 중지·실행 중인 턴의 Stop으로 끈다. 모든 자동 결정은 automation audit(`focus_goal_mode`)에 남는다. `POST /v1/focus/pipelines/{id}/goal`.

## [0.51.0] - 2026-10-06

### Added

- Direct Console settings editing: search and filter typed fields, edit providers and tier bindings without the wizard, and inspect saved, environment-effective and running values. Save separately or apply with an explicitly confirmed server restart and connection recovery guidance.

### Fixed

- Settings PATCH validates types and the complete candidate before atomic persistence. Provider edits preserve omitted or masked credentials and literal environment references across flat, nested and mixed YAML; invalid aliases, role bindings and authentication modes are rejected before saving.

## [0.50.0] - 2026-10-06

### Changed

- **Computer use is enabled by default and uses the configured light LLM.** `computer_use` reuses the existing provider credentials through the `computer_use` role (default: light), so no separate Jev API key is required. Set `tools.computer_use.enabled: false` to disable it, or `tools.computer_use.backend: jev` to keep using a hosted/local System One server. LLM decisions select only supplied actions, element IDs and input keys; they do not invent confidence scores. Existing confirmation, secure-field privacy and observation gates remain, with deterministic confirmation for known send/delete/purchase controls and Return. Token counts and costs follow the selected backend, and doctor reports its setup. Explicit `expose_values: false` now reliably withholds field contents. Claude Code decision calls disable built-in tools; antigravity-cli is unavailable for this role because it cannot disable its native tools.

### Added

- **Windows 설치 릴리스와 `install.ps1`** — 릴리스에 Windows 서버 아카이브 `tars_<version>_windows_amd64.zip`(`tars.exe` + `share/`)을 추가했다. macOS 러너에서 CGO 없이 교차 빌드하고, 새 `verify-windows-asset` job이 windows-latest에서 `install.ps1`로 실제 설치한 뒤 `tars.exe --version`을 확인해야 릴리스가 게시된다. `checksums.txt`는 이제 모든 서버·데스크톱 아카이브를 담는다. 새 `install.ps1`(`irm https://raw.githubusercontent.com/devlikebear/tars/main/install.ps1 | iex`, Windows PowerShell 5.1 이상)은 관리자 권한 없이 `%LOCALAPPDATA%\Programs\TARS`에 설치하고 사용자 PATH에 추가하며, 설치 전에 아카이브를 `checksums.txt`로 검증한다. `-Desktop`은 데스크톱 앱을 같은 폴더에 함께 설치하고, `-StartAtLogin`은 로그인 시 트레이로 시작하는 바로가기를 만든다. 다시 실행하면 그 자리에서 업데이트하며, 실행 중인 `tars.exe`·`tars-desktop.exe`는 `.old`로 옮기고 교체한다(다음 실행 때 지움). 데스크톱 앱은 Windows에서 이 설치 폴더에서도 서버를 찾는다. 이 아카이브는 이 변경 이후의 다음 릴리스부터 올라간다.
- **`tars update`와 Windows 자동 업데이트** — 새 `tars update`는 `install.ps1`·`install.sh`로 설치한 tars를 최신 릴리스로 바꾼다. 아카이브를 `checksums.txt`로 검증하고 `tars(.exe)`와 `share/`만 풀며(아카이브 밖을 가리키는 항목은 거부), 실행 중인 파일은 `.old`로 옮긴 뒤 교체한다(Windows는 실행 중인 파일을 덮어쓸 수 없지만 이름은 바꿀 수 있다). 그다음 `--server-url`에서 도는 서버를 `POST /v1/admin/restart`로 재시작해 `/v1/healthz`가 새 버전을 보고할 때까지 기다린다. `--check`는 확인만, `--yes`는 묻지 않고, `--json`은 결과를 JSON으로 낸다. 개발 빌드와 Homebrew 설치는 거부한다(Homebrew는 `brew upgrade`). Windows 데스크톱 앱은 시작 2분 뒤와 6시간마다 이를 실행해 서버를 최신으로 유지하되, 재시작이 진행 중인 채팅 턴이나 승인을 기다리는 무인 실행을 끊으므로 `/v1/chat/activity`에 아무것도 없을 때만 설치하고 그렇지 않으면 15분 뒤 다시 본다. 새 데스크톱 앱이 나오면 버전마다 한 번 알리고, 알림이나 트레이의 Check for updates…를 누르면 설치한다(이 메뉴는 서버 업데이트도 바로 실행한다). 서버가 앱보다 오래됐다는 Windows 안내에서는 Homebrew 명령 대신 `tars update`를 알려 준다.

## [0.49.1] - 2026-10-06

### Removed

- Removed unreachable `internal/` code: the Codex credential wrappers, an unused server root command and policy/verification adapters, the proof verifier's unused subject digest, reflection's severity type, and the orphaned `internal/fileuri` package. Tests that reached live code through the removed wrappers were kept and call the live functions.

## [0.49.0] - 2026-10-05

### Changed

- **Console Agent Runtime views.** Removed the flow graph because tree shows the same parent/child structure; list, tree and Gantt remain. The run-detail cost card is now hidden when the run has no recorded positive cost or token counts.
### Removed

- Removed the unused fork-insight promotion feature: GET/POST `/v1/admin/sessions/{id}/promotions`, candidate extraction and Memory Inbox queuing, and console API helpers and types. Forking a chat from a message remains supported.

### Fixed

- Session health no longer flags healthy native sessions for message count when context usage is known, or for default high-risk tools gated by permission modes. Context warnings show the measured percentage; only auto mode warns about high-risk tools running without asking and recommends choosing a permission mode. CLI behavior is unchanged.
- The Changes panel shows a turn's changes after the session's worktree has ended. Diffs between two checkpoint commits ran git inside the checkpointed folder, so once a worktree was kept or discarded every turn in it answered "could not load changes" (a 500 from `…/checkpoints/{turn}/diff`). They run in the shadow repository now, as do the checkpoint store's ref and cleanup commands, so retention also works for folders that are gone.
- The sidebar's "All" filter and the side-session picker no longer list subagent worker sessions (13 of 32 rows on the reviewed server). They are under the "Worker" filter.
- Mission Control's "Active plans" tile counts plans nothing has touched for a day apart ("2 stalled"), as the Plans page does.
- `exec` with `background: true` no longer answers `exit_code: 0` for a process that has only started. The start response carries no exit code and says to use `process` `wait` for it.
- A goal turn can end with a report again. A message containing words such as "memory", "earlier", "history", "이전" or "자세히" set `tool_choice: required` on every LLM call of the turn, so the model could never answer in text: it finished the work, then repeated its last command until the repeated-call guard ended the turn with an error and no reply. The agent loop now applies a forced tool choice to the first call only, and chat no longer forces one for those words at all (they still widen what the prompt recalls).
- The goal judge sees what the turn's tool calls did. It read only the request and the last reply, so a reply could claim a passing test that failed or never ran. It now also gets the turn's last six tool calls with their outcome and the number that failed, and is told to trust that over the reply.
- `tars service start` sets a service log larger than 32 MB aside as `<log>.1` (replacing the previous one). launchd appends to these files and nothing trimmed them; on a server in daily use the stderr log had reached 307 MB.


## [0.48.0] - 2026-10-05

### Changed

- **Console menu review.** Every console page was opened on a live server and given a verdict (keep, improve, shrink, remove); the verdicts and the plan are in `docs/decisions/console-menu-review.md`. First changes: the Logs page opens at INFO instead of a wall of DEBUG request tracing, and a log level is now a floor (`level=warn` returns warnings and errors; it used to return warnings only). Agent Runtime no longer describes `subagents_orchestrate` as opt-in, and the Approvals subtitle says what the page lists. Mission Control is now focused on status and notifications, with active plans, agent runs, Cron jobs, sessions, and continue-working lists left to their dedicated pages. The Plans page marks a plan with work left that nothing has touched for a day as stalled, and the Pulse page leads with status and keeps its reference text collapsed.

### Fixed

- The memory inbox no longer fills with the agent's own status reports. Nightly reflection queued any assistant reply containing "completed" or "resolved" (or "완료", "해결") as a `task_completed` or `error_resolved` memory candidate, holding the reply's first 220 characters. Agents end most turns that way, so on a server used for coding all ten pending candidates were lines such as "Verification complete" and "Plan and contract ready". Only the user's message is read now (a stated preference is still queued); what an agent wants kept it saves with the memory tool. Candidates already in the inbox are not touched.
- A session goal's auto-continue tells the agent why the judge is not satisfied. The judge reads only the request and the agent's last reply, and the continue message was a fixed "keep working toward the goal". An agent that had finished and ended its turn without a report was told to keep working with no hint of what was missing; it re-ran its last check until the repeated-call guard ended the turn with an error, leaving the goal active. The message now carries the judge's reason and says that finished work wants a report of what was done and the verification results, not a repeat.
- **A server with no `log.level` logged at DEBUG, not at the documented default of INFO.** Every HTTP request and every LLM request and stream payload (secrets redacted, prompts not) went to the runtime log and to the service's stderr log. On a server in daily use the runtime log was 58 MB and the launchd stderr log, which nothing rotates, 264 MB. An unset or unknown level is now INFO. Set `log.level: debug` (or run `tars serve --verbose`) to get the old output.
- A turn that ended in an error keeps its tool calls in the session. When a turn stopped with no reply text (a loop guard, a provider failure), only the tools an upstream CLI provider had run were saved; with a native provider the transcript was left with the user's message alone, however many commands and edits the turn had made. All of the turn's tool calls are saved now. They are for the console: the model's history still skips tool calls that have no reply after them.

### Removed

- The session lineage page (`/console/sessions/graph`). It drew the tree of forked chats and had been out of the nav since #931; on the reviewed server it showed 30 sessions and no fork. Forking a chat from a message is unchanged.

## [0.47.7] - 2026-10-05

### Fixed

- **A flow step's token and cost budgets counted nothing.** Each attempt of a durable subagent flow step reported zero tokens and zero cost unless the run used consensus mode, so `max_tokens` and `max_cost_usd` in a flow's policy could never be reached and a failing step kept its retries however much it had spent. An attempt now reports what its run's LLM calls spent, read from the usage log. The budget is checked when an attempt ends: it stops further attempts of the step, it does not cut short one that is running. Cost stays zero for providers whose price is unknown (subscription CLIs, for example); the token budget works for all.

## [0.47.6] - 2026-10-05

### Fixed

- **The `process` tool comes with `exec` again.** The system prompt and the `exec` tool both tell the model to run anything longer than about 30 seconds with `background: true` and then call `process` with `wait`, but `process` had been left out of the default tool set since 0.31.48, when nothing used it; `process wait` and that instruction arrived nine days later and the tool stayed hidden. A model that followed the instruction started a background command and had no way to wait for it, read its output or stop it. `process` is now offered whenever `exec` is, and stays off when `exec` is disabled for the session.
- `process` reports the exit code of a finished command when it is 0. The field was left out for a clean exit, so the model could not state the exit code it was asked for.

## [0.47.5] - 2026-10-05

### Fixed

- The Work Ledger's write-ahead log (`work-ledger.db-wal`) no longer stays as large as the biggest write it ever carried. After the one-time compaction in 0.47.3 it was left at 428 MB next to a 426 MB database. The log is now capped at 64 MB after a checkpoint, emptied after a compaction, and a log left large by an earlier version is cut back at the next start.

## [0.47.4] - 2026-10-05

### Changed

- **The Work Ledger keeps one record per agent run, the newest.** Every change of a run was added as a new record and the ones it replaced were never removed: they kept the state they had when written, so a workspace showed hundreds of agent runs as "running" that had long finished, and their run documents made up most of what was left of the ledger file. Replaced records are now deleted when the newer one is written, with their step, attempt and events, and the first import after upgrading clears the backlog and compacts the file. On the workspace this was found on: 692 agent-run records for 38 runs became 38, none left "running", and the file went from 1.87 GB to 18 MB (with the 0.47.3 change). A replaced record that anything else refers to (a child work, a proof, an artifact, a receipt) is kept. The history of how a run's record changed over time is no longer stored; the run's own checkpoints and transcript are unaffected.

## [0.47.3] - 2026-10-05

### Fixed

- **The Work Ledger file grew by megabytes with every agent-run update.** Each time a run changed, its new ledger record stored a copy of the whole runtime snapshot, all recent runs included, next to the run's own document. Nothing read that copy. On one workspace it was 1.45 GB of a 1.87 GB ledger for 38 runs. New records no longer carry it, and the first start after upgrading removes it from existing records and compacts the file once (about 8 seconds for that ledger, which shrank to 405 MB). The run history shown in the console is unchanged.

## [0.47.2] - 2026-10-05

### Fixed

- **The work scheduler kept a server with a large ledger at full CPU.** Every pass (four a second) listed all running works in the Work Ledger with their full rows. The ledger also records every agent run, and those records carry megabytes of metadata each: on a ledger with 677 running works a single pass read about 1.4 GB and took 7.5 seconds, so the scheduler never stopped reading, the server sat at about 200% CPU while idle, and a submitted flow waited 7 to 9 seconds for its first step to start. The scheduler now asks only for the works it submitted (works that have step schedules); the same pass takes about 2 ms and a step starts within the poll interval. This affected 0.47.0 and 0.47.1, where the scheduler is on by default; setting `work_ledger.scheduler.enabled: false` avoided it.
- A `flow_id` given to `subagents_orchestrate` belongs to the session that used it. It used to be shared by the whole workspace, so a second session choosing the same name was handed the first session's work and result. Submitting a `flow_id` again in the same session returns the work that is still running, marked `existing`; once that work is done or cancelled the call is refused with a hint to use a new `flow_id`, instead of answering with the old work as if it had just been submitted.

## [0.47.1] - 2026-10-05

### Fixed

- A subagent task whose `provider_override` holds a filler alias (`default`, `auto`, `none`) runs on the configured provider instead of being refused. Models fill the optional field with such a value on their own, so on 0.47.0 the first `subagents_orchestrate` call of a turn was refused with "unknown provider alias" and had to be repeated. An alias that is neither configured nor a filler is still refused when the task is submitted, now for `subagents_run` and request-bound flows as well as durable ones; a provider really configured under one of those names is used.

## [0.47.0] - 2026-10-05

### Changed

- **The durable work scheduler is on by default.** With Agent Runtime enabled, a subagent flow submitted with `subagents_orchestrate` is stored in the Work Ledger and runs independently of the chat turn that submitted it: steps are retried by policy, can be cancelled or resumed from the Tasks panel, and continue after a server restart. Only read-only prompt agents may run as flow steps, so a step that restarts never repeats a write. `subagents_orchestrate` is offered to the model whenever the scheduler is running; without the scheduler it stays off unless a session enables it. A server with the Work Ledger or Agent Runtime switched off now starts without the scheduler (it used to refuse to start when the scheduler was enabled) and logs why. Set `work_ledger.scheduler.enabled: false` to go back to flows that live and die with the chat request; the ledger is kept.
- **A subagent works in its parent session's folder.** A run spawned from a chat that was pointed at a folder (or isolated in a worktree) now starts in that folder. It used to start in the TARS workspace, so an `explorer` asked about the project answered that the files did not exist. A chat with no folder of its own still runs its subagents in the workspace.

### Fixed

- The scheduler stalled as soon as the ledger held a running work it had not submitted, which is always: every agent run is recorded there, including the runs the scheduler's own steps start. Each pass stopped at the first such work with "executor adapter is not configured", so nothing was claimed, and a flow released by a restart stayed `ready` forever. The scheduler now only looks at works it submitted, and no longer promotes other works' steps.
- A `provider_override` that names an unknown provider is refused when the flow is submitted, with the reason, instead of failing the step later and parking the whole flow in review. The tool's schema now says to omit it unless the user named a provider.

### Removed

- Unused console code: about 1,380 lines. The structured config editor's draft builders in `configStructured.ts` (the editor itself was removed earlier; only its helpers and their tests were left), API client functions and types nothing called, and 50 translation keys per language that no component read.

## [0.46.2] - 2026-10-05

### Fixed

- A session's tool, skill or prompt settings changed after its first turn were ignored until the server restarted. The effective configuration is cached per session and was refreshed only when the working folder or a `.tars/settings*.json` file changed, not when the session's own configuration did, so enabling a tool in Session Config (or through `PATCH /v1/admin/sessions/{id}/config`) left the chat with the old tool list while `GET …/config` and `/v1/chat/tools` already showed the new one.

## [0.46.1] - 2026-10-05

### Fixed

- **Session goals never finished on the `openai-codex` provider.** The goal judge asks for a JSON object, and the Responses API refuses that request with a 400 unless an input message contains the word "json" — the judge said so only in its system prompt, which this provider sends as instructions. The judge failed after every turn, so a goal stayed active, never auto-continued, and kept the permission mode it was granted. The provider now adds a short "Respond with a JSON object." input message when a JSON object is requested and no input message mentions it. The critic, the subagent builder and the MCP server creator make the same kind of request and are covered by the same fix.
- `tars --message` prints goal events (`goal: satisfied — …`, `goal: judge_error — …`) on stderr. They were dropped, so a goal that failed to be judged looked like a normal turn.

### Changed

- Production code that only tests called is out of the binary: nine leftover functions are deleted (old cron project artifacts, unused skill-hub and schedule helpers) and 33 test-only constructors and injection helpers moved into `_test.go` files or were replaced by the real constructors. No behavior changes.

## [0.46.0] - 2026-10-04

### Changed

- **A chat turn is no longer cut off after 20 tool rounds.** `automation.agent.max_iterations` was a work budget in practice: a turn that was making progress hit it mid-task, got its tools taken away, and the model reported that it "could not run tools". The default is now 200 and acts only as a backstop against runaway turns (a value set in your own config is kept). Stuck turns are stopped by what they do instead: the same tool call with the same result three times, as before, and now also eight tool calls in a row that failed (failures and denied calls alike; one success resets the count). When a turn is stopped by either limit, the model is told which one and that tools are off for this turn only, so it reports what is done and what is left instead of an outage. Cron, Telegram and other unattended runs use the same limit.

### Removed

- **Remote workers, A2A delegation and the execution plane.** The `tars worker` command, the `/v1/workers` API, the Remote Execution card on the console's Approvals page, and the external `claude-code` scheduler harness are gone, with `internal/workerprotocol`, `internal/a2a` and `internal/executionplane` (about 19,500 lines). All of it was off by default. The durable work scheduler stays (`work_ledger.scheduler.enabled`): it now runs steps on the Agent Runtime directly. These `work_ledger.scheduler` keys no longer exist and are ignored if an old config file still has them: `execution_environment`, `execution_data_dir`, `artifact_paths`, `external_harness.*`, `remote_workers.*`, `a2a.*`. Ledger events these features recorded earlier stay in the database and show in the timeline under their raw type name. The `claude-code-cli` LLM provider is unaffected.
- Dead code found by `deadcode` and `staticcheck -checks U1000`: about 3,600 lines. Most of it was the slash-command dispatcher, notification center and runtime client of the terminal UI that `tars` stopped offering (`internal/tarsclient` now holds only the one-shot `tars --message` path); the rest was unreachable helpers in the server (old cron project artifacts, telegram session commands, watchdog state readers, the unused skill resolver). No behavior changes.

## [0.45.9] - 2026-10-04

### Added

- **A goal can carry its permission mode.** `/goal --auto <description>` (or `--accept-edits`) approves that tool permission mode in the same step as the goal, so an unattended run is not stopped by permission prompts. The mode is the session's while the goal is active; when the goal ends (satisfied, budget exhausted, cleared or replaced) the session gets back the mode it had before, unless you changed the mode yourself in the meantime. `PUT /v1/admin/sessions/{id}/goal` takes `permission_mode`, and PUT and DELETE return the session's resulting `permission_mode`. Each change is recorded in the automation audit as `chat_permission_mode` with a `reason` (`goal_set`, `goal_cleared`, `goal_satisfied`, `goal_exhausted`). Without the flag a goal leaves the permission mode alone, as before.

### Fixed

- The plan gate no longer stops a turn whose plan was approved in advance. The agent proposed its plan and waited for `go` even when the request said to go ahead without asking, or when a session goal (`/goal`) was set, so an unattended run needed one more message before any work started. With a pre-approval in the request or an active session goal, the agent now proposes, approves and executes in the same turn. Tool permission prompts are unchanged: they still follow the session's permission mode.
- A session goal can be set on any chat. `PUT /v1/admin/sessions/{id}/goal` (and `/goal` in the console) answered 400 "only main sessions support goals" for every chat except the single `main` session, so a chat started in a folder could not have one. Worker and subagent sessions are still refused.

## [0.45.8] - 2026-10-04

### Fixed
- The focus-mode release train no longer lists work that already shipped in a release made outside focus. Once a repository had one finished focus release, the train compared only against that release's cut-off and ignored later tags, so "since v0.44.1" still listed pipelines released in v0.43.1 and v0.43.2. A pipeline whose pull request's merge is in the latest `v*` tag is now left out: the probe records the merge commit (`merge_oid`), and pipelines finished before that are matched by their PR's squash or merge commit subject in the tag's history.

## [0.45.7] - 2026-10-04

### Fixed

- The analytics page's daily chart marks the days that had calls with no known price: a dot over the bar, a legend entry when any day has one, and the number of such calls in the bar's tooltip.

## [0.45.6] - 2026-10-04

### Fixed

- The session board and the analytics page now mark usage with no known price, as the chat status bar does since 0.45.5. A board card shows "no price this month" (or the known part followed by `+`) instead of leaving the cost out, and the analytics total and per-model cost show "no price" instead of `$0.0000`, with the number of affected calls in the tooltip. `GET /v1/chat/board` sessions and `GET /v1/admin/analytics` totals, daily rows and model rows carry `unpriced_calls`.

## [0.45.5] - 2026-10-04

### Fixed

- Usage from a model with no known price was shown as `$0`, as if it had been measured. The built-in price table has no rate for the current `openai-codex` models, so every Codex call was recorded at zero cost and nothing said so. `GET /v1/usage/summary` now reports `total_unpriced_calls` (and `unpriced_calls` per row), and the chat status bar shows "no price" instead of `$0` — or the known part followed by `+` — with the count in its tooltip. Costs and spending limits are computed as before: unpriced calls still add nothing to them. Set rates under `usage.price_overrides` to have them counted.

## [0.45.4] - 2026-10-04

### Changed

- The setup wizard's built-in `openai-codex` model suggestions, shown before a live list is fetched, now match what the ChatGPT backend lists as of 2026-10-04 (`gpt-6.1-sol`, `gpt-6-astra`, `gpt-6-sol`, `gpt-6-luna`, `gpt-5.6-sol`, `gpt-5.6-terra`, `gpt-5.6-luna`, `gpt-5.5`). The two models offered before, `gpt-5.4` and `gpt-5.3-codex`, are no longer served.

## [0.45.3] - 2026-10-04

### Fixed

- The chat status bar's tier picker kept showing the models from before a settings change, while turns already ran on the new ones. The console read the tier list once per page load; it now reads it again each time the status bar appears, so returning to the chat after saving settings shows the current models.
- `openai-codex` model lists were missing `gpt-6.1-sol`, `gpt-6-sol` and `gpt-6-luna`. The ChatGPT backend shapes the list by the `client_version` it is sent, and `0.153.4` no longer gets the newer models (measured 2026-10-04: 5 models, against 8 for `0.160.0`). TARS now sends `0.160.0`.
- The setup wizard's Codex recommendation picks an `astra` model for the heavy tier even when the backend lists another model first.

## [0.45.2] - 2026-10-04

### Fixed

- `computer_use` and `tars doctor` failed with "session has ended" once cua-driver had closed TARS's driver session (after it sat idle, or when the driver daemon restarted): the driver refuses that session label until it is started again. A call that hits this now restarts the session and retries once.

## [0.45.1] - 2026-10-04

### Fixed

- `computer_use` could not act with cua-driver 0.32: every click, type and set was refused as `stale_element_token`. That driver keeps a window's snapshot per session and gives each CLI call its own, so the token from one call was unknown to the next. Every driver call now carries one shared session label; a driver that predates sessions and refuses the argument is retried without it.
- `computer_use` now reads the window's read-only text (a calculator's display, a dialog's message), which the driver reports only in its tree text, not as elements. The loop could not see the result of its own actions, and an action that changed only such text counted as "screen did not change". `tools.computer_use.expose_values: false` withholds this text as it does field values.

## [0.45.0] - 2026-10-03

### Added

- **Computer use** (#973): the opt-in `computer_use` chat tool drives a desktop app toward a goal. Each step reads the window's accessibility tree through `cua-driver` and asks the System One server at `jev.base_url` which element to click, type into or set — no LLM call inside the loop. Text to type comes from the caller's `inputs` and is never sent to the server or written to the trace. An action that looks hard to undo, or typing into a secure field, always stops with `needs_confirmation` and a one-time resume token. Enable with `tools.computer_use.enabled: true`; the tool counts as high-risk, so session permission modes apply. The driven window's on-screen text is sent to `jev.base_url` — use a loopback server to keep it local. Verified on macOS only.
- `tars doctor` reports whether computer use can run: the `cua-driver` binary and daemon, the System One server, and whether that server is remote.

## [0.44.3] - 2026-10-03

### Fixed

- Native `exec` now preserves quoted arguments, pipelines, redirects, and chained commands in foreground and background runs (#1113). Both paths use the existing POSIX shell resolver, including Git sh/bash on Windows. Shell syntax validation checks blocked commands inside chains, substitutions, and supported command wrappers before execution.
- Command cancellation and timeouts terminate the process group/tree and bound output-pipe cleanup. Background child processes are also cleaned up when their parent shell exits.
- Native tool cards keep shortened arguments as valid JSON and show the actual exit status and error output before repeated command text, making long command failures diagnosable.
- Follow-up messages queued after reconnecting to a running chat now send when it finishes. “Send now” works with one click after reconnecting, and external cancellation pauses the queue until it is resumed.

## [0.44.2] - 2026-10-03

### Fixed
- A focus-mode report card no longer shows its summary twice (#1109). A multi-line summary keeps its first line as the heading and shows only the lines after it; a summary whose first line was clipped to 120 characters gets a "Stage report" heading with the full summary below (full text on hover). Cards stored by earlier versions render the same way.

## [0.44.1] - 2026-10-03

### Fixed
- Show the actual discovered model source in onboarding instead of the static catalog label for live, cached, fallback, or Claude alias recommendations.

## [0.44.0] - 2026-10-03

### Added

- **설정 마법사의 Claude Code·Codex 자동 감지와 모델 추천** — 최초 설정과 재진입 시 설치·로그인 상태를 읽기 전용으로 확인한다. 사용 가능한 후보 하나는 비어 있는 최초 설정 입력에 자동 적용하고, 여러 후보는 사용자가 선택한다. Claude는 설치된 CLI의 `opus`·`sonnet`·`haiku` 별칭으로, Codex는 실시간 모델 목록의 우선순위와 경량 모델로 heavy/standard/light를 채운다. 조회가 안 되면 캐시 또는 기본 모델을 안내하며, 설치·로그인이 필요한 도구는 공식 안내와 명령을 보여준다. 감지 결과는 토큰을 반환하지 않고, 기존 설정과 수동 입력을 덮어쓰지 않으며 Review에서만 저장한다. 최초 설정에서도 모델 갱신과 빈 tier 채우기를 사용할 수 있다.

### Fixed

- Codex 모델 조회에서 인증 거절 뒤 토큰 갱신까지 실패했을 때 인증 오류가 일반 오류로 바뀌던 문제를 수정했다. 만료·철회된 로그인이 캐시 모델 때문에 사용 가능한 자동 설정 후보로 표시되지 않는다.

## [0.43.4] - 2026-10-03

### Fixed

- **macOS 데스크톱의 Start server가 서버 대신 앱 자신을 실행해 30초 뒤 타임아웃되던 문제** — 대소문자를 구분하지 않는 파일시스템에서 서버 후보 `tars`가 앱 실행 파일 `TARS`와 같은 파일로 해석됐다. 이제 실행 파일 검색은 실제 파일 식별자를 비교해 앱 자신과 그 링크를 제외하고 Homebrew 등에서 실제 서버를 찾는다. 같은 파일을 가리키는 후보가 앱 옆, PATH, 설치 경로에 있는 경우와 서버가 없는 경우를 회귀 테스트로 검증했다.

## [0.43.3] - 2026-10-03

### Fixed

- **설정 화면의 Test connection이 CLI provider를 제대로 확인하지 못하고, 긴 결과가 카드 레이아웃을 찌그러뜨리던 문제** — 버튼은 기본 티어의 provider 하나만 모델 목록 API(`GET /v1/models`)로 확인했는데, `claude-code-cli`·`antigravity-cli`는 모델 목록이 없어 바이너리가 있는지만 알 수 있었고(로그인 여부는 모름), 예전 서버에서는 빨간 에러로 보였다. 이제 새 `POST /v1/admin/providers/test`가 풀의 **모든 별칭**을 동시에(기본 티어 별칭 먼저) 확인한다. `claude-code-cli`는 `claude --version`과 `claude auth status --json`(사용량 차감 없음, 계정 이메일 등은 돌려주지 않고 로그인 여부·인증 방식만)으로, `antigravity-cli`는 `agy --version`(최소 1.1.12 미만이면 주의)과 `agy models`(CLI 자체 Google 로그인 필요, 사용량 차감 없음)로, HTTP provider(openai-codex 포함)는 기존 모델 목록 조회로 확인한다. 결과는 `ok`/`info`(설정됐지만 확인 불가 — `auth` 하위 명령이 없는 오래된 claude)/`warn`/`error`와 문제 코드로 오고, 콘솔은 별칭마다 한 줄(별칭·종류·기본 배지·상태 배지, 요약, 경로나 provider 에러)을 i18n(en/ko) 문구로 보여 준다. 카드의 Quick Start 레이아웃은 두 열 grid에서 줄바꿈되는 flex로 바꿔, 좁은 카드(약 900px 창)에서는 컨트롤이 제목 아래로 내려가고 제목 열이 한 단어씩 찌그러지지 않으며, 연결 결과는 카드 전체 폭 아래 줄에서 줄바꿈된다. "Edit in wizard"도 i18n으로 옮겼다.

## [0.43.2] - 2026-10-03

### Fixed

- **Focus `pr_review`에서 SonarCloud 같은 봇의 안내 코멘트가 지적 카드가 되던 문제** (#1096, #1094) — SonarCloud의 "Quality Gate passed" 안내 코멘트가 `Review comment from sonarqubecloud` 지적 카드로 올라와, PR마다 이를 dismiss해야 G4가 열렸다. 봇 판별이 `[bot]`으로 끝나는 로그인만 봤는데, gh는 코멘트·리뷰 작성자를 GraphQL로 읽으면서 GitHub App 로그인을 `[bot]` 없이(`sonarqubecloud`) 주고, 코멘트·리뷰 작성자에는 `is_bot`·`type`도 싣지 않기 때문이다. 이제 봇 판별을 `internal/focuspipeline/pr.go`의 `isBotAuthor` 한 곳에 모았다: gh가 봇으로 표시했거나, 로그인이 `[bot]`으로 끝나거나, 상태 알림 앱 목록 `knownBotApps`(`sonarqubecloud`, `sonarcloud`, `codecov`, `github-actions`, `dependabot`, `renovate`, 대소문자·끝의 `[bot]` 무시)에 있으면 봇이다. 코드 리뷰를 하는 앱(Copilot 리뷰어 등)은 목록에 넣지 않아 그 리뷰는 계속 지적이 된다. 봇의 코멘트·리뷰는 변경 요청(`CHANGES_REQUESTED`)이 아니면 지적이 되지 않고, 실패한 품질 신호는 예전처럼 실패한 체크로 지적이 된다. 사람의 코멘트와 변경 요청, 수정 턴의 신뢰되지 않은 코멘트 인용 방식은 그대로다.
- **30초 넘게 정리되는 턴을 Stop하면 콘솔만 먼저 쉬던 문제** — #1091 이후 `POST /v1/chat/cancel`은 턴이 세션 claim을 놓을 때까지 기다렸다가 답하지만, 그 대기는 30초까지다. 콘솔은 cancel이 답하면 바로 자기 턴 스트림을 끊었으므로, 체크포인트·transcript를 쓰느라 그보다 오래 걸리는 턴은 서버에서는 아직 도는데 콘솔에서는 끝난 것처럼 보였고, 그때 대기열을 다시 시작하면 `409 turn_running`으로 거절됐다. 이제 서버가 취소를 받았으면 스트림을 끊지 않고 `cancelled`로 스스로 끝날 때까지 기다리며, 세션이 아직 없거나 취소가 받아들여지지 않았을 때만 직접 끊는다(`lib/chatTurnRecovery.ts`의 `stopTurn`).

## [0.43.1] - 2026-10-02

### Fixed

- **Focus 게이트가 열려 있을 때 답한 결정이 전달되지 않던 문제와 G4가 예전 PR head로 머물던 문제** (#1093, #1079·#1087) — (1) 질문 게이트(G1, 분류, G3, G4)가 열린 동안 답한 결정은 `pending_turn`으로만 기록되고, driver가 게이트가 열려 있으면 모든 단계를 건너뛰어 조용히 묶여 있었다. 이제 이 답은 입력한 지시처럼 바로 개발자의 질문으로 나가고 게이트는 열린 채로 남는다. blocked 게이트 뒤에서는 예전처럼 기다린다. 답은 받은 게이트를 함께 싣고(`Action.QuestionGate`), 그 게이트가 승인된 뒤에 시작돼도 그 게이트의 질문으로 안내되므로 push나 머지를 지시받지 않으며, 승인이 남긴 open/merge 턴은 그대로 남는다. (2) G4가 열리면 poller가 멈춰서, 그 뒤에 push해도 G4는 예전 head의 사실로 머지를 권했다. 이제 G4가 열린 동안에도 probe를 계속하고, 열린 PR의 head가 G4를 연 head와 다르면 G4를 닫고(notice 카드) pr_review로 돌아가 새 head가 green일 때 다시 연다. dismiss는 그 결정을 한 head에서만 유효하다. G4 승인은 먼저 고정된 PR을 probe해 head가 바뀌었으면 현재 파이프라인과 함께 `409`로 거절하고, 게이트 동작은 `card_id`를 받아 그 사이 바뀐 G4 카드의 승인도 `409`로 거절한다. G4가 열린 동안 PR이 닫히면 G4를 닫고 pr_review(건너뛴 계획이면 pr)로 되돌린 뒤 blocked로 두어, 재시도가 다시 열린 PR을 찾는다. G4를 열거나 단계를 수동으로 넘기면 남아 있던 빚진 턴(취소된 수정 턴 등)을 지운다.
- **보내지 않은 리뷰 노트가 사라지거나 다른 세션으로 따라가던 문제** — Changes 패널에서 단 리뷰 노트는 다음 메시지와 함께 보내기 전까지 콘솔에만 있는데, 세 경우에 사라졌다. (1) 다른 세션으로 옮기면 노트가 비워졌다. 게다가 새(빈) 세션은 history를 읽지 못해 Changes 저장소가 세션을 바꾸지 않았기 때문에, 이전 세션의 노트가 새 채팅 화면에 그대로 남아 그 세션의 다음 메시지에 실려 갈 수 있었다. 이제 세션마다 노트를 따로 보관하고, 채팅을 열면 history보다 먼저 저장소를 그 세션으로 바꾼다. (2) 연결이 끊겨 서버에 닿지 못한 전송은 transcript를 다시 불러오면서 메시지와 함께 노트가 사라졌다. 이제 복구한 뒤 그 턴이 실행 중도 아니고 transcript의 마지막 사용자 메시지도 아니면, 거절된 전송처럼 메시지와 노트·콘솔 컨텍스트를 되돌린다. 서버에 닿지 못해 확인할 수 없으면 말풍선과 에러는 그대로 두고 노트만 되살린다. (3) 거절된 전송의 노트는 그 사이 다른 세션으로 옮겼으면 버려졌는데, 이제 원래 세션에 보관했다가 돌아오면 보여 준다.
- **폴더 선택기를 열자마자 입력한 경로가 홈 폴더로 바뀌던 문제** — 선택기는 열릴 때 홈 폴더 목록을 요청하는데, 그 응답이 경로를 입력한 뒤 Enter를 누르기 전에 도착하면 경로 칸을 홈 폴더로 덮어써서 Enter가 홈 폴더를 열었다. 이제 목록 응답은 그 요청을 보낸 뒤 사용자가 경로 칸을 고치지 않았을 때만 칸을 바꾼다(`lib/folderPicker.ts`의 `PickerRequests`). 늦게 온 이전 요청의 응답은 예전처럼 버린다. 전체 콘솔 E2E에서 가끔 `workbench-ko.spec.ts`의 폴더 선택기 테스트가 실패하던 원인이었다.
- **입력창에서 보낸 메시지를 서버가 거절하면 사라지던 문제** — 대기열 메시지에 이어 입력창에서 바로 보낸 메시지도 `POST /v1/chat`이 턴을 시작하기 전에 거절하면(`409 turn_running` 등) 끊긴 턴으로 처리되어 transcript를 다시 불러오면서 말풍선과 에러가 지워지고 쓴 글이 사라졌다. 이제 메시지가 파일·멘션과 함께 입력창으로 돌아온다. 그 사이 입력창에 새 초안을 쓰기 시작했다면 초안은 그대로 두고, 거절된 메시지를 대기열 맨 앞에 넣고 일시정지한다. 거절된 전송(대기열 메시지 포함)에 함께 실렸던 리뷰 노트와 콘솔 컨텍스트도 되돌아와 다음 전송에 다시 실린다.
- **대기열 메시지를 서버가 거절하면 조용히 사라지던 문제** — 대기열에서 꺼낸 메시지를 보냈는데 `POST /v1/chat`이 2xx가 아닌 답(특히 세션 claim이 아직 잡혀 있을 때의 `409 turn_running`: 취소 뒤 정리 중인 턴, focus driver 턴)을 주면, 콘솔은 이를 스트림이 끊긴 실행 중 턴으로 보고 transcript를 다시 불러왔다. 그러면서 거절된 메시지의 말풍선과 에러가 지워졌고, 메시지는 이미 대기열에서 빠진 뒤라 사용자가 쓴 글이 그대로 없어졌다. 이제 턴이 시작되기 전에 거절된 대기열 메시지는 대기열 맨 앞으로 그대로(파일·멘션 포함) 돌아가고 대기열이 일시정지되며, 왜 보내지 못했는지 에러로 보여 준다. 다시 시작은 사용자가 한다 — 자동 재시도나 대기는 없다.
- **Stop 직후 대기열을 다시 시작하면 `409 turn_running`으로 거절되던 문제** — `POST /v1/chat/cancel`은 턴의 컨텍스트만 취소하고 바로 답했는데, 취소된 턴은 그 뒤에도 끝 체크포인트(shadow git 스냅샷)와 transcript를 쓰는 동안 세션 claim을 잡고 있었다. 콘솔은 취소 답을 받자마자 스트림을 끊고 한가한 상태가 되므로, 일시정지된 대기열의 Resume을 바로 누르면 아직 정리 중인 턴 때문에 거절됐다(E2E `message-queue.spec.ts`의 "Stop pauses the queue until it is resumed"가 단독 실행·전체 실행 모두에서 재현). 이제 취소는 턴이 세션을 놓을 때까지(최대 30초, 요청이 끊기면 그때까지) 기다렸다가 답하고, 답에 `ended`(제한 안에 끝났는지)를 싣는다. focus driver의 취소가 이미 하던 방식과 같다.

## [0.43.0] - 2026-10-02

### Added

- **Focus mode — 채팅 세션을 개발 파이프라인으로 보는 콘솔 모드** (Epic #1068) — 한 세션의 일을 plan → build → review → pr → pr_review → merge 단계로 보여 주고, 사람은 단계 사이의 게이트에서 카드 하나씩 승인·결정만 한다. 지금의 작업대는 Advanced 보기로 그대로 남고 같은 세션을 오갈 수 있다. 설계와 규칙은 ADR `docs/decisions/focus-mode.md`에 있다.
  - **파이프라인 모델과 API** (P1a, #1070) — 새 app 패키지 `internal/focuspipeline`가 파이프라인 모델, `<focus-*>` 블록 파서, 순수 상태 기계, 단계별 안내를 맡고 세션 옆 `<id>.pipeline.json`에 저장한다. `/v1/focus/pipelines`(생성·목록·조회, 게이트, 카드, advance, stop)를 추가했다. focus 턴에는 `<focus-stage>` 안내를 붙이고, 턴이 끝나면 블록을 읽어 SSE `pipeline` 이벤트로 보낸다. 세션을 지우면 파이프라인도 지운다. 콘솔 기본 모드 설정 `console.default_mode`(`focus` | `advanced`, 빈 값 = advanced)도 추가했다.
  - **Focus 콘솔** (P1b, #1072) — `/console/focus` 홈(진행 중인 파이프라인, 폴더·목표·격리를 고르는 New task)과 `/console/focus/<id>`(단계 stepper, ←/→로 넘기는 카드 한 장 덱, 단계를 건너뛰고 verify 명령을 고칠 수 있는 plan 게이트 G1, 원래 턴을 보는 View raw, 단계 지시 입력, 수동 단계 통과, 중지)를 추가했다. 콘솔을 새로 고쳐도 `/v1/chat/stream` 재생으로 상태를 다시 만든다. `<focus-*>` 블록은 어디서든 사용자에게 보이는 글에서 빠진다. `console.default_mode`가 `focus`면 `/console`에 처음 들어올 때 Focus로 가고, 첫 온보딩은 값이 비어 있을 때만 `focus`를 쓴다.
  - **릴리스 트레인과 파이프라인 그래프** (P5, #1073) — `GET /v1/focus/release-train`이 저장소의 마지막 릴리스(끝난 release 파이프라인, 없으면 최신 `v*` 태그) 이후 merge까지 끝난 파이프라인을 저장소별로 모아 준다. 태그는 5초 제한·5분 캐시의 `git fetch --tags`로 갱신하고, 실패하면 태그가 낡았을 수 있다고 알린다. `/console/focus/release`에서 릴리스 파이프라인을 시작하며(저장소당 진행 중인 릴리스는 하나, 두 번째는 409), stepper에서 단계 노드·반복 횟수가 붙은 루프 간선·build 작업을 보여 주는 파이프라인 그래프를 연다.
  - **서버가 돌리는 build 루프와 Q&A** (P2, #1075) — build 턴이 끝날 때마다 서버가 승인된 계획의 `verify` 명령을 직접 돌린다. 실패하면 실패 카드와 수정 턴, 통과하고 `tasks_done`이면 다음 단계로 간다. 루프 한도·같은 실패 반복·진전 없음, 서버 재시작이나 실패한 턴은 멈춘 채 두지 않고 blocked 게이트(재시도 / 지시 / 중지)를 연다. 서버가 시작한 턴도 turn feed·취소·activity·worktree lease를 똑같이 써서 콘솔이 따라간다. 네이티브 provider에서 권한 모드가 없는 세션은 high-risk 도구 전에 ops 큐로 묻는다. 카드마다 `?`로 여는 Q&A 서랍은 파이프라인별 숨은 plan 모드(읽기 전용) 세션에서 답하고, 답을 단계 지시로 옮길 수 있다.
  - **한 번에 하나씩 분류하는 review 루프** (P3, #1076) — review 턴의 `<focus-findings>`가 분류 게이트를 열고, 지적 카드마다 fix / dismiss / ask를 하나씩 정한다. 마지막 결정이 끝나면 받아들인 지적만 담은 수정 턴 → 검증 재실행 → 다음 review 라운드로 이어지고, 지적이 없고 검증이 통과하면 끝난다. dismiss한 지적은 다음 라운드에 다시 올라오지 않는다. 지적의 diff 발췌는 모델이 준 것을 버리고 서버가 파이프라인 base 커밋 기준 `git diff`로 저장소 안에서만 만든다. 분류 중에 입력한 글은 상태를 바꾸지 않는 질문으로 답한다.
  - **PR 단계, CI review 루프, merge 게이트** (P4, #1077) — 에이전트의 `<focus-pr>` 초안이 제목·본문을 고칠 수 있는 G3을 열고, 승인하면 에이전트가 push와 `gh pr create`를 한다. 서버는 읽기 전용 `gh pr view`로 이 브랜치의 열린 PR만 찾아 번호를 고정하고, 60초마다 probe해 실패한 체크(CheckRun·StatusContext, head 커밋 기준)와 리뷰 코멘트를 지적 카드 → 분류 → 수정 턴으로 돌린다. 협업자가 아닌 사람의 코멘트는 수정 턴에 그대로 붙이지 않는다. G4 merge 게이트를 승인하면 에이전트가 머지하고, 세션 worktree는 머지된 head 외에 남은 작업이 없고 턴이 없을 때만 지우며 아니면 남긴다. `gh`가 없거나 로그인이 안 됐으면 notice 카드와 수동 통과로 진행한다.

### Changed

- **한 세션에 턴은 하나만** (#1075) — 예전에는 같은 세션에 두 번째 채팅 턴이 오면 첫 턴과 나란히 돌았다. 이제 턴은 준비를 시작하기 전에 세션을 하나만 잡고, 이미 턴이 도는 세션에 온 `POST /v1/chat`은 아무것도 쓰지 않고 `409 turn_running`으로 거절된다. 콘솔에서 보낸 턴과 서버가 시작한 focus 턴 모두 같은 규칙이다.

### Fixed

- **외부 허브 스킬 설치가 확인 뒤에 `post-confirm content … changed`로 실패하던 문제** — openclaw·hermes·anthropic 스킬은 미리보기를 위해 한 번, 승인 뒤에 설치하려고 또 한 번 내려받고 두 번의 sha256을 비교했다. 그런데 변환기가 SKILL.md의 `imported_at`과 ATTRIBUTION.md에 현재 시각을 초 단위로 넣으므로, `tars skill install --from openclaw`에서 사람이 1초 넘게 생각하고 `y`를 누르면 거의 항상 실패했고, `--yes`를 쓰는 테스트도 두 번 받는 사이에 초가 넘어가면 CI에서 무작위로 깨졌다. 이제 미리보기를 만든 바로 그 바이트를 설치한다. 다시 받지 않으므로 사용자가 승인한 내용과 디스크에 쓰이는 내용이 항상 같다.
- **`cmd/tars` 테스트가 네트워크를 쓰지 못하게 막음** — `TestMain`이 `http.DefaultTransport`를 loopback이 아닌 주소로는 연결하지 않는 것으로 바꾸고, 코드가 에러를 삼켰더라도 그런 시도가 있었으면 패키지를 실패시킨다. 외부 허브를 실제 GitHub 대신 httptest로 돌리는 것을 잊은 테스트가 upstream 변경에 따라 다른 PR의 CI를 깨뜨리지 않게 하기 위해서다.

## [0.42.2] - 2026-10-01

### Fixed

- **`tars init` 없이 띄운 서버에서 설정 마법사가 저장되지 않던 문제** — config 파일 없이 처음 `tars serve`를 하면 인증이 `required`인데 토큰이 없어서, 마법사가 보내는 `PATCH /v1/admin/config/values`와 재시작이 모두 401이었다. 저장이 안 되니 몇 번을 해도 setup-only로 돌아왔다. 이제 loopback 주소에서 기본 config 경로(`~/.tars/config/config.yaml`, 플래그 없이 또는 LaunchAgent처럼 `--config`로 그 경로를 줄 때)에 파일이 없으면 `tars init`이 쓰는 것과 같은 시작 설정(로컬 전용, 인증 off)을 먼저 쓴다(`onboarding.WriteSkeletonConfig`로 공유). 다른 경로나 loopback이 아닌 주소에서는 예전처럼 아무것도 쓰지 않는다.
- **새 컴퓨터에서 데스크톱 앱의 "서버 시작"이 실패하던 문제** — `tars init`을 한 적이 없으면 LaunchAgent plist가 없어 `service plist not found`로 끝났다. 이제 앱이 `tars service start --install-if-missing`을 실행한다. plist가 없거나 plist의 실행 파일이 사라졌으면 시작 설정과 workspace를 (없을 때만) 만들고 plist를 설치한 뒤 시작한다. 설정은 다 됐는데 LLM 점검만 실패하는 경우(`claude` CLI를 PATH에서 못 찾는 등)에도 설치한다. 서버가 setup-only로 떠서 마법사로 고칠 수 있기 때문이다. 그 플래그를 모르는 예전 tars에는 그냥 `service start`로 다시 시도한다.
- **데스크톱 앱이 낡은 서버를 그대로 보여 주던 문제** — Homebrew cask의 `depends_on formula`는 이미 설치된 서버를 업그레이드하지 않아서, 앱은 0.42.1인데 서버는 0.37.1로 남아 `claude`를 `~/.local/bin`에서 찾지 못하고 setup-only로 떴다. 이제 `/v1/healthz`가 같은 컴퓨터의 요청에 `version`을 알려 주고(원격·tailscale serve 경유 요청에는 숨김), 앱은 서버가 자기보다 오래되면(버전을 알려 주지 않는 서버 포함) 서버 버전마다 한 번 `brew upgrade devlikebear/tap/tars`와 `tars service install && tars service start`를 안내한다.
- **LaunchAgent가 다른 tars를 실행하는 줄 알 수 없던 문제** — 새로 설치해도 plist는 예전 실행 파일 경로를 그대로 가리킨다. 이제 `tars service start`와 `tars doctor`가 plist의 실행 파일이 지금의 tars와 다르고 버전도 다르면(또는 파일이 없어졌으면) 두 경로·버전과 `tars service install && tars service start`를 경고로 보여 준다. 같은 버전의 다른 사본, 심볼릭 링크로 같은 파일(Homebrew `bin` ↔ Cellar)은 조용히 넘어간다.

## [0.42.1] - 2026-10-01

### Added

- **Homebrew cask로 데스크톱 앱과 서버를 한 번에 설치** — 서버는 `brew install devlikebear/tap/tars`로, 데스크톱 앱은 릴리스에서 `.tar.gz`를 따로 받아 풀어야 했다. 이제 `brew install --cask devlikebear/tap/tars-desktop`이 `TARS.app`을 설치하면서 의존하는 `tars` 포뮬러도 함께 설치한다. 릴리스가 포뮬러 옆에 `Casks/tars-desktop.rb`를 갱신하고(`releasectl homebrew-cask`), 앱이 스스로 업데이트하므로 cask는 `auto_updates`로 표시한다. 포뮬러의 caveats가 cask를 안내한다.

### Fixed

- **릴리스에서 받은 macOS 데스크톱 앱이 Gatekeeper에 막히던 문제** — 번들이 ad-hoc 서명만 되어 있어, 브라우저로 받은 앱은 "Apple이 확인할 수 없음"으로 열리지 않았다. 이제 릴리스가 Developer ID와 hardened runtime으로 서명하고 Apple 공증을 받아 티켓을 번들에 붙인다(`scripts/desktop_package.sh`의 `DESKTOP_NOTARY_*`, 워크플로의 `APPLE_*` 시크릿). 시크릿이 없으면 예전처럼 ad-hoc으로 만들고 경고를 남긴다.
- **Finder에서 연 데스크톱 앱이 Homebrew로 설치한 `tars`를 찾지 못하던 문제** — Finder·Dock으로 연 앱은 launchd의 최소 PATH만 받아 `/opt/homebrew/bin`이 없으므로, 트레이의 "서버 시작"이 `tars executable not found`로 실패했다. 이제 PATH 다음에 `/opt/homebrew/bin`, `/usr/local/bin`, `~/.local/bin`(Linux는 `~/.local/bin`, Linuxbrew, `/usr/local/bin`)을 찾는다.

## [0.42.0] - 2026-10-01

### Added

- **폴더를 골라 격리된 새 채팅을 한 번에 시작** — 저장소에서 격리된 채팅을 시작하려면 새 채팅 → `/cwd <저장소>` → (칩이 늦게 떠서) 새로고침 → ⑂ 격리를 거쳐야 했다. 이제 세션 보드의 "새 채팅"과 사이드바의 "+ 새 대화" 옆 화살표가 최근 작업 폴더, 서버가 확인하는 경로 입력칸, 그리고 저장소라면 "격리" 체크박스를 연다. 입력창에서는 `/new [경로] [--isolate]`로 같은 일을 한다(경로가 없으면 이 채팅의 폴더, 격리 중이면 원래 체크아웃). 서버: `POST /v1/admin/sessions`가 선택적 `cwd`·`isolate`를 받아, 세션을 그 폴더에서 시작하고 `isolate`면 첫 턴 전에 worktree로 옮긴다(`reason new_chat`). 폴더가 없거나 저장소 밖에서 격리를 요청하면 아무것도 만들지 않고, worktree를 만들지 못하면 세션을 다시 지운다. 폴더 지정은 `PUT .../workdirs`처럼 관리자 토큰이 필요하다. `GET /v1/admin/session-folders`는 최근 세션이 작업한 폴더를 보여 주고 입력한 경로를 같은 방식으로 확인한다. 데스크톱: "폴더에서 새 채팅"이 이 한 번의 호출을 쓰고(예전 서버에서는 `PUT workdirs`로 폴백), 저장소에서는 확인 창에 "격리해서 시작"을 제안하며, `tars://new`가 `isolate=1`을 받는다. (#1058)

### Fixed

- **채팅에서 `/cwd <경로>`로 새 폴더를 열 수 없던 문제** — 세션 작업 폴더 후보(`work_dirs`)에 없는 경로는 `session: cwd not in eligible work_dirs`로 거절돼서, 파일 패널의 폴더 선택기를 한 단계씩 눌러 내려가지 않으면 저장소에서 채팅을 시작할 수 없었다. 이제 `PUT /v1/admin/sessions/{id}/cwd`가 후보에 없는 경로를 받으면 서버가 절대경로인지, 존재하는지, 디렉터리인지 확인한 뒤 후보에 추가하고 전환한다(`session.Store.SwitchCurrentDir`). 실패하면 아무것도 바꾸지 않고 400과 함께 `ErrCwdNotAbsolute` / `ErrCwdNotFound` / `ErrCwdNotDirectory` 문구를 돌려준다. 경로 앞의 `~`는 서버 사용자의 홈으로 바뀌고, 응답에 실제로 저장한 경로(`current`)와 새로 추가됐는지(`added`)가 담긴다. (#1041)

- **`/cwd`로 폴더를 바꿔도 파일 패널이 이전 폴더를 보여주던 문제** — 이제 `/cwd`나 상태 바 칩으로 cwd를 바꾸면 파일 패널이 폴더 목록을 다시 불러와 새 폴더를 보여 준다(반대 방향, 파일 패널 → 상태 바는 #1048). (#1041)

## [0.41.0] - 2026-10-01

### Added

- **세션 worktree가 의존성 폴더를 copy-on-write로 가져온다** — ⑂ 격리한 세션에는 gitignore된 의존성 폴더(`frontend/console/node_modules` 등)가 없어 프론트 검사·e2e를 바로 돌릴 수 없었다. 원본의 `node_modules`를 심볼릭 링크하는 우회는 쓰기 격리가 없어, 격리 세션에서 `npm install`을 돌리자 원본이 통째로 비워졌다. 이제 `.tars/settings*.json`의 `worktree_include`가 폴더도 받아 실제 사본으로 가져온다. 파일마다 파일시스템이 지원하면 copy-on-write 복제(APFS `clonefile`, Btrfs/XFS `FICLONE`)를 쓰고, 아니면 worktree당 1 GiB까지 일반 복사한다(넘으면 그 항목 전체를 건너뜀). 항목은 저장소 안에 머물러야 한다: 상대 경로만, `..`·`.git`·경로 중간의 심볼릭 링크 금지(벗어나는 항목은 경고와 함께 버림). 폴더 안의 심볼릭 링크는 상대 경로이면서 저장소 안을 가리킬 때만(`.bin/*` 등) 다시 만든다. 복사는 스테이징 폴더에서 조립해 제자리로 옮기고, 격리는 3초만 기다린 뒤 나머지는 백그라운드로 계속한다(SSE `worktree` "pending", audit `include_copied`/`include_skipped`). 세션이 이미 만든 경로는 덮어쓰지 않고, apply/keep/discard는 진행 중인 복사를 먼저 취소한다. 이 저장소는 `.tars/settings.json`에 `frontend/console/node_modules`를 등록했다(clone 약 2초, 추가 디스크 없음). (#1053)

- **폴더 선택기에서 경로 입력·필터·숨김 폴더 접기** — 파일 패널의 "+" 폴더 선택기는 홈에서 한 단계씩 눌러 내려가야만 해서, `.claude/worktrees/...` 같은 깊은 폴더는 7번 넘게 누르고 긴 숨김 폴더 목록을 스크롤해야 했다. 이제 경로 칸에 경로를 입력하거나 붙여 넣고 Enter로 이동한다(앞의 `~`는 홈, 상대 경로는 요청 전에 거절, Esc는 원래 경로로 되돌림). 이동에 실패하면 상태에 맞는 한국어/영어 오류와 경로를 보여 주고 목록은 그대로 둔다. 이름 필터로 목록을 좁히고 Enter로 첫 항목을 연다. `.`으로 시작하는 폴더는 목록 끝의 접힌 "숨김 폴더 (N)" 묶음으로 옮기고, 필터가 있으면 일치하는 것만 바로 보여 준다. (#1054)

### Fixed

- **`internal/workscheduler`의 흔들리는 테스트** — `TestSchedulerExecutesDAGAndCompletesWork`가 CI에서 가끔 `second scheduler tick claimed=0`으로 실패했다. 단계는 durable하게 완료로 기록된 뒤 마무리·capability 결과·reconcile을 거쳐서야 실행 고루틴이 슬롯을 반납하는데, 테스트는 완료 기록만 기다리고 바로 다음 틱을 돌려 부하가 걸리면 가용 슬롯이 0이었다. 제품 코드의 경합이 아니라 테스트 가정의 문제라, 재시도 테스트처럼 `activeCount()==0`도 기다리게 했다(`-race -count=100` 통과). (#1049)

- **채팅 스트림이 끊기면 상태 바 비용이 갱신되지 않던 문제** — 채팅 턴은 콘솔의 스트림이 끊겨도 서버에서 계속 도는데, 패널은 스트림 자체의 done/cancelled 이벤트를 받을 때만 세션 목록·상태·상태 바 비용을 다시 읽었다. 그래서 "network error" 뒤에는 턴이 보이지 않게 끝났고, 상태 바는 그 전에 읽은 값(새 세션이면 `$0 · 0 토큰`)을 새로고침 전까지 보여 줬다. 이제 보내던 스트림이 끊기면 transcript를 다시 불러오고, 턴 피드로 실행 중인 턴에 다시 붙으며, 끝 이벤트가 오지 않으면 스스로 턴을 정리한다. 이벤트 스트림이 다시 연결되거나 탭으로 돌아올 때도 세션 사용량을 다시 읽는다. (#1050)

- **다시 연 턴에서 텍스트와 도구 카드의 순서가 사라지던 문제** — 턴은 도구 호출 전부와 모든 텍스트를 담은 답 하나로 저장돼서, 다시 연 `claude-code-cli` 턴은 도구 카드가 모두 위에, 설명은 모두 아래에 모여 무엇을 왜 했는지의 흐름이 사라졌다. 네이티브 provider는 도구 호출 앞에서 한 말을 아예 잃었다(마지막 반복의 답만 반환됐기 때문). 이제 서버가 스트리밍된 텍스트를 도구 호출마다 잘라 턴을 스트림 순서대로 저장한다: 도구 앞의 텍스트는 중간 assistant 메시지(`session.Message.Interim`)로, 답은 마지막에. 모델 히스토리를 만들 때는 중간 텍스트를 답에 다시 접어 provider가 보는 턴의 형태는 전과 같고, 예전 transcript는 그대로 읽힌다. 스트리밍되지 않은 답은 기존 배치를 유지한다. 옆 세션 패널도 도구 뒤의 텍스트를 새 말풍선으로 흘려 같은 순서를 보여 준다. (#1051)

- **CLI provider 세션에 맞지 않는 세션 상태 경고** — `claude-code-cli`(와 `antigravity-cli`) 세션은 업스트림 세션을 resume해서 TARS는 새 메시지만 보내고 컨텍스트 압축도 CLI가 하는데, 상태 패널은 transcript 길이만 보고 "컨텍스트가 길어지는 중"·"곧 압축 필요"를 권했다. TARS의 압축은 CLI의 실제 컨텍스트를 줄이지 않는다. 또 CLI는 자기 도구를 실행하므로 TARS의 고위험 도구 수("고위험 도구 6개 활성화")도 맞지 않았다. 이제 세션 상태는 다음 턴을 실행할 provider를 기준으로 판단한다(티어 고정, 최근 턴, 기본 티어 순으로 추정). resume 중인 CLI 세션은 긴 컨텍스트 신호 대신 "CLI가 이 컨텍스트를 관리함" 안내를 보이고, 고위험 도구 대신 권한 모드를 보여 주며 `bypassPermissions`일 때만 경고한다. 네이티브 provider 세션은 그대로다. (#1055)

- **컴패니언 말풍선이 채팅 레일 아이콘을 가리던 문제** — 오른쪽 아래에 고정된 컴패니언 펫의 말풍선이 채팅 레일 아래쪽 아이콘(상태, 크론)을 덮었고, ops·cron·usage 이벤트마다 9초씩 저절로 열려 그동안 그 아이콘을 누를 수 없었다. 이제 데스크톱 폭의 채팅 화면에서는 펫이 레일 왼쪽(`--chat-rail-width` 토큰)에 앉는다. 이 문제로 `e2e/workbench-ko.spec.ts`의 "every dock panel is Korean"이 앞선 스펙의 이벤트 뒤에 45초 타임아웃까지 멈추곤 했고, 말풍선을 연 채 모든 레일 아이콘이 눌리는지 확인하는 회귀 e2e를 추가했다. (#1057)

- **macOS에서만 실패하던 `?` 단축키 도움말 e2e** — 앱의 키 처리(`event.key` 기준, 레이아웃 인식)는 맞았지만, 단축키 목록은 `navigator.platform`에 따라 Mod를 ⌘로 표시하는데 테스트는 Ctrl+K만 기대했다. 이제 Mac 페이지에서는 ⌘K, 그 밖에서는 Ctrl+K를 기대한다. (#1057)

### Changed

- CLAUDE.md의 PR 사전 점검 목록에 `make api-check`(공개 API 스냅샷, `make api-snapshot`으로 갱신)와 `make security-scan`(gitleaks·로컬 절대경로·개인키 검사)을 추가했다. 둘 다 CI에서 PR을 막은 적이 있다. (#1049)

## [0.40.7] - 2026-09-30

### Fixed

- **cwd 팝오버가 닫히지 않던 문제** — 입력창 아래 상태 바의 cwd 칩을 누르면 뜨는 폴더 팝오버가 Esc나 바깥 클릭으로 닫히지 않아 전송 버튼을 가렸다. 이제 Esc, 바깥 클릭, 항목 선택으로 닫히고, 칩에 `aria-haspopup`/`aria-expanded`가 붙는다.

- **폴더를 바꿔도 ⑂ 격리 칩이 새로고침 전까지 보이지 않던 문제** — `/cwd`, 상태 바 칩, 파일 패널로 세션을 git 저장소로 옮겨도 헤더의 worktree 칩은 페이지를 새로고침해야 나타났다. 이제 활성 cwd가 바뀌면 worktree 상태를 다시 읽어 바로 보이고, 저장소 밖으로 나가면 사라진다. 파일 패널에서 폴더를 바꾸거나 추가·제거해도 세션 cwd를 다시 읽어 상태 바와 헤더가 따라온다.

## [0.40.6] - 2026-09-30

### Fixed

- **`claude-code-cli` 턴이 끊기면 다음 턴이 맥락을 잃던 문제** — 타임아웃·취소·에러로 끝난 호출도 CLI는 그때까지의 세션을 `~/.claude`에 저장하는데, TARS는 에러 경로에서 스트림의 `session_id`를 버리고 `UpstreamSessionID`도 성공 때만 갱신했다. 그래서 다음 턴은 그 사이 읽은 파일과 맥락 없이 새 세션으로 시작했고, 캐시도 처음부터 다시 썼다. 이제 provider 중립 `llm.UpstreamSessionError`(`UpstreamSessionIDFromError`)에 세션 ID를 실어 돌려주고, 채팅 서버가 성공·에러·취소 어느 경로에서든 저장해 다음 턴이 `--resume`으로 이어진다. 세션이 실제로 저장되는 호출(`--resume` 또는 `PersistSession`)에만 싣고, `--no-session-persistence`로 돈 일회성 호출에는 싣지 않는다. resume 실패 시 새 세션으로 한 번 다시 시작하는 폴백은 그대로다. `antigravity-cli`도 같은 방식으로 `conversation_id`를 돌려준다.

- **끊긴 `claude-code-cli` 턴의 사용량이 집계에서 빠지던 문제** — 사용량을 마지막 `result` 이벤트에서만 읽어서, 강제로 끊긴 턴은 수십 번의 API 요청을 쓰고도 사용량 0으로 기록됐고 세션 비용에도 잡히지 않았다. 이제 result 없이 끝나면 assistant 이벤트의 `message.usage`를 `message.id`별로 한 번씩(같은 id가 반복되면 필드별 최댓값) 합산해 `llm.PartialUsageError{Usage, ByModel}`로 에러에 싣고, `usage.TrackedClient`가 이를 기록한다. 비용은 provider가 보고한 값이 있으면 그 값을, 없으면 스트림에 찍힌 실제 모델 id별로 기존 단가표(`claude-code-cli` → anthropic)로 추정한다(`source=estimate`). 가격을 모르는 모델은 토큰만 남기고 `pricing_known=false`다. 알려진 한계: 일시 실패 뒤 재시도한 호출은 첫 시도의 사용량이 빠진다.

## [0.40.5] - 2026-09-30

### Fixed

- **"지금 보내기"가 다음 턴까지 끊던 경합** — 큐의 "지금 보내기"는 실행 중인 턴을 멈추고 그 메시지를 보내는데, 콘솔이 `/v1/chat/cancel` 응답을 기다린 **뒤에** 취소할 턴의 `abortController`를 읽었다. 그사이 멈춘 턴의 스트림이 먼저 끝나 큐가 다음 턴을 시작하면, 늦게 도착한 abort가 그 다음 턴을 끊어 답이 비었고, 큐는 그 옆에 다음 메시지를 보내 한 세션에서 두 턴이 동시에 돌았다. 이제 취소를 요청하기 전에 실행 중인 턴의 컨트롤러를 잡아 둔다.

- **첫 턴 뒤 사이드바 제목이 갱신되지 않던 경합** — 첫 턴의 자동 제목 저장(PATCH)과 턴 뒤 세션 목록 새로고침이 동시에 돌아, 제목이 저장되기 전에 목록을 읽으면 사이드바가 옛 제목을 유지했다. 이제 제목을 저장한 뒤 목록을 새로고침한다. 두 경합 모두 느린 CI에서 e2e(`message-queue`, `companion-handoff`)를 가끔 실패시켰고, 스펙이 CI의 순서를 강제로 재현하도록 바꿔 수정이 없으면 항상 실패한다.

## [0.40.4] - 2026-09-30

### Fixed

- **`claude-code-cli` 도구 카드 라벨이 이스케이프된 JSON으로 보이던 문제** — 실시간 도구 카드가 `Bash(args="{\"command\":\"rg -n …`처럼 나와 무슨 명령인지 읽기 어려웠다. 서버가 인자 미리보기를 JSON 텍스트째로 180자(스트림)·500자(transcript)에서 잘라, 입력이 긴 도구는 깨진 JSON이 되어 콘솔이 원문을 그대로 보여 준 것이다. 짧은 입력은 파싱돼서 같은 턴 안에서 두 형태가 섞였고, CLI가 키를 정렬해 인코딩하므로 Write는 `file_path`가 긴 `content` 뒤에 와 가장 먼저 잘렸다. 이제 서버(`providerToolArgsPreview`)는 텍스트가 아니라 값을 줄인다: 라벨에 쓰는 인자(`file_path`, `command`, `pattern` 등)를 앞에 두고, 비밀값은 값마다 가려, 미리보기가 항상 유효한 JSON으로 한도 안에 들어온다. 콘솔(`lib/cliToolLabels.ts`)은 Bash는 명령·설명, 파일 도구는 세션 폴더(또는 그 worktree) 기준 상대 경로, Grep/Glob은 패턴·경로, WebFetch/WebSearch는 URL·검색어, Task/Agent는 설명으로 라벨을 만든다. 모르는 도구는 전처럼 일반 표시다. 실시간 카드, 다시 재생되는 턴 피드, 옆 세션 패널이 같은 라벨을 쓰고, 예전에 잘린 transcript도 너그럽게 읽는다. 카드를 펼치면 전체 인자는 그대로 보인다.

## [0.40.3] - 2026-09-30

### Fixed

- **반응 중인 컴패니언 펫이 동작 줄이기 설정을 무시하던 문제** — 펫 버튼의 떠다니기 애니메이션은 `prefers-reduced-motion: reduce`에서 꺼졌지만, 알림에 반응할 때의 끄덕임+떠다니기(`.companion-reacting .companion-button`)는 선택자가 더 구체적이라 설정을 덮어쓰고 계속 움직였다. 이제 동작 줄이기에서는 반응 애니메이션도 멈춘다. 같은 원인으로 `e2e/companion-handoff.spec.ts`가 CI에서 "element is not stable"로 가끔 실패하던 문제도, 스펙을 reduced motion으로 돌리고 반복 실행 간 세션이 겹치지 않게 문구를 실행마다 다르게 해서 해결했다. DESIGN.md에 모션 원칙을 추가했다.

## [0.40.2] - 2026-09-30

### Fixed

- **컴패니언에게 말을 걸면 안내문이 세션 제목이 되던 문제** — 컴패니언 펫에서 전체 채팅으로 넘길 때 컴패니언 톤·현재 콘솔 영역·도구 사용 제한 같은 안내문이 사용자 말을 감싼 채 첫 메시지로 들어가, 세션 보드와 목록에 "TARS 콘솔 안의 컴패니언처럼 답해줘. 현재 콘솔 영역: …"이 제목으로 떴다. 이제 입력창에는 사용자가 입력한 말만 들어가고, 안내문은 채팅 요청의 새 필드 `console_context`로 따로 보낸다. 서버는 이를 메시지 뒤에 `<console-context>` 블록으로 붙여(리뷰 노트와 같은 방식, 2000바이트 제한, 슬래시 명령에는 붙이지 않음) 모든 provider가 읽고 transcript에도 남는다. 콘솔은 사용자 말풍선·옆 세션 패널·자동 제목에서 이 블록을 숨기고, 입력창의 칩으로 안내문이 붙어 있음을 보여 주며 뗄 수도 있다. 일반 채팅의 제목 동작은 그대로다.

## [0.40.1] - 2026-09-30

### Fixed

- **고른 티어가 세션 내내 유지되지 않던 문제** — 상태 바에서 고른 티어는 콘솔 메모리에만 있어 새로고침하거나 세션에 다시 들어오면 사라졌고, 첫 턴의 "Heavy 티어 권장" 카드에서 고른 티어는 그 턴에만 실려 다음 턴부터 기본값(standard)으로 내려갔다. 코딩 도중 티어가 바뀌는 셈이었다. 이제 세션에 `tier_pin`이 저장된다(`session.Session.TierPin`, `Store.SetTierPin`). 상태 바에서 고르면 `PATCH /v1/admin/sessions/{id}`의 `{"tier_pin": "heavy"}`로 바로 저장되고, "자동"을 고르면 해제된다. 권장 카드에서 수락하면 요청의 `tier_recommendation.pin`으로 함께 고정된다. 티어는 요청에 담긴 값, 세션 고정값, 첫 턴 추정 순으로 정해지며, 압축 전 히스토리 크기 계산과 그 세션의 cron·자동 재개 턴에도 적용된다. 알 수 없는 티어는 400이고, 저장값이 잘못돼도 턴은 실패하지 않고 기본값을 쓴다. fork한 세션은 권한 모드처럼 고정값을 물려받지 않는다.

## [0.40.0] - 2026-09-30

### Added

- **`claude-code-cli`가 실행하는 도구가 콘솔에 실시간 카드로 뜬다** — 지금까지는 CLI가 파일을 읽고(Read/Grep) 고치고(Edit) 명령을 돌려도(Bash) 턴이 끝날 때까지 채팅에 아무것도 보이지 않아, 몇 분 동안 첫 문장만 떠 있었다. 도구 기록은 호출이 끝난 뒤에야 `ProviderExecutedTools`로 한꺼번에 나왔고, 콘솔은 그 `provider_tool` 이벤트를 그리지도 않았다. 이제 stream-json의 `tool_use`가 오는 즉시 도구 카드가 실행 중으로 뜨고, CLI가 돌려준 `tool_result`가 오면 완료 또는 실패로 바뀐다(네이티브 도구 카드와 같은 모양, 옆 세션 패널 포함). 새로고침하거나 세션을 다시 열어도 턴 피드와 transcript에서 같은 카드가 중복 없이 보인다. 턴이 타임아웃·에러·취소로 끊겨도 그때까지 실행된 도구 기록은 transcript에 남고, 결과를 못 받은 도구는 `(no result: the turn ended before the upstream tool reported back)`로 저장된다. 공개 API: provider 중립 콜백 `llm.ChatOptions.OnProviderTool(llm.ProviderToolEvent)`, `agentloop.EventProviderToolResult`, SSE status phase `provider_tool_result`. 실시간 보고를 못 하는 provider는 전처럼 호출이 끝난 뒤 한꺼번에 나온다. CLI가 실행한 도구는 `before/after_tool_call`과 분리해 TARS 도구 사용량에 세지 않는다.

## [0.39.3] - 2026-09-30

### Fixed

- **`claude-code-cli` 코딩 턴이 5분이면 끊기던 문제** — `CLAUDE_CODE_CLI_TIMEOUT`(기본 5분)이 CLI 호출 전체에 걸리는 벽시계 제한이어서, 파일을 읽고 고치고 테스트를 돌리며 출력을 계속 내는 턴도 5분이 지나면 `cli timed out after 5m0s`로 죽었다. 이제 이 값은 **무응답 한도**다: CLI stdout에서 줄이 올 때마다 다시 채워지고(인라인 권한 경로의 제어 메시지 포함), 권한 질문에 사람이 답하길 기다리는 동안은 전처럼 멈춘다. Bash 도구 하나가 출력 없이 최대 10분 돌 수 있어 기본값은 15분으로 올렸다. 만료 에러는 `cli timed out: no output for 15m0s`이고 "timed out"을 그대로 담아 재시도 정책은 달라지지 않는다.

- **`claude-code-cli` 스트리밍 답의 문단이 붙어 나오던 문제** — CLI가 assistant 메시지를 여러 개 보내면 채팅 스트림에 "…읽겠습니다.The store is in place."처럼 구분 없이 이어졌다. 두 번째 메시지부터 앞에 빈 줄을 넣어 보낸다. 저장되는 최종 본문은 그대로다.

## [0.39.1] - 2026-09-30

### Fixed

- **launchd 서비스로 돌면 `claude-code-cli`를 못 찾아 setup-only 모드로 뜨던 문제** — `claude`와 `agy`의 네이티브 설치 프로그램은 바이너리를 `~/.local/bin`에 두는데, `tars service install`이 만든 launchd 서비스의 PATH에는 이 폴더가 없다. 그래서 대화형 셸에서는 잘 되던 설치가 서비스에서는 시작 때 `claude-code-cli executable not found in PATH`로 LLM 초기화에 실패하고 setup-only 모드로 떨어져, 채팅 등 대부분의 API가 503을 돌려줬다. 이제 `FindClaudeCodeCLIPath` / `FindAntigravityCLIPath`는 PATH에서 못 찾으면 `~/.local/bin/<name>`을 확인한다(기존 서비스 설치도 재설치 없이 동작). 새로 설치하는 서비스는 launchd PATH 맨 앞에 `~/.local/bin`을 넣는다. `CLAUDE_CODE_CLI_PATH` / `AGY_CLI_PATH`는 여전히 가장 먼저 적용된다.

- **설정 화면의 Test connection이 `claude-code-cli`에서 항상 실패하던 문제** — 버튼이 모델 목록 API(`GET /v1/models`)를 부르는데, CLI provider는 모델 목록을 가져올 수 없어 `live model listing is unsupported for llm provider: claude-code-cli`로 400을 받았다. `antigravity-cli`는 아예 지원 목록에 없어 500이었다. 이제 CLI provider에서는 로컬 CLI 바이너리를 찾아 `source: "cli"`, 새 필드 `cli_path`, 그 provider에 tier로 묶인 모델을 200으로 돌려주고, 콘솔은 `claude-code-cli: CLI found at <경로>`를 보여준다. 바이너리가 없으면 설치 안내와 함께 400이다. 로그인 여부까지는 확인하지 않는다 — 그러려면 사용량이 차감되는 실제 호출이 필요하다. 알 수 없는 provider 종류는 500 대신 400을 돌려준다.

## [0.39.0] - 2026-09-30

### Added

- **먼저 말을 거는 initiative 루프 — 섀도 모드 (#999, Epic #997)** — TARS가 "지금 말을 걸까, 건다면 어떻게"를 1분마다 판단하는 루프가 생겼다. 기본은 꺼져 있고(`initiative.enabled: false`), 이번 버전은 `mode: shadow`만 있어 **판단만 기록하고 메시지는 보내지 않는다**. 판단은 세 겹이다: Go가 정확히 계산하는 신호(조용한 시간, 입력 중, 콘솔을 막 연 도착, 3시간 넘는 긴 세션, 하루 이상 부재, 쿨다운·하루 한도), System One 서버가 사용자 원문을 읽어 답하는 원자 신호 3개(조용히 해달라고 했나 / 지쳐 보이나 / 특별한 날인가), 둘을 합치는 순수 함수 정책(`greet` / `check_in` / `body_only` / `none`). 스파이크(#998)에서 작은 System One에게 "말을 걸까"를 통째로 물으면 AUC≈0.5로 동전 던지기였고, 원문을 읽는 원자 질문은 0.95~1.0이어서 이렇게 나눴다. System One은 새 `internal/jev` 클라이언트가 `/v1/systemone` 프로토콜로 부른다 — 호스팅 Jev든 로컬 Kev-0.8B든 `jev.base_url`만 바꾸면 된다(한국어 원문 AUC 0.92로 로컬 권고는 Kev). **사용자 메시지와 USER.md는 `base_url`이 loopback일 때만 보낸다**; 원격이면 메타데이터만 가고 텍스트 신호는 꺼진다. 섀도 모드에서 실제로 하는 행동은 콘솔을 켜 둔 채 쉬고 있을 때 `initiative.body_provider`로 지정한 몸(스택짱)이 짓는 무음 표정 하나뿐이고, 이를 위해 `embodiment.Subsystem.Act`가 에이전트 턴 없이 몸 동작을 보낸다. 모든 판단은 텍스트 없는 ledger(`workspace/_shared/initiative/ledger.jsonl`, 5MB 회전)에 남아 재시작 뒤에도 한도·쿨다운이 이어지고, 최근 판단은 `GET /v1/initiative/status`로 본다. `tars doctor`가 System One 도달 여부와 loopback 여부를 점검한다. 새 LLM 도구는 없고 pulse와도 섞지 않았다. 메시지 발송은 P2(#1000)다.

## [0.38.0] - 2026-09-30

### Added

- **네이티브 provider의 파일 편집이 도구 카드에 바로 diff로 뜬다 (#1032)** — anthropic / openai / gemini처럼 TARS가 도구를 직접 실행하는 provider에서 `write_file` · `edit_file` · `apply_patch`가 끝나는 즉시 채팅 스트림에 `file_change` 이벤트(`tool_call_id`, `path`, `op`: create / modify / delete, `additions`, `deletions`, `hunks`)가 온다. 콘솔은 그 도구 호출 카드 머리에 `+n −m`을 붙이고, 카드를 펼치면 파일별 행을 눌러 턴 변경 카드와 같은 diff 보기로 본다. 바이너리 파일, 1 MiB를 넘는 파일, 줄 수가 너무 많은 diff는 hunk 없이 수치만(또는 바이너리 표시만) 보낸다. 모델이 받는 도구 결과 텍스트는 그대로다. 백그라운드 턴 피드로도 재생되므로 다시 붙은 콘솔에도 뜬다. `claude-code-cli` / `antigravity-cli`는 CLI가 자기 도구를 실행하므로 이벤트가 없고, 지금처럼 턴이 끝날 때의 변경 카드만 보인다. 공개 API: `tools.Result.FileChanges`, `tools.FileChange` / `FileChangeHunk` / `FileChangeOp`, `agentloop.Event.ToolFileChanges`.

- **사이드바와 데스크톱 트레이도 무인 실행 승인을 needs input으로 본다 (#1033)** — `GET /v1/chat/activity`가 ops 큐에서 기다리는 cron·텔레그램·subagent 실행의 도구 호출을 별도 배열 `queued_approvals`(`approval_id`, `session_id`, `session_title`, `source`, `tool_name`, `preview`, `requested_at`)로 알려 준다. 채팅 권한 요청(`pending_approvals`)과 섞이지 않으므로 어떤 클라이언트도 이를 `/v1/chat/permissions`로 답하지 않는다. 콘솔 사이드바는 그 세션에 `needs input` 표시를 붙이고 브라우저 알림도 같은 기준으로 보낸다. 데스크톱 트레이는 대기 수에 포함하고 메뉴와 알림에서 채팅 열기 또는 승인·거절(`POST /v1/ops/approvals/{id}/approve|reject`)을 제공한다. ops 경로는 관리자 경로가 아니라 활동 조회와 같은 사용자 토큰으로 충분하다.

- **데스크톱 셸: 창 상태 기억과 세션별 창 (#1031)** — `tars-desktop`이 콘솔 창의 크기·위치·최대화 상태를 기억해 다음 실행 때 그대로 연다. 저장된 위치가 지금 연결된 어느 화면에도 없으면 기본 위치(가운데, 기본 크기)로 열고, 화면 정보를 얻지 못하는 환경에서는 값을 적당한 범위로만 자른다. 트레이 메뉴의 **최근 채팅 → Open in new window**나 `tars://session/<id>?window=new` 링크로 채팅을 따로 된 창에서 연다 — 각 창은 같은 로컬 서버의 `/console/chat/<id>`를 띄우고 루프백 전용·토큰 규칙은 메인 창과 같으며, 링크는 여전히 창을 열기만 할 뿐 승인에 답하거나 메시지를 보내지 않는다. 이미 창이 있는 채팅은 그 창을 앞으로 가져오고, 세션 창은 최대 8개까지다. 셸을 종료할 때 열려 있던 세션 창은 다음 실행 때 제자리에 다시 열린다. 모든 상태는 `<사용자 설정 폴더>/tars-desktop/window.json`(0600)에 저장되며, 이전 형식 파일도 그대로 읽는다.

- **세션 보드가 무인 실행 승인도 센다 (#970)** — cron·텔레그램·subagent 실행이 ops 큐에서 승인을 기다리면 그 세션 카드가 `needs input`이 되고 "무인 실행 승인 대기 n건"을 보여준다. `GET /v1/chat/board`의 세션마다 `queued_approvals`가 추가됐다. 카드를 누르면 채팅이 열리고, 채팅의 needs-input 바나 Ops 페이지에서 답할 수 있다.

- **무인 실행도 세션 권한 모드를 따른다 (#970)** — 세션을 Ask / Accept edits / Plan 모드로 두면, 그 세션의 cron 작업·텔레그램 메시지 처리와 그 세션이 띄운 subagent도 같은 규칙으로 도구를 쓴다. 지금까지 이런 실행은 지켜보는 사람이 없어 모든 도구를 묻지 않고 실행했다. 물어야 할 호출은 ops 승인 큐에 **도구 호출 승인**(`tool_permission`)으로 올라가고 "입력 필요" 알림이 뜨며, 실행은 답을 기다린다. 답은 Ops 페이지나, 그 세션 채팅 입력창 위에 나타나는 입력 필요 바에서 한다. 승인하면 호출이 실행되고, 거부하면 건너뛰고 모델에 거부 사실을 알린다. 30분 안에 아무도 답하지 않으면 호출을 건너뛰고 `expired`로 닫으며, 서버가 재시작되면 남은 질문도 닫는다. "이 폴더에서 항상 허용" 규칙은 무인 실행에도 적용된다. 모드를 고르지 않았거나 Auto인 세션은 이전과 같이 동작한다. 결정은 모두 자동화 감사 기록에 `source`(cron / telegram / subagent)와 함께 남는다.

- **Changes 패널: 파일 트리와 턴 행에서 바로 되돌리기 (#969)** — 선택한 턴의 바뀐 파일을 폴더 트리로 보여준다. 폴더 행은 파일 수와 +/− 합계를 보이고 접고 펼 수 있으며, 폴더 하나만 든 폴더는 한 행(`src/lib/`)으로 합친다. 턴 목록의 각 행 옆 `↺` 버튼은 그 턴 전체를 되돌린다 — 턴을 먼저 고를 필요 없이 `턴 되돌리기`와 같은 미리보기·확인을 거친다.

- **세션별 권한 모드와 plan 승인 (#970)** — 채팅 상태 바에서 세션마다 권한 모드를 고른다: **Ask**(위험 도구마다 묻기), **Accept edits**(파일 편집은 묻지 않음), **Plan**(읽기만; 편집·명령 거부), **Auto**(묻지 않음). 컴포저에서 `⇧Tab`으로 순환한다. 세션 값은 `.tars` override와 `llm.claude_code_cli.permission_mode`보다 우선하며, `claude-code-cli`는 `--permission-mode`로, 네이티브 provider는 도구 게이트로 적용된다. 고르지 않으면 이전 동작 그대로다(네이티브는 Ask, `claude-code-cli`는 설정값). Plan 모드에서 Claude Code가 `ExitPlanMode`로 계획을 내면 대화에 계획 카드가 뜨고 "승인 · 편집 허용" / "승인 · 자동" / "계속 계획"으로 답한다 — 승인하면 모드가 저장되고 실행 중인 CLI도 바로 전환된다. 네이티브 provider는 plan 모드에서 위험 도구를 카드 없이 거부하고, 답이 끝난 뒤 컴포저 위 plan 바에서 승인한다. 모드 변경과 도구 승인·거부·철회는 ops 자동화 감사 기록(`GET /v1/ops/automation-audit?session_id=`)에 남는다. `antigravity-cli`는 CLI 자체 설정이 권한을 정하므로 상태 바에 "CLI 정책"으로만 표시한다. 공개 API: `session.Session.PermissionMode`, `session.Store.SetPermissionMode`.

- **"이 폴더에서 항상 허용" (#970)** — 승인 카드에 네 번째 선택지(`a`)가 생겼다. 고르면 그 규칙이 세션의 작업 폴더에 대해 저장되어, 그 폴더에서 일하는 모든 세션이 서버를 재시작한 뒤에도 묻지 않고 실행한다. 규칙은 "이 세션 동안 허용"과 같은 방식으로 만든다(`Bash(npm test:*)`, `exec(go test:*)`, `write_file`; 복합 명령·`rm`·`sudo`에는 제안하지 않음). **저장 위치는 프로젝트가 아니라 TARS 워크스페이스**(`_shared/permissions/always-allow.json`, 심볼릭 링크를 푼 폴더 경로별)다: 허용 규칙은 권한을 넓히므로, 클론한 저장소가 실어 올 수 있는 `.tars` 설정은 계속 deny 전용으로 두고 허용 규칙은 사람이 카드에서 고른 것만 쓴다. `claude-code-cli`는 저장된 규칙을 매 턴 `--settings`의 `permissions.allow`로 받고(Claude Code가 deny를 먼저 적용), 네이티브 provider는 게이트가 묻기 전에 확인한다. 세션 설정 패널의 새 **권한** 탭에서 폴더의 규칙을 보고 지운다(`GET` / `DELETE /v1/chat/permission-rules?dir=`). 공개 API: `llm.ChatOptions.ClaudeCodePermissionAllow`, `agentloop.RunOptions.ClaudeCodePermissionAllow`.

- **옆 세션 패널 (#971)** — 채팅 오른쪽 레일의 `◫`(옆 세션)로 다른 세션을 지금 세션 옆에 띄운다. 그 세션의 대화를 보고, 진행 중인 턴을 실시간으로 따라가고, 승인 카드에 답하고, 메시지를 보낼 수 있어 두 세션을 전환 없이 나란히 다룬다. `열기`로 그 세션을 메인으로 옮긴다. 턴 피드(`GET /v1/chat/stream`)를 쓰므로 다른 탭이나 cron이 시작한 턴에도 붙는다.

- **턴이 콘솔을 떠나도 계속 돈다 (#971)** — 다른 세션으로 옮기거나 새로고침하거나 연결이 끊겨도 진행 중인 채팅 턴이 멈추지 않는다. 지금까지는 요청이 끊기면 턴도 취소됐다. 멈추는 방법은 이제 명시적인 중지(`POST /v1/chat/cancel`)뿐이다. 세션으로 돌아오면 콘솔이 진행 중인 턴에 다시 붙어, 지금까지의 답과 도구 호출, 대기 중인 승인 카드를 그대로 다시 보여주고 이어서 받는다(`GET /v1/chat/stream?session_id=`). 따라서 승인 질문도 연결이 끊겼다고 닫히지 않고, 돌아와서 답할 때까지 기다린다.

- **세션 worktree와 저장소 write lease (#971)** — 한 저장소에서 두 세션이 동시에 파일을 고쳐 변경이 섞이던 문제를 막는다. 채팅 턴은 세션 작업 폴더의 git 저장소에 대한 write lease를 잡고(턴 동안과 끝난 뒤 15분), 다른 세션이 lease를 쥔 저장소에서 턴을 시작하면 그 세션은 자동으로 자기 worktree(브랜치 `tars/session-<id>`)로 옮겨 가 거기서 작업한다. 세션에 묶인 cron 실행도 체크아웃 대신 worktree에서 돈다. 채팅 헤더의 ⑂ 칩에서 직접 격리할 수 있고, 격리된 세션은 바뀐 파일을 보여주며 **체크아웃에 적용**(커밋·stage 없이 작업 트리에 패치, 충돌하면 아무것도 바꾸지 않음), **브랜치로 보관**(남은 변경을 브랜치에 커밋하고 폴더 제거), **폐기** 중 하나로 끝낸다. 세션을 지우면 작업은 브랜치에 보관된다. `.tars/settings.json`의 `worktree_include`로 `.env` 같은 gitignore 파일을 worktree에 복사한다 — 명령을 실행하는 설정은 클론한 저장소가 명령을 실행하게 되므로 받지 않는다(`worktree_setup`은 차단 필드). 세션별로 자동 격리를 끌 수 있다. Windows도 지원한다. 공개 API: `session.SessionWorktree`, `session.Session.Worktree` / `Isolation`, `session.Store.SetWorktree` / `SetIsolation`, `session.IsolationOff`.

- **콘솔 홈이 세션 보드가 됐다 (#971)** — `/console`이 모든 채팅 세션을 작업 중인 저장소(활성 cwd의 git 최상위)별로 묶어 보여준다. 카드마다 상태 배지(`입력 필요` / `실행 중` / `완료 · 미확인` / `유휴`), 브랜치, 파일을 바꾼 가장 최근 턴의 변경(`파일 3개 +6 −2`, 턴 체크포인트에서), 실행 시간 또는 마지막 턴 이후 시간, 이번 달 비용이 붙는다. 상태별 필터 칩, 제목·저장소·브랜치 검색, 최근/상태/제목/비용 정렬이 있고 필터와 정렬은 브라우저에 남는다. 서버는 `GET /v1/chat/board` 한 번으로 이 정보를 준다(`chat_board.go`: 세션 저장소 + #1014의 활동 추적 + 체크포인트 인덱스 + 사용량을 세션별로 한 번에 집계, 저장소·브랜치는 15초 캐시). 세션 자신의 아티팩트 폴더에 있는 세션은 "작업 폴더 없음" 묶음으로 간다. "완료 · 미확인"은 브라우저별이다 — 콘솔이 localStorage에 세션을 마지막으로 본 시각을 남긴다. 채팅 사이드바의 각 세션에도 `실행 중` / `입력 필요` 배지가 실시간으로 붙고, "알림 받기"를 켜면 백그라운드 세션이 입력을 기다리거나 끝날 때 브라우저 알림이 온다(보고 있는 세션은 제외, 클릭하면 그 채팅이 열린다). 활동은 `GET /v1/chat/activity`를 4초마다, 승인 이벤트가 오면 즉시 다시 읽는다. 예전 홈 대시보드는 System 그룹 맨 앞의 **개요**(`/console/system`)로 옮겼다.

- **턴이 도는 동안 후속 메시지를 대기열에 쌓는다 (#971)** — 실행 중인 채팅에서 Enter(또는 Stop 옆에 나타나는 **대기열에 추가**)는 이제 메시지를 버리지 않고 입력창 위 대기열에 넣는다. 턴이 스스로 끝나면 다음 메시지를 하나씩 턴마다 보낸다. 입력 중인 초안은 건드리지 않는다. 메시지마다 **지금 보내기**(실행 중인 턴을 멈추고 이 메시지를 먼저 보냄), **수정**(입력창으로 되돌림), **×**가 있다. **Stop**을 누르거나 턴이 실패하거나 대기열이 남은 채팅을 다시 열면 대기열은 일시정지되고 **다시 시작**을 눌러야 보낸다. 첨부 파일과 멘션도 함께 대기해 입력한 그대로 나간다. 턴 도중 메뉴에서 고른 슬래시 명령도 바로 실행하지 않고 대기열에 넣는다. 전에는 `/compact`나 `/new`가 실행 중인 턴을 끊어 버렸다. 대기열은 세션별이고 페이지가 열려 있는 동안 메모리에만 있다.

- **데스크톱 셸 `tars-desktop` (#972)** — 로컬 TARS 서버의 콘솔을 네이티브 창으로 띄우는 얇은 Wails v3 앱이 `desktop/`에 추가됐다(별도 Go 모듈이라 서버 의존성 그래프에 webview 툴킷이 들어가지 않는다). 브라우저 탭이 못 하는 것만 더한다: 트레이 아이콘이 서버 상태(꺼짐 / 대기 / 실행 중 / 승인 대기)를 보여주고, 메뉴에서 승인 대기 중인 도구 호출을 바로 허용·거부하거나 최근 채팅을 연다. 승인 질문은 네이티브 알림으로도 오며 알림의 "허용 1회 / 이 세션 동안 허용 / 거부" 버튼이 `POST /v1/chat/permissions/{id}`로 답한다 — 다른 곳에서 답하면 알림은 거둬진다. 전역 단축키(기본 `CmdOrCtrl+Alt+K`, `--hotkey`/`TARS_DESKTOP_HOTKEY`로 변경, `off`로 끔)로 창을 토글하고, `tars://session/<id>`·`tars://new?cwd=<폴더>` 링크를 연다(macOS는 Info.plist, Windows·Linux는 첫 실행 때 사용자 단위로 등록). 폴더를 앱 아이콘에 떨어뜨리거나 링크로 넘기면 그 폴더에서 새 채팅을 시작할지 먼저 묻는다 — 링크는 어디서나 올 수 있으므로 셸은 링크로 승인하거나 메시지를 보내지 않는다. 창을 닫으면 숨기기만 해서 콘솔 스트림이 유지되고, 셸을 종료해도 서버는 계속 돈다(macOS는 launchd 서비스, 그 밖은 셸이 한 번 띄운 분리된 `tars serve`). 콘솔의 `target="_blank"` 링크는 기본 브라우저로 연다. 창 위치는 모니터 구성이 바뀌어도 화면 안에 들어오게 복원된다. 셸은 루프백 주소의 서버에만 붙는다. 릴리스는 `tars-desktop_<버전>_<os>_<arch>` 아카이브(macOS arm64/amd64 `.app`, Linux amd64, Windows amd64)를 같은 GitHub 릴리스와 `checksums.txt`에 올리고, 셸은 그 체크섬으로 검증하며 스스로 업데이트한다. macOS 번들은 아직 ad-hoc 서명이라 처음 열 때 Gatekeeper 확인이 필요하다. 이 기능은 `GET /v1/chat/activity`(실행 중 턴과 승인 대기 목록, #1014)를 쓴다.

- **다른 클라이언트도 채팅 턴의 진행과 승인 대기를 안다 (#972)** — `GET /v1/chat/activity`가 턴이 도는 세션(`running`)과 답을 기다리는 도구 승인 질문(`pending_approvals`: `request_id`, `session_id`, 세션 제목, 도구 이름, 명령·파일·URL 미리보기, 이유)을 돌려준다. 새 질문이 생기면 `/v1/events/stream`에 `category: "approval"` 알림을 한 번 보낸다(`session_id`, 새 필드 `request_id`, `open_path: /console/chat/<id>`). 지금까지 질문은 그 턴을 돌리는 콘솔 요청에만 흘러서, 다른 세션을 보고 있거나 콘솔 창이 가려져 있으면 알 방법이 없었다. 데스크톱 셸(#972)의 트레이 "입력 필요" 표시와 알림의 승인 버튼이 이것을 쓴다. 답은 지금처럼 `POST /v1/chat/permissions/{request_id}`로 한다. 추적은 턴 스트림이 보내는 권한 이벤트를 지켜보는 방식이라 `claude-code-cli`와 네이티브 게이트 양쪽을 코드 변경 없이 덮고, 턴이 끝나면 남은 질문도 목록에서 빠진다.

- **네이티브 provider의 위험 도구도 채팅에서 승인한다 (#970 B)** — anthropic / openai / openai-codex / gemini 세션에서 `exec`, `process`, `write_file`, `edit_file`, `apply_patch`, `workspace`, `project_skill`(기존 high-risk 목록)을 실행하기 전에 콘솔에 묻는다. 읽기 도구는 그대로 바로 실행된다. 질문은 `claude-code-cli`와 같은 `permission_request` 이벤트로 가서 같은 카드에 뜨므로 콘솔은 provider를 구분하지 않는다. 거부는 턴을 멈추지 않는다: 도구는 실행되지 않고 `Tool call denied: …`가 그 호출의 결과로 모델에 전달돼 모델이 다른 방법을 찾는다. "이 세션 동안 허용"은 서버 메모리에 세션별로 남는다 — `exec`는 명령 prefix(`exec(git status:*)`)로, 파일 도구는 도구 단위로. 복합 명령·리다이렉트·`rm`·`sudo`와 임의 명령을 띄울 수 있는 `process`에는 규칙을 제안하지 않으며, prefix 규칙도 셸 구문이 섞인 명령에는 적용되지 않는다. 서버를 재시작하면 세션 규칙은 사라진다. `pkg/agentloop`에 `ToolAuthorizer`(`Authorize(ctx, ToolCallRequest) (ToolDecision, error)`)와 `RunOptions.ToolAuthorizer`가 추가됐다 — 관찰만 하는 `Hook`과 달리 호출을 막을 수 있고, `Authorize`의 오류는 결정을 못 내린 것으로 보고 턴을 멈춘다. 콘솔이 `interactive_permissions`를 싣지 않는 호출(cron, 텔레그램, subagent 실행)은 게이트가 없어 동작이 그대로다.

- **채팅 안 도구 승인 카드 — `claude-code-cli` (#970 1차)** — Claude Code가 자기 권한 규칙으로 허용하지 않는 도구 호출을 이제 채팅에서 바로 허용하거나 거부한다. 지금까지는 턴이 `-p`로 돌아 CLI가 물을 방법이 없었고, 모델이 "승인이 필요합니다, 진행할까요?"라고 글로 되묻는 데서 멈췄다 — 그렇게 답해도 그 답은 CLI의 권한 확인에 닿지 않았다. 콘솔은 채팅 요청에 `interactive_permissions: true`를 싣고, 서버는 그 턴에만 #1004의 권한 핸들러를 붙여 질문을 SSE `permission_request`로 보낸 뒤 `POST /v1/chat/permissions/{request_id}`의 답(`allow_once` / `allow_session` / `deny`)을 기다린다. 대화 안 카드는 명령·파일·URL 미리보기와 이유를 보여주고, 포커스가 카드에 있을 때 `y` / `s` / `n`으로도 답한다. "이 세션 동안 허용"은 서버가 만든 `destination: session`의 prefix 규칙(`Bash(npm test:*)`)을 보낸다 — Claude Code 자신의 제안은 정확한 명령 하나에 기본 저장 위치가 프로젝트의 `.claude/settings.local.json`이라 쓰지 않으며, 복합 명령·리다이렉트·`rm`·`sudo`에는 규칙을 제안하지 않는다. 턴이 취소되거나 콘솔 연결이 끊기면 대기 중인 질문은 `withdrawn`으로 닫힌다. 사람이 답을 기다리는 시간은 `CLAUDE_CODE_CLI_TIMEOUT`(기본 5분)에서 빠진다 — CLI 자신은 무기한 기다리므로, 이전에는 5분을 넘겨 고민하면 턴 전체가 타임아웃으로 실패했을 것이다. cron·텔레그램처럼 답할 사람이 없는 호출은 핸들러를 받지 않아 동작이 그대로다. 네이티브 provider 게이트, "항상 허용" 저장, 무인 실행의 ops 큐 연결, 권한 모드 전환 UI는 #970의 다음 단계다.

- **`claude-code-cli` 권한 프롬프트를 호출자에게 넘기는 경로 (스파이크 #996)** — `ChatOptions.ClaudeCodePermissionHandler`를 주면 그 턴은 `-p <prompt>` 대신 `--input-format stream-json --permission-prompt-tool stdio`로 실행되고, Claude Agent SDK가 쓰는 stdio 제어 프로토콜로 CLI의 `can_use_tool` 질문이 핸들러에 도착한다. 핸들러는 허용/거부와 함께 입력 수정(`UpdatedInput`), 권한 규칙 추가(`UpdatedPermissions`), 턴 중단(`Interrupt`)을 돌려줄 수 있다. 요청이 그 세션의 CLI 프로세스 파이프로 오므로 #970이 MCP 승인 툴 경로에서 걱정한 세션 식별 문제가 없다. 프로토콜 코덱은 `pkg/llm/internal/ccproto`에 있어 공개 API를 늘리지 않는다. CLI는 stdin EOF에만 종료하고 그 뒤로는 질문에 답할 수 없으므로, stdin은 결과가 오고 진행 중인 subagent 작업이 없을 때 닫는다 — 비동기 subagent는 부모의 첫 결과 뒤에 권한을 묻고 끝나면 후속 턴을 깨운다(2.1.283 실측). 핸들러가 없으면 기존 `-p` 호출이 그대로이며, 아직 채팅 서버에는 배선하지 않았다. 실제 CLI 왕복은 `go test -tags integration ./pkg/llm/ -run TestClaudeCodeCLIControlLive`로 확인한다.
- **`cmd/apisnapshot`이 `internal` 패키지를 건너뛴다** — Go는 `pkg/x/internal/y`를 부모 밖에서 import하지 못하게 막으므로 그 아래는 외부 소비자가 기댈 수 있는 표면이 아니다.

### Fixed

- **`tars auth init` / `tars auth passwd`가 비밀번호를 화면에 그대로 보여주던 문제** — 프롬프트가 stdin을 줄 단위로 읽어 입력한 비밀번호가 터미널에 에코됐다. 이제 stdin이 터미널이면 `golang.org/x/term`으로 에코 없이 읽고, 오타로 로그인이 막히지 않도록 `Confirm password:`로 한 번 더 받아 다르면 `passwords do not match`로 아무것도 저장하지 않는다. 입력 중 Ctrl-C를 누르면 터미널 에코를 되돌린 뒤 종료(130)한다. 파이프·리다이렉트 입력(`echo pw | tars auth passwd user`)은 이전처럼 한 줄만 읽고 확인을 묻지 않으며, `--password`와 `TARS_INITIAL_ADMIN_PASSWORD`도 그대로 우선한다.

- **작업 원장(`workstore.Store`)의 `Close`가 DB 파일을 연 채로 반환하던 문제** — `sql.DB.Close`는 쉬고 있는 연결만 닫고, 사용 중인 연결은 반환될 때 닫는다. 그런데 컨텍스트가 취소된 트랜잭션은 database/sql이 자기 고루틴에서 롤백하므로, 호출자가 이미 반환한 뒤에도 연결이 잠깐 사용 중으로 남는다. 스케줄러를 멈추면(5ms 폴링 중 컨텍스트 취소) 이 창이 자주 열려, 바로 뒤에 원장 폴더를 지우면 Windows에서 "다른 프로세스가 파일을 사용 중" 오류가 났다 — `windows-test`의 `internal/apptool` durable subagent 테스트가 PR과 무관하게 간헐 실패한 원인이다. 이제 `Close`는 모든 연결이 실제로 닫힐 때까지 기다리고, 5초 안에 반환되지 않는 연결(누수된 트랜잭션·Rows)은 오류로 알린다.

- **세션 보드가 새 세션을 저장소에서 일하는 세션으로 보여주던 문제 (#971)** — 워크스페이스가 심볼릭 링크 아래에 있으면(macOS의 `/var`·`/tmp`, 옮긴 `~/.tars`) 아직 자기 아티팩트 폴더에 있는 세션도 그 폴더를 작업 폴더·저장소로 표시했다. 세션 저장소는 cwd를 링크를 푼 경로로 저장하는데 보드는 설정된 워크스페이스 경로와 글자 그대로 비교했기 때문이다. 이제 체크포인트 코드(#1005)처럼 링크를 풀어 비교한다. 보드의 `cwd`는 계속 저장된 값, 즉 `GET /v1/admin/sessions/{id}/cwd`와 같은 값을 보낸다.

- **콘솔 파일 패널이 실패하거나 거부된 쓰기를 "수정됨"으로 보여주던 문제** — `write_file` / `edit_file` / `apply_patch` 호출이면 결과와 상관없이 아티팩트로 잡아서, 아무것도 쓰지 않은 호출도 파일 목록에 올랐다. 도구 승인(#970)으로 거부가 흔해지면서 드러났다. 이제 오류로 끝난 호출은 스트리밍 중에도, 히스토리를 다시 불러올 때도 건너뛴다.

- **`claude-code-cli` 채팅 턴이 사용량에 $0으로 기록되던 문제** — provider는 CLI 결과 이벤트의 `total_cost_usd`를 이미 `Usage.CostUSD`로 파싱하고 있었지만, 사용량 추적은 가격표만 봤다. 이 provider의 tier는 `haiku`/`sonnet` 같은 별칭으로 모델을 지정해 가격표에 없으므로 `estimated_cost_usd: 0`, `pricing_known: false`가 됐고 콘솔 상태 바도 `$0`을 보였다. 이제 provider가 비용을 직접 보고하면(`CostUSD > 0`) 그 값을 항목의 비용으로 기록하고 `pricing_known: true`, 새 필드 `cost_source: "provider"`를 남긴다. 가격표 추정은 fallback으로 남으며 그때는 `cost_source: "estimate"`, 둘 다 없으면 필드를 생략한다. 합계가 같은 필드를 읽으므로 `/v1/usage/summary`와 일/주/월 한도 검사에도 그대로 반영된다. `llm_tier_recommendation` 신호의 비용 차원도 같은 규칙을 따른다. `antigravity-cli`는 CLI가 비용을 보고하지 않아 이전처럼 미가격 상태로 남는다.

## [0.37.1] - 2026-09-09

### Fixed

- **`openai-codex` 모델 목록의 `client_version`은 tars 빌드 버전이 아니라 Codex CLI 버전이어야 한다** — v0.36.0의 수정은 "CLI 버전을 흉내내지 않고 tars 자신의 빌드 버전을 보낸다"고 했는데, 백엔드는 그 값을 호출자 이름표가 아니라 **호환성 하한선**으로 쓴다. 같은 토큰으로 2026-09-09 실측: `dev` → 400 `Invalid client_version format`, `0.37.0` → 200이지만 빈 목록, `0.147.0` → 5개(gpt-6-astra 없음), `0.153.4` 이상 → 6개. 게다가 tars를 라이브러리로 쓰는 쪽(linetta)은 `buildinfo.Version`이 ldflags로 채워지지 않아 늘 `dev`를 보내고 있었다 — v0.37.0으로 범프해도 새로고침이 여전히 실패한 이유. 이제 `pkg/llm`이 검증된 CLI 버전 상수(`0.153.4`)를 보내며, 새 모델이 더 새 CLI에만 보이면 그 상수를 올린다. `internal/buildinfo` 의존은 `pkg/llm`에서 빠진다.

## [0.37.0] - 2026-09-08

### Changed

- **`pkg/tools`가 더 이상 session 런타임을 링크하지 않는다** — 패키지 문서는 "TARS의 session 배선은 internal에 남는다"고 약속하는데, `memory_search`가 과거 대화를 검색하려고 `internal/session`을 직접 열고 있어서 `pkg/tools`를 임포트하는 모든 소비자가 — `web_fetch` 하나만 쓰려는 쪽까지 — 트랜스크립트 저장소 전체를 링크했다. linetta의 의존성 게이트(`pkg/session` 금지)가 v0.36.0 범프에서 이걸 잡았다. 이제 과거 대화 검색은 `tools.TranscriptSource`를 넘겨 켜는 것이다: `NewMemorySearchToolWithTranscripts` / `NewMemoryToolWithTranscripts`가 추가됐고, 기존 `NewMemorySearchTool` / `NewMemoryTool`은 시그니처 그대로 대화를 검색하지 않는 변형이 됐다(`include_sessions`는 아무것도 찾지 않고, 다른 소스도 꺼져 있으면 "no memory sources found"를 돌려준다 — 하지도 않은 검색을 "매치 없음"이라고 말하지 않도록). `*session.Store`를 잇는 어댑터는 새 서브패키지 `pkg/tools/sessiontranscripts`에 있어, 대화 검색을 원하는 임포터만 session을 함께 가져간다. TARS 서버 자신은 두 호출 지점에서 어댑터를 물려 동작이 그대로다. 공개 API는 추가만 있고 제거는 없다.
- **`pkg/tools`가 더 이상 `pkg/llm`도 링크하지 않는다** — 같은 게이트의 두 번째 항목. v0.34.3까지는 `ToolSchema`/`ToolFunctionSchema`가 `internal/llm`에 있고 `pkg/llm`이 그걸 별칭했는데, #957이 방향을 뒤집어 정의를 `pkg/llm`에 두면서 `Registry.Schemas()` 하나 때문에 `pkg/tools`가 프로바이더 클라이언트 전부를 끌고 왔다. 두 타입은 이제 잎 패키지 `pkg/toolschema`(`Schema`, `FunctionSchema`)에 살고, `pkg/llm.ToolSchema` / `ToolFunctionSchema`는 그 별칭이라 호출 코드는 그대로 컴파일된다. API 스냅샷에서 `pkg/llm field ToolSchema.*` 줄이 사라지는 건 스냅샷 도구가 별칭 타입의 필드를 걷지 않아서이지 필드가 없어진 게 아니다 — 타입 항목 자체는 남아 있고 리터럴 `llm.ToolSchema{Type:…, Function:…}`는 전과 같이 쓰인다.

## [0.36.0] - 2026-09-08

### Added

- **요청 형태별 캐시 사용량 측정 (#921)** — `usage.Entry`에 `tool_count`를 기록하고 `GET /v1/usage/summary?group_by=shape`로 호출을 `with-tools` / `no-tools` 두 행으로 나눈다. Anthropic은 `tools` → `system` → `messages` 순으로 prefix를 만들기 때문에 tools 없는 요청은 같은 턴 안이라도 tool을 실은 요청이 쓴 캐시 엔트리에 걸릴 수 없다. `agent.Loop`가 매 턴을 tools 없는 호출로 끝내므로 한 턴이 두 형태를 모두 만들고, 이 분리 없이는 둘의 캐시 read/write가 뭉쳐 보여 어느 쪽이 이득이고 손해인지 판별할 수 없었다. #933이 남긴 미검증 측정 항목을 실제로 읽을 수 있게 하는 계측이며, 판독 방법과 함정은 `docs/usage-signals.md`에 정리했다. `tool_count`는 이 변경 이후 기록분에만 있으므로 그 이전 항목은 전부 `no-tools`로 잡힌다.

- **Anthropic 메시지 배열 rolling cache breakpoint (#921)** — 완료된 턴 경계에 최대 2개의 `cache_control` 마커를 찍어 대화가 길어져도 이전 transcript를 캐시 prefix로 재사용한다. 가장 새 마커는 직전 완료 턴의 마지막 메시지에, 두 번째는 그 앞 턴에 놓여 이전 요청이 이미 데운 위치를 fallback으로 유지한다. 진행 중인 턴(수신 user 메시지 + in-flight tool 교환)에는 찍지 않으므로 tool 루프 반복 사이에 배치가 흔들리지 않고 `tool_use`/`tool_result` 쌍도 갈라지지 않는다. system/tool 마커를 포함한 요청 전체 breakpoint는 프로바이더 상한 4개를 넘지 않는다.

- **`antigravity-cli` provider** — Reuses a locally installed `agy` CLI the way `claude-code-cli` reuses `claude`, via `agy --print <text> --output-format stream-json`. The CLI owns its Google login in the system keyring, so the kind takes no `api_key` and no `base_url` and no credential passes through TARS. Multi-turn resumes through the stream's `conversation_id` (`--conversation`), `ReasoningEffort` maps to `--effort`, and a `json_schema` response format maps to `--json-schema`. Tools remain the CLI's own and are reported on `ChatResponse.ProviderExecutedTools` for audit only, never re-dispatched through TARS' registry. `AGY_CLI_MODE` accepts only `accept-edits` or `plan`; there is deliberately no path to `--dangerously-skip-permissions`. Requires Antigravity CLI 1.1.12 or newer.

### Changed

- **콘솔 표면 축소 및 #919 Phase 2-3 / #930 동결 (#931)** — 내비게이션을 chat + pulse, 그리고 남은 페이지가 동작하는 데 필요한 approvals / logs / config만 남기고 정리했다. lineage, plans, memory, sysprompt, extensions, agentruntime, channels, cron, analytics, reflection은 **nav에서만 감춘 것**이라 라우트·컴포넌트·백엔드 패키지는 그대로이고 URL로는 여전히 접근된다 — 실제로 매일 쓰는 것보다 훨씬 넓은 표면을 계속 유지·보수하는 비용이 문제였지 코드가 잘못된 게 아니었다. `/console/config`는 Quick Start 점검만 남기고 165필드 Inspect 패널과 YAML 읽기 뷰를 제거했다(read-only가 아니라 제거). Quick Start 카드, 온보딩 마법사 재진입, Test connection 딥링크, Remote Access, 재시작, 워크스페이스 리셋은 그대로다. `internal/config` 스키마와 설정 쓰기 라우트는 손대지 않았으므로 CLI/스크립트 경로는 영향이 없다. 아울러 epic #919의 Phase 2(public library boundary, #927/#928/#929)와 Phase 3의 #930(레이어 경계 강제 + 멀티레포 분리 유예)은 **동결**한다 — ADR·depguard 규칙·패키지 이동은 이번에 구현하지 않으며, #931 LP-012는 이 축소로 마무리된 것으로 본다. 정책 본문은 `frontend/console/DESIGN.md`의 Console Purpose & Surface Policy에 기록했다.

### Fixed

- **`openai-codex` 모델 목록이 항상 401이었고, 그 401이 멀쩡한 리프레시 토큰을 소모하던 문제** — `FetchModels`가 Codex에 대해 `https://api.openai.com/v1/models`, 즉 OpenAI **플랫폼** API를 쳤다. ChatGPT OAuth 토큰은 플랫폼 API 키가 아니므로 그 호스트는 매번 401을 돌려줬고, 코드는 그 401을 "토큰 만료"로 읽어 `refreshCredential(PersistSource: true)`로 유효한 리프레시 토큰을 쓰고 `auth.json`을 다시 쓴 뒤 같은 잘못된 호스트로 재시도했다 — 로그인이 정상인 사용자에게 "다시 로그인하라"는 안내가 나가던 경로다. 채팅은 처음부터 `llmdefaults.OpenAICodexBaseURL`(ChatGPT 백엔드)로 가고 있었다. 이제 Codex CLI와 같은 곳(`<base>/codex/models?client_version=…`, `codex-rs/codex-api/src/endpoint/models.rs`)을 채팅과 같은 세 헤더(`Authorization`, `chatgpt-account-id`, `originator`)로 호출하고, 응답도 OpenAI 스타일 `{data:[{id}]}`가 아니라 백엔드의 `{models:[{slug, visibility, priority, …}]}`로 읽는다. `visibility: "list"`인 슬러그만 백엔드의 priority 순으로 돌려주며(`hide`는 `codex-auto-review` 같은 내부 모델), `client_version`에는 CLI 버전을 흉내내지 않고 tars 자신의 빌드 버전을 보낸다. 401 시 리프레시-1회-재시도는 그대로지만 이제 올바른 호스트에서만 일어나므로 실제로 만료된 토큰에만 닿는다.

- **Codex 채팅이 매번 왕복 하나를 버리던 문제** — ChatGPT 백엔드는 스트리밍이 아닌 요청에 400 `"Stream must be set to true"`을 돌려준다. 클라이언트는 `OnDelta`가 없으면 `stream:false`로 먼저 보내고 그 400을 받은 뒤에야 `stream:true`로 다시 보냈으므로, `Ask()`와 델타 콜백 없는 모든 `Chat()` — 연결 테스트가 정확히 이 경우다 — 가 첫 응답 전에 요청 하나를 낭비했다. Codex는 스트림 전용이므로 처음부터 `stream:true`, `Accept: text/event-stream`으로 보내고, JSON 응답 파서와 "stream required" 폴백 경로는 삭제했다. SSE 파서는 `OnDelta`가 없어도 완전한 `ChatResponse`를 조립하므로 호출자 쪽 차이는 없다. 백엔드가 스트리밍 요청에 그 400을 돌려주는 일이 생기면 이제 조용히 재전송하지 않고 오류로 올린다.

- **`llmdefaults.OpenAICodexModel`이 더 이상 서비스되지 않는 `gpt-5.3-codex`를 가리키던 문제** — ChatGPT 백엔드는 슬러그를 예고 없이 내리며, 이 값으로 보낸 요청은 400 `"not supported when using Codex with a ChatGPT account"`을 받았다. 모델을 비워 둔 호출자는 이 상수를 쓰므로 "기본값"이 곧 실패였다. 2026-09-08 기준 실제로 서비스되는 `gpt-5.6-sol`로 바꿨다. 모델 목록 엔드포인트가 진실의 원천이니, 목록을 받을 수 있는 호출자는 이 상수보다 목록을 우선해야 한다.

- **타임아웃된 검증 명령이 서술자를 남기면 `proofverifier`가 영구히 매달리던 문제** — `processCommandRunner.Run`은 검증 명령을 `sh -lc`로 실행하면서 stdout/stderr를 `strings.Builder`에 받는다. `*os.File`이 아니므로 `os/exec`가 파이프와 복사 고루틴을 만들고, `Wait`는 파이프의 **모든** 쓰기 끝이 닫힐 때까지 블록한다. 명령이 백그라운드 서술자를 띄웠다면 셸만 죽여도 그 서술자가 파이프를 계속 붙들기 때문에, 타임아웃이 걸린 뒤에도 `Run`이 데드라인에 반환하지 않고 서술자 수명만큼 매달렸다 — 임의의 셸 문자열을 실행하는 검증기에서는 스케줄러 고루틴이 무기한 묶이는 결과가 된다. `internal/llm`의 CLI 프로바이더들이 이미 쓰던 방식을 그대로 따라, unix에서는 셸을 자체 프로세스 그룹으로 띄우고 취소 시 그룹 전체를 SIGKILL하며, 양쪽 플랫폼 모두 `cmd.WaitDelay`(5초)로 잔여 파이프 대기를 끊는다. Windows에는 POSIX 프로세스 그룹이 없어 `WaitDelay`가 유일한 방어선이다. 아울러 이 경로를 밟게 만든 테스트 쪽 1초 예산을 30초로 올렸다 — 해당 호출들은 타이밍을 검증하지 않는데, 느린 Windows 러너에서는 Git Bash 로그인 셸이 프로필을 읽는 데만 1초 가까이 써서 CI가 산발적으로 깨졌다.

- **Anthropic에서 `reasoning_effort`가 무시되던 문제 (#922)** — Anthropic 클라이언트는 `effectiveThinkingBudget`만 읽고 `ReasoningEffort`는 전혀 보지 않았다. 출하되는 `config/default.yaml`이 이미 `kind: anthropic` tier(`light`)에 `reasoning_effort: minimal`을 걸어두고 있으므로, 검증되고 콘솔에 표시되며 아무 일도 하지 않는 설정이 그대로 배포되고 있었다. Messages API에는 네이티브 effort 노브가 없어 effort 레벨을 extended thinking 예산으로 번역한다 — `none` 끄기 / `minimal` 1024 / `low` 2048 / `medium` 8192 / `high` 16384. 예산은 답변 몫을 남기도록 `max_tokens`에서 headroom(1024)을 뺀 값으로 클램프되고, 그마저 프로바이더 하한(1024)에 못 미치면 거부당할 요청을 보내는 대신 thinking을 끄고 경고를 남긴다. `thinking_budget`은 더 구체적인 노브이므로 여전히 `reasoning_effort`보다 우선한다. 매핑표는 `config/tars.config.example.yaml`에 정리했다. 부수 효과로, 예산과 `max_tokens`가 같은 값이 되던(프로바이더가 거부하는 조합) 기존 동작도 함께 고쳐진다.

- **Anthropic assistant 턴에서 thinking 블록이 유실되던 문제 (#922)** — `toAnthropicAssistantMessage`가 assistant 턴을 text + `tool_use`로만 재구성했고, `ContentBlock`에 thinking/signature 필드가 없어 파싱된 추론은 문자열 `ReasoningContent`로 납작해진 뒤 사라졌다. Anthropic은 extended thinking이 켜진 상태에서 `tool_use`를 실은 assistant 턴에는 서명된 thinking 블록을 그대로 돌려받아야 하므로, thinking과 도구를 함께 쓰는 tier는 tool 루프 2회차부터 실패하게 되어 있었다 — 출하 tier 중 `thinking_budget`을 켠 것이 없어 잠재 상태였을 뿐이다. `gemini-native`가 `thoughtSignature`를 왕복시키는 방식(`gemini_native_convert.go`)을 그대로 따라, `ChatMessage.ReasoningBlocks`에 블록을 순서대로 보존하고 스트리밍·논스트리밍 파서 양쪽에서 서명(`signature_delta` 포함)을 수집한 뒤 `tool_use`보다 앞서 원래 순서로 다시 내보낸다. `redacted_thinking`은 내용을 들여다보지 않고 불투명하게 왕복한다. 서명이 없는 thinking 블록(이 변경 이전에 기록된 transcript)은 거부될 요청을 보내는 대신 조용히 빠진다. 블록은 transcript(`session.Message.reasoning_blocks`)에도 저장되므로 대화 도중 서버가 재시작해도 복원된다.

- **에이전트 턴의 마지막 호출이 캐시 계보를 벗어나던 문제 (#921)** — 루프가 반복을 소진한 뒤 답변을 받아내는 finalization 호출은 도구 목록을 통째로 뺀 채(`Tools: nil`) 나갔다. 프로바이더는 `tools` → `system` → `messages` 순으로 하나의 prefix 캐시 키를 만들기 때문에, 도구 없는 요청은 바로 앞 루프 반복들이 방금 쓴 prefix를 **읽을 수 없고**, 자기 캐시 write를 1.25배 요금으로 치르면서도 그 엔트리를 뒤이어 읽어줄 호출이 없었다. 이제 도구 목록을 유지하고 `tool_choice: none`으로 억제해 같은 계보에 머문다. 부수적으로 `ToolChoiceNone()`이 처음으로 실제 전송된다 — 모든 프로바이더가 `tool_choice`를 `len(tools) > 0`일 때만 실으므로 지금까지는 조용히 버려지고 있었다. 프로바이더가 `none`을 무시하고 도구 호출을 돌려주면 예전 방식(도구 제거)으로 한 번 재시도해, 텍스트 답변 보장은 그대로 유지한다.

- **온보딩 마법사 저장이 커스텀 tier를 지우던 문제 (#931)** — `buildConfigPayload`는 `llm_providers`를 디스크 기존값과 병합하면서 `llm_tiers`는 `heavy`/`standard`/`light`만으로 새로 만들어 통째로 반환했다. alias-keyed PATCH가 보낸 값으로 on-disk 집합을 대체하므로, `vision` 같은 커스텀 tier를 쓰는 사용자가 마법사에서 모델 하나만 바꿔 저장해도 그 tier가 설정에서 사라졌다. Config 페이지가 `llm_tiers` 편집을 마법사 딥링크로 넘기면서 이 경로가 일반 사용자에게 열렸다. 이제 tier도 provider와 동일하게 기존값 위에 덮어쓴다.
- **Inspect 뷰가 저장되지 않은 값을 보여주던 문제 (#931)** — Quick Start 밖에서는 Save/Discard 버튼이 숨는데 `getDisplayValue`는 view mode와 무관하게 dirty 값을 우선해서, "Read-only inspection" 배너 아래에 커밋되지 않은 편집이 서버 상태처럼 보였다. 사용자가 반영됐다고 믿고 재시작하면 편집은 사라진다. 이제 Inspect는 서버가 실제로 로드한 값만 보여준다.
- **DESIGN.md가 스스로 모순되던 문제 (#931)** — Quick Start 13개 게이트가 "stay interactive"라고 적힌 줄과, 같은 필드가 read-only가 된다고 적힌 줄이 공존했다. `embodiment_providers_json`의 실제 동작, 자격증명 7개 중 콘솔 입력란이 남은 2개와 YAML 전용이 된 5개(토큰 rotation에 호스트 파일 접근이 필요해진다는 결과 포함), 그리고 편집기 삭제 후 참조가 끊긴 `configStructured.ts` 드래프트 빌더 목록을 명시했다.

- **rolling cache breakpoint가 마커를 조용히 흘리던 문제 (#921)** — 예산은 마킹 가능 여부를 따지기 전에 최신 2개 턴으로 잘려 있어서, 가장 새 턴이 마커를 못 받는 형태(내용이 빈 assistant 메시지, 끝이 `tool_use`인 블록)면 그 슬롯을 더 오래된 턴으로 넘기지 않고 그냥 버렸다. 이제 최신 턴부터 역순으로 훑으며 **실제로 마커가 찍힌 경우에만** 예산을 소모하므로, 마킹 불가능한 턴은 건너뛰고 그 앞 턴이 fallback 자리를 채운다. 아울러 breakpoint 예산 계산에서 실행되지 않던 분기를 걷어내고(`hasSystemBlocks`/`hasTools` bool 두 개 → 예약 슬롯 수 `int` 하나), `anthropicMessageCacheBudget`으로 분리해 예약 수준별로 테스트한다. `cache_control` 리터럴 4곳은 `anthropicEphemeralCacheControl()` 한 곳으로 모았다.
- **`anthropic/*` 가격 오버라이드가 내장 per-model 요금에 가려지던 문제 (#924)** — per-model 요금표가 들어오기 전에는 `anthropic/*`가 유일한 Anthropic 키였고, 운영자가 이 하나로 리셀러·정액제 요금을 표현했다. per-model 항목과 family prefix 표가 추가되면서 둘 다 오버라이드보다 먼저 조회돼, `claude-`로 시작하는 모델은 오버라이드가 전혀 닿지 않고 유령 지출이 쌓여 일/주 USD 한도를 잘못 트립시켰다. 이제 오버라이드는 내장 항목보다 **항상** 먼저 해석되며(오버라이드 안에서는 exact → provider wildcard → model wildcard 순), 내장 표는 오버라이드가 없을 때의 기본값 역할만 한다.
- **Fable 5 / Mythos 5가 Sonnet 요금으로 기록되던 문제 (#924)** — 두 모델은 `claude-opus-`/`sonnet-`/`haiku-` prefix 어디에도 걸리지 않아 Sonnet 요율 wildcard로 떨어졌고, 라인업에서 가장 비싼 모델이 3.3배 저평가됐다. $10/$50(캐시 read $1.00, write $12.50) 명시 항목을 추가했다.
- **wildcard 요금 진단이 의도된 catch-all에서도 울리던 문제 (#924)** — `gemini/*`·`gemini-native/*`는 처음부터 per-model 요금을 두지 않은 provider인데 정상 트래픽마다 "no per-model usage pricing" 경고가 찍혔다. 이제 해당 provider에 per-model 항목이 실제로 존재할 때만(= wildcard 적중이 진짜 공백일 때만) 경고하고, `*/model` 키는 provider-agnostic한 per-model 요금이므로 경고 대상에서 뺐다. 진단 로그는 tracker 뮤텍스를 놓은 뒤 방출한다.

- **프롬프트 캐시가 매 턴 무효화되던 문제 (#920)** — 시스템 프롬프트 첫 줄이 초 단위 wall-clock 타임스탬프라 어떤 프로바이더의 prefix 캐시에도 걸리지 않았고, 정적 본문 전체가 매 턴 write 요금으로 재과금됐다. 시각은 이제 프롬프트 맨 뒤 `## Current Time` 블록으로 내려가 분 단위로 truncate되고, `## Prior Context` 회상도 skills/style/goal/critic 등 세션 고정 섹션 **뒤**로 재배치된다. Anthropic 요청은 system을 블록 배열로 보내 `cache_control` breakpoint를 안정 블록에만 찍으므로 동적 tail이 캐시 prefix를 깨지 않는다. 정렬 규칙은 `prompt.BuildResultFor`에 불변식으로 문서화했다.
- **메모리 prefetch가 세션 작업 디렉터리를 지우던 문제 (#920)** — 채팅 메모리 캐시가 조립된 프롬프트를 통째로 저장하는 바람에, work dir을 모르는 prefetch 고루틴의 결과가 캐시에 올라가면 그 다음 턴 프롬프트에서 `## Working Directories` 섹션이 통째로 사라졌다. 이제 캐시는 회상 payload만 보관하고 프롬프트는 항상 live 옵션으로 다시 조립한다 — 캐시 hit과 miss가 구조적으로 동일한 프롬프트를 낸다.

## [0.35.0] - 2026-08-03

### Added

- **Versioned remote-worker control plane (#903)** — Adds idempotent register/provision/sync/lease/heartbeat/execute/stream/checkpoint/collect/destroy plus lost/reclaim/rehydrate transitions, an in-process reference worker, a strict SSH stdio pilot, atomic controller persistence, and complete Work Ledger placement auditing.
- **Crash-safe remote scheduler binding (#903)** — Connects an explicitly configured in-process container or SSH worker to the durable scheduler, journals the bounded workspace before execution and the verified result before placement completion, replays committed worker results with fresh authorization after gateway loss, and deletes recovery state only after the Work Ledger Attempt commits and cleanup succeeds.
- **Remote execution security boundary (#903)** — Adds short-lived Ed25519 task tokens bound to Work/Step/Attempt/placement/worker and scope, Git-aware and directory sync manifests, default-deny container egress, hard resource and wire limits, artifact quarantine, secret redaction, and non-canonical token rejection without putting provider credentials in worker files or environments.
- **A2A 1.0 scheduler adapter (#903)** — Adds strict Agent Card discovery and HTTP+JSON message/task operations, restart-safe external task journaling, cancellation, operator-action states, bounded output sanitization, same-host/allowlist and private-network controls, and quarantines URL/file/raw artifact parts. A2A remains an explicit external-agent adapter rather than an MCP or internal-scheduler replacement.
- **Remote Execution Console (#903)** — Adds a sanitized operator view for worker health, placements, sync size, resource and egress policy, checkpoints, recovery counts, A2A activation, and recent state transitions, plus operator-friendly worker/A2A labels in the durable Tasks timeline.
- **Reviewed self-improvement lifecycle (#908)** — Replaces Skill Inbox's immediate active-skill write with versioned candidate, draft, sandbox, offline-eval, shadow, human-approval, canary, promotion, rejection, and one-action rollback states. CapabilityVersion, EvaluationRun, independent Proof, permission delta, rollout, and later Work outcome records are durable in the Work Ledger and visible in the Console.
- **Capability regression review and non-destructive migration (#908)** — Imports the existing Skill Inbox into the ledger without rewriting its JSONL source, records repeated success/failure/dead-end/user-correction signals, exports and diagnoses capability records, and flags failed post-promotion outcomes for review and rollback.
- **Durable execution-plane contracts (#910)** — Adds explicit environment provider, worker, credential broker, artifact collector, event sink, and lifecycle state contracts with machine-readable resume, cancellation, tool-policy, transcript, cost, artifact, recovery, isolation, cleanup, and egress capabilities.
- **Local and disposable worktree execution (#910)** — Routes the native Agent Runtime scheduler through the common provision/run/snapshot/collect/destroy lifecycle. The default `local` mode preserves existing behavior; opt-in `managed-worktree` protects dirty source state, runs tools and diff capture in an owned detached worktree, copies only configured redacted artifacts, and removes the worktree after completion.
- **Execution lifecycle observability (#910)** — Persists environment, worker, checkpoint, artifact, credential, recovery, cancellation, and cleanup events in the Work Ledger and renders operator-friendly labels and provider/worker/snapshot details in the Console Tasks timeline.
- **Bounded Claude Code execution pilot (#910)** — Registers exactly one opt-in external coding adapter behind the durable scheduler. It reuses the installed Claude login but runs only in an owned managed worktree with safe mode, strict MCP isolation, non-interactive scoped coding tools, isolated process environment, cancellation/process-tree teardown, and positive timeout, turn, and USD limits. Results normalize tool audit entries, turns, tokens, cost, redacted transcript, and tracked/untracked patch artifacts without editing the source checkout.
- **Strict external-harness trust boundary (#910)** — Loads only owner-readable, regular, absolute JSON configs outside the workspace; rejects unknown fields, arbitrary arguments, environment, settings, hooks, plugins, MCP servers, credentials, and unscoped tools; excludes Contract/Metadata JSON from the worker prompt; and reports retry-only recovery honestly after a crash or restart.
- **Opt-in durable scheduler and restart recovery (#904)** — Adds dependency-aware step promotion, atomic claims, leases, heartbeats, bounded retry/replan/decompose policies, reconnect-or-reclaim recovery, human review/resume, and request-independent wait/watch/cancel APIs. `subagents_orchestrate` returns a durable `work_id` when `work_ledger.scheduler.enabled` is explicitly enabled, while the legacy request-bound implementation remains the rollback path.
- **Durable work Console controls (#904)** — The Tasks timeline now follows session-owned durable work through SSE, shows scheduler decisions and operator-attention reasons, and exposes confirmed work cancellation plus reasoned step resume without reconstructing the originating chat request.
- **Versioned Agent Runtime recovery checkpoints (#907)** — Replaces prompt-only restart semantics with explicit retry, receipt-backed replay, and provider-session resume modes. Checkpoints declare capability and limitations, preserve legacy prompt snapshots as retry-only, carry durable Work correlation, and expose unsafe pending effects as a human decision in the API and Console.
- **Durable tool effect receipts (#907)** — Records local mutating-tool requests before invocation and commits bounded results afterward, persists durable-run receipts in the Work Ledger, replays committed sibling results without repeating effects, and extends Work Ledger doctor checks for receipt JSON and lifecycle invariants.
- **Independent proof lifecycle and completion gates (#909)** — Separates worker-reported, pending, independently passed/failed, and stale proof; records verifier identity/environment, command/input, artifact and subject hashes, timestamps, and rationale; downgrades legacy passes to reported evidence; and prevents worker success or self-verification from completing a proof-gated Step.
- **Deterministic verification surfaces (#909)** — Adds command, confined artifact/path, and public HTTPS verification with freshness digests, optional strictly budgeted LLM judging only when deterministic checks are unavailable, Task Contract proof policy, Work Ledger doctor validation, and Console labels that distinguish reported evidence from independently verified proof.
- **Baseline-gated automatic fan-out (#909)** — Requires an OH-001 baseline, positive expected quality delta, and decision rationale before policy-selected consensus fan-out, then records expected and observed token/cost budgets, variant outcomes, and final strategy outcome on the durable Agent Runtime Run.
- **Agent Harness Evaluation Pack (#906)** — Adds 12 deterministic fake-model/fake-tool scenarios for single and parallel agents, dependency handoff, restart recovery, approvals, false-success detection, skill reuse, duplicate effects, partial failure, and budget guards. CI now records task success, independent-verifier pass, restart recovery, duplicate effects, operator interventions, TTFT, token usage, and estimated cost through a versioned JSONL/Markdown report contract.
- **Opt-in live provider evaluation (#906)** — Adds `cmd/agentharness-eval` and Make targets for deterministic baselines plus non-gating provider runs with streamed TTFT, usage, and configurable price estimates.
- **Durable Work Ledger storage decision (#906)** — Selects pure-Go SQLite in WAL mode over a bespoke append-only file journal and documents transaction, migration, backup, lease-recovery, and effect-receipt requirements for Phase 1.
- **Durable Work Ledger v1 (#905)** — Adds versioned Work, Step, Attempt, Event, Approval, Artifact, and Proof records backed by pure-Go SQLite in WAL mode. Workspace-scoped commands enforce idempotency, dependency integrity, indexed projections, and atomic state-plus-event transitions; maintenance supports verified backup/restore, deterministic JSONL export, doctor checks, and non-destructive quarantine.
- **Non-destructive compatibility migration (#905)** — Imports Session Goal/Plan/Task/Contract/Evidence and Agent Runtime run snapshots as append-only revisions with checksums and import markers, while preserving the original files. Session task/run APIs read equivalent ledger projections with legacy fallback, and the Console Tasks panel adds a read-only lifecycle timeline.
- **Work Ledger rollback switch (#905)** — `work_ledger.enabled` and `TARS_WORK_LEDGER_ENABLED` default on but can disable bootstrap and new ledger writes after restart without deleting either the SQLite database or legacy stores.

### Changed

- **Current agent-platform comparison (#906)** — Replaces the stale OpenClaw/Hermes matrix with an official-source, 2026-08-02 status snapshot that separates stable, pre-release, and TARS proposal claims. The refreshed usage decision keeps direct parallel delegation visible while advanced planning/orchestration and consensus remain opt-in.

### Fixed

- **Agent Runtime snapshot race (#905)** — Copies an accepted run before starting its execution goroutine, so immediate persistence callbacks and API responses no longer race with status updates.

## [0.34.3] - 2026-06-23

### Fixed

- **OpenAI-compatible max token limits (#896)** — `ProviderOptions.MaxTokens` now serializes into chat completion requests as `max_tokens`, so downstream apps can cap reserved output budget for OpenAI-compatible providers such as OpenRouter.

### Security

- **Console dependency maintenance (#895, #897)** — Updates the Console toolchain dependencies, including Vite 8.0.16 and DOMPurify 3.4.11.

## [0.34.2] - 2026-06-09

### Changed

- **Runtime cleanup and README structure (#893)** — Removes the dead internal CLI runtime transport so runtime commands use the public `pkg/tarsclient` error path, consolidates macOS LaunchAgent target defaults, parses plist `ProgramArguments` through XML, and routes `tarsserver.Serve` through a direct runtime bootstrap function instead of an internal Cobra command. The README now leads with the current value proposition and moves detailed console behavior into `docs/console.md`.

### Fixed

- **Disabled extension state persistence (#893)** — `extensions_disabled.json` writes now use the shared atomic persistence helper while preserving the existing corrupt-state behavior and file mode. The atomic writer also handles Windows replacement of existing state files after the temp file has been fully written, synced, and closed.

## [0.34.1] - 2026-06-07

### Fixed

- **`claude-code-cli` now cross-compiles for Windows** — v0.34.0's process-group kill used `syscall.Kill` and `syscall.SysProcAttr{Setpgid}`, which are unix-only, so consumers cross-compiling for Windows (e.g. the linetta desktop engine, which imports `pkg/llm`) failed to build. The cancellation/process-tree teardown is now behind a build-tagged helper: POSIX process group + `kill(-pgid)` on unix, `WaitDelay`-driven pipe close on Windows. Behavior on unix is unchanged.

## [0.34.0] - 2026-06-07

### Added

- **`claude-code-cli` invocation timeout** — each call is now bounded by `CLAUDE_CODE_CLI_TIMEOUT` (default 5m; accepts a Go duration like `300s`/`5m` or a bare integer treated as seconds). Previously the subprocess had no deadline — the 30s `HTTPTimeout` only applies to HTTP-based providers — so a hung or slow `claude` process blocked until some upstream client gave up.
- **`claude-code-cli` transient-failure retry** — a failed invocation is retried once, but never on a timeout or cancellation (so an already-long wait is not doubled).

### Changed

- **`claude-code-cli` startup cost reduced ~1s/turn** — `claude` is now spawned with `DISABLE_AUTOUPDATER`, `DISABLE_TELEMETRY`, `DISABLE_ERROR_REPORTING`, and `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC` injected as defaults (measured ~1.4s → ~0.38s of per-call startup). Values already set in the environment are preserved.

### Fixed

- **`claude-code-cli` timeout could hang on descendant processes** — `claude` is now run in its own process group and the whole group is killed on cancellation (with a `WaitDelay` backstop). Previously killing only the direct child left descendant stdio MCP servers holding the stdout pipe open, so the stream read blocked well past the deadline.

## [0.33.4] - 2026-06-03

### Fixed

- **`anthropic` provider base URL/model defaulting** — `NewProvider` now defaults the `anthropic` provider's base URL and model (via `llmdefaults`) like every other provider. Previously an empty base URL produced a relative `/v1/messages` request that failed with `unsupported protocol scheme`. With this, all built-in providers default their endpoint.

## [0.33.3] - 2026-06-03

### Fixed

- **`openai` provider base URL/model defaulting** — `NewProvider` now defaults the `openai` provider's base URL and model (via `llmdefaults`) like every other provider, so constructing a client with only a provider id + API key no longer fails with `openai base url is required`.

## [0.33.2] - 2026-06-02

### Fixed

- **Model fetcher base-URL defaulting** — `ModelFetcher.FetchModels` now defaults the per-provider base URL (via `llmdefaults.ForKind`) just like `NewProvider`, so callers that pass only a provider id and API key (no custom endpoint) can list models. Previously an empty `BaseURL` failed with `invalid llm base url` for `gemini-native` and produced a malformed `/models` URL for OpenAI-compatible providers.

## [0.33.1] - 2026-06-02

### Added

- **Public model fetcher (`pkg/llm.ModelFetcher`)** — Re-exports the existing `internal/llm` model-listing surface (`ModelFetcher` interface and `NewModelFetcher` constructor) from `pkg/llm` so embedding agent apps can list a provider's live models (OpenAI-compatible, Anthropic, Gemini-native, OpenAI Codex) without importing `internal/*`. Additive only; `internal/llm` is unchanged.

## [0.33.0] - 2026-05-30

### Added

- **Public chat-session package (`pkg/session`)** — Adds an additive public Go entrypoint `pkg/session` that thin-aliases `internal/session` so external agent apps can reuse TARS' file-backed chat-session and transcript persistence without importing `internal/*`. Exposes `Store`/`Session`/`Message`/`HistorySnapshot`, the `NewStore` constructor, the transcript helpers (`AppendMessage`, `ReadMessages`, `RewriteMessages`, `LoadHistory`, `LoadHistorySnapshot`, `EstimateMessageTokenCost`), and the `ErrSessionNotFound`/`ErrCwdNotEligible`/`ErrSessionKindUnsupported` sentinels. The on-disk format (`sessions/sessions.json` index plus one `sessions/{id}.jsonl` transcript per session) is unchanged and `internal/session` is untouched.

## [0.32.72] - 2026-05-21

### Added

- **Public agent-building packages (#884, #885, #886)** — Adds additive public Go package entrypoints under `pkg/llm`, `pkg/tools`, `pkg/agentloop`, `pkg/memory`, `pkg/skill`, and `pkg/mcp` so lightweight agent apps can reuse TARS-tested LLM provider contracts, tool registries, the iterative tool-calling loop, durable memory helpers, `SKILL.md` loading, and MCP tool adaptation without importing `internal/*` directly. The first dogfood example lives in `examples/min-agent`, and `docs/public-agent-packages.md` documents the supported package boundaries plus the server/runtime surfaces that intentionally remain internal.

## [0.32.71] - 2026-05-19

### Added

- **Console companion feedback (#882)** — Adds a default-on floating Console companion that can be toggled with `companion.enabled`, localized through the EN/KO Console locale, and poked for immediate route-aware `Poke`, `Suggest`, and `Feedback` reactions. The companion can hand a bounded context prompt into `/console/chat`, reacts to runtime notifications, and includes visible pressed/action feedback so manual stimuli are not hidden behind existing event bubbles.
- **Embodiment percept companion signals (#882)** — Successful `/v1/embodiment/percept/{provider}` intake now publishes ephemeral live companion feedback events so camera and microphone providers can make the Console pet react to seen/heard body signals without turning those signals into desktop notifications.

### Fixed

- **Companion config toggle semantics (#882)** — Tracks explicit `companion.enabled` boolean values so YAML/env `false` reliably disables the default-on companion. Quick Start treats the companion as optional, so intentionally disabling it does not make onboarding incomplete.

## [0.32.70] - 2026-05-17

### Fixed

- **Console Settings: Embodied provider guidance (#880)** — The Embodied Bot providers editor now offers one-click `Mac Host`, `StackChan`, and `Custom` presets instead of making users guess provider names, MCP endpoints, and capability lists. The capability picker has been replaced with grouped perception/actuation chips with tooltips, and every provider field now exposes a short hint. The recommended defaults now match the `tars-stackchan` companion examples: physical StackChan uses MCP endpoint `tars-stackchan` with full body capabilities, while the Mac host companion uses `tars-stackchan-host` with hearing/speech, observation triggers, and owner gating disabled by default.

## [0.32.69] - 2026-05-17

### Fixed

- **Console Settings: Embodied Bot quick-start controls (#878)** — The backend config schema already exposed `embodiment.enabled` and `embodiment.providers`, but the default Console Settings "Quick Start" view did not show them. Quick Start now includes `Embodied Bot` and `Embodied Bot providers` cards with the same restart/env-override metadata as other core runtime settings. Provider descriptors now open a structured editor for name, transport, endpoint, session, trigger limits, owner gating, and capabilities instead of dropping users into raw JSON.

## [0.32.68] - 2026-05-17

### Added

- **Embodiment core scaffold (Phase 1)** — Adds the dormant `internal/embodiment` subsystem without changing chat/runtime behavior when no body provider is configured. The new provider-neutral contract defines body `Capability` values (`vision`, `hearing`, `speech`, `expression`, `motion`, `led`), `Percept`, `ProviderDescriptor`, and future `BodyAction` types, plus a thread-safe registry with duplicate-name rejection, enabled-provider filtering, and defensive capability copies. Runtime wiring starts no background work when `embodiment.enabled: false` or zero enabled providers are configured, and it registers no LLM tools. Config now accepts `embodiment.enabled` and `embodiment.providers` from YAML or `TARS_EMBODIMENT_ENABLED` / `TARS_EMBODIMENT_PROVIDERS_JSON`, and `tars doctor` reports `[ok] embodiment: disabled` by default or `enabled (providers: ...)` when configured. `config/default.yaml`, `config/tars.config.example.yaml`, and README document the disabled default plus stackchan/host provider examples.
- **Embodiment perception → cognition (Phase 2 / #875)** — Adds typed Percept ingress through both the existing `/v1/channels/webhook/inbound/{provider}` path and the dedicated `/v1/embodiment/percept/{provider}` endpoint. Known enabled body providers still persist inbound Percepts as channel messages, then normalize them into self-sensory `Percept` values with owner, modality, salience, trigger, media reference, session, and raw payload metadata. A salience/owner gate maps owner audio to `directive`, leaves stranger/unknown/ambient inputs as `observation` by default, and applies debounce plus per-hour rate limiting. Directive Percepts trigger one agent runtime turn in the bound/default session with an embodied system prompt append; concurrent provider/session triggers are suppressed while a run is in flight. Non-embodiment webhooks keep their previous inbox-only behavior, and Phase 2 still does not add actuation routing or hardware/provider code.
- **Embodiment actuation egress (Phase 3)** — Closes the mock perception→cognition→actuation loop without adding any built-in LLM tools. Embodied cognition responses may append a fenced `tars-body-action` JSON block, which is parsed into normalized `BodyAction` values (`speak`, `express`, `move`, `led`) and validated before routing. The action router maps actions to provider capabilities (`speech`, `expression`, `motion`, `led`) and gracefully drops unsupported or disabled-provider actions with info logging instead of failing the cognition loop. MCP-backed providers receive supported actions through their existing MCP server tools, with one retry on dispatch failure; speech-only mock coverage proves `speak` is delivered while `express` is dropped.

## [0.32.67] - 2026-05-15

### Added

- **session-scoped Claude Code permission deny 규칙 → `--settings` 마운트 (Epic #857 follow-up #2 / #869 구체화·구현)** — #869는 "구체 use case 부재"로 보류돼 있었으나, claude-code-cli가 Claude Code 내장 툴(Read/Edit/Bash/WebFetch)을 **자기 프로세스 안에서 self-execute**한다(#865에서 확인)는 사실에서 명확한 갭을 도출: 이 내부 툴은 TARS 레지스트리·`tool_config` 게이팅을 거치지 않으므로, 세션이 Claude Code의 내장 Bash로 파괴적 명령 실행을 막을 수단은 coarse `--permission-mode`(plan/bypassPermissions = all-or-nothing)뿐이었다. 이를 메우는 구체 시나리오 — `.tars/settings.json`에 `"claude_code_cli_permission_deny": ["Bash(rm:*)", "Bash(git push:*)", "WebFetch"]` 한 줄로 그 세션 한정 세분화된 deny 규칙 적용 — 을 end-to-end 구현. 위협 모델은 **denylist 런타임 필터가 아니라 schema-level allowlist**로 보장: 신규 `internal/llm.writeClaudeCodeSettingsFile(deny []string)`는 deny 슬라이스만 받아 정확히 `{"permissions":{"deny":[...]}}` 두-키 shape만 marshal — `env`/`hooks`/`apiKeyHelper`/`model` 등을 emit할 코드 경로 자체가 없어 adversarial 세션-override 입력도 권한을 *좁히기만* 할 수 있고 credential exfiltration·임의 바이너리 등록이 구조적으로 불가능. 임시 파일은 `--mcp-config`/`--plugin-dir`와 동일 패턴으로 `Chat`에서 `--settings <path>` 인자에 끼우고 `defer cleanup()`(=`os.Remove`)으로 호출 종료 시 제거 — deny 슬라이스가 비거나 전부 공백이면 플래그 자체 생략. 입력은 trim·blank drop·dedup(first-seen order). `ChatOptions.ClaudeCodePermissionDeny` + `agent.RunOptions.ClaudeCodePermissionDeny`(매 iteration forward, 다른 provider는 silently ignore). 세션-scope: `internal/sessionoverride`의 `Override`/`EffectiveConfig`에 `ClaudeCodeCLIPermissionDeny []string` + `AllowedTopLevelFields`/`AllPaths()`/loader case 등록, `merge.go`의 `applyLayer`는 `unionDedup`으로 shared+local 레이어를 union(**tightening-only**: 깊은 레이어가 규칙을 추가할 수는 있어도 상속된 규칙을 제거할 수 없어 shared 베이스라인을 local이 몰래 완화 불가). 신규 헬퍼 `internal/tarsserver/effective_session.go`의 `effectiveClaudeCodePermissionDeny(svc, sess)`는 머지된 deny 리스트를 resolve(전역 config fallback 의도적으로 없음 — deny는 per-session 가드레일), `handler_chat_execution.go`의 `executeChatLoop`가 resume용으로 이미 로드하는 동일 `priorSess`에서 추가 IO 없이 읽어 `RunOptions`로 전달. CLAUDE.md sessionoverride 허용 필드 목록에 `claude_code_cli_permission_mode`(#868에서 누락됐던 것)와 `claude_code_cli_permission_deny`를 함께 보강. 7개 회귀 케이스 추가 — provider: `TestWriteClaudeCodeSettingsFile`(empty→무파일 / trim·dedup·order 보존 / **adversarial**: `env`·`hooks`·`apiKeyHelper`·JSON-injection 문자열이 deny 배열 안 opaque string으로만 들어가고 top-level 키로 절대 누출 안 됨을 정확한 키 카운트로 잠금), `TestClaudeCodeCLIClientChat_SettingsPassedWhenDenyProvided`(셸 stub이 `--settings` 경로 파일을 cat·검증 + Chat 후 temp 제거 확인), `_SettingsSkippedWhenEmpty`; sessionoverride: loader round-trip, merge union-across-layers; tarsserver: override resolve + nil-service→nil. 남은 Epic #857 follow-up은 #871(콘솔 Agent SDK 크레딧 잔액 pill, Anthropic 잔액 API 미공개로 blocked)뿐.

## [0.32.66] - 2026-05-15

### Added

- **claude-code-cli가 TARS 세션 skill 카탈로그를 `--plugin-dir`로 자동 노출 (Epic #857 follow-up #3)** — 로컬 `claude` 2.1.142로 discovery 동작을 실제 검증(#870 코멘트 기록): `--add-dir`는 file-read 권한만 줄 뿐 skill source가 아니며, 워크스페이스 오염 없는 공식 메커니즘은 **`--plugin-dir <path>`**(세션 한정, 반복 가능). 임시 디렉터리에 `.claude-plugin/plugin.json` + `skills/<name>/SKILL.md` 구조를 만들면 stream-json `system.init`의 `skills`/`slash_commands`에 `tars-skills:<name>`으로 등록되고 description frontmatter도 그대로 읽힘을 확인. 이를 구현으로 옮긴다. 신규: `internal/llm.ClaudeCodeSkill{Name,Description,Content}` 타입 + `ChatOptions.ClaudeCodeSkills` 필드. `internal/llm/claude_code_cli.go`에 `claudeCodeSkillDirName`(소문자화·`[a-z0-9-]`만 허용·대시 collapse·trim, 결과가 비면 skip) + `writeClaudeCodeSkillsPluginDir`(임시 plugin 디렉터리 materialize, name 고정 `tars-skills`, sanitize 후 중복 디렉터리는 first-writer-wins, frontmatter description은 개행을 공백으로 접어 단일 라인 보장, 본문 끝 개행 정규화) 헬퍼 추가. `Chat`은 `--mcp-config`와 동일 패턴으로 `--plugin-dir <tmp>` 인자를 끼우고 `defer cleanup()`(=`os.RemoveAll`)으로 호출 종료 시 디렉터리 제거 — skill 슬라이스가 비거나 전부 unusable이면 플래그 자체를 생략. `agent.RunOptions.ClaudeCodeSkills` + `Loop.Run`이 매 iteration `ChatOptions`로 forward(다른 provider는 silently ignore). 새 파일 `internal/tarsserver/claude_code_cli_skills.go`의 `toClaudeCodeSkills`가 세션-effective `extSnapshot.Skills`(chat 프롬프트와 동일한 snapshot 파이프라인 — `filterExtensionsSnapshotForSession` + `augmentSnapshotWithCwdSkills`로 이미 session tool_config 필터됨)를 변환하며 빈 Name 또는 빈 Content를 drop. `chatRunState.claudeCodeSkills` 필드 + `handler_chat_context.go`에서 채우고 `handler_chat_execution.go`의 `executeChatLoop`가 `RunOptions`로 넘긴다. 결과: claude-code-cli 세션 채팅에서 TARS 스킬을 워크스페이스 오염·잔여 임시파일 없이 호출 가능, 세션별 skill allowlist도 그대로 적용. 9개 회귀 케이스 추가 — provider: `TestClaudeCodeSkillDirName`(7 sanitize 케이스 포함 비ASCII/구분자-only→빈 문자열), `TestWriteClaudeCodeSkillsPluginDir_StructureAndCleanup`(manifest JSON 유효성, frontmatter+body 보존, description 개행 collapse, 빈/비ASCII/중복 skip → 정확히 2개, cleanup 후 디렉터리 부재), `TestWriteClaudeCodeSkillsPluginDir_EmptyReturnsNoFlag`, `TestClaudeCodeCLIClientChat_SkillsPluginDirPassed`(셸 stub이 `--plugin-dir` 경로의 SKILL.md를 cat·검증 + Chat 후 디렉터리 제거 확인); 변환: `TestToClaudeCodeSkills_FiltersAndMaps`/`_NilWhenEmptyOrAllFiltered`. 남은 follow-up: #869(`--settings`, 구체 use case 부재로 보류) / #871(콘솔 크레딧, Anthropic API 대기).

## [0.32.65] - 2026-05-15

### Added

- **session-scoped `claude_code_cli_permission_mode` override (Epic #857 follow-up #4)** — `.tars/settings.json` / `.tars/settings.local.json`이 새 top-level 필드 `claude_code_cli_permission_mode`를 허용한다. 값은 글로벌 설정과 동일한 enum(`auto`/`acceptEdits`/`plan`/`bypassPermissions`)이며, 빈 값/오타는 claude-code-cli provider가 이미 `"auto"`로 안전 degradation. 변경된 4개 파일: (1) `internal/sessionoverride/schema.go`의 `Override` 구조체에 `ClaudeCodeCLIPermissionMode *string`을 추가하고 `AllowedTopLevelFields`/`AllPaths()`/`EffectiveConfig`에 모두 등록해 layer source 추적(`shared`/`local` 배지)이 다른 필드와 동일하게 동작한다. (2) `internal/sessionoverride/loader.go`의 `assignTopLevel`에 새 case가 추가돼 JSON 디코드 + presence 마킹 처리. (3) `internal/sessionoverride/merge.go`의 `applyLayer`에 last-write-wins 적용(shared < local). (4) 신규 헬퍼 `internal/tarsserver/effective_session.go`의 `effectiveClaudeCodePermissionMode(svc, sess, fallback)`이 세션을 resolve해 override가 비어 있지 않으면 그 값을, 아니면 caller가 넘긴 fallback(전역 config)을 반환한다. `internal/tarsserver/handler_chat_execution.go`의 `executeChatLoop`는 이미 `state.store.Get`으로 세션을 한 번 로드해 `UpstreamSessionID`(resume 용)를 읽고 있는데, 그 동일 위치에서 같은 `priorSess`를 이 헬퍼에 넘겨 한 번에 permission mode를 결정 — 추가 IO 없음. `agent.RunOptions.ClaudeCodePermissionMode`로 최종 값 전달, 다른 provider는 silently ignore. 결과: 사용자는 글로벌 `tars.config.yaml`에 `permission_mode: auto`를 두고도 특정 프로젝트의 `.tars/settings.json`에 `"claude_code_cli_permission_mode": "plan"`만 한 줄 추가하면 그 프로젝트 안에서만 plan-only(편집·실행 금지) 모드가 적용된다. 9개 회귀 케이스 추가: loader 1(round-trip + presence), merge 3(local-beats-shared / only-shared / no-override-leaves-blank), handler 4(override-wins / fallback / nil-service / whitespace-only-falls-back). 후속 작업으로 남은 Epic #857 follow-up은 #2(`--settings` 마운트)와 #3(`.claude/skills/` 미러)인데, 둘 다 Claude Code의 실제 discovery 동작 검증이 필요한 실험 단계 — 별도 GitHub 이슈로 분리해 설계 검증 후 진입 예정. #5(콘솔 Agent SDK 크레딧 잔액)는 Anthropic이 잔액 API를 공개할 때 즉시 가능.

## [0.32.64] - 2026-05-14

### Added

- **chat 콘솔이 claude-code-cli의 provider-executed tool을 실시간 surface (Epic #857 follow-up #1 마무리)** — #865로 `agent.EventProviderTool`을 noise 없이 발화하도록 분리했고, 본 PR은 그 신호를 `internal/tarsserver/handler_chat.go`의 `setupAgentLoop` 안 `logHook` switch에 새 case로 연결해 두 가지 결과를 만든다. (1) 채팅 SSE 스트림으로 `sendStatus("provider_tool", "upstream tool executed", evt.ToolName, evt.ToolCallID, statusPreviewForTool(...), "")`를 보내 콘솔이 매 stream-json `tool_use`마다 "Claude Code ran Bash(ls)" / "Claude Code ran Read(/etc/passwd)" 같은 inline 표시를 그릴 수 있게 한다 — 같은 헬퍼 `statusPreviewForTool`을 통해 길이 180으로 잘려서 보내므로 거대한 인자(예: 큰 grep 패턴)도 콘솔 레이아웃을 깨지 않는다. (2) 세션 transcript용 `ToolCallRecord`도 한 줄 append되며 `ToolResult: "(executed by upstream provider)"` placeholder가 들어가 후일 session 재현/감사 시 TARS-side 실행과 명확히 구분된다 — `ToolIsError: false`로 고정해 우발적 에러 카운트 부풀림 방지. EventBeforeTool/EventAfterTool 경로와 달리 `recordToolUsageSignal`(TARS 호출 카운트)나 `afterTool` 훅(예: tasks 패널 refresh)은 의도적으로 호출하지 않는다 — provider가 실행한 일에 TARS-side 카운터를 더하면 router/usage 통계가 더블 카운팅된다. 새 회귀 테스트 `TestSetupAgentLoop_ForwardsProviderToolEventToStreamAndTranscript`(별도 파일 `handler_chat_provider_tool_test.go`)는 미니 `providerToolStubClient`로 `ProviderExecutedTools: [Bash(ls)]`만 들고 한 번 응답하는 시나리오를 `setupAgentLoop` 실제 결과로 돌려 (i) `provider_tool` 스트림 이벤트가 정확한 ToolName/ToolCallID/ArgsPreview로 발화되는지, (ii) `*toolCalls`에 placeholder `(executed by upstream provider)` 레코드가 추가되는지, (iii) 같은 호출에 대해 `before_tool_call` / `after_tool_call`이 같이 발화하지 않는지 세 가지 invariant를 동시에 잠근다. 다른 provider(anthropic, openai 등)의 동작은 `ProviderExecutedTools`가 항상 비어 있어 영향 없음.

## [0.32.63] - 2026-05-14

### Fixed

- **claude-code-cli `tool_use` blocks no longer trigger double-execution via agent.Loop** — Phase 1 (#858)이 `parseClaudeCodeCLIStream`이 stream-json의 `tool_use` 블록을 `ChatResponse.Message.ToolCalls`에 직접 채워 넣도록 했는데, `internal/agent/loop.go`의 본문 루프는 `Message.ToolCalls`가 비어 있지 않으면 그 호출들을 *자기* tool registry로 dispatch하려 시도한다. Claude Code의 빌트인 도구 이름(`Read`/`Edit`/`Bash`/`Glob`)은 TARS registry에 등록된 적이 없어 매 턴 "blocked tool"로 떨어지거나, 운 나쁘게 이름이 겹치는 경우엔 동일 작업이 두 번 실행되는 잠재 회귀. `internal/llm.ChatResponse`에 새 필드 `ProviderExecutedTools []ToolCall`을 추가해 "provider가 이미 자체 실행한 도구의 감사 추적"이라는 의미를 `Message.ToolCalls`("모델이 TARS에게 실행을 요청한 도구")와 분리한다. claude-code-cli provider는 `Message.ToolCalls`를 `nil`로 유지하고 모든 tool_use 블록을 `ProviderExecutedTools`로 라우팅 — 다른 provider(anthropic, openai 등)는 영향 없음(`ProviderExecutedTools`는 항상 빈 값). 기존 Phase 1 회귀 테스트 `TestClaudeCodeCLIClientChat_ParsesToolUse`도 새 필드를 어서트하도록 갱신해 잘못된 contract가 다시 자라나지 않도록 잠갔다.

### Added

- **agent.Loop이 provider-executed tools를 audit 이벤트로 surface (Epic #857 follow-up #1)** — 새 이벤트 타입 `agent.EventProviderTool`이 `internal/agent/loop.go`의 const 블록에 추가됐고, `Loop.Run`이 매 iteration의 `Chat()` 호출 직후 `resp.ProviderExecutedTools` 슬라이스를 순회하며 항목당 한 번씩 `Event{Type: EventProviderTool, Iteration, ToolName, ToolCallID, ToolArgs}`을 emit한다. 이 이벤트는 `EventBeforeTool`/`EventAfterTool`처럼 실행을 trigger하지 않으며 — 이미 Claude Code 측에서 실행됐기 때문에 — 순수 read-only 신호로 콘솔 chat stream(`stream.status`)이나 ops audit 로그가 "Claude Code가 이번 턴에 Read `/etc/passwd` + Bash `ls`를 실행했음" 같은 투명성을 사용자에게 제공할 수 있다. 회귀 테스트 두 가지가 추가됐다. `TestLoop_Run_ProviderExecutedToolsDoNotTriggerLocalExecution`은 `Message.ToolCalls: nil` + `ProviderExecutedTools: [Read, Bash]` 상태의 응답을 빈 `allowedTools`로 Loop에 흘려보내 차단 에러 없이 정상 종료하고 한 번만 호출되는지를 확인한다. `TestLoop_Run_EmitsProviderToolEvent`는 동일 응답에 hook을 달아 `EventProviderTool` 이벤트가 정확히 하나 발화되고 ToolName/ToolCallID/ToolArgs 페이로드가 보존되는지 검증한다. 후속 PR에서 `handler_chat_execution.go`의 `setupAgentLoop`이 이 이벤트를 받아 chat stream으로 흘려 사용자가 콘솔에서 Claude Code의 도구 호출을 실시간 관측 가능하도록 만들 예정 — 이번 PR은 LLM/Loop 레이어의 contract 분리와 audit signal emission에 한정.

## [0.32.62] - 2026-05-14

### Added

- **`tars doctor`: claude-code-cli 인증 모드 표시 + 2026-06-15 cutover 안내 (Epic #857 Phase 5)** — `cmd/tars/doctor_main.go`의 `checkDoctorLLMRuntime`이 claude-code-cli 바이너리 존재 확인에 더해 인증 모드(`subscription` vs `api_key`)를 추론해 함께 표시하고, 구독 모드일 때만 2026-06-15 Anthropic 정책 변경(`claude -p` / Agent SDK 사용량이 별도 월 크레딧으로 이전)을 안내한다. 새 헬퍼 `detectClaudeCodeAuthMode`가 `ANTHROPIC_API_KEY`와 `CLAUDE_API_KEY` 두 환경 변수를 차례로 검사해 어느 하나라도 trimSpace 후 비어 있지 않으면 `"api_key"` + ` (env:<varname>)` detail을 반환하고, 둘 다 없으면 `"subscription"`을 반환한다. 의도적으로 `claude config get` 같은 외부 CLI 호출은 하지 않는다(doctor가 자식 프로세스에서 막히거나 binary가 stdin을 요구할 위험). cutover 안내는 새 상수 `claudeCodeAgentSDKCutoverDate = 2026-06-15 UTC`와 비교해 그 이전에만 출력 — 날짜를 지나면 자동으로 사라져 로그를 어지럽히지 않는다. 안내 본문에는 Pro $20 / Max5x $100 / Max20x $200 크레딧 정보와 [공식 헬프 페이지](https://support.claude.com/en/articles/15036540-use-the-claude-agent-sdk-with-your-claude-plan) 링크를 포함. 기존 doctor 출력 포맷(`claude-code-cli=<path>`)에 ` auth=<mode><detail>`이 덧붙어 한 줄에서 인증 모드를 즉시 확인 가능. `cmd/tars/doctor_main_test.go`의 `clearDoctorEnv`에 `CLAUDE_API_KEY`를 추가해 기존 테스트 환경 격리를 강화하고, 새 `TestDetectClaudeCodeAuthMode`로 네 시나리오(둘 다 unset, ANTHROPIC만, CLAUDE_API_KEY만, 공백만 있는 키 — 후자는 subscription으로 떨어져야 함)를 잠갔다.

- **`tars.config.example.yaml`에 `llm.claude_code_cli.permission_mode` 추가 (Epic #857 Phase 5)** — Phase 4에서 노출한 새 설정 키를 reference config에 문서와 함께 추가한다. 허용되는 값(`auto`, `acceptEdits`, `plan`, `bypassPermissions`)과 빈 값/오타에 대한 graceful degrade 동작을 inline 주석으로 명시.

- **`CLAUDE.md`의 "LLM Provider Pool" 섹션 하단에 claude-code-cli 운영 노트 (Epic #857 완료) 추가** — 5단계의 결과물(`--resume` 멀티턴 / MCP 자동 주입 / `permission_mode` 노출 / doctor cutover 안내)을 향후 작업자가 한눈에 파악할 수 있도록 짧은 불릿으로 요약하고, 다중 사용자 시나리오와 외부 OAuth 노출 금지에 대한 비목표를 다시 한 번 명시한다.

이 PR로 Epic #857의 다섯 페이즈(tool_use 파싱 + session_id, `--resume` 멀티턴, MCP 마운트, permission_mode 설정, doctor + cutover + 문서)가 모두 완료된다. 후속 작업으로 남은 항목: `.claude/skills/` 미러, `--settings` 파일 주입, stream-json `tool_use` 이벤트 기반 동적 approval 게이팅, 콘솔 UI에 Agent SDK 크레딧 잔액 표시 — 모두 별도 이슈로 분기 권장.

## [0.32.61] - 2026-05-14

### Added

- **claude-code-cli `--permission-mode` 설정 노출 (Epic #857 Phase 4)** — 기존에 `internal/llm/claude_code_cli.go`의 `Chat`이 하드코딩하던 `--permission-mode auto`를 사용자 설정에 따라 변경 가능하게 만든다. 네 레이어 변경. (1) `internal/llm/provider.go`의 `ChatOptions`에 새 필드 `ClaudeCodePermissionMode string`를 추가하고, claude-code-cli provider만 그 값을 읽도록 문서화(다른 provider는 silently ignore). (2) `internal/llm/claude_code_cli.go`에 새 헬퍼 `resolveClaudeCodePermissionMode(raw)`가 Claude Code의 공식 enum 값 `acceptEdits`/`plan`/`bypassPermissions`/`auto` 4가지만 통과시키고 그 외(빈 문자열 포함)는 `"auto"`로 graceful degrade한다 — 미래 Claude Code 릴리스가 새 값을 추가하거나 기존 값을 제거해도 provider 호출이 통째로 실패하지 않도록. 케이스 sensitive (`"PLAN"`은 unknown → auto)로 두어 오타/잘못된 환경 변수가 의도와 다른 모드로 잘못 활성화되는 것을 막는다. (3) `internal/config/types.go`의 `LLMConfig`에 새 필드 `ClaudeCodeCLIPermissionMode string`을 추가하고 `internal/config/config_input_fields.go`에 새 input field 등록 — YAML 경로 `llm.claude_code_cli.permission_mode`, env override `CLAUDE_CODE_CLI_PERMISSION_MODE` / `TARS_CLAUDE_CODE_CLI_PERMISSION_MODE`, transform은 `strings.TrimSpace`만 적용해 enum 검증은 provider 레이어로 위임. (4) `internal/tarsserver/handler_chat.go`의 `chatToolingOptions`에 `ClaudeCodeCLIPermissionMode string` 필드를 추가하고, `internal/tarsserver/main_serve_api.go`의 `chatTooling` 설정에서 `cfg.ClaudeCodeCLIPermissionMode`를 trimSpace해 채운다. `internal/agent/loop.go`의 `RunOptions`에 동일 이름 필드를 추가하고 매 iteration `Loop.Run`이 `ChatOptions`로 forward하며, `internal/tarsserver/handler_chat_execution.go`의 `executeChatLoop`가 `deps.tooling.ClaudeCodeCLIPermissionMode`를 `RunOptions`로 넘긴다. 결과적으로 사용자가 `workspace/config/tars.config.yaml`에 `llm.claude_code_cli.permission_mode: plan`을 설정하면 모든 claude-code-cli 호출이 plan-only 모드(편집·실행 금지, 분석만)로 동작한다 — TARS 측 approval/ops 워크플로와 자연스럽게 연동되는 단계 0. 회귀 테스트 두 개를 추가했다: `TestResolveClaudeCodePermissionMode`는 8가지 입력(빈 문자열 → auto, 4가지 valid enum → 통과, 공백 trim, `"unknown"` → auto, 대소문자 다른 `"PLAN"` → auto)을 검증하고, `TestClaudeCodeCLIClientChat_PermissionModePropagatesAndFallsBack`는 다섯 subtests(empty/acceptEdits/plan/bypass/unknown)로 셸 스크립트 stub이 capture한 argv에서 `--permission-mode` 값이 의도대로 변하는지(혹은 fallback되는지)를 확인한다. Epic Phase 4의 후속 작업(stream-json `tool_use` 이벤트를 PreToolUse 훅 지점처럼 활용해 TARS approval/ops가 위험 도구를 turn 단위로 차단하는 동적 게이팅)은 별 PR로 분리되며, 권한 모드를 dynamic하게 결정하려면 먼저 그 게이팅 메커니즘이 필요하므로 본 PR의 정적(static) 설정과 별개로 다룬다. session-scoped permission mode override(`mcp_servers_extra`처럼 `.tars/settings.json`에 per-session 모드를 두는 것)도 follow-up이다.

## [0.32.60] - 2026-05-14

### Added

- **세션 단위 claude-code-cli `--mcp-config` 자동 연결 (Epic #857 Phase 3b)** — Phase 3a의 provider capability(`ChatOptions.ClaudeCodeMCPServers`)를 사용자 채팅 루프에 연결한다. 세 레이어 변경. (1) `internal/agent/loop.go`의 `RunOptions`에 `ClaudeCodeMCPServers []llm.ClaudeCodeMCPServer` 필드를 추가하고 `Loop.Run`이 매 iteration의 `ChatOptions`로 그대로 forward — 다른 provider는 silently ignore. (2) 새 파일 `internal/tarsserver/claude_code_cli_mcp.go`의 `toClaudeCodeMCPServers` 헬퍼가 `[]config.MCPServer` → `[]llm.ClaudeCodeMCPServer` 변환을 수행하며, TARS canonical transport 이름(`stdio` / `streamable_http` / `sse` / `websocket`)을 Claude Code의 `--mcp-config` 스키마의 `type` 값으로 매핑한다: `stdio`는 빈 문자열(provider의 `writeClaudeCodeMCPConfigFile`이 기본값으로 stdio 사용), `streamable_http`→`"http"`, `sse`→`"sse"`, `websocket`은 Claude Code 측 스키마에 해당 형태가 없어 **silently drop**(빈 서버를 emit하면 claude가 로드 실패하므로). 그 외 `config.NormalizeMCPServer` 후 `config.MCPServerEnabled` 검사를 통과하지 못한 항목(빈 Name, stdio without Command, remote without URL)도 drop된다. `Args` 슬라이스와 `Env`/`Headers` 맵은 모두 defensive copy로 보장해 호출자가 원본을 mutate해도 컨버터 결과는 안전하다. (3) `internal/tarsserver/handler_chat_context.go`의 `chatRunState`에 `claudeCodeMCPServers []llm.ClaudeCodeMCPServer` 필드를 추가하고, `prepareChatContext...`가 이미 `filterExtensionsSnapshotForSession`으로 만든 session-effective `extSnapshot.MCPServers`(global extensions ∪ session-scoped `mcp_servers_extra`, session `tools_custom`/`mcp_custom` allowlist 적용 결과)를 `toClaudeCodeMCPServers`에 통과시켜 state에 저장한다. `internal/tarsserver/handler_chat_execution.go`의 `executeChatLoop`가 그 값을 `agent.RunOptions.ClaudeCodeMCPServers`로 넘긴다. 결과적으로 현재 세션의 effective MCP 서버 전체 셋이 매 claude-code-cli 호출마다 임시 `--mcp-config` 파일로 마운트되어 Claude Code가 동일한 도구 풀(파일시스템, 브라우저, 데이터베이스 등)에 직접 접근 가능하다. 다른 provider 사용 시에는 capability를 silently ignore하므로 회귀 없음. `internal/tarsserver/claude_code_cli_mcp_test.go`에 네 회귀 케이스 추가: `TestToClaudeCodeMCPServers_StdioAndRemote`는 stdio + streamable_http + sse + websocket 네 종류 입력에 대한 매핑 결과를 검증(websocket drop 포함), `TestToClaudeCodeMCPServers_FiltersEmptyAndDisabled`는 빈 Name, 공백 Name, command/url 없는 broken 엔트리, 정상 엔트리 한 개를 섞은 입력에서 정상 1개만 남는지 확인, `TestToClaudeCodeMCPServers_NilOnEmptyInput`는 nil/빈 슬라이스/모두 필터된 슬라이스 세 가지 모두에서 nil이 반환되는 invariant를 잠그고, `TestToClaudeCodeMCPServers_DefensiveCopies`는 원본 `Args[0]`와 `Env["K"]`를 mutate한 뒤 컨버터 결과가 변하지 않는지를 확인한다. Phase 3의 남은 항목(`.claude/skills/` 미러, `--settings` 마운트)은 별 PR로 분리되며, 권한 모델 매핑이 핵심인 Phase 4(`permission_mode`)와 후속 운영 표면 Phase 5(`tars doctor` 인증 모드 식별 + 6/15 cutover 안내)가 우선 진행된다.

## [0.32.59] - 2026-05-14

### Added

- **claude-code-cli provider: `--mcp-config` 주입 capability (Epic #857 Phase 3a)** — `internal/llm.ChatOptions`에 새 슬라이스 필드 `ClaudeCodeMCPServers []ClaudeCodeMCPServer`를 추가하고, 새 타입 `ClaudeCodeMCPServer{Name, Transport, Command, Args, Env, URL, Headers}`로 stdio/http/sse MCP 서버를 표현한다. 호출 시 `internal/llm/claude_code_cli.go`의 `Chat`이 이 슬라이스를 받으면 새 헬퍼 `writeClaudeCodeMCPConfigFile`로 Claude Code가 이해하는 포맷 `{"mcpServers": {<name>: {type, command|url, args|headers, env|...}}}`을 임시 파일(`os.CreateTemp("", "tars-claude-mcp-*.json")`)에 직렬화하고, `--mcp-config <path>`를 argv에 끼운 뒤 호출이 끝나면 `defer cleanup()`으로 즉시 삭제한다. transport 분기는 lower-case된 값으로 판단: `"http"` 또는 `"sse"`면 type/url/headers 셋업, 그 외(빈 값 포함)는 stdio로 떨어져 command/args/env를 채운다. 빈 `Name` 엔트리는 silently skip — invalid한 `{"mcpServers": {"": ...}}` JSON이 만들어지는 걸 방지한다. 모든 엔트리가 skip되거나 슬라이스가 nil이면 `--mcp-config` 플래그 자체를 생략해 claude에 빈 config 파일을 넘기지 않는다. 이 변경은 capability surface 추가일 뿐 다른 provider는 슬라이스를 silently ignore하며 기본 호출(nil 슬라이스)은 종전과 100% 동일하게 동작한다. `internal/llm/claude_code_cli_test.go`에 두 회귀 케이스를 추가했다: `TestClaudeCodeCLIClientChat_MCPConfigPathPassedWhenServersProvided`는 stdio(`fs`, command="/usr/bin/mcp-fs") + http(`remote`, url="https://mcp.example.com/sse") 서버를 함께 넘기고, 셸 스크립트 stub이 `--mcp-config` 값으로 가리키는 임시 파일 내용을 별도 캡처 경로로 cat한 뒤 테스트가 그 JSON을 unmarshal해 두 엔트리의 type/command/url을 검증한다. 또한 임시 파일이 Chat 리턴 후 cleanup 되어 `os.Stat`이 `IsNotExist`를 반환하는지 확인해 누수가 없음을 잠근다. `TestClaudeCodeCLIClientChat_MCPConfigSkippedWhenEmpty`는 nil 슬라이스와 모두 빈 이름인 슬라이스 두 케이스 모두에서 `--mcp-config`가 argv에 들어가지 않음을 확인한다. 핸들러 통합(`handler_chat_execution`에서 `cfg.MCPServers` + session-scoped `mcp_servers_extra`를 이 슬라이스로 변환해 `agent.RunOptions`를 통해 `ChatOptions`까지 흘리는 작업) + skills/commands 미러 + `--settings` 마운트는 모두 Phase 3b 별 PR로 분리해 리뷰 단위가 작게 유지된다 — 이 PR은 LLM provider 측 capability 노출만 다룬다.

## [0.32.58] - 2026-05-14

### Added

- **세션 단위 claude-code-cli `--resume` 자동 연결 (Epic #857 Phase 2b)** — Phase 2a에서 노출한 `llm.ChatOptions.ResumeSessionID` capability를 실제 TARS 채팅 루프에 연결한다. 세 레이어가 동시에 변경된다. (1) `internal/session/session.go`의 `Session` 구조체에 새 필드 `UpstreamSessionID string` (`json:"upstream_session_id,omitempty"`)를 추가하고, 이를 `WorkDirs`/`CurrentDir` 다음 자리에 배치해 cwd 모델과 의미적으로 인접하게 둔다. 새 `Store.SetUpstreamSessionID(id, upstreamID)` 헬퍼는 `SetCurrentDir`와 동일한 인덱스 락 패턴을 사용하며, 값이 동일하면 no-op로 종료해 매 턴마다 `UpdatedAt`이 불필요하게 갱신되지 않도록 한다. 빈 문자열을 넘기면 명시적 reset이 되고, 알 수 없는 세션 id는 `ErrSessionNotFound`로 응답한다. (2) `internal/agent/loop.go`의 `RunOptions`에 `ResumeSessionID string`를 추가하고, `Loop.Run`이 그 값을 첫 iteration의 `ChatOptions.ResumeSessionID`로 시드한 뒤 매 이터레이션 응답에서 `resp.SessionID`를 읽어 `activeResumeID`를 갱신한다 — 이 덕분에 fresh 세션으로 시작한 경우(iter 1에서 caller intent가 비어 있고 provider가 새 id를 발급)에도 iter 2 이후로는 같은 업스트림 세션에 부착된다. (3) `internal/tarsserver/handler_chat_execution.go`의 `executeChatLoop`가 `loop.Run` 호출 직전 `state.store.Get`으로 현재 세션의 `UpstreamSessionID`를 읽어 `RunOptions.ResumeSessionID`로 넘기고, 호출 직후 응답의 `chatResp.SessionID`가 비어 있지 않고 직전 값과 다를 때만 `SetUpstreamSessionID`로 다시 디스크에 저장한다 — persist 실패는 debug 레벨로 로깅하고 계속 진행한다 (다음 턴이 fresh로 시작될 뿐 사용자 흐름을 막지 않는다). 결과적으로 사용자가 동일 TARS 세션에서 두 번째 메시지를 보내면 claude-code-cli provider는 `--resume <stored_id>` + 마지막 user 메시지만 들고 호출되어 시스템 프롬프트/이전 트랜스크립트를 재과금하지 않는다. 다른 LLM provider는 `ResumeSessionID`를 silently ignore하므로 무영향. 회귀 픽스처 4종이 추가됐다: `TestStoreSetUpstreamSessionID_PersistsAndRoundTrips`(공백 trim + read-back), `TestStoreSetUpstreamSessionID_NoBumpWhenUnchanged`(동일값 set 시 UpdatedAt 보존), `TestStoreSetUpstreamSessionID_UnknownSession`(sentinel 에러), 그리고 `internal/agent/loop_test.go`의 `scriptedLLMClient`에 `seenResumeIDs` 추적 필드를 더하고 `TestLoop_Run_ThreadsResumeSessionID`(빈 caller intent → iter 1 빈 string → 응답 SessionID 채택 → iter 2 "upstream-fresh-1")와 `TestLoop_Run_HonorsCallerResumeSessionID`(caller가 "carried"를 넘기면 iter 1이 그대로 받음)로 두 갈래 시나리오를 잠갔다. Phase 2의 비용 절감 목표(시스템 프롬프트 재과금 회피)와 Anthropic 6/15 Agent SDK 크레딧 정책 대응이 이 PR로 사용자 표면까지 도달한다.

## [0.32.57] - 2026-05-14

### Added

- **claude-code-cli provider: `--resume <session_id>` 지원 (Epic #857 Phase 2a)** — `internal/llm.ChatOptions`에 새 필드 `ResumeSessionID`를 추가하고, `internal/llm/claude_code_cli.go`의 `Chat`이 이 값을 받으면 두 가지 동작을 동시에 토글한다: (1) 인자에 `--resume <id>`를 끼우고 그 대신 `--no-session-persistence` 플래그를 빼서 Claude Code 측 저장된 세션 트랜스크립트가 실제로 로드될 수 있게 하고, (2) 새 헬퍼 `extractLatestUserMessage`로 마지막 user 메시지의 Content만 prompt 인자로 넘긴다. 풀 transcript 텍스트 빌더(`buildClaudeCodeCLIPrompt`의 "Continue the conversation below…" / `USER:` / `ASSISTANT:` 직렬화)는 resume 모드에서 의도적으로 우회 — 업스트림 세션이 이미 같은 히스토리를 들고 있어 재전송 시 토큰 중복 과금과 컨텍스트 혼선이 발생한다. ResumeSessionID가 비어 있는 (default) 호출은 종전과 100% 동일하게 동작하므로 기존 호출자에게는 무영향 변경. Anthropic이 6/15부터 공식 허용하는 Agent SDK / `claude -p` 흐름의 핵심 비용 절감 메커니즘(다음 턴에서 system prompt를 다시 보내지 않고 세션 핸들만 넘기는 것)이 provider 레이어에서 이제 가능. `internal/llm/claude_code_cli_test.go`에 두 회귀 케이스를 추가했다: `TestClaudeCodeCLIClientChat_ResumeSessionPassesFlagAndSlimsPrompt`는 4-turn 트랜스크립트(system + user + assistant + user)를 ResumeSessionID="sess-abc"와 함께 호출해 셸 스크립트 stub으로 capture한 argv가 `--resume sess-abc`를 포함하고 `--no-session-persistence`가 빠졌으며 "follow-up please"만 들어가고 옛 transcript 흔적("USER:", "ASSISTANT:", "old turn 1", "Continue the conversation below")이 전혀 포함되지 않음을 검증하고, `TestClaudeCodeCLIClientChat_FreshSessionKeepsNoSessionPersistence`는 ResumeSessionID 미지정 시 `--no-session-persistence`가 유지되고 `--resume`이 없는지 잠근다. 세션 ID를 TARS `session.Session`에 매핑·저장하고 `handler_chat`이 그 값을 자동으로 ChatOptions에 넘기는 통합 작업(Phase 2b)은 별 PR로 들어간다 — 이 PR은 LLM 레이어의 capability 노출만 다룬다.

## [0.32.56] - 2026-05-14

### Added

- **claude-code-cli provider: tool_use 파싱 + session_id 캡처 (Epic #857 Phase 1)** — `internal/llm/claude_code_cli.go`의 `parseClaudeCodeCLIStream`이 그동안 stream-json의 `assistant.message.content[]` 안에 들어오는 `tool_use` 블록을 통째로 버리고 `text` 블록만 추출하던 동작을 고친다. 새 `extractClaudeCodeAssistantBlocks` 헬퍼는 같은 콘텐츠 배열을 한 번 순회하며 `text`는 누적 builder로, `tool_use`는 `ToolCall{ID, Name, Arguments}` 슬라이스로 분리한다. `input` 필드는 `json.Marshal`로 JSON 문자열화해 `ToolCall.Arguments`에 저장 — 다른 provider(anthropic native, openai 등)가 이미 사용하는 직렬화 형태와 동일하므로 `internal/agentruntime`/`internal/tool` 쪽 라우팅은 무수정으로 받는다. 파서는 또한 어느 이벤트든 최상위 `session_id` 키가 보이면 캡처하므로(`system.init` → `result` 순서로 두 번 들어와도 동일 ID로 수렴) Anthropic이 6/15부터 공식 허용하는 Agent SDK / `claude -p` 호환 흐름의 첫 단계인 "세션 핸들 확보"가 이루어진다. 새로 추가된 `SessionID` 필드는 `internal/llm.ChatResponse`에 노출되어(다른 provider는 빈 문자열 유지) Phase 2의 `--resume <session_id>` 멀티턴 호출이 이 값을 그대로 받아쓸 예정. 회귀 방지를 위해 `internal/llm/claude_code_cli_test.go`에 두 케이스를 추가했다: `TestClaudeCodeCLIClientChat_CapturesSessionInit`은 `result` 이벤트가 도착하기 전에 `system.init`에서 session_id가 캡처되는지 검증하고, `TestClaudeCodeCLIClientChat_ParsesToolUse`는 한 응답 안에 텍스트 + tool_use + tool_result + 후속 텍스트가 섞인 stream-json 픽스처를 셸 스크립트 stub으로 흘려보내 `ChatResponse.Message.ToolCalls`에 `Read` 호출이 `/tmp/a.txt` 인자와 함께 들어오고 최종 텍스트는 두 assistant 턴이 합쳐진 형태로 노출되는지 확인한다. 기존 `TestClaudeCodeCLIClientChat_ParsesStreamJSON`에도 `resp.SessionID == "sess-1"` 단언을 추가해 단일 턴 케이스에서도 동일 동작을 잠근다. 파싱 외 동작(플래그, working dir, system prompt 빌더, transcript 텍스트 직렬화)은 의도적으로 손대지 않았다 — `--input-format stream-json` 입력 모드 전환, `--resume` 사용, MCP/skills/settings 마운트, permission 모드 매핑은 모두 후속 페이즈에서 독립 PR로 들어간다.

## [0.32.55] - 2026-05-14

### Fixed

- **exec tool: drop streamed lines on CPU-saturated hosts** — `internal/tool/exec.go` ran `cmd.Wait()` before `wg.Wait()`. When the child process exited microseconds after `cmd.Start()` (typical for `printf` / `ls`) and Go's scheduler had not yet picked up the `scanAndCapture` goroutines (typical on CI runners where many packages run in parallel), `cmd.Wait()` returned first and closed our read fds before the scanner goroutines drained the pipes. The goroutines then woke up against a closed fd, `bufio.Scanner` saw immediate EOF, and zero events reached `ToolOutputStreamer` — even though the buffered output still made it into the final `stdout`/`stderr` strings (those reads happen before `cmd.Wait` closes the fds). Visible on saturated CI hosts (e.g. SonarCloud workflow on `ubuntu-latest`) as flaky `TestExecTool_StreamsStdoutLinesViaContext` / `TestExecTool_StreamsStderrSeparately` failures with `got 0 (events=[])`. Per the [`os/exec.Cmd.Wait`](https://pkg.go.dev/os/exec#Cmd.Wait) contract — *"it is incorrect to call Wait before all reads from the pipe have completed"* — the fix swaps the order: `wg.Wait()` first lets the scanner goroutines drain pipes naturally (they reach EOF when the child closes its stdout/stderr on exit), then `cmd.Wait()` reaps the process. New `TestExecTool_StreamsCaptureFastExitUnderContention` regression test forces `GOMAXPROCS=1` and runs the streaming exec 25 times in series; with the original code it fails 100% on the very first iteration with the same `got 0 (events=[])` message seen in CI, with the fix it stays green.

## [0.32.54] - 2026-05-14

### Added

- **Console: PWA shortcuts + topbar status pill (#850 Phase 2)** — Builds on the Phase 1 PWA shell with two thin desktop-style affordances. `manifest.webmanifest` now declares a `shortcuts` array with five entries (Chat → `/console/chat`, Sessions → `/console/sessions`, Ops → `/console/ops`, Pulse → `/console/pulse`, Reflection → `/console/reflection`), each carrying name/short_name/description/url and the existing 192px icon as a fallback. Installed PWAs surface these on right-click of the Dock/taskbar/launcher icon, so users can deep-link straight into the canonical routes without navigating from `/console/` home. New `frontend/console/src/components/StatusPill.svelte` replaces the old single connected/disconnected indicator in `Header.svelte` with an aggregated pill (`● ● ● · N`) showing one dot each for server / pulse / reflection plus an active visible-session count. The component polls `getPulseStatus`, `getReflectionStatus`, and `listSessions(false, 'active')` every 15s and derives a per-subsystem `ok | warn | error | idle` level using existing snapshot fields (pulse `last_err` / `last_tick_at` recency vs 5m staleness, reflection `consecutive_failures`). Clicking the pill opens a 280px popover with a clickable row per subsystem (Pulse → `/console/pulse`, Reflection → `/console/reflection`, Sessions → most-recent visible session's chat) and a footer with `Open Ops` + `Open active chat` buttons. The previous `header-indicator` markup and CSS are removed since the pill subsumes the connected/disconnected signal. No new endpoints are added; status is composed entirely from existing admin/session/pulse/reflection APIs. `docs/console-install.md` documents both surfaces. Source-grep tests in `frontend/console/tests/statusPill.test.ts` lock the wiring.

## [0.32.53] - 2026-05-14

### Added

- **Console: PWA-first install surface (#850 Phase 1)** — TARS Console is now installable as a desktop-style PWA. New `frontend/console/public/manifest.webmanifest` declares `name`/`short_name`/`id`/`start_url` rooted at `/console/`, `display: standalone` with `window-controls-overlay` override, `theme_color`/`background_color` matching the dark theme (`#141414`), and a four-entry icon set (`pwa-icon-192.png`, `pwa-icon-512.png`, `pwa-maskable-192.png`, `pwa-maskable-512.png`) generated from `docs/brand/tars-icon.png` with a 10% safe-zone padded variant for maskable purpose. `frontend/console/index.html` adds `<link rel="manifest">`, `<link rel="apple-touch-icon">` (180×180), `<meta name="theme-color">`, and `apple-mobile-web-app-*` meta tags so iOS/macOS Safari "Dock에 추가" picks up the correct title/icon. Server side, `serveConsoleAsset` in `internal/tarsserver/console.go` now sets `Content-Type: application/manifest+json` for `.webmanifest` (Go's mime registry returns the wrong type by default). New `docs/console-install.md` documents the four access paths (browser, PWA/Add to Dock, CLI, LaunchAgent service) with per-browser install instructions for Chrome/Edge/Brave/Arc/Safari and notes Firefox's lack of desktop PWA support. No backend behavior change; the existing `/console/*` static handler serves the new assets directly.

## [0.32.52] - 2026-05-14

### Changed

- **tools/go.mod — bump security-scan dependencies** (replaces Dependabot #841) — Bumps `golang.org/x/crypto` 0.35.0 → 0.45.0, `github.com/ulikunitz/xz` 0.5.12 → 0.5.15 (addresses GHSA-jc7w-c686-c4v9), and `github.com/nwaples/rardecode/v2` 2.1.0 → 2.2.0. The original Dependabot PR failed `security` CI because rardecode/v2 v2.2.0's `ReadCloser` no longer satisfies the internal `rarReader` interface used by `github.com/mholt/archives` v0.1.2 (`missing method WriteTo`). Bundles a co-bump of `github.com/mholt/archives` 0.1.2 → 0.1.5 to restore compilation, which pulls forward the rest of the transitive tree (`brotli`, `klauspost/compress`, `sevenzip`, `lz4/v4`, `lzip-go`, `STARRY-S/zip`, `afero`, `mikelolasagasti/xz`, `minlz`, `golang.org/x/{sync,sys,text}`). No production code change — these only affect the `make security-scan` toolchain.

## [0.32.51] - 2026-05-14

### Changed

- **Console: surface async critic feedback + assistant_turn trigger (PR-3 of 3)** — `SessionConfigPanel.svelte` Automation tab now labels the Critic agent as "Every assistant turn · async background review" and the max-rounds helper clarifies the budget only applies to plan transitions (assistant turns are unbounded). The runtime status row now also surfaces `last_trigger`, and the iteration counter is hidden for `assistant_turn` triggers where it would always read 0. New amber-bordered "Pending feedback queued" card appears whenever `critic.pending_feedback` is non-empty (with trigger + round badge and the full feedback body) so users can see what the reviewer flagged before it drains into their next prompt. `SessionCritic` TypeScript type extended with `last_reviewed_turn_sig` / `pending_feedback` / `pending_feedback_trigger` / `pending_feedback_round` / `pending_feedback_at` to match the backend payload from PR-2. Pure presentational change; no new API calls.

## [0.32.50] - 2026-05-14

### Changed

- **Critic agent: assistant_turn trigger + async execution (PR-2 of 3)** — The reviewer is no longer gated on plan transitions. A new `critic.TriggerAssistantTurn` fires at the end of every assistant turn that did not also cross a `plan_proposed` / `plan_completed` transition, with a dedicated response-quality system prompt. Execution flips from blocking to background: `buildCriticAwareTurnEndHook` now spawns a goroutine via the package-level `criticAsyncRunner` (test-overridable) on a 2-minute timeout context decoupled from the originating chat request. Non-acceptable verdicts queue into new `SessionCritic.PendingFeedback` / `PendingFeedbackTrigger` / `PendingFeedbackRound` / `PendingFeedbackAt` fields, which `buildSessionChatRunState` drains via `Store.TakePendingCriticFeedback` at the start of the next user turn and inserts as a system-role message immediately before the user message (`insertSystemMessageBeforeUser`). The chained `buildChatTurnEndHook` no longer pre-empts the goal judge with a critic injection — both run, but the goal judge keeps its existing synchronous auto-continue contract while the critic side-channels through the pending queue. Iteration budgeting still applies to plan triggers; `assistant_turn` does not bump `CurrentIteration` and dedupes through `LastReviewedTurnSig` (SHA-1 of response content + tool-call ids) so repeated firings on the same response are no-ops. SSE events (`started` / `feedback` / `satisfied` / `judge_error` / `exhausted`) keep the same shape for the console.

## [0.32.49] - 2026-05-13

### Changed

- **Critic agent now works in every session kind (PR-1 of 3)** — Removed the `main`-only guard from `Store.SetCritic` so the `/v1/admin/sessions/{id}/critic` API can attach a reviewer to worker, subagent, or forked sessions. New worker sessions created via `EnsureWorker` inherit the main session's critic config (Enabled + MaxIterations only — runtime fields reset to idle). Subagent sessions spawned through the agent runtime also copy their `ParentSessionID`'s critic at creation. The 400 "only main sessions support a critic agent" response from `PUT /v1/admin/sessions/{id}/critic` is gone; worker-kind PUTs now return 200 with the stored config. New `session.InheritCriticConfig` helper covers the config-only clone (disabled sources still yield nil so we never register a stub). This is purely the data-model change; the assistant-turn trigger and async execution model land in follow-up PRs.

## [0.32.48] - 2026-05-13

### Docs

- **Skill hub federation documentation pass** — Refreshed `docs/tutorials/14-skill-hub.md` with a Hub Federation section covering the four registered sources (`tars-hub` / `openclaw` / `hermes` / `anthropic`), the optional capability interfaces (`SkillContentConverter`, `LicenseFetcher`, `CompanionFileLister`), the external-hub install flow with `PreviewInstall` and post-confirm sha256 drift detection, license compliance automation (MIT/Apache-2.0 ATTRIBUTION.md + Proprietary block), and CLI usage examples. `docs/plugins.md` gains a short "External Hubs" subsection under "Installing From The Hub" with the same `--from <hub>` cheatsheet. `README.md` Extensibility section now lists external hubs as a first-class entry with links to the upstream repos. `GETTING_STARTED.md` Section 10 adds an "Installing from external hubs" block walking through `--dry-run`, `--format json`, `--yes`, and the Proprietary block. No code or behaviour changes; documentation only.

## [0.32.47] - 2026-05-13

### Added

- **Console hub selector + dry-run modal (skill hub federation Phase 5)** — Extensions page now drives external-hub installs through the same federation layer as the CLI. New backend endpoints `GET /v1/hub/sources` (lists every registered HubSource with a human-readable label) and `GET /v1/hub/skills?source=&q=` (federated skill search across all sources) power a hub selector dropdown above the Hub Skills list and a per-card source badge (`tars-hub` / `openclaw` / `hermes` / `anthropic`). External-hub installs open a new `DryRunModal.svelte` showing the converted frontmatter, every file with size and short sha256, adapter warnings (e.g. openclaw install-block skips), checksum mismatches, and the ATTRIBUTION.md notice; only after the user clicks Install does the materialize call go out (`yes: true`). `Installer.Update` now routes each installed skill back to its recorded HubSource (tars-hub keeps version-string compare, external hubs always re-download and let sha256 drift handling decide). `ensureSources` refreshes the built-in tars-hub adapter when callers swap `inst.Registry` mid-flight, preserving the pre-federation regression test. ko/en i18n keys cover every new label.

## [0.32.46] - 2026-05-13

### Added

- **hermes + Anthropic skill hub adapters (skill hub federation Phase 4)** — `tars skill install --from hermes <name>` and `--from anthropic <name>` now pull skills from `NousResearch/hermes-agent` and `anthropics/skills` respectively. The hermes adapter handles the two-level directory layout (`skills/<category>/<name>/SKILL.md`) by indexing the repo via a single recursive GitHub Trees API call and surfaces an ambiguous-name error if the same `<name>` appears in multiple categories. `metadata.hermes.tags` becomes the TARS `tags` field; `metadata.hermes.related_skills` and any other hermes-specific keys are preserved under `metadata.adapter_origin.hermes`. The Anthropic adapter handles the flat `skills/<name>/` layout and a **per-skill `LICENSE.txt`** (anthropics/skills has no repo-level LICENSE). Apache-2.0 skills materialize an ATTRIBUTION.md with a NOTICE section; the proprietary `docx`/`pdf`/`pptx`/`xlsx` skills are detected by `DetectLicenseLabel` and **refused** at the attribution layer with a clear error — TARS does not import source-available content. Both adapters auto-register in `cmd/tars/skill_installer.go` and `internal/tarsserver/main_serve_api.go`, so `tars skill search` (no `--from`) now spans all four hubs in one query.

## [0.32.45] - 2026-05-13

### Added

- **External-hub install dry-run (skill hub federation Phase 3)** — `tars skill install --dry-run [--format text|json]` now downloads + converts a skill from an external hub, prints a structured preview (source, target dir, converted frontmatter, per-file sha256 + size, adapter warnings, license label, ATTRIBUTION presence) and returns without touching the workspace. Non-interactive shells (pipes, `< /dev/null`, CI) without `--yes` or `--dry-run` are now refused up front with a clear message — previously they fell through to a confirm prompt that always aborted on EOF. TTY detection switched from `os.Stdin.Stat()` (which misclassifies `/dev/null` as interactive because it is a character device) to `github.com/mattn/go-isatty`. Internally `Installer.PreviewInstall(ctx, ref)` builds the new `DryRunResult` (source, original URL, converted skill snapshot, per-file `FilePreview` with computed and expected sha256, adapter warnings, license label, checksum-drift warnings); `Installer.InstallWithOptions` gained `DryRun bool` and `OnPreview func(*DryRunResult)` hooks, and the legacy `Install(ctx, ref)` keeps working unchanged by delegating with auto-approve. A post-confirm content-drift detector re-fetches before materialize and refuses to write files whose sha256 changed between preview and confirm. HTTP API: `POST /v1/hub/install` accepts `source`, `yes`, `dry_run` fields; dry-run responses include the preview JSON. Server's hub installer now auto-registers the openclaw source so the console (Phase 5) can drive external installs without separate wiring.

## [0.32.44] - 2026-05-13

### Added

- **openclaw skill import (skill hub federation Phase 2)** — `tars skill install --from openclaw <name>` now pulls a skill from the openclaw repo, converts its JSON-in-YAML frontmatter into TARS format, materializes both the rewritten `SKILL.md` and an `ATTRIBUTION.md` (MIT, with the original copyright and license body fetched from the openclaw LICENSE), and records the install with `source: "openclaw"` in `skillhub.json`. The CLI gains `--from <hub>` (search / install / info) and `--yes` (install), and external-hub installs route through a new `Installer.InstallWithOptions` that asks for explicit approval via a `ConfirmFn` callback before materializing files — non-interactive shells without `--yes` get a clear error. openclaw `install[]` blocks (brew / apt / npm package-manager hooks) are surfaced as `metadata.adapter_warnings.install_blocks_skipped` in the converted SKILL.md and printed in the preview but never executed. Internally, `HubSource` now has three optional capability interfaces (`SkillContentConverter`, `LicenseFetcher`, `CompanionFileLister`); the openclaw adapter implements all three and lives in `internal/skillhub/sources/openclaw/`. The wiring (which external sources auto-register with `NewInstaller`) lives in `cmd/tars/skill_installer.go` so the `skillhub` package does not import its own subpackages. hermes and Anthropic adapters land in Phase 4.

## [0.32.43] - 2026-05-13

### Added

- **Skill hub federation foundation (Phase 1)** — Introduced a `HubSource` interface and `SourceRegistry` in `internal/skillhub/` so the installer can route skill operations through pluggable hub adapters instead of the hard-coded `tars-hub` registry. The built-in tars-hub registry is now exposed as `TarsHubSource`, which `NewInstaller` registers by default so existing call sites and tests keep working. `Installer.Install` now accepts both bare names and `<source>:<name>` refs (via `ResolveSkillRef`), records the resolved source ID on `InstalledSkill.Source` instead of a hard-coded string, and raises an explicit ambiguity error when more than one registered source advertises the same name. Legacy `skillhub.json` rows with an empty `Source` are migrated to `tars-hub` at load time. No external hub adapters land in this phase — the openclaw / hermes / Anthropic adapters arrive in Phase 2 and Phase 4 of the federation work.

## [0.32.42] - 2026-05-12

### Added

- **Critic agent for plan transitions** — New session-scoped critic mode that auto-reviews the main LLM's freshly proposed or just-completed plans. Toggled per main session via `PUT /v1/admin/sessions/{id}/critic` (`{enabled, max_iterations}`) and the **Critic agent** entry in the chat **Session config → Automation** panel. When enabled, `buildChatTurnEndHook` runs the critic before the goal judge: on `plan_proposed` / `plan_completed` status transitions it calls the new `RoleCritic` LLM (defaults to the standard tier) and, if the verdict is not acceptable, injects concrete feedback as a system-tone message so the chat loop auto-iterates up to `max_iterations` rounds (default 3, hard-capped at 5). When the reviewer accepts the plan or the budget is exhausted, the chain falls through to the existing `/goal` judge — so critic and goal can coexist without stacking auto-continue verdicts in a single turn. New SSE event `critic_event` (`started` / `feedback` / `satisfied` / `exhausted` / `judge_error`) lets the console surface progress without polling. Critic state (`current_iteration`, `last_feedback`, `last_reviewed_plan_sig`) is persisted on the session so a concurrent admin clear or transcript edit takes effect on the next turn. Like the goal judge, the reviewer fails open: any parse/network error stops the cycle without marking the plan acceptable.

## [0.32.41] - 2026-05-12

### Added

- **`/goal` session-goal feature** — New `/goal <description>` slash command, REST API (`GET|PUT|DELETE /v1/admin/sessions/{id}/goal`), and goal-aware agent loop. When a main session has an active `SessionGoal`, the chat handler appends the goal to the system prompt and runs an independent judge LLM (role `goal_judge`, defaults to the standard tier) at the end of each turn: a `satisfied` verdict clears the goal automatically; a `not satisfied` verdict triggers up to `max_auto_continues` (default 3) auto-continue iterations before the goal is marked `exhausted`. Frontend additions: an amber `goal: …` chip in the chat session header (next to the cwd chip), an `onGoalEvent` SSE channel (`goal_event`: `auto_continue` / `satisfied` / `exhausted` / `judge_error`), and `getSessionGoal`/`setSessionGoal`/`clearSessionGoal` API clients. The judge fails open: any error or unparseable verdict stops the auto-continue loop without marking the goal satisfied, so a judge outage can never accidentally clear a real goal.

## [0.32.40] - 2026-05-12

### Security

- **Pin MCP HTTP RPC destination to validated origin** — Replaced `assertSameOriginAsServerURL` with `pinEndpointToServerOrigin`, which returns a `*url.URL` whose Scheme and Host are copied from the pre-validated `ps.serverURL` rather than from the caller-supplied endpoint string. `doHTTPRPC` now reassigns `httpReq.URL` to that pinned URL after `http.NewRequestWithContext` so the destination of `httpClient.Do` is structurally anchored to validated config, even though `http.NewRequestWithContext` itself re-parses from a string. Added boundary coverage in `TestPinEndpointToServerOrigin` (origin pin, scheme/host rejection, query/fragment passthrough, aliasing guard). CodeQL alert #11 (critical, `go/request-forgery`) is dismissed as a false positive after merge — the URL must derive from admin-configured MCP server config, so CodeQL's taint analysis flags this by design even though `pinEndpointToServerOrigin` structurally anchors Scheme/Host to validated config.

## [0.32.39] - 2026-05-12

### Security

- **Pin loopback-only cookie boundary** — Added `internal/tarsserver/handler_auth_loopback_cookie_test.go` to document and pin the trust boundary for the two intentional `Secure: false` cookie writes (`writeSessionCookie`/`writeClearSessionCookie` loopback branches). The audit asserts (1) every loopback Host literal (`127.0.0.1`, `localhost`, `[::1]`, with and without ports, case-insensitive) is the only configuration where `evaluateLoginRequest` returns `CookieSecure: false`, and (2) every non-loopback Host — public IP/DNS, RFC1918, Tailscale `.ts.net`, with or without TLS — must either be rejected outright or be granted `CookieSecure: true`. `shouldClearSecureCookie` is also verified to mirror the login decision so a logout cookie cannot strand a Secure session cookie on the user. The two CodeQL `go/cookie-secure-not-set` alerts (#100, #101) flagging the loopback fallback are dismissed as false positives with evidence pointing at this audit file.

## [0.32.38] - 2026-05-12

### Security

- **Pin static upper bound on analytics window allocation** — `Tracker.Analytics` now routes `days` through `capAnalyticsDays(clampAnalyticsDays(days))` immediately before `make([]*analyticsDailyAccumulator, 0, days)`. `clampAnalyticsDays` already returns one of {7, 30, 90}, but CodeQL `go/uncontrolled-allocation-size` cannot prove the switch is a sanitizer; `capAnalyticsDays` exposes the literal `analyticsDaysHardCap = 90` upper bound the rule (and reviewers) can see, and falls back to the cap for any out-of-range input. `TestCapAnalyticsDays` exercises both branches directly and asserts the cap is a no-op for every value `clampAnalyticsDays` can return. Resolves CodeQL alert #85 (high, `go/uncontrolled-allocation-size`).

## [0.32.37] - 2026-05-12

### Security

- **Force containment on workspace skill admin paths** — `resolveWorkspaceSkillPaths` now returns `(dir, file string, err error)` and rejects any name that fails `validateSkillCreatorName` *before* building a path. Both the snapshot-match branch and the `<workspace>/skills/<name>/` fallback share one `confine()` helper that resolves an absolute `<workspace>/skills/` root and checks `filepath.Rel` does not escape it. The admin `/v1/admin/skills/{name}` handler propagates resolver errors to a 400 so the skill name can never reach `os.ReadFile`/`MkdirAll`/`WriteFile`/`Stat`/`RemoveAll` without crossing the explicit containment barrier. Added `TestResolveWorkspaceSkillPaths_RejectsInvalidName` (covers empty, `..`, traversal, slashes, mixed-case, underscore, oversize) and updated `TestResolveWorkspaceSkillPaths_RejectsTraversal` to assert the returned paths are always anchored under the absolute skills root. Resolves CodeQL `go/path-injection` alerts #89, #90, #91, #92, #93 (high).

## [0.32.36] - 2026-05-12

### Security

- **Pin MCP HTTP RPC destination to validated origin** (#831) — Replaced `assertSameOriginAsServerURL` with `pinEndpointToServerOrigin`, which returns a `*url.URL` whose Scheme and Host are copied from the pre-validated `ps.serverURL` rather than from the caller-supplied endpoint string. `doHTTPRPC` now reassigns `httpReq.URL` to that pinned URL after `http.NewRequestWithContext` so the destination of `httpClient.Do` is structurally anchored to validated config, even though `http.NewRequestWithContext` itself re-parses from a string. This resolves CodeQL `go/request-forgery` alert #11 (critical) and added boundary coverage in `TestPinEndpointToServerOrigin` (origin pin, scheme/host rejection, query/fragment passthrough, aliasing guard).

## [0.32.35] - 2026-05-11

### Security

- **Audit local-state path construction** (#806) — Documented and pinned the trust boundary for the app-owned state writers that CodeQL `go/path-injection` flagged (atomicwrite, cron run files, session transcripts/tasks, sessionoverride loader, skill/command loaders). The path in every flagged `os.*` call is `filepath.Join(<app-owned root>, <id-or-name>, ...)`, where the id-or-name is either server-generated (`generateID` produces 16-char hex; `newJobID` produces `job_` + 8-byte hex), index-checked before the call (e.g. `session.Store.Delete` short-circuits if the id is not already in the on-disk index), or constrained to a kebab-case/allowlist pattern (skill/command names). Two new audit test files (`internal/atomicwrite/local_state_audit_test.go`, `internal/session/local_state_audit_test.go`) make that boundary explicit and exercise the round-trip + traversal-id no-op cases. The 18 alerts (#16–#33) flagging `os.*` calls downstream of these constructors are dismissed as false positives with evidence pointing at the audit files.

## [0.32.34] - 2026-05-11

### Security

- **Document and pin console/admin local-path API boundary** (#805) — `isValidAgentRuntimeAgentName` now rejects all-dot names ("..", "...", ...) so a subagent draft cannot save to `<workspace>/agents/../AGENT.md` (it still allows "." inside a name, e.g. `release.candidate`). Extracted `assertFilesystemBrowsePathShape` from the `/v1/filesystem/browse` GET handler so the absolute-path contract is reusable and testable, and added `internal/tarsserver/local_path_audit_test.go` to assert: (1) every local-path-touching handler (`/v1/admin/*`, `/v1/terminal/*`, agent runtime reload/restart, runtime extensions reload) sits behind `apiAdminPaths`; (2) `validateWorkspaceDirectoryName` rejects traversal, separators, and dot-only names; (3) `isValidAgentRuntimeAgentName` rejects dot-only and separator-bearing inputs; (4) `cleanSkillCreatorFilePath` rejects absolute paths and parent-escaping traversal while normalizing safe interior `..`; (5) `validateSkillCreatorName` enforces kebab-case. The 23 CodeQL `go/path-injection` alerts (#34–#56) flagging `os.*` calls downstream of these validators are dismissed as false positives with evidence pointing at this test file.

## [0.32.33] - 2026-05-11

### Security

- **Pin workspace file-tool path containment** (#804) — Added `internal/tool/workspace_path_test.go` to document and exercise the shared sanitizer boundary every workspace file tool (`read_file`, `write_file`, `edit_file`, `list_dir`, `project_skill`) routes through: `resolvePathWithPolicy`/`resolveWritePathWithPolicy` for the policy entrypoints, and `resolveWorkspacePath`/`resolveWorkspaceWritePath` for the workspace-anchored variants. Regression cases cover `..` traversal, absolute paths outside every `AllowedDir`, symlink escape on read, symlinked-ancestor escape on write, missing nested write targets, workspace-root-prefixed inputs, and the `policyRelativePath` display helper. The 13 CodeQL `go/path-injection` alerts (#67–#82) flagging `os.*` calls downstream of these sanitizers are now dismissed as false positives with evidence pointing at this test file.

## [0.32.32] - 2026-05-11

### Security

- **Replace regex-based markdown HTML sanitization** (#803) — The console markdown renderer no longer relies on a single `<script>...</script>` regex (which CodeQL flagged as both incomplete on `<scr<script>ipt>` obfuscation and unable to match whitespace-padded `</script >` end tags). `renderMarkdown` now runs DOMPurify with an allowlist that strips `<script>`, `<style>`, inline event handlers, and `javascript:`/`vbscript:`/`data:` URLs while preserving the toolbar/mermaid/code-preview markup the chat UI relies on. To avoid DOMPurify's mXSS heuristic stripping `data-graph`/`data-code` attributes whose values contain `-->` (e.g. mermaid arrow syntax), those payloads are now URL-encoded at render time and decoded on read via the new `readEncodedAttr` helper.

## [0.32.31] - 2026-05-11

### Security

- **Harden MCP and skill execution boundaries** (#802) — Stdio MCP servers now resolve their command via `exec.LookPath` and reject any binary outside `mcp_command_allowlist_json` before `getOrStartSession` spawns a process, instead of relying on the allowlist being checked only by `ListTools`/`BuildTools`. Remote MCP transports (streamable HTTP, legacy SSE, WebSocket) parse and validate the configured URL scheme/host once at session start, store the parsed `*url.URL`, and re-assert the same scheme+host for every subsequent HTTP RPC. The legacy SSE `endpoint` event is now constrained to the configured origin so a malicious server can no longer redirect JSON-RPC POSTs to an attacker-controlled host. The skill creator sandbox test runner resolves the companion CLI path inside the freshly created sandbox via `filepath.Abs` + containment check and hands an absolute path to `exec.CommandContext` rather than the user-supplied relative string.

## [0.32.30] - 2026-05-10

### Changed

- **Codex quota gets visual progress bars** — `/status` now prints a 10-cell ASCII bar (`██░░░░░░░░`) per window so usage is readable at a glance, with the window total length added to the reset countdown (e.g. `(resets 3h 45m / 5h)`). The chat feedback bar preserves newlines and switches to a monospace, left-aligned layout when the message contains line breaks, so multi-line `/status` output renders cleanly instead of being squashed into one wrapped paragraph (single-line feedbacks like `Chat view cleared` still show centered in the default font). The Analytics page Codex Quota card replaces the static percentage with a horizontal progress bar that tints amber/red in the warn/critical bands.

## [0.32.29] - 2026-05-10

### Added

- **`/status` slash command in chat** — typing `/status` (or selecting it from the slash popover) prints the current Codex subscription quota in the chat feedback bar, one line per `openai-codex` tier with primary/weekly used_percent and reset countdown. Saves a context switch when you want a quick check without leaving the conversation. Feedback duration extended to 10s so you have time to read the multi-line summary.

### Changed

- **Codex Quota card moved from Ops to Analytics** — the card now lives at `/console/analytics`, slotted between the summary grid and the token-spend chart, where it sits naturally with the other usage/spend metrics. `/console/ops` keeps its focus on operational actions (approvals, automation audit). The 60s polling, SSE refresh on `codex_quota` events, and warn/critical row tints all carry over unchanged.

## [0.32.28] - 2026-05-10

### Added

- **Codex subscription quota visible in Ops + threshold alerts** — `/console/ops` gains a "Codex subscription quota" card listing every `openai-codex` tier with its primary (5h) and weekly windows (`used_percent` + reset countdown). The card polls `/v1/admin/llm/codex/usage` every 60s and refreshes immediately when an SSE `codex_quota` event arrives. Backend gains a `codexThresholdWatcher` that observes every parsed `x-codex-*` snapshot and emits one notification when `used_percent` crosses 90 (`severity=warn`) and another at 95 (`severity=error`); recovery is silent so users aren't spammed when usage drains naturally between requests. Primary/weekly windows and tiers are tracked independently. The notifications flow through the existing dispatcher, so the chat header inbox surfaces them without any additional UI work. Window rows in the Ops card tint amber at warn and red at critical so the state is visible at a glance.

## [0.32.27] - 2026-05-10

### Added

- **Surface OpenAI Codex subscription quota in admin API** — `OpenAICodexClient` now parses the `x-codex-*` rate-limit headers (primary 5h-window and secondary weekly window: `used_percent`, `window_minutes`, `reset_after_seconds`) returned on every `/codex/responses` call and caches the latest snapshot per client. New endpoint `GET /v1/admin/llm/codex/usage` returns one entry per LLM tier with the resolved provider/model and the most recent snapshot, letting operators see remaining Codex quota without leaving the console (OpenAI does not expose a subscription-quota REST API). `TrackedClient` adds a passthrough so router-wrapped clients still satisfy the new `llm.CodexRateLimitSource` interface, and any unknown `x-codex-*` header is preserved verbatim in `raw_headers` so the surface is forward-compatible when OpenAI ships new fields. Authorization mirrors `/v1/admin/usage/today` (admin role required when auth mode is on). Console UI integration is a follow-up.

## [0.32.26] - 2026-05-10

### Changed

- **Tasks panel uses a 3-row task card** — each task in the chat-side Tasks tab now stacks as title row → status badge + actions row → details row (description + evidence list/form). The previous single-flex-row layout squeezed long titles and descriptions into a narrow column when the tasks panel sat in the right sidebar, producing a noisy column-of-one-character text. The evidence card inside the body row also gets a saner head (title + type badge wrap together) and a dedicated footer that right-aligns the Remove Evidence button so long summaries no longer push the action into the body text.

## [0.32.25] - 2026-05-10

### Changed

- **Chat renders multi-round assistant bubbles in chronological order** — when the model produces "text → tool → more text → another tool → final text" within a single turn, the console now keeps each text segment in its own bubble next to the surrounding tool calls, instead of collapsing every intermediate sentence into a single bubble that floats below all tool cards. `ChatPanel.handleChatEvent` tracks the streaming assistant id by reference and pushes a fresh placeholder whenever a `before_tool_call` arrives after the current bubble has already streamed text/reasoning content; empty placeholders still receive a tool spliced before them, preserving the existing one-shot tool-then-text flow.
- **Stop ending turns mid-task with status reports** — the chat system prompt's Task Management Policy gains an explicit rule: while pending or in_progress tasks remain, do not end the turn with a "이제 다음 단계로 갈게" / "Now I'll move on to X" status message; pair every "I will do X" with the actual tool call that does X, in the same turn. The model may still stop the turn when the next step needs user input it cannot reasonably infer, hits a blocker, or the plan is complete.

## [0.32.24] - 2026-05-10

### Fixed

- **Workspace skill edit survives a frontmatter rename** — `GET/PUT/DELETE /v1/admin/skills/<name>` now resolves the on-disk SKILL.md via the extensions snapshot when the URL name matches a workspace-source skill. Previously the handler assumed `<name>` was also the source directory name; renaming a skill via its frontmatter (e.g. `claude-code-cli` → `claude-code-cli2`) would 404 on subsequent edits because the source directory still kept the original name. The resolved path is confined to `<workspace>/skills/` to prevent traversal via a stale snapshot, and creating a brand-new skill (PUT to a not-yet-known name) still falls back to `<workspace>/skills/<name>/SKILL.md`.

## [0.32.23] - 2026-05-10

### Added

- **Skill Inbox unifies extraction and session-local promotion** — the chat-side Skill Extraction Inbox is renamed to "Skill Inbox" and gains a Session tab that lists skills generated by the `project_skill` builtin under `<active cwd>/.tars/skills/`. Each entry can be promoted to the shared workspace skills root (`${workspaceDir}/skills/`) with a Copy/Move toggle and a Rename/Overwrite/Cancel conflict dialog when a workspace skill of the same name already exists. The Session Config panel's Skills tab also gains an inline `↑ Promote` button next to the Session badge for one-shot copy with auto-rename. Backend ships two new endpoints — `GET /v1/admin/sessions/:id/local-skills` and `POST /v1/admin/sessions/:id/local-skills/promote` — both available to console (browser_session role=user) sessions, and triggers a single `extensionsManager.Reload` after a batch so the Extensions panel refreshes automatically.

## [0.32.22] - 2026-05-10

### Changed

- **Background-by-default for long-running commands** — the `process` tool gains a `wait` action that blocks server-side until the spawned process exits (or `timeout_ms` lapses, default 30 min), eliminating the polling loops that used to burn agent loop iterations. Background process timeouts move to a separate cap (`tools.process.max_timeout_ms`, default 30 min) so watchers like `gh pr checks --watch` can survive 20+ minutes without being killed by the foreground exec cap. Stdout/stderr buffers are bounded to a rolling 64 KB tail to prevent runaway memory on very long-running watchers. The system prompt now includes a "Long-running Commands" section that tells the LLM to prefer `exec background:true` + `process wait` over blocking foreground `exec` for builds, installs, CI watchers, and dev servers.

## [0.32.21] - 2026-05-10

### Changed

- **exec tool live streaming + raised limits** — exec stdout/stderr now stream line-by-line through SSE `tool_output_line` events, so the chat UI no longer freezes for the duration of a long-running command. The exec timeout cap moves from a hard-coded 30s to a configurable `tools.exec.max_timeout_ms` (default 5 minutes), and the chat agent loop's `automation.agent.max_iterations` default rises from 8 to 20 so multi-step workflows like github-flow have headroom. The console renders streamed lines in a collapsible panel under each tool call with stderr highlighted.

## [0.32.20] - 2026-05-09

### Fixed

- **SonarCloud security hotspot triage** — slash command parsing now avoids a full-input regex, console route parsing uses an HTTPS base URL, GitHub Actions references are pinned to full commit SHAs, and command execution hotspots now use fixed system paths or documented safe PATH resolution. Closes #783.

## [0.32.19] - 2026-05-09

### Fixed

- **Private runtime state permissions** — memory and skill extraction inboxes, ops approvals/events, and usage limit files now persist with owner-only file permissions, while auth cookie tests and inline rationale document the intentional local HTTP versus HTTPS/Tailscale `Secure` behavior. Closes #782.

## [0.32.18] - 2026-05-09

### Fixed

- **GitHub Actions install hardening** — CI and release workflows now use lockfile-enforcing npm installs with package lifecycle scripts disabled where builds do not require them, pin the gitleaks installer to a concrete version, and scope workflow permissions to read-only defaults or the release publish job that needs write access. Closes #781.

## [0.32.17] - 2026-05-09

### Fixed

- **Workspace file path handling** — file panel reads, directory listings, directory creation, and directory renames now resolve requests to root-local paths and execute through Go's `os.Root` API instead of reusing validated absolute paths, tightening traversal and symlink escape protection for the SonarCloud blocker finding. Closes #780.

## [0.32.16] - 2026-05-09

### Fixed

- **Deterministic console string sorting** — frontend config, onboarding, session permission, and related option lists now use explicit string comparators instead of argument-free `.sort()` calls, resolving SonarCloud's ambiguous sorting findings and guarding against regressions with a focused test. Closes #784.

## [0.32.15] - 2026-05-09

### Fixed

- **Remote MCP HTTP Accept headers** — streamable HTTP requests now advertise SSE responses only when that transport path can consume them, while plain JSON RPC posts keep an `application/json` Accept header. This removes the duplicated conditional flagged by SonarCloud without broadening legacy MCP request negotiation. Closes #785.

## [0.32.14] - 2026-05-09

### Added

- **SonarCloud evaluation workflow** — added an optional, non-blocking SonarCloud GitHub Actions workflow with documented `SONAR_TOKEN`, `SONAR_PROJECT_KEY`, and `SONAR_ORGANIZATION` setup. Go coverage is wired through `coverage.out`, while frontend LCOV coverage is intentionally deferred until the Svelte console has a stable LCOV-producing test command. Closes #776.

## [0.32.13] - 2026-05-09

### Added

- **CodeQL code scanning** — pull requests, pushes to `main`, and a weekly schedule now run CodeQL for Go, Svelte/TypeScript/JavaScript, and GitHub Actions workflows, publishing alerts through GitHub code scanning without duplicating the existing test and coverage jobs. Closes #774.

## [0.32.12] - 2026-05-09

### Changed

- **PR CI static-analysis hardening** — pull requests now run Svelte console type checks plus a stable frontend CI test slice, while `make lint-diff` adds `errcheck` and `staticcheck` only for newly changed Go lines so existing lint debt does not block unrelated work. Closes #775.

## [0.32.11] - 2026-05-09

### Added

- **Operator ergonomics sprint** — active Chat plans now expose one-click workbench actions for Tasks, Evidence, Agent Runtime, and Git Inspector. Project directories can also run `tars init local --cwd <path>` to scaffold `.tars/settings.json`, `.tars/settings.local.json`, `.tars/skills/`, `.tars/commands/`, and a local `.tars/.gitignore`.

### Changed

- **Project-local override control** — `.tars` layers that set `tools_custom`, `skills_custom`, `commands_custom`, or `mcp_custom` now replace the inherited allowlist for that surface, so local Console toggles can actually narrow shared project settings.
- **Pulse and legacy route cleanup** — `cleanup_stale_tmp` is no longer in the default Pulse autofix allowlist, keeping cleanup-like remediation opt-in, and the legacy `/v1/agent/*` Agent Runtime aliases have been retired in favor of `/v1/agentruntime/*`. Closes #758, #759, #760, #761.

## [0.32.10] - 2026-05-09

### Fixed

- **AI delete candidates for trivial archives** — recently archived empty or greeting-only sessions can now reach AI delete analysis, while recently archived substantive sessions remain protected by the 24-hour grace period. Closes #771.

## [0.32.9] - 2026-05-09

### Fixed

- **AI session cleanup on OpenAI Codex** — session cleanup suggestions now preserve the configured tier reasoning effort instead of forcing `minimal`, fixing `gpt-5.5` requests that reject that value. Closes #769.

## [0.32.8] - 2026-05-09

### Added

- **AI-assisted session cleanup** — Console Chat can ask the light-tier `session_cleanup` LLM role to review eligible regular sessions and propose user-reviewed archive candidates from the active list or delete candidates from the archived list. Pinned, main, worker, recent, and active-plan sessions stay protected, and delete suggestions are limited to already archived sessions. Closes #767.

## [0.32.7] - 2026-05-09

### Added

- **Console session organization** — chat session lists now support non-destructive archive/restore, pinned sessions, an Archived filter, and cleanup suggestions for stale or generic sessions. Archived sessions keep their transcripts and pinned sessions are excluded from cleanup suggestions. Closes #763, #764, #765.

## [0.32.6] - 2026-05-09

### Added

- **Task contract verification runner** — approved task contracts can now run their `verification_commands` from the Console Tasks panel through a bounded admin/session endpoint. Each command result is stored as task evidence with pass/fail status, exit code, and output summary so verification survives reloads, compaction injection, and plan archives. Closes #757.

## [0.32.5] - 2026-05-08

### Changed

- **Console route code-splitting** — heavy console pages and chat subpanels now load through memoized dynamic imports, keeping the first console route bundle small while loading Chat, Config, Agent Runtime, Mermaid/Markdown-heavy panels, and terminal WebGL support only when needed. The production build no longer emits the previous chunk-size warning. Closes #745.

## [0.32.4] - 2026-05-08

### Fixed

- **Pulse notification dedupe** — repeated Pulse chat-attention notifications now coalesce by signal family for 30 minutes, updating occurrence counts and the latest timestamp instead of adding duplicate unread rows. Severity changes and different Pulse families still create visible notifications. Closes #744.

## [0.32.3] - 2026-05-08

### Fixed

- **Pulse decider OpenAI Codex routing** — Pulse classifier calls now request streaming on `openai-codex` tiers immediately, avoiding the recurring non-stream `400: Stream must be set to true` retry path and reducing watchdog tick noise. Closes #743.

## [0.32.2] - 2026-05-07

### Added

- **Chat Zen mode** — collapse the navigation sidebar and global header into a focus-only chat layout. Toggle from the chat header (Zen / Exit Zen button), with `Ctrl/Cmd + .` to enter or exit and `Esc` to exit. State persists across reloads via localStorage and only takes visual effect on the chat route. Improves usability on mobile where chrome consumed most of the viewport. Closes #741.

## [0.32.1] - 2026-05-06

### Fixed

- **Tailscale Serve status detection** — `tars remote status`, Settings, and startup reconciliation now read `tailscale serve status --json` before falling back to `get-config --all`, fixing false idle/off states on Tailscale versions where `get-config --all` can return only a sparse version payload while HTTPS serving is active.

## [0.32.0] - 2026-05-06

### Added

- **Secure Tailscale remote access** — Settings and onboarding now include a Remote Access control for exposing the local console through a TARS-owned `tailscale serve` HTTPS target while keeping TARS bound to loopback. The backend adds Tailscale detection, preflight checks, desired-state config, startup/shutdown reconciliation, and `tars remote status|enable|disable|url` CLI commands.
- **Browser login with admin/user roles** — the console now supports password login, pairing-code login, session cookies, logout, and password management for separate `admin` and `user` roles. Remote/mobile sessions default to the user role and admin surfaces stay hidden or blocked.
- **Endpoint role policy for browser sessions** — API auth now distinguishes bearer tokens from browser sessions, gives bearer auth priority, applies a fail-closed user allowlist, blocks cross-site mutating browser requests, and prevents Tailscale Serve loopback traffic from bypassing auth accidentally.
- **Environment override visibility in Settings** — the config editor now separates YAML file values from effective runtime values and shows when environment variables such as `TARS_API_AUTH_MODE` are overriding the saved file.

### Changed

- **Config schema reads editable file state** — Settings now reloads config schema values from the YAML file without environment overrides, so saving `api_auth_mode: required` no longer appears to revert to `off` when the dev server was launched with `TARS_API_AUTH_MODE=off`.

## [0.31.180] - 2026-05-05

### Added

- **Extensions diagnostics and MCP repair** (#729) — the Extensions console can now run installed extension diagnostics for loaded skills and MCP servers, showing status badges plus per-check detail for missing skill files, required binaries/env vars, MCP manifest state, connection failures, and tool counts. Workspace MCP servers with a local `requirements.txt` or `package.json` can be repaired in place from the page; Python repairs install dependencies into `.python`, patch `tars.mcp.json` with `PYTHONPATH=${MCP_DIR}/.python`, and reload extensions afterward.

### Fixed

- **MCP server status display** — the console now reads the backend's `tool_count`, `connected`, and `error` MCP status fields directly, so disconnected servers surface their actual failure instead of appearing as an enabled-but-empty row.

## [0.31.179] - 2026-05-05

### Added

- **Session-scoped skills and commands** - chat sessions now load full project-only skills from `.tars/skills/<name>/SKILL.md` and standalone explicit slash commands from `.tars/commands/<name>.md`, with `project_skill` creating both forms in the active cwd.
- **Session Config controls for local extensions** - the chat Session Config panel can reload, enable, and disable session-local skills and commands, persisting per-session choices to `.tars/settings.local.json`.

### Changed

- **Slash command routing** - project commands are separate from auto-selected skills and only run when the user explicitly invokes them, so LLM skill selection no longer treats commands as ambient capabilities.

### Fixed

- **Files panel `.tars` visibility** - the workspace file browser and directory picker now show `.tars` while continuing to hide other noisy dot directories.

## [0.31.178] - 2026-05-05

### Added

- **Streaming reasoning content to the console** — providers that expose a separate chain-of-thought channel (kimi `reasoning_content`, Anthropic `thinking_delta`, OpenAI Responses reasoning summaries) now stream that text to the console in real time instead of being silently buffered. Previously, when a model spent time emitting only reasoning tokens, the chat showed just the "LLM 추론중" HUD with no body text — and any reasoning that was buffered ended up dropped on the floor. A new provider-agnostic `OnReasoningDelta` callback in `internal/llm` flows through the agent loop into a new `reasoning_delta` SSE event, which `ChatMessageItem` renders as a collapsible "추론 / Reasoning" panel above the assistant message.

## [0.31.177] - 2026-05-05

### Changed

- **Brand identity — generated graphite icon, wordmark, and console avatar** (#723) — replaced the previous robot mascot-style assets with transparent generated brand imagery tuned for the console's Warm Workshop palette. README now renders the refreshed icon and wordmark from `docs/brand/`; the console sidebar uses the optimized transparent mark, and assistant chat messages now carry a matching TARS avatar asset.

## [0.31.176] - 2026-05-05

### Changed

- **`tars init move --to <path>` auto-restarts the LaunchAgent service** (#719 phase 3) — previously the command moved the workspace, patched the config, and dumped a manual instruction (`tars service stop && tars service install && tars service start`) for the user to run. Forgetting that step left the running daemon pointing at the old (now nonexistent) workspace. The new flow stops the service before the move, performs the rename + config patch, restarts the service so it re-reads the patched workspace_dir, and polls `/v1/healthz` to confirm. The plist's `--api-addr` and `--config` stay untouched (only the workspace inside the config changed), so no reinstall is needed — just stop + start. Use `--no-restart` to keep the legacy "patch and walk away" behavior. On non-darwin or when no LaunchAgent is installed, init move prints a tailored hint instead of attempting launchctl.

## [0.31.175] - 2026-05-05

### Added

- **`tars init reset` subcommand** (#719 phase 2) — re-run onboarding from scratch without losing recoverable data. Stops the LaunchAgent service, backs up `~/.tars/config/config.yaml` to `config.yaml.bak` (single slot, overwritten each reset), regenerates the wizard skeleton, restarts the service (or detached `tars serve` on non-darwin), polls `/v1/healthz`, and reopens the browser. The workspace is preserved by default; `--wipe-workspace` *renames* (not deletes) it to `<workspace>.bak.<timestamp>` so sessions, memory, and installed plugins remain recoverable until the user `rm`s the .bak themselves. Confirmation prompt by default; `--yes` skips it for scripted use.
- **Plist port inheritance** — `tars init reset` reads the existing LaunchAgent plist's `--api-addr` from `ProgramArguments` and reuses it, so resetting doesn't silently drift the chosen port. Priority: `--api-addr` flag → `--port` flag → previous plist → auto-pick.
- **`tars onboard reset` alias** — same dispatch as `tars init reset`, since `onboard` is a hidden alias of `init`.

### Changed

- **`newRootCommand` wires `cmd.SetIn(stdin)`** so subcommands using `cmd.InOrStdin()` (e.g. `tars init reset`'s confirmation prompt) read from the caller-supplied reader. Without this, programmatic invokers (tests, scripted automation) couldn't pipe answers in.

## [0.31.174] - 2026-05-05

### Changed

- **`tars init` migration is now opt-in via `--migrate`** (#719) — auto-migration was a Phase 1 hold-over from the old init that surprised users running `tars init` from a directory containing one of the scanned-for legacy paths (e.g. the TARS source repo's `config/default.yaml`). The default is now a fresh wizard skeleton; if a legacy file is present we print a discovery hint pointing at `--migrate`. The flag also gives a clear error when no legacy is found, and is mutually exclusive with `--force` (which writes a fresh skeleton).
- **Migration no longer scaffolds a duplicate workspace.** The migrated config carries an authoritative `workspace_dir`; touching the default `~/.tars/workspace` would (a) fail when bundled plugins aren't on disk (dev binaries) and (b) leave the running server pointing at the wrong workspace. Init now skips `ensureStarterWorkspaceLayout` on the migration path and reads the migrated workspace_dir to pass into the server starter.
- **`updateMigratedWorkspaceDir` patches nested `runtime.workspace_dir`.** Most legacy configs put workspace_dir under `runtime:`. The patcher used to look only at the top-level key, so nested relative paths went unfixed AND the function added a stray top-level entry pointing at the default — both keys then flattened to the same field, leaving the resolved value to coin-flip iteration order.
- **`make build` auto-builds the embedded console assets when missing.** A fresh clone followed by `make build` produced a binary that served the "TARS Console build required" placeholder because `make build` was Go-only and the `internal/tarsserver/consoleassets/dist/` directory was empty. The new `ensure-console-assets` Make target runs `console-build` only when `dist/index.html` is missing — once present, subsequent builds stay Go-only and fast.
- **`ensureStarterWorkspaceLayout` treats a missing bundled-plugins dir as soft.** Bundled plugins seed the workspace's `plugins/` dir but the system boots without them. Returning an error from this code path made `tars init` unusable on dev binaries built outside a release tree. Production builds (where the bundled plugins live next to the binary via `assetpath` resolution) are unaffected.
- **`tars init` rejects unknown positional args.** Adding `cobra.NoArgs` so `tars init reset` (subcommand lands in phase 2) errors loudly with `unknown command "reset" for "tars init"` instead of silently re-running the orchestrator.

### Fixed

- **`tars` (no args) probes `/v1/healthz` before opening the browser.** Previously the no-args invocation fired the OS browser at `127.0.0.1:43180/console` regardless of whether a server was running, leaving fresh installs with a confusing connection-refused page. The probe has a 1.5 s timeout; if the server is unreachable we print the onboarding hint (covering `tars init`, `tars service start`, `tars serve`, and `TARS_SERVER_URL` for non-default ports) and exit with an error instead of opening the browser.

## [0.31.173] - 2026-05-05

### Fixed

- **`tars init` migration short-circuited the orchestrator** (#719) — when `tars init` found a legacy config at `workspace/config/tars.config.yaml` (or other legacy locations), it migrated the file and returned early, skipping the new server-start + browser-open flow. Users upgrading from the pre-0.31.172 layout would see "migrated legacy config" and an inert prompt — `tars` then opened the browser at `127.0.0.1:43180/console` against a server that wasn't running. Migration now flows through the orchestrator: it preserves the migrated payload (no overwrite — would silently destroy LLM creds), still picks a port, ensures the workspace, starts the server, polls `/v1/healthz`, and opens the wizard. The migration banner is followed by `starting server with migrated config`. `--force` keeps overriding everything with a fresh wizard skeleton (now also skips the migration probe, so it cannot accidentally pick up a legacy file).

## [0.31.172] - 2026-05-05

### Added

- **`tars init` is now an onboarding orchestrator** (#719 phase 1) — first install used to leave users staring at a `connection refused` page (`tars` opens the browser to a hard-coded `127.0.0.1:43180/console`, but no server is running yet). The new `tars init`: (1) auto-picks a free port from `43180..43199` (or `--port`/`--api-addr` if provided), (2) writes a wizard-driven skeleton `~/.tars/config/config.yaml` (workspace_dir + auth fields, no LLM section so `NeedsSetup=true` triggers the wizard), (3) starts the server (LaunchAgent on macOS by default; detached `tars serve` on other OSes or with `--no-server`), (4) polls `/v1/healthz` until ready, and (5) opens the setup wizard in the default browser. New flags: `--port`, `--api-addr`, `--no-server`, `--no-browser`, `--force`. Re-onboarding via `tars init reset` lands in phase 2. On non-default ports the output prints the `TARS_SERVER_URL=http://...` export the user needs for other CLI commands.
- **`tars onboard` alias** — same flag set and runner as `tars init`; exists for discoverability so users typing the more obvious verb land in the same orchestrator.
- **`tars service install --api-addr` / `--allow-needs-setup`** — `--api-addr` bakes `serve --api-addr <addr>` into the LaunchAgent's `ProgramArguments`, so a non-default port survives launchd restarts. `--allow-needs-setup` lets `service install` complete while the LLM section is still empty (the legitimate state during onboarding before the user finishes the wizard); the doctor gate still blocks any non-LLM failure (workspace missing, broken YAML, etc.) so we don't paper over real problems.

## [0.31.171] - 2026-05-05

### Changed

- **LLM provider config — drop redundant `oauth_provider` and provider-level `service_tier`** — both fields were noise in the provider editor: `oauth_provider` is fully derivable from `kind` (the kind→token-source map already lives in `internal/llmdefaults/`), and `service_tier` belongs on the per-tier binding, not the credential entry. The console's provider editor (Quick Start + Fields) and the onboarding wizard payload now omit both, the `LLMProviderSettings` struct loses both fields, and `ResolveLLMTier` derives `OAuthProvider` from kind only when `auth_mode=oauth`. The API Key input now hides automatically when `auth_mode != "api-key"`, removing the dead field that previously rendered for `oauth` and `cli` providers. Old `oauth_provider:` keys in YAML are silently dropped on load.

## [0.31.170] - 2026-05-05

### Changed

- **Brand assets — shrink icon payload, drop unused console logo** — the original `tars-icon.png` shipped at 1254×1254 / 1.4 MB, which is far larger than any consumer (README renders at 160 px, sidebar mark at 28 px, favicon at 16/32 px). Resized the brand source `docs/brand/tars-icon.png` to 512×512 with palette quantization (1.4 MB → 37 KB, −97 %) and the console-bundled `frontend/console/public/tars-icon.png` to 256×256 (1.4 MB → 12 KB, −99 %), eliminating the per-page-load weight from the console. Also removed `frontend/console/public/tars-logo.png` (was bundled "for future console use" but unreferenced); `docs/brand/tars-logo.png` remains as the single wordmark source for the README.

## [0.31.169] - 2026-05-05

### Changed

- **Brand identity — TARS robot mascot icon + wordmark logo** — replaced the placeholder purple `favicon.svg` with the new `tars-icon.png` mascot (terminal-faced robot with `>_` prompt and smile) and added a cropped `tars-logo.png` wordmark (mark + "TARS" + "local AI agent runtime" tagline). Console favicon now points at `/console/tars-icon.png` and the sidebar's "T" placeholder mark in `Nav.svelte` is now the icon image rendered at 28×28 with a rounded mask. README now leads with a centered icon avatar and wordmark logo, sourced from `docs/brand/`. Console dev-proxy favicon test updated to match the new path. Old `frontend/console/public/favicon.svg` removed.

## [0.31.168] - 2026-05-05

### Documentation

- **`.tars/` session-scoped overrides — full reference in CLAUDE.md + README** — Phase 7 closes Epic [#703](https://github.com/devlikebear/tars/issues/703). Adds a single authoritative section to `CLAUDE.md` covering the active-cwd model, the merge order (`sessions.json ← .tars/settings.json ← .tars/settings.local.json`), the allow-list / block-list, where overrides take effect (chat prompt, tool gating, skill discovery, Session Config badges), and the known follow-up gaps (no UI override layer yet, badges only on Tools/Skills tabs, no `tars init local` scaffolding command). README's Extensibility section gains a one-paragraph pointer so newcomers know the feature exists. Closes [#710](https://github.com/devlikebear/tars/issues/710).

## [0.31.167] - 2026-05-05

### Added

- **Console — source badges in the Session Config panel** — Phase 6 of the `.tars/` epic. Each tool and skill in the Session Config Tools / Skills tabs now shows a tiny `shared` (amber) or `local` (grey) badge when its effective value was contributed by `<active_cwd>/.tars/settings.json` or `.tars/settings.local.json` respectively; rows whose value comes from the session base render no badge so the panel stays quiet for plain sessions. Hovering a badge reveals the full file path via `title`. The panel reads the new effective-config sources map from Phase 3's `GET /v1/admin/sessions/{id}/effective-config`. **Note**: the existing toggle behaviour still writes to the session base (`tool_config`); a true 4th-layer "user override" that takes priority over `.tars/settings.local.json` (so that flipping a shared-injected tool actually disables it) is intentionally deferred to a follow-up issue — this PR is the visualization half. Closes [#709](https://github.com/devlikebear/tars/issues/709) (visualization scope); refs Epic [#703](https://github.com/devlikebear/tars/issues/703).

## [0.31.166] - 2026-05-05

### Added

- **Console — active-cwd HUD chip + `/cwd` slash command** — Phase 5 of the `.tars/` epic. The chat session header now shows an amber `cwd ~/path` chip next to the health badge that, on click, opens a dropdown listing every eligible directory (artifact dir + registered work_dirs) for the session and lets the user transition with one click. A new `/cwd` builtin slash command echoes the current cwd plus the eligible list (`/cwd` or `/cwd list`) or transitions to a path (`/cwd <path>`), surfacing backend errors via the existing feedback toast. Adds typed API helpers `getSessionCwd` / `setSessionCwd`, a new `SessionCwd` type, and DESIGN.md notes for the chip + dropdown styling. Closes [#708](https://github.com/devlikebear/tars/issues/708); refs Epic [#703](https://github.com/devlikebear/tars/issues/703).

## [0.31.165] - 2026-05-05

### Added

- **Session-cwd skill + command discovery** — Phase 4 of the `.tars/` epic. Chat sessions now expose any skills under `<active_cwd>/.tars/skills/` (each with the standard `SKILL.md` shape) on top of the bundled / user / workspace tiers, with cwd-local entries winning conflicts via the new `skill.SourceSessionCwd` source. A sibling `<active_cwd>/.tars/commands/<name>.md` directory provides "alias" commands: each file's `target_skill:` frontmatter resolves to an existing skill in the snapshot, and the alias is registered with the file's basename as both `Name` and `Slash` so `/<name>` invokes the underlying skill (description override is honoured; missing or invalid targets surface as snapshot diagnostics rather than failing the chat turn). Both the live chat run and the `/v1/chat/context` preview consult the augmented snapshot, so `tool_config.skills_enabled` filtering already works against cwd-local skills with no extra wiring. Closes [#707](https://github.com/devlikebear/tars/issues/707); refs Epic [#703](https://github.com/devlikebear/tars/issues/703).

## [0.31.164] - 2026-05-05

### Added

- **Effective-config service + API + chat-turn integration** — Phase 3 of the `.tars/` epic. New `sessionoverride.Service` resolves a session's `EffectiveConfig` (sessions.json base ← `.tars/settings.json` ← `.tars/settings.local.json`) with a per-session cache keyed by (active cwd, settings file mtimes); cache entries reload automatically when files change and are dropped explicitly when the cwd transitions. Exposes `GET /v1/admin/sessions/{id}/effective-config` returning `{effective, sources, diagnostics}` and emits a `session` SSE notification when a resolution actually changes (so the frontend HUD and Phase 4's skill registry can refresh). The chat turn now consults the service via the new `effectiveSessionView` helper before assembling tool gating and the system prompt — both `handler_chat_context.go` (preview) and `handler_chat.go` (live runs) honour `prompt_override` and `tool_config` from the settings files in addition to the raw session fields, while gracefully falling back when the service is nil. Closes [#706](https://github.com/devlikebear/tars/issues/706); refs Epic [#703](https://github.com/devlikebear/tars/issues/703).

## [0.31.163] - 2026-05-05

### Added

- **Session-cwd override loader + merger (`internal/sessionoverride`)** — new package that reads `<cwd>/.tars/settings.json` (team-shared) and `<cwd>/.tars/settings.local.json` (per-user) into a typed `Override`, then deep-merges them with the session's base `tool_config` / `prompt_override` to produce an `EffectiveConfig`. The schema is allow-list driven (`tool_config`, `prompt_override`, `mcp_servers_extra`, `model_tier_override`); a parallel block-list (`llm_providers`, `api_key`, `auth*`, `hooks`, `server_command`) generates `error`-severity diagnostics so credentials and hook registration can never be smuggled into a checked-in file. The merger tracks per-path provenance in a `sources` map (base/shared/local) — Phase 6's UI badges depend on that; collection fields like `tools_enabled` are union-deduped while scalars are last-write-wins. Closes [#705](https://github.com/devlikebear/tars/issues/705); refs Epic [#703](https://github.com/devlikebear/tars/issues/703).

## [0.31.162] - 2026-05-05

### Added

- **Session active-cwd transition API** — chat sessions can now switch their active working directory among the candidate set (artifact dir + registered `work_dirs`) via `GET /v1/admin/sessions/{id}/cwd` and `PUT /v1/admin/sessions/{id}/cwd`. The server returns the current dir alongside the eligible list, validates membership before persisting, and emits a `session` SSE notification on success so subscribers can refresh derived state. New `session.Store` helpers (`EligibleCwds`, `GetCurrentDir`) plus exported sentinels (`ErrSessionNotFound`, `ErrCwdNotEligible`) make the contract explicit. Foundation for the broader `.tars/` session-scoped overrides epic ([#703](https://github.com/devlikebear/tars/issues/703)); this PR closes [#704](https://github.com/devlikebear/tars/issues/704).

## [0.31.161] - 2026-05-04

### Fixed

- **Console — every page now fills the viewport instead of leaving a dark gap below the content** — `.chat-page` was sized with `height: calc(100vh - var(--header-height))` while sitting inside `.shell-content`, which has 24px of vertical padding (16px on mobile). The page overflowed the viewport by ~48px, pushing the composer below the fold and leaving the bottom of the chat looking cut off. Reworked the shell ancestry — `.shell { height: 100vh }`, `.shell-main { min-height: 0 }`, `.shell-content { display: flex; flex-direction: column; min-height: 0 }` — so flex children get a definite-height context, then converted each top-level page (Chat, Session Lineage, Memory, System Prompt, Extensions, Channels, Cron, Settings) to `flex: 1; min-height: 0` with internal `overflow-y: auto` where appropriate. Long-content pages (Logs) still scroll naturally via the body. The chat layout now fits without overflow on desktop (1280×1300) and mobile (600×900).

### Added

- **Console i18n — Korean coverage for 7 previously English-only pages** — Session Lineage (분기), Plans (계획), System Prompt (시스템 프롬프트), Extensions (확장), Agent Runtime (에이전트 런타임 — main runs view), Channels (채널), and Settings (설정 — main shell). Added matching namespaces to `i18n/types.ts`, `en.ts`, and `ko.ts` and routed every visible UI string through the `t` store so locale toggles take effect immediately. Field-level labels in `lib/quickStartFields.ts` and the deeper Agent Runtime subagent builder remain English and are tracked for a follow-up; the configWizardCard `kicker` now reads `설정 마법사` in Korean instead of leaking the English label.

## [0.31.160] - 2026-05-04

### Added

- **Console Git Inspector — Fetch button + remote-branch checkout** — the Branches tab previously only let you switch between local branches; remote rows just showed a "remote" badge with no action. Added a new `fetch` mutation (`git fetch --all --prune`, non-destructive) wired to a Fetch button at the top of the Branches tab, and replaced the inert "remote" badge with a Checkout button that strips the matching remote prefix (`origin/feat/foo` → `feat/foo`) and reuses `switch_branch`. Git's DWIM creates a local tracking branch on first checkout, so subsequent switches go to the local copy. Branch rows now show the short name as the title with the full ref in a smaller line below, so long remote-branch names stay readable in narrow docks.

## [0.31.159] - 2026-05-04

### Fixed

- **Console Git Inspector — diff fills the available panel height** — the diff table was capped at `max-height: 480px`, so on tall viewports it stopped halfway down the panel and the rest of the Files tab sat empty. The diff section now becomes a flex child that fills the remaining tab body (`.diff-section { flex: 1 1 auto }`) and the diff table itself takes the remaining vertical space inside it (`flex: 1 1 auto; min-height: 0`) with internal scroll. A `min-height: 240px` keeps the diff legible when the panel is short.

## [0.31.158] - 2026-05-04

### Fixed

- **Console Git Inspector — Files tab no longer pushes the diff to the bottom of the panel** — when the working tree was clean and a commit-mode diff was loaded, the "Working tree clean." placeholder stayed at the top of the Files tab while the diff section sat at the very bottom with a large empty band between them. `.tab-body` was a CSS Grid whose default `align-content: normal` (= `stretch`) spread the two auto-sized rows apart instead of packing them. Switched `.tab-body` to `display: flex; flex-direction: column` so children stack at the top and grow only as needed; `.files-body` was a no-op once the column override went away, so it was removed.

## [0.31.157] - 2026-05-04

### Changed

- **Console Git Inspector — readable diff renderer + scrollable panel** — the diff view used to dump the raw unified patch into a single `<pre>` (Unified) or two collapsed-context panes (Split), so add/remove rows looked identical and you couldn't tell which line changed. Diff is now parsed line-by-line and rendered as a structured grid: per-row line numbers (old + new in Unified, side-by-side in Split), a sign column, and color-coded backgrounds (green for adds, red for dels, accent for hunk headers). Hunk headers come from `@@ -a,b +c,d @@` so the line numbers stay accurate even for diffs that skip the file header. Split mode pairs consecutive `-`/`+` runs so changed lines line up across columns. Below 600px the Split pane collapses to a single column so it stays readable in narrow docks.
- **Console Git Inspector — fix overflow when expanding tall commit rows** — clicking a commit at the bottom of the Log used to expand the file list past the panel's bounds with no way to scroll, so the action row got cut off. The panel is now a flex column where the header / banners / tab strip are pinned and only the active tab body scrolls. Diff blocks gain their own `max-height: 480px` so the tab body never grows unbounded inside the dock.

## [0.31.156] - 2026-05-04

### Fixed

- **Console Git Inspector — commit-file click now renders diff on a clean working tree** — clicking a file inside an expanded Log commit row would silently land on an empty Files tab whenever the working tree was clean. The diff section was nested under the `files.length === 0` else-branch (introduced in P2 of #692), so the "Working tree clean." placeholder swallowed the entire diff view including any pending commit-mode diff. The diff section is now rendered as a sibling of the file list and shows whenever a diff is loaded, currently loading, or a commit-mode source is selected — independent of whether the worktree has changes.

## [0.31.155] - 2026-05-04

### Added

- **Console Git Inspector — checkout commit + worktree add/remove via approvals (P3 of #692, closes #692)** — three new mutation actions plug into the existing approval workflow: `checkout_commit` (`git checkout --detach <hash>`, optionally `-b <new>`), `worktree_add` (`git worktree add [-b <new>] <path> [<branch>]`), and `worktree_remove` (`git worktree remove <path>`). Detached checkouts and worktree removes are flagged `destructive` so the approval UI can warn before applying. The Log tab gains a per-commit input + Checkout button (red "detached" variant flips to a safe "Checkout as branch" once a name is entered). The Worktrees tab gains an Add form (path + optional existing/new branch) and per-row Remove buttons (current and bare worktrees omit the action). Backend additions (`internal/git/client.go`, `internal/ops/git_mutation.go`): `MutationCheckoutCommit / MutationWorktreeAdd / MutationWorktreeRemove`, `MutationOptions.Hash / WorktreePath / NewBranch`, plus matching `GitMutationPlan` fields and `Command` strings. Audit details now include `hash / worktree_path / new_branch` so the trail captures what was actually queued.

## [0.31.154] - 2026-05-04

### Added

- **Console Git Inspector — commit details, file diffs, worktree listing (P2 of #692)** — Log entries are now expandable: clicking a commit row fetches the new `GET /v1/git/commit?hash=` endpoint and shows the commit body plus its changed files with `+adds / −dels` per file. Clicking a file in that list opens the diff for that path at that commit (the existing Diff endpoint now accepts a `hash` query param and shells out to `git show --format=`). A new `Worktrees` tab calls `GET /v1/git/worktrees` (parsing `git worktree list --porcelain -z`) and shows each worktree's path, branch, HEAD, and any `detached / locked / prunable / bare` flags, with the current worktree highlighted. Backend additions (`internal/git/client.go`): `Client.CommitDetail`, `Client.Worktrees`, `DiffOptions.Hash`, plus parsers for `diff-tree --name-status -z` + `--numstat -z` (renames preserved, binary detected, initial commits handled via `--root`). All read-only — no new mutations; checkout / worktree add / remove still land in P3.

## [0.31.153] - 2026-05-04

### Changed

- **Console Git Inspector — layout & UX refactor (P1 of #692)** — the chat Git panel was a single long-scrolling column where every section (status / files / diff / branches / log) rendered at once, and the 5-column repo-summary grid forced the ROOT path to wrap one character per line in a narrow dock. The panel is now reorganized into a tab strip — `Status` / `Files` / `Branches` / `Log` — with a compact header that inlines branch · HEAD · Δ/S/U counts, dropping the bulky summary cards. The Files tab keeps the file list + diff together (most common pairing) and adds a Unified / Split toggle for the diff view (Unified by default; Split collapses to a single column under 600px). Status meta uses `repeat(auto-fit, minmax(140px, 1fr))` so cards reflow instead of stretching. No backend or API changes — read-only commit details, worktree listing, checkout, and worktree mutations land in P2/P3.

## [0.31.152] - 2026-05-04

### Fixed

- **Console terminal — survives dock zone moves without restarting** (#667) — dragging the integrated terminal between dock zones (left / right / bottom / fullscreen) used to unmount and remount `TerminalTabs`, which closed the WebSocket and tore down the running shell along with its scrollback. The terminal panel is now rendered from a single, stable parent at the chat-layout root with a `data-zone` attribute; CSS picks the matching `grid-area` (or fullscreen overlay positioning) per zone, so xterm + the PTY survive zone changes intact. The regular dock-pane wrapper is suppressed for whichever zone currently hosts the terminal to avoid duplicate panes; resizers stay on so the active pane can still be resized.

## [0.31.151] - 2026-05-04

### Added

- **Console terminal — font picker + larger default size** (#686) — added an `Aa` toolbar button next to `Find` that opens an inline settings panel with a font-family dropdown (JetBrains Mono / SF Mono / Consolas / Cascadia Code / Fira Code / system default), a font-size range slider (8–24), and a Reset button. Each preset's CSS string carries a system-monospace fallback so unavailable fonts degrade gracefully without breaking xterm's monospace assumption. Selections persist via `tars.terminal.fontFamily` / `tars.terminal.fontSize` in localStorage; existing Cmd/Ctrl +/-/0 zoom shortcuts continue to work and stay in sync with the slider.

### Changed

- **Console terminal — bumped default font size from 12px → 14px** (#686) for readability on hi-DPI panels.

### Fixed

- **Console terminal — refit after web fonts settle** (#686) — JetBrains Mono is loaded as a webfont, so xterm's first glyph-metric measurement could land on the fallback and produce uneven character spacing until the next resize. After mount we now await `document.fonts.ready` and re-fit + refresh, bringing xterm's metrics back in sync once the real font is available.

## [0.31.150] - 2026-05-04

### Fixed

- **Console terminal — context menu clamps to the frame edge** (#669) — right-clicking near the bottom or right edge of the integrated terminal used to render a menu that extended past the visible area, hiding "Clear" / "Save buffer". After the menu mounts we now measure its size and clamp `menuX`/`menuY` so it stays inside the terminal-frame wrap with a small margin.

## [0.31.149] - 2026-05-04

### Fixed

- **Console terminal — Esc closes the right-click context menu** (#668) — when the integrated terminal had focus, pressing Esc with the context menu open used to forward an ESC byte to the shell and leave the menu open. The custom xterm key handler now swallows Escape and dismisses the menu before xterm sees it. Clicking outside the menu (the existing overlay) still works as a secondary dismissal path.

## [0.31.148] - 2026-05-04

### Fixed

- **Onboarding wizard — Gemini base_url 404** (#671) — `defaultBaseURLForKind` in the wizard now returns the full backend-canonical paths (`/v1beta/openai` for `gemini`, `/v1beta` for `gemini-native`) instead of the bare host. Previously every chat/model call after a wizard-driven Gemini setup failed with `gemini status 404` and an empty payload. Added a regression test that pins both URLs to the backend `llmdefaults` constants. Existing users whose config was written by the broken wizard need to either re-run the wizard with `?reentry=1` and Apply, or edit the `gemini` provider's `base_url` directly in Providers.

## [0.31.147] - 2026-05-04

### Changed

- **Console chat — full i18n coverage** — extracted all hardcoded English strings in the chat surface (`Chat.svelte`, `ChatPanel.svelte`, `ChatMessageItem.svelte`, `SessionSidebar.svelte`) into the `chat.*` and `sessions.*` translation namespaces. Covers status strip (pulse ticks / last tick / unread), dock panel buttons + tooltips, session header actions (rename / AI title / compact / copy / download / extract skill / delete), plan strip (label / open title / progress aria / active task tooltip), tier recommendation card, mention menu, drop overlay, message roles + usage badge + copy/fork buttons, sidebar search/filter/sort, relative-time formatter, and all error/feedback toasts. Korean translations added for every new key.

## [0.31.146] - 2026-05-04

### Added

- **Run ↔ Task linkage + live "currently working on" indicator** (#679) — when an agentruntime run is spawned with a `task_id`, that ID is now preserved on the resulting `Run` record (`Run.TaskID`) so external clients can correlate run state with the task that triggered it. The session-side `Task.RunID` field complements the link in the other direction. Wired through `SpawnRequest.TaskID` → `Runtime.Spawn()` → `Run.TaskID` and exposed on the `POST /v1/agentruntime/runs` body.
- **Chat plan strip — active task title** — `summarizeTasks()` now surfaces the title of the first in-progress task as `active_task_title`. The chat plan strip renders it next to the goal with a small pulsing dot so the user can see at a glance which task the session is actively working on.

## [0.31.145] - 2026-05-04

### Added

- **Pulse — goal-driven plan auto-continue** (#680) — when a chat session's plan transitions to `completed` and the new `Plan.AutoContinueEnabled` flag is set, pulse can run one chat turn that asks the LLM to either declare the goal achieved (terminating the loop by clearing the flag) or propose a follow-up plan. The cap on iterations is enforced via the automation audit log over a 24-hour rolling window so it survives plan replacement when the LLM proposes a new plan to keep working.
  - New signal kind `auto_continue_goal` in `internal/pulse/signal_auto_continue_goal.go` and matching autofix `auto_continue_goal_plan` in `internal/pulse/autofix/`.
  - **Hard safety bounds**: per-plan `AutoContinueMaxIterations` (default 5, hard cap 10), `AutoContinueIterationWindow` (24 h), session-level escalation when the cap trips → `AutoContinueEnabled` is automatically cleared so detection cannot re-fire on every pulse tick.
  - **Termination semantics**: the LLM is instructed to flip `auto_continue_enabled` to `false` when the goal is reached. The controller re-reads the plan after each turn and classifies the outcome as `goal_completed`, `next_plan`, or `no_change` (no clean decision — re-attempt next tick up to the cap, then escalate).
  - **Opt-in**: gated by both `SessionAutomationConsent.AutoResumeEnabled` (existing per-session consent) and the global `pulse.allowed_autofixes` allow-list. Not in the default allow-list.
  - **Out of scope (deferred)**: `TaskContract.VerificationCommands` execution (currently still LLM-facing metadata only), per-goal token budget guard, frontend toggle UI, plan-repetition detector. Tracked in #680 follow-ups.

## [0.31.144] - 2026-05-04

### Added

- **Pulse — auto-resume halted chats** (#678) — pulse now detects chat sessions whose last activity is a halted turn (a tool error with no follow-up assistant message, or a user message the LLM never finished responding to) and can retry them via a new `auto_resume_failed_chat` autofix. This complements the existing `auto_continue_chat` (which only handles "stalled chat awaiting a user answer").
  - New signal kind `failed_chat` with two failure shapes: `tool_error` and `no_response`. Detection lives in `internal/pulse/signal_failed_chat.go` and reads from the same `ChatSessionSource` the stalled-chat detector uses.
  - **Side-effect-aware**: candidates whose failing tool matches `tool.IsHighRiskToolName` (exec, process, write_*, edit_*, apply_patch, workspace) are marked `block_reason="high_risk_failure"` and surfaced for human attention only — pulse never auto-retries a turn whose last action could already have mutated state.
  - Reuses the existing `sessionAutoResumeController` for transcript injection + agent loop; the retry prompt is failure-kind specific and asks the model to inspect the error before re-running.
  - Audit trail uses a separate action name (`auto_resume_failed_chat`) so the per-session retry counter is independent of the question-resume counter. Same 30-minute escalation window and 3-retry cap as the existing autofix.
  - Opt-in via existing `SessionAutomationConsent.AutoResumeEnabled` and the global `pulse.allowed_autofixes` allow-list — not in the default allow-list.
- **`tool.IsHighRiskToolName`** — promoted from a private helper in `tarsserver` so pulse can share the same risk classification used at chat policy enforcement time.

## [0.31.143] - 2026-05-04

### Fixed

- **Console chat — re-entry & background sync** (#677) — three frontend gaps that left the chat view stale after navigating away or backgrounding the tab:
  - `ChatPanel` only refreshed on `category === 'cron'` events, so pulse-driven auto-resumes (which emit `category: "pulse"` with the session id) never triggered a transcript reload. The listener now matches by `session_id` regardless of category.
  - `document.visibilitychange` is now wired up: returning to a backgrounded chat tab forces a transcript reload so any messages written while the tab was throttled or the SSE connection paused are visible immediately.
  - `lib/api.ts` `ensureStream()` now reconnects automatically when `EventSource` reaches `CLOSED` (capped exponential backoff 1s → 30s), and `streamEvents()` exposes a new `onReopen` callback that fires after a successful reconnect. `ChatPanel` uses it to backfill the transcript so events lost during the gap are recovered without a page reload.

## [0.31.142] - 2026-05-04

### Fixed

- **Console — right dock minimum width** — bumped the right dock's minimum resizable width from 260px to 320px (matching the default size). At 260px the Tasks/Git panel cards would squash their right-side controls (status badge, "+ Evidence") and leave the title column too narrow for CJK text, causing per-character vertical wrapping. The clamp is enforced via `dockSizeLimits` in `lib/dock/layout.ts` and re-applied to persisted layouts on load via `normalizeDockLayout`. Mobile (<900px) is unaffected — docks already render as fullscreen overlays via the existing media query.

## [0.31.141] - 2026-05-04

### Fixed

- **Onboarding wizard — Channels section** — disabling the Telegram channel now also clears `channels_telegram_polling_enabled`, so users who arrive in the section with polling=true prefilled from disk can actually save the section after turning Telegram off. The polling checkbox only renders while the channel is on, so the previous behavior trapped users behind the "polling requires the Telegram channel to be enabled" validator with no UI affordance to flip polling back. `channelsFromConfigValues` now also normalizes inconsistent on-disk state (channel=false + polling=true) on load.

## [0.31.140] - 2026-05-04

### Added

- **Onboarding wizard expansion** — the setup wizard is now a section-router shell with **Quick** vs **Full** modes. Quick keeps the original LLM-only path (Provider → Tiers → Review → Complete); Full adds three new optional sections between Tiers and Review:
  - **Tools & Permissions** — toggle `web_search` / `web_fetch`, edit the private-host allowlist (newline-separated textarea), and gate the high-risk-user permission with a strong warning.
  - **Integrations** — API keys for external augmentations (web search provider key + memory embedding provider/key/model/base URL/dimensions).
  - **Channels** — Telegram (enable + bot token + polling) and webhook toggle, with client-side guards (polling requires bot token + channel enable).
- **Per-section save** — each optional section patches only its own keys via `buildSectionPayload`, so editing Channels never disturbs Tools. Sections can be skipped without writing.
- **Deep-link reentry** — `/console/onboarding?section=<id>` opens the wizard directly on a given section. Optional-section deep-links fall back to the Provider step when no provider is configured.
- **Completion matrix** — the new `OnboardingComplete.svelte` shows ✓/✗/— per capability (LLM provider, tier bindings, web_search, web_fetch, memory embeddings, telegram, webhook) with jump-back links to each section, and surfaces a "restart required to activate Telegram/Webhook" notice when those workers were saved.
- **Setup status capability flags** — `GET /v1/setup/status` now returns a `capabilities` block (`tools_configured`, `integrations_configured`, `channels_configured`, plus per-capability booleans) so the wizard's matrix avoids refetching the schema. Sensitive values are not exposed (only "set" / "not set" booleans).

## [0.31.139] - 2026-05-04

### Fixed

- **Config wizard / provider editor** — provider rename and delete in the onboarding wizard or the Settings provider editor now actually take effect on disk. `PatchYAML` previously preserved any `llm_providers` alias not in the patch, so `kimi → moonshot` rename left both aliases on disk and provider deletion was a no-op. The merge is now alias-replace (drop aliases missing from the patch) with per-field merge inside each alias (api_key omission still preserved). The wizard now sends the full provider map on save instead of only the edited alias, so non-edited providers flow through the alias-replace cleanly.
- **Config wizard step 1 → step 2** — switching provider kind (e.g. `kimi → anthropic`) now clears tier model entries because the previous IDs (`kimi-k2.6` vs `claude-haiku-4-5`) are kind-specific. `base_url` is also re-seeded to the new kind's canonical default when it matched the previous kind's default; user-customized URLs are preserved.
- **Config wizard alias rename** — renaming a provider alias in step 1 now propagates to tier bindings that referenced the old alias (instead of only filling empty entries), and the review step shows a notice that the old alias will be dropped when saved.
- **Settings provider editor** — switching a provider's kind now re-seeds `auth_mode` (to a kind-valid option), `base_url` (to the new kind's default when the previous URL was the old default), and clears `oauth_provider`. Renaming an alias also rebinds any tier currently pointing at the old alias, so saving doesn't leave orphan tier references.

## [0.31.138] - 2026-05-04

### Changed

- **Console chat** — moved the LLM inference status (phase label, elapsed timer, step progress, KR/EN toggle) from the bottom action row into the empty `assistant` bubble that appears while the model is thinking. The bubble previously rendered only `…`; the form-actions row now keeps just the Stop button. Status disappears as soon as the first response token arrives. New `ChatStreamingStatus.svelte` is reused via a `streamingStatus` prop on `ChatMessageItem`.

## [0.31.137] - 2026-05-03

### Fixed

- **Integrated terminal tabs** — terminal area collapsed to a single row or grew to ~24,000 px (depending on layout phase), making the shell unusable. The dock panel body uses `display: block`, so `flex: 1` on `.terminal-tabs` had no effect and the WebGL canvas was sized against an unbounded container. Added `height: 100%` so the tabs container resolves against the dock body's flex-derived height.
- **Integrated terminal** — moved the WebGL renderer addon load to after the first `fit()` and call `terminal.refresh()` once the renderer is attached, so the canvas adopts the correct dimensions even when a tab mounts via a `display: none → flex` transition. Also refresh on `visible` change so a re-activated tab always repaints from the latest buffer state.

## [0.31.136] - 2026-05-03

### Fixed

- **Integrated terminal tabs** — first tab rendered as a single black row because the inactive `.tab-pane` panes used `position: absolute` and the resulting layout collapsed the active pane's measured height. Replaced the absolute-stacking with `display: none` / `display: flex` toggling; the existing `visible` `$effect` already refits the terminal when a tab is reactivated.
- **Integrated terminal tabs** — the `+` button on the tab strip silently re-activated the existing tab instead of opening a new shell because `addTerminalTab` routed through the same path that de-duplicates by `cwd`+`label`. Split the handler so `+` always appends a fresh tab.

## [0.31.135] - 2026-05-03

### Fixed

- **Integrated terminal** — `effect_update_depth_exceeded` crash when a terminal tab opened inside `TerminalTabs`. The status-emitting `$effect` in `IntegratedTerminal` was tracking the parent's `onStatusChange` callback as a dependency; each `statuses` write recreated the inline arrow, retriggering the effect. Now the callback is invoked through `untrack` so only the data fields drive re-runs.

## [0.31.134] - 2026-05-03

### Added

- **Integrated terminal** — multi-tab dock (#663 Phase 4, closes the epic). The terminal panel now renders a tab strip; each "Open shell" adds a new tab (or activates an existing one for the same `cwd`/label combination). Tabs run independent `xterm` + WebSocket sessions in parallel without losing scrollback. A `+` button on the strip opens another shell in the active tab's directory; closing the last tab closes the panel.

### Changed

- **Integrated terminal** — when embedded in the tab strip, the per-terminal header is compact (label/dot/Close hidden — the tab pill owns those). The Find button stays so search is one click away from any active tab.

## [0.31.133] - 2026-05-03

### Added

- **Integrated terminal** — right-click context menu with Copy / Paste / Clear / Save buffer (`@xterm/addon-serialize`); the saved file is timestamped per-session and preserves ANSI codes (#663 Phase 3).
- **Integrated terminal** — font-size shortcuts (`⌘=` / `⌘-` / `⌘0`, or `Ctrl+=` / `Ctrl+-` / `Ctrl+0`) clamped to 8–24 px, persisted in `localStorage` under `tars.terminal.fontSize`.
- **Integrated terminal** — `⌘K` / `Ctrl+Shift+K` clears the buffer and scrolls to bottom.
- **Integrated terminal** — bell flash animation on the connection-status dot when the shell rings the BEL character.

## [0.31.132] - 2026-05-03

### Added

- **Integrated terminal** — clickable URLs (`@xterm/addon-web-links`), in-terminal search bar with case/regex toggles (`@xterm/addon-search`), WebGL renderer with DOM fallback, and Unicode 11 width handling for CJK/emoji glyphs (#663 Phase 1+2).
- **Integrated terminal** — explicit clipboard shortcuts: `⌘C` / `Ctrl+Shift+C` to copy selection, `⌘V` / `Ctrl+Shift+V` to paste, `⌘F` / `Ctrl+Shift+F` to open search; right-click selects word.
- **Integrated terminal** — clickable status indicator that reconnects the WebSocket when the session is `Disconnected` or `Exited`.

### Changed

- **Integrated terminal** — brighter selection background (`#a45a1f`) and stronger mono font fallback chain so dragged text is visibly highlighted across platforms.

## [0.31.131] - 2026-05-03

### Added

- **Prior Context panel** — debounced auto-refresh as the user types (700ms after typing stops), so the preview always reflects the current draft without a manual click.
- **Prior Context panel** — empty-query fallback that surfaces recent experience entries / `MEMORY.md` lines / daily logs when no draft is present, with a banner explaining the live LLM prompt does not actually carry these.
- **Prior Context panel** — "Below threshold" collapsible section that shows score-filtered candidates (1..99) so users can understand why a query did not recall anything.

### Changed

- **Tasks panel** — introduced a Tasks / Contract / Evidence tab structure. The Contract tab inherits the form/approval flow that previously lived in a separate top-bar panel; the Evidence tab aggregates verification artifacts across all tasks.
- **Top toolbar** — removed the standalone Contract toggle. Contract editing now lives inside the Tasks panel, which already holds the plan it scopes.

## [0.31.130] - 2026-05-03

### Added

- Added localized, phase-aware live chat status feedback in the Chat panel while streaming: status labels, elapsed timer, tool-aware progress steps, and animated activity dots.

### Fixed

- Replaced static "..." streaming status text with explicit phase-aware messaging and consistent status state updates.

## [0.31.129] - 2026-05-03

### Added

- Added provider-aware model loading for LLM tier editing so the model field can be selected from that provider's model list.
- Added quick-start/view-mode parity so the field action buttons (Save/Discard) stay visible in quick start mode when there are pending changes.

### Fixed

- Fixed `/v1/models` provider lookup behavior to support `provider_alias` scoped queries and fall back to a warninged empty response on permission errors, instead of returning a 500.
- Fixed LLM history reconstruction so trailing unmatched tool outputs and stale tool-call metadata are no longer included in outbound chat payloads.

## [0.31.128] - 2026-05-02

### Fixed

- Fixed Kimi-compatible tool-calling request generation for thinking-enabled calls by avoiding `tool_choice=required` in OpenAI-compatible compatibility mode. `required` now maps to a direct tool choice when only one tool is available, and falls back to `auto` when multiple tools are passed.

## [0.31.127] - 2026-05-02

### Added

- Added Channels page (`/console/channels`) for Telegram pairing management: approve pairing codes, view pending/allowed users, and revoke access.
- Added `channels` navigation item to the Operate group in the console sidebar with i18n support (EN/KO).

### Fixed

- Fixed Config sensitive-field editing bug where fields like `telegram_bot_token` could not be edited in Fields or Quick Start views. Sensitive fields now render as password inputs and are always masked in display.

## [0.31.126] - 2026-05-02

### Fixed

- Fixed Kimi tool-calling payload handling for `openai_compat_client` so stale or orphaned `tool` role messages are dropped and only the matched latest tool result for each call is sent.
- Added tighter validation/sanitation for Kimi tool message IDs and tool-call metadata in request conversion.
- Added regression tests covering omitted `service_tier`/`reasoning_effort`, `reasoning_content` propagation, orphan/stale tool filtering, and trimmed tool-call IDs.

## [0.31.125] - 2026-05-02

### Added

- Added `kimi` as a first-class LLM provider kind for OpenAI-compatible usage, including `KIMI_API_KEY`-based environment fallback and default Moonshot base URL wiring.
- Added Kimi provider coverage to provider selection docs and live-provider API metadata so `/v1/providers` reports `kimi` with model-listing support.

## [0.31.124] - 2026-05-02

### Added

- Added a structured Console Settings editor for `llm.providers` so each provider can be edited as a card with alias, kind, auth mode, OAuth provider, base URL, API key, and service tier inputs instead of raw JSON.
- Added per-provider API key reveal toggle and Add/Remove provider controls in the new editor, mirroring the existing LLM tier editor flow.

### Tests

- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`

## [0.31.123] - 2026-05-01

### Added

- Added `POST /v1/agentruntime/subagents/recommendations` to analyze recent completed Agent Runtime runs and suggest reusable workspace `AGENT.md` profile drafts.
- Added recommendation provenance on subagent drafts so approved profiles preserve source run IDs, run metadata, and observed prompt context.
- Added Console Subagents controls for generating profile recommendations from recent runs, reviewing each recommended draft, and saving it through the existing approval flow.

### Documentation

- README and the Agent Runtime tutorial now describe run-derived subagent profile recommendations.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./internal/tarsserver -run TestAgentRuntimeSubagentsAPIHandler_RecommendsProfilesFromRecentRuns`

### Closed

- Closes #594.

## [0.31.122] - 2026-05-01

### Added

- Added Agent Runtime run checkpoints for prompt dispatch and failure snapshots so failed runs keep restartable state.
- Added `POST /v1/agentruntime/runs/{run_id}/restart` to start a derived retry from a checkpoint with optional agent, tier, provider/model, and prompt adjustment overrides.
- Added restart provenance fields on runs, including source run, source checkpoint, attempt number, and restart reason.
- Added Console Agent Runtime controls for restarting failed runs from checkpoints and navigating to the derived retry run.

### Documentation

- README and the Agent Runtime tutorial now describe failed-run checkpoint restart workflows.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./internal/agentruntime -run TestRuntimeRestartFromCheckpointSpawnsDerivedRunWithOverrides`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/tarsserver -run TestAgentRunsAPIHandler_RestartFromCheckpoint`

### Closed

- Closes #593.

## [0.31.121] - 2026-05-01

### Added

- Added `subagents_run` compare mode for 2-3 read-only subagents inspecting the same prompt independently.
- Added task-level `agent` selection for `subagents_run`, while preserving top-level agent fallback and existing safety validation.
- Added compare-mode results with side-by-side outputs, common findings, conflict candidates, sourced evidence snippets, and direct run links in Console Chat.

### Documentation

- README and the Agent Runtime tutorial now describe compare-mode subagent workflows.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./internal/tool -run 'TestSubagentsRunTool_CompareMode|TestSubagentsRunTool_.*ConsensusSchema'`
- `cd frontend/console && node --experimental-strip-types --test tests/subagentProgress.test.ts`

### Closed

- Closes #592.

## [0.31.120] - 2026-05-01

### Added

- Added global and per-session TARS style controls for directness, humor, caution, and autonomy.
- Added `/v1/admin/sessions/{id}/style` for reading effective style defaults and saving normalized session overrides.
- Added chat prompt wiring so style controls affect response tone, verification posture, and follow-through while autonomy remains bounded by explicit session consent and approval policy.
- Added a Console Session Config Style tab with sliders, default-value context, and concise behavior previews.

### Documentation

- README, config examples, and chat/config tutorials now describe session style controls and `runtime.style.*_default` settings.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./internal/session -run 'TestStoreForkFromMessageCopiesTranscriptPrefixAndState|TestStoreSetStyleControl_NormalizesSliderScores'`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/config -run 'TestLoad_SessionStyleDefaultFields|TestApplyDefaults_ClampsSessionStyleDefaultFields'`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/tarsserver -run 'TestSessionStylePromptLimitsAutonomyByConsent|TestEffectiveSessionStyleUsesSessionOverrides|TestSessionAPI_StyleControlRoundTrip'`
- `cd frontend/console && node --experimental-strip-types --test tests/sessionStyleControl.test.ts`

### Closed

- Closes #591.

## [0.31.119] - 2026-05-01

### Added

- Added first-turn cost/quality tier recommendations for Console Chat so TARS can suggest heavy, standard, or light before the first expensive LLM call.
- Added chat request support for accepted or overridden tier recommendations, explicit tier routing for the selected chat turn, and usage signal records with recommendation, chosen tier, provider/model, outcome, token usage, and estimated cost.
- Added Context HUD visibility for the chosen LLM tier and accepted/overridden recommendation path.

### Documentation

- README and the HTTP/SSE chat tutorial now describe first-turn tier recommendation and traceable selected-tier metadata.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./internal/llm -run TestRecommendTierForTaskClassifiesCommonWork`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/tarsserver -run 'TestResolveChatTierRecommendationFallsBackOnFirstTurn|TestResolveChatTierRecommendationCanDisableFallback|TestResolveChatClientForTierUsesExplicitTier'`
- `cd frontend/console && node --experimental-strip-types --test tests/tierRecommendation.test.ts`

### Closed

- Closes #590.

## [0.31.118] - 2026-05-01

### Added

- Expanded Settings config impact analysis with subsystem-level hints for LLM routing, Auth/API, Pulse, Reflection, Cron, Memory, Agent Runtime, Extensions, Tools, Channels, Usage, Compaction, Assistant, Logging, and Runtime fields.
- Added frontend fallback impact classification so pending config edits still show an affected subsystem even when a future field lacks explicit schema metadata.

### Documentation

- README and config-system tutorial docs now describe Settings impact previews as subsystem-aware before-save guidance.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./internal/config -run 'TestSchemaIncludesImpactHintsForHighSignalFields|TestSchemaImpactHintsCoverCoreSubsystems'`
- `cd frontend/console && node --experimental-strip-types --test tests/configImpactPreview.test.ts`
- `make console-build`
- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `GOCACHE=/tmp/tars-go-cache make test`
- `make security-scan`
- Browser smoke for `/console/config` pending-change subsystem impact preview and zero console errors

### Closed

- Closes #589.

## [0.31.117] - 2026-05-01

### Added

- Added a Chat session health badge and dockable Health panel with deterministic recommendations for long context, stale plans, broad high-risk permissions, noisy prior memory, and idle sessions.
- Added actionable health recommendations that jump to Compact, Tasks, Config, Prior Context, Skill Inbox, or the chat transcript review path.

### Documentation

- README and console tutorial docs now describe session health recommendations in the Chat workspace surface.

### Tests

- `cd frontend/console && node --experimental-strip-types --test tests/sessionHealth.test.ts`
- `make console-build`
- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `GOCACHE=/tmp/tars-go-cache make test`
- `make security-scan`
- `git diff --check`
- Browser smoke for `/console/chat/{session}` Session Health critical badge, Health recommendation panel, Open Tasks action, and zero console errors

### Closed

- Closes #588.

## [0.31.116] - 2026-05-01

### Added

- Added Pulse incident cards that turn recent watchdog signals into actionable summaries with likely cause, evidence, severity, recommended action, and safe navigation/re-check buttons.
- Added deterministic incident-card mapping for cron failures, stuck Agent Runtime runs, disk pressure, Telegram delivery failures, reflection failures, stalled chats, and Pulse tick errors.

### Documentation

- README and realtime tutorial docs now describe Pulse incident cards as the actionable layer on top of raw watchdog signals.

### Tests

- `make console-build`
- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `GOCACHE=/tmp/tars-go-cache make test`
- `make security-scan`
- `git diff --check`
- Browser smoke for `/console/pulse` incident cards with mocked Pulse status, affected-page navigation, and zero console errors

### Closed

- Closes #587.

## [0.31.115] - 2026-05-01

### Added

- Added a Console permission change preview for per-session tool, group, skill, and MCP policy changes.
- Added deterministic permission impact summaries with low/medium/high risk labels, affected tool groups, high-risk tool detection, and shell/files/git/network capability chips before saving session overrides.

### Documentation

- README and human-in-the-loop docs now describe session policy previews as the review step before applying tool and skill permission changes.

### Tests

- `make console-build`
- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `GOCACHE=/tmp/tars-go-cache make test`
- `make security-scan`
- `git diff --check`
- Browser smoke for `/console/chat/{session}` Session Config permission previews, high-risk shell capability display, Apply persistence, and zero console errors

### Closed

- Closes #586.

## [0.31.114] - 2026-05-01

### Added

- Added Pulse `stalled_chat` detection for active sessions whose latest assistant turn is waiting on user input.
- Added the `auto_continue_chat` Pulse autofix, gated by session-scoped auto-resume consent, allowed resume modes, high-risk question blocking, and a 3-resumes-per-30-minutes escalation cap.
- Added session automation consent fields for `auto_resume_enabled`, `auto_resume_after_minutes`, and `allowed_resume_modes`.
- Added Console controls for auto-resume delay and allowed continuation modes.

### Documentation

- README and human-in-the-loop docs now describe session-scoped stalled-chat auto-resume and the `auto_continue_chat` allowlist entry.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./internal/session`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/pulse ./internal/pulse/autofix`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/tarsserver -run 'TestSessionAutoResumeController'`
- `make console-build`
- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `GOCACHE=/tmp/tars-go-cache make test`
- `make security-scan`
- `git diff --check`
- Browser smoke for `/console/chat/{session}` session automation settings with auto-resume delay and mode controls

### Closed

- Closes #585.

## [0.31.113] - 2026-05-01

### Added

- Added Skill Hub domain pack registry metadata with skill, plugin, and MCP dependencies.
- Added pack install planning that shows package contents and install/update/skip actions before applying.
- Added `tars pack search`, `tars pack info`, and reviewed `tars pack install <name>` with `--yes` for non-interactive approval.
- Added pack install execution that reuses the existing sandbox-validated skill, plugin, and MCP installers for each pack member.

### Documentation

- README and Skill Hub tutorial now document domain packs and `tars pack install`.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./cmd/tars ./internal/skillhub`
- `GOCACHE=/tmp/tars-go-cache go run ./cmd/tars pack info github-maintainer-pack`
- `GOCACHE=/tmp/tars-go-cache go run ./cmd/tars pack install github-maintainer-pack --workspace-dir <tmp> --yes`
- `GOCACHE=/tmp/tars-go-cache make test`
- `make security-scan`
- `git diff --check`

### Closed

- Closes #583.

## [0.31.112] - 2026-05-01

### Added

- Added Skill Hub quality metadata parsing for skills, plugins, and MCP packages.
- Added Extensions Hub quality score badges and install-time trust signals for last update, tests, required tools, permissions, companion CLI presence, and install count.

### Documentation

- README and Skill Hub tutorial now document registry quality metadata and Extensions Hub trust signals.

### Tests

- `make console-build`
- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/skillhub ./internal/tarsserver`
- `GOCACHE=/tmp/tars-go-cache make test`
- `make security-scan`
- `git diff --check`
- Browser smoke for `/console/extensions` Hub quality score and trust signal rendering with a mock API

### Closed

- Closes #582.

## [0.31.111] - 2026-05-01

### Added

- Added sandbox validation for Skill Hub plugin installs and updates before writing to `workspace/plugins/<name>`.
- Added sandbox validation for Skill Hub MCP installs and updates before writing to `workspace/mcp-servers/<name>`.
- Added plugin manifest diagnostics, plugin-declared MCP gating checks, MCP manifest validation, and stdio/remote MCP smoke checks to install sandbox reports.
- Added generic extension sandbox report metadata so the Extensions console can render skill, plugin, and MCP install reports.

### Changed

- Hub install API responses now include sandbox reports for successful plugin and MCP installs, matching skill install behavior.
- Plugin and MCP install failures caused by sandbox validation return structured sandbox reports and leave the real workspace package directories untouched.

### Documentation

- README now documents sandbox-tested Skill Hub installs for skills, plugins, and MCP packages.

### Tests

- `make console-build`
- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `GOCACHE=/tmp/tars-go-cache go test ./cmd/tars ./internal/skillhub ./internal/tarsserver`
- `GOCACHE=/tmp/tars-go-cache make test`
- `make security-scan`
- `git diff --check`
- Browser smoke for `/console/extensions` Hub plugin and MCP installs rendering sandbox reports with a mock API

### Closed

- Closes #581.

## [0.31.110] - 2026-05-01

### Added

- Added Skill Extraction Inbox APIs for extracting reusable skill candidates from chat sessions.
- Added session transcript skill candidate detection with light-tier LLM extraction and deterministic fallback.
- Added reviewable skill extraction candidates with provenance, message range, repeated evidence, approve, and reject states.
- Added approval flow that saves accepted candidates as local `workspace/skills/<name>/` drafts using the existing Skill Creator scaffold.
- Added a dockable Chat Skill Inbox panel plus `/extract-skill` slash command for extracting from the active session.

### Documentation

- README now documents session-based skill extraction and local skill draft approval.

### Tests

- `make console-build`
- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/skill ./internal/tarsserver`
- `GOCACHE=/tmp/tars-go-cache make test`
- `make security-scan`
- `git diff --check`
- Browser smoke for `/console/chat/{session}` Skill Inbox extract, candidate review, approval, and local skill draft path rendering with a mock API

### Closed

- Closes #579.

## [0.31.109] - 2026-05-01

### Added

- Added approved Git mutation approvals for stage, unstage, discard, commit, and branch switch actions.
- Added `/v1/git/mutations` to queue Git mutation approval cards instead of mutating the workspace directly.
- Added Git Inspector controls for queueing approved mutations and Approvals page rendering for Git mutation cards.
- Added Git mutation automation audit records for success, failure, and blocked consent states.

### Changed

- Destructive Git discard actions are highlighted and cannot run silently; they require session Git mutation consent plus approval.

### Documentation

- README now documents approved Git mutations from Git Inspector through Approvals and Automation Audit.

### Tests

- `make console-build`
- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/git ./internal/ops ./internal/tarsserver`
- `GOCACHE=/tmp/tars-go-cache make test`
- `make security-scan`
- `git diff --check`
- Browser smoke for `/console/chat/{session}` Git Inspector mutation approval and `/console/approvals` Git mutation apply/audit with a mock API

### Closed

- Closes #572.

## [0.31.108] - 2026-05-01

### Added

- Added session-scoped automation consent settings for auto-resume, approved git mutations, and autonomous workspace mutations.
- Added durable automation audit entries with actor, action, reason, session, cwd, result, and timestamp metadata.
- Added `/v1/admin/sessions/{session_id}/automation-consent` and `/v1/ops/automation-audit` APIs.
- Added Console controls for session automation consent and an Automation Audit section on the Approvals page.

### Changed

- Session automation defaults remain conservative: no autonomous workspace mutation is allowed unless explicitly enabled for that session.

### Documentation

- README now documents session automation consent and the Automation Audit console surface.

### Tests

- `make console-build`
- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/session ./internal/ops ./internal/tarsserver`
- `GOCACHE=/tmp/tars-go-cache make test`
- `make security-scan`
- `git diff --check`
- Browser smoke for `/console/chat/{session}` session automation consent and `/console/approvals` Automation Audit with a mock API

### Closed

- Closes #584.

## [0.31.107] - 2026-05-01

### Added

- Added fork insight promotion APIs at `/v1/admin/sessions/{session_id}/promotions`.
- Added deterministic post-fork insight extraction for reviewable decision, preference, and procedure candidates.
- Added Lineage page controls for reviewing fork insights and queueing selected items into Memory Inbox.

### Changed

- Fork insight promotion preserves parent transcripts and routes reusable fork findings through the existing Memory Inbox approval flow.

### Documentation

- README now documents fork insight review and Memory Inbox promotion from the Lineage page.

### Tests

- `make console-build`
- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/session ./internal/tarsserver`
- `GOCACHE=/tmp/tars-go-cache make test`
- `make security-scan`
- `git diff --check`
- Browser smoke for `/console/sessions/graph` fork insight review, Memory Inbox queueing, and Inbox navigation with a mock API

### Closed

- Closes #570.

## [0.31.106] - 2026-05-01

### Added

- Added a Console session lineage graph at `/console/sessions/graph`.
- Added a session lineage row builder that renders root sessions before forked children with depth and fork metadata.
- Added fork point previews by resolving child `forked_from_message_id` values against the parent transcript history.

### Changed

- Console navigation now includes a dedicated Lineage entry for the session graph.

### Documentation

- README now documents the session lineage graph view alongside message-level session forking.

### Tests

- `make console-build`
- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `GOCACHE=/tmp/tars-go-cache make test`
- `make security-scan`
- `git diff --check`
- Browser smoke for `/console/sessions/graph` rendering and graph-node chat navigation with a mock API

### Closed

- Closes #569.

## [0.31.105] - 2026-05-01

### Added

- Added session forking from a transcript message, creating a child session with transcript history copied through the selected message.
- Added `/v1/admin/sessions/{session_id}/fork` to create forked sessions with lineage metadata.
- Added a Console chat message action for forking from a persisted transcript message and jumping into the new session.

### Changed

- Forked sessions now copy session state that should carry forward: tasks, tool/skill/MCP config, prompt override, work dirs, current dir, and compaction mode.

### Documentation

- README now documents message-level session forking as part of the Chat workflow.

### Tests

- `make console-build`
- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/session ./internal/tarsserver`
- `GOCACHE=/tmp/tars-go-cache make test`
- `make security-scan`
- `git diff --check`
- Browser smoke for `/console/chat/{session}` message fork action with a mock API

### Closed

- Closes #568.

## [0.31.104] - 2026-05-01

### Added

- Added first-class session lineage fields: `parent_session_id`, `root_session_id`, `forked_from_message_id`, `forked_from_index`, and `fork_reason`.
- Added stable transcript message IDs for newly appended or rewritten messages.
- Added deterministic read-time virtual IDs for legacy transcript messages that do not yet have persisted IDs.

### Changed

- Session API responses and Console session types now expose lineage and message ID fields.

### Documentation

- README now documents the session lineage and transcript message ID foundation for future fork and graph workflows.

### Tests

- `make console-build`
- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/session ./internal/tarsserver`
- `GOCACHE=/tmp/tars-go-cache make test`
- `make security-scan`
- `git diff --check`

### Closed

- Closes #567.

## [0.31.103] - 2026-05-01

### Added

- Added a Memory Inbox review queue so reflection-derived memory candidates are stored for approve/reject/merge review before entering durable recall.
- Added `/v1/memory/inbox` and `/v1/memory/inbox/review` APIs with provenance, similarity hints, and conflict hints.
- Added a Console Memory Inbox tab with candidate provenance, similar/conflicting memory hints, and review actions.

### Changed

- Nightly reflection now enqueues memory candidates instead of directly appending auto-derived experiences.

### Documentation

- README now documents review-before-store memory extraction in the Chat + Memory and Console Memory workflows.

### Tests

- `make console-build`
- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/memory ./internal/reflection ./internal/tarsserver`
- `GOCACHE=/tmp/tars-go-cache make test`
- `make security-scan`
- `git diff --check`
- Browser smoke for `/console/memory` Memory Inbox rendering and approve flow with a mock API

### Closed

- Closes #578.

## [0.31.102] - 2026-05-01

### Added

- Added skill install sandboxing so Skill Hub skill installs and skill updates materialize into a temporary workspace and run manifest/default smoke checks before touching the real workspace.
- Added `smoke_tests` skill frontmatter support for package-defined smoke commands.
- Hub install responses now include a readable skill sandbox report, and the Extensions console renders the latest sandbox pass/fail checks.

### Fixed

- Failed skill smoke tests no longer replace existing installed skill files or update `skillhub.json`.

### Documentation

- README now documents sandbox-smoke-tested Skill Hub installs in the Extensions workflow.

### Tests

- `make console-build`
- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/skillhub ./internal/skill ./internal/tarsserver`

### Closed

- Closes #580.

## [0.31.101] - 2026-05-01

### Added

- Added a read-only Git Inspector dock panel in Console Chat for coding sessions.
- Added `/v1/git/status`, `/v1/git/diff`, `/v1/git/log`, and `/v1/git/branches` APIs backed by a thin read-only `internal/git` wrapper.
- Git Inspector now detects the active session git workspace, shows branch, HEAD, remotes, staged and unstaged files, and renders selected file diffs with a side-by-side summary plus unified patch.

### Documentation

- README now documents the Chat Git Inspector panel and read-only git workspace inspection.

### Tests

- `make console-build`
- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/git ./internal/tarsserver -run 'TestClientStatusAndDiffAreReadOnly|TestGitAPIStatusAndDiffUseSessionCurrentDir|TestRegisterAPIRoutes_RegistersCoreRoutes'`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/git ./internal/tarsserver`
- `GOCACHE=/tmp/tars-go-cache make test`
- `make security-scan`
- `git diff --check`
- Browser smoke for `/console/chat/:session` Git Inspector rendering with a mock git workspace payload

### Closed

- Closes #571.

## [0.31.100] - 2026-05-01

### Added

- Added task evidence records so plan steps can keep durable verification proof such as test results, screenshots or images, log excerpts, PR links, release tags, and command output summaries.
- Added `tasks(action="evidence_add")` and `tasks(action="evidence_remove")` so agents and users can attach or remove evidence directly from session tasks.
- Added Console Chat task evidence cards and a read-only Contract evidence summary so verification proof remains visible after session reloads.
- Included task evidence in active task prompt injection and archived plan summaries so future turns can see what was already verified.

### Documentation

- README now documents evidence-backed Chat Tasks and Contract panels for active plan verification.

### Tests

- `make console-build`
- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/session -run TestSessionTasks_EvidencePersistsAndInjects`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/tool -run 'TestTasks_EvidenceAddAndRemove|TestTasks_EvidenceAddRejectsInvalidType'`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/prompt`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/session ./internal/tool ./internal/prompt ./internal/tarsserver`
- `GOCACHE=/tmp/tars-go-cache make test`
- `make security-scan`
- `git diff --check`
- Browser smoke for `/console/chat/:session` Tasks and Contract evidence rendering with a mock session payload

### Closed

- Closes #575.

## [0.31.99] - 2026-05-01

### Added

- Added Agent Runtime git diff timeline snapshots so completed runs can show which workspace files changed, including changes made through shell commands rather than file tools.
- Added per-run diff metadata with session, agent, plan flow/step, repo root, file status, additions, deletions, patch previews, and future Git Inspector targets.
- Added a Console Agent Runtime detail panel that groups captured file changes by run and links back to the owning Agent Runtime run.

### Documentation

- README now documents Agent Runtime diff timeline visibility for coding workflows.

### Tests

- `make console-build`
- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/agentruntime -run 'TestRuntimeCapturesGitDiffTimelineForShellStyleChanges|TestRuntimeSpawnAndWait|TestRuntimeCapturesFileToolCallSummaryAndEvent'`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/agentruntime`
- `GOCACHE=/tmp/tars-go-cache make test`
- `make security-scan`
- `git diff --check`
- Browser smoke for `/console/agentruntime/runs/:id` Diff Timeline rendering with a mock run payload

### Closed

- Closes #576.

## [0.31.98] - 2026-05-01

### Added

- Added session task contracts with explicit goal, scope, done criteria, verification commands, expected artifacts, and draft/approved status stored alongside active plan tasks.
- Added a dockable Console Chat Contract panel for reviewing, editing, saving, and approving the active session contract.
- Extended the `tasks` tool with `contract_update` and `contract_approve`, and taught `plan_set` to seed a task contract draft from the initial request.
- Included task contract details in compaction reinjection, archive summaries, and global active plan responses.

### Documentation

- README now documents the Chat Contract panel and task contract workflow.

### Tests

- `make console-build`
- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/prompt ./internal/tool ./internal/session ./internal/tarsserver`
- `GOCACHE=/tmp/tars-go-cache make test`
- `make security-scan`
- `git diff --check`
- Browser smoke for `/console/chat` Contract dock edit/approve flow

### Closed

- Closes #574.

## [0.31.97] - 2026-05-01

### Added

- Revamped Console Home into Mission Control with live active plan, cron job, Agent Runtime run, Pulse, Reflection, session, notification, and delivery overview cards.
- Added 30-second Mission Control polling so the home overview refreshes without opening individual console pages.
- Added deep links from Mission Control cards to Plans, Agent Runtime, Cron, Pulse, Reflection, Chat, Approvals, GitHub releases, and pull requests.

### Documentation

- README now describes `/console` as Mission Control for active work, automation, runtime health, and delivery status.

### Tests

- `make console-build`
- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `GOCACHE=/tmp/tars-go-cache make test`
- `make security-scan`
- `git diff --check`

### Closed

- Closes #577.

## [0.31.96] - 2026-05-01

### Added

- Added a Console Chat progress card for `subagents_run` so parallel subagent work shows running/completed/failed counts while the tool call is active.
- Added per-subagent run links in completed progress cards so users can jump directly into Agent Runtime run details.
- Added compact `subagents_run` status previews that omit prompt bodies while preserving titles, statuses, run IDs, summaries, and errors for chat rendering.

### Documentation

- README now documents the chat-visible parallel subagent progress card and Agent Runtime run links.

### Tests

- `make console-build`
- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `GOCACHE=/tmp/tars-go-cache make test`

### Closed

- Closes #573.

## [0.31.95] - 2026-05-01

### Changed

- Moved the integrated Console terminal out of the Files panel and into the Chat bottom dock.
- Files can now stay visible while the bottom-docked terminal remains open at the selected session workspace path.
- The integrated terminal now shrinks with dock split resize events instead of enforcing a fixed minimum frame height.

### Documentation

- README now documents that the Files shell opens in the bottom dock while the macOS Terminal fallback remains available.

### Tests

- `make console-build`
- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `GOCACHE=/tmp/tars-go-cache make test`
- `make security-scan`
- `git diff --check`
- Browser smoke: `http://127.0.0.1:43216/console/chat` opened Files, selected the active session, clicked Shell, and verified Files stayed visible while Terminal opened in the bottom dock with cwd label and input focus.

### Closed

- Closes #566.

## [0.31.94] - 2026-05-01

### Added

- Added a Console Chat Dock Manager foundation with left, right, bottom, and fullscreen zones for Sessions and Chat tool panels.
- Added drag resize support for side and bottom docks, plus localStorage persistence for panel placement and dock sizes.
- Added focused dock layout tests covering default placement, panel moves, invalid stored layouts, resize clamping, and serialization.

### Documentation

- README now documents Chat dock placement, resizing, fullscreen mode, and persisted layout behavior.

### Tests

- `make console-build`
- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `GOCACHE=/tmp/tars-go-cache make test`
- `make security-scan`
- Browser smoke: `http://127.0.0.1:43215/console/chat` opened Files in the right dock, moved it to the bottom dock, switched it to fullscreen, and verified persistence after reload.

### Closed

- Closes #565.

## [0.31.93] - 2026-05-01

### Documentation

- README now documents that the TARS name is an homage to TARS from *Interstellar*.
- Refreshed the public extension docs around the current skill-first model, plugin-declared MCP server opt-in, hub MCP packages, and removed built-in Go plugin/HTTP-route surfaces.
- Updated Getting Started, Contributing, and tutorials for the current provider pool, auth middleware admin paths, default console/API address, and Skill Hub package flow.

### Tests

- `git diff --check`
- stale docs token scan for removed extension/provider/KB/gateway references
- `GOCACHE=/tmp/tars-go-cache make test`
- `make security-scan`

### Closed

- Closes #563.

## [0.31.92] - 2026-05-01

### Fixed

- Fixed the Console Vite dev proxy so `/console` assets and HMR load from the mounted path without redirect loops or WebSocket 404s.
- Fixed the Console favicon reference so browsers request `/console/favicon.svg` instead of the unauthenticated root path.
- Fixed the MCP Server Creator draft action so invalid empty names are blocked client-side before a 400 API request is sent.
- Fixed narrow Console layouts so the sidebar status strip collapses before it can overlap main content.
- Fixed legacy workspace agent `tools_allow: [knowledge]` entries by aliasing them to the current `memory` tool and removing `knowledge` from the minimal default tool list.

### Documentation

- README now documents the Console dev proxy mount and the MCP Server Creator's client-side draft-name validation.

### Tests

- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `cd frontend/console && npm run build`
- `GOCACHE=/tmp/tars-go-cache go test ./...`
- Browser smoke: dev proxy at `http://127.0.0.1:43180/console/` with Vite HMR, `/console/favicon.svg`, MCP Creator disabled Draft state, and 496px/800px sidebar collapse verified.

### Closed

- Closes #557.
- Closes #558.
- Closes #559.
- Closes #560.
- Closes #561.

## [0.31.91] - 2026-05-01

### Added

- Added an always-visible Chat plan progress strip that shows the active plan goal, completed/total task count, and progress bar when a session has a plan.
- Added a shared Console task-progress helper so the Chat strip and Tasks panel use the same completed-over-total calculation.

### Documentation

- README now documents the Chat header plan progress strip.

### Tests

- `cd frontend/console && node --experimental-strip-types --test tests/taskProgress.test.ts tests/i18n.test.ts`
- `GOCACHE=/tmp/tars-go-cache make test`
- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `cd frontend/console && npm run build`
- `make vet`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`
- `make console-build`

### Closed

- Closes #393.

## [0.31.90] - 2026-05-01

### Added

- Added `GET /v1/admin/tasks?active=true` for recently updated active plans across sessions.
- Added `/console/tasks` as a global Plans page with session plan progress cards and direct chat-session navigation.
- Added Console sidebar navigation for Plans.

### Documentation

- README now documents the global Plans page and active-plan API surface.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./internal/session ./internal/tarsserver -run 'ListSessionsWithPlans|GlobalTasksAPI|RegisterAPIRoutes'`
- `cd frontend/console && node --experimental-strip-types --test tests/plansPage.test.ts tests/navGroups.test.ts tests/i18n.test.ts`
- `GOCACHE=/tmp/tars-go-cache make test`
- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `cd frontend/console && npm run build`
- `make vet`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`
- `make console-build`

### Closed

- Closes #394.

## [0.31.89] - 2026-05-01

### Added

- Added archived-plan listing from `MEMORY.md` notes prefixed with `[archived plan]`, including multiline note grouping and newest-first sorting.
- Added `GET /v1/admin/plans/archive` and `GET /v1/admin/sessions/:id/plans/archive` for global and session-scoped plan archive reads.
- Added a collapsible Past plans section to the Console Chat Tasks panel with read-only archived plan summaries.

### Changed

- Newly archived plan memory notes now include session ID metadata so session-scoped archive views can avoid mixing unrelated plans.

### Documentation

- README now documents the Tasks panel archive and global archive API surface.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./internal/memory ./internal/tarsserver -run 'ListMemoryNotesByPrefix|PlanArchiveAPI|RegisterAPIRoutes'`
- `cd frontend/console && node --experimental-strip-types --test tests/tasksArchive.test.ts tests/i18n.test.ts`
- `cd frontend/console && npm run check`
- `GOCACHE=/tmp/tars-go-cache make test`
- `cd frontend/console && npm test`
- `cd frontend/console && npm run build`
- `make vet`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`
- `make console-build`

### Closed

- Closes #395.

## [0.31.88] - 2026-05-01

### Added

- Mirrored `subagents_plan` output into the active session plan/tasks so staged subagent work appears in the Console Tasks panel.
- Mirrored `subagents_orchestrate` task lifecycle updates into session tasks, including `in_progress`, `completed`, and `cancelled` states with run summaries or error descriptions.

### Changed

- Chat tool registration now injects the active session store into staged subagent tools without changing existing standalone constructor call sites.

### Documentation

- README now documents that staged subagent tools update the session Tasks panel while they run.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./internal/tool`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/tarsserver -run 'ChatPipelineTools|ChatTool|SessionTasks|Tasks|Subagents'`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/tool ./internal/tarsserver`
- `GOCACHE=/tmp/tars-go-cache make test`
- `make vet`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`
- `make console-build`

### Closed

- Closes #396.

## [0.31.87] - 2026-05-01

### Added

- Added a Console Analytics page at `/console/analytics` with 7d/30d/90d usage period controls, summary cards, pure-SVG daily stacked token bars, model rows, and tool/skill call rows.
- Added `GET /v1/admin/analytics?days=7|30|90` backed by the existing usage tracker JSONL data, including zero-filled daily rows and unique session counts.

### Changed

- The Console navigation now includes Analytics in the Operate group.

### Documentation

- README now documents the global Analytics page alongside the other console pages.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./internal/usage ./internal/tarsserver -run 'Analytics|RegisterAPIRoutes'`
- `cd frontend/console && node --experimental-strip-types --test tests/analyticsPage.test.ts tests/navGroups.test.ts tests/i18n.test.ts`
- `cd frontend/console && npm run check`
- `cd frontend/console && npm test -- tests/analyticsPage.test.ts`
- `cd frontend/console && npm run build`
- `GOCACHE=/tmp/tars-go-cache make test`
- `make vet`
- `make security-scan`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make build`
- Browser smoke: opened `/console/analytics`, verified seeded usage totals, model rows, tool/skill rows, and switched 30d/90d periods.

### Closed

- Closes #397.

## [0.31.86] - 2026-05-01

### Added

- Added a Console Logs page at `/console/logs` with file, level, component, and line-count filters, manual refresh, 5-second auto-refresh, and level highlighting.
- Added `GET /v1/admin/logs` for safe logical log-file selection and tailing parsed JSON log lines from the configured runtime log sink.

### Changed

- The Console navigation now includes Logs in the Operate group.

### Documentation

- README now documents the global Logs page alongside the other console pages.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./internal/tarsserver -run 'TestLogsAPI|TestRegisterAPIRoutes'`
- `cd frontend/console && npm test -- tests/logsPage.test.ts`
- `cd frontend/console && npm run check`
- `cd frontend/console && npm run build`
- `GOCACHE=/tmp/tars-go-cache make test`
- `make vet`
- `make security-scan`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make build`
- Browser smoke: opened `/console/logs`, filtered to `ERROR` plus `component=runtime`, verified the Agent Runtime error line, and toggled 5-second auto-refresh.

### Closed

- Closes #398.

## [0.31.85] - 2026-05-01

### Fixed

- Serialized Agent Runtime persistence snapshots so older overlapping snapshot writes cannot overwrite newer run/channel state.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test -coverprofile=/tmp/agentruntime.cover ./internal/agentruntime -run 'TestRuntimePersistence_(TrimsRunsAndChannelMessages|ConcurrentSnapshotsKeepLatestChannels)' -count=20`

### Closed

- Closes #549.

## [0.31.84] - 2026-05-01

### Added

- Added a global Console Cron page at `/console/cron` for creating, monitoring, pausing, resuming, manually running, and deleting scheduled jobs.
- Cron jobs now show delivery target, status buckets, next-run context, and expandable run history from the existing cron API.

### Changed

- The Console navigation now includes Cron in the Operate group.
- Frontend cron API types now include delivery, wake, payload, and delete-after-run fields already supported by the backend.

### Documentation

- README now documents the global Cron page alongside the per-session cron panel.

### Tests

- `cd frontend/console && npm test -- tests/cronPage.test.ts`
- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `cd frontend/console && npm run build`
- `GOCACHE=/tmp/tars-go-cache make test`
- `make vet`
- `make security-scan`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make build`
- Browser smoke: created a global cron job on `/console/cron`, expanded run history, paused/resumed it, and deleted it.

### Closed

- Closes #399.

## [0.31.83] - 2026-05-01

### Added

- Chat session search now reuses session-inclusive memory search to surface matching transcript snippets in the session sidebar.
- Session search snippets highlight OR-matched query terms safely after escaping transcript text.

### Changed

- The standalone Sessions component uses the same transcript snippet grouping and highlight behavior as the active chat sidebar.

### Documentation

- README now notes transcript snippet matches in chat session search.

### Tests

- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `cd frontend/console && npm run build`
- Browser smoke: searched `meridian launch` in the chat session sidebar and verified transcript snippets plus highlighted terms.

### Closed

- Closes #400.

## [0.31.82] - 2026-05-01

### Added

- Chat composer slash commands now render through a dedicated `SlashPopover` component with built-in and skill sections.
- Added client-side `/clear`, `/memory search <query>`, and `/skill <name>` handling without sending those commands to the LLM.

### Changed

- Memory search links can prefill the search tab from query parameters, enabling `/memory search ...` routing from chat.

### Documentation

- README now notes the chat composer slash-command popover and first-pass client commands.

### Tests

- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `cd frontend/console && npm run build`

### Closed

- Closes #401.

## [0.31.81] - 2026-05-01

### Added

- Console sidebar now includes a persistent status strip for server, Pulse, Reflection, and active session state.
- Status strip rows refresh every 30 seconds, stop polling when the sidebar is destroyed, and navigate to their related console detail pages.

### Documentation

- README now notes the persistent console sidebar status strip.

### Tests

- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `cd frontend/console && npm run build`

### Closed

- Closes #402.

## [0.31.80] - 2026-05-01

### Added

- Console tool calls now render as collapsible rows with compact invocation previews, pretty-printed args/results, and live elapsed time while running.
- Chat SSE and persisted session transcripts now carry `tool_is_error` metadata so failed tool calls reopen with destructive styling after reload.

### Changed

- Tool-call state colors now use the console design tokens: primary for running, default for done, and error for failed calls.

### Documentation

- README now notes the console's live, collapsible tool-call rows.

### Tests

- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `GOCACHE=/tmp/tars-go-cache go test -count=1 ./internal/tarsserver ./internal/session`

### Closed

- Closes #403.

## [0.31.79] - 2026-05-01

### Added

- Added `usage_daily_token_budget` / `usage.limits.daily_tokens` config metadata for a daily input+output token budget; `0` disables the console chip.
- Added `/v1/admin/usage/today` to summarize today's input, output, total tokens, configured budget, UTC reset boundary, percent used, and indicator level.
- The console header now shows a compact daily token budget chip when a budget is configured, with warning/error states and an error-state jump to today's analytics focus.

### Changed

- Usage limit PATCH requests can now update `daily_tokens` alongside the existing USD limits.

### Documentation

- README and the example config now document the daily token budget indicator setting.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test -count=1 ./internal/usage ./internal/tarsserver ./internal/config`
- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `cd frontend/console && npm run build`

### Closed

- Closes #404.

## [0.31.78] - 2026-05-01

### Added

- Console i18n now supports English and Korean locale maps with browser-language detection and `tars_console_locale` localStorage persistence.
- The console header includes a compact EN/KO language toggle.

### Changed

- Console navigation, header notifications, Sessions, Memory, and Tasks first-pass static labels now read from the shared translation store.

### Documentation

- README now notes the console EN/KO language toggle and persisted locale key.

### Tests

- `cd frontend/console && npm test`
- `cd frontend/console && npm run check`
- `cd frontend/console && npm run build`

### Closed

- Closes #405.

## [0.31.77] - 2026-05-01

### Changed

- Config YAML path metadata is now materialized from the config input-field registry instead of a large separate key switch.
- LLM provider-kind defaults now live in a shared defaults table used by config normalization and provider construction.

### Documentation

- README now notes that console Settings and YAML patch paths share the config field registry.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./internal/config ./internal/llm ./internal/tarsserver`

### Closed

- Closes #406.

## [0.31.76] - 2026-05-01

### Changed

- Split Chat message rendering, Artifact panel header rendering, and Config pending-change rendering into focused Svelte subcomponents.
- Moved the console-only chat message shape into a dedicated frontend type module.

### Documentation

- Added a frontend API type contract note explaining why `types.ts` remains hand-curated until a smaller shared schema source exists.

### Tests

- `cd frontend/console && npm run check`

### Closed

- Closes #407.

## [0.31.75] - 2026-05-01

### Changed

- CLI console opening, internal CLI API calls, and public `pkg/tarsclient` requests now share the same URL resolver.
- Server URLs with proxy base paths now resolve consistently for both API paths and `/console`.

### Fixed

- Base URL query strings and fragments no longer leak into resolved API or console URLs.

### Documentation

- README now notes that `--server-url` may include a proxy base path.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./pkg/tarsclient ./internal/tarsclient ./cmd/tars`

### Closed

- Closes #408.

## [0.31.74] - 2026-05-01

### Changed

- `tars service start`, `stop`, and `status` now operate from LaunchAgent plist and `launchctl` state without requiring a readable runtime config.
- `tars service install --label/--domain` now records the launchd identity in the LaunchAgent environment so server restart detection uses the installed custom label/domain.
- Server and assistant LaunchAgent plist serialization now share the same internal helper.

### Documentation

- README now notes that macOS service inspection/control remains available even when config repair is needed.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./cmd/tars ./internal/assistant ./internal/tarsserver ./internal/launchagent`
- `GOCACHE=/tmp/tars-go-cache make test`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make build`
- Manual macOS smoke: temp LaunchAgent install, then `service status` with intentionally broken config.

### Closed

- Closes #409.

## [0.31.73] - 2026-05-01

### Removed

- Fresh workspace bootstrap no longer creates legacy `memory/wiki`, `memory/wiki/notes`, `index.md`, or `graph.json` KB Wiki artifacts.
- Doctor required workspace checks no longer require legacy KB Wiki paths.
- Removed dead `/v1/memory/kb/*` route registrations from the API mux.

### Fixed

- Existing legacy `memory/wiki` files are preserved when `EnsureWorkspace` runs; they are no longer created or deleted automatically.

### Documentation

- README now clarifies that fresh workspace bootstrap omits legacy KB Wiki scaffolding.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./cmd/tars ./internal/memory ./internal/tarsserver`
- Fresh workspace smoke confirming `memory/wiki` is not created.

### Closed

- Closes #410.

## [0.31.72] - 2026-05-01

### Changed

- Assistant CLI defaults now use the core `~/.tars/workspace` location instead of falling back to `./workspace`.
- Hub command metadata now uses explicit plural nouns so help text renders `skills`, `plugins`, and `MCP servers` correctly.

### Fixed

- Legacy `tars init` config migration now returns an error when `workspace_dir` correction cannot be read, parsed, resolved, marshaled, or written.

### Documentation

- README now notes that assistant helpers share the core workspace default unless overridden.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./cmd/tars ./internal/assistant`
- Manual help checks for `tars skill update --help`, `tars plugin update --help`, and `tars mcp update --help`.

### Closed

- Closes #411.

## [0.31.71] - 2026-05-01

### Changed

- Hub update commands now report updated, skipped, and failed entries separately for skills, plugins, and MCP servers.
- `/v1/hub/update` now returns structured skill/plugin update results while preserving the existing `updated_skills` and `updated_plugins` arrays.

### Fixed

- Skill, plugin, and MCP updates now return final `skillhub.json` save errors instead of dropping them after package files were updated.
- MCP update failures now surface as per-entry diagnostics and aggregate errors instead of being silently skipped.
- macOS assistant popup result messages now build raw preview text first and AppleScript-escape it once, including quotes, backslashes, newlines, and CJK text.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test -count=1 ./internal/skillhub ./cmd/tars ./internal/assistant ./internal/tarsserver`

### Closed

- Closes #412.

## [0.31.70] - 2026-05-01

### Changed

- Clarified arbitrary root file previews by routing selected filesystem roots through `/v1/filesystem/files` while keeping `/v1/workspace/files` as the workspace-artifacts alias.
- Filesystem previews now have traversal, symlink, and explicit-root coverage around the selected root boundary.
- Workspace reset responses now report partial deletion/reinitialization failures and return an error when reset is incomplete.

### Fixed

- Settings reset messaging now uses the server's `removed` count instead of the stale `removed_dirs` field.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./internal/tarsserver -run 'WorkspaceFilesHandler_(Allows|Rejects)|ResetWorkspaceReports|RegisterAPIRoutes'`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/tarsserver`
- `npm run check` in `frontend/console`

### Closed

- Closes #413.

## [0.31.69] - 2026-05-01

### Changed

- Canonicalized Agent Runtime run and agent-list API calls under `/v1/agentruntime/*`.
- `pkg/tarsclient` and internal client tests now use `/v1/agentruntime/agents` and `/v1/agentruntime/runs` by default.
- Kept `/v1/agent/agents` and `/v1/agent/runs` as explicit legacy aliases for compatibility.

### Documentation

- Updated Agent Runtime tutorial and roadmap notes to label `/v1/agent/*` as legacy-only.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./internal/tarsserver ./internal/tarsclient ./pkg/tarsclient -run 'AgentRunsAPIHandler_AgentsList|RegisterAPIRoutes|RuntimeClientEndpoints|RunShowsPolicy|RunsShowsPolicy|ResolveURL'`

### Closed

- Closes #414.

## [0.31.68] - 2026-05-01

### Changed

- Replaced the ambiguous `tars serve --serve-api=false` opt-out path with explicit `tars serve --config-check`.
- `tars serve --config-check` now validates server config, workspace setup, auth safety, usage tracking, LLM routing, and semantic memory configuration before exiting without binding the HTTP API.
- Development serve targets now start the API directly instead of passing the removed `--serve-api` flag.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./cmd/tars ./internal/tarsserver -run 'ServeSubcommand|TestRun_|ValidateAPIAuthSecurity'`

### Closed

- Closes #417.

## [0.31.67] - 2026-05-01

### Added

- CON-034: Settings now opens on a Quick Start tab that curates the core onboarding fields before the full Fields and YAML views.
- Quick Start cards validate provider credentials, LLM tier coverage, workspace path, auth mode, Pulse, Reflection, log level, and Telegram session scope while keeping Telegram bot token optional.
- Added a Settings LLM connection action that reuses `/v1/models` to check the currently configured default provider.

### Tests

- `npm test -- --test-name-pattern "quick start"` in `frontend/console`
- `npm test` in `frontend/console`
- `npm run check` in `frontend/console`
- `GOCACHE=/tmp/tars-go-cache make test`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #436.

## [0.31.66] - 2026-05-01

### Added

- CON-035: Settings field rows now show metadata badges for default values, modified values, restart-required changes, live-apply fields, and masked secrets.
- Config schema metadata now includes per-field `default_value` and `requires_restart` information, plus config schema responses include the config file `updated_at` timestamp for modified badges.
- Field badges reuse the existing schema metadata flow so future live-apply fields can opt into the `live` badge without UI rewiring.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./internal/config -run TestSchemaIncludesFieldMetaBadges`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/tarsserver -run TestConfigAPI_SchemaReflectsPatchedValues`
- `npm test -- --test-name-pattern "config meta badges"` in `frontend/console`

### Closed

- Closes #437.

## [0.31.65] - 2026-05-01

### Added

- CON-036: Settings pending-change review now includes impact previews for high-signal fields.
- Config schema metadata now carries maintained `impact` hints for fields such as pulse interval, log level, usage limits, semantic memory, reflection cadence, and agent runtime concurrency.
- Pulse interval previews add dynamic latency and tick-volume hints based on the old and new durations.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./internal/config -run TestSchemaIncludesImpactHintsForHighSignalFields`
- `npm test -- --test-name-pattern "impact preview"` in `frontend/console`
- `npm test` in `frontend/console`
- `npm run check` in `frontend/console`
- `GOCACHE=/tmp/tars-go-cache make test`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #438.

## [0.31.64] - 2026-05-01

### Added

- CON-037: `/console` now resolves to a Home dashboard instead of redirecting into Chat.
- Home surfaces Pulse, Reflection, disk pressure, active main sessions, recent notifications, recommended setup actions, and the latest session plan to continue.
- Chat remains available at the explicit `/console/chat` route, and the sidebar keeps Home on the TARS logo.

### Tests

- `npm test -- --test-name-pattern "Home"` in `frontend/console`
- `npm test` in `frontend/console`
- `npm run check` in `frontend/console`
- `GOCACHE=/tmp/tars-go-cache make test`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #439.

## [0.31.63] - 2026-05-01

### Added

- CON-038: The console sidebar now groups navigation into Work, Operate, and Setup sections, with Home remaining on the TARS logo.
- Settings now appears under Setup while the existing `/console/config` route remains intact.

### Tests

- `npm test -- --test-name-pattern "Console nav groups"` in `frontend/console`
- `npm test` in `frontend/console`
- `npm run check` in `frontend/console`
- `GOCACHE=/tmp/tars-go-cache make test`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #440.

## [0.31.62] - 2026-05-01

### Added

- CON-039: Memory's `Try a Search` panel now has `Tool path` and `Prefetch path` modes so explicit `memory_search` results can be compared with automatic Prior Context recall.
- Added `POST /v1/memory/prefetch`, returning the rendered `## Prior Context` section, source-tagged snippets, token usage, and budget percentage.
- Prefetch mode supports an optional session id and renders source badges plus the exact prompt section used by the automatic memory path.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./internal/tarsserver -run 'TestMemoryAPIHandler_PrefetchBuildsPriorContextPreview|TestRegisterAPIRoutes'`
- `npm test -- --test-name-pattern "Prefetch path"` in `frontend/console`
- `npm test` in `frontend/console`
- `npm run check` in `frontend/console`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/tarsserver`
- `GOCACHE=/tmp/tars-go-cache make test`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #441.

## [0.31.61] - 2026-05-01

### Added

- CON-040: Chat now includes a `Prior` side panel that previews the exact `## Prior Context` section the next draft message would add to the system prompt.
- Added `POST /v1/chat/prior-context/preview`, returning structured source badges, snippets, relevant token usage, budget percentage, and the rendered prompt section.
- The prompt builder now preserves structured Prior Context item metadata for conversation, experience, project, and daily sources while keeping the injected prompt text in sync.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./internal/prompt -run TestBuildResultFor_ExposesPriorContextPreviewItems`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/tarsserver -run TestChatAPIHandler_PriorContextPreviewEndpointReturnsExactSectionAndItems`
- `npm test -- --test-name-pattern "Prior Context"` in `frontend/console`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/prompt ./internal/tarsserver`
- `npm test` in `frontend/console`
- `npm run check` in `frontend/console`
- `GOCACHE=/tmp/tars-go-cache make test`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #442.

## [0.31.60] - 2026-05-01

### Added

- CON-041: Recorded the accepted decision to keep the Approvals workflow as TARS' human review queue for risky operational mutations.
- Added `docs/decisions/approvals-workflow.md` with the routing policy for manual cleanup plans, Pulse autofix, and future approval queue item types.
- Updated the ops approval tutorial and roadmap notes so CON-025/CON-026 follow-up work strengthens Approvals instead of removing it.

### Tests

- `npm test -- --test-name-pattern "Approvals workflow RFC"` in `frontend/console`
- `npm test` in `frontend/console`
- `npm run check` in `frontend/console`
- `GOCACHE=/tmp/tars-go-cache make test`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`

### Closed

- Closes #443.

## [0.31.59] - 2026-05-01

### Added

- CON-044: Extensions now includes an MCP Server Creator wizard for Python FastMCP and Node MCP SDK stdio boilerplate.
- New admin MCP Server Creator endpoints draft `tars.mcp.json` packages, save edited files into `workspace/mcp-servers/<name>/`, and prepare tars-skills draft PR handoff commands.
- The creator can run an isolated stdio validation sandbox that probes `tools/list` and `tools/call`, returning tool names, call output, worker/hidden sandbox metadata, and a tool trail.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./internal/tarsserver -run 'TestMCPServerCreator|TestRegisterAPIRoutes'`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/tarsserver`
- `npm test -- --test-name-pattern "MCP Server Creator"` in `frontend/console`
- `npm test` in `frontend/console`
- `npm run check` in `frontend/console`

### Closed

- Closes #446.

## [0.31.58] - 2026-05-01

### Added

- CON-043: Skill Creator drafts can now run a sandbox Test before local save or draft PR preparation.
- The new `/v1/admin/skills/test` endpoint writes the edited draft into an isolated `workspace/tmp/skill-tests/` sandbox, executes the generated companion CLI with a timeout, and returns stdout, stderr, exit code, worker/hidden sandbox metadata, and a tool trail.
- The Extensions Skill Creator wizard now includes a Test action and inline pass/fail output so broken CLI stubs or missing runtime dependencies are visible before publishing.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./internal/tarsserver -run 'TestSkillCreatorAPI_Test|TestRegisterAPIRoutes'`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/tarsserver`
- `npm test -- --test-name-pattern "Skill Creator"` in `frontend/console`
- `npm run check` in `frontend/console`

### Closed

- Closes #445.

## [0.31.57] - 2026-05-01

### Added

- CON-042: Extensions now includes a Skill Creator wizard that drafts `SKILL.md` frontmatter/body plus Python, TypeScript, or Shell companion CLI boilerplate from a natural-language use case.
- New admin Skill Creator endpoints generate local drafts, save edited files into `workspace/skills/<name>/`, and expose a safe draft-PR readiness response for the external `tars-skills` publishing flow.
- The wizard supports language/layout selection, recommended tool inference and editing, file preview/editing, local save, and reloads the installed skills list after save.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./internal/tarsserver -run 'TestSkillCreator|TestRegisterAPIRoutes'`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/tarsserver`
- `npm test -- --test-name-pattern "Skill Creator"` in `frontend/console`
- `npm test` in `frontend/console`
- `npm run check` in `frontend/console`
- `GOCACHE=/tmp/tars-go-cache make test`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make console-build`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #444.

## [0.31.56] - 2026-05-01

### Added

- CON-047: Console Agent Runtime runs now include a Svelte Flow live graph mode with pan/zoom navigation, MiniMap, Controls, and Background.
- The Flow graph projects runs into tier-shaped/status-colored nodes, spawn edges, and consensus variant fan-out nodes with running animations.
- Flow filters support tier, status, and session, with a Replay control placeholder for the run-detail replay surface.

### Tests

- `npm test -- --test-name-pattern "Svelte Flow|buildAgentRuntimeFlowGraph"` in `frontend/console`
- `GOCACHE=/tmp/tars-go-cache make test`
- `npm test` in `frontend/console`
- `npm run check` in `frontend/console`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make console-build`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #449.

## [0.31.55] - 2026-05-01

### Added

- CON-046: Console Agent Runtime runs now include dependency-free Tree and Gantt visualization modes alongside the existing list view.
- The Tree mode renders parent/child run structure with depth, tier shape, status color, and direct run-detail navigation.
- The Gantt mode renders run duration bars and consensus variant sub-bars on a shared timeline for quick parallelism scanning.

### Tests

- `npm test -- --test-name-pattern "Agent Runtime.*(tree|Gantt)|buildAgentRuntime"` in `frontend/console`
- `GOCACHE=/tmp/tars-go-cache make test`
- `npm test` in `frontend/console`
- `npm run check` in `frontend/console`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make console-build`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #448.

## [0.31.54] - 2026-05-01

### Added

- CON-048: Console Agent Runtime run details now include a Replay scrubber that reconstructs run state from timestamped live events up to the selected cursor time.
- Replay supports Live lock, Play/Pause, 1x/2x/5x playback speed, first/last event timestamps, event progress, status, last event, message, and replayed file path chips.

### Tests

- `npm test -- --test-name-pattern "replay"` in `frontend/console`
- `npm test -- --test-name-pattern "Agent Runtime"` in `frontend/console`
- `GOCACHE=/tmp/tars-go-cache make test`
- `npm test` in `frontend/console`
- `npm run check` in `frontend/console`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #450.

## [0.31.53] - 2026-05-01

### Added

- CON-049: Console Agent Runtime run details now include a pure-SVG Cost Flow panel that visualizes parent/run → agent → variant flow by actual cost or token volume.
- Cost Flow includes tier-colored links, exact variant cost/token rows, and a budget summary when `consensus_budget_usd` is available.

### Tests

- `npm test -- --test-name-pattern "cost flow"` in `frontend/console`
- `GOCACHE=/tmp/tars-go-cache make test`
- `npm test` in `frontend/console`
- `npm run check` in `frontend/console`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #451.

## [0.31.52] - 2026-05-01

### Added

- CON-050: Agent Runtime now captures file-oriented tool calls (`read_file`, `list_dir`, `write_file`, `edit_file`) as `tool.call` run events and accumulates a per-run file attention summary.
- The Console Agent Runtime run detail now includes a File Attention panel with frequency-ranked files, read/edit counts, intensity cells, and mini sparklines.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./internal/agentruntime -run TestRuntimeCapturesFileToolCallSummaryAndEvent`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/tarsserver -run TestNewAgentPromptRunnerWithTools_ForwardsFileToolCallsToRuntimeRecorder`
- `npm test -- --test-name-pattern "file attention"` in `frontend/console`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/agentruntime ./internal/tarsserver`
- `npm test -- --test-name-pattern "Agent Runtime"` in `frontend/console`
- `GOCACHE=/tmp/tars-go-cache make test`
- `npm test` in `frontend/console`
- `npm run check` in `frontend/console`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #452.

## [0.31.51] - 2026-05-01

### Changed

- Q-015 follow-up: `subagents_run` no longer advertises `mode=consensus` or the `consensus` argument object while `agentruntime_consensus_enabled=false`.
- Consensus remains available as an advanced config opt-in; when enabled, the `subagents_run` schema exposes the consensus mode and runtime behavior is unchanged.
- Disabled consensus calls now return an immediate diagnostic before spawning an Agent Runtime run.
- Config schema, example config, README, usage-signal notes, and Console copy now describe consensus as advanced opt-in rather than routine run data.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./internal/tool -run 'TestSubagentsRunTool_(HidesConsensusSchemaWhenRuntimeGateDisabled|ExposesConsensusSchemaWhenRuntimeGateEnabled|RejectsConsensusBeforeSpawnWhenRuntimeGateDisabled|SpawnsParallelExplorerChildrenAndReturnsSummaries)'`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/config -run 'TestSchema_UsesPreferredHierarchicalPaths|TestLoad_ExampleConfigHierarchicalSchema'`
- `npm test -- --test-name-pattern "Agent Runtime"` in `frontend/console`
- `GOCACHE=/tmp/tars-go-cache make test`
- `npm test` in `frontend/console`
- `npm run check` in `frontend/console`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #507.

## [0.31.50] - 2026-05-01

### Changed

- Q-017 follow-up: the per-session tool/skill configuration panel is no longer an always-visible Chat toolbar button after a fresh signal window again showed 0 `session.tool_config.updated` rows.
- The advanced `/config` command still opens session-scoped policy controls for an existing selected session, and backend `SessionToolConfig` filtering plus usage telemetry remain intact for explicit opt-in and diagnostics.

### Tests

- `npm test -- --test-name-pattern "session config"` in `frontend/console`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/tarsserver -run 'Test(ChatAPIHandler_ContextEndpointReflectsSessionGroupConfigAfterPatchAPI|SessionAPIHandler_ConfigPatchRecordsUsageSignal)'`

### Closed

- Closes #508.

## [0.31.49] - 2026-05-01

### Changed

- Q-012 follow-up: `subagents_plan` and `subagents_orchestrate` are now advanced opt-in tools rather than default chat schema surfaces, while `subagents_run` remains the default path for parallel delegated work.
- README, chat runtime guidance, subagent mention hints, and Console Agent Runtime copy now steer users toward `subagents_run` by default.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./internal/tarsserver -run 'TestResolveInjectedToolSchemas_(HidesSubagentFlowToolsByDefault|AllowsSubagentFlowToolsWhenExplicitlyEnabled|AllowAdminHighRiskTools|AllowHighRiskUserOverride)|TestChatAPI_SubagentsToolCall'`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/tool ./internal/tarsserver`
- `GOCACHE=/tmp/tars-go-cache make test`
- `npm test -- --test-name-pattern "Agent Runtime"` in `frontend/console`
- `npm test` in `frontend/console`
- `npm run check` in `frontend/console`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #509.

## [0.31.48] - 2026-05-01

### Changed

- Q-011 follow-up: the low-use `process` tool is no longer injected into the default chat tool schema, while explicit session tool allowlists can still opt into it and background `exec` keeps its shared process manager.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./internal/tarsserver -run 'TestResolveInjectedToolSchemas_(AllowAdminHighRiskTools|AllowHighRiskUserOverride|AllowsDeprecatedProcessWhenExplicitlyEnabled)'`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/tool ./internal/tarsserver`
- `GOCACHE=/tmp/tars-go-cache make test`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #510.

## [0.31.47] - 2026-05-01

### Changed

- Usage signal docs now include the 2026-04-26 to 2026-04-30 decision snapshot for Q-011, Q-012, Q-014, Q-015, Q-017, and Q-018, with focused follow-up issue links for the low-use surfaces.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./internal/usage ./internal/tarsserver`
- `GOCACHE=/tmp/tars-go-cache make test`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #418.

## [0.31.46] - 2026-05-01

### Added

- Agent Runtime runs now support status chips, 24h/7d/all time ranges, prompt search, originating chat session links, and top-level cost summaries for today, seven days, and grouped plan totals.
- `/v1/agentruntime/runs` now accepts `status`, `since`, and `search` query parameters for filtered run lists.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./internal/tarsserver -run TestAgentRunsAPIHandler_ListFiltersStatusSinceAndSearch`
- `npm test -- --test-name-pattern "Agent Runtime runs page|Agent Runtime run API client"` in `frontend/console`
- `npm run check` in `frontend/console`
- `npm test` in `frontend/console`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make test`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #420.

## [0.31.45] - 2026-04-30

### Added

- Memory now opens with a dismissible introduction card that explains MEMORY.md, Experiences, Daily Logs, Semantic Index, Prior Context recall, and the Try a Search workflow before editing.

### Tests

- `npm test -- --test-name-pattern "Memory page introduces|Memory page uses friendly|memory asset metadata explains"` in `frontend/console`
- `npm run check` in `frontend/console`
- `npm test` in `frontend/console`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make test`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #421.

## [0.31.44] - 2026-04-30

### Changed

- Memory now uses friendlier Stored Knowledge and Try a Search tab labels, with asset cards showing human-readable descriptions and hover hints for common memory files.

### Tests

- `npm test -- --test-name-pattern "Memory page uses friendly|memory asset metadata explains"` in `frontend/console`
- `npm run check` in `frontend/console`
- `npm test` in `frontend/console`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make test`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #422.

## [0.31.43] - 2026-04-30

### Added

- Memory asset cards now explain who fills each durable asset, who reads it, and when experience logs become stale after seven quiet days.

### Tests

- `npm test -- --test-name-pattern "memory asset metadata"` in `frontend/console`
- `npm run check` in `frontend/console`
- `npm test` in `frontend/console`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make test`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #423.

## [0.31.42] - 2026-04-30

### Changed

- System Prompt diagnostics are now hidden behind a default-closed technical details toggle so role semantics and built-in tool descriptions stay available without adding first-view noise.

### Tests

- `npm test -- --test-name-pattern "System Prompt diagnostics"` in `frontend/console`
- `npm run check` in `frontend/console`
- `npm test` in `frontend/console`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make test`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #424.

## [0.31.41] - 2026-04-30

### Added

- System Prompt now shows per-file prompt impact metadata with estimated tokens, section mapping, section character limits, truncation warnings, and a reloadable main/sub-agent system prompt preview.

### Tests

- `npm test -- --test-name-pattern "System Prompt page surfaces"` in `frontend/console`
- `npm run check` in `frontend/console`
- `npm test` in `frontend/console`
- `GOCACHE=/tmp/tars-go-cache go test ./internal/prompt ./internal/sysprompt ./internal/tarsserver`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make test`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #425.

## [0.31.40] - 2026-04-30

### Added

- System Prompt now offers starter templates for empty or placeholder `IDENTITY.md`, `AGENTS.md`, and `TOOLS.md` files so users can insert opinionated defaults before saving.

### Tests

- `npm test -- --test-name-pattern "sysprompt"` in `frontend/console`
- `npm run check` in `frontend/console`
- `npm test` in `frontend/console`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make test`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #426.

## [0.31.39] - 2026-04-30

### Changed

- Operations is now an Approvals-focused console page with Disk/Process/Cron readouts removed, the nav renamed to Approvals, and `/console/approvals` routed alongside the legacy `/console/ops` path.

### Tests

- `npm test -- --test-name-pattern "Operations becomes"` in `frontend/console`
- `npm run check` in `frontend/console`
- `npm test` in `frontend/console`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make test`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #427.

## [0.31.38] - 2026-04-30

### Added

- Approvals now shows an empty-state guide explaining the review queue, cleanup-plan trigger, future Pulse-triggered approvals, approval decisions, and result logs.

### Tests

- `npm test -- --test-name-pattern "Ops explains"` in `frontend/console`
- `npm run check` in `frontend/console`
- `npm test` in `frontend/console`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make test`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #428.

## [0.31.37] - 2026-04-30

### Added

- Pulse now opens with a System Watchdog introduction card that explains monitored signals, LLM classifier actions, and the Settings `pulse_*` policy source before status readouts.

### Tests

- `npm test -- --test-name-pattern "Pulse introduces"` in `frontend/console`
- `npm run check` in `frontend/console`
- `npm test` in `frontend/console`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make test`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #429.

## [0.31.36] - 2026-04-30

### Added

- Pulse now compresses all-clear Recent Ticks into a summary timeline and highlights only signal-bearing ticks with warning, error, and autofix counts.

### Tests

- `npm test -- --test-name-pattern "Pulse compresses"` in `frontend/console`
- `npm run check` in `frontend/console`
- `npm test` in `frontend/console`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make test`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #430.

## [0.31.35] - 2026-04-30

### Added

- Pulse now explains the Min Severity notification floor, signal-kind severity mappings, threshold sources, and last-seen times inline on the status card.

### Tests

- `npm test -- --test-name-pattern "Pulse explains"` in `frontend/console`
- `npm run check` in `frontend/console`
- `npm test` in `frontend/console`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make test`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #431.

## [0.31.34] - 2026-04-30

### Added

- Reflection now starts with a Nightly Maintenance introduction card explaining the sleep window, memory job, cleanup job, manual run behavior, and Pulse failure signal.

### Tests

- `npm test -- --test-name-pattern "Reflection page introduces"` in `frontend/console`
- `npm run check` in `frontend/console`
- `npm test` in `frontend/console`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make test`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #432.

## [0.31.33] - 2026-04-30

### Added

- Reflection now previews the expected `Run Reflection Now` output before the first run and shows run totals, job details, errors, duration, and previous-run deltas after a manual run.

### Tests

- `npm test -- --test-name-pattern "Reflection"` in `frontend/console`
- `npm run check` in `frontend/console`
- `npm test` in `frontend/console`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make test`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #433.

## [0.31.32] - 2026-04-30

### Added

- Extensions now explains Skills, Plugins, and MCP Servers inline in both Installed and Hub views so each extension surface has a concise definition near its controls.

### Tests

- `npm test` in `frontend/console`
- `npm run check` in `frontend/console`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make test`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #434.

## [0.31.31] - 2026-04-30

### Added

- Extensions now keeps Plugins collapsed by default in both Installed and Hub views and labels them as an advanced legacy surface while preserving existing plugin controls behind expansion.

### Tests

- `npm test` in `frontend/console`
- `npm run check` in `frontend/console`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make test`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #435.

## [0.31.30] - 2026-04-30

### Added

- Extensions now marks Plugins as deprecated in both Installed and Hub views and points new extension work toward Skills (`.md + CLI`) while keeping legacy plugin installs available.

### Tests

- `npm test` in `frontend/console`
- `npm run check` in `frontend/console`
- `make console-build`
- `GOCACHE=/tmp/tars-go-cache make test`
- `GOCACHE=/tmp/tars-go-cache make vet`
- `make security-scan`
- `GOCACHE=/tmp/tars-go-cache make build`

### Closed

- Closes #447.

## [0.31.29] - 2026-04-30

### Fixed

- Extension disabled-state updates now preserve corrupt state files and return load errors instead of silently replacing them with empty state.
- Ops approvals and usage limits now use atomic writes so failed state writes preserve the previous file contents.
- Ops manager empty-workspace defaults now use the same core default workspace path as runtime config.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./internal/extensions ./internal/ops ./internal/usage ./internal/tarsserver`

### Closed

- Closes #415.

## [0.31.28] - 2026-04-30

### Fixed

- Skill runtime mirroring now surfaces companion file copy failures and removes affected skills from the runtime snapshot instead of leaving partially mirrored skills available.

### Tests

- `GOCACHE=/tmp/tars-go-cache go test ./internal/skill ./internal/extensions`

### Closed

- Closes #416.

## [0.31.27] - 2026-04-30

### Added

- Chat `@` mention autocomplete now includes AgentRuntime subagents alongside Files context.
- Selected subagent mentions are sent as explicit `subagent_mentions` chat hints and injected into the LLM system prompt so `subagents_run`, `subagents_orchestrate`, and `subagents_plan` can target the named agent.
- Context HUD now reports mentioned subagents for the current turn.

### Tests

- `go test ./internal/tarsserver -run 'TestChatAPI(InjectsSubagentMentionHints|RejectsUnknownSubagentMention|ToolCallSubagentsRun)'`
- `npm test` in `frontend/console`
- `npm run check` in `frontend/console`
- `make console-build`
- `make fmt`
- `make vet`
- `GOCACHE=/tmp/tars-go-cache make test`
- `make security-scan`
- `make build`
- Playwright browser verification at `http://127.0.0.1:43195/console`

## [0.31.26] - 2026-04-29

### Added

- Chat composer now supports leading `/` command autocomplete with built-in console actions and user-invocable skills.
- Skills can declare `slash` and `aliases` frontmatter metadata, and explicit `/skill` or `/alias` chat messages select that skill before the LLM turn starts.
- Extensions displays each user-invocable skill's slash command so installed skill entrypoints are easier to discover.

### Fixed

- Skill runtime paths injected into chat prompts now remain readable even when the active session current directory is not the workspace root.

### Tests

- `go test ./internal/skill ./internal/tarsserver -run 'TestParseFrontmatter|TestLoad_DefaultUserInvocableTrue|TestResolveSkillForMessage_UsesSkillSlashAlias|TestPrepareChatContextWithExtensions_InvokedSkillHint|TestSkillRuntimeReadPathForPrompt'`
- `npm test` in `frontend/console`
- `npm run check` in `frontend/console`
- `make fmt`
- `make vet`
- `make test`
- `make console-build`
- `make build`
- `make security-scan`
- Browser verification: Playwright opened `/console`, confirmed `/` lists built-in commands and skill entries, selected `/qa-check` from `/qa` autocomplete, sent `/qa-check smoke`, verified `skill selected: qa-check`, and confirmed the LLM successfully read `workspace/_shared/skills_runtime/qa_check/SKILL.md`.

### Closed

- Closes #469.

## [0.31.25] - 2026-04-28

### Added

- Files > Workspace now includes an embedded Shell view powered by xterm, WebSocket streaming, and a PTY-backed server process.
- Integrated terminals start in the selected session work directory or browsed subdirectory and support keyboard input, command output, resizing, and explicit close.
- The existing macOS external Terminal action remains available as an Open App fallback.

### Security

- Integrated terminal WebSocket requests require admin access and reuse the session Files root validation before any PTY process starts.
- Requests outside session work directories, missing directories, files, and relative traversal outside the selected root are rejected.

### Fixed

- Request logging middleware now preserves HTTP hijacking so WebSocket upgrades can pass through the shared API middleware stack.

### Tests

- `go test ./internal/tarsserver -run 'TestRequestDebugMiddlewareSupportsWebSocketHijack|TestTerminalAPI_WebSocket|TestRegisterAPIRoutes_RegistersCoreRoutes'`
- `npm test` in `frontend/console`
- `npm run check` in `frontend/console`
- `make fmt`
- `make vet`
- `make test`
- `make console-build`
- `make build`
- `make security-scan`
- Browser verification: Playwright opened `/console`, selected the main session, opened Files > Shell, verified terminal input/output by running `echo TARS_TERMINAL_OK` and `pwd`, and checked zero browser console errors or warnings.

### Closed

- Closes #484.

## [0.31.24] - 2026-04-28

### Added

- Files > Workspace now includes a Terminal action that opens the macOS Terminal app at the current session work directory or browsed subdirectory.
- `/v1/terminal/open` launches an external terminal for a session after resolving the requested cwd against the session's registered Files roots.

### Security

- Terminal launch requests require admin access and reject paths outside the session work directories, missing directories, files, and relative traversal outside the selected root.

### Tests

- `go test ./internal/tarsserver -run 'TestTerminalAPI|TestRegisterAPIRoutes_RegistersCoreRoutes'`
- `npm test` in `frontend/console`
- `npm run check` in `frontend/console`
- `make fmt`
- `make vet`
- `make test`
- `make console-build`
- `make build`
- `make security-scan`
- Browser verification: Playwright opened `/console/chat/<session>`, confirmed Files > Workspace shows an enabled Terminal action for the selected session workdir, clicked it, verified `/v1/terminal/open` returned 200, and checked zero browser console warnings.

### Closed

- Closes #482.

## [0.31.23] - 2026-04-28

### Added

- Chat composer now supports `@` file and directory mentions sourced from the session Files roots.
- Mention autocomplete resolves against the session current directory and registered Files paths, then injects selected file content or directory listings into the next LLM request.
- Mentioned context is reported in the Context HUD for turn-level visibility.

### Security

- File mention resolution is revalidated server-side and rejects parent traversal, missing paths, and roots outside the session Files paths.

### Tests

- `go test ./internal/tarsserver -run 'TestChat(FileMention|APIInjects|APIRejects)'`
- `go test ./internal/tarsserver`
- `go test ./...`
- `npm test` in `frontend/console`
- `npm run check` in `frontend/console`
- `make fmt`
- `make vet`
- `make test`
- `make console-build`
- `make build`
- Browser verification: Playwright opened `/console/chat/<session>`, confirmed typing `@rea` shows the `README.md` autocomplete candidate from the session current Files root, selected it with Enter, and verified the composer shows an active `@README.md` mention chip.

### Closed

- Closes #468.

## [0.31.22] - 2026-04-28

### Added

- Agent Runtime Subagents now includes an LLM-assisted builder for drafting new workspace `AGENT.md` profiles from a natural-language request.
- Workspace subagents can be edited with the builder, previewed, approved, and saved back to their source profile.
- Editable workspace subagents can be archived with confirmation; archived `AGENT.md` files are renamed out of the active catalog and the runtime executor list is refreshed.
- Builder drafts use configured LLM tiers, expose safe tool allow/deny lists, and normalize common LLM action aliases such as `edit` into the persisted update workflow.

### Tests

- `go test ./internal/tarsserver -run 'TestAgentRuntimeSubagentsAPIHandler_(Builder|Patch|List|Detail)|TestAgentRuntimeSubagentBuilderLLMPromptMentionsJSON|TestNormalizeAgentRuntimeSubagentDraftMapsLLMEditAction'`
- `npm test` in `frontend/console`
- `npm run check` in `frontend/console`
- `make fmt`
- `make vet`
- `make test`
- `make console-build`
- `make build`
- `make security-scan`
- Browser verification: Playwright opened `/console/agentruntime/subagents`, generated a new `frontend-reviewer` workspace subagent with the LLM builder on the `heavy` tier, approved and saved it, edited `researcher` with an accessibility-focused LLM draft, approved and saved the edit, archived `researcher`, confirmed the API catalog and workspace files reflected the changes, checked zero browser console warnings, and verified no horizontal overflow at 390px mobile width.

### Closed

- Closes #472.

## [0.31.21] - 2026-04-28

### Added

- Settings now opens `llm.tiers` in a typed tier editor instead of the generic JSON editor.
- The typed tier editor can add, rename, edit, and remove custom tier bindings with separate controls for provider, model, reasoning effort, thinking budget, and service tier.
- Tier provider choices are populated from configured `llm.providers`, and invalid tier rows show inline errors before changes can be staged or saved.

### Tests

- `npm test` in `frontend/console`
- `npm run check` in `frontend/console`
- `make fmt`
- `make vet`
- `make test`
- `make console-build`
- `make build`
- `make security-scan`
- Browser verification: Playwright opened `/console/config`, confirmed `llm.tiers` uses the typed editor, verified missing model validation stays inline, added a `turbo` tier, changed `heavy` to `gpt-5.5`, removed `light`, saved via Settings, confirmed the refreshed schema API and config file include the saved tiers, checked zero browser console warnings, and verified no horizontal overflow at 390px mobile width.

### Closed

- Closes #475.

## [0.31.20] - 2026-04-28

### Fixed

- Settings JSON editor modals now center within the content area beside the fixed navigation instead of rendering underneath the sidebar.
- The JSON editor now keeps consistent viewport margins and a bounded editor height on desktop and mobile.

### Tests

- `npm test` in `frontend/console`
- `npm run check` in `frontend/console`
- `make fmt`
- `make vet`
- `make test`
- `make console-build`
- `make build`
- `make security-scan`
- Browser verification: Playwright opened `/console/config`, opened `llm.tiers`, confirmed the modal and backdrop clear the fixed sidebar on a 1175px desktop viewport, verified the modal fits within the viewport, confirmed no horizontal overflow at 390px mobile width, and checked zero browser console warnings.

### Closed

- Closes #477.

## [0.31.19] - 2026-04-28

### Added

- Settings now summarizes object and array values with compact counts and key previews instead of rendering hard-to-read one-line JSON blobs.
- Object and array config fields now open a focused JSON editor modal with pretty-printed content, reset/cancel/apply actions, and inline parse errors before changes are staged.
- `/v1/admin/config/schema` now refreshes values from the config file after Settings saves, while preserving the runtime workspace override shown in the Console.

### Tests

- `TestConfigAPI_SchemaReflectsPatchedValues`
- `npm test` in `frontend/console`
- `npm run check` in `frontend/console`
- `make fmt`
- `make vet`
- `make test`
- `make build`
- `make console-build`
- `make security-scan`
- Browser verification: Playwright opened `/console/config`, confirmed structured summaries for `llm.tiers`, verified invalid JSON stays in the editor with an inline parse error, saved a new `turbo` tier, confirmed the refreshed schema API and config file include the tier, checked no browser console warnings, and verified no horizontal overflow at 390px mobile width.

### Closed

- Closes #473.

## [0.31.18] - 2026-04-27

### Added

- Agent Runtime now has a `Runs | Subagents` tab split in the Console. The new Subagents tab shows the active agent catalog, default/effective LLM tier, resolved provider/model preview, source/entry metadata, tool policy, and recent run links.
- Workspace `AGENT.md` subagents can now update their default LLM tier from the Subagents detail panel using the configured LLM tier catalog.
- Added `/v1/agentruntime/subagents` and `/v1/agentruntime/subagents/{name}` endpoints that expose subagent metadata with Settings-defined LLM tier options, clear missing-tier diagnostics, and safe tier updates for editable workspace profiles.

### Fixed

- Agent Runtime runs now use an executor's configured agent tier when the spawn request does not provide a task-level tier, matching the documented priority of task `tier` > agent YAML `tier` > config default.
- Empty subagent tool-policy arrays are serialized as `[]` instead of `null`, preventing Console detail rendering errors.

### Tests

- `TestRuntimeSpawn_UsesExecutorTierWhenRequestTierEmpty`
- `TestAgentRuntimeSubagentsAPIHandler_ListIncludesTiersAndRunTelemetry`
- `TestAgentRuntimeSubagentsAPIHandler_DetailMarksMissingTier`
- `TestAgentRuntimeSubagentsAPIHandler_PatchWorkspaceTierReloadsExecutor`
- `TestAgentRuntimeSubagentsAPIHandler_PatchRejectsUnknownTier`
- `npm run check` in `frontend/console`
- `make console-build`
- `make fmt`
- `make vet`
- `make test`
- `make build`
- Browser verification: Playwright opened `/console/agentruntime/subagents` on a local TARS server, confirmed tier catalog/list/detail rendering, selected the `researcher` subagent, returned to the Runs tab, and verified no horizontal overflow at 390px mobile width.

### Closed

- Closes #471.

## [0.31.17] - 2026-04-27

### Added

- Agent Runtime page onboarding card explaining that the page records subagent work launched from chat, including the prompt, model tier, status, response, live events, and consensus cost data when available.
- Agent Runtime empty state guide with starter chat prompts for `subagents_run` / `subagents_orchestrate` / `subagents_plan` workflows plus a direct "Open Chat" action.

### Tests

- `npm run check` in `frontend/console`
- `make console-build`
- `make build`
- `make test`
- Browser verification: Playwright opened `/console/agentruntime` on a local TARS server, confirmed the onboarding/empty-state text on desktop and mobile widths, and verified no horizontal overflow at 390px.

### Closed

- Closes #419.

## [0.31.16] - 2026-04-27

### Fixed

- Context compaction now reinjects the session's active plan state immediately after the compaction summary for automatic chat compaction, manual session compaction, `/v1/compact`, cron-bound session runs, and Telegram-bound session runs. The reinjected block includes the active plan plus `pending` / `in_progress` tasks only, so completed or cancelled tasks are not resurfaced to the LLM.
- History loading now treats the active-plan injection as part of the compaction boundary, so tiny token budgets that force-include the compaction summary also keep the preserved task state visible.
- Repeated compactions replace older injected task blocks with fresh state instead of carrying stale task snapshots forward.

### Tests

- `TestFormatTasksForInjection_ExcludesInactivePlanWithNoActiveTasks`
- `TestLoadHistory_IncludeCompactionTaskInjectionBoundary`
- `TestCompactAPI_ReinjectsActiveTasks`
- `TestHandleChatRequest_EmitsCompactionAppliedEvent`
- Browser verification: Playwright opened a local TARS server, created a session/tasks, triggered manual compaction, and confirmed the transcript contains summary + active-plan injection with completed tasks omitted.

### Closed

- Closes #392.

## [0.31.15] - 2026-04-27

### Added

- `runtime.plan_clarify_mode` config (env: `TARS_PLAN_CLARIFY_MODE`, schema dropdown in Settings → Runtime). Three values:
  - `smart` (default) — LLM evaluates ambiguity itself: asks 1–3 clarifying questions when scope/success/constraints are unclear, drafts immediately when clear.
  - `auto` — never ask, always draft immediately.
  - `ask` — always front-load 1–3 clarifying questions before drafting.
- The Planning section in the system prompt now branches on the mode. Unknown / empty values fall back to `smart` so a typo can't silently flip planning into the noisier `ask` stance. The downstream propose/approve guidance (CON-053) and runtime intervention vocabulary (CON-054) remain identical across all three modes.

### Tests

- `TestBuild_PlanningSectionClarifyModes` — locks the per-mode prompt content and verifies unknown values fall back to smart.

### Closed

- Closes #455.

## [0.31.14] - 2026-04-27

### Added

- Runtime intervention buttons in TasksPanel during `executing` / `paused` states. Plan-level toolbar offers **⏸ Pause** (cancels the in-flight chat turn first via `cancelChat`, then `plan_pause`), **▶ Resume** (flips back to executing and auto-sends `continue`), **✎ Edit Plan** (reuses CON-053 inline editor for retitle/add/remove), and **⊘ Abort** (confirm + chat cancel + `plan_abort`). Each task card gains a per-row **⏭ Skip** button when the plan is live: marks the task `cancelled` and asks the LLM to move on with a structured follow-up message ("Skip task N (title) and continue with the next pending task").
- Resume sends `continue` so the LLM picks up the next turn without the user retyping; failure of the auto-send is best-effort.

### Closed

- Closes #457.

## [0.31.13] - 2026-04-27

### Added

- Propose/approve UI in the chat TasksPanel. When the LLM moves the plan to `proposed`, the panel surfaces a "Plan ready for review" banner with three CTAs: **✓ Approve & Run** (calls `plan_approve` and auto-sends `go` so the LLM picks the next turn), **✎ Edit Plan** (per-task title/description inputs, add/remove rows, save in one batch), and **✗ Discard** (confirm + `clear`). The plan card itself now shows a colored status badge (`drafting` / `proposed` / `executing` / `paused` / `completed` / `aborted`).
- `POST /v1/admin/sessions/{id}/tasks` — drives the tasks aggregator from the console without going through the chat loop. Body shape mirrors the LLM-side tool call (`{"action":"plan_approve"}`, `{"action":"add","title":"…"}`, etc.). Backed by the same `NewTasksTool` instance the chat path uses, so state-machine guarantees (CON-051) hold uniformly across both surfaces.
- `ChatPanel.sendMessageText(text)` — programmatic submit that lets sibling panels (TasksPanel) emit follow-up turns without forcing the user back to the composer.
- Planning section in the system prompt expanded to teach the propose/approve flow (`plan_propose` → STOP → user `go` → `plan_approve`) and explain the runtime intervention vocabulary (`paused` / `aborted`).

### Tests

- `TestSessionAPI_TasksPOSTInvokesAggregator` — drives plan_set → propose → approve → invalid-transition rejection through the new endpoint.
- Browser verification: open Tasks panel, click Approve & Run, observe the chat send `go` and the LLM resume work with task 1 marked in_progress.

### Closed

- Closes #456.

## [0.31.12] - 2026-04-27

### Changed

- Renamed `config/standalone.yaml` → `config/default.yaml`. The "standalone" name was a leftover from the now-removed `runtime.mode` field; "default" matches what the file actually is. `DefaultConfigFilename`, `tars init` legacy candidates, doctor hints, Makefile, CLAUDE.md, and three test fixtures updated. The pre-rename name stays in `tars init`'s legacy candidate list so existing workspaces continue to migrate cleanly.
- `tars init` starter no longer emits `runtime.mode: standalone` (field removed in 0.31.11).
- Refreshed `config/tars.config.example.yaml` so every value matches current defaults: `claude-opus-4-7` / `claude-haiku-4-5-20251001` model IDs, `gemini-embedding-2-preview` embed model, `pulse.cron_failure_threshold=3` / `stuck_run_minutes=60` / `reflection_failure_threshold=3`, `compaction.trigger_tokens=100000` / `keep_recent_tokens=12000`, `assistant.enabled=true` / `whisper-cli` / canonical hotkey, `tools.default_set=standard`, `telegram.polling.enabled=true`, `notify.when_no_clients=true`, plus the missing `memory_hook` and `reflection_kb` role mappings. Also notes that external Go plugins are deprecated.

## [0.31.11] - 2026-04-27

### Removed (BREAKING)

- `runtime.mode` config field, `TARS_MODE` env var, and `--mode` CLI flag. The field was cosmetic from day one — server execution is decided entirely by the separate `--serve-api` boolean flag, never by Mode. The schema option, the Settings page combobox, and the startup message simply showed the value back to the user without affecting any code path.
- Settings page no longer offers a "Mode" combobox under Runtime — the field disappears automatically once removed from the schema.
- Startup stdout message changed from `tars starting in <mode> mode` to `tars startup complete (no --serve-api flag, exiting)` — describes the actual outcome instead of repeating a meaningless config value.

### Migration

- YAML parser ignores unknown keys, so existing `runtime.mode` lines in `workspace/config/tars.config.yaml` are silently dropped on next load. No user action required.

## [0.31.10] - 2026-04-26

### Added

- Plan state machine — `session.Plan` now carries a `Status` field with six states (`drafting`, `proposed`, `executing`, `paused`, `completed`, `aborted`) plus an `UpdatedAt` timestamp. State validation helper `session.ValidPlanStatus`.
- Five new `tasks` tool actions: `plan_propose` (drafting → proposed), `plan_approve` (proposed → executing), `plan_pause` (executing → paused), `plan_resume` (paused → executing), `plan_abort` (any active state → aborted). Each rejects invalid transitions with an explicit error.
- Two automatic transitions guard against LLM omissions and surface real progress: a task moving to `in_progress` auto-promotes a `proposed` plan to `executing`, and a plan flips to `completed` once every task is `completed` or `cancelled`.
- `SessionPlan.status` / `updated_at` exposed in the frontend type for upcoming UI work (CON-053 propose/approve, CON-054 runtime intervention).

### Migration

- Plans saved before this field existed have empty `Status` on disk; on load they default to `executing` so existing sessions keep their prior behavior with zero user action.

### Tests

- `TestValidPlanStatus`, `TestLegacyPlanWithoutStatusDefaultsToExecuting`
- `TestTasks_PlanSetSetsDraftingStatus`
- `TestTasks_PlanProposeDraftingToProposed` / `TestTasks_PlanProposeRejectsExecuting`
- `TestTasks_PlanApproveProposedToExecuting` / `TestTasks_PlanApproveRejectsDrafting`
- `TestTasks_AutoExecutingOnFirstInProgress`
- `TestTasks_AutoCompletedWhenAllTasksDone`
- `TestTasks_PlanPauseAndResume` / `TestTasks_PlanPauseRejectsDrafting`
- `TestTasks_PlanAbortFromAnyActiveState` / `TestTasks_PlanAbortRejectsTerminal`
- `TestTasks_PlanTransitionWithoutPlan`

### Closed

- Closes #454.

## [0.31.9] - 2026-04-26

### Fixed

- Pulse-bar `Tasks` badge now shows `(completed / total)` instead of `(in_progress / total)`. Between turns the in-progress count is almost always 0, so the badge always read `0/N` and looked broken even when work had finished. Matches the TasksPanel header. Hover tooltip surfaces the full breakdown (`N done · N in progress · N pending`).

## [0.31.8] - 2026-04-26

### Added

- `tasks_changed` SSE event — emitted after every `tasks` tool call with the live plan-goal + per-status counts so the chat pulse-bar Tasks badge stays in sync without polling.
- Initial task counts are fetched on session change so the badge reflects state from prior turns, not just the current chat-stream lifetime.

### Changed

- The chat pulse-bar `Tasks` button now displays an `(in_progress / total)` count when a plan exists (e.g. `Tasks (1/3)`) — restores the live counter that PR #291 promised but had since regressed.

### Tests

- `TestChatAPI_TasksToolEmitsTasksChangedEvent`

### Closed

- Closes #391.

## [0.31.7] - 2026-04-26

### Added

- Hardcoded `## Planning` section in the main-agent system prompt that instructs the LLM to use the `tasks` aggregator (`plan_set` / `add` / `update`) for multi-step requests. Sub-agent prompts skip the section.

### Tests

- `TestBuild_PlanningSectionPresentForMainAgent`
- `TestBuild_PlanningSectionAbsentForSubAgent`
- `TestBuild_PlanningSectionWithinBudget`

### Closed

- Closes #390.

## [0.31.6] - 2026-04-26

### Added

- Workspace-local usage signal counters in `workspace/usage/signals-YYYY-MM-DD.jsonl` for unresolved code-review questions.
- `GET /v1/usage/signals?period={today|week|month}` and `/usage signals {period}` for operator inspection.
- Narrow counters for tool calls, session tool-config updates, agent runtime persistence retries/errors, and consensus activation.
- `docs/usage-signals.md` mapping Q-011 through Q-018 to their runtime evidence source.

### Tests

- `TestTracker_RecordSignalAndSummarize`
- `TestUsageAPI_Signals`

### Closed

- Closes #386.

## [0.31.5] - 2026-04-26

### Changed (BREAKING)

- **ID-005 hard cut**: external gateway naming is now canonical `agentruntime` across HTTP routes, console routes, config/env/YAML keys, persistence paths, CLI commands, tool names, and public client types.
- Runtime persistence now defaults to `workspace/_shared/agentruntime/`, and archive files use the `agentruntime-*.jsonl` prefix.
- The legacy `/v1/gateway/*` routes and `gateway_*` / `gateway.*` config keys are intentionally not kept as compatibility aliases.

### Migration

- Replace `/v1/gateway/*` calls with `/v1/agentruntime/*` and `/console/gateway` bookmarks with `/console/agentruntime`.
- Rename `gateway_*` env/config keys and `gateway.*` YAML sections to `agentruntime_*` / `agentruntime.*`.
- Move retained runtime state from `workspace/_shared/gateway/` to `workspace/_shared/agentruntime/` if old run/channel history must be preserved.

### Tests

- `TestAgentRuntimeAPIHandler_HardCutRoutes`
- `TestLoad_AgentRuntimeHardCutIgnoresLegacyGatewayConfigKeys`

### Closed

- Closes #384.

## [0.31.4] - 2026-04-26

### Changed

- **RF-004**: `runtimeDeps` no longer stores a backward-compat `llmClient`. Server bootstrap keeps only the shared `llmRouter`, and chat/API call sites resolve the chat client through `llm.RoleChatMain` at the boundary where the client is needed.
- Agent Runtime prompt runners now use the router-backed default agent runtime role path instead of inheriting the chat-main client fallback from bootstrap. Session-bound cron and Telegram inbound paths use the same resolved chat client as the normal chat handler.

### Tests

- `TestRuntimeDepsDoesNotExposeLegacyLLMClient`
- `TestChatAPI_ResolvesChatClientFromRouter`

### Closed

- Closes #385.

## [0.31.3] - 2026-04-26

### Changed (BREAKING)

- **ID-005 PR #1 — package rename `internal/gateway` → `internal/agentruntime`**:
  - `git mv internal/gateway internal/agentruntime`
  - 모든 import path `github.com/devlikebear/tars/internal/gateway` → `github.com/devlikebear/tars/internal/agentruntime`
  - 식별자 사용 `gateway.X` → `agentruntime.X` 일괄 변경 (Runtime / SpawnRequest / AgentInfo / Run / RunStatus 등 50+ 위치)
  - 패키지 선언 `package gateway` → `package agentruntime`

### Migration

- 외부 코드가 `internal/gateway` 를 import 하던 경우 (워크스페이스 외부) `internal/agentruntime` 로 변경 필요. 단 `internal/*` 는 정의상 사용자 외부 import 불가.
- **변경 안 됨 (이번 PR)**: HTTP URL prefix (`/v1/gateway/*` 그대로), Config 필드 (`gateway_*` 그대로), workspace persistence dir (`workspace/_shared/gateway/` 그대로), 변수명/파일명/콘솔 UI 라벨. 후속 PR (Phase 2-6) 에서 단계적으로 마이그레이션.

### Why split

5 PR 분할 의 첫 단계. 패키지 이름만 먼저 바꿔 외부 호환성 (HTTP/config/persistence) 은 그대로 유지 — 각 단계에서 e2e 검증 가능. ID-005 옵션 결정은 #367 / #378.

## [0.31.2] - 2026-04-26

### Changed

- **ID-004 wrap-up — RF-049 codex advanced fields + RF-047 capability docs**:
  - `openai_codex_client.go`: `buildOpenAICodexRequestBody` 가 이제 `ClientConfig` 를 받아 `effectiveReasoningEffort` / `effectiveServiceTier` 매핑. Responses API 의 `reasoning: {effort: ...}` 객체와 `service_tier` 필드로 직렬화. 이전엔 `ReasoningEffort` / `ServiceTier` 옵션이 silent 무시 (RF-049).
  - `docs/llm-providers.md` 신규 — ChatOptions × Provider capability 매트릭스 + wire format 디테일 (specific tool / json_schema / reasoning / service_tier 표). 향후 `internal/llm` 의 wire-format converter 변경 시 같은 PR 에서 갱신할 것 (문서에 명시) (RF-047).

### Tests

- `TestOpenAICodexClient_ReasoningEffortAndServiceTier` — `reasoning.effort=high` 객체 + `service_tier=priority` 직렬화 검증.

### Closed (#366 / ID-004 종결)

이 PR 로 ID-004 옵션 (2) Phase 1+2 + 작은 후속 (RF-049/047) 완전 종결. 잔여 항목 (옵션 (3) 의 Gemini-native responseSchema/caching, 옵션 (5) 의 gemini-compat deprecate) 은 별도 RF/issue 로 트래킹하거나 사용자 결정 시 재개.

## [0.31.1] - 2026-04-26

### Changed

- **ID-004 Phase 2 — openai_codex parity + PDF + default model (RF-046 / RF-048 / RF-064)**:
  - `openai_codex_client.go`: 하드코딩된 `tool_choice="auto"` 제거 → `toOpenAIToolChoice(opts.ToolChoice)` 헬퍼 사용 (Phase 1 와 동일 wire format). Caller 가 nil 을 보내면 `ToolChoiceAuto()` 로 fallback 해 종전 행동 유지.
  - `openai_codex_client.go`: 신규 `toCodexTextFormat` — Responses API 의 `text.format` 봉투 (Chat Completions 의 `response_format` 과는 다름). `json_schema` 변형은 봉투 최상위에 `name/schema/strict` 펼침.
  - **PDF placeholder 명시 에러 (RF-046)**: `openai_compat_client.go` / `openai_codex_client.go` 가 메시지에 `ContentBlocks[*].Type == "document"` 가 있으면 build 단계에서 `pdf_unsupported_by_provider` ProviderError 를 반환. 이전엔 `[Attached PDF document]` placeholder 로 조용히 흘려보냈음 — 모델은 그걸 throwaway 노트로 취급해 사용자 의도 손실.
  - **Default Anthropic 모델 갱신 (RF-064)**: `defaultAnthropicModel` `claude-3-5-haiku-latest` → `claude-haiku-4-5-20251001`. Claude 4.x 가 현재 최신 패밀리. `defaultOpenAIModel` (gpt-4o-mini), `defaultGeminiModel` (gemini-2.5-flash) 는 현재 가용 최신으로 유지.

### Tests

- `TestOpenAICodexClient_ToolChoice_Specific` — 객체 wire format 검증
- `TestOpenAICodexClient_ResponseFormat_JSONSchema` — `text.format` 봉투 + strict 검증
- `TestOpenAICodexClient_PDFUnsupportedError` / `TestOpenAICompatibleChat_PDFUnsupportedError` — PDF 차단 에러 검증

### Out of scope (별도 PR)

- Provider capability 매트릭스 문서화 (RF-047)
- Gemini-native responseSchema / caching (Phase 3+)
- Codex ChatOptions silent ignore 잔여 (RF-049)
- Provider registry (RF-066) / yaml_paths DRY (RF-065)

## [0.31.0] - 2026-04-26

### Changed (BREAKING)

- **ID-004 Phase 1 — ChatOptions strict tool & response controls (RF-042 / RF-048 partial)**: `llm.ChatOptions.ToolChoice` 가 `string` → `*llm.ToolChoice` 구조체로 변경. 새 헬퍼 `llm.ToolChoiceAuto/None/Required/Specific(name)` 로 모든 호출자 마이그레이션. `ChatOptions.ResponseFormat *llm.ResponseFormat` 신규 필드 (text / json_object / json_schema, OpenAI-style strict 토글).
- **OpenAI compat client**: `tool_choice` 가 mode 별로 정확한 wire format 으로 직렬화. specific tool 은 `{"type":"function","function":{"name":"…"}}` 객체. `response_format` 은 `{"type":"json_schema","json_schema":{"name","schema","strict"}}` 봉투. 이전엔 string 만 그대로 forwarding 했고 specific tool 은 사실상 미지원이었음.
- **Anthropic / Gemini-native**: 새 `*ToolChoice` 받게 변환 함수 시그니처 업데이트. anthropic 은 specific tool 이미 지원 (`tool_choice: {type: tool, name: …}`). gemini-native 는 specific 일 때 `functionCallingConfig.mode=ANY + allowedFunctionNames=[name]` 으로 매핑 (Google Live API 표준).
- **subagents_plan (RF-042 직접 해소)**: planner Chat 호출에 `ResponseFormat: json_schema` 적용. OpenAI-호환 planner 에서는 markdown 펜스/문장 잡음 없이 schema-검증된 JSON 출력. 기존 정규화 레이어 (id 유일성, 참조 재작성) 는 그대로 유지.
- `agent.RunOptions` 에 `ResponseFormat *llm.ResponseFormat` 신규 필드 (loop 전 iteration 으로 전달).

### Migration

`ChatOptions.ToolChoice = "required"` 같은 string 호출 코드는 더 이상 컴파일되지 않음. `llm.ToolChoiceRequired()` / `llm.ToolChoiceAuto()` / `llm.ToolChoiceNone()` / `llm.ToolChoiceSpecific("tool_name")` 헬퍼로 교체. ResponseFormat 사용 시: `&llm.ResponseFormat{Type: llm.ResponseFormatJSONSchema, Name: "…", Schema: rawJSON, Strict: true}`.

### Out of scope (Phase 2 — 별도 PR)

- `openai_codex_client.go` 의 `tool_choice="auto"` 하드코딩 제거 (RF-048 잔여)
- PDF placeholder 명시 에러 (RF-046)
- Default model 갱신 (RF-064)

## [0.30.2] - 2026-04-26

### Reverted

- **PR #377 (ID-003 B web aggregator)** 전체 revert. `web_search` 와 `web_fetch` 가 다시 분리 툴로 복귀. `web` 단일 aggregator + `web_search`/`web_fetch` alias + tool_groups 변경 모두 되돌림.

### Why

`web_search` 와 `web_fetch` 는 LLM workflow 상 성격이 다른 작업 (snippet 탐색 vs URL 본문 가져오기) 이고, 더 큰 정책상 *위험도가 다른 빌트인 툴은 단일 aggregator 로 묶지 않는다* 는 결정 (file aggregator 검토 중 발견된 권한 모델 한계 — `read_file → file` alias 가 `ToolsEnabled` allowlist 정밀도를 깨뜨림 + high-risk 분류 불가능). 같은 사유로 ID-003 issue 자체 폐기.

### Migration

기존 `web` 호출 LLM 코드/스킬은 다시 `web_search` / `web_fetch` 분리 호출로 돌아가야 함. (PR #377 머지 직후 한 세션 분량이라 외부 영향 거의 없음.)

## [0.30.0] - 2026-04-26

### Removed (BREAKING)

- **ID-001**: Knowledge Base (KB Wiki) 시스템 전체 제거. chat path 통합 0% 정량 증거 + KB note semantic 인덱스 등록 0% + read 통합 ~0% → 사용자 결정 *"완전 제거. 필요할 때 다시 구현하겠음"*.
  - `internal/memory/knowledge.go` (840 줄) + `internal/memory/knowledge_test.go` (137 줄) 삭제. `KnowledgeStore`, `KnowledgeNote`, `KnowledgeUpdate`, `KnowledgeListOptions`, `KnowledgeNotePatch`, `KnowledgeGraph`, `KnowledgeGraphNode`, `KnowledgeGraphEdge`, `KnowledgeLink` 모두 삭제.
  - `internal/tool/knowledge_aggregator.go` + `internal/tool/memory_kb.go` + `internal/tool/memory_kb_test.go` 삭제. `knowledge` aggregator 빌트인 툴 + `memory_kb_*` 4 alias 모두 제거.
  - `internal/tarsserver/handler_memory.go` 의 `/v1/memory/kb/graph` + `/v1/memory/kb/notes` (POST/GET) + `/v1/memory/kb/notes/{slug}` (GET/PATCH/DELETE) HTTP 라우트 + `decodeKnowledgePatchRequest` 헬퍼 모두 제거. tests 도 같이 정리.
  - `internal/reflection/job_memory.go` 의 `compileKnowledge` 함수 (nightly LLM KB 컴파일) + `derivation.go` 의 `shouldCompileKnowledge` 게이트 제거. nightly memory 작업은 experience derivation 만 남음.
  - `internal/tool/memory_search.go` 의 `include_knowledge` 파라미터 + `searchKnowledgeNotes` 헬퍼 제거.
  - `internal/memory/Backend` 인터페이스에서 6 KB 메서드 (`ListKnowledgeNotes`/`GetKnowledgeNote`/`ApplyKnowledgePatch`/`ApplyKnowledgeUpdate`/`DeleteKnowledgeNote`/`KnowledgeGraph`) 제거.
  - `internal/tool/tool_groups.go` 의 `knowledge` → `memory` group 매핑 제거.
  - **Frontend**: `MemoryCenter.svelte` 의 Knowledge 탭 + 관련 state/handlers 제거 (909 → 551 줄, **-358 줄**). `lib/api.ts` 의 6 KB 함수 + `KnowledgeGraph`/`KnowledgeNote` import 제거. `lib/types.ts` 의 KB 타입 5종 제거. `lib/router.ts` 의 `/console/knowledge` alias 제거.
  - `tarsserver/main_options.go` chat 시스템 프롬프트의 `include_knowledge`/`knowledge(action=...)` 가이드 제거.

### Migration

KB 가 필요해지면 미래 PR 에서 재구현. 현재 사용자 워크스페이스의 `workspace/memory/wiki/notes/*.md` 파일은 read-only 자료로 남아있음 (TARS 가 더 이상 read/write 안 함). 사용자가 직접 보존하거나 삭제 가능.

### Net diff

총 ~2.2k 줄 감소 (Go ~1.5k + Svelte 358 + TS ~50 + tests 정리).

## [0.29.2] - 2026-04-26

### Changed

- **ID-002 (a)**: 시스템 프롬프트의 정체성 헤더 (`You are TARS, a personal AI assistant.`) 가 코드에서 IDENTITY.md 의 default content 로 이동. 사용자가 워크스페이스의 IDENTITY.md 를 편집해 어시스턴트 정체성을 자유롭게 재정의 가능. `Current time` 동적 line 과 `## Response Formatting` 가이드라인은 그대로 builder.go 에 유지 (runtime 제약 + 출력 품질 일관성 보장).

## [0.29.1] - 2026-04-26

### Changed

- **RF-053**: `gateway.Runtime.finalizeRunLocked` (200줄) 분할 — `applyFailedFinalState`(실패 상태 + run_failed 이벤트), `applyCompletedFinalState`(성공 상태 + run_finished 이벤트), `commitRunFinalization`(공통 tail: history trim + state version bump + run summary append + 단일 publish) 3 함수로 분리. 동작 동일, 향후 동시성 invariant 변경이 한 곳에 집중되도록 정리.

### Removed

- **RF-055**: `gateway.Runtime` 의 dead/demo 노드 시스템 전체 제거. `Runtime.Nodes()` / `NodeDescribe` / `NodeInvoke` 메서드 + `defaultNodes()` (`echo`/`clock.now`/`sessions.latest` 데모 노드) + `internal/gateway/runtime_nodes.go` 파일 + `gateway.NodeInfo` 타입 + `GatewayStatus.Nodes` 필드 모두 삭제.
- **RF-055**: `tool.NewNodesTool` 빌트인 툴 + `cfg.ToolsNodesEnabled` config 필드 + 관련 schema/input/yaml/test 항목 삭제. 데모 외 사용 사례 0건이었음.

## [0.29.0] - 2026-04-26

### Removed (BREAKING)

- **RF-007**: 빌트인 Go 플러그인 시스템 자체 제거. `plugin.BuiltinPlugin` 인터페이스 + `RegisterBuiltin` / `BuiltinPlugins` + `extensions.Manager.initBuiltinPlugins` + `tools_provider: builtin:<id>` 분기 모두 삭제.
- **RF-007**: `internal/browserplugin` (브라우저 자동화 빌트인 플러그인 — 유일 사용자) 디렉토리 전체 삭제. 의존했던 `internal/browser` (Chrome/CDP/Playwright runtime), `internal/vaultclient` (HashiCorp Vault SDK 클라이언트), `internal/approval` (OTP manager) 패키지도 함께 삭제.
- **RF-007**: HTTP API `/v1/browser/*` (status/profiles/login/check/run) 6 엔드포인트 + `/v1/vault/status` 제거.
- **RF-007**: tarsclient 의 `/browser` / `/vault` REPL 명령 + `pkg/tarsclient` 의 `BrowserState` / `BrowserProfile` / `BrowserLoginResult` / `BrowserCheckResult` / `BrowserRunResult` / `VaultStatusInfo` 타입 + `BrowserStatus` / `BrowserProfiles` / `BrowserLogin` / `BrowserCheck` / `BrowserRun` / `VaultStatus` 클라이언트 메서드 모두 삭제.
- **RF-007**: config 의 `VaultConfig` + `BrowserConfig` 임베디드 그룹 전체 + `ToolsBrowserEnabled` 필드 제거 (총 20+ 필드, env var 매핑, schema 메타, defaults, yaml path 매핑까지). 사용자 워크스페이스의 `tars.config.yaml` 에 `vault:` 또는 `browser:` 블록이 있으면 silently 무시됨.
- **RF-009**: 외부 플러그인의 HTTP 라우트 등록 경로 폐쇄. `extensions.Manager.CollectHTTPHandlers` 함수 + `plugin.HTTPHandlerEntry` 타입 + 매니페스트 `http_routes` 처리 모두 제거. 외부 플러그인은 더 이상 HTTP 라우트를 노출할 수 없음 — RF-009 옵션 (a) 적용. 라우트가 필요한 도메인 기능은 sidecar 프로세스 + 자체 포트로 운영해야 함.

### Migration

브라우저 자동화 / vault auto-login 기능을 사용하던 사용자는 외부 도구로 마이그레이션 필요:
- **브라우저 자동화**: Chrome DevTools MCP server, Playwright MCP server, 또는 사용자 정의 skill+CLI (CLAUDE.md 의 *"Default pattern: skill (.md) + companion CLI"*).
- **OTP / vault**: 별도 secrets manager + skill+CLI 호출. TARS 코어는 더 이상 vault SDK 통합을 제공하지 않음.

## [0.28.5] - 2026-04-26

### Security

- **RF-008**: 플러그인 lifecycle 훅의 임의 shell 명령 실행 (`sh -c`) 완전 제거. 이전엔 플러그인 manifest 의 `lifecycle.on_start: "echo ..."` 같은 문자열이 그대로 셸로 실행되어 외부 install 플러그인이 TARS 프로세스 환경 (vault 토큰, `~/.aws`, `~/.kube` 등) 에 임의 접근 가능했음.
  - `Lifecycle.OnStart` / `OnStop` 타입을 `string` → `*LifecycleHook { Tool string, Args json.RawMessage }` 로 변경. 빌트인 툴 호출 디스크립터 형식만 허용.
  - `LifecycleDeniedTools` deny-list (`bash` / `exec` / `shell_exec` / `process`) — manifest 파싱 시 + 훅 실행 시 두 번 검증 (defense-in-depth).
  - 기존 string 형식 manifest 는 명확한 마이그레이션 메시지와 함께 거부 (`"plugin manifest uses removed string form lifecycle.on_start; replace with object {tool, args}"`).
  - `runLifecycleHooks` 가 `LifecycleToolResolver` 를 통해 빌트인 툴 호출. resolver 가 nil 이면 declared 훅마다 "no tool resolver available" diagnostic 1줄 (현재 wiring 미완 — 향후 PR 에서 user-surface tool registry 연결).
- **RF-008 보강**: `extensions.Manager.Reload` 가 `plugins_allow_mcp_servers=true` 활성화 + plugin-declared MCP server 가 있을 때 startup WARN 로그. 플러그인 manifest 의 `mcp_servers` 필드도 외부 프로세스 실행 = sh-c 와 같은 카테고리 위험 표면이므로, 활성화 시 운영자에게 *"verify each plugin source is trusted"* 강조.

### Changed

- `extensions.Options` 에 `LifecycleToolResolver` 필드 추가 (현재 caller 는 nil 전달; 빌트인 툴 호출 wiring 은 후속 PR).
- `internal/plugin/manifest.go` validation 강화 — `rejectLegacyShellLifecycle` + `validateLifecycleHook` 로 양 단계 검증.

### Tests

- `internal/extensions`: lifecycle 훅 6 케이스 (resolved tool 호출 / deny-listed / unknown / tool error / nil resolver / no hooks)
- `internal/plugin`: 2 신규 케이스 (legacy string form 거부 / deny-listed tool 거부)

## [0.28.4] - 2026-04-26

### Added

- `internal/atomicwrite` 패키지 — TARS state file 의 표준 crash-safe write 헬퍼. tmp 파일 생성 → write → fsync → close → rename. 부모 디렉토리 자동 생성. unit test 5개 (new file / parent dir / overwrite / no temp leftover / read-only dir failure preserves original) (RF-059/068)

### Changed

- `cron.Store.save` (jobs.json 저장) 와 `cron.Store.pruneRunFile` (run history 트리밍) 가 `os.WriteFile` 대신 `atomicwrite.Write` 사용 — partial write 가능성 제거 (RF-068)
- `session.Store.saveIndex` (sessions.json) 와 `session.Store.SaveTasks` (tasks per session) 가 `atomicwrite.Write` 사용 (RF-059)
- `memory.KnowledgeStore` 의 노트 마크다운 / `index.md` / `graph.json` 3 write 경로가 `atomicwrite.Write` 사용
- `memory.saveEntries` (semantic 인덱스 entries.jsonl) 가 weak local `writeAtomicFile` (tmp + rename, no fsync) 대신 `atomicwrite.Write` 사용 — fsync 추가
- `gateway.writeJSONAtomic` (runs.json + channels.json) 가 `atomicwrite.Write` 로 위임 — gateway 내부 중복 구현 제거

이번 PR 의 가치: persistence anti-pattern 카테고리 정리 (5 사례 누적 → 0). 향후 SQLite 마이그레이션 (RF-017/021/058/067) 결정 시 첫 단계에서 단일 helper 만 교체하면 되도록 사전 정리.

## [0.28.3] - 2026-04-26

### Changed

- `pulse.Runtime.Start()` 가 `pulse_active_hours` / `pulse_timezone` 를 startup 에 1회 검증. 잘못된 값이면 ERROR 로그 1줄을 남기고 fail-soft (always-active) 로 진행. 운영자가 부팅 직후 로그만 봐도 잘못된 설정을 발견 가능 (RF-014)
- `pulse.Scanner.scanCron` / `scanDisk` 가 source 호출 (`cron.List` / `ops.Status`) 실패 시 silent 가 아닌 WARN 로그 출력. 동작은 그대로 (해당 tick 의 시그널만 skip) (RF-014)
- `pulse.Scanner.scanStuckRuns` 의 `parseRunTimestamp` 실패 시 WARN 로그 (run_id 포함). 손상된 timestamp 가 있는 run 을 stuck-run 검사에서 제외하는 동작은 그대로 (RF-014)
- `memory.FileBackend.AppendExperience` 가 caller 의 context 를 `IndexExperience` 에 그대로 전달 (이전엔 `context.Background()` 를 강제 사용 → caller cancellation 무시). 또한 indexing 실패 시 WARN 로그 (experience 저장은 성공, 검색 인덱싱만 실패) (RF-014)
- `memory.loadEntries` 가 손상된 JSONL line 을 skip 할 때 WARN 로그 (path/line/error). 누적 skip 수가 있으면 함수 종료 시 요약 로그 — "consider rebuilding" 힌트 (RF-014)

## [0.28.2] - 2026-04-26

### Changed

- `tarsserver`: 부트스트랩 순서 재구성 — config 를 cobra.Execute 이전에 로드, 최종 logger config 를 CLI+config 에서 도출, `setupRuntimeLogger` 를 단 한 번만 호출. config 로드 실패 시 panic. `newRootCmd` 가 pre-loaded `cfg` 를 인자로 받음. `buildRuntimeDeps` 도 cfg 를 인자로 받아 두 번 로드하지 않음. 이전 두 단계 logger 셋업 (CLI-only → config 로드 후 reconfigure) 에서 첫 번째 lumberjack handle 이 누수되던 문제 해소 (RF-002)
- `plugin.Source` 에 `Priority()` 메서드 추가 + `Load` 가 sources 를 priority 로 자동 정렬. 호출자 슬라이스 순서와 무관하게 일관된 머지 결과 (workspace > user > bundled). 동일 priority 내 stable sort 유지 (RF-013)
- `reflection.MemoryJob.compileKnowledge` 시그니처 `bool → (bool, []string)`. router/list/chat/json/apply 5 silent failure 경로가 prefix 가 붙은 에러 문자열로 `JobResult.Details["errors"]` 에 누적 (RF-016)
- `memory.normalizeSemanticTerms` + `prompt.normalizeRelevantTerms` stopwords 에 한국어 조사/대명사/지시어 추가 (`나/내/너/그/이/저`, `는/은/이/가/을/를`, `의/도/와/과`, `이거/저거/그거`, `뭐/뭐였지/뭐지/뭐야`, `선호/취향/좋아/좋아요/좋아함`). KR 쿼리 매칭 점수가 조사로 부풀려지던 문제 해소 (RF-018)
- `tool.dispatchAction` 가 `aliasFns ...func(map[string]json.RawMessage)` variadic 옵션을 받도록 확장. `automation.normalizeAutomationActionInput` 가 본문 복제 대신 `dispatchAction(params, aliasAutomationJobID)` 한 줄 호출로 단순화 (RF-028)
- `gateway.Runtime.ReportsRuns/ChannelsByWorkspace` 에 `GatewayArchiveEnabled` 플래그가 *디스크 archive* + *report endpoint 가시성* 두 의미를 겸한다는 docstring 추가. 분리는 ID-005 config 마이그레이션과 결합 (RF-057)

### Removed

- `tarsserver/main_serve_api.go` 의 dead `_ = telegramDeliveryCounter` 라인. pulse wiring 은 helpers_pulse.go 에서 이미 완료된 상태였음 — 잔재 정리 (RF-006)
- `internal/memory/knowledge.go` 의 `KnowledgeStore.nowFn` 필드 + 초기화. `Upsert` 가 `time.Now().UTC()` 를 직접 호출. 외부 주입 경로가 없는 채 stub 만 있던 의존성 제거 (RF-020)
- `internal/llm/router.go` 의 `Router.Close()` interface 메서드 + `multiTierRouter.Close()` no-op 구현. 호출자 0건 + Client interface 에 Close 가 없어 cleanup 할 게 없는 reserved-for-future stub (RF-044)
- `internal/llm/fallback_client.go` + `fallback_client_test.go` 전체. production wiring 0건의 reserved-for-future 구현. 필요 시점에 다시 추가 (RF-044)

### Follow-ups

이번 PR 도 Tier B 의 mechanical/independent 항목만. 결정 의존 항목은 별도:
- ID-001 ~ ID-005: GitHub issues #363-#367
- 70+ RF 우선순위: `docs/code-review/findings/refactor.md`

## [0.28.1] - 2026-04-25

### Changed

- `memory_search` 의 `include_sessions` 기본값 `false` → `true` (description 의도와 일치, RF-038)
- `Compaction.CompactOptions` 에 `keepRecent` 3-strategy 우선순위 docstring 추가 (RF-060)
- `LLMProviderSettings.ServiceTier` 가 provider-level default 임을 docstring 으로 명시 (tier-level 이 우선) (RF-063)
- `gateway/runtime_run_execute.go` `finalizeRunLocked` 가 동일 event 를 두 번 publish 하던 동작을 한 번으로 통합 (RF-054)
- `KnowledgeStore.Graph()` 자기치유 로직 단순화: 누락/손상/legacy 3 경로 → 단일 rebuild fallback (RF-022)
- `tool.Registry.Register` 가 같은 이름 중복 등록 시 silent overwrite 대신 warn 로그 출력 (RF-026)
- `cron.computeBackoffDuration` 의 magic number 를 documented const (`backoffBaseDuration`/`backoffMaxMultiplier`/`backoffMaxDuration`) 로 추출 (RF-070)

### Removed

- 사용되지 않는 deprecated 플래그 `--run-once` / `--run-loop` (`tars serve`) 와 관련 ServeOptions 필드, mutually-exclusive 검증, deprecation warning 모두 제거. pulse 는 서버 시작 시 자동 실행됨. 외부 자동화 스크립트가 이 플래그를 넘기면 `unknown flag` 에러가 발생하므로 호출부 수정 필요 (RF-001)
- `runtimeDepsError` 의 `daily_log` 좀비 case label — 어디서도 생성되지 않는 dead branch (RF-005)
- `internal/memory/semantic.go` 의 dead code 7 블록 (`indexState` 타입, `loadIndexState`/`saveIndexState`, `readDoc`, `firstMeaningfulParagraph`, 자체 `min`) (RF-019)
- `internal/prompt/builder.go` 자체 `max`/`min` 함수 (Go 1.25 built-in 사용) (RF-019)
- `internal/tool/list_dir.go` 자체 `min`/`minInt` 함수 (Go 1.25 built-in 사용) (RF-019)
- `internal/cron/helpers.go` 자체 `min` 함수 (Go 1.25 built-in 사용) (RF-019/RF-069)
- `internal/prompt/memory_retrieval.go` 의 죽은 fallback matcher (`collectProjectDocumentMatches`, `collectBriefMatches`, `classifySourceTag` 의 `projects/` + `_shared/` 분기) — project 패키지 제거 후 잔재 (RF-023)
- `IsExecToolName` 의 이중 정규화 (CanonicalToolName 한 번 호출로 단순화) (RF-027)
- `exec` tool 의 undocumented `cmd` alias (schema 에 `command` 만 정의됨) (RF-031)
- `provider="codex-cli"` removed-alias error stub 3 줄 (RF-043)
- consensus strategy `vote` schema enum (구현 미완 — 사용 시 runtime 에러였음. enum 을 `["synthesize"]` 만으로 축소) (RF-052)
- `runtimeDeps.sessionStoreResolver` 의 잉여 첫 nil 초기화 (RF-003)

### Follow-ups

이번 PR 은 Tier A (mechanical / silent acceptance / docstring) 만 정리. 사용자 결정이 필요한 큰 작업은 별도 추적:

- ID-001 ~ ID-005 의사결정: GitHub issues #363-#367
- 70+ RF 우선순위 매트릭스: `docs/code-review/findings/refactor.md`

## [0.28.0] - 2026-04-19

### Removed

- `research_report` tool and `internal/research` package — the deep-research workflow is no longer part of the supported surface
- `internal/schedule` package, `/v1/schedules` HTTP routes, and `tars schedule` CLI subcommand — one-shot scheduling is replaced by cron entries (cron already accepts natural-language `@at` expressions)
- `schedule_*` tool aliases (e.g. `schedule_create`, `schedule_cancel`) — use cron tools instead

### Migration

- Users who relied on `tars schedule`/`schedule_*` tools should register a one-shot cron job: `cron_create` accepts `@at <natural language time>` expressions via the existing `scheduleexpr` parser (e.g. `@at "tomorrow 9am"`)
- The `/v1/schedules` endpoints return 404 — update any external client to call `/v1/cron` instead

## [0.27.1] - 2026-04-12

### Fixed

- Console no longer hangs when switching chat sessions rapidly; SSE connections are now shared via a singleton EventSource instead of per-component instances that exhausted the browser's HTTP/1.1 connection limit
- Compaction deadlock resolved: auto-compaction no longer re-acquires the transcript file lock by reusing already-read messages via PreloadedMessages
- `--verbose` flag now correctly overrides `log_level` from workspace config, fixing missing HTTP debug logs
- Manual compact via console now uses aggressive thresholds (keepRecent=5, tokens=2000) so it always performs meaningful work

### Added

- HTTP request start logging: "http request started" debug log emitted before handler execution for visibility even when handlers block
- Compact result feedback: API returns detailed token counts and reason; console shows a feedback banner with message count, percentage saved, or skip reason

## [0.27.0] - 2026-04-12

### Changed

- Session compaction now uses rune-based CJK-aware token estimation instead of byte-length heuristic, improving accuracy for Korean/Chinese/Japanese content
- Deterministic summary restructured from 6 overlapping sections to 4 deduplicated sections (Topic, Key Decisions, Active Identifiers, Current State), reducing summary size by 59%
- LLM summary input upgraded from fixed 80-message x 240-char limit to 8K token budget with proportional content allocation

### Added

- Pre-compaction tool result pruning: long tool outputs (>200 chars) replaced with placeholder to prevent code dump pollution in summaries
- Stacking carry-forward: previous compaction summaries are detected and passed as Prior Context, preserving information across re-compactions
- Exported `EstimateMessageTokenCost` function for external use

## [0.26.1] - 2026-04-12

### Fixed

- Console sidebar now displays the server version dynamically from `/v1/status` instead of a hardcoded string
- Zero-time dates (`0001-01-01T00:00:00Z`) now display as "never" instead of absurd relative times like "739717d ago" across all console components
- Console static assets are now accessible in all auth modes; previously `external-required` mode blocked the SPA from loading
- Legacy config key detection no longer false-positives on the valid `llm_role_defaults` key

## [0.26.0] - 2026-04-12

### Added

- Hierarchical YAML config loading and patching across runtime, automation, gateway, tools, browser, vault, channels, and extensions, including migration-safe reads from existing flat keys
- Structured `/console/config` metadata and editing support for provider pools, tier bindings, nested object settings, and list-based settings such as allowlists and extra directories

### Changed

- Starter config generation, checked-in standalone defaults, and the shipped example config now use the hierarchical schema as the canonical layout
- README and Getting Started examples now describe the current console-first flow and nested config model instead of removed flat-key and project-oriented flows

### Fixed

- Settings patches written from the console now preserve the preferred nested YAML layout instead of reintroducing legacy flat keys into updated config files

## [0.25.0] - 2026-04-12

### Added

- Group-based tool policy controls across session config, workspace gateway agents, and the console tool configuration surface, including structured blocked-tool diagnostics and a manual verification guide for the Hermes improvement bundle
- Gateway provider override metadata, run detail APIs, live run events, consensus execution mode, and a dedicated console run view for inspecting multi-agent executions
- A file-backed memory backend interface that now powers memory APIs and tools behind a common abstraction

### Changed

- Chat compaction now exposes configurable trigger and retention knobs, supports deterministic mode and timeout-bounded LLM fallback, and reports compaction telemetry to the console context monitor
- Subagent orchestration can now carry per-task provider override and consensus settings through the agent runtime runtime and persistence layer

### Fixed

- Session tool group allow/deny rules now remain effective even when custom session tool mode is enabled without an explicit tool allowlist
- Chat context previews now persist and report the last applied compaction mode, and gateway agent list responses now include tier and provider override metadata

## [0.24.1] - 2026-04-05

### Fixed

- Cron jobs created from the chat tool inside a regular console chat session are now correctly bound to that session instead of silently becoming global; empty-kind chat sessions are treated as session-bound contexts, matching the behavior already available to the `kind=session` and `kind=main` paths
- Chat page now auto-refreshes when a background cron job delivers a result to the currently open session, and `[CRON]`/`[REMINDER]` transcript entries are no longer hidden from history so users can see why a scheduled run fired

## [0.24.0] - 2026-04-05

### Added

- Chat right panel now includes a dedicated `Cron` tab so main chats can manage global cron jobs and regular chats can manage only their bound session cron jobs in context
- Reminder cron jobs now deliver deterministically: global reminders post into the main chat session and send Telegram notifications when a target chat is available, while session-bound reminders stay inside their bound chat session

### Fixed

- `cron(action=create)` now accepts reminder-style aliases like `task_type`, `message`, and `title`, and can parse natural schedules such as `in 1 minute`
- Cron creation from chat now respects the current session kind by defaulting main chats to global/main-target jobs and regular chats to session-bound jobs

## [0.23.0] - 2026-04-05

### Added

- Session-bound cron jobs with optional `session_id` binding, so scheduled runs can reuse a chat session's tool and skill policy, work dirs, prompt override, and recent history
- User-visible cron audit logs appended to `artifacts/<session_id>/cronjob-log.jsonl` for bound jobs and `artifacts/_global/cronjob-log.jsonl` for global jobs
- Cron API, CLI, and console surfaces now show cron execution scope and session binding metadata

### Fixed

- Tasks panel no longer crashes when empty or legacy session task payloads omit the `tasks` array

## [0.22.0] - 2026-04-05

### Added

- Session-aware Files panel flows for chat: artifact deep links from messages, typed file previews, and workspace folder creation from both the browser and the directory picker
- Rich file preview modes for markdown render/raw text, syntax-highlighted code, zoomable images, and binary-file notices

### Fixed

- Session artifact tracking now keeps canonical paths, avoids duplicate entries, and opens the correct file reliably from chat history and the Files panel
- Session workdirs now always keep the mandatory `artifacts/{sessionId}` directory first, normalize stored paths, and repair misresolved `workspace/workspace/artifacts/...` file writes
- Workspace file APIs now handle absolute and relative artifact paths consistently, preventing transient or persistent 404s in file preview dialogs

## [0.21.0] - 2026-04-04

### Added

- Tasks panel in chat UI — view session plan, task progress bar, and task cards with status badges
- `GET /v1/admin/sessions/{id}/tasks` API endpoint for fetching session tasks
- Workspace file browser API: `GET /v1/workspace/files?path=` for directory listing and file content preview
- Tasks toggle button in chat pulse bar with live task count

## [0.20.0] - 2026-04-04

### Added

- Session-scoped `tasks` tool with plan + task management (actions: plan_set, plan_get, add, update, remove, list, clear)
- Tasks are stored per-session in `{sessionID}.tasks.json`, archived to memory when replaced
- Tool group utilities (`tool.KnownToolGroups`, `tool.ExpandToolGroups`, `tool.ExpandToolPatterns`) for agent policy resolution

### Removed

- **Breaking:** Removed entire project system (`internal/project/` package, ~30 files)
- Removed project tools (`project`, `project_work`, `project_brief` aggregators)
- Removed project API routes (`/v1/projects`, `/v1/project-briefs/`)
- Removed project CLI commands (`tars project list/get/activity/autopilot`)
- Removed project-related gateway integration (`project_task_runner`)
- Removed `Session.ProjectID` field and `SetProjectID()`, `EnsureWorker()` methods
- Removed worker session type (sessions are now `main` or general)
- Removed project frontend pages (`Projects.svelte`, `ProjectView.svelte`)
- Removed `project-swarm` plugin

### Changed

- Session tasks replace project-based task management with a simpler, session-scoped model
- System prompt rules updated to guide LLM on tasks tool usage
- Gateway agent policy resolution simplified (no longer depends on project package)

## [0.19.0] - 2026-04-04

### Changed

- **Tool consolidation: 71 → 27 built-in tools** using aggregator pattern
  - `memory` aggregator (replaces memory_save, memory_search, memory_get)
  - `knowledge` aggregator (replaces memory_kb_list/get/upsert/delete)
  - `workspace` aggregator (replaces workspace_sysprompt_get/set, agent_sysprompt_get/set)
  - `project` aggregator (replaces project_create/list/get/update/delete/activate)
  - `project_work` aggregator (replaces project_board/activity/dispatch/state tools)
  - `project_brief` aggregator (replaces project_brief_get/update/finalize)
  - `session` aggregator (replaces sessions_list/history/send/spawn/runs, agents_list, session_status)
  - `ops` aggregator (replaces ops_status/cleanup_plan/cleanup_apply)
  - `cron`/`heartbeat` aggregators: individual sub-tools removed from registry
  - Schedule tools absorbed into cron; file I/O aliases (read/write/edit) removed
- System prompt tool routing rules now explicitly guide LLM to use `workspace` for user profile updates
- Tool group expansion updated to recognize aggregator names (`memory`, `knowledge`)
- High-risk tool classification updated for aggregator names

### Removed

- SOUL.md removed from sysprompt specs, bootstrap files, and prompt builder (fully absorbed into IDENTITY.md)
- Individual cron/heartbeat sub-tools removed from tool registry (aggregators remain)
- Schedule tools removed (use cron aggregator instead)
- File I/O short aliases (`read`, `write`, `edit`) removed — use `read_file`, `write_file`, `edit_file`

## [0.18.0] - 2026-04-04

### Added

- Dedicated system prompt built-in tools: `workspace_sysprompt_get`, `workspace_sysprompt_set`, `agent_sysprompt_get`, `agent_sysprompt_set`
- Explicit system prompt management API endpoints: `/v1/workspace/sysprompt/files` and `/v1/workspace/sysprompt/file`
- Dedicated System Prompt console page at `/console/sysprompt` for managing `USER.md`, `IDENTITY.md`, `AGENTS.md`, and `TOOLS.md`

### Changed

- Workspace bootstrap metadata now treats `USER.md` as user identity, `IDENTITY.md` as TARS persona, `AGENTS.md` as agent operating rules, and `TOOLS.md` as tool guidance
- Prompt-source files can now be managed through domain-specific sysprompt surfaces instead of relying only on generic file tools

## [0.17.0] - 2026-04-04

### Added

- Memory management API endpoints for durable memory assets and search testing: `/v1/memory/assets`, `/v1/memory/file`, `/v1/memory/search`
- Dedicated Memory console page at `/console/memory` for inspecting and editing `MEMORY.md`, `memory/experiences.jsonl`, daily durable memory files, semantic index artifacts, and the knowledge base in one place
- In-console memory search test harness with toggles for `MEMORY.md`, daily logs, session history, and opt-in knowledge-base lookup

### Changed

- `memory_save` now writes durable memory to both `memory/experiences.jsonl` and `MEMORY.md`
- `memory_search` now searches `experiences.jsonl` with term-based lexical scoring, improving recall for cross-session memory checks without semantic embeddings
- Knowledge-base lookup is no longer part of default `memory_search`; callers must explicitly opt in with `include_knowledge=true`
- Automatic KB compilation is now gated to durable-signal turns instead of every chat turn

### Fixed

- Korean remember requests such as `... 기억해줘` now trigger durable memory promotion
- Cross-session recall no longer depends on KB note creation when only structured durable memory was saved

## [0.16.1] - 2026-04-04

### Fixed

- Empty knowledge bases no longer break `/v1/memory/kb/graph` with a 500 when `graph.json` has a blank `updated_at`
- Existing legacy `memory/wiki/graph.json` artifacts with blank timestamps are now tolerated and automatically repaired on read

## [0.16.0] - 2026-04-04

### Added

- Obsidian-style knowledge base layer under `memory/wiki/`: durable markdown notes, `index.md`, and `graph.json`
- Automatic post-chat knowledge compilation: the LLM can turn each completed chat turn into durable wiki notes and graph links
- Built-in KB CRUD tools: `memory_kb_list`, `memory_kb_get`, `memory_kb_upsert`, `memory_kb_delete`
- Knowledge Base API endpoints: `/v1/memory/kb/notes`, `/v1/memory/kb/notes/{slug}`, `/v1/memory/kb/graph`
- Dedicated console Knowledge page for browsing, editing, creating, and deleting wiki notes plus reviewing graph relations

### Changed

- `memory_search` now searches knowledge-base notes alongside `MEMORY.md`, daily logs, semantic recall, and optional session transcripts
- Workspace init/doctor now provision and validate `memory/raw` plus `memory/wiki/{notes,index.md,graph.json}`

## [0.15.2] - 2026-04-04

### Changed

- Default workspace path changed from `./workspace` to `~/.tars/workspace`
- Config path is now fixed at `~/.tars/config/config.yaml` (not user-overridable)
- `tars service install/start` no longer requires `--workspace-dir` or `--config` flags
- `ResolveConfigPath` fallback chain now includes `~/.tars/config/config.yaml`

### Added

- `tars init move --to <dir>` subcommand to relocate workspace directory (updates config and advises service restart)
- Auto-migration of legacy configs (`./workspace/config/tars.config.yaml`) on `tars init`
- `config.TarsHomeDir()`, `config.FixedConfigPath()`, `config.DefaultWorkspaceDir()` helpers

## [0.15.1] - 2026-04-04

### Added

- Project onboarding flow with planning mode: new projects without `project.md` enter planning phase where AI guides project planning via conversation
- Phase-aware system prompt: planning phase injects structured prompts for collaborative project definition
- Auto-transition from planning to executing phase when `project.md` is created
- Frontend: phase badge display (planning/executing), auto-send onboarding message on project creation

## [0.15.0] - 2026-04-04

### Added

- Proactive memory search: LLM now MUST call memory_search before answering questions about prior conversations, decisions, preferences, or facts
- Session transcript search via `include_sessions` parameter in memory_search tool for conversational continuity
- In-process memory cache with TTL (5 min) — cache-first strategy skips semantic search on cache hit
- Async memory prefetch goroutine for next-turn cache warming (fire-and-forget)
- `memory_recall` SSE event type for frontend memory notification
- 20+ conversational continuity detection patterns (EN/KR): "그거", "지난번", "you mentioned", "last time", etc.
- Deep session content search fallback in relevant memory collection
- Source type tags in Prior Context section: `conversation`, `experience`, `project`, `daily`

### Changed

- Renamed "Relevant Memory" section to "Prior Context" with source-type-tagged format

## [0.14.3] - 2026-03-29

### Added

- Extension detail view: click skill name to expand full SKILL.md content with markdown rendering
- Works for both installed skills and hub skills with full usage/help documentation
- Detail panel shows metadata (source, invocable status) and scrollable content

## [0.14.2] - 2026-03-29

### Fixed

- Extensions Hub tab no longer crashes when registry response has missing or null `plugins`/`skills`/`mcp_servers` arrays

## [0.14.1] - 2026-03-29

### Fixed

- Workspace reset now fully reinitializes to `tars init` state: removes all runtime artifacts (sessions, projects, cron, gateway, skills, plugins, mcp-servers, skillhub.json, ops, memory data) while preserving config/ and .md template files, then re-runs EnsureWorkspace to recreate the pristine directory structure

## [0.14.0] - 2026-03-29

### Added

- **Config Management** — structured Settings UI with field-level editing, select dropdowns for enumerable options, YAML raw editor toggle, server restart (launchd/exec auto-detection), workspace reset, and Danger Zone actions
- **Console CRUD** — project create/edit/delete with physical removal, cron job create/edit/delete/manual-run, session chat with ChatPanel embedding
- **Multimodal Chat** — file upload (image/PDF/text) with base64 encoding, clipboard paste (Ctrl+V), ContentBlock support across all LLM providers (Anthropic, OpenAI Codex, OpenAI Compat, Gemini)
- **Notification Panel** — clickable header badge with dropdown, newest-first sort, All/Unread/Read filter tabs, mark-all-read via events API
- **Projects Page** — dedicated project list separated from Home dashboard, with search, status filter (All/Active/Archived), table view, and Ask AI button for natural language editing
- **Extensions Management** — new Extensions page with Hub tab (browse/install/uninstall from tars-skills registry) and Installed tab with ON/OFF toggle per skill/plugin/MCP server, persistent disable state via `extensions_disabled.json`
- **Skillhub API** — `/v1/hub/registry`, `/v1/hub/installed`, `/v1/hub/install`, `/v1/hub/uninstall`, `/v1/hub/update` endpoints wrapping existing `skillhub.Installer`
- **Ask AI** buttons on Projects and Ops pages that navigate to Home chat with context-prefilled prompts

### Fixed

- Cleanup approval now auto-applies on approve (no separate Apply step), with result stored in Approval.Note and displayed in Ops UI
- Blocked MCP servers no longer cause the entire `ListServers` API to return 500; blocked servers are included with error field set while others return normally
- Project DELETE now physically removes the directory instead of soft-archiving
- `requestJSON` handles 204 No Content responses without JSON parse errors
- `openai-codex` added to LLM provider select options in Settings UI

### Changed

- Home page redesigned with Chat as the primary feature (moved to top), summary widgets below
- Notification section removed from Home (replaced by header notification panel)

## [0.13.5] - 2026-03-28

### Fixed

- Source checkouts now serve an explicit `/console` placeholder page with build and dev-proxy instructions instead of a blank-looking shell when the Svelte console assets have not been built yet
- `tars serve` now logs a startup warning when it falls back to placeholder console assets, and the developer workflow documents the `make console-install` / `make console-build` steps for local source runs

## [0.13.4] - 2026-03-28

### Fixed

- The `ops-service-demo` Docker Compose template no longer pins a global `ops-service-demo` container name, so repeated seed repos do not collide on stale container names during local reruns
- The ops-service example tests now lock in the absence of a fixed container name, and the walkthrough clarifies that Compose names are project-scoped while the host port remains shared

## [0.13.3] - 2026-03-27

### Fixed

- The ops-service example now treats the bootstrapped repository as a seed repo only and moves all runtime `docker compose` and `opsctl` steps to the authoritative project clone under `projects/<project-id>/repo`
- The bootstrap helper output now explains the seed-repo role directly instead of suggesting runtime service commands before the TARS project clone exists

## [0.13.2] - 2026-03-27

### Fixed

- Project-linked cron jobs now inherit the owning project's tool allowlist during background agent runs, so approved shell/file tools are available to workflows such as the ops-service triage example
- The ops-service example walkthrough now switches the running demo service into the project's cloned repo and filters immediate cron runs by `project_id`, avoiding duplicate-job selection and repo-path mismatches

## [0.13.1] - 2026-03-27

### Fixed

- The `ops-service` example template no longer requires a nested Go module inside the TARS repository, so `go test ./examples/ops-service-demo/...` now works from the repo root
- The demo repo bootstrap script now writes a standalone `go.mod`, preserving independent `go test ./...` execution after the template is copied into its own repository

## [0.13.0] - 2026-03-27

### Added

- Bundled `ops-service` plugin with operational planning, log triage, issue creation, remediation, PR, and reporting skills
- `examples/ops-service-demo/` with a bootstrap script, standalone demo repo template, `opsctl` operational CLI, Docker Compose service, and example project/cron payloads

### Changed

- Workspace bootstrap and repair flows now restore the bundled `ops-service` plugin alongside the existing bundled project workflow plugin
- README documentation now includes the new end-to-end ops-service example walkthrough

## [0.12.1] - 2026-03-27

### Added

- Project autopilot status responses now include phase, phase status, summary, and next action metadata for CLI/API clients
- Typed chat events now expose `skill_name` and `skill_reason` when auto skill routing is announced

### Changed

- Planning blockers now age into an explicit timeout/escalation path instead of staying in an unbounded blocked-planning state forever
- Expired terminal `AUTOPILOT.json` snapshots are pruned during status/restore so stale runtime state does not linger indefinitely
- Telegram chat replies now surface auto-selected skill notices for active brief and explicit skill routing
- CI and release workflows now opt into the Node 24 GitHub Actions runtime and use the current checkout/setup action majors to avoid deprecation warnings

## [0.12.0] - 2026-03-27

### Added

- Typed `PhaseEngine` project runtime with a step-wise `advance` flow exposed through chat tools, REST, and TUI project commands
- Project workflow metadata fields `workflow_profile` and `workflow_rules` for per-project worker and verification policy overrides
- Chat status events that surface automatic skill routing decisions before execution starts

### Changed

- Project autopilot now follows a planning-first, phase-centric workflow instead of immediately seeding and cycling a Kanban board from an empty brief
- Empty backlog states now fall back to planning or approval instead of auto-seeding bootstrap tasks
- Dashboard project views now prioritize phase status, run status, pending human decisions, and blockers over raw board columns
- Built-in project-start and project-autopilot skills now align with the phase engine, approval gates, and one-step runtime control
- Non-software workflow profiles can disable software-specific worker defaults and GitHub/test/build gates without changing core code

## [0.11.0] - 2026-03-22

### Added

- Plugin manifest v2 metadata: `schema_version`, `requires`, `supported_os`, `supported_arch`, `default_project_profile`, and `policies`
- Remote MCP transports for `streamable_http`, legacy `sse`, and `websocket`, alongside existing `stdio`
- MCP server auth settings for bearer-token env injection and OAuth-backed bearer headers on remote transports

### Changed

- Plugin loading now applies runtime availability gating, so unavailable plugins no longer contribute skills or MCP servers
- MCP server status APIs now expose transport, source, URL, and auth mode metadata in addition to connectivity state
- Bundled `project-swarm` plugin manifest now declares schema version 2 and its default project profile

## [0.10.3] - 2026-03-22

### Added

- Skill runtime gating for `SKILL.md` frontmatter: `requires_plugin`, `requires_bins`, `requires_env`, `os`, and `arch`

### Changed

- Unavailable skills are now excluded from the runtime snapshot and prompt, with extension diagnostics explaining missing plugins, binaries, environment variables, or platform mismatches
- Plugin source priority documentation now matches runtime behavior: `workspace > user > bundled`

## [0.10.2] - 2026-03-22

### Added

- Manual `/compact [instructions]` now works from the single-main-session TUI/runtime path and forwards custom focus guidance to compaction

### Changed

- Session compaction now writes structured deterministic summaries with preserved identifiers, current-goal/open-state sections, and explicit requested-focus capture
- Auto and default manual compaction now preserve a safer recent tail using a 30% token-share policy with the existing 12K-token floor instead of relying only on a fixed recent-count fallback

## [0.10.1] - 2026-03-22

### Changed

- Built-in `read_file` now uses 2,000-line pagination with continuation guidance, 20MB file-size guards, and long-line shortening instead of raw byte-only truncation
- Built-in `write_file` now resolves create targets against the real workspace path and writes through an atomic temp-file rename to avoid symlink escapes and partial writes

## [0.10.0] - 2026-03-22

### Added

- `subagents_run` chat tool for parallel read-only delegation to gateway-backed explorer subagents
- Built-in `explorer` gateway agent with a read-only allowlist for codebase and project research tasks
- Gateway run metadata for subagent lineage and hidden subagent sessions
- Config knobs `agentruntime_subagents_max_threads` and `agentruntime_subagents_max_depth`

### Changed

- Hidden subagent runs now append compact system summaries back to the parent chat session instead of leaking raw child transcripts into the main conversation context

## [0.9.0] - 2026-03-22

### Added

- Trusted MCP Hub CLI: `tars mcp {search,install,uninstall,list,update,info}` for discovering and managing vetted MCP packages from `devlikebear/tars-skills`
- Registry v3 format with `mcp_servers` section and checksum-verified package files
- Hub-managed MCP runtime source that loads installed MCP manifests alongside base config and plugin-provided MCP servers

### Changed

- Extension reload diagnostics now report MCP source overrides and malformed installed MCP manifests
- Public docs now distinguish plugin-embedded MCP servers from hub-managed MCP packages and document the `mcp_command_allowlist_json` requirement

## [0.8.0] - 2026-03-21

### Changed

- Gemini native provider rewritten to raw HTTP, removing `google.golang.org/genai` SDK and all transitive dependencies (cloud.google.com, grpc, protobuf)
- Reduced binary dependency footprint and build time

### Added

- Plugin interface documentation (`docs/plugins.md`) covering manifest schema, skill directories, MCP servers, plugin sources, and the `project-swarm` reference implementation

## [0.7.1] - 2026-03-21

### Added

- TARS Plugin Hub CLI: `tars plugin {search,install,uninstall,list,update,info}` for managing plugins from the public registry
- Registry v2 format with `plugins` section in `devlikebear/tars-skills`
- Skill install now warns when a `requires_plugin` dependency is missing and suggests the install command
- CI coverage reporting with Codecov upload

### Changed

- README rewritten: repositioned as "local-first AI project autopilot" with badges, three-tier feature structure, and concise quick start
- GitHub repository description and topics updated
- `web/relay-extension/` extracted to standalone `devlikebear/tars-relay-extension` repository
- CI now runs `make test-cover` instead of `make test`

## [0.7.0] - 2026-03-21

### Added

- TARS Skill Hub CLI: `tars skill {search,install,uninstall,list,update,info}` for discovering and installing skills from the public `devlikebear/tars-skills` registry
- Companion file support for skills: scripts (`.sh`, `.py`, `.ts`), templates, and other reference files are installed alongside `SKILL.md` and mirrored to runtime
- `internal/skillhub` package with registry fetch, search, install, list, and update operations
- Skill registry `files` field for declaring companion files in `registry.json`

### Changed

- Skill runtime mirror now copies all companion files from the source skill directory, preserving subdirectory structure and executable permissions

## [0.6.3] - 2026-03-21

### Fixed

- MCP server failures no longer block server startup; continues without MCP tools

## [0.6.2] - 2026-03-21

### Fixed

- Startup LLM traffic storm: `RestorePersistedRuns` no longer auto-starts all project autopilot loops on startup; runs resume on next heartbeat instead
- Session 404 error: translate public session ID `"main"` to internal hash ID in chat handler
- Stale `AUTOPILOT.json` status correction: persisted `running` status with blocked/failed message is fixed on restore
- macOS build warning: suppress `-lobjc` duplicate library linker warning

### Added

- Log rotation config: `log_level`, `log_file`, `log_rotate_max_size_mb`, `log_rotate_max_days`, `log_rotate_max_backups` with lumberjack
- Logger configuration printed as INFO on server startup
- Config `log_file` takes precedence over CLI default; parent directory auto-created
- `make build` outputs binary to `bin/` directory

## [0.6.1] - 2026-03-20

### Changed

- Homebrew release automation now updates the unified `devlikebear/homebrew-tap` repository instead of the dedicated `homebrew-tars` tap
- Public install instructions now use `brew tap devlikebear/tap` and `brew install devlikebear/tap/tars`

## [0.6.0] - 2026-03-20

### Added

- Semantic Memory V2 with local derived indexing under `workspace/memory/index` for durable memories and project documents
- Gemini embedding configuration for semantic retrieval with `memory_semantic_enabled`, `memory_embed_*`, and default `gemini-embedding-2-preview` support

### Changed

- Prompt assembly now prefers semantic memory recall for paraphrases and project-scoped context, with lexical retrieval kept as the fallback path
- `memory_save` now dual-writes to both `experiences.jsonl` and the semantic memory index when semantic memory is enabled
- Session compaction now stores compaction summaries and extracted durable memory candidates in the semantic index without breaking compaction when extraction fails
- `memory_search` now uses semantic recall first and falls back to the existing file-based substring search when embeddings are unavailable

## [0.5.11] - 2026-03-14

### Fixed

- Project autopilot now stays alive in a periodic supervisor loop until the board reaches `done` instead of stopping after one bounded burst of dispatches
- Server startup now recreates autopilot loops for incomplete projects so active work resumes automatically after a TARS restart
- Heartbeat-triggered supervision now force-starts missing autopilot loops for incomplete projects as a safety net when a project is active but no live PM loop is attached

### Changed

- PM supervision now auto-requeues stalled `in_progress` work back to `todo`, records an automatic retry decision/replan, and keeps moving without asking the user for routine retry decisions

## [0.5.10] - 2026-03-14

### Added

- `/dashboards` now renders a workspace-wide project index that links to every project dashboard and summarizes status, phase, next action, and autopilot state

### Changed

- Project dashboard auth can now be disabled independently from API auth with `dashboard_auth_mode: off`, so trusted local browser monitoring can stay open while `/v1/*` routes remain protected

## [0.5.9] - 2026-03-14

### Fixed

- Natural-language project kickoff without an explicit `session_id` now starts in a fresh chat session instead of inheriting the current main session context
- Project board normalization now canonicalizes common Kanban aliases such as `backlog` and `doing` to the runtime statuses `todo` and `in_progress`, so dispatch, activity, and dashboard views stay aligned

### Changed

- The bundled `project-start` skill now explicitly seeds boards with the canonical status set `todo`, `in_progress`, `review`, `done`

## [0.5.7] - 2026-03-14

### Fixed

- Project worker runs now create a distinct hidden session per project run instead of reusing one shared hidden session across subagent work
- PM seed backlog dispatch now stages `pm-seed-bootstrap` ahead of dependent seed tasks so autopilot does not start the first vertical slice before bootstrap is underway
- Chat requests with an explicit stale `session_id` now create a fresh chat session instead of silently attaching to the current main session
- Project autopilot run status now persists to `AUTOPILOT.json`, survives server restart, and no longer disappears from `/v1/projects/{id}/autopilot` after the process restarts
- Persisted `running` autopilot runs now recover as `blocked` with restart guidance and an interrupted PM blocker entry instead of reporting a false in-progress state after restart

### Changed

- API startup now preloads persisted autopilot runs so project state, activity, and dashboard views are already synchronized before the first autopilot status request
- Autopilot persistence now uses atomic file replacement for `AUTOPILOT.json` writes

## [0.5.6] - 2026-03-14

### Fixed

- Project autopilot now preserves the logical worker kind even when task dispatch falls back to the runtime default gateway agent
- Failed worker runs now restore the task to `todo`, record the real worker error, and stop autopilot on the actual blocker instead of corrupting the next dispatch with an executor alias
- Empty project boards now block autopilot for backlog seeding instead of incorrectly marking the project complete
- `tars doctor` now fails fast when `gateway_default_agent` points to an enabled gateway executor with a missing local command or script path
- The flaky browser relay broadcast test now waits for both CDP clients to be fully registered before asserting fan-out delivery

### Changed

- The project dashboard now shows autopilot run status and dedicated worker report entries extracted from structured task reports
- The project dashboard now also shows PM blocker, decision, and replan notes from the supervisor loop
- Project autopilot now behaves more like a PM supervisor by seeding a minimal MVP backlog when a project starts with an empty board
- Bundled `project-start` and `project-autopilot` skill instructions now align with the runtime by defaulting low-risk kickoff decisions and by treating an empty board as blocked work rather than completed work

## [0.5.5] - 2026-03-14

### Added

- `llm_provider: claude-code-cli` to run chat requests through a locally installed Claude Code CLI without API keys

### Changed

- `tars doctor`, starter config comments, and public docs now explain the local Claude Code CLI provider path alongside API-backed providers

## [0.5.4] - 2026-03-14

### Fixed

- Terminal chat now recovers automatically when a stale local `session_id` causes `/v1/chat` to return `404 not_found: session not found`
- TUI and one-shot CLI chat retry once against the current main session, or fall back to creating a fresh session when no main session exists

## [0.5.3] - 2026-03-14

### Changed

- Project task dispatch now falls back to the runtime default gateway agent when a requested worker alias such as `codex-cli` is not explicitly registered
- Starter project autopilot can advance past gateway agent-name mismatches instead of failing immediately on `unknown agent`

## [0.5.2] - 2026-03-14

### Added

- `tars doctor` now warns when `gateway_enabled=false` would disable the bundled project workflow and autopilot

### Changed

- Starter workspaces created by `tars init` now enable the gateway path required by bundled project workflows out of the box

## [0.5.1] - 2026-03-14

### Added

- TUI project workflow commands for board inspection, activity inspection, task dispatch, and autopilot start/status
- `GET` and `POST /v1/projects/{id}/autopilot` so non-chat clients can start and inspect project autopilot runs

### Changed

- Project manager operations no longer require `curl` for common TUI workflows after a project has been created
- Dogfooding documentation now shows both TUI and HTTP routes for project manager operation

## [0.5.0] - 2026-03-14

### Added

- Starter workspace setup now installs bundled plugins such as `project-swarm` into `workspace/plugins`
- `tars doctor --fix` now restores missing bundled workspace plugins in addition to starter files

### Changed

- Bundled skill and plugin directories now resolve from installed package layouts such as `share/tars/{skills,plugins}` as well as repo-local paths
- Release archives, the curl installer, and the Homebrew formula now install bundled `share/tars` assets alongside the `tars` binary

## [0.4.0] - 2026-03-14

### Added

- Bundled `project-swarm` plugin with `project-start` and `project-autopilot` skills for workspace project kickoff and autonomous follow-through
- Built-in project runtime tools for board read/write, activity read/append, task dispatch, and background autopilot start
- Natural-language project kickoff routing for chat and Telegram when a project brief is being collected or a project start request is detected
- Background project autopilot loop that can keep dispatching `todo` and `review` stages while updating project state for the dashboard

### Changed

- Minimal chat tool injection now includes safe project runtime tools needed by the bundled project skills
- Project kickoff can proceed from a brief-driven interview instead of requiring only manual API calls
- Test chat helpers are synchronized for concurrent inflight chat coverage

## [0.3.0] - 2026-03-14

### Added

- Project manager workflow primitives: project activity log, Kanban board storage, and a server-rendered dashboard with live updates
- Project task orchestration with built-in `codex-cli` and `claude-code` worker profiles plus a gateway-backed task runner
- Review gate and GitHub Flow metadata tracking for project tasks, including issue/branch/PR and verification status
- `POST /v1/projects/{id}/dispatch` to run `todo` or `review` project task dispatch stages through the orchestrator

### Changed

- The project dashboard now renders board state, recent activity, and a dedicated GitHub Flow status block in one page
- Review-required tasks now stop at `review` until a reviewer run approves them
- Test/build and GitHub Flow metadata now gate task promotion to `review` or `done`

## [0.2.0] - 2026-03-11

### Added

- `tars init` to create a starter workspace plus minimal `workspace/config/tars.config.yaml`
- `tars doctor` and `tars doctor --fix` to validate or repair local starter files before first run
- `tars service install/start/stop/status` to manage `tars serve` as a macOS LaunchAgent

### Changed

- Quick start documentation now prefers `init -> doctor -> service` before manual `tars serve`
- The public example config comments now point packaged installs to the starter onboarding flow

## [0.1.2] - 2026-03-10

### Changed

- Release assets now build both macOS archives on a single `macos-14` runner so GitHub Release publishing is not blocked by a second runner matrix leg

## [0.1.1] - 2026-03-10

### Added

- Automated release workflow driven by `VERSION.txt` changes on `main`, including tag/release publishing and Homebrew tap updates
- Public `install.sh` for curl-based macOS installs from GitHub Releases
- Homebrew tap formula generation for `devlikebear/homebrew-tap`

### Changed

- Public documentation is maintained in English for the published repository surface
- `install.sh` now installs the latest published GitHub Release by default
- Release PRs must update `VERSION.txt` and `CHANGELOG.md` together

## [0.1.0] - 2026-03-08

### Added

- Initial public release of the local-first TARS runtime
- Embedded build metadata via `VERSION.txt`, Git commit, and build date
- `tars version` and `tars --version`

### Changed

- Primary Go module path is `github.com/devlikebear/tars`
- Primary plugin manifest filename is `tars.plugin.json`
- Primary user extension directories use `~/.tars`

### Security

- Repository publishing flow includes `make security-scan`
- Gitleaks false-positive handling is documented via repository ignore metadata

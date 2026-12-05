# Decision: TARS is a focus-mode orchestrator that runs on its own and remembers

- Status: accepted 2026-12-05 by the maintainer, with the corrections and decisions at the end of this record. Where the body and those two sections disagree, the sections win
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
  4. **It is slow**, because a task's stages run one after another and tasks run one at a time.
  5. **Its templates do not learn.** What one run teaches has to be typed into the template by hand, if at all.
- **TARS should be more aggressively autonomous than other products**: approvals and confirmations run by themselves, and the person is asked only when it is critical, in a message that says the issue at a glance.
- **TARS should not grow its own editor, terminal and agent loop** to become a main development tool. Claude Code and Codex already are those. TARS drives them.

### What `beside-claude-code.md` got wrong

It made the door from a Claude Code session the product. The maintainer's next point (2026-12-05) was that Claude Code already does most of what that door offered (`/ship`, `/steward`, hooks, scheduled and remote sessions). The handoff stays useful (`tars task`, `/tars`, merged in #1470 to #1472) but it is a side door, not the reason to use TARS.

### What already exists

| Need | Already in TARS |
| --- | --- |
| Engines | `claude-code-cli` and `antigravity-cli` providers; bots as records with an engine, assigned to focus stages (`bot-mode.md`, #1465, #1467) |
| Finishing on facts | Focus pipeline, verify exit codes, pinned checks, CI and `gh` probes |
| Running alone | Goal mode, push budget, `GoalCheckRetry`, unattended approvals, phone and Telegram alerts |
| Learning | Harness proposals (`.tars/skills`, `CLAUDE.md` via a new pipeline), verify promotion, natural-language template editing |
| Memory | Hybrid recall, semantic memory, nightly reflection, memory inbox |

Missing: a Codex CLI engine (`openai-codex` is an API provider, not the agent), CI failure logs in fix turns, a fixed list of what is critical, several tasks at once, and templates that change from evidence.

## Decision

### 1. Who it is for

**A developer who wants to start a task and get it back finished and checked, with TARS deciding everything it safely can.** The first is the maintainer, who develops TARS with TARS from now on.

### 2. One mode: focus

The console has one mode, focus. `/console` opens the focus board.

- **Hidden, not removed**: vibe mode, the chat workbench, CASE and initiative screens, memory/sysprompt/pulse/reflection/ops/extension screens. Hidden screens keep their routes and keep working; a setting (`console.expert_mode`, renamed in the UI to "Show all screens") brings them back.
- **Stays visible**: the focus board and pipeline screens, the new-task screen, templates, settings (providers, tiers, phones, remote access), and readiness.
- **The phone app follows**: its Projects tab lists focus pipelines (`MobilePipeline.svelte` already shows one); vibe projects stay readable from the desk where they were made.
- The skeleton config's `console_default_mode` becomes `focus`. No new mode switch is built: `defaultModeRedirect` already knows `focus`, and the vibe-only redirect is replaced by a focus-only one with the same allow-list rule.

What vibe mode taught stays: **every automatic decision can be taken back or added to.** Instruct, add a finding, edit the plan, and reopen a decided card stay available on every pipeline, goal mode or not.

### 3. Autonomous by default, critical only to the person

- **Goal mode is on by default** for every new pipeline, plan gate included. Turning it off is a checkbox on the new-task screen.
- **What is critical is a fixed list in Go**, never a model's judgment:
  1. An irreversible action: force push, deleting a branch other than the task's own, a data migration, a deploy (the publish guard already refuses some of these)
  2. A secret about to leave the machine (`secrets.RedactText` found one in an outgoing diff or message)
  3. Spend or usage over a limit the developer set
  4. Spinning that survived an engine switch (§4)
  5. A pull request closed by a person
- **A critical stop is three lines**: what stopped, why, and two or three buttons. Same text on the desk, the phone and Telegram. No transcript, no excerpt longer than one line.
- Everything else that used to wait (plan, PR and merge gates, decision cards, finding triage) is answered by goal mode's fixed policy and recorded with `DecidedBy: goal`, so the developer can review and reverse it later.

### 4. Stop spinning by knowing why

- **A fix turn gets the failure, not just its name.** For a failed CI check, the server fetches the failing job's log (`gh run view --log-failed`, read-only, bounded size), and the fix prompt carries the failing test names and the last lines. Same for verify: the excerpt already exists, and stays.
- **Same failure twice, switch engine once.** When `GoalCheckRetry` would end goal mode, and the pipeline has a second engine available, the next retry goes to it (a bot with the other engine, through the existing bot assignment). Only if that also fails is it critical (§3.4).
- Fix limits count agent findings only; a finding the developer added never trips `pr_fix_limit` (dogfooding note #13).

### 5. End-to-end checks are delegated, and a pass leaves a script behind

TARS does not rebuild computer use. Its own `computer_use` reads accessibility trees with a light model; what makes Claude's and Aside's agents good is their models and their browsers, which TARS reaches by calling them. So end-to-end checking is **delegated to a checker**, chosen by what is checked:

| Target | Checker | How it is called |
| --- | --- | --- |
| A web app on a local address | **Aside** (first choice) | `aside exec --incognito --json --permission guard`, the start URL limited to loopback, `*.localhost`, `*.test` (`aside.LocalStartURL`, as `@Browser` goals already do). `--incognito` keeps the run out of the developer's signed-in sessions |
| A web app, no Aside | Claude Code | `claude -p --chrome` with the same origin limit in the prompt |
| A native app | Claude Code or Codex with computer use | A checker bot turn; never the TARS `computer_use` loop, which stays for chat |

A checker answers with a fixed last line, `VERDICT: PASS` or `VERDICT: FAIL: <screen>: expected …, saw …`, as `@Browser` goals do today. What changes from `focus-mode.md`'s "no model decides":

- **FAIL blocks.** It becomes a finding card with the checker's reproduction steps, and the fix turn gets them. A FAIL is never ignored by goal mode.
- **PASS must leave a script.** In the same run the checker writes a Playwright test or agent-browser script for what it just checked, into the repository. The pipeline adds it to its pinned verify list (tightening-only, like `RepoVerify`), runs it, and only its exit code passes the stage. A PASS with no script that passes is a FAIL. So every delegated check turns into a cheap, repeatable one, and the next run does not need the checker for it.
- **No answer is not a pass.** A rate limit, an Aside model error or a timeout is `Incomplete`: retried twice, then a critical stop if the pipeline has no other checker (today it is skipped; that changes under goal mode, which would otherwise merge unchecked work).
- **It runs on by default** for pipelines whose template touches a web UI (`touchesWebUI`) when a checker is installed. The old reasons for keeping e2e off (driving the developer's real desktop, accessibility trees blind to images, goal mode retrying an impossible goal) do not hold for an incognito Aside window on a local address with a retry cap.
- Verify promotion (ADR §5.4) keeps deciding which recurring checks become permanent.

### 6. Several tasks at once, not several agents in one task

Splitting one task across agents costs context and money and often time. Instead:

- A **task queue** holds tasks the developer started. Up to N run at once (default 2), each in its own worktree and session.
- A task waiting on CI or a review frees its slot for the next task's plan or build.
- Two tasks whose plans name the same files do not run at once; Go orders them by the plan's task file lists, the later one waiting.

### 7. Templates that learn

- When a pipeline finishes, Go collects its evidence: spins (`GoalCheckRetry`, retries per stage), decisions the developer reversed, words the developer added (instruct, findings), and failures per stage. This is `CollectHarnessEvidence` widened.
- A model proposes **edits to the template's stage instructions only**: no new stages, no new transitions, no TARS code. Every edit must cite evidence ids, or the server drops it (same rule as harness proposals).
- Templates get **versions**. An edit makes a new version; pipelines copy their stages at start, so running ones are untouched. A version can be rolled back.
- Applying: one tap by default; `auto` per template applies it and says so in one line.
- The developer can still edit any stage's instructions directly, in words or by hand (`/console/focus/templates`).

### 8. Memory

Collecting development memory from Claude Code, Codex and Gemini sessions, and the nightly consolidation into layers, is accepted in direction and gets its own record. It feeds §7 (evidence beyond one pipeline) and every bot's first turn.

### 9. What stays, what is hidden

| Area | Class |
| --- | --- |
| Focus pipeline, goal mode, checks, templates, bots on stages, second opinion, execution tier, harness and verify promotion | Core |
| Task queue, critical list, CI log fetch, engine switch, delegated end-to-end checks, template versions | Core (new) |
| `tars task`, `/tars` | Core: the side door |
| Unattended approvals, desktop tray, phone app, Telegram | Core |
| Settings, readiness, onboarding, `tars doctor` | Maintained |
| Chat workbench, vibe mode, CASE, initiative, memory and system screens | **Hidden**. Code stays, tests stay, nothing new |

## Phases

Order: 1a → 1b → 2 → 3a → 4 → 6 → 3b → 5a → 5b. What is felt at once (engine switch, the queue) comes before what needs samples (template proposals) and what is least certain (scripts from passed checks).

| Phase | Scope | Done when |
| --- | --- | --- |
| 1a | CI logs in fix prompts; developer findings outside the fix limit; the critical classification and three-line alerts; goal mode by default from the console and CLI; the merge rule; waiting out a subscription limit; who decided, shown | Three TARS tasks reach merge untouched; a task whose CI failed once gets the log and fixes it in one round; a staged critical stop arrives in three lines |
| 1b | Deny rules and a pre-push hook for irreversible commands (C1); the outgoing secret scan (C2); stepping in during a turn; reopening a decided card and adding a word; the list of what TARS decided | An auto-approved plan is taken back mid-build; a dismissed finding is revived; a turn is interrupted with goal mode still on; a force push is refused and reported |
| 2 | The setting's new meaning and healthz; console redirects and the board; focus settings; the phone's task tab and demo desk; the desktop shell | A new install opens the focus board with no sidebar; "Show all screens" gives today's console; the phone lists tasks and answers a critical stop |
| 3a | Template versions and rollback; the version on each pipeline; evidence saved when a task ends (Go only); numbers per version | Every finished task leaves an evidence file; the template screen shows tasks and mean retries per version |
| 4 | A Codex CLI provider; readiness, doctor and setup; the switch rule in its own conversation; the engine field and the alert card | A failure Claude Code cannot fix is taken over by Codex; without Codex, a new conversation on the same engine |
| 6 | A stored queue with slots; the driver holding slots across restarts; the board's queue and the phone | Five tasks run two at a time, a task waiting on CI gives up its slot, all merge, and a restart keeps the order |
| 3b | Editing instructions by hand with a text diff; proposals, their validation and apply screen; per-template auto; the copy path for built-in `dev` | A proposal comes from stored evidence, and after applying it the new version's mean retries sit beside the old one's |
| 5a | Aside called incognito with JSON; choosing a checker; the Claude Code Chrome checker; FAIL as a finding, no answer as C6; native checks as a bot turn | On a console change Aside finds a failure, it becomes a finding, and the fix passes |
| 5b | A script turn after PASS and the server adding the check; goals with a script run only the script | A Playwright script lands in the repository and the next task runs only it |

The specification with wireframes is the planning document of 2026-12-05 (`docs/plans/focus-first/`, not checked in). It recommended two weeks of use after 1b before fixing the later phases; the maintainer chose to build through. The thresholds it set still apply whenever the numbers exist: if 3 of 10 auto-approved plans are taken back, the default drops to "I read the plan" (D5).

## Success criteria and review

Review on 2027-02-28.

**Held if:**

1. In the four weeks before the review, the maintainer started most of their development tasks in TARS, and most ended merged without the maintainer taking over.
2. Critical stops averaged fewer than one per task, and none of the merged work was reverted for a reason a check could have caught.
3. At least one template changed from evidence and its next runs had fewer retries.

**Reconsider if:**

1. The maintainer keeps opening Claude Code to finish work TARS stopped on. Then the stops are in the wrong place, or the checks are.
2. Merged work is reverted more than once a month. Then autonomy is ahead of the checks.

## Open decisions

1. **Merge to main without a tap.** Proposed: yes, as goal mode does today, because a merge is reversible and §5 is what makes it safe. Alternative: PR by itself, merge on one tap.
2. **How many tasks at once.** Proposed: 2. The subscription's usage limit is the real ceiling.
3. **Template edits applied automatically.** Proposed: one tap by default, `auto` per template.
4. **Which engine is the second one** when only Claude Code is installed. Proposed: the same engine on a higher tier.

## Corrections (2026-12-05, from reading the code)

The body above was written before the code was checked. These replace what it says.

| # | The body says | The code says | So |
| --- | --- | --- | --- |
| A1 | Taking back a decision and stepping in "stay available" | Neither exists: a decided card cannot be reopened (`ErrCardDecided`), the input is locked during a turn, and stopping a turn ends goal mode | New work, phase 1b |
| A2 | The server judges irreversible actions and stops | In goal mode the permission mode is `auto`, so no command reaches the server | Deny rules on Claude Code turns, a pre-push hook in the worktree, and a check after the fact (is the old head an ancestor of the new one). **A guardrail, not a security boundary** |
| A3 | Secrets are stopped by redaction | `secrets.RedactText` is for tool results and screens, not commits, pushes or PR bodies | A new scan of outgoing changes: in the pre-push hook and before the PR and merge gates are auto-approved |
| A4 | Stop at a spend limit | There is no per-task limit, and a subscription limit (which has a reset time) ends goal mode like a money limit | A subscription limit is waited out and resumed; only a money limit is critical |
| A5 | A PR closed by a person | The probe knows closed, not by whom | "A closed PR"; `gh pr close` by the agent goes in the deny rules |
| A6 | Five critical kinds | A signed-out `gh`, an engine that cannot run and a lost bot conversation never clear by waiting and send no alert today | A further kind: **nothing to proceed with**. With "the checker cannot answer" (§5) the list is seven: C1 irreversible, C2 secret, C3 money limit, C4 repetition it cannot solve, C5 closed PR, C6 checker unavailable, C7 nothing to proceed with |
| A7 | Alerts use today's Telegram path | That path needs a paired phone and treats goal mode as waiting on nobody | A critical stop is sent on its own conditions |
| A8 | Goal mode on by default | Turning it on is admin only, the phone gets 403, and a server default would change pipelines that did not opt in | The console and the CLI send it by default; the server default stays. The phone: D10 |
| A9 | Merge when CI is green | A PR with no checks counts as green after 60 seconds | D1's exception |
| A10 | Fetch CI failure logs | The run id has to be read from the check's `detailsUrl`; checks that are not Actions have no log | Stated limits; logs pass redaction |
| A11 | Switch engine on top of `GoalCheckRetry` | That covers local check retries only; CI spinning is caught by the fix limit and `BlockedRepeated`; one conversation cannot change CLI kind | Three facts trigger a switch, and the switch runs in its own conversation |
| A12 | A bot names its engine | A bot record has a tier and no engine field; `openai-codex` is an HTTP API | "A tier that resolves to another provider"; the Codex CLI provider is new work |
| A13 | The checker leaves a script on PASS | Aside cannot write into the repository, and no API lets the server add a check | D12; a server-only way to add a check is new work |
| A14 | Claude Code's Chrome as a checker | The provider only has the flag that turns it off, and on it uses the signed-in Chrome | Second choice, with that limit stated |
| A15 | No answer from the checker stops | Today it retries twice, then skips and passes | A changed behavior |
| A16 | Order concurrent tasks by the plan's file lists | A plan has no file list, and pipelines already run together without a cap | The queue adds a cap. Conflicts: D11 |
| A17 | Templates have versions | Pipelines copy stages (true) but record only the template id; built-in templates cannot be edited; evidence is collected only for merged work | Version storage, D13, and wider evidence |
| A18 | "Show all screens" off means focus only | `console_expert_mode: false` means vibe only today, new installs default to easy, and the desktop shell reads off as vibe | The meaning changes; upgrade note in D9 |
| A19 | The phone's Projects tab shows tasks | It reads vibe projects only | The tab changes |
| A20 | The critical list is complete in phase 1 | C4's engine switch needs phase 4 and C6 needs phase 5 | Phase 1 starts with five kinds |

## Decisions taken (2026-12-05)

| # | Question | Decision |
| --- | --- | --- |
| D1 | Merge without a tap | Yes. A PR with no checks at all needs one tap |
| D2 | Tasks at once | 2 |
| D3 | Applying a template proposal | One tap; `auto` can be set per template |
| D4 | The second engine | Codex when installed, else a new conversation on the same engine |
| D5 | Approve the plan automatically | Yes; it can be taken back until the first build stage ends |
| D6 | Blocking irreversible actions | Claude Code deny rules plus the check after the fact |
| D7 | The secret scanner | gitleaks when installed, else the built-in patterns |
| D8 | A cost limit per task | None by default, optional. A subscription limit is waited out |
| D9 | The "Show all screens" setting | `console.expert_mode`, reused. A workspace that used vibe mode opens on focus after the upgrade, with one line saying so |
| D10 | Autonomy for a task started on the phone | Allowed in a registered folder |
| D11 | File conflicts between concurrent tasks | Left to the merge-conflict fix in the first version |
| D12 | Who writes the script after a pass | The build engine, from the checker's recorded steps |
| D13 | Proposals for the built-in `dev` template | The first apply makes a copy and makes it the default |
| D14 | Order | As in Phases above |

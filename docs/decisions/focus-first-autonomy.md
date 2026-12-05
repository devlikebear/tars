# Decision: TARS is a focus-mode orchestrator that runs on its own and remembers

- Status: proposed (draft, 2026-12-05). Written for the 2026-12-31 review in `product-focus.md` rule 5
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

1. **Stop spinning and waiting.** CI log fetch, developer findings outside the fix limit, goal mode by default, the critical list and three-line alerts.
2. **Focus only.** Console default, hidden screens, the setting, the phone's Projects tab.
3. **Templates that learn.** Evidence, proposals, versions, rollback.
4. **Codex CLI engine and engine switch.**
5. **Delegated end-to-end checks.** Aside, Claude Code `--chrome`, computer use; PASS leaves a script.
6. **Task queue.**

Done for phase 1: the maintainer starts a TARS task in the morning and finds it merged or stopped with a three-line reason, without having been asked anything else.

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

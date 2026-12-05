# Decision: TARS is where a Claude Code session hands off work to be finished

- Status: superseded on 2026-12-05 by `focus-first-autonomy.md`, before it was accepted. The `tars task` CLI and `/tars` skill it led to stay, as a side door
- Amends, if accepted: `product-focus.md` (audience, classification, success criteria), `vibe-coder-identity.md` (audience, the default console mode), `claude-code-handoff.md` (which direction comes first and how results come back)

## Context

### Who TARS has been for

The product's audience changed six times in eleven weeks:

| Date | Record | Audience |
| --- | --- | --- |
| 2026-09-17 | Epic #967 | A developer using TARS as their main coding workbench |
| 2026-09-29 | Epic #997 | A companion that speaks first |
| 2026-10-10 | `product-focus.md` | A developer who runs a pipeline from plan to merge |
| 2026-11-21 | `vibe-coder-identity.md` | Someone who cannot read code |
| 2026-11-24 | same, amendment | Vibe mode only, expert mode hidden |
| 2026-11-29 | same, amendment | No publishing |

Each change was decided by looking at another product, and each one added surface. No user outside the maintainer was asking for any of them. On 2026-12-04 the repository has 6 stars and 0 forks, and no one outside the maintainer is known to have run a pipeline or a vibe project.

### Why vibe mode is not working

- **The person it is for is not reachable through it.** Vibe mode needs the macOS app, a paid AI subscription, a Claude Code install and sign-in, and Node. The finished app runs only on the person's computer, because publishing was stopped. Hosted builders (Lovable, Bolt, Replit, v0) ask for none of that. `vibe-coder-identity.md` already names this as "the largest risk".
- **The maintainer is not its user.** `product-focus.md` chose the pipeline because "the maintainer uses it to build TARS itself, so its failures are noticed". Vibe mode has no such user.
- **The audience is not where the project is.** People who cannot read code do not find tools on GitHub.

### Where the maintainer actually works

The maintainer develops in Claude Code, mostly the Claude Desktop app, not in the TARS console. The tools around it cover most of what the TARS workbench was built for:

| Tool | What it covers |
| --- | --- |
| Claude Code / Claude Desktop | The agent loop, worktrees, background and scheduled sessions, permission modes, `/ship`-style PR follow-up |
| Orca (MIT) | Several CLI agents side by side in worktrees, diff review, accounts and usage, a phone app |
| Aside | The user's signed-in browser: sessions, a credential vault, routines, site skills |

What none of them does is the part TARS already has and uses:

- **Finishing on facts.** A task moves through plan, build, review, PR and merge, and every step is decided by something the server reads itself: a verify exit code, CI, `gh`. No model is asked whether the work is done.
- **Running with nobody present.** Goal mode walks the same gates on a fixed policy and a push budget, stops when retries stop changing anything (`GoalCheckRetry`), and the server keeps running under launchd when every window is closed.
- **Telling the person what needs them.** Approvals queue for unattended runs, desktop notifications, phone alerts and Telegram.
- **Mixing vendors where it pays.** A second-opinion review on another tier, and an execution tier for build and fix turns, measured by `exec-report`.

So the question is not how TARS replaces Claude Code. It is how work moves from a Claude Code session into TARS and back.

### What was measured

`claude-code-handoff.md` phase 0 (2026-11-21) measured forking conversations that the CLI started. On 2026-12-04 a conversation started in **Claude Desktop** was forked the way the TARS server would do it, with Claude Code 2.1.331 and the desktop's environment variables removed:

```
claude -p "<question>" --resume <desktop session id> --fork-session \
  --model haiku --output-format stream-json --verbose \
  --strict-mcp-config --tools "" --permission-mode plan
```

| Question | Result |
| --- | --- |
| Can a Claude Desktop conversation be forked from the CLI? | Yes. It took 11 seconds, and the answers showed the whole conversation was in context. |
| While the desktop session is in the middle of a tool call? | Yes. Inside the fork, the pending call was closed as "Tool call interrupted … outcome is unknown". This is the state a skill call from the desktop session would be in. |
| Does the original change? | No. It has no record with the fork's id, and the desktop session went on normally. |
| Are record `uuid`s kept? | Yes, 211 of them. `entrypoint` changed from `claude-desktop` to `sdk-cli` on copied records. |
| Does the fork appear in Claude Desktop's session list? | No. Desktop keeps its own ids (`local_…`). The fork exists only as a CLI conversation file. |
| What does it cost? | The whole conversation went again as cache creation: 202,440 input tokens on a different model than the original. The reported `total_cost_usd` was 0.81, taken from the subscription's limit. |

Not measured: a fork on the conversation's own model (whether the prompt cache is hit), a conversation that was compacted, and whether 0.81 is that call alone.

What follows from it:

1. **Going from Desktop into TARS works.** Going back by continuing the same conversation does not, because a fork made by TARS never shows up in Desktop. Results have to come back as facts the desktop session reads.
2. **Taking the whole conversation is expensive in proportion to its length.** It should be a choice, not the default.

## Decision

### 1. Who the product is for

**A developer who already works with Claude Code and wants to hand a task off and have it finished, checked, while they do something else or are away.** The first such developer is the maintainer, and TARS is judged first by whether the maintainer hands work to it every week.

### 2. The door is inside Claude Code

The work starts where the developer already is. TARS adds:

- **A `tars` CLI command family** that talks to the local server: `tars task start`, `tars task status`, `tars task result`, `tars task list`. It uses the existing `POST /v1/focus/pipelines` and the pipeline JSON; it adds no new transition.
- **A skill in `tars-skills`**, used as `/tars` from Claude Code or Claude Desktop, that calls the CLI. This is the extension pattern in `CLAUDE.md` (skill and companion CLI, never a builtin tool), and it costs nothing on turns that do not use it.

A handoff carries:

| Field | Written by | Notes |
| --- | --- | --- |
| goal | the handing Claude, from the conversation | required |
| checks | the handing Claude or the developer | pinned with the existing `checks` field: the plan cannot drop or weaken them |
| what was already done | the handing Claude | goes into the plan kickoff, like `claude-code-handoff.md` §7 |
| folder and starting point | the CLI, from the working directory | see §4 |
| `--conversation` | optional | forks the Claude Code conversation into the pipeline's first turn instead of the written brief |

**The written brief is the default** (follows from the measurement). The handing session already knows what matters, and writing it down costs a few hundred tokens instead of the whole conversation. Forking stays available for work whose context cannot be written down.

### 3. Results come back as facts

`tars task status` and `tars task result` answer with what the server recorded, never with a model's summary of it: stage, branch and worktree, PR number and URL, CI state, every check with its exit code, open cards waiting on the developer, and the goal mode outcome. The skill reads that into the desktop session, so the developer continues in the conversation they never left.

TARS never writes into Claude Code's or Claude Desktop's files.

The existing channels say when a task needs the developer or is done: the desktop tray, phone alerts and Telegram.

### 4. Where the work happens

The developer's own folder stays theirs. A handed-off task runs in its own session worktree, starting from the developer's **current HEAD**, so commits made in the desktop session come along. Uncommitted changes are carried without touching the developer's tree or the shared stash stack: `git stash create` makes a commit object, and the worktree applies it. The response says which base was used.

This differs from feature pipelines, which branch from the remote default branch (`focus-mode.md` §4), for the same reason as `claude-code-handoff.md` §7: the handed-off work stands on what was done before the handoff.

### 5. What stays, what is paused

| Area | Class |
| --- | --- |
| Focus pipeline, goal mode, verify and pinned checks, second opinion, execution tier, harness proposals, verify promotion | Core |
| The `tars task` CLI, the `/tars` skill, the Claude Code reader for `--conversation` | Core (new) |
| Unattended approvals, desktop tray and notifications, phone alerts, Telegram | Core |
| The focus pipeline screens | Core: where a developer looks at a task in detail |
| Readiness, `tars doctor`, onboarding | Maintained |
| The chat workbench | Maintained |
| Vibe mode (the easy screens, `easyproject`, the phone's project tabs) | **Frozen**. Nothing is removed. The `webapp` template and scripted browser checks stay Core, because pipelines use them |
| Bot records and bots on stages (`vibe-coder-identity.md` phase 6, its PRs 5 to 9) | **Paused**. What is merged keeps working |
| Initiative and the CASE companion | Frozen, as before. Initiative's `share_result` may report finished tasks, unchanged |

`console.expert_mode` becomes **on by default** again, so `/console` opens the workbench and focus screens. Vibe mode stays reachable from its address.

### 6. Not in this decision

- **A shared live conversation.** One writer per conversation (`claude-code-handoff.md` §2) holds, and Desktop cannot show a fork.
- **Putting results back into the desktop conversation** other than by the developer's own `/tars` call.
- **Other agents' doors.** Codex or Orca can call the same CLI later. Nothing for them is built now.
- **Bring back into a TARS chat session** (`claude-code-handoff.md` §6). It is for the terminal-first flow, which is not the maintainer's.

## Relation to other records

- **`product-focus.md`:** The pipeline-first rule holds and becomes the reason for this record. Its success criteria change (below). Its freeze rule 1 now accepts "the handoff flow needs it" as a reason.
- **`vibe-coder-identity.md`:** Its audience is replaced. Its rules about hidden words, publishing and the publish guard stay in force wherever vibe mode still runs.
- **`claude-code-handoff.md`:** Its reader (§3) and fork rule (§2) are reused for `--conversation`. Its direction changes: Claude Code into TARS is phase 1, and results come back as facts (§3 above) instead of a transcript import. Its §5 and §6 wait.
- **`bot-mode.md`:** Unchanged; its later phases wait with vibe-mode phase 6.

## Phases

0. **Measure.** Done 2026-12-04 (above). Still to measure, before phase 2: a fork on the conversation's own model, and a compacted conversation.
1. **CLI and skill, written brief.** `tars task start|status|result|list`, `/tars` in `tars-skills`, the worktree from HEAD with uncommitted changes (§4). Done when the maintainer hands a task off from Claude Desktop, closes the app, and later reads the merged PR's facts back into the same desktop session.
2. **`--conversation`.** The reader and the fork as the pipeline's first turn.
3. **Default console mode and README.** Expert mode on by default, and a README that opens with handing a task off from Claude Code.

## Success criteria and review

Review on 2027-02-28.

**The decision held if:**

1. The maintainer handed off at least 3 tasks a week through `/tars` in the four weeks before the review, and most of them ended in a merged PR without the maintainer taking over the work.
2. At least one developer other than the maintainer handed off a task from their own Claude Code session on their own repository.
3. Over the period, `feat` commits are at least equal to `fix` commits (unchanged from `product-focus.md`).

**Reconsider if:**

1. The maintainer stops handing off within a month. Then the friction is in finishing work unattended, not in the door, and adding to the door will not help.
2. Claude Code ships a staged, gated flow that finishes on checks with nobody present. Then TARS's remaining difference is mixing vendors, which has to be enough on its own.

## Open decisions

1. **The written brief as default.** Proposed above. The alternative is forking by default, which keeps more context but costs the conversation's length on every handoff.
2. **Uncommitted changes.** Proposed: carried with `git stash create`. The alternative is refusing a dirty tree, which is simpler but makes the developer commit first.
3. **Goal mode by default for handoffs.** Proposed: yes, with the plan gate kept unless `--no-plan-gate`. A handoff exists so that the developer does not have to watch it; a plan gate is one tap on the phone.
4. **What happens to vibe mode later.** Frozen now. Whether it is removed is decided at the review, by whether anyone uses it.

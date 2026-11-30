# Decision: TARS is a development tool for beginner vibe coders

Status: accepted 2026-11-21
Date: 2026-11-21
Amends: `product-focus.md` (audience, classification, freeze, success criteria), `bot-mode.md` §2, §5 and §8
Amended: 2026-11-24, vibe mode only (see "Amendment 2026-11-24" below; principle 4, §4 and phase 7 are changed by it)
Amended: 2026-11-29, no publishing in the first version (see "Amendment 2026-11-29" below; §3 to §5, §7 and phase 5 are changed by it)

## Context

The maintainer decided on 2026-11-21:

> "우리 타스는 바이브코더를 위한 개발툴로 정체성을 변경하자"
> ("Let's change TARS's identity to a development tool for vibe coders.")

and set five principles the same day:

1. Onboarding must be very easy.
2. The screens must not be as complex or as full of features as the Advanced workbench, Claude Code or Orca.
3. A vibe coder is someone who does not develop software and does not know the words git, TDD or end-to-end verification. TARS uses all of them internally, out of sight, so that an idea can become a product without that knowledge.
4. A user who gains experience can switch to an expert mode and control the workflow. Handing a session between TARS and Claude Code should be easy, and so should using another IDE (Orca, for example) alongside. *(Amended 2026-11-24: the switch is not offered to a vibe-mode user. Expert mode exists only where the workspace's config turns it on.)*
5. A team of bots the user understands at a glance: leader, builder, reviewer, verifier, release, operations, automation.

Before this, `product-focus.md` (2026-10-10) made the focus pipeline the product, aimed at someone who already works with git, pull requests and verify commands. Its first "reconsider" condition says: if nobody outside has finished a pipeline by the review date, the limit is reach and not scope. Nobody outside has (4 stars, 0 forks, 0 outside pull requests on 2026-10-10). Three reasons fit that result: the people a pipeline asks for already have Claude Code and their own habits; TARS takes a lot of setup; and the screens assume the user knows the vocabulary.

A person who cannot read code needs exactly what the pipeline already does and a chat-only tool does not: facts decide each step (a verify exit code, a CI result), and nobody asks a model whether the work is done. What that person cannot use today is everything around that core:

- **Install and setup.** Logging in to a CLI provider, installing and logging in to `gh`, picking a folder, the setup wizard's providers and tiers.
- **Words.** worktree, PR, tier, verify, triage, gate, permission mode.
- **Checking the result.** Without reading code, "does it run" is the only judgement left, and the console shows diffs and logs, not the running thing.
- **Gates.** Nothing says what to press or what pressing it does.
- **Limits.** When a subscription limit stops a turn, the message is a provider error.

The maintainer also said where this goes later: the same tool for "vibe AI creators" (AI novels, music, video), with outside tools and open-weight models offered as TARS skills, from idea to publishing on YouTube or social media. Vibe coding is the first theme, and the design must leave room for the others without building them now.

## Decision

### 1. Who the product is for

The user is **someone who cannot read code but can say what they want to make**, and who can follow instructions to install Claude Code and sign in to it. Every screen that person sees is judged by whether they can use it without help.

The user brings their own AI subscription. A model that TARS provides is left open for a later business; it would be one more provider in the provider layer, not a new design. The first engine is `claude-code-cli`. A Codex CLI engine comes after it (`bot-mode.md` phase 4), and onboarding leaves a place to choose an engine.

### 2. What stays the same

- The focus pipeline stays the product. Every transition is still decided by facts the server reads, never by asking a model whether it is done. Goal mode's fixed policy, the push budget and the per-pipeline opt-ins keep their current meaning.
- Provider neutrality and bring-your-own-subscription stay. Together with working in a real project folder on the user's own computer and the verification gates, they are what TARS offers that hosted builders (Lovable, Bolt, Replit, v0) do not. Those services need no install, and that gap is the largest risk to this decision.
- Nothing is removed. Everything the console shows today stays, as the expert mode (§4).

### 3. One flow for every kind of work

Every job runs the same five steps: **idea → plan → generate → check → publish**. Vibe coding is the first kind of work on that flow. *(Amended 2026-11-29: the first version stops after check. See "Amendment 2026-11-29".)*

A **work kind** bundles what one kind of work needs: the stage template, the bot team, how the result is shown, how it is checked, and where it is published. It stands on focus templates (`focuspipeline.Template`), which already run development, writing and research on one stage model; it adds no new way to run or to move between stages.

Three seams are built now so that other kinds can be added later, and nothing else for them:

1. The work kind itself. The first one is "make a web app".
2. A result view per kind. The first one is a running web preview; a text viewer or a media player comes later.
3. Publish targets as skills with a companion CLI in `tars-skills` (the extension rule in `CLAUDE.md`). The first one is a web deploy; YouTube or a social post comes later. *(Amended 2026-11-29: the web deploy is not built, and publishing for other kinds of work is undecided.)*

What differs for generated work and is allowed for in the design:

- A novel has no exit code. The check step has two parts, an automatic check and a person's check, and the work kind sets the weight of each. For code the automatic check carries it.
- Large media files do not belong in git. The easy screens say "version" and "go back"; the storage behind them can differ per kind. Only git is built now.
- More accounts get connected over time. Connecting an account is one shared screen, shown at the moment an account is first needed, not in onboarding. *(Amended 2026-11-29: the first version has no such screen.)*

### 4. Easy mode by default, expert mode one click away

*Amended 2026-11-24: expert mode is no longer one click away. It is hidden unless the config turns it on (`console.expert_mode`); see "Amendment 2026-11-24". The text below is the 2026-11-21 decision.*

**Easy mode** is what a new install opens on. It has three everyday screens and two that appear only when needed *(amended 2026-11-29: the result has no publish, and there is no Connect screen)*:

- **Start** (first run, or when the engine is not ready): the current state and the one next thing to do. No provider, tier or folder choice.
- **Make:** one box to say what to make.
- **Progress:** the bot team and what each is doing, and the one thing the user needs to confirm.
- **Result:** the running preview, "change it like this", go back to an earlier version, and publish.
- **Connect** (the first time publish is pressed): one account, through a browser sign-in.

**Git and pull requests are hidden in easy mode.** Version control runs on the user's computer without being named, a GitHub account is not required, and a job ends by applying verified work to the project, not by a pull request. These words do not appear on an easy-mode screen: git, commit, branch, worktree, PR, merge, tier, permission mode, verify, triage, gate, pipeline.

**Expert mode** is the console as it is today: the session board, the focus pipeline screens, the chat workbench and settings. A switch in easy mode opens the same project there. Both modes read the same data, so there is nothing to sync. An existing workspace opens in expert mode, so current use does not change. Importing an existing project, GitHub and pull requests, template editing, changing a bot's engine or instructions, goal mode and permission modes are expert-mode features.

**After the plan is approved, easy mode does not ask** (decided 2026-11-21). A beginner cannot judge a reviewer's finding, so an easy-mode project runs on goal mode's fixed policy once its plan is approved: low findings are set aside, every other one is fixed, retries have a budget, and the session's permission mode is `auto` meanwhile. Goal mode stays admin-only everywhere else; the exception is the project folder TARS created for easy mode (`Pipeline.GoalAfterPlan`, set by the server; goal mode starts inside the plan approval itself, before the build turn, and never again once a person has turned it off). Publishing is never part of it: it is always a person's click (§7). *(Amended 2026-11-29: the first version has no publishing at all.)*

A switch of every screen at once would shake the whole console e2e suite (`make console-e2e`; see the #1194 note in `CLAUDE.md`). The easy screens are added beside the existing ones and become the default for new installs only once they cover the first-run path.

### 5. Bots are a visible team, each with its own setup

Bots are shown by name and role, doing the stages in turn. The user sees who is working. A work kind comes with its team already assigned, so nothing has to be chosen before the first job.

Each bot is its own record (`bot-mode.md` §1) with its own **model** (engine), **instructions**, **memory**, **skills** and **tools**. The maintainer asked for this on 2026-11-21: it is what makes a bot a bot in Grok Bot, Orca and the others. What exists for each today:

| Per bot | Stands on | New work |
| --- | --- | --- |
| Model | tiers and `tier_pin`, already per session and per turn | the binding from a bot record |
| Instructions | the session prompt override layer | the binding |
| Skills | the per-session skill allowlist | the binding |
| Tools | the per-session tool allowlist for native providers; for `claude-code-cli`, deny rules and the MCP server set | the binding. A CLI engine's own tools are limited by its permission rules, not chosen one by one |
| Memory | nothing: memory is one store per workspace | a memory store per bot, beside the shared facts about the user. This replaces `bot-mode.md` §7 |

**A stage of a template names its bot.** This is `bot-mode.md` §6, and it is how a team is put together: the work kind's template maps each stage to a bot, and a user's own template can map its stages to any bot, built in or added. The mapping changes who does a stage; it never changes what decides the transition.

**The user can add a bot.** A bot is added by describing it, through the same draft → preview → approve flow as focus templates (`bot-mode.md` §8): the model proposes a record, the server validates it, a person saves it. Built-in bots cannot be overwritten, and bot records are never read from a repository's `.tars/` (`bot-mode.md` §1).

| Bot | Does | Stands on | When |
| --- | --- | --- | --- |
| Leader | Hears the idea, writes the plan | plan stage | first version |
| Maker | Builds to the plan | build stage | first version |
| Reviewer | Looks for problems in what was made | review stage | first version |
| Checker | Runs it and reports pass or fail | verify commands, scripted browser checks | first version |
| Publisher | Puts it online | publish stage, a deploy skill | first version *(amended 2026-11-29: not built; the first version's team is the four bots above)* |
| Operations | Watches what was published | nothing yet (pulse watches TARS itself) | later |
| Automation | Repeats a job on a schedule | cron, with no beginner screen | later |

The names are a proposal; they were chosen to fit generated work too.

- The checker's verdict is a script's exit code, not a model's opinion. It is drawn as a bot, and the transition still rests on the fact.
- The server hands work from one bot to the next. Bots do not message each other or decide whose turn it is (`bot-mode.md` §6).
- A bot's permission ceiling can only narrow what a stage may do, and a bot is not a security boundary (`bot-mode.md` §6, §9).
- *(Amended 2026-11-29: four bots, without the publisher.)* The first five bots can ship as names on existing stages before bot records exist (phase 2). Records, per-bot setup, adding a bot and mapping bots to template stages come in phase 6.

### 6. Checking the result is the core of the product

A beginner trusts the result only if it is shown to work. Scripted checks go into `verify`: a browser script with an exit code, such as `agent-browser` or Playwright. A model judging the screen does not decide. In one comparison on 2026-11-21, `agent-browser` (no model, about 1.3 s) and `aside exec` (model verdict, about 28 s) each caught the same planted bug 3 out of 3 times. The scripted one is the kind a transition may rest on. The opt-in computer-use e2e stays off by default and frozen (`focus-mode.md`).

A failed check is told in plain words: which screen, what was expected, what was seen. The result screen's preview is what the user looks at. The verify exit code is what the pipeline moves on.

### 7. The first version

- **What can be made:** web apps only, on one technical stack that the work kind fixes, because a beginner cannot choose one.
- **The stack (decided 2026-11-21):** React and TypeScript on Vite with the Cloudflare Vite plugin; server code is a Worker in the same project, written with Hono; saved data is D1; styling is Tailwind. One command starts the preview, the page and the API answer on one address, and the preview runs in the same runtime the published app does, with D1 simulated on the user's computer and no Cloudflare account until publish. Measured that day on the maintainer's Mac (Node 26, a fast connection) with Cloudflare's own scaffolder (`create-cloudflare` 2.75.0, `--framework=react`): scaffold and install 25 s with an empty package cache and 10 s with a warm one, 2 s more to add Hono and Tailwind, first page from the preview server after about 1 s, a build in 1 s; a row written through a Hono route to local D1 was still there after a restart. Not measured: a slow connection, an older Mac, installing Node itself, a real deploy, and how well a model builds on this stack.
- **Saved data is in.** A sign-up form is among the first things a beginner asks for, and local D1 needs no account, so an app that stores data can be made, previewed and published *(amended 2026-11-29: made and previewed, not published)*. Secrets (payments, outside API keys) stay out.
- **Where it ends** *(amended 2026-11-29: with the checked app running on the person's computer; the rest of this item is the 2026-11-21 decision)*: at publish, with one real target. Publishing is the last step of the shared flow, and stopping before it would leave the most important seam untested. The candidate is Cloudflare (a free account, upload without GitHub, no deploy quota that repeated publishing runs into); its limits are checked against the official documentation before it is built.
- **Publishing is always a person's click.** It cannot be undone, so goal mode never does it. The server reads the published address itself before saying it is online. *(Amended 2026-11-29: the first version has no publishing. The rule holds for any that is added later.)*
- **Platform:** the macOS desktop app first. It is the only install that already carries the server.
- **The measure:** a new user gets from installing the app to seeing their own idea running within 10 minutes.

Not in the first version: apps that need secrets when published, importing an existing project in easy mode, Windows, a Codex engine, the operations and automation bots, other kinds of coding (mobile apps, automation scripts), and any generated-work kind.

## Relation to other records

- **`product-focus.md`:** its pipeline-first rule holds. Its audience, classification, freeze and success criteria change; that record carries the amendment. This is the answer to its first reconsider condition, taken before the review date.
- **`bot-mode.md`:** §1, §3, §4 and §6 stand, and so does §8's way of creating a bot by describing it. §2 ("TARS is the primary bot") and the rest of §8 ("the console opens on bots") are replaced by §4 and §5 above: the console opens on easy mode, where bots are a visible team. §7 (one shared memory) is replaced by a memory per bot beside shared facts about the user (§5). §5 (fork out / adopt in) is owned by `claude-code-handoff.md`.
- **`claude-code-handoff.md`:** unchanged in content. It is an expert-mode feature: it is for someone who also runs Claude Code.
- **A known bug, independent of this record:** when a session goes to another provider and then comes back to `claude-code-cli`, `handler_chat_execution.go` resumes the old `UpstreamSessionID` and loses the turns made in between (`bot-mode.md` phase 0). It is a fix, not a feature.

## Phases

The easy screens are added beside the existing ones throughout.

0. **Records.** This record and the amendments to the three above. Done (#1391).
1. **Checking.** Done (#1392), for templates that end in a pull request. Scripted browser checks in `verify`, with failures told in plain words. Done when a planted screen bug stops a pipeline.
2. **The easy flow.** The "make a web app" work kind (the built-in `webapp` template: plan, make, review, no pull request, marked `web_ui` so phase 1's checks apply), a template that ends without a pull request and applies verified work to the project (the server commits it as a version the moment the last verification passes; `Pipeline.Saved`), creating the project folder and its version control without asking (`internal/easyproject`, `POST /v1/easy/projects`: a folder under `~/TARS Projects`, the pinned scaffolder, git, then the pipeline, its first turn sent by the server; a real scaffold took 10 to 16 s on 2026-11-21), the Make and Progress screens (`/console/easy`), and the bots shown on stages. Done when one sentence leads to "finished" with none of the hidden words on screen (checked automatically).
3. **The result.** Running the user's app and showing it, "change it like this", and going back to an earlier version. Running and showing it: the finished project's result screen starts the project's own development server on a free loopback port and shows it in place (`easyproject.Previews`, `/v1/easy/projects/{id}/preview`); the server stops a preview nobody has looked at for ten minutes. A console opened from another computer cannot show it, because the app answers only on the computer TARS runs on. "Change it like this": once a version is saved, the person's words open the next run in the same folder (`POST /v1/easy/projects/{id}/changes`), which plans, waits for approval, runs on goal mode and saves a new version like the first; one run works in the folder at a time. Going back: the result screen lists the saved versions in the team's own words; going back to one saves its files as the newest version, so nothing is rewritten and the versions after it stay in the list. Files the history does not hold (installed packages, the app's local data) are not changed by going back.
4. **Onboarding.** The Start screen, checking the engine's install and sign-in, and plain messages for subscription limits. The Start screen (`GET /v1/easy/readiness`, `easyproject.ReadinessOf`) replaces the make box while this computer lacks what a project needs. It checks two things: the engine (an engine is chosen, a CLI engine's program is installed, and Claude Code is signed in, read with `claude auth status`, which spends no usage) and the build tools (Node and npm). It explains only the next step, in that order, and checks again by itself every few seconds. For signing in to Claude Code on macOS, a button at the desk opens a Terminal window that runs only the official `claude auth login` (`POST /v1/easy/sign-in-window`, decided 2026-11-29). The person signs in to the unmodified program with their own account; TARS takes no part in it, never sees or keeps anything from it, and learns the result only from the same check. Anthropic's published terms do not mention this case and Anthropic has not confirmed it, so these limits are firm. A phone or another computer gets the written steps. Easy mode on a server with no AI set up does not open the setup wizard. It sets up Claude Code on every tier itself (`POST /v1/admin/setup/easy`, only while setup is still needed) and waits for the restart, so a beginner never picks a provider or a tier. A turn refused by the subscription's usage limit is recorded as such when it fails (`BlockedFact.UsageLimit`, with when it lifts in the provider's words or as a time), so the progress screen says the team is taking a break and when the AI comes back, instead of "needs a look". Goal mode stops on it rather than retrying into the limit; **Continue** retries the refused turn and, for an easy project whose goal mode the limit ended, turns goal mode back on (`GoalDueOnApproval`). Nothing waits for the reset by itself: a limit's reset time is not always given, and a retry that lands while the limit is still spent only pauses again. Done when three people other than the maintainer get from install to a first result within 10 minutes, without help.
5. **Publish.** *(Stopped 2026-11-29 and will not be built; see "Amendment 2026-11-29".)* The publish stage, the Connect screen and the deploy skill. Done when the published address opens and the server has read its answer.
6. **Bots.** Bot records with their own model, instructions, skills, tools and memory; adding a bot by describing it; a template stage naming its bot (`bot-mode.md` phase 2 and the editor of its phase 3). Done when a bot the user added runs a stage of the user's own template with its own model and memory.
7. **Expert switch and handoff.** The mode switch, "open this folder in another tool", and `claude-code-handoff.md` phase 1. *(Amended 2026-11-24: there is no switch inside vibe mode. The config field `console.expert_mode` is the switch, and handoff features belong to expert mode.)*

Easy mode becomes the default for new installs after phase 4. Done in phase 4-4: the config a new install starts from names easy as the console's mode (`console.default_mode: easy`), so `/console` opens easy mode, and a server that still needs setup opens it instead of the wizard. A workspace that set no mode keeps opening in the workbench (§4: current use does not change). *(Superseded 2026-11-24: without `console.expert_mode` a workspace opens in vibe mode.)*

## Amendment 2026-11-24: vibe mode only

The owner reviewed the redesign of easy mode (shown as "Vibe code mode"; `docs/plans/vibe-mode-redesign/README.md`) and decided on 2026-11-24 that **vibe mode is the product**. Expert mode (the session board, the chat workbench, settings) and focus mode are hidden from a vibe-mode user, and no screen that user sees links to them.

What changes:

- A config field, `console.expert_mode` (`console_expert_mode`, env `TARS_CONSOLE_EXPERT_MODE`), decides whether the workbench and focus mode exist. It is off by default, **also when the field is absent**, so an existing workspace that never set it opens in vibe mode after the upgrade. The maintainer turns it on in their own config. This reverses §4's "an existing workspace opens in expert mode": the owner's direction was that expert mode is hidden by default.
- With it off, `/console` and every workbench or focus address open `/console/easy`; the sidebar, the command palette, the keyboard shortcuts, CASE and the header's workbench parts (status pill, notification list, budget) are not there; vibe-mode screens show no expert link. The setup wizard stays reachable only from vibe mode's own Start screen (choosing an AI when none is set). A server that needs setup always sets itself up from vibe mode.
- With it on, the console is as it was before, including `console.default_mode`.
- The server sends the flag to every caller on `/v1/healthz`, because a user-role console cannot read the config and must know before it draws anything. It is a console setting, not an access boundary: the workbench's API routes keep their own authentication.

Not changed: principles 1 to 3 and 5, §1 to §3 and §5 to §7, and every rule about hidden words, facts deciding transitions and publishing being a person's click.

## Amendment 2026-11-29: no publishing in the first version

The owner stopped publishing on 2026-11-29, before any live check. **The first version ends with the checked app running on the person's computer.** It has no publishing, no Connect screen and no publisher bot, and no screen shows or promises them. Phase 5 will not be built. What was researched and what stays are in [`vibe-publish.md`](vibe-publish.md).

What changes:

- **§3, the shared flow.** Vibe coding runs idea → plan → generate → check. The third seam, publish targets as skills, is not built, so no web deploy skill is added.
- **§4.** The Result screen has the running app, "change it like this" and going back to an earlier version. There is no Connect screen.
- **§5.** The first version's team is the leader, maker, reviewer and checker. The operations bot, which would watch what was published, has nothing to watch.
- **§7, "Where it ends".** It ends with the app checked and running on the person's computer, not at publish. A paired phone can still open that app while the computer is on. Where an earlier section counts publishing as part of the first version, this amendment replaces it.
- **Phase 5** is stopped. The other phases stand.

What stays:

- **Publishing is always a person's click.** This is still the general rule for any publishing added later. Goal mode never publishes, and the server reads a published address itself before saying it is online.
- **The team is kept from deploying.** A bot should not put an app on the internet when TARS itself cannot. The deny rules and the template's instructions stay (`vibe-publish.md`, "As built: the publish guard").
- **The fixed stack of §7** stays, with D1 simulated on the person's computer and no Cloudflare account.

**Undecided:** publishing for other kinds of work, such as video or books. This amendment neither plans nor rules it out.

## Amendment 2026-11-29: how bots are built (phase 6)

The owner approved this design on 2026-11-29, after a small experiment with Claude Code 2.1.331. It adds detail to §5 and to `bot-mode.md` §1, §3, §4 and §6. Where they differ, this amendment applies.

**Decided by the owner**

- **Screens.** Adding bots and choosing who does each stage happens on a **Team** screen in vibe mode, for web apps. Choosing bots cannot change the stages, their order or the safety rules.
- **Memory.** Facts about the user and the project are shared. What a bot learned in its role is its own. A bot cannot freely change the shared facts about the user. This keeps memory organized; it does not keep it secret.
- **Phones.** A phone cannot add, edit, delete or choose bots. Work started from a phone uses the team saved at the desk: the project's own team, or the desk's default team for a new project.

Two more decisions, made by the owner on 2026-11-30:

- **Who makes fixes.** The bot that built the work fixes review findings, failed checks and pull request findings: the bot of the latest earlier build stage that was not skipped. With no such stage, the bot of the review or PR review stage makes the fixes and then reviews them.
- **Every stage has a bot.** In a pipeline that names at least one bot, the server gives each unnamed stage that runs a model a built-in bot: the leader for plan; the maker for build, pull request and merge; and the reviewer for review and PR review. This is saved in the pipeline and never in its template. After an unnamed build stage, the built-in maker makes the fixes.
  - No model turn runs in such a pipeline's own visible session. That gives one rule to check, and other bots' text no longer reaches it through fix prompts or answers. Bot text can still get out in other known ways, such as task notes, forks and follow-ups, and each of those is blocked separately.
  - After the pipeline stops or finishes, a typed message goes to the last bot that worked and never moves the pipeline. Automatic model turns stay refused in that session.
  - The owner accepted more conversations, which may cost more. If the usual engine is not supported and any stage needs a default bot, the pipeline cannot start.
  - The server refuses to start when giving out default bots would make one built-in bot both make and review work. A person can still choose one bot for both. This does not make reviews independent in every case.
  - Pipelines that name no bot do not change. Bots may still reach other conversations through files or the shell, so this is not a security boundary.

**The design the owner approved**

- **Records.** A bot's engine is a tier. A bot names only skills, tools and MCP servers that are already configured. It holds no commands, MCP server definitions or credentials. The server checks the record, and a person at the desk approves it before it is saved. The built-in bots cannot be overwritten, and records are never read from a repository.
- **A session for each bot.** In a pipeline, each bot works in its own fresh session and gets a handoff written by the server (the goal, the approved plan, its stage's work and the recorded results). In the experiment, a resumed session kept the first role by default. With `--system-prompt-snapshot off`, the new role applied, but the earlier conversation was still visible. A pipeline keeps a copy of each bot it uses, so later edits do not change a running pipeline.
- **Transitions.** Facts still decide every transition. The checker is still a script's exit code, and no bot can replace it. Pipelines that name no bot behave as before (`no_opt_in.golden` is not rewritten).
- **Tools.** A bot's Claude Code built-in tools are limited with `--tools` on every call, including resumes and retries. This must first be shown to work with TARS's own tool bridge. A bot's permission ceiling is applied last and can only narrow. A bot's list of skills does not hide skills the owner has installed.
- **Vibe projects.** Bots run only on `claude-code-cli`. The publish guard and the no-publish instructions apply to every bot. In the first version, a bot the user added gets no extra MCP servers.

**Accepted limits**

- **Files.** Claude Code's deny rules did not stop a script from changing bot records, and memory files have the same risk. Before using a record, the server checks it against what was approved at the desk and refuses it if it has changed. A team that can also change the approved copy or the pipeline's own copy can still get around this check. Only isolation by the operating system would be a real boundary. It is not part of this version.
- **Publishing.** The guard refused the direct command, but it did not stop a script file, a Python subprocess or a stand-in MCP tool. It is still a guardrail, not a security boundary (`vibe-publish.md`). Work started from a phone has the same limits.
- **Not settled.** The experiments called Claude Code directly, not through TARS. They did not settle package scripts or whether a project's `CLAUDE.md` loads. They did not test long conversations or compaction. Each PR tests what it depends on.

**Order.** Each PR is merged before the next one that depends on it or changes the same files: (1) template drafts keep their settings; (2) resuming across providers, plus checking whether changed instructions reach resumed turns; (3) bot records; (4) bots on stages, with a session for each bot, handoffs and recovery; (5) skills, tools and the permission ceiling; (6) memory for each bot; (7) the user's own team in vibe projects; (8) the Team screen; (9) the acceptance check from phase 6.

## Consequences

- **The README and the marketing site lead with the beginner.** For example: "Say what you want to make; TARS builds it, checks that it works and shows you." The pipeline explanation moves under it.
- **Work aimed at experienced users slows down.** The workbench and the handoff features keep working, but they are not where new effort goes first.
- **Setup is the hard part.** A beginner still needs a paid AI subscription and has to install and sign in to Claude Code. TARS can check and explain that step; it cannot do it for the user.
- **The stack brings its own setup and weight.** It needs Node on the user's computer, which a beginner's Mac usually lacks, so the app has to bring or install it. One project's dependencies took about 560 MB; ten projects would pass 5 GB unless installs share packages or old projects' dependencies are cleared. The preview server answered on `localhost` and not on `127.0.0.1`, so the preview and the scripted checks must name the address the same way.
- **Scope can widen again.** The freeze in `product-focus.md` existed because the surface was wider than one person could keep correct. The list under "Not in the first version" and the three seams of §3 are the limit; a generated-work feature outside those seams waits.

## Open decisions

1. How the stack's runtime reaches a beginner's computer and how its disk use is kept down (see Consequences). Decided in phase 4 at the latest.
2. Whether importing an existing project belongs in easy mode. This record keeps it in expert mode; that was not discussed with the maintainer.
3. The bot names (§5).
4. How the CASE companion relates to the bot team: whether CASE is the leader bot or stays separate.
5. *(Decided 2026-11-29: a Team screen in vibe mode.)* Where adding a bot and mapping bots to stages live. Adding a bot by describing it suits easy mode; editing a template's stages is an expert-mode screen today. Not yet decided: whether easy mode gets a simple "team" screen for both.
6. *(Decided 2026-11-29: as proposed.)* What a bot's own memory holds and what stays shared. Proposed: facts about the user and the project are shared; what a bot learned doing its own role is its own.
7. Whether easy mode asks the user to approve the plan. This record keeps the approval. If a beginner cannot judge a plan, starting at once and correcting on the result screen may serve better.

## Re-evaluate when

- Phase 4 ships and no one outside the maintainer finishes a first run within a month. Then the gap is install and setup, not the screens, and a hosted path or a TARS-provided model has to be considered.
- A hosted builder adds bring-your-own-subscription and work on a local project. Then TARS's remaining difference is the verification gates alone.
- A coding tool the pipeline runs on ships a beginner mode with the same staged, verified flow. This is `product-focus.md`'s second reconsider condition, seen from this side.

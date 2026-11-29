# Decision: Publishing a vibe project

Status: stopped by the owner on 2026-11-29, before any live check. TARS does not publish a vibe project. The publish guard stays.
Date: 2026-11-29.

## Where this stands

- **Publishing will not be built.** PRs 3 to 8 were never started and will not be built. No Cloudflare account was used: no live check, sign-in or deploy took place. Vibe mode still makes, checks and changes an app on the person's computer, and goes back to earlier versions.
- **The approvals no longer apply.** Accepting this record approves nothing more, and neither do the decisions below. Publishing would need a new decision. The facts below would have to be checked again for it.
- **PR 1** (devlikebear/tars#1433) was merged. Its publish guard stays, because a bot should not put an app on the internet when TARS itself cannot. Its data-change rules were removed, because they were only for publishing. What is still built is in "As built: the publish guard" and "Instructions".
- **PR 2**, the publish skill and its CLI (`tars-skills` PR 13), was merged but never added to the registry. Its removal was requested.
- **The screens** no longer show or promise publishing. The disabled Publish buttons, the publish step, the publisher bot, the board's Online column and the server's reserved `published` state were removed.

"Context" through "Order of work" is **history**. It records what was found, designed and decided on 2026-11-29 before the work stopped. None of it is a plan. Where it says "today", "planned" or "will", it means that day.

## Context (history)

A vibe project's team makes a web app that runs on the owner's computer (`vibe-coder-identity.md` §7). Publishing puts a saved version of it on the internet. It is unit 9 of `docs/plans/vibe-mode-redesign/README.md` and phase 5 of `vibe-coder-identity.md`. Two rules were already decided: **publishing is always a person's click**, so goal mode never publishes, and **the server reads the published address itself** before saying the app is online.

The team can break the first rule today:

- After the plan is approved, its session runs in the `auto` permission mode.
- Nothing in the `webapp` template forbade deploying.
- The one real project looked at has a model-written `package.json` script, `"deploy": "npm run build && wrangler deploy"`.
- Wrangler uses a login already saved on the computer, and `wrangler deploy --temporary` needs no login ([doc] [temporary deployments](https://developers.cloudflare.com/workers/platform/claim-deployments/)).

Whether `auto` mode would allow a real deploy was not tested. The rule should not depend on it.

## How facts are marked (history)

- **[doc]**: read on the linked official page on 2026-11-29.
- **[src]**: seen in Wrangler 4.169.0, the version installed in that project, in its bundled code or its offline `--help`. It is what that version does, not a documented promise.
- **Unverified**: neither settles it.

## What was checked (history)

This research is kept as a record. It was read on 2026-11-29 and is not kept up to date.

### Limits and price

- Workers Free allows 100,000 Worker requests a day (reset at 00:00 UTC), 10 ms of CPU per request, 100 Workers per account, 20,000 asset files per version and 25 MiB per file. Over the daily limit a request gets error 1027; over the CPU limit, error 1102. [doc] [Workers limits](https://developers.cloudflare.com/workers/platform/limits/)
- Static asset requests are free and unlimited. Paths under `run_worker_first` count as Worker requests and answer 429 over the limit. [doc] [Static asset billing](https://developers.cloudflare.com/workers/static-assets/billing-and-limitations/)
- Workers Paid costs at least $5 a month per account, and use above what it includes is billed. [doc] [Workers pricing](https://developers.cloudflare.com/workers/platform/pricing/)
- D1 Free allows 10 databases per account, 500 MB each and 5 GB in all, with 7 days of Time Travel. [doc] [D1 limits](https://developers.cloudflare.com/d1/platform/limits/)
- D1 Free allows 5 million rows read and 100,000 written a day. Queries fail over a daily limit; inserts and table changes fail over the storage limit. [doc] [D1 pricing](https://developers.cloudflare.com/d1/platform/pricing/)
- Unverified: whether a free account ever needs a card, and how to read which plan an account is on.

### Sign-in

- The default sign-in returns to `localhost:8976` on the computer, which a phone's browser cannot reach. `wrangler login --device` needs no callback: it prints `https://dash.cloudflare.com/oauth2/device` and a code that can be approved on another device, and ends after at most 5 minutes. `--browser=false` opens nothing on the computer. [doc] [Wrangler login](https://developers.cloudflare.com/workers/wrangler/commands/general/#login)
- A login asks for every scope unless `--scopes` narrows it (same page). `account:read`, `user:read`, `workers_scripts:write` (its description includes subdomains) and `d1:write` exist. [src]
- Credentials are a plain-text TOML file by default. `--use-keyring` gives an encrypted file and a Keychain key; the example entry in the docs is service `wrangler`, account `default` (same page). The folder is `<XDG config>/.wrangler`, but an existing `~/.wrangler` directory wins even when `XDG_CONFIG_HOME` is set [src], so **isolation by XDG alone can fail**. Whether a keyring login would share its Keychain entry with the person's own Wrangler is unverified.
- Wrangler profiles are beta or experimental ([doc] [Profiles](https://developers.cloudflare.com/workers/wrangler/profiles/)), and `auth create --help` has no `--device` [src].
- A new account takes an email and a password, and Cloudflare then sends a verification email ([doc] [Create an account](https://developers.cloudflare.com/fundamentals/account/create-account/)). Some dashboard tasks need a verified email ([doc] [Verify an email](https://developers.cloudflare.com/fundamentals/user-profiles/verify-email-address/)).
- Unverified: whether sign-up can finish inside a device approval, whether Workers or D1 need a verified email first, whether the four scopes are enough with `--device`, whether the login works without a terminal, and how the account is chosen.
- `wrangler deploy --temporary` (4.102 and later) deploys with no login. The app must be claimed within 60 minutes or the account is deleted, and it may hold at most one D1 database (100 MB) and 1,000 files of 5 MiB. Wrangler says that continuing accepts Cloudflare's terms. Claiming gives no lasting access, so later publishes need a login anyway. [doc] [Temporary deployments](https://developers.cloudflare.com/workers/platform/claim-deployments/)

### Addresses

- An address is `<worker name>.<account subdomain>.workers.dev`. A name has letters, digits and dashes, at most 63 characters, with no dash at either end. The docs call workers.dev suitable for personal or hobby projects that are not business-critical. [doc] [workers.dev](https://developers.cloudflare.com/workers/configuration/routing/workers-dev/)
- Every Worker in an account shares the subdomain, and it can be changed in the dashboard. The API reads and sets it. [doc] [Subdomain API](https://developers.cloudflare.com/api/resources/workers/subresources/subdomains/)
- With no subdomain Wrangler asks for one, but **when it detects an AI agent it registers one from the project's name without asking**. It checks whether a name is free at `GET /accounts/{id}/workers/subdomains/{name}`, which that API page does not list. A new subdomain's DNS may take a few minutes. [src]
- A normal deploy to the name of an existing Worker updates it. `failIfWorkerNameTaken` is set only in some cases without a config file, and `deploy --help` shows no create-only flag. [src] Whether an atomic create exists is unverified.
- Browser Integrity Check is always on for workers.dev and refuses some libraries' default User-Agents with error 1010 (workers.dev page above). [doc]
- Version URLs are public when enabled and, with no setting of their own, follow workers.dev. Turning off the workers.dev route does not turn them off. [doc] [Version URLs](https://developers.cloudflare.com/workers/versions-and-deployments/version-urls/) and the workers.dev page

### Data

- A binding with no id is created on deploy, and its id is written back to the config. [doc] [Automatic provisioning](https://developers.cloudflare.com/workers/wrangler/configuration/#automatic-provisioning)
- Migrations are `.sql` files, and the applied ones are recorded in `d1_migrations`. [doc] [D1 migrations](https://developers.cloudflare.com/d1/reference/migrations/) A non-interactive apply skips the confirmation, takes a backup and rolls back a migration that fails. [src] **Inference, to be tested:** editing a file under an already applied name would not run it again.
- Local and remote data are separate. [doc] [D1 local development](https://developers.cloudflare.com/d1/best-practices/local-development/) Local data is in the git-ignored `.wrangler` folder, so an export of a saved commit leaves it out. **Rows inserted by a migration would be published.**
- A binding marked `remote: true` reaches the real resource while the code runs locally. [doc] [Local development](https://developers.cloudflare.com/workers/development-testing/)
- Time Travel restores in place and is destructive. [doc] [Time Travel](https://developers.cloudflare.com/d1/reference/time-travel/)
- Saved data can be read with `wrangler d1 execute --remote --json` [src] or the query API ([doc] [D1 query](https://developers.cloudflare.com/api/resources/d1/subresources/database/methods/query/)). Both use the owner's credentials, so the app needs no public admin page. **Inference:** these reads count toward the daily row limit.

### Going back and taking down

- A rollback changes the Worker but never its connected resources, and older code can fail on newer data. [doc] [Rollbacks](https://developers.cloudflare.com/workers/versions-and-deployments/rollbacks/)
- `DELETE /accounts/{id}/workers/scripts/{name}/subdomain` turns off all workers.dev subdomains for a Worker. [doc] [Delete script subdomain](https://developers.cloudflare.com/api/resources/workers/subresources/scripts/subresources/subdomain/methods/delete/) Whether that includes version URLs is unverified.
- The docs say `wrangler delete` deletes the Worker "and all associated Cloudflare developer platform resources". [doc] [Wrangler delete](https://developers.cloudflare.com/workers/wrangler/commands/workers/#delete) The part of the 4.169 code that was read deletes the service and cleans up the old site namespace and containers, not D1 [src]; what the API does on its side was not traced. Whether data survives it is unverified. So is whether a deleted D1 database can be recovered.

### In this repository

- `BoardOf` answers `done` for a finished pipeline, and `published` is reserved. The publisher bot and the publish step have placeholders. The Publish button is disabled on the desk and the phone.
- Versions are git commits. Nothing found records which commits passed their checks, and "Start the project" and "Unsaved work before going back" are commits that no run checked.
- `skillhub` installs a skill's files and checks them against the registry's sha256. No server code that runs a skill's companion CLI was found, but the search was not exhaustive.

## Design (history, not built)

1. **Tool.** A publish skill with a companion CLI in `devlikebear/tars-skills`. A person's click makes the server run the CLI, with no model involved. Publishing is never a builtin or MCP tool. If the server runs no skill's CLI today, running this one is a new mechanism, and its PR must justify it. The server checks the installed file's checksum and the CLI's protocol version. The Wrangler version is pinned.
2. **Connect.** Device sign-in on the desk and the phone: the code and an "allow in the browser" button. It first tries only `account:read user:read workers_scripts:write d1:write`. The login stays separate from the person's own Wrangler login. If the account has no subdomain, the person chooses one; Wrangler never does.
3. **Put online.** The saved commit is exported to a temporary folder and built with no Cloudflare login available. TARS writes the deploy config itself from an allowlist: assets, compatibility settings and one D1 binding named `DB`, with `preview_urls: false` and no source maps. Nothing else comes from the model-written config. An app that needs secrets or an unsupported feature is refused. "Checks passed" is shown only for a version with a record that it passed; that record is part of this work.
4. **Data.** Each app that stores data has one D1 database. TARS creates it explicitly, keeps its id and reuses it on every publish. The first version allows only adding tables, indexes and columns. It refuses anything else, inserted rows and edits to an already published migration included, says why in plain words and offers to have the team fix it. Practice data is never published.
5. **Online is a fact.** Each publish includes a unique marker file. The server reads the published address with its own User-Agent and says the app is online only after it has read this publish's marker and the first page. An older version answering does not count.
6. **Board.** `published` means that the team is done and the app is online. While the team works on a change the state stays `working`, with an "online" mark. A published project cannot be deleted.
7. **Going back.** The existing restore, then publish again with the same database. No `wrangler rollback` and no D1 Time Travel.

## Decisions of 2026-11-29 (history, no longer in force)

1. **Target:** Cloudflare, with `workers.dev` addresses. Custom domains come later.
2. **Sign-in:** device sign-in on the desk and the phone. If the live check shows that it does not work, the owner decides again.
3. **Address:** the person picks the app's name at the first publish and confirms the full address. The first version cannot change it later. A name that a Worker in the account already uses is refused. Ownership is checked before every republish and takedown.
4. **Price line** (Korean): "무료 플랜은 한도를 넘으면 일부 기능이 멈출 수 있어요. 유료 플랜은 요금이 나올 수 있어요." Nothing is said about a card until that is verified.
5. **Saved data:** "See who signed up" is called "저장된 정보 보기" in Korean. It shows every table, read-only. TARS never writes the data to a file or a log.
6. **That view is off while API auth is off.** The person turns auth on; TARS never does.
7. **Takedown** turns off only the address. It keeps the app and its data, which still count toward the 10-database limit. Permanent deletion is a separate action that needs the app's name typed in. Both work on the desk and the phone, and ship only after the live check shows that turning the address off works and keeps the data. A takedown that keeps data never uses `wrangler delete`.
8. **Release:** no unit 9 PR changes `VERSION.txt`. There is one release at the end, with the owner's go-ahead.

## Order of work (history)

This was the order when the work stopped. PRs 1 and 2 were merged. The live check did not happen, and PRs 3 to 8 were not started. See "Where this stands".

1. **tars:** this record, the publish guard and the data-change rules.
2. **tars-skills (planned):** the skill and its CLI, tested against a fake Cloudflare.
   - **Then the live check** with a real Cloudflare account. It needs the owner's separate go-ahead, and the owner signs in and accepts any terms. It settles what is marked unverified above, including device sign-in with the four scopes, and whether turning an address off works and keeps the data. The design is then updated with the results, and **the owner is asked again before PR 3**.
3. **Server (planned):** running the CLI, and Connect.
4. **Server (planned):** putting an app online, reading its address, the checks-passed record and the `published` state.
5. **Desk screens (planned).**
6. **Phone screens (planned)**, with the endpoint and scope checks and the demo desk's answers.
7. **The saved-data view (planned):** server, desk and phone.
8. **Takedown and permanent deletion (planned):** server, desk and phone.

PRs 7 and 8 include their own phone endpoint and scope checks and demo desk answers.

Accepting this record approves none of these: the live check; any sign-in, account, resource or deploy; any release; or any change to auth or Tailscale settings. Each needs its own go-ahead.

## As built: the publish guard

This section describes what TARS does now. PR 1 added the guard, and it stays.

**It is a guardrail, not a security boundary.** The bots run as the same macOS user as the owner. It stops the commands a model normally writes. It does not stop a determined program. Claude Code's documentation says the same of its rules: a deny rule covers the invocation Claude usually produces and "isn't a security boundary around the program" ([doc] [Permissions](https://code.claude.com/docs/en/permissions)). PR 1 adds no sandbox and no permission system.

### How the rules reach a run

- **Rules.** `easyproject.PublishDenyRules` holds them, and `easyPublishDeny` (`internal/tarsserver/easy_publish_guard.go`) adds them to the run's `ClaudeCodePermissionDeny`. This is the list that `.tars` rules already use, and it goes into a settings file made for each call. A `.tars` file's own rules stay beside them. The server's rules are never written to the project's folder, so nothing there can remove them.
- **Which runs.** A run is on a project when either of these is true:
  - It works in a folder in the project list, or inside one. For a session, that means its current folder, any other folder registered for it, or the folder its worktree was made from.
  - Its session is one that the project's record names.
- **Why the folder.** It is recorded before the first pipeline opens, while a session is recorded only after its first turn has been sent. The folder also covers the first pipeline after a change replaces it in the record, the hidden sessions beside a pipeline, and every project and change made before this rule, with nothing to migrate. An ordinary chat that a person opens in a project's folder gets the rules too, because it works on the same app.
- **If the project list cannot be read,** the folder that holds the projects (`~/TARS Projects`) stands in for all of them. Losing the record does not lift the rules.
- **Which turns.** All five places that run the agent loop apply the guard:
  - chat turns: a person's own message, focus turns (goal mode included), Q&A and the second opinion
  - cron prompts bound to a session
  - Telegram turns
  - pulse auto-resume
  - subagents, by the session that spawned them, their own session or the folder they work in

  Claude Code applies a session's rules to its own subagents and to its Monitor tool as well ([doc] [Subagents](https://code.claude.com/docs/en/sub-agents), [Tools](https://code.claude.com/docs/en/tools-reference)).

Sessions that do not work on a project keep exactly the rules they had.

### How the rules match

From the [permissions page](https://code.claude.com/docs/en/permissions) [doc]:

- `*` can go anywhere in a rule and matches any text, spaces included. A trailing ` *` that is the only wildcard also matches the bare command.
- A deny rule applies when any part of a compound command matches: after `&&`, `||`, `;`, `|`, `|&`, `&` or a newline, or inside a subshell, a command substitution or a loop. It also matches past any leading variable assignment.
- Runners such as `npx` are not removed before matching, so a rule has to cover them itself.
- Deny comes before ask and allow. An allow rule cannot make an exception to a deny rule. Rule lists from different settings files are combined ([doc] [Settings](https://code.claude.com/docs/en/settings)), so a project file can add rules but not remove these. Deny rules hold in every mode, `bypassPermissions` included ([doc] [Permission modes](https://code.claude.com/docs/en/permission-modes)).

**Checked with the real CLI** on 2026-11-29: Claude Code 2.1.331 in `auto` mode, in a small throwaway project. Every `wrangler` in the generated rules was replaced with the name of a local script that only echoes, and allow rules covered most of the commands. No Wrangler ran.

- **Refused (8 of 8):** a direct deploy by path; `npx` with `--temporary`; `npm run build && npm run deploy`; a login inside `$(…)`; a deploy after a variable assignment and a `--config` flag; `npm exec … -- deploy`; `d1 migrations apply --remote`; and `sh -c '… deploy'`.
- **Ran (5 of 5):** `npm run build`, another package script, `types`, a local `d1 execute` whose SQL contained "delete" and "login", and a local `d1 migrations apply`.

The unit tests check the full list against a small stand-in for the documented matching. It does not model subshells or quoting.

### What is denied

- **Wrangler commands that publish, sign in or out, or change the account.** They include `deploy` (so `--temporary` too), `versions`, `rollback`, `preview`, `pages deploy`, `triggers`, `login`, `logout`, `auth`, `delete`, `secret`, `d1 create`, `d1 delete` and `d1 time-travel`, and the commands of every other product that a project does not use. The rules cover Wrangler started directly, by path, through `npx` and other package runners, with a version (`wrangler@4`), with flags first, and as `wrangler.js`.
- **`--remote` on any Wrangler command,** and `wrangler dev -r`, its short form [src].
- **Package scripts whose name starts with `deploy`,** through npm, pnpm, yarn, bun and `node --run`.
- **`create-cloudflare`,** which deploys by default ([doc] [C3](https://developers.cloudflare.com/pages/get-started/c3/)). `wrangler init` is denied too.
- **Other ways to reach the account:** the `cf` CLI, whose KV commands act on the account by default ([doc] [KV commands](https://developers.cloudflare.com/workers/wrangler/commands/kv/)), `cloudflared`, and any command that names `api.cloudflare.com`.

### Tradeoffs

- **No single rule for all of Wrangler.** Denying `*wrangler*` would be shorter. It would also block `wrangler types`, `wrangler dev`, local D1 (`d1 execute`, `d1 migrations`) and even `cat wrangler.jsonc`, and an allow rule could not give them back. So account commands are listed one by one, and **an account command that a later Wrangler adds is not covered until it is added to the list.** Commands that only read the account, such as `whoami`, `d1 list` and `tail`, are not denied.
- **The subcommand must follow the program's name.** A rule that looked for `login` or `delete` anywhere after `wrangler` would block local SQL that uses those words. When a version or a flag comes between the two (`npx wrangler@4 d1 execute … 'delete from …'`), the rule cannot tell them apart, and that local command is blocked. The plain form, `npx wrangler d1 execute …`, works.
- **Rules match text, so some harmless commands are refused too:** `wrangler deploy --dry-run` (`npm run build` covers what it checks), `create-cloudflare --no-deploy` (TARS has already scaffolded the project), and a shell search for the words "wrangler deploy".

### What it does not stop

- **Hidden commands.** A shell script or program that the team writes and then runs; a package script with another name (`release`, `ship`); a quoted or renamed program; or a direct call to Cloudflare's API from code.
- **`verify` commands and the preview.** The server runs `verify` commands, and starts the preview with the project's own `dev` script, outside Claude Code's permission rules. **A model-written script can therefore publish from either one.** Only the template's instructions tell the team not to.
- **Other providers.** Native providers run commands with TARS's own `exec` tool. Its gate decides by tool and permission mode, and in `auto` it lets every command through. It has no command deny list, and copying Claude Code's matching there would be a new permission system. `antigravity-cli` uses its own tools and settings. These turns get only the instructions.
- **Runs that cannot be linked to a project.** Examples are a cron job without a session, a run in the folder above the projects, a subagent started by another subagent whose own session has no folder, and a session whose project has been deleted. Agent executors set up as outside commands in the config are not Claude Code runs either.
- **One-shot model calls outside the agent loop,** such as chat summaries, the session critic and the goal judge. They take no deny rules on any session. They are asked only for text, but on `claude-code-cli` those that do not turn tools off could still use them.
- **Other tools and hosts.** A connected MCP server that can deploy, the owner's browser, and other hosting companies' tools. The instructions forbid every host; the rules know only Cloudflare.
- **Existing logins.** The guard does not remove a Wrangler login or API token from a run's environment.

### Instructions

The `webapp` template's plan, make and fix instructions say: never deploy, in any form and to any host; never sign in to a hosting account or change anything in one, because putting the app online is not part of the work; never add a check or script that does any of these; never use `--remote` or a remote binding. If the folder is empty, they tell the team to run the scaffolder with `--no-deploy`. A pipeline copies its stages when it starts, so one already under way keeps its old instructions. It still gets the deny rules.

## Removed: data-change rules

PR 1 also added these rules to the same three sets of instructions. They were only for publishing, so they were **removed** when it was stopped. The template now sets no rules for how the database changes, as before PR 1. Its description of the stack still names the D1 binding `DB`. A pipeline that started while the rules were in place keeps its copy. The rules were:

- The database structure lives only in numbered `.sql` files in `migrations/`, never in app code at runtime.
- Those files only add tables, indexes or columns. They never insert, update or delete rows, and never drop or rename anything.
- An existing migration file is never edited, deleted or renamed. A change is a new file with a new name.
- Example or practice data never goes in a migration, so a published app starts empty.
- The binding keeps its name, `DB`.

They were only instructions. Nothing ever checked them.

## What would change this

- The owner decides to build publishing again. That needs a new record, and the general rule still holds: publishing is always a person's click.
- Claude Code changes how deny rules match, or Wrangler adds account commands. The rules and their tests change with them.
- A vibe project's team publishes despite the guard. Adding more patterns would not fix that. The choice would be to keep credentials away from the team's runs or to sandbox them, as a decision of its own.

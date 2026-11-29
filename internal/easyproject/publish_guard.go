package easyproject

import (
	"path/filepath"
	"slices"
	"strings"
)

// TARS does not publish a project, and its team must not put one online
// either (docs/decisions/vibe-publish.md). The team runs in the auto
// permission mode once its plan is approved, so the server gives every
// Claude Code run that works on a project the deny rules below. Deny rules
// win in every permission mode.
//
// They match the text of a command, as a model usually writes it. They are
// a guardrail, not a security boundary: a script can hide the command, and
// the project's verify commands run outside Claude Code altogether.

// wranglerAccountCommands are the Wrangler commands that publish, sign in
// or out, or change something in a Cloudflare account. Each also covers the
// commands that start with its words ("deploy" covers "deployments",
// "secret" covers "secrets-store"). What a project needs on this computer
// is left out: dev, build, types, check, and d1 execute, d1 migrations and
// d1 export, which reach the account only with --remote.
var wranglerAccountCommands = []string{
	"agent-memory", "ai finetune", "ai-search", "artifacts", "auth", "basin",
	"browser", "cert", "cloudchamber", "containers", "d1 create", "d1 delete",
	"d1 time-travel", "delete", "deploy", "dispatch-namespace", "email",
	"flagship", "hyperdrive", "init", "k2", "kv namespace", "login", "logout",
	"mtls-certificate", "pages deploy", "pages project", "pages publish",
	"pages secret", "pipelines", "preview", "publish", "queues", "r2 bucket",
	"rollback", "secret", "setup", "triggers", "tunnel", "turnstile",
	"vectorize", "versions", "vpc", "workflows",
}

// wranglerSpellings are how a command is started, up to the subcommand:
// directly or through any runner or path (npx, pnpm exec, node_modules/.bin),
// with flags first (also "npm exec wrangler -- …"), with a version
// (npx wrangler@4) and as the script itself. The subcommand must follow the
// name, rather than come anywhere after it, so that the SQL of a local
// `wrangler d1 execute` may hold a word such as "login" or "delete".
var wranglerSpellings = []string{"wrangler ", "wrangler -* ", "wrangler@* ", "wrangler.js "}

// scriptRunners start a package.json script by name. "*npm" covers pnpm.
var scriptRunners = []string{
	"npm run ", "npm run -* ", "npm -* run ", "npm run-script ",
	"pnpm ", "yarn ", "yarn run ", "bun ", "bun run ", "node --run ", "node --run=",
}

// PublishDenyRules are the Claude Code permission rules
// (https://code.claude.com/docs/en/permissions) that keep a project's team
// from publishing. A `*` matches any text, spaces included; Claude Code
// checks each part of a compound command against them.
func PublishDenyRules() []string {
	var rules []string
	deny := func(pattern string) { rules = append(rules, "Bash("+pattern+")") }
	for _, command := range wranglerAccountCommands {
		for _, spelling := range wranglerSpellings {
			deny("*" + spelling + command + "*")
		}
	}
	// Local commands reach the account with --remote (dev also with -r).
	deny("*wrangler*--remote*")
	deny("*wrangler dev -r*")
	deny("*wrangler dev * -r*")
	// "npm run deploy" hides what it runs. Scripts by another name are not
	// covered.
	for _, runner := range scriptRunners {
		deny("*" + runner + "deploy*")
	}
	// Cloudflare's scaffolder deploys unless told not to, and a deny rule
	// cannot except --no-deploy. TARS has already scaffolded the project.
	deny("*create-cloudflare*")
	deny("*create cloudflare*")
	// Cloudflare's other command-line tools and its API. cf acts on the
	// account by default.
	deny("cf *")
	deny("*npx cf *")
	deny("*npx -* cf *")
	deny("*.bin/cf *")
	deny("*cloudflared *")
	deny("*api.cloudflare.com*")
	return rules
}

// WorksOn reports whether a run works on one of the projects: sessionID is
// one of a project's sessions, or one of dirs is a project's folder or
// inside it. The folder is recorded before the first pipeline opens, so it
// is what covers the first turn, and it covers the sessions the record does
// not name: the first pipeline once a change has replaced it, and the
// hidden sessions beside a pipeline. Paths are compared as they are; both
// sides come with their links resolved (Creator.Start, session.Store).
func WorksOn(projects []Project, sessionID string, dirs ...string) bool {
	for _, p := range projects {
		if sessionID != "" && (p.SessionID == sessionID ||
			slices.ContainsFunc(p.Changes, func(c Change) bool { return c.SessionID == sessionID })) {
			return true
		}
		if strings.TrimSpace(p.Folder) == "" {
			continue
		}
		for _, dir := range dirs {
			if dir = strings.TrimSpace(dir); dir != "" &&
				(filepath.Clean(dir) == filepath.Clean(p.Folder) || inside(p.Folder, dir)) {
				return true
			}
		}
	}
	return false
}

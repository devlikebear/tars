// Package architecture records the repository's layering and provides the
// data the layer test enforces it from.
//
// The layers, outermost first:
//
//	cmd/            entry points
//	app layer       orchestration: the server, schedulers, watchdogs, runtimes
//	core layer      primitives: llm, tools, session, memory, skill, mcp, prompt
//	pkg/            the public API surface
//
// Imports may only point inward. The rule that actually matters, and the one
// the test enforces, is the reverse: a core package must never import an app
// package, and neither must anything under pkg/.
//
// This exists because the alternative — splitting the repository into
// tars-app / tars-cli / tars-console — buys the same discipline at a far
// higher price for a single maintainer. See
// docs/decisions/repository-layering.md for that decision and the criteria
// for revisiting it.
//
// Membership is a list rather than a directory convention on purpose. Moving
// ~60 packages into internal/app/ and internal/core/ would be a rename large
// enough to bury the actual constraint, and it would break every import path
// in the tree for no additional enforcement.
package architecture

// CorePackages are the primitives. They may import each other, standard
// library, and third-party code — never an app package.
//
// This set is the transitive closure of what pkg/* depends on, which is what
// makes the public surface's dependency weight a property of the layering
// rather than an accident.
var CorePackages = []string{
	"agent",
	"aside",
	"atomicwrite",
	"auth",
	// bashedithook decides whether a claude-code-cli Bash call edits a file
	// the shell way; `tars claude-hook bash` runs it as a PreToolUse hook.
	"bashedithook",
	"config",
	"execsandbox",
	"exepath",
	"git",
	"llm",
	"llmdefaults",
	// llmengine keeps the engines a server registered (a provider and a
	// model each, addressed by an opaque ref) next to the tier Router.
	"llmengine",
	"mcp",
	"memory",
	"prompt",
	"secrets",
	"session",
	"skill",
	"tool",
}

// AppPackages orchestrate: they own storage, scheduling, process supervision,
// HTTP surfaces, and the TARS-specific tool set. They may import core freely.
var AppPackages = []string{
	"agentruntime",
	"apihandlers",
	"apptool",
	"assistant",
	// bots keeps the bot records a person adds and what was approved
	// (docs/decisions/vibe-coder-identity.md phase 6). It runs none of them.
	"bots",
	"casebridge",
	"checkpoint",
	"consoleauth",
	"critic",
	"computeruse",
	"cron",
	// devmemory reads the developer's own Claude Code and Codex session
	// logs for development memory (focus-first-autonomy.md §8) and
	// extracts quote-checked note candidates from them nightly; off by
	// default.
	"devmemory",
	"easyproject",
	"embodiment",
	"extensions",
	// focuschat keeps the record of focus chats: board items with no stages,
	// one plain chat session each.
	"focuschat",
	"focuspipeline",
	"focusprobe",
	"goal",
	"initiative",
	"launchagent",
	"localembed",
	"notification",
	"onboarding",
	"ops",
	"plugin",
	// previewrelay serves a vibe project's app to the paired phone on an
	// origin of its own (docs/decisions/vibe-phone-preview.md).
	"previewrelay",
	"proofverifier",
	"pulse",
	"reflection",
	"release",
	"remoteaccess",
	"selfupdate",
	"serverauth",
	"sessionoverride",
	"sessionworktree",
	"skillhub",
	"tarsserver",
	// toolbridge serves a CLI provider turn its TARS tools over MCP on a
	// loopback port.
	"toolbridge",
	"workscheduler",
	"workstore",
}

// SharedPackages are leaf utilities with no layer opinion — small, dependency-
// light helpers either side may use. Listing them explicitly, rather than
// treating "unlisted" as shared, is what makes a newly added package fail the
// test until someone decides where it belongs.
var SharedPackages = []string{
	"agentharness",
	// architecture is this package: three string slices and a doc comment,
	// imported only by its own test.
	"architecture",
	"assetpath",
	"buildinfo",
	"cli",
	"envloader",
	// httpapi is the JSON request/response helpers; standard library only.
	"httpapi",
	"jev",
	// keepawake holds the OS's stay-awake assertion (macOS caffeinate);
	// standard library only.
	"keepawake",
	// machinelock is the machine-wide console-e2e lock (a mkdir lock folder
	// shared with frontend/console/scripts/e2e-lock.mjs); standard library
	// only.
	"machinelock",
	// procscope marks the processes a turn or verification run starts and
	// stops what they leave running; standard library only.
	"procscope",
	"scheduleexpr",
	"shellexec",
	"sysprompt",
	"tarsclient",
	// testutil holds helpers shared by tests; only _test.go files import it.
	"testutil",
	"textutil",
	"usage",
}

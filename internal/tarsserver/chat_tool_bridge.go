package tarsserver

import (
	"context"
	"strings"
	"time"

	"github.com/devlikebear/tars/internal/agent"
	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/llm"
	"github.com/devlikebear/tars/internal/mcp"
	"github.com/devlikebear/tars/internal/procscope"
	"github.com/devlikebear/tars/internal/secrets"
	"github.com/devlikebear/tars/internal/tool"
	"github.com/devlikebear/tars/internal/toolbridge"
	"github.com/devlikebear/tars/internal/usage"
	"github.com/rs/zerolog"
)

// TARS tools for a claude-code-cli run.
//
// The CLI runs its own tools and ignores the tool schemas a native provider
// is given, so without this a claude-code-cli run has no memory_search, no
// cron, no sessions or tasks tools — only what its skills can reach through
// Bash. For the length of one run the server opens the run's tools on the
// loopback MCP bridge (internal/toolbridge) and mounts it as one more MCP
// server, "tars", next to the session's own. Claude Code calls them as
// mcp__tars__<name>; each call runs here with the run's context.
//
// Every place that runs the agent loop opens one: a console chat turn, a
// cron prompt in its session, a Telegram turn, a pulse auto-resume and a
// subagent run (openToolBridge; a chat turn goes through openChatToolBridge).
//
// What is served is the run's injected set — already narrowed by the
// caller's role, the session's tool config and .tars overrides — minus the
// tools Claude Code has itself and the tools of the MCP servers Claude Code
// mounts directly. Serving exec or write_file a second time would hand the
// model a way around Claude Code's own permission rules and the session's
// deny list, which only cover Claude Code's tools.
//
// An MCP server Claude Code cannot mount (a websocket one: --mcp-config has
// no shape for it) is the exception among MCP tools. TARS is connected to it
// already, so its tools are served here under <server>__<tool>.
//
// A served call is asked about by Claude Code's permission system like any
// other MCP tool (the console's permission card, or the ops queue for an
// unattended run), so the native tool gate is not applied a second time.

// claudeCodeNativeToolGroups are the tool groups Claude Code covers with its
// own tools (Read/Write/Edit/Glob, Bash, WebFetch/WebSearch).
var claudeCodeNativeToolGroups = map[string]bool{"files": true, "shell": true, "web": true}

const chatToolBridgeInstructions = "TARS's own tools: memory, schedules, sessions, tasks and the like. " +
	"Where TARS's instructions name one of them (memory_search, for example), call it here as mcp__" + toolbridge.ServerName + "__<name>. " +
	"Use Claude Code's own tools for files, shell commands and the web."

// processToolBridge is the one listener every run in this process shares. It
// listens only once a run opens on it.
var processToolBridge = toolbridge.New()

// toolBridgeFor returns the bridge runs should use under cfg, or nil when
// serving TARS tools to claude-code-cli is turned off.
func toolBridgeFor(cfg config.Config) *toolbridge.Bridge {
	if !cfg.ClaudeCodeCLITarsTools {
		return nil
	}
	return processToolBridge
}

// chatToolBridge is one run's open bridge. The zero value is a run without
// one: servers is then the session's own MCP servers and close does nothing.
type chatToolBridge struct {
	servers []llm.ClaudeCodeMCPServer
	hold    *llm.TurnHold
	done    func()
	// scope holds the CLI processes the run starts and what they start;
	// close stops whatever of it is still running, so a dev server or test
	// runner a turn left behind does not outlive the turn and hold its
	// ports (procscope).
	scope *procscope.Scope
	// provider is the run's provider kind: only claude-code-cli runs its
	// Bash commands through the shell prefix that joins the scope.
	provider string
	// own are the served names of TARS's own tools on this run's bridge
	// (not the renamed tools of an MCP server TARS serves for Claude Code).
	// Only these are looked at by allowReadOnlyCalls.
	own map[string]bool
}

// turnLeftoverGrace is how long stopping a turn's leftovers waits between
// SIGTERM and SIGKILL.
const turnLeftoverGrace = 2 * time.Second

func (b chatToolBridge) close() {
	if b.done != nil {
		b.done()
	}
	b.scope.Close(context.Background(), turnLeftoverGrace)
}

// apply hands the run's MCP servers (the bridge among them, when it opened),
// its idle hold and its process scope to the agent loop.
func (b chatToolBridge) apply(opts *agent.RunOptions) {
	opts.ClaudeCodeMCPServers = b.servers
	opts.ClaudeCodeTurnHold = b.hold
	b.applyScope(&opts.ClaudeCodeEnv, &opts.OnProcessStart)
	b.allowReadOnlyCalls(opts)
}

// allowReadOnlyCalls lets a read action of one of TARS's own multi-action
// tools on this run's bridge (a memory search, a cron or task list, …)
// through without asking.
//
// The bridge marks a tool readOnlyHint only when the whole tool changes
// nothing, so Claude Code in plan mode asks about every call of "memory",
// whose save action writes. A read-only chat (plan mode) then stopped on an
// approval to search memory. The call itself says which action it is, so
// the server decides per call, in Go (tool.ReadOnlyActionCall): a read
// action is allowed, anything else goes to the run's handler as before — a
// write is never allowed here. It wraps the handler already set on opts, so
// it is applied after the run's permission handler; a run without a handler
// (the CLI's one-shot path) is left alone.
func (b chatToolBridge) allowReadOnlyCalls(opts *agent.RunOptions) {
	next := opts.ClaudeCodePermissionHandler
	if next == nil || len(b.own) == 0 {
		return
	}
	own := b.own
	opts.ClaudeCodePermissionHandler = func(ctx context.Context, req llm.ClaudeCodePermissionRequest) (llm.ClaudeCodePermissionDecision, error) {
		if name, ok := strings.CutPrefix(req.ToolName, bridgedToolPrefix); ok && own[name] && tool.ReadOnlyActionCall(name, req.Input) {
			return llm.ClaudeCodePermissionDecision{Allow: true}, nil
		}
		return next(ctx, req)
	}
}

// bridgedToolPrefix is how Claude Code names a tool served on the bridge.
const bridgedToolPrefix = "mcp__" + toolbridge.ServerName + "__"

// applyScope marks what the run's CLI starts with the scope's marker and
// puts each CLI process it starts into the scope.
func (b chatToolBridge) applyScope(env *[]string, onStart *func(int)) {
	if b.scope == nil {
		return
	}
	*env = append(*env, b.scope.Env())
	if b.provider == "claude-code-cli" {
		*env = append(*env, claudeCodeShellPrefixFor(b.scope)...)
	}
	*onStart = b.scope.Add
}

// mountedMCPToolPrefixes are the registry-name prefixes ("mcp.<server>.") of
// the servers Claude Code mounts itself.
func mountedMCPToolPrefixes(servers []llm.ClaudeCodeMCPServer) []string {
	prefixes := make([]string, 0, len(servers))
	for _, server := range servers {
		if name := strings.TrimSpace(server.Name); name != "" {
			prefixes = append(prefixes, strings.TrimSuffix(mcp.MCPToolName(name, "x"), "x"))
		}
	}
	return prefixes
}

// bridgedMCPToolName is the name an unmounted MCP server's tool is served
// under: mcp.<server>.<tool> as <server>__<tool>, in the characters a Claude
// Code tool name may have.
func bridgedMCPToolName(canonical string) string {
	var b strings.Builder
	for _, r := range strings.TrimPrefix(canonical, "mcp.") {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		case r == '.':
			b.WriteString("__")
		default:
			b.WriteRune('_')
		}
	}
	return b.String()
}

// bridgedTools picks the tools a claude-code-cli run is served: the injected
// ones Claude Code has no tool of its own for and does not already reach
// through a server in mounted. The second result maps a served name that
// differs from the tool's own name back to it.
func bridgedTools(registry *tool.Registry, injected []llm.ToolSchema, mounted []llm.ClaudeCodeMCPServer) ([]tool.Tool, map[string]string) {
	if registry == nil {
		return nil, nil
	}
	prefixes := mountedMCPToolPrefixes(mounted)
	var out []tool.Tool
	renamed := map[string]string{}
	seen := map[string]bool{}
	served := map[string]bool{}
	for _, schema := range injected {
		name := strings.TrimSpace(schema.Function.Name)
		if name == "" || seen[name] || claudeCodeNativeToolGroups[tool.ToolGroupForName(name)] {
			continue
		}
		seen[name] = true
		tl, ok := registry.Get(name)
		if !ok || tl.Execute == nil {
			continue
		}
		if canonical := tool.CanonicalToolName(name); strings.HasPrefix(canonical, "mcp.") {
			// A mounted server's tools reach Claude Code through the server
			// itself; serving them again would list each one twice.
			if hasAnyPrefix(canonical, prefixes) {
				continue
			}
			tl.Name = bridgedMCPToolName(canonical)
			if tl.Name == "" {
				continue
			}
			renamed[tl.Name] = name
		}
		if served[tl.Name] {
			continue
		}
		served[tl.Name] = true
		out = append(out, tl)
	}
	return out, renamed
}

func hasAnyPrefix(value string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(value, prefix) {
			return true
		}
	}
	return false
}

// toolBridgeRun is one agent-loop run asking for its TARS tools.
type toolBridgeRun struct {
	bridge *toolbridge.Bridge
	// provider is the kind of the provider the run uses.
	provider string
	registry *tool.Registry
	// schemas are the tools the run was given.
	schemas []llm.ToolSchema
	// servers are the MCP servers the run mounts by itself.
	servers []llm.ClaudeCodeMCPServer
	// owner names the run in logs and usage signals: a session ID or a run
	// label.
	owner   string
	tracker *usage.Tracker
	logger  zerolog.Logger
	// afterTool, when set, hears about each served call as an after-tool
	// event (without a tool call ID: the provider does not send one).
	afterTool func(context.Context, agent.Event)
}

// openToolBridge opens the bridge for a claude-code-cli run. Any reason not
// to (another provider, the bridge turned off, nothing to serve, a mounted
// MCP server already named "tars", a listener that will not start) leaves
// the run with the servers it came with.
func openToolBridge(ctx context.Context, run toolBridgeRun) chatToolBridge {
	bridge := openToolBridgeServers(ctx, run)
	bridge.scope = procscope.New("turn")
	bridge.provider = run.provider
	return bridge
}

func openToolBridgeServers(ctx context.Context, run toolBridgeRun) chatToolBridge {
	plain := chatToolBridge{servers: run.servers}
	if run.bridge == nil || run.provider != "claude-code-cli" {
		return plain
	}
	for _, server := range run.servers {
		if strings.EqualFold(strings.TrimSpace(server.Name), toolbridge.ServerName) {
			run.logger.Warn().Str("owner", run.owner).
				Msg("tool bridge: an MCP server named \"tars\" is configured; TARS tools are not served to this run")
			return plain
		}
	}
	served, renamed := bridgedTools(run.registry, run.schemas, run.servers)
	if len(served) == 0 {
		return plain
	}
	hold := &llm.TurnHold{}
	endpoint, done, err := run.bridge.Open(toolbridge.Turn{
		Context:      ctx,
		Tools:        served,
		Instructions: chatToolBridgeInstructions,
		Redact:       secrets.RedactText,
		Busy:         hold.Begin,
		AfterCall: func(callCtx context.Context, call toolbridge.Call) {
			// The tool card comes from the CLI's own tool_use report; this
			// is the part only a TARS-run tool has: the usage signal and
			// whatever the caller hangs on a finished tool.
			name := call.Name
			if original, ok := renamed[name]; ok {
				name = original
			}
			evt := agent.Event{
				Type:        agent.EventAfterTool,
				ToolName:    name,
				ToolArgs:    call.Args,
				ToolResult:  call.Result,
				ToolIsError: call.IsError,
			}
			recordToolUsageSignal(callCtx, run.tracker, run.owner, evt)
			if run.afterTool != nil {
				run.afterTool(callCtx, evt)
			}
		},
	})
	if err != nil {
		run.logger.Warn().Err(err).Str("owner", run.owner).Msg("tool bridge: not opened; the run goes on without TARS tools")
		return plain
	}
	servers := make([]llm.ClaudeCodeMCPServer, 0, len(run.servers)+1)
	servers = append(servers, run.servers...)
	servers = append(servers, llm.ClaudeCodeMCPServer{
		Name:      toolbridge.ServerName,
		Transport: "http",
		URL:       endpoint.URL,
		Headers:   endpoint.Headers(),
	})
	own := make(map[string]bool, len(served))
	for _, tl := range served {
		if _, isRenamed := renamed[tl.Name]; !isRenamed {
			own[tl.Name] = true
		}
	}
	run.logger.Debug().Str("owner", run.owner).Int("tools", len(served)).Msg("tool bridge: opened")
	return chatToolBridge{servers: servers, hold: hold, done: done, own: own}
}

// openChatToolBridge opens the bridge for a run built from a chat run state
// (a console turn, a cron prompt in its session, a pulse auto-resume).
// schemas are the tools the run was given, which a cron job may have narrowed
// from the state's injected set.
func openChatToolBridge(ctx context.Context, deps chatHandlerDeps, state chatRunState, schemas []llm.ToolSchema, afterTool func(context.Context, agent.Event)) chatToolBridge {
	return openToolBridge(ctx, toolBridgeRun{
		bridge:    deps.tooling.ToolBridge,
		provider:  state.llmResolution.Provider,
		registry:  state.registry,
		schemas:   schemas,
		servers:   state.claudeCodeMCPServers,
		owner:     state.sessionID,
		tracker:   deps.tooling.UsageTracker,
		logger:    deps.logger,
		afterTool: afterTool,
	})
}

package tarsserver

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/devlikebear/tars/internal/agent"
	"github.com/devlikebear/tars/internal/llm"
	"github.com/devlikebear/tars/internal/ops"
)

// A read-only focus chat (plan mode) on claude-code-cli searched memory on
// its server-sent first turn and stopped on an ops-queue approval: "memory"
// also saves, so the bridge cannot mark it read-only as a whole. A search or
// get call is allowed by the server; a save still goes to the queue.
func TestFocusChatPlanModeSearchesMemoryWithoutAsking(t *testing.T) {
	f := newUnattendedFixture(t, chatPermissionModePlan)
	deps := bridgeTestDeps(t)
	state := bridgeTestState("claude-code-cli", "memory", "cron")
	bridge := openChatToolBridge(context.Background(), deps, state, state.injectedSchemas, nil)
	defer bridge.close()

	// The order of executeChatLoop: the turn's options, the unattended gate
	// of a server-sent turn, then the read-only layer.
	runOptions := agent.RunOptions{ClaudeCodeMCPServers: bridge.servers}
	f.perms.focusOptions(f.session, f.dir, focusChatSource).apply(&runOptions)
	bridge.allowReadOnlyCalls(&runOptions)
	handler := runOptions.ClaudeCodePermissionHandler
	if handler == nil {
		t.Fatal("plan mode must set a permission handler")
	}
	pending := func() int {
		items, err := f.ops.ListApprovals()
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, item := range items {
			if item.Type == ops.ApprovalTypeToolPermission && item.Status == ops.ApprovalStatusPending {
				n++
			}
		}
		return n
	}

	for _, input := range []string{
		`{"action":"search","query":"weather today"}`,
		`{"action":"get","target":"memory"}`,
	} {
		d, err := handler(context.Background(), llm.ClaudeCodePermissionRequest{ToolName: "mcp__tars__memory", Input: json.RawMessage(input)})
		if err != nil || !d.Allow {
			t.Fatalf("%s: %+v %v", input, d, err)
		}
	}
	if n := pending(); n != 0 {
		t.Fatalf("a read call was queued: %d approvals", n)
	}

	// A write is not allowed by this layer: it reaches the queue and stays
	// refused when it is refused there.
	f.answerNext(t, false)
	d, err := handler(context.Background(), llm.ClaudeCodePermissionRequest{ToolName: "mcp__tars__memory", Input: json.RawMessage(`{"action":"save","content":"x"}`)})
	if err != nil || d.Allow {
		t.Fatalf("memory save: %+v %v", d, err)
	}
	items, _ := f.ops.ListApprovals()
	if len(items) != 1 || items[0].ToolPermission.ToolName != "mcp__tars__memory" {
		t.Fatalf("memory save was not queued: %+v", items)
	}

	// Other tools, and a "memory" that is not the bridge's, are untouched.
	for _, req := range []llm.ClaudeCodePermissionRequest{
		{ToolName: "mcp__tars__cron", Input: json.RawMessage(`{"action":"search"}`)},
		{ToolName: "mcp__other__memory", Input: json.RawMessage(`{"action":"search"}`)},
		{ToolName: "mcp__tars__memory", Input: json.RawMessage(`{"action":"save"}`)},
	} {
		before := len(mustApprovals(t, f))
		f.answerNext(t, false)
		if d, err := handler(context.Background(), req); err != nil || d.Allow {
			t.Fatalf("%s %s: %+v %v", req.ToolName, req.Input, d, err)
		}
		if after := len(mustApprovals(t, f)); after != before+1 {
			t.Fatalf("%s %s was not asked about", req.ToolName, req.Input)
		}
	}
}

func mustApprovals(t *testing.T, f *unattendedFixture) []ops.Approval {
	t.Helper()
	items, err := f.ops.ListApprovals()
	if err != nil {
		t.Fatal(err)
	}
	return items
}

// Without a handler (the CLI's one-shot path) or without TARS's own tools on
// the bridge there is nothing to wrap.
func TestAllowReadOnlyCallsLeavesOtherRunsAlone(t *testing.T) {
	var none agent.RunOptions
	chatToolBridge{own: map[string]bool{"memory": true}}.allowReadOnlyCalls(&none)
	if none.ClaudeCodePermissionHandler != nil {
		t.Fatal("a run without a handler got one")
	}

	calls := 0
	deny := func(context.Context, llm.ClaudeCodePermissionRequest) (llm.ClaudeCodePermissionDecision, error) {
		calls++
		return llm.ClaudeCodePermissionDecision{}, nil
	}
	opts := agent.RunOptions{ClaudeCodePermissionHandler: deny}
	chatToolBridge{}.allowReadOnlyCalls(&opts)
	if d, _ := opts.ClaudeCodePermissionHandler(context.Background(), llm.ClaudeCodePermissionRequest{ToolName: "mcp__tars__memory", Input: json.RawMessage(`{"action":"search"}`)}); d.Allow || calls != 1 {
		t.Fatalf("a run whose bridge serves no memory tool allowed it: %+v, calls %d", d, calls)
	}
}

// A served name that belongs to an MCP server TARS serves for Claude Code is
// not one of TARS's own tools.
func TestToolBridgeOwnLeavesOutRenamedMCPTools(t *testing.T) {
	deps := bridgeTestDeps(t)
	state := bridgeTestState("claude-code-cli", "memory", "mcp.ws.memory")
	bridge := openChatToolBridge(context.Background(), deps, state, state.injectedSchemas, nil)
	defer bridge.close()
	if !bridge.own["memory"] || len(bridge.own) != 1 {
		t.Fatalf("own = %v", bridge.own)
	}
}

// Every read action in the table goes through a plan-mode focus chat's
// server-sent turn without a queue entry; every other action of the same
// tools, and an action no tool has, is still asked about.
func TestFocusChatPlanModeReadActionsTable(t *testing.T) {
	reads := map[string][]string{
		"memory":    {"search", "get"},
		"cron":      {"list", "get", "runs"},
		"tasks":     {"plan_get", "list"},
		"workspace": {"list", "get"},
		"session":   {"status", "agents", "list", "history"},
	}
	writes := map[string][]string{
		"memory":    {"save"},
		"cron":      {"create", "update", "delete", "run"},
		"tasks":     {"plan_set", "contract_update", "contract_approve", "add", "update", "remove", "evidence_add", "evidence_remove", "clear", "plan_propose", "plan_approve", "plan_pause", "plan_resume", "plan_abort"},
		"workspace": {"set"},
		"session":   {"send", "spawn", "runs"},
	}
	f := newUnattendedFixture(t, chatPermissionModePlan)
	deps := bridgeTestDeps(t)
	state := bridgeTestState("claude-code-cli", "memory", "cron", "tasks", "workspace", "session")
	bridge := openChatToolBridge(context.Background(), deps, state, state.injectedSchemas, nil)
	defer bridge.close()
	runOptions := agent.RunOptions{ClaudeCodeMCPServers: bridge.servers}
	f.perms.focusOptions(f.session, f.dir, focusChatSource).apply(&runOptions)
	bridge.allowReadOnlyCalls(&runOptions)
	handler := runOptions.ClaudeCodePermissionHandler
	call := func(name, action string) llm.ClaudeCodePermissionRequest {
		return llm.ClaudeCodePermissionRequest{ToolName: "mcp__tars__" + name, Input: json.RawMessage(`{"action":"` + action + `"}`)}
	}

	for name, actions := range reads {
		for _, action := range actions {
			if d, err := handler(context.Background(), call(name, action)); err != nil || !d.Allow {
				t.Fatalf("%s %s: %+v %v", name, action, d, err)
			}
		}
	}
	if n := len(mustApprovals(t, f)); n != 0 {
		t.Fatalf("a read call was queued: %d approvals", n)
	}

	asked := func(req llm.ClaudeCodePermissionRequest) {
		t.Helper()
		before := len(mustApprovals(t, f))
		f.answerNext(t, false)
		if d, err := handler(context.Background(), req); err != nil || d.Allow {
			t.Fatalf("%s %s: %+v %v", req.ToolName, req.Input, d, err)
		}
		if after := len(mustApprovals(t, f)); after != before+1 {
			t.Fatalf("%s %s was not asked about", req.ToolName, req.Input)
		}
	}
	for name, actions := range writes {
		for _, action := range actions {
			asked(call(name, action))
		}
	}
	asked(call("cron", "export"))
}

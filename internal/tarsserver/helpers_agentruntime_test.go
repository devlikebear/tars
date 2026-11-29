package tarsserver

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/devlikebear/tars/internal/agentruntime"
	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/llm"
	"github.com/devlikebear/tars/internal/memory"
	"github.com/devlikebear/tars/internal/tool"
	"github.com/rs/zerolog"
)

func TestBuildAgentRuntimeExecutors_CommandExecutor(t *testing.T) {
	workspace := t.TempDir()
	cfg := config.Config{
		RuntimeConfig: config.RuntimeConfig{
			WorkspaceDir: workspace,
		},
		AgentRuntimeConfig: config.AgentRuntimeConfig{
			AgentRuntimeAgents: []config.AgentRuntimeAgent{
				{
					Name:    "worker",
					Command: "sh",
					Args:    []string{"-c", "pwd"},
					Enabled: true,
				},
			},
		},
	}

	executors := buildAgentRuntimeExecutors(cfg, nil, zerolog.New(io.Discard))
	if len(executors) != 1 {
		t.Fatalf("expected 1 agent runtime executor, got %d", len(executors))
	}
	if executors[0].Info().Name != "worker" {
		t.Fatalf("unexpected executor info: %+v", executors[0].Info())
	}

	out, err := executors[0].Execute(context.Background(), agentruntime.ExecuteRequest{Prompt: "ignored"})
	if err != nil {
		t.Fatalf("executor execute: %v", err)
	}
	got := strings.TrimSpace(out)
	gotResolved, gotErr := filepath.EvalSymlinks(got)
	expectedResolved, expErr := filepath.EvalSymlinks(workspace)
	if gotErr == nil && expErr == nil {
		got = gotResolved
		workspace = expectedResolved
	}
	if got != workspace {
		t.Fatalf("expected executor workdir %q, got %q", workspace, got)
	}
}

func TestBuildAgentRuntimeExecutors_ResolveRelativeWorkingDir(t *testing.T) {
	workspace := t.TempDir()
	relativeDir := "nested"
	if err := os.MkdirAll(filepath.Join(workspace, relativeDir), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	cfg := config.Config{
		RuntimeConfig: config.RuntimeConfig{
			WorkspaceDir: workspace,
		},
		AgentRuntimeConfig: config.AgentRuntimeConfig{
			AgentRuntimeAgents: []config.AgentRuntimeAgent{
				{
					Name:       "worker",
					Command:    "sh",
					Args:       []string{"-c", "pwd"},
					WorkingDir: relativeDir,
					Enabled:    true,
				},
			},
		},
	}

	executors := buildAgentRuntimeExecutors(cfg, nil, zerolog.New(io.Discard))
	if len(executors) != 1 {
		t.Fatalf("expected 1 agent runtime executor, got %d", len(executors))
	}
	out, err := executors[0].Execute(context.Background(), agentruntime.ExecuteRequest{})
	if err != nil {
		t.Fatalf("executor execute: %v", err)
	}
	got := strings.TrimSpace(out)
	expected := filepath.Join(workspace, relativeDir)
	gotResolved, gotErr := filepath.EvalSymlinks(got)
	expectedResolved, expErr := filepath.EvalSymlinks(expected)
	if gotErr == nil && expErr == nil {
		got = gotResolved
		expected = expectedResolved
	}
	if got != expected {
		t.Fatalf("expected workdir %q, got %q", expected, got)
	}
}

func TestBuildAgentRuntimeExecutors_SkipDisabledAndInvalid(t *testing.T) {
	cfg := config.Config{
		RuntimeConfig: config.RuntimeConfig{
			WorkspaceDir: t.TempDir(),
		},
		AgentRuntimeConfig: config.AgentRuntimeConfig{
			AgentRuntimeAgents: []config.AgentRuntimeAgent{
				{
					Name:    "disabled",
					Command: "sh",
					Args:    []string{"-c", "echo disabled"},
					Enabled: false,
				},
				{
					Name:    "invalid",
					Command: "",
					Enabled: true,
				},
				{
					Name:    "ok",
					Command: "sh",
					Args:    []string{"-c", "echo ok"},
					Enabled: true,
				},
			},
		},
	}
	executors := buildAgentRuntimeExecutors(cfg, nil, zerolog.New(io.Discard))
	if len(executors) != 1 {
		t.Fatalf("expected only valid enabled executor, got %d", len(executors))
	}
	if executors[0].Info().Name != "ok" {
		t.Fatalf("unexpected executor name: %s", executors[0].Info().Name)
	}
}

func TestBuildAgentRuntimeExecutors_AddsBuiltInExplorerExecutor(t *testing.T) {
	cfg := config.Config{
		RuntimeConfig: config.RuntimeConfig{
			WorkspaceDir: t.TempDir(),
		},
	}
	runPrompt := func(_ context.Context, runLabel string, prompt string, allowedTools []string, _ string, _ *agentruntime.ProviderOverride) (string, error) {
		if len(allowedTools) == 0 {
			t.Fatalf("expected built-in explorer to forward a read-only allowlist")
		}
		if !strings.Contains(runLabel, "explorer") {
			t.Fatalf("expected explorer run label, got %q", runLabel)
		}
		return "ok:" + prompt, nil
	}

	executors := buildAgentRuntimeExecutors(cfg, runPrompt, zerolog.New(io.Discard))
	found := false
	for _, executor := range executors {
		info := executor.Info()
		if info.Name != "explorer" {
			continue
		}
		found = true
		if info.PolicyMode != "allowlist" {
			t.Fatalf("expected explorer allowlist policy, got %+v", info)
		}
		if len(info.ToolsAllow) == 0 {
			t.Fatalf("expected built-in explorer tools allowlist, got %+v", info)
		}
		out, err := executor.Execute(context.Background(), agentruntime.ExecuteRequest{RunID: "run_explorer", Prompt: "inspect repo"})
		if err != nil {
			t.Fatalf("explorer execute: %v", err)
		}
		if out != "ok:inspect repo" {
			t.Fatalf("unexpected explorer output %q", out)
		}
	}
	if !found {
		t.Fatalf("expected built-in explorer executor to be registered")
	}
}

func TestBuildAgentRuntimeExecutors_LoadWorkspaceMarkdownAgent(t *testing.T) {
	workspace := t.TempDir()
	agentFile := filepath.Join(workspace, "agents", "researcher", "AGENT.md")
	if err := os.MkdirAll(filepath.Dir(agentFile), 0o755); err != nil {
		t.Fatalf("mkdir agent dir: %v", err)
	}
	raw := `---
name: researcher
description: Research-oriented worker
---
# Researcher
Find evidence first and answer with concise bullets.
`
	if err := os.WriteFile(agentFile, []byte(raw), 0o644); err != nil {
		t.Fatalf("write agent file: %v", err)
	}

	var capturedPrompt string
	var capturedLabel string
	runPrompt := func(_ context.Context, runLabel string, prompt string, _ []string, _ string, _ *agentruntime.ProviderOverride) (string, error) {
		capturedLabel = runLabel
		capturedPrompt = prompt
		return "ok", nil
	}
	cfg := config.Config{RuntimeConfig: config.RuntimeConfig{WorkspaceDir: workspace}}

	executors := buildAgentRuntimeExecutors(cfg, runPrompt, zerolog.New(io.Discard))
	var researcher agentruntime.AgentExecutor
	for _, executor := range executors {
		if executor.Info().Name == "researcher" {
			researcher = executor
			break
		}
	}
	if researcher == nil {
		t.Fatalf("expected researcher executor, got %+v", executors)
	}
	if researcher.Info().Source != "workspace" {
		t.Fatalf("expected workspace source, got %+v", researcher.Info())
	}
	if !strings.Contains(researcher.Info().Entry, "AGENT.md") {
		t.Fatalf("expected AGENT.md entry path, got %+v", researcher.Info())
	}

	out, err := researcher.Execute(context.Background(), agentruntime.ExecuteRequest{
		RunID:  "run_test",
		Prompt: "analyze TODO list",
	})
	if err != nil {
		t.Fatalf("executor execute: %v", err)
	}
	if out != "ok" {
		t.Fatalf("expected runPrompt output, got %q", out)
	}
	if !strings.Contains(capturedLabel, "spawn:run_test") {
		t.Fatalf("expected run label to include run id, got %q", capturedLabel)
	}
	if !strings.Contains(capturedLabel, "researcher") {
		t.Fatalf("expected run label to include agent name, got %q", capturedLabel)
	}
	if !strings.Contains(capturedPrompt, "Find evidence first") {
		t.Fatalf("expected prompt to include markdown agent instructions, got %q", capturedPrompt)
	}
	if !strings.Contains(capturedPrompt, "analyze TODO list") {
		t.Fatalf("expected prompt to include user request, got %q", capturedPrompt)
	}
}

func TestBuildAgentRuntimeExecutors_ConfigAgentOverridesWorkspaceMarkdown(t *testing.T) {
	workspace := t.TempDir()
	agentFile := filepath.Join(workspace, "agents", "researcher", "AGENT.md")
	if err := os.MkdirAll(filepath.Dir(agentFile), 0o755); err != nil {
		t.Fatalf("mkdir agent dir: %v", err)
	}
	if err := os.WriteFile(agentFile, []byte("name: researcher\n"), 0o644); err != nil {
		t.Fatalf("write agent file: %v", err)
	}

	runPromptCalls := 0
	runPrompt := func(_ context.Context, _ string, _ string, _ []string, _ string, _ *agentruntime.ProviderOverride) (string, error) {
		runPromptCalls++
		return "prompt", nil
	}
	cfg := config.Config{
		RuntimeConfig: config.RuntimeConfig{
			WorkspaceDir: workspace,
		},
		AgentRuntimeConfig: config.AgentRuntimeConfig{
			AgentRuntimeAgents: []config.AgentRuntimeAgent{
				{
					Name:    "researcher",
					Command: "sh",
					Args:    []string{"-c", "echo config"},
					Enabled: true,
				},
			},
		},
	}

	executors := buildAgentRuntimeExecutors(cfg, runPrompt, zerolog.New(io.Discard))
	var researcher agentruntime.AgentExecutor
	for _, executor := range executors {
		if executor.Info().Name == "researcher" {
			researcher = executor
			break
		}
	}
	if researcher == nil {
		t.Fatalf("expected configured researcher executor, got %+v", executors)
	}
	out, err := researcher.Execute(context.Background(), agentruntime.ExecuteRequest{Prompt: "hello"})
	if err != nil {
		t.Fatalf("executor execute: %v", err)
	}
	if strings.TrimSpace(out) != "config" {
		t.Fatalf("expected command executor output, got %q", out)
	}
	if runPromptCalls != 0 {
		t.Fatalf("expected markdown prompt executor not to run when config executor exists")
	}
}

func TestNewAgentPromptRunnerWithTools_InjectsAllowlistOnly(t *testing.T) {
	client := &captureToolsLLMClient{
		responses: []llm.ChatResponse{
			{
				Message: llm.ChatMessage{
					Role:    "assistant",
					Content: "done",
				},
			},
		},
	}
	runner := newAgentPromptRunnerWithTools(config.Config{}, t.TempDir(), client, nil, 4, zerolog.New(io.Discard))
	if runner == nil {
		t.Fatal("expected prompt runner")
	}

	resp, err := runner(context.Background(), "spawn:test", "hello", []string{"shell_exec", "read_file", "unknown_tool", "read_file"}, "", nil)
	if err != nil {
		t.Fatalf("run prompt: %v", err)
	}
	if strings.TrimSpace(resp) != "done" {
		t.Fatalf("unexpected response: %q", resp)
	}
	if len(client.seenTools) == 0 {
		t.Fatal("expected tool schemas to be captured")
	}
	got := strings.Join(client.seenTools[0], ",")
	if got != "exec,read_file" {
		t.Fatalf("unexpected injected tool schemas: %s", got)
	}
}

func TestNewAgentPromptRunnerWithTools_HardBlocksDisallowedToolCall(t *testing.T) {
	client := &captureToolsLLMClient{
		responses: []llm.ChatResponse{
			{
				Message: llm.ChatMessage{
					Role: "assistant",
					ToolCalls: []llm.ToolCall{
						{ID: "tool_1", Name: "exec", Arguments: `{"command":"pwd"}`},
					},
				},
			},
		},
	}
	runner := newAgentPromptRunnerWithTools(config.Config{}, t.TempDir(), client, nil, 4, zerolog.New(io.Discard))
	if runner == nil {
		t.Fatal("expected prompt runner")
	}

	_, err := runner(context.Background(), "spawn:test", "hello", []string{"read_file"}, "", nil)
	if err == nil {
		t.Fatal("expected hard block error for disallowed tool call")
	}
	if !strings.Contains(err.Error(), "tool not injected for this request: exec") {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(client.seenTools) == 0 || strings.Join(client.seenTools[0], ",") != "read_file" {
		t.Fatalf("expected only read_file injected, got %+v", client.seenTools)
	}
}

func TestNewAgentPromptRunnerWithTools_ForwardsFileToolCallsToRuntimeRecorder(t *testing.T) {
	workspace := t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, "README.md"), []byte("hello"), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	client := &captureToolsLLMClient{
		responses: []llm.ChatResponse{
			{
				Message: llm.ChatMessage{
					Role: "assistant",
					ToolCalls: []llm.ToolCall{
						{ID: "call_read_1", Name: "read_file", Arguments: `{"path":"README.md"}`},
					},
				},
			},
			{
				Message: llm.ChatMessage{
					Role:    "assistant",
					Content: "done",
				},
			},
		},
	}
	runner := newAgentPromptRunnerWithTools(config.Config{}, workspace, client, nil, 4, zerolog.New(io.Discard))
	if runner == nil {
		t.Fatal("expected prompt runner")
	}

	var captured []agentruntime.RuntimeToolCall
	ctx := agentruntime.WithRuntimeToolCallRecorder(context.Background(), func(call agentruntime.RuntimeToolCall) {
		captured = append(captured, call)
	})
	resp, err := runner(ctx, "spawn:run_1", "inspect", []string{"read_file"}, "", nil)
	if err != nil {
		t.Fatalf("run prompt: %v", err)
	}
	if strings.TrimSpace(resp) != "done" {
		t.Fatalf("unexpected response: %q", resp)
	}
	if len(captured) != 1 {
		t.Fatalf("expected one captured file tool call, got %+v", captured)
	}
	if captured[0].ToolName != "read_file" || captured[0].ToolCallID != "call_read_1" || captured[0].ToolArgs != `{"path":"README.md"}` {
		t.Fatalf("unexpected captured call: %+v", captured[0])
	}
}

func TestNewAgentPromptRunnerWithTools_RecordsDurableToolBoundariesAndContinuation(t *testing.T) {
	workspace := t.TempDir()
	client := &captureToolsLLMClient{responses: []llm.ChatResponse{
		{
			SessionID: "provider-session-1",
			Message: llm.ChatMessage{Role: "assistant", ToolCalls: []llm.ToolCall{{
				ID: "tool-1", Name: "send_message", Arguments: `{"channel":"ops","text":"hello"}`,
			}}},
		},
		{Message: llm.ChatMessage{Role: "assistant", Content: "done"}},
	}}
	executions := 0
	extra := tool.Tool{
		Name: "send_message", Description: "send",
		Parameters: json.RawMessage(`{"type":"object"}`),
		Recovery:   tool.ToolRecoveryPolicy{EffectClass: tool.ToolEffectUnsafe},
		Execute: func(context.Context, json.RawMessage) (tool.Result, error) {
			executions++
			return tool.JSONTextResult(map[string]string{"message_id": "msg-1"}, false), nil
		},
	}
	runner := newAgentPromptRunnerWithTools(config.Config{}, workspace, client, nil, 4, zerolog.New(io.Discard), extra)
	var calls []agentruntime.RuntimeToolCall
	ctx := agentruntime.WithRuntimeExecutionRecorder(context.Background(), func(call agentruntime.RuntimeToolCall) error {
		calls = append(calls, call)
		return nil
	})
	if _, err := runner(ctx, "spawn:run-1", "send", []string{"send_message"}, "", nil); err != nil {
		t.Fatalf("run prompt: %v", err)
	}
	if executions != 1 {
		t.Fatalf("tool executions: %d", executions)
	}
	var sawBefore, sawAfter, sawContinuation bool
	for _, call := range calls {
		switch call.Phase {
		case agentruntime.RuntimeToolPhaseBefore:
			sawBefore = call.ToolName == "send_message" && call.ToolEffectClass == "unsafe"
		case agentruntime.RuntimeToolPhaseAfter:
			sawAfter = call.ToolName == "send_message" && strings.Contains(call.ToolResult, "msg-1")
		case agentruntime.RuntimeToolPhaseAfterLLM:
			sawContinuation = sawContinuation || call.ContinuationID == "provider-session-1"
		}
	}
	if !sawBefore || !sawAfter || !sawContinuation {
		t.Fatalf("runtime execution calls: %+v", calls)
	}
}

func TestNewAgentPromptRunnerWithTools_ReplaysRecordedResultWithoutExecutingTool(t *testing.T) {
	client := &captureToolsLLMClient{responses: []llm.ChatResponse{
		{Message: llm.ChatMessage{Role: "assistant", ToolCalls: []llm.ToolCall{{
			ID: "tool-new", Name: "send_message", Arguments: `{"channel":"ops","text":"hello"}`,
		}}}},
		{Message: llm.ChatMessage{Role: "assistant", Content: "done"}},
	}}
	executions := 0
	extra := tool.Tool{
		Name: "send_message", Description: "send", Parameters: json.RawMessage(`{"type":"object"}`),
		Recovery: tool.ToolRecoveryPolicy{EffectClass: tool.ToolEffectUnsafe},
		Execute: func(context.Context, json.RawMessage) (tool.Result, error) {
			executions++
			return tool.JSONTextResult(map[string]string{"message_id": "duplicate"}, false), nil
		},
	}
	runner := newAgentPromptRunnerWithTools(config.Config{}, t.TempDir(), client, nil, 4, zerolog.New(io.Discard), extra)
	args := `{"channel":"ops","text":"hello"}`
	ctx := agentruntime.WithRecoveryExecution(context.Background(), &agentruntime.RecoveryExecutionPlan{
		Mode: agentruntime.RecoveryModeReplayFromCheckpoint,
		ToolResults: []agentruntime.RecoveryToolResult{{
			Signature: agentruntime.ToolCallSignature("send_message", args),
			Result:    `{"message_id":"msg-original"}`, ReceiptID: "efx-original",
		}},
	})
	if _, err := runner(ctx, "spawn:run-replay", "continue", []string{"send_message"}, "", nil); err != nil {
		t.Fatalf("run replay prompt: %v", err)
	}
	if executions != 0 {
		t.Fatalf("replay executed tool %d time(s)", executions)
	}
	if len(client.seenInputs) < 2 {
		t.Fatalf("llm inputs: %+v", client.seenInputs)
	}
	messages := client.seenInputs[1]
	if got := messages[len(messages)-1].Content; got != `{"message_id":"msg-original"}` {
		t.Fatalf("replayed tool result: %q", got)
	}
}

func TestNewAgentPromptRunnerWithTools_ConsumesRepeatedReplayResultsInOrder(t *testing.T) {
	args := `{"channel":"ops","text":"hello"}`
	client := &captureToolsLLMClient{responses: []llm.ChatResponse{
		{Message: llm.ChatMessage{Role: "assistant", ToolCalls: []llm.ToolCall{
			{ID: "tool-new-1", Name: "send_message", Arguments: args},
			{ID: "tool-new-2", Name: "send_message", Arguments: args},
		}}},
		{Message: llm.ChatMessage{Role: "assistant", Content: "done"}},
	}}
	executions := 0
	extra := tool.Tool{
		Name: "send_message", Description: "send", Parameters: json.RawMessage(`{"type":"object"}`),
		Recovery: tool.ToolRecoveryPolicy{EffectClass: tool.ToolEffectUnsafe},
		Execute: func(context.Context, json.RawMessage) (tool.Result, error) {
			executions++
			return tool.JSONTextResult(map[string]string{"message_id": "duplicate"}, false), nil
		},
	}
	runner := newAgentPromptRunnerWithTools(config.Config{}, t.TempDir(), client, nil, 4, zerolog.New(io.Discard), extra)
	signature := agentruntime.ToolCallSignature("send_message", args)
	ctx := agentruntime.WithRecoveryExecution(context.Background(), &agentruntime.RecoveryExecutionPlan{
		Mode: agentruntime.RecoveryModeReplayFromCheckpoint,
		ToolResults: []agentruntime.RecoveryToolResult{
			{Signature: signature, Result: `{"message_id":"msg-original-1"}`, ReceiptID: "efx-1"},
			{Signature: signature, Result: `{"message_id":"msg-original-2"}`, ReceiptID: "efx-2"},
		},
	})
	if _, err := runner(ctx, "spawn:run-replay", "continue", []string{"send_message"}, "", nil); err != nil {
		t.Fatalf("run replay prompt: %v", err)
	}
	if executions != 0 {
		t.Fatalf("replay executed tool %d time(s)", executions)
	}
	if len(client.seenInputs) < 2 {
		t.Fatalf("llm inputs: %+v", client.seenInputs)
	}
	var got []string
	for _, message := range client.seenInputs[1] {
		if message.Role == "tool" {
			got = append(got, message.Content)
		}
	}
	want := []string{`{"message_id":"msg-original-1"}`, `{"message_id":"msg-original-2"}`}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("replayed tool results = %v, want %v", got, want)
	}
}

func TestNewAgentPromptRunnerWithTools_ResumesProviderContinuation(t *testing.T) {
	client := &captureToolsLLMClient{responses: []llm.ChatResponse{{
		Message: llm.ChatMessage{Role: "assistant", Content: "resumed"},
	}}}
	runner := newAgentPromptRunnerWithTools(config.Config{}, t.TempDir(), client, nil, 4, zerolog.New(io.Discard))
	ctx := agentruntime.WithRecoveryExecution(context.Background(), &agentruntime.RecoveryExecutionPlan{
		Mode: agentruntime.RecoveryModeResumeFromCheckpoint, ContinuationID: "provider-session-9",
	})
	if _, err := runner(ctx, "spawn:run-resume", "continue", nil, "", nil); err != nil {
		t.Fatalf("resume prompt: %v", err)
	}
	if len(client.seenResumeIDs) == 0 || client.seenResumeIDs[0] != "provider-session-9" {
		t.Fatalf("resume ids: %+v", client.seenResumeIDs)
	}
}

// A restart on another provider kind, and one from a continuation saved
// before its kind was recorded, start fresh from the prompt.
func TestNewAgentPromptRunner_ResumesOnlyItsOwnKindsContinuation(t *testing.T) {
	cfg := config.Config{LLMConfig: config.LLMConfig{
		LLMProviders:   map[string]config.LLMProviderSettings{"p": {Kind: "antigravity-cli"}},
		LLMTiers:       map[string]config.LLMTierBinding{"standard": {Provider: "p", Model: "m"}},
		LLMDefaultTier: "standard",
	}}
	for _, tc := range []struct{ name, made, want string }{
		{"same kind", "antigravity-cli", "conversation-9"},
		{"another kind", "claude-code-cli", ""},
		{"kind not recorded", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &captureToolsLLMClient{responses: []llm.ChatResponse{{
				Message: llm.ChatMessage{Role: "assistant", Content: "done"}, SessionID: "conversation-10",
			}}}
			router := &fakeKindRouter{client: client, kind: "antigravity-cli"}
			runner := newAgentPromptRunnerWithToolsAndMemory(cfg, t.TempDir(), nil, router, nil, 4, zerolog.Nop(), memory.SemanticConfig{})
			ctx := agentruntime.WithRecoveryExecution(context.Background(), &agentruntime.RecoveryExecutionPlan{
				Mode: agentruntime.RecoveryModeResumeFromCheckpoint, ContinuationID: "conversation-9", ContinuationProvider: tc.made,
			})
			var recorded string
			ctx = agentruntime.WithRuntimeExecutionRecorder(ctx, func(call agentruntime.RuntimeToolCall) error {
				if call.Phase == agentruntime.RuntimeToolPhaseAfterLLM {
					recorded = call.ContinuationID + " " + call.ContinuationProvider
				}
				return nil
			})
			if _, err := runner(ctx, "spawn:run-resume", "continue", nil, "standard", nil); err != nil {
				t.Fatal(err)
			}
			if got := client.seenResumeIDs[0]; got != tc.want {
				t.Fatalf("resumed %q, want %q", got, tc.want)
			}
			if recorded != "conversation-10 antigravity-cli" {
				t.Fatalf("recorded continuation = %q", recorded)
			}
		})
	}
}

type captureToolsLLMClient struct {
	responses     []llm.ChatResponse
	seenTools     [][]string
	seenInputs    [][]llm.ChatMessage
	seenResumeIDs []string
	callCount     int
}

func (c *captureToolsLLMClient) Ask(context.Context, string) (string, error) {
	if len(c.responses) == 0 {
		return "", nil
	}
	return c.responses[0].Message.Content, nil
}

func (c *captureToolsLLMClient) Chat(_ context.Context, messages []llm.ChatMessage, opts llm.ChatOptions) (llm.ChatResponse, error) {
	names := make([]string, 0, len(opts.Tools))
	for _, schema := range opts.Tools {
		names = append(names, strings.TrimSpace(schema.Function.Name))
	}
	c.seenTools = append(c.seenTools, names)
	c.seenInputs = append(c.seenInputs, append([]llm.ChatMessage(nil), messages...))
	c.seenResumeIDs = append(c.seenResumeIDs, opts.ResumeSessionID)

	if len(c.responses) == 0 {
		return llm.ChatResponse{Message: llm.ChatMessage{Role: "assistant", Content: ""}}, nil
	}
	idx := c.callCount
	if idx >= len(c.responses) {
		idx = len(c.responses) - 1
	}
	c.callCount++
	return c.responses[idx], nil
}

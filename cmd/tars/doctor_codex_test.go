package main

import (
	"context"
	"strings"
	"testing"

	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/llm"
)

func TestDoctorCodexLine(t *testing.T) {
	yes, no := true, false
	cases := []struct {
		name       string
		state      llm.CodexCLIState
		configured bool
		status     string
		detail     string
		hint       bool
	}{
		{"missing, not needed", llm.CodexCLIState{}, false, "ok", "not installed", false},
		{"missing, configured", llm.CodexCLIState{}, true, "fail", "not installed", true},
		{"signed in", llm.CodexCLIState{Installed: true, Path: "codex", Version: "0.147.0", SignedIn: &yes}, false, "ok", "codex 0.147.0: signed in", false},
		{"signed out", llm.CodexCLIState{Installed: true, Path: "codex", SignedIn: &no}, false, "warn", "not signed in", true},
		{"signed out, configured", llm.CodexCLIState{Installed: true, Path: "codex", SignedIn: &no}, true, "fail", "not signed in", true},
		{"unknown", llm.CodexCLIState{Installed: true, Path: "codex"}, false, "warn", "could not be read", true},
		{"old", llm.CodexCLIState{Installed: true, Path: "codex", Version: "0.140.0", SignedIn: &yes}, false, "warn", "older than", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, detail, hint := doctorCodexLine(tc.state, tc.configured)
			if status != tc.status || !strings.Contains(detail, tc.detail) || (hint != "") != tc.hint {
				t.Fatalf("got %s %q %q", status, detail, hint)
			}
		})
	}
}

func TestCheckDoctorCodexUsesTheProbe(t *testing.T) {
	prev := doctorCodexProbe
	t.Cleanup(func() { doctorCodexProbe = prev })
	doctorCodexProbe = func(context.Context) llm.CodexCLIState { return llm.CodexCLIState{} }
	var report doctorReport
	checkDoctorCodex(&report, config.Config{LLMConfig: config.LLMConfig{
		LLMProviders: map[string]config.LLMProviderSettings{"codex": {Kind: "codex-cli"}},
	}})
	if len(report.checks) != 1 || report.checks[0].name != "codex" || report.checks[0].status != "fail" || len(report.hints) != 1 {
		t.Fatalf("report = %+v", report)
	}
}

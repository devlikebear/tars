package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/testutil"
)

func TestCheckDoctorLLMPayloadLogging(t *testing.T) {
	var off doctorReport
	checkDoctorLLMPayloadLogging(&off, config.Config{})
	if len(off.checks) != 0 {
		t.Fatalf("nothing expected when the opt-in is off, got %+v", off.checks)
	}

	var on doctorReport
	var cfg config.Config
	cfg.LLMLogPayloads = true
	checkDoctorLLMPayloadLogging(&on, cfg)
	if len(on.checks) != 1 {
		t.Fatalf("one line expected when the opt-in is on, got %+v", on.checks)
	}
	got := on.checks[0]
	if got.status != "warn" || got.name != "llm payload logging" || !strings.Contains(got.detail, "conversations") {
		t.Fatalf("unexpected check %+v", got)
	}
}

func TestRootCommand_DoctorReportsPayloadLoggingOnlyWhenOn(t *testing.T) {
	testutil.SetHome(t, t.TempDir())
	clearDoctorEnv(t)

	workspaceDir := filepath.Join(t.TempDir(), "doctor-workspace")
	configPath := filepath.Join(t.TempDir(), "tars.config.yaml")
	run := func(yaml string) string {
		t.Helper()
		if err := os.WriteFile(configPath, []byte(yaml), 0o600); err != nil {
			t.Fatal(err)
		}
		var stdout strings.Builder
		cmd := newRootCommand(strings.NewReader(""), &stdout, io.Discard)
		cmd.SetArgs([]string{"doctor", "--workspace-dir", workspaceDir, "--config", configPath})
		_ = cmd.Execute() // the bare config fails other checks; only this line matters
		return stdout.String()
	}

	if out := run("llm:\n  log_payloads: true\n"); !strings.Contains(out, "llm payload logging") {
		t.Fatalf("expected the payload logging line, got:\n%s", out)
	}
	if out := run("llm:\n  log_payloads: false\n"); strings.Contains(out, "llm payload logging") {
		t.Fatalf("no payload logging line expected when off, got:\n%s", out)
	}
}

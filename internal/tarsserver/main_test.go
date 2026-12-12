package tarsserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/agentruntime"
	"github.com/devlikebear/tars/internal/agentruntime/agentruntimetest"
	"github.com/devlikebear/tars/internal/buildinfo"
	"github.com/devlikebear/tars/internal/cli"
	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/cron"
	"github.com/devlikebear/tars/internal/extensions"
	"github.com/devlikebear/tars/internal/llm"
	"github.com/devlikebear/tars/internal/mcp"
	"github.com/devlikebear/tars/internal/memory"
	"github.com/devlikebear/tars/internal/plugin"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/devlikebear/tars/internal/session"
	"github.com/devlikebear/tars/internal/skill"
	"github.com/devlikebear/tars/internal/testutil"
	"github.com/devlikebear/tars/internal/tool"
	"github.com/rs/zerolog"
)

func run(args []string, stdout, stderr io.Writer) int {
	err := Serve(context.Background(), ServeOptions{
		ConfigPath:   flagValueForTest(args, "--config"),
		WorkspaceDir: flagValueForTest(args, "--workspace-dir"),
		LogFile:      flagValueForTest(args, "--log-file"),
		Verbose:      hasFlagForTest(args, "--verbose"),
		ConfigCheck:  hasFlagForTest(args, "--config-check"),
		APIAddr:      flagValueForTest(args, "--api-addr"),
	}, stdout, stderr)
	if err != nil {
		return 1
	}
	return 0
}

func hasFlagForTest(args []string, name string) bool {
	for _, a := range args {
		if a == name {
			return true
		}
	}
	return false
}

func isolateRunEnv(t *testing.T) {
	t.Helper()
	testutil.SetHome(t, t.TempDir())
	for _, key := range []string{
		"TARS_CONFIG",
		"TARS_CONFIG_PATH",
		"LLM_PROVIDER",
		"TARS_LLM_PROVIDER",
		"LLM_AUTH_MODE",
		"TARS_LLM_AUTH_MODE",
		"LLM_OAUTH_PROVIDER",
		"TARS_LLM_OAUTH_PROVIDER",
		"LLM_BASE_URL",
		"TARS_LLM_BASE_URL",
		"LLM_API_KEY",
		"TARS_LLM_API_KEY",
		"LLM_MODEL",
		"TARS_LLM_MODEL",
		"LLM_REASONING_EFFORT",
		"TARS_LLM_REASONING_EFFORT",
		"LLM_THINKING_BUDGET",
		"TARS_LLM_THINKING_BUDGET",
		"LLM_SERVICE_TIER",
		"TARS_LLM_SERVICE_TIER",
		"OPENAI_API_KEY",
		"OPENAI_CODEX_OAUTH_TOKEN",
		"TARS_OPENAI_CODEX_OAUTH_TOKEN",
		"GEMINI_API_KEY",
		"ANTHROPIC_API_KEY",
	} {
		t.Setenv(key, "")
	}
}

func testCanonicalPath(t *testing.T, value string) string {
	t.Helper()
	abs, err := filepath.Abs(filepath.Clean(value))
	if err != nil {
		t.Fatalf("abs path %q: %v", value, err)
	}
	current := abs
	var suffix []string
	for {
		resolved, err := filepath.EvalSymlinks(current)
		if err == nil {
			out := filepath.Clean(resolved)
			for i := len(suffix) - 1; i >= 0; i-- {
				out = filepath.Join(out, suffix[i])
			}
			return filepath.Clean(out)
		}
		if !os.IsNotExist(err) {
			return abs
		}
		parent := filepath.Dir(current)
		if parent == current {
			return abs
		}
		suffix = append(suffix, filepath.Base(current))
		current = parent
	}
}

func flagValueForTest(args []string, name string) string {
	value := ""
	prefix := name + "="
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if strings.HasPrefix(arg, prefix) {
			value = strings.TrimPrefix(arg, prefix)
			continue
		}
		if arg == name && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
			value = args[i+1]
			i++
		}
	}
	return value
}

func writeConfigCheckConfig(t *testing.T, path string, extra string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir config dir: %v", err)
	}
	content := strings.TrimSpace(`
llm:
  providers:
    test:
      kind: openai
      auth_mode: api-key
      api_key: test-api-key
      base_url: https://example.test/v1
  tiers:
    heavy:
      provider: test
      model: test-model
    standard:
      provider: test
      model: test-model
    light:
      provider: test
      model: test-model
  default_tier: standard
`) + "\n"
	if strings.TrimSpace(extra) != "" {
		content += "\n" + strings.TrimSpace(extra) + "\n"
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
}

func TestRun_DefaultConfig(t *testing.T) {
	isolateRunEnv(t)
	configPath := filepath.Join(t.TempDir(), "config.yaml")
	writeConfigCheckConfig(t, configPath, "")
	workspaceDir := filepath.Join(t.TempDir(), "workspace")
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}

	code := run([]string{"--config", configPath, "--workspace-dir", workspaceDir, "--config-check"}, stdout, stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d, stderr=%q", code, stderr.String())
	}

	if !strings.Contains(stdout.String(), "tars config check passed") {
		t.Fatalf("unexpected stdout: %q", stdout.String())
	}

	if !strings.Contains(stderr.String(), "tars config check passed") {
		t.Fatalf("expected startup log in stderr, got %q", stderr.String())
	}
}

func TestServe_ConfigCheckRunsRuntimeDirectly(t *testing.T) {
	isolateRunEnv(t)
	configPath := filepath.Join(t.TempDir(), "config.yaml")
	writeConfigCheckConfig(t, configPath, "")
	workspaceDir := filepath.Join(t.TempDir(), "workspace")
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}

	err := Serve(context.Background(), ServeOptions{
		ConfigPath:   configPath,
		WorkspaceDir: workspaceDir,
		ConfigCheck:  true,
	}, stdout, stderr)
	if err != nil {
		t.Fatalf("serve config check: %v, stderr=%q", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "tars config check passed") {
		t.Fatalf("unexpected stdout: %q", stdout.String())
	}
}

func TestNormalizeServeError(t *testing.T) {
	if err := normalizeServeError(nil); err != nil {
		t.Fatalf("nil error should stay nil, got %v", err)
	}
	inner := errors.New("inner")
	if got := normalizeServeError(&cli.ExitError{Code: 1, Err: inner}); !errors.Is(got, inner) {
		t.Fatalf("expected inner error, got %v", got)
	}
	if got := normalizeServeError(&cli.ExitError{Code: 7}); got == nil || !strings.Contains(got.Error(), "serve exited with code 7") {
		t.Fatalf("expected exit code error, got %v", got)
	}
	plain := errors.New("plain")
	if got := normalizeServeError(plain); !errors.Is(got, plain) {
		t.Fatalf("expected plain error, got %v", got)
	}
}

func TestRunServerRuntimeDefaultsVerboseAndConfigCheck(t *testing.T) {
	isolateRunEnv(t)
	configPath := filepath.Join(t.TempDir(), "config.yaml")
	writeConfigCheckConfig(t, configPath, "")
	workspaceDir := filepath.Join(t.TempDir(), "workspace")
	opts := &options{
		ConfigPath:   configPath,
		WorkspaceDir: workspaceDir,
		ConfigCheck:  true,
		Verbose:      true,
	}
	applyOptionDefaults(opts)
	cfg, err := loadConfigForServe(opts)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	stdout := &bytes.Buffer{}
	var nilCtx context.Context
	err = runServerRuntime(nilCtx, opts, cfg, stdout, io.Discard, nil, zerolog.New(io.Discard))
	if err != nil {
		t.Fatalf("run server runtime: %v", err)
	}
	if !strings.Contains(stdout.String(), "tars config check passed") {
		t.Fatalf("unexpected stdout: %q", stdout.String())
	}
}

func TestRunServerRuntimeRequiresOptions(t *testing.T) {
	err := runServerRuntime(
		context.Background(),
		nil,
		config.Config{APIConfig: config.APIConfig{APIAuthMode: "off"}},
		io.Discard,
		io.Discard,
		time.Now,
		zerolog.New(io.Discard),
	)
	var exitErr *cli.ExitError
	if !errors.As(err, &exitErr) || exitErr.Err == nil {
		t.Fatalf("expected cli exit error, got %T %[1]v", err)
	}
}

func TestRun_LogFileWritesJSONLines(t *testing.T) {
	isolateRunEnv(t)
	configPath := filepath.Join(t.TempDir(), "config.yaml")
	writeConfigCheckConfig(t, configPath, "")
	workspaceDir := filepath.Join(t.TempDir(), "workspace")
	logPath := filepath.Join(t.TempDir(), "tars.log")
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}

	code := run([]string{"--config", configPath, "--workspace-dir", workspaceDir, "--log-file", logPath, "--config-check"}, stdout, stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d, stderr=%q", code, stderr.String())
	}

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read log file: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, `"level":"info"`) {
		t.Fatalf("expected json info log in file, got %q", content)
	}
	if !strings.Contains(content, `"message":"tars config check passed"`) {
		t.Fatalf("expected startup message in file, got %q", content)
	}

	if !strings.Contains(stderr.String(), "tars config check passed") {
		t.Fatalf("expected startup log in stderr, got %q", stderr.String())
	}
}

func TestRuntimeDepsDoesNotExposeLegacyLLMClient(t *testing.T) {
	if _, ok := reflect.TypeOf(runtimeDeps{}).FieldByName("llmClient"); ok {
		t.Fatal("runtimeDeps should not expose legacy llmClient; resolve clients through llmRouter roles")
	}
}

func TestRun_LogFileOpenFailureFallsBackToConsole(t *testing.T) {
	isolateRunEnv(t)
	configPath := filepath.Join(t.TempDir(), "config.yaml")
	writeConfigCheckConfig(t, configPath, "")
	// With lumberjack, write errors are deferred until first log write.
	// When the path is a directory, lumberjack silently fails and console
	// output still works.
	workspaceDir := filepath.Join(t.TempDir(), "workspace")
	badLogPath := t.TempDir() // directory, not a file
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}

	code := run([]string{"--config", configPath, "--workspace-dir", workspaceDir, "--log-file", badLogPath, "--config-check"}, stdout, stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d, stderr=%q", code, stderr.String())
	}

	// Console output should still work even if log file fails.
	if !strings.Contains(stderr.String(), "tars config check passed") {
		t.Fatalf("expected startup log in stderr, got %q", stderr.String())
	}
}

func TestSetupRuntimeLogger_CreatesParentDirForLogFile(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "nested", "logs", "tars.log")

	logger, cleanup := setupRuntimeLogger(loggerConfig{FilePath: logPath}, io.Discard)
	defer cleanup()
	logger.Info().Msg("logger ready")

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read log file: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, `"message":"logger ready"`) {
		t.Fatalf("expected log message in file, got %q", content)
	}
}

func TestRun_FlagOverridesEnvAndYAML(t *testing.T) {
	// Verify the flag → env → yaml precedence chain through --workspace-dir.
	// The mode flag previously covered this path but was removed once
	// runtime.mode became cosmetic-only; --workspace-dir is the next
	// best probe since it touches the same option-resolution code.
	isolateRunEnv(t)
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.yaml")
	writeConfigCheckConfig(t, configPath, "workspace_dir: ./tenant-workspace")

	t.Setenv("TARS_WORKSPACE_DIR", "./env-workspace")
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	workspaceDir := filepath.Join(t.TempDir(), "workspace")

	code := run([]string{"--config", configPath, "--workspace-dir", workspaceDir, "--config-check"}, stdout, stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d, stderr=%q", code, stderr.String())
	}

	// The flag should win: stderr's startup log carries the resolved
	// workspace_dir, which must match the flag, not the env or yaml.
	// The console-writer formats key=value, so substring match suffices.
	if !strings.Contains(stderr.String(), workspaceDir) {
		t.Fatalf("expected --workspace-dir flag to win, stderr=%q", stderr.String())
	}
	if strings.Contains(stderr.String(), "tenant-workspace") || strings.Contains(stderr.String(), "env-workspace") {
		t.Fatalf("yaml or env workspace leaked past flag, stderr=%q", stderr.String())
	}
}

func TestRun_MissingConfigEntersSetupOnlyMode(t *testing.T) {
	// Pre-Phase-2 this test asserted a panic: load_config was the
	// fail-loud boundary. After #644 fixed the first-install gap,
	// missing config files are tolerated — the wizard takes over.
	// --config-check stays exit 1 in setup-only so external scripts
	// gated on its exit code keep their semantics.
	isolateRunEnv(t)
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}

	missing := filepath.Join(t.TempDir(), "definitely-not-there.yaml")
	code := run([]string{
		"--config", missing,
		"--config-check",
		"--workspace-dir", filepath.Join(t.TempDir(), "workspace"),
	}, stdout, stderr)

	if code != 1 {
		t.Fatalf("expected exit code 1 from --config-check in setup-only mode, got %d (stdout=%q stderr=%q)", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(strings.ToLower(stdout.String()), "setup") {
		t.Fatalf("expected stdout to mention setup, got %q", stdout.String())
	}
}

func TestRun_UsesDefaultConfigPathWhenFlagIsEmpty(t *testing.T) {
	// Verifies that ResolveConfigPath() picks up ./config/default.yaml
	// when --config and TARS_CONFIG are both empty. The probe is
	// log.level=warn → expect the "tars config check passed" Info line to
	// be filtered out of stderr.
	isolateRunEnv(t)
	root := t.TempDir()
	configPath := filepath.Join(root, "config", "default.yaml")
	writeConfigCheckConfig(t, configPath, "log:\n  level: warn")

	workspaceDir := filepath.Join(root, "workspace")
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}

	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatalf("chdir root: %v", err)
	}
	defer func() { _ = os.Chdir(wd) }()

	code := run([]string{"--workspace-dir", workspaceDir, "--config-check"}, stdout, stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d, stderr=%q", code, stderr.String())
	}
	if strings.Contains(stderr.String(), "tars config check passed") {
		t.Fatalf("expected log.level=warn from default config to suppress info-level startup log, got %q", stderr.String())
	}
}

func TestRun_UsesEnvConfigPathWhenFlagIsEmpty(t *testing.T) {
	// Same probe as TestRun_UsesDefaultConfigPathWhenFlagIsEmpty but
	// resolved via TARS_CONFIG env var.
	isolateRunEnv(t)
	root := t.TempDir()
	configPath := filepath.Join(root, "custom.yaml")
	writeConfigCheckConfig(t, configPath, "log:\n  level: warn")
	t.Setenv("TARS_CONFIG", configPath)

	workspaceDir := filepath.Join(root, "workspace")
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}

	code := run([]string{"--workspace-dir", workspaceDir, "--config-check"}, stdout, stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d, stderr=%q", code, stderr.String())
	}
	if strings.Contains(stderr.String(), "tars config check passed") {
		t.Fatalf("expected log.level=warn from TARS_CONFIG to suppress info-level startup log, got %q", stderr.String())
	}
}

func TestRun_CreatesWorkspaceAndDailyLog(t *testing.T) {
	isolateRunEnv(t)
	configPath := filepath.Join(t.TempDir(), "config.yaml")
	writeConfigCheckConfig(t, configPath, "")
	root := filepath.Join(t.TempDir(), "workspace")
	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}

	code := run([]string{"--config", configPath, "--workspace-dir", root, "--config-check"}, stdout, stderr)
	if code != 0 {
		t.Fatalf("expected exit code 0, got %d, stderr=%q", code, stderr.String())
	}

	if _, err := os.Stat(filepath.Join(root, "MEMORY.md")); err != nil {
		t.Fatalf("expected MEMORY.md: %v", err)
	}
	// HEARTBEAT.md is no longer created — pulse lives in config now.
	if _, err := os.Stat(filepath.Join(root, "HEARTBEAT.md")); !os.IsNotExist(err) {
		t.Fatalf("HEARTBEAT.md should not be created: err=%v", err)
	}
}

// Heartbeat HTTP endpoint tests were removed. The pulse HTTP endpoint
// has its own handler tests in handler_pulse_test.go.

func TestCronAPI_ListCreateRun(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}

	store := cron.NewStore(root)
	ranPrompts := make([]string, 0, 1)
	handler := newCronAPIHandler(
		store,
		func(_ context.Context, prompt string) (string, error) {
			ranPrompts = append(ranPrompts, prompt)
			return "cron job done", nil
		},
		zerolog.New(io.Discard),
	)

	listReq := httptest.NewRequest(http.MethodGet, "/v1/cron/jobs", nil)
	listRec := httptest.NewRecorder()
	handler.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("expected list status 200, got %d body=%q", listRec.Code, listRec.Body.String())
	}
	var initial []cron.Job
	if err := json.Unmarshal(listRec.Body.Bytes(), &initial); err != nil {
		t.Fatalf("decode initial list: %v", err)
	}
	if len(initial) != 0 {
		t.Fatalf("expected empty cron jobs initially, got %d", len(initial))
	}

	createReq := httptest.NewRequest(http.MethodPost, "/v1/cron/jobs", strings.NewReader(`{"name":"morning","prompt":"check inbox"}`))
	createReq.Header.Set("Content-Type", "application/json")
	createRec := httptest.NewRecorder()
	handler.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusOK && createRec.Code != http.StatusCreated {
		t.Fatalf("expected create status 200/201, got %d body=%q", createRec.Code, createRec.Body.String())
	}
	var created cron.Job
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created job: %v", err)
	}
	if created.ID == "" {
		t.Fatalf("expected created job id")
	}

	runReq := httptest.NewRequest(http.MethodPost, "/v1/cron/jobs/"+created.ID+"/run", nil)
	runRec := httptest.NewRecorder()
	handler.ServeHTTP(runRec, runReq)
	if runRec.Code != http.StatusOK {
		t.Fatalf("expected run status 200, got %d body=%q", runRec.Code, runRec.Body.String())
	}
	var runBody struct {
		JobID    string `json:"job_id"`
		Response string `json:"response"`
	}
	if err := json.Unmarshal(runRec.Body.Bytes(), &runBody); err != nil {
		t.Fatalf("decode run response: %v", err)
	}
	if runBody.JobID != created.ID {
		t.Fatalf("expected run job id %q, got %q", created.ID, runBody.JobID)
	}
	if runBody.Response != "cron job done" {
		t.Fatalf("unexpected cron run response: %q", runBody.Response)
	}
	if len(ranPrompts) != 1 || ranPrompts[0] != "check inbox" {
		t.Fatalf("unexpected run prompt capture: %+v", ranPrompts)
	}

	runsReq := httptest.NewRequest(http.MethodGet, "/v1/cron/jobs/"+created.ID+"/runs", nil)
	runsRec := httptest.NewRecorder()
	handler.ServeHTTP(runsRec, runsReq)
	if runsRec.Code != http.StatusOK {
		t.Fatalf("expected runs status 200, got %d body=%q", runsRec.Code, runsRec.Body.String())
	}
	var runs []cron.RunRecord
	if err := json.Unmarshal(runsRec.Body.Bytes(), &runs); err != nil {
		t.Fatalf("decode runs list: %v", err)
	}
	if len(runs) != 1 {
		t.Fatalf("expected 1 cron run record, got %d", len(runs))
	}
	if runs[0].JobID != created.ID {
		t.Fatalf("expected run job id %q, got %q", created.ID, runs[0].JobID)
	}
}

func TestCronAPI_RejectsDisallowedMethods(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}

	store := cron.NewStore(root)
	handler := newCronAPIHandler(
		store,
		func(_ context.Context, prompt string) (string, error) { return "ok:" + prompt, nil },
		zerolog.New(io.Discard),
	)

	createReq := httptest.NewRequest(http.MethodPost, "/v1/cron/jobs", strings.NewReader(`{"name":"morning","prompt":"check inbox"}`))
	createReq.Header.Set("Content-Type", "application/json")
	createRec := httptest.NewRecorder()
	handler.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusOK && createRec.Code != http.StatusCreated {
		t.Fatalf("expected create status 200/201, got %d body=%q", createRec.Code, createRec.Body.String())
	}
	var created cron.Job
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created job: %v", err)
	}

	tests := []struct {
		name string
		req  *http.Request
	}{
		{
			name: "jobs collection",
			req:  httptest.NewRequest(http.MethodPatch, "/v1/cron/jobs", nil),
		},
		{
			name: "job run",
			req:  httptest.NewRequest(http.MethodGet, "/v1/cron/jobs/"+created.ID+"/run", nil),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, tc.req)

			if rec.Code != http.StatusMethodNotAllowed {
				t.Fatalf("expected 405, got %d body=%q", rec.Code, rec.Body.String())
			}
			if rec.Body.String() != "method not allowed\n" {
				t.Fatalf("expected plain text method-not-allowed body, got %q", rec.Body.String())
			}
		})
	}
}

func TestCronAPI_RunDeletesJobWhenDeleteAfterRunEnabled(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}

	store := cron.NewStore(root)
	handler := newCronAPIHandler(
		store,
		func(_ context.Context, prompt string) (string, error) { return "ok:" + prompt, nil },
		zerolog.New(io.Discard),
	)

	createReq := httptest.NewRequest(http.MethodPost, "/v1/cron/jobs", strings.NewReader(`{"name":"once","prompt":"run once","schedule":"at:2026-02-16T13:00:00Z","delete_after_run":true}`))
	createReq.Header.Set("Content-Type", "application/json")
	createRec := httptest.NewRecorder()
	handler.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusOK && createRec.Code != http.StatusCreated {
		t.Fatalf("expected create status 200/201, got %d body=%q", createRec.Code, createRec.Body.String())
	}
	var created cron.Job
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created job: %v", err)
	}
	if !created.DeleteAfterRun {
		t.Fatalf("expected created delete_after_run=true")
	}

	runReq := httptest.NewRequest(http.MethodPost, "/v1/cron/jobs/"+created.ID+"/run", nil)
	runRec := httptest.NewRecorder()
	handler.ServeHTTP(runRec, runReq)
	if runRec.Code != http.StatusOK {
		t.Fatalf("expected run status 200, got %d body=%q", runRec.Code, runRec.Body.String())
	}

	listReq := httptest.NewRequest(http.MethodGet, "/v1/cron/jobs", nil)
	listRec := httptest.NewRecorder()
	handler.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("expected list status 200, got %d body=%q", listRec.Code, listRec.Body.String())
	}
	var jobs []cron.Job
	if err := json.Unmarshal(listRec.Body.Bytes(), &jobs); err != nil {
		t.Fatalf("decode list jobs: %v", err)
	}
	if len(jobs) != 0 {
		t.Fatalf("expected delete_after_run job to be removed, got %+v", jobs)
	}
}

func TestCronAPI_UpdateDelete(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}

	store := cron.NewStore(root)
	handler := newCronAPIHandler(
		store,
		func(_ context.Context, prompt string) (string, error) { return "ok:" + prompt, nil },
		zerolog.New(io.Discard),
	)

	createReq := httptest.NewRequest(http.MethodPost, "/v1/cron/jobs", strings.NewReader(`{"name":"morning","prompt":"check inbox","schedule":"every:1h","enabled":true}`))
	createReq.Header.Set("Content-Type", "application/json")
	createRec := httptest.NewRecorder()
	handler.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusOK && createRec.Code != http.StatusCreated {
		t.Fatalf("expected create status 200/201, got %d body=%q", createRec.Code, createRec.Body.String())
	}
	var created cron.Job
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created job: %v", err)
	}

	updateReq := httptest.NewRequest(http.MethodPut, "/v1/cron/jobs/"+created.ID, strings.NewReader(`{"name":"morning-updated","prompt":"check all","schedule":"every:30m","enabled":false,"delete_after_run":true}`))
	updateReq.Header.Set("Content-Type", "application/json")
	updateRec := httptest.NewRecorder()
	handler.ServeHTTP(updateRec, updateReq)
	if updateRec.Code != http.StatusOK {
		t.Fatalf("expected update status 200, got %d body=%q", updateRec.Code, updateRec.Body.String())
	}
	var updated cron.Job
	if err := json.Unmarshal(updateRec.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decode updated job: %v", err)
	}
	if updated.Name != "morning-updated" || updated.Prompt != "check all" {
		t.Fatalf("unexpected updated job payload: %+v", updated)
	}
	if updated.Schedule != "every:30m" {
		t.Fatalf("expected updated schedule every:30m, got %q", updated.Schedule)
	}
	if updated.Enabled {
		t.Fatalf("expected enabled=false after update")
	}
	if !updated.DeleteAfterRun {
		t.Fatalf("expected delete_after_run=true after update")
	}

	deleteReq := httptest.NewRequest(http.MethodDelete, "/v1/cron/jobs/"+created.ID, nil)
	deleteRec := httptest.NewRecorder()
	handler.ServeHTTP(deleteRec, deleteReq)
	if deleteRec.Code != http.StatusNoContent && deleteRec.Code != http.StatusOK {
		t.Fatalf("expected delete status 204/200, got %d body=%q", deleteRec.Code, deleteRec.Body.String())
	}

	runMissingReq := httptest.NewRequest(http.MethodPost, "/v1/cron/jobs/"+created.ID+"/run", nil)
	runMissingRec := httptest.NewRecorder()
	handler.ServeHTTP(runMissingRec, runMissingReq)
	if runMissingRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 after delete, got %d body=%q", runMissingRec.Code, runMissingRec.Body.String())
	}
}

func TestCronAPI_GetJobByID(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}

	store := cron.NewStore(root)
	handler := newCronAPIHandler(
		store,
		func(_ context.Context, prompt string) (string, error) { return "ok:" + prompt, nil },
		zerolog.New(io.Discard),
	)

	createReq := httptest.NewRequest(http.MethodPost, "/v1/cron/jobs", strings.NewReader(`{"name":"nightly","prompt":"check logs","schedule":"every:1h","enabled":true}`))
	createReq.Header.Set("Content-Type", "application/json")
	createRec := httptest.NewRecorder()
	handler.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusOK && createRec.Code != http.StatusCreated {
		t.Fatalf("expected create status 200/201, got %d body=%q", createRec.Code, createRec.Body.String())
	}
	var created cron.Job
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created job: %v", err)
	}

	getReq := httptest.NewRequest(http.MethodGet, "/v1/cron/jobs/"+created.ID, nil)
	getRec := httptest.NewRecorder()
	handler.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("expected get status 200, got %d body=%q", getRec.Code, getRec.Body.String())
	}
	var got cron.Job
	if err := json.Unmarshal(getRec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode get job: %v", err)
	}
	if got.ID != created.ID {
		t.Fatalf("expected job id %q, got %q", created.ID, got.ID)
	}
}

func TestCronAPI_CreateWithExecutionFields(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}
	store := cron.NewStore(root)
	handler := newCronAPIHandlerWithRunner(
		store,
		func(_ context.Context, job cron.Job) (string, error) { return "ok:" + job.Prompt, nil },
		zerolog.New(io.Discard),
	)

	createReq := httptest.NewRequest(http.MethodPost, "/v1/cron/jobs", strings.NewReader(`{"name":"typed","prompt":"check feed","schedule":"at:2026-02-16T10:00:00Z","session_id":"sess-monitor","session_target":"main","wake_mode":"agent_loop","delivery_mode":"session","payload":{"priority":"high"}}`))
	createReq.Header.Set("Content-Type", "application/json")
	createRec := httptest.NewRecorder()
	handler.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusOK {
		t.Fatalf("expected create status 200, got %d body=%q", createRec.Code, createRec.Body.String())
	}
	var created cron.Job
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create: %v", err)
	}
	if created.SessionID != "sess-monitor" || created.SessionTarget != "main" || created.WakeMode != "agent_loop" || created.DeliveryMode != "session" {
		t.Fatalf("unexpected execution fields: %+v", created)
	}
	if string(created.Payload) != `{"priority":"high"}` {
		t.Fatalf("unexpected payload: %s", string(created.Payload))
	}
}

func TestCronAPI_RunReturnsConflictWhenJobAlreadyRunning(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}
	store := cron.NewStore(root)
	job, err := store.CreateWithOptions(cron.CreateInput{
		Name:      "busy",
		Prompt:    "check",
		Schedule:  "every:1m",
		Enabled:   true,
		HasEnable: true,
	})
	if err != nil {
		t.Fatalf("create job: %v", err)
	}
	if !store.TryStartRun(job.ID) {
		t.Fatalf("failed to seed running lock")
	}
	defer store.FinishRun(job.ID)

	handler := newCronAPIHandlerWithRunner(
		store,
		func(_ context.Context, _ cron.Job) (string, error) { return "ok", nil },
		zerolog.New(io.Discard),
	)
	runReq := httptest.NewRequest(http.MethodPost, "/v1/cron/jobs/"+job.ID+"/run", nil)
	runRec := httptest.NewRecorder()
	handler.ServeHTTP(runRec, runReq)
	if runRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 conflict, got %d body=%q", runRec.Code, runRec.Body.String())
	}
}

func TestCronRunner_DeliversToSessionAndDailyLog(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}
	store := session.NewStore(root)
	sess, err := store.Create("main")
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := session.AppendMessage(store.TranscriptPath(sess.ID), session.Message{
		Role:      "user",
		Content:   "최근 작업은 cron 안정화",
		Timestamp: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("append transcript: %v", err)
	}

	var seenPrompt string
	runner := newCronJobRunnerWithNotify(root, store, func(_ context.Context, _ string, prompt string, _ []string, _ string, _ *agentruntime.ProviderOverride) (string, error) {
		seenPrompt = prompt
		return "cron delivered", nil
	}, zerolog.New(io.Discard), nil, "", 0, nil, nil)
	if runner == nil {
		t.Fatalf("expected runner")
	}
	_, err = runner(context.Background(), cron.Job{
		ID:            "job_delivery",
		Name:          "deliver",
		Prompt:        "status update",
		Schedule:      "every:1m",
		SessionTarget: "main",
		DeliveryMode:  "both",
		Payload:       json.RawMessage(`{"channel":"ops"}`),
	})
	if err != nil {
		t.Fatalf("run cron runner: %v", err)
	}
	if !strings.Contains(seenPrompt, "CRON_PAYLOAD_JSON:") || !strings.Contains(seenPrompt, "TARGET_SESSION_CONTEXT:") {
		t.Fatalf("expected payload + session context in prompt, got %q", seenPrompt)
	}

	_, data := readLatestDailyLog(t, root)
	if !strings.Contains(string(data), "cron job=deliver") {
		t.Fatalf("expected cron delivery entry in daily log, got %q", string(data))
	}

	messages, err := session.ReadMessages(store.TranscriptPath(sess.ID))
	if err != nil {
		t.Fatalf("read session transcript: %v", err)
	}
	found := false
	for _, msg := range messages {
		if msg.Role == "system" && strings.Contains(msg.Content, "[CRON]") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected cron delivery system message in session transcript")
	}
}

func TestMCPAPI_ListServersAndTools(t *testing.T) {
	provider := &mockMCPProvider{
		servers: []mcp.ServerStatus{
			{Name: "filesystem", Command: "npx", Transport: "stdio", Source: "plugin", AuthMode: "oauth", Connected: true, ToolCount: 2},
		},
		tools: []mcp.ToolInfo{
			{Server: "filesystem", Name: "read_file", Description: "read"},
		},
	}
	handler := newMCPAPIHandler(provider, zerolog.New(io.Discard))

	serverReq := httptest.NewRequest(http.MethodGet, "/v1/mcp/servers", nil)
	serverRec := httptest.NewRecorder()
	handler.ServeHTTP(serverRec, serverReq)
	if serverRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for servers, got %d body=%q", serverRec.Code, serverRec.Body.String())
	}
	var servers []mcp.ServerStatus
	if err := json.Unmarshal(serverRec.Body.Bytes(), &servers); err != nil {
		t.Fatalf("decode servers: %v", err)
	}
	if len(servers) != 1 || servers[0].Name != "filesystem" {
		t.Fatalf("unexpected servers payload: %+v", servers)
	}
	if servers[0].Transport != "stdio" || servers[0].Source != "plugin" || servers[0].AuthMode != "oauth" {
		t.Fatalf("expected transport/source/auth metadata, got %+v", servers[0])
	}

	toolsReq := httptest.NewRequest(http.MethodGet, "/v1/mcp/tools", nil)
	toolsRec := httptest.NewRecorder()
	handler.ServeHTTP(toolsRec, toolsReq)
	if toolsRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for tools, got %d body=%q", toolsRec.Code, toolsRec.Body.String())
	}
	var toolsPayload []mcp.ToolInfo
	if err := json.Unmarshal(toolsRec.Body.Bytes(), &toolsPayload); err != nil {
		t.Fatalf("decode mcp tools: %v", err)
	}
	if len(toolsPayload) != 1 || toolsPayload[0].Name != "read_file" {
		t.Fatalf("unexpected mcp tools payload: %+v", toolsPayload)
	}
}

func TestExtensionsAPI_ListAndReload(t *testing.T) {
	provider := &mockExtensionsProvider{
		snapshot: extensions.Snapshot{
			Version: 3,
			Skills: []skill.Definition{
				{Name: "deploy", RuntimePath: "_shared/skills_runtime/deploy/SKILL.md", UserInvocable: true},
			},
			Plugins: []plugin.Definition{
				{SchemaVersion: 2, ID: "ops", Name: "Ops Plugin", DefaultProjectProfile: "swarm", Policies: plugin.Policies{ToolsAllow: []string{"read_file"}}},
			},
			MCPServers: []config.MCPServer{
				{Name: "filesystem", Command: "npx", Transport: "stdio", Source: "plugin"},
			},
		},
	}
	handler := newExtensionsAPIHandler(provider, zerolog.New(io.Discard), nil)

	skillsReq := httptest.NewRequest(http.MethodGet, "/v1/skills", nil)
	skillsRec := httptest.NewRecorder()
	handler.ServeHTTP(skillsRec, skillsReq)
	if skillsRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for skills, got %d body=%q", skillsRec.Code, skillsRec.Body.String())
	}
	var skillsPayload []skill.Definition
	if err := json.Unmarshal(skillsRec.Body.Bytes(), &skillsPayload); err != nil {
		t.Fatalf("decode skills payload: %v", err)
	}
	if len(skillsPayload) != 1 || skillsPayload[0].Name != "deploy" {
		t.Fatalf("unexpected skills payload: %+v", skillsPayload)
	}

	pluginsReq := httptest.NewRequest(http.MethodGet, "/v1/plugins", nil)
	pluginsRec := httptest.NewRecorder()
	handler.ServeHTTP(pluginsRec, pluginsReq)
	if pluginsRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for plugins, got %d body=%q", pluginsRec.Code, pluginsRec.Body.String())
	}
	var pluginsPayload []plugin.Definition
	if err := json.Unmarshal(pluginsRec.Body.Bytes(), &pluginsPayload); err != nil {
		t.Fatalf("decode plugins payload: %v", err)
	}
	if len(pluginsPayload) != 1 || pluginsPayload[0].SchemaVersion != 2 || pluginsPayload[0].DefaultProjectProfile != "swarm" {
		t.Fatalf("unexpected plugins payload: %+v", pluginsPayload)
	}

	reloadReq := httptest.NewRequest(http.MethodPost, "/v1/runtime/extensions/reload", nil)
	reloadRec := httptest.NewRecorder()
	handler.ServeHTTP(reloadRec, reloadReq)
	if reloadRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for reload, got %d body=%q", reloadRec.Code, reloadRec.Body.String())
	}
	var reloadPayload map[string]any
	if err := json.Unmarshal(reloadRec.Body.Bytes(), &reloadPayload); err != nil {
		t.Fatalf("decode reload payload: %v", err)
	}
	if _, ok := reloadPayload["agentruntime_refreshed"]; !ok {
		t.Fatalf("expected agentruntime_refreshed field, payload=%+v", reloadPayload)
	}
	if _, ok := reloadPayload["agentruntime_agents"]; !ok {
		t.Fatalf("expected agentruntime_agents field, payload=%+v", reloadPayload)
	}
	if provider.reloadCount != 1 {
		t.Fatalf("expected reload count 1, got %d", provider.reloadCount)
	}
}

func TestExtensionsAPI_ListSkillsExcludesSessionCwdCommands(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}
	store := session.NewStore(root)
	sess, err := store.Create("chat")
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	provider := &mockExtensionsProvider{
		snapshot: extensions.Snapshot{
			Skills: []skill.Definition{
				{Name: "review", Description: "base review skill", Content: "review body", UserInvocable: true},
			},
		},
	}
	commandsDir := filepath.Join(sess.CurrentDir, ".tars", "commands")
	if err := os.MkdirAll(commandsDir, 0o755); err != nil {
		t.Fatalf("mkdir commands: %v", err)
	}
	if err := os.WriteFile(filepath.Join(commandsDir, "quick-review.md"), []byte(`---
target_skill: review
description: cwd command
---
Run a quick review as an explicit command.
`), 0o600); err != nil {
		t.Fatalf("write command: %v", err)
	}
	if err := os.WriteFile(filepath.Join(commandsDir, "메모.md"), []byte(`---
description: standalone command
---

# /메모

Save a memory note.
`), 0o600); err != nil {
		t.Fatalf("write standalone command: %v", err)
	}

	handler := newExtensionsAPIHandlerWithHealth(provider, zerolog.New(io.Discard), nil, store, extensionHealthOptions{})
	req := httptest.NewRequest(http.MethodGet, "/v1/skills?session_id="+sess.ID, nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for skills, got %d body=%q", rec.Code, rec.Body.String())
	}
	var payload []skill.Definition
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode skills payload: %v", err)
	}
	foundReview := false
	for _, s := range payload {
		if s.Name == "review" {
			foundReview = true
		}
		if s.Name == "quick-review" || s.Name == "메모" {
			t.Fatalf("did not expect command %q in skills payload: %+v", s.Name, payload)
		}
	}
	if !foundReview {
		t.Fatalf("expected provider skill review to remain, got %+v", payload)
	}
}

func TestExtensionsAPI_ReloadCallsAgentRuntimeRefreshHook(t *testing.T) {
	provider := &mockExtensionsProvider{
		snapshot: extensions.Snapshot{Version: 7},
	}
	hookCalled := 0
	handler := newExtensionsAPIHandler(provider, zerolog.New(io.Discard), func() (bool, int) {
		hookCalled++
		return true, 3
	})

	reloadReq := httptest.NewRequest(http.MethodPost, "/v1/runtime/extensions/reload", nil)
	reloadRec := httptest.NewRecorder()
	handler.ServeHTTP(reloadRec, reloadReq)
	if reloadRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for reload, got %d body=%q", reloadRec.Code, reloadRec.Body.String())
	}
	if provider.reloadCount != 1 {
		t.Fatalf("expected reload count 1, got %d", provider.reloadCount)
	}
	if hookCalled != 1 {
		t.Fatalf("expected refresh hook called once, got %d", hookCalled)
	}

	var payload map[string]any
	if err := json.Unmarshal(reloadRec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	refreshed, _ := payload["agentruntime_refreshed"].(bool)
	if !refreshed {
		t.Fatalf("expected agentruntime_refreshed=true, payload=%+v", payload)
	}
	agents, _ := payload["agentruntime_agents"].(float64)
	if int(agents) != 3 {
		t.Fatalf("expected agentruntime_agents=3, payload=%+v", payload)
	}
}

func TestExtensionsAPI_ListReturnsJSONArrayWhenEmpty(t *testing.T) {
	provider := &mockExtensionsProvider{
		snapshot: extensions.Snapshot{},
	}
	handler := newExtensionsAPIHandler(provider, zerolog.New(io.Discard), nil)

	for _, path := range []string{"/v1/skills", "/v1/plugins"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 for %s, got %d body=%q", path, rec.Code, rec.Body.String())
		}
		body := strings.TrimSpace(rec.Body.String())
		if body != "[]" {
			t.Fatalf("expected JSON array for %s, got %q", path, body)
		}
	}
}

func TestPrepareChatContextWithExtensions_InvokedSkillHint(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}
	def := skill.Definition{
		Name:          "deploy",
		RuntimePath:   "_shared/skills_runtime/deploy/SKILL.md",
		UserInvocable: true,
	}
	snapshot := extensions.Snapshot{
		Skills:      []skill.Definition{def},
		SkillPrompt: skill.FormatAvailableSkills([]skill.Definition{def}),
	}

	details, err := prepareChatContextDetailsWithExtensions(root, "", "/deploy 지금 배포", snapshot, &def)
	if err != nil {
		t.Fatalf("prepare chat context: %v", err)
	}
	systemPrompt := details.SystemPrompt
	if !strings.Contains(systemPrompt, "<available_skills>") {
		t.Fatalf("expected available skills block in prompt, got %q", systemPrompt)
	}
	readPath := filepath.ToSlash(filepath.Join(filepath.Base(root), "_shared", "skills_runtime", "deploy", "SKILL.md"))
	if !strings.Contains(systemPrompt, readPath) {
		t.Fatalf("expected workspace-root-prefixed skill path %q in prompt, got %q", readPath, systemPrompt)
	}
}

func TestSkillRuntimeReadPathForPrompt(t *testing.T) {
	workspaceDir := filepath.Join(t.TempDir(), "workspace")
	got := skillRuntimeReadPathForPrompt(workspaceDir, "_shared/skills_runtime/deploy/SKILL.md")
	want := "workspace/_shared/skills_runtime/deploy/SKILL.md"
	if got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
	if got := skillRuntimeReadPathForPrompt(workspaceDir, want); got != want {
		t.Fatalf("expected already-prefixed path to remain %q, got %q", want, got)
	}
	abs := filepath.ToSlash(filepath.Join(workspaceDir, "_shared", "skills_runtime", "deploy", "SKILL.md"))
	if got := skillRuntimeReadPathForPrompt(workspaceDir, abs); got != abs {
		t.Fatalf("expected absolute path to remain %q, got %q", abs, got)
	}
}

func TestPrepareChatContextWithExtensions_PassesThroughAllSkillsWithoutProject(t *testing.T) {
	root := t.TempDir()
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}

	snapshot := extensions.Snapshot{
		Skills: []skill.Definition{
			{Name: "novelist", RuntimePath: "_shared/skills_runtime/novelist/SKILL.md", UserInvocable: true},
			{Name: "deploy", RuntimePath: "_shared/skills_runtime/deploy/SKILL.md", UserInvocable: true},
		},
		SkillPrompt: skill.FormatAvailableSkills([]skill.Definition{
			{Name: "novelist", RuntimePath: "_shared/skills_runtime/novelist/SKILL.md", UserInvocable: true},
			{Name: "deploy", RuntimePath: "_shared/skills_runtime/deploy/SKILL.md", UserInvocable: true},
		}),
	}

	details, err := prepareChatContextDetailsWithExtensions(root, "sess-1", "/novelist start planning", snapshot, nil)
	if err != nil {
		t.Fatalf("prepare chat context: %v", err)
	}
	systemPrompt := details.SystemPrompt
	// Without project filtering, all skills should pass through
	if !strings.Contains(systemPrompt, "<name>novelist</name>") {
		t.Fatalf("expected novelist skill in prompt, got %q", systemPrompt)
	}
	if !strings.Contains(systemPrompt, "<name>deploy</name>") {
		t.Fatalf("expected deploy skill in prompt (no filtering), got %q", systemPrompt)
	}
}

func TestChatAPI_WithInjectedExtraTool(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}
	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)

	mockClient := &mockLLMClient{
		responses: []llm.ChatResponse{
			{
				Message: llm.ChatMessage{
					Role: "assistant",
					ToolCalls: []llm.ToolCall{
						{
							ID:        "call_mcp_1",
							Name:      "mcp.filesystem.read_file",
							Arguments: `{"path":"README.md"}`,
						},
					},
				},
			},
			{
				Message: llm.ChatMessage{
					Role:    "assistant",
					Content: "mcp tool used",
				},
			},
		},
	}
	extra := tool.Tool{
		Name:        "mcp.filesystem.read_file",
		Description: "mcp read file",
		Parameters:  json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`),
		Execute: func(context.Context, json.RawMessage) (tool.Result, error) {
			return tool.Result{Content: []tool.ContentBlock{{Type: "text", Text: `{"content":"hello"}`}}}, nil
		},
	}

	handler := newChatAPIHandlerWithRuntimeConfig(
		root,
		store,
		mockClient,
		nil,
		logger,
		8,
		nil,
		"",
		defaultChatToolingOptions(),
		extra,
	)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat", strings.NewReader(`{"message":"use mcp tool"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "mcp tool used") {
		t.Fatalf("expected final text from second llm call, got %q", rec.Body.String())
	}
}

func TestChatAPI_ResolvesChatClientFromRouter(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}
	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)
	mockClient := &mockLLMClient{
		response: llm.ChatResponse{
			Message: llm.ChatMessage{Role: "assistant", Content: "router selected"},
		},
	}
	handler := newChatAPIHandlerWithRuntimeConfig(
		root,
		store,
		nil,
		testRouterForClient(t, mockClient),
		logger,
		8,
		nil,
		"",
		defaultChatToolingOptions(),
	)

	req := httptest.NewRequest(http.MethodPost, "/v1/chat", strings.NewReader(`{"message":"hello"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "router selected") {
		t.Fatalf("expected response from router-selected client, got %q", rec.Body.String())
	}
	if mockClient.callCount != 1 {
		t.Fatalf("expected one llm call through router-selected client, got %d", mockClient.callCount)
	}
}

func TestChatAPI_WithAutomationTools(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}
	logger := zerolog.New(io.Discard)
	sessionStore := session.NewStore(root)
	cronStore := cron.NewStore(root)
	if _, err := cronStore.CreateWithOptions(cron.CreateInput{
		Name:      "daily",
		Prompt:    "check inbox",
		Schedule:  "every:1h",
		Enabled:   true,
		HasEnable: true,
	}); err != nil {
		t.Fatalf("create cron job: %v", err)
	}

	mockClient := &mockLLMClient{
		responses: []llm.ChatResponse{
			{
				Message: llm.ChatMessage{
					Role: "assistant",
					ToolCalls: []llm.ToolCall{
						{
							ID:        "call_cron_1",
							Name:      "cron",
							Arguments: `{"action":"list"}`,
						},
					},
				},
			},
			{
				Message: llm.ChatMessage{
					Role:    "assistant",
					Content: "automation tool flow done",
				},
			},
		},
	}
	automationTools := buildAutomationTools(
		cronStore,
		func(_ context.Context, _ cron.Job) (string, error) { return "ok", nil },
	)

	handler := newChatAPIHandlerWithRuntimeConfig(
		root,
		sessionStore,
		mockClient,
		nil,
		logger,
		8,
		nil,
		"",
		defaultChatToolingOptions(),
		automationTools...,
	)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat", strings.NewReader(`{"message":"등록된 크론잡은?"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "automation tool flow done") {
		t.Fatalf("expected final response in SSE body, got %q", rec.Body.String())
	}
	if mockClient.callCount != 2 {
		t.Fatalf("expected 2 llm calls for tool flow without knowledge compile, got %d", mockClient.callCount)
	}
}

func TestChatAPI_InjectsAllToolsByDefault(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}
	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)

	mockClient := &mockLLMClient{
		responses: []llm.ChatResponse{
			{
				Message: llm.ChatMessage{
					Role: "assistant",
					ToolCalls: []llm.ToolCall{
						{
							ID:        "call_exec_1",
							Name:      "exec",
							Arguments: `{"command":"pwd"}`,
						},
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

	handler := newChatAPIHandlerWithRuntimeConfig(
		root,
		store,
		mockClient,
		nil,
		logger,
		8,
		nil,
		"",
		chatToolingOptions{},
		tool.NewSessionStatusTool(func(_ context.Context) (tool.SessionStatus, error) {
			return tool.SessionStatus{SessionID: "sess-test"}, nil
		}),
	)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat", strings.NewReader(`{"message":"현재 디렉토리 경로 알려줘"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Tars-Debug-Auth-Role", "admin")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "done") {
		t.Fatalf("expected successful final response, got %q", rec.Body.String())
	}
	if len(mockClient.seenToolCounts) < 2 {
		t.Fatalf("expected at least 2 tool-bearing llm calls before compile, got %v", mockClient.seenToolCounts)
	}
	if mockClient.seenToolCounts[0] < 10 {
		t.Fatalf("expected full tool set to be injected, got %d", mockClient.seenToolCounts[0])
	}
	if mockClient.seenToolCounts[1] < 10 {
		t.Fatalf("expected full tool set to remain injected, got %d", mockClient.seenToolCounts[1])
	}
}

func TestChatAPI(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}

	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)

	mockClient := &mockLLMClient{
		response: llm.ChatResponse{
			Message: llm.ChatMessage{
				Role:    "assistant",
				Content: "Hello from TARS!",
			},
			Usage: llm.Usage{
				InputTokens:  10,
				OutputTokens: 5,
			},
			StopReason: "end_turn",
		},
	}

	handler := newChatAPIHandler(root, store, mockClient, logger)

	reqBody := `{"message": "hi"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", rec.Code, rec.Body.String())
	}

	if ct := rec.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("expected text/event-stream, got %q", ct)
	}

	body := rec.Body.String()
	if !strings.Contains(body, `"type":"delta"`) {
		t.Fatalf("expected delta event in SSE, got %q", body)
	}
	if !strings.Contains(body, `"type":"done"`) {
		t.Fatalf("expected done event in SSE, got %q", body)
	}
	if !strings.Contains(body, "Hello from TARS!") {
		t.Fatalf("expected response text in SSE, got %q", body)
	}
}

func TestChatAPI_ToolCallMemorySearch(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "MEMORY.md"), []byte("I prefer black coffee.\n"), 0o644); err != nil {
		t.Fatalf("write memory file: %v", err)
	}

	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)

	mockClient := &mockLLMClient{
		responses: []llm.ChatResponse{
			{
				Message: llm.ChatMessage{
					Role: "assistant",
					ToolCalls: []llm.ToolCall{
						{
							ID:        "call_1",
							Name:      "memory_search",
							Arguments: `{"query":"coffee","limit":3}`,
						},
					},
				},
			},
			{
				Message: llm.ChatMessage{
					Role:    "assistant",
					Content: "Memory says: you prefer black coffee.",
				},
			},
		},
	}

	handler := newChatAPIHandler(root, store, mockClient, logger)

	reqBody := `{"message":"what coffee do i prefer?"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", rec.Code, rec.Body.String())
	}

	body := rec.Body.String()
	if !strings.Contains(body, `"phase":"before_tool_call"`) || !strings.Contains(body, `"tool_name":"memory_search"`) {
		t.Fatalf("expected before_tool_call event for memory_search, got %q", body)
	}
	if !strings.Contains(body, `"phase":"after_tool_call"`) {
		t.Fatalf("expected after_tool_call event, got %q", body)
	}
	if !strings.Contains(body, "Memory says: you prefer black coffee.") {
		t.Fatalf("expected final assistant text in SSE, got %q", body)
	}
	// Two LLM calls: tool invocation + final response. Knowledge-base
	// compilation moved to the nightly reflection job and no longer
	// fires on the per-turn hot path.
	if mockClient.callCount != 2 {
		t.Fatalf("expected 2 llm calls (tool + final), got %d", mockClient.callCount)
	}
	if len(mockClient.seenToolCounts) == 0 || mockClient.seenToolCounts[0] == 0 {
		t.Fatalf("expected tool schemas to be forwarded, got %+v", mockClient.seenToolCounts)
	}
}

func TestChatAPI_ToolCallReadFile(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "README_LOCAL.txt"), []byte("workspace note"), 0o644); err != nil {
		t.Fatalf("write local read file: %v", err)
	}

	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)
	mockClient := &mockLLMClient{
		responses: []llm.ChatResponse{
			{
				Message: llm.ChatMessage{
					Role: "assistant",
					ToolCalls: []llm.ToolCall{
						{
							ID:        "call_read_1",
							Name:      "read_file",
							Arguments: `{"path":"workspace/README_LOCAL.txt"}`,
						},
					},
				},
			},
			{
				Message: llm.ChatMessage{
					Role:    "assistant",
					Content: "read complete",
				},
			},
		},
	}

	handler := newChatAPIHandler(root, store, mockClient, logger)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat", strings.NewReader(`{"message":"read local file"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", rec.Code, rec.Body.String())
	}
	if mockClient.callCount != 2 {
		t.Fatalf("expected 2 llm calls (tool + final, no knowledge compile), got %d", mockClient.callCount)
	}
	if len(mockClient.seenMessages) < 2 || len(mockClient.seenMessages[1]) == 0 {
		t.Fatalf("expected captured second llm call messages")
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"tool_call_id":"call_read_1"`) {
		t.Fatalf("expected tool_call_id in status events, got %q", body)
	}
	if !strings.Contains(body, `"tool_args_preview":"{\"path\":\"workspace/README_LOCAL.txt\"}"`) {
		t.Fatalf("expected tool_args_preview in status events, got %q", body)
	}
	if !strings.Contains(body, `"tool_result_preview":"`) || !strings.Contains(body, `README_LOCAL.txt`) {
		t.Fatalf("expected tool_result_preview in status events, got %q", body)
	}
	last := mockClient.seenMessages[1][len(mockClient.seenMessages[1])-1]
	if last.Role != "tool" {
		t.Fatalf("expected tool role at second call tail, got %q", last.Role)
	}
	if !strings.Contains(last.Content, "workspace note") {
		t.Fatalf("expected tool result content to include file text, got %q", last.Content)
	}
}

func TestChatAPI_ToolCallStatusMarksToolErrors(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}

	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)
	mockClient := &mockLLMClient{
		responses: []llm.ChatResponse{
			{
				Message: llm.ChatMessage{
					Role: "assistant",
					ToolCalls: []llm.ToolCall{
						{
							ID:        "call_missing_read",
							Name:      "read_file",
							Arguments: `{"path":"workspace/DOES_NOT_EXIST.txt"}`,
						},
					},
				},
			},
			{
				Message: llm.ChatMessage{
					Role:    "assistant",
					Content: "read failed as expected",
				},
			},
		},
	}

	handler := newChatAPIHandler(root, store, mockClient, logger)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat", strings.NewReader(`{"message":"read missing file"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"phase":"after_tool_call"`) || !strings.Contains(body, `"tool_is_error":true`) {
		t.Fatalf("expected after_tool_call tool error metadata, got %q", body)
	}

	sessions, err := store.List()
	if err != nil {
		t.Fatalf("list sessions: %v", err)
	}
	if len(sessions) != 1 {
		t.Fatalf("expected one chat session, got %+v", sessions)
	}
	messages, err := session.ReadMessages(store.TranscriptPath(sessions[0].ID))
	if err != nil {
		t.Fatalf("read transcript: %v", err)
	}
	var found bool
	for _, msg := range messages {
		if msg.Role == "tool" && msg.ToolCallID == "call_missing_read" {
			found = true
			if !msg.ToolIsError {
				t.Fatalf("expected persisted tool message to mark error: %+v", msg)
			}
		}
	}
	if !found {
		t.Fatalf("expected persisted missing read tool message, got %+v", messages)
	}
}

func TestChatAPI_ToolCallSubagentsRun(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}
	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)
	runPrompt := func(_ context.Context, _ string, prompt string, allowedTools []string, _ string, _ *agentruntime.ProviderOverride) (string, error) {
		if len(allowedTools) == 0 {
			t.Fatalf("expected explorer allowlist to be present")
		}
		return "summary: " + prompt, nil
	}
	explorer, err := agentruntime.NewPromptExecutorWithOptions(agentruntime.PromptExecutorOptions{
		Name:        "explorer",
		Description: "Read-only explorer",
		PolicyMode:  "allowlist",
		ToolsAllow:  []string{"read_file", "list_dir", "glob"},
		RunPrompt:   runPrompt,
	})
	if err != nil {
		t.Fatalf("new explorer executor: %v", err)
	}
	runtime := agentruntime.NewRuntime(agentruntime.RuntimeOptions{
		CheckSession:                    agentruntimetest.AllowAllSessions(t),
		Enabled:                         true,
		WorkspaceDir:                    root,
		SessionStore:                    store,
		Executors:                       []agentruntime.AgentExecutor{explorer},
		DefaultAgent:                    "explorer",
		AgentRuntimeSubagentsMaxThreads: 4,
	})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := runtime.Close(ctx); err != nil {
			t.Fatalf("close agent runtime: %v", err)
		}
	})

	mockClient := &mockLLMClient{
		responses: []llm.ChatResponse{
			{
				Message: llm.ChatMessage{
					Role: "assistant",
					ToolCalls: []llm.ToolCall{
						{
							ID:   "call_subagents_1",
							Name: "subagents_run",
							Arguments: `{"tasks":[
								{"title":"backend","prompt":"inspect backend"},
								{"title":"docs","prompt":"inspect docs"}
							]}`,
						},
					},
				},
			},
			{
				Message: llm.ChatMessage{
					Role:    "assistant",
					Content: "Merged subagent findings.",
				},
			},
		},
	}

	handler := newChatAPIHandlerWithRuntimeConfig(
		root,
		store,
		mockClient,
		nil,
		logger,
		8,
		nil,
		"",
		chatToolingOptions{AgentRuntime: runtime},
	)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat", strings.NewReader(`{"message":"parallel inspect this repo"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"tool_name":"subagents_run"`) {
		t.Fatalf("expected subagents_run tool call in SSE, got %q", body)
	}
	if !strings.Contains(body, "Merged subagent findings.") {
		t.Fatalf("expected final assistant response, got %q", body)
	}
	if mockClient.callCount != 2 {
		t.Fatalf("expected 2 llm calls (tool + final, no knowledge compile), got %d", mockClient.callCount)
	}
	if len(mockClient.seenTools) == 0 {
		t.Fatalf("expected captured tool schemas")
	}
	found := false
	for _, name := range mockClient.seenTools[0] {
		if name == "subagents_run" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected subagents_run to be injected, got %+v", mockClient.seenTools)
	}
}

// A message that mentions remembering widens what the prompt recalls; it
// does not force a tool call. Forcing one kept the model from answering.
func TestChatAPI_MemoryQueryDoesNotForceAToolCall(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}

	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)
	mockClient := &mockLLMClient{
		response: llm.ChatResponse{
			Message: llm.ChatMessage{
				Role:    "assistant",
				Content: "ok",
			},
		},
	}
	handler := newChatAPIHandler(root, store, mockClient, logger)

	req := httptest.NewRequest(http.MethodPost, "/v1/chat", strings.NewReader(`{"message":"what do you remember about me?"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", rec.Code, rec.Body.String())
	}
	if len(mockClient.seenToolChoices) == 0 || slices.Contains(mockClient.seenToolChoices, "required") {
		t.Fatalf("expected no forced tool_choice, got %+v", mockClient.seenToolChoices)
	}
}

func TestChatAPI_SystemPromptDoesNotInjectToolNameIndex(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}
	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)
	mockClient := &mockLLMClient{
		response: llm.ChatResponse{
			Message: llm.ChatMessage{
				Role:    "assistant",
				Content: "ok",
			},
		},
	}

	handler := newChatAPIHandler(root, store, mockClient, logger)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat", strings.NewReader(`{"message":"현재 디렉토리 경로 알려줘"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", rec.Code, rec.Body.String())
	}
	if len(mockClient.seenMessages) == 0 || len(mockClient.seenMessages[0]) == 0 {
		t.Fatalf("expected first llm call messages")
	}
	sys := mockClient.seenMessages[0][0].Content
	if strings.Contains(sys, "Available Tool Names") {
		t.Fatalf("did not expect tool name index in system prompt, got %q", sys)
	}
}

func TestChatAPI_WithSessionID(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}

	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)

	sess, err := store.Create("test session")
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	mockClient := &mockLLMClient{
		response: llm.ChatResponse{
			Message: llm.ChatMessage{Role: "assistant", Content: "reply"},
		},
	}

	handler := newChatAPIHandler(root, store, mockClient, logger)

	reqBody := fmt.Sprintf(`{"session_id": "%s", "message": "hello"}`, sess.ID)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", rec.Code, rec.Body.String())
	}

	msgs, err := session.ReadMessages(store.TranscriptPath(sess.ID))
	if err != nil {
		t.Fatalf("read transcript: %v", err)
	}
	if len(msgs) < 2 {
		t.Fatalf("expected at least 2 messages in transcript, got %d", len(msgs))
	}
	if msgs[0].Role != "user" || msgs[0].Content != "hello" {
		t.Fatalf("unexpected first message: %+v", msgs[0])
	}
	if msgs[1].Role != "assistant" || msgs[1].Content != "reply" {
		t.Fatalf("unexpected second message: %+v", msgs[1])
	}
}

func TestChatAPI_AutoCompactsLargeTranscript(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}

	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)
	sess, err := store.Create("large transcript")
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	transcriptPath := store.TranscriptPath(sess.ID)
	largeContent := strings.Repeat("x", 2000)
	for i := 0; i < 260; i++ {
		if err := session.AppendMessage(transcriptPath, session.Message{
			Role:      "user",
			Content:   largeContent,
			Timestamp: time.Date(2026, 2, 14, 10, 0, i%60, 0, time.UTC),
		}); err != nil {
			t.Fatalf("append transcript message %d: %v", i, err)
		}
	}

	mockClient := &mockLLMClient{
		response: llm.ChatResponse{
			Message: llm.ChatMessage{
				Role:    "assistant",
				Content: "post-compaction reply",
			},
		},
	}

	handler := newChatAPIHandler(root, store, mockClient, logger)
	reqBody := fmt.Sprintf(`{"session_id":"%s","message":"hello after auto compact"}`, sess.ID)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", rec.Code, rec.Body.String())
	}

	msgs, err := session.ReadMessages(transcriptPath)
	if err != nil {
		t.Fatalf("read transcript: %v", err)
	}
	if len(msgs) == 0 {
		t.Fatalf("expected compacted transcript to have messages")
	}
	if msgs[0].Role != "system" || !strings.Contains(msgs[0].Content, "[COMPACTION SUMMARY]") {
		t.Fatalf("expected compaction summary at transcript head, got %+v", msgs[0])
	}

	memoryData, err := os.ReadFile(filepath.Join(root, "MEMORY.md"))
	if err != nil {
		t.Fatalf("read memory file: %v", err)
	}
	if !strings.Contains(string(memoryData), "session "+sess.ID+" compacted") {
		t.Fatalf("expected compaction flush note in MEMORY.md, got %q", string(memoryData))
	}
}

func TestChatAPI_NonStreamingProviderStillEmitsDelta(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}

	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)

	mockClient := &mockLLMClient{
		response: llm.ChatResponse{
			Message: llm.ChatMessage{
				Role:    "assistant",
				Content: "non-streaming response",
			},
		},
		disableDelta: true,
	}

	handler := newChatAPIHandler(root, store, mockClient, logger)

	reqBody := `{"message": "hi"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", rec.Code, rec.Body.String())
	}

	body := rec.Body.String()
	if !strings.Contains(body, `"type":"delta"`) {
		t.Fatalf("expected fallback delta event in SSE, got %q", body)
	}
	if !strings.Contains(body, "non-streaming response") {
		t.Fatalf("expected assistant content in SSE, got %q", body)
	}
	if !strings.Contains(body, `"type":"done"`) {
		t.Fatalf("expected done event in SSE, got %q", body)
	}
}

func TestChatAPI_WritesDailyAndLongTermMemory(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}

	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)

	mockClient := &mockLLMClient{
		response: llm.ChatResponse{
			Message: llm.ChatMessage{
				Role:    "assistant",
				Content: "알겠습니다. 기억하겠습니다.",
			},
		},
	}

	handler := newChatAPIHandler(root, store, mockClient, logger)
	reqBody := `{"message":"기억해: 나는 블랙커피를 좋아해"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", rec.Code, rec.Body.String())
	}

	memoryData, err := os.ReadFile(filepath.Join(root, "MEMORY.md"))
	if err != nil {
		t.Fatalf("read memory file: %v", err)
	}
	if !strings.Contains(string(memoryData), "기억해: 나는 블랙커피를 좋아해") {
		t.Fatalf("expected promoted memory note, got %q", string(memoryData))
	}

	_, dailyData := readLatestDailyLog(t, root)
	if !strings.Contains(string(dailyData), "chat session=") {
		t.Fatalf("expected chat daily log entry, got %q", string(dailyData))
	}
}

func TestChatAPI_UsesConfiguredMaxIterations(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}

	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)

	mockClient := &mockLLMClient{
		responses: []llm.ChatResponse{
			{
				Message: llm.ChatMessage{
					Role: "assistant",
					ToolCalls: []llm.ToolCall{
						{
							ID:        "call_1",
							Name:      "exec",
							Arguments: `{"command":"pwd"}`,
						},
					},
				},
			},
		},
	}

	handler := newChatAPIHandlerWithRuntimeConfig(
		root,
		store,
		mockClient,
		nil,
		logger,
		2,
		nil,
		"",
		defaultChatToolingOptions(),
	)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat", strings.NewReader(`{"message":"loop test"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Tars-Debug-Auth-Role", "admin")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "agent loop exceeded max iterations: 2") {
		t.Fatalf("expected max iteration error with configured value, got %q", rec.Body.String())
	}
}

type mockLLMClient struct {
	mu              sync.Mutex
	response        llm.ChatResponse
	responses       []llm.ChatResponse
	disableDelta    bool
	callCount       int
	seenMessages    [][]llm.ChatMessage
	seenToolCounts  []int
	seenTools       [][]string
	seenToolChoices []string
	seenWorkDirs    []string
	seenAddDirs     [][]string
	seenPersist     []bool
	seenAllow       [][]string
	seenDeny        [][]string
	seenCacheKeys   []string
	seenAutoMemOff  []bool
}

func (m *mockLLMClient) Ask(ctx context.Context, prompt string) (string, error) {
	if len(m.responses) > 0 {
		return m.responses[0].Message.Content, nil
	}
	return m.response.Message.Content, nil
}

func (m *mockLLMClient) Chat(ctx context.Context, messages []llm.ChatMessage, opts llm.ChatOptions) (llm.ChatResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.callCount++
	msgCopy := append([]llm.ChatMessage(nil), messages...)
	m.seenMessages = append(m.seenMessages, msgCopy)
	m.seenToolCounts = append(m.seenToolCounts, len(opts.Tools))
	toolNames := make([]string, 0, len(opts.Tools))
	for _, schema := range opts.Tools {
		name := strings.TrimSpace(schema.Function.Name)
		if name == "" {
			continue
		}
		toolNames = append(toolNames, name)
	}
	m.seenTools = append(m.seenTools, toolNames)
	m.seenToolChoices = append(m.seenToolChoices, opts.ToolChoice.String())
	m.seenWorkDirs = append(m.seenWorkDirs, opts.WorkDir)
	m.seenAddDirs = append(m.seenAddDirs, opts.AddDirs)
	m.seenCacheKeys = append(m.seenCacheKeys, opts.CacheKey)
	m.seenPersist = append(m.seenPersist, opts.PersistSession)
	m.seenAllow = append(m.seenAllow, opts.ClaudeCodePermissionAllow)
	m.seenDeny = append(m.seenDeny, opts.ClaudeCodePermissionDeny)
	m.seenAutoMemOff = append(m.seenAutoMemOff, opts.ClaudeCodeDisableAutoMemory)

	resp := m.response
	if len(m.responses) > 0 {
		idx := m.callCount - 1
		if idx >= len(m.responses) {
			idx = len(m.responses) - 1
		}
		resp = m.responses[idx]
	}

	if opts.OnDelta != nil && !m.disableDelta && resp.Message.Content != "" {
		opts.OnDelta(resp.Message.Content)
	}
	return resp, nil
}

type mockMCPProvider struct {
	servers []mcp.ServerStatus
	tools   []mcp.ToolInfo
	err     error
}

func (m *mockMCPProvider) ListServers(context.Context) ([]mcp.ServerStatus, error) {
	if m.err != nil {
		return nil, m.err
	}
	return append([]mcp.ServerStatus(nil), m.servers...), nil
}

func (m *mockMCPProvider) ListTools(context.Context) ([]mcp.ToolInfo, error) {
	if m.err != nil {
		return nil, m.err
	}
	return append([]mcp.ToolInfo(nil), m.tools...), nil
}

type mockExtensionsProvider struct {
	snapshot    extensions.Snapshot
	reloadCount int
	reloadErr   error
}

func (m *mockExtensionsProvider) Snapshot() extensions.Snapshot {
	return m.snapshot
}

func (m *mockExtensionsProvider) Reload(context.Context) error {
	m.reloadCount++
	return m.reloadErr
}

func (m *mockExtensionsProvider) DisabledSet() extensions.DisabledSet {
	return extensions.DisabledSet{}
}

func (m *mockExtensionsProvider) SetDisabled(_ context.Context, _, _ string, _ bool) error {
	return nil
}

func TestSessionAPIs(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}

	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)
	mainSession, err := store.EnsureMain()
	if err != nil {
		t.Fatalf("ensure main session: %v", err)
	}
	handler := newSessionAPIHandler(store, logger)

	listReq := httptest.NewRequest(http.MethodGet, "/v1/sessions", nil)
	listRec := httptest.NewRecorder()
	handler.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", listRec.Code, listRec.Body.String())
	}

	var sessions []session.Session
	if err := json.Unmarshal(listRec.Body.Bytes(), &sessions); err != nil {
		t.Fatalf("decode sessions list: %v", err)
	}
	if len(sessions) != 1 || sessions[0].ID != "main" {
		t.Fatalf("expected main-only sessions list, got %+v", sessions)
	}
	if sessions[0].RootSessionID != "main" {
		t.Fatalf("expected main session root lineage in list, got %+v", sessions[0])
	}

	createReq := httptest.NewRequest(http.MethodPost, "/v1/sessions", strings.NewReader(`{"title":"test session"}`))
	createReq.Header.Set("Content-Type", "application/json")
	createRec := httptest.NewRecorder()
	handler.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d body=%q", createRec.Code, createRec.Body.String())
	}

	getReq := httptest.NewRequest(http.MethodGet, "/v1/sessions/main", nil)
	getRec := httptest.NewRecorder()
	handler.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", getRec.Code, getRec.Body.String())
	}

	var fetched session.Session
	if err := json.Unmarshal(getRec.Body.Bytes(), &fetched); err != nil {
		t.Fatalf("decode fetched session: %v", err)
	}
	if fetched.ID != "main" {
		t.Fatalf("expected public id main, got %q", fetched.ID)
	}
	if fetched.Title != mainSession.Title {
		t.Fatalf("expected title %q, got %q", mainSession.Title, fetched.Title)
	}
	if fetched.RootSessionID != "main" {
		t.Fatalf("expected main session root lineage in get response, got %+v", fetched)
	}

	deleteReq := httptest.NewRequest(http.MethodDelete, "/v1/sessions/main", nil)
	deleteRec := httptest.NewRecorder()
	handler.ServeHTTP(deleteRec, deleteReq)
	if deleteRec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d body=%q", deleteRec.Code, deleteRec.Body.String())
	}

	listAfterDeleteReq := httptest.NewRequest(http.MethodGet, "/v1/sessions", nil)
	listAfterDeleteRec := httptest.NewRecorder()
	handler.ServeHTTP(listAfterDeleteRec, listAfterDeleteReq)
	if listAfterDeleteRec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", listAfterDeleteRec.Code, listAfterDeleteRec.Body.String())
	}

	sessions = nil
	if err := json.Unmarshal(listAfterDeleteRec.Body.Bytes(), &sessions); err != nil {
		t.Fatalf("decode sessions list after delete: %v", err)
	}
	if len(sessions) != 1 || sessions[0].ID != "main" {
		t.Fatalf("expected main-only sessions list after delete attempt, got %+v", sessions)
	}
}

func TestSessionAPI_History(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}

	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)
	sess, err := store.EnsureMain()
	if err != nil {
		t.Fatalf("ensure main session: %v", err)
	}
	handler := newSessionAPIHandler(store, logger)

	transcriptPath := store.TranscriptPath(sess.ID)
	msg1 := session.Message{Role: "user", Content: "hello", Timestamp: time.Now().UTC()}
	msg2 := session.Message{Role: "assistant", Content: "hi there", Timestamp: time.Now().UTC().Add(time.Second)}
	if err := session.AppendMessage(transcriptPath, msg1); err != nil {
		t.Fatalf("append first message: %v", err)
	}
	if err := session.AppendMessage(transcriptPath, msg2); err != nil {
		t.Fatalf("append second message: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/v1/sessions/main/history", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", rec.Code, rec.Body.String())
	}

	var history []session.Message
	if err := json.Unmarshal(rec.Body.Bytes(), &history); err != nil {
		t.Fatalf("decode history: %v", err)
	}
	if len(history) != 2 {
		t.Fatalf("expected 2 history messages, got %d", len(history))
	}
	if history[0].Role != "user" || history[0].Content != "hello" {
		t.Fatalf("unexpected first history message: %+v", history[0])
	}
	if history[1].Role != "assistant" || history[1].Content != "hi there" {
		t.Fatalf("unexpected second history message: %+v", history[1])
	}
	if history[0].ID == "" || history[1].ID == "" {
		t.Fatalf("expected history message IDs, got %+v", history)
	}
}

func TestSessionAPI_ForkFromMessage(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}

	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)
	parent, err := store.Create("Parent session")
	if err != nil {
		t.Fatalf("create parent: %v", err)
	}
	if err := store.SetPromptOverride(parent.ID, "Use concise replies."); err != nil {
		t.Fatalf("set prompt override: %v", err)
	}
	transcriptPath := store.TranscriptPath(parent.ID)
	for _, msg := range []session.Message{
		{Role: "user", Content: "setup context", Timestamp: time.Now().UTC()},
		{Role: "assistant", Content: "context ready", Timestamp: time.Now().UTC().Add(time.Second)},
		{Role: "user", Content: "fork here please", Timestamp: time.Now().UTC().Add(2 * time.Second)},
		{Role: "assistant", Content: "not copied", Timestamp: time.Now().UTC().Add(3 * time.Second)},
	} {
		if err := session.AppendMessage(transcriptPath, msg); err != nil {
			t.Fatalf("append message: %v", err)
		}
	}
	parentHistory, err := session.ReadMessages(transcriptPath)
	if err != nil {
		t.Fatalf("read parent history: %v", err)
	}
	handler := newSessionAPIHandler(store, logger)

	body := fmt.Sprintf(`{"message_id":%q,"fork_reason":"explore another path"}`, parentHistory[2].ID)
	req := httptest.NewRequest(http.MethodPost, "/v1/admin/sessions/"+parent.ID+"/fork", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Tars-Debug-Auth-Role", "admin")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d body=%q", rec.Code, rec.Body.String())
	}

	var child session.Session
	if err := json.Unmarshal(rec.Body.Bytes(), &child); err != nil {
		t.Fatalf("decode child session: %v", err)
	}
	if child.ParentSessionID != parent.ID || child.RootSessionID != parent.ID {
		t.Fatalf("expected lineage back to parent, got %+v", child)
	}
	if child.ForkedFromMessageID != parentHistory[2].ID {
		t.Fatalf("expected fork message id %q, got %+v", parentHistory[2].ID, child)
	}
	if child.PromptOverride != "Use concise replies." {
		t.Fatalf("expected prompt override copy, got %q", child.PromptOverride)
	}

	childHistory, err := session.ReadMessages(store.TranscriptPath(child.ID))
	if err != nil {
		t.Fatalf("read child history: %v", err)
	}
	if len(childHistory) != 3 {
		t.Fatalf("expected copied prefix through fork point, got %+v", childHistory)
	}
	if childHistory[2].ID != parentHistory[2].ID || childHistory[2].Content != "fork here please" {
		t.Fatalf("unexpected fork point message: %+v", childHistory[2])
	}
}

func TestSessionAPI_Export(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}

	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)
	sess, err := store.EnsureMain()
	if err != nil {
		t.Fatalf("ensure main session: %v", err)
	}
	handler := newSessionAPIHandler(store, logger)

	start := time.Date(2026, 2, 14, 9, 0, 0, 0, time.UTC)
	transcriptPath := store.TranscriptPath(sess.ID)
	if err := session.AppendMessage(transcriptPath, session.Message{
		Role:      "user",
		Content:   "What is 2+2?",
		Timestamp: start,
	}); err != nil {
		t.Fatalf("append user message: %v", err)
	}
	if err := session.AppendMessage(transcriptPath, session.Message{
		Role:      "assistant",
		Content:   "2+2 is 4.",
		Timestamp: start.Add(2 * time.Minute),
	}); err != nil {
		t.Fatalf("append assistant message: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/sessions/main/export", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", rec.Code, rec.Body.String())
	}

	body := rec.Body.String()
	bodyLower := strings.ToLower(body)
	if !strings.Contains(bodyLower, "user") {
		t.Fatalf("expected exported markdown to contain user label, got %q", body)
	}
	if !strings.Contains(bodyLower, "assistant") {
		t.Fatalf("expected exported markdown to contain assistant label, got %q", body)
	}
	if !strings.Contains(body, "What is 2+2?") {
		t.Fatalf("expected exported markdown to contain user content, got %q", body)
	}
	if !strings.Contains(body, "2+2 is 4.") {
		t.Fatalf("expected exported markdown to contain assistant content, got %q", body)
	}
}

func TestSessionAPI_SearchIsUnsupported(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}

	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)
	handler := newSessionAPIHandler(store, logger)

	req := httptest.NewRequest(http.MethodGet, "/v1/sessions/search?q=apple", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d body=%q", rec.Code, rec.Body.String())
	}
}

func TestSessionAPI_AdminCanInspectHiddenWorkerSessions(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}

	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)
	worker, err := store.EnsureWorker("project-1")
	if err != nil {
		t.Fatalf("ensure worker: %v", err)
	}
	if err := session.AppendMessage(store.TranscriptPath(worker.ID), session.Message{
		Role:      "assistant",
		Content:   "worker raw output",
		Timestamp: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("append worker message: %v", err)
	}
	handler := newSessionAPIHandler(store, logger)

	reqList := httptest.NewRequest(http.MethodGet, "/v1/admin/sessions?hidden=1", nil)
	reqList.Header.Set("Tars-Debug-Auth-Role", "admin")
	recList := httptest.NewRecorder()
	handler.ServeHTTP(recList, reqList)
	if recList.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", recList.Code, recList.Body.String())
	}
	var sessions []session.Session
	if err := json.Unmarshal(recList.Body.Bytes(), &sessions); err != nil {
		t.Fatalf("decode sessions list: %v", err)
	}
	foundWorker := false
	for _, item := range sessions {
		if item.ID == worker.ID && item.Hidden {
			foundWorker = true
		}
	}
	if !foundWorker {
		t.Fatalf("expected hidden worker in admin list, got %+v", sessions)
	}

	reqHistory := httptest.NewRequest(http.MethodGet, "/v1/admin/sessions/"+worker.ID+"/history", nil)
	reqHistory.Header.Set("Tars-Debug-Auth-Role", "admin")
	recHistory := httptest.NewRecorder()
	handler.ServeHTTP(recHistory, reqHistory)
	if recHistory.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", recHistory.Code, recHistory.Body.String())
	}
	var history []session.Message
	if err := json.Unmarshal(recHistory.Body.Bytes(), &history); err != nil {
		t.Fatalf("decode history: %v", err)
	}
	if len(history) != 1 || history[0].Content != "worker raw output" {
		t.Fatalf("unexpected admin worker history: %+v", history)
	}
}

func TestSessionAPI_UserCannotInspectHiddenWorkerSessions(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}
	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)
	if _, err := store.EnsureWorker("project-1"); err != nil {
		t.Fatalf("ensure worker: %v", err)
	}
	handler := newSessionAPIHandler(store, logger)

	req := httptest.NewRequest(http.MethodGet, "/v1/admin/sessions?hidden=1", nil)
	req.Header.Set("Tars-Debug-Auth-Role", "user")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d body=%q", rec.Code, rec.Body.String())
	}
}

func TestSessionAPI_WorkDirsAlwaysIncludeSessionArtifactDir(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}

	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)
	sess, err := store.Create("chat")
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	handler := newSessionAPIHandler(store, logger)

	type workDirsResponse struct {
		WorkDirs   []string `json:"work_dirs"`
		CurrentDir string   `json:"current_dir"`
	}

	getWorkDirs := func() workDirsResponse {
		req := httptest.NewRequest(http.MethodGet, "/v1/admin/sessions/"+sess.ID+"/workdirs", nil)
		req.Header.Set("Tars-Debug-Auth-Role", "admin")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d body=%q", rec.Code, rec.Body.String())
		}
		var got workDirsResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("decode workdirs response: %v", err)
		}
		return got
	}

	artifactDir := testCanonicalPath(t, filepath.Join(root, "artifacts", sess.ID))
	initial := getWorkDirs()
	if len(initial.WorkDirs) != 1 || initial.WorkDirs[0] != artifactDir {
		t.Fatalf("expected only mandatory artifact dir, got %+v", initial.WorkDirs)
	}
	if initial.CurrentDir != artifactDir {
		t.Fatalf("expected current_dir %q, got %q", artifactDir, initial.CurrentDir)
	}

	extraDir := testCanonicalPath(t, filepath.Join(root, "games", "2d-survivors"))
	if err := os.MkdirAll(extraDir, 0o755); err != nil {
		t.Fatalf("mkdir extra dir: %v", err)
	}
	updateBody, err := json.Marshal(map[string]any{
		"work_dirs":   []string{extraDir},
		"current_dir": extraDir,
	})
	if err != nil {
		t.Fatalf("marshal update body: %v", err)
	}
	updateReq := httptest.NewRequest(http.MethodPut, "/v1/admin/sessions/"+sess.ID+"/workdirs", bytes.NewReader(updateBody))
	updateReq.Header.Set("Content-Type", "application/json")
	updateReq.Header.Set("Tars-Debug-Auth-Role", "admin")
	updateRec := httptest.NewRecorder()
	handler.ServeHTTP(updateRec, updateReq)
	if updateRec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", updateRec.Code, updateRec.Body.String())
	}

	updated := getWorkDirs()
	if len(updated.WorkDirs) != 2 || updated.WorkDirs[0] != artifactDir || updated.WorkDirs[1] != extraDir {
		t.Fatalf("expected artifact dir first then extra dir, got %+v", updated.WorkDirs)
	}
	if updated.CurrentDir != extraDir {
		t.Fatalf("expected current_dir %q, got %q", extraDir, updated.CurrentDir)
	}

	resetBody, err := json.Marshal(map[string]any{
		"work_dirs":   []string{},
		"current_dir": "",
	})
	if err != nil {
		t.Fatalf("marshal reset body: %v", err)
	}
	resetReq := httptest.NewRequest(http.MethodPut, "/v1/admin/sessions/"+sess.ID+"/workdirs", bytes.NewReader(resetBody))
	resetReq.Header.Set("Content-Type", "application/json")
	resetReq.Header.Set("Tars-Debug-Auth-Role", "admin")
	resetRec := httptest.NewRecorder()
	handler.ServeHTTP(resetRec, resetReq)
	if resetRec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", resetRec.Code, resetRec.Body.String())
	}

	reset := getWorkDirs()
	if len(reset.WorkDirs) != 1 || reset.WorkDirs[0] != artifactDir {
		t.Fatalf("expected mandatory artifact dir after reset, got %+v", reset.WorkDirs)
	}
	if reset.CurrentDir != artifactDir {
		t.Fatalf("expected current_dir %q after reset, got %q", artifactDir, reset.CurrentDir)
	}
}

func TestStatusAPI(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}

	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)

	for _, title := range []string{"status one", "status two"} {
		if _, err := store.Create(title); err != nil {
			t.Fatalf("create session %q: %v", title, err)
		}
	}

	mainSession, err := resolveMainSessionID(store, "")
	if err != nil {
		t.Fatalf("resolve main session: %v", err)
	}
	handler := newStatusAPIHandler(root, store, mainSession, logger)

	req := httptest.NewRequest(http.MethodGet, "/v1/status", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", rec.Code, rec.Body.String())
	}

	var body struct {
		WorkspaceDir string `json:"workspace_dir"`
		SessionCount int    `json:"session_count"`
		MainSession  string `json:"main_session_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode status response: %v", err)
	}
	if body.WorkspaceDir != root {
		t.Fatalf("expected workspace_dir %q, got %q", root, body.WorkspaceDir)
	}
	if body.SessionCount != 3 {
		t.Fatalf("expected session_count 3, got %d", body.SessionCount)
	}
	if strings.TrimSpace(body.MainSession) == "" {
		t.Fatalf("expected main_session_id, got %+v", body)
	}
}

func TestHealthzAPI(t *testing.T) {
	now := time.Date(2026, 2, 18, 8, 0, 0, 0, time.UTC)
	handler := newHealthzAPIHandler(func() time.Time { return now }, nil, nil, nil, nil, nil, false)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/healthz", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", rec.Code, rec.Body.String())
	}

	var payload struct {
		OK         bool   `json:"ok"`
		Component  string `json:"component"`
		Time       string `json:"time"`
		NeedsSetup bool   `json:"needs_setup"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode healthz response: %v", err)
	}
	if !payload.OK {
		t.Fatalf("expected ok=true, payload=%+v", payload)
	}
	if payload.Component != "tars" {
		t.Fatalf("expected component=tars, got %q", payload.Component)
	}
	if payload.Time != now.Format(time.RFC3339) {
		t.Fatalf("expected time=%q, got %q", now.Format(time.RFC3339), payload.Time)
	}
	if payload.NeedsSetup {
		t.Fatalf("expected needs_setup=false when needsSetupFn is nil, payload=%+v", payload)
	}

	methodRec := httptest.NewRecorder()
	methodReq := httptest.NewRequest(http.MethodPost, "/v1/healthz", nil)
	handler.ServeHTTP(methodRec, methodReq)
	if methodRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d body=%q", methodRec.Code, methodRec.Body.String())
	}
}

// The desktop app compares the version with its own to tell the user when
// the server it shows is older (a Homebrew cask does not upgrade an already
// installed formula). Only same-machine callers learn it.
func TestHealthzAPI_ReportsVersionToLoopbackOnly(t *testing.T) {
	handler := newHealthzAPIHandler(time.Now, nil, nil, nil, nil, nil, false)
	versionOf := func(req *http.Request) (string, bool) {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		var payload map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode: %v", err)
		}
		v, ok := payload["version"].(string)
		return v, ok
	}

	local := httptest.NewRequest(http.MethodGet, "/v1/healthz", nil)
	local.RemoteAddr = "127.0.0.1:50000"
	if v, ok := versionOf(local); !ok || v != buildinfo.Version {
		t.Fatalf("loopback version = %q (present %v), want %q", v, ok, buildinfo.Version)
	}

	remote := httptest.NewRequest(http.MethodGet, "/v1/healthz", nil)
	remote.RemoteAddr = "100.64.0.7:50000"
	if _, ok := versionOf(remote); ok {
		t.Fatal("remote callers must not learn the version")
	}

	proxied := httptest.NewRequest(http.MethodGet, "/v1/healthz", nil)
	proxied.RemoteAddr = "127.0.0.1:50000"
	proxied.Header.Set(serverauth.TailscaleUserLoginHeader, "someone@example.com")
	if _, ok := versionOf(proxied); ok {
		t.Fatal("requests proxied by tailscale serve are remote")
	}
}

// The default mode goes to every caller, set up or not
// (focus-first-autonomy.md §2); an empty mode is left out.
func TestHealthzAPI_DefaultMode(t *testing.T) {
	for _, tc := range []struct {
		needsSetup bool
		mode, want string
	}{
		{true, "easy", "easy"},
		{true, "", ""},
		{false, "focus", "focus"},
		{false, "", ""},
	} {
		handler := newHealthzAPIHandler(time.Now, nil, func() bool { return tc.needsSetup }, nil, func() string { return tc.mode }, nil, false)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/healthz", nil))
		var payload map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		got, present := payload["console_default_mode"]
		if tc.want == "" && present {
			t.Errorf("needs_setup=%v mode=%q: sent %v", tc.needsSetup, tc.mode, got)
		}
		if tc.want != "" && got != tc.want {
			t.Errorf("needs_setup=%v mode=%q: got %v, want %q", tc.needsSetup, tc.mode, got, tc.want)
		}
	}
}

// console_expert_mode goes to every caller, set up or not: the console
// decides before drawing anything whether the workbench exists. Absent
// config means focus mode only.
func TestHealthzAPI_ExpertMode(t *testing.T) {
	for _, tc := range []struct {
		name       string
		needsSetup bool
		fn         func() bool
		want       bool
	}{
		{"absent", false, nil, false},
		{"off", false, func() bool { return false }, false},
		{"on", false, func() bool { return true }, true},
		{"on while needing setup", true, func() bool { return true }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handler := newHealthzAPIHandler(time.Now, nil, func() bool { return tc.needsSetup }, nil, nil, tc.fn, false)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/healthz", nil))
			var payload map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
				t.Fatal(err)
			}
			if got, ok := payload["console_expert_mode"].(bool); !ok || got != tc.want {
				t.Fatalf("console_expert_mode = %v (present %v), want %v", payload["console_expert_mode"], ok, tc.want)
			}
		})
	}
}

func TestHealthzAPI_ReflectsNeedsSetup(t *testing.T) {
	now := time.Date(2026, 2, 18, 8, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		fn   func() bool
		want bool
	}{
		{name: "needs_setup true", fn: func() bool { return true }, want: true},
		{name: "needs_setup false", fn: func() bool { return false }, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler := newHealthzAPIHandler(func() time.Time { return now }, nil, tc.fn, nil, nil, nil, false)
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/v1/healthz", nil)
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("expected 200, got %d body=%q", rec.Code, rec.Body.String())
			}
			var payload struct {
				NeedsSetup bool `json:"needs_setup"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
				t.Fatalf("decode healthz response: %v", err)
			}
			if payload.NeedsSetup != tc.want {
				t.Fatalf("expected needs_setup=%v, got %v", tc.want, payload.NeedsSetup)
			}
		})
	}
}

func TestHealthzAPI_IncludesDashboardAuthWarning(t *testing.T) {
	now := time.Date(2026, 2, 18, 8, 0, 0, 0, time.UTC)
	handler := newHealthzAPIHandler(func() time.Time { return now }, map[string]any{
		"mode":          "off",
		"public_access": "loopback-only",
		"warning":       "dashboard auth off is restricted to loopback requests",
	}, nil, nil, nil, nil, false)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/healthz", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", rec.Code, rec.Body.String())
	}

	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode healthz response: %v", err)
	}
	dashboardAuth, ok := payload["dashboard_auth"].(map[string]any)
	if !ok {
		t.Fatalf("expected dashboard_auth object, got %+v", payload["dashboard_auth"])
	}
	if got := strings.TrimSpace(asString(dashboardAuth["public_access"])); got != "loopback-only" {
		t.Fatalf("expected public_access loopback-only, got %q", got)
	}
}

// console_build (tars#1257) identifies the served console bundle, not the
// server, and is already derivable by anyone from the public
// /console/index.html — unlike version, it goes to every caller,
// loopback or remote, so a remotely-accessed console can show the update
// notice too.
func TestHealthzAPI_ReportsConsoleBuildToEveryCaller(t *testing.T) {
	handler := newHealthzAPIHandler(time.Now, nil, nil, func() string { return "abc123def456" }, nil, nil, false)
	consoleBuildOf := func(req *http.Request) (string, bool) {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		var payload map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode: %v", err)
		}
		v, ok := payload["console_build"].(string)
		return v, ok
	}

	local := httptest.NewRequest(http.MethodGet, "/v1/healthz", nil)
	local.RemoteAddr = "127.0.0.1:50000"
	if v, ok := consoleBuildOf(local); !ok || v != "abc123def456" {
		t.Fatalf("loopback console_build = %q (present %v), want abc123def456", v, ok)
	}

	remote := httptest.NewRequest(http.MethodGet, "/v1/healthz", nil)
	remote.RemoteAddr = "100.64.0.7:50000"
	if v, ok := consoleBuildOf(remote); !ok || v != "abc123def456" {
		t.Fatalf("remote console_build = %q (present %v), want abc123def456 (unlike version, remote callers do learn this)", v, ok)
	}
}

// An empty value (dev proxy, unbuilt placeholder) must not become a
// visible "" field — the console's own shouldShowUpdateNotice logic
// treats an absent field the same as dev mode: never show the notice.
func TestHealthzAPI_OmitsConsoleBuildWhenEmpty(t *testing.T) {
	handler := newHealthzAPIHandler(time.Now, nil, nil, func() string { return "" }, nil, nil, false)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/healthz", nil)
	req.RemoteAddr = "127.0.0.1:50000"
	handler.ServeHTTP(rec, req)

	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if _, ok := payload["console_build"]; ok {
		t.Fatalf("expected console_build to be omitted when empty, got %+v", payload)
	}
}

func TestCompactAPI(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}

	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)
	sess, err := store.Create("compact target")
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	transcriptPath := store.TranscriptPath(sess.ID)
	for i := 0; i < 12; i++ {
		if err := session.AppendMessage(transcriptPath, session.Message{
			Role:      "user",
			Content:   fmt.Sprintf("compact message %d", i),
			Timestamp: time.Date(2026, 2, 14, 12, 0, i, 0, time.UTC),
		}); err != nil {
			t.Fatalf("append message %d: %v", i, err)
		}
	}

	handler := newCompactAPIHandler(root, store, nil, logger)

	reqBody, err := json.Marshal(map[string]any{
		"session_id":  sess.ID,
		"keep_recent": 5,
	})
	if err != nil {
		t.Fatalf("marshal compact request: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/compact", bytes.NewReader(reqBody))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", rec.Code, rec.Body.String())
	}

	var body struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode compact response: %v", err)
	}
	if !strings.Contains(body.Message, "compaction complete") {
		t.Fatalf("expected compaction completion message, got %q", body.Message)
	}

	messages, err := session.ReadMessages(transcriptPath)
	if err != nil {
		t.Fatalf("read compacted transcript: %v", err)
	}
	if len(messages) != 6 {
		t.Fatalf("expected 6 messages after compaction, got %d", len(messages))
	}
	if messages[0].Role != "system" || !strings.Contains(messages[0].Content, "[COMPACTION SUMMARY]") {
		t.Fatalf("expected summary message at first entry, got %+v", messages[0])
	}

	memoryData, err := os.ReadFile(filepath.Join(root, "MEMORY.md"))
	if err != nil {
		t.Fatalf("read memory file: %v", err)
	}
	if !strings.Contains(string(memoryData), "session "+sess.ID+" compacted") {
		t.Fatalf("expected compaction note in MEMORY.md, got %q", string(memoryData))
	}
}

func TestCompactAPI_ReinjectsActiveTasks(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}

	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)
	sess, err := store.Create("compact target with tasks")
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := store.SaveTasks(sess.ID, session.SessionTasks{
		Plan: &session.Plan{
			Goal:        "Finish CON-003 compaction task reinjection",
			Constraints: "Keep completed tasks out of the model context",
			Status:      session.PlanStatusExecuting,
		},
		Tasks: []session.Task{
			{ID: "1", Title: "Write failing compaction test", Status: "completed"},
			{ID: "2", Title: "Inject active plan after compaction", Status: "in_progress"},
			{ID: "3", Title: "Verify browser smoke", Status: "pending"},
			{ID: "4", Title: "Abandon stale branch", Status: "cancelled"},
		},
	}); err != nil {
		t.Fatalf("save tasks: %v", err)
	}

	transcriptPath := store.TranscriptPath(sess.ID)
	for i := 0; i < 12; i++ {
		if err := session.AppendMessage(transcriptPath, session.Message{
			Role:      "user",
			Content:   fmt.Sprintf("compact message %d", i),
			Timestamp: time.Date(2026, 2, 14, 12, 0, i, 0, time.UTC),
		}); err != nil {
			t.Fatalf("append message %d: %v", i, err)
		}
	}

	handler := newCompactAPIHandler(root, store, nil, logger)
	reqBody, err := json.Marshal(map[string]any{
		"session_id":  sess.ID,
		"keep_recent": 5,
	})
	if err != nil {
		t.Fatalf("marshal compact request: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/compact", bytes.NewReader(reqBody))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", rec.Code, rec.Body.String())
	}

	messages, err := session.ReadMessages(transcriptPath)
	if err != nil {
		t.Fatalf("read compacted transcript: %v", err)
	}
	if len(messages) != 7 {
		t.Fatalf("expected summary + task injection + 5 recent messages, got %d", len(messages))
	}
	if messages[0].Role != "system" || !strings.Contains(messages[0].Content, "[COMPACTION SUMMARY]") {
		t.Fatalf("expected compaction summary at first entry, got %+v", messages[0])
	}
	if messages[1].Role != "system" {
		t.Fatalf("expected task injection system message, got %+v", messages[1])
	}
	injection := messages[1].Content
	for _, needle := range []string{
		"## Active Plan (preserved across compression)",
		"Finish CON-003 compaction task reinjection",
		"Keep completed tasks out of the model context",
		"[>] 2: Inject active plan after compaction",
		"[ ] 3: Verify browser smoke",
	} {
		if !strings.Contains(injection, needle) {
			t.Fatalf("expected injection to contain %q, got:\n%s", needle, injection)
		}
	}
	for _, stale := range []string{"Write failing compaction test", "Abandon stale branch"} {
		if strings.Contains(injection, stale) {
			t.Fatalf("expected injection to exclude %q, got:\n%s", stale, injection)
		}
	}
}

func TestCompactAPI_UsesLLMSummaryWhenAvailable(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}

	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)
	sess, err := store.Create("compact llm")
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	transcriptPath := store.TranscriptPath(sess.ID)
	for i := 0; i < 12; i++ {
		if err := session.AppendMessage(transcriptPath, session.Message{
			Role:      "user",
			Content:   fmt.Sprintf("llm compact message %d", i),
			Timestamp: time.Date(2026, 2, 14, 12, 0, i, 0, time.UTC),
		}); err != nil {
			t.Fatalf("append message %d: %v", i, err)
		}
	}

	mockClient := &mockLLMClient{
		response: llm.ChatResponse{
			Message: llm.ChatMessage{
				Role:    "assistant",
				Content: "LLM compact summary: key user intent and decisions.",
			},
		},
	}

	handler := newCompactAPIHandler(root, store, testRouterForClient(t, mockClient), logger)
	reqBody, err := json.Marshal(map[string]any{
		"session_id":  sess.ID,
		"keep_recent": 5,
	})
	if err != nil {
		t.Fatalf("marshal compact request: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/compact", bytes.NewReader(reqBody))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", rec.Code, rec.Body.String())
	}

	messages, err := session.ReadMessages(transcriptPath)
	if err != nil {
		t.Fatalf("read compacted transcript: %v", err)
	}
	if len(messages) == 0 {
		t.Fatalf("expected compacted transcript entries")
	}
	if !strings.Contains(messages[0].Content, "LLM compact summary") {
		t.Fatalf("expected llm summary in compacted transcript, got %q", messages[0].Content)
	}
}

func TestCompactAPI_WithTokenBudget(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}

	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)
	sess, err := store.Create("compact token budget")
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	transcriptPath := store.TranscriptPath(sess.ID)
	for i := 0; i < 10; i++ {
		if err := session.AppendMessage(transcriptPath, session.Message{
			Role:      "user",
			Content:   fmt.Sprintf("token budget message %d %s", i, strings.Repeat("x", 80)),
			Timestamp: time.Date(2026, 2, 14, 12, 0, i, 0, time.UTC),
		}); err != nil {
			t.Fatalf("append message %d: %v", i, err)
		}
	}

	handler := newCompactAPIHandler(root, store, nil, logger)
	reqBody, err := json.Marshal(map[string]any{
		"session_id":         sess.ID,
		"keep_recent_tokens": 45,
	})
	if err != nil {
		t.Fatalf("marshal compact request: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/compact", bytes.NewReader(reqBody))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", rec.Code, rec.Body.String())
	}

	msgs, err := session.ReadMessages(transcriptPath)
	if err != nil {
		t.Fatalf("read compacted transcript: %v", err)
	}
	if len(msgs) != 3 {
		t.Fatalf("expected summary + 2 recent messages, got %d", len(msgs))
	}
}

func TestCompactAPI_AcceptsMainAliasAndInstructions(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}

	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)
	sess, err := store.EnsureMain()
	if err != nil {
		t.Fatalf("ensure main session: %v", err)
	}
	transcriptPath := store.TranscriptPath(sess.ID)
	for i := 0; i < 12; i++ {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		if err := session.AppendMessage(transcriptPath, session.Message{
			Role:      role,
			Content:   fmt.Sprintf("compact message %d about internal/session/compaction.go", i),
			Timestamp: time.Date(2026, 3, 22, 9, 0, i, 0, time.UTC),
		}); err != nil {
			t.Fatalf("append message %d: %v", i, err)
		}
	}

	handler := newCompactAPIHandler(root, store, nil, logger)
	reqBody, err := json.Marshal(map[string]any{
		"session_id":   "main",
		"keep_recent":  5,
		"instructions": "focus on decisions and open questions",
	})
	if err != nil {
		t.Fatalf("marshal compact request: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/compact", bytes.NewReader(reqBody))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", rec.Code, rec.Body.String())
	}

	msgs, err := session.ReadMessages(transcriptPath)
	if err != nil {
		t.Fatalf("read compacted transcript: %v", err)
	}
	if len(msgs) == 0 {
		t.Fatalf("expected compacted transcript entries")
	}
	if !strings.Contains(msgs[0].Content, "Requested Focus:") {
		t.Fatalf("expected structured summary with requested focus, got %q", msgs[0].Content)
	}
	if !strings.Contains(msgs[0].Content, "focus on decisions and open questions") {
		t.Fatalf("expected instructions to persist in summary, got %q", msgs[0].Content)
	}
}

func TestShouldForceMemoryToolCall(t *testing.T) {
	if !shouldForceMemoryToolCall("내 취향 기억나?") {
		t.Fatalf("expected korean memory query to be true")
	}
	if !shouldForceMemoryToolCall("what do you remember about me?") {
		t.Fatalf("expected english memory query to be true")
	}
	if shouldForceMemoryToolCall("hello there") {
		t.Fatalf("expected non-memory query to be false")
	}
	// Conversational continuity - Korean
	if !shouldForceMemoryToolCall("지난번에 말한 요리법 알려줘") {
		t.Fatalf("expected korean continuity pattern to be true")
	}
	if !shouldForceMemoryToolCall("그거 더 알려줘") {
		t.Fatalf("expected korean continuity '그거' to be true")
	}
	if !shouldForceMemoryToolCall("아까 얘기했던 거") {
		t.Fatalf("expected korean continuity '아까' to be true")
	}
	// Conversational continuity - English
	if !shouldForceMemoryToolCall("continue where we left off") {
		t.Fatalf("expected english continuity 'continue where' to be true")
	}
	if !shouldForceMemoryToolCall("tell me more about that thing") {
		t.Fatalf("expected english continuity 'more about' to be true")
	}
	if !shouldForceMemoryToolCall("you mentioned something about cooking") {
		t.Fatalf("expected english continuity 'you mentioned' to be true")
	}
	// Negative case
	if shouldForceMemoryToolCall("what's the weather today") {
		t.Fatalf("expected non-memory query to be false")
	}
}

func readLatestDailyLog(t *testing.T, root string) (string, []byte) {
	t.Helper()
	dir := filepath.Join(root, "memory")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read memory dir: %v", err)
	}
	latestName := ""
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".md") {
			continue
		}
		if latestName == "" || name > latestName {
			latestName = name
		}
	}
	if latestName == "" {
		t.Fatalf("no daily log file found in %s", dir)
	}
	path := filepath.Join(dir, latestName)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read daily log %s: %v", path, err)
	}
	return path, data
}

// TestChatAPI_TasksToolEmitsTasksChangedEvent verifies that calling the
// tasks aggregator over a chat turn produces a tasks_changed SSE event so
// the console can keep its pulse-bar Tasks badge live without polling.
func TestChatAPI_TasksToolEmitsTasksChangedEvent(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}

	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)

	mockClient := &mockLLMClient{
		responses: []llm.ChatResponse{
			{
				Message: llm.ChatMessage{
					Role: "assistant",
					ToolCalls: []llm.ToolCall{
						{
							ID:        "call_plan",
							Name:      "tasks",
							Arguments: `{"action":"plan_set","goal":"ship feature X"}`,
						},
					},
				},
			},
			{
				Message: llm.ChatMessage{
					Role: "assistant",
					ToolCalls: []llm.ToolCall{
						{
							ID:        "call_add",
							Name:      "tasks",
							Arguments: `{"action":"add","title":"step 1"}`,
						},
					},
				},
			},
			{
				Message: llm.ChatMessage{
					Role:    "assistant",
					Content: "Plan ready.",
				},
			},
		},
	}

	handler := newChatAPIHandler(root, store, mockClient, logger)

	reqBody := `{"message":"build feature X in 3 steps"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%q", rec.Code, rec.Body.String())
	}

	body := rec.Body.String()
	if !strings.Contains(body, `"type":"tasks_changed"`) {
		t.Fatalf("expected tasks_changed event after tasks tool call, got %q", body)
	}
	// After plan_set + add, the latest tasks_changed should report
	// total=1 with one pending task. Use a substring assertion that's
	// resilient to other JSON key ordering.
	if !strings.Contains(body, `"task_total":1`) {
		t.Fatalf("expected tasks_changed payload with task_total=1, got %q", body)
	}
	if !strings.Contains(body, `"task_pending":1`) {
		t.Fatalf("expected tasks_changed payload with task_pending=1, got %q", body)
	}
	if !strings.Contains(body, `"plan_goal":"ship feature X"`) {
		t.Fatalf("expected tasks_changed payload with plan_goal, got %q", body)
	}
}

// TestSessionAPI_TasksPOSTInvokesAggregator drives the plan state machine
// directly through the new POST endpoint — the path the TasksPanel uses
// when the user clicks Approve / Discard / Save edits. Mirrors what the
// LLM gets from the registered tool, but bypasses the chat loop.
func TestSessionAPI_TasksPOSTInvokesAggregator(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatalf("ensure workspace: %v", err)
	}
	logger := zerolog.New(io.Discard)
	store := session.NewStore(root)
	sess, err := store.EnsureMain()
	if err != nil {
		t.Fatalf("ensure main session: %v", err)
	}
	handler := newSessionAPIHandler(store, logger)

	post := func(t *testing.T, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/v1/admin/sessions/"+sess.ID+"/tasks", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Tars-Debug-Auth-Role", "admin")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// 1. plan_set lands the plan in drafting state.
	rec := post(t, `{"action":"plan_set","goal":"ship feature X"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("plan_set: expected 200, got %d body=%q", rec.Code, rec.Body.String())
	}
	st, _ := store.GetTasks(sess.ID)
	if st.Plan == nil || st.Plan.Status != session.PlanStatusDrafting {
		t.Fatalf("expected drafting after plan_set, got %+v", st.Plan)
	}

	// 2. propose flips drafting → proposed.
	rec = post(t, `{"action":"plan_propose"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("plan_propose: expected 200, got %d body=%q", rec.Code, rec.Body.String())
	}
	st, _ = store.GetTasks(sess.ID)
	if st.Plan.Status != session.PlanStatusProposed {
		t.Fatalf("expected proposed, got %q", st.Plan.Status)
	}

	// 3. approve flips proposed → executing.
	rec = post(t, `{"action":"plan_approve"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("plan_approve: expected 200, got %d body=%q", rec.Code, rec.Body.String())
	}
	st, _ = store.GetTasks(sess.ID)
	if st.Plan.Status != session.PlanStatusExecuting {
		t.Fatalf("expected executing, got %q", st.Plan.Status)
	}

	// 4. invalid transitions surface as 400 with the tool's own error text.
	rec = post(t, `{"action":"plan_propose"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("plan_propose from executing should 400, got %d body=%q", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "cannot transition") {
		t.Fatalf("expected transition error, got %q", rec.Body.String())
	}
}

// A server with no log.level runs at info, the documented default. It used
// to run at debug and log every request and LLM payload.
func TestParseLogLevelDefaultsToInfo(t *testing.T) {
	for raw, want := range map[string]zerolog.Level{
		"":        zerolog.InfoLevel,
		"  ":      zerolog.InfoLevel,
		"verbose": zerolog.InfoLevel,
		"DEBUG":   zerolog.DebugLevel,
		"trace":   zerolog.TraceLevel,
		"warning": zerolog.WarnLevel,
		"error":   zerolog.ErrorLevel,
	} {
		if got := parseLogLevel(raw); got != want {
			t.Fatalf("parseLogLevel(%q) = %s, want %s", raw, got, want)
		}
	}
	// --verbose still asks for debug.
	warn := config.Config{}
	warn.LogLevel = "warn"
	if cfg := buildLoggerConfig(&options{Verbose: true}, warn); cfg.Level != "debug" {
		t.Fatalf("--verbose should force debug, got %q", cfg.Level)
	}
}

// A server running without an engine says so, whether or not anything is
// set up: the focus setup screen tells "choose an AI" (needs_setup) from
// "the AI you chose cannot start" by it.
func TestHealthzAPI_SetupOnly(t *testing.T) {
	for _, tc := range []struct {
		name      string
		setupOnly bool
	}{{"setup-only mux", true}, {"full server", false}} {
		t.Run(tc.name, func(t *testing.T) {
			handler := newHealthzAPIHandler(time.Now, nil, func() bool { return false }, nil, nil, nil, tc.setupOnly)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/healthz", nil))
			var payload map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
				t.Fatalf("decode healthz response: %v", err)
			}
			got, present := payload["setup_only"]
			if tc.setupOnly && got != true {
				t.Fatalf("setup_only = %v, want true", got)
			}
			if !tc.setupOnly && present {
				t.Fatalf("a full server sent setup_only = %v", got)
			}
		})
	}
}

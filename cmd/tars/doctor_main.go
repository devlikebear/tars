package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/llm"
	"github.com/devlikebear/tars/internal/localembed"
	"github.com/devlikebear/tars/internal/memory"
	"github.com/spf13/cobra"
)

type doctorOptions struct {
	workspaceDir string
	configPath   string
	fix          bool
}

type doctorCheck struct {
	name   string
	status string
	detail string
}

type doctorReport struct {
	checks []doctorCheck
	hints  []string
}

var doctorRunner = runDoctorCommand

func defaultDoctorOptions() doctorOptions {
	return doctorOptions{
		workspaceDir: defaultWorkspaceDir(),
	}
}

func newDoctorCommand(stdout, stderr io.Writer) *cobra.Command {
	opts := defaultDoctorOptions()
	cmd := &cobra.Command{
		Use:          "doctor",
		Short:        "Check starter config, workspace, and BYOK readiness",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return doctorRunner(cmd.Context(), opts, stdout, stderr)
		},
	}
	cmd.Flags().StringVar(&opts.workspaceDir, "workspace-dir", opts.workspaceDir, "workspace directory")
	cmd.Flags().StringVar(&opts.configPath, "config", "", "config file path")
	cmd.Flags().BoolVar(&opts.fix, "fix", false, "create missing starter config and workspace files")
	return cmd
}

func runDoctorCommand(_ context.Context, opts doctorOptions, stdout, _ io.Writer) error {
	report, err := buildDoctorReport(opts)
	// Not part of buildDoctorReport: `tars service install` runs that as its
	// gate, and the plist it is about to replace must not block it.
	checkDoctorServiceBinary(&report)
	renderDoctorReport(stdout, report)
	return err
}

func buildDoctorReport(opts doctorOptions) (doctorReport, error) {
	report := doctorReport{}

	workspaceAbs, err := resolveWorkspaceDir(opts.workspaceDir)
	if err != nil {
		report.add("fail", "workspace", fmt.Sprintf("resolve workspace dir: %v", err))
		return report, fmt.Errorf("doctor found %d failing checks", report.failureCount())
	}
	configPath, err := resolveConfigPath(opts.configPath, workspaceAbs)
	if err != nil {
		report.add("fail", "config file", fmt.Sprintf("resolve config path: %v", err))
		return report, fmt.Errorf("doctor found %d failing checks", report.failureCount())
	}

	configExists, statErr := pathExists(configPath)
	switch {
	case statErr != nil:
		report.add("fail", "config file", fmt.Sprintf("stat %s: %v", configPath, statErr))
	case configExists:
		report.add("ok", "config file", configPath)
	case opts.fix:
		if err := writeStarterConfigFile(workspaceAbs, configPath); err != nil {
			report.add("fail", "config file", err.Error())
			return report, fmt.Errorf("doctor found %d failing checks", report.failureCount())
		}
		report.add("fixed", "config file", fmt.Sprintf("created starter config at %s", configPath))
	default:
		report.add("fail", "config file", fmt.Sprintf("missing: %s", configPath))
		report.addHint("run `tars doctor --fix` to create starter files")
	}

	cfg, cfgLoaded := config.Config{}, false
	if report.lastStatusFor("config file") != "fail" {
		cfg, err = config.Load(configPath)
		if err != nil {
			report.add("fail", "config load", err.Error())
		} else {
			cfgLoaded = true
			report.add("ok", "config load", fmt.Sprintf("loaded %s", configPath))
		}
	}

	runtimeWorkspaceAbs := workspaceAbs
	bundledPluginsDir := defaultStarterBundledPluginsDir()
	if cfgLoaded {
		runtimeWorkspaceAbs, err = resolveWorkspaceDir(cfg.WorkspaceDir)
		if err != nil {
			report.add("fail", "workspace", fmt.Sprintf("resolve workspace_dir from config: %v", err))
		}
		bundledPluginsDir = strings.TrimSpace(firstNonEmpty(cfg.PluginsBundledDir, bundledPluginsDir))
	}

	if report.lastStatusFor("workspace") != "fail" {
		missing := missingWorkspacePaths(runtimeWorkspaceAbs, bundledPluginsDir)
		switch {
		case len(missing) == 0:
			report.add("ok", "workspace", runtimeWorkspaceAbs)
		case opts.fix:
			if err := ensureStarterWorkspaceLayout(runtimeWorkspaceAbs, bundledPluginsDir); err != nil {
				report.add("fail", "workspace", err.Error())
			} else {
				report.add("fixed", "workspace", fmt.Sprintf("created starter workspace files at %s", runtimeWorkspaceAbs))
			}
		default:
			report.add("fail", "workspace", fmt.Sprintf("missing starter paths in %s: %s", runtimeWorkspaceAbs, strings.Join(missing, ", ")))
			report.addHint("run `tars doctor --fix` to create missing workspace files")
		}
	}

	if cfgLoaded {
		checkDoctorLegacyKeys(&report, configPath)
		checkDoctorAPIAuth(&report, cfg)
		checkDoctorAgentRuntimeAgents(&report, cfg)
		checkDoctorLLMCredentials(&report, cfg, configPath)
		checkDoctorLLMRuntime(&report, cfg)
		checkDoctorLLMPayloadLogging(&report, cfg)
		checkDoctorCodex(&report, cfg)
		checkDoctorSemanticMemory(&report, cfg, configPath)
		checkDoctorDevMemory(&report, cfg)
		checkDoctorEmbodiment(&report, cfg)
		checkDoctorInitiative(&report, cfg)
		checkDoctorComputerUse(&report, cfg)
		checkDoctorExecSandbox(&report, cfg)
		checkDoctorPhonePreview(&report, cfg)
	}

	if report.failureCount() > 0 {
		return report, fmt.Errorf("doctor found %d failing checks", report.failureCount())
	}
	return report, nil
}

func checkDoctorLegacyKeys(report *doctorReport, configPath string) {
	warnings := config.DetectLegacyKeys(configPath)
	if len(warnings) == 0 {
		return
	}
	report.add("warn", "legacy config keys", config.FormatLegacyKeyWarnings(warnings))
	report.addHint("update your config to the current schema; see config/default.yaml for reference")
}

func checkDoctorAPIAuth(report *doctorReport, cfg config.Config) {
	mode := strings.TrimSpace(strings.ToLower(cfg.APIAuthMode))
	switch mode {
	case "off", "external-required":
		if !cfg.APIAllowInsecureLocalAuth {
			report.add("fail", "api auth", fmt.Sprintf("api_auth_mode=%s requires api_allow_insecure_local_auth=true", mode))
			report.addHint("set `api_allow_insecure_local_auth: true` only for explicit localhost-only development")
			return
		}
		report.add("warn", "api auth", fmt.Sprintf("api_auth_mode=%s is localhost-only and should not be exposed publicly", mode))
	default:
		report.add("ok", "api auth", fmt.Sprintf("api_auth_mode=%s", firstNonEmpty(mode, "required")))
	}
}

func checkDoctorLLMCredentials(report *doctorReport, cfg config.Config, configPath string) {
	resolved, err := config.ResolveAllLLMTiers(&cfg)
	if err != nil {
		report.add("fail", "llm credentials", fmt.Sprintf("resolve llm tiers: %v", err))
		report.addHint("define llm_providers and llm_tiers in your config — see the llm section of config/tars.config.example.yaml for the schema")
		return
	}
	if len(resolved) == 0 {
		report.add("fail", "llm credentials", "no tiers configured in llm_tiers")
		report.addHint("add heavy/standard/light entries under llm_tiers — see config/default.yaml for a template")
		return
	}

	// Check each resolved tier for credential presence per its auth mode.
	var missing []string
	for _, r := range resolved {
		if r.AuthMode != "api-key" {
			// oauth/cli modes don't require an api_key in config.
			continue
		}
		if strings.TrimSpace(r.APIKey) == "" {
			missing = append(missing, fmt.Sprintf("%s→%s/%s", r.Tier, r.ProviderAlias, r.Kind))
		}
	}

	if len(missing) > 0 {
		report.add("fail", "llm credentials", fmt.Sprintf("missing api_key for tiers: %s", strings.Join(missing, ", ")))
		// Use the Kind of the first missing tier for the hint text.
		firstKind := ""
		for _, r := range resolved {
			if r.AuthMode == "api-key" && strings.TrimSpace(r.APIKey) == "" {
				firstKind = r.Kind
				break
			}
		}
		report.addHint(llmCredentialHint(firstKind, configPath))
		return
	}

	// Summary: list each tier's kind/auth/model.
	parts := make([]string, 0, len(resolved))
	for _, tierName := range []string{"heavy", "standard", "light"} {
		r, ok := resolved[tierName]
		if !ok {
			continue
		}
		part := fmt.Sprintf("%s=%s/%s(auth=%s)", r.Tier, r.Kind, r.Model, r.AuthMode)
		// Only when set: these are opt-in knobs, and printing "max=0" on
		// every tier would bury the tiers that actually carry one.
		if r.MaxTokens > 0 {
			part += fmt.Sprintf("[max=%d]", r.MaxTokens)
		}
		if len(r.BetaFeatures) > 0 {
			part += fmt.Sprintf("[beta=%s]", strings.Join(r.BetaFeatures, ","))
		}
		parts = append(parts, part)
	}
	report.add("ok", "llm credentials", strings.Join(parts, " "))
}

func checkDoctorAgentRuntimeAgents(report *doctorReport, cfg config.Config) {
	if !cfg.AgentRuntimeEnabled {
		return
	}
	defaultAgent := strings.TrimSpace(cfg.AgentRuntimeDefaultAgent)
	if defaultAgent == "" || strings.EqualFold(defaultAgent, "default") {
		report.add("ok", "agent runtime agents", "in-process default agent runtime agent available")
		return
	}

	enabled := map[string]config.AgentRuntimeAgent{}
	for _, agent := range cfg.AgentRuntimeAgents {
		if !agent.Enabled {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(agent.Name))
		if name == "" {
			continue
		}
		enabled[name] = agent
	}
	spec, ok := enabled[strings.ToLower(defaultAgent)]
	if !ok {
		report.add("fail", "agent runtime agents", fmt.Sprintf("agentruntime_default_agent=%q is not registered as an enabled agent runtime agent", defaultAgent))
		report.addHint("clear `agentruntime_default_agent` to use the in-process default agent, or register the named agent runtime agent")
		return
	}
	if detail := validateDoctorAgentRuntimeAgent(cfg.WorkspaceDir, spec); detail != "" {
		report.add("fail", "agent runtime agents", detail)
		report.addHint("fix the missing agent runtime command/path, or clear `agentruntime_default_agent` to fall back to the in-process default agent")
		return
	}
	report.add("ok", "agent runtime agents", fmt.Sprintf("agentruntime_default_agent=%s", defaultAgent))
}

func checkDoctorLLMRuntime(report *doctorReport, cfg config.Config) {
	// Only check runtime for provider pool entries that actually need an
	// external binary. Currently this is just claude-code-cli.
	needsClaudeCLI := false
	for _, p := range cfg.LLMProviders {
		if strings.TrimSpace(strings.ToLower(p.Kind)) == "claude-code-cli" {
			needsClaudeCLI = true
			break
		}
	}
	if !needsClaudeCLI {
		return
	}
	path, err := llm.FindClaudeCodeCLIPath()
	if err != nil {
		report.add("fail", "llm runtime", err.Error())
		report.addHint("install Claude Code or set `CLAUDE_CODE_CLI_PATH` to the local `claude` binary")
		return
	}
	authMode, authDetail := detectClaudeCodeAuthMode()
	report.add("ok", "llm runtime", fmt.Sprintf("claude-code-cli=%s auth=%s%s", path, authMode, authDetail))
}

// detectClaudeCodeAuthMode returns a coarse identification of how the local
// claude binary will authenticate against Anthropic. Returns:
//
//   - "api_key" + " (env:VARNAME)" detail when ANTHROPIC_API_KEY (or one of
//     its known aliases) is present — calls bypass subscription quota
//   - "subscription" + "" detail when no api key is in scope — calls draw
//     from the user's Pro/Max plan usage limits
//
// Anthropic announced on 2026-05-13 that claude -p / Agent SDK usage on
// subscription plans would move onto a separate monthly credit from
// 2026-06-15, then paused that change on the day it was due to take effect.
// Subscription usage limits remain the single bucket; they said they would
// give advance notice before any revised plan lands. Do not reintroduce
// credit-bucket messaging here until such a change actually ships.
//
// This is an inference, not a guarantee — claude itself decides per-call
// which auth path to take. We deliberately do not exec `claude config get`
// here: that would block doctor on a child process and surface UX issues if
// the binary prompts for input.
func detectClaudeCodeAuthMode() (mode string, detail string) {
	for _, v := range []string{"ANTHROPIC_API_KEY", "CLAUDE_API_KEY"} {
		if strings.TrimSpace(os.Getenv(v)) != "" {
			return "api_key", fmt.Sprintf(" (env:%s)", v)
		}
	}
	return "subscription", ""
}

func checkDoctorSemanticMemory(report *doctorReport, cfg config.Config, configPath string) {
	semanticCfg := memory.SemanticConfig{
		Enabled:         cfg.MemorySemanticEnabled,
		EmbedProvider:   cfg.MemoryEmbedProvider,
		EmbedBaseURL:    cfg.MemoryEmbedBaseURL,
		EmbedAPIKey:     cfg.MemoryEmbedAPIKey,
		EmbedModel:      cfg.MemoryEmbedModel,
		EmbedDimensions: cfg.MemoryEmbedDimensions,
	}
	if !semanticCfg.Enabled {
		report.add("ok", "semantic memory", "disabled")
		return
	}
	if err := memory.ValidateSemanticConfig(semanticCfg); err != nil {
		report.add("fail", "semantic memory", err.Error())
		report.addHint(fmt.Sprintf(
			"set `memory_embed_provider` to one of [%s], or disable semantic memory in %s",
			strings.Join(memory.SupportedEmbedProviders(), ", "),
			configPath,
		))
		return
	}
	if memory.NormalizeEmbedProvider(semanticCfg.EmbedProvider) == "local" {
		checkDoctorLocalEmbed(report, cfg)
		return
	}
	report.add("ok", "semantic memory", fmt.Sprintf("provider=%s model=%s", semanticCfg.EmbedProvider, semanticCfg.EmbedModel))
}

// checkDoctorLocalEmbed reports the embedding sidecar TARS runs for
// provider local: whether its model is installed and whether it answers.
func checkDoctorLocalEmbed(report *doctorReport, cfg config.Config) {
	mgr, err := embedManagerFactory(localembed.OptionsForConfig(cfg))
	if err != nil {
		report.add("fail", "semantic memory", err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	st := mgr.Status(ctx)
	if !st.EnvReady || !st.ModelInstalled {
		report.add("warn", "semantic memory", fmt.Sprintf("provider=local model=%s is not installed; recall uses keywords only", st.Model))
		report.addHint("run `tars embed install` to download the local embedding model, or `tars embed disable`")
		return
	}
	running := "not running (starts with `tars serve`)"
	if st.Running {
		running = "running"
	}
	report.add("ok", "semantic memory", fmt.Sprintf("provider=local model=%s installed (%s), %s", st.Model, humanBytes(st.ModelBytes), running))
}

func checkDoctorEmbodiment(report *doctorReport, cfg config.Config) {
	names := enabledEmbodimentProviderNames(cfg.Embodiment)
	if !cfg.Embodiment.Enabled || len(names) == 0 {
		report.add("ok", "embodiment", "disabled")
		return
	}
	report.add("ok", "embodiment", fmt.Sprintf("enabled (providers: %s)", strings.Join(names, ", ")))
}

func enabledEmbodimentProviderNames(cfg config.EmbodimentConfig) []string {
	names := make([]string, 0, len(cfg.Providers))
	seen := map[string]struct{}{}
	for _, provider := range cfg.Providers {
		if !provider.Enabled {
			continue
		}
		name := strings.TrimSpace(provider.Name)
		if name == "" {
			continue
		}
		if _, exists := seen[name]; exists {
			continue
		}
		seen[name] = struct{}{}
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func llmCredentialHint(provider, configPath string) string {
	switch provider {
	case "openai":
		return fmt.Sprintf("export OPENAI_API_KEY='your-api-key' or set api_key in the provider entry under llm_providers in %s", configPath)
	case "anthropic":
		return fmt.Sprintf("export ANTHROPIC_API_KEY='your-api-key' or set api_key in the provider entry under llm_providers in %s", configPath)
	case "gemini", "gemini-native":
		return fmt.Sprintf("export GEMINI_API_KEY='your-api-key' or set api_key in the provider entry under llm_providers in %s", configPath)
	case "openai-codex":
		return fmt.Sprintf("set auth_mode: oauth in the provider entry under llm_providers, or configure OPENAI_CODEX_OAUTH_TOKEN in %s", configPath)
	case "claude-code-cli":
		return fmt.Sprintf("install Claude Code or set CLAUDE_CODE_CLI_PATH; no api key is required in %s", configPath)
	default:
		return fmt.Sprintf("set api_key in the provider entry under llm_providers in %s", configPath)
	}
}

func validateDoctorAgentRuntimeAgent(workspaceDir string, spec config.AgentRuntimeAgent) string {
	name := strings.TrimSpace(spec.Name)
	command := strings.TrimSpace(os.ExpandEnv(spec.Command))
	if name == "" || command == "" {
		return fmt.Sprintf("agent runtime agent %q is missing a command", name)
	}
	workDir := strings.TrimSpace(os.ExpandEnv(spec.WorkingDir))
	if workDir == "" {
		workDir = strings.TrimSpace(workspaceDir)
	} else if !filepath.IsAbs(workDir) && strings.TrimSpace(workspaceDir) != "" {
		workDir = filepath.Join(strings.TrimSpace(workspaceDir), workDir)
	}
	if detail := validateDoctorCommandPath(command, workDir, name); detail != "" {
		return detail
	}
	for _, rawArg := range spec.Args {
		arg := strings.TrimSpace(os.ExpandEnv(rawArg))
		if arg == "" {
			continue
		}
		if !doctorLooksLikeLocalPath(arg) {
			continue
		}
		path := arg
		if !filepath.IsAbs(path) {
			path = filepath.Join(workDir, path)
		}
		if _, err := os.Stat(path); err != nil {
			return fmt.Sprintf("agent runtime agent %q references missing path %s", name, path)
		}
	}
	return ""
}

func validateDoctorCommandPath(command, workDir, agentName string) string {
	if doctorLooksLikeLocalPath(command) {
		path := command
		if !filepath.IsAbs(path) {
			path = filepath.Join(workDir, path)
		}
		if _, err := os.Stat(path); err != nil {
			return fmt.Sprintf("agent runtime agent %q command not found: %s", agentName, path)
		}
		return ""
	}
	if _, err := exec.LookPath(command); err != nil {
		return fmt.Sprintf("agent runtime agent %q command %q is not available on PATH", agentName, command)
	}
	return ""
}

func doctorLooksLikeLocalPath(value string) bool {
	value = strings.TrimSpace(value)
	return filepath.IsAbs(value) || strings.HasPrefix(value, "./") || strings.HasPrefix(value, "../")
}

func missingWorkspacePaths(root string, bundledPluginsDir string) []string {
	required := []string{
		filepath.Join(root, "memory"),
		filepath.Join(root, "memory", "raw"),
		filepath.Join(root, "_shared"),
		filepath.Join(root, "MEMORY.md"),
		filepath.Join(root, "AGENTS.md"),
	}
	required = append(required, bundledWorkspacePluginManifestPaths(root, bundledPluginsDir)...)
	missing := make([]string, 0)
	for _, path := range required {
		exists, err := pathExists(path)
		if err != nil || !exists {
			missing = append(missing, path)
		}
	}
	return missing
}

func pathExists(path string) (bool, error) {
	_, err := os.Stat(path)
	if err == nil {
		return true, nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, err
}

func renderDoctorReport(stdout io.Writer, report doctorReport) {
	summary := "PASS"
	if report.failureCount() > 0 {
		summary = "FAIL"
	}
	_, _ = fmt.Fprintf(stdout, "doctor: %s\n", summary)
	for _, check := range report.checks {
		_, _ = fmt.Fprintf(stdout, "[%s] %s: %s\n", check.status, check.name, check.detail)
	}
	if len(report.hints) > 0 {
		_, _ = fmt.Fprintln(stdout, "")
		_, _ = fmt.Fprintln(stdout, "Next:")
		for _, hint := range uniqueStrings(report.hints) {
			_, _ = fmt.Fprintf(stdout, "- %s\n", hint)
		}
	}
}

func uniqueStrings(values []string) []string {
	seen := map[string]struct{}{}
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func (r *doctorReport) add(status, name, detail string) {
	r.checks = append(r.checks, doctorCheck{
		name:   name,
		status: status,
		detail: strings.TrimSpace(detail),
	})
}

func (r *doctorReport) addHint(hint string) {
	r.hints = append(r.hints, strings.TrimSpace(hint))
}

func (r doctorReport) failureCount() int {
	count := 0
	for _, check := range r.checks {
		if check.status == "fail" {
			count++
		}
	}
	return count
}

func (r doctorReport) lastStatusFor(name string) string {
	for i := len(r.checks) - 1; i >= 0; i-- {
		if r.checks[i].name == name {
			return r.checks[i].status
		}
	}
	return ""
}

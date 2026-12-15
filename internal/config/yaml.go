package config

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

var configYAMLRootAliases = map[string][]string{
	"automation": {},
	"extensions": {},
	"runtime":    {},
}

var configYAMLPathAliases = map[string]string{
	// The focus role defaults nest under engine_defaults.
	"focus.engine_defaults.dev":  "focus_engine_dev",
	"focus.engine_defaults.chat": "focus_engine_chat",
	// The claude_code_cli keys carry no llm_ prefix, so the documented nested
	// path does not resolve by joining its segments.
	"llm.claude_code_cli.permission_mode":     "claude_code_cli_permission_mode",
	"llm.claude_code_cli.tars_tools":          "claude_code_cli_tars_tools",
	"llm.claude_code_cli.inherit_mcp":         "claude_code_cli_inherit_mcp",
	"llm.claude_code_cli.file_edit_hook":      "claude_code_cli_file_edit_hook",
	"initiative.thresholds.quiet_requested":   "initiative_threshold_quiet_requested",
	"initiative.thresholds.user_strained":     "initiative_threshold_user_strained",
	"initiative.thresholds.special_day":       "initiative_threshold_special_day",
	"api.dashboard.auth_mode":                 "dashboard_auth_mode",
	"channels.telegram.bot_token":             "telegram_bot_token",
	"dashboard.auth_mode":                     "dashboard_auth_mode",
	"agentruntime.agents.catalog":             "agentruntime_agents_json",
	"agentruntime.agents.list":                "agentruntime_agents_json",
	"telegram.bot_token":                      "telegram_bot_token",
	"usage.limits.daily_usd":                  "usage_limit_daily_usd",
	"usage.limits.daily_tokens":               "usage_daily_token_budget",
	"usage.limits.mode":                       "usage_limit_mode",
	"usage.limits.monthly_usd":                "usage_limit_monthly_usd",
	"usage.limits.weekly_usd":                 "usage_limit_weekly_usd",
	"usage.price_overrides":                   "usage_price_overrides_json",
	"work_ledger.scheduler.enabled":           "work_scheduler_enabled",
	"work_ledger.scheduler.heartbeat_seconds": "work_scheduler_heartbeat_seconds",
	"work_ledger.scheduler.lease_seconds":     "work_scheduler_lease_seconds",
	"work_ledger.scheduler.max_workers":       "work_scheduler_max_workers",
	"work_ledger.scheduler.poll_milliseconds": "work_scheduler_poll_milliseconds",
}

func loadYAML(path string) (Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("open config file %q: %w", path, err)
	}

	parsed := map[string]any{}
	if err := yaml.Unmarshal(raw, &parsed); err != nil {
		return Config{}, fmt.Errorf("parse config file %q: %w", path, err)
	}

	flattened := flattenConfigYAML(parsed)
	cfg := newYAMLConfigScratch()
	for _, key := range sortedConfigYAMLKeys(flattened) {
		value := yamlValueString(flattened[key])
		if field, ok := configInputFieldByYAMLKey(key); ok {
			field.apply(&cfg, value)
		}
	}
	return cfg, nil
}

func newYAMLConfigScratch() Config {
	return Config{
		RuntimeConfig: RuntimeConfig{
			StyleDirectnessDefault: -1,
			StyleHumorDefault:      -1,
			StyleCautionDefault:    -1,
			StyleAutonomyDefault:   -1,
		},
	}
}

func flattenConfigYAML(parsed map[string]any) map[string]any {
	flattened := map[string]any{}
	explicit := map[string]struct{}{}
	leafTopLevel := map[string]struct{}{}

	for _, key := range sortedConfigYAMLKeys(parsed) {
		normalized := normalizeConfigYAMLPathSegment(key)
		resolved, ok := resolveConfigYAMLPath([]string{normalized}, parsed[key])
		if !ok {
			continue
		}
		flattened[resolved] = parsed[key]
		explicit[resolved] = struct{}{}
		leafTopLevel[normalized] = struct{}{}
	}

	for _, key := range sortedConfigYAMLKeys(parsed) {
		normalized := normalizeConfigYAMLPathSegment(key)
		if _, ok := leafTopLevel[normalized]; ok {
			continue
		}
		walkNestedConfigYAML(flattened, explicit, []string{normalized}, parsed[key])
	}

	return flattened
}

func walkNestedConfigYAML(dst map[string]any, explicit map[string]struct{}, path []string, raw any) {
	if resolved, ok := resolveConfigYAMLPath(path, raw); ok {
		if _, taken := explicit[resolved]; taken {
			return
		}
		if _, taken := dst[resolved]; taken {
			return
		}
		dst[resolved] = raw
		return
	}

	childMap, ok := raw.(map[string]any)
	if !ok {
		return
	}
	for _, key := range sortedConfigYAMLKeys(childMap) {
		walkNestedConfigYAML(dst, explicit, append(path, normalizeConfigYAMLPathSegment(key)), childMap[key])
	}
}

func resolveConfigYAMLPath(path []string, raw any) (string, bool) {
	if len(path) == 0 {
		return "", false
	}

	dotPath := strings.Join(path, ".")
	if alias, ok := configYAMLPathAliases[dotPath]; ok {
		return alias, true
	}

	parts := append([]string(nil), path...)
	if alias, ok := configYAMLRootAliases[parts[0]]; ok {
		parts = append(append([]string(nil), alias...), parts[1:]...)
	}
	if len(parts) == 0 {
		return "", false
	}

	candidate := strings.Join(parts, "_")
	if _, ok := configInputFieldByYAMLKey(candidate); ok {
		return candidate, true
	}
	if isConfigYAMLSequence(raw) {
		jsonCandidate := candidate + "_json"
		if _, ok := configInputFieldByYAMLKey(jsonCandidate); ok {
			return jsonCandidate, true
		}
	}
	return "", false
}

func sortedConfigYAMLKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func normalizeConfigYAMLPathSegment(raw string) string {
	return strings.TrimSpace(strings.ToLower(raw))
}

func isConfigYAMLSequence(raw any) bool {
	switch raw.(type) {
	case []any:
		return true
	default:
		return false
	}
}

func yamlValueString(raw any) string {
	switch value := raw.(type) {
	case nil:
		return ""
	case string:
		return os.ExpandEnv(strings.TrimSpace(value))
	case bool, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		return strings.TrimSpace(fmt.Sprint(value))
	default:
		encoded, err := json.Marshal(value)
		if err != nil {
			return strings.TrimSpace(fmt.Sprint(value))
		}
		return strings.TrimSpace(string(encoded))
	}
}

package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestDevMemoryConfig(t *testing.T) {
	tests := []struct {
		name  string
		yaml  string
		check func(t *testing.T, cfg Config)
	}{
		{
			name: "off by default, both sources on, 14 days",
			yaml: "log_level: info\n",
			check: func(t *testing.T, cfg Config) {
				if cfg.DevMemoryEnabled || !cfg.DevMemoryClaudeCode || !cfg.DevMemoryCodex || len(cfg.DevMemoryRepos) != 0 || cfg.DevMemoryBackfillDays != 14 || cfg.DevMemoryDailyCalls != 40 || cfg.DevMemoryConfirmSessions != 2 {
					t.Fatalf("defaults = %+v", cfg.MemoryConfig)
				}
			},
		},
		{
			name: "nested yaml sets every field and an explicit false wins",
			yaml: "dev_memory:\n  enabled: true\n  sources:\n    claude_code: false\n    codex: true\n  repos:\n    - /srv/app\n    - /srv/lib\n  backfill_days: 30\n  daily_calls: 12\n  confirm_sessions: 3\n",
			check: func(t *testing.T, cfg Config) {
				if !cfg.DevMemoryEnabled || cfg.DevMemoryClaudeCode || !cfg.DevMemoryCodex || cfg.DevMemoryBackfillDays != 30 || cfg.DevMemoryDailyCalls != 12 || cfg.DevMemoryConfirmSessions != 3 {
					t.Fatalf("config = %+v", cfg.MemoryConfig)
				}
				if !reflect.DeepEqual(cfg.DevMemoryRepos, []string{"/srv/app", "/srv/lib"}) {
					t.Fatalf("repos = %v", cfg.DevMemoryRepos)
				}
			},
		},
		{
			name: "codex off",
			yaml: "dev_memory:\n  sources:\n    codex: false\n",
			check: func(t *testing.T, cfg Config) {
				if !cfg.DevMemoryClaudeCode || cfg.DevMemoryCodex || cfg.DevMemoryGemini {
					t.Fatalf("config = %+v", cfg.MemoryConfig)
				}
			},
		},
		{
			name: "gemini is off unless set, even with memory on",
			yaml: "dev_memory:\n  enabled: true\n",
			check: func(t *testing.T, cfg Config) {
				if !cfg.DevMemoryEnabled || cfg.DevMemoryGemini {
					t.Fatalf("config = %+v", cfg.MemoryConfig)
				}
			},
		},
		{
			name: "gemini on",
			yaml: "dev_memory:\n  sources:\n    gemini: true\n",
			check: func(t *testing.T, cfg Config) {
				if !cfg.DevMemoryGemini || !cfg.DevMemoryClaudeCode || !cfg.DevMemoryCodex {
					t.Fatalf("config = %+v", cfg.MemoryConfig)
				}
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "tars.config.yaml")
			if err := os.WriteFile(path, []byte(tc.yaml), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg, err := Load(path)
			if err != nil {
				t.Fatal(err)
			}
			tc.check(t, cfg)
		})
	}
}

func TestDevMemoryDailyCallsEnvOverride(t *testing.T) {
	t.Setenv("TARS_DEV_MEMORY_DAILY_CALLS", "7")
	cfg, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DevMemoryDailyCalls != 7 {
		t.Fatalf("daily calls = %d", cfg.DevMemoryDailyCalls)
	}
}

func TestDevMemoryConfirmSessionsEnvOverride(t *testing.T) {
	t.Setenv("TARS_DEV_MEMORY_CONFIRM_SESSIONS", "4")
	cfg, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DevMemoryConfirmSessions != 4 {
		t.Fatalf("confirm sessions = %d", cfg.DevMemoryConfirmSessions)
	}
}

func TestDevMemoryRoleDefaultsToLight(t *testing.T) {
	cfg, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.LLMRoleDefaults["dev_memory"]; got != "light" {
		t.Fatalf("dev_memory role = %q", got)
	}
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("llm:\n  role_defaults:\n    dev_memory: standard\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if cfg, err = Load(path); err != nil {
		t.Fatal(err)
	}
	if got := cfg.LLMRoleDefaults["dev_memory"]; got != "standard" {
		t.Fatalf("mapped dev_memory role = %q", got)
	}
}

func TestDevMemoryConfigYAMLPaths(t *testing.T) {
	for key, want := range map[string]string{
		"dev_memory_enabled":             "dev_memory.enabled",
		"dev_memory_sources_claude_code": "dev_memory.sources.claude_code",
		"dev_memory_sources_codex":       "dev_memory.sources.codex",
		"dev_memory_sources_gemini":      "dev_memory.sources.gemini",
		"dev_memory_repos_json":          "dev_memory.repos",
		"dev_memory_backfill_days":       "dev_memory.backfill_days",
		"dev_memory_daily_calls":         "dev_memory.daily_calls",
		"dev_memory_confirm_sessions":    "dev_memory.confirm_sessions",
	} {
		if got := preferredYAMLPathForKey(key); got != want {
			t.Errorf("%s path = %q, want %q", key, got, want)
		}
	}
}

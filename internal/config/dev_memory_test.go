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
				if cfg.DevMemoryEnabled || !cfg.DevMemoryClaudeCode || !cfg.DevMemoryCodex || len(cfg.DevMemoryRepos) != 0 || cfg.DevMemoryBackfillDays != 14 {
					t.Fatalf("defaults = %+v", cfg.MemoryConfig)
				}
			},
		},
		{
			name: "nested yaml sets every field and an explicit false wins",
			yaml: "dev_memory:\n  enabled: true\n  sources:\n    claude_code: false\n    codex: true\n  repos:\n    - /srv/app\n    - /srv/lib\n  backfill_days: 30\n",
			check: func(t *testing.T, cfg Config) {
				if !cfg.DevMemoryEnabled || cfg.DevMemoryClaudeCode || !cfg.DevMemoryCodex || cfg.DevMemoryBackfillDays != 30 {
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
				if !cfg.DevMemoryClaudeCode || cfg.DevMemoryCodex {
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

func TestDevMemoryConfigYAMLPaths(t *testing.T) {
	for key, want := range map[string]string{
		"dev_memory_enabled":             "dev_memory.enabled",
		"dev_memory_sources_claude_code": "dev_memory.sources.claude_code",
		"dev_memory_sources_codex":       "dev_memory.sources.codex",
		"dev_memory_repos_json":          "dev_memory.repos",
		"dev_memory_backfill_days":       "dev_memory.backfill_days",
	} {
		if got := preferredYAMLPathForKey(key); got != want {
			t.Errorf("%s path = %q, want %q", key, got, want)
		}
	}
}

package config

import (
	"os"
	"path/filepath"
	"testing"
)

// clearPulseReflectionEnv keeps a developer's own PULSE_/REFLECTION_ env
// from deciding these tests.
func clearPulseReflectionEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"PULSE_ENABLED", "TARS_PULSE_ENABLED", "REFLECTION_ENABLED", "TARS_REFLECTION_ENABLED"} {
		t.Setenv(key, "")
	}
}

// Both default to true, and boolField's merge copied only true, so an
// explicit `enabled: false` in YAML was silently dropped — the console e2e
// server's config said pulse was off while pulse read the host's real disk.
func TestPulseAndReflectionEnabledHonorExplicitFalse(t *testing.T) {
	cases := []struct {
		name           string
		yaml           string
		wantPulse      bool
		wantReflection bool
	}{
		{"absent keys keep the defaults", "log_level: info\n", true, true},
		{"short form, as the console e2e config writes it", "pulse:\n  enabled: false\nreflection:\n  enabled: false\n", false, false},
		{"documented automation form", "automation:\n  pulse:\n    enabled: false\n  reflection:\n    enabled: false\n", false, false},
		{"flat keys", "pulse_enabled: false\nreflection_enabled: false\n", false, false},
		{"only pulse off", "automation:\n  pulse:\n    enabled: false\n", false, true},
		{"explicit true", "automation:\n  pulse:\n    enabled: true\n  reflection:\n    enabled: true\n", true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearPulseReflectionEnv(t)
			path := filepath.Join(t.TempDir(), "tars.config.yaml")
			if err := os.WriteFile(path, []byte(tc.yaml), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg, err := Load(path)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.PulseEnabled != tc.wantPulse || cfg.ReflectionEnabled != tc.wantReflection {
				t.Fatalf("pulse=%v reflection=%v, want %v %v", cfg.PulseEnabled, cfg.ReflectionEnabled, tc.wantPulse, tc.wantReflection)
			}
		})
	}
}

func TestPulseAndReflectionEnabledEnvStillWins(t *testing.T) {
	clearPulseReflectionEnv(t)
	path := filepath.Join(t.TempDir(), "tars.config.yaml")
	if err := os.WriteFile(path, []byte("pulse:\n  enabled: false\nreflection:\n  enabled: false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TARS_PULSE_ENABLED", "true")
	t.Setenv("TARS_REFLECTION_ENABLED", "true")
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.PulseEnabled || !cfg.ReflectionEnabled {
		t.Fatalf("env true must win over YAML false: pulse=%v reflection=%v", cfg.PulseEnabled, cfg.ReflectionEnabled)
	}

	clearPulseReflectionEnv(t)
	t.Setenv("TARS_PULSE_ENABLED", "false")
	t.Setenv("TARS_REFLECTION_ENABLED", "false")
	cfg, err = Load("")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PulseEnabled || cfg.ReflectionEnabled {
		t.Fatalf("env false must win over the default: pulse=%v reflection=%v", cfg.PulseEnabled, cfg.ReflectionEnabled)
	}
}

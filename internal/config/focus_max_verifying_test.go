package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFocusMaxVerifyingReadsYAMLAndEnv(t *testing.T) {
	t.Setenv("FOCUS_MAX_VERIFYING", "")
	t.Setenv("TARS_FOCUS_MAX_VERIFYING", "")
	cfg, err := Load("")
	if err != nil || cfg.FocusMaxVerifying != 0 {
		t.Fatalf("unset must stay 0 (the default 1 is ClampMaxVerifying's): %d %v", cfg.FocusMaxVerifying, err)
	}
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("focus:\n  max_verifying: 2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(path)
	if err != nil || cfg.FocusMaxVerifying != 2 {
		t.Fatalf("focus.max_verifying = %d %v, want 2", cfg.FocusMaxVerifying, err)
	}
	t.Setenv("TARS_FOCUS_MAX_VERIFYING", "3")
	cfg, err = Load(path)
	if err != nil || cfg.FocusMaxVerifying != 3 {
		t.Fatalf("env override = %d %v, want 3", cfg.FocusMaxVerifying, err)
	}
	if got := preferredYAMLPathForKey("focus_max_verifying"); got != "focus.max_verifying" {
		t.Fatalf("yaml path = %q", got)
	}
}

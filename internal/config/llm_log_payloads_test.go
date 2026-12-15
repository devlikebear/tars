package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLLMLogPayloadsOffUnlessTurnedOn(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.LLMLogPayloads {
		t.Fatal("payload logging must be off when the field is absent")
	}

	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("llm:\n  log_payloads: true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(path)
	if err != nil || !cfg.LLMLogPayloads {
		t.Fatalf("llm.log_payloads: true must turn it on: %v %v", cfg.LLMLogPayloads, err)
	}

	off := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(off, []byte("llm:\n  log_payloads: false\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TARS_LLM_LOG_PAYLOADS", "true")
	cfg, err = Load(off)
	if err != nil || !cfg.LLMLogPayloads {
		t.Fatalf("env override: %v %v", cfg.LLMLogPayloads, err)
	}
}

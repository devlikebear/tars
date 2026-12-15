package tarsserver

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/ops"
	"github.com/devlikebear/tars/internal/pulse"
	"github.com/rs/zerolog"
)

// consoleE2EAutomationStanza is what frontend/console/playwright.config.ts
// writes into the console e2e server's config. Keep the two in step.
const consoleE2EAutomationStanza = "pulse:\n  enabled: false\nreflection:\n  enabled: false\n"

// fakeDisk reports a fixed disk reading and counts how often it was read.
type fakeDisk struct {
	usedPercent float64
	reads       int
}

func (d *fakeDisk) Status(context.Context) (ops.Status, error) {
	d.reads++
	return ops.Status{DiskUsedPercent: d.usedPercent, DiskTotalBytes: 100, DiskFreeBytes: uint64(100 - d.usedPercent)}, nil
}

func loadAutomationConfig(t *testing.T, yaml string) config.Config {
	t.Helper()
	for _, key := range []string{"PULSE_ENABLED", "TARS_PULSE_ENABLED", "REFLECTION_ENABLED", "TARS_REFLECTION_ENABLED"} {
		t.Setenv(key, "")
	}
	path := filepath.Join(t.TempDir(), "tars.config.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// The console e2e server must never react to the host's disk: with its
// config, no pulse runtime (and so no scanner) exists to read the disk, even
// when the disk is fuller than the critical threshold.
func TestConsoleE2EConfigCannotRaiseDiskAlert(t *testing.T) {
	cfg := loadAutomationConfig(t, consoleE2EAutomationStanza)
	if cfg.PulseEnabled || cfg.ReflectionEnabled {
		t.Fatalf("e2e config must turn pulse and reflection off: pulse=%v reflection=%v", cfg.PulseEnabled, cfg.ReflectionEnabled)
	}
	workspace := t.TempDir()
	setup := buildPulseRuntime(pulseSetupInputs{Config: cfg, WorkspaceDir: workspace, Logger: zerolog.Nop()})
	if setup.Runtime != nil {
		t.Fatal("pulse runtime built from the e2e config; it would read the host's disk")
	}
	if setup.Handler == nil {
		t.Fatal("the pulse API handler must still exist so /v1/pulse/status answers")
	}
	reflectionSetup := buildReflectionRuntime(reflectionSetupInputs{Config: cfg, WorkspaceDir: workspace, Logger: zerolog.Nop()})
	if reflectionSetup.Runtime != nil {
		t.Fatal("reflection runtime built from the e2e config; it runs on the host's clock")
	}
}

// The contrast: the same defaults with pulse on do turn a 99% disk reading
// into a critical signal — what failed companion-events on a full disk.
func TestDefaultPulseThresholdsRaiseCriticalOnFullDisk(t *testing.T) {
	cfg := loadAutomationConfig(t, "log_level: info\n")
	if !cfg.PulseEnabled {
		t.Fatal("pulse must stay on by default")
	}
	disk := &fakeDisk{usedPercent: 99}
	scanner := pulse.NewScanner(pulse.ScannerSources{Ops: disk}, pulseThresholdsFromConfig(cfg))
	signals := scanner.Scan(context.Background())
	if disk.reads != 1 {
		t.Fatalf("disk read %d times, want 1", disk.reads)
	}
	if len(signals) != 1 || signals[0].Kind != pulse.SignalKindDiskUsage || signals[0].Severity != pulse.SeverityCritical {
		t.Fatalf("signals = %+v, want one critical disk_usage", signals)
	}
}

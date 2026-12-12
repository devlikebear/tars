package main

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/devmemory"
)

// stubDevMemoryRun swaps the extraction runner for one that reaches no
// model and counts its calls.
func stubDevMemoryRun(t *testing.T, rec devmemory.RunRecord, err error) *int {
	t.Helper()
	calls := 0
	prev := devMemoryRunOnce
	devMemoryRunOnce = func(context.Context, config.Config) (devmemory.RunRecord, error) {
		calls++
		return rec, err
	}
	t.Cleanup(func() { devMemoryRunOnce = prev })
	return &calls
}

func TestMemoryDevRunOnce(t *testing.T) {
	f := newDevMemoryCLIFixture(t)
	calls := stubDevMemoryRun(t, devmemory.RunRecord{At: time.Now(), Trigger: "manual", SessionsRead: 1, Calls: 1, NotesKept: 2}, nil)

	if _, err := runMemory(t, "dev", "run", "--config", f.config); err == nil || !strings.Contains(err.Error(), "--once") {
		t.Fatalf("without --once err = %v", err)
	}

	out, err := runMemory(t, "dev", "run", "--once", "--config", f.config)
	if err != nil || !strings.Contains(out, "is off") || *calls != 0 {
		t.Fatalf("off: out = %q err = %v calls = %d", out, err, *calls)
	}
	if _, err := os.Stat(devmemory.DirPath(f.workspace)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("an off run wrote the dev-memory folder: %v", err)
	}

	body := "workspace_dir: " + f.workspace + "\ndev_memory:\n  enabled: true\n  repos:\n    - " + f.repo + "\n"
	if err := os.WriteFile(f.config, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err = runMemory(t, "dev", "run", "--once", "--config", f.config)
	if err != nil || *calls != 1 || !strings.Contains(out, "1 sessions read, 1 calls (0 failed), 2 notes kept") || strings.Contains(out, "zebra-parser") {
		t.Fatalf("on: out = %q err = %v calls = %d", out, err, *calls)
	}

	devMemoryRunOnce = func(context.Context, config.Config) (devmemory.RunRecord, error) {
		return devmemory.RunRecord{}, devmemory.ErrBusy
	}
	if _, err := runMemory(t, "dev", "run", "--once", "--config", f.config); !errors.Is(err, devmemory.ErrBusy) {
		t.Fatalf("busy err = %v", err)
	}
	devMemoryRunOnce = func(context.Context, config.Config) (devmemory.RunRecord, error) {
		return devmemory.RunRecord{}, devmemory.ErrDisabled
	}
	if out, err := runMemory(t, "dev", "run", "--once", "--config", f.config); err != nil || !strings.Contains(out, "is off") {
		t.Fatalf("disabled: out = %q err = %v", out, err)
	}
}

func TestMemoryDevStatusLastRun(t *testing.T) {
	f := newDevMemoryCLIFixture(t)
	out, err := runMemory(t, "dev", "status", "--config", f.config)
	if err != nil || !strings.Contains(out, "Last run: none") || !strings.Contains(out, "Daily calls: 40") {
		t.Fatalf("out = %q err = %v", out, err)
	}
	if err := devmemory.AppendRun(f.workspace, devmemory.RunRecord{At: time.Now(), Trigger: "nightly", SessionsRead: 3, Calls: 2, NotesKept: 1, StoppedAtCap: true}); err != nil {
		t.Fatal(err)
	}
	out, err = runMemory(t, "dev", "status", "--config", f.config)
	if err != nil || !strings.Contains(out, "Last run: ") || !strings.Contains(out, "nightly: 3 sessions read, 2 calls (0 failed), 1 notes kept") || !strings.Contains(out, "daily cap") {
		t.Fatalf("out = %q err = %v", out, err)
	}
}

func TestDoctorDevMemoryLine(t *testing.T) {
	ws := t.TempDir()
	line := func(cfg config.Config) doctorCheck {
		var r doctorReport
		checkDoctorDevMemory(&r, cfg)
		if len(r.checks) != 1 {
			t.Fatalf("checks = %+v", r.checks)
		}
		return r.checks[0]
	}
	cfg := config.Config{}
	cfg.WorkspaceDir = ws
	if c := line(cfg); c.status != "ok" || c.detail != "off" {
		t.Fatalf("off = %+v", c)
	}
	cfg.DevMemoryEnabled = true
	if c := line(cfg); c.status != "ok" || !strings.Contains(c.detail, "no run yet") {
		t.Fatalf("no run = %+v", c)
	}
	if err := devmemory.AppendRun(ws, devmemory.RunRecord{At: time.Now(), Trigger: "nightly", Calls: 4, NotesKept: 3}); err != nil {
		t.Fatal(err)
	}
	if c := line(cfg); c.status != "ok" || !strings.Contains(c.detail, "4 calls (0 failed), 3 notes kept") {
		t.Fatalf("on = %+v", c)
	}
	if err := devmemory.AppendRun(ws, devmemory.RunRecord{At: time.Now(), Trigger: "nightly", Error: "scan_failed"}); err != nil {
		t.Fatal(err)
	}
	if c := line(cfg); c.status != "warn" || !strings.Contains(c.detail, "scan_failed") {
		t.Fatalf("error = %+v", c)
	}
	// A folder where the run record should be cannot be read.
	if err := os.Remove(devmemory.RunsPath(ws)); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(devmemory.RunsPath(ws), 0o700); err != nil {
		t.Fatal(err)
	}
	if c := line(cfg); c.status != "warn" {
		t.Fatalf("unreadable = %+v", c)
	}
}

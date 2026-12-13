package tarsserver

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/devlikebear/tars/internal/machinelock"
)

// TestMain drops what a parent focus turn passes down to its git: the
// turn's core.hooksPath (GIT_CONFIG_COUNT/KEY/VALUE) and TARS hook
// variables. Without this, a test that pushes to main in a throwaway
// repository runs the parent task's pre-push hook, which refuses the push
// and reports it as the parent task's own.
//
// It also points the machine-wide console-e2e lock (internal/machinelock)
// at a folder of its own: a server built by a test must never wait for, or
// hold up, a real make console-e2e on this computer.
func TestMain(m *testing.M) {
	for _, k := range inheritedGitEnv {
		_ = os.Unsetenv(k)
	}
	_ = os.Unsetenv(machinelock.EnvHolder)
	lockRoot, err := os.MkdirTemp("", "tarsserver-e2e-lock-")
	if err == nil {
		_ = os.Setenv(machinelock.EnvDir, filepath.Join(lockRoot, machinelock.DirName))
	}
	code := m.Run()
	if lockRoot != "" {
		_ = os.RemoveAll(lockRoot)
	}
	os.Exit(code)
}

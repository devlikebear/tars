package tarsserver

import (
	"os"
	"testing"
)

// TestMain drops what a parent focus turn passes down to its git: the
// turn's core.hooksPath (GIT_CONFIG_COUNT/KEY/VALUE) and TARS hook
// variables. Without this, a test that pushes to main in a throwaway
// repository runs the parent task's pre-push hook, which refuses the push
// and reports it as the parent task's own.
func TestMain(m *testing.M) {
	for _, k := range inheritedGitEnv {
		_ = os.Unsetenv(k)
	}
	os.Exit(m.Run())
}

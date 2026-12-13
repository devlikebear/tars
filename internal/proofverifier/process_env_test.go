//go:build !windows

package proofverifier

import (
	"context"
	"testing"
)

// The extra environment reaches the command — a focus verification hands
// its commands the console-e2e lock's holder this way, and the inherited
// environment drops names that look like secrets.
func TestProcessRunnerAddsExtraEnv(t *testing.T) {
	runner := processCommandRunner{env: []string{"TARS_E2E_LOCK_HOLDER=holder-1"}}
	result, err := runner.Run(context.Background(), t.TempDir(), `printf %s "$TARS_E2E_LOCK_HOLDER"`, commandTestBudget)
	if err != nil || result.Stdout != "holder-1" {
		t.Fatalf("stdout = %q, err = %v", result.Stdout, err)
	}
	v, err := New(Options{ID: "env-test", RootDir: t.TempDir(), Env: []string{"A=b"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := v.runner.(processCommandRunner).env; len(got) != 1 || got[0] != "A=b" {
		t.Fatalf("runner env = %v", got)
	}
}

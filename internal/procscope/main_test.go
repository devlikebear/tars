package procscope

import (
	"fmt"
	"os"
	"testing"
)

// prefixHelperEnv makes the test binary act as the shell prefix
// (RunShellPrefix over its arguments) instead of running tests, so the
// tests can start it the way Claude Code starts `tars claude-hook shell`.
const prefixHelperEnv = "PROCSCOPE_TEST_SHELL_PREFIX"

func TestMain(m *testing.M) {
	if os.Getenv(prefixHelperEnv) == "1" {
		err := RunShellPrefix(os.Args[1:])
		fmt.Fprintln(os.Stderr, err)
		os.Exit(127)
	}
	os.Exit(m.Run())
}

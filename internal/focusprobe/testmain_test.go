package focusprobe

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain keeps every test in this package away from the person's own git
// setup: HOME, the XDG config folder and git's global and system config all
// point into a folder of the run's own, so a global core.hooksPath (or any
// other setting) is never read, and nothing here can write under $HOME.
func TestMain(m *testing.M) {
	os.Exit(runIsolated(m))
}

// realHome is the home folder before isolation, for the one test that
// checks the OS sandbox refuses to write there.
var realHome string

func runIsolated(m *testing.M) int {
	realHome, _ = os.UserHomeDir()
	root, err := os.MkdirTemp("", "focusprobe-home-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() { _ = os.RemoveAll(root) }()
	if err := isolateGitHome(root); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return m.Run()
}

// isolateGitHome points HOME, XDG_CONFIG_HOME and git's global config at
// root and turns off git's system config, for a test binary that runs git.
func isolateGitHome(root string) error {
	home := filepath.Join(root, "home")
	xdg := filepath.Join(root, "xdg")
	for _, dir := range []string{home, xdg} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	global := filepath.Join(root, "gitconfig")
	if err := os.WriteFile(global, []byte("[user]\n\temail = t@example.com\n\tname = t\n[commit]\n\tgpgsign = false\n[init]\n\tdefaultBranch = main\n"), 0o600); err != nil {
		return err
	}
	// Settings git or TARS's hooks would take from the parent process (a
	// test run started inside an agent's turn, for one) stay out too.
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "GIT_CONFIG_COUNT") || strings.HasPrefix(k, "GIT_CONFIG_KEY_") || strings.HasPrefix(k, "GIT_CONFIG_VALUE_") || strings.HasPrefix(k, "TARS_FOCUS_HOOK_") {
			if err := os.Unsetenv(k); err != nil {
				return err
			}
		}
	}
	for k, v := range map[string]string{
		"HOME":                home,
		"XDG_CONFIG_HOME":     xdg,
		"GIT_CONFIG_GLOBAL":   global,
		"GIT_CONFIG_NOSYSTEM": "1",
	} {
		if err := os.Setenv(k, v); err != nil {
			return err
		}
	}
	// A test run from inside a focus turn inherits that turn's hook config
	// (GIT_CONFIG_COUNT/KEY/VALUE → core.hooksPath) and TARS hook variables.
	for _, k := range []string{
		"GIT_CONFIG_COUNT", "GIT_CONFIG_PARAMETERS", "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE",
		"TARS_FOCUS_HOOK_BIN", "TARS_FOCUS_HOOK_CHAIN", "TARS_FOCUS_HOOK_MARKS", "TARS_FOCUS_HOOK_ALLOW",
	} {
		if err := os.Unsetenv(k); err != nil {
			return err
		}
	}
	return nil
}

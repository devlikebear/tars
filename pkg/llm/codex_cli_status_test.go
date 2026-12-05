package llm

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseCodexLoginStatus(t *testing.T) {
	for out, want := range map[string]string{
		"Logged in using ChatGPT\n":     "true",
		"Logged in using an API key":    "true",
		"WARN something\nNot logged in": "false",
		"":                              "nil",
		"error: unknown subcommand":     "nil",
	} {
		got := ParseCodexLoginStatus(out)
		var s string
		switch {
		case got == nil:
			s = "nil"
		case *got:
			s = "true"
		default:
			s = "false"
		}
		if s != want {
			t.Errorf("%q = %s, want %s", out, s, want)
		}
	}
}

func TestProbeCodexCLI(t *testing.T) {
	dir := t.TempDir()
	stub := filepath.Join(dir, "codex-stub"+exeSuffix())
	if err := os.WriteFile(stub, []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(codexCLIPathEnv, stub)
	var ran []string
	state := ProbeCodexCLI(context.Background(), func(_ context.Context, path string, args ...string) ([]byte, error) {
		ran = append(ran, strings.Join(args, " "))
		if path != stub {
			t.Errorf("ran %q", path)
		}
		if args[0] == "--version" {
			return []byte("codex-cli 0.147.0\n"), nil
		}
		return []byte("Not logged in\n"), errors.New("exit status 1")
	})
	if !state.Installed || state.Version != "0.147.0" || state.SignedIn == nil || *state.SignedIn || state.Ready() || state.VersionOld() {
		t.Fatalf("state = %+v", state)
	}
	if strings.Join(ran, ",") != "--version,login status" {
		t.Errorf("ran %v", ran)
	}

	t.Setenv(codexCLIPathEnv, filepath.Join(dir, "missing"))
	if got := ProbeCodexCLI(context.Background(), nil); got.Installed {
		t.Errorf("missing binary = %+v", got)
	}
}

func TestCodexCLIStateVersion(t *testing.T) {
	yes := true
	if !(CodexCLIState{Installed: true, SignedIn: &yes}).Ready() {
		t.Error("installed and signed in is ready")
	}
	for v, old := range map[string]bool{"0.146.9": true, "0.147.0": false, "0.150.1": false, "1.0.0": false, "": false} {
		if got := (CodexCLIState{Version: v}).VersionOld(); got != old {
			t.Errorf("%q old = %v", v, got)
		}
	}
}

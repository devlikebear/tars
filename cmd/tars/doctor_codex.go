package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/llm"
)

// doctorCodexProbe reads the local Codex CLI's state: installed, version,
// signed in. It asks `codex login status`, which reads Codex's own login;
// TARS never reads the credential. Tests replace it.
var doctorCodexProbe = func(ctx context.Context) llm.CodexCLIState {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	return llm.ProbeCodexCLI(ctx, nil)
}

// checkDoctorCodex reports the Codex CLI on one line. It is the second engine
// a focus task switches to on repeated failure (focus-first-autonomy.md D4),
// and the binary of any codex-cli provider. Without a codex-cli provider a
// missing Codex is fine: the switch starts a new conversation on the same
// engine instead.
func checkDoctorCodex(report *doctorReport, cfg config.Config) {
	configured := false
	for _, p := range cfg.LLMProviders {
		if strings.EqualFold(strings.TrimSpace(p.Kind), "codex-cli") {
			configured = true
			break
		}
	}
	state := doctorCodexProbe(context.Background())
	status, detail, hint := doctorCodexLine(state, configured)
	report.add(status, "codex", detail)
	if hint != "" {
		report.addHint(hint)
	}
}

// doctorCodexLine words the state. Pure, so each branch is tested.
func doctorCodexLine(state llm.CodexCLIState, configured bool) (status, detail, hint string) {
	if !state.Installed {
		if configured {
			return "fail", "codex-cli provider configured but codex is not installed", "install Codex CLI or set `CODEX_CLI_PATH` to the local `codex` binary"
		}
		return "ok", "not installed; a focus task's engine switch starts a new conversation on the same engine", ""
	}
	where := state.Path
	if state.Version != "" {
		where += " " + state.Version
	}
	switch {
	case state.SignedIn == nil:
		return "warn", fmt.Sprintf("%s: sign-in could not be read", where), "run `codex login status` to check Codex's sign-in"
	case !*state.SignedIn:
		status := "warn"
		if configured {
			status = "fail"
		}
		return status, fmt.Sprintf("%s: not signed in", where), "run `codex login` to sign Codex in"
	case state.VersionOld():
		return "warn", fmt.Sprintf("%s: older than %s, whose output TARS reads", where, llm.CodexCLIMinVersion), "update Codex CLI"
	}
	return "ok", fmt.Sprintf("%s: signed in (second engine for focus tasks)", where), ""
}

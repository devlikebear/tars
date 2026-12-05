package llm

import (
	"context"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// CodexCLIState is what TARS knows about the local Codex CLI: whether it is
// installed, its version, and whether it is signed in. TARS never reads
// Codex's credentials; it asks `codex login status`, which reads them
// itself and answers in words.
type CodexCLIState struct {
	Installed bool   `json:"installed"`
	Path      string `json:"path,omitempty"`
	Version   string `json:"version,omitempty"`
	// SignedIn is nil when the answer said neither (an older CLI, a timeout).
	SignedIn *bool `json:"signed_in,omitempty"`
}

// Ready reports whether a Codex turn can start: installed and signed in.
func (s CodexCLIState) Ready() bool {
	return s.Installed && s.SignedIn != nil && *s.SignedIn
}

// VersionOld reports a version below CodexCLIMinVersion. An unknown
// version is not called old.
func (s CodexCLIState) VersionOld() bool {
	return s.Version != "" && compareDottedVersions(s.Version, CodexCLIMinVersion) < 0
}

const codexCLIStatusTimeout = 10 * time.Second

var codexVersionPattern = regexp.MustCompile(`\d+\.\d+\.\d+`)

// ProbeCodexCLI finds the codex binary the provider would run and asks it
// for its version and login state. run executes one command and returns its
// combined output; nil uses the real process.
func ProbeCodexCLI(ctx context.Context, run func(ctx context.Context, path string, args ...string) ([]byte, error)) CodexCLIState {
	path, err := FindCodexCLIPath()
	if err != nil {
		return CodexCLIState{}
	}
	if run == nil {
		run = runCodexStatusCommand
	}
	state := CodexCLIState{Installed: true, Path: path}
	if out, err := run(ctx, path, "--version"); err == nil {
		state.Version = codexVersionPattern.FindString(string(out))
	}
	out, _ := run(ctx, path, "login", "status")
	state.SignedIn = ParseCodexLoginStatus(string(out))
	return state
}

func runCodexStatusCommand(ctx context.Context, path string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, codexCLIStatusTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = antigravityCLIEnv(os.Environ())
	return cmd.CombinedOutput()
}

// ParseCodexLoginStatus reads `codex login status`: "Logged in using …"
// (exit 0) or "Not logged in" (exit 1), checked on codex-cli 0.147.0. The
// exit code is not read; anything else is unknown.
func ParseCodexLoginStatus(out string) *bool {
	for line := range strings.SplitSeq(out, "\n") {
		line = strings.ToLower(strings.TrimSpace(line))
		switch {
		case strings.HasPrefix(line, "not logged in"):
			no := false
			return &no
		case strings.HasPrefix(line, "logged in"):
			yes := true
			return &yes
		}
	}
	return nil
}

// compareDottedVersions compares two x.y.z versions numerically.
func compareDottedVersions(a, b string) int {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := range 3 {
		var x, y int
		if i < len(pa) {
			x = atoiPrefix(pa[i])
		}
		if i < len(pb) {
			y = atoiPrefix(pb[i])
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

func atoiPrefix(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			break
		}
		n = n*10 + int(r-'0')
	}
	return n
}

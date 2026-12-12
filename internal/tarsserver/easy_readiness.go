package tarsserver

import (
	"context"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/easyproject"
	"github.com/devlikebear/tars/pkg/llm"
)

// GET /v1/easy/readiness (vibe-coder-identity.md phase 4): the Start
// screen's answer — whether this computer has what an easy-mode project
// needs, and the one next thing to do (easyproject.ReadinessOf). The Start
// screen reads it again every few seconds while the person installs or signs
// in, so the answer is kept briefly; Claude Code's sign-in is read with
// `claude auth status`, which spends no usage.

// easyReadinessTTL is how long one answer is kept.
const easyReadinessTTL = 5 * time.Second

type easyReadiness struct {
	// kind is the chat tier's provider kind, "" when none resolves.
	kind func() string
	// findCLI finds a CLI engine's program.
	findCLI func(kind string) (string, error)
	// runCLI runs it (the provider probe's runner).
	runCLI providerCLIRunner
	// toolsReady is the scaffolder's Ready: Node and npm, or the e2e stand-in.
	toolsReady func() error
	now        func() time.Time
	// goos is this server's operating system (runtime.GOOS), so a screen
	// shown in a browser on another computer still names the commands to
	// run on this one.
	goos string

	mu     sync.Mutex
	cached *easyproject.Readiness
	at     time.Time

	// The sign-in window (easy_sign_in.go): what opens it, and when it
	// last opened.
	window   easyproject.SignInOpener
	windowMu sync.Mutex
	windowAt time.Time
}

func newEasyReadinessHandler(cfg config.Config) http.Handler {
	scaffolder := easyproject.ScaffolderFromEnv()
	h := &easyReadiness{
		kind:       func() string { return chatProviderKind(cfg) },
		findCLI:    findEngineCLI,
		runCLI:     runProviderCLI,
		toolsReady: scaffolder.Ready,
		now:        time.Now,
		goos:       runtime.GOOS,
		window:     easyproject.SignInOpenerFromEnv(),
	}
	return h.handler()
}

func (h *easyReadiness) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/easy/readiness", h.serve)
	mux.HandleFunc("POST /v1/easy/sign-in-window", h.openSignInWindow)
	return mux
}

// easyReadinessView is the answer for one caller. Whether the sign-in
// window can open depends on who asks, so it is never part of the kept
// answer.
//
// OS is the server's operating system ("darwin", "windows", "linux"): the
// install and sign-in steps show the command for the computer TARS runs
// on, which is not always the one showing the page. It is said only here,
// on a route that already needs a token (a user, an admin or a paired
// phone), never on /v1/healthz, which answers anyone.
type easyReadinessView struct {
	easyproject.Readiness
	OS           string `json:"os,omitempty"`
	SignInWindow bool   `json:"sign_in_window,omitempty"`
}

// findEngineCLI finds the program a CLI engine kind runs, the way the
// provider itself does.
func findEngineCLI(kind string) (string, error) {
	if kind == "antigravity-cli" {
		return llm.FindAntigravityCLIPath()
	}
	if kind == "codex-cli" {
		return llm.FindCodexCLIPath()
	}
	return llm.FindClaudeCodeCLIPath()
}

func (h *easyReadiness) serve(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.now()
	if h.cached == nil || now.Sub(h.at) >= easyReadinessTTL {
		answer, _ := h.read(r.Context())
		h.cached, h.at = &answer, now
	}
	view := easyReadinessView{Readiness: *h.cached, OS: h.goos, SignInWindow: h.offersSignInWindow(r, *h.cached)}
	writeJSON(w, http.StatusOK, map[string]any{"readiness": view})
}

// read checks now. It also answers the CLI engine's program, "" when there
// is none, so the sign-in window runs the one that was asked.
func (h *easyReadiness) read(ctx context.Context) (easyproject.Readiness, string) {
	facts := easyproject.EngineFacts{Kind: strings.ToLower(strings.TrimSpace(h.kind()))}
	program := ""
	if easyproject.IsCLIEngine(facts.Kind) {
		if path, err := h.findCLI(facts.Kind); err == nil {
			facts.Found, program = true, path
			if facts.Kind == "claude-code-cli" {
				out, _ := h.runCLI(ctx, path, claudeAuthStatusArgs...)
				facts.SignedIn, _ = parseClaudeAuthStatus(out)
			}
		}
	}
	return easyproject.ReadinessOf(facts, h.toolsReady()), program
}

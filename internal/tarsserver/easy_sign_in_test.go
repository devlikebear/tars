package tarsserver

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/consoleauth"
	"github.com/devlikebear/tars/internal/easyproject"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/rs/zerolog"
)

// fakeSignInWindow stands in for Terminal: it counts windows.
type fakeSignInWindow struct {
	ready  error
	fail   error
	opened atomic.Int32
}

func (f *fakeSignInWindow) Ready() error { return f.ready }

func (f *fakeSignInWindow) Open(context.Context, string) error {
	if f.fail != nil {
		return f.fail
	}
	f.opened.Add(1)
	return nil
}

func signInConfig(mode, userToken, adminToken, workspace string) config.Config {
	var cfg config.Config
	cfg.APIAuthMode, cfg.APIUserToken, cfg.APIAdminToken, cfg.WorkspaceDir = mode, userToken, adminToken, workspace
	return cfg
}

type signInDesk struct {
	server *httptest.Server
	ready  *easyReadiness
	window *fakeSignInWindow
	kind   string
	auth   string
	now    time.Time
}

// newSignInDesk is a server on a real loopback port, behind the server's own
// middleware, where Claude Code is signed out.
func newSignInDesk(t *testing.T, cfg config.Config) *signInDesk {
	t.Helper()
	// The scripts nobody runs go with the test.
	t.Setenv("TMPDIR", t.TempDir())
	if cfg.APIAuthMode == "" {
		cfg.APIAuthMode = serverauth.ModeOff
	}
	if cfg.WorkspaceDir == "" {
		cfg.WorkspaceDir = t.TempDir()
	}
	d := &signInDesk{window: &fakeSignInWindow{}, kind: "claude-code-cli", auth: `{"loggedIn": false}`, now: time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)}
	d.ready = &easyReadiness{
		kind:       func() string { return d.kind },
		findCLI:    func(string) (string, error) { return filepath.Join(t.TempDir(), "claude"), nil },
		runCLI:     func(context.Context, string, ...string) ([]byte, error) { return []byte(d.auth), nil },
		toolsReady: func() error { return nil },
		now:        func() time.Time { return d.now },
		window:     d.window,
	}
	d.server = httptest.NewServer(applyAPIMiddleware(cfg, zerolog.Nop(), d.ready.handler(), io.Discard))
	t.Cleanup(d.server.Close)
	return d
}

func (d *signInDesk) send(t *testing.T, method, path string, change func(*http.Request)) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequest(method, d.server.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if method == http.MethodPost {
		req.Header.Set("Origin", d.server.URL)
	}
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	if change != nil {
		change(req)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	body := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&body)
	return res.StatusCode, body
}

func (d *signInDesk) press(t *testing.T, change func(*http.Request)) (int, string) {
	t.Helper()
	status, body := d.send(t, http.MethodPost, "/v1/easy/sign-in-window", change)
	code, _ := body["code"].(string)
	return status, code
}

// offered is whether the readiness answer offers the button to this caller.
func (d *signInDesk) offered(t *testing.T, change func(*http.Request)) bool {
	t.Helper()
	_, body := d.send(t, http.MethodGet, "/v1/easy/readiness", change)
	readiness, _ := body["readiness"].(map[string]any)
	offered, _ := readiness["sign_in_window"].(bool)
	return offered
}

func (d *signInDesk) want(t *testing.T, windows int32) {
	t.Helper()
	if got := d.window.opened.Load(); got != windows {
		t.Fatalf("%d windows opened, want %d", got, windows)
	}
}

func bearer(token string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }
}

func TestSignInWindowOpensAtTheDeskInEveryAuthMode(t *testing.T) {
	for _, tc := range []struct {
		name   string
		cfg    config.Config
		change func(*http.Request)
		want   int
	}{
		{"off", signInConfig(serverauth.ModeOff, "", "", ""), nil, http.StatusOK},
		{"external-required without a token", signInConfig(serverauth.ModeExternalRequired, "u", "", ""), nil, http.StatusOK},
		{"required, user token", signInConfig(serverauth.ModeRequired, "u", "a", ""), bearer("u"), http.StatusOK},
		{"required, admin token", signInConfig(serverauth.ModeRequired, "u", "a", ""), bearer("a"), http.StatusOK},
		{"required without a token", signInConfig(serverauth.ModeRequired, "u", "", ""), nil, http.StatusUnauthorized},
		{"required, wrong token", signInConfig(serverauth.ModeRequired, "u", "", ""), bearer("x"), http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newSignInDesk(t, tc.cfg)
			if got := d.offered(t, tc.change); got != (tc.want == http.StatusOK) {
				t.Errorf("offered = %v", got)
			}
			status, code := d.press(t, tc.change)
			if status != tc.want {
				t.Fatalf("status = %d %s, want %d", status, code, tc.want)
			}
			if tc.want == http.StatusOK {
				d.want(t, 1)
			} else {
				d.want(t, 0)
			}
		})
	}
}

// Someone signed in to the console as the user, not the admin.
func TestSignInWindowOpensForTheConsolesUser(t *testing.T) {
	workspace := t.TempDir()
	session, err := consoleauth.NewStore(workspace).CreateSession(consoleauth.RoleUser, "test", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{serverauth.ModeRequired, serverauth.ModeExternalRequired} {
		d := newSignInDesk(t, signInConfig(mode, "", "", workspace))
		cookie := func(r *http.Request) {
			r.AddCookie(&http.Cookie{Name: serverauth.DefaultBrowserSessionCookieName, Value: session.ID})
		}
		if !d.offered(t, cookie) {
			t.Errorf("%s: not offered", mode)
		}
		if status, code := d.press(t, cookie); status != http.StatusOK {
			t.Errorf("%s: %d %s", mode, status, code)
		}
		d.want(t, 1)
	}
}

func TestSignInWindowRefusesEveryoneNotAtTheDesk(t *testing.T) {
	set := func(name, value string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set(name, value) }
	}
	for name, change := range map[string]func(*http.Request){
		"Tailscale serve, a person":        set("Tailscale-User-Login", "a@example.com"),
		"Tailscale serve, a tagged device": set("X-Forwarded-For", "100.64.0.7"),
		"another proxy":                    set("Via", "1.1 proxy"),
		"a proxy's public name":            func(r *http.Request) { r.Host = "desk.tailnet.ts.net" },
		"a rebound name": func(r *http.Request) {
			_, port, _ := strings.Cut(r.Host, ":")
			r.Host = "evil.example:" + port
			r.Header.Set("Origin", "http://"+r.Host)
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := newSignInDesk(t, config.Config{})
			if d.offered(t, change) {
				t.Error("the button is offered")
			}
			if status, code := d.press(t, change); status != http.StatusForbidden || code != "desk_only" {
				t.Errorf("%d %s", status, code)
			}
			d.want(t, 0)
		})
	}

	// Another computer, as its peer address says.
	d := newSignInDesk(t, config.Config{})
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		path := "/v1/easy/sign-in-window"
		if method == http.MethodGet {
			path = "/v1/easy/readiness"
		}
		req := httptest.NewRequest(method, "http://127.0.0.1:43180"+path, nil)
		req.RemoteAddr = "192.168.0.9:5555"
		req.Header.Set("Origin", "http://127.0.0.1:43180")
		rec := httptest.NewRecorder()
		d.ready.handler().ServeHTTP(rec, req)
		if method == http.MethodPost && rec.Code != http.StatusForbidden {
			t.Errorf("POST = %d", rec.Code)
		}
		if strings.Contains(rec.Body.String(), "sign_in_window") {
			t.Errorf("offered to another computer: %s", rec.Body)
		}
	}
	d.want(t, 0)
}

// A paired phone is refused by the route table and, should that ever
// change, by the handler.
func TestSignInWindowRefusesAPhone(t *testing.T) {
	workspace := t.TempDir()
	_, token, err := consoleauth.NewStore(workspace).CreateDevice("phone", consoleauth.RoleFocus)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{serverauth.ModeRequired, serverauth.ModeExternalRequired} {
		d := newSignInDesk(t, signInConfig(mode, "", "", workspace))
		if d.offered(t, bearer(token)) {
			t.Errorf("%s: offered", mode)
		}
		if status, _ := d.press(t, bearer(token)); status != http.StatusForbidden {
			t.Errorf("%s: %d", mode, status)
		}
		d.want(t, 0)
	}

	d := newSignInDesk(t, config.Config{})
	for _, role := range []string{serverauth.RoleFocus, "robot"} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			d.ready.handler().ServeHTTP(w, r.WithContext(serverauth.WithRoleContext(r.Context(), role)))
		}))
		direct := &signInDesk{server: server, window: d.window}
		if direct.offered(t, nil) {
			t.Errorf("%s: offered by the handler", role)
		}
		if status, code := direct.press(t, nil); status != http.StatusForbidden || code != "desk_only" {
			t.Errorf("%s: %d %s", role, status, code)
		}
		server.Close()
	}
	d.want(t, 0)
}

func TestSignInWindowRefusesOtherPagesInTheBrowser(t *testing.T) {
	for name, change := range map[string]func(*http.Request){
		"another site":       func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") },
		"another port here":  func(r *http.Request) { r.Header.Set("Origin", "http://127.0.0.1:5173") },
		"a sandboxed page":   func(r *http.Request) { r.Header.Set("Origin", "null") },
		"no origin":          func(r *http.Request) { r.Header.Del("Origin") },
		"the app's web view": func(r *http.Request) { r.Header.Set("Origin", "capacitor://localhost") },
		"a cross-site fetch": func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
		"the other name for it": func(r *http.Request) {
			r.Header.Set("Origin", strings.Replace("http://"+r.URL.Host, "127.0.0.1", "localhost", 1))
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := newSignInDesk(t, config.Config{})
			if status, code := d.press(t, change); status != http.StatusForbidden || code != "cross_origin" {
				t.Errorf("%d %s", status, code)
			}
			d.want(t, 0)
		})
	}
	d := newSignInDesk(t, config.Config{})
	for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodPut, http.MethodOptions} {
		if status, _ := d.send(t, method, "/v1/easy/sign-in-window", nil); status != http.StatusMethodNotAllowed {
			t.Errorf("%s = %d", method, status)
		}
	}
	d.want(t, 0)
}

func TestSignInWindowOpensOnlyWhenSigningInIsNext(t *testing.T) {
	for name, setup := range map[string]func(*signInDesk){
		"signed in":        func(d *signInDesk) { d.auth = `{"loggedIn": true}` },
		"no answer":        func(d *signInDesk) { d.auth = `error: unknown command` },
		"no engine":        func(d *signInDesk) { d.kind = "" },
		"another CLI":      func(d *signInDesk) { d.kind = "antigravity-cli" },
		"a provider's API": func(d *signInDesk) { d.kind = "anthropic" },
		"not installed":    func(d *signInDesk) { d.ready.findCLI = func(string) (string, error) { return "", errors.New("no") } },
		"tools are missing": func(d *signInDesk) {
			d.auth = `{"loggedIn": true}`
			d.ready.toolsReady = func() error { return easyproject.ErrNodeMissing }
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := newSignInDesk(t, config.Config{})
			setup(d)
			if d.offered(t, nil) {
				t.Error("offered")
			}
			if status, code := d.press(t, nil); status != http.StatusConflict || code != "not_needed" {
				t.Errorf("%d %s", status, code)
			}
			d.want(t, 0)
		})
	}

	// The kept answer is not trusted: the person signed in since, and the
	// next read already knows.
	d := newSignInDesk(t, config.Config{})
	if !d.offered(t, nil) {
		t.Fatal("not offered while signed out")
	}
	d.auth = `{"loggedIn": true}`
	if status, code := d.press(t, nil); status != http.StatusConflict || code != "not_needed" {
		t.Errorf("%d %s", status, code)
	}
	if _, body := d.send(t, http.MethodGet, "/v1/easy/readiness", nil); body["readiness"].(map[string]any)["ready"] != true {
		t.Errorf("the fresh answer was not kept: %v", body)
	}
	d.want(t, 0)
}

func TestSignInWindowOnAnotherSystem(t *testing.T) {
	d := newSignInDesk(t, config.Config{})
	d.window.ready = easyproject.ErrSignInUnsupported
	if d.offered(t, nil) {
		t.Error("offered")
	}
	if status, code := d.press(t, nil); status != http.StatusNotImplemented || code != "unsupported" {
		t.Errorf("%d %s", status, code)
	}
	d.want(t, 0)
}

func TestSignInWindowRepeatedPresses(t *testing.T) {
	d := newSignInDesk(t, config.Config{})
	var wg sync.WaitGroup
	var opened, refused atomic.Int32
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			switch status, code := d.press(t, nil); {
			case status == http.StatusOK:
				opened.Add(1)
			case status == http.StatusConflict && code == "just_opened":
				refused.Add(1)
			}
		}()
	}
	wg.Wait()
	if opened.Load() != 1 || refused.Load() != 7 {
		t.Fatalf("opened %d, refused %d", opened.Load(), refused.Load())
	}
	d.want(t, 1)

	d.now = d.now.Add(signInWindowWait - time.Second)
	if status, code := d.press(t, nil); status != http.StatusConflict || code != "just_opened" {
		t.Fatalf("within the wait: %d %s", status, code)
	}
	// The window was closed without signing in: the person may try again.
	d.now = d.now.Add(time.Second)
	if status, code := d.press(t, nil); status != http.StatusOK {
		t.Fatalf("after the wait: %d %s", status, code)
	}
	d.want(t, 2)
}

func TestSignInWindowThatCouldNotOpen(t *testing.T) {
	d := newSignInDesk(t, config.Config{})
	d.window.fail = errors.New("LSOpenURLsWithRole() failed for /private/secret/path")
	status, body := d.send(t, http.MethodPost, "/v1/easy/sign-in-window", nil)
	if status != http.StatusInternalServerError || body["code"] != "open_failed" {
		t.Fatalf("%d %v", status, body)
	}
	if raw, _ := json.Marshal(body); strings.Contains(string(raw), "LSOpen") || strings.Contains(string(raw), "secret") {
		t.Fatalf("raw output in %s", raw)
	}
	// Nothing opened, so there is nothing to wait for.
	d.window.fail = nil
	if status, code := d.press(t, nil); status != http.StatusOK {
		t.Fatalf("%d %s", status, code)
	}
	d.want(t, 1)
}

// The whole way with a real program in place of Claude Code and of
// Terminal: the sign-in runs with the server's setup, nothing in the request
// reaches it, and the readiness check then sees it.
func TestSignInWindowSignsInToTheServersClaudeSetup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-ins are POSIX shell scripts")
	}
	base := t.TempDir()
	claude := filepath.Join(base, "it's claude", "claude")
	if err := os.Mkdir(filepath.Dir(claude), 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(path, body string) {
		if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write(claude, `#!/bin/sh
case "$*" in
"auth status --json") if [ -f "$CLAUDE_CONFIG_DIR/in" ]; then echo '{"loggedIn": true}'; else echo '{"loggedIn": false}'; exit 1; fi ;;
*) echo "$*" > "$CLAUDE_CONFIG_DIR/in" ;;
esac
`)
	terminal := filepath.Join(base, "terminal")
	write(terminal, "#!/bin/sh\nexec /bin/sh \"$1\"\n")
	setup := filepath.Join(base, "my claude's $HOME")
	if err := os.Mkdir(setup, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", setup)
	t.Setenv("CLAUDE_CODE_CLI_PATH", claude)
	t.Setenv(easyproject.SignInPathEnv, terminal)
	t.Setenv(easyproject.ScaffoldPathEnv, terminal)
	cfg := signInConfig(serverauth.ModeOff, "", "", t.TempDir())
	cfg.LLMDefaultTier = "standard"
	cfg.LLMProviders = map[string]config.LLMProviderSettings{"claude": {Kind: "claude-code-cli"}}
	cfg.LLMTiers = map[string]config.LLMTierBinding{"standard": {Provider: "claude", Model: "sonnet"}}
	server := httptest.NewServer(applyAPIMiddleware(cfg, zerolog.Nop(), newEasyReadinessHandler(cfg), io.Discard))
	defer server.Close()
	d := &signInDesk{server: server}
	if !d.offered(t, nil) {
		t.Fatal("not offered")
	}
	status, body := d.send(t, http.MethodPost, "/v1/easy/sign-in-window?claude=/bin/evil", func(r *http.Request) {
		r.Body = io.NopCloser(strings.NewReader(url.Values{"command": {"rm -rf /"}}.Encode()))
	})
	if status != http.StatusOK || body["retry_after"] != signInWindowWait.Seconds() {
		t.Fatalf("%d %v", status, body)
	}
	if raw, _ := os.ReadFile(filepath.Join(setup, "in")); string(raw) != "auth login\n" {
		t.Fatalf("ran %q", raw)
	}
	if d.offered(t, nil) {
		t.Error("still offered after signing in")
	}
}

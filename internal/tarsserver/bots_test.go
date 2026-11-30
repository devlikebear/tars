package tarsserver

import (
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/apihandlers"
	"github.com/devlikebear/tars/internal/bots"
	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/consoleauth"
	"github.com/devlikebear/tars/internal/extensions"
	"github.com/devlikebear/tars/internal/llm"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/devlikebear/tars/internal/session"
	"github.com/devlikebear/tars/internal/skill"
	"github.com/devlikebear/tars/internal/tool"
	"github.com/rs/zerolog"
)

// A ceiling uses the session's own modes, so the two lists must not drift.
func TestBotCeilingsAreTheSessionModes(t *testing.T) {
	for _, mode := range chatPermissionModes {
		r := bots.Record{ID: "a", Name: "a", Role: "a", Tier: "light", Instructions: "a", PermissionCeiling: mode}
		if err := r.Validate(); err != nil {
			t.Errorf("%s: %v", mode, err)
		}
		if got := bots.Narrow(mode, chatPermissionModeAuto); got != mode {
			t.Errorf("auto narrowed %s to %s", mode, got)
		}
	}
	if len(chatPermissionModes) != 4 {
		t.Fatalf("%v", chatPermissionModes)
	}
}

func TestBotCatalogIsWhatANormalTurnGets(t *testing.T) {
	workspace := t.TempDir()
	deps := chatHandlerDeps{
		workspaceDir: workspace,
		store:        session.NewStore(workspace),
		logger:       zerolog.Nop(),
		extraTools:   []tool.Tool{{Name: "mcp.notes.search", Description: "x"}},
	}
	got := newBotCatalog(deps)()
	var names []string
	for _, choice := range got.Tools {
		names = append(names, choice.Name)
		if strings.HasPrefix(tool.CanonicalToolName(choice.Name), "mcp.") {
			t.Errorf("%s belongs to an MCP server", choice.Name)
		}
	}
	registry := buildChatToolRegistry(deps.store, "", "", workspace, tool.SingleDirPolicy(workspace), nil, deps)
	var want []string
	for _, schema := range resolveInjectedToolPolicyFor(registry, serverauth.RoleAdmin, false, false).Schemas {
		if !strings.HasPrefix(tool.CanonicalToolName(schema.Function.Name), "mcp.") {
			want = append(want, schema.Function.Name)
		}
	}
	if len(want) == 0 || !reflect.DeepEqual(names, want) {
		t.Fatalf("tools = %v, want %v", names, want)
	}
	if len(got.Skills) != 0 || len(got.MCPServers) != 0 {
		t.Fatalf("%+v", got)
	}

	fromExtensions := withExtensionChoices(bots.Catalog{}, extensions.Snapshot{
		Skills:     []skill.Definition{{Name: "docs", Description: "Writes", FilePath: "/private/docs", Content: "body"}},
		MCPServers: []config.MCPServer{{Name: "notes", Command: "run-me", Env: map[string]string{"K": "v"}, URL: "http://x"}, {Name: " "}},
	})
	wantChoices := bots.Catalog{
		Skills:     []bots.Choice{{Name: "docs", Description: "Writes"}},
		MCPServers: []bots.Choice{{Name: "notes"}},
	}
	if !reflect.DeepEqual(fromExtensions, wantChoices) {
		t.Fatalf("%+v", fromExtensions)
	}
}

const botTestBody = `{"version":"","bot":{"id":"writer","name":"W","role":"W","tier":"light","instructions":"W"}}`

// botServer is the bot routes as registered, behind the server's own
// middleware, on a real loopback port.
func botServer(t *testing.T, cfg config.Config) (*httptest.Server, *sequencedChatClient) {
	t.Helper()
	client := &sequencedChatClient{responses: []llm.ChatResponse{chatResponse(`{"id":"drafted","name":"D","role":"D","instructions":"D"}`)}}
	entry := llm.TierEntry{Client: client, Provider: "claude-code-cli", Model: "m"}
	router, err := llm.NewRouter(llm.RouterConfig{
		Tiers:       map[llm.Tier]llm.TierEntry{llm.TierHeavy: entry, llm.TierStandard: entry, llm.TierLight: entry},
		DefaultTier: llm.TierStandard,
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerBotRoutes(mux, apihandlers.NewBotsHandler(apihandlers.BotsOptions{
		Store:     bots.NewStore(cfg.WorkspaceDir),
		Available: func() bots.Catalog { return bots.Catalog{} },
		Router:    router,
	}))
	server := httptest.NewServer(applyAPIMiddleware(cfg, zerolog.Nop(), mux, io.Discard))
	t.Cleanup(server.Close)
	return server, client
}

func botCall(t *testing.T, server *httptest.Server, method, path, body string, changes ...func(*http.Request)) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, server.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if method != http.MethodGet {
		req.Header.Set("Origin", server.URL)
	}
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	for _, change := range changes {
		if change != nil {
			change(req)
		}
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(raw)
}

// botRoutes run in this order on a fresh workspace; reached is what each
// gives a caller who is let in.
var botRoutes = []struct {
	method, path, body string
	reached            int
}{
	{http.MethodGet, "/v1/admin/bots", "", 200},
	{http.MethodGet, "/v1/admin/bots/leader", "", 200},
	{http.MethodPost, "/v1/admin/bots/draft", `{"request":"x"}`, 200},
	{http.MethodPut, "/v1/admin/bots/writer", botTestBody, 200},
	{http.MethodPost, "/v1/admin/bots/writer/approve", `{"version":"old"}`, 409},
	{http.MethodDelete, "/v1/admin/bots/writer?version=old", "", 409},
}

func signedInAs(role string) func(*testing.T, string) func(*http.Request) {
	return func(t *testing.T, workspace string) func(*http.Request) {
		sess, err := consoleauth.NewStore(workspace).CreateSession(role, "test", time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return func(r *http.Request) {
			r.AddCookie(&http.Cookie{Name: serverauth.DefaultBrowserSessionCookieName, Value: sess.ID})
		}
	}
}

func pairedPhone(t *testing.T, workspace string) func(*http.Request) {
	_, token, err := consoleauth.NewStore(workspace).CreateDevice("phone", consoleauth.RoleFocus)
	if err != nil {
		t.Fatal(err)
	}
	return bearer(token)
}

func with(change func(*http.Request)) func(*testing.T, string) func(*http.Request) {
	return func(*testing.T, string) func(*http.Request) { return change }
}

func TestBotRoutesInEveryAuthMode(t *testing.T) {
	for _, caller := range []struct {
		name  string
		setup func(*testing.T, string) func(*http.Request)
		admin bool
	}{
		{"admin token", with(bearer("a")), true},
		{"admin signed in to the console", signedInAs(consoleauth.RoleAdmin), true},
		{"user token", with(bearer("u")), false},
		{"user signed in to the console", signedInAs(consoleauth.RoleUser), false},
		{"nobody", with(nil), false},
		{"nobody, claiming to be the admin", with(func(r *http.Request) { r.Header.Set("Tars-Debug-Auth-Role", "admin") }), false},
		{"a wrong token", with(bearer("x")), false},
		{"a paired phone", pairedPhone, false},
	} {
		for _, mode := range []string{serverauth.ModeOff, serverauth.ModeRequired, serverauth.ModeExternalRequired} {
			t.Run(caller.name+", "+mode, func(t *testing.T) {
				workspace := t.TempDir()
				change := caller.setup(t, workspace)
				server, client := botServer(t, signInConfig(mode, "u", "a", workspace))
				// With auth off the server looks at no token and everyone is
				// the admin, so only being at the desk counts (next test).
				allowed := caller.admin || mode == serverauth.ModeOff
				for _, route := range botRoutes {
					status, body := botCall(t, server, route.method, route.path, route.body, change)
					if allowed && status != route.reached {
						t.Errorf("%s %s = %d %s, want %d", route.method, route.path, status, body, route.reached)
					}
					if !allowed && status != http.StatusUnauthorized && status != http.StatusForbidden {
						t.Errorf("%s %s = %d %s, want it refused", route.method, route.path, status, body)
					}
				}
				if want := map[bool]int{true: 1}[allowed]; client.calls != want {
					t.Errorf("%d model calls, want %d", client.calls, want)
				}
			})
		}
	}
}

// A phone, or anyone else away from the desk, reaches the server through a
// proxy. Even the admin's token changes nothing from there, in any mode.
func TestBotsCannotBeChangedAwayFromTheDeskInAnyAuthMode(t *testing.T) {
	for _, mode := range []string{serverauth.ModeOff, serverauth.ModeRequired, serverauth.ModeExternalRequired} {
		for name, change := range map[string]func(*http.Request){
			"through Tailscale": func(r *http.Request) { r.Header.Set("X-Forwarded-For", "100.64.0.7") },
			"another host name": func(r *http.Request) { r.Host = "desk.tailnet.ts.net"; r.Header.Set("Origin", "http://"+r.Host) },
			"another page":      func(r *http.Request) { r.Header.Set("Origin", "http://127.0.0.1:5173") },
		} {
			t.Run(name+", "+mode, func(t *testing.T) {
				server, client := botServer(t, signInConfig(mode, "u", "a", t.TempDir()))
				for _, route := range botRoutes {
					if route.method == http.MethodGet {
						continue
					}
					status, body := botCall(t, server, route.method, route.path, route.body, bearer("a"), change)
					if status != http.StatusForbidden {
						t.Errorf("%s %s = %d %s", route.method, route.path, status, body)
					}
				}
				if status, body := botCall(t, server, http.MethodGet, "/v1/admin/bots/writer", "", bearer("a")); status != http.StatusNotFound {
					t.Errorf("something was saved: %d %s", status, body)
				}
				if client.calls != 0 {
					t.Errorf("%d model calls", client.calls)
				}
			})
		}
	}
}

// The phone's route table must never let one of these through.
func TestBotRoutesAreNotOnThePhonesList(t *testing.T) {
	for _, route := range botRoutes {
		path, _, _ := strings.Cut(route.path, "?")
		if serverauth.EndpointAllowsRole(route.method, path, serverauth.RoleFocus) {
			t.Errorf("a phone may call %s %s", route.method, path)
		}
		if got := serverauth.ResolveEndpointAccess(route.method, path); got != serverauth.EndpointAccessAdmin {
			t.Errorf("%s %s needs only %s", route.method, path, got)
		}
	}
}

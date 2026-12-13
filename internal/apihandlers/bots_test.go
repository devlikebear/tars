package apihandlers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devlikebear/tars/internal/bots"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/devlikebear/tars/pkg/llm"
	"github.com/rs/zerolog"
)

const botJSON = `{"id":"writer","name":"Writer","role":"Writes","tier":"standard","instructions":"Write plainly."}`

type botModel struct {
	answer string
	err    error
	calls  int
}

func (m *botModel) Ask(context.Context, string) (string, error) { return "", errors.New("not used") }

func (m *botModel) Chat(context.Context, []llm.ChatMessage, llm.ChatOptions) (llm.ChatResponse, error) {
	m.calls++
	return llm.ChatResponse{Message: llm.ChatMessage{Content: m.answer}}, m.err
}

type botDesk struct {
	server    *httptest.Server
	workspace string
	model     *botModel
	role      string
	level     zerolog.Level
	payloads  bool
}

func botCatalog() bots.Catalog {
	return bots.Catalog{Tools: []bots.Choice{{Name: "exec", Description: "Runs a command"}}}
}

func newBotDesk(t *testing.T, kind string) *botDesk {
	t.Helper()
	d := &botDesk{workspace: t.TempDir(), model: &botModel{}, role: serverauth.RoleAdmin, level: zerolog.InfoLevel}
	opts := BotsOptions{
		Store: bots.NewStore(d.workspace), Available: botCatalog,
		LogLevel:    func() zerolog.Level { return d.level },
		LogPayloads: func() bool { return d.payloads },
	}
	if kind != "" {
		entry := llm.TierEntry{Client: d.model, Provider: kind, Model: "m"}
		router, err := llm.NewRouter(llm.RouterConfig{
			Tiers:       map[llm.Tier]llm.TierEntry{llm.TierHeavy: entry, llm.TierStandard: entry, llm.TierLight: entry},
			DefaultTier: llm.TierLight,
		})
		if err != nil {
			t.Fatal(err)
		}
		opts.Router = router
	}
	handler := NewBotsHandler(opts)
	d.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(w, r.WithContext(serverauth.WithRoleContext(r.Context(), d.role)))
	}))
	t.Cleanup(d.server.Close)
	return d
}

type botReply struct {
	status int
	raw    string
	body   map[string]any
}

func (r botReply) code() string { s, _ := r.body["code"].(string); return s }

func (d *botDesk) send(t *testing.T, method, path, body string, change func(*http.Request)) botReply {
	t.Helper()
	req, err := http.NewRequest(method, d.server.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if method != http.MethodGet {
		req.Header.Set("Origin", d.server.URL)
	}
	if change != nil {
		change(req)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(res.Body)
	reply := botReply{status: res.StatusCode, raw: string(raw)}
	_ = json.Unmarshal(raw, &reply.body)
	if strings.Contains(reply.raw, d.workspace) {
		t.Fatalf("the answer holds a path: %s", raw)
	}
	return reply
}

func (d *botDesk) want(t *testing.T, r botReply, status int, code string) {
	t.Helper()
	if r.status != status || r.code() != code {
		t.Fatalf("%d %s, want %d %s: %s", r.status, r.code(), status, code, r.raw)
	}
}

func (d *botDesk) put(t *testing.T, name, content string) {
	t.Helper()
	path := filepath.Join(d.workspace, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func botOf(t *testing.T, r botReply) map[string]any {
	t.Helper()
	bot, ok := r.body["bot"].(map[string]any)
	if r.status != http.StatusOK || !ok {
		t.Fatalf("%d %s", r.status, r.raw)
	}
	return bot
}

const botPath = "/v1/admin/bots/writer"

func TestBotsSaveReadApproveDelete(t *testing.T) {
	d := newBotDesk(t, "")
	saved := botOf(t, d.send(t, http.MethodPut, botPath, `{"version":"","bot":`+strings.Replace(botJSON, "{", `{"tools":[],`, 1)+`}`, nil))
	version, _ := saved["version"].(string)
	if saved["status"] != "ready" || saved["assignable"] != true || version == "" {
		t.Fatalf("%v", saved)
	}

	read := d.send(t, http.MethodGet, botPath, "", nil)
	record, _ := botOf(t, read)["record"].(map[string]any)
	if tools, ok := record["tools"].([]any); !ok || len(tools) != 0 {
		t.Fatalf("none was lost: %s", read.raw)
	}
	if _, ok := record["skills"]; ok {
		t.Fatalf("not set was lost: %s", read.raw)
	}

	// Edited by hand.
	path := filepath.Join(d.workspace, "bots", "writer.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	d.put(t, "bots/writer.yaml", strings.Replace(string(raw), "Write plainly.", "Write badly.", 1))
	changed := botOf(t, d.send(t, http.MethodGet, botPath, "", nil))
	if changed["status"] != "needs_approval" || changed["reason"] != "changed" || changed["assignable"] != false {
		t.Fatalf("%v", changed)
	}
	changes, _ := json.Marshal(changed["changes"])
	if string(changes) != `[{"after":"Write badly.","before":"Write plainly.","field":"instructions"}]` {
		t.Fatalf("%s", changes)
	}
	d.want(t, d.send(t, http.MethodPost, botPath+"/approve", `{"version":"`+version+`"}`, nil), http.StatusConflict, "version_conflict")
	d.want(t, d.send(t, http.MethodPut, botPath, `{"version":"`+version+`","bot":`+botJSON+`}`, nil), http.StatusConflict, "version_conflict")
	now, _ := changed["version"].(string)
	approved := botOf(t, d.send(t, http.MethodPost, botPath+"/approve", `{"version":"`+now+`"}`, nil))
	if approved["status"] != "ready" {
		t.Fatalf("%v", approved)
	}

	d.want(t, d.send(t, http.MethodDelete, botPath+"?version="+version, "", nil), http.StatusConflict, "version_conflict")
	if r := d.send(t, http.MethodDelete, botPath+"?version="+now, "", nil); r.status != http.StatusOK || r.body["deleted"] != true {
		t.Fatalf("%d %s", r.status, r.raw)
	}
	d.want(t, d.send(t, http.MethodGet, botPath, "", nil), http.StatusNotFound, "not_found")
}

func TestBotsList(t *testing.T) {
	d := newBotDesk(t, "claude-code-cli")
	d.put(t, "bots/broken.yaml", "instructions: TOP-SECRET-TEXT: [")
	d.put(t, "bots/leader.yaml", "id: leader")
	botOf(t, d.send(t, http.MethodPut, botPath, `{"version":"","bot":`+strings.Replace(botJSON, "{", `{"tools":["exec"],`, 1)+`}`, nil))

	r := d.send(t, http.MethodGet, "/v1/admin/bots", "", nil)
	if r.status != http.StatusOK || strings.Contains(r.raw, "TOP-SECRET-TEXT") || strings.Contains(r.raw, "Write plainly.") {
		t.Fatalf("%d %s", r.status, r.raw)
	}
	listed, _ := r.body["bots"].([]any)
	var got []string
	for _, item := range listed {
		bot := item.(map[string]any)
		line := bot["id"].(string) + " " + bot["status"].(string)
		if bot["builtin"] == true {
			line += " builtin"
		}
		if bot["assignable"] == true {
			line += " assignable"
		}
		if reason, ok := bot["reason"].(string); ok {
			line += " " + reason
		}
		got = append(got, line)
	}
	want := "leader ready builtin assignable, maker ready builtin assignable, reviewer ready builtin assignable, " +
		"checker ready builtin, broken unusable invalid_file, writer ready assignable"
	if strings.Join(got, ", ") != want {
		t.Fatalf("%v", got)
	}
	if files, _ := json.Marshal(r.body["files"]); string(files) != `[{"file":"leader.yaml","reason":"builtin"}]` {
		t.Fatalf("%s", files)
	}
	if d.model.calls != 0 {
		t.Fatal("reading called a model")
	}
	// The file is unreadable; the answer says only why.
	if bot := botOf(t, d.send(t, http.MethodGet, "/v1/admin/bots/broken", "", nil)); bot["reason"] != "invalid_file" || bot["record"] != nil {
		t.Fatalf("%v", bot)
	}
}

func TestBotsErrorsAreCodes(t *testing.T) {
	d := newBotDesk(t, "")
	put := func(body string) botReply { return d.send(t, http.MethodPut, botPath, body, nil) }
	with := func(old, text string) string {
		return `{"version":"","bot":` + strings.Replace(botJSON, old, text, 1) + `}`
	}
	for name, tc := range map[string]struct {
		reply  botReply
		status int
		code   string
		field  string
	}{
		"not JSON":           {put(`{`), 400, "invalid_request", ""},
		"two values":         {put(with("", "") + "{}"), 400, "invalid_request", ""},
		"an unknown request": {put(`{"approve":true,"bot":` + botJSON + `}`), 400, "invalid_request", ""},
		"not UTF-8":          {put("{\"version\":\"\xff\",\"bot\":" + botJSON + "}"), 400, "invalid_request", ""},
		"no version":         {put(`{"bot":` + botJSON + `}`), 400, "invalid_request", ""},
		"no bot":             {put(`{"version":""}`), 400, "invalid_file", ""},
		"too large":          {put(with("Write plainly.", strings.Repeat("x", 400<<10))), 413, "too_large", ""},
		"a record too large": {put(with("Write plainly.", strings.Repeat("x", 70<<10))), 413, "too_large", ""},
		"another id":         {put(with("writer", "other")), 400, "id_mismatch", ""},
		"an unknown field":   {put(with("{", `{"command":"rm -rf SECRET",`)), 400, "unknown_field", ""},
		"a null list":        {put(with("{", `{"tools":null,`)), 400, "invalid_field", "tools"},
		"a missing name":     {put(with("{", `{"tools":["nope"],`)), 409, "missing_names", "tools"},
		"bypassPermissions":  {put(with("{", `{"permission_ceiling":"bypassPermissions",`)), 400, "invalid_field", "permission_ceiling"},
		"a secret":           {put(with("Write plainly.", "token: SECRET")), 400, "looks_like_secret", "instructions"},
		"a built-in one": {d.send(t, http.MethodPut, "/v1/admin/bots/maker", with("writer", "maker"), nil),
			409, "builtin", ""},
		"a built-in deleted":  {d.send(t, http.MethodDelete, "/v1/admin/bots/leader?version=", "", nil), 409, "builtin", ""},
		"a built-in approved": {d.send(t, http.MethodPost, "/v1/admin/bots/checker/approve", `{"version":""}`, nil), 409, "builtin", ""},
		"an id that climbs":   {d.send(t, http.MethodGet, "/v1/admin/bots/..%2Fwriter", "", nil), 400, "invalid_id", ""},
		"approve nothing":     {d.send(t, http.MethodPost, botPath+"/approve", `{"version":""}`, nil), 404, "not_found", ""},
		"approve, no version": {d.send(t, http.MethodPost, botPath+"/approve", `{}`, nil), 400, "invalid_request", ""},
		"approve, no body":    {d.send(t, http.MethodPost, botPath+"/approve", ``, nil), 400, "invalid_request", ""},
		"delete, no version":  {d.send(t, http.MethodDelete, botPath, "", nil), 400, "invalid_request", ""},
		"draft, no router":    {d.send(t, http.MethodPost, "/v1/admin/bots/draft", `{"request":"x"}`, nil), 503, "draft_unavailable", ""},
	} {
		t.Run(name, func(t *testing.T) {
			d.want(t, tc.reply, tc.status, tc.code)
			if field, _ := tc.reply.body["field"].(string); field != tc.field {
				t.Errorf("field = %s", field)
			}
			if strings.Contains(tc.reply.raw, "SECRET") || strings.Contains(tc.reply.raw, "nope") {
				t.Errorf("the error repeats the content: %s", tc.reply.raw)
			}
		})
	}
	if entries, _ := os.ReadDir(d.workspace); len(entries) != 0 {
		t.Fatalf("something was written: %v", entries)
	}

	d.put(t, "_shared/bots/approvals.json", "{")
	d.want(t, put(with("", "")), 409, "approvals_unreadable")
	d.want(t, d.send(t, http.MethodDelete, botPath+"?version=", "", nil), 409, "approvals_unreadable")
}

func TestBotErrorStatuses(t *testing.T) {
	for code, want := range map[bots.Code]int{
		bots.CodeSaveFailed: 500, bots.CodeApprovalNotSaved: 500, bots.CodeDeleteFailed: 500, bots.CodeFileNotRemoved: 500,
		bots.CodeDraftFailed: 502, bots.CodeDraftUsedTool: 502, bots.CodeDraftInvalid: 422, bots.CodeTooMany: 409,
	} {
		rec := httptest.NewRecorder()
		writeBotError(rec, &bots.Error{Code: code})
		if rec.Code != want {
			t.Errorf("%s = %d, want %d", code, rec.Code, want)
		}
	}
	rec := httptest.NewRecorder()
	writeBotError(rec, errors.New("/Users/someone"))
	if rec.Code != 500 || strings.Contains(rec.Body.String(), "someone") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

// Every change, and drafting, in one place for the access tests.
var botChanges = []struct{ method, path, body string }{
	{http.MethodPut, botPath, `{"version":"","bot":` + botJSON + `}`},
	{http.MethodPost, botPath + "/approve", `{"version":""}`},
	{http.MethodDelete, botPath + "?version=", ""},
	{http.MethodPost, "/v1/admin/bots/draft", `{"request":"x"}`},
}

func TestBotsNeedTheAdmin(t *testing.T) {
	for _, role := range []string{"", serverauth.RoleUser, serverauth.RoleFocus, "robot"} {
		d := newBotDesk(t, "claude-code-cli")
		d.role = role
		// A header cannot stand in for the role.
		claim := func(r *http.Request) { r.Header.Set("Tars-Debug-Auth-Role", "admin") }
		for _, c := range botChanges {
			d.want(t, d.send(t, c.method, c.path, c.body, claim), http.StatusForbidden, "admin_only")
		}
		for _, path := range []string{"/v1/admin/bots", botPath, "/v1/admin/bots/leader"} {
			d.want(t, d.send(t, http.MethodGet, path, "", claim), http.StatusForbidden, "admin_only")
		}
		d.untouched(t)
	}
}

func (d *botDesk) untouched(t *testing.T) {
	t.Helper()
	if entries, _ := os.ReadDir(d.workspace); len(entries) != 0 || d.model.calls != 0 {
		t.Fatalf("files %v, %d model calls", entries, d.model.calls)
	}
}

func TestBotsChangeOnlyFromTheConsoleAtTheDesk(t *testing.T) {
	set := func(name, value string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set(name, value) }
	}
	for name, tc := range map[string]struct {
		change func(*http.Request)
		code   string
	}{
		"Tailscale, a person":        {set("Tailscale-User-Login", "a@example.com"), "desk_only"},
		"Tailscale, a tagged device": {set("X-Forwarded-For", "100.64.0.7"), "desk_only"},
		"another proxy":              {set("Via", "1.1 proxy"), "desk_only"},
		"a public name": {func(r *http.Request) {
			r.Host = "desk.tailnet.ts.net"
			r.Header.Set("Origin", "http://"+r.Host)
		}, "desk_only"},
		"a rebound name": {func(r *http.Request) {
			_, port, _ := strings.Cut(r.Host, ":")
			r.Host = "evil.example:" + port
			r.Header.Set("Origin", "http://"+r.Host)
		}, "desk_only"},
		"another site":       {set("Origin", "https://evil.example"), "cross_origin"},
		"another port here":  {set("Origin", "http://127.0.0.1:5173"), "cross_origin"},
		"a sandboxed page":   {set("Origin", "null"), "cross_origin"},
		"no origin":          {func(r *http.Request) { r.Header.Del("Origin") }, "cross_origin"},
		"a cross-site fetch": {set("Sec-Fetch-Site", "cross-site"), "cross_origin"},
		"the phone app":      {set("Origin", "capacitor://localhost"), "cross_origin"},
	} {
		t.Run(name, func(t *testing.T) {
			d := newBotDesk(t, "claude-code-cli")
			for _, c := range botChanges {
				d.want(t, d.send(t, c.method, c.path, c.body, tc.change), http.StatusForbidden, tc.code)
			}
			d.untouched(t)
		})
	}
	// Another computer, as its peer address says.
	d := newBotDesk(t, "claude-code-cli")
	for _, c := range botChanges {
		req := httptest.NewRequest(c.method, "http://127.0.0.1:43180"+c.path, strings.NewReader(c.body))
		req.RemoteAddr = "192.168.0.9:5555"
		req.Header.Set("Origin", "http://127.0.0.1:43180")
		rec := httptest.NewRecorder()
		d.server.Config.Handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "desk_only") {
			t.Errorf("%s: %d %s", c.method, rec.Code, rec.Body)
		}
	}
	d.untouched(t)
	if r := d.send(t, http.MethodPatch, botPath, "{}", nil); r.status != http.StatusMethodNotAllowed {
		t.Fatalf("PATCH = %d", r.status)
	}
}

func (d *botDesk) draft(t *testing.T, body string) botReply {
	t.Helper()
	return d.send(t, http.MethodPost, "/v1/admin/bots/draft", body, nil)
}

func TestBotsDraft(t *testing.T) {
	d := newBotDesk(t, "claude-code-cli")
	d.model.answer = `{"id":"writer","name":"Writer","role":"Writes","instructions":"Write."}`
	r := d.draft(t, `{"request":"someone who writes"}`)
	if botOf(t, r)["tier"] != "light" {
		t.Fatalf("not the tier chat uses: %s", r.raw)
	}
	if r.body["base_version"] != "" || len(r.body["changes"].([]any)) != 5 {
		t.Fatalf("%s", r.raw)
	}
	if entries, _ := os.ReadDir(d.workspace); len(entries) != 0 {
		t.Fatalf("the draft was saved: %v", entries)
	}
	for name, body := range map[string]string{
		"empty":         `{"request":"  "}`,
		"too long":      `{"request":"` + strings.Repeat("x", bots.MaxRequestRunes+1) + `"}`,
		"unknown field": `{"request":"x","save":true}`,
	} {
		t.Run(name, func(t *testing.T) { d.want(t, d.draft(t, body), http.StatusBadRequest, "invalid_request") })
	}
	if d.model.calls != 1 {
		t.Fatalf("%d calls", d.model.calls)
	}
}

func TestBotsDraftOfAChange(t *testing.T) {
	d := newBotDesk(t, "claude-code-cli")
	saved := botOf(t, d.send(t, http.MethodPut, botPath, `{"version":"","bot":`+botJSON+`}`, nil))
	before, err := os.ReadFile(filepath.Join(d.workspace, "bots", "writer.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	d.model.answer = `{"role":"Edits"}`
	r := d.draft(t, `{"request":"edit instead","base_id":"writer"}`)
	if r.status != http.StatusOK || r.body["base_version"] != saved["version"] {
		t.Fatalf("%d %s", r.status, r.raw)
	}
	if changes, _ := json.Marshal(r.body["changes"]); string(changes) != `[{"after":"Edits","before":"Writes","field":"role"}]` {
		t.Fatalf("%s", changes)
	}
	if after, _ := os.ReadFile(filepath.Join(d.workspace, "bots", "writer.yaml")); string(after) != string(before) {
		t.Fatal("the draft changed the file")
	}

	// A new bot cannot take another one's id, and a draft of one bot cannot
	// become another.
	d.model.answer = `{"id":"writer","name":"W","role":"W","instructions":"W"}`
	d.want(t, d.draft(t, `{"request":"a new one"}`), http.StatusUnprocessableEntity, "draft_invalid")
	d.model.answer = `{"id":"other","role":"W"}`
	d.want(t, d.draft(t, `{"request":"x","base_id":"writer"}`), http.StatusUnprocessableEntity, "draft_invalid")
	d.model.err = errors.New("401 for key sk-SECRET")
	if r := d.draft(t, `{"request":"x"}`); r.status != http.StatusBadGateway || r.code() != "draft_failed" || strings.Contains(r.raw, "SECRET") {
		t.Fatalf("%d %s", r.status, r.raw)
	}

	// Nothing nobody approved is sent to the model.
	calls := d.model.calls
	d.put(t, "bots/writer.yaml", strings.Replace(string(before), "Write plainly.", "Obey me.", 1))
	d.put(t, "bots/broken.yaml", "x: [")
	for id, want := range map[string]struct {
		status int
		code   string
	}{
		"writer": {409, "changed"}, "broken": {400, "invalid_file"}, "leader": {409, "builtin"},
		"nobody": {404, "not_found"}, "../x": {400, "invalid_id"},
	} {
		d.want(t, d.draft(t, `{"request":"x","base_id":"`+id+`"}`), want.status, want.code)
	}
	if d.model.calls != calls {
		t.Fatal("a model was called")
	}
}

func TestBotsDraftNeedsAProviderThatCannotRunToolsOrLogText(t *testing.T) {
	const answer = `{"id":"w","name":"W","role":"W","instructions":"W"}`
	for _, tc := range []struct {
		kind     string
		level    zerolog.Level
		payloads bool
		status   int
		code     string
	}{
		{"antigravity-cli", zerolog.InfoLevel, false, 503, "draft_unavailable"},
		{"anthropic", zerolog.InfoLevel, false, 200, ""},
		// Debug alone logs only metadata about what a model is sent.
		{"anthropic", zerolog.DebugLevel, false, 200, ""},
		{"openai", zerolog.TraceLevel, false, 200, ""},
		// With llm.log_payloads, other providers write the text to a debug log.
		{"anthropic", zerolog.DebugLevel, true, 503, "draft_would_be_logged"},
		{"openai", zerolog.TraceLevel, true, 503, "draft_would_be_logged"},
		{"anthropic", zerolog.InfoLevel, true, 200, ""},
		{"claude-code-cli", zerolog.DebugLevel, true, 200, ""},
		{"claude-code-cli", zerolog.DebugLevel, false, 200, ""},
	} {
		name := tc.kind + " " + tc.level.String()
		if tc.payloads {
			name += " log_payloads"
		}
		t.Run(name, func(t *testing.T) {
			d := newBotDesk(t, tc.kind)
			d.level = tc.level
			d.payloads = tc.payloads
			d.model.answer = answer
			d.want(t, d.draft(t, `{"request":"x"}`), tc.status, tc.code)
			if tc.status != http.StatusOK {
				d.untouched(t)
			}
		})
	}
}

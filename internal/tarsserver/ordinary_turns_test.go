package tarsserver

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/devlikebear/tars/internal/casebridge"
	"github.com/devlikebear/tars/internal/pulse"
	"github.com/devlikebear/tars/internal/session"
	"github.com/rs/zerolog"
)

const ordinaryTurnsGolden = "testdata/ordinary_turns.golden"

// TestOrdinaryTurnsAreUnchanged runs every kind of turn that asks about a
// focus pipeline, in sessions that have none, and compares the answer, what
// the model was given and everything saved with what 04ccb563 did, the
// version before that check. This file uses nothing newer, so it runs there
// too. The golden file was written there: never rewrite it to make a change
// pass. TARS_WRITE_ORDINARY_TURNS=1 writes it.
func TestOrdinaryTurnsAreUnchanged(t *testing.T) {
	t.Setenv("TARS_HOME", t.TempDir())
	var got strings.Builder
	for _, tc := range ordinaryTurns() {
		f := newSwitchFixture(t)
		provider := &standInProvider{kind: "anthropic"}
		f.router.current = provider
		answer := tc.run(t, f, provider)
		fmt.Fprintf(&got, "=== %s\n%s\n", tc.name, normalizeOrdinary(f, answer+"\n"+ordinaryState(t, f, provider)))
	}
	if os.Getenv("TARS_WRITE_ORDINARY_TURNS") == "1" {
		if err := os.WriteFile(ordinaryTurnsGolden, []byte(got.String()), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(ordinaryTurnsGolden)
	if err != nil {
		t.Fatal(err)
	}
	gotLines, wantLines := strings.Split(got.String(), "\n"), strings.Split(string(want), "\n")
	section := ""
	for i := range max(len(gotLines), len(wantLines)) {
		g, w := "<end>", "<end>"
		if i < len(gotLines) {
			g = gotLines[i]
		}
		if i < len(wantLines) {
			w = wantLines[i]
		}
		if strings.HasPrefix(w, "=== ") {
			section = w
		}
		if g != w {
			t.Fatalf("%s, line %d\n got: %s\nwant: %s", section, i+1, g, w)
		}
	}
}

type ordinaryTurn struct {
	name string
	run  func(t *testing.T, f *switchFixture, p *standInProvider) string
}

func ordinaryTurns() []ordinaryTurn {
	chat := func(main bool, sessionID func(f *switchFixture) string, message string) func(*testing.T, *switchFixture, *standInProvider) string {
		return func(t *testing.T, f *switchFixture, _ *standInProvider) string {
			mainID := ""
			if main {
				mainID = f.sessID
			}
			h := newChatAPIHandlerWithRuntimeConfig(f.root, f.store, nil, f.router, zerolog.Nop(), 4, nil, mainID, defaultChatToolingOptions())
			return ordinaryRequest(t, h, "/v1/chat", fmt.Sprintf(`{"session_id":%q,"message":%q}`, sessionID(f), message))
		}
	}
	named := func(id string) func(*switchFixture) string { return func(*switchFixture) string { return id } }
	existing := func(f *switchFixture) string { return f.sessID }
	deps := func(f *switchFixture) chatHandlerDeps {
		return chatHandlerDeps{
			workspaceDir: f.root, store: f.store, router: f.router, maxIters: 2, logger: zerolog.Nop(),
			tooling: defaultChatToolingOptions(), cancelRegistry: newChatCancelRegistry(), turnFeeds: newChatTurnFeeds(),
		}
	}
	telegram := func(scope string, setup func(*switchFixture, *telegramInboundHandler)) func(*testing.T, *switchFixture, *standInProvider) string {
		return func(t *testing.T, f *switchFixture, p *standInProvider) string {
			h := newTelegramInboundHandler(f.root, f.store, p, nil, nil, nil, "open", zerolog.Nop())
			h.sessionScope = scope
			setup(f, h)
			text, id, err := h.processMessage(context.Background(), 11, "alice", "101", "", "hello")
			return fmt.Sprint(text, "|", id, "|", err)
		}
	}
	compact := func(admin bool, id func(*switchFixture) string) func(*testing.T, *switchFixture, *standInProvider) string {
		return func(t *testing.T, f *switchFixture, _ *standInProvider) string {
			for i := range 12 {
				if err := session.AppendMessage(f.store.TranscriptPath(f.sessID), session.Message{Role: "user", Content: fmt.Sprintf("message %d %s", i, strings.Repeat("x", 2000))}); err != nil {
					t.Fatal(err)
				}
			}
			if admin {
				h := newSessionAPIHandler(f.store, zerolog.Nop())
				return ordinaryRequest(t, h, "/v1/admin/sessions/"+id(f)+"/compact", "")
			}
			return ordinaryRequest(t, newCompactAPIHandler(f.root, f.store, nil, zerolog.Nop()), "/v1/compact", fmt.Sprintf(`{"session_id":%q}`, id(f)))
		}
	}
	return []ordinaryTurn{
		{"chat in a session", chat(false, existing, "hello")},
		{"chat with a slash message", chat(false, existing, "/nothing hello")},
		{"chat in main", chat(true, named("main"), "hello")},
		{"chat with no session, so main", chat(true, named(""), "hello")},
		{"chat in main, with no main session", chat(false, named("main"), "hello")},
		{"chat in a new session", chat(true, named("new"), "hello")},
		{"chat in a session that is gone", chat(true, named("gone"), "hello")},
		{"chat with an id outside the folder", chat(true, named("../gone"), "hello")},
		{"chat with an id that names no file", chat(true, named("not a file"), "hello")},
		{"a turn the server starts", func(t *testing.T, f *switchFixture, _ *standInProvider) string {
			resp, err := runServerChatTurn(context.Background(), deps(f), f.sessID, "hello", "")
			return fmt.Sprint(resp.Message.Content, "|", err)
		}},
		{"a turn the server starts in a session that is gone", func(t *testing.T, f *switchFixture, _ *standInProvider) string {
			_, err := runServerChatTurn(context.Background(), deps(f), "gone", "hello", "")
			return fmt.Sprint(errors.Is(err, session.ErrSessionNotFound))
		}},
		{"pulse", func(t *testing.T, f *switchFixture, _ *standInProvider) string {
			c := &sessionAutoResumeController{workspaceDir: f.root, store: f.store, logger: zerolog.Nop(), chatDeps: deps(f)}
			text, err := c.runAutoResumeTurn(context.Background(), pulse.StalledChatCandidate{SessionID: f.sessID}, "go on")
			return fmt.Sprint(text, "|", err)
		}},
		{"telegram in main", telegram("main", func(f *switchFixture, h *telegramInboundHandler) { h.mainSessionID = f.sessID })},
		{"telegram in a main session that is gone", telegram("main", func(_ *switchFixture, h *telegramInboundHandler) { h.mainSessionID = "gone" })},
		{"telegram with no session yet", telegram("per-user", func(*switchFixture, *telegramInboundHandler) {})},
		{"CASE, twice in one day", func(t *testing.T, f *switchFixture, _ *standInProvider) string {
			b := newCaseBridge(f.root, caseBridgeSources{}, zerolog.Nop())
			defer b.Close()
			d := deps(f)
			d.chatActivity = newChatActivity(f.store, nil)
			b.bind(d)
			var out strings.Builder
			for _, q := range []string{"first", "second"} {
				id, status, err := b.ask(q, "", casebridge.View{}, "")
				b.wg.Wait()
				fmt.Fprintln(&out, id, status, err, b.answer().Answer, b.answer().Error)
			}
			return out.String()
		}},
		{"compact", compact(false, existing)},
		{"compact a session that is gone", compact(false, named("gone"))},
		{"compact an id outside the folder", compact(false, named("../gone"))},
		{"compact from the admin route", compact(true, existing)},
		{"compact a session that is gone from the admin route", compact(true, named("gone"))},
	}
}

func ordinaryRequest(t *testing.T, h http.Handler, path, body string) string {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return fmt.Sprintf("%d\n%s", rec.Code, rec.Body.String())
}

// ordinaryState is what the model was given, every session, and every file
// of the sessions folder.
func ordinaryState(t *testing.T, f *switchFixture, p *standInProvider) string {
	t.Helper()
	var out strings.Builder
	for i, call := range p.calls {
		fmt.Fprintf(&out, "--- call %d, resume %q\n%s\n", i+1, call.resumeID, call.transcript)
	}
	all, err := f.store.ListAll()
	if err != nil {
		t.Fatal(err)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].CreatedAt.Before(all[j].CreatedAt) })
	for _, s := range all {
		fmt.Fprintf(&out, "--- session %s title=%q kind=%q hidden=%v mode=%q tier=%q isolation=%q\n", s.ID, s.Title, s.Kind, s.Hidden, s.PermissionMode, s.TierPin, s.Isolation)
		messages, err := session.ReadMessages(f.store.TranscriptPath(s.ID))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range messages {
			content := m.Content
			if len(content) > 400 {
				content = content[:400] + "…"
			}
			fmt.Fprintf(&out, "%s(%s): %s\n", m.Role, m.Origin, content)
		}
	}
	entries, err := os.ReadDir(filepath.Join(f.root, "sessions"))
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, e := range entries {
		_, kind, _ := strings.Cut(e.Name(), ".")
		kinds = append(kinds, kind)
	}
	sort.Strings(kinds)
	fmt.Fprintln(&out, "--- files:", strings.Join(kinds, " "))
	return out.String()
}

var (
	ordinaryTokens = regexp.MustCompile(`"([a-z_]*tokens[a-z_]*|latency_ms|tokens_before|tokens_after)":\d+`)
	ordinaryTimes  = regexp.MustCompile(`\d{4}-\d\d-\d\d[T ]\d\d:\d\d(:\d\d)?(\.\d+)?( ?(Z|[+-]\d\d:?\d\d))?( [A-Z]{2,4}\b)?`)
	ordinaryDates  = regexp.MustCompile(`\d{4}-\d\d-\d\d`)
	ordinaryMsgIDs = regexp.MustCompile(`"(turn_id|user_message_id|message_id)":"[^"]+"`)
)

// normalizeOrdinary replaces what differs between two runs of one version.
func normalizeOrdinary(f *switchFixture, text string) string {
	text = strings.ReplaceAll(text, f.root, "<workspace>")
	all, _ := f.store.ListAll()
	sort.Slice(all, func(i, j int) bool { return all[i].CreatedAt.Before(all[j].CreatedAt) })
	for i, s := range all {
		text = strings.ReplaceAll(text, s.ID, fmt.Sprintf("<session %d>", i+1))
	}
	text = ordinaryTokens.ReplaceAllString(text, `"$1":0`)
	text = ordinaryMsgIDs.ReplaceAllString(text, `"$1":"<id>"`)
	text = ordinaryTimes.ReplaceAllString(text, "<time>")
	text = ordinaryDates.ReplaceAllString(text, "<date>")
	return string(bytes.TrimSpace([]byte(text)))
}

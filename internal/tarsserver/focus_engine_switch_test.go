package tarsserver

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/config"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/ops"
	"github.com/devlikebear/tars/internal/session"
	"github.com/devlikebear/tars/pkg/llm"
	"github.com/rs/zerolog"
)

var engineTiers = map[string]string{
	"heavy": "claude-code-cli", "standard": "claude-code-cli", "light": "anthropic", "codex": "codex-cli",
}

func TestPickSecondEngine(t *testing.T) {
	ready := func(ok bool) func() bool { return func() bool { return ok } }
	cases := []struct {
		name, optIn, session string
		tiers                map[string]string
		codex                bool
		want                 focuspipeline.EngineSwitch
		ok                   bool
	}{
		{"codex when ready", "auto", "standard", engineTiers, true,
			focuspipeline.EngineSwitch{From: "claude-code-cli", FromTier: "standard", To: "codex-cli", ToTier: "codex"}, true},
		{"same engine on heavy without codex", "auto", "standard", engineTiers, false,
			focuspipeline.EngineSwitch{From: "claude-code-cli", FromTier: "standard", To: "claude-code-cli", ToTier: "heavy", Fresh: true}, true},
		{"same tier when heavy is another engine", "auto", "light", engineTiers, false,
			focuspipeline.EngineSwitch{From: "anthropic", FromTier: "light", To: "anthropic", ToTier: "light", Fresh: true}, true},
		{"from codex never to codex", "auto", "codex", engineTiers, true,
			focuspipeline.EngineSwitch{From: "codex-cli", FromTier: "codex", To: "codex-cli", ToTier: "codex", Fresh: true}, true},
		{"a named tier", "light", "standard", engineTiers, true,
			focuspipeline.EngineSwitch{From: "claude-code-cli", FromTier: "standard", To: "anthropic", ToTier: "light"}, true},
		{"an unknown named tier", "nope", "standard", engineTiers, true, focuspipeline.EngineSwitch{}, false},
		{"an unknown session tier", "auto", "", engineTiers, true, focuspipeline.EngineSwitch{}, false},
	}
	for _, c := range cases {
		got, ok := pickSecondEngine(c.optIn, c.session, c.tiers, ready(c.codex))
		if ok != c.ok || got != c.want {
			t.Errorf("%s: got %+v, %v; want %+v, %v", c.name, got, ok, c.want, c.ok)
		}
	}
	// Codex is not asked about when no tier runs on it.
	asked := false
	if _, ok := pickSecondEngine("auto", "standard", map[string]string{"standard": "anthropic"}, func() bool { asked = true; return true }); !ok || asked {
		t.Fatalf("ok=%v asked=%v", ok, asked)
	}
}

func TestFocusEngineSetup(t *testing.T) {
	for optIn, want := range map[string]string{"": "auto", "auto": "auto", "off": "", "OFF": "", "heavy": "heavy"} {
		if got := (&focusEngineSetup{optIn: optIn}).pipelineOptIn(); got != want {
			t.Errorf("%q: %q", optIn, got)
		}
	}
	if (*focusEngineSetup)(nil).pipelineOptIn() != "" {
		t.Fatal("no setup opts in")
	}
	var cfg config.Config
	cfg.FocusSecondEngine, cfg.LLMDefaultTier = "auto", "standard"
	cfg.LLMProviders = map[string]config.LLMProviderSettings{"cc": {Kind: "claude-code-cli"}, "cx": {Kind: "codex-cli"}}
	cfg.LLMTiers = map[string]config.LLMTierBinding{
		"standard": {Provider: "cc", Model: "sonnet"},
		"codex":    {Provider: "cx", Model: "gpt-5.6-luna"},
	}
	setup := newFocusEngineSetup(cfg)
	if setup.chatTier != "standard" || setup.tiers["codex"] != "codex-cli" || setup.tiers["standard"] != "claude-code-cli" || setup.codex == nil {
		t.Fatalf("setup = %+v", setup)
	}
	cfg.LLMRoleDefaults = map[string]string{string(llm.RoleChatMain): "codex"}
	if got := newFocusEngineSetup(cfg).chatTier; got != "codex" {
		t.Fatalf("chat tier = %q", got)
	}
}

// A step that keeps failing switches engines once, the second engine's
// turns go on, and when it fails the same way the task holds at C4.
func TestFocusGoalSwitchesEnginesThenHolds(t *testing.T) {
	repo := goalRepo(t)
	d, id, current := goalRepoDriver(t, stageReply, repo)
	d.engines = &focusEngineSetup{optIn: "auto", chatTier: "standard", tiers: engineTiers,
		codex: func(context.Context) llm.CodexCLIState {
			yes := true
			return llm.CodexCLIState{Installed: true, SignedIn: &yes}
		}}
	var mu sync.Mutex
	var audited []string
	d.audit = func(e ops.AutomationAuditEntry) {
		mu.Lock()
		audited = append(audited, e.Result)
		mu.Unlock()
	}
	if _, _, err := focusStoreFor(d.sessions).Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		p.CriticalStops, p.SecondEngine = true, focuspipeline.SecondEngineAuto
		return p, nil
	}); err != nil {
		t.Fatal(err)
	}
	startGoal(t, d, d.sessions, id, 0)

	waitFor(t, "the critical stop", func() bool { return current().GoalHeld() })
	waitDriverIdle(t, d, id)
	p := current()
	sw := p.EngineSwitched
	if sw == nil || sw.To != "codex-cli" || sw.ToTier != "codex" || sw.From != "claude-code-cli" || sw.Stage != focuspipeline.StageBuild {
		t.Fatalf("switch = %+v", sw)
	}
	if p.Critical.Reason != focuspipeline.GoalEndSecondEngineFailed || p.Critical.Kind != focuspipeline.CriticalRepetition {
		t.Fatalf("critical = %+v", p.Critical)
	}
	notices := 0
	for _, c := range p.Cards {
		if c.Title == focuspipeline.NoticeEngineSwitched {
			notices++
		}
	}
	if notices != 1 {
		t.Fatalf("switch notices = %d", notices)
	}
	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(strings.Join(audited, ","), "engine_switched") {
		t.Fatalf("audit = %v", audited)
	}
}

// No engine to pick: goal mode goes on as without the opt-in.
func TestFocusGoalWithoutASecondEngineHoldsAsBefore(t *testing.T) {
	repo := goalRepo(t)
	d, id, current := goalRepoDriver(t, stageReply, repo)
	d.engines = &focusEngineSetup{optIn: "nope", chatTier: "standard", tiers: engineTiers}
	if _, _, err := focusStoreFor(d.sessions).Update(id, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		p.CriticalStops, p.SecondEngine = true, "nope"
		return p, nil
	}); err != nil {
		t.Fatal(err)
	}
	startGoal(t, d, d.sessions, id, 0)
	waitFor(t, "the critical stop", func() bool { return current().GoalHeld() })
	waitDriverIdle(t, d, id)
	if p := current(); p.EngineSwitched != nil || p.Critical.Reason == focuspipeline.GoalEndSecondEngineFailed {
		t.Fatalf("switch = %+v, critical = %+v", p.EngineSwitched, p.Critical)
	}
	if (&focusDriver{}).switchEngine("x", focuspipeline.Pipeline{}, "repeated") {
		t.Fatal("a driver without a setup switched")
	}
}

// The second engine's conversation is used only while it works on the
// pipeline that owns it, and its first turn is told what it takes over.
func TestFocusEngineConversation(t *testing.T) {
	store := session.NewStore(t.TempDir())
	sess := focusSession(t, store, "ship it")
	ctx, err := focusEngineTurnContext(context.Background(), store, pipelineOf(t, store, sess.ID))
	if err != nil {
		t.Fatal(err)
	}
	// Not switched: refused.
	if _, err := turnConversation(ctx, store, sess.ID); err == nil {
		t.Fatal("an engine conversation was used without a switch")
	}
	if _, _, err := focusStoreFor(store).Update(sess.ID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		p.EngineSwitched = &focuspipeline.EngineSwitch{Stage: p.Current, Reason: focuspipeline.BlockedRepeated, At: time.Now()}
		return p, nil
	}); err != nil {
		t.Fatal(err)
	}
	conv, err := turnConversation(ctx, store, sess.ID)
	if err != nil || conv == nil || !conv.engine {
		t.Fatalf("conversation = %+v, %v", conv, err)
	}
	// Another session cannot use it.
	other := focusSession(t, store, "other")
	if _, err := turnConversation(ctx, store, other.ID); err == nil {
		t.Fatal("another pipeline used the engine conversation")
	}
	if got := focusEngineHandoff(conv, store, sess.ID, true); !strings.Contains(got, "<focus-engine-switch>") {
		t.Fatalf("handoff = %q", got)
	}
	if focusEngineHandoff(conv, store, sess.ID, false) != "" || focusEngineHandoff(nil, store, sess.ID, true) != "" {
		t.Fatal("handoff on a later turn or an ordinary one")
	}
	// The same conversation the next time.
	again, err := focusEngineTurnContext(context.Background(), store, pipelineOf(t, store, sess.ID))
	if err != nil {
		t.Fatal(err)
	}
	conv2, _ := turnConversation(again, store, sess.ID)
	if conv2 == nil || conv2.id != conv.id {
		t.Fatalf("a second conversation: %+v vs %+v", conv2, conv)
	}
	if got := privateTitle(session.PrivateEngine, "", "Ship"); got != "Second engine · Ship" {
		t.Fatalf("title = %q", got)
	}
}

// A pipeline created with critical stops carries the engine switch's
// opt-in; without them, or with the switch off, it carries none.
func TestFocusCreateCarriesTheEngineSwitch(t *testing.T) {
	for _, c := range []struct {
		optIn, body, want string
	}{
		{"", `"goal_mode":true,"critical_stops":true`, focuspipeline.SecondEngineAuto},
		{"codex", `"goal_mode":true,"critical_stops":true`, "codex"},
		{"off", `"goal_mode":true,"critical_stops":true`, ""},
		{"", `"goal_mode":true`, ""},
	} {
		f := newWorktreeFixture(t)
		d := newFocusDriver(zerolog.Nop())
		t.Cleanup(func() { d.Close(context.Background()) })
		d.sessions = f.store
		d.engines = &focusEngineSetup{optIn: c.optIn}
		h := newFocusPipelineHandler(f.store, f.c, d, zerolog.Nop())
		rec := focusRequest(t, h, http.MethodPost, "/v1/focus/pipelines", `{"goal":"g","cwd":`+jsonString(f.repo)+`,`+c.body+`}`, true)
		if rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
			t.Fatalf("%+v: create = %d %s", c, rec.Code, rec.Body.String())
		}
		var resp struct {
			Pipeline focuspipeline.Pipeline `json:"pipeline"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if resp.Pipeline.SecondEngine != c.want {
			t.Errorf("%+v: second engine = %q", c, resp.Pipeline.SecondEngine)
		}
	}
}

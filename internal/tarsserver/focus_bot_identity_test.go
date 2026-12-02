package tarsserver

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/bots"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/session"
	"github.com/devlikebear/tars/pkg/llm"
	"github.com/rs/zerolog"
)

const plannerRole = "You plan carefully. PLANNER-ROLE-4471"

// identityServer is a stopped teamServer whose planner sets its own instructions and
// the heavy tier, and whose built-ins set nothing, as their real records do.
func identityServer(t *testing.T, plannerTier string) *realServer {
	t.Helper()
	s := newRealServer(t)
	if err := os.Remove(pipelinePath(s.store, s.task)); err != nil {
		t.Fatal(err)
	}
	p := focuspipeline.New(s.task, "goal", time.Now())
	for i := range p.Stages {
		if p.Stages[i].ID == focuspipeline.StagePlan {
			p.Stages[i].Bot = "planner"
		}
	}
	p, err := focuspipeline.WithDefaultBots(p)
	if err != nil {
		t.Fatal(err)
	}
	var records []bots.Record
	for _, id := range p.BotIDs() {
		record := bots.Record{ID: id, Name: id, Role: "a role"}
		if id == "planner" {
			record.Instructions, record.Tier = plannerRole, plannerTier
		}
		records = append(records, record)
	}
	if p, err = focuspipeline.WithBots(p, records); err != nil {
		t.Fatal(err)
	}
	saveFocus(t, s.store, p)
	// Stopped, so no turn of the driver's runs after one of the test's.
	botPipelineIn(t, s, "stopped", "planner")
	return s
}

func (s *realServer) botTurn(t *testing.T, bot string) *httptest.ResponseRecorder {
	t.Helper()
	conv, err := focusBotConversation(s.store, s.task, bot)
	if err != nil {
		t.Fatal(err)
	}
	return s.chatIn(t, s.task, "go on", &conv)
}

// A bot's turn runs as that bot: its own instructions are the turn's
// "Agent role" section and its own tier serves the turn, on its first turn
// too (no first-message guess). A built-in sets neither and runs on the
// usual tier. Neither changes the pipeline session's pinned tier.
func TestRealServer_ABotsTurnRunsWithItsOwnInstructionsAndTier(t *testing.T) {
	s := identityServer(t, "heavy")
	start := len(s.router.askedTiers())
	if rec := s.botTurn(t, "planner"); rec.Code != http.StatusOK {
		t.Fatalf("planner = %d %s", rec.Code, rec.Body)
	}
	call := s.lastCall(t)
	if !strings.Contains(call.text, "## Agent role\n"+plannerRole) {
		t.Fatalf("the planner's turn has no role section: %.400s", call.text)
	}
	if tiers := s.router.askedTiers()[start:]; !slices.Contains(tiers, "heavy") || slices.Contains(tiers, "role:chat_main") {
		t.Fatalf("tiers asked = %v, want the planner's heavy and not the chat's own", tiers)
	}

	before := len(s.router.askedTiers())
	if rec := s.botTurn(t, "maker"); rec.Code != http.StatusOK {
		t.Fatalf("maker = %d %s", rec.Code, rec.Body)
	}
	call = s.lastCall(t)
	if strings.Contains(call.text, "## Agent role") || strings.Contains(call.text, "PLANNER-ROLE") {
		t.Fatalf("a built-in's turn has a role section: %.400s", call.text)
	}
	// Its first turn would otherwise get a first-message tier guess.
	asked := s.router.askedTiers()[before:]
	if !slices.Contains(asked, "role:chat_main") {
		t.Fatalf("a built-in's turn asked %v, want the chat's own tier", asked)
	}
	for _, tier := range asked {
		if !strings.HasPrefix(tier, "role:") {
			t.Fatalf("a built-in ran on tier %q, want the usual one (asked %v)", tier, asked)
		}
	}
	if sess, _ := s.store.Get(s.task); sess.TierPin != "" {
		t.Fatalf("the pipeline session's tier was pinned to %q", sess.TierPin)
	}
	// The pipeline's own conversation never saw the role.
	if strings.Contains(transcriptOf(t, s.store, s.task), "PLANNER-ROLE") {
		t.Fatal("the role reached the pipeline session")
	}
}

// A bot whose engine cannot be used now runs no turn and never another
// engine: its tier not set up, an engine bots cannot use, or a CLI engine
// whose program is gone. Nothing is saved and no model is called.
func TestRealServer_ABotTurnOnAnEngineItCannotUseIsRefused(t *testing.T) {
	for name, set := range map[string]func(t *testing.T, s *realServer){
		"its tier not set up": func(_ *testing.T, s *realServer) { s.router.kinds = map[llm.Tier]string{"heavy": ""} },
		"antigravity-cli": func(_ *testing.T, s *realServer) {
			s.router.kinds = map[llm.Tier]string{"heavy": "antigravity-cli"}
		},
		"its program gone": func(t *testing.T, s *realServer) {
			s.router.kinds = map[llm.Tier]string{"heavy": "claude-code-cli"}
			t.Setenv("CLAUDE_CODE_CLI_PATH", "/nonexistent/tars-test/claude")
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := identityServer(t, "heavy")
			set(t, s)
			conv, err := focusBotConversation(s.store, s.task, "planner")
			if err != nil {
				t.Fatal(err)
			}
			before := filesUnder(t, s.root)
			wantTurnRefused(t, s.chatIn(t, s.task, "go on", &conv), errBotUnavailable.code)
			wantUnchanged(t, s.root, before)
			if s.modelCalls() != 0 {
				t.Fatal("a model was called")
			}
		})
	}
	// The usual engine is checked for a built-in too.
	s := identityServer(t, "heavy")
	s.router.provider = "antigravity-cli"
	conv, err := focusBotConversation(s.store, s.task, "maker")
	if err != nil {
		t.Fatal(err)
	}
	wantTurnRefused(t, s.chatIn(t, s.task, "go on", &conv), errBotUnavailable.code)
	// A plain pipeline on the same engine is not a bot's turn.
	plain := newRealServer(t)
	plain.router.provider = "antigravity-cli"
	if rec := plain.chatIn(t, plain.task, "go on", nil); rec.Code != http.StatusOK {
		t.Fatalf("a plain pipeline = %d %s", rec.Code, rec.Body)
	}
}

// A conversation saved for a bot the pipeline does not have runs no turn,
// rather than running as a bot with no instructions.
func TestRealServer_AConversationOfABotThePipelineLacksRunsNoTurn(t *testing.T) {
	s := identityServer(t, "heavy")
	stranger, err := s.store.CreatePrivate(session.PrivateOwner{OwnerSessionID: s.task, Purpose: session.PrivateBot, BotID: "stranger"})
	if err != nil {
		t.Fatal(err)
	}
	conv := botConversation{id: stranger.ID, access: session.NewPrivateAccess(stranger.ID, s.task, session.PrivateBot, "stranger")}
	before := filesUnder(t, s.root)
	wantTurnRefused(t, s.chatIn(t, s.task, "go on", &conv), errBotConversation.(*sessionTurnError).code)
	wantUnchanged(t, s.root, before)
	if s.modelCalls() != 0 {
		t.Fatal("a model was called")
	}
}

// The driver stops at a blocked gate that says the bot was unavailable, and
// goal mode ends there instead of retrying.
func TestTheDriverStopsAtABotItCannotRun(t *testing.T) {
	s := identityServer(t, "heavy")
	s.router.kinds = map[llm.Tier]string{"heavy": ""}
	p, _, _ := focusStoreFor(s.store).Get(s.task)
	p.Worker, p.PendingTurn = "planner", "plan it"
	for i := range p.Stages {
		if p.Stages[i].ID == p.Current {
			p.Stages[i].Status = focuspipeline.StatusActive
		}
	}
	saveFocus(t, s.store, p)
	err := s.api.focusDriver.runTurn(context.Background(), s.task, "plan it")
	if !errors.Is(err, errBotUnavailable) {
		t.Fatalf("runTurn = %v", err)
	}
	s.api.focusDriver.turnFailed(s.task, err, zerolog.Nop())
	p, _, _ = focusStoreFor(s.store).Get(s.task)
	fact := p.UsageLimitStop()
	if p.OpenGate != focuspipeline.GateBlocked || fact != nil {
		t.Fatalf("gate %q, usage limit %v", p.OpenGate, fact)
	}
	p.GoalMode = &focuspipeline.GoalMode{Enabled: true, MaxPushes: 20}
	if step := focuspipeline.NextGoalStep(p, time.Now()); step.Kind != focuspipeline.GoalEnd || step.Reason != focuspipeline.GoalEndBotUnavailable {
		t.Fatalf("goal step = %+v", step)
	}
}

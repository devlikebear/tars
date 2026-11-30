package tarsserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/agentruntime"
	"github.com/devlikebear/tars/internal/agentruntime/agentruntimetest"
	"github.com/devlikebear/tars/internal/llm"
	"github.com/devlikebear/tars/internal/pulse"
	"github.com/devlikebear/tars/internal/session"
	"github.com/devlikebear/tars/internal/usage"
	"github.com/rs/zerolog"
)

// standInCall is what a stand-in provider was given for one call.
type standInCall struct {
	resumeID string
	// transcript is every message's text, one per line.
	transcript string
}

// standInProvider acts like one provider: a resumable one names its own
// upstream session, a native one names none.
type standInProvider struct {
	kind  string
	model string
	calls []standInCall
	// fail, when set, decides the next call's error from the session the
	// call ran in; it is used once.
	fail func(sessionID string) error
	// lost sessions cannot be resumed: like claude-code-cli, the call then
	// starts a fresh one.
	lost   map[string]bool
	minted int
}

func (p *standInProvider) Ask(context.Context, string) (string, error) { return "", nil }

func (p *standInProvider) Chat(_ context.Context, msgs []llm.ChatMessage, opts llm.ChatOptions) (llm.ChatResponse, error) {
	var texts []string
	for _, m := range msgs {
		if m.Role != "system" {
			texts = append(texts, m.Role+": "+m.Content)
		}
	}
	p.calls = append(p.calls, standInCall{resumeID: opts.ResumeSessionID, transcript: strings.Join(texts, "\n")})
	id := ""
	if llm.SupportsCapability(p.kind, llm.CapSessionResume) {
		id = opts.ResumeSessionID
		if id == "" || p.lost[id] {
			p.minted++
			id = fmt.Sprintf("%s-%d", p.kind, p.minted)
		}
	}
	if fail := p.fail; fail != nil {
		p.fail = nil
		if err := fail(id); err != nil {
			return llm.ChatResponse{}, err
		}
	}
	return llm.ChatResponse{
		Message:   llm.ChatMessage{Role: "assistant", Content: fmt.Sprintf("%s reply %d", p.kind, len(p.calls))},
		SessionID: id,
	}, nil
}

// switchRouter serves whichever stand-in the test picked for the next turn.
type switchRouter struct {
	current *standInProvider
}

func (r *switchRouter) resolve() (llm.Client, llm.TierResolution, error) {
	return r.current, llm.TierResolution{
		Tier: llm.TierStandard, Provider: r.current.kind, Model: r.current.model,
	}, nil
}

// Only chat turns get the stand-in: a goal's judge or a critic must not
// count as one of its calls.
func (r *switchRouter) ClientFor(role llm.Role) (llm.Client, llm.TierResolution, error) {
	if role != llm.RoleChatMain {
		return nil, llm.TierResolution{}, errors.New("not configured")
	}
	return r.resolve()
}
func (r *switchRouter) ClientForTier(llm.Tier) (llm.Client, llm.TierResolution, error) {
	return r.resolve()
}
func (r *switchRouter) TierForRole(llm.Role) llm.Tier { return llm.TierStandard }
func (r *switchRouter) DefaultTier() llm.Tier         { return llm.TierStandard }

// switchFixture drives whole chat turns of one session through the HTTP
// handler, on whichever stand-in each turn names.
type switchFixture struct {
	t       *testing.T
	root    string
	store   *session.Store
	router  *switchRouter
	handler http.Handler
	sessID  string
	turns   int
}

func newSwitchFixture(t *testing.T) *switchFixture {
	t.Helper()
	f := &switchFixture{t: t, root: t.TempDir(), router: &switchRouter{}}
	f.restart(defaultChatToolingOptions())
	sess, err := f.store.Create("switching")
	if err != nil {
		t.Fatal(err)
	}
	f.sessID = sess.ID
	return f
}

// restart builds a new store and handler over the same files.
func (f *switchFixture) restart(tooling chatToolingOptions) {
	f.store = session.NewStore(f.root)
	f.handler = newChatAPIHandlerWithRuntimeConfig(f.root, f.store, nil, f.router, zerolog.Nop(), 4, nil, "", tooling)
}

// turn sends one message on p and returns what p was given.
func (f *switchFixture) turn(p *standInProvider) standInCall {
	f.t.Helper()
	f.turns++
	f.router.current = p
	before := len(p.calls)
	postChatTo(f.t, f.handler, fmt.Sprintf(`{"session_id":%q,"message":"question %d"}`, f.sessID, f.turns))
	if len(p.calls) != before+1 {
		f.t.Fatalf("turn %d: %s got %d calls, want 1", f.turns, p.kind, len(p.calls)-before)
	}
	return p.calls[before]
}

func (f *switchFixture) stored() session.Session {
	f.t.Helper()
	sess, err := f.store.Get(f.sessID)
	if err != nil {
		f.t.Fatal(err)
	}
	return sess
}

func (f *switchFixture) wantFresh(call standInCall, transcript ...string) {
	f.t.Helper()
	if call.resumeID != "" {
		f.t.Fatalf("turn %d resumed %q, want a fresh start with the transcript", f.turns, call.resumeID)
	}
	for _, want := range transcript {
		if !strings.Contains(call.transcript, want) {
			f.t.Fatalf("turn %d transcript is missing %q:\n%s", f.turns, want, call.transcript)
		}
	}
}

func (f *switchFixture) wantResume(call standInCall, id string) {
	f.t.Helper()
	if call.resumeID != id {
		f.t.Fatalf("turn %d resumed %q, want %q", f.turns, call.resumeID, id)
	}
}

// Leaving a provider kind and coming back starts fresh once, with the turns
// made in between, and then resumes again.
func TestChatUpstream_SwitchAwayAndBack(t *testing.T) {
	cases := []struct{ name, a, b, bAgain string }{
		{"claude to a native provider", "claude-code-cli", "anthropic", ""},
		{"claude to another native provider", "claude-code-cli", "openai-codex", ""},
		{"antigravity to a native provider", "antigravity-cli", "gemini-native", ""},
		{"claude to antigravity", "claude-code-cli", "antigravity-cli", "antigravity-cli-1"},
		{"antigravity to claude", "antigravity-cli", "claude-code-cli", "claude-code-cli-1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newSwitchFixture(t)
			a, b := &standInProvider{kind: tc.a}, &standInProvider{kind: tc.b}
			f.wantFresh(f.turn(a))
			f.wantResume(f.turn(a), tc.a+"-1")
			// B never gets A's id, and does get A's turns.
			f.wantFresh(f.turn(b), "question 1", tc.a+" reply 2")
			if got := f.turn(b); got.resumeID != tc.bAgain {
				t.Fatalf("second %s turn resumed %q, want %q", tc.b, got.resumeID, tc.bAgain)
			}
			// Back on A: B's turns are in the transcript it starts from.
			f.wantFresh(f.turn(a), "question 3", tc.b+" reply 1", "question 4", tc.b+" reply 2")
			f.wantResume(f.turn(a), tc.a+"-2")
		})
	}
}

// chatFailures are the ways a provider's call ends without succeeding.
var chatFailures = map[string]error{
	"error":   errors.New("boom"),
	"timeout": errors.New("claude-code-cli request: cli timed out: no output for 15m0s"),
	"cancel":  context.Canceled,
}

// A turn that fails, times out or is cancelled on either side of a switch
// still counts as a turn on that kind.
func TestChatUpstream_SwitchAroundAFailedTurn(t *testing.T) {
	for name, cause := range chatFailures {
		named := func(id string) error {
			if id == "" {
				return cause
			}
			return &llm.UpstreamSessionError{SessionID: id, Err: cause}
		}
		unnamed := func(string) error { return cause }

		t.Run(name+" before the switch", func(t *testing.T) {
			f := newSwitchFixture(t)
			claude, native := &standInProvider{kind: "claude-code-cli", fail: named}, &standInProvider{kind: "anthropic"}
			f.turn(claude)
			f.wantFresh(f.turn(native), "question 1")
			f.wantFresh(f.turn(claude), "question 2", "anthropic reply 1")
		})
		t.Run(name+" on the native side", func(t *testing.T) {
			f := newSwitchFixture(t)
			claude, native := &standInProvider{kind: "claude-code-cli"}, &standInProvider{kind: "anthropic", fail: unnamed}
			f.turn(claude)
			f.turn(native)
			f.wantFresh(f.turn(claude), "question 1", "question 2")
		})
		t.Run(name+" on the other CLI, which saved its session", func(t *testing.T) {
			f := newSwitchFixture(t)
			claude, agy := &standInProvider{kind: "claude-code-cli"}, &standInProvider{kind: "antigravity-cli", fail: named}
			f.turn(claude)
			f.wantFresh(f.turn(agy), "question 1")
			f.wantResume(f.turn(agy), "antigravity-cli-1")
			f.wantFresh(f.turn(claude), "question 2", "question 3", "antigravity-cli reply 2")
		})
		t.Run(name+" on the other CLI before it named a session", func(t *testing.T) {
			f := newSwitchFixture(t)
			claude, agy := &standInProvider{kind: "claude-code-cli"}, &standInProvider{kind: "antigravity-cli", fail: unnamed}
			f.turn(claude)
			f.turn(agy)
			// The agent loop must not hand claude's id back on agy's error.
			if sess := f.stored(); sess.UpstreamSessionID != "" {
				t.Fatalf("stored %q after a failed antigravity turn, want none", sess.UpstreamSessionID)
			}
			f.wantFresh(f.turn(agy), "question 1", "question 2")
		})
		t.Run(name+" on the way back", func(t *testing.T) {
			f := newSwitchFixture(t)
			claude, native := &standInProvider{kind: "claude-code-cli"}, &standInProvider{kind: "anthropic"}
			f.turn(claude)
			f.turn(native)
			claude.fail = named
			f.wantFresh(f.turn(claude), "anthropic reply 1")
			// The failed call saved a session that has the whole transcript.
			f.wantResume(f.turn(claude), "claude-code-cli-2")
		})
		t.Run(name+" without a switch keeps resuming", func(t *testing.T) {
			f := newSwitchFixture(t)
			claude := &standInProvider{kind: "claude-code-cli"}
			f.turn(claude)
			claude.fail = unnamed
			f.wantResume(f.turn(claude), "claude-code-cli-1")
			f.wantResume(f.turn(claude), "claude-code-cli-1")
		})
	}
}

// Another model, tier or provider alias of the same kind is another client
// of that kind, and keeps resuming.
func TestChatUpstream_SameKindKeepsResuming(t *testing.T) {
	for _, kind := range []string{"claude-code-cli", "antigravity-cli"} {
		f := newSwitchFixture(t)
		one := &standInProvider{kind: kind, model: "one"}
		f.turn(one)
		two := &standInProvider{kind: kind, model: "two"}
		f.wantResume(f.turn(two), kind+"-1")
	}
}

// When the CLI no longer has the stored session and starts another, the new
// one is stored and a later switch still ends it.
func TestChatUpstream_FailedResumeThenSwitch(t *testing.T) {
	f := newSwitchFixture(t)
	claude, native := &standInProvider{kind: "claude-code-cli"}, &standInProvider{kind: "anthropic"}
	f.turn(claude)
	claude.lost = map[string]bool{"claude-code-cli-1": true}
	f.wantResume(f.turn(claude), "claude-code-cli-1")
	f.wantResume(f.turn(claude), "claude-code-cli-2")
	f.turn(native)
	f.wantFresh(f.turn(claude), "anthropic reply 1")
}

// The decision is on disk: a restart between any two turns changes nothing.
func TestChatUpstream_RestartBetweenTurns(t *testing.T) {
	f := newSwitchFixture(t)
	claude, native := &standInProvider{kind: "claude-code-cli"}, &standInProvider{kind: "anthropic"}
	f.turn(claude)
	f.restart(defaultChatToolingOptions())
	f.wantResume(f.turn(claude), "claude-code-cli-1")
	f.turn(native)
	f.restart(defaultChatToolingOptions())
	f.wantFresh(f.turn(claude), "anthropic reply 1")
	f.restart(defaultChatToolingOptions())
	f.wantResume(f.turn(claude), "claude-code-cli-2")
}

// The switch is recorded before the other provider runs, so a server that
// dies during that turn cannot resume past it.
func TestChatUpstream_SwitchIsSavedBeforeTheCall(t *testing.T) {
	f := newSwitchFixture(t)
	claude, native := &standInProvider{kind: "claude-code-cli"}, &standInProvider{kind: "anthropic"}
	f.turn(claude)
	during := "not called"
	native.fail = func(string) error {
		during = f.stored().UpstreamSessionID
		return nil
	}
	f.turn(native)
	if during != "" {
		t.Fatalf("stored id while the native turn ran = %q, want none", during)
	}
}

// A compaction rewrites the transcript, not the upstream session: the same
// kind goes on resuming, and a switch afterwards starts from the summary.
func TestChatUpstream_CompactionBetweenTurns(t *testing.T) {
	f := newSwitchFixture(t)
	claude, native := &standInProvider{kind: "claude-code-cli"}, &standInProvider{kind: "anthropic"}
	compact := func() {
		t.Helper()
		result, err := session.CompactTranscript(f.store.TranscriptPath(f.sessID), session.MinKeepRecentMessages, time.Now())
		if err != nil || !result.Compacted {
			t.Fatalf("compact = %+v, %v", result, err)
		}
	}
	for range session.MinKeepRecentMessages + 2 {
		f.turn(claude)
	}
	compact()
	f.wantResume(f.turn(claude), "claude-code-cli-1")
	f.turn(native)
	compact()
	f.wantFresh(f.turn(claude), "anthropic reply 1")
}

// Telegram, pulse and agent runs put turns in the transcript without the
// upstream session, even on the kind that made it.
func TestChatUpstream_TurnsOutsideTheUpstreamSession(t *testing.T) {
	cases := map[string]func(t *testing.T, f *switchFixture, p *standInProvider){
		"telegram": func(t *testing.T, f *switchFixture, p *standInProvider) {
			h := newTelegramInboundHandler(f.root, f.store, p, nil, nil, nil, "open", zerolog.Nop())
			h.sessionScope, h.mainSessionID = "main", f.sessID
			if _, _, err := h.processMessage(context.Background(), 11, "alice", "101", "", "outside question"); err != nil {
				t.Fatal(err)
			}
		},
		"pulse": func(t *testing.T, f *switchFixture, p *standInProvider) {
			f.router.current = p
			c := &sessionAutoResumeController{workspaceDir: f.root, store: f.store, logger: zerolog.Nop(), chatDeps: chatHandlerDeps{
				workspaceDir: f.root, store: f.store, router: f.router, maxIters: 2, logger: zerolog.Nop(),
			}}
			if _, err := c.runAutoResumeTurn(context.Background(), pulse.StalledChatCandidate{SessionID: f.sessID}, "outside question"); err != nil {
				t.Fatal(err)
			}
		},
		"agent run": func(t *testing.T, f *switchFixture, p *standInProvider) {
			executor, err := agentruntime.NewPromptExecutorWithOptions(agentruntime.PromptExecutorOptions{
				Name: "outside",
				RunPrompt: func(ctx context.Context, _, text string, _ []string, _ string, _ *agentruntime.ProviderOverride) (string, error) {
					resp, err := p.Chat(ctx, []llm.ChatMessage{{Role: "user", Content: text}}, llm.ChatOptions{})
					return resp.Message.Content, err
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			rt := agentruntime.NewRuntime(agentruntime.RuntimeOptions{
				CheckSession: agentruntimetest.AllowAllSessions(t),
				Enabled:      true, WorkspaceDir: f.root, SessionStore: f.store,
				Executors: []agentruntime.AgentExecutor{executor}, DefaultAgent: "outside",
			})
			t.Cleanup(func() { _ = rt.Close(context.Background()) })
			run, err := rt.Spawn(context.Background(), agentruntime.SpawnRequest{SessionID: f.sessID, Prompt: "outside question"})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if done, err := rt.Wait(ctx, run.ID); err != nil || done.Status != agentruntime.RunStatusCompleted {
				t.Fatalf("run = %+v, %v", done, err)
			}
		},
	}
	for name, outside := range cases {
		t.Run(name, func(t *testing.T) {
			f := newSwitchFixture(t)
			claude := &standInProvider{kind: "claude-code-cli"}
			f.turn(claude)
			outside(t, f, claude)
			f.wantFresh(f.turn(claude), "question 1", "outside question", "claude-code-cli reply 2")
			again := f.turn(claude)
			if again.resumeID == "" {
				t.Fatal("the turn after the fresh start did not resume")
			}
		})
		t.Run(name+" while a chat turn runs", func(t *testing.T) {
			for _, resuming := range []bool{false, true} {
				f := newSwitchFixture(t)
				claude, other := &standInProvider{kind: "claude-code-cli"}, &standInProvider{kind: "claude-code-cli"}
				if resuming {
					f.turn(claude)
				}
				claude.fail = func(id string) error {
					outside(t, f, other)
					f.router.current = claude
					return &llm.UpstreamSessionError{SessionID: id, Err: errors.New("cut off")}
				}
				f.turn(claude)
				f.wantFresh(f.turn(claude), "outside question")
			}
		})
	}
}

// legacyCall is one usage entry written before this fix.
func legacyCall(at time.Time, provider, source string, tools int) usage.Entry {
	return usage.Entry{Timestamp: at, Provider: provider, Source: source, ToolCount: tools, SessionID: "s"}
}

func TestUpstreamMadeByKind(t *testing.T) {
	at := func(minute int) time.Time { return time.Date(2026, 11, 1, 9, minute, 0, 0, time.UTC) }
	user := func(minute int, origin string) session.Message {
		return session.Message{Role: "user", Content: "q", Timestamp: at(minute), Origin: origin}
	}
	claude := func(minute int) usage.Entry { return legacyCall(at(minute), "claude-code-cli", "chat", 20) }
	native := func(minute int) usage.Entry { return legacyCall(at(minute), "anthropic", "chat", 20) }
	agy := func(minute int) usage.Entry { return legacyCall(at(minute), "antigravity-cli", "chat", 20) }
	turns := []session.Message{user(0, ""), user(10, ""), user(20, "focus")}

	cases := []struct {
		name     string
		messages []session.Message
		calls    []usage.Entry
		want     bool
	}{
		{"one kind throughout", turns, []usage.Entry{claude(1), claude(11), claude(21)}, true},
		{"another kind only before the first turn on this one", turns, []usage.Entry{native(1), agy(2), claude(11), claude(21)}, true},
		{"away and back", turns, []usage.Entry{claude(1), native(11), claude(21)}, false},
		{"away and back through the other CLI", turns, []usage.Entry{claude(1), agy(11), claude(21)}, false},
		{"last turn on another kind", turns, []usage.Entry{claude(1), claude(11), native(21)}, false},
		{"never on this kind", turns, []usage.Entry{native(1), native(21)}, false},
		{"a judge on another provider is not a turn", turns,
			[]usage.Entry{claude(1), legacyCall(at(12), "openai", "chat", 0), claude(21)}, true},
		{"a cron run is not a turn of the session", turns,
			[]usage.Entry{claude(1), legacyCall(at(12), "openai", "cron", 20), claude(21)}, true},
		{"a pulse turn in between, even on this kind", turns,
			[]usage.Entry{claude(1), legacyCall(at(12), "claude-code-cli", "pulse", 20), claude(21)}, false},
		{"a pulse turn the log missed", []session.Message{user(0, ""), user(10, "pulse"), user(20, "")},
			[]usage.Entry{claude(1), claude(21)}, false},
		{"an agent run in between", []session.Message{user(0, ""), user(10, "agent_run"), user(20, "")},
			[]usage.Entry{claude(1), claude(21)}, false},
		{"an agent run before the first turn on this kind", []session.Message{user(0, "agent_run"), user(20, "")},
			[]usage.Entry{claude(21)}, true},
		{"no usage records", turns, nil, false},
		{"records that stop before the last turn", turns, []usage.Entry{claude(1), claude(11)}, false},
		{"records from before tool counts were kept", turns,
			[]usage.Entry{legacyCall(at(1), "claude-code-cli", "chat", 0), legacyCall(at(21), "claude-code-cli", "chat", 0)}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := upstreamMadeByKind("claude-code-cli", tc.messages, tc.calls); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// A session saved before the fix, through the whole chat turn: clear records
// resume it and mark its kind; unclear ones start fresh once.
func TestChatUpstream_SessionSavedBeforeTheFix(t *testing.T) {
	for _, tc := range []struct {
		name    string
		log     []string // the provider of each of the two old turns
		kind    string
		resumes bool
	}{
		{"clear", []string{"claude-code-cli", "claude-code-cli"}, "claude-code-cli", true},
		{"a recorded switch", []string{"claude-code-cli", "anthropic"}, "claude-code-cli", false},
		{"no records", nil, "claude-code-cli", false},
		{"a turn on the other CLI", []string{"claude-code-cli", "claude-code-cli"}, "antigravity-cli", false},
		{"a turn on a native provider", []string{"claude-code-cli", "claude-code-cli"}, "anthropic", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSwitchFixture(t)
			tracker, err := usage.NewTracker(f.root, usage.TrackerOptions{})
			if err != nil {
				t.Fatal(err)
			}
			tooling := defaultChatToolingOptions()
			tooling.UsageTracker = tracker
			f.restart(tooling)
			for i := range 2 {
				for _, role := range []string{"user", "assistant"} {
					if err := session.AppendMessage(f.store.TranscriptPath(f.sessID), session.Message{
						Role: role, Content: fmt.Sprintf("old %s %d", role, i+1), Timestamp: time.Now(),
					}); err != nil {
						t.Fatal(err)
					}
				}
				if i < len(tc.log) {
					if err := tracker.Record(usage.Entry{Provider: tc.log[i], Source: "chat", SessionID: f.sessID, ToolCount: 9}); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := f.store.SetUpstreamSessionID(f.sessID, "saved-before"); err != nil {
				t.Fatal(err)
			}

			p := &standInProvider{kind: tc.kind}
			first := f.turn(p)
			if tc.resumes {
				f.wantResume(first, "saved-before")
				if got := f.stored().UpstreamSessionKind; got != tc.kind {
					t.Fatalf("kind = %q, want %q", got, tc.kind)
				}
				f.wantResume(f.turn(p), "saved-before")
				return
			}
			f.wantFresh(first, "old user 1", "old assistant 2")
			if got := f.stored(); strings.Contains(got.UpstreamSessionID, "saved-before") {
				t.Fatalf("still stored %q", got.UpstreamSessionID)
			}
		})
	}
}

// The hidden note about a message TARS wrote goes only to a turn that really
// resumes; a fresh start already has it in the transcript.
func TestChatUpstream_InitiativeNoteFollowsTheDecision(t *testing.T) {
	f := newSwitchFixture(t)
	claude, agy := &standInProvider{kind: "claude-code-cli"}, &standInProvider{kind: "antigravity-cli"}
	f.turn(claude)
	greet := func() {
		t.Helper()
		if err := session.AppendMessage(f.store.TranscriptPath(f.sessID), session.Message{
			Role: "assistant", Content: "Welcome back!", Timestamp: time.Now(),
			Initiative: &session.MessageInitiative{Intent: "greet"},
		}); err != nil {
			t.Fatal(err)
		}
	}
	greet()
	call := f.turn(agy)
	f.wantFresh(call, "Welcome back!")
	if strings.Contains(call.transcript, initiativeContextOpen) {
		t.Fatal("a fresh start repeated the message as a hidden note")
	}
	greet()
	call = f.turn(agy)
	f.wantResume(call, "antigravity-cli-1")
	if !strings.Contains(call.transcript, initiativeContextOpen) {
		t.Fatal("a resumed turn is missing the hidden note")
	}
}

func TestResumableUpstreamSession_UnreadableTranscriptStartsFresh(t *testing.T) {
	dir := t.TempDir() // a folder where the transcript should be
	sess := session.Session{ID: "s", UpstreamSessionID: "old", CreatedAt: time.Now()}
	if got := resumableUpstreamSession(sess, "claude-code-cli", dir, nil, zerolog.Nop()); got != "" {
		t.Fatalf("resumed %q", got)
	}
	if !turnSavedAfter(dir, "turn") {
		t.Fatal("an unreadable transcript must not count as unchanged")
	}
}

func TestLeaveUpstreamSession_WithoutASessionRecord(t *testing.T) {
	if err := leaveUpstreamSession(session.NewStore(t.TempDir()), "missing"); err != nil {
		t.Fatal(err)
	}
}

// Preparing a turn takes time (a compaction can ask a model). An ID dropped
// or replaced meanwhile is neither resumed nor put back.
func TestSettleUpstreamSession_KeepsAChangeMadeMeanwhile(t *testing.T) {
	for _, recordedKind := range []string{"claude-code-cli", ""} {
		for _, changed := range []string{"", "newer"} {
			store := session.NewStore(t.TempDir())
			created, err := store.Create("s")
			if err != nil {
				t.Fatal(err)
			}
			if err := store.SetUpstreamSession(created.ID, recordedKind, "old", nil); err != nil {
				t.Fatal(err)
			}
			if err := store.SetUpstreamSession(created.ID, "claude-code-cli", changed, nil); err != nil {
				t.Fatal(err)
			}
			resumeID, err := settleUpstreamSession(store, created.ID, "old", "claude-code-cli", "old", nil)
			if err != nil || resumeID != "" {
				t.Fatalf("kind %q, changed to %q: resumes %q, %v; want a fresh start", recordedKind, changed, resumeID, err)
			}
			after, err := store.Get(created.ID)
			if err != nil || after.UpstreamSessionID != "" {
				t.Fatalf("kind %q, changed to %q: stored %q, %v; want none", recordedKind, changed, after.UpstreamSessionID, err)
			}
		}
	}
}

package tarsserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/session"
	"github.com/rs/zerolog"
)

const sideMarker = "SIDE-MARKER-6612"

// withACard gives s.task's pipeline one card to ask about.
func withACard(t *testing.T, s *realServer) {
	t.Helper()
	p, _, err := focusStoreFor(s.store).Get(s.task)
	if err != nil {
		t.Fatal(err)
	}
	p.Cards = append(p.Cards, focuspipeline.Card{ID: "c1", Kind: focuspipeline.CardNotice, Stage: focuspipeline.StagePlan, Turn: 1, Title: "a notice", State: focuspipeline.CardUnseen, CreatedAt: time.Now()})
	saveFocus(t, s.store, p)
}

// privateFor is the private session of purpose s.task owns, "" for none.
func privateFor(t *testing.T, s *realServer, purpose session.PrivatePurpose) string {
	t.Helper()
	all, err := s.store.ListAll()
	if err != nil {
		t.Fatal(err)
	}
	for _, sess := range all {
		if sess.IsPrivate() && sess.OwnerSessionID == s.task && sess.PrivatePurpose == purpose {
			return sess.ID
		}
	}
	return ""
}

// subagentTools are the tools that would start another session's work.
func wantNoSubagentTools(t *testing.T, tools []string) {
	t.Helper()
	for _, name := range tools {
		if name == "session" || name == "memory" || strings.HasPrefix(name, "subagents_") || name == "cron" {
			t.Fatalf("a private turn was offered %s: %v", name, tools)
		}
	}
}

// A question about a bot pipeline's card runs in its private Q&A session:
// the question and answer are saved there, never in the pipeline's saved
// Q&A session (an ordinary worker session, which keeps only the settings);
// the turn writes no memory and is offered no memory, session or subagent
// tool; and the console and phone read it through the pipeline. A plain
// pipeline's question is unchanged.
func TestRealServer_ABotPipelinesQuestionRunsInItsPrivateQASession(t *testing.T) {
	s := teamServer(t)
	withACard(t, s)
	question := "why " + sideMarker + "?"
	rec := s.post("/v1/focus/pipelines/"+s.task+"/qa", map[string]any{"card_id": "c1", "question": question})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("ask = %d %s", rec.Code, rec.Body)
	}
	var asked FocusQAAnswer
	_ = json.Unmarshal(rec.Body.Bytes(), &asked)
	waitFor(t, "the answer", func() bool {
		id := privateFor(t, s, session.PrivateQA)
		return id != "" && strings.Contains(transcriptOf(t, s.store, id), "done")
	})
	private := privateFor(t, s, session.PrivateQA)
	if got := transcriptOf(t, s.store, private); !strings.Contains(got, sideMarker) {
		t.Fatalf("the private Q&A session = %s", got)
	}
	shell := asked.QASessionID
	if shell == "" || shell == private {
		t.Fatalf("saved Q&A session %q, private %q", shell, private)
	}
	if sess, _ := s.store.Get(shell); sess.IsPrivate() || !emptyTranscript(transcriptOf(t, s.store, shell)) {
		t.Fatalf("the saved Q&A session holds the turn: %s", transcriptOf(t, s.store, shell))
	}
	call := s.lastCall(t)
	if call.opts.CacheKey != private || !call.opts.ClaudeCodeDisableAutoMemory {
		t.Fatalf("cache key %q, auto-memory off %v", call.opts.CacheKey, call.opts.ClaudeCodeDisableAutoMemory)
	}
	wantNoSubagentTools(t, call.tools)
	time.Sleep(200 * time.Millisecond) // a prefetch or memory write would have run
	own := func(rel string) bool {
		return strings.HasPrefix(rel, "sessions/"+private+".") || strings.HasPrefix(rel, "_shared/checkpoints/")
	}
	if found := filesWith(t, s.root, sideMarker, own); len(found) > 0 {
		t.Fatalf("the question is in %v", found)
	}
	// Read through the pipeline, as the console and a phone do.
	history := s.send(http.MethodGet, "/v1/focus/pipelines/"+s.task+"/history?session=qa", nil)
	if history.Code != http.StatusOK || !strings.Contains(history.Body.String(), sideMarker) {
		t.Fatalf("Q&A history = %d %s", history.Code, history.Body)
	}

	// The same question about a plain pipeline runs in its saved session.
	plain := newRealServer(t)
	withACard(t, plain)
	rec = plain.post("/v1/focus/pipelines/"+plain.task+"/qa", map[string]any{"card_id": "c1", "question": question})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("plain ask = %d %s", rec.Code, rec.Body)
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &asked)
	waitFor(t, "the plain answer", func() bool { return strings.Contains(transcriptOf(t, plain.store, asked.QASessionID), "done") })
	if privateFor(t, plain, session.PrivateQA) != "" {
		t.Fatal("a plain pipeline got a private Q&A session")
	}
	history = plain.send(http.MethodGet, "/v1/focus/pipelines/"+plain.task+"/history?session=qa", nil)
	if !strings.Contains(history.Body.String(), sideMarker) {
		t.Fatalf("plain Q&A history = %s", history.Body)
	}
}

// FocusQAAnswer is the answer of POST …/qa.
type FocusQAAnswer struct {
	QASessionID string `json:"qa_session_id"`
}

// A bot pipeline's second opinion runs in its private second opinion
// session; its saved session keeps only the settings. A plain pipeline's
// is unchanged.
func TestABotPipelinesSecondOpinionRunsInItsPrivateSession(t *testing.T) {
	for _, bots := range []bool{true, false} {
		s := newRealServer(t)
		if bots {
			s = teamServer(t)
		}
		p, _, _ := focusStoreFor(s.store).Get(s.task)
		p.SecondOpinion = &focuspipeline.SecondOpinion{Tier: "light"}
		saveFocus(t, s.store, p)
		p, _, _ = focusStoreFor(s.store).Get(s.task)

		result := s.api.focusDriver.secondOpinionResult(context.Background(), s.task, p, zerolog.Nop())
		if result.Outcome != focuspipeline.SecondOpinionNoBlock {
			t.Fatalf("bots %v: outcome %v", bots, result.Outcome)
		}
		p, _, _ = focusStoreFor(s.store).Get(s.task)
		shell := p.SecondOpinion.SessionID
		private := privateFor(t, s, session.PrivateSecondOpinion)
		if bots {
			if private == "" || !strings.Contains(transcriptOf(t, s.store, private), "done") || !emptyTranscript(transcriptOf(t, s.store, shell)) {
				t.Fatalf("private %q = %s; saved session = %s", private, transcriptOf(t, s.store, private), transcriptOf(t, s.store, shell))
			}
			call := s.lastCall(t)
			if call.opts.CacheKey != private || !call.opts.ClaudeCodeDisableAutoMemory {
				t.Fatalf("cache key %q", call.opts.CacheKey)
			}
			wantNoSubagentTools(t, call.tools)
			continue
		}
		if private != "" || !strings.Contains(transcriptOf(t, s.store, shell), "done") {
			t.Fatalf("plain: private %q, saved session = %s", private, transcriptOf(t, s.store, shell))
		}
	}
}

// A Q&A or second opinion conversation runs only for its own pipeline's
// saved session of that purpose: never for another session, another
// pipeline, the pipeline's own session or without the pipeline as owner.
func TestASidePrivateSessionRunsOnlyForItsSavedSession(t *testing.T) {
	s := teamServer(t)
	withACard(t, s)
	p, _, _ := focusStoreFor(s.store).Get(s.task)
	shell, err := s.store.CreateWithOptions("qa", "worker", true)
	if err != nil {
		t.Fatal(err)
	}
	p.QASessionID = shell.ID
	saveFocus(t, s.store, p)
	owned := withFocusTurnOwner(context.Background(), s.task)
	ctx, err := focusSideTurnContext(owned, s.store, s.task, session.PrivateQA)
	if err != nil {
		t.Fatal(err)
	}
	if conv, err := turnConversation(ctx, s.store, shell.ID); err != nil || conv == nil {
		t.Fatalf("its saved session = %v %v", conv, err)
	}
	conv := ctx.Value(botConversationKey{}).(botConversation)
	for name, c := range map[string]struct {
		ctx     context.Context
		session string
	}{
		"another session":           {ctx, s.other},
		"the pipeline's own":        {ctx, s.task},
		"no owner":                  {withBotConversation(context.Background(), conv), shell.ID},
		"another pipeline as owner": {withBotConversation(withFocusTurnOwner(context.Background(), s.other), conv), shell.ID},
	} {
		if _, err := turnConversation(c.ctx, s.store, c.session); !errors.Is(err, errBotConversation) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	// Another pipeline that names the same saved session is not this
	// conversation's owner.
	other := focuspipeline.New(s.other, "other", time.Now())
	other.QASessionID = shell.ID
	saveFocus(t, s.store, other)
	if _, err := turnConversation(withBotConversation(withFocusTurnOwner(context.Background(), s.other), conv), s.store, shell.ID); !errors.Is(err, errBotConversation) {
		t.Fatalf("another pipeline naming the same session: %v", err)
	}
	// A second opinion conversation is not the Q&A session's.
	so, err := focusSideTurnContext(owned, s.store, s.task, session.PrivateSecondOpinion)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := turnConversation(so, s.store, shell.ID); !errors.Is(err, errBotConversation) {
		t.Fatalf("a second opinion conversation for the Q&A session: %v", err)
	}
	// A plain pipeline gets none, and an unreadable one is refused.
	if ctx, err := focusSideTurnContext(owned, s.store, s.other, session.PrivateQA); err != nil || ctx.Value(botConversationKey{}) != nil {
		t.Fatalf("plain: %v", err)
	}
	breakPipelineFile(t, s.store, s.task, "{")
	if _, err := focusSideTurnContext(owned, s.store, s.task, session.PrivateQA); !errors.Is(err, errFocusPipelineUnreadable) {
		t.Fatalf("unreadable: %v", err)
	}
}

func emptyTranscript(s string) bool { return s == "" || s == "null" || s == "[]" }

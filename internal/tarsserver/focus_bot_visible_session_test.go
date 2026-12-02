package tarsserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/cron"
	"github.com/devlikebear/tars/internal/focuspipeline"
)

// botPipelineIn puts s.task's bot pipeline in a state: "active" (as made),
// "stopped" (its stage blocked with no gate open) or "finished" (every
// stage done), with worker as the bot its latest owed turn went to.
func botPipelineIn(t *testing.T, s *realServer, state, worker string) focuspipeline.Pipeline {
	t.Helper()
	p, ok, err := focusStoreFor(s.store).Get(s.task)
	if err != nil || !ok {
		t.Fatalf("pipeline: %v %v", ok, err)
	}
	p.Worker = worker
	switch state {
	case "active":
	case "stopped":
		for i := range p.Stages {
			if p.Stages[i].ID == p.Current {
				p.Stages[i].Status = focuspipeline.StatusBlocked
			}
		}
		p.OpenGate = focuspipeline.GateNone
	case "finished":
		for i := range p.Stages {
			p.Stages[i].Status = focuspipeline.StatusDone
		}
	default:
		t.Fatalf("state %q", state)
	}
	saveFocus(t, s.store, p)
	got, _, _ := focusStoreFor(s.store).Get(s.task)
	if state == "stopped" && !got.Stopped() || state == "finished" && !focuspipeline.Finished(got) || state == "active" && !got.Active() {
		t.Fatalf("the pipeline is not %s", state)
	}
	return got
}

func (s *realServer) chatBody(body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/v1/chat", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "127.0.0.1:5000"
	rec := httptest.NewRecorder()
	s.api.server.Handler.ServeHTTP(rec, req)
	return rec
}

// A person's message for a bot pipeline's own session goes to one bot's
// conversation: while the pipeline runs, the bot working now; after it
// stops or finishes, the last bot that worked, and the pipeline does not
// move. It is never saved in the pipeline's own session, and never goes to
// another bot.
func TestRealServer_TypedMessagesGoToTheWorkingOrLastBot(t *testing.T) {
	for _, c := range []struct{ state, worker, want string }{
		{"active", "", "planner"}, // nothing owed yet: the current stage's bot
		{"active", "maker", "maker"},
		{"stopped", "maker", "maker"},
		{"finished", "reviewer", "reviewer"},
	} {
		t.Run(c.state+"/"+c.want, func(t *testing.T) {
			s := teamServer(t)
			botPipelineIn(t, s, c.state, c.worker)
			before, err := os.ReadFile(pipelinePath(s.store, s.task))
			if err != nil {
				t.Fatal(err)
			}
			pipelineBefore := transcriptOf(t, s.store, s.task)

			if rec := s.chatIn(t, s.task, "how is it going TYPED-17", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "done") {
				t.Fatalf("typed message = %d %s", rec.Code, rec.Body)
			}
			conv, err := focusBotConversation(s.store, s.task, c.want)
			if err != nil {
				t.Fatal(err)
			}
			if got := transcriptOf(t, s.store, conv.id); !strings.Contains(got, "TYPED-17") || !strings.Contains(got, "done") {
				t.Fatalf("%s's conversation = %s", c.want, got)
			}
			if s.lastCall(t).opts.CacheKey != conv.id {
				t.Fatalf("the call's cache key = %q, want %s's conversation", s.lastCall(t).opts.CacheKey, c.want)
			}
			if transcriptOf(t, s.store, s.task) != pipelineBefore {
				t.Fatal("the message was saved in the pipeline's own session")
			}
			for _, bot := range []string{"planner", "maker", "reviewer"} {
				if bot == c.want {
					continue
				}
				other, err := focusBotConversation(s.store, s.task, bot)
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(transcriptOf(t, s.store, other.id), "TYPED-17") {
					t.Fatalf("the message reached %s", bot)
				}
			}
			if c.state != "active" {
				time.Sleep(200 * time.Millisecond) // a post-turn step would have run
				after, _ := os.ReadFile(pipelinePath(s.store, s.task))
				if !bytes.Equal(before, after) {
					t.Fatalf("a %s pipeline moved:\n%s\n%s", c.state, before, after)
				}
			}
		})
	}
}

// With no bot to send it to, a message runs nowhere: never in the
// pipeline's own session or with another bot.
func TestRealServer_ATypedMessageWithNoBotToTakeItIsRefused(t *testing.T) {
	cases := map[string]func(t *testing.T, s *realServer){
		"stopped, no worker": func(t *testing.T, s *realServer) {
			botPipelineIn(t, s, "stopped", "")
		},
		"finished, no worker": func(t *testing.T, s *realServer) {
			botPipelineIn(t, s, "finished", "")
		},
		"a worker it does not have": func(t *testing.T, s *realServer) {
			p, _, _ := focusStoreFor(s.store).Get(s.task)
			p.Worker = "stranger"
			saveFocus(t, s.store, p)
			// Nor does the driver send a turn there.
			if _, err := focusTurnContext(context.Background(), s.store, p); !errors.Is(err, errBotConversation) {
				t.Fatalf("a driver turn for a stranger = %v", err)
			}
		},
		"its file gone, its team left": func(t *testing.T, s *realServer) {
			if _, err := focusBotConversation(s.store, s.task, "planner"); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(pipelinePath(s.store, s.task)); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, setUp := range cases {
		t.Run(name, func(t *testing.T) {
			s := teamServer(t)
			setUp(t, s)
			before := filesUnder(t, s.root)
			calls := s.modelCalls()
			wantTurnRefused(t, s.chatIn(t, s.task, "hello", nil), errBotConversation.(*sessionTurnError).code)
			wantUnchanged(t, s.root, before)
			if s.modelCalls() != calls {
				t.Fatal("a model was called")
			}
		})
	}
}

// Images cannot go to a bot pipeline's first message yet; later messages
// and ordinary sessions are unchanged.
func TestRealServer_ABotPipelinesFirstMessageTakesNoImages(t *testing.T) {
	s := teamServer(t)
	image := `,"attachments":[{"name":"a.png","mime_type":"image/png","data":"aGk="}]}`
	before := filesUnder(t, s.root)
	wantTurnRefused(t, s.chatBody(`{"session_id":"`+s.task+`","message":"look"`+image), errBotFirstTurnImages.code)
	wantUnchanged(t, s.root, before)
	if s.modelCalls() != 0 {
		t.Fatal("a model was called")
	}
	if rec := s.chatBody(`{"session_id":"` + s.other + `","message":"look"` + image); rec.Code != http.StatusOK {
		t.Fatalf("an ordinary session = %d %s", rec.Code, rec.Body)
	}
	p, _, _ := focusStoreFor(s.store).Get(s.task)
	p.TurnSeq = 1
	saveFocus(t, s.store, p)
	if rec := s.chatBody(`{"session_id":"` + s.task + `","message":"look"` + image); rec.Code != http.StatusOK {
		t.Fatalf("a later message = %d %s", rec.Code, rec.Body)
	}
}

// Nothing but its bots' turns runs a model in a bot pipeline's own
// session, whatever its state: no agent run, compaction, pulse, Telegram
// or cron prompt, and no chat turn that is not routed to a bot.
func TestRealServer_NoAutomaticTurnRunsInABotPipelineSession(t *testing.T) {
	for _, state := range []string{"active", "stopped", "finished"} {
		t.Run(state, func(t *testing.T) {
			s := teamServer(t)
			botPipelineIn(t, s, state, "maker")
			before := filesUnder(t, s.root)
			runs := len(s.api.agentRuntime.List(0))

			if err := checkSessionTurn(s.store, s.task); !errors.Is(err, errBotPipelineTurn) {
				t.Fatalf("the check used by pulse, Telegram, agent runs and compaction = %v", err)
			}
			if err := checkChatTurn(context.Background(), s.store, s.task); !errors.Is(err, errBotPipelineTurn) {
				t.Fatalf("a chat turn not routed to a bot = %v", err)
			}
			wantTurnRefused(t, s.post("/v1/agentruntime/runs", map[string]any{"session_id": s.task, "message": "go"}), errBotPipelineTurn.code)
			wantUnchanged(t, s.root, before)
			if len(s.api.agentRuntime.List(0)) != runs || s.modelCalls() != 0 {
				t.Fatalf("runs %d→%d, model calls %d", runs, len(s.api.agentRuntime.List(0)), s.modelCalls())
			}
			// An ordinary session still runs.
			if err := checkSessionTurn(s.store, s.other); err != nil {
				t.Fatalf("an ordinary session = %v", err)
			}
			// A question about a card runs in the pipeline's Q&A session, not
			// its own, so its check does not refuse the pipeline.
			if err := checkPipelineQuestion(s.store, s.task); err != nil {
				t.Fatalf("Q&A check = %v", err)
			}
			// Through the route: it gets past the check to the card lookup.
			if rec := s.post("/v1/focus/pipelines/"+s.task+"/qa", map[string]any{"card_id": "none", "question": "why?"}); rec.Code != http.StatusNotFound {
				t.Fatalf("a question about a bot pipeline's card = %d %s", rec.Code, rec.Body)
			}
			if err := checkPipelineQuestion(s.store, privateOf(t, s.store, s.task).ID); err == nil {
				t.Fatal("Q&A check allowed a private session")
			}
		})
	}
}

// A cron prompt cannot be aimed at a bot pipeline's own session; one saved
// before (or by an older TARS) is turned off with one notice when it tries
// to run. Reminders run no model and still post there.
func TestRealServer_CronPromptsNeverRunInABotPipelineSession(t *testing.T) {
	s := teamServer(t)
	reminderPayload, _ := cron.MergePayloadMeta(nil, cron.PayloadMeta{TaskType: "reminder", ReminderMessage: "stretch"})
	for _, body := range []map[string]any{
		{"name": "bound", "prompt": "p", "schedule": "every:1h", "session_id": s.task},
		{"name": "aimed", "prompt": "p", "schedule": "every:1h", "session_target": s.task},
	} {
		wantTurnRefused(t, s.post("/v1/cron/jobs", body), errBotPipelineTurn.code)
	}
	rec := s.post("/v1/cron/jobs", map[string]any{"name": "reminder", "prompt": "p", "schedule": "every:1h", "session_target": s.task, "delivery_mode": "session", "payload": json.RawMessage(reminderPayload)})
	var reminder cron.Job
	if err := json.Unmarshal(rec.Body.Bytes(), &reminder); err != nil || reminder.ID == "" {
		t.Fatalf("a reminder = %d %s", rec.Code, rec.Body)
	}

	// A store without the server's check, as an older job was saved.
	plain := cron.NewStore(s.root)
	prompt, err := plain.CreateWithOptions(cron.CreateInput{Name: "prompt", Prompt: "p", Schedule: "every:1h", Enabled: true, HasEnable: true, SessionTarget: s.task})
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err := s.api.cronManager.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	wantTurnRefused(t, s.post("/v1/cron/jobs/"+prompt.ID+"/run", nil), errBotPipelineTurn.code)
	job, ok := getCronJob(t, s, prompt.ID)
	if !ok || job.Enabled || job.Paused == nil || job.Paused.Code != errBotPipelineTurn.code || job.LastRunAt != nil || job.ConsecutiveFailures != 0 {
		t.Fatalf("the prompt job = %+v (kept %v)", job, ok)
	}
	if got := cronNoticesTitled(t, s, "Cron job turned off"); got != 1 {
		t.Fatalf("notices = %d, want one", got)
	}
	if s.modelCalls() != 0 {
		t.Fatalf("model calls = %d", s.modelCalls())
	}
	if !strings.Contains(transcriptOf(t, s.store, s.task), "stretch") {
		t.Fatal("the reminder did not post")
	}

	// Turning it on while it still aims there, or making the reminder a
	// prompt, is refused; aimed elsewhere, it turns on.
	wantTurnRefused(t, s.send(http.MethodPut, "/v1/cron/jobs/"+prompt.ID, map[string]any{"enabled": true}), errBotPipelineTurn.code)
	wantTurnRefused(t, s.send(http.MethodPut, "/v1/cron/jobs/"+reminder.ID, map[string]any{"payload": json.RawMessage(`{}`)}), errBotPipelineTurn.code)
	if rec := s.send(http.MethodPut, "/v1/cron/jobs/"+prompt.ID, map[string]any{"session_target": s.other, "enabled": true}); rec.Code != http.StatusOK {
		t.Fatalf("aim it elsewhere = %d %s", rec.Code, rec.Body)
	}
}

// A pipeline without bots is unchanged: a typed message runs in its own
// session, images and all.
func TestRealServer_APlainPipelineKeepsItsTypedMessages(t *testing.T) {
	s := newRealServer(t)
	image := `,"attachments":[{"name":"a.png","mime_type":"image/png","data":"aGk="}]}`
	if rec := s.chatBody(`{"session_id":"` + s.task + `","message":"PLAIN-23"` + image); rec.Code != http.StatusOK {
		t.Fatalf("a plain pipeline = %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(transcriptOf(t, s.store, s.task), "PLAIN-23") {
		t.Fatal("the message was not saved in the pipeline's own session")
	}
}

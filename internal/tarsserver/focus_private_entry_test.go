package tarsserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/cron"
	"github.com/devlikebear/tars/internal/initiative"
	"github.com/devlikebear/tars/internal/session"
	"github.com/rs/zerolog"
)

func TestTurnCheckRefusesAPrivateSessionWithoutItsAccess(t *testing.T) {
	store := session.NewStore(t.TempDir())
	owner, _ := store.Create("a task")
	priv := privateOf(t, store, owner.ID)
	if err := checkSessionTurn(store, priv.ID); !errors.Is(err, errSessionPrivate) {
		t.Fatalf("checkSessionTurn = %v", err)
	}
	if err := checkChatTurn(context.Background(), store, priv.ID); !errors.Is(err, errSessionPrivate) {
		t.Fatalf("checkChatTurn without access = %v", err)
	}
	wrong := withPrivateTurnAccess(context.Background(), session.NewPrivateAccess(priv.ID, owner.ID, session.PrivateSecondOpinion, ""))
	if err := checkChatTurn(wrong, store, priv.ID); !errors.Is(err, errSessionPrivate) {
		t.Fatalf("checkChatTurn with another session's access = %v", err)
	}
	right := withPrivateTurnAccess(context.Background(), session.NewPrivateAccess(priv.ID, owner.ID, session.PrivateQA, ""))
	if err := checkChatTurn(right, store, priv.ID); err != nil {
		t.Fatalf("checkChatTurn with its access = %v", err)
	}
	// Its owner, with no pipeline file left, counts as a bot pipeline whose
	// file is gone (focusBotPipeline); a session that owns nothing runs.
	if err := checkSessionTurn(store, owner.ID); !errors.Is(err, errBotPipelineTurn) {
		t.Fatalf("its owner = %v", err)
	}
	ordinary, _ := store.Create("ordinary")
	if err := checkSessionTurn(store, ordinary.ID); err != nil {
		t.Fatalf("an ordinary session = %v", err)
	}
	rec := httptest.NewRecorder()
	if !writeIfTurnRefused(rec, errSessionPrivate) || rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"code":"session_private"`) {
		t.Fatalf("answer = %d %s", rec.Code, rec.Body)
	}
}

func (s *realServer) send(method, path string, body any) *httptest.ResponseRecorder {
	var reader *strings.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = strings.NewReader(string(raw))
	} else {
		reader = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "127.0.0.1:5000"
	rec := httptest.NewRecorder()
	s.api.server.Handler.ServeHTTP(rec, req)
	return rec
}

// Through the server `tars serve` builds: every route that would change or
// act in a private session refuses it before it does anything, and reads
// still work.
func TestRealServer_RefusesEveryChangeToAPrivateSession(t *testing.T) {
	s := newRealServer(t)
	priv := privateOf(t, s.store, s.task)
	if err := session.AppendMessage(s.store.TranscriptPath(priv.ID), session.Message{ID: "m1", Role: "user", Content: "private", Timestamp: time.Now()}); err != nil {
		t.Fatal(err)
	}
	job := s.post("/v1/cron/jobs", map[string]any{"name": "j", "prompt": "p", "schedule": "every:1h", "session_id": s.other})
	var created cron.Job
	if err := json.Unmarshal(job.Body.Bytes(), &created); err != nil || created.ID == "" {
		t.Fatalf("create job = %d %s", job.Code, job.Body)
	}
	id := priv.ID
	admin := "/v1/admin/sessions/" + id
	requests := []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, "/v1/chat", map[string]any{"session_id": id, "message": "hi"}},
		{http.MethodPost, "/v1/agentruntime/runs", map[string]any{"session_id": id, "message": "go"}},
		{http.MethodPost, "/v1/compact", map[string]any{"session_id": id}},
		{http.MethodPost, admin + "/compact", map[string]any{}},
		{http.MethodPatch, admin, map[string]any{"title": "renamed"}},
		{http.MethodDelete, admin, nil},
		{http.MethodPost, admin + "/fork", map[string]any{"message_id": "m1"}},
		{http.MethodPut, admin + "/cwd", map[string]any{"cwd": s.root}},
		{http.MethodPut, admin + "/permission-mode", map[string]any{"mode": "auto"}},
		{http.MethodPut, admin + "/goal", map[string]any{"description": "x"}},
		{http.MethodPost, admin + "/tasks", map[string]any{"tasks": []any{}}},
		{http.MethodPost, admin + "/worktree", map[string]any{"action": "isolate"}},
		{http.MethodPost, admin + "/checkpoints/1/revert", map[string]any{}},
		{http.MethodPost, admin + "/a-route-added-later", map[string]any{}},
		{http.MethodPatch, "/v1/sessions/" + id, map[string]any{"title": "renamed"}},
		{http.MethodPost, "/v1/terminal/open", map[string]any{"session_id": id}},
		{http.MethodGet, "/v1/terminal/ws?session_id=" + id, nil},
		{http.MethodPost, "/v1/git/mutations", map[string]any{"session_id": id, "action": "stage"}},
		{http.MethodPost, "/v1/admin/skills/extractions/extract", map[string]any{"session_id": id}},
		{http.MethodPost, "/v1/memory/prefetch?session_id=" + id, nil},
		{http.MethodPost, "/v1/cron/jobs", map[string]any{"name": "j", "prompt": "p", "schedule": "every:1h", "session_id": id}},
		{http.MethodPost, "/v1/cron/jobs", map[string]any{"name": "j", "prompt": "p", "schedule": "every:1h", "session_target": id}},
		{http.MethodPut, "/v1/cron/jobs/" + created.ID, map[string]any{"session_target": id}},
	}
	before := filesUnder(t, s.root)
	for _, r := range requests {
		rec := s.send(r.method, r.path, r.body)
		var body map[string]string
		if json.Unmarshal(rec.Body.Bytes(), &body) != nil || rec.Code != http.StatusForbidden || body["code"] != sessionPrivate {
			t.Errorf("%s %s = %d %s", r.method, r.path, rec.Code, rec.Body)
		}
	}
	wantUnchanged(t, s.root, before)
	if s.modelCalls() != 0 {
		t.Fatalf("model calls = %d", s.modelCalls())
	}

	// Reads are unchanged, and the session is still there.
	for _, path := range []string{admin, admin + "/history"} {
		if rec := s.send(http.MethodGet, path, nil); rec.Code == http.StatusForbidden {
			t.Errorf("GET %s = %d", path, rec.Code)
		}
	}
	if got, err := s.store.Get(id); err != nil || got.Title != priv.Title {
		t.Fatalf("session = %+v, %v", got, err)
	}
	// An ordinary session still changes.
	if rec := s.send(http.MethodPatch, "/v1/admin/sessions/"+s.other, map[string]any{"title": "renamed"}); rec.Code != http.StatusOK {
		t.Fatalf("an ordinary rename = %d %s", rec.Code, rec.Body)
	}
}

func cronNoticesTitled(t *testing.T, s *realServer, title string) int {
	t.Helper()
	rec := s.send(http.MethodGet, "/v1/events/history?limit=200", nil)
	return strings.Count(rec.Body.String(), title)
}

// A cron job made before its session was private (or by an older TARS) is
// turned off when it tries to run there, kept with the reason, and a person
// hears once. It stays off until a person points it elsewhere and turns it
// on. A reminder aimed there is treated the same way.
func TestRealServer_CronAimedAtAPrivateSessionIsTurnedOff(t *testing.T) {
	s := newRealServer(t)
	priv := privateOf(t, s.store, s.task)
	// A store without the server's check, as an older job was saved.
	plain := cron.NewStore(s.root)
	prompt, err := plain.CreateWithOptions(cron.CreateInput{Name: "prompt", Prompt: "p", Schedule: "every:1h", Enabled: true, HasEnable: true, SessionID: priv.ID})
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := cron.MergePayloadMeta(nil, cron.PayloadMeta{TaskType: "reminder", ReminderMessage: "stretch"})
	reminder, err := plain.CreateWithOptions(cron.CreateInput{Name: "reminder", Prompt: "p", Schedule: "every:1h", Enabled: true, HasEnable: true, SessionTarget: priv.ID, DeliveryMode: "session", Payload: payload})
	if err != nil {
		t.Fatal(err)
	}

	for range 3 {
		if err := s.api.cronManager.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	wantTurnRefused(t, s.post("/v1/cron/jobs/"+prompt.ID+"/run", nil), sessionPrivate)
	for _, id := range []string{prompt.ID, reminder.ID} {
		job, ok := getCronJob(t, s, id)
		if !ok || job.Enabled || job.Paused == nil || job.Paused.Code != sessionPrivate || job.LastRunAt != nil || job.ConsecutiveFailures != 0 {
			t.Fatalf("job %s = %+v (kept %v)", id, job, ok)
		}
	}
	if got := cronNoticesTitled(t, s, "Cron job turned off"); got != 2 {
		t.Fatalf("notices = %d, want one per job", got)
	}
	if strings.Contains(transcriptOf(t, s.store, priv.ID), "stretch") || s.modelCalls() != 0 {
		t.Fatalf("something reached the session: %s, %d model calls", transcriptOf(t, s.store, priv.ID), s.modelCalls())
	}

	// Turning it on while it still aims there is refused; aimed elsewhere,
	// it turns on and its reason goes.
	wantTurnRefused(t, s.send(http.MethodPut, "/v1/cron/jobs/"+prompt.ID, map[string]any{"enabled": true}), sessionPrivate)
	rec := s.send(http.MethodPut, "/v1/cron/jobs/"+prompt.ID, map[string]any{"session_id": s.other, "enabled": true})
	if rec.Code != http.StatusOK {
		t.Fatalf("turn it back on = %d %s", rec.Code, rec.Body)
	}
	if job, _ := getCronJob(t, s, prompt.ID); !job.Enabled || job.Paused != nil {
		t.Fatalf("after turning it on: %+v", job)
	}
	// A paused job can still be renamed.
	if rec := s.send(http.MethodPut, "/v1/cron/jobs/"+reminder.ID, map[string]any{"name": "renamed"}); rec.Code != http.StatusOK {
		t.Fatalf("rename = %d %s", rec.Code, rec.Body)
	}
}

func TestInitiativeNeverWritesIntoAPrivateSession(t *testing.T) {
	speaker, store, mainID, _ := subjectSpeaker(t, nil)
	priv := privateOf(t, store, mainID)
	err := speaker.writeMessage(priv.ID, initiative.SpeakRequest{Now: time.Now(), Intent: initiative.IntentGreet}, "hello")
	if !errors.Is(err, errSessionPrivate) || strings.Contains(transcriptOf(t, store, priv.ID), "hello") {
		t.Fatalf("err = %v, transcript %s", err, transcriptOf(t, store, priv.ID))
	}
}

func TestWorkLedgerSkipsPrivateSessions(t *testing.T) {
	root := t.TempDir()
	store := session.NewStore(root)
	owner, _ := store.Create("a task")
	priv := privateOf(t, store, owner.ID)
	ledger, report, err := bootstrapWorkLedger(context.Background(), workLedgerBootstrapOptions{WorkspaceDir: root, Logger: zerolog.Nop()})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ledger.Close() }()
	markers, err := ledger.ListImportMarkers(context.Background(), defaultWorkspaceID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range markers {
		if m.SourceID == priv.ID {
			t.Fatalf("imported a private session: %+v", m)
		}
	}
	if report.LegacySessionsImported != 1 {
		t.Fatalf("imported %d sessions, want only the ordinary one", report.LegacySessionsImported)
	}
	if err := syncSessionTasksSnapshotToWorkLedger(context.Background(), ledger, store, defaultWorkspaceID, priv.ID, session.SessionTasks{}, "test"); err != nil {
		t.Fatal(err)
	}
	after, _ := ledger.ListImportMarkers(context.Background(), defaultWorkspaceID)
	if len(after) != len(markers) {
		t.Fatalf("synced a private session: %d markers, then %d", len(markers), len(after))
	}
}

// A cron note never goes into a private session, however it got there (the
// reminder queue's fallback calls this directly).
func TestCronNotesNeverGoIntoAPrivateSession(t *testing.T) {
	store := session.NewStore(t.TempDir())
	owner, _ := store.Create("a task")
	priv := privateOf(t, store, owner.ID)
	if err := appendCronSessionMessage(store, priv.ID, "[REMINDER] stretch", time.Now()); !errors.Is(err, errSessionPrivate) {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(transcriptOf(t, store, priv.ID), "stretch") {
		t.Fatal("the note was written")
	}
	if err := appendCronSessionMessage(store, owner.ID, "[REMINDER] stretch", time.Now()); err != nil {
		t.Fatal(err)
	}
}

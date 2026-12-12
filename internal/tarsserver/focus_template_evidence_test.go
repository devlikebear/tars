package tarsserver

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/session"
	"github.com/rs/zerolog"
)

// endedPipeline is a stopped pipeline of template id at version n whose
// person said note.
func endedPipeline(t *testing.T, sessionID, id string, n int, note string) focuspipeline.Pipeline {
	t.Helper()
	now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	p := focuspipeline.New(sessionID, "a task\nmore", now)
	p.TemplateVersion = &focuspipeline.TemplateRef{ID: id, Version: n, Hash: "h"}
	if note != "" {
		p, _ = focuspipeline.QueueNote(p, focuspipeline.QueuedNote{Note: note}, now)
		p, _ = focuspipeline.TakeNotes(p, now)
	}
	p, _, err := focuspipeline.Apply(p, focuspipeline.Event{Kind: focuspipeline.EventStop}, now)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestWriteTemplateEvidence(t *testing.T) {
	workspace := t.TempDir()
	running := focuspipeline.New("s0", "g", time.Now())
	if wrote, err := writeTemplateEvidence(workspace, running, ""); wrote || err != nil {
		t.Fatalf("a running pipeline wrote evidence: %v %v", wrote, err)
	}
	secret := "api_" + "token=" + "abc123def456"
	p := endedPipeline(t, "s1", "mine", 2, "use ~1 "+secret)
	wrote, err := writeTemplateEvidence(workspace, p, "")
	if !wrote || err != nil {
		t.Fatalf("wrote = %v, %v", wrote, err)
	}
	raw, err := os.ReadFile(filepath.Join(workspace, "_shared", focusTemplateEvidenceDirName, "mine", "s1.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "abc123def456") || !strings.Contains(string(raw), "use ~1") {
		t.Fatalf("evidence:\n%s", raw)
	}
	if wrote, _ := writeTemplateEvidence(workspace, p, ""); wrote {
		t.Fatal("an unchanged record was rewritten")
	}
	bad := p
	bad.SessionID = "../x"
	if _, err := writeTemplateEvidence(workspace, bad, ""); err == nil {
		t.Fatal("a session id outside the folder named a file")
	}
	if _, err := writeTemplateEvidence("", p, ""); err == nil {
		t.Fatal("no workspace")
	}

	// Reading skips what does not parse or names another template.
	dir := templateEvidenceDir(workspace, "mine")
	_ = os.WriteFile(filepath.Join(dir, "broken.json"), []byte("{"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "other.json"), []byte(`{"template":{"id":"other"}}`), 0o600)
	_ = os.Mkdir(filepath.Join(dir, "sub.json"), 0o755)
	got := readTemplateEvidence(workspace, "mine")
	if len(got) != 1 || got[0].SessionID != "s1" || got[0].End != focuspipeline.EvidenceEndStopped {
		t.Fatalf("read = %+v", got)
	}
	if readTemplateEvidence(workspace, "../x") != nil || readTemplateEvidence(workspace, "none") != nil {
		t.Fatal("read a folder that is not a template's")
	}
}

func TestTemplateEvidenceRecorderSweepsAndWatches(t *testing.T) {
	workspace := filepath.Join(t.TempDir(), "workspace")
	sessions := session.NewStore(workspace)
	store := focusStoreFor(sessions)
	if err := store.Save(endedPipeline(t, "s1", "mine", 1, "")); err != nil {
		t.Fatal(err)
	}
	r := newTemplateEvidenceRecorder(sessions, zerolog.Nop())
	r.settle = 10 * time.Millisecond
	var kickedMu sync.Mutex
	kicked := map[string]bool{}
	r.onRecord = func(id string) {
		kickedMu.Lock()
		kicked[id] = true
		kickedMu.Unlock()
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.start(ctx)
	waitFor := func(id string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			for _, ev := range readTemplateEvidence(workspace, "mine") {
				if ev.SessionID == id {
					return
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("no evidence for %s", id)
	}
	waitFor("s1")
	// A pipeline that ends while the server runs.
	running := focuspipeline.New("s2", "g", time.Now())
	running.TemplateVersion = &focuspipeline.TemplateRef{ID: "mine", Version: 2}
	if err := store.Save(running); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Update("s2", func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		next, _, err := focuspipeline.Apply(p, focuspipeline.Event{Kind: focuspipeline.EventStop}, time.Now())
		return next, err
	}); err != nil {
		t.Fatal(err)
	}
	waitFor("s2")
	kickedMu.Lock()
	if !kicked["mine"] {
		t.Fatal("writing evidence must tell the proposer")
	}
	kickedMu.Unlock()
	var nilRecorder *templateEvidenceRecorder
	nilRecorder.start(ctx)
}

func TestFocusTemplateVersionsCarryStats(t *testing.T) {
	h, sessions, _ := newFocusTemplateEditFixture(t, nil)
	workspace := sessions.WorkspaceDir()
	for _, words := range []string{"one", "two"} {
		body := `{"template":{"name":"Blog","stages":[{"id":"plan","instructions":"` + words + `"},{"id":"d","kind":"build"}]},"original_id":"blog"}`
		if rec := focusRequest(t, h, http.MethodPut, "/v1/focus/templates/blog", body, true); rec.Code != http.StatusOK {
			t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
		}
	}
	for i, n := range []int{1, 2, 2, 0} {
		if _, err := writeTemplateEvidence(workspace, endedPipeline(t, "s"+string(rune('a'+i)), "blog", n, ""), ""); err != nil {
			t.Fatal(err)
		}
	}
	devEnded := endedPipeline(t, "sd", focuspipeline.DevTemplateID, 0, "")
	devEnded.TemplateVersion.Hash = focuspipeline.TemplateHash(focuspipeline.DevTemplate())
	if _, err := writeTemplateEvidence(workspace, devEnded, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := writeTemplateEvidence(workspace, endedPipeline(t, "se", focuspipeline.DevTemplateID, 0, ""), ""); err != nil {
		t.Fatal(err)
	}

	type view struct {
		N       int                                 `json:"n"`
		Hash    string                              `json:"hash"`
		Current bool                                `json:"current"`
		Stats   *focuspipeline.TemplateVersionStats `json:"stats"`
	}
	var got struct {
		Versions []view `json:"versions"`
	}
	rec := focusRequest(t, h, http.MethodGet, "/v1/focus/templates/blog/versions", "", false)
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Versions) != 3 || got.Versions[0].N != 2 || got.Versions[0].Stats == nil || got.Versions[0].Stats.Tasks != 2 ||
		got.Versions[1].Stats.Tasks != 1 || got.Versions[2].N != 0 || got.Versions[2].Stats.Tasks != 1 {
		t.Fatalf("blog versions = %s", rec.Body.String())
	}
	got.Versions = nil
	rec = focusRequest(t, h, http.MethodGet, "/v1/focus/templates/dev/versions", "", false)
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Versions) != 2 || !got.Versions[0].Current || got.Versions[0].Stats == nil || got.Versions[0].Stats.Tasks != 1 ||
		got.Versions[1].Current || got.Versions[1].Stats.Tasks != 1 {
		t.Fatalf("dev versions = %s", rec.Body.String())
	}
}

package tarsserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/secrets"
	"github.com/devlikebear/tars/internal/session"
	"github.com/rs/zerolog"
)

// Template evidence on disk (focuspipeline/template_evidence.go,
// docs/decisions/focus-first-autonomy.md §7a). When a focus pipeline ends —
// finished, stopped, or given up by goal mode — the server writes what Go
// read from it to
//
//	<workspace>/_shared/focus-template-evidence/<template id>/<session id>.json
//
// one file per pipeline, rewritten when the ended pipeline changes again
// (a stopped one resumed and finished later replaces its own record). The
// person's words and the commands in it go through secrets.RedactText. The
// recorder watches the pipelines folder (focuspipeline.WatchChanges) and
// reads every pipeline once when it starts, so pipelines that ended before
// the server knew to record them count too. No model is called.
//
// A deleted session's evidence stays: it is about the template.

// focusTemplateEvidenceDirName is the folder under _shared.
const focusTemplateEvidenceDirName = "focus-template-evidence"

// evidenceFilePattern is a session id that may name a file.
var evidenceFilePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)

func templateEvidenceDir(workspace, templateID string) string {
	if strings.TrimSpace(workspace) == "" || !focusTemplateIDPattern.MatchString(templateID) {
		return ""
	}
	return filepath.Join(workspace, "_shared", focusTemplateEvidenceDirName, templateID)
}

// focusTemplateIDPattern repeats focuspipeline's template id rule next to
// the paths it guards.
var focusTemplateIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

// writeTemplateEvidence writes p's evidence when p has ended. It reports
// whether a file was written; an unchanged record is not rewritten.
// repo is the pipeline's repository, recorded only when it is not empty.
func writeTemplateEvidence(workspace string, p focuspipeline.Pipeline, repo string) (bool, error) {
	ev, ok := focuspipeline.CollectTemplateEvidence(p)
	if !ok {
		return false, nil
	}
	ev.Repo = repo
	ev = ev.Redacted(secrets.RedactText)
	dir := templateEvidenceDir(workspace, ev.Template.ID)
	if dir == "" || ev.SessionID == "." || ev.SessionID == ".." || !evidenceFilePattern.MatchString(ev.SessionID) {
		return false, errors.New("the pipeline's template or session cannot name an evidence file")
	}
	raw, err := json.MarshalIndent(ev, "", "  ")
	if err != nil {
		return false, err
	}
	path := filepath.Join(dir, ev.SessionID+".json")
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, raw) {
		return false, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return false, err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return false, err
	}
	return true, nil
}

// readTemplateEvidence reads every evidence file of a template. A file
// that does not parse is skipped.
func readTemplateEvidence(workspace, templateID string) []focuspipeline.TemplateEvidence {
	dir := templateEvidenceDir(workspace, templateID)
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	out := make([]focuspipeline.TemplateEvidence, 0, len(names))
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		var ev focuspipeline.TemplateEvidence
		if json.Unmarshal(raw, &ev) != nil || ev.Template.ID != templateID {
			continue
		}
		out = append(out, ev)
	}
	return out
}

// templateEvidenceRecorder writes evidence as pipelines end.
type templateEvidenceRecorder struct {
	sessions *session.Store
	logger   zerolog.Logger
	settle   time.Duration

	// onRecord is told the template of each evidence file written.
	onRecord func(templateID string)
	// repoOf is the repository recorded with a pipeline's evidence ("" —
	// and nil — while development memory is off, so the files stay as
	// they were).
	repoOf func(p focuspipeline.Pipeline) string
	// onPipeline is told every pipeline the recorder reads (the sweep's
	// and each changed one), onGone each changed pipeline that no longer
	// exists, and onSweep the store after the first sweep: development
	// memory's internal source (dev_memory_internal.go). Nil: nothing.
	onPipeline func(p focuspipeline.Pipeline)
	onGone     func(sessionID string)
	onSweep    func(store *focuspipeline.Store)

	mu      sync.Mutex
	pending map[string]bool
	wake    chan struct{}
}

func newTemplateEvidenceRecorder(sessions *session.Store, logger zerolog.Logger) *templateEvidenceRecorder {
	return &templateEvidenceRecorder{
		sessions: sessions, logger: logger, settle: time.Second,
		pending: map[string]bool{}, wake: make(chan struct{}, 1),
	}
}

// mark notes a changed pipeline. It never blocks: WatchChanges may call it
// with the store's lock held.
func (r *templateEvidenceRecorder) mark(sessionID string) {
	r.mu.Lock()
	r.pending[sessionID] = true
	r.mu.Unlock()
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *templateEvidenceRecorder) take() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.pending))
	for id := range r.pending {
		out = append(out, id)
	}
	r.pending = map[string]bool{}
	return out
}

// start records every ended pipeline once, then each one that changes,
// until ctx ends.
func (r *templateEvidenceRecorder) start(ctx context.Context) {
	if r == nil || r.sessions == nil {
		return
	}
	store := focusStoreFor(r.sessions)
	stop := focuspipeline.WatchChanges(store.Dir(), r.mark)
	go func() {
		defer stop()
		r.sweep(store)
		for {
			select {
			case <-ctx.Done():
				return
			case <-r.wake:
			}
			timer := time.NewTimer(r.settle)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			for _, id := range r.take() {
				p, ok, err := store.Get(id)
				if err == nil && !ok && r.onGone != nil {
					r.onGone(id)
				}
				if err != nil || !ok {
					continue
				}
				r.record(p)
			}
		}
	}()
}

func (r *templateEvidenceRecorder) sweep(store *focuspipeline.Store) {
	pipelines, err := store.List()
	if err != nil {
		r.logger.Warn().Err(err).Msg("focus: read pipelines for template evidence")
		return
	}
	for _, p := range pipelines {
		r.record(p)
	}
	if r.onSweep != nil {
		r.onSweep(store)
	}
}

func (r *templateEvidenceRecorder) record(p focuspipeline.Pipeline) {
	if r.onPipeline != nil {
		r.onPipeline(p)
	}
	repo := ""
	if r.repoOf != nil {
		repo = r.repoOf(p)
	}
	wrote, err := writeTemplateEvidence(r.sessions.WorkspaceDir(), p, repo)
	if err != nil {
		r.logger.Warn().Err(err).Str("session_id", p.SessionID).Msg("focus: write template evidence")
		return
	}
	if wrote && r.onRecord != nil {
		r.onRecord(focuspipeline.TemplateRefOf(p).ID)
	}
}

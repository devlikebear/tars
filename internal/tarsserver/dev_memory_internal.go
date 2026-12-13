package tarsserver

import (
	"time"

	"github.com/devlikebear/tars/internal/devmemory"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/session"
)

// Development memory's internal source (Focus v3 phase 3,
// devmemory/internal_source.go). The template evidence recorder tells it
// every pipeline it reads: an ended (finished or stopped) one gives its
// facts to its repository's memory, replacing what it gave before; a
// deleted one takes them back, and the first sweep takes back those of
// tasks deleted while the server was down. Only while development memory
// is on: off, nothing is read or written. No model is called.

// recordPipeline stores p's facts when p has ended and its folder is in a
// repository.
func (d *devMemoryTurns) recordPipeline(sessions *session.Store, p focuspipeline.Pipeline) {
	if d == nil || !d.enabled.Load() || sessions == nil {
		return
	}
	facts, ended := devmemory.PipelineFacts(p)
	if !ended {
		return
	}
	root := devMemoryEvidenceRepo(d, sessions)(p)
	if root == "" {
		return
	}
	task := devmemory.TaskInfo{SessionID: p.SessionID}
	if sess, err := sessions.Get(p.SessionID); err == nil {
		task.Title = sess.Title
	}
	if _, err := devmemory.RecordPipeline(d.workspace, root, task, facts, d.confirmSessions, time.Now()); err != nil {
		d.logger.Warn().Err(err).Str("session_id", p.SessionID).Msg("dev memory: record a task's facts failed")
	}
}

// pipelineRecorder is recordPipeline for sessions, as the recorder's hook.
func (d *devMemoryTurns) pipelineRecorder(sessions *session.Store) func(focuspipeline.Pipeline) {
	return func(p focuspipeline.Pipeline) { d.recordPipeline(sessions, p) }
}

// pipelineGone takes back what a deleted task gave.
func (d *devMemoryTurns) pipelineGone(sessionID string) {
	if d == nil || !d.enabled.Load() {
		return
	}
	if _, err := devmemory.DropPipeline(d.workspace, sessionID); err != nil {
		d.logger.Warn().Err(err).Str("session_id", sessionID).Msg("dev memory: take back a deleted task's facts failed")
	}
}

// sweepGone takes back what tasks whose pipeline no longer exists gave.
// A pipeline that cannot be read is kept.
func (d *devMemoryTurns) sweepGone(store *focuspipeline.Store) {
	if d == nil || !d.enabled.Load() || store == nil {
		return
	}
	tasks, err := devmemory.InternalTasks(d.workspace)
	if err != nil {
		d.logger.Warn().Err(err).Msg("dev memory: read the tasks behind memory failed")
		return
	}
	for _, id := range tasks {
		if _, ok, err := store.Get(id); err == nil && !ok {
			d.pipelineGone(id)
		}
	}
}

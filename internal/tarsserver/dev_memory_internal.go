package tarsserver

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/devlikebear/tars/internal/devmemory"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/focusprobe"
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
	task := devmemory.TaskInfo{SessionID: p.SessionID, Commit: gitHead(root)}
	if sess, err := sessions.Get(p.SessionID); err == nil {
		task.Title = sess.Title
		task.Files = taskFiles(root, p, sess)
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

// taskRemoved runs before session retention deletes sess: its task's
// memory sources are marked removed, so neither the delete nor a later
// sweep takes a person's words back. Whether memory is on or not: a sweep
// after memory is switched on again must not read the removal as a
// person's delete. Nothing is written when no memory names the task.
func (d *devMemoryTurns) taskRemoved(sess session.Session) {
	if d == nil {
		return
	}
	if _, err := devmemory.MarkTaskRemoved(d.workspace, sess.ID, time.Now()); err != nil {
		d.logger.Warn().Err(err).Str("session_id", sess.ID).Msg("dev memory: keep a removed task's memory failed")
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
	// After a restart the code may have moved on: a memory whose task's
	// files changed since is marked for checking again.
	if n, err := devmemory.CheckRevalidation(d.workspace, filesChangedSince); err != nil {
		d.logger.Warn().Err(err).Msg("dev memory: compare memory with the code failed")
	} else if n > 0 {
		d.logger.Info().Int("memories", n).Msg("dev memory: memories need checking again against the current code")
	}
}

// gitTimeout bounds each git call of the internal source.
const gitTimeout = 10 * time.Second

// memoryGitOut runs git in dir and returns its trimmed output.
func memoryGitOut(dir string, args ...string) (string, error) {
	return focusprobe.RunGit(context.Background(), gitTimeout, dir, nil, args...)
}

// gitHead is dir's HEAD commit, "" when it cannot be read.
func gitHead(dir string) string {
	out, err := memoryGitOut(dir, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return ""
	}
	return out
}

// taskFiles are the files task p changed: from its base commit to its
// merged commit when the repository has it, else to the HEAD of its
// worktree (or folder). Nil when nothing can be read.
func taskFiles(root string, p focuspipeline.Pipeline, sess session.Session) []string {
	base := p.BaseCommit
	if base == "" && sess.Worktree != nil {
		base = sess.Worktree.BaseCommit
	}
	// Commits come from the pipeline file: only a commit id reaches git
	// as an argument, never something git could read as an option.
	if !focusprobe.IsGitObjectID(base) {
		return nil
	}
	type at struct{ dir, tip string }
	var tries []at
	if p.PR != nil && focusprobe.IsGitObjectID(p.PR.MergeOID) {
		tries = append(tries, at{root, p.PR.MergeOID})
	}
	if sess.Worktree != nil && sess.Worktree.Path != "" {
		tries = append(tries, at{sess.Worktree.Path, "HEAD"})
	}
	if sess.CurrentDir != "" {
		tries = append(tries, at{sess.CurrentDir, "HEAD"})
	}
	for _, t := range tries {
		out, err := memoryGitOut(t.dir, "diff", "--name-only", base, t.tip)
		if err != nil {
			continue
		}
		var files []string
		for _, f := range strings.Split(out, "\n") {
			if f = strings.TrimSpace(f); f != "" {
				files = append(files, f)
			}
		}
		return files
	}
	return nil
}

// errUnknownCommit: the recorded commit is not in the repository.
var errUnknownCommit = errors.New("the recorded commit is not in the repository")

// filesChangedSince is devmemory's DiffFunc: whether any of files changed
// in root between commit and HEAD.
func filesChangedSince(root, commit string, files []string) (bool, error) {
	if !focusprobe.IsGitObjectID(commit) {
		return false, errUnknownCommit
	}
	if _, err := memoryGitOut(root, "cat-file", "-e", commit+"^{commit}"); err != nil {
		return false, errUnknownCommit
	}
	out, err := memoryGitOut(root, append([]string{"diff", "--name-only", commit, "HEAD", "--"}, files...)...)
	if err != nil {
		return false, err
	}
	return out != "", nil
}

package tarsserver

import (
	"path/filepath"

	"github.com/devlikebear/tars/internal/easyproject"
	"github.com/devlikebear/tars/internal/session"
	"github.com/rs/zerolog"
)

// easyPublishDeny adds the rules that keep a project's team from publishing
// (easyproject.PublishDenyRules) to deny when the run works on an easy
// project, and answers deny as it is otherwise. Every place that runs the
// agent loop calls it, so no kind of turn on a project goes without them: a
// person's own message and a focus turn (goal mode, Q&A and the second
// opinion included), a cron prompt, Telegram, pulse auto-resume and a
// subagent. dir is where the run works; sessionIDs are the session it runs
// in and, for a subagent, the one that spawned it.
//
// The rules come from the server and go into the one-call settings file, so
// nothing in the project's folder can take them away; a .tars file's own
// rules stay beside them.
func easyPublishDeny(deny []string, store *session.Store, logger zerolog.Logger, dir string, sessionIDs ...string) []string {
	if store == nil || store.WorkspaceDir() == "" {
		return deny
	}
	projects, err := easyproject.NewStore(store.WorkspaceDir()).List()
	if err != nil {
		// Without the list, the folder that holds the projects stands in
		// for all of them: losing the record must not lift the rules.
		logger.Warn().Err(err).Msg("easy projects: read the project list for the publish guard")
		base, baseErr := easyproject.BaseDir()
		if baseErr != nil {
			return deny
		}
		if resolved, linkErr := filepath.EvalSymlinks(base); linkErr == nil {
			base = resolved
		}
		projects = []easyproject.Project{{Folder: base}}
	}
	if len(projects) == 0 {
		return deny
	}
	works := easyproject.WorksOn(projects, "", dir)
	for _, id := range sessionIDs {
		if works {
			break
		}
		if id == "" {
			continue
		}
		works = easyproject.WorksOn(projects, id, easySessionDirs(store, id)...)
	}
	if !works {
		return deny
	}
	return append(append([]string(nil), deny...), easyproject.PublishDenyRules()...)
}

// easySessionDirs are the folders a session can work in: its current one,
// the others registered for it, and the one its worktree was made from.
func easySessionDirs(store *session.Store, id string) []string {
	sess, err := store.Get(id)
	if err != nil {
		return nil
	}
	dirs := append([]string{sess.CurrentDir}, sess.WorkDirs...)
	if sess.Worktree != nil {
		dirs = append(dirs, sess.Worktree.SourceDir)
	}
	return dirs
}

package tarsserver

import (
	"context"
	"strings"
	"sync"

	"github.com/rs/zerolog"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/focusprobe"
	"github.com/devlikebear/tars/internal/session"
)

// A passed delegated end-to-end check leaves a script (focuspipeline's
// e2e_script.go, ADR §5b). The implementation engine writes it in the
// script turn; this file is the server's side: it notes what the work tree
// held when the turn started, and after the turn decides, from facts, which
// scripts count.

// focusScriptBefore holds, per session, the files the working tree had when
// a script turn started. In memory only: after a restart there is no
// before-state, and a script cannot then be proven new — it is refused, not
// guessed.
var focusScriptBefore sync.Map // session id → map[string]bool

// focusNoteScriptTurn records the working tree's files when a script turn
// is about to run. The first record of a turn stands: a retried turn must
// not take the files its first try wrote for old ones.
func focusNoteScriptTurn(p focuspipeline.Pipeline, sessions *session.Store, sessionID string, logger zerolog.Logger) {
	if p.CurrentKind() != focuspipeline.StageReview || !p.ScriptTurnRunning() {
		return
	}
	if _, held := focusScriptBefore.Load(sessionID); held {
		return
	}
	dir, err := sessions.GetCurrentDir(sessionID)
	if err != nil || strings.TrimSpace(dir) == "" {
		return
	}
	files, err := focusprobe.WorkTreeFiles(context.Background(), dir)
	if err != nil {
		logger.Debug().Err(err).Str("session_id", sessionID).Msg("focus: work tree files before script turn failed")
		return
	}
	focusScriptBefore.Store(sessionID, files)
}

// checkScripts is the server's look at what a script turn left, when the
// verification now starting is the one after it. A script counts only when
// its file is new in the work tree, its text contains the goal's start URL
// and its command exits 0 when run once; anything else is refused with the
// reason. Nothing else changes: the verification's own commands run as
// they would.
func (d *focusDriver) checkScripts(ctx context.Context, p focuspipeline.Pipeline, log zerolog.Logger) (adds []focuspipeline.E2EScript, refused []focuspipeline.ScriptRefusal) {
	if !p.ScriptCheckDue() {
		return nil, nil
	}
	goals := p.ScriptOwedGoals()
	var before map[string]bool
	if v, ok := focusScriptBefore.LoadAndDelete(p.SessionID); ok {
		before, _ = v.(map[string]bool)
	}
	var listed []focuspipeline.E2EScript
	top, dir := "", ""
	if d2, err := d.sessions.GetCurrentDir(p.SessionID); err == nil {
		dir = d2
		listed, top = focusprobe.ReadE2EScripts(ctx, dir)
	}
	// The list's commands run from the repository's top level; verify runs
	// in the session's folder.
	runFrom := focusprobe.ScriptRunFolder(dir, top)
	for _, goal := range goals {
		entry, found := scriptOfGoal(listed, goal)
		switch {
		case !found:
			refused = append(refused, focuspipeline.ScriptRefusal{Goal: goal, Reason: focuspipeline.ScriptMissing})
		case !focusprobe.ScriptNew(ctx, top, before, entry.Script):
			refused = append(refused, focuspipeline.ScriptRefusal{Goal: goal, Reason: focuspipeline.ScriptNotNew, Script: entry.Script})
		case !focusprobe.ScriptMentions(top, entry.Script, focuspipeline.E2EGoalURL(goal)):
			refused = append(refused, focuspipeline.ScriptRefusal{Goal: goal, Reason: focuspipeline.ScriptNoURL, Script: entry.Script})
		default:
			run := focuspipeline.ScriptCommandFrom(runFrom, entry.Command)
			result, err := d.verify(ctx, p.SessionID, run)
			if ctx.Err() != nil {
				return nil, nil
			}
			if err != nil || !result.Passed {
				log.Info().Str("script", entry.Script).Int("exit_code", result.ExitCode).Msg("focus: end-to-end script refused, its command did not pass")
				refused = append(refused, focuspipeline.ScriptRefusal{Goal: goal, Reason: focuspipeline.ScriptFailed, Script: entry.Script})
				continue
			}
			adds = append(adds, focuspipeline.E2EScript{Goal: goal, Script: entry.Script, Command: run, Hash: entry.Hash})
		}
	}
	return adds, refused
}

// scriptLibrary is the harness library of dir's repository (its main
// checkout), where accepted scripts are recorded.
func (d *focusDriver) scriptLibrary(ctx context.Context, dir string) (focuspipeline.HarnessLibrary, bool) {
	if d == nil || d.sharedDir() == "" || strings.TrimSpace(dir) == "" {
		return focuspipeline.HarnessLibrary{}, false
	}
	repo := focusprobe.MainCheckout(ctx, dir)
	if repo == "" {
		return focuspipeline.HarnessLibrary{}, false
	}
	lib, err := focuspipeline.OpenHarnessLibrary(d.sharedDir(), repo)
	return lib, err == nil
}

// recordScriptsAfterFinish records, once the pipeline has finished, the
// scripts its server checks accepted, as the files are now: a fix after
// the acceptance (the review round reads the scripts) changes the file,
// and the record must hold the content that ships. Only what the server
// accepted is trusted by a later task — the repository's list alone is
// not — and only an entry still listed for the same goal and path counts.
func (d *focusDriver) recordScriptsAfterFinish(sessionID string, p focuspipeline.Pipeline) {
	if d == nil || d.sessions == nil || len(p.E2EScripts) == 0 {
		return
	}
	dir, err := d.sessions.GetCurrentDir(sessionID)
	if err != nil || strings.TrimSpace(dir) == "" {
		return
	}
	ctx := context.Background()
	listed, _ := focusprobe.ReadE2EScripts(ctx, dir)
	for _, accepted := range p.E2EScripts {
		entry, found := scriptOfGoal(listed, accepted.Goal)
		if !found || entry.Script != accepted.Script {
			continue
		}
		if err := d.recordAcceptedScript(ctx, dir, entry); err != nil {
			d.logger.Warn().Err(err).Str("session_id", sessionID).Str("script", entry.Script).Msg("focus: record accepted end-to-end script failed")
		}
	}
}

func (d *focusDriver) recordAcceptedScript(ctx context.Context, dir string, entry focuspipeline.E2EScript) error {
	lib, ok := d.scriptLibrary(ctx, dir)
	if !ok {
		return nil
	}
	entry.AddedAt = d.now().UTC()
	return lib.RecordE2EScript(entry)
}

// repoE2EScripts are the scripts a new pipeline in dir runs in place of
// their goals: the repository's list, kept only where a pipeline's server
// checks accepted the same script (TrustedE2EScripts), with each command
// made to run from dir.
func (d *focusDriver) repoE2EScripts(ctx context.Context, dir string) []focuspipeline.E2EScript {
	listed, top := focusprobe.ReadE2EScripts(ctx, dir)
	if len(listed) == 0 {
		return nil
	}
	lib, ok := d.scriptLibrary(ctx, dir)
	if !ok {
		return nil
	}
	accepted, err := lib.AcceptedE2EScripts()
	if err != nil {
		return nil
	}
	trusted := focuspipeline.TrustedE2EScripts(listed, accepted)
	runFrom := focusprobe.ScriptRunFolder(dir, top)
	for i := range trusted {
		trusted[i].Command = focuspipeline.ScriptCommandFrom(runFrom, trusted[i].Command)
	}
	return trusted
}

func scriptOfGoal(list []focuspipeline.E2EScript, goal string) (focuspipeline.E2EScript, bool) {
	key := focuspipeline.E2EGoalKey(goal)
	for _, s := range list {
		if focuspipeline.E2EGoalKey(s.Goal) == key {
			return s, true
		}
	}
	return focuspipeline.E2EScript{}, false
}

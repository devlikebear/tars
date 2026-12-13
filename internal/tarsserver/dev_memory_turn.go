package tarsserver

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/devlikebear/tars/internal/devmemory"
	"github.com/devlikebear/tars/internal/focuschat"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/session"
	"github.com/rs/zerolog"
)

// devMemoryTurns puts confirmed development memory on a first turn as a
// <repo-memory> turn-context block (focus-first §8 phase 4, decisions M7
// and M8). It applies only while dev_memory.enabled is on, and only to:
//   - a focus pipeline's first turn (the plan stage's, in its session),
//   - the first turn of each bot's conversation of a pipeline,
//   - a focus chat's first turn, when the chat has a folder in a repository.
//
// "First turn" is an empty transcript of the conversation the turn runs in,
// so a later turn — and every resumed claude-code-cli turn, which always
// has one behind it — never gets it. The block is turn context only, never
// the system prompt or the stored message. A pipeline records the ids it
// was given once, as memory_used.
type devMemoryTurns struct {
	workspace string
	enabled   atomic.Bool
	// topLevel finds a folder's repository (phase 1's rule: a linked
	// worktree is its main checkout).
	topLevel devmemory.TopLevelFunc
	logger   zerolog.Logger
	// extra are target repositories added for this process only: the
	// `-tags e2e` dev memory hook sets them, since dev_memory.repos is read
	// at start. Empty in a normal build.
	extraMu sync.Mutex
	extra   []string
	// confirmSessions is dev_memory.confirm_sessions, for the internal
	// source (dev_memory_internal.go).
	confirmSessions int
}

func (d *devMemoryTurns) setExtraRepos(repos []string) {
	d.extraMu.Lock()
	defer d.extraMu.Unlock()
	d.extra = append([]string(nil), repos...)
}

func (d *devMemoryTurns) extraRepos() []string {
	if d == nil {
		return nil
	}
	d.extraMu.Lock()
	defer d.extraMu.Unlock()
	return append([]string(nil), d.extra...)
}

func newDevMemoryTurns(workspace string, enabled bool, logger zerolog.Logger) *devMemoryTurns {
	d := &devMemoryTurns{workspace: workspace, topLevel: devmemory.GitTopLevel(context.Background()), logger: logger}
	d.enabled.Store(enabled)
	return d
}

// errMemoryRecorded stops an Update that has nothing to write.
var errMemoryRecorded = errors.New("memory already recorded")

// firstTurn reports whether the conversation whose transcript is at path
// has no message at all — the whole file, not the token-budgeted history,
// which comes back empty when the newest message alone is over the budget.
// It reads nothing while development memory is off.
func (d *devMemoryTurns) firstTurn(path string) bool {
	if d == nil || !d.enabled.Load() || strings.TrimSpace(path) == "" {
		return false
	}
	messages, err := session.ReadMessages(path)
	return err == nil && len(messages) == 0
}

// turnContext is the block for this turn, "" when none applies. dir is the
// session's current folder; firstTurn is an empty transcript (firstTurn).
func (d *devMemoryTurns) turnContext(conv *botConversation, store *session.Store, sessionID, dir string, firstTurn bool) string {
	if d == nil || !d.enabled.Load() || !firstTurn || store == nil || strings.TrimSpace(dir) == "" {
		return ""
	}
	if conv != nil && conv.bot == "" {
		// The second engine's conversation takes over mid-stage: not a
		// first turn of the task.
		return ""
	}
	pipeline := false
	if p, ok, err := readTurnPipeline(store, sessionID); err == nil && ok {
		if conv == nil && p.CurrentKind() != focuspipeline.StagePlan {
			return ""
		}
		pipeline = true
	} else if conv != nil {
		return ""
	} else if !d.isFocusChat(sessionID) {
		return ""
	}
	root, ok := d.topLevel(dir)
	if !ok || root == "" {
		return ""
	}
	sel, err := devmemory.SelectForRepo(d.workspace, root)
	if err != nil {
		d.logger.Debug().Err(err).Str("session_id", sessionID).Msg("dev memory: read memory for the first turn failed")
		return ""
	}
	if sel.Block == "" {
		return ""
	}
	if pipeline {
		d.recordUsed(store, sessionID, sel.IDs)
	}
	return sel.Block
}

// recordUsed sets the pipeline's memory_used once.
func (d *devMemoryTurns) recordUsed(store *session.Store, sessionID string, ids []string) {
	fs := focusStoreFor(store)
	if fs == nil {
		return
	}
	_, _, err := fs.Update(sessionID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		if len(p.MemoryUsed) > 0 {
			return p, errMemoryRecorded
		}
		p.MemoryUsed = slices.Clone(ids)
		return p, nil
	})
	if err != nil && !errors.Is(err, errMemoryRecorded) {
		d.logger.Debug().Err(err).Str("session_id", sessionID).Msg("dev memory: record memory_used failed")
	}
}

func (d *devMemoryTurns) isFocusChat(sessionID string) bool {
	_, ok, err := focuschat.New(d.workspace).Get(sessionID)
	return err == nil && ok
}

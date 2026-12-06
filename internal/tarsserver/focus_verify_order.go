package tarsserver

import (
	"context"
	"strings"
	"sync"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/focusprobe"
)

// focusVerifyPasses remembers, per session, the verify commands that passed
// on one exact working tree (focusprobe.WorkTreeState), so a
// re-verification on that same tree — a goal-mode retry after a turn that
// changed nothing — does not run them again (focuspipeline/verify_order.go).
// It lives in memory only: a restart forgets it and runs everything, and
// the pipeline's JSON never carries it.
type focusVerifyPasses struct {
	mu   sync.Mutex
	byID map[string]focusTreePasses
}

type focusTreePasses struct {
	tree     string
	commands map[string]bool
}

// on returns the commands that passed on tree, nil when tree is unknown or
// none did.
func (c *focusVerifyPasses) on(sessionID, tree string) map[string]bool {
	if c == nil || tree == "" {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	got, ok := c.byID[sessionID]
	if !ok || got.tree != tree {
		return nil
	}
	out := make(map[string]bool, len(got.commands))
	for cmd := range got.commands {
		out[cmd] = true
	}
	return out
}

// record keeps the passed verify commands of v as passed on tree; an
// unknown tree (or none passed) forgets the session.
func (c *focusVerifyPasses) record(sessionID, tree string, v focuspipeline.Verification) {
	if c == nil {
		return
	}
	passed := map[string]bool{}
	for _, r := range v.Results {
		if !r.E2E && r.Passed && !r.Skipped {
			passed[r.Command] = true
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if tree == "" || len(passed) == 0 {
		delete(c.byID, sessionID)
		return
	}
	if c.byID == nil {
		c.byID = map[string]focusTreePasses{}
	}
	c.byID[sessionID] = focusTreePasses{tree: tree, commands: passed}
}

// forget drops the session's passes (a verification passed: the next one
// is a stage round's first and runs everything).
func (c *focusVerifyPasses) forget(sessionID string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.byID, sessionID)
}

// workTreeState reads the session's working tree fingerprint; "" when it
// cannot be read, which is never taken as unchanged.
func (d *focusDriver) workTreeState(ctx context.Context, sessionID string) string {
	read := d.treeState
	if read == nil {
		read = d.defaultTreeState
	}
	state, err := read(ctx, sessionID)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(state)
}

func (d *focusDriver) defaultTreeState(ctx context.Context, sessionID string) (string, error) {
	if d.sessions == nil {
		return "", nil
	}
	dir := d.sessionDir(sessionID)
	if dir == "" {
		return "", nil
	}
	return focusprobe.WorkTreeState(ctx, dir)
}

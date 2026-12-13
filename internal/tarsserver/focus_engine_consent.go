package tarsserver

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/devlikebear/tars/internal/focusprobe"
)

// Which companies a project's work may go to (focus v3 phases 1 and 2). A
// person's confirmed consent in the engine panel ("send this task to
// OpenAI") is kept per repository, so an automatic limit handoff
// (focus_limit_handoff.go) only ever sends the work where a person already
// sent it once. It lives in TARS's own workspace,
//
//	<workspace>/_shared/focus/engine-consent.json   {"repos": {"<main checkout>": ["openai"]}}
//
// and is never read from a repository's .tars files, which a clone could
// carry: consent widens where work goes.

const focusEngineConsentFile = "engine-consent.json"

type focusEngineConsentDoc struct {
	Repos map[string][]string `json:"repos"`
}

type focusEngineConsent struct {
	path string
}

var focusConsentLocks sync.Map // path → *sync.Mutex

func newFocusEngineConsent(workspace string) *focusEngineConsent {
	if strings.TrimSpace(workspace) == "" {
		return nil
	}
	return &focusEngineConsent{path: filepath.Join(workspace, "_shared", "focus", focusEngineConsentFile)}
}

func (c *focusEngineConsent) lock() func() {
	m, _ := focusConsentLocks.LoadOrStore(c.path, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func (c *focusEngineConsent) read() (focusEngineConsentDoc, error) {
	doc := focusEngineConsentDoc{Repos: map[string][]string{}}
	raw, err := os.ReadFile(c.path)
	if errors.Is(err, os.ErrNotExist) {
		return doc, nil
	}
	if err != nil {
		return doc, err
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return focusEngineConsentDoc{Repos: map[string][]string{}}, err
	}
	if doc.Repos == nil {
		doc.Repos = map[string][]string{}
	}
	return doc, nil
}

// Allowed reports whether repo's work may go to vendor. An unreadable file
// allows nothing.
func (c *focusEngineConsent) Allowed(repo, vendor string) bool {
	if c == nil || strings.TrimSpace(repo) == "" || strings.TrimSpace(vendor) == "" {
		return false
	}
	defer c.lock()()
	doc, err := c.read()
	return err == nil && slices.Contains(doc.Repos[repo], vendor)
}

// Allow records that repo's work may go to vendor.
func (c *focusEngineConsent) Allow(repo, vendor string) error {
	if c == nil || strings.TrimSpace(repo) == "" || strings.TrimSpace(vendor) == "" {
		return nil
	}
	defer c.lock()()
	doc, err := c.read()
	if err != nil {
		return err // never overwrite a file that cannot be read
	}
	if slices.Contains(doc.Repos[repo], vendor) {
		return nil
	}
	doc.Repos[repo] = append(doc.Repos[repo], vendor)
	slices.Sort(doc.Repos[repo])
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(c.path), 0o700); err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}

// engineConsent is the workspace's consent record; nil without sessions.
func (d *focusDriver) engineConsent() *focusEngineConsent {
	if d == nil || d.sessions == nil {
		return nil
	}
	return newFocusEngineConsent(d.sessions.WorkspaceDir())
}

// consentRepo is the project a session's work belongs to: its
// repository's main checkout, or its folder outside a repository.
func (d *focusDriver) consentRepo(ctx context.Context, sessionID string) string {
	if d == nil || d.sessions == nil {
		return ""
	}
	dir, err := d.sessions.GetCurrentDir(sessionID)
	if err != nil || strings.TrimSpace(dir) == "" {
		return ""
	}
	if repo := focusprobe.MainCheckout(ctx, dir); repo != "" {
		return repo
	}
	return filepath.Clean(dir)
}

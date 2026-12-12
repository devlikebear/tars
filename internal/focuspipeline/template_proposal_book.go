package focuspipeline

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// TemplateProposalsFile is the proposals' file under <workspace>/_shared.
const TemplateProposalsFile = "focus-template-proposals.json"

// maxConsidered bounds the record of pipelines already read for a
// proposal; the oldest are forgotten first. Evidence that old is no longer
// of a template's current version anyway.
const maxConsidered = 2000

// maxProposals bounds the proposals kept; the oldest decided ones go first.
// A pending one is never dropped.
const maxProposals = 500

// ConsideredEvidence is an ended pipeline already read for a proposal, and
// what came of it: a proposal id, or a reason code.
type ConsideredEvidence struct {
	Template string    `json:"template"`
	Session  string    `json:"session"`
	At       time.Time `json:"at"`
	Outcome  string    `json:"outcome"`
}

// What reading an ended pipeline's evidence came to, besides a proposal.
const (
	ConsideredNoEdits     = "no_edits"
	ConsideredFailed      = "failed"
	ConsideredUnavailable = "unavailable"
)

// TemplateProposalBook is the proposals' file.
type TemplateProposalBook struct {
	Proposals  []TemplateProposal   `json:"proposals"`
	Considered []ConsideredEvidence `json:"considered"`
}

// TemplateProposalStore reads and writes the book.
type TemplateProposalStore struct{ path string }

var proposalLocks sync.Map

// OpenTemplateProposals is the store under sharedDir (<workspace>/_shared).
func OpenTemplateProposals(sharedDir string) TemplateProposalStore {
	if strings.TrimSpace(sharedDir) == "" {
		return TemplateProposalStore{}
	}
	return TemplateProposalStore{path: filepath.Join(sharedDir, TemplateProposalsFile)}
}

func (s TemplateProposalStore) lock() func() {
	mu, _ := proposalLocks.LoadOrStore(s.path, &sync.Mutex{})
	m := mu.(*sync.Mutex)
	m.Lock()
	return m.Unlock
}

// Read returns the book; a missing file is an empty one.
func (s TemplateProposalStore) Read() (TemplateProposalBook, error) {
	if s.path == "" {
		return TemplateProposalBook{}, errors.New("no workspace for template proposals")
	}
	defer s.lock()()
	return s.read()
}

func (s TemplateProposalStore) read() (TemplateProposalBook, error) {
	raw, err := os.ReadFile(s.path)
	if os.IsNotExist(err) {
		return TemplateProposalBook{}, nil
	}
	if err != nil {
		return TemplateProposalBook{}, err
	}
	var b TemplateProposalBook
	if err := json.Unmarshal(raw, &b); err != nil {
		return TemplateProposalBook{}, fmt.Errorf("read %s: %w", TemplateProposalsFile, err)
	}
	return b, nil
}

// Update changes the book under its lock and writes it when fn returns nil.
func (s TemplateProposalStore) Update(fn func(*TemplateProposalBook) error) (TemplateProposalBook, error) {
	if s.path == "" {
		return TemplateProposalBook{}, errors.New("no workspace for template proposals")
	}
	defer s.lock()()
	b, err := s.read()
	if err != nil {
		return TemplateProposalBook{}, err
	}
	if err := fn(&b); err != nil {
		return TemplateProposalBook{}, err
	}
	b.trim()
	if b.Proposals == nil {
		b.Proposals = []TemplateProposal{}
	}
	if b.Considered == nil {
		b.Considered = []ConsideredEvidence{}
	}
	raw, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return TemplateProposalBook{}, err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return TemplateProposalBook{}, err
	}
	return b, writeFileAtomic(s.path, raw)
}

func (b *TemplateProposalBook) trim() {
	if n := len(b.Considered); n > maxConsidered {
		b.Considered = append([]ConsideredEvidence(nil), b.Considered[n-maxConsidered:]...)
	}
	for len(b.Proposals) > maxProposals {
		i := 0
		for i < len(b.Proposals) && b.Proposals[i].Pending() {
			i++
		}
		if i == len(b.Proposals) {
			return
		}
		b.Proposals = append(b.Proposals[:i], b.Proposals[i+1:]...)
	}
}

// WasConsidered reports whether the pipeline's evidence was read already.
func (b TemplateProposalBook) WasConsidered(template, session string) bool {
	for _, c := range b.Considered {
		if c.Template == template && c.Session == session {
			return true
		}
	}
	return false
}

// Consider records that a pipeline's evidence was read, and its outcome.
func (b *TemplateProposalBook) Consider(template, session, outcome string, at time.Time) {
	for i := range b.Considered {
		if b.Considered[i].Template == template && b.Considered[i].Session == session {
			b.Considered[i].Outcome, b.Considered[i].At = outcome, at.UTC()
			return
		}
	}
	b.Considered = append(b.Considered, ConsideredEvidence{Template: template, Session: session, At: at.UTC(), Outcome: outcome})
}

// PendingFor reports whether a proposal about template waits for a person.
func (b TemplateProposalBook) PendingFor(template string) bool {
	for _, p := range b.Proposals {
		if p.Pending() && p.Touches(template) {
			return true
		}
	}
	return false
}

// Known is every lesson proposed about template (or the copy it was applied
// to, or the template a copy came from), in whatever state, as keys and as
// short lines for the model.
func (b TemplateProposalBook) Known(template string) (map[string]bool, []string) {
	family := map[string]bool{template: true}
	for _, p := range b.Proposals {
		if p.Touches(template) {
			family[p.TemplateID] = true
			if p.AppliedTo != "" {
				family[p.AppliedTo] = true
			}
		}
	}
	keys := map[string]bool{}
	var lines []string
	for _, p := range b.Proposals {
		if !family[p.TemplateID] && !family[p.AppliedTo] {
			continue
		}
		for _, e := range p.Edits {
			if keys[e.Key] {
				continue
			}
			keys[e.Key] = true
			lines = append(lines, fmt.Sprintf("%s %s: %s", e.Stage, e.Field, oneLine(addedText(e.Before, e.After))))
		}
	}
	return keys, lines
}

// addedText is the lines after adds to before, or what it keeps when it
// only removes, clipped for a prompt.
func addedText(before, after string) string {
	added := lineSetDiff(normLines(after), normLines(before))
	if len(added) == 0 {
		return "removes " + clipRunes(strings.Join(lineSetDiff(normLines(before), normLines(after)), " "), 160)
	}
	return clipRunes(strings.Join(added, " "), 200)
}

// Find returns the index of proposal id.
func (b TemplateProposalBook) Find(id string) int {
	for i := range b.Proposals {
		if b.Proposals[i].ID == id {
			return i
		}
	}
	return -1
}

// TemplateProposalID names the proposal made from one pipeline's evidence.
func TemplateProposalID(template, session string) string {
	sum := sha256.Sum256([]byte(template + "\n" + session))
	return "tp-" + hex.EncodeToString(sum[:])[:12]
}

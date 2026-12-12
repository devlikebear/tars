package devmemory

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
)

// What the memory screen changes (phase 5). Every change goes through the
// memory lock, like the CLI's pin and forget.

var (
	// ErrPromotionOpen: the memory already has a "promote to rule"
	// pipeline that has not ended.
	ErrPromotionOpen = errors.New("devmemory: a promotion of this memory is still open")
	// ErrNotPromotable: only a confirmed repository memory that is not in
	// the repository yet can be promoted to a rule.
	ErrNotPromotable = errors.New("devmemory: only a confirmed repository memory not yet in the repository can be promoted")
)

// SetPinned pins or unpins memory id of key's file (a repository key or
// DeveloperKey). Pinning confirms at once, as Pin does; unpinning leaves
// the state alone (a confirmed memory stays confirmed). A memory in
// another file is ErrMemoryNotFound.
func SetPinned(workspace, key, id string, pinned bool, now time.Time) (Memory, error) {
	var out Memory
	if key == "" {
		return out, ErrMemoryNotFound
	}
	err := updateMemory(workspace, key, func(f *MemoryFile) (bool, error) {
		i := f.find(id)
		if i < 0 {
			return false, ErrMemoryNotFound
		}
		m := &f.Memories[i]
		changed := m.Pinned != pinned
		m.Pinned = pinned
		if pinned && m.State != StateConfirmed {
			m.State = StateConfirmed
			m.ConfirmedAt = now.UTC()
			changed = true
		}
		out = *m
		return changed, nil
	})
	return out, err
}

// FindMemory reads memory id of key's file (no lock: a read).
func FindMemory(workspace, key, id string) (Memory, error) {
	f, err := LoadMemory(workspace, key)
	if err != nil {
		return Memory{}, err
	}
	i := f.find(id)
	if i < 0 {
		return Memory{}, ErrMemoryNotFound
	}
	return f.Memories[i], nil
}

// CanPromote says whether m may be promoted now: a confirmed repository
// memory (key is not DeveloperKey), not in the repository, with no open
// promotion. open reports whether a pipeline session has not ended. Pure.
func CanPromote(key string, m Memory, open func(sessionID string) bool) error {
	if key == DeveloperKey || m.State != StateConfirmed || m.InRepo {
		return ErrNotPromotable
	}
	if m.Promoted != nil && open != nil && open(m.Promoted.PipelineSessionID) {
		return ErrPromotionOpen
	}
	return nil
}

// RecordPromotion records that pipeline sessionID was opened to promote
// memory id of key, checking CanPromote again under the lock.
func RecordPromotion(workspace, key, id, sessionID string, open func(string) bool, now time.Time) (Memory, error) {
	var out Memory
	err := updateMemory(workspace, key, func(f *MemoryFile) (bool, error) {
		i := f.find(id)
		if i < 0 {
			return false, ErrMemoryNotFound
		}
		m := &f.Memories[i]
		if err := CanPromote(key, *m, open); err != nil {
			return false, err
		}
		m.Promoted = &Promotion{PipelineSessionID: sessionID, At: now.UTC()}
		out = *m
		return true, nil
	})
	return out, err
}

// promotionQuotes is how many sources a promotion goal quotes.
const promotionQuotes = 5

// PromotionGoal is the goal of the pipeline that promotes m to a rule: add
// its text as one line to the right section of the repository's CLAUDE.md
// (AGENTS.md when there is no CLAUDE.md), with its sources' quotes as the
// reason, and change nothing else. Pure.
func PromotionGoal(m Memory) string {
	var b strings.Builder
	b.WriteString("Add one line to this repository's agent instructions: the development memory below, which you and the developer kept repeating in past sessions.\n\n")
	fmt.Fprintf(&b, "Memory (%s): %s\n\n", m.Kind, oneLineText(m.Text))
	b.WriteString("Rules:\n")
	b.WriteString("- Edit CLAUDE.md at the repository root. Only when there is no CLAUDE.md, edit AGENTS.md instead. Never create both.\n")
	b.WriteString("- Put the memory's text, as one line, in the section where it belongs. Reword it only as much as the section's style needs.\n")
	b.WriteString("- Change nothing else: no other line, file, formatting or section.\n")
	b.WriteString("- In the pull request body, give the reason with the quotes below.\n\n")
	b.WriteString("Why (quotes from the sessions behind the memory):\n")
	n := 0
	for _, src := range m.Sources {
		if n == promotionQuotes {
			break
		}
		q := oneLineText(src.Quote)
		if q == "" {
			continue
		}
		day := ""
		if !src.SessionEnd.IsZero() {
			day = " " + src.SessionEnd.UTC().Format("2006-01-02")
		}
		fmt.Fprintf(&b, "- %q (%s%s)\n", q, src.Tool, day)
		n++
	}
	if n == 0 {
		fmt.Fprintf(&b, "- said in %d sessions\n", DistinctSessions(m.Sources))
	}
	return strings.TrimRight(b.String(), "\n")
}

func oneLineText(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// MarkInRepo marks every repository memory whose promotion pipeline is
// sessionID as in the repository (its pull request merged) and returns
// how many it marked.
func MarkInRepo(workspace, sessionID string) (int, error) {
	return MarkPromotedInRepo(workspace, sessionID, "", "")
}

// MarkPromotedInRepo marks memory memoryID of repo (the merged pipeline's
// own record, Pipeline.MemoryFrom) as in the repository, and also every
// repository memory whose recorded promotion is sessionID — so a merge
// still counts when the promotion record was lost or replaced. It returns
// how many it marked.
func MarkPromotedInRepo(workspace, sessionID, memoryID, repo string) (int, error) {
	wantKey := ""
	if memoryID != "" && repo != "" {
		wantKey = RepoKey(repo)
	}
	if sessionID == "" && wantKey == "" {
		return 0, nil
	}
	marked := 0
	err := WithMemoryLock(workspace, func() error {
		s, err := loadStore(workspace)
		if err != nil {
			return err
		}
		for key, f := range s.files {
			if key == DeveloperKey {
				continue
			}
			for i := range f.Memories {
				m := &f.Memories[i]
				byRecord := sessionID != "" && m.Promoted != nil && m.Promoted.PipelineSessionID == sessionID
				byPipeline := wantKey != "" && key == wantKey && m.ID == memoryID
				if (byRecord || byPipeline) && !m.InRepo {
					m.InRepo = true
					s.dirty[key] = true
					marked++
				}
			}
		}
		return s.save()
	})
	return marked, err
}

// EvidencePrefix starts a memory's template evidence id.
const EvidencePrefix = "memory:"

// EvidenceItems is root's repository memory as template evidence
// (decision M9): confirmed pitfall and convention memories, never
// candidates and never ones already in the repository, whose text came
// from a tool allow accepts (the same-vendor rule, decision M3). Each is
// id "memory:<id>", kind memory, the memory's kind as the reason, its
// text and distinct session count.
func EvidenceItems(workspace, root string, allow func(Tool) bool) ([]focuspipeline.TemplateEvidenceItem, error) {
	if root == "" {
		return nil, nil
	}
	f, err := LoadMemory(workspace, RepoKey(root))
	if err != nil {
		return nil, err
	}
	var out []focuspipeline.TemplateEvidenceItem
	for _, m := range f.Memories {
		if m.State != StateConfirmed || m.InRepo || (m.Kind != "pitfall" && m.Kind != "convention") {
			continue
		}
		if allow != nil && !allow(TextToolOf(m)) {
			continue
		}
		out = append(out, focuspipeline.TemplateEvidenceItem{
			ID: EvidencePrefix + m.ID, Kind: focuspipeline.TemplateEvidenceMemory,
			Reason: m.Kind, Text: m.Text, Count: DistinctSessions(m.Sources),
		})
	}
	return out, nil
}

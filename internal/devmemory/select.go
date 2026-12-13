package devmemory

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

// SelectionLimit is the most characters (runes) the memory lines of a
// <repo-memory> block take together; lines are kept whole.
const SelectionLimit = 1500

// selectionFooter closes every <repo-memory> block.
const selectionFooter = "These are notes from the developer's earlier sessions in this repository. Follow them unless this task says otherwise; if one looks wrong, say so in your report."

// Selection is what a first turn is given from development memory: the
// <repo-memory> block ("" when nothing was selected) and the ids of the
// memories in it, in the block's order.
type Selection struct {
	Block string
	IDs   []string
	// Notes and Developer count the repository's and the developer's lines.
	Notes     int
	Developer int
}

// selected is one candidate line of a selection.
type selected struct {
	m         Memory
	developer bool
	// sessions orders every line alike: the distinct sessions behind it
	// (a developer memory's sources span its repositories).
	sessions int
	// count is the number the line shows: sessions, or repositories for a
	// developer memory.
	count int
}

// kindRank orders kinds as NoteKinds does; an unknown kind goes last.
func kindRank(kind string) int {
	for i, k := range NoteKinds {
		if k == kind {
			return i
		}
	}
	return len(NoteKinds)
}

// SelectMemory picks the memories a first turn in repository repoName
// (key repoKey) is given (decision M7): the repository's confirmed
// memories and the confirmed developer memories, none marked InRepo, a
// developer memory left out when it links to a repository memory already
// in the list. Order: kind (NoteKinds order), then distinct sessions
// (for a developer memory too: its sources' sessions, never its count of
// repositories, which only its line shows), then last_seen, both descending;
// stale memories last. Lines are added whole while their characters stay
// within SelectionLimit. Pure: no model, no files.
func SelectMemory(repoName, repoKey string, repo, developer MemoryFile) Selection {
	var cands []selected
	inRepo := map[string]bool{}
	for _, m := range repo.Memories {
		if m.State != StateConfirmed || m.InRepo || strings.TrimSpace(m.Text) == "" || modelTextOfTask(m) || m.Revalidate {
			continue
		}
		n := DistinctSessions(m.Sources)
		cands = append(cands, selected{m: m, sessions: n, count: n})
		inRepo[m.ID] = true
	}
	for _, m := range developer.Memories {
		if m.State != StateConfirmed || m.InRepo || strings.TrimSpace(m.Text) == "" || linksTo(m, repoKey, inRepo) {
			continue
		}
		cands = append(cands, selected{m: m, developer: true, sessions: DistinctSessions(m.Sources), count: len(m.RepoKeys)})
	}
	sort.SliceStable(cands, func(i, j int) bool {
		a, b := cands[i], cands[j]
		if a.m.Stale != b.m.Stale {
			return !a.m.Stale
		}
		if ka, kb := kindRank(a.m.Kind), kindRank(b.m.Kind); ka != kb {
			return ka < kb
		}
		if a.sessions != b.sessions {
			return a.sessions > b.sessions
		}
		if !a.m.LastSeen.Equal(b.m.LastSeen) {
			return a.m.LastSeen.After(b.m.LastSeen)
		}
		return a.m.ID < b.m.ID
	})
	var sel Selection
	var lines []string
	used := 0
	for _, c := range cands {
		line := selectionLine(c)
		n := utf8.RuneCountInString(line)
		if used+n > SelectionLimit {
			break
		}
		used += n
		lines = append(lines, line)
		sel.IDs = append(sel.IDs, c.m.ID)
		if c.developer {
			sel.Developer++
		} else {
			sel.Notes++
		}
	}
	if len(lines) == 0 {
		return Selection{}
	}
	sel.Block = fmt.Sprintf("<repo-memory repo=%q notes=\"%d\" developer=\"%d\">\n%s\n%s\n</repo-memory>",
		repoName, sel.Notes, sel.Developer, strings.Join(lines, "\n"), selectionFooter)
	return sel
}

// modelTextOfTask reports whether m's text is a model's, read from a
// task (a plan): which vendor wrote it is not recorded, so it is never
// sent to a model — the screen and recall show it, a first turn does not.
func modelTextOfTask(m Memory) bool {
	return m.TextTool == ToolTARS && m.TextOrigin != OriginPerson
}

// linksTo reports whether developer memory d links to a memory of repoKey
// that is in ids.
func linksTo(d Memory, repoKey string, ids map[string]bool) bool {
	for _, l := range d.Links {
		if l.RepoKey == repoKey && ids[l.MemoryID] {
			return true
		}
	}
	return false
}

// selectionLine is "- [kind] text (sessions N, last MM-DD)", or "(repos
// N)" for a developer memory. The text is put on one line.
func selectionLine(c selected) string {
	text := strings.Join(strings.Fields(c.m.Text), " ")
	if c.developer {
		return fmt.Sprintf("- [%s] %s (repos %d)", c.m.Kind, text, c.count)
	}
	return fmt.Sprintf("- [%s] %s (sessions %d, last %s)", c.m.Kind, text, c.count, c.m.LastSeen.UTC().Format("01-02"))
}

// SelectForRepo reads root's repository memory and the developer memory
// from workspace and selects (SelectMemory). root is the repository's top
// level (GitTopLevel); its folder name names it in the block.
func SelectForRepo(workspace, root string) (Selection, error) {
	key := RepoKey(root)
	repo, err := LoadMemory(workspace, key)
	if err != nil {
		return Selection{}, err
	}
	if !hasConfirmed(repo) {
		// No repository memory: nothing is given (developer memory alone
		// does not make a block for a repository TARS knows nothing of).
		return Selection{}, nil
	}
	dev, err := LoadMemory(workspace, DeveloperKey)
	if err != nil {
		return Selection{}, err
	}
	return SelectMemory(filepath.Base(root), key, repo, dev), nil
}

func hasConfirmed(f MemoryFile) bool {
	for _, m := range f.Memories {
		if m.State == StateConfirmed && !m.InRepo {
			return true
		}
	}
	return false
}

// LookupMemories returns the memories named by ids that are still in one
// of workspace's memory files (every repository's and the developer's),
// in ids' order; an id no longer stored is left out. It reads files only:
// a finished pipeline's folder may be gone.
func LookupMemories(workspace string, ids []string) ([]Memory, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	keys, err := memoryKeys(workspace)
	if err != nil {
		return nil, err
	}
	byID := map[string]Memory{}
	for _, key := range append(keys, DeveloperKey) {
		f, err := LoadMemory(workspace, key)
		if err != nil {
			return nil, err
		}
		for _, m := range f.Memories {
			byID[m.ID] = m
		}
	}
	var out []Memory
	for _, id := range ids {
		if m, ok := byID[id]; ok {
			out = append(out, m)
		}
	}
	return out, nil
}

// MemoryCountOf is the number shown next to a memory: distinct sessions,
// or repositories for a developer memory.
func MemoryCountOf(m Memory) int {
	if strings.HasPrefix(m.ID, "d_") || len(m.RepoKeys) > 0 {
		return len(m.RepoKeys)
	}
	return DistinctSessions(m.Sources)
}

package devmemory

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

var selNow = time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)

// confirmed is a confirmed repository memory with sessions distinct
// sessions, last seen daysAgo days before selNow.
func confirmed(id, kind, text string, sessions, daysAgo int) Memory {
	m := Memory{ID: id, Kind: kind, Text: text, State: StateConfirmed, LastSeen: selNow.AddDate(0, 0, -daysAgo)}
	for i := 0; i < sessions; i++ {
		m.Sources = append(m.Sources, MemorySource{NoteID: fmt.Sprintf("%s-n%d", id, i), Tool: ToolClaudeCode, SessionID: fmt.Sprintf("%s-s%d", id, i)})
	}
	return m
}

func developerMem(id, kind, text string, repos ...string) Memory {
	return Memory{ID: id, Kind: kind, Text: text, State: StateConfirmed, RepoKeys: repos, LastSeen: selNow}
}

func TestSelectMemory(t *testing.T) {
	stale := confirmed("m_stale", "pitfall", "Old pitfall.", 5, 100)
	stale.Stale = true
	inRepo := confirmed("m_inrepo", "pitfall", "Already a rule.", 9, 1)
	inRepo.InRepo = true
	candidate := confirmed("m_cand", "pitfall", "Not yet confirmed.", 1, 1)
	candidate.State = StateCandidate
	linked := developerMem("d_linked", "preference", "Same as a repo line.", "app-1", "other-2")
	linked.Links = []MemoryLink{{RepoKey: "app-1", MemoryID: "m_pref"}}
	devCandidate := developerMem("d_cand", "preference", "One repository only.", "app-1")
	devCandidate.State = StateCandidate

	cases := []struct {
		name      string
		repo      []Memory
		developer []Memory
		ids       []string
		lines     []string
	}{
		{
			name: "kind, then sessions, then recency, stale last",
			repo: []Memory{
				confirmed("m_fact", "fact", "A fact.", 9, 1),
				stale,
				confirmed("m_conv_old", "convention", "Older convention.", 2, 9),
				confirmed("m_conv_new", "convention", "Newer convention.", 2, 2),
				confirmed("m_conv_many", "convention", "Busy convention.", 4, 30),
				confirmed("m_pit", "pitfall", "A pitfall.", 2, 3),
			},
			ids: []string{"m_pit", "m_conv_many", "m_conv_new", "m_conv_old", "m_fact", "m_stale"},
			lines: []string{
				"- [pitfall] A pitfall. (sessions 2, last 12-07)",
				"- [convention] Busy convention. (sessions 4, last 11-10)",
				"- [convention] Newer convention. (sessions 2, last 12-08)",
				"- [convention] Older convention. (sessions 2, last 12-01)",
				"- [fact] A fact. (sessions 9, last 12-09)",
				"- [pitfall] Old pitfall. (sessions 5, last 09-01)",
			},
		},
		{
			name: "candidates and in-repo memories are skipped",
			repo: []Memory{inRepo, candidate, confirmed("m_dec", "decision", "A decision.", 2, 0)},
			ids:  []string{"m_dec"},
		},
		{
			name:      "developer lines say repos; a linked or unconfirmed one is left out",
			repo:      []Memory{confirmed("m_pref", "preference", "Same as a repo line.", 2, 0)},
			developer: []Memory{linked, devCandidate, developerMem("d_conv", "convention", "Small commits.", "a", "b", "c")},
			ids:       []string{"d_conv", "m_pref"},
			lines: []string{
				"- [convention] Small commits. (repos 3)",
				"- [preference] Same as a repo line. (sessions 2, last 12-10)",
			},
		},
		{
			name:      "nothing confirmed means no block",
			repo:      []Memory{candidate},
			developer: []Memory{devCandidate},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sel := SelectMemory("app", "app-1", MemoryFile{Memories: tc.repo}, MemoryFile{Memories: tc.developer})
			if !reflect.DeepEqual(sel.IDs, tc.ids) {
				t.Fatalf("ids %v, want %v", sel.IDs, tc.ids)
			}
			if tc.ids == nil {
				if sel.Block != "" {
					t.Fatalf("block for an empty selection: %q", sel.Block)
				}
				return
			}
			for _, l := range tc.lines {
				if !strings.Contains(sel.Block, "\n"+l+"\n") {
					t.Fatalf("block lacks %q:\n%s", l, sel.Block)
				}
			}
		})
	}
}

// A developer memory is ranked on the distinct sessions behind it, like
// every other line, never on its count of repositories (which only its
// line shows).
func TestSelectMemoryRanksDeveloperBySessions(t *testing.T) {
	dev := developerMem("d_many_repos", "convention", "Small commits.", "a", "b", "c")
	dev.Sources = []MemorySource{{NoteID: "dn1", Tool: ToolClaudeCode, SessionID: "ds1"}}
	sel := SelectMemory("app", "app-1",
		MemoryFile{Memories: []Memory{confirmed("m_two", "convention", "Run make fmt.", 2, 0)}},
		MemoryFile{Memories: []Memory{dev}})
	if want := []string{"m_two", "d_many_repos"}; !reflect.DeepEqual(sel.IDs, want) {
		t.Fatalf("ids %v, want %v", sel.IDs, want)
	}
	if !strings.Contains(sel.Block, "- [convention] Small commits. (repos 3)") {
		t.Fatalf("developer line:\n%s", sel.Block)
	}
	// More sessions behind the developer memory put it first.
	dev.Sources = append(dev.Sources, MemorySource{NoteID: "dn2", Tool: ToolCodex, SessionID: "ds2"}, MemorySource{NoteID: "dn3", Tool: ToolClaudeCode, SessionID: "ds3"})
	sel = SelectMemory("app", "app-1",
		MemoryFile{Memories: []Memory{confirmed("m_two", "convention", "Run make fmt.", 2, 0)}},
		MemoryFile{Memories: []Memory{dev}})
	if want := []string{"d_many_repos", "m_two"}; !reflect.DeepEqual(sel.IDs, want) {
		t.Fatalf("ids %v, want %v", sel.IDs, want)
	}
}

func TestSelectMemoryBlockFormat(t *testing.T) {
	sel := SelectMemory("app", "app-1",
		MemoryFile{Memories: []Memory{confirmed("m_a", "pitfall", "Run   make\ntest first.", 2, 0)}},
		MemoryFile{Memories: []Memory{developerMem("d_a", "fact", "Uses Go.", "x", "y")}})
	want := `<repo-memory repo="app" notes="1" developer="1">
- [pitfall] Run make test first. (sessions 2, last 12-10)
- [fact] Uses Go. (repos 2)
These are notes from the developer's earlier sessions in this repository. Follow them unless this task says otherwise; if one looks wrong, say so in your report.
</repo-memory>`
	if sel.Block != want {
		t.Fatalf("block:\n%s\nwant:\n%s", sel.Block, want)
	}
	if sel.Notes != 1 || sel.Developer != 1 {
		t.Fatalf("counts %d %d", sel.Notes, sel.Developer)
	}
}

func TestSelectMemoryCutsWholeLines(t *testing.T) {
	var repo []Memory
	for i := 0; i < 30; i++ {
		repo = append(repo, confirmed(fmt.Sprintf("m_%02d", i), "fact", strings.Repeat("x", 80)+fmt.Sprintf(" %02d", i), 2, i))
	}
	sel := SelectMemory("app", "app-1", MemoryFile{Memories: repo}, MemoryFile{})
	body := strings.TrimSuffix(strings.SplitN(sel.Block, "\n", 2)[1], "\n"+selectionFooter+"\n</repo-memory>")
	lines := strings.Split(body, "\n")
	total := 0
	for _, l := range lines {
		if !strings.HasPrefix(l, "- [fact] ") || !strings.HasSuffix(l, ")") {
			t.Fatalf("cut line %q", l)
		}
		total += utf8.RuneCountInString(l)
	}
	if total > SelectionLimit || total+utf8.RuneCountInString(lines[0]) <= SelectionLimit {
		t.Fatalf("%d lines, %d characters: not cut at the last whole line under %d", len(lines), total, SelectionLimit)
	}
	if len(sel.IDs) != len(lines) || sel.Notes != len(lines) {
		t.Fatalf("ids %d, lines %d", len(sel.IDs), len(lines))
	}
}

func TestSelectForRepoAndLookup(t *testing.T) {
	f := newFixture(t)
	root := filepath.Join(f.root, "app")
	key := RepoKey(root)
	// No repository memory: no block, even with developer memory.
	if err := SaveMemory(f.workspace, DeveloperKey, MemoryFile{Version: 1, Memories: []Memory{developerMem("d_a", "fact", "Uses Go.", "x", "y")}}); err != nil {
		t.Fatal(err)
	}
	if sel, err := SelectForRepo(f.workspace, root); err != nil || sel.Block != "" {
		t.Fatalf("no repository memory: %q %v", sel.Block, err)
	}
	if err := SaveMemory(f.workspace, key, MemoryFile{Version: 1, Memories: []Memory{confirmed("m_a", "pitfall", "Run make test.", 2, 0)}}); err != nil {
		t.Fatal(err)
	}
	sel, err := SelectForRepo(f.workspace, root)
	if err != nil || !strings.HasPrefix(sel.Block, `<repo-memory repo="app" notes="1" developer="1">`) {
		t.Fatalf("selection %q %v", sel.Block, err)
	}
	got, err := LookupMemories(f.workspace, []string{"d_a", "m_gone", "m_a"})
	if err != nil || len(got) != 2 || got[0].ID != "d_a" || got[1].ID != "m_a" {
		t.Fatalf("lookup %+v %v", got, err)
	}
	if MemoryCountOf(got[0]) != 2 || MemoryCountOf(got[1]) != 2 {
		t.Fatalf("counts %d %d", MemoryCountOf(got[0]), MemoryCountOf(got[1]))
	}
	if got, _ := LookupMemories(f.workspace, nil); got != nil {
		t.Fatalf("no ids: %v", got)
	}
}

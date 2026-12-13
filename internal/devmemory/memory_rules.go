package devmemory

import (
	"time"
)

// Ageing (decision M5 and the phase 3 plan).
const (
	// DefaultConfirmSessions is dev_memory.confirm_sessions when unset.
	DefaultConfirmSessions = 2
	// CandidateMaxAge: a candidate not seen for this long is removed.
	CandidateMaxAge = 30 * 24 * time.Hour
	// StaleAfter: a confirmed memory not seen for this long is stale. It
	// is never removed by age.
	StaleAfter = 90 * 24 * time.Hour
	// DeveloperRepos is how many repositories confirm a developer memory.
	DeveloperRepos = 2
)

// DistinctSessions counts the sessions behind sources: several notes from
// one session count once.
func DistinctSessions(sources []MemorySource) int {
	seen := map[string]bool{}
	for _, s := range sources {
		seen[string(s.Tool)+"\x00"+s.SessionID] = true
	}
	return len(seen)
}

// ConfirmState applies the confirmation rule (decision M5): a memory is
// confirmed when its sources come from at least confirmSessions distinct
// sessions (≤ 0: DefaultConfirmSessions), when it is pinned, or when a
// person's own words written to a task stand behind it (the internal
// source, OriginPerson: once is enough). A
// confirmed memory stays confirmed. It reports whether m was confirmed
// just now (ConfirmedAt is set to now then).
func ConfirmState(m *Memory, confirmSessions int, now time.Time) bool {
	if confirmSessions <= 0 {
		confirmSessions = DefaultConfirmSessions
	}
	if m.State == StateConfirmed {
		return false
	}
	if m.Pinned || hasPersonSource(m.Sources) || DistinctSessions(m.Sources) >= confirmSessions {
		m.State = StateConfirmed
		m.ConfirmedAt = now.UTC()
		return true
	}
	m.State = StateCandidate
	return false
}

// NewMemory is a candidate made from one note, seen (first and last) at
// seen: when TARS extracted the note, not when its session ended — a
// session read late (a long backfill) must not age out the next night.
func NewMemory(id, kind, text string, src MemorySource, seen time.Time) Memory {
	at := seen.UTC()
	return Memory{ID: id, Kind: kind, Text: text, TextTool: src.Tool, State: StateCandidate, Sources: []MemorySource{src}, FirstSeen: at, LastSeen: at}
}

// MergeSource adds a matched note, seen at seen (when TARS extracted it),
// to m: the source (once per note id), last_seen, and the note's text
// (with its tool) only when its session ended after every session
// already behind m — otherwise the existing text stays. It reports
// whether anything changed.
func MergeSource(m *Memory, src MemorySource, text string, seen time.Time) bool {
	for _, s := range m.Sources {
		if s.NoteID == src.NoteID {
			return false
		}
	}
	latest := time.Time{}
	for _, s := range m.Sources {
		if s.SessionEnd.After(latest) {
			latest = s.SessionEnd
		}
	}
	if text != "" && src.SessionEnd.After(latest) {
		m.Text = text
		m.TextTool = src.Tool
	}
	m.Sources = append(m.Sources, src)
	at := seen.UTC()
	if at.After(m.LastSeen) {
		m.LastSeen = at
	}
	if m.FirstSeen.IsZero() || at.Before(m.FirstSeen) {
		m.FirstSeen = at
	}
	m.Stale = false
	return true
}

// AgeResult is what one ageing pass did.
type AgeResult struct {
	// Removed are the candidates removed; RemovedNotes their note ids
	// (their L1 lines go too).
	Removed      []string
	RemovedNotes []string
	// StaleNow are the confirmed memories marked stale in this pass.
	StaleNow int
}

// Age applies the ageing rules to memories: a candidate whose last_seen
// is more than CandidateMaxAge before now is removed; a confirmed one is
// never removed, and is stale exactly when its last_seen is more than
// StaleAfter before now. A pinned memory is confirmed, so it is kept.
func Age(memories []Memory, now time.Time) ([]Memory, AgeResult) {
	var res AgeResult
	kept := make([]Memory, 0, len(memories))
	for _, m := range memories {
		age := now.Sub(m.LastSeen)
		if m.State != StateConfirmed && !m.Pinned {
			if age > CandidateMaxAge {
				res.Removed = append(res.Removed, m.ID)
				for _, s := range m.Sources {
					res.RemovedNotes = append(res.RemovedNotes, s.NoteID)
				}
				continue
			}
			kept = append(kept, m)
			continue
		}
		stale := age > StaleAfter
		if stale && !m.Stale {
			res.StaleNow++
		}
		m.Stale = stale
		kept = append(kept, m)
	}
	return kept, res
}

// LinkRepoMemory links repository memory rm (of repoKey) into developer
// memory d: the link and repo key once each, rm's sources tagged with the
// repo key, last_seen.
func LinkRepoMemory(d *Memory, repoKey string, rm Memory) {
	for _, l := range d.Links {
		if l.RepoKey == repoKey && l.MemoryID == rm.ID {
			return
		}
	}
	d.Links = append(d.Links, MemoryLink{RepoKey: repoKey, MemoryID: rm.ID})
	if d.TextTool == "" {
		d.TextTool = TextToolOf(rm)
	}
	hasKey := false
	for _, k := range d.RepoKeys {
		if k == repoKey {
			hasKey = true
		}
	}
	if !hasKey {
		d.RepoKeys = append(d.RepoKeys, repoKey)
	}
	for _, s := range rm.Sources {
		s.RepoKey = repoKey
		d.Sources = append(d.Sources, s)
	}
	if rm.LastSeen.After(d.LastSeen) {
		d.LastSeen = rm.LastSeen
	}
	if d.FirstSeen.IsZero() || (!rm.FirstSeen.IsZero() && rm.FirstSeen.Before(d.FirstSeen)) {
		d.FirstSeen = rm.FirstSeen
	}
	d.Stale = false
}

// PromoteDeveloper applies the developer memory rule: d is confirmed when
// its links cover at least DeveloperRepos distinct repositories, or when
// it is pinned. With too few left (after a forget) it is a candidate
// again unless pinned. It reports whether d was confirmed just now.
func PromoteDeveloper(d *Memory, now time.Time) bool {
	repos := map[string]bool{}
	for _, l := range d.Links {
		repos[l.RepoKey] = true
	}
	if d.Pinned || len(repos) >= DeveloperRepos {
		if d.State == StateConfirmed {
			return false
		}
		d.State = StateConfirmed
		d.ConfirmedAt = now.UTC()
		return true
	}
	d.State = StateCandidate
	d.ConfirmedAt = time.Time{}
	return false
}

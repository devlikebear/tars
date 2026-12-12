package devmemory

import (
	"context"
	"path/filepath"
	"sort"
)

// keyNotesPath is the notes file under a repository key.
func keyNotesPath(workspace, key string) string {
	return filepath.Join(DirPath(workspace), key, notesFile)
}

// consolidate runs after extraction in the same Run: for every repository
// it ages the memories, groups the notes not yet consolidated (the model
// only proposes a match; Go adds the source and decides confirmation),
// then links newly confirmed preferences into developer memory. Matching
// calls go through gate, so they share the daily cap and backoff. Every
// write takes the memory lock for one read-modify-write only, never
// across a model call.
func consolidate(ctx context.Context, gate *callGate, opts RunOptions, forgotten map[string]bool) error {
	keys, err := memoryKeys(gate.workspace)
	if err != nil {
		return err
	}
	for _, key := range keys {
		if err := consolidateRepo(ctx, gate, opts, forgotten, key); err != nil {
			return err
		}
		if err := promoteRepo(ctx, gate, opts, key); err != nil {
			return err
		}
	}
	return nil
}

// prepareRepo ages key's memories (removing aged candidates' L1 lines),
// drops forgotten notes nobody consolidated, and returns the notes not yet
// consolidated, oldest session first.
func prepareRepo(gate *callGate, forgotten map[string]bool, key string) ([]StoredNote, error) {
	workspace, now := gate.workspace, gate.now()
	var pending []StoredNote
	err := WithMemoryLock(workspace, func() error {
		f, err := LoadMemory(workspace, key)
		if err != nil {
			return err
		}
		aged, res := Age(f.Memories, now)
		gate.rec.RemovedByAge += len(res.Removed)
		gate.rec.StaleNow += res.StaleNow
		memChanged := len(res.Removed) > 0 || res.StaleNow > 0 || staleCleared(f.Memories, aged)
		f.Memories = aged

		path := keyNotesPath(workspace, key)
		notes, err := ReadNotes(path)
		if err != nil {
			return err
		}
		drop := map[string]bool{}
		for _, id := range res.RemovedNotes {
			drop[id] = true
		}
		done := map[string]bool{}
		for _, m := range f.Memories {
			for _, s := range m.Sources {
				done[s.NoteID] = true
			}
		}
		kept := make([]StoredNote, 0, len(notes))
		for _, n := range notes {
			if drop[n.ID] || (!done[n.ID] && forgotten[Fingerprint(n.Text)]) {
				continue
			}
			kept = append(kept, n)
			if !done[n.ID] {
				pending = append(pending, n)
			}
		}
		if len(kept) != len(notes) {
			if err := writeNotes(path, kept); err != nil {
				return err
			}
		}
		if memChanged {
			return SaveMemory(workspace, key, f)
		}
		return nil
	})
	sort.SliceStable(pending, func(i, j int) bool {
		if !pending[i].SessionEnd.Equal(pending[j].SessionEnd) {
			return pending[i].SessionEnd.Before(pending[j].SessionEnd)
		}
		return pending[i].ExtractedAt.Before(pending[j].ExtractedAt)
	})
	return pending, err
}

func staleCleared(before, after []Memory) bool {
	was := map[string]bool{}
	for _, m := range before {
		was[m.ID] = m.Stale
	}
	for _, m := range after {
		if was[m.ID] != m.Stale {
			return true
		}
	}
	return false
}

// consolidateRepo groups key's pending notes into its memory.
func consolidateRepo(ctx context.Context, gate *callGate, opts RunOptions, forgotten map[string]bool, key string) error {
	workspace := gate.workspace
	pending, err := prepareRepo(gate, forgotten, key)
	if err != nil {
		return err
	}
	for _, n := range pending {
		f, err := LoadMemory(workspace, key)
		if err != nil {
			return err
		}
		matched := ""
		if candidates := MatchCandidates(f.Memories, n.Kind); len(candidates) > 0 {
			model, ok := opts.Models[n.Tool]
			if !ok || model.Client == nil || !gate.ready() {
				continue // the note waits for a later run
			}
			gate.called()
			id, err := Match(ctx, model.Client, n.Kind, n.Text, candidates)
			if err != nil {
				if ctx.Err() != nil {
					gate.rec.Stopped = StopCancelled
					continue
				}
				gate.failed()
				continue // unconsolidated: retried by a later run
			}
			gate.succeeded()
			matched = id
		}
		if err := applyMatch(gate, opts.ConfirmSessions, key, n, matched); err != nil {
			return err
		}
	}
	return nil
}

// applyMatch adds note n to the memory matched (or to a new candidate when
// matched is empty or no longer there) and applies the confirmation rule.
func applyMatch(gate *callGate, confirmSessions int, key string, n StoredNote, matched string) error {
	now := gate.now()
	return updateMemory(gate.workspace, key, func(f *MemoryFile) (bool, error) {
		for _, m := range f.Memories {
			for _, s := range m.Sources {
				if s.NoteID == n.ID {
					return false, nil
				}
			}
		}
		src := MemorySource{NoteID: n.ID, Tool: n.Tool, SessionID: n.SessionID, SessionEnd: n.SessionEnd, Quote: n.Quote}
		if i := f.find(matched); matched != "" && i >= 0 {
			MergeSource(&f.Memories[i], src, n.Text, now)
			gate.rec.Matched++
			if ConfirmState(&f.Memories[i], confirmSessions, now) {
				gate.rec.ConfirmedNow++
			}
			return true, nil
		}
		m := NewMemory(MemoryID(key, n.ID), n.Kind, n.Text, src, now)
		if ConfirmState(&m, confirmSessions, now) {
			gate.rec.ConfirmedNow++
		}
		f.Memories = append(f.Memories, m)
		gate.rec.NewCandidates++
		return true, nil
	})
}

// PreferenceKind is the kind that may become developer memory.
const PreferenceKind = "preference"

// promoteRepo links key's confirmed preferences that were never compared
// with developer memory: the model proposes which developer memory says
// the same thing (none: a new one); Go links it and confirms a developer
// memory once DeveloperRepos repositories are behind it.
func promoteRepo(ctx context.Context, gate *callGate, opts RunOptions, key string) error {
	workspace := gate.workspace
	f, err := LoadMemory(workspace, key)
	if err != nil {
		return err
	}
	for _, rm := range f.Memories {
		if rm.Kind != PreferenceKind || rm.State != StateConfirmed || rm.Developer != "" {
			continue
		}
		dev, err := LoadMemory(workspace, DeveloperKey)
		if err != nil {
			return err
		}
		matched := ""
		if candidates := MatchCandidates(dev.Memories, PreferenceKind); len(candidates) > 0 {
			model, ok := opts.Models[latestTool(rm)]
			if !ok || model.Client == nil || !gate.ready() {
				continue
			}
			gate.called()
			id, err := Match(ctx, model.Client, PreferenceKind, rm.Text, candidates)
			if err != nil {
				if ctx.Err() != nil {
					gate.rec.Stopped = StopCancelled
					continue
				}
				gate.failed()
				continue
			}
			gate.succeeded()
			matched = id
		}
		if err := linkDeveloper(gate, key, rm.ID, matched); err != nil {
			return err
		}
	}
	return nil
}

// latestTool is the tool of rm's most recent source.
func latestTool(rm Memory) Tool {
	if len(rm.Sources) == 0 {
		return ""
	}
	at, tool := rm.Sources[0].SessionEnd, rm.Sources[0].Tool
	for _, s := range rm.Sources[1:] {
		if s.SessionEnd.After(at) {
			at, tool = s.SessionEnd, s.Tool
		}
	}
	return tool
}

// linkDeveloper links repository memory id of key into developer memory
// matched (or a new one), under one lock for both files.
func linkDeveloper(gate *callGate, key, id, matched string) error {
	workspace, now := gate.workspace, gate.now()
	return WithMemoryLock(workspace, func() error {
		f, err := LoadMemory(workspace, key)
		if err != nil {
			return err
		}
		i := f.find(id)
		if i < 0 || f.Memories[i].Developer != "" {
			return nil
		}
		dev, err := LoadMemory(workspace, DeveloperKey)
		if err != nil {
			return err
		}
		rm := f.Memories[i]
		j := dev.find(matched)
		if matched == "" || j < 0 {
			dev.Memories = append(dev.Memories, Memory{ID: DeveloperMemoryID(key, rm.ID), Kind: PreferenceKind, Text: rm.Text, State: StateCandidate})
			j = len(dev.Memories) - 1
		}
		LinkRepoMemory(&dev.Memories[j], key, rm)
		if PromoteDeveloper(&dev.Memories[j], now) {
			gate.rec.PromotedToDeveloper++
		}
		f.Memories[i].Developer = dev.Memories[j].ID
		if err := SaveMemory(workspace, DeveloperKey, dev); err != nil {
			return err
		}
		return SaveMemory(workspace, key, f)
	})
}

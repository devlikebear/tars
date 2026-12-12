package devmemory

import (
	"encoding/json"
	"errors"
	"os"
	"sort"
	"time"

	"github.com/devlikebear/tars/internal/atomicwrite"
)

// ErrMemoryNotFound: no repository or developer memory has that id.
var ErrMemoryNotFound = errors.New("devmemory: no memory with that id")

// memoryStore is every memory file read once under the lock, so an
// operation can change several and save only those it touched.
type memoryStore struct {
	workspace string
	files     map[string]*MemoryFile
	dirty     map[string]bool
}

func loadStore(workspace string) (*memoryStore, error) {
	keys, err := memoryKeys(workspace)
	if err != nil {
		return nil, err
	}
	s := &memoryStore{workspace: workspace, files: map[string]*MemoryFile{}, dirty: map[string]bool{}}
	for _, key := range append(keys, DeveloperKey) {
		f, err := LoadMemory(workspace, key)
		if err != nil {
			return nil, err
		}
		s.files[key] = &f
	}
	return s, nil
}

// locate finds id: its key and index.
func (s *memoryStore) locate(id string) (string, int) {
	keys := make([]string, 0, len(s.files))
	for k := range s.files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if i := s.files[k].find(id); i >= 0 {
			return k, i
		}
	}
	return "", -1
}

func (s *memoryStore) save() error {
	for key := range s.dirty {
		if err := SaveMemory(s.workspace, key, *s.files[key]); err != nil {
			return err
		}
	}
	return nil
}

// ForgetResult is what forgetting removed (counts only).
type ForgetResult struct {
	Memories     int `json:"memories"`
	Notes        int `json:"notes"`
	Fingerprints int `json:"fingerprints"`
}

// Forget removes memory id for good (decision M13): the memory, the L1
// notes behind it, and its link in developer memory. The fingerprint of
// its text and of every source note's text goes to forgotten.json, which
// phase 2's Verify and consolidation read, so it is never made again.
// Forgetting a developer memory forgets every repository memory linked
// to it as well. All under the memory lock.
func Forget(workspace, id string) (ForgetResult, error) {
	return forget(workspace, "", id)
}

// ForgetIn is Forget for a memory that must be in key's file (a
// repository key or DeveloperKey): one in another file is
// ErrMemoryNotFound, checked under the same lock.
func ForgetIn(workspace, key, id string) (ForgetResult, error) {
	if key == "" {
		return ForgetResult{}, ErrMemoryNotFound
	}
	return forget(workspace, key, id)
}

func forget(workspace, want, id string) (ForgetResult, error) {
	var res ForgetResult
	err := WithMemoryLock(workspace, func() error {
		s, err := loadStore(workspace)
		if err != nil {
			return err
		}
		key, i := s.locate(id)
		if i < 0 || (want != "" && key != want) {
			return ErrMemoryNotFound
		}
		prints := map[string]bool{}
		if key == DeveloperKey {
			d := s.files[DeveloperKey].Memories[i]
			prints[Fingerprint(d.Text)] = true
			for _, l := range d.Links {
				if err := s.forgetRepo(l.RepoKey, l.MemoryID, prints, &res); err != nil {
					return err
				}
			}
			if j := s.files[DeveloperKey].find(id); j >= 0 {
				s.files[DeveloperKey].Memories = append(s.files[DeveloperKey].Memories[:j], s.files[DeveloperKey].Memories[j+1:]...)
				s.dirty[DeveloperKey] = true
				res.Memories++
			}
		} else if err := s.forgetRepo(key, id, prints, &res); err != nil {
			return err
		}
		added, err := addForgotten(workspace, prints)
		if err != nil {
			return err
		}
		res.Fingerprints = added
		return s.save()
	})
	return res, err
}

// forgetRepo removes repository memory id of key, its L1 lines and its
// developer link, collecting fingerprints.
func (s *memoryStore) forgetRepo(key, id string, prints map[string]bool, res *ForgetResult) error {
	f := s.files[key]
	if f == nil {
		return nil
	}
	i := f.find(id)
	if i < 0 {
		return nil
	}
	m := f.Memories[i]
	prints[Fingerprint(m.Text)] = true
	sourceIDs := map[string]bool{}
	for _, src := range m.Sources {
		sourceIDs[src.NoteID] = true
	}
	path := keyNotesPath(s.workspace, key)
	notes, err := ReadNotes(path)
	if err != nil {
		return err
	}
	kept := notes[:0]
	removed := 0
	for _, n := range notes {
		if sourceIDs[n.ID] {
			prints[Fingerprint(n.Text)] = true
			removed++
			continue
		}
		kept = append(kept, n)
	}
	res.Notes += removed
	if removed > 0 {
		if err := writeNotes(path, kept); err != nil {
			return err
		}
	}
	f.Memories = append(f.Memories[:i], f.Memories[i+1:]...)
	s.dirty[key] = true
	res.Memories++
	if m.Developer == "" {
		return nil
	}
	dev := s.files[DeveloperKey]
	j := dev.find(m.Developer)
	if j < 0 {
		return nil
	}
	d := &dev.Memories[j]
	links := d.Links[:0]
	for _, l := range d.Links {
		if l.RepoKey != key || l.MemoryID != id {
			links = append(links, l)
		}
	}
	d.Links = links
	sources := d.Sources[:0]
	for _, src := range d.Sources {
		if src.RepoKey != key || !sourceIDs[src.NoteID] {
			sources = append(sources, src)
		}
	}
	d.Sources = sources
	repoKeys := []string{}
	seen := map[string]bool{}
	for _, l := range d.Links {
		if !seen[l.RepoKey] {
			seen[l.RepoKey] = true
			repoKeys = append(repoKeys, l.RepoKey)
		}
	}
	d.RepoKeys = repoKeys
	s.dirty[DeveloperKey] = true
	if len(d.Links) > 0 && prints[Fingerprint(d.Text)] && !s.retext(d, prints) {
		d.Links = nil // its text is forgotten and no link can give another
	}
	if len(d.Links) == 0 {
		dev.Memories = append(dev.Memories[:j], dev.Memories[j+1:]...)
		res.Memories++
		return nil
	}
	PromoteDeveloper(d, time.Now())
	return nil
}

// retext gives developer memory d, whose text was just forgotten, the
// text of a remaining linked repository memory that is not forgotten,
// and reports whether it found one.
func (s *memoryStore) retext(d *Memory, prints map[string]bool) bool {
	for _, l := range d.Links {
		f := s.files[l.RepoKey]
		if f == nil {
			continue
		}
		if i := f.find(l.MemoryID); i >= 0 && !prints[Fingerprint(f.Memories[i].Text)] {
			d.Text = f.Memories[i].Text
			d.TextTool = TextToolOf(f.Memories[i])
			return true
		}
	}
	return false
}

// addForgotten adds fingerprints to forgotten.json ({"version":1,
// "fingerprints":[…]}, sorted) and returns how many were new. Call it
// under the memory lock.
func addForgotten(workspace string, prints map[string]bool) (int, error) {
	existing, err := LoadForgotten(workspace)
	if err != nil {
		return 0, err
	}
	added := 0
	for fp := range prints {
		if !existing[fp] {
			existing[fp] = true
			added++
		}
	}
	if added == 0 {
		return 0, nil
	}
	list := make([]string, 0, len(existing))
	for fp := range existing {
		list = append(list, fp)
	}
	sort.Strings(list)
	raw, err := json.MarshalIndent(struct {
		Version      int      `json:"version"`
		Fingerprints []string `json:"fingerprints"`
	}{1, list}, "", "  ")
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(DirPath(workspace), 0o700); err != nil {
		return 0, err
	}
	return added, atomicwrite.Write(ForgottenPath(workspace), append(raw, '\n'))
}

// Pin pins memory id and confirms it at once. A pinned repository
// preference is linked into developer memory by the next run.
func Pin(workspace, id string, now time.Time) (Memory, error) {
	var out Memory
	err := WithMemoryLock(workspace, func() error {
		s, err := loadStore(workspace)
		if err != nil {
			return err
		}
		key, i := s.locate(id)
		if i < 0 {
			return ErrMemoryNotFound
		}
		m := &s.files[key].Memories[i]
		m.Pinned = true
		if m.State != StateConfirmed {
			m.State = StateConfirmed
			m.ConfirmedAt = now.UTC()
		}
		s.dirty[key] = true
		out = *m
		return s.save()
	})
	return out, err
}

// ListedMemory is one memory and the key of the file it is in.
type ListedMemory struct {
	Key    string `json:"key"`
	Memory Memory `json:"memory"`
}

// ListMemories lists confirmed memories (all with candidates), of key
// only when key is set, developer memory last; within a file, pinned
// first, then stale last, then newest last_seen.
func ListMemories(workspace, key string, candidates bool) ([]ListedMemory, error) {
	keys, err := memoryKeys(workspace)
	if err != nil {
		return nil, err
	}
	keys = append(keys, DeveloperKey)
	var out []ListedMemory
	for _, k := range keys {
		if key != "" && k != key {
			continue
		}
		f, err := LoadMemory(workspace, k)
		if err != nil {
			return out, err
		}
		ms := append([]Memory(nil), f.Memories...)
		sort.SliceStable(ms, func(i, j int) bool {
			if ms[i].Pinned != ms[j].Pinned {
				return ms[i].Pinned
			}
			if ms[i].Stale != ms[j].Stale {
				return !ms[i].Stale
			}
			return ms[i].LastSeen.After(ms[j].LastSeen)
		})
		for _, m := range ms {
			if m.State == StateConfirmed || candidates {
				out = append(out, ListedMemory{Key: k, Memory: m})
			}
		}
	}
	return out, nil
}

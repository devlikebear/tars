package devmemory

import "strings"

// DiffFunc reports whether any of files changed in root between commit and
// root's HEAD now. An error (an unknown commit, git failing) means the
// check could not be made.
type DiffFunc func(root, commit string, files []string) (bool, error)

// CheckRevalidation compares every internal memory with the code as it is
// now (after a restart): a memory is marked Revalidate when a task behind
// it recorded its commit and files and those files changed since, or the
// check could not be made; it is unmarked when every such source still
// matches. Sources without a commit or files say nothing. A long-term
// memory is never put before the current code. It returns how many
// memories are marked, under the memory lock (diff runs under it: git
// only, never a model).
func CheckRevalidation(workspace string, diff DiffFunc) (int, error) {
	if diff == nil {
		return 0, nil
	}
	marked := 0
	err := WithMemoryLock(workspace, func() error {
		s, err := loadStore(workspace)
		if err != nil {
			return err
		}
		cache := map[string]bool{}
		for key, f := range s.files {
			if key == DeveloperKey {
				continue
			}
			for i := range f.Memories {
				m := &f.Memories[i]
				checked, stale := false, false
				for _, src := range m.Sources {
					if src.Tool != ToolTARS || src.Root == "" || src.Commit == "" || len(src.Files) == 0 {
						continue
					}
					checked = true
					id := src.Root + "\x00" + src.Commit + "\x00" + strings.Join(src.Files, "\x00")
					changed, ok := cache[id]
					if !ok {
						var derr error
						changed, derr = diff(src.Root, src.Commit, src.Files)
						changed = changed || derr != nil
						cache[id] = changed
					}
					if changed {
						stale = true
					}
				}
				if !checked {
					continue
				}
				if m.Revalidate != stale {
					m.Revalidate = stale
					s.dirty[key] = true
				}
				if stale {
					marked++
				}
			}
		}
		return s.save()
	})
	return marked, err
}

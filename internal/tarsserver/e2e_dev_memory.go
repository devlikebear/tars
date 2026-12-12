//go:build e2e

package tarsserver

import (
	"fmt"
	"net/http"
	"time"

	"github.com/devlikebear/tars/internal/devmemory"
)

// init registers POST /v1/e2e/dev-memory, which only exists in a `-tags
// e2e` build: development memory is read from config at start, and a spec
// cannot run a night of extraction, so the route turns first-turn memory
// on or off for this server only and, when it turns it on, writes the
// given confirmed memories as the folder's repository memory. The console
// e2e server leaves dev_memory off; only the spec that needs it turns it
// on, and turns it off again when it ends.
func init() {
	e2eRouteHooks = append(e2eRouteHooks, registerE2EDevMemoryRoute)
}

type e2eDevMemoryRequest struct {
	Enabled  bool   `json:"enabled"`
	Folder   string `json:"folder"`
	Memories []struct {
		Kind string `json:"kind"`
		Text string `json:"text"`
		// State is "candidate" for a candidate (one session); confirmed
		// otherwise. Quote is every source's quote.
		State string `json:"state"`
		Quote string `json:"quote"`
	} `json:"memories"`
}

func registerE2EDevMemoryRoute(mux *http.ServeMux, deps e2eRouteDeps) {
	dm := deps.DevMemory
	if mux == nil || dm == nil {
		return
	}
	mux.HandleFunc("/v1/e2e/dev-memory", func(w http.ResponseWriter, r *http.Request) {
		if !requireMethod(w, r, http.MethodPost) {
			return
		}
		var req e2eDevMemoryRequest
		if !decodeJSONBody(w, r, &req) {
			return
		}
		if !req.Enabled {
			dm.enabled.Store(false)
			dm.setExtraRepos(nil)
			writeJSON(w, http.StatusOK, map[string]any{"enabled": false})
			return
		}
		root, ok := dm.topLevel(req.Folder)
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the folder is not in a git repository"})
			return
		}
		key := devmemory.RepoKey(root)
		now := time.Now().UTC()
		f := devmemory.MemoryFile{Version: 1}
		for i, m := range req.Memories {
			id := devmemory.MemoryID(key, fmt.Sprintf("e2e-%d", i))
			mem := devmemory.Memory{
				ID: id, Kind: m.Kind, Text: m.Text, State: devmemory.StateConfirmed,
				Sources: []devmemory.MemorySource{
					{NoteID: id + "-1", Tool: devmemory.ToolClaudeCode, SessionID: "e2e-1", SessionEnd: now, Quote: m.Quote},
					{NoteID: id + "-2", Tool: devmemory.ToolClaudeCode, SessionID: "e2e-2", SessionEnd: now, Quote: m.Quote},
				},
				FirstSeen: now, LastSeen: now, ConfirmedAt: now,
			}
			if m.State == devmemory.StateCandidate {
				mem.State, mem.ConfirmedAt, mem.Sources = devmemory.StateCandidate, time.Time{}, mem.Sources[:1]
			}
			f.Memories = append(f.Memories, mem)
		}
		if err := devmemory.WithMemoryLock(dm.workspace, func() error { return devmemory.SaveMemory(dm.workspace, key, f) }); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		dm.enabled.Store(true)
		// The folder's repository is a target for the memory screen too:
		// dev_memory.repos is read at start.
		dm.setExtraRepos([]string{root})
		writeJSON(w, http.StatusOK, map[string]any{"enabled": true, "repo_key": key, "root": root})
	})
}

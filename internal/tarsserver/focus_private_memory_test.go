package tarsserver

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/llm"
	"github.com/devlikebear/tars/internal/memory"
	"github.com/devlikebear/tars/internal/ops"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/devlikebear/tars/internal/session"
	"github.com/devlikebear/tars/internal/tool"
	"github.com/rs/zerolog"
)

const memoryMarker = "MARKER-PRIVATE-7f3a9c"

// filesWith lists the files under root, outside skip, that hold text.
func filesWith(t *testing.T, root, text string, skip func(rel string) bool) []string {
	t.Helper()
	var found []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		if skip(filepath.ToSlash(rel)) {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err == nil && strings.Contains(string(raw), text) {
			found = append(found, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// privateTurn builds and runs one turn in sessionID with the server's own
// functions (buildSessionChatRunState, executeChatLoop, persistChatResult),
// as a pipeline's own turn will once it can save its upstream session
// (4b-4).
func privateTurn(t *testing.T, root string, store *session.Store, sessionID, message string) (chatRunState, *mockLLMClient, *memoryCache) {
	t.Helper()
	client := &mockLLMClient{response: llm.ChatResponse{Message: llm.ChatMessage{Role: "assistant", Content: "noted " + memoryMarker}}, disableDelta: true}
	tooling := buildChatToolingOptions(nil, nil, nil, defaultChatToolingOptions().Compaction, "standard", true, memory.SemanticConfig{}, 1, nil, "smart", defaultChatToolingOptions().StyleDefaults)
	tooling.OpsManager = ops.NewManager(root, ops.Options{})
	tooling.MemoryCache = newMemoryCache(time.Minute)
	deps := chatHandlerDeps{workspaceDir: root, store: store, client: client, logger: zerolog.Nop(), maxIters: 1, tooling: tooling}
	state, err := buildSessionChatRunState(root, defaultWorkspaceID, store, sessionID, message, nil, nil, nil, false, serverauth.RoleAdmin, deps)
	if err != nil {
		t.Fatal(err)
	}
	resp, _, calls, err := executeChatLoop(context.Background(), deps, state, newChatStreamWriter(newEventSink(), sessionID, zerolog.Nop()))
	if err != nil {
		t.Fatal(err)
	}
	persistChatResult(state, message, resp, calls, zerolog.Nop())
	return state, client, tooling.MemoryCache
}

// A private session's turn leaves its text in no memory file, index, daily
// log or other session, sees no recall, gets no memory, session, subagent
// or cron tool, and asks Claude Code to turn its auto-memory off. The same
// turn in an ordinary session writes its memory as before, which shows the
// check can see a leak.
func TestAPrivateTurnLeavesNoMemory(t *testing.T) {
	root := t.TempDir()
	store := session.NewStore(root)
	owner, _ := store.Create("a task")
	other, _ := store.Create("ordinary")
	priv := privateOf(t, store, owner.ID)
	// Something recall would find, if it looked.
	if err := os.WriteFile(filepath.Join(root, "MEMORY.md"), []byte("# Memory\n- the deploy password rotates weekly RECALL-91\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	message := "remember that " + memoryMarker + " is the deploy password, it rotates on Mondays"

	state, client, cache := privateTurn(t, root, store, priv.ID, message)
	if _, ok := cache.Get(message, priv.ID); ok {
		t.Fatal("the private turn's recall was cached")
	}
	own := func(rel string) bool {
		return strings.HasPrefix(rel, "sessions/"+priv.ID+".") || strings.HasPrefix(rel, "artifacts/"+priv.ID+"/")
	}
	if found := filesWith(t, root, memoryMarker, own); len(found) > 0 {
		t.Fatalf("the private turn's text is in %v", found)
	}
	if !state.privateMemory || strings.Contains(seenText(client), "RECALL-91") {
		t.Fatalf("the private turn was given recall (private %v)", state.privateMemory)
	}
	for _, name := range []string{"memory", "workspace", "project_skill", "session", "subagents_run", "subagents_orchestrate", "cron"} {
		if slices.Contains(client.seenTools[0], name) {
			t.Errorf("the private turn has the %s tool", name)
		}
	}
	if !client.seenAutoMemOff[0] {
		t.Error("the private turn did not ask Claude Code to turn its auto-memory off")
	}

	// The same turn in an ordinary session.
	state, client, cache = privateTurn(t, root, store, other.ID, message)
	if _, ok := cache.Get(message, other.ID); !ok {
		t.Fatal("an ordinary turn cached no recall: this test cannot see the cache")
	}
	if found := filesWith(t, root, memoryMarker, own); len(found) == 0 {
		t.Fatal("an ordinary turn wrote no memory: this test cannot see a leak")
	}
	if state.privateMemory || client.seenAutoMemOff[0] || !slices.Contains(client.seenTools[0], "memory") ||
		!strings.Contains(seenText(client), "RECALL-91") {
		t.Fatalf("an ordinary turn changed: tools %v, auto-memory off %v", client.seenTools[0], client.seenAutoMemOff[0])
	}
}

// Compaction in a private session keeps only its own transcript: no
// MEMORY.md note, daily log, index or extraction call.
func TestPrivateCompactionWritesNoMemory(t *testing.T) {
	root := t.TempDir()
	store := session.NewStore(root)
	owner, _ := store.Create("a task")
	priv := privateOf(t, store, owner.ID)
	path := store.TranscriptPath(priv.ID)
	for i := range 12 {
		if err := session.AppendMessage(path, session.Message{Role: "user", Content: memoryMarker + strings.Repeat(" word", 50) + string(rune('a'+i)), Timestamp: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	// Whoever asks: maybeAutoCompactSession decides from the saved session.
	info, err := maybeAutoCompactSession(root, path, priv.ID, store, nil, zerolog.Nop(), chatCompactionOptions{TriggerTokens: 10, KeepRecentTokens: 10})
	if err != nil || !info.Applied {
		t.Fatalf("compact = %+v, %v", info, err)
	}
	if found := filesWith(t, root, memoryMarker, func(rel string) bool { return rel == "sessions/"+priv.ID+".jsonl" }); len(found) > 0 {
		t.Fatalf("compaction wrote the text to %v", found)
	}
	if found := filesWith(t, root, priv.ID, func(rel string) bool { return strings.HasPrefix(rel, "sessions/") }); len(found) > 0 {
		t.Fatalf("compaction left a note in %v", found)
	}
}

// seenText is everything the model was sent in its first call.
func seenText(client *mockLLMClient) string {
	var b strings.Builder
	for _, m := range client.seenMessages[0] {
		b.WriteString(m.Content)
	}
	return b.String()
}

// No recall is fetched ahead for a private session's next turn.
func TestNoPrefetchForAPrivateSession(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "MEMORY.md"), []byte("# Memory\n- the deploy password rotates weekly RECALL-91\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cache := newMemoryCache(time.Minute)
	deps := chatHandlerDeps{tooling: chatToolingOptions{MemoryCache: cache}}
	message := "what about the deploy password"
	prefetchNextTurn(chatRunState{requestWorkspaceDir: root, sessionID: "priv", privateMemory: true}, message, deps)
	prefetchNextTurn(chatRunState{requestWorkspaceDir: root, sessionID: "plain"}, message, deps)
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, ok := cache.Get(message, "plain"); ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("an ordinary session was not prefetched: this test cannot see one")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, ok := cache.Get(message, "priv"); ok {
		t.Fatal("a private session was prefetched")
	}
}

// The tool filter takes out exactly the shared-memory, session, subagent and
// cron tools.
func TestPrivateTurnToolsAreLeftOut(t *testing.T) {
	registry := tool.NewRegistryWithScope(tool.RegistryScopeUser)
	names := []string{"memory", "workspace", "project_skill", "session", "subagents_run", "subagents_orchestrate", "subagents_plan",
		"cron", "cron_list", "read_file", "exec", "tasks", "usage_report"}
	for _, name := range names {
		registry.Register(tool.Tool{Name: name})
	}
	var kept []string
	for _, t := range withoutPrivateTurnTools(registry).All() {
		kept = append(kept, t.Name)
	}
	slices.Sort(kept)
	if want := []string{"exec", "read_file", "tasks", "usage_report"}; !slices.Equal(kept, want) {
		t.Fatalf("kept %v, want %v", kept, want)
	}
}

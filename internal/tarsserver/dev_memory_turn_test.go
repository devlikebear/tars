package tarsserver

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/devmemory"
	"github.com/devlikebear/tars/internal/focuschat"
	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/llm"
	"github.com/devlikebear/tars/internal/memory"
	"github.com/devlikebear/tars/internal/serverauth"
	"github.com/devlikebear/tars/internal/session"
	"github.com/rs/zerolog"
)

// devMemoryWorld is a workspace, a git repository, and (once seeded) a
// confirmed memory of that repository.
type devMemoryWorld struct {
	root  string // workspace
	repo  string // repository folder
	top   string // its top level, as GitTopLevel names it
	store *session.Store
}

func newDevMemoryWorld(t *testing.T) devMemoryWorld {
	t.Helper()
	isolateGitEnv(t)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(t.TempDir(), "claude"))
	base := t.TempDir()
	root := filepath.Join(base, "workspace")
	if err := memory.EnsureWorkspace(root); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(base, "app")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", repo, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	top, ok := devmemory.GitTopLevel(context.Background())(repo)
	if !ok {
		t.Fatal("no top level")
	}
	return devMemoryWorld{root: root, repo: repo, top: top, store: session.NewStore(root)}
}

func (w devMemoryWorld) seed(t *testing.T) {
	t.Helper()
	m := devmemory.Memory{ID: "m_one", Kind: "pitfall", Text: "Run make test before pushing.", State: devmemory.StateConfirmed,
		Sources:  []devmemory.MemorySource{{NoteID: "n1", Tool: devmemory.ToolClaudeCode, SessionID: "s1"}, {NoteID: "n2", Tool: devmemory.ToolClaudeCode, SessionID: "s2"}},
		LastSeen: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
	if err := devmemory.SaveMemory(w.root, devmemory.RepoKey(w.top), devmemory.MemoryFile{Version: 1, Memories: []devmemory.Memory{m}}); err != nil {
		t.Fatal(err)
	}
}

// pipelineIn makes a focus pipeline session working in the repository.
func (w devMemoryWorld) pipelineIn(t *testing.T) session.Session {
	t.Helper()
	sess := focusSession(t, w.store, "goal")
	if err := w.store.SetWorkDirs(sess.ID, []string{w.repo}, w.repo); err != nil {
		t.Fatal(err)
	}
	return sess
}

func (w devMemoryWorld) turns(enabled bool) *devMemoryTurns {
	return newDevMemoryTurns(w.root, enabled, zerolog.Nop())
}

func (w devMemoryWorld) build(t *testing.T, dm *devMemoryTurns, sessionID string) chatRunState {
	t.Helper()
	tooling := buildChatToolingOptions(nil, nil, nil, defaultChatToolingOptions().Compaction, "standard", true, memory.SemanticConfig{}, 1, nil, "smart", defaultChatToolingOptions().StyleDefaults)
	tooling.DevMemory = dm
	deps := chatHandlerDeps{workspaceDir: w.root, store: w.store, client: &mockLLMClient{}, logger: zerolog.Nop(), maxIters: 1, tooling: tooling}
	state, err := buildSessionChatRunState(w.root, defaultWorkspaceID, w.store, sessionID, "start", nil, nil, nil, false, serverauth.RoleAdmin, deps)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func (w devMemoryWorld) pipelineFile(t *testing.T, id string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(w.store.WorkspaceDir(), "sessions", id+".pipeline.json"))
	if err != nil {
		t.Fatalf("no pipeline file for %s: %v", id, err)
	}
	return raw
}

var clockLine = regexp.MustCompile(`(?m)^Current time: .*$`)

// messagesText is the request's messages with the clock line taken out.
func messagesText(msgs []llm.ChatMessage) []string {
	out := make([]string, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, m.Role+"\x00"+clockLine.ReplaceAllString(m.Content, ""))
	}
	return out
}

func TestDevMemoryOnAPipelinesFirstTurn(t *testing.T) {
	w := newDevMemoryWorld(t)
	w.seed(t)
	sess := w.pipelineIn(t)
	state := w.build(t, w.turns(true), sess.ID)
	last := state.llmMessages[len(state.llmMessages)-1].Content
	if !strings.Contains(last, `<repo-memory repo="app" notes="1" developer="0">`) || !strings.Contains(last, "- [pitfall] Run make test before pushing. (sessions 2, last 12-01)") {
		t.Fatalf("no memory block in the first turn:\n%s", last)
	}
	if strings.Contains(state.llmMessages[0].Content, "repo-memory") {
		t.Fatal("the memory block went into the system prompt")
	}
	p := pipelineOf(t, w.store, sess.ID)
	if !reflect.DeepEqual(p.MemoryUsed, []string{"m_one"}) {
		t.Fatalf("memory_used = %v", p.MemoryUsed)
	}
	// Recorded once: a second first turn (say a retried one) changes nothing.
	before := w.pipelineFile(t, sess.ID)
	w.turns(true).recordUsed(w.store, sess.ID, []string{"m_other"})
	if after := w.pipelineFile(t, sess.ID); string(after) != string(before) {
		t.Fatalf("memory_used rewritten:\n%s", after)
	}

	// A later turn of the same session gets nothing.
	appendTierPinHistory(t, w.store, sess.ID)
	later := w.build(t, w.turns(true), sess.ID)
	if strings.Contains(later.llmMessages[len(later.llmMessages)-1].Content, "repo-memory") {
		t.Fatal("memory on a later turn")
	}
}

// A resumed claude-code-cli turn has the earlier turns behind it, so it is
// never a first turn.
func TestDevMemoryNotOnAResumedTurn(t *testing.T) {
	w := newDevMemoryWorld(t)
	w.seed(t)
	sess := w.pipelineIn(t)
	appendTierPinHistory(t, w.store, sess.ID)
	if err := w.store.SetUpstreamSession(sess.ID, "claude-code-cli", "upstream-1", nil); err != nil {
		t.Fatal(err)
	}
	if got := w.turns(true).turnContext(nil, w.store, sess.ID, w.repo, false); got != "" {
		t.Fatalf("resumed turn got %q", got)
	}
	state := w.build(t, w.turns(true), sess.ID)
	for _, m := range state.llmMessages {
		if strings.Contains(m.Content, "repo-memory") {
			t.Fatal("memory on a resumed turn")
		}
	}
	if p := pipelineOf(t, w.store, sess.ID); len(p.MemoryUsed) != 0 {
		t.Fatalf("memory_used = %v", p.MemoryUsed)
	}
}

// Off, or on with no confirmed memory for the repository, every turn's
// messages and the pipeline file are exactly what they were without it.
func TestDevMemoryOffOrEmptyChangesNothing(t *testing.T) {
	for _, tc := range []struct {
		name    string
		enabled bool
		seed    bool
	}{
		{"disabled with memory", false, true},
		{"enabled without memory", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newDevMemoryWorld(t)
			if tc.seed {
				w.seed(t)
			}
			sess := w.pipelineIn(t)
			fileBefore := w.pipelineFile(t, sess.ID)
			baseline := w.build(t, nil, sess.ID)
			got := w.build(t, w.turns(tc.enabled), sess.ID)
			if !reflect.DeepEqual(messagesText(got.llmMessages), messagesText(baseline.llmMessages)) {
				t.Fatalf("messages changed:\n%v\nvs\n%v", messagesText(got.llmMessages), messagesText(baseline.llmMessages))
			}
			if after := w.pipelineFile(t, sess.ID); string(after) != string(fileBefore) {
				t.Fatalf("pipeline file changed:\n%s\nvs\n%s", after, fileBefore)
			}
		})
	}
}

func TestDevMemoryOnABotsFirstTurn(t *testing.T) {
	w := newDevMemoryWorld(t)
	w.seed(t)
	sess := w.pipelineIn(t)
	// Past the plan stage: a bot's conversation starts fresh at any stage.
	if _, _, err := focusStoreFor(w.store).Update(sess.ID, func(p focuspipeline.Pipeline) (focuspipeline.Pipeline, error) {
		p.Current = focuspipeline.StageBuild
		return p, nil
	}); err != nil {
		t.Fatal(err)
	}
	dm := w.turns(true)
	bot := &botConversation{id: "private-1", bot: "maker"}
	if got := dm.turnContext(bot, w.store, sess.ID, w.repo, true); !strings.Contains(got, "<repo-memory") {
		t.Fatalf("bot first turn: %q", got)
	}
	if got := dm.turnContext(bot, w.store, sess.ID, w.repo, false); got != "" {
		t.Fatalf("bot later turn: %q", got)
	}
	// The main session past plan, and the second engine, get nothing.
	if got := dm.turnContext(nil, w.store, sess.ID, w.repo, true); got != "" {
		t.Fatalf("main session past plan: %q", got)
	}
	if got := dm.turnContext(&botConversation{id: "engine-1", engine: true}, w.store, sess.ID, w.repo, true); got != "" {
		t.Fatalf("engine conversation: %q", got)
	}
	// A bot conversation of a session that is no pipeline: nothing.
	plain, _ := w.store.Create("plain")
	if got := dm.turnContext(bot, w.store, plain.ID, w.repo, true); got != "" {
		t.Fatalf("bot of no pipeline: %q", got)
	}
}

// A transcript whose newest message alone is over the history budget
// loads as empty history; it is still not a first turn, so the block is
// not given again.
func TestDevMemoryFirstTurnReadsTheWholeTranscript(t *testing.T) {
	w := newDevMemoryWorld(t)
	w.seed(t)
	chat, _ := w.store.Create("chat")
	if err := focuschat.New(w.root).Add(focuschat.Chat{SessionID: chat.ID, CreatedBy: focuschat.CreatedByDesk}); err != nil {
		t.Fatal(err)
	}
	if err := w.store.SetWorkDirs(chat.ID, []string{w.repo}, w.repo); err != nil {
		t.Fatal(err)
	}
	path := w.store.TranscriptPath(chat.ID)
	dm := w.turns(true)
	if !dm.firstTurn(path) {
		t.Fatal("an empty transcript is a first turn")
	}
	huge := strings.Repeat("log line ", chatHistoryMaxTokens) // far over the budget on its own
	if err := session.AppendMessage(path, session.Message{Role: "user", Content: huge}); err != nil {
		t.Fatal(err)
	}
	if snap, err := loadSessionHistorySnapshot(path, chatHistoryMaxTokens); err != nil || len(snap.Messages) != 0 {
		t.Fatalf("the budgeted history should be empty here: %d messages, %v", len(snap.Messages), err)
	}
	if dm.firstTurn(path) {
		t.Fatal("a transcript with a message is not a first turn")
	}
	state := w.build(t, dm, chat.ID)
	if strings.Contains(state.llmMessages[len(state.llmMessages)-1].Content, "repo-memory") {
		t.Fatal("the block was given again after an over-budget message")
	}
	// Off, or no helper: never a first turn, and nothing is read.
	var none *devMemoryTurns
	if w.turns(false).firstTurn(t.TempDir()+"/missing.jsonl") || none.firstTurn(path) || dm.firstTurn("") {
		t.Fatal("firstTurn without development memory")
	}
}

func TestDevMemoryOnAFocusChatsFirstTurn(t *testing.T) {
	w := newDevMemoryWorld(t)
	w.seed(t)
	chat, _ := w.store.Create("chat")
	if err := focuschat.New(w.root).Add(focuschat.Chat{SessionID: chat.ID, CreatedBy: focuschat.CreatedByDesk}); err != nil {
		t.Fatal(err)
	}
	dm := w.turns(true)
	if got := dm.turnContext(nil, w.store, chat.ID, w.repo, true); !strings.Contains(got, "<repo-memory") {
		t.Fatalf("focus chat first turn: %q", got)
	}
	// No folder, a folder outside any repository, a later turn: nothing.
	if got := dm.turnContext(nil, w.store, chat.ID, "", true); got != "" {
		t.Fatalf("no folder: %q", got)
	}
	if got := dm.turnContext(nil, w.store, chat.ID, t.TempDir(), true); got != "" {
		t.Fatalf("not a repository: %q", got)
	}
	if got := dm.turnContext(nil, w.store, chat.ID, w.repo, false); got != "" {
		t.Fatalf("later turn: %q", got)
	}
	// An ordinary chat in the same folder: nothing.
	plain, _ := w.store.Create("plain")
	if got := dm.turnContext(nil, w.store, plain.ID, w.repo, true); got != "" {
		t.Fatalf("ordinary chat: %q", got)
	}
	// Off, and a nil helper: nothing.
	if got := w.turns(false).turnContext(nil, w.store, chat.ID, w.repo, true); got != "" {
		t.Fatalf("disabled: %q", got)
	}
	var none *devMemoryTurns
	if got := none.turnContext(nil, w.store, chat.ID, w.repo, true); got != "" {
		t.Fatalf("nil: %q", got)
	}
}

// An isolated session's worktree is read as its source repository.
func TestDevMemoryFromAWorktree(t *testing.T) {
	w := newDevMemoryWorld(t)
	w.seed(t)
	for _, args := range [][]string{
		{"-c", "user.email=t@example.com", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "init"},
		{"worktree", "add", "-q", filepath.Join(filepath.Dir(w.repo), "wt"), "-b", "wt"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", w.repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	sess := w.pipelineIn(t)
	if got := w.turns(true).turnContext(nil, w.store, sess.ID, filepath.Join(filepath.Dir(w.repo), "wt"), true); !strings.Contains(got, "<repo-memory") {
		t.Fatalf("worktree first turn: %q", got)
	}
}

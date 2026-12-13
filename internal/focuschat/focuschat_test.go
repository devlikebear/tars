package focuschat

import (
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/devlikebear/tars/internal/session"
)

func TestStoreRecordsChats(t *testing.T) {
	s := New(t.TempDir())
	if chats, err := s.List(); err != nil || len(chats) != 0 {
		t.Fatalf("empty list = %v %v", chats, err)
	}
	if err := s.Add(Chat{SessionID: " "}); err == nil {
		t.Fatal("a chat without a session was added")
	}
	if err := s.Add(Chat{SessionID: "a", CreatedBy: "anyone", DeviceID: "d"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Add(Chat{SessionID: "b", CreatedBy: CreatedByPhone, DeviceID: "phone-1"}); err != nil {
		t.Fatal(err)
	}
	a, ok, err := s.Get("a")
	if err != nil || !ok || a.CreatedBy != CreatedByDesk || a.DeviceID != "" || a.Tasks == nil {
		t.Fatalf("desk chat = %+v %v %v", a, ok, err)
	}
	if b, _, _ := s.Get("b"); b.CreatedBy != CreatedByPhone || b.DeviceID != "phone-1" {
		t.Fatalf("phone chat = %+v", b)
	}

	t0 := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	if c, err := s.MarkSeen("a", t0); err != nil || c.SeenAt == nil || !c.SeenAt.Equal(t0) {
		t.Fatalf("seen = %+v %v", c, err)
	}
	if c, _ := s.MarkSeen("a", t0.Add(-time.Hour)); !c.SeenAt.Equal(t0) {
		t.Fatalf("an older seen time moved it back: %v", c.SeenAt)
	}
	if _, err := s.MarkSeen("x", t0); err != ErrNotFound {
		t.Fatalf("seen of a stranger = %v", err)
	}
	if c, err := s.AddTask("a", "p1", t0); err != nil || len(c.Tasks) != 1 || c.Tasks[0].PipelineSessionID != "p1" {
		t.Fatalf("task = %+v %v", c, err)
	}
	if _, err := s.AddTask("x", "p1", t0); err != ErrNotFound {
		t.Fatalf("task of a stranger = %v", err)
	}
	// Adding again replaces.
	if err := s.Add(Chat{SessionID: "a"}); err != nil {
		t.Fatal(err)
	}
	if chats, _ := s.List(); len(chats) != 2 || len(chats[0].Tasks) != 0 {
		t.Fatalf("after re-add = %+v", chats)
	}
	if removed, err := s.Remove("a"); err != nil || !removed {
		t.Fatalf("remove = %v %v", removed, err)
	}
	if removed, err := s.Remove("a"); err != nil || removed {
		t.Fatalf("second remove = %v %v", removed, err)
	}
	if chats, _ := s.List(); len(chats) != 1 || chats[0].SessionID != "b" {
		t.Fatalf("after remove = %+v", chats)
	}
	raw, err := os.ReadFile(s.Path())
	if err != nil || !strings.Contains(string(raw), `"tasks": []`) {
		t.Fatalf("file = %s %v", raw, err)
	}
}

func TestStoreConcurrentWritesKeepEveryChat(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// A store per writer, as the server makes one per request.
			if err := New(dir).Add(Chat{SessionID: string(rune('a' + i))}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if chats, _ := New(dir).List(); len(chats) != 20 {
		t.Fatalf("chats = %d", len(chats))
	}
}

func TestStoreRefusesABrokenFile(t *testing.T) {
	s := New(t.TempDir())
	if err := s.Add(Chat{SessionID: "a"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.Path(), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.List(); err == nil {
		t.Fatal("a broken file was read")
	}
	if err := s.Add(Chat{SessionID: "b"}); err == nil {
		t.Fatal("a broken file was overwritten")
	}
	if _, _, err := s.Get("a"); err == nil {
		t.Fatal("get read a broken file")
	}
}

func TestUnread(t *testing.T) {
	t0 := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	later := t0.Add(time.Minute)
	for _, c := range []struct {
		name  string
		reply time.Time
		seen  *time.Time
		want  bool
	}{
		{"no reply", time.Time{}, nil, false},
		{"reply never seen", t0, nil, true},
		{"reply after seen", later, &t0, true},
		{"reply before seen", t0, &later, false},
		{"reply at seen", t0, &t0, false},
	} {
		if got := Unread(c.reply, c.seen); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func TestSummarize(t *testing.T) {
	t0 := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	if got := Summarize(nil); got.Preview != "" || !got.LastReplyAt.IsZero() {
		t.Fatalf("empty = %+v", got)
	}
	msgs := []session.Message{
		{Role: "user", Content: "first", Timestamp: t0},
		{Role: "assistant", Content: "answer\n\non two lines", Timestamp: t0.Add(time.Minute)},
		{Role: "tool", Content: "tool output", Timestamp: t0.Add(2 * time.Minute)},
		{Role: "assistant", Content: "thinking out loud", Interim: true, Timestamp: t0.Add(3 * time.Minute)},
	}
	got := Summarize(msgs)
	if got.Preview != "answer on two lines" || !got.LastReplyAt.Equal(t0.Add(time.Minute)) {
		t.Fatalf("summary = %+v", got)
	}
	msgs = append(msgs, session.Message{Role: "user", Content: "follow up\n<console-context>hidden</console-context>", Timestamp: t0.Add(4 * time.Minute)})
	got = Summarize(msgs)
	if got.Preview != "follow up" || !got.LastReplyAt.Equal(t0.Add(time.Minute)) {
		t.Fatalf("summary after a question = %+v", got)
	}
	long := Summarize([]session.Message{{Role: "user", Content: strings.Repeat("가", 300)}})
	if n := len([]rune(long.Preview)); n != PreviewMax || !strings.HasSuffix(long.Preview, "…") {
		t.Fatalf("long preview = %d runes", n)
	}
}

func TestStoreWriteFailsWhereNoFolderCanBe(t *testing.T) {
	dir := t.TempDir()
	// _shared/focus is a file: the record's folder cannot be made.
	if err := os.MkdirAll(dir+"/_shared", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/_shared/focus", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := New(dir).Add(Chat{SessionID: "a"}); err == nil {
		t.Fatal("a chat was recorded where no folder can be")
	}
}

func TestWatchChangesTellsEachWatcherUntilStopped(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	var mu sync.Mutex
	a, b := 0, 0
	stopA := WatchChanges(dir, func() { mu.Lock(); a++; mu.Unlock() })
	stopB := WatchChanges(dir, func() { mu.Lock(); b++; mu.Unlock() })
	other := WatchChanges(t.TempDir(), func() { t.Error("a watcher of another workspace was told") })
	defer other()

	if err := s.Add(Chat{SessionID: "a"}); err != nil {
		t.Fatal(err)
	}
	s.Changed()
	stopA()
	if _, err := s.Remove("a"); err != nil {
		t.Fatal(err)
	}
	stopB()
	s.Changed()

	mu.Lock()
	defer mu.Unlock()
	if a != 2 || b != 3 {
		t.Fatalf("watchers told a=%d b=%d, want 2 and 3", a, b)
	}
	watchMu.Lock()
	defer watchMu.Unlock()
	if _, ok := watchers[s.path]; ok {
		t.Fatal("stopped watchers are still registered")
	}
}

// The board's chat is one record's mark: marking another moves it, and a
// removed record takes it along.
func TestStoreKeepsOneBoardChat(t *testing.T) {
	s := New(t.TempDir())
	if _, ok, err := s.Board(); err != nil || ok {
		t.Fatalf("an empty store has a board chat: %v %v", ok, err)
	}
	for _, id := range []string{"a", "b"} {
		if err := s.Add(Chat{SessionID: id, CreatedBy: CreatedByDesk}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.MarkBoard("a"); err != nil {
		t.Fatal(err)
	}
	if c, ok, err := s.Board(); err != nil || !ok || c.SessionID != "a" {
		t.Fatalf("board = %+v %v %v", c, ok, err)
	}
	if err := s.MarkBoard("b"); err != nil {
		t.Fatal(err)
	}
	if c, ok, _ := s.Board(); !ok || c.SessionID != "b" {
		t.Fatalf("board after moving it = %+v", c)
	}
	if a, _, _ := s.Get("a"); a.Board {
		t.Fatal("the old board chat kept its mark")
	}
	if err := s.MarkBoard("missing"); err == nil {
		t.Fatal("a chat with no record was marked")
	}
	if _, err := s.Remove("b"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.Board(); ok {
		t.Fatal("a removed board chat is still the board's")
	}
}

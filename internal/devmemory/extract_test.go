package devmemory

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/devlikebear/tars/pkg/llm"
)

// fakeClient answers each Chat with the next reply (the last one repeats)
// and records what it was sent. It never reaches a model.
type fakeClient struct {
	mu      sync.Mutex
	replies []fakeReply
	calls   []fakeCall
}

type fakeReply struct {
	content string
	err     error
	tools   bool
}

type fakeCall struct {
	messages []llm.ChatMessage
	opts     llm.ChatOptions
}

func (f *fakeClient) Ask(context.Context, string) (string, error) {
	return "", errors.New("not used")
}

func (f *fakeClient) Chat(_ context.Context, messages []llm.ChatMessage, opts llm.ChatOptions) (llm.ChatResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fakeCall{messages: messages, opts: opts})
	if len(f.replies) == 0 {
		return llm.ChatResponse{Message: llm.ChatMessage{Content: `{"notes":[]}`}}, nil
	}
	r := f.replies[0]
	if len(f.replies) > 1 {
		f.replies = f.replies[1:]
	}
	if r.err != nil {
		return llm.ChatResponse{}, r.err
	}
	resp := llm.ChatResponse{Message: llm.ChatMessage{Role: "assistant", Content: r.content}}
	if r.tools {
		resp.Message.ToolCalls = []llm.ToolCall{{ID: "x", Name: "exec"}}
	}
	return resp, nil
}

func (f *fakeClient) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func TestExtractIsDecisionOnly(t *testing.T) {
	c := &fakeClient{replies: []fakeReply{{content: "```json\n{\"notes\":[]}\n```"}}}
	notes, err := Extract(context.Background(), c, "/srv/app", ToolClaudeCode, "[user] hello")
	if err != nil || len(notes) != 0 {
		t.Fatalf("notes = %v err = %v", notes, err)
	}
	call := c.calls[0]
	if call.opts.ToolChoice == nil || call.opts.ClaudeCodePermissionMode != "plan" || call.opts.PersistSession || call.opts.ResumeSessionID != "" {
		t.Fatalf("options are not decision-only: %+v", call.opts)
	}
	if len(call.messages) != 2 || !strings.Contains(call.messages[1].Content, "<session untrusted-data>\n[user] hello\n</session>") {
		t.Fatalf("messages = %+v", call.messages)
	}
	if !strings.Contains(call.messages[0].Content, "pitfall") || !strings.Contains(call.messages[0].Content, `{"notes":[]}`) {
		t.Fatalf("system prompt = %q", call.messages[0].Content)
	}
	if _, err := Extract(context.Background(), nil, "/srv/app", ToolCodex, "x"); err == nil {
		t.Fatal("a nil client did not fail")
	}
}

func TestExtractFailedCalls(t *testing.T) {
	tests := []struct {
		name  string
		reply fakeReply
		want  error
	}{
		{"broken json", fakeReply{content: `{"notes":[`}, ErrBadReply},
		{"unknown top-level key", fakeReply{content: `{"notes":[],"extra":1}`}, ErrBadReply},
		{"unknown note key", fakeReply{content: `{"notes":[{"kind":"fact","text":"t","quote":"q","scope":"repo","why":"x"}]}`}, ErrBadReply},
		{"missing notes key", fakeReply{content: `{}`}, ErrBadReply},
		{"prose around the object", fakeReply{content: `{"notes":[]} done`}, ErrBadReply},
		{"tool attempt", fakeReply{content: `{"notes":[]}`, tools: true}, ErrToolAttempt},
		{"provider error", fakeReply{err: errors.New("boom")}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := &fakeClient{replies: []fakeReply{tc.reply}}
			_, err := Extract(context.Background(), c, "/srv/app", ToolCodex, "text")
			if err == nil {
				t.Fatal("no error")
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestVerify(t *testing.T) {
	sent := "[user] please run   make test before\n\tpushing any branch\n[assistant] the lint step fails when gofmt was skipped"
	good := Note{Kind: "convention", Text: "Run make test before pushing.", Quote: "please run make test before pushing any branch", Scope: ScopeRepo}
	forgottenNote := Note{Kind: "pitfall", Text: "Lint   fails without gofmt.", Quote: "the lint step fails when gofmt was skipped", Scope: ScopeDevelop}
	forgotten := map[string]bool{Fingerprint("Lint fails without gofmt.  "): true}
	tests := []struct {
		name string
		note Note
		drop DropReason
	}{
		{"a quote differing only in whitespace runs is kept", good, ""},
		{"a quote not in the text is dropped", Note{Kind: "fact", Text: "x", Quote: "this sentence is not in the session text", Scope: ScopeRepo}, DropQuoteNotFound},
		{"an unknown kind is dropped", Note{Kind: "rumor", Text: "x", Quote: good.Quote, Scope: ScopeRepo}, DropKind},
		{"an over-long text is dropped", Note{Kind: "fact", Text: strings.Repeat("a", MaxNoteText+1), Quote: good.Quote, Scope: ScopeRepo}, DropText},
		{"an empty text is dropped", Note{Kind: "fact", Text: "  ", Quote: good.Quote, Scope: ScopeRepo}, DropText},
		{"a bad scope is dropped", Note{Kind: "fact", Text: "x", Quote: good.Quote, Scope: "team"}, DropScope},
		{"a short quote is dropped", Note{Kind: "fact", Text: "x", Quote: "make test", Scope: ScopeRepo}, DropQuoteLength},
		{"an over-long quote is dropped", Note{Kind: "fact", Text: "x", Quote: strings.Repeat("b", MaxQuoteLen+1), Scope: ScopeRepo}, DropQuoteLength},
		{"a forgotten fingerprint is dropped", forgottenNote, DropForgotten},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			kept, dropped := Verify([]Note{tc.note}, sent, forgotten)
			if tc.drop == "" {
				if len(kept) != 1 || kept[0].Quote != "please run make test before pushing any branch" || len(dropped) != 0 {
					t.Fatalf("kept %+v dropped %v", kept, dropped)
				}
				return
			}
			if len(kept) != 0 || dropped[tc.drop] != 1 {
				t.Fatalf("kept %+v dropped %v, want %s", kept, dropped, tc.drop)
			}
		})
	}
	t.Run("notes past six are dropped", func(t *testing.T) {
		notes := make([]Note, MaxNotes+2)
		for i := range notes {
			notes[i] = good
		}
		kept, dropped := Verify(notes, sent, nil)
		if len(kept) != MaxNotes || dropped[DropTooMany] != 2 {
			t.Fatalf("kept %d dropped %v", len(kept), dropped)
		}
	})
}

func TestLoadForgotten(t *testing.T) {
	f := newFixture(t)
	got, err := LoadForgotten(f.workspace)
	if err != nil || len(got) != 0 {
		t.Fatalf("missing file = %v err = %v", got, err)
	}
	if err := os.MkdirAll(DirPath(f.workspace), 0o755); err != nil {
		t.Fatal(err)
	}
	fp := Fingerprint("a note")
	if err := os.WriteFile(ForgottenPath(f.workspace), []byte(`{"version":1,"fingerprints":["`+strings.ToUpper(fp)+`",""]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err = LoadForgotten(f.workspace)
	if err != nil || len(got) != 1 || !got[fp] {
		t.Fatalf("forgotten = %v err = %v", got, err)
	}
	if err := os.WriteFile(ForgottenPath(f.workspace), []byte(`{`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadForgotten(f.workspace); err == nil {
		t.Fatal("a broken forgotten file read")
	}
}

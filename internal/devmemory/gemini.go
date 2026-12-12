package devmemory

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// errNoGeminiSession: a Gemini CLI chat file with no sessionId.
var errNoGeminiSession = errors.New("devmemory: gemini chat has no sessionId")

// GeminiTmpDir is where the Gemini CLI keeps its per-project folders:
// ~/.gemini/tmp. Each holds chats/session-*.json.
func GeminiTmpDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".gemini", "tmp")
}

// GeminiFiles lists dir/*/chats/session-*.json, sorted. The older
// logs.json next to chats holds the user's prompts only and is not read.
func GeminiFiles(dir string) []string {
	if dir == "" {
		return nil
	}
	files, err := filepath.Glob(filepath.Join(dir, "*", "chats", "session-*.json"))
	if err != nil {
		return nil
	}
	sort.Strings(files)
	return files
}

// ProjectHash is how the Gemini CLI names the folder it was started in: the
// sha256 of the path, in hex.
func ProjectHash(path string) string {
	sum := sha256.Sum256([]byte(path))
	return hex.EncodeToString(sum[:])
}

// GeminiRoots maps the project hash of every form of each target root
// (as given and with symlinks resolved) to that root: a chat file records
// only the hash, never the folder.
func GeminiRoots(targets []string) map[string]string {
	out := map[string]string{}
	for _, t := range targets {
		for _, form := range pathForms(t) {
			out[ProjectHash(form)] = t
		}
	}
	return out
}

type geminiChat struct {
	SessionID   string          `json:"sessionId"`
	ProjectHash string          `json:"projectHash"`
	StartTime   string          `json:"startTime"`
	LastUpdated string          `json:"lastUpdated"`
	Messages    []geminiMessage `json:"messages"`
}

type geminiMessage struct {
	Timestamp string           `json:"timestamp"`
	Type      string           `json:"type"`
	Content   json.RawMessage  `json:"content"`
	ToolCalls []geminiToolCall `json:"toolCalls"`
}

type geminiToolCall struct {
	ID            string          `json:"id"`
	Name          string          `json:"name"`
	Status        string          `json:"status"`
	Timestamp     string          `json:"timestamp"`
	ResultDisplay json.RawMessage `json:"resultDisplay"`
}

func readGeminiChat(path string) (geminiChat, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return geminiChat{}, err
	}
	var chat geminiChat
	if err := json.Unmarshal(raw, &chat); err != nil {
		return geminiChat{}, err
	}
	if strings.TrimSpace(chat.SessionID) == "" {
		return geminiChat{}, errNoGeminiSession
	}
	return chat, nil
}

// geminiIdentity names one chat file for its cursor: the hash of its
// session id. The CLI rewrites the whole file as the session grows, so its
// first bytes (they hold lastUpdated) say nothing about whether it is the
// same session.
func geminiIdentity(sessionID string) string {
	sum := sha256.Sum256([]byte("gemini:" + sessionID))
	return hex.EncodeToString(sum[:])
}

// geminiStartFrom is startFrom for a chat file: the position is a count of
// messages, kept while the file still holds the same session and at least
// that many messages.
func geminiStartFrom(path string, saved Cursor, ok bool) (offset int64, first bool) {
	if !ok {
		return 0, true
	}
	chat, err := readGeminiChat(path)
	if err != nil || saved.HeadLen != 0 || saved.HeadHash != geminiIdentity(chat.SessionID) || saved.Offset > int64(len(chat.Messages)) {
		return 0, false
	}
	return saved.Offset, false
}

// geminiCursorAt is cursorAt for a chat file: offset messages read.
func geminiCursorAt(path string, offset int64) (Cursor, error) {
	chat, err := readGeminiChat(path)
	if err != nil {
		return Cursor{}, err
	}
	return Cursor{Path: path, Offset: offset, HeadHash: geminiIdentity(chat.SessionID)}, nil
}

// ReadGemini reads one Gemini CLI chat file (one session) from message
// offset on. Its folder is the target root whose project hash it records
// (roots, GeminiRoots); a hash matching no target leaves CWD empty, so the
// session counts as not on the target list. user messages are the
// developer's, gemini messages the model's with their tool calls; info and
// error messages are the CLI's own and are dropped. TARS never runs the
// Gemini CLI (its gemini providers call the API), so no session is TARS's.
// The returned Offset is the number of messages read.
func ReadGemini(path string, offset int64, roots map[string]string) (FileRead, error) {
	chat, err := readGeminiChat(path)
	if err != nil {
		return FileRead{Offset: offset}, err
	}
	if offset < 0 || offset > int64(len(chat.Messages)) {
		offset = 0
	}
	b := newSessionBuilder(ToolGemini)
	s := b.get(chat.SessionID, offset)
	s.CWD = roots[strings.ToLower(strings.TrimSpace(chat.ProjectHash))]
	if offset == 0 {
		b.touch(s, parseTime(chat.StartTime))
	}
	for _, m := range chat.Messages[offset:] {
		at := parseTime(m.Timestamp)
		switch m.Type {
		case "user":
			if text := geminiText(m.Content); strings.TrimSpace(text) != "" {
				b.add(s, Entry{Role: RoleUser, Text: text, At: at})
			}
		case "gemini":
			if text := geminiText(m.Content); strings.TrimSpace(text) != "" {
				b.add(s, Entry{Role: RoleAssistant, Text: text, At: at})
			}
			for _, tc := range m.ToolCalls {
				readGeminiToolCall(b, s, tc, at)
			}
		}
	}
	return FileRead{Sessions: b.sessions(), Offset: int64(len(chat.Messages))}, nil
}

func readGeminiToolCall(b *sessionBuilder, s *Session, tc geminiToolCall, at time.Time) {
	if t := parseTime(tc.Timestamp); !t.IsZero() {
		at = t
	}
	failed := strings.EqualFold(tc.Status, "error") || strings.EqualFold(tc.Status, "cancelled")
	var display string
	if json.Unmarshal(tc.ResultDisplay, &display) != nil {
		display = ""
	}
	b.add(s, Entry{Role: RoleTool, Tool: tc.Name, Text: display, Failed: failed, At: at})
}

// geminiText reads a message's content: a string, or a list of parts whose
// text fields are joined.
func geminiText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var parts []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return ""
	}
	texts := make([]string, 0, len(parts))
	for _, p := range parts {
		if strings.TrimSpace(p.Text) != "" {
			texts = append(texts, p.Text)
		}
	}
	return strings.Join(texts, "\n")
}

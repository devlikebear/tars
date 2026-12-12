package devmemory

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// errNoSessionMeta: a Codex log whose first line is not session_meta.
var errNoSessionMeta = errors.New("devmemory: codex log has no session_meta first line")

// CodexSessionsDir is where Codex keeps its session logs:
// $CODEX_HOME/sessions, else ~/.codex/sessions.
func CodexSessionsDir() string {
	if dir := strings.TrimSpace(os.Getenv("CODEX_HOME")); dir != "" {
		return filepath.Join(dir, "sessions")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".codex", "sessions")
}

// CodexFiles lists every *.jsonl under dir (any depth), sorted.
func CodexFiles(dir string) []string {
	if dir == "" {
		return nil
	}
	var files []string
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), ".jsonl") {
			files = append(files, path)
		}
		return nil
	})
	sort.Strings(files)
	return files
}

type codexLine struct {
	Timestamp string          `json:"timestamp"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
}

type codexMeta struct {
	ID         string `json:"id"`
	CWD        string `json:"cwd"`
	Originator string `json:"originator"`
	Git        *struct {
		Branch string `json:"branch"`
	} `json:"git"`
}

type codexItem struct {
	Type    string          `json:"type"`
	Role    string          `json:"role"`
	Name    string          `json:"name"`
	CallID  string          `json:"call_id"`
	Status  string          `json:"status"`
	Output  json.RawMessage `json:"output"`
	Content json.RawMessage `json:"content"`
	Action  *struct {
		Type string `json:"type"`
	} `json:"action"`
}

type codexContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// codexTARSOriginator reports an originator of sessions TARS starts: its
// codex-cli provider runs `codex exec`.
func codexTARSOriginator(originator string) bool {
	o := strings.ToLower(strings.TrimSpace(originator))
	return o == "codex_exec" || strings.HasPrefix(o, "codex_sdk")
}

// ReadCodex reads one Codex log from offset. The first line must be
// session_meta (its payload gives the session id, cwd, originator and git
// branch); after it the user and assistant messages and the tool calls with
// their outputs are read. Other line types (event_msg, turn_context, …)
// and unknown fields are ignored.
func ReadCodex(path string, offset int64) (FileRead, error) {
	head, err := firstLine(path)
	if errors.Is(err, io.EOF) {
		// No complete first line yet: a session still being started.
		return FileRead{Offset: offset}, nil
	}
	if err != nil {
		return FileRead{Offset: offset}, err
	}
	var first codexLine
	var meta codexMeta
	if json.Unmarshal(head, &first) != nil || first.Type != "session_meta" || json.Unmarshal(first.Payload, &meta) != nil {
		return FileRead{Offset: offset}, errNoSessionMeta
	}
	id := meta.ID
	if id == "" {
		id = strings.TrimSuffix(filepath.Base(path), ".jsonl")
	}
	b := newSessionBuilder(ToolCodex)
	// A Codex log is one session; what this read sees of it starts at
	// offset.
	s := b.get(id, offset)
	s.CWD = meta.CWD
	if meta.Git != nil {
		s.Branch = meta.Git.Branch
	}
	if codexTARSOriginator(meta.Originator) {
		s.TARSRun = true
	}
	b.touch(s, parseTime(first.Timestamp))
	end, err := readLines(path, offset, func(raw []byte, _ int64) {
		if s.TARSRun {
			return
		}
		var l codexLine
		if json.Unmarshal(raw, &l) != nil || l.Type != "response_item" {
			return
		}
		var item codexItem
		if json.Unmarshal(l.Payload, &item) != nil {
			return
		}
		readCodexItem(b, s, item, parseTime(l.Timestamp))
	})
	if err != nil {
		return FileRead{Offset: offset}, err
	}
	return FileRead{Sessions: b.sessions(), Offset: end}, nil
}

func readCodexItem(b *sessionBuilder, s *Session, item codexItem, at time.Time) {
	switch item.Type {
	case "message":
		var role Role
		switch item.Role {
		case "user":
			role = RoleUser
		case "assistant":
			role = RoleAssistant
		default:
			return
		}
		var parts []codexContent
		if json.Unmarshal(item.Content, &parts) != nil {
			return
		}
		texts := make([]string, 0, len(parts))
		for _, p := range parts {
			if strings.TrimSpace(p.Text) != "" {
				texts = append(texts, p.Text)
			}
		}
		text := strings.Join(texts, "\n")
		if strings.TrimSpace(text) == "" || (role == RoleUser && codexInjected(text)) {
			return
		}
		b.add(s, Entry{Role: role, Text: text, At: at})
	case "function_call", "custom_tool_call":
		b.call(s, item.CallID, Entry{Role: RoleTool, Tool: item.Name, At: at})
	case "local_shell_call":
		b.call(s, item.CallID, Entry{Role: RoleTool, Tool: "shell", At: at})
		if item.Status == "failed" || item.Status == "incomplete" {
			b.result(s, item.CallID, "", true, at)
		}
	case "function_call_output", "custom_tool_call_output", "local_shell_call_output":
		text, failed := codexOutput(item.Output)
		b.result(s, item.CallID, text, failed, at)
	}
}

// codexInjected: user-role text Codex adds itself (environment and
// AGENTS.md instructions), not something the developer typed.
func codexInjected(text string) bool {
	t := strings.TrimSpace(text)
	for _, prefix := range []string{"<environment_context>", "<user_instructions>", "# AGENTS.md instructions", "<permissions instructions>"} {
		if strings.HasPrefix(t, prefix) {
			return true
		}
	}
	return false
}

var codexExitCode = regexp.MustCompile(`(?m)^(?:Exit code|Process exited with code):? (-?\d+)`)

// codexOutput reads a tool output: a string that is plain text ("Exit
// code: N" first), or JSON {"output", "metadata": {"exit_code"}}, or an
// object {"content", "success"}.
func codexOutput(raw json.RawMessage) (string, bool) {
	var text string
	if json.Unmarshal(raw, &text) != nil {
		text = string(raw)
	}
	var wrapped struct {
		Output   *string `json:"output"`
		Content  *string `json:"content"`
		Success  *bool   `json:"success"`
		Metadata *struct {
			ExitCode *int `json:"exit_code"`
		} `json:"metadata"`
	}
	if strings.HasPrefix(strings.TrimSpace(text), "{") && json.Unmarshal([]byte(text), &wrapped) == nil {
		out := text
		switch {
		case wrapped.Output != nil:
			out = *wrapped.Output
		case wrapped.Content != nil:
			out = *wrapped.Content
		}
		failed := false
		if wrapped.Metadata != nil && wrapped.Metadata.ExitCode != nil {
			failed = *wrapped.Metadata.ExitCode != 0
		}
		if wrapped.Success != nil && !*wrapped.Success {
			failed = true
		}
		return out, failed
	}
	if m := codexExitCode.FindStringSubmatch(text); m != nil {
		if code, err := strconv.Atoi(m[1]); err == nil {
			return text, code != 0
		}
	}
	return text, false
}

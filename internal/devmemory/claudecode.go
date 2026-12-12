package devmemory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// claudeEntrypointSDK is the entrypoint of `claude -p`, TARS's engine.
const claudeEntrypointSDK = "sdk-cli"

// ClaudeProjectsDir is where Claude Code keeps its session logs:
// $CLAUDE_CONFIG_DIR/projects, else ~/.claude/projects.
func ClaudeProjectsDir() string {
	if dir := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); dir != "" {
		return filepath.Join(dir, "projects")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude", "projects")
}

// ClaudeCodeFiles lists projects/*/*.jsonl under dir, sorted.
func ClaudeCodeFiles(dir string) []string {
	if dir == "" {
		return nil
	}
	files, err := filepath.Glob(filepath.Join(dir, "*", "*.jsonl"))
	if err != nil {
		return nil
	}
	sort.Strings(files)
	return files
}

type claudeLine struct {
	Type        string          `json:"type"`
	SessionID   string          `json:"sessionId"`
	CWD         string          `json:"cwd"`
	GitBranch   string          `json:"gitBranch"`
	Entrypoint  string          `json:"entrypoint"`
	IsSidechain bool            `json:"isSidechain"`
	IsMeta      bool            `json:"isMeta"`
	Timestamp   string          `json:"timestamp"`
	Message     json.RawMessage `json:"message"`
}

type claudeMessage struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

type claudeBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

// ReadClaudeCode reads one Claude Code log from offset. Only user and
// assistant message lines are read (their text, tool calls and tool
// results); every other line type, sidechain (subagent) lines and unknown
// fields are ignored. Lines from `claude -p` carry no entries and mark the
// session TARSRun. A file whose lines from offset include none that parses
// returns errNoLines (the scan counts it unreadable).
func ReadClaudeCode(path string, offset int64) (FileRead, error) {
	b := newSessionBuilder(ToolClaudeCode)
	lines, parsed := 0, 0
	end, err := readLines(path, offset, func(raw []byte, start int64) {
		lines++
		var l claudeLine
		if json.Unmarshal(raw, &l) != nil {
			return
		}
		parsed++
		if l.Type != "user" && l.Type != "assistant" {
			return
		}
		if l.SessionID == "" || l.IsSidechain {
			return
		}
		s := b.get(l.SessionID, start)
		if s.CWD == "" {
			s.CWD = l.CWD
		}
		if l.GitBranch != "" && l.GitBranch != "HEAD" {
			s.Branch = l.GitBranch
		}
		if l.Entrypoint == claudeEntrypointSDK {
			s.TARSRun = true
			return
		}
		if l.IsMeta {
			// Text Claude Code injected (caveats, command wrappers), not
			// something the developer or the model said.
			return
		}
		at := parseTime(l.Timestamp)
		var msg claudeMessage
		if json.Unmarshal(l.Message, &msg) != nil {
			return
		}
		readClaudeContent(b, s, l.Type, msg.Content, at)
	})
	if err != nil {
		return FileRead{Offset: offset}, err
	}
	if lines > 0 && parsed == 0 {
		return FileRead{Offset: offset}, errNoLines
	}
	return FileRead{Sessions: b.sessions(), Offset: end}, nil
}

func readClaudeContent(b *sessionBuilder, s *Session, lineType string, content json.RawMessage, at time.Time) {
	var text string
	if json.Unmarshal(content, &text) == nil {
		if strings.TrimSpace(text) == "" {
			return
		}
		b.add(s, Entry{Role: roleOf(lineType), Text: text, At: at})
		return
	}
	var blocks []claudeBlock
	if json.Unmarshal(content, &blocks) != nil {
		return
	}
	for _, block := range blocks {
		switch block.Type {
		case "text":
			if strings.TrimSpace(block.Text) == "" {
				continue
			}
			b.add(s, Entry{Role: roleOf(lineType), Text: block.Text, At: at})
		case "tool_use":
			b.call(s, block.ID, Entry{Role: RoleTool, Tool: block.Name, At: at})
		case "tool_result":
			b.result(s, block.ToolUseID, claudeResultText(block.Content), block.IsError, at)
		}
	}
}

// claudeResultText reads a tool result's content: a string, or blocks of
// which only the text ones are kept.
func claudeResultText(content json.RawMessage) string {
	var text string
	if json.Unmarshal(content, &text) == nil {
		return text
	}
	var blocks []claudeBlock
	if json.Unmarshal(content, &blocks) != nil {
		return ""
	}
	parts := make([]string, 0, len(blocks))
	for _, block := range blocks {
		if block.Type == "text" && block.Text != "" {
			parts = append(parts, block.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func roleOf(lineType string) Role {
	if lineType == "assistant" {
		return RoleAssistant
	}
	return RoleUser
}

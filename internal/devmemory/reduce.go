package devmemory

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/devlikebear/tars/internal/secrets"
)

const (
	// MaxSessionChars caps a reduced session; the start and the end are
	// kept.
	MaxSessionChars = 24000
	// MinUserMessages: a session with fewer user messages is too short to
	// learn from.
	MinUserMessages = 4
	// FailedOutputLines is how many lines of a failed tool output are kept
	// at each end.
	FailedOutputLines = 5
)

// Reduced is a session cut down to what a later model call may read.
type Reduced struct {
	Text         string
	UserMessages int
	// Chars is Text's length in characters (runes).
	Chars int
}

// Reduce keeps the user messages, the assistant text and the tool names;
// of a failed tool call only the first and last FailedOutputLines lines of
// its output; of a successful one nothing but its name (tool output is file
// contents and command noise). Every piece goes through secrets.RedactText,
// and the result is capped at MaxSessionChars, keeping the start and the
// end.
func Reduce(s Session) Reduced {
	var b strings.Builder
	users := 0
	for _, e := range s.Entries {
		var piece string
		switch e.Role {
		case RoleUser:
			text := strings.TrimSpace(e.Text)
			if text == "" {
				continue
			}
			users++
			piece = "[user] " + secrets.RedactText(text)
		case RoleAssistant:
			text := strings.TrimSpace(e.Text)
			if text == "" {
				continue
			}
			piece = "[assistant] " + secrets.RedactText(text)
		case RoleTool:
			name := strings.TrimSpace(e.Tool)
			if name == "" {
				name = "unknown"
			}
			name = secrets.RedactText(name)
			if !e.Failed {
				piece = "[tool " + name + "]"
				break
			}
			piece = "[tool " + name + " failed]"
			if out := trimOutput(e.Text, FailedOutputLines); out != "" {
				piece += "\n" + secrets.RedactText(out)
			}
		default:
			continue
		}
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString(piece)
	}
	text := capChars(b.String(), MaxSessionChars)
	return Reduced{Text: text, UserMessages: users, Chars: utf8.RuneCountInString(text)}
}

// trimOutput keeps the first and last n lines of out.
func trimOutput(out string, n int) string {
	lines := strings.Split(strings.TrimRight(strings.TrimSpace(out), "\n"), "\n")
	if len(lines) == 1 && lines[0] == "" {
		return ""
	}
	if len(lines) <= 2*n {
		return strings.Join(lines, "\n")
	}
	kept := append([]string{}, lines[:n]...)
	kept = append(kept, fmt.Sprintf("… (%d lines cut) …", len(lines)-2*n))
	kept = append(kept, lines[len(lines)-n:]...)
	return strings.Join(kept, "\n")
}

// capChars cuts the middle of text so it is at most limit runes, keeping
// the start and the end with a marker between them.
func capChars(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	// The marker names how much was cut, which depends on its own length:
	// settle it in two passes.
	marker := []rune(fmt.Sprintf("\n… (%d characters cut) …\n", len(runes)-limit))
	marker = []rune(fmt.Sprintf("\n… (%d characters cut) …\n", len(runes)-(limit-len(marker))))
	keep := limit - len(marker)
	if keep < 0 {
		return string(runes[:limit])
	}
	head := keep / 2
	tail := keep - head
	out := make([]rune, 0, limit)
	out = append(out, runes[:head]...)
	out = append(out, marker...)
	out = append(out, runes[len(runes)-tail:]...)
	return string(out)
}

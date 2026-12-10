package focuspipeline

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"
)

// A task made from a focus chat (docs/plans/focus-chat W4, C4/C5): the chat
// is asked once to write the task as one <focus-task-draft> block, the
// person edits it on the New task sheet, and the background goes into the
// pipeline's first turn once, as a <from-chat> block. The server parses and
// trims the draft; it never asks a model whether the draft is good.

// Draft limits: the goal is one sentence, the background a few lines.
const (
	TaskDraftGoalMax       = 500
	TaskDraftBackgroundMax = 2000
)

// TaskDraftPrompt is the draft turn's message.
const TaskDraftPrompt = "Turn what this conversation has settled into one task for a focus pipeline. " +
	"Answer with one block and nothing else:\n" +
	`<focus-task-draft>{"goal": "one sentence: what the task changes and why", "background": "what we found and decided here that the task needs, a few lines"}</focus-task-draft>` + "\n" +
	"Do not change any file and do not run commands that change anything."

var taskDraftBlock = regexp.MustCompile(`(?s)<focus-task-draft>\s*(.*?)\s*</focus-task-draft>`)

// TaskDraft is a parsed draft: Goal and Background trimmed to their limits.
type TaskDraft struct {
	Goal       string `json:"goal"`
	Background string `json:"background"`
}

// ParseTaskDraft reads the last <focus-task-draft> block of a reply. ok is
// false when there is none, it is not JSON or its goal is empty.
func ParseTaskDraft(reply string) (TaskDraft, bool) {
	blocks := taskDraftBlock.FindAllStringSubmatch(reply, -1)
	if len(blocks) == 0 {
		return TaskDraft{}, false
	}
	body := strings.TrimSpace(blocks[len(blocks)-1][1])
	body = strings.TrimPrefix(strings.TrimSuffix(body, "```"), "```json")
	var d TaskDraft
	if err := json.Unmarshal([]byte(strings.TrimSpace(body)), &d); err != nil {
		return TaskDraft{}, false
	}
	d.Goal = clipDraft(strings.TrimSpace(d.Goal), TaskDraftGoalMax)
	d.Background = clipDraft(strings.TrimSpace(d.Background), TaskDraftBackgroundMax)
	if d.Goal == "" {
		return TaskDraft{}, false
	}
	return d, true
}

// TaskDraftFallback is the draft when the reply had no block: the person's
// last message as the goal, no background.
func TaskDraftFallback(lastPersonMessage string) TaskDraft {
	return TaskDraft{Goal: clipDraft(strings.TrimSpace(lastPersonMessage), TaskDraftGoalMax)}
}

// FromChatKickoff is the first turn of a task made from a chat: the first
// turn it would have had, then the chat's background in a <from-chat> block
// (C5: it rides once, on the first turn, and never becomes a plan fact).
// No background, no block.
func FromChatKickoff(first, background string) string {
	background = clipDraft(strings.TrimSpace(background), TaskDraftBackgroundMax)
	if background == "" {
		return first
	}
	return strings.TrimSpace(first) + "\n\n<from-chat>\n" + background + "\n</from-chat>"
}

func clipDraft(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:max-1])) + "…"
}

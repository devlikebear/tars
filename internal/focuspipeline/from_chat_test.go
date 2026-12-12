package focuspipeline

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestParseTaskDraft(t *testing.T) {
	d, ok := ParseTaskDraft("Here it is.\n<focus-task-draft>{\"goal\": \" Drop the number \", \"background\": \"Fingerprint has a counter.\"}</focus-task-draft>")
	if !ok || d.Goal != "Drop the number" || d.Background != "Fingerprint has a counter." {
		t.Fatalf("draft = %+v %v", d, ok)
	}
	// The last block wins, and a fenced body still reads.
	d, ok = ParseTaskDraft("<focus-task-draft>{\"goal\":\"old\"}</focus-task-draft>\n<focus-task-draft>\n```json\n{\"goal\":\"new\"}\n```\n</focus-task-draft>")
	if !ok || d.Goal != "new" {
		t.Fatalf("last block = %+v %v", d, ok)
	}
	for _, reply := range []string{"no block", "<focus-task-draft>not json</focus-task-draft>", `<focus-task-draft>{"goal":"  ","background":"x"}</focus-task-draft>`} {
		if _, ok := ParseTaskDraft(reply); ok {
			t.Errorf("%q parsed", reply)
		}
	}
	long := `<focus-task-draft>{"goal":"` + strings.Repeat("g", 900) + `","background":"` + strings.Repeat("가", 3000) + `"}</focus-task-draft>`
	d, ok = ParseTaskDraft(long)
	if !ok || utf8.RuneCountInString(d.Goal) != TaskDraftGoalMax || utf8.RuneCountInString(d.Background) != TaskDraftBackgroundMax {
		t.Fatalf("clipped = %d %d", utf8.RuneCountInString(d.Goal), utf8.RuneCountInString(d.Background))
	}
}

func TestTaskDraftFallbackAndKickoff(t *testing.T) {
	if d := TaskDraftFallback("  fix pulse  "); d.Goal != "fix pulse" || d.Background != "" {
		t.Fatalf("fallback = %+v", d)
	}
	if got := FromChatKickoff("Goal", "  "); got != "Goal" {
		t.Fatalf("no background = %q", got)
	}
	if got := FromChatKickoff("Goal\n", "Why"); got != "Goal\n\n<from-chat>\nWhy\n</from-chat>" {
		t.Fatalf("kickoff = %q", got)
	}
}

// The console recognizes the draft turn by its lead (lib/focusChat.ts
// TASK_DRAFT_LEAD): keep the two in step.
func TestTaskDraftPromptLead(t *testing.T) {
	if !strings.HasPrefix(TaskDraftPrompt, "Turn what this conversation has settled into one task for a focus pipeline.") {
		t.Fatalf("TaskDraftPrompt lost its lead: %q", TaskDraftPrompt)
	}
}

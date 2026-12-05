package tray

import (
	"fmt"
	"strings"
	"testing"

	"github.com/devlikebear/tars/desktop/internal/activity"
)

func focusStatus(snap activity.Snapshot) Status {
	return StatusOf(Observation{Reachable: true, Focus: true, Snapshot: snap})
}

// assertFocus fails on any entry that leads only to a workbench screen or
// calls a task a chat or a session. Approval answers keep their labels.
func assertFocus(t *testing.T, items []Item) {
	t.Helper()
	for _, it := range items {
		switch it.Action.Kind {
		case NewSessionInFolder, OpenSessionWindow:
			t.Errorf("%q leads only to the workbench", it.Label)
		case ShowConsole:
			if it.Action.Path != "/console" && !strings.HasPrefix(it.Action.Path, "/console/focus") {
				t.Errorf("%q opens %s", it.Label, it.Action.Path)
			}
		}
		lower := strings.ToLower(it.Label)
		if it.Action.Kind != Decide && (strings.Contains(lower, "chat") || strings.Contains(lower, "session")) {
			t.Errorf("label %q", it.Label)
		}
		assertFocus(t, it.Children)
	}
}

func TestFocusMenu(t *testing.T) {
	tasks := []activity.Task{
		{SessionID: "s2", Title: "Fix login"},
		{SessionID: "s 3", Goal: "Add a dark mode\nwith a toggle", QASessionID: "q3"},
	}
	st := focusStatus(activity.Snapshot{
		Running: []activity.Running{{SessionID: "q3", Session: "Q&A"}, {SessionID: "x", Session: "Other"}},
		Pending: []activity.Approval{{RequestID: "r1", SessionID: "s2", Session: "goal", ToolName: "Bash", Decisions: []string{"allow_once", "allow_session", "deny"}}},
		Queued:  []activity.QueuedApproval{{ApprovalID: "apv_1", SessionID: "y", Session: "Nightly", ToolName: "exec"}},
	})
	// Recent chats a server still listed are not offered.
	items := Menu(st, []activity.Session{{ID: "a", Title: "Alpha"}}, tasks)
	assertFocus(t, items)
	if find(items, "Alpha") != nil {
		t.Fatal("recent chats in focus mode only")
	}

	// Entries about a session are resolved when clicked, so a task that
	// started after the last listing still opens. A Q&A session's turn is
	// its task's.
	if r := find(items, "  Add a dark mode"); r == nil || r.Action.Kind != ShowSession || r.Action.SessionID != "q3" {
		t.Fatalf("running task = %+v", r)
	}
	if r := find(items, "  Other"); r == nil || r.Action.Kind != ShowSession || r.Action.SessionID != "x" {
		t.Fatalf("running without a task = %+v", r)
	}
	pending := find(items, "Fix login — Bash")
	if pending == nil || len(pending.Children) != 5 || pending.Children[0].Label != "Open task" || pending.Children[0].Action.SessionID != "s2" {
		t.Fatalf("pending = %+v", pending)
	}
	if allow := pending.Children[3]; allow.Action.Kind != Decide || allow.Action.Decision != "allow_session" || allow.Action.Approval.RequestID != "r1" || allow.Action.Approval.SessionID != "s2" {
		t.Fatalf("answering must not change: %+v", allow)
	}
	queued := find(items, "Nightly — exec")
	if queued == nil || len(queued.Children) != 4 || queued.Children[0].Label != "Open the board" || queued.Children[0].Action.SessionID != "y" {
		t.Fatalf("queued = %+v", queued)
	}
	if approve := queued.Children[2]; approve.Action.Kind != Review || approve.Action.Decision != ReviewApprove || approve.Action.Queued.ApprovalID != "apv_1" {
		t.Fatalf("reviewing must not change: %+v", approve)
	}

	recent := find(items, "Recent tasks")
	if recent == nil || len(recent.Children) != 2 || recent.Children[0].Label != "Fix login" || recent.Children[0].Action.Kind != ShowConsole || recent.Children[0].Action.Path != "/console/focus/s2" || recent.Children[1].Action.Path != "/console/focus/s%203" {
		t.Fatalf("recent = %+v", recent)
	}
	if b := find(items, "Focus board"); b == nil || b.Disabled || b.Action.Path != "/console/focus" {
		t.Fatalf("board = %+v", b)
	}
}

func TestFocusMenuWithoutTasks(t *testing.T) {
	snap := activity.Snapshot{
		Running: []activity.Running{{SessionID: "s1", Session: "Build"}},
		Pending: []activity.Approval{{RequestID: "r1", SessionID: "s1", Session: "Build", ToolName: "Bash"}},
	}
	items := Menu(focusStatus(snap), nil, nil)
	assertFocus(t, items)
	if find(items, "Recent tasks") != nil || find(items, "Focus board") == nil || find(items, "Quit") == nil {
		t.Fatalf("menu without a task list = %+v", items)
	}
	if a := find(items, "Build — Bash"); a == nil || len(a.Children) != 4 || a.Children[2].Action.Kind != Decide {
		t.Fatalf("approvals work without a task list: %+v", a)
	}

	setup := Menu(StatusOf(Observation{Reachable: true, NeedsSetup: true, Focus: true}), nil, nil)
	assertFocus(t, setup)
	if b := find(setup, "Focus board"); b == nil || !b.Disabled {
		t.Fatal("the board needs a configured server")
	}
	// The shell lacks a token, but the console signs in on its own.
	locked := Menu(StatusOf(Observation{Reachable: true, Unauthorized: true, Focus: true}), nil, nil)
	assertFocus(t, locked)
	if b := find(locked, "Focus board"); b == nil || b.Disabled {
		t.Fatal("a locked tray still opens the console")
	}
}

func TestFocusMenuListsAFewTasks(t *testing.T) {
	var tasks []activity.Task
	for i := range 20 {
		tasks = append(tasks, activity.Task{SessionID: fmt.Sprint("s", i), Title: fmt.Sprint("Task ", i)})
	}
	items := Menu(focusStatus(activity.Snapshot{Running: []activity.Running{{SessionID: "s19", Session: "goal"}}}), nil, tasks)
	if recent := find(items, "Recent tasks"); recent == nil || len(recent.Children) != RecentTasks || recent.Children[0].Label != "Task 0" {
		t.Fatalf("recent = %+v", recent)
	}
	if find(items, "  Task 19") == nil {
		t.Fatal("a running task past the recent ones is still matched")
	}
}

func TestFocusTooltip(t *testing.T) {
	snap := activity.Snapshot{Running: make([]activity.Running, 2)}
	if got := focusStatus(snap).Tooltip(); got != "TARS — 2 running" {
		t.Fatalf("focus tooltip = %q", got)
	}
}

// Expert mode ignores tasks.
func TestExpertMenuIgnoresTasks(t *testing.T) {
	st := StatusOf(Observation{Reachable: true, Snapshot: activity.Snapshot{Running: []activity.Running{{SessionID: "s1", Session: "Build"}}}})
	sessions := []activity.Session{{ID: "a", Title: "Alpha"}}
	if Key(Menu(st, sessions, []activity.Task{{SessionID: "s1", Title: "P"}})) != Key(Menu(st, sessions, nil)) {
		t.Fatal("tasks changed the expert menu")
	}
}

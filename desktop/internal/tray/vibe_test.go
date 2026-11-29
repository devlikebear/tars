package tray

import (
	"fmt"
	"strings"
	"testing"

	"github.com/devlikebear/tars/desktop/internal/activity"
)

func vibeStatus(snap activity.Snapshot) Status {
	return StatusOf(Observation{Reachable: true, Vibe: true, Snapshot: snap})
}

// assertVibe fails on any entry that leads only to a workbench screen or
// calls a project a chat or a session. Approval answers keep their labels.
func assertVibe(t *testing.T, items []Item) {
	t.Helper()
	for _, it := range items {
		switch it.Action.Kind {
		case NewSessionInFolder, OpenSessionWindow:
			t.Errorf("%q leads only to the workbench", it.Label)
		case ShowConsole:
			if it.Action.Path != "/console" && !strings.HasPrefix(it.Action.Path, "/console/easy") {
				t.Errorf("%q opens %s", it.Label, it.Action.Path)
			}
		}
		lower := strings.ToLower(it.Label)
		if it.Action.Kind != Decide && (strings.Contains(lower, "chat") || strings.Contains(lower, "session")) {
			t.Errorf("label %q", it.Label)
		}
		assertVibe(t, it.Children)
	}
}

func TestVibeMenu(t *testing.T) {
	projects := []activity.Project{
		{ID: "todo app", Name: "Todo", SessionID: "s2"},
		{ID: "lamp", Name: " ", SessionID: "s3", Changes: []activity.ProjectChange{{SessionID: "s1"}, {SessionID: "s3"}}},
	}
	st := vibeStatus(activity.Snapshot{
		Running: []activity.Running{{SessionID: "s1", Session: "Change the app"}, {SessionID: "x", Session: "Other"}},
		Pending: []activity.Approval{{RequestID: "r1", SessionID: "s2", Session: "goal", ToolName: "Bash", Decisions: []string{"allow_once", "allow_session", "deny"}}},
		Queued:  []activity.QueuedApproval{{ApprovalID: "apv_1", SessionID: "y", Session: "Nightly", ToolName: "exec"}},
	})
	// Recent chats a server still listed are not offered.
	items := Menu(st, []activity.Session{{ID: "a", Title: "Alpha"}}, projects)
	assertVibe(t, items)
	if find(items, "Alpha") != nil {
		t.Fatal("recent chats in vibe mode")
	}

	// Entries about a session are resolved when clicked, so a project that
	// started after the last listing still opens.
	if r := find(items, "  lamp"); r == nil || r.Action.Kind != ShowSession || r.Action.SessionID != "s1" {
		t.Fatalf("running project = %+v", r)
	}
	if r := find(items, "  Other"); r == nil || r.Action.Kind != ShowSession || r.Action.SessionID != "x" {
		t.Fatalf("running without a project = %+v", r)
	}
	pending := find(items, "Todo — Bash")
	if pending == nil || len(pending.Children) != 5 || pending.Children[0].Label != "Open project" || pending.Children[0].Action.SessionID != "s2" {
		t.Fatalf("pending = %+v", pending)
	}
	if allow := pending.Children[3]; allow.Action.Kind != Decide || allow.Action.Decision != "allow_session" || allow.Action.Approval.RequestID != "r1" || allow.Action.Approval.SessionID != "s2" {
		t.Fatalf("answering must not change: %+v", allow)
	}
	queued := find(items, "Nightly — exec")
	if queued == nil || len(queued.Children) != 4 || queued.Children[0].Label != "Open projects" || queued.Children[0].Action.SessionID != "y" {
		t.Fatalf("queued = %+v", queued)
	}
	if approve := queued.Children[2]; approve.Action.Kind != Review || approve.Action.Decision != ReviewApprove || approve.Action.Queued.ApprovalID != "apv_1" {
		t.Fatalf("reviewing must not change: %+v", approve)
	}

	recent := find(items, "Recent projects")
	if recent == nil || len(recent.Children) != 2 || recent.Children[0].Label != "Todo" || recent.Children[0].Action.Kind != ShowConsole || recent.Children[0].Action.Path != "/console/easy/todo%20app" || recent.Children[1].Label != "lamp" {
		t.Fatalf("recent = %+v", recent)
	}
	if n := find(items, "New project"); n == nil || n.Disabled || n.Action.Path != "/console/easy" {
		t.Fatalf("new project = %+v", n)
	}
	if all := find(items, "All projects"); all == nil || all.Disabled || all.Action.Path != "/console/easy/projects" {
		t.Fatalf("all projects = %+v", all)
	}
}

func TestVibeMenuWithoutProjects(t *testing.T) {
	snap := activity.Snapshot{
		Running: []activity.Running{{SessionID: "s1", Session: "Build"}},
		Pending: []activity.Approval{{RequestID: "r1", SessionID: "s1", Session: "Build", ToolName: "Bash"}},
	}
	items := Menu(vibeStatus(snap), nil, nil)
	assertVibe(t, items)
	if find(items, "Recent projects") != nil || find(items, "New project") == nil || find(items, "All projects") == nil || find(items, "Quit") == nil {
		t.Fatalf("menu without a project list = %+v", items)
	}
	if a := find(items, "Build — Bash"); a == nil || len(a.Children) != 4 || a.Children[2].Action.Kind != Decide {
		t.Fatalf("approvals work without a project list: %+v", a)
	}

	setup := Menu(StatusOf(Observation{Reachable: true, NeedsSetup: true, Vibe: true}), nil, nil)
	assertVibe(t, setup)
	if n, all := find(setup, "New project"), find(setup, "All projects"); n == nil || !n.Disabled || all == nil || !all.Disabled {
		t.Fatal("projects need a configured server")
	}
	// The shell lacks a token, but the console signs in on its own.
	locked := Menu(StatusOf(Observation{Reachable: true, Unauthorized: true, Vibe: true}), nil, nil)
	assertVibe(t, locked)
	if n := find(locked, "New project"); n == nil || n.Disabled {
		t.Fatal("a locked tray still opens the console")
	}
}

func TestVibeMenuListsAFewProjects(t *testing.T) {
	var projects []activity.Project
	for i := range 20 {
		projects = append(projects, activity.Project{ID: fmt.Sprint("p", i), Name: fmt.Sprint("Project ", i), SessionID: fmt.Sprint("s", i)})
	}
	items := Menu(vibeStatus(activity.Snapshot{Running: []activity.Running{{SessionID: "s19", Session: "goal"}}}), nil, projects)
	if recent := find(items, "Recent projects"); recent == nil || len(recent.Children) != RecentProjects || recent.Children[0].Label != "Project 0" {
		t.Fatalf("recent = %+v", recent)
	}
	if find(items, "  Project 19") == nil {
		t.Fatal("a running project past the recent ones is still matched")
	}
}

func TestVibeTooltip(t *testing.T) {
	snap := activity.Snapshot{Running: make([]activity.Running, 2)}
	if got := vibeStatus(snap).Tooltip(); got != "TARS — 2 running" {
		t.Fatalf("vibe tooltip = %q", got)
	}
}

// Expert mode ignores projects.
func TestExpertMenuIgnoresProjects(t *testing.T) {
	st := StatusOf(Observation{Reachable: true, Snapshot: activity.Snapshot{Running: []activity.Running{{SessionID: "s1", Session: "Build"}}}})
	sessions := []activity.Session{{ID: "a", Title: "Alpha"}}
	if Key(Menu(st, sessions, []activity.Project{{ID: "p", Name: "P", SessionID: "s1"}})) != Key(Menu(st, sessions, nil)) {
		t.Fatal("projects changed the expert menu")
	}
}

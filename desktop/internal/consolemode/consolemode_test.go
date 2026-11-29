package consolemode

import (
	"encoding/json"
	"testing"

	"github.com/devlikebear/tars/desktop/internal/activity"
	"github.com/devlikebear/tars/desktop/internal/deeplink"
	"github.com/devlikebear/tars/desktop/internal/server"
)

// Only an explicit false is vibe mode: a server too old to send the field
// had only the workbench.
func TestOf(t *testing.T) {
	for raw, want := range map[string]Mode{
		`{"component":"tars"}`:                             Expert,
		`{"component":"tars","console_expert_mode":null}`:  Expert,
		`{"component":"tars","console_expert_mode":true}`:  Expert,
		`{"component":"tars","console_expert_mode":false}`: Vibe,
	} {
		var h server.Health
		if err := json.Unmarshal([]byte(raw), &h); err != nil {
			t.Fatal(err)
		}
		if got := Of(h); got != want {
			t.Errorf("Of(%s) = %v, want %v", raw, got, want)
		}
	}
}

func TestSessionPath(t *testing.T) {
	projects := []activity.Project{
		{ID: "starting"}, // no session yet
		{ID: "lamp", SessionID: "s1"},
		{ID: "todo app", SessionID: "s4", Changes: []activity.ProjectChange{{SessionID: "s3"}, {SessionID: "s4"}}},
	}
	cases := []struct {
		name     string
		mode     Mode
		projects []activity.Project
		session  string
		want     string
	}{
		{"expert opens the chat", Expert, projects, "s1", "/console/chat/s1"},
		{"expert escapes the id", Expert, nil, "s 2", "/console/chat/s%202"},
		{"vibe opens the session's project", Vibe, projects, "s1", "/console/easy/lamp"},
		{"vibe finds an earlier run only in changes", Vibe, projects, "s3", "/console/easy/todo%20app"},
		{"vibe without a matching project", Vibe, projects, "cron", "/console/easy/projects"},
		{"vibe with an unreadable list", Vibe, nil, "s1", "/console/easy/projects"},
		{"an empty id is no project's", Vibe, projects, "", "/console/easy/projects"},
	}
	for _, c := range cases {
		if got := SessionPath(c.mode, c.projects, c.session); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestRoute(t *testing.T) {
	open := deeplink.Link{Kind: deeplink.Open, Path: "/console"}
	session := deeplink.Link{Kind: deeplink.Open, Path: "/console/chat/s1", SessionID: "s1"}
	window := deeplink.Link{Kind: deeplink.OpenWindow, Path: "/console/chat/s1", SessionID: "s1"}
	folder := deeplink.Link{Kind: deeplink.NewChat, Dir: "/work"}
	cases := []struct {
		name                  string
		link                  deeplink.Link
		unknown, expert, vibe Step
	}{
		{"console", open, ShowPath, ShowPath, ShowPath},
		{"session", session, Wait, ShowSession, ShowSession},
		{"session window", window, Wait, OpenWindow, ShowSession},
		{"folder", folder, Wait, ProposeChat, RefuseFolder},
	}
	for _, c := range cases {
		for mode, want := range map[Mode]Step{Unknown: c.unknown, Expert: c.expert, Vibe: c.vibe} {
			if got := Route(mode, c.link); got != want {
				t.Errorf("%s in mode %v = %v, want %v", c.name, mode, got, want)
			}
		}
	}
}

func TestWindowsOnChange(t *testing.T) {
	cases := []struct {
		name      string
		from, to  Mode
		wantSteps WindowStep
	}{
		{"first answer, expert", Unknown, Expert, RestoreWindows},
		{"first answer, vibe", Unknown, Vibe, KeepWindows},
		{"still expert", Expert, Expert, KeepWindows},
		{"still vibe", Vibe, Vibe, KeepWindows},
		{"expert turned off", Expert, Vibe, PutAwayWindows},
		{"expert turned on", Vibe, Expert, RestoreWindows},
	}
	for _, c := range cases {
		if got := WindowsOnChange(c.from, c.to); got != c.wantSteps {
			t.Errorf("%s = %v, want %v", c.name, got, c.wantSteps)
		}
	}
}

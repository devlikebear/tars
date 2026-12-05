package consolemode

import (
	"encoding/json"
	"testing"

	"github.com/devlikebear/tars/desktop/internal/activity"
	"github.com/devlikebear/tars/desktop/internal/deeplink"
	"github.com/devlikebear/tars/desktop/internal/server"
)

// Only an explicit false is focus mode only: a server too old to send the field
// had only the workbench.
func TestOf(t *testing.T) {
	for raw, want := range map[string]Mode{
		`{"component":"tars"}`:                             Expert,
		`{"component":"tars","console_expert_mode":null}`:  Expert,
		`{"component":"tars","console_expert_mode":true}`:  Expert,
		`{"component":"tars","console_expert_mode":false}`: Focus,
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
	tasks := []activity.Task{
		{SessionID: "s1", QASessionID: "q1"},
		{SessionID: "task 4"},
	}
	cases := []struct {
		name    string
		mode    Mode
		tasks   []activity.Task
		session string
		want    string
	}{
		{"expert opens the chat", Expert, tasks, "s1", "/console/chat/s1"},
		{"expert escapes the id", Expert, nil, "s 2", "/console/chat/s%202"},
		{"focus opens the session's task", Focus, tasks, "s1", "/console/focus/s1"},
		{"focus opens a Q&A session's task", Focus, tasks, "q1", "/console/focus/s1"},
		{"focus escapes the task id", Focus, tasks, "task 4", "/console/focus/task%204"},
		{"focus without a matching task", Focus, tasks, "cron", "/console/focus"},
		{"focus with an unreadable list", Focus, nil, "s1", "/console/focus"},
		{"an empty id is no task's", Focus, tasks, "", "/console/focus"},
	}
	for _, c := range cases {
		if got := SessionPath(c.mode, c.tasks, c.session); got != c.want {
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
		name                   string
		link                   deeplink.Link
		unknown, expert, focus Step
	}{
		{"console", open, ShowPath, ShowPath, ShowPath},
		{"session", session, Wait, ShowSession, ShowSession},
		{"session window", window, Wait, OpenWindow, ShowSession},
		{"folder", folder, Wait, ProposeChat, RefuseFolder},
	}
	for _, c := range cases {
		for mode, want := range map[Mode]Step{Unknown: c.unknown, Expert: c.expert, Focus: c.focus} {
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
		{"first answer, focus only", Unknown, Focus, KeepWindows},
		{"still expert", Expert, Expert, KeepWindows},
		{"still focus only", Focus, Focus, KeepWindows},
		{"every screen turned off", Expert, Focus, PutAwayWindows},
		{"every screen turned on", Focus, Expert, RestoreWindows},
	}
	for _, c := range cases {
		if got := WindowsOnChange(c.from, c.to); got != c.wantSteps {
			t.Errorf("%s = %v, want %v", c.name, got, c.wantSteps)
		}
	}
}

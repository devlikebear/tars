// Package consolemode decides where the shell's entries and links go, which
// depends on the screens the console has: with the server's
// console.expert_mode ("Show all screens") on, the workbench and its chats;
// with it off, focus mode only (focus-first phase 2), where a session opens
// as its focus task, or the focus board. Until 2026-12 the same setting off
// meant vibe mode only.
package consolemode

import (
	"net/url"

	"github.com/devlikebear/tars/desktop/internal/activity"
	"github.com/devlikebear/tars/desktop/internal/deeplink"
	"github.com/devlikebear/tars/desktop/internal/server"
)

// Mode is which screens the console has.
type Mode int

const (
	// Unknown: the server has not answered yet.
	Unknown Mode = iota
	// Expert: the workbench, with its chats.
	Expert
	// Focus: focus mode only.
	Focus
)

// Of reads the mode from a health check. Only an explicit false is focus
// mode only: a server too old to send the field had only the workbench.
// (The console reads a missing field the other way, but it is always the
// same version as its server; the shell may be newer.) An older server
// that meant vibe mode only by false sends a focus address on to vibe mode
// from its own console.
func Of(h server.Health) Mode {
	if h.ExpertMode != nil && !*h.ExpertMode {
		return Focus
	}
	return Expert
}

// BoardPath is the focus board, where every task is and a new one starts.
const BoardPath = "/console/focus"

// ChatPath is chat id's workbench screen.
func ChatPath(id string) string {
	return "/console/chat/" + url.PathEscape(id)
}

// TaskPath is focus task id's pipeline screen.
func TaskPath(id string) string {
	return BoardPath + "/" + url.PathEscape(id)
}

// SessionPath is the screen that shows session id: its chat, or in focus
// mode only the task it belongs to, or the board when none matches.
func SessionPath(mode Mode, tasks []activity.Task, id string) string {
	if mode != Focus {
		return ChatPath(id)
	}
	if t, ok := activity.TaskOf(tasks, id); ok {
		return TaskPath(t.SessionID)
	}
	return BoardPath
}

// Step is what the shell does with a link or a dropped folder.
type Step int

const (
	// Wait: show the window and decide once the server answers.
	Wait Step = iota
	// ShowPath shows the console on the link's path.
	ShowPath
	// ShowSession shows the link's session (SessionPath) in the console
	// window.
	ShowSession
	// OpenWindow shows the link's chat in a window of its own.
	OpenWindow
	// ProposeChat asks before starting a chat in the link's folder.
	ProposeChat
	// RefuseFolder says that a task starts on the focus board, not from a
	// dropped folder.
	RefuseFolder
)

// Route picks the step for link. In focus mode only a link never creates a
// session or opens another window.
func Route(mode Mode, link deeplink.Link) Step {
	switch {
	case link.Kind == deeplink.Open && link.SessionID == "":
		return ShowPath
	case mode == Unknown:
		return Wait
	case link.Kind == deeplink.NewChat && mode == Focus:
		return RefuseFolder
	case link.Kind == deeplink.NewChat:
		return ProposeChat
	case link.Kind == deeplink.OpenWindow && mode == Expert:
		return OpenWindow
	}
	return ShowSession
}

// WindowStep is what happens to the chat windows when a health check
// reports a mode.
type WindowStep int

const (
	// KeepWindows leaves them as they are.
	KeepWindows WindowStep = iota
	// RestoreWindows opens the saved ones.
	RestoreWindows
	// PutAwayWindows closes the open ones but keeps them saved, for when
	// every screen is shown again.
	PutAwayWindows
)

// WindowsOnChange picks the step when the mode goes from one to the next.
func WindowsOnChange(from, to Mode) WindowStep {
	switch {
	case from == to:
		return KeepWindows
	case to == Expert:
		return RestoreWindows
	case from == Expert:
		return PutAwayWindows
	}
	return KeepWindows
}

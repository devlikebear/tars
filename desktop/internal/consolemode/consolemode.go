// Package consolemode decides where the shell's entries and links go, which
// depends on the screens the console has: with the server's
// console.expert_mode on, the workbench and its chats; with it off, only
// vibe mode, where every other address opens the home screen.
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
	// Vibe: vibe mode only.
	Vibe
)

// Of reads the mode from a health check. Only an explicit false is vibe
// mode: a server too old to send the field had only the workbench. (The
// console reads a missing field the other way, but it is always the same
// version as its server; the shell may be newer.)
func Of(h server.Health) Mode {
	if h.ExpertMode != nil && !*h.ExpertMode {
		return Vibe
	}
	return Expert
}

// The vibe mode screens the shell opens.
const (
	// NewProjectPath is home, where a new project starts.
	NewProjectPath = "/console/easy"
	// ProjectsPath lists every project.
	ProjectsPath = "/console/easy/projects"
)

// ChatPath is chat id's workbench screen.
func ChatPath(id string) string {
	return "/console/chat/" + url.PathEscape(id)
}

// ProjectPath is project id's screen.
func ProjectPath(id string) string {
	return NewProjectPath + "/" + url.PathEscape(id)
}

// SessionPath is the screen that shows session id: its chat, or in vibe
// mode its project, or every project when none matches.
func SessionPath(mode Mode, projects []activity.Project, id string) string {
	if mode != Vibe {
		return ChatPath(id)
	}
	if p, ok := activity.ProjectOf(projects, id); ok {
		return ProjectPath(p.ID)
	}
	return ProjectsPath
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
	// RefuseFolder says that a project cannot start in a chosen folder.
	RefuseFolder
)

// Route picks the step for link. In vibe mode a link never creates a
// session or opens another window.
func Route(mode Mode, link deeplink.Link) Step {
	switch {
	case link.Kind == deeplink.Open && link.SessionID == "":
		return ShowPath
	case mode == Unknown:
		return Wait
	case link.Kind == deeplink.NewChat && mode == Vibe:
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
	// expert mode is on again.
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

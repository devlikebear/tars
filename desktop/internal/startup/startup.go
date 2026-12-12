// Package startup is what the bundled first page shows while the shell
// brings the TARS server up: the state the shell pushes into that page, and
// the two messages the page sends back.
//
// The page is static HTML served from the shell's own assets (the server is
// not up yet, so nothing of the console is). The shell runs State.JS in the
// window whenever the state changes, and the page asks for it once when it
// loads, so neither side depends on which was ready first.
package startup

import (
	"encoding/json"
	"strings"
)

// Phase is where bringing the server up stands.
type Phase string

const (
	// Waiting: the shell is not starting anything (autostart is off, or it
	// has not looked yet). The page offers a Start button.
	Waiting Phase = "waiting"
	// Starting: the start command ran or is running; the shell waits for
	// the server to answer.
	Starting Phase = "starting"
	// Failed: the server did not come up. Reason says why.
	Failed Phase = "failed"
)

// Reasons a start fails. Each is a fixed code the page has words for; the
// tool's own output goes in Detail, shown only on request.
const (
	// ReasonNotFound: no tars executable on this computer.
	ReasonNotFound = "not_found"
	// ReasonStartFailed: the start command could not run or exited with an
	// error.
	ReasonStartFailed = "start_failed"
	// ReasonTimeout: the command ran, but nothing answered in time.
	ReasonTimeout = "timeout"
)

// maxDetail bounds the output shown under "Details".
const maxDetail = 2000

// State is what the page shows.
type State struct {
	Phase  Phase  `json:"phase"`
	Reason string `json:"reason,omitempty"`
	// Detail is the failing command's own words, for the person who asks.
	Detail string `json:"detail,omitempty"`
}

// FailedState is a failed start; detail is cut to the last maxDetail bytes.
func FailedState(reason, detail string) State {
	detail = strings.TrimSpace(detail)
	if len(detail) > maxDetail {
		detail = strings.ToValidUTF8(detail[len(detail)-maxDetail:], "")
	}
	return State{Phase: Failed, Reason: reason, Detail: detail}
}

// JS is the script that hands the state to the page. It does nothing on a
// page that is not the start page (the console, once the server answers).
func (s State) JS() string {
	body, err := json.Marshal(s)
	if err != nil {
		body = []byte(`{"phase":"waiting"}`)
	}
	return "window.tarsStartup && window.tarsStartup(" + string(body) + ");"
}

// Action is what the page asks the shell for.
type Action int

const (
	// AskState: the page loaded and wants the current state.
	AskState Action = iota + 1
	// Retry: the person pressed Start or Try again.
	Retry
)

// Prefix starts the page's raw messages. Wails routes messages that do not
// start with "wails:" to the application's RawMessageHandler.
const Prefix = "tars:startup:"

// Parse reads a raw message from the page.
func Parse(message string) (Action, bool) {
	switch message {
	case Prefix + "state":
		return AskState, true
	case Prefix + "retry":
		return Retry, true
	}
	return 0, false
}

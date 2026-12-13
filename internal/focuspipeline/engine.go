package focuspipeline

import (
	"strings"
	"time"
)

// A task's engine (focus v3 phase 1). Next to the tiers, the server
// registers engines — a provider connection and a model — each addressed
// by an opaque engine ref. A task that names one (or a new task the role
// default gives one) runs on that engine; a task without one is on Auto,
// the tiers, as before. Switches between engines — a person's handoff, the
// automatic switch after repeated failures, a usage limit — are recorded
// in one form (EngineSwitch) in EngineLog.

// Engine switch kinds.
const (
	EngineSwitchStuck  = "stuck"
	EngineSwitchManual = "manual"
	EngineSwitchLimit  = "limit"
)

// Where a task's engine came from.
const (
	EngineSourceTask    = "task"
	EngineSourceDefault = "default"
)

// EngineChoice is the engine a task runs on.
type EngineChoice struct {
	// Ref is the engine the task's turns run on now.
	Ref string `json:"ref"`
	// SessionRef is the engine the task's own session was started on; a
	// turn in that session (not in a handoff's conversation) runs on it,
	// so no other company ever resumes or reads that conversation.
	SessionRef string `json:"session_ref"`
	// Gen is the generation: 0 at create, one more for each handoff. A
	// generation's turns run in a conversation of their own.
	Gen int `json:"gen,omitempty"`
	// Source is where the choice came from: task (asked for at create) or
	// default (the role default when it was made).
	Source string    `json:"source"`
	At     time.Time `json:"at"`
}

// NewEngineChoice is the choice of ref for a new task.
func NewEngineChoice(ref, source string, now time.Time) *EngineChoice {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil
	}
	return &EngineChoice{Ref: ref, SessionRef: ref, Source: source, At: now.UTC()}
}

// TurnEngine is the engine ref p's next pipeline turn runs on and whether
// it runs in a conversation of its own (a later generation's): "" when the
// task is on Auto. The automatic switch's engine wins while it works on its
// stage (EngineActive) — the caller reads that first.
func (p Pipeline) TurnEngine() (ref string, ownConversation bool) {
	if p.Engine == nil {
		return "", false
	}
	return p.Engine.Ref, p.Engine.Gen > 0
}

// SessionEngine is the engine a turn in p's own session runs on, "" on
// Auto.
func (p Pipeline) SessionEngine() string {
	if p.Engine == nil {
		return ""
	}
	return p.Engine.SessionRef
}

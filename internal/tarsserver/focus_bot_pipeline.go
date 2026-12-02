package tarsserver

import (
	"net/http"
	"strings"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/session"
)

// A pipeline with bots keeps no shared memory, from its bots' private
// sessions (focus_private_memory.go) or from its own visible session, whose
// tasks, goal and cards hold text the bots wrote. Ordinary pipelines and
// chats are unchanged.

// botPipelineLabel stands for a bot pipeline's goal wherever another session
// or a person's next message could take it in: bots can edit the goal.
const botPipelineLabel = "a focus task with its own team"

// focusGoalText is the goal another session may show for p.
func focusGoalText(p focuspipeline.Pipeline) string {
	if p.HasBots() {
		return botPipelineLabel
	}
	return p.Goal
}

// focusLabel names p in a message to another session: its goal, or for a
// bot pipeline its session's title.
func focusLabel(p focuspipeline.Pipeline, title string) string {
	if !p.HasBots() {
		return p.Goal
	}
	if t := strings.TrimSpace(title); t != "" {
		return t
	}
	return botPipelineLabel
}

// releaseGoal is the goal the release list shows. The console puts it in a
// new pipeline's first turn, so a bot pipeline's is left empty.
func releaseGoal(p focuspipeline.Pipeline) string {
	if p.HasBots() {
		return ""
	}
	return p.Goal
}

// errBotPipelineSession refuses a change that would copy or compact a bot
// pipeline's own session, or rewrite its tasks. It never clears: 403.
var errBotPipelineSession = &sessionTurnError{"bot_pipeline_session",
	"This session belongs to a focus task with its own team, so it cannot be forked, compacted or given new tasks here.", http.StatusForbidden}

// focusBotPipeline reports whether sessionID is a bot pipeline's own
// session. A pipeline file that cannot be read gives its refusal: TARS
// cannot tell. With no file, a private session it owns still says so.
func focusBotPipeline(sessions *session.Store, sessionID string) (bool, error) {
	p, ok, err := readTurnPipeline(sessions, sessionID)
	if err != nil {
		return true, err
	}
	if ok {
		return p.HasBots(), nil
	}
	all, err := sessions.ListAll()
	if err != nil {
		return true, errFocusPipelineUnknown
	}
	for _, s := range all {
		if s.IsPrivate() && s.OwnerSessionID == strings.TrimSpace(sessionID) {
			return true, nil
		}
	}
	return false, nil
}

// noSharedMemory reports a session whose text must not reach shared memory:
// a private one, a bot pipeline's own, or one TARS cannot tell about.
func noSharedMemory(sessions *session.Store, sessionID string) bool {
	if sessions == nil || strings.TrimSpace(sessionID) == "" {
		return false
	}
	if sess, err := sessions.Get(sessionID); err == nil && sess.IsPrivate() {
		return true
	}
	bots, err := focusBotPipeline(sessions, sessionID)
	return bots || err != nil
}

// refuseBotPipelineChange refuses fork, compaction and task changes in a bot
// pipeline's own session, or one whose pipeline cannot be read.
func refuseBotPipelineChange(sessions *session.Store, sessionID string) error {
	bots, err := focusBotPipeline(sessions, sessionID)
	if err != nil {
		return err
	}
	if bots {
		return errBotPipelineSession
	}
	return nil
}

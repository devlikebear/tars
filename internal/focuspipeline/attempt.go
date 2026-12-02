package focuspipeline

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
)

// Attempts (docs/decisions/vibe-coder-identity.md, "Amendment": bots).
//
// A bot pipeline's turn is one attempt from the moment it is about to call
// the model: the attempt is saved first (StartAttempt), and its result is
// recorded only while that same attempt is the pipeline's current one and
// its stage and round have not moved (ApplyBotTurn). A late reply, or one
// whose attempt a restart or a newer turn replaced, records nothing. One
// turn runs at a time, and a result is recorded at most once; neither
// undoes what a turn already changed in files or on the network.
//
// A pipeline without bots never has an attempt or a turn log, so its file
// and every answer about it stay as they were.

// Attempt is a bot's turn that has started and whose result is not
// recorded yet.
type Attempt struct {
	ID string `json:"id"`
	// TurnID is the turn's own id: its user message and its checkpoint.
	TurnID    string    `json:"turn_id,omitempty"`
	Worker    string    `json:"worker"`
	Stage     StageID   `json:"stage"`
	Iteration int       `json:"iteration"`
	StartedAt time.Time `json:"started_at"`
}

// TurnLogEntry says which bot ran a turn, in which stage and round: the
// pipeline's own session holds none of its bots' turns, so this is how a
// checkpoint or change is matched to its bot and stage.
type TurnLogEntry struct {
	TurnID    string    `json:"turn_id"`
	Bot       string    `json:"bot"`
	Stage     StageID   `json:"stage"`
	Iteration int       `json:"iteration"`
	At        time.Time `json:"at"`
}

// MaxTurnLog is how many of the newest turns the log keeps.
const MaxTurnLog = 200

// AttemptRetryNote starts a retried turn whose earlier attempt started and
// never recorded a result: it may have changed files before it stopped.
const AttemptRetryNote = "An earlier attempt at this turn started and was cut off before its result was recorded. It may already have changed files: check the folder and the existing work first, then continue."

var (
	// ErrStaleAttempt refuses a result whose attempt is not the
	// pipeline's current one, or whose stage or round moved on.
	ErrStaleAttempt = errors.New("focus: the turn's attempt is no longer the pipeline's")
	// ErrNotABotTurn refuses an attempt for a pipeline without bots, or for
	// a bot it does not have.
	ErrNotABotTurn = errors.New("focus: not a turn of this pipeline's bots")
)

// StartAttempt saves a bot's turn as started, just before its model call,
// and adds it to the turn log. The stage and round must be the current
// ones: a turn prepared for a stage that moved on does not start.
func StartAttempt(p Pipeline, a Attempt, now time.Time) (Pipeline, error) {
	// namesBot is false for every bot in a pipeline without bots.
	if a.ID == "" || !p.namesBot(a.Worker) {
		return p, ErrNotABotTurn
	}
	if stage, _ := p.Stage(p.Current); stage.ID != a.Stage || stage.Iteration != a.Iteration {
		return p, ErrStaleAttempt
	}
	next := p.clone()
	a.StartedAt = now.UTC()
	next.Attempt = &a
	if !next.BotWorked(a.Worker) {
		next.UsedBots = append(next.UsedBots, a.Worker)
	}
	// A fresh conversation, once used, is the bot's conversation.
	var fresh []string
	for _, b := range next.FreshConversations {
		if b != a.Worker {
			fresh = append(fresh, b)
		}
	}
	next.FreshConversations = fresh
	if strings.TrimSpace(a.TurnID) != "" {
		next.TurnLog = append(next.TurnLog, TurnLogEntry{TurnID: a.TurnID, Bot: a.Worker, Stage: a.Stage, Iteration: a.Iteration, At: now.UTC()})
		if extra := len(next.TurnLog) - MaxTurnLog; extra > 0 {
			next.TurnLog = append([]TurnLogEntry(nil), next.TurnLog[extra:]...)
		}
	}
	next.UpdatedAt = now.UTC()
	return next, nil
}

// ApplyBotTurn records a bot's completed turn: only while attemptID is the
// pipeline's current attempt, for the same stage and round. The cards the
// turn adds say which bot wrote them, and the attempt ends.
func ApplyBotTurn(p Pipeline, attemptID string, ev Event, now time.Time) (Pipeline, Action, error) {
	a := p.Attempt
	if a == nil || attemptID == "" || a.ID != attemptID {
		return p, noAction, ErrStaleAttempt
	}
	if stage, _ := p.Stage(p.Current); stage.ID != a.Stage || stage.Iteration != a.Iteration {
		return p, noAction, ErrStaleAttempt
	}
	before := len(p.Cards)
	next, act, err := Apply(p, ev, now)
	if err != nil {
		return p, act, err
	}
	for i := before; i < len(next.Cards); i++ {
		next.Cards[i].Bot = a.Worker
	}
	next.Attempt = nil
	return next, act, nil
}

// namesBot reports whether bot is one of p's bots.
func (p Pipeline) namesBot(bot string) bool {
	for _, id := range p.BotIDs() {
		if id == bot && bot != "" {
			return true
		}
	}
	return false
}

// withAttemptNote is the prompt of a retry: noted when the attempt that
// was cut off had started.
func withAttemptNote(prompt string, fact BlockedFact) string {
	if fact.Attempt == "" || prompt == "" {
		return prompt
	}
	return AttemptRetryNote + "\n\n" + prompt
}

// A bot's conversation that was used and then went missing is never made
// again by itself: the bot would start over without its own history. The
// turn stops at a blocked gate (FailBotSessionMissing), and only a person's
// retry with a fresh conversation (Event.Fresh) lets the server make a new,
// empty one, which then gets the handoff.

// BotWorked reports whether bot has started a turn in p.
func (p Pipeline) BotWorked(bot string) bool {
	return bot != "" && slices.Contains(p.UsedBots, bot)
}

// FreshAllowed reports whether a person allowed bot a new conversation.
func (p Pipeline) FreshAllowed(bot string) bool {
	return bot != "" && slices.Contains(p.FreshConversations, bot)
}

// FailBotSessionMissing is FailTurn for a bot's turn whose conversation was
// used and is gone: the blocked gate names the bot, a retry may ask for a
// fresh conversation, and goal mode ends on it (GoalEndBotSessionMissing).
func FailBotSessionMissing(p Pipeline, bot, errText string, now time.Time) (Pipeline, bool) {
	next, ok := failTurn(p, errText, false, now)
	if !ok {
		return p, false
	}
	i := next.openGateCard()
	var fact BlockedFact
	if err := json.Unmarshal(next.Cards[i].Payload, &fact); err != nil {
		return p, false
	}
	fact.BotSessionMissing = bot
	raw, err := json.Marshal(fact)
	if err != nil {
		return p, false
	}
	next.Cards[i].Payload = raw
	return next, true
}

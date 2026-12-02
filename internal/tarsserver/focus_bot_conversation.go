package tarsserver

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/devlikebear/tars/internal/focuspipeline"
	"github.com/devlikebear/tars/internal/session"
)

// A pipeline with bots runs each stage's turn in its bot's own private
// conversation: one focus_private session per bot per pipeline, owned by the
// pipeline's session and made the first time the bot works.
//
// The turn itself is still the pipeline's: its claim, feed, folder and
// worktree, permissions and deny rules, guidance and post-turn step,
// checkpoints and costs all use the pipeline's session. Only what belongs
// to the conversation moves to it: the transcript and history, the
// provider's resumed session, the prompt cache key, compaction and the
// memory policy (no shared memory, focus_private_memory.go).

// botConversation is the private conversation a turn runs in, with the
// access that lets it save there. Only server code makes one.
type botConversation struct {
	id     string
	access session.PrivateAccess
}

type botConversationKey struct{}

// withBotConversation runs the turn the context carries in conv. No request
// can set it.
func withBotConversation(ctx context.Context, conv botConversation) context.Context {
	return context.WithValue(ctx, botConversationKey{}, conv)
}

// errBotConversation refuses a turn whose bot conversation cannot be used:
// it never falls back to another bot or to the pipeline's own session.
var errBotConversation = errors.New("this bot's conversation cannot be used, so the turn did not run")

// turnConversation is the bot conversation ctx gives the turn in
// sessionID, nil for an ordinary turn. The conversation must be a private
// session of sessionID's that ctx's access names.
func turnConversation(ctx context.Context, store *session.Store, sessionID string) (*botConversation, error) {
	conv, ok := ctx.Value(botConversationKey{}).(botConversation)
	if !ok {
		return nil, nil
	}
	sess, err := store.Get(conv.id)
	if err != nil || !conv.access.Allows(sess) || sess.OwnerSessionID != strings.TrimSpace(sessionID) {
		return nil, errBotConversation
	}
	return &conv, nil
}

// botConversationsMu makes finding or making a bot's conversation one step.
var botConversationsMu sync.Mutex

// focusBotConversation is bot's conversation in the pipeline of ownerID,
// made the first time it is asked for.
func focusBotConversation(store *session.Store, ownerID, bot string) (botConversation, error) {
	ownerID, bot = strings.TrimSpace(ownerID), strings.TrimSpace(bot)
	if bot == "" {
		return botConversation{}, errBotConversation
	}
	botConversationsMu.Lock()
	defer botConversationsMu.Unlock()
	all, err := store.ListAll()
	if err != nil {
		return botConversation{}, err
	}
	var owner session.Session
	for _, s := range all {
		if s.IsPrivate() && s.OwnerSessionID == ownerID && s.PrivatePurpose == session.PrivateBot && s.BotID == bot {
			return botConversation{id: s.ID, access: session.NewPrivateAccess(s.ID, ownerID, session.PrivateBot, bot)}, nil
		}
		if s.ID == ownerID {
			owner = s
		}
	}
	title := bot
	if t := strings.TrimSpace(owner.Title); t != "" {
		title = bot + " · " + t
	}
	created, err := store.CreatePrivate(session.PrivateOwner{OwnerSessionID: ownerID, Purpose: session.PrivateBot, BotID: bot, Title: title})
	if err != nil {
		return botConversation{}, err
	}
	return botConversation{id: created.ID, access: session.NewPrivateAccess(created.ID, ownerID, session.PrivateBot, bot)}, nil
}

// focusTurnContext is ctx for the pipeline's next server turn: in its saved
// worker's conversation when it has bots. A bot pipeline whose worker or
// conversation cannot be used gets an error, never its own session.
func focusTurnContext(ctx context.Context, store *session.Store, p focuspipeline.Pipeline) (context.Context, error) {
	if !p.HasBots() {
		return ctx, nil
	}
	conv, err := focusBotConversation(store, p.SessionID, p.Worker)
	if err != nil {
		return ctx, errBotConversation
	}
	return withBotConversation(ctx, conv), nil
}

// upstreamStore saves a turn's resumed provider session: the session store
// for an ordinary turn, a privateUpstream for a bot's.
type upstreamStore interface {
	SetUpstreamSession(id, kind, upstreamID string, instructions map[string]string) error
	SwapUpstreamSession(id, priorID, kind, upstreamID string, instructions map[string]string) (bool, error)
}

// privateUpstream saves on the one private conversation its access names.
type privateUpstream struct {
	store  *session.Store
	access session.PrivateAccess
}

func (p privateUpstream) SetUpstreamSession(id, kind, upstreamID string, instructions map[string]string) error {
	return p.store.SetPrivateUpstreamSession(p.access, id, kind, upstreamID, instructions)
}

func (p privateUpstream) SwapUpstreamSession(id, priorID, kind, upstreamID string, instructions map[string]string) (bool, error) {
	return p.store.SwapPrivateUpstreamSession(p.access, id, priorID, kind, upstreamID, instructions)
}

// conversationID is where the turn's transcript and provider session live:
// its bot conversation, or the session itself.
func (s chatRunState) conversationID() string {
	if s.conversation != nil {
		return s.conversation.id
	}
	return s.sessionID
}

// upstream is where the turn saves its resumed provider session.
func (s chatRunState) upstream() upstreamStore {
	if s.conversation != nil {
		return privateUpstream{store: s.store, access: s.conversation.access}
	}
	return s.store
}

// touchConversation updates the bot conversation's time too, at the end of
// a turn whatever its result.
func (s chatRunState) touchConversation(at time.Time) error {
	if s.conversation == nil || s.store == nil {
		return nil
	}
	return s.store.TouchPrivate(s.conversation.access, s.conversation.id, at)
}

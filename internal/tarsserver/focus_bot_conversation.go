package tarsserver

import (
	"context"
	"errors"
	"net/http"
	"slices"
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
	// bot and role are the bot and its own instructions, read for its turn
	// (focusBotIdentity); never set by a caller.
	bot, role string
	// engine marks the second engine's conversation
	// (focus_engine_switch.go).
	engine bool
	// gen is the task's engine generation whose conversation this is
	// (focus_engines.go), 0 for any other.
	gen int
}

type botConversationKey struct{}

// withBotConversation runs the turn the context carries in conv. No request
// can set it.
func withBotConversation(ctx context.Context, conv botConversation) context.Context {
	return context.WithValue(ctx, botConversationKey{}, conv)
}

// errBotConversation refuses a turn whose bot conversation cannot be used:
// it never falls back to another bot or to the pipeline's own session.
var errBotConversation error = &sessionTurnError{"bot_conversation_unavailable",
	"this bot's conversation cannot be used, so the turn did not run", http.StatusServiceUnavailable}

// errBotPipelineTurn refuses a model turn in a bot pipeline's own session,
// in every state: its bots work in their own conversations, a person's
// messages go to them, and nothing else runs there. It never clears: 403.
var errBotPipelineTurn = &sessionTurnError{"bot_pipeline_turn",
	"This session belongs to a focus task with its own team: messages go to its bots, and nothing else runs here.", http.StatusForbidden}

// errBotFirstTurnImages refuses images on a bot pipeline's first message:
// its bots cannot receive them yet.
var errBotFirstTurnImages = &sessionTurnError{"bots_first_turn_images",
	"A focus task with its own team cannot take images in its first message yet.", http.StatusBadRequest}

// routeTypedMessage sends a person's message for a bot pipeline's own
// session to a bot's conversation: the bot the latest owed turn went to
// (Pipeline.Worker), which while the pipeline runs is the working bot and
// after it stops or finishes the last bot that worked. A pipeline that has
// not owed a turn yet goes to its current stage's bot. It never moves a
// stopped or finished pipeline: the post-turn step does nothing there.
//
// A task handed to another engine (focus_engines.go) has one writer: the
// engine its driver turns run on. A person's message goes there too — the
// second engine's conversation while it works on its stage, else the
// current generation's — with that engine on req, never to the engine the
// task left (routeEngineMessage). Any other session is left as it is; one
// whose pipeline cannot be read is refused by the turn check that follows.
func routeTypedMessage(r *http.Request, store *session.Store, sessionID string, req chatRequestPayload) (*http.Request, chatRequestPayload, error) {
	if _, ok := r.Context().Value(botConversationKey{}).(botConversation); ok || store == nil || strings.TrimSpace(sessionID) == "" {
		return r, req, nil
	}
	p, ok, err := readTurnPipeline(store, sessionID)
	if err != nil {
		return r, req, nil
	}
	if !ok {
		if bots, _ := focusBotPipeline(store, sessionID); bots {
			return r, req, errBotConversation // its team is there, its pipeline is not
		}
		return r, req, nil
	}
	if !p.HasBots() {
		return routeEngineMessage(r, store, p, req)
	}
	if p.TurnSeq == 0 && len(req.Attachments) > 0 {
		return r, req, errBotFirstTurnImages
	}
	worker := p.Worker
	if worker == "" && p.Active() {
		worker = focuspipeline.WorkerFor(p)
	}
	conv, err := pipelineBotConversation(store, p, worker)
	if err != nil {
		return r, req, err
	}
	return r.WithContext(withBotConversation(r.Context(), conv)), req, nil
}

// routeEngineMessage moves a person's message for p's own session to the
// engine p's driver turns run on when that is no longer the session's own:
// the second engine while it works on its stage, or a later generation
// (the same choice as focusDriver.runTurn). The engine goes on req as the
// server's own (engineRef, or the switch's tier), so the person's turn
// cannot pick another one. A conversation that cannot be used refuses the
// turn: it never falls back to the engine the task left.
func routeEngineMessage(r *http.Request, store *session.Store, p focuspipeline.Pipeline, req chatRequestPayload) (*http.Request, chatRequestPayload, error) {
	ctx := r.Context()
	var err error
	switch {
	case p.EngineActive():
		if ctx, err = focusEngineTurnContext(ctx, store, p); err != nil {
			return r, req, err
		}
		sw := p.EngineSwitched
		req.engineRef, req.TierRecommendation = sw.ToRef, nil
		if sw.ToRef == "" {
			req.TierRecommendation = focusExecTierRequest(sw.ToTier)
		}
	default:
		ref, own := p.TurnEngine()
		if !own {
			return r, req, nil
		}
		if ctx, err = focusGenTurnContext(ctx, store, p); err != nil {
			return r, req, err
		}
		req.engineRef, req.TierRecommendation = ref, nil
	}
	return r.WithContext(ctx), req, nil
}

// refuseBotPipelineSession is errBotPipelineTurn for a bot pipeline's own
// session, nil otherwise; an unreadable pipeline gives its refusal.
func refuseBotPipelineSession(sessions *session.Store, sessionID string) error {
	bots, err := focusBotPipeline(sessions, sessionID)
	if err != nil {
		return err
	}
	if bots {
		return errBotPipelineTurn
	}
	return nil
}

// turnConversation is the private conversation ctx gives the turn in
// sessionID, nil for an ordinary turn. The conversation must be a private
// session that ctx's access names, owned by sessionID (a bot's turn), or
// by the pipeline ctx's turn works for when sessionID is that pipeline's
// saved Q&A or second opinion session (focusSideConversation).
func turnConversation(ctx context.Context, store *session.Store, sessionID string) (*botConversation, error) {
	conv, ok := ctx.Value(botConversationKey{}).(botConversation)
	if !ok {
		return nil, nil
	}
	sess, err := store.Get(conv.id)
	if err != nil || !conv.access.Allows(sess) {
		return nil, errBotConversation
	}
	sessionID = strings.TrimSpace(sessionID)
	if sess.OwnerSessionID == sessionID && sess.PrivatePurpose == session.PrivateBot {
		return &conv, nil
	}
	if sess.PrivatePurpose == session.PrivateEngine {
		// The second engine's conversation, only while it works on the
		// pipeline that owns it.
		if !engineConversation(store, sess, sessionID) {
			return nil, errBotConversation
		}
		return &conv, nil
	}
	owner, _ := ctx.Value(focusTurnOwnerKey{}).(string)
	if sess.OwnerSessionID != owner || sess.PrivatePurpose == session.PrivateBot {
		return nil, errBotConversation
	}
	p, ok, err := readTurnPipeline(store, owner)
	if err != nil || !ok || focusSideSessionID(p, sess.PrivatePurpose) != sessionID {
		return nil, errBotConversation
	}
	return &conv, nil
}

// focusSideSessionID is the saved session of p's Q&A or second opinion.
func focusSideSessionID(p focuspipeline.Pipeline, purpose session.PrivatePurpose) string {
	switch purpose {
	case session.PrivateQA:
		return strings.TrimSpace(p.QASessionID)
	case session.PrivateSecondOpinion:
		if p.SecondOpinion != nil {
			return strings.TrimSpace(p.SecondOpinion.SessionID)
		}
	}
	return ""
}

// botConversationsMu makes finding or making a private conversation one
// step.
var botConversationsMu sync.Mutex

// focusBotConversation is bot's conversation in the pipeline of ownerID,
// made the first time it is asked for.
func focusBotConversation(store *session.Store, ownerID, bot string) (botConversation, error) {
	if strings.TrimSpace(bot) == "" {
		return botConversation{}, errBotConversation
	}
	return focusPrivateConversation(store, ownerID, session.PrivateBot, bot, true)
}

// focusPrivateConversation finds the private session of purpose (and bot)
// that ownerID owns, making it when create is set. Without create, none is
// errFocusPrivateNone.
func focusPrivateConversation(store *session.Store, ownerID string, purpose session.PrivatePurpose, bot string, create bool) (botConversation, error) {
	ownerID, bot = strings.TrimSpace(ownerID), strings.TrimSpace(bot)
	botConversationsMu.Lock()
	defer botConversationsMu.Unlock()
	all, err := store.ListAll()
	if err != nil {
		return botConversation{}, err
	}
	var owner session.Session
	for _, s := range all {
		if s.IsPrivate() && s.OwnerSessionID == ownerID && s.PrivatePurpose == purpose && s.BotID == bot {
			return botConversation{id: s.ID, access: session.NewPrivateAccess(s.ID, ownerID, purpose, bot)}, nil
		}
		if s.ID == ownerID {
			owner = s
		}
	}
	if !create {
		return botConversation{}, errFocusPrivateNone
	}
	created, err := store.CreatePrivate(session.PrivateOwner{OwnerSessionID: ownerID, Purpose: purpose, BotID: bot, Title: privateTitle(purpose, bot, owner.Title)})
	if err != nil {
		return botConversation{}, err
	}
	return botConversation{id: created.ID, access: session.NewPrivateAccess(created.ID, ownerID, purpose, bot)}, nil
}

var errFocusPrivateNone = errors.New("no such private session")

func privateTitle(purpose session.PrivatePurpose, bot, ownerTitle string) string {
	name := bot
	switch purpose {
	case session.PrivateQA:
		name = "Q&A"
	case session.PrivateSecondOpinion:
		name = "Second opinion"
	case session.PrivateEngine:
		name = "Second engine"
		if bot != "" {
			name = "Engine"
		}
	}
	if t := strings.TrimSpace(ownerTitle); t != "" {
		return name + " · " + t
	}
	return name
}

// focusSideTurnContext is ctx for a Q&A or second opinion turn about the
// pipeline of pipelineID: for a bot pipeline, its transcript, provider
// session and memory policy are a private session's of that purpose, so a
// bot's text never lands in an ordinary session. Another pipeline is left
// as it is; one that cannot be read gives its refusal.
func focusSideTurnContext(ctx context.Context, store *session.Store, pipelineID string, purpose session.PrivatePurpose) (context.Context, error) {
	if strings.TrimSpace(pipelineID) == "" {
		return ctx, nil
	}
	bots, err := focusBotPipeline(store, pipelineID)
	if err != nil {
		return ctx, err
	}
	if !bots {
		return ctx, nil
	}
	conv, err := focusPrivateConversation(store, pipelineID, purpose, "", true)
	if err != nil {
		return ctx, errBotConversation
	}
	return withBotConversation(ctx, conv), nil
}

// focusTurnContext is ctx for the pipeline's next server turn: in its saved
// worker's conversation when it has bots. A bot pipeline whose worker or
// conversation cannot be used gets an error, never its own session.
func focusTurnContext(ctx context.Context, store *session.Store, p focuspipeline.Pipeline) (context.Context, error) {
	if !p.HasBots() {
		return ctx, nil
	}
	conv, err := pipelineBotConversation(store, p, p.Worker)
	if err != nil {
		return ctx, err
	}
	return withBotConversation(ctx, conv), nil
}

// pipelineBotConversation is the conversation of bot, which must be one of
// p's own bots: a worker it does not have is never given one.
func pipelineBotConversation(store *session.Store, p focuspipeline.Pipeline, bot string) (botConversation, error) {
	bot = strings.TrimSpace(bot)
	if !slices.Contains(p.BotIDs(), bot) {
		return botConversation{}, errBotConversation
	}
	conv, err := focusPrivateConversation(store, p.SessionID, session.PrivateBot, bot, false)
	if err == nil {
		return conv, nil
	}
	if !errors.Is(err, errFocusPrivateNone) {
		return botConversation{}, errBotConversation
	}
	// Used before and gone: never made again by itself.
	if p.BotWorked(bot) && !p.FreshAllowed(bot) {
		return botConversation{}, errBotSessionMissing
	}
	if conv, err = focusBotConversation(store, p.SessionID, bot); err != nil {
		return botConversation{}, errBotConversation
	}
	return conv, nil
}

// errBotSessionMissing refuses a bot's turn whose conversation it already
// used is gone: the bot would start over without its history. A person may
// ask for a fresh conversation on the blocked gate's retry.
var errBotSessionMissing = &sessionTurnError{"bot_session_missing",
	"This bot's conversation is gone, so the turn did not run. Retry with a fresh conversation to start the bot over.", http.StatusServiceUnavailable}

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

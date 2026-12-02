package tarsserver

import (
	"net/http"
	"strings"

	"github.com/devlikebear/tars/internal/session"
)

// A bot's turn runs as that bot: its copied instructions are the turn's
// "Agent role" instruction section, and its tier, when it sets one, is the
// tier of that turn only. Both come from the pipeline's own copy of the bot
// (focuspipeline.Pipeline.BotRecord), never from the bot's file today. A
// built-in bot sets neither, so it runs as the pipeline's usual team on its
// usual tier. Ceilings and lists stay refused at create until PR 5.

// errBotUnavailable refuses a bot's turn whose engine cannot be used now:
// its tier is gone, it is an engine bots cannot use, or its program is
// missing. The turn never moves to another engine or bot; the driver stops
// at a blocked gate, and goal mode ends there.
var errBotUnavailable = &sessionTurnError{"bot_unavailable",
	"This bot's engine cannot be used now, so the turn did not run.", http.StatusServiceUnavailable}

// focusBotTierSource marks the tier a bot's own record chose.
const focusBotTierSource = "focus_bot"

// botIdentity is what a bot's turn takes from the pipeline's copy of it.
type botIdentity struct {
	instructions string
	tier         string
}

// focusBotIdentity reads bot's copied record in the pipeline of sessionID.
// A bot the pipeline does not have runs no turn.
func focusBotIdentity(store *session.Store, sessionID, bot string) (botIdentity, error) {
	p, ok, err := readTurnPipeline(store, sessionID)
	if err != nil {
		return botIdentity{}, err
	}
	if !ok {
		return botIdentity{}, errBotConversation
	}
	record, found := p.BotRecord(bot)
	if !found {
		return botIdentity{}, errBotConversation
	}
	return botIdentity{instructions: strings.TrimSpace(record.Instructions), tier: strings.TrimSpace(record.Tier)}, nil
}

// botTierRequest asks for the bot's tier on its turn, never pinned.
func botTierRequest(tier string) *chatTierRecommendationPayload {
	return &chatTierRecommendationPayload{
		TaskType: "focus_bot", RecommendedTier: tier, ChosenTier: tier, Accepted: true,
		Source: focusBotTierSource, Reason: "The bot's own tier.",
	}
}

// checkBotTurnEngine refuses a bot's turn on an engine it cannot use now.
// The tier was checked when the pipeline was made; the configuration or the
// installed programs may have changed since.
func checkBotTurnEngine(deps chatHandlerDeps, tier string) error {
	_, resolution, err := deps.resolveChatClientForTier(tier)
	if err != nil {
		return errBotUnavailable
	}
	if checkBotEngine(resolution.Provider) != "" {
		return errBotUnavailable
	}
	// A CLI engine's program must still be there.
	if findProviderCLI(resolution.Provider) != nil {
		return errBotUnavailable
	}
	return nil
}

// botRoleSection is the instruction section of a bot's own instructions.
func botRoleSection(instructions string) instructionSection {
	return instructionSection{name: instructionAgentRole, text: "\n\n## Agent role\n" + instructions + "\n"}
}

package devmemory

import (
	"strings"

	"github.com/devlikebear/tars/internal/llmdefaults"
	"github.com/devlikebear/tars/pkg/llm"
)

// ReasonNoMatchingModel: neither the dev_memory tier nor the chat tier is
// a model of the vendor the session already went to (decision M3), so
// nothing from that source is sent.
const ReasonNoMatchingModel Reason = "no_matching_model"

// Candidate sources, in the order PickModel tries them.
const (
	CandidateRole = "dev_memory"
	CandidateChat = "chat"
)

// Candidate is a tier a session could be sent to: which tier, and the
// provider kind and base URL it resolves to.
type Candidate struct {
	// Source is CandidateRole or CandidateChat.
	Source  string
	Tier    string
	Kind    string
	BaseURL string
}

// SameVendor reports whether a session read from tool may go to a provider
// of this kind and base URL: Claude Code sessions to Anthropic
// (anthropic, claude-code-cli), Codex sessions to OpenAI (openai-codex, or
// openai at its own address — a custom base URL is someone else's server),
// Gemini CLI sessions to Google (gemini, gemini-native).
// A kind that cannot make a decision-only call (llm.SupportsDecisionOnly)
// never matches.
func SameVendor(tool Tool, kind, baseURL string) bool {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind == "" || !llm.SupportsDecisionOnly(kind) {
		return false
	}
	switch tool {
	case ToolClaudeCode:
		return kind == "anthropic" || kind == "claude-code-cli"
	case ToolCodex:
		switch kind {
		case "openai-codex":
			return true
		case "openai":
			return defaultOpenAIURL(baseURL)
		}
	case ToolGemini:
		// antigravity-cli is Google's too, but it cannot make a
		// decision-only call and was refused above.
		return kind == "gemini" || kind == "gemini-native" || kind == "antigravity-cli"
	}
	return false
}

func defaultOpenAIURL(raw string) bool {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	return raw == "" || strings.EqualFold(raw, strings.TrimRight(llmdefaults.OpenAIBaseURL, "/"))
}

// PickModel is the same-vendor rule (decision M3): the first candidate, in
// the order given (the dev_memory role's tier, then the chat tier), that
// SameVendor allows for tool. No match is ReasonNoMatchingModel.
func PickModel(tool Tool, candidates []Candidate) (Candidate, Reason) {
	for _, c := range candidates {
		if SameVendor(tool, c.Kind, c.BaseURL) {
			return c, ""
		}
	}
	return Candidate{}, ReasonNoMatchingModel
}

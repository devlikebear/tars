package devmemory

import "testing"

func TestPickModel(t *testing.T) {
	role := func(kind, base string) Candidate {
		return Candidate{Source: CandidateRole, Tier: "light", Kind: kind, BaseURL: base}
	}
	chat := func(kind, base string) Candidate {
		return Candidate{Source: CandidateChat, Tier: "standard", Kind: kind, BaseURL: base}
	}
	tests := []struct {
		name       string
		tool       Tool
		candidates []Candidate
		want       string // Source of the chosen candidate, "" for none
	}{
		{"claude code with an openai tier is skipped", ToolClaudeCode, []Candidate{role("openai", "")}, ""},
		{"claude code with anthropic is sent", ToolClaudeCode, []Candidate{role("anthropic", "")}, CandidateRole},
		{"claude code with claude-code-cli is sent", ToolClaudeCode, []Candidate{role("claude-code-cli", "")}, CandidateRole},
		{"claude code with antigravity-cli is skipped", ToolClaudeCode, []Candidate{role("antigravity-cli", "")}, ""},
		{"codex with claude-code-cli is skipped", ToolCodex, []Candidate{role("claude-code-cli", "")}, ""},
		{"codex with codex-cli is skipped (no decision-only)", ToolCodex, []Candidate{role("codex-cli", "")}, ""},
		{"codex with openai-codex is sent", ToolCodex, []Candidate{role("openai-codex", "")}, CandidateRole},
		{"codex with openai at its own address is sent", ToolCodex, []Candidate{role("openai", "https://api.openai.com/v1/")}, CandidateRole},
		{"codex with openai and no base URL is sent", ToolCodex, []Candidate{role("OpenAI", "")}, CandidateRole},
		{"codex with openai at a custom base URL is skipped", ToolCodex, []Candidate{role("openai", "http://127.0.0.1:8080/v1")}, ""},
		{"falls back from the role tier to the chat tier", ToolCodex, []Candidate{role("anthropic", ""), chat("openai-codex", "")}, CandidateChat},
		{"the role tier wins when both match", ToolClaudeCode, []Candidate{role("anthropic", ""), chat("claude-code-cli", "")}, CandidateRole},
		{"neither matches", ToolClaudeCode, []Candidate{role("gemini", ""), chat("openai", "")}, ""},
		{"no candidates", ToolClaudeCode, nil, ""},
		{"gemini with gemini is sent", ToolGemini, []Candidate{role("gemini", "")}, CandidateRole},
		{"gemini with gemini-native is sent", ToolGemini, []Candidate{role("gemini-native", "")}, CandidateRole},
		{"gemini with antigravity-cli is skipped (no decision-only)", ToolGemini, []Candidate{role("antigravity-cli", "")}, ""},
		{"gemini with anthropic is skipped", ToolGemini, []Candidate{role("anthropic", ""), chat("openai", "")}, ""},
		{"claude code with gemini is skipped", ToolClaudeCode, []Candidate{role("gemini-native", "")}, ""},
		{"an unknown tool matches nothing", Tool("other"), []Candidate{role("anthropic", "")}, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, reason := PickModel(tc.tool, tc.candidates)
			if got.Source != tc.want {
				t.Fatalf("picked %+v, want source %q", got, tc.want)
			}
			if tc.want == "" && reason != ReasonNoMatchingModel {
				t.Fatalf("reason = %q", reason)
			}
			if tc.want != "" && reason != "" {
				t.Fatalf("reason = %q on a match", reason)
			}
		})
	}
}

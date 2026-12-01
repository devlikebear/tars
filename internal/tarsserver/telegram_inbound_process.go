package tarsserver

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/devlikebear/tars/internal/agent"
	"github.com/devlikebear/tars/internal/apptool"
	"github.com/devlikebear/tars/internal/extensions"
	"github.com/devlikebear/tars/internal/session"
	"github.com/devlikebear/tars/internal/tool"
	"github.com/devlikebear/tars/internal/usage"
)

func (h *telegramInboundHandler) processMessage(
	ctx context.Context,
	userID int64,
	username string,
	chatID string,
	threadID string,
	text string,
) (string, string, error) {
	_ = userID
	_ = username
	if h.store == nil {
		return "", "", fmt.Errorf("session store is not configured")
	}
	if err := h.turnRefused(userID); err != nil {
		return "", "", err
	}
	chatClient, providerKind, err := h.resolveChatClient()
	if err != nil {
		return "", "", err
	}
	sessionID, err := h.resolveSession(userID, username)
	if err != nil {
		return "", "", err
	}
	sess, err := h.store.Get(sessionID)
	if err != nil {
		return "", sessionID, err
	}
	transcriptPath := h.store.TranscriptPath(sessionID)
	if _, err := maybeAutoCompactSession(h.workspaceDir, transcriptPath, sessionID, h.store, h.llmRouter, h.logger, h.tooling.Compaction, h.tooling.MemorySemanticConfig); err != nil {
		h.logger.Debug().Err(err).Str("session_id", sessionID).Msg("telegram auto compact skipped")
	}
	history, err := loadSessionHistory(transcriptPath, chatHistoryMaxTokens)
	if err != nil {
		return "", sessionID, err
	}
	registry := buildChatToolRegistry(
		h.store,
		defaultWorkspaceID,
		sessionID,
		h.workspaceDir,
		tool.SingleDirPolicy(h.workspaceDir),
		history,
		chatHandlerDeps{
			workspaceDir: h.workspaceDir,
			store:        h.store,
			client:       chatClient,
			router:       h.llmRouter,
			logger:       h.logger,
			tooling:      h.tooling,
			extraTools:   h.extraTools,
		},
	)
	extSnapshot := extensions.Snapshot{}
	if h.tooling.Extensions != nil {
		extSnapshot = h.tooling.Extensions.Snapshot()
	}
	resolvedSkill := resolveSkillSelection(text, h.tooling.Extensions, h.workspaceDir, sessionID)
	invokedSkill := resolvedSkill.Definition
	details, err := prepareChatContextDetailsWithExtensions(h.workspaceDir, sessionID, text, extSnapshot, invokedSkill, h.tooling.MemorySemanticConfig)
	if err != nil {
		return "", sessionID, err
	}
	llmMessages := buildLLMMessagesWithTail(details.SystemPrompt, details.SystemPromptTail, history, text, nil)
	resolvedTools := resolveInjectedToolPolicy(registry, "user", h.tooling.ToolsAllowHighRiskUser)
	injectedSchemas := resolvedTools.Schemas

	// This turn runs on the transcript alone, outside any upstream session.
	if err := leaveUpstreamSession(h.store, sessionID); err != nil {
		return "", sessionID, err
	}
	now := time.Now().UTC()
	if err := session.AppendMessage(transcriptPath, session.Message{
		Role:      "user",
		Content:   text,
		Timestamp: now,
	}); err != nil {
		return "", sessionID, err
	}
	runCtx := usage.WithCallMeta(ctx, usage.CallMeta{
		Source:    "chat",
		SessionID: sessionID,
	})
	runCtx = apptool.WithCurrentSessionInfo(runCtx, sessionID, sess.Kind)
	runCtx = apptool.WithCurrentTelegramTarget(runCtx, chatID, threadID, "telegram")

	loop := agent.NewLoop(chatClient, registry)
	runOptions := agent.RunOptions{
		MaxIterations: resolveAgentMaxIterations(h.maxIterations),
		Tools:         injectedSchemas,
		BlockedTools:  resolvedTools.Blocked,
		// Only the publish guard: a Telegram run takes no .tars deny rules.
		ClaudeCodePermissionDeny: easyPublishDeny(nil, h.store, h.logger, h.workspaceDir, sessionID),
	}
	h.tooling.Unattended.options(sessionID, h.workspaceDir, "telegram", "telegram").apply(&runOptions)
	// A claude-code-cli run sees the skills and MCP servers TARS has, and
	// its TARS tools over the bridge, as a console turn does.
	bridge := openToolBridge(runCtx, toolBridgeRun{
		bridge:   h.tooling.ToolBridge,
		provider: providerKind,
		registry: registry,
		schemas:  injectedSchemas,
		servers:  toClaudeCodeMCPServers(extSnapshot.MCPServers),
		owner:    sessionID,
		tracker:  h.tooling.UsageTracker,
		logger:   h.logger,
	})
	defer bridge.close()
	bridge.apply(&runOptions)
	runOptions.ClaudeCodeSkills = toClaudeCodeSkills(extSnapshot.Skills)
	resp, err := loop.Run(runCtx, llmMessages, runOptions)
	if err != nil {
		return "", sessionID, err
	}
	answer := strings.TrimSpace(resp.Message.Content)
	if answer == "" {
		answer = "(empty response)"
	}
	if invokedSkill != nil {
		notice := "SYSTEM > using skill " + strings.TrimSpace(invokedSkill.Name)
		if strings.TrimSpace(resolvedSkill.Reason) != "" {
			notice += " reason=" + strings.TrimSpace(resolvedSkill.Reason)
		}
		answer = notice + "\n\n" + answer
	}
	// Again for the reply: a console turn may have ended in the meantime and
	// stored a session that does not have it.
	if err := leaveUpstreamSession(h.store, sessionID); err != nil {
		return "", sessionID, err
	}
	assistantAt := time.Now().UTC()
	if err := session.AppendMessage(transcriptPath, session.Message{
		Role:      "assistant",
		Content:   answer,
		Timestamp: assistantAt,
	}); err != nil {
		return "", sessionID, err
	}
	if err := h.store.Touch(sessionID, assistantAt); err != nil {
		h.logger.Debug().Err(err).Str("session_id", sessionID).Msg("telegram touch session failed")
	}
	if err := applyPostChatMemoryHooks(chatMemoryHookInput{
		WorkspaceDir:     h.workspaceDir,
		SessionID:        sessionID,
		UserMessage:      text,
		AssistantMessage: answer,
		AssistantTime:    assistantAt,
		LLMClient:        chatClient,
		Semantic:         h.tooling.MemorySemanticConfig,
	}); err != nil {
		h.logger.Debug().Err(err).Str("session_id", sessionID).Msg("telegram write chat memory failed")
	}
	return answer, sessionID, nil
}

func extractTelegramInboundMedia(msg *telegramMessage) (telegramInboundMedia, bool) {
	if msg == nil {
		return telegramInboundMedia{}, false
	}
	if len(msg.Photo) > 0 {
		photo := msg.Photo[len(msg.Photo)-1]
		return telegramInboundMedia{
			Type:         "photo",
			FileID:       strings.TrimSpace(photo.FileID),
			OriginalName: "photo.jpg",
			MimeType:     "image/jpeg",
			FileSize:     photo.FileSize,
		}, strings.TrimSpace(photo.FileID) != ""
	}
	if msg.Document != nil {
		return telegramInboundMedia{
			Type:         "document",
			FileID:       strings.TrimSpace(msg.Document.FileID),
			OriginalName: strings.TrimSpace(msg.Document.FileName),
			MimeType:     strings.TrimSpace(msg.Document.MimeType),
			FileSize:     msg.Document.FileSize,
		}, strings.TrimSpace(msg.Document.FileID) != ""
	}
	if msg.Voice != nil {
		return telegramInboundMedia{
			Type:         "voice",
			FileID:       strings.TrimSpace(msg.Voice.FileID),
			OriginalName: "voice.ogg",
			MimeType:     strings.TrimSpace(msg.Voice.MimeType),
			FileSize:     msg.Voice.FileSize,
		}, strings.TrimSpace(msg.Voice.FileID) != ""
	}
	return telegramInboundMedia{}, false
}

func formatTelegramMediaPrompt(saved telegramSavedMedia, text string) string {
	var b strings.Builder
	b.WriteString("[Attached file]\n")
	b.WriteString("type: " + strings.TrimSpace(saved.Type) + "\n")
	b.WriteString("saved_path: " + strings.TrimSpace(saved.SavedPath) + "\n")
	b.WriteString("mime: " + strings.TrimSpace(saved.MimeType) + "\n")
	b.WriteString("size: " + strconv.FormatInt(saved.Size, 10) + "\n")
	b.WriteString("original_name: " + strings.TrimSpace(saved.OriginalName))
	if strings.TrimSpace(text) != "" {
		b.WriteString("\n\n")
		b.WriteString(strings.TrimSpace(text))
	}
	return b.String()
}

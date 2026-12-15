<script lang="ts">
  import { onMount, onDestroy, tick } from 'svelte'
  import { t } from '../i18n'
  import type { ChatThreadTranslations } from '../i18n/sections/chatThread'
  import { streamChat, attachChatStream, cancelChat, getSessionHistory, renameSession, streamEvents, listChatFileMentions, listAgentRuntimeSubagents, listSkills, listChatTools, getSessionEffectiveConfig, forkSessionFromMessage } from '../lib/api'
  import type { AgentRuntimeSubagent, ChatContextInfo, ChatEvent, ChatTier, ChatTierRecommendationRequest, CommandDef, Session, SessionGoal, SessionMessage, SkillDef } from '../lib/types'
  import { chatSession } from '../lib/stores/chatSession'
  import { companionAsk } from '../lib/stores/companionAsk'
  import { classifyCompanionAskError, companionAskTierRecommendation, type CompanionAskErrorKind } from '../lib/companionAsk'
  import { toolBaseDirs } from '../lib/cliToolLabels'
  import { changes } from '../lib/stores/changesStore'
  import { turnCardAnchors } from '../lib/changes'
  import { droppedSendDelivery, dropVerificationPlaceholder, recoverDroppedTurn, refusedSendReturn, sendFailure, stopTurn, type ReattachOutcome } from '../lib/chatTurnRecovery'
  import type { DraftNote } from '../lib/stores/changes.svelte'
  import { extractArtifact, extractArtifactsFromHistory, mergeArtifact, type Artifact } from '../lib/artifacts'
  import { buildTierRecommendation, pinnedTierPayload, tierRecommendationPayload, type TierRecommendation } from '../lib/tierRecommendation'
  import {
    applyMentionCandidate,
    buildSubagentMentionCandidates,
    filterSelectedMentionsForMessage,
    findActiveMentionTrigger,
    type ActiveMentionTrigger,
    type ChatMentionCandidate,
    type SelectedChatMention,
  } from '../lib/chatMentions'
  import {
    applySlashCandidate,
    buildSlashCandidates,
    builtinSlashCommandId,
    findActiveSlashTrigger,
    parseLeadingSlashCommand,
    type ActiveSlashTrigger,
    type SlashCommandCandidate,
  } from '../lib/slash'
  import type { ChatMessage } from '../lib/chatMessages'
  import { isProviderToolPhase, providerToolCard, settleInterruptedProviderTools, settleProviderToolCard } from '../lib/providerToolCards'
  import { fileChangeFromEvent, mergeToolFileChange } from '../lib/toolFileChanges'
  import { clipboardImageFile, filesToAttachments } from '../lib/chatAttachments'
  import { approvalFromEvent, resolveApproval, withdrawPendingApprovals, type ChatApproval } from '../lib/chatApproval'
  import ChatApprovalCard from './ChatApprovalCard.svelte'
  import ChatUnattendedApprovals from './ChatUnattendedApprovals.svelte'
  import ChatMessageItem from './ChatMessageItem.svelte'
  import { transcriptChatMessages } from '../lib/transcriptMessages'
  import TurnChangesCard from './TurnChangesCard.svelte'
  import SlashPopover from './SlashPopover.svelte'
  import { messageQueue, type QueuedMessage } from '../lib/stores/messageQueue.svelte'

  interface Props {
    sessionId?: string
    initialPrompt?: string
    autoSend?: boolean
    // Session state (artifacts, draft, context info, tasks, goal, streaming)
    // goes to the shared chatSession store. These props stay because each
    // asks the parent to act on something it owns: dock panels and routing.
    onToolComplete?: (toolName: string) => void
    onArtifactOpen?: (path: string) => void
    onSlashCommand?: (command: string, args: string) => void | Promise<void>
    onSessionForked?: (session: Session) => void
  }

  let { sessionId, initialPrompt, autoSend, onToolComplete, onArtifactOpen, onSlashCommand, onSessionForked }: Props = $props()

  let artifacts: Artifact[] = $state([])

  let chatInput = $state('')
  let chatBusy = $state(false)
  $effect(() => {
    chatSession.setStreaming(chatBusy)
    // Unmounting mid-stream (leaving the route, switching sessions) must not
    // leave the store reporting a response in flight.
    return () => chatSession.setStreaming(false)
  })
  let chatError = $state('')
  let chatSessionId = $state('')
  let chatStatusLine = $state('')
  let chatStatusPhase = $state('')
  let chatStatusMessage = $state('')
  let chatStatusTool = $state('')
  let chatStatusSkill = $state('')
  let chatStatusPhaseStartAt = $state(0)
  let chatStatusElapsedMs = $state(0)
  let chatStatusTicker: ReturnType<typeof setInterval> | null = $state(null)
  const CHAT_STATUS_PROGRESS_STEPS = ['connecting', 'loop_start', 'before_llm', 'tool', 'after_llm', 'done'] as const
  // The streaming status follows the console language like the rest of the UI.
  function chatStatusText(): ChatThreadTranslations['streaming'] {
    return $t.chatThread.streaming
  }
  let chatMessages: ChatMessage[] = $state([])
  // The last message of each turn, mapped to the turn whose change card it carries.
  let turnCards = $derived(turnCardAnchors(chatMessages))
  let autoTitled = $state(false)
  let autoSendDone = false
  let abortController: AbortController | null = $state(null)

  // Follow-up queue (#971). A new chat's messages wait under a placeholder
  // key until the server names the session.
  const newChatQueueKey = 'new'
  let queueKey = $derived(chatSessionId || newChatQueueKey)
  let queued = $derived(messageQueue.items(queueKey))
  let queuePaused = $derived(messageQueue.paused(queueKey))
  // Why the last turn stopped, so its end knows whether to send the next
  // queued message: only a turn that ended on its own does.
  let userStopped = false
  let sendNowRequested = false
  $effect(() => {
    if (chatSessionId) messageQueue.rekey(newChatQueueKey, chatSessionId)
  })
  let contextInfo: ChatContextInfo = $state({})
  let pendingTierRecommendation: TierRecommendation | null = $state(null)
  let pendingTierMessage = $state('')

  function publishContextInfo(next: typeof contextInfo) {
    contextInfo = next
    chatSession.setContextInfo(next)
  }

  function stopChatStatusTicker() {
    if (chatStatusTicker) {
      clearInterval(chatStatusTicker)
      chatStatusTicker = null
    }
    chatStatusElapsedMs = 0
    chatStatusPhaseStartAt = 0
  }

  function startChatStatusTicker() {
    stopChatStatusTicker()
    chatStatusPhaseStartAt = Date.now()
    chatStatusElapsedMs = 0
    chatStatusTicker = setInterval(() => {
      if (!chatBusy) {
        stopChatStatusTicker()
        return
      }
      chatStatusElapsedMs = Date.now() - chatStatusPhaseStartAt
    }, 300)
  }

  function getStatusStepPhase(phase: string): (typeof CHAT_STATUS_PROGRESS_STEPS)[number] | '' {
    if (!phase) return ''
    if (phase === 'before_tool_call' || phase === 'after_tool_call' || isProviderToolPhase(phase)) return 'tool'
    if (phase === 'connecting' || phase === 'loop_start' || phase === 'before_llm' || phase === 'after_llm' || phase === 'done') {
      return phase
    }
    return ''
  }

  function getCurrentStatusStepIndex(): number {
    const step = getStatusStepPhase(chatStatusPhase)
    if (!step) return -1
    return CHAT_STATUS_PROGRESS_STEPS.indexOf(step)
  }

  function getStatusStepLabel(step: (typeof CHAT_STATUS_PROGRESS_STEPS)[number], toolName: string, text: ChatThreadTranslations['streaming']): string {
    switch (step) {
      case 'connecting':
        return text.steps.connecting
      case 'loop_start':
        return text.steps.loopStart
      case 'before_llm':
        return text.steps.beforeLlm
      case 'tool':
        return toolName ? toolName : text.steps.tool
      case 'after_llm':
        return text.steps.afterLlm
      case 'done':
        return text.steps.done
    }
  }

  function formatStatusElapsed(ms: number): string {
    const totalSec = Math.max(0, Math.floor(ms / 1000))
    const m = Math.floor(totalSec / 60)
    const s = totalSec % 60
    if (m > 0) {
      return `${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`
    }
    return `${String(s).padStart(2, '0')}s`
  }

  function applyChatStatus(opts: {
    phase?: string
    message?: string
    toolName?: string
    skillName?: string
  }) {
    const phase = opts.phase?.trim() ?? ''
    const previousPhase = chatStatusPhase
    chatStatusPhase = phase
    chatStatusMessage = opts.message?.trim() ?? ''
    chatStatusTool = opts.toolName?.trim() ?? ''
    chatStatusSkill = opts.skillName?.trim() ?? ''
    chatStatusLine = [phase, chatStatusMessage, chatStatusTool, chatStatusSkill].filter(Boolean).join(' · ')

    if (!phase) {
      stopChatStatusTicker()
      return
    }
    if (phase !== previousPhase) {
      if (chatBusy) {
        startChatStatusTicker()
      } else if (['connecting', 'loop_start', 'before_llm', 'before_tool_call', 'after_tool_call', 'provider_tool', 'provider_tool_result', 'after_llm', 'done', 'cancelled'].includes(phase)) {
        chatStatusElapsedMs = 0
        chatStatusPhaseStartAt = Date.now()
      }
    }
  }

  function getChatStatusLabel(): string {
    const phase = chatStatusPhase
    const msg = chatStatusMessage
    const toolName = chatStatusTool
    const skillName = chatStatusSkill
    const text = chatStatusText().phases

    if (!phase) return msg || chatStatusLine

    switch (phase) {
      case 'connecting':
        return text.connecting
      case 'loop_start':
        return text.loopStart
      case 'before_llm':
        return text.beforeLlm
      case 'after_llm':
        return text.afterLlm
      case 'before_tool_call':
      case 'provider_tool':
        return toolName ? text.toolRunning(toolName) : text.runningTool
      case 'after_tool_call':
      case 'provider_tool_result':
        return toolName ? text.toolApplyingResult(toolName) : text.applyingToolResult
      case 'skill_selected':
        return skillName ? text.namedSkillSelected(skillName) : (msg || text.skillSelected)
      case 'command_selected':
        return msg || text.commandSelected
      case 'compaction':
        return `${text.compacting}${msg ? ` · ${msg}` : ''}`
      case 'slash':
        return chatStatusLine || msg || text.runningCommand
      case 'done':
        return text.done
      case 'cancelled':
        return text.cancelled
      default:
        return msg || phase
    }
  }

  let streamingAssistantId = $derived.by(() => {
    if (!chatBusy) return ''
    for (let i = chatMessages.length - 1; i >= 0; i--) {
      const m = chatMessages[i]
      if (m.role === 'assistant') {
        return m.text ? '' : m.id
      }
    }
    return ''
  })

  // The reply bubble a running turn is still writing into.
  let liveAssistantId = $derived.by(() => {
    if (!chatBusy) return ''
    for (let i = chatMessages.length - 1; i >= 0; i--) {
      if (chatMessages[i].role === 'assistant') return chatMessages[i].id
    }
    return ''
  })

  let streamingStatus = $derived.by(() => {
    if (!chatBusy || !chatStatusLine) return null
    return {
      label: getChatStatusLabel(),
      elapsedLabel: formatStatusElapsed(chatStatusElapsedMs),
      steps: CHAT_STATUS_PROGRESS_STEPS,
      currentStepIndex: getCurrentStatusStepIndex(),
      stepLabels: CHAT_STATUS_PROGRESS_STEPS.map((step) =>
        getStatusStepLabel(step, chatStatusTool, chatStatusText()),
      ),
    }
  })

  function addUsedToolName(toolName?: string) {
    const normalized = toolName?.trim()
    if (!normalized) return
    const used = new Set(contextInfo.used_tool_names ?? [])
    used.add(normalized)
    publishContextInfo({
      ...contextInfo,
      used_tool_names: [...used],
    })
  }

  // One-shot auto-send: fires once when autoSend becomes true with a prompt
  $effect(() => {
    if (autoSend && initialPrompt && !autoSendDone && !chatBusy) {
      autoSendDone = true
      chatInput = initialPrompt
      tick().then(() => submitChat({ allowPrompt: false }))
    }
  })

  $effect(() => {
    chatSession.draft = chatInput
  })

  let chatLogEl: HTMLDivElement | undefined = $state()
  let autoScroll = $state(true)

  function handleScroll() {
    if (!chatLogEl) return
    const threshold = 40
    autoScroll = chatLogEl.scrollTop + chatLogEl.clientHeight >= chatLogEl.scrollHeight - threshold
  }

  async function scrollToBottom() {
    if (!autoScroll || !chatLogEl) return
    await tick()
    chatLogEl.scrollTop = chatLogEl.scrollHeight
  }

  function syncSessionId(nextSessionId: string | undefined) {
    const resolved = nextSessionId?.trim()
    if (!resolved || resolved === chatSessionId) return
    chatSessionId = resolved
    chatSession.adoptSession(resolved)
    void reloadSlashSkillsAndCandidates()
  }

  // insertBeforeStreaming places a tool or approval card at this point in the
  // turn. If the streaming bubble already has text, it is frozen and a fresh
  // one starts after the card, keeping the "text -> tool -> text" order
  // instead of collapsing all intermediate text into one final bubble.
  function insertBeforeStreaming(item: ChatMessage, assistantRef: { id: string }) {
    const aIdx = chatMessages.findIndex((m) => m.id === assistantRef.id)
    if (aIdx < 0) return
    const placeholder = chatMessages[aIdx]
    const hasContent =
      (placeholder.text?.trim() || '').length > 0 ||
      (placeholder.reasoningText?.trim() || '').length > 0
    if (hasContent) {
      const newId = `assistant-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`
      chatMessages = [
        ...chatMessages.slice(0, aIdx + 1),
        item,
        { id: newId, role: 'assistant', text: '' },
        ...chatMessages.slice(aIdx + 1),
      ]
      assistantRef.id = newId
    } else {
      chatMessages.splice(aIdx, 0, item)
      chatMessages = [...chatMessages]
    }
    void scrollToBottom()
  }

  function updateApproval(next: ChatApproval) {
    const idx = chatMessages.findIndex((m) => m.approval?.requestId === next.requestId)
    if (idx < 0) return
    chatMessages[idx] = { ...chatMessages[idx], approval: next }
    chatMessages = [...chatMessages]
  }

  function handleChatEvent(event: ChatEvent, assistantRef: { id: string }, userRef?: { id: string }) {
    syncSessionId(event.session_id)

    switch (event.type) {
      case 'turn_started': {
        // The server's ID for the message just sent: the turn's key for
        // checkpoints, and a fork point.
        const serverId = event.user_message_id?.trim()
        const uIdx = userRef ? chatMessages.findIndex((m) => m.id === userRef.id) : -1
        if (serverId && uIdx >= 0) {
          chatMessages[uIdx] = { ...chatMessages[uIdx], sourceMessageId: serverId }
          chatMessages = [...chatMessages]
        }
        break
      }
      case 'worktree':
        // Another session holds this repository, or the run is unattended:
        // the turn works in a worktree of its own (#971).
        if (event.branch) chatSession.notify($t.sessionWorktree.isolated(event.branch))
        void chatSession.refreshActive()
        break
      case 'checkpoint':
        if (event.session_id && event.user_message_id) {
          changes.applyEvent({
            session_id: event.session_id,
            user_message_id: event.user_message_id,
            files: event.files ?? 0,
            additions: event.additions ?? 0,
            deletions: event.deletions ?? 0,
            skipped: event.skipped,
          })
        }
        break
      case 'status':
        if (event.phase === 'before_tool_call' && event.tool_name) {
          addUsedToolName(event.tool_name)
          const toolMsg: ChatMessage = {
            id: `tool-${event.tool_call_id || Date.now()}`,
            role: 'tool',
            text: '',
            toolName: event.tool_name,
            toolCallId: event.tool_call_id,
            toolArgs: event.tool_args_preview,
            toolDone: false,
            toolStartedAt: Date.now(),
          }
          insertBeforeStreaming(toolMsg, assistantRef)
        } else if (event.phase === 'after_tool_call' && event.tool_call_id) {
          addUsedToolName(event.tool_name)
          const tIdx = chatMessages.findIndex((m) => m.toolCallId === event.tool_call_id)
          if (tIdx >= 0) {
            const toolArgs = event.tool_args_preview || chatMessages[tIdx].toolArgs
            chatMessages[tIdx] = {
              ...chatMessages[tIdx],
              toolArgs,
              toolResult: event.tool_result_preview,
              toolDone: true,
              toolIsError: event.tool_is_error,
              toolFinishedAt: Date.now(),
            }
            chatMessages = [...chatMessages]
            void scrollToBottom()

            // Track artifacts
            const artifact = extractArtifact(
              event.tool_name || '',
              event.tool_call_id,
              toolArgs,
              event.tool_result_preview,
              chatSessionId || sessionId,
              event.tool_is_error,
            )
            if (artifact) {
              artifacts = mergeArtifact(artifacts, artifact, chatSessionId || sessionId)
              chatSession.setArtifacts(artifacts)
            }

            onToolComplete?.(event.tool_name || '')
            if (mentionOpen) {
              void refreshMentionCandidates()
            }
            if ((event.tool_name || '').trim() === 'project_skill') {
              void reloadSlashSkillsAndCandidates()
            }
          }
        } else if (event.phase === 'provider_tool' && event.tool_name) {
          // A tool the CLI provider runs itself: the same card, drawn as the
          // CLI starts it. A replayed turn feed may repeat a call the
          // reloaded history already shows, so an existing card is kept.
          addUsedToolName(event.tool_name)
          const exists = !!event.tool_call_id && chatMessages.some((m) => m.role === 'tool' && m.toolCallId === event.tool_call_id)
          const card = exists ? null : providerToolCard(event, Date.now())
          if (card) insertBeforeStreaming(card, assistantRef)
        } else if (event.phase === 'provider_tool_result' && event.tool_call_id) {
          const settled = settleProviderToolCard(chatMessages, event, Date.now())
          if (settled) {
            chatMessages = settled
            void scrollToBottom()
            onToolComplete?.(event.tool_name || '')
          }
        } else if (event.phase === 'skill_selected' && event.skill_name) {
          publishContextInfo({
            ...contextInfo,
            selected_skill_name: event.skill_name,
            selected_skill_reason: event.skill_reason,
          })
          const skillMsg: ChatMessage = {
            id: `skill-${Date.now()}`,
            role: 'system',
            text: $t.chatThread.thread.skillSelected(event.skill_name),
          }
          const aIdx = chatMessages.findIndex((m) => m.id === assistantRef.id)
          if (aIdx >= 0) {
            chatMessages.splice(aIdx, 0, skillMsg)
            chatMessages = [...chatMessages]
          }
        } else if (event.phase === 'command_selected' && event.command_name) {
          publishContextInfo({
            ...contextInfo,
            selected_command_name: event.command_name,
            selected_command_reason: event.command_reason,
          })
          const commandMsg: ChatMessage = {
            id: `command-${Date.now()}`,
            role: 'system',
            text: $t.chatThread.thread.commandSelected(event.command_name),
          }
          const aIdx = chatMessages.findIndex((m) => m.id === assistantRef.id)
          if (aIdx >= 0) {
            chatMessages.splice(aIdx, 0, commandMsg)
            chatMessages = [...chatMessages]
          }
        }
        applyChatStatus({
          phase: event.phase,
          message: event.message,
          toolName: event.tool_name,
          skillName: event.skill_name,
        })
        break
      case 'delta': {
        const chunk = event.text ?? ''
        if (!chunk) break
        const idx = chatMessages.findIndex((m) => m.id === assistantRef.id)
        if (idx >= 0) {
          chatMessages[idx] = { ...chatMessages[idx], text: chatMessages[idx].text + chunk }
          chatMessages = [...chatMessages]
          void scrollToBottom()
        }
        break
      }
      case 'reasoning_delta': {
        const chunk = event.text ?? ''
        if (!chunk) break
        const idx = chatMessages.findIndex((m) => m.id === assistantRef.id)
        if (idx >= 0) {
          const prev = chatMessages[idx].reasoningText ?? ''
          chatMessages[idx] = { ...chatMessages[idx], reasoningText: prev + chunk }
          chatMessages = [...chatMessages]
          void scrollToBottom()
        }
        break
      }
      case 'permission_request': {
        const approval = approvalFromEvent(event)
        if (approval) {
          insertBeforeStreaming({ id: `approval-${approval.requestId}`, role: 'approval', text: '', approval }, assistantRef)
        }
        break
      }
      case 'permission_resolved':
        if (event.request_id) {
          chatMessages = resolveApproval(chatMessages, event.request_id, event.outcome ?? '')
        }
        break
      case 'permission_mode':
        // An approved plan switched the session's mode (#970).
        if (event.mode) chatSession.applyPermissionMode(event.mode)
        break
      case 'tool_output_line': {
        // Streamed stdout/stderr line from a running tool (currently exec).
        // Append to the matching tool message so the user sees progress
        // instead of a 30-second-silent freeze.
        const callId = event.tool_call_id
        if (!callId) break
        const idx = chatMessages.findIndex((m) => m.toolCallId === callId)
        if (idx >= 0) {
          const prev = chatMessages[idx].toolOutputLines ?? []
          chatMessages[idx] = {
            ...chatMessages[idx],
            toolOutputLines: [
              ...prev,
              { stream: event.stream || 'stdout', text: event.text ?? '' },
            ],
          }
          chatMessages = [...chatMessages]
          void scrollToBottom()
        }
        break
      }
      case 'file_change': {
        // A native provider's edit tool changed a file (#1032): attach it to
        // the tool call. CLI providers never send this; their turn card stays.
        const change = fileChangeFromEvent(event)
        const callId = event.tool_call_id
        if (!change || !callId) break
        const idx = chatMessages.findIndex((m) => m.toolCallId === callId)
        if (idx >= 0) {
          chatMessages[idx] = {
            ...chatMessages[idx],
            toolFileChanges: mergeToolFileChange(chatMessages[idx].toolFileChanges, change),
          }
          chatMessages = [...chatMessages]
        }
        break
      }
      case 'context_info':
        publishContextInfo({
          ...contextInfo,
          system_prompt_tokens: event.system_prompt_tokens,
          history_tokens: event.history_tokens,
          history_messages: event.history_messages,
          tool_count: event.tool_count,
          memory_count: event.memory_count,
          memory_tokens: event.memory_tokens,
          compaction_trigger_tokens: event.compaction_trigger_tokens,
          compaction_keep_recent_tokens: event.compaction_keep_recent_tokens,
          compaction_keep_recent_fraction: event.compaction_keep_recent_fraction,
          compaction_last_mode: event.compaction_last_mode ?? contextInfo.compaction_last_mode,
          tool_names: event.tool_names,
          skill_count: event.skill_count,
          skill_names: event.skill_names,
          command_count: event.command_count,
          command_names: event.command_names,
          used_tool_names: event.used_tool_names ?? contextInfo.used_tool_names ?? [],
          selected_skill_name: event.selected_skill_name ?? contextInfo.selected_skill_name,
          selected_skill_reason: event.selected_skill_reason ?? contextInfo.selected_skill_reason,
          selected_command_name: event.selected_command_name ?? contextInfo.selected_command_name,
          selected_command_reason: event.selected_command_reason ?? contextInfo.selected_command_reason,
          mentioned_path_count: event.mentioned_path_count ?? contextInfo.mentioned_path_count,
          mentioned_paths: event.mentioned_paths ?? contextInfo.mentioned_paths,
          mentioned_subagent_count: event.mentioned_subagent_count ?? contextInfo.mentioned_subagent_count,
          mentioned_subagents: event.mentioned_subagents ?? contextInfo.mentioned_subagents,
          llm_tier: event.llm_tier ?? contextInfo.llm_tier,
          llm_provider: event.llm_provider ?? contextInfo.llm_provider,
          llm_model: event.llm_model ?? contextInfo.llm_model,
          tier_recommendation: event.tier_recommendation ?? contextInfo.tier_recommendation,
        })
        break
      case 'compaction_applied':
        publishContextInfo({
          ...contextInfo,
          compaction_last_mode: event.compaction_last_mode ?? event.mode ?? contextInfo.compaction_last_mode,
          compaction_trigger_tokens: event.trigger_tokens ?? contextInfo.compaction_trigger_tokens,
        })
        applyChatStatus({
          phase: 'compaction',
          message: chatStatusText().compacted(event.mode ?? '', event.compacted_count ?? 0),
        })
        break
      case 'tasks_changed':
        chatSession.setTasksSummary({
          total: event.task_total ?? 0,
          pending: event.task_pending ?? 0,
          in_progress: event.task_in_progress ?? 0,
          completed: event.task_completed ?? 0,
          cancelled: event.task_cancelled ?? 0,
          plan_goal: event.plan_goal,
        })
        break
      case 'goal_event':
        chatSession.applyGoalEvent({
          phase: typeof event.phase === 'string' ? event.phase : '',
          reason: typeof event.reason === 'string' ? event.reason : undefined,
          goal: (event.goal ?? null) as SessionGoal | null,
        })
        break
      case 'done': {
        chatSessionId = event.session_id?.trim() || chatSessionId
        applyChatStatus({ phase: 'done' })
        stopChatStatusTicker()
        // Attach usage to assistant message
        if (event.usage) {
          const aIdx = chatMessages.findIndex((m) => m.id === assistantRef.id)
          if (aIdx >= 0) {
            chatMessages[aIdx] = { ...chatMessages[aIdx], usage: event.usage }
            chatMessages = [...chatMessages]
          }
        }
        // Auto-title: use first user message as session title for new sessions.
        // The refresh waits for the title: run side by side, the session
        // list could be read before the title was saved and keep the old one.
        let titled: Promise<void> = Promise.resolve()
        if (chatSessionId && !autoTitled) {
          autoTitled = true
          const firstUser = chatMessages.find((m) => m.role === 'user')
          if (firstUser?.text) {
            const title = firstUser.text.slice(0, 60).trim() + (firstUser.text.length > 60 ? '...' : '')
            titled = renameSession(chatSessionId, title).catch(() => {})
          }
        }
        void titled.then(() => chatSession.turnSettled())
        break
      }
      case 'cancelled':
        // A different view can stop this turn too. Only an explicit local
        // Send now request should resume its queued follow-ups afterward.
        userStopped = true
        applyChatStatus({ phase: 'cancelled' })
        stopChatStatusTicker()
        void chatSession.turnSettled()
        break
      case 'error':
        chatError = event.error?.trim() || $t.chatThread.errors.streamFailed
        break
    }
  }

  let mentionOpen = $state(false)
  let mentionLoading = $state(false)
  let mentionCandidates: ChatMentionCandidate[] = $state([])
  let mentionActiveIndex = $state(0)
  let activeMentionTrigger: ActiveMentionTrigger | null = $state(null)
  let selectedMentions: SelectedChatMention[] = $state([])
  let mentionRequestSeq = 0
  let mentionSubagents: AgentRuntimeSubagent[] = $state([])
  let activeSelectedMentions = $derived(filterSelectedMentionsForMessage(selectedMentions, chatInput))
  let slashSkills: SkillDef[] = $state([])
  let slashCommands: CommandDef[] = $state([])
  let slashOpen = $state(false)
  let slashCandidates: SlashCommandCandidate[] = $state([])
  let slashActiveIndex = $state(0)
  let activeSlashTrigger: ActiveSlashTrigger | null = $state(null)
  let slashRequestSeq = 0

  function closeMentionMenu() {
    mentionOpen = false
    mentionLoading = false
    mentionCandidates = []
    mentionActiveIndex = 0
    activeMentionTrigger = null
  }

  function closeSlashMenu() {
    slashOpen = false
    slashCandidates = []
    slashActiveIndex = 0
    activeSlashTrigger = null
  }

  function activeChatSessionId(): string {
    return (chatSessionId || sessionId || '').trim()
  }

  async function loadSlashSkills() {
    try {
      const sessionIdForSlash = activeChatSessionId() || undefined
      const [skills, toolsResp, effectiveResp] = await Promise.all([
        listSkills(sessionIdForSlash),
        listChatTools(sessionIdForSlash),
        sessionIdForSlash ? getSessionEffectiveConfig(sessionIdForSlash).catch(() => null) : Promise.resolve(null),
      ])
      const toolConfig = effectiveResp?.effective.tool_config
      slashSkills = filterSlashDefs(skills, toolConfig?.skills_custom, toolConfig?.skills_enabled)
      slashCommands = filterSlashDefs(toolsResp.commands ?? [], toolConfig?.commands_custom, toolConfig?.commands_enabled)
    } catch {
      slashSkills = []
      slashCommands = []
    }
  }

  function filterSlashDefs<T extends { name: string }>(defs: T[], custom?: boolean, enabled?: string[]): T[] {
    if (!custom && !Array.isArray(enabled)) return defs
    const allowed = new Set((enabled ?? []).map((name) => name.trim().toLowerCase()).filter(Boolean))
    return defs.filter((def) => allowed.has(def.name.trim().toLowerCase()))
  }

  async function reloadSlashSkillsAndCandidates() {
    await loadSlashSkills()
    await refreshSlashCandidates()
  }

  async function loadMentionSubagents() {
    try {
      const result = await listAgentRuntimeSubagents()
      mentionSubagents = (result.agents ?? []).filter((agent) => agent.enabled !== false)
    } catch {
      mentionSubagents = []
    }
  }

  async function refreshSlashCandidates() {
    const caret = textareaEl?.selectionStart ?? chatInput.length
    const trigger = findActiveSlashTrigger(chatInput, caret)
    activeSlashTrigger = trigger
    if (!trigger) {
      closeSlashMenu()
      return
    }
    const seq = ++slashRequestSeq
    const candidates = buildSlashCandidates(trigger.query, slashSkills, slashCommands, $t.chatCommands.slash)
    if (seq !== slashRequestSeq) return
    slashCandidates = candidates
    slashActiveIndex = 0
    slashOpen = candidates.length > 0
  }

  async function refreshMentionCandidates() {
    const caret = textareaEl?.selectionStart ?? chatInput.length
    const trigger = findActiveMentionTrigger(chatInput, caret)
    activeMentionTrigger = trigger
    if (!trigger) {
      closeMentionMenu()
      return
    }

    const seq = ++mentionRequestSeq
    mentionOpen = true
    mentionLoading = true
    try {
      const [result, subagentResult] = await Promise.all([
        listChatFileMentions(chatSessionId || sessionId, trigger.query, 30),
        mentionSubagents.length > 0
          ? Promise.resolve({ agents: mentionSubagents })
          : listAgentRuntimeSubagents().catch(() => ({ agents: [] as AgentRuntimeSubagent[] })),
      ])
      if (seq !== mentionRequestSeq) return
      mentionSubagents = (subagentResult.agents ?? []).filter((agent) => agent.enabled !== false)
      const subagentCandidates = buildSubagentMentionCandidates(trigger.query, mentionSubagents, 12)
      mentionCandidates = [...result.candidates, ...subagentCandidates].sort(compareMentionCandidates)
      mentionActiveIndex = 0
    } catch {
      if (seq !== mentionRequestSeq) return
      mentionCandidates = []
    } finally {
      if (seq === mentionRequestSeq) mentionLoading = false
    }
  }

  function selectMention(candidate: ChatMentionCandidate) {
    if (!activeMentionTrigger) return
    const applied = applyMentionCandidate(chatInput, activeMentionTrigger, candidate)
    chatInput = applied.value
    selectedMentions = [
      ...filterSelectedMentionsForMessage(selectedMentions, chatInput).filter((mention) =>
        mention.kind !== applied.mention.kind ||
        mention.root !== applied.mention.root ||
        mention.path !== applied.mention.path,
      ),
      applied.mention,
    ]
    closeMentionMenu()
    tick().then(() => {
      textareaEl?.focus()
      textareaEl?.setSelectionRange(applied.caret, applied.caret)
    })
  }

  function compareMentionCandidates(a: ChatMentionCandidate, b: ChatMentionCandidate): number {
    const rank = (kind: ChatMentionCandidate['kind']) => kind === 'directory' ? 0 : kind === 'file' ? 1 : 2
    const diff = rank(a.kind) - rank(b.kind)
    if (diff !== 0) return diff
    return a.path.toLowerCase().localeCompare(b.path.toLowerCase())
  }

  function mentionKindLabel(kind: ChatMentionCandidate['kind'] | SelectedChatMention['kind']): string {
    if (kind === 'directory') return $t.chatThread.mention.kinds.directory
    if (kind === 'subagent') return $t.chatThread.mention.kinds.subagent
    return $t.chatThread.mention.kinds.file
  }

  function mentionSectionLabel(kind: ChatMentionCandidate['kind']): string {
    if (kind === 'directory') return $t.chatThread.mention.sections.directory
    if (kind === 'subagent') return $t.chatThread.mention.sections.subagent
    return $t.chatThread.mention.sections.file
  }

  function mentionOptionMeta(candidate: ChatMentionCandidate): string {
    if (candidate.kind === 'subagent') {
      return [candidate.tier, candidate.model, candidate.description].filter(Boolean).join(' · ') || $t.chatThread.mention.subagentMeta
    }
    return candidate.root_label
  }

  function isFileOrDirectoryMention(mention: SelectedChatMention): mention is SelectedChatMention & { kind: 'file' | 'directory' } {
    return mention.kind === 'file' || mention.kind === 'directory'
  }

  function selectSlashCandidate(candidate: SlashCommandCandidate) {
    if (!activeSlashTrigger) return
    const applied = applySlashCandidate(chatInput, activeSlashTrigger, candidate)
    chatInput = applied.value
    closeSlashMenu()
    tick().then(() => {
      textareaEl?.focus()
      textareaEl?.setSelectionRange(applied.caret, applied.caret)
    })
  }

  // fromComposer is false for a queued command, which leaves the composer
  // as the user has it.
  async function executeBuiltinSlashCommand(command: string, args: string, fromComposer = true): Promise<boolean> {
    const id = builtinSlashCommandId(command)
    if (!id || !onSlashCommand) return false
    if (fromComposer) {
      chatInput = ''
      closeMentionMenu()
      closeSlashMenu()
    }
    chatError = ''
    applyChatStatus({ phase: 'slash', message: `/${command}` })
    await onSlashCommand(id, args)
    return true
  }

  async function executeSlashCandidate(candidate: SlashCommandCandidate): Promise<boolean> {
    if (candidate.kind !== 'builtin') return false
    // A command picked while a turn runs waits its turn like any message:
    // /compact or /new now would cut the running turn off (#971).
    if (chatBusy) {
      chatInput = `/${candidate.command}`
      queueComposer()
      return true
    }
    return executeBuiltinSlashCommand(candidate.command, '')
  }

  function removeSelectedMention(index: number) {
    const active = filterSelectedMentionsForMessage(selectedMentions, chatInput)
    active.splice(index, 1)
    selectedMentions = active
  }

  type SubmitChatOptions = {
    recommendation?: ChatTierRecommendationRequest
    allowPrompt?: boolean
    // A queued message to send in place of the composer, which is then
    // left as the user has it (#971).
    queued?: QueuedMessage<File, SelectedChatMention>
    // CASE's bubble question, asked while already looking at this (main)
    // session (tars#1236 requirement 5): `text` is sent in place of the
    // composer/queue (it is not the user's draft — neither is touched)
    // and `context` rides as console_context. Reuses the same send/
    // stopped/refused/dropped handling as every other turn instead of a
    // separate code path, so Stop and a dropped connection are not
    // mistaken for a failure (#1236 review). Outcome goes to
    // companionAsk.beginInThread/finishInThread, not the return value.
    companion?: { text: string; context: string }
  }

  function isFirstUserTurn(): boolean {
    return !chatMessages.some((msg) => msg.role === 'user' || (msg.role === 'assistant' && msg.text.trim()))
  }

  function tierLabel(tier: ChatTier): string {
    if (tier === 'heavy') return $t.chat.tierRecommendation.tierHeavy
    if (tier === 'light') return $t.chat.tierRecommendation.tierLight
    return $t.chat.tierRecommendation.tierStandard
  }

  // The card shows the reason in the console's language; the payload keeps
  // the lib's English reason, which the server records.
  function tierReasonLabel(recommendation: TierRecommendation): string {
    switch (recommendation.task_type) {
      case 'coding':
        return $t.chatThread.tierReason.coding
      case 'light_transform':
        return $t.chatThread.tierReason.lightTransform
      case 'general':
        return $t.chatThread.tierReason.general
      default:
        return recommendation.reason
    }
  }

  function tierClass(tier: ChatTier): string {
    return `tier-pill ${tier}`
  }

  // A tier picked on the card is kept for the whole session, like a pick in
  // the status bar: the turn asks the server to pin it.
  async function continueWithTier(tier: ChatTier) {
    if (!pendingTierRecommendation) return
    const recommendation = { ...tierRecommendationPayload(pendingTierRecommendation, tier), pin: true }
    pendingTierRecommendation = null
    pendingTierMessage = ''
    void chatSession.setPinnedTier(tier)
    await submitChat({ recommendation, allowPrompt: false })
  }

  // queueComposer moves what is typed (text, files, mentions) into the
  // follow-up queue and clears the composer.
  function queueComposer() {
    const item = messageQueue.enqueue(queueKey, chatInput, attachedFiles, selectedMentions)
    if (!item) return
    chatInput = ''
    attachedFiles = []
    selectedMentions = []
    closeMentionMenu()
    closeSlashMenu()
  }

  async function submitChat(options: SubmitChatOptions = {}) {
    const queuedPayload = options.queued
    const companion = options.companion
    const message = companion ? companion.text.trim() : (queuedPayload ? queuedPayload.text : chatInput).trim()
    if (!message) return
    if (companion) companionAsk.beginInThread(message)
    if (chatBusy) {
      if (companion) {
        companionAsk.finishInThread(false, 'busy')
        return
      }
      if (!queuedPayload) queueComposer()
      return
    }
    if (!companion) {
      const parsedSlash = parseLeadingSlashCommand(message)
      if (parsedSlash && await executeBuiltinSlashCommand(parsedSlash.command, parsedSlash.args, !queuedPayload)) {
        return
      }
    }

    let tierRecommendation = options.recommendation
    if (!companion) {
      // A pinned tier applies to every turn, not just the first. The server
      // keeps it on the session too; sending it covers a pin not saved yet.
      const pinnedTier = chatSession.pinnedTier
      if (!tierRecommendation && pinnedTier) {
        tierRecommendation = pinnedTierPayload(pinnedTier)
      }
      if (!tierRecommendation && isFirstUserTurn()) {
        const recommendation = buildTierRecommendation(message)
        if (recommendation.should_prompt && options.allowPrompt !== false) {
          pendingTierRecommendation = recommendation
          pendingTierMessage = message
          applyChatStatus({ phase: '', message: '' })
          return
        }
        tierRecommendation = tierRecommendationPayload(recommendation, recommendation.recommended_tier)
      }
    }

    chatBusy = true
    chatError = ''
    applyChatStatus({ phase: 'connecting' })
    if (!queuedPayload && !companion) chatInput = ''
    pendingTierRecommendation = null
    pendingTierMessage = ''
    autoScroll = true
    publishContextInfo({})

    // A companion-originated turn (tars#1236) has no attachments/mentions
    // of its own, and its text is not the composer's or the queue's —
    // neither is touched below.
    const currentFiles = companion ? [] : [...(queuedPayload ? queuedPayload.files : attachedFiles)]
    const currentMentions = companion ? [] : filterSelectedMentionsForMessage(queuedPayload ? queuedPayload.mentions : selectedMentions, message)
    const fileMentions = currentMentions.filter(isFileOrDirectoryMention)
    const subagentMentions = currentMentions.filter((mention) => mention.kind === 'subagent')
    if (!queuedPayload && !companion) {
      attachedFiles = []
      selectedMentions = []
      closeMentionMenu()
      closeSlashMenu()
    }

    const fileLabel = currentFiles.length > 0
      ? ` [${currentFiles.map((f) => f.name).join(', ')}]`
      : ''
    const userId = `user-${Date.now()}`
    const assistantRef = { id: `assistant-${Date.now()}` }
    chatMessages = [
      ...chatMessages,
      { id: userId, role: 'user', text: message + fileLabel },
      { id: assistantRef.id, role: 'assistant', text: '' },
    ]
    void scrollToBottom()
    // Kept to give back if the server refuses the send.
    const draftNotes = { sessionId: changes.sessionId, notes: [...changes.notes] }
    const reviewNotes = !companion && !message.trimStart().startsWith('/') && changes.notes.length > 0 ? changes.takeNotes() : undefined
    // giveBackNotes and giveBackSend undo a send that never reached a turn:
    // what was taken for it comes back, and so does the message.
    const giveBackNotes = () => {
      if (reviewNotes) changes.restoreNotes(draftNotes.sessionId, draftNotes.notes)
    }
    // companionErrorKind carries the fine-grained reason (busy/network/
    // limit/error) a refused or dropped companion send reports to
    // companionAsk — set in the catch block below, read once after.
    let companionErrorKind: CompanionAskErrorKind | undefined
    const giveBackSend = (reason: string) => {
      giveBackNotes()
      if (companion) {
        // The bubble owns restoring what the user typed there (CompanionPet's
        // own pendingThreadDraft effect) — this turn never touched the
        // composer or the queue, so neither gets anything back.
        chatError = reason
        chatMessages = [
          ...chatMessages.filter((msg) => msg.id !== userId && msg.id !== assistantRef.id),
          { id: `error-${Date.now()}`, role: 'error', text: chatError },
        ]
        return
      }
      const composerHasDraft = !!chatInput.trim() || attachedFiles.length > 0
      if (refusedSendReturn({ queued: !!queuedPayload, composerHasDraft }) === 'composer') {
        chatInput = message
        attachedFiles = currentFiles
        selectedMentions = currentMentions
        chatError = $t.messageQueue.refusedToComposer(reason)
      } else {
        const item = queuedPayload ?? messageQueue.enqueue(queueKey, message, currentFiles, currentMentions)
        if (item) messageQueue.putBack(queueKey, item)
        chatError = $t.messageQueue.refused(reason)
      }
      chatMessages = [
        ...chatMessages.filter((msg) => msg.id !== userId && msg.id !== assistantRef.id),
        { id: `error-${Date.now()}`, role: 'error', text: chatError },
      ]
    }
    const ac = new AbortController()
    abortController = ac
    userStopped = false
    let failed = false
    let dropped = false
    let dropReason = ''
    // A dropped connection that recovers to a fully delivered turn
    // (#1236 review f1 round 2): `failed` stays true below so afterTurn's
    // queue-pause decision is untouched, but the companion bubble must
    // not report a failure for a question the thread actually answered.
    let deliveredAfterDrop = false
    try {
      const chatAttachments = currentFiles.length > 0 ? await filesToAttachments(currentFiles) : undefined
      await streamChat(
        {
          message,
          session_id: chatSessionId || 'new',
          attachments: chatAttachments,
          mentions: fileMentions.map((mention) => ({
            kind: mention.kind,
            root: mention.root,
            path: mention.path,
          })),
          subagent_mentions: subagentMentions.map((mention) => ({
            name: mention.path,
            token: mention.token,
          })),
          tier_recommendation: tierRecommendation,
          // A slash command keeps its arguments clean; the notes wait.
          review_notes: reviewNotes,
          console_context: companion?.context,
          interactive_permissions: true,
        },
        (event) => handleChatEvent(event, assistantRef, { id: userId }),
        ac.signal,
      )
    } catch (err) {
      const failure = sendFailure(err)
      if (failure === 'stopped') {
        // User cancelled — no error to show
      } else if (failure === 'refused') {
        // No turn started, so there is nothing to recover: the transcript
        // reload would wipe the message. It goes back with what was taken
        // for it (review notes, console context), and the error says why.
        failed = true
        if (companion) companionErrorKind = classifyCompanionAskError(err)
        giveBackSend(err instanceof Error ? err.message : $t.chatThread.errors.sendFailed)
      } else {
        failed = true
        dropped = true
        if (companion) companionErrorKind = classifyCompanionAskError(err)
        chatError = err instanceof Error ? err.message : $t.chatThread.errors.sendFailed
        dropReason = chatError
        chatMessages = [...chatMessages, { id: `error-${Date.now()}`, role: 'error', text: chatError }]
      }
    } finally {
      abortController = null
      chatBusy = false
      // A stream that ended without closing a prompt (aborted, or dropped)
      // leaves nothing to answer it.
      chatMessages = settleInterruptedProviderTools(withdrawPendingApprovals(chatMessages), Date.now())
      stopChatStatusTicker()
      void scrollToBottom()
    }
    if (dropped) {
      // The turn runs on in the server; follow it again so its reply and
      // cost show up instead of what was there before it.
      const recovery = await recoverDroppedTurn({
        reloadHistory: async () => {
          const id = activeChatSessionId()
          if (id) await loadHistoryInto(id)
        },
        reattach: resumeRunningTurn,
        settle: () => chatSession.turnSettled(),
      })
      // A send that broke before the server took it is not in the reloaded
      // transcript: give it back like a refused one. Unreachable, the
      // bubble stays with its error and only the notes come back.
      const lastUserText = chatMessages.findLast((msg) => msg.role === 'user')?.text
      const delivery = droppedSendDelivery(recovery, lastUserText, message)
      if (delivery === 'lost') giveBackSend(dropReason)
      else if (delivery === 'unknown') giveBackNotes()
      // 'delivered': the connection dropped but the server kept the turn
      // running and resumeRunningTurn (reattach above) followed it to a
      // real reply, already in the thread under its own assistant-resumed-*
      // message — a success, not a failure, for the companion bubble.
      else if (delivery === 'delivered') deliveredAfterDrop = true
    }
    // Stop (failure === 'stopped' above) never sets `failed`, so it reads
    // as a plain `done` here — a cancelled companion turn is not an error
    // in the bubble, just over (#1236 review). A dropped connection that
    // recovered to a delivered reply reads as `done` too, not the stale
    // `failed` a drop always starts with.
    if (companion) companionAsk.finishInThread(!failed || deliveredAfterDrop, companionErrorKind)
    await afterTurn(failed)
  }

  // afterTurn sends the next queued message when the turn ended on its own
  // or the user asked to send one now. A stopped or failed turn pauses the
  // queue instead: the user will want to look before anything else goes.
  async function afterTurn(failed: boolean) {
    const sendNow = sendNowRequested
    sendNowRequested = false
    if (sendNow) {
      messageQueue.resume(queueKey)
    } else if (failed || userStopped) {
      messageQueue.pause(queueKey)
      return
    }
    await sendNextQueued()
  }

  // sendNextQueued sends queued messages in order, leaving the composer
  // alone so a draft in progress is not swept into the send.
  //
  // A queued slash command runs without a turn, so the loop goes on to the
  // next message; a real turn drains the rest from its own afterTurn.
  async function sendNextQueued() {
    while (!chatBusy) {
      const next = messageQueue.take(queueKey)
      if (!next) return
      await submitChat({
        allowPrompt: false,
        queued: next as QueuedMessage<File, SelectedChatMention>,
      })
    }
  }

  // sendQueuedNow puts a message first and, if a turn is running, stops it
  // so that message goes next.
  async function sendQueuedNow(id: string) {
    messageQueue.moveToFront(queueKey, id)
    if (chatBusy) {
      sendNowRequested = true
      await handleCancel()
      return
    }
    messageQueue.resume(queueKey)
    await sendNextQueued()
  }

  // sendComposerNow sends what is typed without waiting for the running
  // turn: it joins the queue as the next message, then goes the way
  // "Send now" on a queued message does (stop the turn, send it next).
  async function sendComposerNow() {
    if (!chatBusy || !chatInput.trim()) return
    const item = messageQueue.enqueue(queueKey, chatInput, attachedFiles, selectedMentions)
    if (!item) return
    chatInput = ''
    attachedFiles = []
    selectedMentions = []
    closeMentionMenu()
    closeSlashMenu()
    await sendQueuedNow(item.id)
  }

  async function resumeQueue() {
    messageQueue.resume(queueKey)
    await sendNextQueued()
  }

  // editQueued moves a message back into the composer. Anything already
  // typed takes its place at the end of the queue.
  function editQueued(id: string) {
    const item = messageQueue.remove(queueKey, id)
    if (!item) return
    if (chatInput.trim() || attachedFiles.length) {
      messageQueue.enqueue(queueKey, chatInput, attachedFiles, selectedMentions)
    }
    chatInput = item.text
    attachedFiles = item.files as File[]
    selectedMentions = item.mentions as SelectedChatMention[]
    tick().then(() => textareaEl?.focus())
  }

  // A turn keeps running when its console goes away (#971). When this panel
  // opens a session with a turn in progress, it attaches and rebuilds the
  // turn from its events: the user message is already in the history, so
  // only the reply is added.
  async function resumeRunningTurn(): Promise<ReattachOutcome> {
    const id = activeChatSessionId()
    if (!id || chatBusy) return { attached: false, ended: false }
    const ac = new AbortController()
    abortController = ac
    const assistantRef = { id: `assistant-resumed-${Date.now()}` }
    let attached = false
    // done and cancelled settle the turn in handleChatEvent.
    let ended = false
    let verificationFeed = false
    try {
      await attachChatStream(id, (event) => {
        if (!attached) {
          attached = true
          chatBusy = true
          chatError = ''
          applyChatStatus({ phase: 'connecting' })
          chatMessages = [...chatMessages, { id: assistantRef.id, role: 'assistant', text: '' }]
          void scrollToBottom()
        }
        // Too long to rebuild; the history reload after the turn has it all.
        if (event.type === 'turn_feed_truncated') return
        // A focus pipeline's verification step (P2) streams progress, not a
        // reply: it ends with focus_done and leaves no assistant message.
        if (event.type === 'focus_progress') verificationFeed = true
        if (event.type === 'focus_done') {
          verificationFeed = true
          ended = true
          return
        }
        if (event.type === 'done' || event.type === 'cancelled') ended = true
        handleChatEvent(event, assistantRef)
      }, ac.signal)
    } catch (err) {
      if (!(err instanceof DOMException && err.name === 'AbortError') && attached) {
        chatError = err instanceof Error ? err.message : $t.chatThread.errors.sendFailed
      }
    } finally {
      if (abortController === ac) abortController = null
      if (attached) {
        chatBusy = false
        chatMessages = dropVerificationPlaceholder(chatMessages, assistantRef.id, verificationFeed)
        chatMessages = settleInterruptedProviderTools(withdrawPendingApprovals(chatMessages), Date.now())
        stopChatStatusTicker()
        void scrollToBottom()
      }
    }
    return { attached, ended }
  }

  function noteChipText(note: DraftNote): string {
    const where = note.hunk_id ? `${note.path} (${note.hunk_id})` : note.path
    return note.kind === 'revert' ? $t.changes.notes.chipRevert(where) : $t.changes.notes.chipComment(where, note.comment ?? '')
  }

  async function handleCancel() {
    userStopped = true
    // The turn's stream ends by itself once the server has wound the turn
    // down. If it must be aborted here, it is the turn running now: its
    // stream can end, and a queued message start the next turn, before the
    // cancel request returns; reading abortController after the await would
    // stop that next turn instead.
    const running = abortController
    await stopTurn({ sessionId: chatSessionId, cancel: cancelChat, abort: () => running?.abort() })
  }

  // -- File attachments --
  let attachedFiles: File[] = $state([])
  let fileInputEl: HTMLInputElement | undefined = $state()
  let isDragging = $state(false)
  let filePreviews: Map<string, string> = $state(new Map()) // file name → preview URL or text

  function addFiles(files: FileList | File[]) {
    for (const file of files) {
      if (attachedFiles.length >= 5) break
      attachedFiles = [...attachedFiles, file]
      generatePreview(file)
    }
  }

  function generatePreview(file: File) {
    const key = `${file.name}-${file.size}-${file.lastModified}`
    if (file.type.startsWith('image/')) {
      const url = URL.createObjectURL(file)
      filePreviews = new Map([...filePreviews, [key, url]])
    } else if (file.type.startsWith('text/') || /\.(txt|md|json|csv|yaml|yml|ts|js|py|go)$/i.test(file.name)) {
      file.slice(0, 500).text().then((text) => {
        const lines = text.split('\n').slice(0, 3).join('\n')
        filePreviews = new Map([...filePreviews, [key, lines]])
      }).catch(() => {})
    }
  }

  function getPreviewKey(file: File): string {
    return `${file.name}-${file.size}-${file.lastModified}`
  }

  function handleFileSelect(e: Event) {
    const input = e.target as HTMLInputElement
    if (!input.files) return
    addFiles(input.files)
    input.value = ''
  }

  function removeAttachment(index: number) {
    const file = attachedFiles[index]
    const key = getPreviewKey(file)
    const preview = filePreviews.get(key)
    if (preview && preview.startsWith('blob:')) URL.revokeObjectURL(preview)
    filePreviews.delete(key)
    filePreviews = new Map(filePreviews)
    attachedFiles = attachedFiles.filter((_, i) => i !== index)
  }

  // Drag & drop
  function handleDragOver(e: DragEvent) {
    e.preventDefault()
    isDragging = true
  }

  function handleDragLeave(e: DragEvent) {
    // Only clear if leaving the panel itself (not a child)
    const rect = (e.currentTarget as HTMLElement).getBoundingClientRect()
    if (e.clientX <= rect.left || e.clientX >= rect.right || e.clientY <= rect.top || e.clientY >= rect.bottom) {
      isDragging = false
    }
  }

  function handleDrop(e: DragEvent) {
    e.preventDefault()
    isDragging = false
    if (e.dataTransfer?.files && e.dataTransfer.files.length > 0) {
      addFiles(e.dataTransfer.files)
    }
  }

  function copyMessageText(text: string) {
    navigator.clipboard.writeText(text).catch(() => {})
  }

  // Plan mode (#970): once a turn has answered in plan mode, offer to
  // approve the plan, which switches the mode and asks the agent to go on.
  // Claude Code may ask through an ExitPlanMode card instead; approving that
  // switches the mode too, and the bar goes away with it.
  let showPlanBar = $derived(
    chatSession.permission?.mode === 'plan' &&
      !chatBusy &&
      chatMessages.some((m) => m.role === 'assistant' && m.text.trim() !== ''),
  )

  async function approvePlan(mode: 'accept_edits' | 'auto') {
    if (!(await chatSession.setPermissionMode(mode))) return
    await sendMessageText($t.permissionMode.planBar.proceed)
  }

  // Send a message programmatically — used by panels (TasksPanel
  // Approve & Run) that need to emit a follow-up turn without forcing
  // the user back into the composer.
  export async function sendMessageText(text: string): Promise<void> {
    const trimmed = text.trim()
    if (!trimmed || chatBusy) return
    chatInput = trimmed
    await submitChat()
  }

  // sendCompanionMessage sends a question CASE's bubble collected while
  // the user is already looking at this (main) session (tars#1236
  // requirement 5) — the answer streams into this thread instead of the
  // bubble. A thin wrapper around submitChat's `companion` option
  // (#1236 review): sending this way, rather than a separate duplicated
  // send path, means Stop and a dropped connection get the same
  // stopped/refused/dropped handling (and dropped-turn reattach) every
  // other turn gets, instead of both reading as a plain failure. The
  // light-tier decision mirrors companionAsk.ask — same pure function,
  // this component's own activeSession/tierOptions instead of a fresh
  // fetch, since they are already loaded here. Resolves to whether the
  // turn actually finished (not stopped/refused/lost); the caller
  // (CompanionPet, via chatCommands) reads companionAsk's own state for
  // the busy/error notice rather than this return value.
  export async function sendCompanionMessage(text: string, context: string): Promise<boolean> {
    const trimmed = text.trim()
    if (!trimmed) return false
    const tierRecommendation = companionAskTierRecommendation(chatSession.activeSession ?? {}, chatSession.tierOptions, chatSession.defaultTier)
    await submitChat({ companion: { text: trimmed, context }, recommendation: tierRecommendation })
    return companionAsk.status === 'done'
  }

  export function clearThread() {
    chatInput = ''
    chatError = ''
    applyChatStatus({ phase: '', message: '' })
    chatMessages = []
    attachedFiles = []
    selectedMentions = []
    publishContextInfo({})
    closeMentionMenu()
    closeSlashMenu()
  }

  export function exportAsMarkdown(): string {
    const lines: string[] = []
    for (const msg of chatMessages) {
      if (msg.role === 'system') continue
      if (msg.role === 'tool') {
        lines.push(`> **Tool: ${msg.toolName}**`)
        if (msg.toolArgs) lines.push(`> Args: \`${msg.toolArgs}\``)
        if (msg.toolResult) lines.push(`> Result: \`${msg.toolResult}\``)
        lines.push('')
      } else if (msg.role === 'user') {
        lines.push(`### User\n\n${msg.text}\n`)
      } else if (msg.role === 'assistant') {
        lines.push(`### Assistant\n\n${msg.text}\n`)
      } else if (msg.role === 'error') {
        lines.push(`> **Error:** ${msg.text}\n`)
      }
    }
    return lines.join('\n')
  }

  function fmtSize(bytes: number): string {
    if (bytes < 1024) return `${bytes} B`
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`
  }

  function handleKeydown(e: KeyboardEvent) {
    if (slashOpen) {
      if (e.key === 'ArrowDown') {
        e.preventDefault()
        slashActiveIndex = Math.min(Math.max(0, slashCandidates.length - 1), slashActiveIndex + 1)
        return
      }
      if (e.key === 'ArrowUp') {
        e.preventDefault()
        slashActiveIndex = Math.max(0, slashActiveIndex - 1)
        return
      }
      if ((e.key === 'Enter' || e.key === 'Tab') && slashCandidates[slashActiveIndex]) {
        e.preventDefault()
        const candidate = slashCandidates[slashActiveIndex]
        if (e.key === 'Enter' && candidate.kind === 'builtin') {
          void executeSlashCandidate(candidate)
        } else {
          selectSlashCandidate(candidate)
        }
        return
      }
      if (e.key === 'Escape') {
        e.preventDefault()
        closeSlashMenu()
        return
      }
    }
    if (mentionOpen) {
      if (e.key === 'ArrowDown') {
        e.preventDefault()
        mentionActiveIndex = Math.min(Math.max(0, mentionCandidates.length - 1), mentionActiveIndex + 1)
        return
      }
      if (e.key === 'ArrowUp') {
        e.preventDefault()
        mentionActiveIndex = Math.max(0, mentionActiveIndex - 1)
        return
      }
      if ((e.key === 'Enter' || e.key === 'Tab') && mentionCandidates[mentionActiveIndex]) {
        e.preventDefault()
        selectMention(mentionCandidates[mentionActiveIndex])
        return
      }
      if (e.key === 'Escape') {
        e.preventDefault()
        closeMentionMenu()
        return
      }
    }
    // ⇧Tab cycles the permission mode, as in Claude Code (#970).
    if (e.key === 'Tab' && e.shiftKey && !e.altKey && !e.ctrlKey && !e.metaKey && chatSession.permission) {
      e.preventDefault()
      void chatSession.cyclePermissionMode()
      return
    }
    if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
      e.preventDefault()
      // ⌘/Ctrl+Enter while a turn runs sends at once; Enter queues.
      if ((e.metaKey || e.ctrlKey) && chatBusy) void sendComposerNow()
      else void submitChat()
    }
  }

  function handleChatInput() {
    if (pendingTierRecommendation && chatInput.trim() !== pendingTierMessage) {
      pendingTierRecommendation = null
      pendingTierMessage = ''
    }
    void refreshMentionCandidates()
    void refreshSlashCandidates()
  }

  function handleTextareaCursorChange() {
    void refreshMentionCandidates()
    void refreshSlashCandidates()
  }

  function handleTextareaKeyup(e: KeyboardEvent) {
    if (['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(e.key)) {
      void refreshMentionCandidates()
      void refreshSlashCandidates()
    }
  }

  function handlePaste(e: ClipboardEvent) {
    if (!e.clipboardData) return
    const items = e.clipboardData.items

    // Check for images or files first
    for (let i = 0; i < items.length; i++) {
      const item = items[i]
      if (item.type.startsWith('image/')) {
        e.preventDefault()
        const file = clipboardImageFile(item, attachedFiles.length)
        if (file) addFiles([file])
        return
      }
      if (item.kind === 'file') {
        const file = item.getAsFile()
        if (file && attachedFiles.length < 5) {
          addFiles([file])
        }
      }
    }

    // Long text paste → attach as file instead of flooding textarea
    const text = e.clipboardData.getData('text/plain')
    if (text && text.length > 500 && attachedFiles.length < 5) {
      e.preventDefault()
      const file = new File([text], `clipboard-text-${Date.now()}.txt`, { type: 'text/plain' })
      addFiles([file])
    }
    // Short text paste is handled natively by the textarea
  }

  let textareaEl: HTMLTextAreaElement | undefined = $state()
  let stopEventStream: (() => void) | null = null
  let visibilityHandler: (() => void) | null = null

  async function loadHistoryInto(targetSessionId: string) {
    // Before the history: a new session has none to read (the call fails),
    // and the review notes of the session left behind must not follow the
    // user here.
    void changes.load(targetSessionId)
    const rebuilt: ChatMessage[] = [
      { id: 'system-init', role: 'system', text: $t.chat.systemInit.session(targetSessionId.slice(0, 8)) },
    ]
    rebuilt.push(...transcriptChatMessages(await getSessionHistory(targetSessionId)))
    chatMessages = rebuilt
    artifacts = extractArtifactsFromHistory(chatMessages, targetSessionId)
    if (artifacts.length > 0) chatSession.setArtifacts(artifacts)
  }

  async function handleForkMessage(message: ChatMessage) {
    const targetSessionId = (chatSessionId || sessionId || '').trim()
    const sourceMessageId = message.sourceMessageId?.trim()
    if (!targetSessionId || !sourceMessageId) return
    if (chatBusy) {
      chatError = $t.chatThread.errors.forkBusy
      return
    }
    chatError = ''
    applyChatStatus({
      phase: 'slash',
      message: chatStatusText().forking,
    })
    try {
      // The fork reason is stored with the session, so it stays English.
      const child = await forkSessionFromMessage(targetSessionId, sourceMessageId, `Forked from ${message.role} message`)
      onSessionForked?.(child)
      void chatSession.turnSettled()
    } catch (err) {
      chatError = err instanceof Error ? err.message : $t.chatThread.errors.forkFailed
    } finally {
      applyChatStatus({ phase: '', message: '' })
    }
  }

  onMount(async () => {
    // Messages queued before this chat was last closed were waiting on a
    // turn this view did not see end; hold them until the user resumes.
    messageQueue.pause((sessionId ?? '').trim() || newChatQueueKey)
    void loadSlashSkills()
    void loadMentionSubagents()
    if (sessionId) {
      chatSessionId = sessionId
      chatMessages = [{ id: 'system-init', role: 'system', text: $t.chat.systemInit.session(sessionId.slice(0, 8)) }]
      try {
        await loadHistoryInto(sessionId)
        autoTitled = true
        void scrollToBottom()
      } catch { /* ignore */ }
      void resumeRunningTurn().then(async ({ attached, ended }) => {
        // Follow-ups queued in this view need the same completion handling
        // as turns submitted here, including a pending Send now request.
        if (attached) await afterTurn(!ended)
      })
    } else {
      chatMessages = [{ id: 'system-init', role: 'system', text: $t.chat.systemInit.tars }]
      void changes.load(null)
    }
    if (initialPrompt && !autoSend) {
      chatInput = initialPrompt
      tick().then(() => textareaEl?.focus())
    }

    // Refresh transcript when any background actor (cron, pulse auto-resume,
    // future agentruntime/chat events) touches the active session — and when
    // the SSE stream reconnects after a drop, since events emitted during the
    // gap were lost. Skip while a foreground stream is filling chatMessages.
    const refreshActiveSession = () => {
      const currentId = (chatSessionId || sessionId || '').trim()
      if (!currentId) return
      if (chatBusy) return
      void (async () => {
        try {
          await loadHistoryInto(currentId)
          void scrollToBottom()
        } catch { /* ignore */ }
      })()
      // A turn that ended while the stream was down recorded its cost then.
      void chatSession.refreshUsage()
    }

    stopEventStream = streamEvents(
      (event) => {
        if (!event.session_id) return
        const currentId = (chatSessionId || sessionId || '').trim()
        if (!currentId) return
        if (event.session_id.trim() !== currentId) return
        refreshActiveSession()
      },
      undefined,
      undefined,
      refreshActiveSession,
    )

    // Browsers may close the SSE connection or throttle timers when the tab is
    // hidden. On refocus, force a transcript reload so anything that arrived
    // while we weren't listening shows up.
    visibilityHandler = () => {
      if (document.visibilityState === 'visible') {
        refreshActiveSession()
      }
    }
    document.addEventListener('visibilitychange', visibilityHandler)
  })

  onDestroy(() => {
    // Only this panel stops listening: the turn itself runs on in the
    // server, and the next panel for the session attaches to it.
    abortController?.abort()
    stopEventStream?.()
    stopChatStatusTicker()
    if (visibilityHandler) {
      document.removeEventListener('visibilitychange', visibilityHandler)
      visibilityHandler = null
    }
  })
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="chat-panel" role="region" aria-label={$t.chatThread.panel.ariaLabel} ondragover={handleDragOver} ondragleave={handleDragLeave} ondrop={handleDrop}>
  {#if isDragging}
    <div class="drop-overlay">
      <div class="drop-label">{$t.chat.dropOverlay}</div>
    </div>
  {/if}
  <div class="chat-log" bind:this={chatLogEl} onscroll={handleScroll}>
    {#each chatMessages as msg}
      {#if msg.role === 'approval' && msg.approval}
        <ChatApprovalCard approval={msg.approval} onChange={updateApproval} />
      {:else}
        <ChatMessageItem
          message={msg}
          {artifacts}
          {onArtifactOpen}
          onCopy={copyMessageText}
          onForkMessage={handleForkMessage}
          streamingStatus={msg.id === streamingAssistantId ? streamingStatus : null}
          streaming={msg.id === liveAssistantId}
          toolBaseDir={toolBaseDirs(chatSession.activeSession, chatSession.cwd?.current)}
        />
      {/if}
      {#if turnCards.has(msg.id)}
        <TurnChangesCard turnId={turnCards.get(msg.id) ?? ''} />
      {/if}
    {/each}
  </div>
  {#if chatError}
    <div class="error-banner" style="margin-bottom: var(--space-3)">{chatError}</div>
  {/if}
  {#if changes.notes.length > 0}
    <div class="review-notes" role="list" aria-label={$t.changes.notes.chipsLabel}>
      {#each changes.notes as note (note.id)}
        <span class="review-note-chip" class:revert={note.kind === 'revert'} role="listitem">
          <span class="review-note-text" data-content title={noteChipText(note)}>{noteChipText(note)}</span>
          <button type="button" class="review-note-remove" aria-label={$t.changes.notes.remove} title={$t.changes.notes.remove} onclick={() => changes.removeNote(note.id)}>×</button>
        </span>
      {/each}
    </div>
  {/if}
  {#if attachedFiles.length > 0}
    <div class="chat-attachments">
      {#each attachedFiles as file, i}
        {@const preview = filePreviews.get(getPreviewKey(file))}
        <div class="attachment-card">
          {#if file.type.startsWith('image/') && preview}
            <img class="attachment-thumb" src={preview} alt={file.name} />
          {:else if preview && !preview.startsWith('blob:')}
            <pre class="attachment-text-preview">{preview}</pre>
          {:else}
            <span class="attachment-icon-lg">{file.type.startsWith('image/') ? '\ud83d\uddbc' : file.type === 'application/pdf' ? '\ud83d\udcc3' : '\ud83d\udcc4'}</span>
          {/if}
          <div class="attachment-info">
            <span class="attachment-name">{file.name}</span>
            <span class="attachment-size">{fmtSize(file.size)}</span>
          </div>
          <button class="attachment-remove" onclick={() => removeAttachment(i)}>&times;</button>
        </div>
      {/each}
    </div>
  {/if}
  {#if activeSelectedMentions.length > 0}
    <div class="chat-mentions">
      {#each activeSelectedMentions as mention, i}
        <button type="button" class="mention-chip" title={mention.root} onclick={() => removeSelectedMention(i)}>
          <span class="mention-kind">{mentionKindLabel(mention.kind)}</span>
          <span class="mention-label">{mention.token}</span>
          <span class="mention-remove">&times;</span>
        </button>
      {/each}
    </div>
  {/if}
  <ChatUnattendedApprovals sessionId={activeChatSessionId()} />
  {#if showPlanBar}
    <div class="plan-bar" role="group" aria-label={$t.permissionMode.planBar.title}>
      <div class="plan-bar-text">
        <strong>{$t.permissionMode.planBar.title}</strong>
        <span>{$t.permissionMode.planBar.hint}</span>
      </div>
      <div class="plan-bar-actions">
        <button type="button" class="btn btn-secondary btn-sm" onclick={() => void approvePlan('accept_edits')}>{$t.permissionMode.planBar.approveEdits}</button>
        <button type="button" class="btn btn-ghost btn-sm" onclick={() => void approvePlan('auto')}>{$t.permissionMode.planBar.approveAuto}</button>
      </div>
    </div>
  {/if}
  {#if pendingTierRecommendation}
    <div class="tier-recommendation-card" aria-label={$t.chat.tierRecommendation.ariaLabel}>
      <div class="tier-recommendation-copy">
        <span class={tierClass(pendingTierRecommendation.recommended_tier)}>{tierLabel(pendingTierRecommendation.recommended_tier)}</span>
        <div>
          <strong>{$t.chat.tierRecommendation.headline(tierLabel(pendingTierRecommendation.recommended_tier))}</strong>
          <p>{tierReasonLabel(pendingTierRecommendation)}</p>
        </div>
      </div>
      <div class="tier-recommendation-actions" aria-label={$t.chat.tierRecommendation.chooseTierAria}>
        <button type="button" class="btn btn-ghost btn-sm" onclick={() => continueWithTier('light')}>{$t.chat.tierRecommendation.tierLight}</button>
        <button type="button" class="btn btn-ghost btn-sm" onclick={() => continueWithTier('standard')}>{$t.chat.tierRecommendation.tierStandard}</button>
        <button type="button" class="btn btn-primary btn-sm" onclick={() => continueWithTier('heavy')}>{$t.chat.tierRecommendation.tierHeavy}</button>
      </div>
    </div>
  {/if}
  {#if queued.length > 0}
    <div class="message-queue" class:paused={queuePaused} aria-label={$t.messageQueue.title(queued.length)}>
      <div class="queue-header">
        <span class="queue-title">{$t.messageQueue.title(queued.length)}</span>
        {#if queuePaused}
          <span class="badge badge-warning" title={$t.messageQueue.pausedHint}>{$t.messageQueue.paused}</span>
          {#if !chatBusy}
            <button type="button" class="btn btn-ghost btn-sm" onclick={() => void resumeQueue()}>{$t.messageQueue.resume}</button>
          {/if}
        {:else}
          <span class="queue-hint">{$t.messageQueue.hint}</span>
        {/if}
        <button type="button" class="btn btn-ghost btn-sm queue-clear" onclick={() => messageQueue.clear(queueKey)}>{$t.messageQueue.clear}</button>
      </div>
      <ol class="queue-items">
        {#each queued as item (item.id)}
          <li class="queue-item">
            <span class="queue-text" title={item.text}>{item.text}</span>
            {#if item.files.length > 0}<span class="queue-files">{$t.messageQueue.files(item.files.length)}</span>{/if}
            <span class="queue-actions">
              <button type="button" class="btn btn-ghost btn-sm" title={$t.messageQueue.sendNowTitle} onclick={() => void sendQueuedNow(item.id)}>{$t.messageQueue.sendNow}</button>
              <button type="button" class="btn btn-ghost btn-sm" title={$t.messageQueue.editTitle} onclick={() => editQueued(item.id)}>{$t.messageQueue.edit}</button>
              <button type="button" class="btn btn-ghost btn-sm queue-remove" aria-label={$t.messageQueue.remove} title={$t.messageQueue.remove} onclick={() => messageQueue.remove(queueKey, item.id)}>×</button>
            </span>
          </li>
        {/each}
      </ol>
    </div>
  {/if}
  <form class="chat-form" onsubmit={(e) => { e.preventDefault(); void submitChat() }}>
    <div class="chat-input-row">
      <div class="chat-toolbar">
        <input
          type="file"
          multiple
          accept="image/*,.pdf,.txt,.md,.json,.csv,.yaml,.yml"
          bind:this={fileInputEl}
          onchange={handleFileSelect}
          class="file-input-hidden"
        />
        <button type="button" class="toolbar-btn" title={$t.chat.toolbar.attachFile} onclick={() => fileInputEl?.click()}>
          <span class="toolbar-icon">{'\ud83d\udcce'}</span>
        </button>
        <button type="button" class="toolbar-btn" title={$t.chat.toolbar.attachImage} onclick={() => { if (fileInputEl) { fileInputEl.accept = 'image/*'; fileInputEl.click(); fileInputEl.accept = 'image/*,.pdf,.txt,.md,.json,.csv,.yaml,.yml' } }}>
          <span class="toolbar-icon">{'\ud83d\uddbc'}</span>
        </button>
      </div>
      <div class="chat-input-wrap">
        <textarea
          bind:this={textareaEl}
          bind:value={chatInput}
          rows="2"
          placeholder={chatBusy ? $t.messageQueue.placeholderBusy : sessionId ? $t.chat.input.placeholderContinue : $t.chat.input.placeholderNew}
          oninput={handleChatInput}
          onclick={handleTextareaCursorChange}
          onkeyup={handleTextareaKeyup}
          onkeydown={handleKeydown}
          onpaste={handlePaste}
        ></textarea>
        {#if slashOpen}
          <SlashPopover
            candidates={slashCandidates}
            activeIndex={slashActiveIndex}
            onSelect={selectSlashCandidate}
            onExecute={(candidate) => void executeSlashCandidate(candidate)}
          />
        {/if}
        {#if mentionOpen}
          <div class="mention-menu">
            {#if mentionLoading}
              <div class="mention-empty">{$t.chat.mention.loading}</div>
            {:else if mentionCandidates.length === 0}
              <div class="mention-empty">{$t.chat.mention.noMatches}</div>
            {:else}
              {#each mentionCandidates as candidate, i}
                {#if i === 0 || mentionCandidates[i - 1]?.kind !== candidate.kind}
                  <div class="mention-section">{mentionSectionLabel(candidate.kind)}</div>
                {/if}
                <button
                  type="button"
                  class:active={i === mentionActiveIndex}
                  class="mention-option"
                  onmousedown={(e) => e.preventDefault()}
                  onclick={() => selectMention(candidate)}
                >
                  <span class="mention-option-kind">{mentionKindLabel(candidate.kind)}</span>
                  <span class="mention-option-main">{candidate.path}</span>
                  <span class="mention-option-root">{mentionOptionMeta(candidate)}</span>
                </button>
              {/each}
            {/if}
          </div>
        {/if}
      </div>
    </div>
    <div class="chat-form-actions">
      {#if chatBusy}
        {#if chatInput.trim()}
          <button type="submit" class="btn btn-secondary btn-sm queue-btn" title={$t.messageQueue.queueTitle}>{$t.messageQueue.queue}</button>
          <button type="button" class="btn btn-primary btn-sm send-now-btn" title={$t.messageQueue.composerSendNowTitle} onclick={() => void sendComposerNow()} data-testid="chat-send-now">{$t.messageQueue.sendNow}</button>
        {/if}
        <button type="button" class="btn btn-danger btn-sm" onclick={handleCancel}>{$t.chat.input.stop}</button>
      {:else}
        <button type="submit" class="btn btn-primary" disabled={!chatInput.trim()}>{$t.chat.input.send}</button>
      {/if}
    </div>
  </form>
</div>

<style>
  .chat-panel {
    display: flex;
    flex-direction: column;
    min-height: 0;
    flex: 1;
    position: relative;
  }

  .drop-overlay {
    position: absolute;
    inset: 0;
    z-index: 10;
    background: rgba(var(--primary-rgb), 0.08);
    border: 2px dashed var(--primary);
    border-radius: var(--radius-lg);
    display: flex;
    align-items: center;
    justify-content: center;
    pointer-events: none;
  }
  .drop-label {
    font-family: var(--font-display);
    font-size: var(--text-lg);
    font-weight: 500;
    color: var(--primary);
  }

  .review-notes {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-1);
    margin-bottom: var(--space-2);
  }

  .review-note-chip {
    display: inline-flex;
    align-items: center;
    gap: var(--space-1);
    max-width: 100%;
    border: 1px solid rgba(var(--primary-rgb), 0.35);
    border-radius: var(--radius-sm);
    background: rgba(var(--primary-rgb), 0.08);
    padding: 2px var(--space-2);
    font-family: var(--font-mono);
    font-size: var(--text-xs);
    color: var(--text-primary);
  }

  .review-note-chip.revert {
    border-color: var(--border-default);
    background: var(--surface-elevated);
    color: var(--text-secondary);
  }

  .review-note-text {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    max-width: 360px;
  }

  .review-note-remove {
    border: 0;
    background: transparent;
    color: var(--text-tertiary);
    cursor: pointer;
    padding: 0 2px;
  }

  .review-note-remove:hover {
    color: var(--text-primary);
  }

  .chat-log {
    display: grid;
    /* One column no wider than the log, so a long tool call or diff line
       truncates or scrolls inside its own box instead of the whole log. */
    grid-template-columns: minmax(0, 1fr);
    /* Keep short threads at the top; stretch would inflate each message. */
    align-content: start;
    gap: var(--space-2);
    flex: 1;
    overflow-y: auto;
    margin-bottom: var(--space-3);
    scroll-behavior: smooth;
    min-height: 0;
  }

  .tier-recommendation-card {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
    margin-bottom: var(--space-2);
    padding: var(--space-3);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    background: var(--surface-elevated);
  }

  .tier-recommendation-copy {
    display: flex;
    align-items: center;
    gap: var(--space-3);
    min-width: 0;
  }

  .tier-recommendation-copy strong {
    display: block;
    color: var(--text-primary);
    font-size: var(--text-sm);
  }

  .tier-recommendation-copy p {
    margin: 2px 0 0;
    color: var(--text-tertiary);
    font-size: var(--text-xs);
  }

  .tier-recommendation-actions {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    flex-shrink: 0;
  }

  .tier-pill {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    min-width: 68px;
    min-height: 28px;
    padding: 0 var(--space-2);
    border-radius: var(--radius-sm);
    border: 1px solid var(--border-subtle);
    font-family: var(--font-mono);
    font-size: var(--text-xs);
    text-transform: uppercase;
  }

  .tier-pill.heavy {
    color: var(--error);
    background: var(--error-muted);
  }

  .tier-pill.standard {
    color: var(--info);
    background: var(--info-muted);
  }

  .tier-pill.light {
    color: var(--success);
    background: var(--success-muted);
  }

  /* ── Attachments ─────────────────────────────── */
  .chat-attachments {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
    margin-bottom: var(--space-2);
  }

  .attachment-card {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    padding: var(--space-2);
    background: var(--surface-elevated);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    font-size: var(--text-xs);
    max-width: 240px;
    position: relative;
  }

  .attachment-thumb {
    width: 48px;
    height: 48px;
    object-fit: cover;
    border-radius: var(--radius-sm);
    flex-shrink: 0;
  }

  .attachment-text-preview {
    width: 48px;
    height: 48px;
    overflow: hidden;
    font-family: var(--font-mono);
    font-size: 7px;
    line-height: 1.3;
    color: var(--text-ghost);
    background: var(--surface-base);
    border-radius: var(--radius-sm);
    padding: 2px 3px;
    flex-shrink: 0;
    white-space: pre;
    margin: 0;
  }

  .attachment-icon-lg {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 48px;
    height: 48px;
    font-size: 24px;
    background: var(--surface-base);
    border-radius: var(--radius-sm);
    flex-shrink: 0;
  }

  .attachment-info {
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-width: 0;
  }
  .attachment-name {
    color: var(--text-primary);
    max-width: 140px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    font-weight: 500;
  }
  .attachment-size { color: var(--text-ghost); }
  .attachment-remove {
    position: absolute;
    top: 2px;
    right: 2px;
    background: var(--surface-base);
    border: 1px solid var(--border-subtle);
    border-radius: 50%;
    color: var(--text-ghost);
    cursor: pointer;
    font-size: 12px;
    width: 18px;
    height: 18px;
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 0;
    line-height: 1;
    opacity: 0;
    transition: opacity var(--duration-fast);
  }
  .attachment-card:hover .attachment-remove { opacity: 1; }
  .attachment-remove:hover { color: var(--error); border-color: var(--error); }

  .chat-mentions {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
    margin-bottom: var(--space-2);
  }

  .mention-chip {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    max-width: 260px;
    min-height: 26px;
    padding: 3px 8px;
    border: 1px solid rgba(96, 165, 250, 0.35);
    border-radius: var(--radius-sm);
    background: rgba(96, 165, 250, 0.08);
    color: var(--text-primary);
    cursor: pointer;
    font-size: var(--text-xs);
  }

  .mention-kind,
  .mention-option-kind {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--text-ghost);
  }

  .mention-label {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--font-mono);
  }

  .mention-remove {
    color: var(--text-ghost);
  }

  /* ── Form ───────────────────────────────────── */
  .chat-form {
    display: grid;
    gap: var(--space-2);
  }

  .chat-input-row {
    display: flex;
    gap: var(--space-2);
    align-items: flex-start;
  }

  .chat-input-row textarea {
    flex: 1;
  }

  .chat-input-wrap {
    position: relative;
    flex: 1;
    min-width: 0;
  }

  .chat-input-wrap textarea {
    width: 100%;
  }

  .mention-menu {
    position: absolute;
    left: 0;
    right: 0;
    bottom: calc(100% + 6px);
    z-index: 20;
    max-height: 240px;
    overflow-y: auto;
    padding: 4px;
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md);
    background: var(--surface-elevated);
    box-shadow: var(--shadow-lg);
  }

  .mention-section {
    padding: 5px 8px 3px;
    color: var(--text-ghost);
    font-family: var(--font-mono);
    font-size: 10px;
    text-transform: uppercase;
  }

  .mention-option {
    display: grid;
    grid-template-columns: 44px minmax(0, 1fr) auto;
    align-items: center;
    gap: var(--space-2);
    width: 100%;
    min-height: 30px;
    padding: 4px 8px;
    border: 0;
    border-radius: var(--radius-sm);
    background: transparent;
    color: var(--text-secondary);
    cursor: pointer;
    text-align: left;
  }

  .mention-option:hover,
  .mention-option.active {
    background: rgba(var(--primary-rgb), 0.12);
    color: var(--text-primary);
  }

  .mention-option-main {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--font-mono);
    font-size: var(--text-xs);
  }

  .mention-option-root,
  .mention-empty {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--text-ghost);
  }

  .mention-option-root {
    max-width: 220px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .mention-empty {
    padding: 8px;
  }

  .chat-toolbar {
    display: flex;
    flex-direction: column;
    gap: 2px;
    flex-shrink: 0;
    padding-top: 4px;
  }

  .toolbar-btn {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 28px;
    height: 28px;
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-sm);
    background: transparent;
    cursor: pointer;
    transition: all var(--duration-fast) var(--ease-out);
  }
  .toolbar-btn:hover {
    background: var(--surface-elevated);
    border-color: var(--border-default);
  }

  .toolbar-icon { font-size: 14px; }

  .chat-form-actions {
    display: flex;
    align-items: center;
    gap: var(--space-2);
  }

  /* Follow-up queue above the composer (#971). */
  .message-queue {
    display: grid;
    gap: var(--space-1);
    margin-bottom: var(--space-2);
    padding: var(--space-2) var(--space-3);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    background: var(--surface);
  }

  .message-queue.paused {
    border-color: var(--warning);
  }

  .queue-header {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    font-size: var(--text-xs);
  }

  .queue-title {
    font-family: var(--font-mono);
    color: var(--text-secondary);
  }

  .queue-hint {
    color: var(--text-tertiary);
  }

  .queue-clear {
    margin-left: auto;
  }

  .queue-items {
    display: grid;
    gap: 2px;
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .queue-item {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    min-width: 0;
    font-size: var(--text-sm);
  }

  .queue-text {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--text-primary);
  }

  .queue-files {
    font-family: var(--font-mono);
    font-size: var(--text-xs);
    color: var(--text-tertiary);
  }

  .queue-actions {
    display: flex;
    flex-shrink: 0;
    gap: 2px;
  }

  /* Plan mode approval bar above the composer (#970). */
  .plan-bar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
    margin-bottom: var(--space-2);
    padding: var(--space-2) var(--space-3);
    border: 1px solid var(--info);
    border-radius: var(--radius-md);
    background: var(--info-muted);
    font-size: var(--text-sm);
  }

  .plan-bar-text {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
    min-width: 0;
    color: var(--text-secondary);
  }

  .plan-bar-text strong {
    color: var(--info);
    font-weight: 600;
  }

  .plan-bar-actions {
    display: flex;
    flex-shrink: 0;
    gap: var(--space-1);
  }

  .file-input-hidden {
    position: absolute;
    width: 0;
    height: 0;
    opacity: 0;
    overflow: hidden;
  }
</style>

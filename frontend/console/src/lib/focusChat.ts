// Focus chats on the desk (docs/plans/focus-chat W1–W3, W7): pure helpers
// the board, the new chat sheet and the chat screen share, tested under
// Node. The server decides everything a chat is (unread, the last message,
// its permission mode); these only order, label and fold it.
import type { FocusChat } from './api/focusChats.ts'
import type { ChatMessage } from './chatMessages.ts'
import { APIRequestError } from './api/client.ts'
import type { FocusListItem, SessionMessage } from './types.ts'

// chatRows orders the board's chats: the newest change first. Archived
// chats are listed apart (GET /v1/focus/chats?archived=1) and folded.
export function chatRows(chats: readonly FocusChat[]): FocusChat[] {
  return chats.filter((c) => !c.archived).sort((a, b) => b.updated_at.localeCompare(a.updated_at) || a.session_id.localeCompare(b.session_id))
}

// unreadCount is how many chats carry a reply the person has not seen.
export function unreadCount(chats: readonly FocusChat[]): number {
  return chats.filter((c) => c.unread).length
}

// folderName is the folder's last part, the badge a row shows.
export function folderName(cwd: string): string {
  const parts = cwd.replace(/[\\/]+$/, '').split(/[\\/]/)
  return parts.at(-1) || cwd
}

// chatEngine is the tier badge: shown only when the chat is pinned to a
// tier other than the chat tier every other chat runs on.
export function chatEngine(chat: Pick<FocusChat, 'tier'>, chatTier: string): string {
  const tier = (chat.tier ?? '').trim()
  return tier && tier !== chatTier.trim() ? tier : ''
}

export type ChatBadges = { folder: string; edit: boolean; engine: string; tasks: number }

export function chatBadges(chat: FocusChat, chatTier: string): ChatBadges {
  return { folder: folderName(chat.cwd), edit: chat.edit, engine: chatEngine(chat, chatTier), tasks: chat.task_count }
}

// chatTierChoices are the tiers a new chat may pin, the chat tier first so
// it is the default. Tiers that failed to resolve are left out.
export type ChatTierOption = { name: string; provider_alias?: string; model?: string; error?: string }

export function chatTierChoices(options: readonly ChatTierOption[], chatTier: string): ChatTierOption[] {
  const usable = options.filter((o) => o.name && !o.error)
  const first = usable.find((o) => o.name === chatTier)
  return first ? [first, ...usable.filter((o) => o !== first)] : usable
}

// createTier is the tier the create request sends: none when the chat tier
// is picked, so a chat on the default follows it if the default changes.
export function createTier(picked: string, chatTier: string): string | undefined {
  const tier = picked.trim()
  return tier && tier !== chatTier.trim() ? tier : undefined
}

// plainApprovals takes "always allow in this folder" off every permission
// card: a chat is a light place, and an allow that outlives it belongs to a
// task's settings (W3 ④). The card then offers once, this chat, deny.
export function plainApprovals(messages: ChatMessage[]): ChatMessage[] {
  if (!messages.some((m) => m.approval?.alwaysDir)) return messages
  return messages.map((m) => (m.approval?.alwaysDir ? { ...m, approval: { ...m.approval, alwaysDir: undefined } } : m))
}

// refusedBusy says a send was refused because a turn already holds the
// chat (409): the message waits in the queue, with one line saying so.
export function refusedBusy(err: unknown): boolean {
  return err instanceof APIRequestError && err.status === 409
}

// takeQueued sends what was typed while a turn ran, all of it as one
// message once the turn ends (ADR §3.1 "after this turn").
export function takeQueued(queue: readonly string[]): { message: string; rest: string[] } {
  const parts = queue.map((q) => q.trim()).filter(Boolean)
  return { message: parts.join('\n\n'), rest: [] }
}

// "Make a task" (W4): the server asks the chat, in one turn of its own, to
// write the task as a <focus-task-draft> block. That turn's message is the
// server's, not the person's, so the feed shows one line in its place, and
// the reply's block reads as the goal it drafted.
export const TASK_DRAFT_LEAD = 'Turn what this conversation has settled into one task for a focus pipeline.'

const draftBlock = /<focus-task-draft>\s*([\s\S]*?)\s*<\/focus-task-draft>/g

// draftGoal is the goal of the last draft block in a reply, or ''.
export function draftGoal(text: string): string {
  let goal = ''
  for (const m of text.matchAll(draftBlock)) {
    try {
      const body = m[1].replace(/^```(?:json)?/, '').replace(/```$/, '').trim()
      const parsed = JSON.parse(body) as { goal?: unknown }
      goal = typeof parsed.goal === 'string' ? parsed.goal.trim() : ''
    } catch {
      goal = ''
    }
  }
  return goal
}

export type TaskDraftLabels = { asked: string; drafted: (goal: string) => string }

function foldDraftText(role: string, text: string, labels: TaskDraftLabels): string {
  if (role === 'user' && text.startsWith(TASK_DRAFT_LEAD)) return labels.asked
  if (role === 'assistant' && text.includes('<focus-task-draft>')) {
    const goal = draftGoal(text)
    const rest = text.replace(draftBlock, '').trim()
    return [rest, goal ? labels.drafted(goal) : ''].filter(Boolean).join('\n\n')
  }
  return text
}

// foldTaskDrafts folds the feed's messages (a turn streaming in);
// foldDraftHistory the transcript before historyMessages strips the
// <focus-…> blocks it cannot read.
export function foldTaskDrafts(messages: readonly ChatMessage[], labels: TaskDraftLabels): ChatMessage[] {
  return messages.map((m) => {
    const text = foldDraftText(m.role, m.text, labels)
    return text === m.text ? m : { ...m, text }
  })
}

export function foldDraftHistory(history: readonly SessionMessage[], labels: TaskDraftLabels): SessionMessage[] {
  return history.map((m) => {
    const content = foldDraftText(m.role, m.content ?? '', labels)
    return content === (m.content ?? '') ? m : { ...m, content }
  })
}

// A task made from the chat, as its card shows it (C6): drawn from the
// chat's tasks[] and the pipeline list, never from the transcript.
export type ChatTaskStatus = 'running' | 'waiting' | 'blocked' | 'stopped' | 'finished' | 'merged' | 'gone'
export type ChatTaskCard = {
  sessionId: string
  title: string
  stage: FocusListItem['current'] | ''
  stageLabel: string
  template?: string
  status: ChatTaskStatus
  pr?: number
}

export function chatTaskCards(chat: Pick<FocusChat, 'tasks'>, pipelines: readonly FocusListItem[]): ChatTaskCard[] {
  return (chat.tasks ?? []).map((task) => {
    const item = pipelines.find((p) => p.session_id === task.pipeline_session_id)
    if (!item) return { sessionId: task.pipeline_session_id, title: '', stage: '', stageLabel: '', status: 'gone' as const }
    return {
      sessionId: item.session_id,
      title: item.title || item.goal,
      stage: item.current,
      stageLabel: item.current_label ?? '',
      template: item.template,
      status: chatTaskStatus(item),
      ...(item.pr?.number ? { pr: item.pr.number } : {}),
    }
  })
}

function chatTaskStatus(item: FocusListItem): ChatTaskStatus {
  if (item.phase === 'finished') return item.pr?.state?.toUpperCase() === 'MERGED' ? 'merged' : 'finished'
  if (item.phase === 'stopped') return 'stopped'
  if (item.phase === 'blocked' || item.critical) return 'blocked'
  if (item.open_gate || (item.waiting?.cards ?? 0) > 0 || item.needs_input > 0) return 'waiting'
  return 'running'
}

// The New task sheet opened from a chat: its folder and the drafted task.
export type FocusTaskFromChat = { sessionId: string; title: string; cwd: string; goal: string; background: string; fallback: boolean }

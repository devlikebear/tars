// The two-column focus board (docs/plans/focus-main/phase-4b-board-layout.md,
// shown only with focus.main_enabled): which tasks get a card, what a card
// is called, which task the right column shows, what the folded line
// counts, and the board conversation — the board chat's transcript and this
// tab's rule answers merged by time. Pure functions, no model, no store.
import type { Board, BoardRow } from './focusBoard.ts'
import { waitingOnYou } from './focusCritical.ts'
import { stripFocusBlocks } from './focus.ts'
import type { BoardDraft, BoardIntent } from './focusMain.ts'
import { BOARD_LAST_KEY, readBoardLast } from './focusMain.ts'
import type { FocusListItem, FocusQueue, SessionMessage } from './types.ts'

const titleRunes = 120

// cardTitle is a task's name on its card: the session title, else the
// goal's first line, with markdown taken off either — the server titles a
// task with its goal's first line as written, and a goal pasted from an
// issue starts "# Title"; a card must never show the "#".
export function cardTitle(item: FocusListItem): string {
  const title = plainLine(item.title ?? '')
  if (title) return clip(title)
  const line = (item.goal ?? '').split('\n').map((l) => l.trim()).find((l) => l.length > 0) ?? ''
  return clip(plainLine(line))
}

function plainLine(line: string): string {
  return line
    .trim()
    .replace(/^#+\s*/, '')
    .replace(/^>\s*/, '')
    .replace(/^(?:[-*+]|\d+[.)])\s+(?:\[[ xX]\]\s+)?/, '')
    .replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/\*\*|__|`/g, '')
    // *em* and _em_, only around a word (snake_case and 2 * 3 stay).
    .replace(/(^|[\s(])[*_](\S(?:[^*_]*\S)?)[*_](?=$|[\s.,;:!?)])/g, '$1$2')
    .trim()
}

function clip(text: string): string {
  const runes = [...text]
  return runes.length > titleRunes ? runes.slice(0, titleRunes - 1).join('').trimEnd() + '…' : text
}

// activeCards are the unfinished tasks, one card each, in the board's
// group order: what waits on the person first.
export function activeCards(board: Board): BoardRow[] {
  return [...board.waiting, ...board.running, ...board.facts, ...board.working, ...board.stopped]
}

// criticalStack is every task held at a critical stop, the longest wait
// first: the right column shows them all, whatever is selected.
export function criticalStack(items: FocusListItem[]): FocusListItem[] {
  return waitingOnYou(items)
}

// pickSelected is the task the right column shows: the one the person
// picked while it still has a card, else the first card.
export function pickSelected(cards: BoardRow[], remembered: string): string {
  if (remembered && cards.some((r) => r.item.session_id === remembered)) return remembered
  return cards[0]?.item.session_id ?? ''
}

// queueCount is what the fold line counts for the queue: tasks waiting to
// start and those that failed to (a person retries or removes them).
export function queueCount(queue: FocusQueue | null | undefined): number {
  return queue ? queue.entries.filter((e) => e.state === 'queued' || e.state === 'failed').length : 0
}

// foldLine is what the one folded line counts.
export function foldLine(board: Board, chats: number, queueWaiting: number): { done: number; earlier: number; chats: number; queue: number } {
  return { done: board.done.length, earlier: board.earlier.length, chats, queue: queueWaiting }
}

// BoardExchange is one line this tab answered by rule (status, control, a
// task draft, or the "which is it" choice): kept in the tab, never sent.
export type BoardExchange = {
  at: string
  line: string
  intent: BoardIntent
  tasks?: string[]
  draft?: BoardDraft
  // A question that could not be sent: the line stays in the thread with
  // why.
  error?: string
}

export const BOARD_LOG_KEY = 'tars.focus.main.log'
const logMax = 10
const intents: BoardIntent[] = ['control', 'status', 'task', 'question', 'ambiguous']

type KeyValueStore = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>

function validExchange(v: unknown): v is BoardExchange {
  const x = v as BoardExchange
  if (!x || typeof x.line !== 'string' || typeof x.at !== 'string' || !intents.includes(x.intent)) return false
  if (x.error !== undefined && typeof x.error !== 'string') return false
  if (x.draft && (typeof x.draft.goal !== 'string' || typeof x.draft.requestId !== 'string' || !Array.isArray(x.draft.candidates))) return false
  return true
}

// readBoardLog reads the tab's rule answers. A tab from before the thread
// kept only its last exchange: that one becomes the first entry, unless it
// was a question, which the board chat's transcript already holds.
export function readBoardLog(store: KeyValueStore | null | undefined): BoardExchange[] {
  try {
    const raw = store?.getItem(BOARD_LOG_KEY)
    if (raw != null) {
      const v = JSON.parse(raw) as unknown
      return Array.isArray(v) ? v.filter(validExchange).slice(-logMax) : []
    }
  } catch {
    return []
  }
  const last = readBoardLast(store)
  if (!last || last.intent === 'question') return []
  return [{ at: '', line: last.line, intent: last.intent, tasks: last.tasks, draft: last.draft }]
}

// writeBoardLog keeps the tab's last ten rule answers.
export function writeBoardLog(store: KeyValueStore | null | undefined, log: BoardExchange[]) {
  try {
    store?.setItem(BOARD_LOG_KEY, JSON.stringify(log.slice(-logMax)))
  } catch {
    // Not kept: a reload shows the board chat's transcript alone.
  }
}

// ThreadEntry is one exchange in the board conversation: a rule answer, or
// a line the person asked the board chat with the answers that followed it.
export type ThreadEntry =
  | { kind: 'rule'; at: string; exchange: BoardExchange }
  | { kind: 'chat'; at: string; id: string; line: string; answer: string }

// boardThread merges the tab's rule answers with the board chat's
// transcript by time and keeps the newest `limit` exchanges; hidden is how
// many older ones were left out.
export function boardThread(log: BoardExchange[], history: SessionMessage[], limit: number): { entries: ThreadEntry[]; hidden: number } {
  const chat: ThreadEntry[] = []
  let open: Extract<ThreadEntry, { kind: 'chat' }> | null = null
  for (const m of history) {
    if (m.role === 'user') {
      open = { kind: 'chat', at: m.timestamp, id: m.id, line: stripFocusBlocks(m.content).trim(), answer: '' }
      chat.push(open)
    } else if (m.role === 'assistant' && open) {
      const text = stripFocusBlocks(m.content).trim()
      if (text) open.answer = open.answer ? `${open.answer}\n\n${text}` : text
    }
  }
  const rules: ThreadEntry[] = log.map((exchange) => ({ kind: 'rule', at: exchange.at, exchange }))
  const all = [...chat.filter((e) => e.kind === 'chat' && e.line), ...rules].sort((a, b) => (a.at < b.at ? -1 : a.at > b.at ? 1 : 0))
  const keep = Math.max(0, limit)
  const hidden = Math.max(0, all.length - keep)
  return { entries: all.slice(hidden), hidden }
}

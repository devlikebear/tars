// The focus board (docs/plans/focus-first W1): the tasks grouped by what
// they wait on. Every group is decided from facts the desk sent — the list
// item's phase, critical stop, waiting gate and cards, current stage and
// pull request, and /v1/chat/activity's running turns and approvals —
// never from a guess on the screen. The console's board and the phone's
// Tasks tab use the same function.
import type { FocusListItem } from './types.ts'

// The part of /v1/chat/activity the board reads.
export type BoardActivity = {
  running?: { session_id: string }[]
  pending_approvals?: { session_id: string }[]
  queued_approvals?: { session_id: string }[]
}

export type BoardGroup = 'waiting' | 'running' | 'facts' | 'working' | 'stopped' | 'done' | 'earlier'

export const boardGroupOrder: BoardGroup[] = ['waiting', 'running', 'facts', 'working', 'stopped', 'done', 'earlier']

export type BoardRow = {
  item: FocusListItem
  group: BoardGroup
  // A turn runs on the task's session or its Q&A session.
  running: boolean
  // Tool calls waiting for an answer: a live turn's questions and an
  // unattended run's queued calls.
  approvals: number
}

export type Board = Record<BoardGroup, BoardRow[]>

// Stages where a task waits on GitHub (CI, reviewers, a merge) rather than
// on a turn: the pipeline's fixed stage ids.
const githubStages = new Set(['pr', 'pr_review', 'merge'])

function sameLocalDay(at: string, now: Date): boolean {
  const d = new Date(at)
  if (Number.isNaN(d.getTime())) return false
  return d.getFullYear() === now.getFullYear() && d.getMonth() === now.getMonth() && d.getDate() === now.getDate()
}

function count(list: { session_id: string }[] | undefined, ids: Set<string>): number {
  return (list ?? []).filter((x) => ids.has(x.session_id)).length
}

// boardRow places one task. Order matters: a critical stop or a question
// for the person comes first whatever else is true; a finished task is
// done even if a stray turn still reports.
export function boardRow(item: FocusListItem, activity: BoardActivity | null | undefined, now: Date): BoardRow {
  const ids = new Set([item.session_id, item.qa_session_id ?? ''].filter(Boolean))
  const running = count(activity?.running, ids) > 0
  const approvals = count(activity?.pending_approvals, ids) + count(activity?.queued_approvals, ids)
  const phase = item.phase ?? 'active'
  // Goal mode answers gates and cards itself (focuspipeline.WaitingOf
  // already says nothing waits then); without it they wait on the person.
  const asks = !item.goal_mode && (!!item.waiting?.gate || (item.waiting?.cards ?? 0) > 0)
  let group: BoardGroup
  if (phase === 'finished') group = sameLocalDay(item.updated_at, now) ? 'done' : 'earlier'
  else if (item.critical || approvals > 0 || asks) group = 'waiting'
  else if (running) group = 'running'
  else if (phase === 'stopped') group = 'stopped'
  else if (githubStages.has(item.current) && !item.open_gate) group = 'facts'
  else group = 'working'
  return { item, group, running, approvals }
}

// focusBoard groups every task. Waiting tasks come oldest stop first (the
// longest wait leads); every other group newest change first.
export function focusBoard(items: FocusListItem[], activity: BoardActivity | null | undefined, now: Date): Board {
  const board = Object.fromEntries(boardGroupOrder.map((g) => [g, [] as BoardRow[]])) as Board
  for (const item of items) {
    const row = boardRow(item, activity, now)
    board[row.group].push(row)
  }
  const newest = (a: BoardRow, b: BoardRow) => (a.item.updated_at < b.item.updated_at ? 1 : a.item.updated_at > b.item.updated_at ? -1 : 0)
  const waitedSince = (r: BoardRow) => r.item.critical?.at ?? r.item.updated_at
  for (const g of boardGroupOrder) board[g].sort(newest)
  board.waiting.sort((a, b) => (waitedSince(a) < waitedSince(b) ? -1 : waitedSince(a) > waitedSince(b) ? 1 : 0))
  return board
}

// boardSummary is the board's one header line: running, waiting on the
// person, finished today.
export function boardSummary(board: Board): { running: number; waiting: number; done: number } {
  return { running: board.running.length, waiting: board.waiting.length, done: board.done.length }
}

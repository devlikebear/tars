// The phone's Tasks tab (focus-first phase 2, W10): every focus task on
// every paired desktop that answers, in the console board's groups
// (lib/focusBoard). Each desk's rows are placed by its own list and its own
// /v1/chat/activity, so a task is never grouped by another desk's facts;
// the groups are then merged, with the same order rules as the board.
import { boardGroupOrder, boardRow, type BoardActivity, type BoardGroup, type BoardRow } from '../focusBoard.ts'
import type { FocusListItem } from '../types.ts'

export type DeskTasks = {
  desktopID: string
  desktopName: string
  items: FocusListItem[]
  activity: BoardActivity | null
}

export type PhoneTask = BoardRow & { desktopID: string; desktopName: string }

export type TaskSection = { group: BoardGroup; tasks: PhoneTask[] }

// phoneTaskKey tells two desks' tasks apart: session ids are per desk.
export function phoneTaskKey(t: Pick<PhoneTask, 'desktopID' | 'item'>): string {
  return `${t.desktopID}\n${t.item.session_id}`
}

// phoneTasks places every task of every desk.
export function phoneTasks(desks: DeskTasks[], now: Date): PhoneTask[] {
  return desks.flatMap((d) => d.items.map((item) => ({ ...boardRow(item, d.activity, now), desktopID: d.desktopID, desktopName: d.desktopName })))
}

const newestFirst = (a: PhoneTask, b: PhoneTask) => (a.item.updated_at < b.item.updated_at ? 1 : a.item.updated_at > b.item.updated_at ? -1 : 0)
const waitedSince = (t: PhoneTask) => t.item.critical?.at ?? t.item.updated_at

// taskSections groups the tasks in the board's order, leaving out empty
// groups and, unless asked, the tasks finished on an earlier day.
export function taskSections(tasks: PhoneTask[], withEarlier = false): TaskSection[] {
  return boardGroupOrder
    .filter((g) => g !== 'earlier' || withEarlier)
    .map((group) => {
      const list = tasks.filter((t) => t.group === group).sort(newestFirst)
      // The longest wait leads, as on the desk's board.
      if (group === 'waiting') list.sort((a, b) => (waitedSince(a) < waitedSince(b) ? -1 : waitedSince(a) > waitedSince(b) ? 1 : 0))
      return { group, tasks: list }
    })
    .filter((s) => s.tasks.length > 0)
}

// tasksWaiting counts what waits on the person: the tab's badge.
export function tasksWaiting(tasks: PhoneTask[]): number {
  return tasks.filter((t) => t.group === 'waiting').length
}

// The phone's focus tasks as runes state (focus-first phase 2, W10): every
// desktop that answers is asked for its pipelines and its running turns and
// waiting tool calls, and a critical stop is answered on the desk that holds
// it. The network comes in through the constructor so tests run it under
// Node.
import { APIRequestError } from '../api/client.ts'
import type { FocusBoardActivity, TaskAPI } from './taskApi.ts'
import { targetOf, type PairedDesktop } from './desktops.ts'
import { phoneTasks, type DeskTasks, type PhoneTask } from './tasks.ts'
import type { FocusCriticalAction } from '../types.ts'

// Why answering a critical stop did not go through.
//   gone    — answered meanwhile (409): the list is read again
//   old     — the desk is too old to take the answer from a phone (403)
//   unpaired, unreachable, failed
export type CriticalFailure = 'gone' | 'old' | 'unpaired' | 'unreachable' | 'failed'

export class TaskStore {
  byDesk = $state<Record<string, DeskTasks>>({})
  // Desktops that answer their health check but not the task list.
  failed = $state<string[]>([])
  loaded = $state(false)
  now = $state(new Date())
  // The task being answered (its key), and the last failure per task key.
  answering = $state('')
  failures = $state<Record<string, CriticalFailure>>({})

  tasks = $derived<PhoneTask[]>(phoneTasks(Object.values(this.byDesk), this.now))

  #api: TaskAPI
  #clock: () => Date
  #reads = new Map<string, number>()
  #seq = 0

  constructor(deps: { api: TaskAPI; now?: () => Date }) {
    this.#api = deps.api
    this.#clock = deps.now ?? (() => new Date())
  }

  // refresh reads every desktop given (the ones that answer now); a desk
  // left out leaves the list.
  async refresh(online: PairedDesktop[]): Promise<void> {
    const ids = new Set(online.map((d) => d.id))
    this.byDesk = Object.fromEntries(Object.entries(this.byDesk).filter(([id]) => ids.has(id)))
    this.failed = this.failed.filter((id) => ids.has(id))
    try {
      await Promise.all(online.map((d) => this.refreshDesktop(d)))
    } finally {
      this.loaded = true
    }
  }

  // refreshDesktop reads one desktop again; an older read answering late is
  // dropped.
  async refreshDesktop(desktop: PairedDesktop): Promise<void> {
    const seq = ++this.#seq
    this.#reads.set(desktop.id, seq)
    const target = targetOf(desktop)
    try {
      const [items, activity] = await Promise.all([
        this.#api.pipelines(target),
        // Activity only adds "running" and tool calls: a desk that cannot
        // answer it still lists its tasks.
        this.#api.activity(target).catch((): FocusBoardActivity | null => null),
      ])
      if (this.#reads.get(desktop.id) !== seq) return
      this.byDesk = { ...this.byDesk, [desktop.id]: { desktopID: desktop.id, desktopName: desktop.name, items, activity } }
      this.failed = this.failed.filter((id) => id !== desktop.id)
    } catch {
      if (this.#reads.get(desktop.id) !== seq) return
      const { [desktop.id]: _gone, ...rest } = this.byDesk
      this.byDesk = rest
      if (!this.failed.includes(desktop.id)) this.failed = [...this.failed, desktop.id]
    } finally {
      this.now = this.#clock()
    }
  }

  // answer answers the critical stop a task is held at, then reads its
  // desk again.
  async answer(desktop: PairedDesktop, sessionID: string, action: FocusCriticalAction, note?: string): Promise<boolean> {
    const key = `${desktop.id}\n${sessionID}`
    if (this.answering) return false
    this.answering = key
    const { [key]: _old, ...rest } = this.failures
    this.failures = rest
    try {
      await this.#api.critical(targetOf(desktop), sessionID, action, note)
      return true
    } catch (err) {
      this.failures = { ...this.failures, [key]: criticalFailureOf(err) }
      return false
    } finally {
      this.answering = ''
      await this.refreshDesktop(desktop)
    }
  }
}

export function criticalFailureOf(err: unknown): CriticalFailure {
  if (!(err instanceof APIRequestError)) return 'unreachable'
  if (err.status === 409) return 'gone'
  if (err.status === 403) return 'old'
  if (err.status === 401) return 'unpaired'
  return 'failed'
}

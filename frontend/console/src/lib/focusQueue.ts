// The focus task queue on the board (focus-first phase 6, W1 ④). What
// starts and when is the server's (internal/tarsserver/focus_queue.go,
// from the pipelines' facts); these helpers only read its answer.
import type { FocusQueue, FocusQueueItem } from './types.ts'

// freeSlots is how many running slots a new task would find free now: none
// while tasks wait ahead of it, wait for a slot, or rest on a usage limit
// (the server opens nothing new then).
export function freeSlots(queue: FocusQueue | null | undefined): number {
  if (!queue || queue.resting_limit) return 0
  if (queue.entries.some((e) => e.state === 'queued')) return 0
  return Math.max(0, queue.max_running - queue.running - queue.waiting_slot)
}

// queuedEntries are the tasks still waiting, in order; failedEntries those
// that could not start.
export function queuedEntries(queue: FocusQueue | null | undefined): FocusQueueItem[] {
  return (queue?.entries ?? []).filter((e) => e.state === 'queued').sort((a, b) => (a.position ?? 0) - (b.position ?? 0))
}

export function failedEntries(queue: FocusQueue | null | undefined): FocusQueueItem[] {
  return (queue?.entries ?? []).filter((e) => e.state === 'failed')
}

// movedPosition is where a queued task goes one step up or down, or null
// when it is already at that end.
export function movedPosition(entry: FocusQueueItem, count: number, direction: 'up' | 'down'): number | null {
  const at = entry.position ?? 0
  if (at < 1) return null
  const to = direction === 'up' ? at - 1 : at + 1
  return to < 1 || to > count ? null : to
}

// showQueue says whether the board shows the queue at all: something is
// queued, failed, or a task the queue started holds or waits for a slot.
export function showQueue(queue: FocusQueue | null | undefined): boolean {
  return !!queue && (queue.entries.length > 0 || queue.running > 0 || queue.waiting_slot > 0)
}

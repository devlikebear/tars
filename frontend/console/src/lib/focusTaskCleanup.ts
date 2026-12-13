// Archiving and deleting a focus task (FocusTaskCleanup.svelte). The server
// decides what is removed and what is kept (focuspipeline/cleanup.go); the
// screen only lets the person untick items and confirm a forced stop.
import type { FocusCleanupItem, FocusCleanupPlan, FocusCleanupResult } from './types'

// selectable says the person may tick or untick the item: the server would
// remove it. A kept item (skip) only shows why.
export function selectable(item: FocusCleanupItem): boolean {
  return !item.skip
}

// initialSelection is every item the server would remove.
export function initialSelection(plan: FocusCleanupPlan): Set<string> {
  return new Set(plan.items.filter(selectable).map((it) => it.id))
}

// leaveOut is what the request names: the removable items left unticked.
export function leaveOut(plan: FocusCleanupPlan, selected: Set<string>): string[] {
  return plan.items.filter((it) => selectable(it) && !selected.has(it.id)).map((it) => it.id)
}

// canConfirm: a task still working needs the person's tick to stop it.
export function canConfirm(plan: FocusCleanupPlan | null, force: boolean): boolean {
  return !!plan && (!plan.needs_force || force)
}

// planFromConflict reads the current plan a 409 carries (plan_changed,
// needs_force), or null.
export function planFromConflict(payload: unknown): FocusCleanupPlan | null {
  if (!payload || typeof payload !== 'object') return null
  const plan = (payload as { plan?: unknown }).plan
  if (!plan || typeof plan !== 'object' || typeof (plan as FocusCleanupPlan).token !== 'string') return null
  return plan as FocusCleanupPlan
}

// failedCount is how many items the server could not remove.
export function failedCount(results: FocusCleanupResult[] | undefined): number {
  return (results ?? []).filter((r) => r.status !== 'done').length
}

// The plan stage's "Memory: N notes used" line (focus-first §8 phase 4):
// how many development memories the server put on the pipeline's first
// turn, and each one as a line. The server decides which; the console only
// shows what it recorded.
import type { FocusMemoryItem, FocusPipeline } from './types.ts'

export type FocusMemoryStrings = {
  sessions: (n: number) => string
  repos: (n: number) => string
  last: (date: string) => string
}

// memoryUsedCount is the number of memories recorded on the pipeline, 0
// when none (the line is not shown).
export function memoryUsedCount(pipeline: Pick<FocusPipeline, 'memory_used'> | null | undefined): number {
  return pipeline?.memory_used?.length ?? 0
}

// isDeveloperMemory is a developer memory (L3): its count is repositories.
export function isDeveloperMemory(item: Pick<FocusMemoryItem, 'id'>): boolean {
  return item.id.startsWith('d_')
}

// memoryItemMeta is the line's trailing facts: "2 sessions · last 12-01",
// or "3 repositories" for a developer memory — the same facts the turn got.
export function memoryItemMeta(item: FocusMemoryItem, strings: FocusMemoryStrings): string {
  if (isDeveloperMemory(item)) return strings.repos(item.sessions)
  const parts = [strings.sessions(item.sessions)]
  const at = new Date(item.last_seen)
  if (!Number.isNaN(at.getTime()) && at.getUTCFullYear() > 1) {
    const mm = String(at.getUTCMonth() + 1).padStart(2, '0')
    const dd = String(at.getUTCDate()).padStart(2, '0')
    parts.push(strings.last(`${mm}-${dd}`))
  }
  return parts.join(' · ')
}

// Development memory's screen (/console/focus/memory, focus-first §8 phase
// 5): what the list shows and what its actions do. The server decides every
// state (confirmed, stale, in the repository, an open promotion); the
// console only shows it and calls the routes. The API is passed in, so the
// actions are tested without a server.
import { DEVELOPER_REPO, type FocusMemoryAPI, type MemoryItem, type MemoryOverview, type MemoryRun, type MemorySettings, type MemorySettingsPatch } from './api/focusMemory.ts'

export type MemoryListStrings = {
  sessions: (n: number) => string
  repos: (n: number) => string
  last: (date: string) => string
}

export type MemoryRunStrings = {
  lastRun: (at: string, sessions: number, notes: number, confirmed: number) => string
  noRun: string
}

// splitMemoryItems puts confirmed memories (in the server's order) apart
// from candidates.
export function splitMemoryItems(items: MemoryItem[]): { confirmed: MemoryItem[]; candidates: MemoryItem[] } {
  return {
    confirmed: items.filter((m) => m.state === 'confirmed'),
    candidates: items.filter((m) => m.state !== 'confirmed'),
  }
}

// memoryDay is a time as MM-DD (UTC), "" when it is unset or unreadable.
export function memoryDay(iso: string | undefined): string {
  if (!iso) return ''
  const at = new Date(iso)
  if (Number.isNaN(at.getTime()) || at.getUTCFullYear() <= 1) return ''
  return `${String(at.getUTCMonth() + 1).padStart(2, '0')}-${String(at.getUTCDate()).padStart(2, '0')}`
}

// memoryRowMeta is a row's facts: "N sessions · last MM-DD" for a
// repository memory, "N repositories" for developer memory.
export function memoryRowMeta(item: MemoryItem, strings: MemoryListStrings, developer: boolean): string {
  if (developer) {
    return strings.repos(item.sessions)
  }
  const parts = [strings.sessions(item.sessions)]
  const day = memoryDay(item.last_seen)
  if (day) parts.push(strings.last(day))
  return parts.join(' · ')
}

// PromoteState is what the row offers: nothing (a candidate, developer
// memory), the button, the open promotion's link, or that it is in the
// repository already.
export type PromoteState = 'none' | 'can' | 'open' | 'in_repo'

export function promoteState(item: MemoryItem, repo: string): PromoteState {
  if (item.in_repo) return 'in_repo'
  if (repo === DEVELOPER_REPO || item.state !== 'confirmed') return 'none'
  if (item.promoted?.open) return 'open'
  return 'can'
}

export type RepoChoice = { value: string; label: string }

// repoChoices are the target repositories, then Developer.
export function repoChoices(overview: Pick<MemoryOverview, 'repos'> | null, developerLabel: string): RepoChoice[] {
  const out = (overview?.repos ?? []).map((r) => ({ value: r.root, label: r.name || r.root }))
  out.push({ value: DEVELOPER_REPO, label: developerLabel })
  return out
}

// pickRepo keeps the chosen repository while it is still a choice, else
// takes the first target repository (Developer when there is none).
export function pickRepo(overview: Pick<MemoryOverview, 'repos'> | null, current: string): string {
  const roots = (overview?.repos ?? []).map((r) => r.root)
  if (current === DEVELOPER_REPO || roots.includes(current)) return current
  return roots[0] ?? DEVELOPER_REPO
}

// runLine is the last run's counts on one line.
export function runLine(run: MemoryRun | null | undefined, strings: MemoryRunStrings): string {
  if (!run) return strings.noRun
  const at = new Date(run.at)
  const when = Number.isNaN(at.getTime())
    ? run.at
    : `${at.getFullYear()}-${String(at.getMonth() + 1).padStart(2, '0')}-${String(at.getDate()).padStart(2, '0')} ${String(at.getHours()).padStart(2, '0')}:${String(at.getMinutes()).padStart(2, '0')}`
  return strings.lastRun(when, run.sessions_read, run.notes_kept, run.confirmed_now ?? 0)
}

// memoryEmpty: no memory anywhere yet (the screen says so once).
export function memoryEmpty(overview: Pick<MemoryOverview, 'repos' | 'developer'> | null): boolean {
  if (!overview) return true
  const repos = overview.repos.some((r) => r.confirmed + r.candidates > 0)
  return !repos && overview.developer.confirmed + overview.developer.candidates === 0
}

export function replaceItem(items: MemoryItem[], item: MemoryItem): MemoryItem[] {
  return items.map((m) => (m.id === item.id ? item : m))
}

export function dropItem(items: MemoryItem[], id: string): MemoryItem[] {
  return items.filter((m) => m.id !== id)
}

// --- actions: each calls one route and answers the list after it ---

export async function pinMemory(api: FocusMemoryAPI, repo: string, items: MemoryItem[], id: string, pinned: boolean): Promise<MemoryItem[]> {
  const item = await api.pin(id, repo, pinned)
  return replaceItem(items, item)
}

// forgetMemory forgets a memory for good. The screen asks first: the
// server writes its fingerprints, so it is never made again.
export async function forgetMemory(api: FocusMemoryAPI, repo: string, items: MemoryItem[], id: string): Promise<MemoryItem[]> {
  await api.forget(id, repo)
  return dropItem(items, id)
}

export async function promoteMemory(api: FocusMemoryAPI, repo: string, items: MemoryItem[], id: string): Promise<{ items: MemoryItem[]; sessionId: string }> {
  const res = await api.promote(id, repo)
  return { items: replaceItem(items, res.item), sessionId: res.pipeline_session_id }
}

// saveMemorySettings writes switches; restart says TARS must restart for
// what was saved to run.
export async function saveMemorySettings(api: FocusMemoryAPI, patch: MemorySettingsPatch): Promise<{ configured: MemorySettings; restart: boolean }> {
  const res = await api.settings(patch)
  return { configured: res.configured, restart: (res.pending_restart_keys ?? []).length > 0 }
}

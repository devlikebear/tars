// Development memory's screen (focus-first §8 phase 5): the shapes the
// admin-only /v1/focus/memory routes answer with
// (internal/tarsserver/focus_memory.go). The desk only: a phone never
// reaches these routes.
import { requestJSON } from './client.ts'

const base = '/v1/focus/memory'

// DEVELOPER_REPO names developer memory instead of a repository.
export const DEVELOPER_REPO = '_developer'

// gemini is absent from a server older than the Gemini CLI reader.
export type MemorySources = { claude_code: boolean; codex: boolean; gemini?: boolean }

// MemoryRun is one run's counts (runs.jsonl), never any text.
export type MemoryRun = {
  at: string
  trigger: string
  sessions_read: number
  calls: number
  failed_calls: number
  notes_kept: number
  notes_pruned: number
  matched?: number
  new_candidates?: number
  confirmed_now?: number
  stopped?: string
  error?: string
}

export type MemoryRepo = {
  root: string
  name: string
  confirmed: number
  candidates: number
  stale: number
  last_run?: MemoryRun | null
}

export type MemorySettings = { enabled: boolean; sources: MemorySources; repos: string[] }

export type MemoryOverview = {
  // What runs now; configured is the config file, which a restart applies.
  enabled: boolean
  sources: MemorySources
  configured: MemorySettings
  pending_restart_keys: string[]
  repos: MemoryRepo[]
  developer: { confirmed: number; candidates: number }
  last_run?: MemoryRun | null
}

export type MemorySource = { tool: string; session_id: string; session_end: string; quote: string }

export type MemoryPromotion = { pipeline_session_id: string; at: string; open: boolean }

export type MemoryItem = {
  id: string
  kind: string
  text: string
  state: 'confirmed' | 'candidate' | string
  pinned: boolean
  stale: boolean
  in_repo?: boolean
  sessions: number
  first_seen: string
  last_seen: string
  sources: MemorySource[]
  promoted?: MemoryPromotion | null
}

export type MemorySettingsPatch = { enabled?: boolean; sources?: Partial<MemorySources>; repos?: string[] }

export type MemorySettingsSaved = { configured: MemorySettings; pending_restart_keys: string[] }

export type MemoryPromoted = { pipeline_session_id: string; item: MemoryItem }

export type FocusMemoryAPI = {
  overview(): Promise<MemoryOverview>
  items(repo: string, all?: boolean): Promise<MemoryItem[]>
  pin(id: string, repo: string, pinned: boolean): Promise<MemoryItem>
  forget(id: string, repo: string): Promise<void>
  promote(id: string, repo: string): Promise<MemoryPromoted>
  settings(patch: MemorySettingsPatch): Promise<MemorySettingsSaved>
}

const json = (method: string, body: unknown): RequestInit => ({ method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) })
const one = (id: string) => `${base}/items/${encodeURIComponent(id)}`

export const focusMemoryAPI: FocusMemoryAPI = {
  overview() {
    return requestJSON<MemoryOverview>(base)
  },
  items(repo, all = false) {
    const q = new URLSearchParams({ repo })
    if (all) q.set('all', '1')
    return requestJSON<{ items: MemoryItem[] }>(`${base}/items?${q.toString()}`).then((r) => (Array.isArray(r.items) ? r.items : []))
  },
  pin(id, repo, pinned) {
    return requestJSON<{ item: MemoryItem }>(one(id), json('PATCH', { repo, pinned })).then((r) => r.item)
  },
  forget(id, repo) {
    return requestJSON<unknown>(`${one(id)}?${new URLSearchParams({ repo }).toString()}`, { method: 'DELETE' }).then(() => undefined)
  },
  promote(id, repo) {
    return requestJSON<MemoryPromoted>(`${one(id)}/promote`, json('POST', { repo }))
  },
  settings(patch) {
    return requestJSON<MemorySettingsSaved>(`${base}/settings`, json('PUT', patch))
  },
}

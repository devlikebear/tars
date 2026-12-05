// The calls behind the phone's Tasks tab and its + New sheet, aimed at one
// desktop with the phone's token. Every route here is in the desk's phone
// table (serverauth focusEndpointRules).
import { requestJSONAt, type APITarget } from '../api/client.ts'
import type { FocusCriticalAction, FocusListItem, FocusTemplate } from '../types.ts'
import type { BoardActivity } from '../focusBoard.ts'

export type FocusBoardActivity = BoardActivity

export type RegisteredFolder = { path: string; name: string; exists: boolean }

export type NewTaskRequest = { goal: string; cwd: string; extra_dirs?: string[]; template?: string }

export type TaskAPI = {
  pipelines(target: APITarget): Promise<FocusListItem[]>
  activity(target: APITarget): Promise<FocusBoardActivity>
  critical(target: APITarget, sessionID: string, action: FocusCriticalAction, note?: string): Promise<void>
  folders(target: APITarget): Promise<RegisteredFolder[]>
  templates(target: APITarget): Promise<FocusTemplate[]>
  create(target: APITarget, request: NewTaskRequest): Promise<{ session_id: string }>
}

// readTimeoutMs bounds a read: one slow desk shows as not answering instead
// of holding the whole list.
const readTimeoutMs = 8000

const post = (body: unknown): RequestInit => ({ method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) })

export const taskAPI: TaskAPI = {
  pipelines: (target) => requestJSONAt<FocusListItem[]>(target, '/v1/focus/pipelines', { signal: AbortSignal.timeout(readTimeoutMs) }),
  activity: (target) => requestJSONAt<FocusBoardActivity>(target, '/v1/chat/activity', { signal: AbortSignal.timeout(readTimeoutMs) }),
  async critical(target, sessionID, action, note) {
    await requestJSONAt(target, `/v1/focus/pipelines/${encodeURIComponent(sessionID)}/critical`, post(note ? { action, note } : { action }))
  },
  async folders(target) {
    const answer = await requestJSONAt<{ folders?: RegisteredFolder[] }>(target, '/v1/focus/folders', { signal: AbortSignal.timeout(readTimeoutMs) })
    return answer.folders ?? []
  },
  async templates(target) {
    const answer = await requestJSONAt<{ templates?: FocusTemplate[] }>(target, '/v1/focus/templates', { signal: AbortSignal.timeout(readTimeoutMs) })
    return answer.templates ?? []
  },
  create: (target, request) => requestJSONAt<{ session_id: string }>(target, '/v1/focus/pipelines', post(request)),
}

// Focus chats (docs/plans/focus-chat): a board item with no stages, one plain
// chat session. These are the shapes GET/POST/PATCH /v1/focus/chats answer
// with (internal/tarsserver/focus_chat.go focusChatView). The desk's board
// and chat screen use them; the phone's demo desk answers the same shapes.
import { APIRequestError, requestJSON, requestJSONAt, type APITarget } from './client.ts'
import { readEventStream } from './chat.ts'
import type { SessionMessage } from '../types.ts'

const base = '/v1/focus/chats'

export type FocusChatTask = { pipeline_session_id: string; at: string }

export type FocusChat = {
  session_id: string
  title: string
  cwd: string
  tier?: string
  // plan (reads only) or manual (asks before an edit); never auto.
  permission_mode: string
  edit: boolean
  created_by: 'desk' | 'phone'
  device_id?: string
  // The last message on one line, at most 200 characters.
  last_message: string
  unread: boolean
  task_count: number
  tasks: FocusChatTask[]
  seen_at?: string
  created_at: string
  updated_at: string
  archived: boolean
  archived_at?: string
}

export type FocusChatList = { chats: FocusChat[] }

// POST /v1/focus/chats: the server sends message as the first turn.
export type FocusChatCreate = { cwd: string; tier?: string; edit?: boolean; message: string }
export type FocusChatCreated = { chat: FocusChat; session_id: string }

// PATCH /v1/focus/chats/{id}.
export type FocusChatPatch = { title?: string; archived?: boolean; edit?: boolean }

// GET /v1/focus/chats/{id}/history: the chat's transcript, the one way the
// desk's chat screen and a phone read it.
export type FocusChatHistory = { session_id: string; messages: SessionMessage[] }

// POST /v1/focus/chats/{id}/draft-task ("Make a task"): the task the chat
// settled, written by one turn in the chat. fallback says the reply had no
// usable draft, so goal is the person's last message.
export type FocusTaskDraft = { goal: string; background: string; fallback: boolean }

// focusChatsAPI calls the focus chat routes on one desk: target null is this
// console's own server (its cookie), else a paired desk (bearer token). The
// desk's screens and the phone's (step 5) share it.
export function focusChatsAPI(target: APITarget | null) {
  const call = <T>(path: string, init?: RequestInit): Promise<T> => (target ? requestJSONAt<T>(target, path, init) : requestJSON<T>(path, init))
  const json = (method: string, body: unknown): RequestInit => ({ method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) })
  const one = (id: string) => `${base}/${encodeURIComponent(id)}`
  return {
    list(archived = false): Promise<FocusChat[]> {
      return call<FocusChatList>(archived ? `${base}?archived=1` : base).then((r) => (Array.isArray(r.chats) ? r.chats : []))
    },
    create(request: FocusChatCreate): Promise<FocusChatCreated> {
      return call<FocusChatCreated>(base, json('POST', request))
    },
    get(id: string): Promise<FocusChat> {
      return call<{ chat: FocusChat }>(one(id)).then((r) => r.chat)
    },
    patch(id: string, patch: FocusChatPatch): Promise<FocusChat> {
      return call<{ chat: FocusChat }>(one(id), json('PATCH', patch)).then((r) => r.chat)
    },
    seen(id: string): Promise<FocusChat> {
      return call<{ chat: FocusChat }>(`${one(id)}/seen`, { method: 'POST' }).then((r) => r.chat)
    },
    history(id: string): Promise<SessionMessage[]> {
      return call<FocusChatHistory>(`${one(id)}/history`).then((r) => (Array.isArray(r.messages) ? r.messages : []))
    },
    draftTask(id: string): Promise<FocusTaskDraft> {
      return call<FocusTaskDraft>(`${one(id)}/draft-task`, { method: 'POST' })
    },
    remove(id: string): Promise<void> {
      return call<unknown>(one(id), { method: 'DELETE' }).then(() => undefined)
    },
  }
}

export type FocusChatsAPI = ReturnType<typeof focusChatsAPI>

// The focus event stream on this console's server (GET /v1/focus/events):
// which pipeline or chat changed, never what. Resolves when it ends.
export type FocusStreamChange = { type: string; session_id?: string }

export async function streamFocusEvents(onEvent: (event: FocusStreamChange) => void, signal?: AbortSignal): Promise<void> {
  const response = await fetch('/v1/focus/events', { headers: { Accept: 'text/event-stream' }, credentials: 'same-origin', signal })
  if (!response.ok) throw new APIRequestError(`${response.status} ${response.statusText}`.trim(), response.status)
  await readEventStream<FocusStreamChange>(response, onEvent)
}

// modelMissing reads GET /v1/focus/readiness for one fact: no engine is set
// up, so a chat cannot start (W7). Unknown (an older desk, an error) is not
// missing.
export async function modelMissing(): Promise<boolean> {
  try {
    const answer = await requestJSON<{ checks?: { id: string; state: string }[] }>('/v1/focus/readiness')
    return (answer.checks ?? []).some((c) => c.id === 'model' && c.state === 'missing')
  } catch {
    return false
  }
}

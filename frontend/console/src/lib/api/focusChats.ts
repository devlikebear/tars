// Focus chats (docs/plans/focus-chat): a board item with no stages, one plain
// chat session. These are the shapes GET/POST/PATCH /v1/focus/chats answer
// with (internal/tarsserver/focus_chat.go focusChatView). The screens that
// call them come later; the phone's demo desk answers the same shapes.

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

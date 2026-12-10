// Focus chats on the phone (docs/plans/focus-chat W1, W5, C7–C9): every
// focus chat of every paired desk that answers, labelled by desk. The desk
// decides what a chat is (unread, the last message); these only merge and
// order it. No notification: a reply shows as the unread dot (C9).
import type { FocusChat } from '../api/focusChats.ts'

export type DeskChats = { desktopID: string; desktopName: string; chats: FocusChat[]; archived: FocusChat[] }
export type PhoneChat = FocusChat & { desktopID: string; desktopName: string }

function label(desk: DeskChats, list: FocusChat[]): PhoneChat[] {
  return list.map((chat) => ({ ...chat, desktopID: desk.desktopID, desktopName: desk.desktopName }))
}

function newestFirst(a: PhoneChat, b: PhoneChat): number {
  return b.updated_at.localeCompare(a.updated_at) || a.desktopName.localeCompare(b.desktopName) || a.session_id.localeCompare(b.session_id)
}

// phoneChats is the Tasks tab's chats group: the active chats newest first,
// and the archived ones apart, folded.
export function phoneChats(desks: readonly DeskChats[]): { active: PhoneChat[]; archived: PhoneChat[] } {
  return {
    active: desks.flatMap((d) => label(d, d.chats.filter((c) => !c.archived))).sort(newestFirst),
    archived: desks.flatMap((d) => label(d, d.archived)).sort(newestFirst),
  }
}

export function phoneChatKey(chat: Pick<PhoneChat, 'desktopID' | 'session_id'>): string {
  return `${chat.desktopID}\n${chat.session_id}`
}

// unsentKey is where a message the desk did not take waits on the phone, in
// the Keychain, until the person sends it again (never by itself).
export function unsentKey(desktopID: string, sessionID: string): string {
  return `chat-unsent:${desktopID}:${sessionID}`
}

// Why a chat could not be started or a message not sent from the phone.
//   folder      — 403: the folder is not registered for phones
//   unpaired    — 401: the desk revoked this phone
//   unavailable — 503: the desk cannot run a turn now
//   unreachable — no answer
//   failed      — anything else
export type ChatFailure = 'folder' | 'unpaired' | 'unavailable' | 'unreachable' | 'failed'

export function chatFailureOf(err: unknown, isAPIError: (err: unknown) => err is { status: number }): ChatFailure {
  if (!isAPIError(err)) return 'unreachable'
  if (err.status === 401) return 'unpaired'
  if (err.status === 403) return 'folder'
  if (err.status === 503) return 'unavailable'
  return 'failed'
}

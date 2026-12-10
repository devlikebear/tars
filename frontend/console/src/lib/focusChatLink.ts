// With focus mode only ("Show all screens" off) there is no chat workbench.
// A chat address that names a session — a desktop notification, an old
// bookmark — opens that session's pipeline when it has one, the focus chat
// screen when it is a focus chat, and the focus board otherwise (docs/decisions/focus-first-autonomy.md §2). Reading the
// pipeline needs a sign-in, so App.svelte keeps the address until there is
// one.
import { getFocusPipeline } from './api/focus.ts'
import { focusChatsAPI } from './api/focusChats.ts'

// A desk that does not answer must not hold the page.
const readTimeoutMs = 8000

// chatLinkAddress is where a chat address goes with focus mode only. It
// never fails: anything but a pipeline or a focus chat leads to the board.
export async function chatLinkAddress(
  session: string,
  read: (session: string) => Promise<unknown> = getFocusPipeline,
  timeoutMs = readTimeoutMs,
  readChat: (session: string) => Promise<unknown> = (id) => focusChatsAPI(null).get(id),
): Promise<string> {
  return (await chatLinkTarget(session, read, timeoutMs, readChat)) ?? '/console/focus'
}

// focusChatAddress is where a chat address goes with every screen shown: the
// focus chat screen when the session is a focus chat, so a focus chat opens
// in one place; null (stay in the workbench) for anything else.
export async function focusChatAddress(
  session: string,
  timeoutMs = readTimeoutMs,
  readChat: (session: string) => Promise<unknown> = (id) => focusChatsAPI(null).get(id),
): Promise<string | null> {
  const target = await chatLinkTarget(session, async () => null, timeoutMs, readChat)
  return target?.startsWith('/console/focus/chat/') ? target : null
}

async function chatLinkTarget(
  session: string,
  read: (session: string) => Promise<unknown>,
  timeoutMs: number,
  readChat: (session: string) => Promise<unknown>,
): Promise<string | null> {
  let timer: ReturnType<typeof setTimeout> | undefined
  const tooLong = new Promise<'none'>((resolve) => {
    timer = setTimeout(() => resolve('none'), timeoutMs)
  })
  const found = await Promise.race([
    read(session)
      .then((p) => (p ? 'pipeline' : 'none'))
      .catch(() => 'none' as const)
      .then(async (kind) => (kind === 'pipeline' ? kind : await readChat(session).then((c) => (c ? 'chat' : 'none')).catch(() => 'none' as const))),
    tooLong,
  ])
  clearTimeout(timer)
  const id = encodeURIComponent(session)
  if (found === 'pipeline') return `/console/focus/${id}`
  if (found === 'chat') return `/console/focus/chat/${id}`
  return null
}

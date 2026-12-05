// With focus mode only ("Show all screens" off) there is no chat workbench.
// A chat address that names a session — a desktop notification, an old
// bookmark — opens that session's pipeline when it has one, and the focus
// board otherwise (docs/decisions/focus-first-autonomy.md §2). Reading the
// pipeline needs a sign-in, so App.svelte keeps the address until there is
// one.
import { getFocusPipeline } from './api/focus.ts'

// A desk that does not answer must not hold the page.
const readTimeoutMs = 8000

// chatLinkAddress is where a chat address goes with focus mode only. It
// never fails: anything but a pipeline leads to the board.
export async function chatLinkAddress(
  session: string,
  read: (session: string) => Promise<unknown> = getFocusPipeline,
  timeoutMs = readTimeoutMs,
): Promise<string> {
  let timer: ReturnType<typeof setTimeout> | undefined
  const tooLong = new Promise<false>((resolve) => {
    timer = setTimeout(() => resolve(false), timeoutMs)
  })
  const found = await Promise.race([
    read(session).then((p) => !!p).catch(() => false),
    tooLong,
  ])
  clearTimeout(timer)
  return found ? `/console/focus/${encodeURIComponent(session)}` : '/console/focus'
}

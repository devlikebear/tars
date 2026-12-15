import test from 'node:test'
import assert from 'node:assert/strict'

import type { PairedDesktop } from '../src/lib/mobile/desktops.ts'
import { inMemoryStore } from '../src/lib/mobile/secureStore.ts'
import { compileSvelteModule } from './helpers/compileSvelteModule.ts'
import type * as PhoneChatStoreModule from '../src/lib/mobile/phoneChatStore.svelte.ts'

const { PhoneChatStore } = await compileSvelteModule<typeof PhoneChatStoreModule>('src/lib/mobile/phoneChatStore.svelte.ts')

const desktop: PairedDesktop = { id: 'a', name: 'a', baseURL: 'https://a.ts.net', token: 't', deviceID: 'd', pairedAt: '2026-12-13T00:00:00Z' }

const chatRecord = { session_id: 's1', title: 'chat', cwd: '', edit: false, archived: false, unread: false, tasks: [] }

// A desk whose first reply never ends on its own: it ends when cancelled,
// and the calls are recorded in the order they arrive.
function fakes(cancelAnswer: { cancelled: boolean; ended: boolean }) {
  const calls: string[] = []
  let release: (() => void) | null = null
  const chats = () => ({
    get: async () => chatRecord,
    history: async () => ({ session_id: 's1', messages: [] }),
    patch: async () => chatRecord,
    seen: async () => chatRecord,
    draftTask: async () => ({ fallback: true, goal: '', background: '' }),
  })
  const turns = {
    async send(_target: unknown, _id: string, text: string) {
      calls.push(`send:${text}`)
      if (text === 'first') await new Promise<void>((resolve) => { release = resolve })
    },
    async attach() {
      return false
    },
    async cancel() {
      calls.push('cancel')
      return true
    },
    async cancelResult() {
      calls.push('cancel')
      if (cancelAnswer.ended) release?.()
      return cancelAnswer
    },
    async answerPermission() {},
  }
  return { calls, chats, turns, release: () => release?.() }
}

function storeWith(f: ReturnType<typeof fakes>) {
  return new PhoneChatStore({
    chats: f.chats as never,
    turns: f.turns as never,
    storage: inMemoryStore(),
    labels: () => ({ asked: 'a', drafted: (g: string) => g }),
  })
}

test('send now stops the running reply, then sends the queue and the draft as one message', async () => {
  const f = fakes({ cancelled: true, ended: true })
  const chat = storeWith(f)
  await chat.open(desktop, 's1')
  const first = chat.send('first')
  await new Promise((resolve) => setTimeout(resolve, 5))
  assert.equal(chat.running, true)
  await chat.send('queued earlier')
  assert.deepEqual(chat.queue, ['queued earlier'])

  await chat.sendNow('change of plan')
  await first
  await new Promise((resolve) => setTimeout(resolve, 5))

  assert.deepEqual(f.calls, ['send:first', 'cancel', 'send:queued earlier\n\nchange of plan'])
  assert.deepEqual(chat.queue, [])
  chat.close()
})

test('send now keeps the words queued when the reply did not let go', async () => {
  const f = fakes({ cancelled: true, ended: false })
  const chat = storeWith(f)
  await chat.open(desktop, 's1')
  const first = chat.send('first')
  await new Promise((resolve) => setTimeout(resolve, 5))

  await chat.sendNow('please stop')
  assert.deepEqual(chat.queue, ['please stop'])
  assert.deepEqual(f.calls, ['send:first', 'cancel'], 'nothing is sent while the reply still holds the chat')

  f.release()
  await first
  await new Promise((resolve) => setTimeout(resolve, 5))
  assert.deepEqual(f.calls, ['send:first', 'cancel', 'send:please stop'])
  chat.close()
})

test('send now with no reply running just sends', async () => {
  const f = fakes({ cancelled: false, ended: true })
  const chat = storeWith(f)
  await chat.open(desktop, 's1')
  await chat.sendNow('  hello  ')
  assert.deepEqual(f.calls, ['send:hello'])
  await chat.sendNow('   ')
  assert.deepEqual(f.calls, ['send:hello'], 'a blank draft sends nothing')
  chat.close()
})

test('send now waits for the ended reply to reload the history, so the new message is not replaced', async () => {
  const f = fakes({ cancelled: true, ended: true })
  let holdHistory = false
  let releaseHistory: (() => void) | null = null
  const chats = () => ({
    ...f.chats(),
    history: async () => {
      if (holdHistory) await new Promise<void>((resolve) => { releaseHistory = resolve })
      f.calls.push('history')
      return { session_id: 's1', messages: [] }
    },
  })
  const chat = new PhoneChatStore({
    chats: chats as never,
    turns: f.turns as never,
    storage: inMemoryStore(),
    labels: () => ({ asked: 'a', drafted: (g: string) => g }),
  })
  await chat.open(desktop, 's1')
  f.calls.length = 0
  const first = chat.send('first')
  await new Promise((resolve) => setTimeout(resolve, 5))
  holdHistory = true

  // The cancel lets the reply end; its history read is still out when the
  // cancel answers.
  await chat.sendNow('change of plan')
  assert.deepEqual(f.calls, ['send:first', 'cancel'], 'nothing is sent while the history reloads')

  holdHistory = false
  releaseHistory?.()
  await first
  await new Promise((resolve) => setTimeout(resolve, 5))
  // The last history read is the new reply's own end (the fake answers at once).
  assert.deepEqual(f.calls, ['send:first', 'cancel', 'history', 'send:change of plan', 'history'])
  assert.ok(chat.messages.some((m) => m.role === 'user' && m.text === 'change of plan'), 'the sent message stays on screen')
  chat.close()
})

import test from 'node:test'
import assert from 'node:assert/strict'

import { APIRequestError } from '../src/lib/api/client.ts'
import type { FocusChat } from '../src/lib/api/focusChats.ts'
import type { ChatMessage } from '../src/lib/chatMessages.ts'
import { chatBadges, chatEngine, chatRows, chatTierChoices, createTier, folderName, plainApprovals, refusedBusy, takeQueued, unreadCount } from '../src/lib/focusChat.ts'

function chat(id: string, over: Partial<FocusChat> = {}): FocusChat {
  return {
    session_id: id, title: id, cwd: '/w/tars', permission_mode: 'plan', edit: false, created_by: 'desk',
    last_message: '', unread: false, task_count: 0, tasks: [], created_at: '2026-12-10T09:00:00Z', updated_at: '2026-12-10T09:00:00Z', archived: false,
    ...over,
  }
}

test('chat rows: the newest change first, archived left out', () => {
  const rows = chatRows([
    chat('a', { updated_at: '2026-12-10T09:00:00Z' }),
    chat('b', { updated_at: '2026-12-10T10:00:00Z' }),
    chat('c', { updated_at: '2026-12-10T11:00:00Z', archived: true }),
    chat('d', { updated_at: '2026-12-10T09:00:00Z' }),
  ])
  assert.deepEqual(rows.map((c) => c.session_id), ['b', 'a', 'd'])
  assert.equal(unreadCount([chat('a', { unread: true }), chat('b')]), 1)
})

test('badges: the folder name, the permission, the engine only when it differs, the tasks', () => {
  assert.equal(folderName('/w/myworks/tars/'), 'tars')
  assert.equal(folderName('C:\\w\\tars'), 'tars')
  assert.equal(folderName(''), '')
  assert.equal(chatEngine({ tier: 'standard' }, 'standard'), '')
  assert.equal(chatEngine({ tier: 'heavy' }, 'standard'), 'heavy')
  assert.equal(chatEngine({}, 'standard'), '')
  assert.deepEqual(chatBadges(chat('a', { edit: true, tier: 'light', task_count: 2 }), 'standard'), { folder: 'tars', edit: true, engine: 'light', tasks: 2 })
})

test('engine choices: the chat tier first, broken tiers left out, the default sends no tier', () => {
  const choices = chatTierChoices([{ name: 'heavy' }, { name: 'standard' }, { name: 'light', error: 'no key' }, { name: '' }], 'standard')
  assert.deepEqual(choices.map((c) => c.name), ['standard', 'heavy'])
  assert.deepEqual(chatTierChoices([{ name: 'heavy' }], 'missing').map((c) => c.name), ['heavy'])
  assert.equal(createTier('standard', 'standard'), undefined)
  assert.equal(createTier('heavy', 'standard'), 'heavy')
  assert.equal(createTier(' ', 'standard'), undefined)
})

test('permission cards in a chat never offer always-allow', () => {
  const messages: ChatMessage[] = [
    { id: 'm1', role: 'assistant', text: 'hi' },
    { id: 'a1', role: 'approval', text: '', approval: { requestId: 'r1', sessionId: 's', toolName: 'Edit', state: 'pending', sessionRule: 'Edit', alwaysDir: '/w/tars' } as never },
  ]
  const plain = plainApprovals(messages)
  assert.equal(plain[1].approval?.alwaysDir, undefined)
  assert.equal(plain[1].approval?.sessionRule, 'Edit')
  assert.equal(plainApprovals(plain), plain)
})

test('a refused send waits; queued messages go as one', () => {
  assert.equal(refusedBusy(new APIRequestError('busy', 409)), true)
  assert.equal(refusedBusy(new APIRequestError('nope', 500)), false)
  assert.equal(refusedBusy(new Error('x')), false)
  assert.deepEqual(takeQueued(['first', ' ', 'second ']), { message: 'first\n\nsecond', rest: [] })
})

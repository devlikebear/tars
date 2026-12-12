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

test('foldTaskDrafts shows the draft turn as one line and its reply as the goal', async () => {
  const { foldTaskDrafts, draftGoal, TASK_DRAFT_LEAD } = await import('../src/lib/focusChat.ts')
  const labels = { asked: 'Make a task', drafted: (goal: string) => `Task drafted: ${goal}` }
  const folded = foldTaskDrafts([
    { id: 'u1', role: 'user', text: 'why twice?' },
    { id: 'u2', role: 'user', text: `${TASK_DRAFT_LEAD} Answer with one block…` },
    { id: 'a2', role: 'assistant', text: 'Sure.\n<focus-task-draft>{"goal":"Drop the counter","background":"x"}</focus-task-draft>' },
    { id: 'a3', role: 'assistant', text: '<focus-task-draft>not json</focus-task-draft>' },
  ], labels)
  assert.deepEqual(folded.map((m) => m.text), ['why twice?', 'Make a task', 'Sure.\n\nTask drafted: Drop the counter', ''])
  assert.equal(draftGoal('<focus-task-draft>\n```json\n{"goal":" a "}\n```\n</focus-task-draft>'), 'a')
  assert.equal(draftGoal('none'), '')
  const { foldDraftHistory } = await import('../src/lib/focusChat.ts')
  const history = foldDraftHistory([
    { id: 'x', role: 'user', content: `${TASK_DRAFT_LEAD} …`, timestamp: '' },
    { id: 'y', role: 'assistant', content: '<focus-task-draft>{"goal":"G"}</focus-task-draft>', timestamp: '' },
    { id: 'z', role: 'tool', content: 'kept', timestamp: '' },
  ] as never, labels)
  assert.deepEqual(history.map((m) => m.content), ['Make a task', 'Task drafted: G', 'kept'])
})

test('chatTaskCards draws each task from the pipeline list', async () => {
  const { chatTaskCards } = await import('../src/lib/focusChat.ts')
  const item = (over: Record<string, unknown>) => ({ session_id: 's', title: 'T', goal: 'G', current: 'build', open_gate: '', needs_input: 0, updated_at: '', ...over })
  const tasks = ['run', 'wait', 'merged', 'done', 'stuck', 'stop', 'gone'].map((id) => ({ pipeline_session_id: id, at: '' }))
  const cards = chatTaskCards({ tasks }, [
    item({ session_id: 'run' }),
    item({ session_id: 'wait', open_gate: 'plan' }),
    item({ session_id: 'merged', phase: 'finished', pr: { number: 7, state: 'MERGED', checks: { passed: 1, failed: 0, pending: 0 } } }),
    item({ session_id: 'done', phase: 'finished', title: '' }),
    item({ session_id: 'stuck', phase: 'blocked' }),
    item({ session_id: 'stop', phase: 'stopped' }),
  ] as never)
  assert.deepEqual(cards.map((c) => c.status), ['running', 'waiting', 'merged', 'finished', 'blocked', 'stopped', 'gone'])
  assert.equal(cards[2].pr, 7)
  assert.equal(cards[3].title, 'G')
  assert.equal(cards[6].title, '')
})

test('phoneChats merges every desk\'s chats newest first and folds the archived', async () => {
  const { phoneChats, chatFailureOf, phoneChatKey, unsentKey } = await import('../src/lib/mobile/phoneChats.ts')
  const { APIRequestError } = await import('../src/lib/api/client.ts')
  const chat = (id: string, updated: string, archived = false) => ({ session_id: id, updated_at: updated, archived } as never)
  const merged = phoneChats([
    { desktopID: 'a', desktopName: 'mac', chats: [chat('a1', '2026-12-01'), chat('a2', '2026-12-03')], archived: [chat('a3', '2026-11-01', true)] },
    { desktopID: 'b', desktopName: 'mini', chats: [chat('b1', '2026-12-02')], archived: [] },
  ])
  assert.deepEqual(merged.active.map((c) => [c.session_id, c.desktopName]), [['a2', 'mac'], ['b1', 'mini'], ['a1', 'mac']])
  assert.deepEqual(merged.archived.map((c) => c.session_id), ['a3'])
  assert.equal(phoneChatKey({ desktopID: 'a', session_id: 'x' }), 'a\nx')
  assert.equal(unsentKey('a', 'x'), 'chat-unsent:a:x')
  const is = (err: unknown): err is InstanceType<typeof APIRequestError> => err instanceof APIRequestError
  assert.deepEqual(
    [401, 403, 503, 500].map((status) => chatFailureOf(new APIRequestError('x', status), is)),
    ['unpaired', 'folder', 'unavailable', 'failed'],
  )
  assert.equal(chatFailureOf(new TypeError('Load failed'), is), 'unreachable')
})

import test from 'node:test'
import assert from 'node:assert/strict'

import {
  BOARD_LOG_KEY, activeCards, queueCount, boardThread, cardTitle, criticalStack, foldLine, pickSelected, readBoardLog, writeBoardLog,
  type BoardExchange,
} from '../src/lib/focusBoardLayout.ts'
import { BOARD_LAST_KEY } from '../src/lib/focusMain.ts'
import { focusBoard } from '../src/lib/focusBoard.ts'
import type { FocusListItem, SessionMessage } from '../src/lib/types.ts'

const now = new Date('2026-12-14T10:00:00Z')

function item(id: string, over: Partial<FocusListItem> = {}): FocusListItem {
  return {
    session_id: id, title: id, goal: id, current: 'build', open_gate: '', needs_input: 0,
    updated_at: '2026-12-14T09:00:00Z', phase: 'active', ...over,
  } as FocusListItem
}

function store(seed: Record<string, string> = {}) {
  const m = new Map(Object.entries(seed))
  return {
    getItem: (k: string) => m.get(k) ?? null,
    setItem: (k: string, v: string) => { m.set(k, v) },
    removeItem: (k: string) => { m.delete(k) },
    m,
  }
}

function msg(role: string, content: string, at: string): SessionMessage {
  return { id: `${role}-${at}`, role, content, timestamp: at }
}

test('cardTitle strips markdown from a goal', () => {
  assert.equal(cardTitle(item('a', { title: '', goal: '# Aside delegated checks: pass --timeout\n## Problem' })), 'Aside delegated checks: pass --timeout')
  assert.equal(cardTitle(item('a', { title: 'Fix login', goal: '# x' })), 'Fix login')
  // The server titles a task with its goal's first line as written.
  assert.equal(cardTitle(item('a', { title: '# Aside checks', goal: '# Aside checks\n## Problem' })), 'Aside checks')
  assert.equal(cardTitle(item('a', { title: '**Bold** start', goal: '' })), 'Bold start')
  assert.equal(cardTitle(item('a', { title: '  ', goal: '\n\n**Use** `make` and [the docs](https://x.test) now' })), 'Use make and the docs now')
  const long = cardTitle(item('a', { title: '', goal: 'ㄱ'.repeat(200) }))
  assert.equal([...long].length, 120)
  assert.ok(long.endsWith('…'))
  assert.equal(cardTitle(item('a', { title: '', goal: '' })), '')
})

test('activeCards keeps unfinished groups in board order', () => {
  const items = [
    item('done', { phase: 'finished', updated_at: '2026-12-14T08:00:00Z' }),
    item('earlier', { phase: 'finished', updated_at: '2026-12-01T08:00:00Z' }),
    item('run'),
    item('wait', { waiting: { gate: 'plan', cards: 0 } }),
  ]
  const board = focusBoard(items, { running: [{ session_id: 'run' }] }, now)
  assert.deepEqual(activeCards(board).map((r) => r.item.session_id), ['wait', 'run'])
})

test('pickSelected keeps a remembered card and falls back to the first', () => {
  const board = focusBoard([item('a', { waiting: { gate: 'plan', cards: 0 } }), item('b')], null, now)
  const cards = activeCards(board)
  assert.equal(pickSelected(cards, 'b'), 'b')
  assert.equal(pickSelected(cards, 'gone'), 'a')
  assert.equal(pickSelected(cards, ''), 'a')
  assert.equal(pickSelected([], 'b'), '')
})

test('criticalStack is oldest first', () => {
  const crit = (at: string) => ({ kind: 'repetition', reason: 'exhausted', actions: ['retry'], at } as unknown as FocusListItem['critical'])
  const items = [item('late', { critical: crit('2026-12-14T10:00:00Z') }), item('plain'), item('early', { critical: crit('2026-12-14T09:00:00Z') })]
  assert.deepEqual(criticalStack(items).map((i) => i.session_id), ['early', 'late'])
})

test('foldLine counts done, earlier, chats and waiting queue', () => {
  const board = focusBoard([
    item('d1', { phase: 'finished', updated_at: '2026-12-14T08:00:00Z' }),
    item('d2', { phase: 'finished', updated_at: '2026-12-14T07:00:00Z' }),
    item('e1', { phase: 'finished', updated_at: '2026-11-01T07:00:00Z' }),
  ], null, now)
  assert.deepEqual(foldLine(board, 8, 2), { done: 2, earlier: 1, chats: 8, queue: 2 })
})

test('boardThread merges rule answers and chat by time and keeps the newest exchanges', () => {
  const log: BoardExchange[] = [
    { at: '2026-12-14T09:01:00Z', line: '진행 상황', intent: 'status' },
    { at: '2026-12-14T09:03:00Z', line: '고쳐줘', intent: 'task' },
  ]
  const history = [
    msg('user', 'q1', '2026-12-14T09:02:00Z'), msg('assistant', 'a1', '2026-12-14T09:02:10Z'),
    msg('user', 'q2', '2026-12-14T09:04:00Z'), msg('assistant', 'a2', '2026-12-14T09:04:10Z'),
  ]
  const { entries, hidden } = boardThread(log, history, 3)
  assert.equal(hidden, 1)
  assert.deepEqual(entries.map((e) => (e.kind === 'rule' ? `rule:${e.exchange.line}` : `chat:${e.line}=${e.answer}`)), ['chat:q1=a1', 'rule:고쳐줘', 'chat:q2=a2'])
  assert.equal(boardThread(log, history, 10).hidden, 0)
})

test('boardThread drops tool and empty messages and joins a turn’s answers', () => {
  const history = [
    msg('user', 'q', '2026-12-14T09:00:00Z'),
    msg('tool', 'output', '2026-12-14T09:00:01Z'),
    msg('assistant', '   ', '2026-12-14T09:00:02Z'),
    msg('assistant', 'answer', '2026-12-14T09:00:03Z'),
  ]
  const { entries } = boardThread([], history, 6)
  assert.equal(entries.length, 1)
  assert.equal(entries[0].kind, 'chat')
  if (entries[0].kind === 'chat') assert.equal(entries[0].answer, 'answer')
})

test('readBoardLog reads an old last entry once and drops a question', () => {
  const s = store({ [BOARD_LAST_KEY]: JSON.stringify({ line: '진행 상황', intent: 'status', tasks: [] }) })
  assert.deepEqual(readBoardLog(s).map((x) => [x.line, x.intent, x.at]), [['진행 상황', 'status', '']])
  const q = store({ [BOARD_LAST_KEY]: JSON.stringify({ line: '왜?', intent: 'question', answer: 'x' }) })
  assert.deepEqual(readBoardLog(q), [])
  const both = store({ [BOARD_LOG_KEY]: JSON.stringify([{ at: 't', line: 'kept', intent: 'control' }]), [BOARD_LAST_KEY]: JSON.stringify({ line: 'old', intent: 'status' }) })
  assert.deepEqual(readBoardLog(both).map((x) => x.line), ['kept'])
  assert.deepEqual(readBoardLog(store({ [BOARD_LOG_KEY]: 'not json' })), [])
})

test('writeBoardLog keeps ten', () => {
  const s = store()
  const log: BoardExchange[] = Array.from({ length: 13 }, (_, i) => ({ at: `t${String(i).padStart(2, '0')}`, line: `l${i}`, intent: 'status' }))
  writeBoardLog(s, log)
  const back = readBoardLog(s)
  assert.equal(back.length, 10)
  assert.equal(back[0].line, 'l3')
  writeBoardLog(s, [])
  assert.deepEqual(readBoardLog(s), [])
})

test('cardTitle takes off list, quote, task-box and emphasis marks', () => {
  const t = (title: string) => cardTitle(item('a', { title, goal: '' }))
  assert.equal(t('- [ ] Fix the login'), 'Fix the login')
  assert.equal(t('- [x] Done thing'), 'Done thing')
  assert.equal(t('- Bullet task'), 'Bullet task')
  assert.equal(t('* Star task'), 'Star task')
  assert.equal(t('> Quoted ask'), 'Quoted ask')
  assert.equal(t('1. Numbered step'), 'Numbered step')
  assert.equal(t('Make *this* and _that_ plain'), 'Make this and that plain')
  // A product name with an underscore inside a word stays.
  assert.equal(t('Rename snake_case_name'), 'Rename snake_case_name')
  assert.equal(t('2 * 3 = 6'), '2 * 3 = 6')
})

test('queueCount counts what waits in the queue and what failed to start', () => {
  const entry = (id: string, state: 'queued' | 'failed') => ({ id, state, goal: id, title: id, cwd: '/x', queued_at: '' })
  assert.equal(queueCount(null), 0)
  assert.equal(queueCount({ max_running: 2, running: 2, waiting_slot: 0, resting_limit: false, entries: [entry('a', 'queued'), entry('b', 'failed'), entry('c', 'queued')] }), 3)
})

test('the tab log keeps a send that failed', () => {
  const s = store()
  writeBoardLog(s, [{ at: 't1', line: 'why?', intent: 'question', error: 'Could not send: offline' }])
  const back = readBoardLog(s)
  assert.equal(back[0].error, 'Could not send: offline')
  const { entries } = boardThread(back, [], 6)
  assert.equal(entries.length, 1)
  assert.equal(entries[0].kind, 'rule')
})


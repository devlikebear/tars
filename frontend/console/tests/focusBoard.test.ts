import { test } from 'node:test'
import assert from 'node:assert/strict'
import { boardRow, focusBoard, boardSummary } from '../src/lib/focusBoard.ts'
import type { FocusListItem } from '../src/lib/types.ts'

const now = new Date(2026, 11, 5, 15, 0, 0)
const today = new Date(2026, 11, 5, 9, 0, 0).toISOString()
const yesterday = new Date(2026, 11, 4, 9, 0, 0).toISOString()

function item(over: Partial<FocusListItem> = {}): FocusListItem {
  return {
    session_id: 's1', title: 't', goal: 'g', current: 'build', open_gate: '', needs_input: 0, updated_at: today,
    phase: 'active', waiting: { cards: 0 }, ...over,
  } as FocusListItem
}

test('a critical stop waits on the person whatever else is true', () => {
  const r = boardRow(item({ critical: { kind: 'repetition', reason: 'exhausted', actions: ['retry'], at: today } as never }), { running: [{ session_id: 's1' }] }, now)
  assert.equal(r.group, 'waiting')
  assert.equal(r.running, true)
})

test('gates and cards wait on the person only without goal mode', () => {
  assert.equal(boardRow(item({ waiting: { gate: 'plan', cards: 0 }, open_gate: 'plan', phase: 'blocked' }), null, now).group, 'waiting')
  assert.equal(boardRow(item({ waiting: { cards: 2 } }), null, now).group, 'waiting')
  assert.equal(boardRow(item({ goal_mode: true, waiting: { gate: 'plan', cards: 0 }, open_gate: 'plan', phase: 'blocked' }), null, now).group, 'working')
})

test("a tool call waiting in the task's sessions waits on the person", () => {
  const r = boardRow(item({ goal_mode: true, qa_session_id: 'q1' }), { queued_approvals: [{ session_id: 'q1' }], pending_approvals: [{ session_id: 's1' }] }, now)
  assert.equal(r.group, 'waiting')
  assert.equal(r.approvals, 2)
})

test('a running turn, GitHub stages and stopped tasks', () => {
  assert.equal(boardRow(item(), { running: [{ session_id: 's1' }] }, now).group, 'running')
  assert.equal(boardRow(item({ current: 'pr_review' }), null, now).group, 'facts')
  assert.equal(boardRow(item({ current: 'merge', open_gate: 'merge', goal_mode: true, phase: 'blocked' }), null, now).group, 'working')
  assert.equal(boardRow(item({ current: 'pr_review' }), { running: [{ session_id: 's1' }] }, now).group, 'running')
  assert.equal(boardRow(item({ phase: 'stopped' }), null, now).group, 'stopped')
  assert.equal(boardRow(item(), null, now).group, 'working')
})

test('finished today is done; older is earlier', () => {
  assert.equal(boardRow(item({ phase: 'finished' }), { running: [{ session_id: 's1' }] }, now).group, 'done')
  assert.equal(boardRow(item({ phase: 'finished', updated_at: yesterday }), null, now).group, 'earlier')
})

test('a server without phase counts the task as active', () => {
  const old = item()
  delete (old as Partial<FocusListItem>).phase
  assert.equal(boardRow(old, null, now).group, 'working')
})

test('waiting comes longest wait first, other groups newest first', () => {
  const items = [
    item({ session_id: 'a', updated_at: yesterday }),
    item({ session_id: 'b', updated_at: today }),
    item({ session_id: 'c', waiting: { cards: 1 }, updated_at: today }),
    item({ session_id: 'd', waiting: { cards: 1 }, updated_at: yesterday }),
    item({ session_id: 'e', phase: 'finished' }),
  ]
  const board = focusBoard(items, null, now)
  assert.deepEqual(board.working.map((r) => r.item.session_id), ['b', 'a'])
  assert.deepEqual(board.waiting.map((r) => r.item.session_id), ['d', 'c'])
  assert.deepEqual(boardSummary(board), { running: 0, waiting: 2, done: 1 })
})

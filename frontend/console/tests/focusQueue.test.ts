import test from 'node:test'
import assert from 'node:assert/strict'
import { failedEntries, freeSlots, movedPosition, queuedEntries, showQueue } from '../src/lib/focusQueue.ts'
import type { FocusQueue, FocusQueueItem } from '../src/lib/types.ts'

const item = (id: string, position: number, state: 'queued' | 'failed' = 'queued'): FocusQueueItem => ({
  id, state, position: state === 'queued' ? position : undefined, goal: id, title: id, cwd: '/w', queued_at: '2026-12-06T00:00:00Z',
})

const queue = (over: Partial<FocusQueue> = {}): FocusQueue => ({ max_running: 2, running: 0, waiting_slot: 0, resting_limit: false, entries: [], ...over })

test('freeSlots counts what a new task would find', () => {
  assert.equal(freeSlots(null), 0)
  assert.equal(freeSlots(queue()), 2)
  assert.equal(freeSlots(queue({ running: 1 })), 1)
  assert.equal(freeSlots(queue({ running: 1, waiting_slot: 1 })), 0)
  assert.equal(freeSlots(queue({ running: 3 })), 0)
  assert.equal(freeSlots(queue({ entries: [item('a', 1)] })), 0)
  assert.equal(freeSlots(queue({ entries: [item('a', 0, 'failed')] })), 2)
  assert.equal(freeSlots(queue({ resting_limit: true })), 0)
})

test('queued and failed entries', () => {
  const q = queue({ entries: [item('b', 2), item('x', 0, 'failed'), item('a', 1)] })
  assert.deepEqual(queuedEntries(q).map((e) => e.id), ['a', 'b'])
  assert.deepEqual(failedEntries(q).map((e) => e.id), ['x'])
  assert.deepEqual(queuedEntries(undefined), [])
})

test('movedPosition stops at the ends', () => {
  assert.equal(movedPosition(item('a', 1), 3, 'up'), null)
  assert.equal(movedPosition(item('a', 1), 3, 'down'), 2)
  assert.equal(movedPosition(item('c', 3), 3, 'down'), null)
  assert.equal(movedPosition(item('c', 3), 3, 'up'), 2)
  assert.equal(movedPosition(item('x', 0, 'failed'), 3, 'up'), null)
})

test('showQueue', () => {
  assert.equal(showQueue(null), false)
  assert.equal(showQueue(queue()), false)
  assert.equal(showQueue(queue({ running: 1 })), true)
  assert.equal(showQueue(queue({ entries: [item('a', 1)] })), true)
})

import test from 'node:test'
import assert from 'node:assert/strict'

import { isDeveloperMemory, memoryItemMeta, memoryUsedCount } from '../src/lib/focusMemory.ts'
import { focusEn, focusKo } from '../src/i18n/sections/focus.ts'
import type { FocusMemoryItem } from '../src/lib/types.ts'

function item(over: Partial<FocusMemoryItem>): FocusMemoryItem {
  return { id: 'm_a', kind: 'pitfall', text: 'Run make test.', sessions: 2, last_seen: '2026-12-01T09:00:00Z', ...over }
}

test('the line shows only when the pipeline recorded memory', () => {
  assert.equal(memoryUsedCount(null), 0)
  assert.equal(memoryUsedCount({}), 0)
  assert.equal(memoryUsedCount({ memory_used: [] }), 0)
  assert.equal(memoryUsedCount({ memory_used: ['m_a', 'd_b'] }), 2)
})

test('the line reads Memory: N notes used, and 기억 N개 사용 in Korean', () => {
  assert.equal(focusEn.memory.used(1), 'Memory: 1 note used')
  assert.equal(focusEn.memory.used(3), 'Memory: 3 notes used')
  assert.equal(focusKo.memory.used(3), '기억 3개 사용')
})

test('a repository memory shows its sessions and last day; a developer memory its repositories', () => {
  assert.equal(memoryItemMeta(item({}), focusEn.memory), '2 sessions · last 12-01')
  assert.equal(memoryItemMeta(item({ sessions: 1 }), focusEn.memory), '1 session · last 12-01')
  assert.equal(memoryItemMeta(item({ last_seen: '0001-01-01T00:00:00Z' }), focusEn.memory), '2 sessions')
  assert.equal(memoryItemMeta(item({ id: 'd_x', sessions: 3 }), focusEn.memory), '3 repositories')
  assert.equal(memoryItemMeta(item({}), focusKo.memory), '세션 2개 · 마지막 12-01')
  assert.ok(isDeveloperMemory({ id: 'd_x' }))
  assert.ok(!isDeveloperMemory({ id: 'm_x' }))
})

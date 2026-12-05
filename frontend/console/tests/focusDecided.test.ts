import test from 'node:test'
import assert from 'node:assert/strict'

import { decidedByTARS, decidedRule, visibleDecided } from '../src/lib/focusDecided.ts'
import type { FocusCard } from '../src/lib/types.ts'

function card(id: string, over: Partial<FocusCard>): FocusCard {
  return { id, kind: 'finding', stage: 'review', turn: 1, title: id, state: 'decided', created_at: '2026-12-05T01:00:00Z', ...over }
}

test('the list holds what goal mode decided, newest first', () => {
  const cards = [
    card('plan', { kind: 'gate', stage: 'plan', decision: 'approve', decided_by: 'goal', decided_at: '2026-12-05T01:12:00Z' }),
    card('f1', { decision: 'fix', decided_by: 'goal', decided_at: '2026-12-05T01:42:00Z' }),
    card('f2', { decision: 'dismiss', decided_by: 'desk', decided_at: '2026-12-05T01:50:00Z' }),
    card('q', { kind: 'decision', decision: 'You decide', decided_by: 'goal', decided_at: '2026-12-05T01:31:00Z' }),
    card('open', { state: 'unseen', decided_by: 'goal' }),
    card('back', { decision: 'dismiss', decided_by: 'goal', decided_at: '2026-12-05T01:42:00Z', reversed_by: 'desk', reversed_at: '2026-12-05T01:45:00Z' }),
  ]
  const rows = decidedByTARS(cards)
  assert.deepEqual(rows.map((r) => r.card.id), ['back', 'f1', 'q', 'plan'])
  assert.deepEqual(rows.map((r) => r.rule), ['dismiss_low', 'fix', 'self', 'gate'])
  assert.deepEqual(rows.map((r) => r.reversed), [true, false, false, false])
  assert.deepEqual(decidedByTARS(undefined), [])
})

test('each card names the fixed rule goal mode applied', () => {
  assert.equal(decidedRule({ kind: 'gate', decision: 'approve' }), 'gate')
  assert.equal(decidedRule({ kind: 'gate', decision: 'retry' }), 'retry')
  assert.equal(decidedRule({ kind: 'gate', decision: 'stop' }), '')
  assert.equal(decidedRule({ kind: 'finding', decision: 'fix' }), 'fix')
  assert.equal(decidedRule({ kind: 'finding', decision: 'dismiss' }), 'dismiss_low')
  assert.equal(decidedRule({ kind: 'finding', decision: 'later' }), '')
  assert.equal(decidedRule({ kind: 'decision', decision: 'x' }), 'self')
  assert.equal(decidedRule({ kind: 'notice' }), '')
})

test('a narrow screen shows the newest three until asked for all', () => {
  const rows = decidedByTARS([1, 2, 3, 4].map((n) => card(`c${n}`, { decision: 'fix', decided_by: 'goal', decided_at: `2026-12-05T0${n}:00:00Z` })))
  assert.deepEqual(visibleDecided(rows, false).map((r) => r.card.id), ['c4', 'c3', 'c2'])
  assert.equal(visibleDecided(rows, true).length, 4)
})

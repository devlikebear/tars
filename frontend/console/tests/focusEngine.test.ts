import assert from 'node:assert/strict'
import test from 'node:test'

import { consentOf, currentEngine, defaultsUpdate, engineGen, engineName, engineOptions, engineRequest, limitNoteText, messageEngine, newRequestId, reservationLine, reserveErrorText, vendorName } from '../src/lib/focusEngine.ts'
import { focusEngineEn, focusEngineKo } from '../src/i18n/sections/focusEngine.ts'
import type { FocusEngine, FocusPipeline } from '../src/lib/types.ts'

const engines: FocusEngine[] = [
  { ref: 'claude:opus', provider: 'claude', kind: 'claude-code-cli', vendor: 'anthropic', model: 'opus', selectable: true },
  { ref: 'codex:gpt-5.5', label: 'Codex', provider: 'codex', kind: 'codex-cli', vendor: 'openai', model: 'gpt-5.5', selectable: true },
  { ref: 'agy:gemini-3', provider: 'agy', kind: 'antigravity-cli', vendor: 'google', model: 'gemini-3', selectable: false, reason: 'unverified' },
]

test('engine names and options', () => {
  assert.equal(engineName(engines, 'codex:gpt-5.5'), 'Codex')
  assert.equal(engineName(engines, 'claude:opus'), 'claude:opus')
  assert.equal(engineName(engines, 'gone:x'), 'gone:x')
  assert.deepEqual(engineOptions(engines, focusEngineEn), [
    { ref: 'claude:opus', text: 'claude:opus', disabled: false },
    { ref: 'codex:gpt-5.5', text: 'Codex · gpt-5.5', disabled: false },
    { ref: 'agy:gemini-3', text: 'agy:gemini-3 (not verified yet)', disabled: true },
  ])
  assert.equal(engineOptions(engines, focusEngineKo)[2].text, 'agy:gemini-3 (검증 대기)')
})

test('the task engine and its generation', () => {
  assert.equal(currentEngine(null), '')
  assert.equal(engineGen(undefined), 0)
  const p = { engine: { ref: 'codex:gpt-5.5', session_ref: 'claude:opus', gen: 2, source: 'task', at: '' } } as unknown as FocusPipeline
  assert.equal(currentEngine(p), 'codex:gpt-5.5')
  assert.equal(engineGen(p), 2)
})

test('a reservation in words', () => {
  const r = { request_id: 'r', expect_gen: 0, to: 'codex:gpt-5.5', stage: 'build', at: '' }
  assert.equal(reservationLine(undefined, 'a', 'b', focusEngineEn), '')
  assert.equal(reservationLine({ ...r, state: 'reserved' }, 'Opus', 'Codex', focusEngineEn), 'Opus → Codex · reserved, waiting for this stage to end')
  assert.equal(reservationLine({ ...r, state: 'reserved' }, 'Opus', 'Codex', focusEngineKo), 'Opus → Codex · 예약됨, 현재 단계 종료 대기')
  assert.match(reservationLine({ ...r, state: 'applying' }, 'Opus', 'Codex', focusEngineEn), /Handed to Codex · it is comparing/)
  assert.equal(reservationLine({ ...r, state: 'applied' }, 'Opus', 'Codex', focusEngineEn), 'Handed to Codex')
  assert.equal(reservationLine({ ...r, state: 'cancelled' }, 'Opus', 'Codex', focusEngineEn), 'The switch was cancelled.')
  assert.match(reservationLine({ ...r, state: 'ended' }, 'Opus', 'Codex', focusEngineEn), /finished before the next stage/)
  assert.match(reservationLine({ ...r, state: 'failed' }, 'Opus', 'Codex', focusEngineEn), /Codex could not start/)
  assert.equal(reservationLine({ ...r, state: 'odd' as never }, 'Opus', 'Codex', focusEngineEn), '')
})

test('a refused reservation in words, and consent', () => {
  assert.equal(reserveErrorText(403, undefined, 'x', focusEngineEn), 'Only at this computer, with the admin token.')
  assert.equal(reserveErrorText(409, 'busy', 'x', focusEngineEn), 'Another window already reserved a switch.')
  assert.equal(reserveErrorText(409, 'stale', 'x', focusEngineKo), '그사이 작업의 엔진이 바뀌었습니다. 다시 확인해 주세요.')
  assert.equal(reserveErrorText(500, undefined, 'boom', focusEngineEn), 'Could not reserve: boom')
  assert.equal(consentOf(409, { code: 'busy' }), null)
  assert.equal(consentOf(400, { code: 'consent_required' }), null)
  assert.deepEqual(consentOf(409, { code: 'consent_required', to_vendor: 'openai', sends: ['goal', 1, 'approved_plan'] }), { toVendor: 'openai', sends: ['goal', 'approved_plan'] })
  assert.deepEqual(consentOf(409, { code: 'consent_required' }), { toVendor: '', sends: [] })
  assert.equal(vendorName('openai', focusEngineEn), 'OpenAI')
  assert.equal(vendorName('acme', focusEngineEn), 'acme')
})

test('request ids differ', () => {
  assert.notEqual(newRequestId(), newRequestId())
  const saved = globalThis.crypto
  Object.defineProperty(globalThis, 'crypto', { value: undefined, configurable: true })
  try {
    assert.match(newRequestId(), /^r-/)
  } finally {
    Object.defineProperty(globalThis, 'crypto', { value: saved, configurable: true })
  }
})

test('defaults and the new task field', () => {
  assert.deepEqual(defaultsUpdate('auto', 'codex:gpt-5.5'), { focus_engine_dev: '', focus_engine_chat: 'codex:gpt-5.5' })
  assert.deepEqual(engineRequest('auto', ''), {})
  assert.deepEqual(engineRequest('codex:gpt-5.5', 'codex:gpt-5.5'), {})
  assert.deepEqual(engineRequest('auto', 'codex:gpt-5.5'), { engine: 'auto' })
  assert.deepEqual(engineRequest('claude:opus', ''), { engine: 'claude:opus' })
})

test('the limit handoff in words', () => {
  const r = { request_id: 'limit', expect_gen: 0, to: 'codex:gpt-5.5', stage: 'build', at: '', reason: 'usage_limit' }
  assert.equal(reservationLine({ ...r, state: 'applying' }, 'Opus', 'Codex', focusEngineEn), 'Handed to Codex at the usage limit')
  assert.equal(reservationLine({ ...r, state: 'applied' }, 'Opus', 'Codex', focusEngineKo), '사용 한도로 Codex에 넘김')
  assert.equal(limitNoteText(undefined, focusEngineEn), '')
  assert.equal(limitNoteText('odd', focusEngineEn), '')
  assert.equal(limitNoteText('auto_handoff_used', focusEngineEn), 'Not handed over: this task already used its automatic switch.')
  assert.deepEqual(defaultsUpdate('auto', 'auto', true), { focus_engine_dev: '', focus_engine_chat: '', focus_limit_handoff_enabled: true })
})

test('messageEngine names where a typed message goes after a handoff', () => {
  const base = { current: 'build', engine: { ref: 'claude:opus', session_ref: 'claude:opus', gen: 0, source: 'task', at: '' } } as unknown as FocusPipeline
  assert.equal(messageEngine(base), '')
  assert.equal(messageEngine(null), '')
  const handed = { ...base, engine: { ...base.engine!, ref: 'codex:gpt-5.5', gen: 1 } } as FocusPipeline
  assert.equal(messageEngine(handed), 'codex:gpt-5.5')
  const switched = { ...base, engine_switched: { stage: 'build', to_ref: 'codex:gpt-5.5' } } as FocusPipeline
  assert.equal(messageEngine(switched), 'codex:gpt-5.5')
  assert.equal(messageEngine({ ...switched, current: 'review' } as FocusPipeline), '')
  assert.equal(messageEngine({ ...switched, engine_switched: { stage: 'build', to_tier: 'heavy' } } as FocusPipeline), 'heavy')
  assert.equal(focusEngineKo.messages('codex:gpt-5.5').includes('codex:gpt-5.5'), true)
})

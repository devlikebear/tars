import test from 'node:test'
import assert from 'node:assert/strict'

import { criticalButtons, criticalLines, decider, limitWait, waitingOnYou } from '../src/lib/focusCritical.ts'
import type { FocusCritical, FocusListItem } from '../src/lib/types.ts'

const stop: FocusCritical = {
  kind: 'repetition',
  reason: 'exhausted',
  actions: ['instruct', 'retry', 'stop'],
  at: '2026-12-05T05:00:00Z',
  text: {
    en: { what: 'Stopped: Add two-factor sign-in', why: 'The same check keeps failing: make test (exit 1), 20 retries', labels: ['Send instructions', 'Try again', 'Stop'] },
    ko: { what: '멈춤: Add two-factor sign-in', why: '같은 검사가 계속 실패함: make test (exit 1), 재시도 20번', labels: ['지시 보내기', '한 번 더', '중지'] },
  },
}

test('a critical stop shows the server\'s lines in the console\'s language', () => {
  assert.equal(criticalLines(stop, 'en')?.what, 'Stopped: Add two-factor sign-in')
  assert.equal(criticalLines(stop, 'ko')?.why, '같은 검사가 계속 실패함: make test (exit 1), 재시도 20번')
  // A language the server did not write reads English.
  assert.equal(criticalLines(stop, 'fr')?.what, 'Stopped: Add two-factor sign-in')
  assert.equal(criticalLines({ ...stop, text: { en: stop.text!.en, ko: { what: '', why: '', labels: [] } } }, 'ko')?.what, 'Stopped: Add two-factor sign-in')
  assert.equal(criticalLines({ ...stop, text: undefined }, 'en'), null)
  assert.equal(criticalLines(null, 'en'), null)
})

test('the stop\'s answers become buttons in the server\'s order, the first one primary', () => {
  assert.deepEqual(criticalButtons(stop, 'ko'), [
    { action: 'instruct', label: '지시 보내기', primary: true, needsNote: true },
    { action: 'retry', label: '한 번 더', primary: false, needsNote: false },
    { action: 'stop', label: '중지', primary: false, needsNote: false },
  ])
  // A stop that only takes "stop" has no primary answer, and an answer
  // without a label shows its name.
  assert.deepEqual(criticalButtons({ ...stop, actions: ['stop'], text: undefined }, 'en'), [{ action: 'stop', label: 'stop', primary: false, needsNote: false }])
  assert.deepEqual(criticalButtons(undefined, 'en'), [])
  const merge = criticalButtons({ ...stop, kind: 'unchecked_merge', actions: ['approve', 'stop'], text: { en: { what: 'w', why: 'y', labels: ['Merge', 'Stop'] }, ko: { what: 'w', why: 'y', labels: ['머지', '중지'] } } }, 'en')
  assert.deepEqual(merge.map((b) => [b.action, b.label, b.primary]), [['approve', 'Merge', true], ['stop', 'Stop', false]])
})

test('the board lists the tasks held at a critical stop, the longest-waiting first', () => {
  const item = (id: string, critical?: FocusCritical): FocusListItem => ({
    session_id: id, title: id, goal: id, current: 'build', open_gate: '', needs_input: 0, updated_at: '2026-12-05T05:00:00Z', critical,
  })
  const list = [item('a'), item('late', { ...stop, at: '2026-12-05T07:00:00Z' }), item('early', { ...stop, at: '2026-12-05T06:00:00Z' })]
  assert.deepEqual(waitingOnYou(list).map((i) => i.session_id), ['early', 'late'])
  assert.deepEqual(waitingOnYou([item('a')]), [])
})

test('the usage limit wait shows only while goal mode is on and a time is recorded', () => {
  assert.equal(limitWait({ enabled: true, pushes: 0, max_pushes: 20, resume_at: '2026-12-05T05:41:00Z' })?.toISOString(), '2026-12-05T05:41:00.000Z')
  assert.equal(limitWait({ enabled: false, pushes: 0, max_pushes: 20, resume_at: '2026-12-05T05:41:00Z' }), null)
  assert.equal(limitWait({ enabled: true, pushes: 0, max_pushes: 20 }), null)
  assert.equal(limitWait({ enabled: true, pushes: 0, max_pushes: 20, resume_at: 'soon' }), null)
  assert.equal(limitWait(null), null)
})

test('a decided card says who decided it', () => {
  const strings = { goal: 'TARS decided', desk: 'You decided', phone: 'You decided on the phone' }
  assert.equal(decider({ state: 'decided', decided_by: 'goal' }, strings), 'TARS decided')
  assert.equal(decider({ state: 'decided', decided_by: 'desk' }, strings), 'You decided')
  assert.equal(decider({ state: 'decided', decided_by: 'phone' }, strings), 'You decided on the phone')
  // No source recorded (the pipeline closed it itself), or not decided.
  assert.equal(decider({ state: 'decided' }, strings), '')
  assert.equal(decider({ state: 'seen', decided_by: 'goal' }, strings), '')
})

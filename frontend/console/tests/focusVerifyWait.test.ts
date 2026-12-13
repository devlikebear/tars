import test from 'node:test'
import assert from 'node:assert/strict'

import { verifyWaitLine } from '../src/lib/focus.ts'
import { focusEn, focusKo } from '../src/i18n/sections/focus.ts'

test('verifyWaitLine is empty when the verification does not wait', () => {
  assert.equal(verifyWaitLine(undefined), '')
  assert.equal(verifyWaitLine(null, focusKo.progress), '')
})

test('verifyWaitLine says how many verifications are ahead', () => {
  const since = '2026-12-13T12:30:00Z'
  assert.equal(verifyWaitLine({ since, behind: 0 }, focusEn.progress), 'Waiting to verify · next in line')
  assert.equal(verifyWaitLine({ since, behind: 1 }, focusEn.progress), 'Waiting to verify · 1 verification ahead')
  assert.equal(verifyWaitLine({ since, behind: 3 }, focusEn.progress), 'Waiting to verify · 3 verifications ahead')
  assert.equal(verifyWaitLine({ since, behind: 2 }, focusKo.progress), '검증 대기 중 · 앞에 검증 2개')
  assert.equal(verifyWaitLine({ since, behind: 0 }, focusKo.progress), '검증 대기 중 · 다음 차례')
})

test('verifyWaitLine names the console-e2e run outside TARS it waits for', () => {
  const since = '2026-12-13T12:30:00Z'
  assert.match(verifyWaitLine({ since, behind: 0, outside: true, outside_pid: 4321 }, focusEn.progress), /another console-e2e run \(pid 4321\)/)
  assert.match(verifyWaitLine({ since, behind: 0, outside: true }, focusEn.progress), /another console-e2e run is using/)
  assert.match(verifyWaitLine({ since, behind: 0, outside: true, outside_pid: 7 }, focusKo.progress), /pid 7/)
})

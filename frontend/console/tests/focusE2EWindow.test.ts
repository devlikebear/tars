import test from 'node:test'
import assert from 'node:assert/strict'

import { e2eRequest } from '../src/lib/focus.ts'
import { en } from '../src/i18n/en.ts'
import { ko } from '../src/i18n/ko.ts'

// The New task screen's end-to-end choices: the regular (signed-in) Aside
// window goes out only with delegated checks, and only when ticked.
test('e2eRequest sends e2e_window only when the regular window is ticked with delegated checks', () => {
  assert.deepEqual(e2eRequest(false, true, false), { e2e: 'auto' })
  assert.deepEqual(e2eRequest(false, true, true), { e2e: 'auto', e2e_window: 'regular' })
  assert.deepEqual(e2eRequest(false, false, true), {})
  assert.deepEqual(e2eRequest(false, false, false), {})
  // computer_use goals never take a window.
  assert.deepEqual(e2eRequest(true, true, true), { e2e: true })
})

test('the regular window strings exist in English and Korean', () => {
  for (const strings of [en, ko]) {
    assert.ok(strings.focus.newTask.regularWindow)
    assert.ok(strings.focus.newTask.regularWindowWarn)
    assert.ok(strings.focus.screen.regularWindow)
    assert.ok(strings.focus.screen.regularWindowTitle)
  }
})

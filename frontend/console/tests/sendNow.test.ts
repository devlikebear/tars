import test from 'node:test'
import assert from 'node:assert/strict'

import { planSendNow, sendNowOutcome } from '../src/lib/sendNow.ts'

test('send now with an empty queue sends the draft alone', () => {
  assert.deepEqual(planSendNow([], '  stop that  '), { message: 'stop that', rest: [] })
})

test('queued messages go first, joined with the draft', () => {
  assert.equal(planSendNow(['one', ' two '], 'three').message, 'one\n\ntwo\n\nthree')
})

test('blank draft or queue entries are left out', () => {
  assert.equal(planSendNow(['  ', 'a'], '   ').message, 'a')
  assert.equal(planSendNow([], '   ').message, '')
})

test('the words go out once the session is free, stay queued otherwise', () => {
  assert.equal(sendNowOutcome({ cancelled: true, ended: true }), 'send')
  assert.equal(sendNowOutcome({ cancelled: false, ended: true }), 'send', 'the turn had already ended')
  assert.equal(sendNowOutcome({ cancelled: true, ended: false }), 'keep', 'the turn still holds the session')
  assert.equal(sendNowOutcome({ cancelled: false, ended: false }), 'keep', 'the call failed')
})

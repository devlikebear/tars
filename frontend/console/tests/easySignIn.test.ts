import assert from 'node:assert/strict'
import test from 'node:test'

import { APIRequestError } from '../src/lib/api/client.ts'
import { EASY_HIDDEN_WORDS, hiddenWordsIn, type EasyReadiness } from '../src/lib/easy.ts'
import { offersSignInWindow, pressSignIn } from '../src/lib/easySignIn.ts'
import { easyEn, easyKo } from '../src/i18n/sections/easy.ts'

const signedOut: EasyReadiness = { ready: false, next: 'sign_in', engine: 'signed_out', engine_kind: 'claude-code-cli', tools: 'ok', sign_in_window: true }

test('the button shows only where the server says it works', () => {
  assert.equal(offersSignInWindow(signedOut, false), true)
  assert.equal(offersSignInWindow({ ...signedOut, sign_in_window: false }, false), false)
  assert.equal(offersSignInWindow({ ...signedOut, sign_in_window: undefined }, false), false)
  assert.equal(offersSignInWindow({ ...signedOut, next: 'install_tools' }, false), false)
  // Another site could cover a framed console and steer the click.
  assert.equal(offersSignInWindow(signedOut, true), false)
})

test('a press ends opened, with nothing left to do, or failed', async () => {
  const refused = (status: number, code: string) => async () => {
    throw new APIRequestError('refused', status, { code })
  }
  assert.deepEqual(await pressSignIn(async () => ({ retry_after: 7 })), { state: 'opened', waitMs: 7000 })
  assert.deepEqual(await pressSignIn(async () => ({})), { state: 'opened', waitMs: 15_000 })
  // Another tab, or a second press, opened it a moment ago.
  assert.deepEqual(await pressSignIn(refused(409, 'just_opened')), { state: 'opened', waitMs: 15_000 })
  // Already signed in: the next answer moves the screen on.
  assert.deepEqual(await pressSignIn(refused(409, 'not_needed')), { state: 'notNeeded' })
  for (const [status, code] of [[500, 'open_failed'], [501, 'unsupported'], [403, 'desk_only'], [403, 'cross_origin'], [404, '']] as const) {
    assert.deepEqual(await pressSignIn(refused(status, code)), { state: 'failed' }, code)
  }
  assert.deepEqual(
    await pressSignIn(async () => {
      throw new TypeError('Failed to fetch')
    }),
    { state: 'failed' },
  )
})

test('the words say whose sign-in it is, in plain words, in both languages', () => {
  for (const [strings, own, program] of [
    [easyEn, 'your own Claude account', 'Claude Code'],
    [easyKo, '내 Claude 계정', 'Claude Code'],
  ] as const) {
    const words = strings.start.sign_in.window
    const all = [...words.steps, words.open, words.opening, words.again, words.opened, words.failed, words.note, words.byHand].join('\n')
    assert.ok(all.includes(own), own)
    assert.ok(all.includes(program), program)
    assert.deepEqual(hiddenWordsIn(all), [])
    assert.doesNotMatch(all, /TARS (login|sign-in|account)|TARS 로그인|TARS 계정|approved|official partner/i)
    assert.equal(words.steps.length, 3)
  }
  assert.ok(EASY_HIDDEN_WORDS.length > 0)
})

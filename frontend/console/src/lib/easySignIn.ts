// The Start screen's "open the sign-in window" button
// (internal/tarsserver/easy_sign_in.go): which screens show it, and what a
// press came to. The server decides whether it can work; whether the
// person has signed in is only ever read from the readiness answer.

import { easyErrorCode } from './api/easy.ts'
import type { EasyReadiness } from './easy.ts'

// What opening answers: the seconds until it may be opened again.
export type SignInWindow = { retry_after?: number }

export type SignInPress = { state: 'opened'; waitMs: number } | { state: 'notNeeded' } | { state: 'failed' }

// The server's wait (signInWindowWait), when it did not say.
const defaultWaitMs = 15_000

// Whether to show the button: the server says it works for this screen, and
// the console is not inside another page, which could cover it and steer
// the click.
export function offersSignInWindow(readiness: EasyReadiness, framed: boolean): boolean {
  return readiness.next === 'sign_in' && readiness.sign_in_window === true && !framed
}

export async function pressSignIn(open: () => Promise<SignInWindow>): Promise<SignInPress> {
  try {
    const { retry_after } = await open()
    return { state: 'opened', waitMs: retry_after ? retry_after * 1000 : defaultWaitMs }
  } catch (err) {
    switch (easyErrorCode(err)) {
      case 'just_opened':
        return { state: 'opened', waitMs: defaultWaitMs }
      case 'not_needed':
        return { state: 'notNeeded' }
      default:
        return { state: 'failed' }
    }
  }
}

// "Send now": the person typed while a turn runs and wants it to go at once
// instead of waiting for the turn to end. The turn is cancelled (the server
// answers once the turn let go of the session), then what was queued and
// what was just typed go as one message. Pure helpers shared by the focus
// chat and the phone chat.

export type SendNowPlan = {
  // message is what to send; empty when there is nothing to send.
  message: string
  // rest is what stays queued: always empty, everything goes in one message
  // (like takeQueued after a turn).
  rest: string[]
}

// planSendNow joins the queued messages and the draft, in the order typed.
export function planSendNow(queue: readonly string[], draft: string): SendNowPlan {
  const parts = [...queue, draft].map((q) => q.trim()).filter(Boolean)
  return { message: parts.join('\n\n'), rest: [] }
}

export type SendNowOutcome = 'send' | 'keep'

// sendNowOutcome decides after the cancel call. `ended` false means the
// turn may still hold the session (the server waited and gave up, or the
// call failed): sending would be refused with 409, so the words stay queued.
// `cancelled` false with `ended` true means no turn was running any more,
// which is fine — the words go out.
export function sendNowOutcome(result: { cancelled: boolean; ended: boolean }): SendNowOutcome {
  return result.ended ? 'send' : 'keep'
}

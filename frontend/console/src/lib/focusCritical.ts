// Critical stops on the focus screens (docs/decisions/focus-first-autonomy.md,
// phase 1a). The server writes a stop's three lines — what stopped, why,
// the answers it takes — in English and Korean (focuspipeline/critical_text.go)
// and the screens show them as written: nothing here rewords a line or
// decides what is critical.
import type { FocusCard, FocusCritical, FocusCriticalAction, FocusCriticalLines, FocusGoalMode, FocusListItem } from './types.ts'

// criticalLines is the stop's lines in the console's language; a server
// that wrote none (or a language it does not have) reads English.
export function criticalLines(critical: FocusCritical | null | undefined, locale: string): FocusCriticalLines | null {
  const text = critical?.text
  if (!text) return null
  const lines = locale === 'ko' ? text.ko : text.en
  return lines?.what ? lines : (text.en ?? null)
}

export type CriticalButton = {
  action: FocusCriticalAction
  label: string
  // The first answer is the most common one; stop is never it.
  primary: boolean
  // instruct opens a box for the developer's words before it is sent.
  needsNote: boolean
}

// criticalButtons pairs the stop's answers with the server's labels, in
// the server's order. An answer with no label is shown by its name.
export function criticalButtons(critical: FocusCritical | null | undefined, locale: string): CriticalButton[] {
  if (!critical) return []
  const labels = criticalLines(critical, locale)?.labels ?? []
  return (critical.actions ?? []).map((action, i) => ({
    action,
    label: labels[i] || action,
    primary: i === 0 && action !== 'stop',
    needsNote: action === 'instruct',
  }))
}

// waitingOnYou is the board's first group: the tasks held at a critical
// stop, the longest-waiting first.
export function waitingOnYou(items: FocusListItem[]): FocusListItem[] {
  return items.filter((item) => !!item.critical).sort((a, b) => ((a.critical?.at ?? '') < (b.critical?.at ?? '') ? -1 : 1))
}

// limitWait is when goal mode goes on by itself after a usage limit, or
// null when it is not waiting for one.
export function limitWait(goal: FocusGoalMode | null | undefined): Date | null {
  if (!goal?.enabled || !goal.resume_at) return null
  const at = new Date(goal.resume_at)
  return Number.isNaN(at.getTime()) ? null : at
}

export type DeciderStrings = { goal: string; desk: string; phone: string }

// decider says who decided a card, in the screen's words: goal mode
// ("TARS"), the developer at the desk, or the developer on the phone. ''
// for a card that records no source (the pipeline closed it itself, or it
// was decided before sources were recorded).
export function decider(card: Pick<FocusCard, 'state' | 'decided_by'>, strings: DeciderStrings): string {
  if (card.state !== 'decided' || !card.decided_by) return ''
  return strings[card.decided_by] ?? ''
}

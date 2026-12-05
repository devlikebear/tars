import type { FocusCard } from './types'

// "What TARS decided" (focus-first phase 1b, W3): the decisions goal mode
// made on this task, newest first, so a person sees them without paging
// through the deck. The server records who decided each card (decided_by
// 'goal'); this only gathers and orders them, and names the fixed rule
// goal mode applied (focuspipeline.NextGoalStep), never a model's reason.

// The rule goal mode applied to a card: gates are approved, a blocked gate
// is retried, a finding is fixed unless its severity is low, and the
// agent's questions are left to the agent.
export type DecidedRule = 'gate' | 'retry' | 'fix' | 'dismiss_low' | 'self' | ''

export type DecidedRow = {
  card: FocusCard
  at: string
  rule: DecidedRule
  reversed: boolean
}

export function decidedRule(card: Pick<FocusCard, 'kind' | 'decision'>): DecidedRule {
  switch (card.kind) {
    case 'gate':
      if (card.decision === 'approve') return 'gate'
      if (card.decision === 'retry') return 'retry'
      return ''
    case 'finding':
      if (card.decision === 'fix') return 'fix'
      if (card.decision === 'dismiss') return 'dismiss_low'
      return ''
    case 'decision':
      return 'self'
  }
  return ''
}

// decidedByTARS lists the cards goal mode decided, newest first. A card the
// person took back stays in the list, marked reversed.
export function decidedByTARS(cards: readonly FocusCard[] | null | undefined): DecidedRow[] {
  const rows: DecidedRow[] = []
  for (const card of cards ?? []) {
    if (card.state !== 'decided' || card.decided_by !== 'goal') continue
    rows.push({ card, at: card.decided_at ?? card.created_at, rule: decidedRule(card), reversed: !!card.reversed_at })
  }
  // ISO times sort as text; equal times keep the deck's order, latest last.
  return rows.map((row, i) => ({ row, i })).sort((a, b) => (a.row.at === b.row.at ? b.i - a.i : a.row.at < b.row.at ? 1 : -1)).map(({ row }) => row)
}

// The rows a narrow screen shows before "Show all".
export const DECIDED_PREVIEW = 3

export function visibleDecided(rows: DecidedRow[], all: boolean, limit = DECIDED_PREVIEW): DecidedRow[] {
  return all ? rows : rows.slice(0, limit)
}

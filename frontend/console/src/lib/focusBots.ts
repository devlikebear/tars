// A focus pipeline's bots on the screen (docs/decisions/vibe-coder-identity.md,
// "Amendment": bots). Pure: every function reads the pipeline the server
// sent. A pipeline without bots gets nothing from any of them.
import type { FocusCard, FocusPipeline, FocusStageId, FocusTurnLogEntry } from './types.ts'
import type { FocusTranslations } from '../i18n/sections/focus.ts'

type BotStrings = FocusTranslations['bots']

export function hasBots(p: FocusPipeline | null | undefined): boolean {
  return !!p?.bots?.length
}

// botName is a bot's name as people see it, its id when unknown.
export function botName(p: FocusPipeline, id: string): string {
  return p.bots?.find((b) => b.id === id)?.name || id
}

// stageBot is how a stage's bot is shown: its name, or "Same team as usual
// (…)" for a built-in the server chose. '' for a pipeline without bots.
export function stageBot(p: FocusPipeline, stage: FocusStageId, s: BotStrings): string {
  if (!hasBots(p)) return ''
  const st = p.stages.find((x) => x.id === stage)
  if (!st?.bot) return ''
  const name = botName(p, st.bot)
  return st.bot_default ? s.sameTeam(name) : name
}

function active(p: FocusPipeline): boolean {
  return p.stages.find((x) => x.id === p.current)?.status === 'active'
}

// workingBot is the bot working now: the one the owed turn goes to (the
// builder during fixes), while the pipeline runs. null otherwise.
export function workingBot(p: FocusPipeline): string | null {
  if (!hasBots(p) || !active(p) || !p.worker) return null
  return botName(p, p.worker)
}

// messageRecipient is who a typed message goes to, by the server's rule:
// the bot the latest owed turn went to (the working bot while it runs, the
// last one after a stop or finish), or, before any, the current stage's bot
// while it runs. null when none can take it.
export function messageRecipient(p: FocusPipeline): string | null {
  if (!hasBots(p)) return null
  if (p.worker) return botName(p, p.worker)
  if (!active(p)) return null
  const bot = p.stages.find((x) => x.id === p.current)?.bot
  return bot ? botName(p, bot) : null
}

const making = new Set(['build'])
const reviewing = new Set(['review', 'pr_review'])

function kindOf(stage: { id: string; kind?: string }): string {
  return stage.kind || stage.id
}

// selfReviewStages are the reviewing stages with no build stage before them
// that is not skipped: their bot makes the fixes and then reviews them.
export function selfReviewStages(p: FocusPipeline): FocusStageId[] {
  if (!hasBots(p)) return []
  const out: FocusStageId[] = []
  let built = false
  for (const st of p.stages) {
    if (making.has(kindOf(st)) && st.status !== 'skipped') built = true
    if (reviewing.has(kindOf(st)) && st.status !== 'skipped' && !built) out.push(st.id)
  }
  return out
}

// turnBot is the turn log's entry for a turn id, null when not logged.
export function turnBot(p: FocusPipeline | null | undefined, turnId: string): FocusTurnLogEntry | null {
  return p?.turn_log?.find((e) => e.turn_id === turnId) ?? null
}

// cardBot is the bot whose conversation holds the card's turn, null for a
// card no bot's turn added.
export function cardBot(p: FocusPipeline | null | undefined, card: FocusCard): string | null {
  return hasBots(p) && card.bot ? card.bot : null
}

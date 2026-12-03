// A focus pipeline's bots on the screen (docs/decisions/vibe-coder-identity.md,
// "Amendment": bots). Pure: every function reads the pipeline the server
// sent. A pipeline without bots gets nothing from any of them.
import type { FocusCard, FocusPipeline, FocusStageId, FocusTemplate, FocusTurnLogEntry } from './types.ts'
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

// defaultBotFor is the built-in a stage of a kind gets when a template
// that names bots leaves it unnamed (focuspipeline.DefaultBotFor).
export function defaultBotFor(kind: string): string {
  switch (kind) {
    case 'plan':
      return 'leader'
    case 'build':
    case 'pr':
    case 'merge':
      return 'maker'
    case 'review':
    case 'pr_review':
      return 'reviewer'
  }
  return ''
}

// templateTeam is the team a template that names bots will start with:
// each stage's label and its bot, defaults marked. [] for one that names
// none, which starts as before.
export function templateTeam(tpl: FocusTemplate, label: (stage: FocusStageId) => string, s: BotStrings): string[] {
  if (!tpl.stages.some((st) => st.bot)) return []
  return tpl.stages.map((st) => `${label(st.id)}: ${st.bot ? st.bot : s.sameTeam(defaultBotFor(st.kind || st.id))}`)
}

// botRefusal is a create's refusal of a template's bots in plain words,
// '' for any other refusal.
export function botRefusal(code: string | undefined, s: BotStrings): string {
  const refusals = s.refusals as Record<string, string>
  return code && Object.hasOwn(refusals, code) ? refusals[code] : ''
}

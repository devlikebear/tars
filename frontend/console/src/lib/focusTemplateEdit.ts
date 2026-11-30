// AI-assisted focus template editing (ADR §4.1 follow-up): pure helpers for
// the editing screen's preview, built around POST /v1/focus/templates/draft
// (lib/api/focus.ts draftFocusTemplate). The server never writes a file for
// a draft; this module only turns the draft response into what the preview
// shows — a per-stage before/after diff and a one-line status — so the
// component stays thin. Tested under Node (tests/focusTemplateEdit.test.ts).
import type { FocusTranslations } from '../i18n/sections/focus'
import type { FocusBotChange, FocusTemplate, FocusTemplateDraftResponse, FocusTemplateStage } from './types'

export type FocusTemplateStageChange = 'added' | 'removed' | 'changed' | 'unchanged'

export type FocusTemplateStageDiff = {
  id: string
  change: FocusTemplateStageChange
  before?: FocusTemplateStage
  after?: FocusTemplateStage
}

// stagesEqual compares every field either stage has, not a list of known
// ones, so a field added to a stage later still shows as a change. The
// server leaves out empty text, so a missing field and an empty one are the
// same; false and 0 are values. A list or object is compared by its JSON,
// which the server writes in one order.
function stagesEqual(a: FocusTemplateStage, b: FocusTemplateStage): boolean {
  const left: Record<string, unknown> = { ...a }
  const right: Record<string, unknown> = { ...b }
  const value = (v: unknown) => JSON.stringify(v ?? '')
  return Object.keys({ ...left, ...right }).every((key) => value(left[key]) === value(right[key]))
}

// diffFocusTemplateStages compares before's stages (the template being
// edited, or none for a new template) against after's (the draft), stage
// by id. Stages kept in the draft are listed in the draft's order (an
// added or reordered stage shows where it now sits); a stage the draft
// dropped is appended at the end, since there is no "after" position to
// place it at.
export function diffFocusTemplateStages(before: FocusTemplate | null | undefined, after: FocusTemplate | null | undefined): FocusTemplateStageDiff[] {
  const beforeStages = before?.stages ?? []
  const afterStages = after?.stages ?? []
  const beforeById = new Map(beforeStages.map((s) => [s.id, s]))
  const afterIds = new Set(afterStages.map((s) => s.id))

  const diffs: FocusTemplateStageDiff[] = afterStages.map((stage) => {
    const prev = beforeById.get(stage.id)
    if (!prev) return { id: stage.id, change: 'added', after: stage }
    return { id: stage.id, change: stagesEqual(prev, stage) ? 'unchanged' : 'changed', before: prev, after: stage }
  })
  for (const stage of beforeStages) {
    if (!afterIds.has(stage.id)) diffs.push({ id: stage.id, change: 'removed', before: stage })
  }
  return diffs
}

// focusTemplateDraftHasChanges reports whether a "save" draft actually
// differs from the template it replaces (false for a brand new template,
// which has nothing to differ from but is still a change worth showing).
export function focusTemplateDraftHasChanges(before: FocusTemplate | null | undefined, draft: FocusTemplateDraftResponse): boolean {
  if (draft.action === 'delete') return true
  if (!draft.template) return false
  if (!before) return true
  if (before.name !== draft.template.name || (before.description ?? '') !== (draft.template.description ?? '')) return true
  return diffFocusTemplateStages(before, draft.template).some((d) => d.change !== 'unchanged')
}

type BotTexts = FocusTranslations['templateEditor']['bots']

// focusBotChangeText says one change to a stage's bot.
export function focusBotChangeText(change: FocusBotChange, stageName: string, text: BotTexts): string {
  const line = text.change(stageName, change.before || text.none, change.after || text.none)
  if (change.reason === 'stage_removed') return `${line} ${text.stageRemoved}`
  if (change.reason === 'kind_changed') return `${line} ${text.kindChanged}`
  return line
}

// focusTemplateBotError puts the server's refusal of a bot change in the
// console's language; null for any other error.
export function focusTemplateBotError(code: string | undefined, text: BotTexts): string | null {
  switch (code) {
    case 'bots_desk_only':
    case 'bots_cross_origin':
      return text.deskOnly
    case 'bot_changes_unconfirmed':
      return text.outOfDate
    case 'template_in_the_way':
      return text.inTheWay
    default:
      return null
  }
}

// focusTemplateDraftSummary is the one line shown above the diff: the
// model's own summary when it gave one, else a generic fallback that still
// says what is about to happen.
export function focusTemplateDraftSummary(draft: FocusTemplateDraftResponse): string {
  const summary = draft.summary?.trim()
  if (summary) return summary
  if (draft.action === 'delete') return `Delete the "${draft.original_id}" template.`
  return `Save the "${draft.template?.id ?? ''}" template.`
}

// The tars-skills repository focus templates are shared through, and the
// script there that copies a template in and writes its registry entry.
export const TARS_SKILLS_REPO = 'https://github.com/devlikebear/tars-skills.git'

function shellQuote(value: string): string {
  return `'${value.replace(/'/g, `'\\''`)}'`
}

// focusTemplateShareCommands returns the terminal steps that publish a user
// template to the TARS Hub as a pull request. dir is the server's
// focus-templates folder (GET /v1/focus/templates) and source the file the
// template was read from; a Windows path keeps its own separator.
export function focusTemplateShareCommands(dir: string, item: Pick<FocusTemplate, 'id' | 'source'>): string {
  const separator = dir.includes('\\') && !dir.includes('/') ? '\\' : '/'
  const file = `${dir.replace(/[\\/]+$/, '')}${separator}${item.source || `${item.id}.yaml`}`
  return [
    `git clone ${TARS_SKILLS_REPO}`,
    'cd tars-skills',
    `git switch -c add-${item.id}-focus-template`,
    `python3 scripts/registry.py add-focus-template ${shellQuote(file)}`,
    `git add -A && git commit -m ${shellQuote(`Add ${item.id} focus template`)}`,
    'gh pr create --fill',
  ].join('\n')
}

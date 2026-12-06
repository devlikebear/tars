// What the focus template screen shows of a template proposal (focus-first
// 3b, internal/focuspipeline/template_proposal.go). Pure: the strings come
// in as a parameter. The server decides when a proposal is made and what it
// may change; this only lays it out.
import type { FocusTemplate, FocusTemplateEdit, FocusTemplateEvidenceItem, FocusTemplateProposal } from './types'
import type { focusEn } from '../i18n/sections/focus'

export type FocusProposalStrings = (typeof focusEn)['templateEditor']['proposals']

// The server's limit on one stage text (focuspipeline maxTemplateInstruction).
export const MAX_INSTRUCTION_BYTES = 4000

export type DiffLine = { op: 'same' | 'add' | 'del'; text: string }

// lineDiff is a line-level diff of before → after (longest common
// subsequence), in reading order: what stays, what goes, what comes.
export function lineDiff(before: string, after: string): DiffLine[] {
  const a = splitLines(before)
  const b = splitLines(after)
  const n = a.length
  const m = b.length
  const lcs: number[][] = Array.from({ length: n + 1 }, () => new Array<number>(m + 1).fill(0))
  for (let i = n - 1; i >= 0; i--) {
    for (let j = m - 1; j >= 0; j--) {
      lcs[i][j] = a[i] === b[j] ? lcs[i + 1][j + 1] + 1 : Math.max(lcs[i + 1][j], lcs[i][j + 1])
    }
  }
  const out: DiffLine[] = []
  let i = 0
  let j = 0
  while (i < n && j < m) {
    if (a[i] === b[j]) {
      out.push({ op: 'same', text: a[i] })
      i++
      j++
    } else if (lcs[i + 1][j] >= lcs[i][j + 1]) {
      out.push({ op: 'del', text: a[i++] })
    } else {
      out.push({ op: 'add', text: b[j++] })
    }
  }
  while (i < n) out.push({ op: 'del', text: a[i++] })
  while (j < m) out.push({ op: 'add', text: b[j++] })
  return out
}

function splitLines(text: string): string[] {
  const trimmed = text.replace(/\s+$/, '')
  return trimmed === '' ? [] : trimmed.split('\n')
}

// utf8Bytes is a text's length as the server counts it.
export function utf8Bytes(text: string): number {
  return new TextEncoder().encode(text).length
}

// citedEvidence is the proposal's evidence items its edits cite, in order.
export function citedEvidence(p: FocusTemplateProposal): FocusTemplateEvidenceItem[] {
  const cited = new Set(p.edits.flatMap((e) => e.evidence))
  return p.evidence.filter((item) => cited.has(item.id))
}

// evidenceText is one evidence item in a line: its kind, then the facts
// the server recorded (never anything a model wrote).
export function evidenceText(item: FocusTemplateEvidenceItem, s: FocusProposalStrings): string {
  const kind = s.evidenceKind[item.kind] ?? item.kind
  const facts: string[] = []
  if (item.stage) facts.push(item.stage)
  if (item.check) facts.push(item.check)
  if (item.command) facts.push(item.exit_code ? `${item.command} (exit ${item.exit_code})` : item.command)
  if (item.title) facts.push(item.title)
  if (item.text) facts.push(`"${item.text}"`)
  if (item.critical) facts.push(item.critical)
  if (item.count && item.count > 1) facts.push(`×${item.count}`)
  return facts.length ? `${kind}: ${facts.join(' · ')}` : kind
}

// editHeading names the stage and the field an edit changes, with the
// stage's label from the template when it has one.
export function editHeading(e: FocusTemplateEdit, template: FocusTemplate | undefined, s: FocusProposalStrings): string {
  const stage = template?.stages.find((st) => st.id === e.stage)
  const name = stage?.label || e.stage
  return s.edit(name, e.field === 'fix_instructions' ? s.fixInstructions : s.instructions)
}

// applyTarget is the template an apply changes: a built-in template's
// -custom copy (made on the first apply), else the template itself.
export function applyTarget(p: FocusTemplateProposal): { id: string; copy: boolean } {
  if (p.base.builtin) return { id: `${p.template_id}-custom`, copy: true }
  return { id: p.template_id, copy: false }
}

// overridesFrom is the "Edit and apply" body: only the texts the person
// changed from what was proposed.
export function overridesFrom(p: FocusTemplateProposal, texts: Record<string, string>): { stage: string; field: string; text: string }[] {
  return p.edits
    .filter((e) => texts[e.key] !== undefined && texts[e.key] !== e.after)
    .map((e) => ({ stage: e.stage, field: e.field, text: texts[e.key] }))
}

// proposalErrorText words a refusal by its code.
export function proposalErrorText(code: string | undefined, message: string, s: FocusProposalStrings): string {
  if (code === 'template_changed') return s.changed
  if (code === 'moved_on') return s.movedOn
  return s.failed(message)
}

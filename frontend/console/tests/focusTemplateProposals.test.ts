import test from 'node:test'
import assert from 'node:assert/strict'

import {
  applyTarget,
  citedEvidence,
  editHeading,
  evidenceText,
  lineDiff,
  overridesFrom,
  proposalErrorText,
  utf8Bytes,
} from '../src/lib/focusTemplateProposals.ts'
import { focusEn, focusKo } from '../src/i18n/sections/focus.ts'
import type { FocusTemplateProposal } from '../src/lib/types.ts'

const en = focusEn.templateEditor.proposals
const ko = focusKo.templateEditor.proposals

const proposal: FocusTemplateProposal = {
  id: 'tp-1',
  template_id: 'dev',
  base: { id: 'dev', version: 0, hash: 'abc', builtin: true },
  session_id: 's1',
  edits: [
    { stage: 'review', field: 'instructions', before: 'Report findings only.', after: 'Report findings only.\nCheck Windows paths.', evidence: ['E2'], key: 'k1' },
  ],
  evidence: [
    { id: 'E1', kind: 'stage_retries', stage: 'build', count: 2 },
    { id: 'E2', kind: 'ci_failure', stage: 'pr_review', check: 'windows-test' },
  ],
  state: 'pending',
  created_at: '2026-12-06T00:00:00Z',
}

test('lineDiff keeps the common lines and marks what goes and comes', () => {
  assert.deepEqual(lineDiff('a\nb\nc', 'a\nx\nc\nd'), [
    { op: 'same', text: 'a' },
    { op: 'del', text: 'b' },
    { op: 'add', text: 'x' },
    { op: 'same', text: 'c' },
    { op: 'add', text: 'd' },
  ])
  assert.deepEqual(lineDiff('', 'new'), [{ op: 'add', text: 'new' }])
  assert.deepEqual(lineDiff('old\n', ''), [{ op: 'del', text: 'old' }])
})

test('utf8Bytes counts bytes, not characters', () => {
  assert.equal(utf8Bytes('abc'), 3)
  assert.equal(utf8Bytes('한'), 3)
})

test('citedEvidence keeps only what the edits cite', () => {
  assert.deepEqual(citedEvidence(proposal).map((e) => e.id), ['E2'])
})

test('evidenceText says the kind and the recorded facts', () => {
  assert.equal(evidenceText(proposal.evidence[1], en), 'CI failed: pr_review · windows-test')
  assert.equal(evidenceText(proposal.evidence[0], ko), '재시도: build · ×2')
  assert.equal(evidenceText({ id: 'E3', kind: 'said', text: 'use ~1' }, en), 'You said: "use ~1"')
  assert.equal(evidenceText({ id: 'E4', kind: 'verify_failure', command: 'make test', exit_code: 2 }, en), 'Check failed: make test (exit 2)')
  assert.equal(evidenceText({ id: 'E5', kind: 'mystery' }, en), 'mystery')
})

test('editHeading uses the stage label and names the field', () => {
  const tpl = { id: 'x', name: 'X', builtin: false, stages: [{ id: 'review', label: 'Review' }] }
  assert.equal(editHeading(proposal.edits[0], tpl, en), 'Review · instructions')
  assert.equal(editHeading({ ...proposal.edits[0], field: 'fix_instructions' }, undefined, ko), 'review · 수정 턴 지시문')
})

test('applyTarget points a built-in template at its copy', () => {
  assert.deepEqual(applyTarget(proposal), { id: 'dev-custom', copy: true })
  assert.deepEqual(applyTarget({ ...proposal, template_id: 'mine', base: { id: 'mine', version: 2, hash: 'h' } }), { id: 'mine', copy: false })
})

test('overridesFrom sends only the texts the person changed', () => {
  assert.deepEqual(overridesFrom(proposal, { k1: proposal.edits[0].after }), [])
  assert.deepEqual(overridesFrom(proposal, { k1: 'mine' }), [{ stage: 'review', field: 'instructions', text: 'mine' }])
})

test('proposalErrorText words the refusals by code', () => {
  assert.equal(proposalErrorText('template_changed', 'x', en), en.changed)
  assert.equal(proposalErrorText('moved_on', 'x', en), en.movedOn)
  assert.equal(proposalErrorText(undefined, 'boom', en), 'Could not do that: boom')
})

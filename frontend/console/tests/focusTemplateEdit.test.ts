import test from 'node:test'
import assert from 'node:assert/strict'

import { diffFocusTemplateStages, focusBotChangeText, focusTemplateBotError, focusTemplateDraftHasChanges, focusTemplateDraftSummary, focusTemplateShareCommands } from '../src/lib/focusTemplateEdit.ts'
import { draftFocusTemplate, saveFocusTemplate } from '../src/lib/api/focus.ts'
import { focusEn, focusKo } from '../src/i18n/sections/focus.ts'
import type { FocusBotChange, FocusTemplate, FocusTemplateDraftResponse } from '../src/lib/types.ts'

function template(id: string, stages: FocusTemplate['stages'], extra: Partial<FocusTemplate> = {}): FocusTemplate {
  return { id, name: id, stages, builtin: false, ...extra }
}

test('diffFocusTemplateStages: a brand new template marks every stage added', () => {
  const after = template('blog', [{ id: 'plan' }, { id: 'draft', kind: 'build', instructions: 'write' }])
  const diffs = diffFocusTemplateStages(null, after)
  assert.deepEqual(diffs.map((d) => [d.id, d.change]), [
    ['plan', 'added'],
    ['draft', 'added'],
  ])
})

test('diffFocusTemplateStages: unchanged, changed, added and removed stages', () => {
  const before = template('blog', [
    { id: 'plan' },
    { id: 'draft', kind: 'build', instructions: 'write' },
    { id: 'edit', kind: 'review' },
  ])
  const after = template('blog', [
    { id: 'plan' },
    { id: 'draft', kind: 'build', instructions: 'write it well' },
    { id: 'illustrate', kind: 'build' },
  ])
  const diffs = diffFocusTemplateStages(before, after)
  assert.deepEqual(diffs.map((d) => [d.id, d.change]), [
    ['plan', 'unchanged'],
    ['draft', 'changed'],
    ['illustrate', 'added'],
    ['edit', 'removed'],
  ])
  const draftDiff = diffs.find((d) => d.id === 'draft')
  assert.equal(draftDiff?.before?.instructions, 'write')
  assert.equal(draftDiff?.after?.instructions, 'write it well')
})

test('diffFocusTemplateStages: a label-only change still counts as changed', () => {
  const before = template('blog', [{ id: 'plan', label: 'Outline' }])
  const after = template('blog', [{ id: 'plan', label: 'Scope' }])
  assert.equal(diffFocusTemplateStages(before, after)[0].change, 'changed')
})

test('focusTemplateDraftHasChanges: false only when a save draft repeats the existing template', () => {
  const before = template('blog', [{ id: 'plan' }, { id: 'draft', kind: 'build' }])
  const same: FocusTemplateDraftResponse = { action: 'save', template: template('blog', [{ id: 'plan' }, { id: 'draft', kind: 'build' }]) }
  const changed: FocusTemplateDraftResponse = { action: 'save', template: template('blog', [{ id: 'plan' }, { id: 'draft', kind: 'build', instructions: 'new' }]) }
  assert.equal(focusTemplateDraftHasChanges(before, same), false)
  assert.equal(focusTemplateDraftHasChanges(before, changed), true)
  assert.equal(focusTemplateDraftHasChanges(null, same), true)
})

test('focusTemplateDraftHasChanges: a delete draft is always a change', () => {
  const draft: FocusTemplateDraftResponse = { action: 'delete', original_id: 'blog' }
  assert.equal(focusTemplateDraftHasChanges(template('blog', [{ id: 'plan' }]), draft), true)
})

test('focusTemplateDraftSummary: the model summary, else a fallback per action', () => {
  assert.equal(focusTemplateDraftSummary({ action: 'save', template: template('blog', []), summary: 'Added an illustration stage.' }), 'Added an illustration stage.')
  assert.equal(focusTemplateDraftSummary({ action: 'save', template: template('blog', []) }), 'Save the "blog" template.')
  assert.equal(focusTemplateDraftSummary({ action: 'delete', original_id: 'blog' }), 'Delete the "blog" template.')
})

test('focusTemplateShareCommands: publishes the template file through the registry script', () => {
  const commands = focusTemplateShareCommands('/home/me/.tars/workspace/focus-templates/', { id: 'hotfix', source: 'hotfix.yaml' })
  assert.match(commands, /^git clone https:\/\/github\.com\/devlikebear\/tars-skills\.git$/m)
  assert.match(commands, /^git switch -c add-hotfix-focus-template$/m)
  assert.match(commands, /^python3 scripts\/registry\.py add-focus-template '\/home\/me\/\.tars\/workspace\/focus-templates\/hotfix\.yaml'$/m)
  assert.match(commands, /^gh pr create --fill$/m)
})

test('focusTemplateShareCommands: quotes paths and keeps Windows separators', () => {
  const commands = focusTemplateShareCommands("C:\\Users\\o'neil\\.tars\\workspace\\focus-templates", { id: 'notes' })
  assert.match(commands, /add-focus-template 'C:\\Users\\o'\\''neil\\\.tars\\workspace\\focus-templates\\notes\.yaml'$/m)
})

// A stage field this console does not know yet (a later server's).
function withField(stage: FocusTemplate['stages'][number], value: unknown): FocusTemplate['stages'][number] {
  return { ...stage, later_field: value } as FocusTemplate['stages'][number]
}

function stageChange(before: FocusTemplate['stages'][number], after: FocusTemplate['stages'][number]) {
  return diffFocusTemplateStages(template('blog', [before]), template('blog', [after]))[0].change
}

test('diffFocusTemplateStages: a change to a stage field it does not know counts as changed', () => {
  const stage = { id: 'draft', kind: 'build' } as const
  assert.equal(stageChange(withField(stage, 'writer'), withField(stage, 'editor')), 'changed')
  assert.equal(stageChange(stage, withField(stage, 'writer')), 'changed')
  assert.equal(stageChange(withField(stage, 'writer'), stage), 'changed')
  assert.equal(stageChange(withField(stage, ['a', 'b']), withField(stage, ['a', 'c'])), 'changed')
  assert.equal(stageChange(withField(stage, false), withField(stage, true)), 'changed')

  assert.equal(stageChange(withField(stage, 'writer'), withField(stage, 'writer')), 'unchanged')
  assert.equal(stageChange(withField(stage, ['a', 'b']), withField(stage, ['a', 'b'])), 'unchanged')
})

test('diffFocusTemplateStages: an absent and an empty stage field are the same', () => {
  const full = { id: 'draft', kind: 'build', label: '', instructions: '', fix_instructions: '' } as const
  assert.equal(stageChange({ id: 'draft', kind: 'build' }, full), 'unchanged')
  assert.equal(stageChange(full, { id: 'draft', kind: 'build' }), 'unchanged')
  assert.equal(stageChange(full, withField({ id: 'draft', kind: 'build' }, '')), 'unchanged')
  assert.equal(stageChange(full, withField({ id: 'draft', kind: 'build' }, null)), 'unchanged')
  // Order is not a difference either.
  assert.equal(stageChange({ id: 'draft', label: 'Draft', kind: 'build' }, { kind: 'build', label: 'Draft', id: 'draft' }), 'unchanged')
})

test('draftFocusTemplate and saveFocusTemplate send the template settings they were given', async () => {
  const draft = template('webapp-custom', [{ id: 'plan' }, { id: 'make', kind: 'build' }], { web_ui: true, blueprint: true })
  const originalFetch = globalThis.fetch
  const requests: Array<{ url: string; method?: string; body: unknown }> = []
  globalThis.fetch = async (input, init) => {
    requests.push({ url: String(input), method: init?.method, body: JSON.parse(String(init?.body)) })
    return new Response(JSON.stringify(draft), { status: 200, headers: { 'Content-Type': 'application/json' } })
  }
  try {
    await draftFocusTemplate({ request: 'smaller', base_id: 'webapp', draft })
    await saveFocusTemplate(draft)
  } finally {
    globalThis.fetch = originalFetch
  }
  assert.deepEqual(requests[0].body, { request: 'smaller', base_id: 'webapp', draft })
  assert.match(requests[1].url, /\/v1\/focus\/templates\/webapp-custom$/)
  assert.equal(requests[1].method, 'PUT')
  assert.deepEqual(requests[1].body, { template: draft })
})

test('diffFocusTemplateStages: setting, changing or removing a bot counts as changed', () => {
  const stage = { id: 'draft', kind: 'build' } as const
  assert.equal(stageChange(stage, { ...stage, bot: 'coder' }), 'changed')
  assert.equal(stageChange({ ...stage, bot: 'coder' }, { ...stage, bot: 'writer' }), 'changed')
  assert.equal(stageChange({ ...stage, bot: 'coder' }, stage), 'changed')
  assert.equal(stageChange({ ...stage, bot: 'coder' }, { ...stage, bot: 'coder' }), 'unchanged')
})

test('saveFocusTemplate sends a template\'s bots, and the confirmed changes only when there are any', async () => {
  const withBot = template('team', [{ id: 'plan', bot: 'coder' }])
  const changes: FocusBotChange[] = [{ stage: 'make', before: 'maker', reason: 'stage_removed' }]
  const originalFetch = globalThis.fetch
  const bodies: unknown[] = []
  globalThis.fetch = async (_input, init) => {
    bodies.push(JSON.parse(String(init?.body)))
    return new Response(JSON.stringify(withBot), { status: 200, headers: { 'Content-Type': 'application/json' } })
  }
  try {
    await saveFocusTemplate(withBot, 'team', { bot_changes: changes, base_version: 'v1' })
    await saveFocusTemplate(withBot, 'team', { bot_changes: changes })
    await saveFocusTemplate(withBot, 'team', { bot_changes: [], base_version: 'v1' })
    await saveFocusTemplate(withBot, 'team', {})
  } finally {
    globalThis.fetch = originalFetch
  }
  const plain = { template: withBot, original_id: 'team' }
  assert.deepEqual(bodies, [
    { ...plain, bot_changes: changes, base_version: 'v1' },
    { ...plain, bot_changes: changes, base_version: '' },
    plain,
    plain,
  ])
})

test('bot changes and refusals are worded in both languages', () => {
  for (const { templateEditor } of [focusEn, focusKo]) {
    const text = templateEditor.bots
    const say = (change: FocusBotChange) => focusBotChangeText(change, 'Make', text)
    assert.ok(say({ stage: 'make', after: 'coder', reason: 'added' }).includes(`Make: ${text.none} → coder`))
    assert.ok(say({ stage: 'make', before: 'coder', after: 'writer', reason: 'replaced' }).endsWith('coder → writer.'))
    assert.ok(say({ stage: 'make', before: 'coder', reason: 'stage_removed' }).endsWith(text.stageRemoved))
    assert.ok(say({ stage: 'make', before: 'coder', reason: 'kind_changed' }).endsWith(text.kindChanged))
    assert.equal(focusTemplateBotError('bots_desk_only', text), text.deskOnly)
    assert.equal(focusTemplateBotError('bots_cross_origin', text), text.deskOnly)
    assert.equal(focusTemplateBotError('bot_changes_unconfirmed', text), text.outOfDate)
    assert.equal(focusTemplateBotError('template_in_the_way', text), text.inTheWay)
    assert.equal(focusTemplateBotError('other', text), null)
    assert.equal(focusTemplateBotError(undefined, text), null)
  }
})

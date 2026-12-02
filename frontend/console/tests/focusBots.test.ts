import test from 'node:test'
import assert from 'node:assert/strict'

import { botName, botRefusal, cardBot, defaultBotFor, hasBots, messageRecipient, selfReviewStages, stageBot, templateTeam, turnBot, workingBot } from '../src/lib/focusBots.ts'
import { changeCards, stepperItems } from '../src/lib/focus.ts'
import { focusEn, focusKo } from '../src/i18n/sections/focus.ts'
import type { FocusPipeline, FocusStage } from '../src/lib/types.ts'

function team(extra: Partial<FocusPipeline> = {}, stages?: FocusStage[]): FocusPipeline {
  return {
    version: 1,
    session_id: 's1',
    goal: 'g',
    current: 'plan',
    stages: stages ?? [
      { id: 'plan', status: 'active', iteration: 1, bot: 'planner' },
      { id: 'build', status: 'pending', iteration: 0, bot: 'maker', bot_default: true },
      { id: 'review', status: 'pending', iteration: 0, bot: 'reviewer', bot_default: true },
    ],
    open_gate: '',
    cards: [],
    updated_at: '2026-12-01T00:00:00Z',
    bots: [{ id: 'planner', name: 'Planner' }, { id: 'maker', name: 'Maker' }, { id: 'reviewer', name: 'Reviewer' }],
    ...extra,
  }
}

const plain: FocusPipeline = { ...team(), bots: undefined, stages: [{ id: 'plan', status: 'active', iteration: 1 }] }

test('each stage shows its bot, and a built-in the server chose as the usual team', () => {
  const p = team()
  assert.equal(stageBot(p, 'plan', focusEn.bots), 'Planner')
  assert.equal(stageBot(p, 'build', focusEn.bots), 'Same team as usual (Maker)')
  assert.equal(stageBot(p, 'build', focusKo.bots), '평소 팀 그대로 (Maker)')
  assert.equal(stageBot(plain, 'plan', focusEn.bots), '')
  assert.equal(botName(p, 'stranger'), 'stranger')
  assert.deepEqual(stepperItems(p, focusEn.stages, focusEn.templates, focusEn.bots).map((s) => s.bot), ['Planner', 'Same team as usual (Maker)', 'Same team as usual (Reviewer)'])
  assert.equal(stepperItems(plain)[0].bot, undefined)
})

test('the working bot is the one the owed turn goes to, while the task runs', () => {
  assert.equal(workingBot(team({ worker: 'maker' })), 'Maker')
  assert.equal(workingBot(team()), null)
  const stopped = team({ worker: 'maker' })
  stopped.stages[0] = { ...stopped.stages[0], status: 'blocked' }
  assert.equal(workingBot(stopped), null)
  assert.equal(workingBot({ ...plain, worker: 'maker' }), null)
})

test('a typed message goes where the server sends it, or nowhere', () => {
  assert.equal(messageRecipient(team({ worker: 'maker' })), 'Maker')
  // Nothing owed yet: the current stage's bot while it runs.
  assert.equal(messageRecipient(team()), 'Planner')
  // Stopped or finished: the last bot that worked, or none.
  const stopped = team({ worker: 'reviewer' })
  stopped.stages[0] = { ...stopped.stages[0], status: 'blocked' }
  assert.equal(messageRecipient(stopped), 'Reviewer')
  const none = team()
  none.stages[0] = { ...none.stages[0], status: 'blocked' }
  assert.equal(messageRecipient(none), null)
  assert.equal(messageRecipient(plain), null)
  assert.equal(hasBots(plain), false)
})

test('a reviewing stage with no build stage before it reviews its own fixes', () => {
  assert.deepEqual(selfReviewStages(team()), [])
  const skipped = team()
  skipped.stages[1] = { ...skipped.stages[1], status: 'skipped' }
  assert.deepEqual(selfReviewStages(skipped), ['review'])
  const noBuild = team({}, [
    { id: 'plan', status: 'active', iteration: 1, bot: 'planner' },
    { id: 'check', kind: 'review', status: 'pending', iteration: 0, bot: 'reviewer' },
    { id: 'pr_review', status: 'skipped', iteration: 0, bot: 'reviewer' },
  ])
  assert.deepEqual(selfReviewStages(noBuild), ['check'])
  assert.deepEqual(selfReviewStages(plain), [])
})

test('a turn and a card name their bot only in a pipeline with bots', () => {
  const p = team({ turn_log: [{ turn_id: 't1', bot: 'maker', stage: 'build', iteration: 1, at: '' }] })
  assert.equal(turnBot(p, 't1')?.bot, 'maker')
  assert.equal(turnBot(p, 't2'), null)
  assert.equal(turnBot(null, 't1'), null)
  const card = { id: 'c', kind: 'report' as const, stage: 'plan', turn: 1, title: 't', state: 'unseen' as const, created_at: '', bot: 'planner' }
  assert.equal(cardBot(p, card), 'planner')
  assert.equal(cardBot(plain, card), null)
  const [change] = changeCards([{ turnId: 't1', turn: 1, stage: 'build', bot: 'maker', at: '', files: [{ path: 'a', status: 'M', additions: 1, deletions: 0 }] }], new Set())
  assert.equal(change.bot, 'maker')
  const [none] = changeCards([{ turnId: 't2', turn: 1, stage: 'build', at: '', files: [{ path: 'a', status: 'M', additions: 1, deletions: 0 }] }], new Set())
  assert.equal(none.bot, undefined)
})

test('the new task shows the team a template with bots starts with, and a refusal in plain words', () => {
  const label = (id: string) => id.toUpperCase()
  const tpl = { id: 't', name: 'T', builtin: false, stages: [{ id: 'plan', bot: 'leader' }, { id: 'make', kind: 'build' as const }, { id: 'check', kind: 'review' as const }, { id: 'merge' }] }
  assert.deepEqual(templateTeam(tpl, label, focusEn.bots), ['PLAN: leader', 'MAKE: Same team as usual (maker)', 'CHECK: Same team as usual (reviewer)', 'MERGE: Same team as usual (maker)'])
  assert.deepEqual(templateTeam({ ...tpl, stages: tpl.stages.map(({ id }) => ({ id })) }, label, focusEn.bots), [])
  assert.equal(defaultBotFor('pr_review'), 'reviewer')
  assert.equal(defaultBotFor('pr'), 'maker')
  assert.equal(defaultBotFor('other'), '')
  assert.equal(botRefusal('bots_default_conflict', focusEn.bots), focusEn.bots.refusals.bots_default_conflict)
  assert.equal(botRefusal('bots_not_available', focusKo.bots), focusKo.bots.refusals.bots_not_available)
  assert.equal(botRefusal('goal is required', focusEn.bots), '')
  assert.equal(botRefusal(undefined, focusEn.bots), '')
  // Never an object's own built-in property.
  assert.equal(botRefusal('toString', focusEn.bots), '')
  assert.equal(botRefusal('constructor', focusEn.bots), '')
})

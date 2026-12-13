import test from 'node:test'
import assert from 'node:assert/strict'

import {
  acknowledgeable,
  changeCards,
  deckFor,
  excerptLines,
  mustHandle,
  orderCards,
  pipelinePhase,
  planEdits,
  progressLine,
  promoteDraft,
  reportCardText,
  qaThreads,
  focusOwnsShortcut,
  stepperItems,
  stripFocusBlocks,
  stripFocusStage,
  turnIndex,
  turnSlice,
  triageProgress,
  findingEntry,
  stageKindOf,
  turnStage,
  defaultSecondOpinionTier,
  findingReviewBadges,
  secondOpinionNotice,
  secondOpinionTierChoices,
  harnessNotice,
  e2ePassedNotice,
  e2eScriptNotice,
  promotionNotice,
  defaultExecTier,
  execTierChoices,
  engineSwitchNotice,
  execTierNotice,
} from '../src/lib/focus.ts'
import { userVisibleText } from '../src/lib/consoleContext.ts'
import { focusEn, focusKo } from '../src/i18n/sections/focus.ts'
import type { ChatEvent, FocusCard, FocusPipeline, SessionMessage } from '../src/lib/types.ts'

function card(id: string, kind: FocusCard['kind'], extra: Partial<FocusCard> = {}): FocusCard {
  return { id, kind, stage: 'build', turn: 1, title: id, state: 'unseen', created_at: '2026-10-01T00:00:00Z', ...extra }
}

function pipeline(extra: Partial<FocusPipeline> = {}): FocusPipeline {
  return {
    version: 1,
    session_id: 's1',
    goal: 'g',
    current: 'plan',
    stages: [
      { id: 'plan', status: 'active', iteration: 1 },
      { id: 'build', status: 'pending', iteration: 0 },
      { id: 'review', status: 'pending', iteration: 0 },
      { id: 'pr', status: 'pending', iteration: 0 },
      { id: 'pr_review', status: 'pending', iteration: 0 },
      { id: 'merge', status: 'pending', iteration: 0 },
    ],
    cards: [],
    updated_at: '2026-10-01T00:00:00Z',
    ...extra,
  }
}

test('orderCards: kind priority, unseen before seen; handled kinds oldest first, informational newest first; decided last', () => {
  const cards = [
    card('change', 'change'),
    card('report-seen', 'report', { state: 'seen' }),
    card('report-new', 'report', { created_at: '2026-10-01T00:00:02Z' }),
    card('report-old', 'report', { created_at: '2026-10-01T00:00:01Z' }),
    card('failure', 'failure'),
    card('finding', 'finding'),
    card('gate-done', 'gate', { state: 'decided', decision: 'approve' }),
    card('decision-new', 'decision', { created_at: '2026-10-01T00:00:02Z' }),
    card('decision-old', 'decision', { created_at: '2026-10-01T00:00:01Z' }),
    card('gate', 'gate'),
    card('notice', 'notice'),
  ]
  assert.deepEqual(orderCards(cards).map((c) => c.id), [
    // Decisions are answered in the order asked; the latest report leads.
    'gate', 'decision-old', 'decision-new', 'finding', 'failure', 'notice', 'report-new', 'report-old', 'report-seen', 'change', 'gate-done',
  ])
  // Both reports already seen (a card on screen is marked seen at once):
  // the newer one still comes first.
  const seen = orderCards([
    card('old', 'report', { state: 'seen', created_at: '2026-10-01T00:00:01Z' }),
    card('new', 'report', { state: 'seen', created_at: '2026-10-01T00:00:09Z' }),
  ])
  assert.deepEqual(seen.map((c) => c.id), ['new', 'old'])
  // Never mutates its input.
  assert.equal(cards[0].id, 'change')
})

test('mustHandle: gates, decisions and findings until decided', () => {
  assert.equal(mustHandle(card('a', 'gate')), true)
  assert.equal(mustHandle(card('a', 'decision', { state: 'seen' })), true)
  assert.equal(mustHandle(card('a', 'finding')), true)
  assert.equal(mustHandle(card('a', 'finding', { state: 'decided' })), false)
  for (const kind of ['report', 'change', 'failure', 'notice'] as const) assert.equal(mustHandle(card('a', kind)), false)
})

test('acknowledgeable: undecided report, change, failure and notice cards', () => {
  const cards = [card('r', 'report'), card('c', 'change', { state: 'seen' }), card('f', 'failure'), card('n', 'notice'), card('d', 'decision'), card('x', 'report', { state: 'decided' })]
  assert.deepEqual(acknowledgeable(cards).map((c) => c.id), ['r', 'c', 'f', 'n'])
})

test('stepperItems marks the current stage and carries iterations and labels', () => {
  const p = pipeline({
    current: 'build',
    stages: [
      { id: 'plan', status: 'done', iteration: 1 },
      { id: 'build', status: 'active', iteration: 2, limit: 3 },
      { id: 'review', status: 'skipped', iteration: 0 },
      { id: 'pr', status: 'pending', iteration: 0 },
      { id: 'pr_review', status: 'pending', iteration: 0 },
      { id: 'merge', status: 'pending', iteration: 0 },
    ],
  })
  const items = stepperItems(p)
  assert.deepEqual(items[1], { id: 'build', label: 'Build', status: 'active', iteration: 2, current: true })
  assert.deepEqual(items.map((i) => i.current), [false, true, false, false, false, false])
  assert.equal(items[2].status, 'skipped')
  assert.equal(stepperItems(p, focusKo.stages)[0].label, '계획')
})

test('pipelinePhase mirrors Pipeline.Active: active, finished or stopped', () => {
  assert.equal(pipelinePhase(pipeline()), 'active')
  const finished = pipeline({ current: 'merge', stages: pipeline().stages.map((s) => ({ ...s, status: s.id === 'plan' ? 'done' : 'skipped' })) })
  finished.stages[5] = { id: 'merge', status: 'done', iteration: 1 }
  assert.equal(pipelinePhase(finished), 'finished')
  const stopped = pipeline()
  stopped.stages[0] = { id: 'plan', status: 'blocked', iteration: 1 }
  assert.equal(pipelinePhase(stopped), 'stopped')
})

test('deckFor keeps the stage cards in deck order', () => {
  const cards = [card('r', 'report'), card('g', 'gate', { stage: 'plan' }), card('d', 'decision')]
  assert.deepEqual(deckFor(cards, 'build').map((c) => c.id), ['d', 'r'])
  assert.deepEqual(deckFor(cards, 'plan').map((c) => c.id), ['g'])
})

test('progressLine: stage verb, files changed, current activity', () => {
  const events: ChatEvent[] = [
    { type: 'turn_started' },
    { type: 'file_change', path: 'a.go', op: 'modify' },
    { type: 'file_change', path: 'b.go', op: 'create' },
    { type: 'file_change', path: 'a.go', op: 'modify' },
    { type: 'provider_tool', tool_name: 'Edit', tool_call_id: 't1', tool_args_preview: '{"file_path":"c.go"}' },
    { type: 'provider_tool_result', tool_call_id: 't1' },
    { type: 'status', phase: 'before_tool_call', tool_name: 'exec', tool_call_id: 't2', tool_args_preview: '{"command":"make test"}' },
  ]
  assert.equal(progressLine(events, { stage: 'build' }), 'Implementing · 3 files changed · running tests')
  // The finished test call leaves the reply being written.
  const after = [...events, { type: 'status', phase: 'after_tool_call', tool_call_id: 't2' }, { type: 'delta', text: 'ok' }]
  assert.equal(progressLine(after, { stage: 'build' }), 'Implementing · 3 files changed · writing')
  assert.equal(progressLine([], {}), 'Working')
  assert.equal(progressLine([{ type: 'provider_tool', tool_name: 'Read', tool_call_id: 'r', tool_args_preview: '{"file_path":"x"}' }], { stage: 'plan' }), 'Planning · reading code')
  assert.equal(progressLine([{ type: 'provider_tool', tool_name: 'Write', tool_call_id: 'w', tool_args_preview: '{"file_path":"src/x.ts"}' }]), 'Working · editing x.ts')
  assert.equal(progressLine([{ type: 'permission_request', request_id: 'p' }]), 'Working · waiting for approval')
  assert.equal(progressLine([{ type: 'reasoning_delta', text: 'hm' }]), 'Working · thinking')
  // A checkpoint's count wins when larger than the files seen streaming.
  assert.equal(progressLine([{ type: 'checkpoint', files: 4 }]), 'Working · 4 files changed')
  assert.equal(progressLine([], { stage: 'build', text: focusKo.progress }), '구현 중')
})

test('stripFocusStage drops only the trailing stage guidance block', () => {
  const guided = 'add a flag\n\n<focus-stage>\nFocus mode — current stage: plan.\n</focus-stage>'
  assert.equal(stripFocusStage(guided), 'add a flag')
  assert.equal(stripFocusStage('plain'), 'plain')
  assert.equal(stripFocusStage('<focus-stage>\nonly guidance\n</focus-stage>'), '')
  // The user's own words mentioning the tag stay.
  const typed = 'why does <focus-stage> show up? and what is </focus-stage>?'
  assert.equal(stripFocusStage(typed), typed)
  assert.equal(stripFocusStage(`${typed}\n\n<focus-stage>\nx\n</focus-stage>`), typed)
  // A block that is not the trailing suffix stays.
  const quoted = 'see:\n\n<focus-stage>\nx\n</focus-stage>\n\nthen more words'
  assert.equal(stripFocusStage(quoted), quoted)
})

test('userVisibleText also drops <focus-stage>, between console context and review notes', () => {
  const ctx = '<console-context>\nCurrent console area: Focus.\n</console-context>'
  const stage = '<focus-stage>\nFocus mode — current stage: build.\n</focus-stage>'
  const notes = '<review-notes>\nNotes\n1. a.txt\nComment: x\n</review-notes>'
  assert.equal(userVisibleText(`fix it\n\n${ctx}\n\n${stage}\n\n${notes}`), 'fix it')
  assert.equal(userVisibleText(`fix it\n\n${stage}`), 'fix it')
})

test('stripFocusBlocks folds focus blocks out of assistant text, outside code fences only', () => {
  const reply = 'Here is the plan.\n\n<focus-plan>{"goal":"x","tasks":[]}</focus-plan>'
  assert.equal(stripFocusBlocks(reply), 'Here is the plan.')
  assert.equal(stripFocusBlocks('a <focus-report>{}</focus-report> b <focus-findings>[]</focus-findings>'), 'a  b')
  // Quoting the format inside a fence stays visible.
  const quoted = 'Format:\n```\n<focus-pr>{"title":"…"}</focus-pr>\n```'
  assert.equal(stripFocusBlocks(quoted), quoted)
  assert.equal(stripFocusBlocks('ok <focus-stage>x</focus-stage>'), 'ok')
  assert.equal(stripFocusBlocks('nothing here'), 'nothing here')
})

test('stripFocusBlocks pairs a close tag with the nearest open tag, like the server', () => {
  // An inline mention of the tag before the real block keeps the prose.
  const mention = 'I will end with a <focus-report> block as asked.\n\nDone.\n\n<focus-report>{"summary":"s"}</focus-report>'
  assert.equal(stripFocusBlocks(mention), 'I will end with a <focus-report> block as asked.\n\nDone.')
  // A mention after the block stays too.
  const after = 'Done.\n\n<focus-report>{"summary":"s"}</focus-report>\n\nThe <focus-report> above is the summary.'
  assert.equal(stripFocusBlocks(after), 'Done.\n\nThe <focus-report> above is the summary.')
  // A stray mention of an unfinished block in a finished message stays.
  assert.equal(stripFocusBlocks('Use <focus-plan> next time.'), 'Use <focus-plan> next time.')
})

test('stripFocusBlocks hides a block still streaming only while the message streams', () => {
  const partial = 'Done.\n<focus-report>{"summary":"ha'
  assert.equal(stripFocusBlocks(partial, { streaming: true }), 'Done.')
  assert.equal(stripFocusBlocks('Done.\n<focus-rep', { streaming: true }), 'Done.')
  // A finished message keeps it: the server found no block there either.
  assert.equal(stripFocusBlocks(partial), partial)
  // While streaming, a complete block before the open one is stripped too.
  assert.equal(stripFocusBlocks('a <focus-plan>{}</focus-plan> b <focus-report>{"s', { streaming: true }), 'a  b')
})

const history: SessionMessage[] = [
  { id: 'u1', role: 'user', content: 'goal\n\n<focus-stage>\nFocus mode — current stage: plan.\n</focus-stage>', timestamp: '' },
  { id: 'a1', role: 'assistant', content: 'plan', timestamp: '' },
  { id: 'u2', role: 'user', content: 'Plan approved.\n\n<focus-stage>\nFocus mode — current stage: build (iteration 1 of 3).\n</focus-stage>', timestamp: '' },
  { id: 't2', role: 'tool', content: 'ok', timestamp: '', tool_name: 'exec' },
  { id: 'a2', role: 'assistant', content: 'built', timestamp: '' },
  { id: 'u3', role: 'user', content: 'thanks', timestamp: '' },
]

test('turnSlice and turnIndex find a card turn in the transcript', () => {
  assert.deepEqual(turnSlice(history, 2).map((m) => m.id), ['u2', 't2', 'a2'])
  assert.deepEqual(turnSlice(history, 3).map((m) => m.id), ['u3'])
  assert.deepEqual(turnSlice(history, 0), [])
  assert.deepEqual(turnSlice(history, 9), [])
  assert.equal(turnIndex(history, 'u2'), 2)
  assert.equal(turnIndex(history, 'nope'), 0)
})

test('turnStage reads the stage the guidance was written for', () => {
  assert.equal(turnStage(history[0].content), 'plan')
  assert.equal(turnStage(history[2].content), 'build')
  assert.equal(turnStage('no guidance'), null)
})

test('changeCards makes one card per turn with its files, acknowledged together', () => {
  const turns = [
    {
      turnId: 'u2', turn: 2, stage: 'build' as const, at: '2026-10-01T00:00:05Z',
      files: [
        { path: 'a.go', status: 'modified', additions: 2, deletions: 1, patch: '@@ -1 +1 @@\n-a\n+b\n' },
        { path: 'b.go', status: 'added', additions: 3, deletions: 0 },
      ],
    },
    { turnId: 'u3', turn: 3, stage: 'build' as const, at: '2026-10-01T00:00:06Z', files: [{ path: 'c.go', status: 'deleted', additions: 0, deletions: 4 }] },
  ]
  const cards = changeCards(turns, new Set(['change:u3']))
  assert.deepEqual(cards.map((c) => [c.id, c.kind, c.stage, c.turn, c.state]), [
    ['change:u2', 'change', 'build', 2, 'unseen'],
    ['change:u3', 'change', 'build', 3, 'decided'],
  ])
  const payload = cards[0].payload as { turn_id: string; additions: number; deletions: number; files: { path: string }[] }
  assert.equal(payload.turn_id, 'u2')
  assert.deepEqual([payload.additions, payload.deletions], [5, 1])
  assert.deepEqual(payload.files.map((f) => f.path), ['a.go', 'b.go'])
  // Acknowledgements kept per file before (one card per file) still count.
  assert.equal(changeCards(turns.slice(0, 1), new Set(['change:u2:a.go', 'change:u2:b.go']))[0].state, 'decided')
  assert.equal(changeCards(turns.slice(0, 1), new Set(['change:u2:a.go']))[0].state, 'unseen')
})

test('planEdits applies stage skips and edited verification commands', () => {
  const plan = { goal: 'g', tasks: [{ title: 't', done: 'd' }], stages: ['plan', 'build', 'review', 'pr', 'merge'] as FocusPipeline['current'][], verify: ['make test'] }
  const edits = planEdits(plan, { skipped: new Set(['review', 'plan']), verify: ' make test \n\n go vet ./... \n' })
  assert.deepEqual(edits.stages, ['plan', 'build', 'pr', 'merge'])
  assert.deepEqual(edits.verify, ['make test', 'go vet ./...'])
  assert.deepEqual(plan.stages, ['plan', 'build', 'review', 'pr', 'merge'])
})

test('Advanced chat surfaces hide focus blocks: transcript, side panel, auto title', async () => {
  const { transcriptChatMessages } = await import('../src/lib/transcriptMessages.ts')
  const { historyMessages } = await import('../src/lib/sideSession.ts')
  const saved: SessionMessage[] = [
    { id: 'u1', role: 'user', content: 'ship it\n\n<focus-stage>\nFocus mode — current stage: plan.\n</focus-stage>', timestamp: '' },
    { id: 'a1', role: 'assistant', content: '<focus-plan>{"goal":"g"}</focus-plan>', timestamp: '' },
    { id: 'a2', role: 'assistant', content: 'Done.\n\n<focus-report>{"summary":"s"}</focus-report>', timestamp: '' },
  ]
  // The block-only reply has nothing to show; the user bubble strips itself.
  assert.deepEqual(transcriptChatMessages(saved).map((m) => m.id), ['u1', 'a2'])
  assert.deepEqual(historyMessages(saved).map((m) => m.text), ['ship it', 'Done.'])
})

test('routes: /console/focus is the focus home, /console/focus/<id> a pipeline', async () => {
  const { resolveRoute } = await import('../src/lib/router.ts')
  assert.deepEqual(resolveRoute('/console/focus'), { view: 'focus' })
  assert.deepEqual(resolveRoute('/console/focus/'), { view: 'focus' })
  assert.deepEqual(resolveRoute('/console/focus/abc%20d'), { view: 'focus', sessionId: 'abc d' })
  assert.deepEqual(resolveRoute('/console/focus/abc/x'), { view: 'focus', sessionId: 'abc' })
  assert.deepEqual(resolveRoute('/console/focus/chat/s%201'), { view: 'focus', chatId: 's 1' })
  assert.deepEqual(resolveRoute('/console/focus/chat'), { view: 'focus' })
})

test('defaultModeRedirect lands /console on the focus home only when focus is the default', async () => {
  const { defaultModeRedirect } = await import('../src/lib/focus.ts')
  assert.equal(defaultModeRedirect('focus', { view: 'board' }), '/console/focus')
  assert.equal(defaultModeRedirect('advanced', { view: 'board' }), null)
  assert.equal(defaultModeRedirect('', { view: 'board' }), null)
  assert.equal(defaultModeRedirect('focus', { view: 'chat' }), null)
  assert.equal(defaultModeRedirect(undefined, { view: 'board' }), null)
  assert.equal(defaultModeRedirect('easy', { view: 'board' }), '/console/easy')
  assert.equal(defaultModeRedirect('easy', { view: 'chat' }), null)
})

test('setupRedirect sets up on the focus board for a new install, easy mode for easy, the wizard otherwise', async () => {
  const { setupRedirect } = await import('../src/lib/focus.ts')
  assert.equal(setupRedirect('focus', { view: 'board' }), '/console/focus')
  assert.equal(setupRedirect('focus', { view: 'chat' }), '/console/focus')
  assert.equal(setupRedirect('focus', { view: 'focus', sessionId: 's1' }), '/console/focus')
  assert.equal(setupRedirect('focus', { view: 'focus', templates: true }), '/console/focus')
  assert.equal(setupRedirect('easy', { view: 'board' }), '/console/easy')
  assert.equal(setupRedirect('easy', { view: 'chat' }), '/console/easy')
  assert.equal(setupRedirect(undefined, { view: 'board' }), '/console/onboarding')
  assert.equal(setupRedirect('advanced', { view: 'board' }), '/console/onboarding')
  // Each stays where it is.
  assert.equal(setupRedirect('focus', { view: 'focus' }), null)
  assert.equal(setupRedirect('easy', { view: 'onboarding' }), null)
  assert.equal(setupRedirect(undefined, { view: 'easy' }), null)
})

test('setupRedirect with focus mode only sets up on the focus board whatever the default mode', async () => {
  const { setupRedirect } = await import('../src/lib/focus.ts')
  assert.equal(setupRedirect(undefined, { view: 'board' }, false), '/console/focus')
  assert.equal(setupRedirect('advanced', { view: 'chat' }, false), '/console/focus')
  assert.equal(setupRedirect('easy', { view: 'board' }, false), '/console/focus')
  assert.equal(setupRedirect('easy', { view: 'focus', release: true }, false), '/console/focus')
  assert.equal(setupRedirect('easy', { view: 'focus' }, false), null)
  assert.equal(setupRedirect(undefined, { view: 'easy' }, false), null)
  assert.equal(setupRedirect(undefined, { view: 'onboarding' }, false), null)
})

test('expertModeFromHealth shows every screen only on an explicit true', async () => {
  const { expertModeFromHealth } = await import('../src/lib/focus.ts')
  assert.equal(expertModeFromHealth({ console_expert_mode: true }), true)
  assert.equal(expertModeFromHealth({ console_expert_mode: false }), false)
  assert.equal(expertModeFromHealth({ console_expert_mode: 'true' }), false)
  assert.equal(expertModeFromHealth({}), false)
  assert.equal(expertModeFromHealth(null), false)
  assert.equal(expertModeFromHealth(undefined), false)
})

test('focusOnlyRedirect sends every workbench and system address to the focus board', async () => {
  const { focusOnlyRedirect } = await import('../src/lib/focus.ts')
  const { resolveRoute } = await import('../src/lib/router.ts')
  const outside = [
    '/console', '/console/system', '/console/chat', '/console/memory', '/console/config', '/console/ops',
    '/console/cron', '/console/logs', '/console/analytics', '/console/extensions', '/console/pulse',
    '/console/reflection', '/console/channels', '/console/tasks', '/console/agentruntime', '/console/sysprompt',
    '/console/no-such-page',
  ]
  for (const path of outside) {
    assert.equal(focusOnlyRedirect(false, resolveRoute(path)), '/console/focus', path)
    // "Show all screens" on: the console is as it was.
    assert.equal(focusOnlyRedirect(true, resolveRoute(path)), null, path)
  }
  // Focus mode's own screens, the wizard the setup panel opens, and vibe
  // mode by its address (frozen, nothing links to it) stay. A chat address
  // naming a session is looked up by App.svelte (chatLinkAddress).
  for (const path of [
    '/console/focus', '/console/focus/abc', '/console/focus/release', '/console/focus/templates',
    '/console/onboarding', '/console/onboarding?reentry=1', '/console/easy', '/console/easy/p1', '/console/chat/abc',
  ]) {
    assert.equal(focusOnlyRedirect(false, resolveRoute(path)), null, path)
  }
})

test('chatLinkSession names a chat address\'s session only with focus mode only, once set up', async () => {
  const { chatLinkSession } = await import('../src/lib/focus.ts')
  assert.equal(chatLinkSession(false, false, { view: 'chat', sessionId: 's1' }), 's1')
  assert.equal(chatLinkSession(true, false, { view: 'chat', sessionId: 's1' }), '')
  assert.equal(chatLinkSession(false, true, { view: 'chat', sessionId: 's1' }), '')
  assert.equal(chatLinkSession(false, false, { view: 'chat' }), '')
  assert.equal(chatLinkSession(false, false, { view: 'focus', sessionId: 's1' }), '')
  // Every screen shown: only an address from outside the console is checked.
  assert.equal(chatLinkSession(true, false, { view: 'chat', sessionId: 's1' }, true), 's1')
  assert.equal(chatLinkSession(true, false, { view: 'chat', sessionId: 's1' }, false), '')
  assert.equal(chatLinkSession(true, true, { view: 'chat', sessionId: 's1' }, true), '')
})

test('focusChatAddress moves only a focus chat to its own screen with every screen shown', async () => {
  const { focusChatAddress } = await import('../src/lib/focusChatLink.ts')
  assert.equal(await focusChatAddress('c 1', 8000, async () => ({ session_id: 'c 1' })), '/console/focus/chat/c%201')
  assert.equal(await focusChatAddress('s1', 8000, async () => { throw new Error('404') }), null)
  assert.equal(await focusChatAddress('s1', 5, () => new Promise(() => {})), null)
})

test('chatLinkAddress opens the session\'s pipeline, its focus chat, or the board when it is neither', async () => {
  const { chatLinkAddress } = await import('../src/lib/focusChatLink.ts')
  const noChat = async () => { throw new Error('404') }
  assert.equal(await chatLinkAddress('a b', async () => ({ session_id: 'a b' }), 8000, noChat), '/console/focus/a%20b')
  assert.equal(await chatLinkAddress('s1', async () => { throw new Error('404') }, 8000, noChat), '/console/focus')
  assert.equal(await chatLinkAddress('s1', () => new Promise(() => {}), 5, noChat), '/console/focus')
  assert.equal(await chatLinkAddress('c 1', async () => { throw new Error('404') }, 8000, async () => ({ session_id: 'c 1' })), '/console/focus/chat/c%201')
})

test('deckCursor keeps the card being read; only a new card that outranks it takes the screen', async () => {
  const { deckCursor } = await import('../src/lib/focus.ts')
  const c = (id: string, kind: FocusCard['kind'], state: FocusCard['state'] = 'unseen') => ({ id, kind, state })
  // Nothing known yet: the first card.
  assert.equal(deckCursor(new Set(), [c('c4', 'gate'), c('c2', 'report')], null), 'c4')
  // c4 marked seen reorders the deck; the cursor stays on c4.
  assert.equal(deckCursor(new Set(['c4', 'c2']), [c('c2', 'report'), c('c4', 'report', 'seen')], 'c4'), 'c4')
  // A gate arrives while a report is read: the gate takes the screen.
  assert.equal(deckCursor(new Set(['c2']), [c('g', 'gate'), c('c2', 'report', 'seen')], 'c2'), 'g')
  // Change cards finish loading while a report is read: the report stays.
  assert.equal(deckCursor(new Set(['r']), [c('r', 'report', 'seen'), c('change:u1', 'change'), c('change:u2', 'change')], 'r'), 'r')
  // A new report arrives while an older, already seen one is read: the new one.
  assert.equal(deckCursor(new Set(['old']), [c('new', 'report'), c('old', 'report', 'seen')], 'old'), 'new')
  // A new report while an open decision is read: the decision stays.
  assert.equal(deckCursor(new Set(['d']), [c('d', 'decision'), c('r', 'report')], 'd'), 'd')
  // The card read was handled: the newcomer.
  assert.equal(deckCursor(new Set(['d']), [c('r', 'report'), c('d', 'decision', 'decided')], 'd'), 'r')
  // The pinned card left the deck (or none was pinned): a newcomer, else the first.
  assert.equal(deckCursor(new Set(['c2', 'c4']), [c('c2', 'report')], 'c4'), 'c2')
  assert.equal(deckCursor(new Set(['c2', 'c4']), [c('c4', 'gate'), c('c2', 'report')], null), 'c4')
  assert.equal(deckCursor(new Set(['c2']), [], 'c2'), null)
})

test('onboardingModeUpdate writes focus only when no mode is set', async () => {
  const { onboardingModeUpdate } = await import('../src/lib/focus.ts')
  assert.deepEqual(onboardingModeUpdate({}), { console_default_mode: 'focus' })
  assert.deepEqual(onboardingModeUpdate({ console_default_mode: '' }), { console_default_mode: 'focus' })
  assert.deepEqual(onboardingModeUpdate({ console_default_mode: '  ' }), { console_default_mode: 'focus' })
  assert.equal(onboardingModeUpdate({ console_default_mode: 'advanced' }), null)
  assert.equal(onboardingModeUpdate({ console_default_mode: 'focus' }), null)
  // Config unreadable: the mode is unknown, so nothing is written.
  assert.equal(onboardingModeUpdate(null), null)
})

test('deckOrder keeps the order on screen until cards arrive or leave', async () => {
  const { deckOrder } = await import('../src/lib/focus.ts')
  // First look: the sorted order.
  assert.deepEqual(deckOrder([], ['a', 'b', 'c']), ['a', 'b', 'c'])
  // a was marked seen and sorts last now; the order on screen stays.
  assert.deepEqual(deckOrder(['a', 'b', 'c'], ['b', 'c', 'a']), ['a', 'b', 'c'])
  // A card arrives: the new sorted order.
  assert.deepEqual(deckOrder(['a', 'b', 'c'], ['d', 'b', 'c', 'a']), ['d', 'b', 'c', 'a'])
  // A card leaves: the new sorted order.
  assert.deepEqual(deckOrder(['a', 'b', 'c'], ['c', 'a']), ['c', 'a'])
})

test('focusChrome hides the app sidebar and the companion on focus routes only', async () => {
  const { focusChromeHidden } = await import('../src/lib/focus.ts')
  const { resolveRoute } = await import('../src/lib/router.ts')
  assert.equal(focusChromeHidden(resolveRoute('/console/focus')), true)
  assert.equal(focusChromeHidden(resolveRoute('/console/focus/abc')), true)
  assert.equal(focusChromeHidden(resolveRoute('/console')), false)
  assert.equal(focusChromeHidden(resolveRoute('/console/chat/abc')), false)
  // Without expert mode there is no workbench navigation on any route.
  assert.equal(focusChromeHidden(resolveRoute('/console'), false), true)
  assert.equal(focusChromeHidden(resolveRoute('/console/onboarding'), false), true)
  assert.equal(focusChromeHidden(resolveRoute('/console/chat/abc'), true), false)
})

test('stripFocusBlocks while streaming drops only a partial focus tag at the end', () => {
  for (const tail of ['</', '<f', '<fo', '<foc', '<focu', '<focus', '<focus-', '<focus-rep', '</focus-pl']) {
    assert.equal(stripFocusBlocks(`Done.\n${tail}`, { streaming: true }), 'Done.', tail)
  }
  // A lone "<", or one that is not the start of a focus tag, stays.
  for (const tail of ['a <', 'a <fx', 'a <b', 'a <focusx']) {
    assert.equal(stripFocusBlocks(tail, { streaming: true }), tail, tail)
  }
})

test('routes: /console/focus/release is the release train, not a session', async () => {
  const { resolveRoute } = await import('../src/lib/router.ts')
  assert.deepEqual(resolveRoute('/console/focus/release'), { view: 'focus', release: true })
  assert.deepEqual(resolveRoute('/console/focus/release/'), { view: 'focus', release: true })
  assert.deepEqual(resolveRoute('/console/focus/settings'), { view: 'focus', settings: true })
  assert.deepEqual(resolveRoute('/console/focus/releases'), { view: 'focus', sessionId: 'releases' })
})

test('progressLine shows the verification step the driver streams', () => {
  const events: ChatEvent[] = [
    { type: 'status', phase: 'stream_open' },
    { type: 'focus_progress', phase: 'verifying', command: 'make test', index: 1, total: 2 },
  ]
  assert.equal(progressLine(events, { stage: 'build' }), 'Implementing · verifying make test (1/2)')
  // Between commands the last one finished; the next one is announced.
  events.push({ type: 'focus_progress', phase: 'verified', command: 'make test', index: 1, total: 2, passed: false, exit_code: 1 })
  assert.equal(progressLine(events, { stage: 'build' }), 'Implementing · verifying (1/2 done)')
  events.push({ type: 'focus_progress', phase: 'verifying', command: 'npm run check', index: 2, total: 2 })
  assert.equal(progressLine(events, { stage: 'build', text: focusKo.progress }), '구현 중 · npm run check 검증 중 (2/2)')
})

test('progressLine marks a skipped end-to-end goal (no computer_use backend), not a failure', () => {
  const events: ChatEvent[] = [
    { type: 'focus_progress', phase: 'verifying', command: '@Notes write a note', index: 1, total: 1 },
    { type: 'focus_progress', phase: 'verified', command: '@Notes write a note', index: 1, total: 1, passed: true, e2e_skipped: true },
  ]
  assert.equal(
    progressLine(events, { stage: 'review' }),
    'Reviewing · verifying (1/1, computer_use unavailable — skipped)',
  )
  assert.equal(
    progressLine(events, { stage: 'review', text: focusKo.progress }),
    '리뷰 중 · 검증 중 (1/1, computer_use 미설정 — 건너뜀)',
  )
})

test('progressLine says a command a re-verification stopped before was not run, never passed', () => {
  const events: ChatEvent[] = [
    { type: 'focus_progress', phase: 'verified', command: 'make test', index: 1, total: 2, passed: false, exit_code: 1 },
    { type: 'focus_progress', phase: 'not_run', command: 'make console-e2e', index: 2, total: 2, passed: false },
  ]
  assert.equal(
    progressLine(events, { stage: 'review' }),
    'Reviewing · make console-e2e: not run (stopped early) (2/2)',
  )
  assert.equal(
    progressLine(events, { stage: 'review', text: focusKo.progress }),
    '리뷰 중 · make console-e2e: 실행 안 함 (먼저 실패해 중단) (2/2)',
  )
})

test('progressLine says a command passed on the unchanged work tree was skipped', () => {
  const events: ChatEvent[] = [
    { type: 'focus_progress', phase: 'reused', command: 'make lint', index: 1, total: 2, passed: true },
  ]
  assert.equal(
    progressLine(events, { stage: 'build' }),
    'Implementing · make lint: skipped, passed on this unchanged work tree (1/2)',
  )
  assert.equal(
    progressLine(events, { stage: 'build', text: focusKo.progress }),
    '구현 중 · make lint: 건너뜀, 바뀌지 않은 작업 트리에서 이미 통과 (1/2)',
  )
})

const qaHistory: SessionMessage[] = [
  { id: 'u1', role: 'user', content: 'why make test?\n\n<console-context>\nCard c1 …\n</console-context>', timestamp: '' },
  { id: 't1', role: 'tool', content: 'read', timestamp: '' },
  { id: 'a1', role: 'assistant', content: 'Because it covers the parser.', timestamp: '' },
  { id: 'u2', role: 'user', content: 'and c2?\n\n<console-context>\nCard c2\n</console-context>', timestamp: '' },
  { id: 'a2', role: 'assistant', content: 'It is a notice.', timestamp: '' },
  { id: 'u3', role: 'user', content: 'and the e2e?\n\n<console-context>\nCard c1\n</console-context>', timestamp: '' },
]

test('qaThreads threads by the card named in each question, so a compacted transcript still threads right', () => {
  const marked: SessionMessage[] = [
    // The first question was compacted away; qa_turns still says c1:[1, 3].
    { id: 'u2', role: 'user', content: 'and c2?\n\n<console-context>\nfocus-card: c2\nCard c2\n</console-context>', timestamp: '' },
    { id: 'a2', role: 'assistant', content: 'It is a notice.', timestamp: '' },
    { id: 'u3', role: 'user', content: 'and the e2e?\n\n<console-context>\nfocus-card: c1\nCard c1\n</console-context>', timestamp: '' },
    { id: 'a3', role: 'assistant', content: 'Not yet.', timestamp: '' },
  ]
  const threads = qaThreads(marked, { c1: [1, 3], c2: [2] })
  assert.deepEqual(threads.c2, [{ turn: 1, question: 'and c2?', answer: 'It is a notice.' }])
  assert.deepEqual(threads.c1, [{ turn: 2, question: 'and the e2e?', answer: 'Not yet.' }])
})

test('qaThreads threads Q&A turns by card, without the hidden context', () => {
  const threads = qaThreads(qaHistory, { c1: [1, 3], c2: [2] })
  assert.deepEqual(threads.c1, [
    { turn: 1, question: 'why make test?', answer: 'Because it covers the parser.' },
    // The last question is still being answered.
    { turn: 3, question: 'and the e2e?', answer: '' },
  ])
  assert.deepEqual(threads.c2, [{ turn: 2, question: 'and c2?', answer: 'It is a notice.' }])
  assert.deepEqual(qaThreads(qaHistory, undefined), {})
  // A turn the history does not have yet (the answer is still streaming)
  // is left out until it is read.
  assert.deepEqual(qaThreads(qaHistory, { c3: [9] }), { c3: [] })
})

test('promoteDraft turns an answer into an editable instruction draft', () => {
  const draft = promoteDraft('Verification failed: make test (exit 1)', { turn: 1, question: 'why?', answer: 'The fixture path is absolute.\n\nMore detail here.' })
  assert.equal(draft, 'About "Verification failed: make test (exit 1)": The fixture path is absolute.\n\nMore detail here.')
  const long = promoteDraft('t', { turn: 1, question: 'q', answer: 'x'.repeat(2000) })
  assert.ok(long.length < 1300 && long.endsWith('…'))
  assert.equal(promoteDraft('t', { turn: 1, question: 'q', answer: '  ' }, focusKo.qa), '"t" 관련: ')
})

test('the pipeline screen owns `?` (ask about the card); help keeps it elsewhere', () => {
  assert.equal(focusOwnsShortcut('help', { view: 'focus', sessionId: 's1' }), true)
  assert.equal(focusOwnsShortcut('help', { view: 'focus' }), false)
  assert.equal(focusOwnsShortcut('help', { view: 'chat' }), false)
  assert.equal(focusOwnsShortcut('palette', { view: 'focus', sessionId: 's1' }), false)
})

test('triageProgress counts the decided findings of the open triage gate', () => {
  const cards = [
    card('c1', 'finding', { stage: 'review', state: 'decided', decision: 'fix' }),
    card('c2', 'finding', { stage: 'review', state: 'seen' }),
    card('c3', 'finding', { stage: 'review' }),
    card('c4', 'finding', { stage: 'review', state: 'decided', decision: 'dismiss' }),
  ]
  const open = pipeline({ current: 'review', open_gate: 'triage', cards, review: { triage: ['c1', 'c2', 'c3'] } })
  assert.deepEqual(triageProgress(open), { decided: 1, total: 3 })
  assert.equal(triageProgress(pipeline({ current: 'review', cards, review: { triage: ['c1'] } })), null, 'no gate, no progress')
  assert.equal(triageProgress(pipeline({ current: 'review', open_gate: 'triage', cards })), null, 'no triage list')
  assert.equal(triageProgress(null), null)
})

test('findingEntry offers the developer\'s own finding only where a round takes it', () => {
  const at = (current: string, open_gate: FocusPipeline['open_gate'] = '', status = 'active', kind?: string) =>
    findingEntry(pipeline({ current, open_gate, stages: [{ id: current, status, iteration: 1, ...(kind ? { kind } : {}) }] } as Partial<FocusPipeline>))
  assert.equal(at('review'), 'review', 'a review or fix turn runs: it waits for the next triage')
  assert.equal(at('review', 'triage'), 'review')
  assert.equal(at('revise', 'triage', 'active', 'review'), 'review', 'a template stage of review kind')
  assert.equal(at('pr_review'), 'pr_review')
  assert.equal(at('review', 'blocked', 'blocked'), null)
  assert.equal(at('review', '', 'blocked'), null, 'stopped')
  assert.equal(at('pr_review', 'blocked'), null)
  assert.equal(at('merge', 'merge'), null)
  assert.equal(at('build'), null)
  assert.equal(at('review', '', 'done'), null, 'finished')
  assert.equal(findingEntry(null), null)
})

test('excerptLines classifies diff lines and marks the finding line in new-file numbering', () => {
  const excerpt = ['@@ -1,4 +1,5 @@', ' package b', '-var x = 1', '+var x = 2', '+var y = 3', ' func f() {}', '\\ No newline at end of file'].join('\n')
  const lines = excerptLines(excerpt, 3)
  assert.deepEqual(
    lines.map((l) => [l.kind, l.text, l.line ?? null, l.target]),
    [
      ['hunk', '@@ -1,4 +1,5 @@', null, false],
      ['context', ' package b', 1, false],
      ['del', '-var x = 1', null, false],
      ['add', '+var x = 2', 2, false],
      ['add', '+var y = 3', 3, true],
      ['context', ' func f() {}', 4, false],
      ['meta', '\\ No newline at end of file', null, false],
    ],
  )
  assert.equal(excerptLines('', 3).length, 0)
  assert.equal(excerptLines('@@ new file +5 @@\n+a\n+b', 6).find((l) => l.target)?.text, '+b', 'untracked file excerpts number from their header')
})

test('stripFocusBlocks pairs tags like the server when a block quotes a tag in its JSON', () => {
  const other = 'Done.\n\n<focus-report>{"summary":"ok","risks":["a turn without a <focus-findings> block"]}</focus-report>'
  assert.equal(stripFocusBlocks(other), 'Done.')
  const same = 'Done.\n\n<focus-report>{"summary":"ok","risks":["end with one <focus-report> block"]}</focus-report>'
  assert.equal(stripFocusBlocks(same), 'Done.')
  const prose = 'I end with a <focus-report> block.\n\n<focus-report>{"summary":"ok"}</focus-report>'
  assert.equal(stripFocusBlocks(prose), 'I end with a <focus-report> block.')
})

test('reportCardText never repeats the summary under the heading (#1109)', () => {
  // A one-line summary is the heading; nothing below it.
  assert.deepEqual(reportCardText('Built the card.', 'Built the card.'), { heading: 'Built the card.', body: '' })
  // Multi-line: the heading is the first line; the body carries only the rest.
  assert.deepEqual(reportCardText('Built the card.', 'Built the card.\nTests pass.\n\nNo risks.'), {
    heading: 'Built the card.',
    body: 'Tests pass.\n\nNo risks.',
  })
  // Clipped long first line: a label heading, the whole summary below.
  const long = 'Merged PR #1093 with gh pr merge 1093 --squash (no --delete-branch) after confirming the head was still the approved accepted commit.'
  const clipped = Array.from(long).slice(0, 119).join('') + '…'
  assert.deepEqual(reportCardText(clipped, long), { heading: null, body: long })
  assert.deepEqual(reportCardText(clipped, `${long}\nSecond line.`), { heading: null, body: `${long}\nSecond line.` })
  // A card stored by an earlier version: surrounding whitespace in the summary.
  assert.deepEqual(reportCardText('Built the card.', '  Built the card.  \n  Tests pass.\n'), {
    heading: 'Built the card.',
    body: 'Tests pass.',
  })
  assert.deepEqual(reportCardText('Built the card.', '\n  Built the card.\n'), { heading: 'Built the card.', body: '' })
  // The server does not trim the first line: a Markdown hard break or a CRLF ending stays in the title.
  assert.deepEqual(reportCardText('Built the card.  ', 'Built the card.  \nTests pass.'), {
    heading: 'Built the card.',
    body: 'Tests pass.',
  })
  assert.deepEqual(reportCardText('Built the card.\r', 'Built the card.\r\nTests pass.'), {
    heading: 'Built the card.',
    body: 'Tests pass.',
  })
  // No summary: keep the stored title.
  assert.deepEqual(reportCardText('Stage report', ''), { heading: 'Stage report', body: '' })
  assert.deepEqual(reportCardText('Stage report', undefined), { heading: 'Stage report', body: '' })
  // A title unrelated to the summary keeps both as they are.
  assert.deepEqual(reportCardText('Other', 'Summary text.'), { heading: 'Other', body: 'Summary text.' })
})

test('progressLine: the second opinion review step names its tier', () => {
  const events: ChatEvent[] = [{ type: 'focus_progress', phase: 'second_opinion', command: 'heavy', index: 1, total: 1 } as ChatEvent]
  assert.equal(progressLine(events, { stage: 'review' }), 'Reviewing · second opinion review · heavy')
  assert.equal(progressLine(events, { stage: 'review', text: focusKo.progress }), '리뷰 중 · 세컨드 오피니언 리뷰 중 · heavy')
})

test('findingReviewBadges: a second opinion finding and a confirmed one', () => {
  assert.deepEqual(findingReviewBadges({ id: 's', severity: 'high', file: 'a', line: 1, title: 't', scenario: '', source: 'second_opinion' }), { secondOpinion: true, confirmed: false })
  assert.deepEqual(findingReviewBadges({ id: 'f', severity: 'high', file: 'a', line: 1, title: 't', scenario: '', confirmed_by: ['second_opinion'] }), { secondOpinion: false, confirmed: true })
  assert.deepEqual(findingReviewBadges({ id: 'd', severity: 'high', file: 'a', line: 1, title: 't', scenario: '', source: 'developer' }), { secondOpinion: false, confirmed: false })
  assert.deepEqual(findingReviewBadges(undefined), { secondOpinion: false, confirmed: false })
})

test('secondOpinionTierChoices: pinnable tiers, the chat default marked, unusable ones left out', () => {
  const choices = secondOpinionTierChoices([
    { name: 'heavy', provider_alias: 'anth', model: 'opus' },
    { name: 'standard', provider_alias: 'anth', model: 'sonnet' },
    { name: 'light', provider_alias: 'agy', model: 'flash', kind: 'antigravity-cli' },
    { name: 'custom', provider_alias: 'oai', model: 'gpt' },
  ], 'heavy')
  assert.deepEqual(choices, [
    { name: 'heavy', provider: 'anth', model: 'opus', sameAsChat: true },
    { name: 'standard', provider: 'anth', model: 'sonnet', sameAsChat: false },
  ])
  assert.equal(defaultSecondOpinionTier(choices), 'standard')
  assert.equal(defaultSecondOpinionTier([{ name: 'light', provider: 'p', model: 'm', sameAsChat: true }]), 'light')
  assert.equal(defaultSecondOpinionTier([]), '')
  assert.deepEqual(secondOpinionTierChoices([{ name: 'heavy', error: 'unknown provider' }], 'heavy'), [])
})

test('secondOpinionNotice: the review\'s notices in the console language', () => {
  const failed = { kind: 'notice' as const, title: 'second opinion not received', payload: { reason: 'no_block', tier: 'light' } }
  assert.equal(secondOpinionNotice(failed)?.title, 'Second opinion not received')
  assert.match(secondOpinionNotice(failed)?.body ?? '', /expected format/)
  assert.equal(secondOpinionNotice(failed, focusKo.notice)?.title, '세컨드 오피니언을 받지 못함')
  const capped = { kind: 'notice' as const, title: 'second opinion findings capped', payload: { dropped: 3, tier: 'heavy' } }
  assert.equal(secondOpinionNotice(capped)?.body, '3 more heavy findings were left out.')
  assert.equal(secondOpinionNotice({ kind: 'notice', title: 'report format missing', payload: {} }), null)
  assert.equal(secondOpinionNotice({ kind: 'report', title: 'second opinion not received', payload: {} }), null)
  assert.match(secondOpinionNotice({ kind: 'notice', title: 'second opinion not received', payload: { reason: 'weird' } })?.body ?? '', /error/)
})

test('promotionNotice: a verify promotion\'s notices in the console language', () => {
  const proposed = { kind: 'notice' as const, title: 'verify promotion proposed', payload: { outcome: 'proposed', session_id: 's3', checks: 2 } }
  const got = promotionNotice(proposed)
  assert.equal(got?.title, 'Verify checks proposed')
  assert.equal(got?.sessionId, 's3')
  assert.match(got?.body ?? '', /adds 2 checks for them to \.tars\/verify\.json/)
  assert.match(promotionNotice({ ...proposed, payload: { checks: 1 } })?.body ?? '', /adds 1 check for it/)
  assert.equal(promotionNotice({ ...proposed, payload: {} })?.sessionId, undefined)
  assert.equal(promotionNotice(proposed, focusKo.notice)?.title, 'verify 검사 제안됨')
  const skipped = { kind: 'notice' as const, title: 'verify promotion not proposed', payload: { outcome: 'no_checks' } }
  assert.match(promotionNotice(skipped)?.body ?? '', /failed before the fix and passed after it/)
  assert.match(promotionNotice({ ...skipped, payload: { outcome: 'odd' } })?.body ?? '', /could not finish/)
  assert.match(promotionNotice({ ...skipped, payload: {} })?.body ?? '', /could not finish/)
  assert.equal(promotionNotice({ kind: 'report', title: 'verify promotion proposed', payload: {} }), null)
  assert.equal(promotionNotice({ kind: 'notice', title: 'harness improvement proposed', payload: {} }), null)
})

test('harnessNotice: a harness proposal\'s notices in the console language', () => {
  const proposed = { kind: 'notice' as const, title: 'harness improvement proposed', payload: { outcome: 'proposed', session_id: 's2', lessons: 2 } }
  assert.deepEqual(harnessNotice(proposed), {
    title: 'Harness improvement proposed',
    body: 'A new focus task proposes 2 harness changes drawn from this pipeline. They change nothing until you merge its pull request.',
    sessionId: 's2',
  })
  assert.match(harnessNotice({ ...proposed, payload: { lessons: 1 } })?.body ?? '', /proposes 1 harness change drawn/)
  assert.equal(harnessNotice({ ...proposed, payload: {} })?.sessionId, undefined)
  assert.equal(harnessNotice(proposed, focusKo.notice)?.title, '하네스 개선 제안됨')
  const skipped = { kind: 'notice' as const, title: 'harness improvement not proposed', payload: { outcome: 'no_edits' } }
  assert.match(harnessNotice(skipped)?.body ?? '', /cites this pipeline/)
  assert.match(harnessNotice({ ...skipped, payload: { outcome: 'odd' } })?.body ?? '', /could not be drafted/)
  assert.match(harnessNotice({ ...skipped, payload: {} })?.body ?? '', /could not be drafted/)
  assert.equal(harnessNotice({ kind: 'report', title: 'harness improvement proposed', payload: {} }), null)
  assert.equal(harnessNotice({ kind: 'notice', title: 'report format missing', payload: {} }), null)
})

test('instructReviewHint: present in both locales, and only shown for a review-kind blocked gate', () => {
  // The note the console sends on the blocked gate becomes a fix turn
  // (tars dogfooding fix #2); FocusCard.svelte shows this hint only when
  // the blocked stage's kind is review (`isReview`), which it derives
  // from stageKindOf the same way the review-only wording elsewhere on
  // the card does (blockedTitle, blockedReason.reviewLimit).
  assert.ok(focusEn.gate.instructReviewHint.length > 0)
  assert.ok(focusKo.gate.instructReviewHint.length > 0)
  assert.notEqual(focusEn.gate.instructReviewHint, focusKo.gate.instructReviewHint)

  const stages = [
    { id: 'plan', kind: 'plan' as const },
    { id: 'review', kind: 'review' as const },
    { id: 'build', kind: 'build' as const },
  ]
  assert.equal(stageKindOf(stages, 'review'), 'review')
  assert.notEqual(stageKindOf(stages, 'build'), 'review')
})

test('execTierChoices: resolvable tiers, a provider-kind switch that a resumed CLI session refuses marked', () => {
  const choices = execTierChoices([
    { name: 'heavy', provider_alias: 'cc', model: 'opus', kind: 'claude-code-cli' },
    { name: 'standard', provider_alias: 'anth', model: 'sonnet', kind: 'anthropic' },
    { name: 'light', provider_alias: 'cc', model: 'haiku', kind: 'claude-code-cli' },
    { name: 'custom', provider_alias: 'oai', model: 'gpt', kind: 'openai' },
  ], 'heavy')
  assert.deepEqual(choices, [
    { name: 'heavy', provider: 'cc', model: 'opus', resumeRisk: false },
    { name: 'standard', provider: 'anth', model: 'sonnet', resumeRisk: true },
    { name: 'light', provider: 'cc', model: 'haiku', resumeRisk: false },
  ])
  assert.equal(defaultExecTier(choices), 'light')
  const native = execTierChoices([
    { name: 'heavy', provider_alias: 'anth', model: 'opus', kind: 'anthropic' },
    { name: 'standard', provider_alias: 'oai', model: 'gpt', kind: 'openai' },
    { name: 'light', error: 'unknown provider' },
  ], 'heavy')
  assert.deepEqual(native.map((c) => [c.name, c.resumeRisk]), [['heavy', false], ['standard', false]])
  assert.equal(defaultExecTier(native), 'standard')
  assert.equal(defaultExecTier([{ name: 'heavy', provider: 'p', model: 'm', resumeRisk: true }]), 'heavy')
  assert.equal(defaultExecTier([]), '')
  // An unknown chat default marks nothing.
  assert.equal(execTierChoices([{ name: 'light', kind: 'claude-code-cli' }], 'nope')[0]?.resumeRisk, false)
})

test('execTierNotice: the execution tier fallback in the console language', () => {
  const resume = { kind: 'notice' as const, title: 'execution tier not used', payload: { reason: 'resume_provider', tier: 'light', session_provider: 'claude-code-cli', exec_provider: 'anthropic' } }
  assert.equal(execTierNotice(resume)?.title, 'Execution tier not used')
  assert.match(execTierNotice(resume)?.body ?? '', /claude-code-cli.*light runs anthropic/)
  assert.equal(execTierNotice(resume, focusKo.notice)?.title, '실행 tier를 쓰지 않음')
  const unresolved = { kind: 'notice' as const, title: 'execution tier not used', payload: { reason: 'unresolved', tier: 'light' } }
  assert.match(execTierNotice(unresolved)?.body ?? '', /light no longer resolves/)
  assert.match(execTierNotice({ kind: 'notice', title: 'execution tier not used', payload: null })?.body ?? '', /the execution tier runs another/)
  assert.equal(execTierNotice({ kind: 'notice', title: 'report format missing', payload: {} }), null)
  assert.equal(execTierNotice({ kind: 'report', title: 'execution tier not used', payload: {} }), null)
})

test('e2ePassedNotice: passing end-to-end goals with the checker\'s last lines', () => {
  const card = {
    kind: 'notice' as const,
    title: 'end-to-end checks passed',
    payload: { checks: [{ goal: '@Browser http://127.0.0.1:1/ chart', summary: 'three bars\nVERDICT: PASS' }, { goal: '@Safari x', skipped: true }, { summary: 'no goal' }] },
  }
  assert.deepEqual(e2ePassedNotice(card), {
    title: 'End-to-end checks passed',
    checks: [
      { goal: '@Browser http://127.0.0.1:1/ chart', summary: 'three bars\nVERDICT: PASS' },
      { goal: '@Safari x', summary: 'skipped: nothing could run it' },
    ],
  })
  assert.equal(e2ePassedNotice(card, focusKo.notice)?.title, '종단 검증 통과')
  assert.deepEqual(e2ePassedNotice({ ...card, payload: null })?.checks, [])
  assert.equal(e2ePassedNotice({ kind: 'notice', title: 'plan edited', payload: {} }), null)
  assert.equal(e2ePassedNotice({ kind: 'report', title: 'end-to-end checks passed', payload: {} }), null)
})

test('a new task runs to the end by default, and goal mode always comes with critical stops', async () => {
  const { FOCUS_AUTONOMY_LEVELS, autonomyRequest } = await import('../src/lib/focus.ts')
  assert.deepEqual([...FOCUS_AUTONOMY_LEVELS], ['auto', 'plan', 'ask'])
  assert.deepEqual(autonomyRequest('auto'), { goal_mode: true, critical_stops: true })
  assert.deepEqual(autonomyRequest('plan'), { goal_mode_after_plan: true, critical_stops: true })
  assert.deepEqual(autonomyRequest('ask'), {})
})

test('engineSwitchNotice: the engine switch in the console language', () => {
  const card = { kind: 'notice' as const, title: 'engine switched', payload: { reason: 'repeated', from: 'claude-code-cli', to: 'codex-cli', to_tier: 'codex', fresh: false } }
  assert.equal(engineSwitchNotice(card)?.title, 'Engine switched')
  assert.match(engineSwitchNotice(card)?.body ?? '', /same failure came back.*codex-cli \(codex\) instead of claude-code-cli, in a new conversation/)
  assert.equal(engineSwitchNotice(card, focusKo.notice)?.title, '엔진을 바꿈')
  const byRef = { kind: 'notice' as const, title: 'engine switched', payload: { reason: 'repeated', from: 'claude-code-cli', to: 'codex-cli', to_ref: 'codex:gpt-5.5', fresh: false } }
  assert.match(engineSwitchNotice(byRef)?.body ?? '', /codex-cli \(codex:gpt-5\.5\) instead of claude-code-cli/)
  const fresh = { kind: 'notice' as const, title: 'engine switched', payload: { reason: 'odd', to: 'anthropic', fresh: true } }
  assert.match(engineSwitchNotice(fresh)?.body ?? '', /\(odd\).*anthropic in a new conversation/)
  assert.match(engineSwitchNotice({ kind: 'notice', title: 'engine switched', payload: null })?.body ?? '', /another engine instead of the first engine/)
  assert.equal(engineSwitchNotice({ kind: 'notice', title: 'execution tier not used', payload: {} }), null)
  assert.equal(engineSwitchNotice({ kind: 'report', title: 'engine switched', payload: {} }), null)
})

test('e2eScriptNotice: the script added and why one was not left', () => {
  const added = {
    kind: 'notice' as const,
    title: 'end-to-end script added',
    payload: { goal: '@Browser http://127.0.0.1:1/ list', script: 'e2e/list.spec.ts', command: 'npx playwright test e2e/list.spec.ts' },
  }
  assert.deepEqual(e2eScriptNotice(added), {
    title: 'End-to-end script added',
    goal: '@Browser http://127.0.0.1:1/ list',
    script: 'e2e/list.spec.ts',
    command: 'npx playwright test e2e/list.spec.ts',
    reason: '',
  })
  assert.equal(e2eScriptNotice(added, focusKo.notice)?.title, '종단 검증 스크립트 추가됨')
  const left = { kind: 'notice' as const, title: 'end-to-end script not left', payload: { goal: 'g', reason: 'no_tool' } }
  assert.match(e2eScriptNotice(left)?.reason ?? '', /neither Playwright nor agent-browser/)
  assert.match(e2eScriptNotice(left, focusKo.notice)?.reason ?? '', /Playwright도 agent-browser도 없어서/)
  for (const reason of ['missing', 'not_new', 'no_url', 'failed']) {
    assert.notEqual(e2eScriptNotice({ ...left, payload: { goal: 'g', reason } })?.reason, reason)
  }
  assert.equal(e2eScriptNotice({ ...left, payload: { goal: 'g', reason: 'other' } })?.reason, 'other')
  assert.equal(e2eScriptNotice({ ...left, payload: null })?.goal, '')
  assert.equal(e2eScriptNotice({ kind: 'notice', title: 'plan edited', payload: {} }), null)
  assert.equal(e2eScriptNotice({ kind: 'report', title: 'end-to-end script added', payload: {} }), null)
})

test('userVisibleText hides the <from-chat> block of a task made from a chat', async () => {
  const { userVisibleText, splitFromChat } = await import('../src/lib/consoleContext.ts')
  const first = 'Drop the counter\n\n<from-chat>\nThe fingerprint has a count.\n</from-chat>'
  assert.equal(userVisibleText(first), 'Drop the counter')
  assert.deepEqual(splitFromChat(first), { text: 'Drop the counter', context: 'The fingerprint has a count.' })
  assert.equal(userVisibleText(`${first}\n\n<console-context>\nx\n</console-context>`), 'Drop the counter')
  assert.equal(splitFromChat('plain').text, 'plain')
})

test('a visual plan is a wireframe for development work and a diagram for the rest', async () => {
  const { FOCUS_VISUAL_PLANS, defaultVisualPlan } = await import('../src/lib/focus.ts')
  assert.deepEqual([...FOCUS_VISUAL_PLANS], ['wireframe', 'diagram'])
  assert.equal(defaultVisualPlan(null), 'wireframe')
  assert.equal(defaultVisualPlan({ stages: [{ id: 'plan' }, { id: 'build' }, { id: 'pr' }] }), 'wireframe')
  assert.equal(defaultVisualPlan({ web_ui: true, stages: [{ id: 'plan' }, { id: 'make', kind: 'build' }] }), 'wireframe')
  assert.equal(defaultVisualPlan({ stages: [{ id: 'plan' }, { id: 'draft', kind: 'build' }, { id: 'edit', kind: 'review' }] }), 'diagram')
})

test('turning the visual plan on keeps the plan gate for the developer, and off gives back only what it took', async () => {
  const { visualPlanAutonomy } = await import('../src/lib/focus.ts')
  assert.deepEqual(visualPlanAutonomy(true, 'auto', false), { level: 'plan', moved: true })
  assert.deepEqual(visualPlanAutonomy(true, 'ask', false), { level: 'ask', moved: false })
  assert.deepEqual(visualPlanAutonomy(true, 'plan', false), { level: 'plan', moved: false })
  assert.deepEqual(visualPlanAutonomy(false, 'plan', true), { level: 'auto', moved: false })
  // The developer picked "I approve the plan" themselves: it stays.
  assert.deepEqual(visualPlanAutonomy(false, 'plan', false), { level: 'plan', moved: false })
  assert.deepEqual(visualPlanAutonomy(false, 'ask', true), { level: 'ask', moved: false })
})

test('a plan diagram is drawn as one mermaid block, and never with a fence inside', async () => {
  const { planDiagramMarkdown } = await import('../src/lib/focus.ts')
  assert.equal(planDiagramMarkdown({ diagram: ' flowchart TD\n  A --> B ' }), '```mermaid\nflowchart TD\n  A --> B\n```')
  assert.equal(planDiagramMarkdown({ diagram: 'flowchart TD\n```\nhi' }), '')
  assert.equal(planDiagramMarkdown({}), '')
  assert.equal(planDiagramMarkdown(null), '')
})

test('plan screens keep only parts of the sketch vocabulary', async () => {
  const { planScreens } = await import('../src/lib/easy.ts')
  assert.deepEqual(planScreens({ screens: [{ name: 'Settings', parts: [{ kind: 'heading', text: 'Settings' }, { kind: 'carousel' }, { kind: 'button' }] }] }), [
    { name: 'Settings', line: '', parts: [{ kind: 'heading', text: 'Settings' }, { kind: 'button', text: '' }] },
  ])
  assert.deepEqual(planScreens({}), [])
})

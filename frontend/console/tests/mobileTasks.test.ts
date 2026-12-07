import test from 'node:test'
import assert from 'node:assert/strict'

import { APIRequestError, serveLocally } from '../src/lib/api/client.ts'
import { createDemoDesk, demoBaseURL, demoDesktop } from '../src/lib/mobile/demoDesk.ts'
import { targetOf, type PairedDesktop } from '../src/lib/mobile/desktops.ts'
import { taskAPI, type TaskAPI } from '../src/lib/mobile/taskApi.ts'
import { phoneTasks, taskSections, tasksWaiting } from '../src/lib/mobile/tasks.ts'
import { remoteFocusApi } from '../src/lib/mobile/focusRemote.ts'
import type { FocusListItem } from '../src/lib/types.ts'
import { compileSvelteModule } from './helpers/compileSvelteModule.ts'
import type * as TaskStoreModule from '../src/lib/mobile/taskStore.svelte.ts'

const { TaskStore, criticalFailureOf } = await compileSvelteModule<typeof TaskStoreModule>('src/lib/mobile/taskStore.svelte.ts')

const now = new Date('2026-12-05T12:00:00Z')
const item = (id: string, extra: Partial<FocusListItem> = {}): FocusListItem => ({
  session_id: id, title: id, goal: id, current: 'build', open_gate: '', needs_input: 0, updated_at: '2026-12-05T10:00:00Z', phase: 'active', ...extra,
})

test('tasks from every desk land in the board groups, each by its own desk facts', () => {
  const tasks = phoneTasks([
    { desktopID: 'a', desktopName: 'mac-a', items: [item('x'), item('held', { critical: { kind: 'repetition', reason: 'exhausted', actions: ['retry'], at: '2026-12-05T09:00:00Z' } })], activity: { running: [{ session_id: 'x' }] } },
    // Desk b's x is another task: desk a's running turn says nothing of it.
    { desktopID: 'b', desktopName: 'mac-b', items: [item('x'), item('old', { phase: 'finished', updated_at: '2026-11-01T10:00:00Z' }), item('ask', { open_gate: 'plan', waiting: { gate: 'plan', cards: 0 }, critical: undefined, updated_at: '2026-12-05T08:00:00Z' })], activity: null },
  ], now)
  const where = Object.fromEntries(tasks.map((t) => [`${t.desktopID}/${t.item.session_id}`, t.group]))
  assert.deepEqual(where, { 'a/x': 'running', 'a/held': 'waiting', 'b/x': 'working', 'b/old': 'earlier', 'b/ask': 'waiting' })
  assert.equal(tasksWaiting(tasks), 2)
  const sections = taskSections(tasks)
  assert.deepEqual(sections.map((s) => s.group), ['waiting', 'running', 'working'])
  // The longest wait leads: ask waited since 08:00, held since 09:00.
  assert.deepEqual(sections[0].tasks.map((t) => t.item.session_id), ['ask', 'held'])
  assert.deepEqual(taskSections(tasks, true).map((s) => s.group), ['waiting', 'running', 'working', 'earlier'])
})

function demo() {
  let at = Date.parse('2026-12-05T09:00:00Z')
  const desk = createDemoDesk({ now: () => at, turnMs: 1000 })
  serveLocally(demoBaseURL, desk.handle)
  const desktop = demoDesktop(new Date(at))
  return { desktop, target: targetOf(desktop), pass: (ms = 1000) => { at += ms } }
}

test('the demo desk holds one task at a critical stop, and the phone answers it', async () => {
  const d = demo()
  const store = new TaskStore({ api: taskAPI, now: () => now })
  await store.refresh([d.desktop])
  const held = store.tasks.find((t) => t.item.session_id === 'demo-flaky-ci')
  assert.ok(held)
  assert.equal(held.group, 'waiting')
  assert.equal(held.item.goal_mode, true)
  assert.equal(held.item.critical?.kind, 'repetition')
  assert.deepEqual(held.item.critical?.actions, ['instruct', 'retry', 'stop'])
  assert.ok(held.item.critical?.text?.ko.what.startsWith('멈춤'))

  assert.equal(await store.answer(d.desktop, 'demo-flaky-ci', 'retry'), true)
  const after = store.tasks.find((t) => t.item.session_id === 'demo-flaky-ci')
  assert.equal(after?.item.critical, undefined)
  assert.equal(after?.group, 'running')
  // Answered already: the desk says 409, the store says gone.
  assert.equal(await store.answer(d.desktop, 'demo-flaky-ci', 'retry'), false)
  assert.equal(store.failures[`${d.desktop.id}\ndemo-flaky-ci`], 'gone')
})

test('the pipeline screen answers a critical stop and sends an instruction through the same routes', async () => {
  const d = demo()
  const api = remoteFocusApi(d.target, 'demo-flaky-ci')
  await assert.rejects(api.critical!('demo-flaky-ci', 'instruct'), /instruct needs a note/)
  const answered = await api.critical!('demo-flaky-ci', 'instruct', 'Fix the clock in the test, not the code')
  assert.equal(answered.pipeline.critical, undefined)
  d.pass(2000)
  const p = (await api.instruct!('demo-flaky-ci', 'And add a UTC case', 'after_turn')).pipeline
  assert.equal(p.session_id, 'demo-flaky-ci')
})

test('a desk too old for the phone routes is told apart from one that does not answer', () => {
  assert.equal(criticalFailureOf(new APIRequestError('forbidden', 403)), 'old')
  assert.equal(criticalFailureOf(new APIRequestError('gone', 409)), 'gone')
  assert.equal(criticalFailureOf(new APIRequestError('unauthorized', 401)), 'unpaired')
  assert.equal(criticalFailureOf(new TypeError('fetch failed')), 'unreachable')
})

test('a desk that cannot list its activity still lists its tasks; one that cannot list them is named', async () => {
  const desks: PairedDesktop[] = [
    { id: 'a', name: 'mac-a', baseURL: 'https://a.example', token: 't', deviceID: 'p', pairedAt: '' },
    { id: 'b', name: 'mac-b', baseURL: 'https://b.example', token: 't', deviceID: 'p', pairedAt: '' },
  ]
  const api: TaskAPI = {
    ...taskAPI,
    pipelines: async (target) => {
      if (target.baseURL.includes('b.')) throw new TypeError('no answer')
      return [item('x')]
    },
    activity: async () => { throw new APIRequestError('not found', 404) },
  }
  const store = new TaskStore({ api, now: () => now })
  await store.refresh(desks)
  assert.deepEqual(store.tasks.map((t) => `${t.desktopName}/${t.item.session_id}/${t.group}`), ['mac-a/x/working'])
  assert.deepEqual(store.failed, ['b'])
  // b drops out of the paired list: it is no longer named.
  await store.refresh([desks[0]])
  assert.deepEqual(store.failed, [])
})

test('+ New reads the demo desk folders and templates and starts a task there', async () => {
  const d = demo()
  const { folders, goalMode } = await taskAPI.folders(d.target)
  assert.ok(folders.length > 0)
  assert.equal(goalMode, true)
  const templates = await taskAPI.templates(d.target)
  assert.ok(templates.some((x) => x.id === 'dev'))
  const created = await taskAPI.create(d.target, { goal: 'Add a CSV export', cwd: folders[0].path })
  assert.ok(created.session_id)
  const listed = await taskAPI.pipelines(d.target)
  assert.ok(listed.some((p) => p.session_id === created.session_id))
})

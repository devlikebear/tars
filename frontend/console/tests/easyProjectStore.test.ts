import test from 'node:test'
import assert from 'node:assert/strict'

import type { EasyAPI } from '../src/lib/api/easy.ts'
import type { EasyProject } from '../src/lib/easy.ts'
import type { FocusPipeline } from '../src/lib/types.ts'
import { compileSvelteModule } from './helpers/compileSvelteModule.ts'
import type * as EasyProjectStoreModule from '../src/lib/stores/easyProjectStore.svelte.ts'

const { EasyProjectStore } = await compileSvelteModule<typeof EasyProjectStoreModule>('src/lib/stores/easyProjectStore.svelte.ts')

const project = { id: 'p1', name: 'Book club', status: 'ready', session_id: 's1' } as EasyProject

const stages = [
  { id: 'plan', kind: 'plan', status: 'active' },
  { id: 'make', kind: 'build', status: 'pending' },
]

function question(state: 'new' | 'decided'): FocusPipeline {
  return {
    session_id: 's1',
    current: 'plan',
    stages,
    cards: [{ id: 'q1', kind: 'decision', stage: 'plan', state, payload: { question: 'Who can see it?', options: ['Everyone'] } }],
  } as unknown as FocusPipeline
}

function planGate(open: boolean): FocusPipeline {
  return {
    session_id: 's1',
    current: open ? 'plan' : 'make',
    open_gate: open ? 'plan' : undefined,
    plan: { goal: 'A page', tasks: [], verify: [] },
    stages: open ? stages : [{ ...stages[0], status: 'done' }, { ...stages[1], status: 'active' }],
    cards: [],
  } as unknown as FocusPipeline
}

function finished(session: string): FocusPipeline {
  return { session_id: session, current: 'make', stages, cards: [], finished_at: '2026-11-29T00:00:00Z', saved: { commit: 'abc' } } as unknown as FocusPipeline
}

async function until(done: () => boolean) {
  const end = Date.now() + 2000
  while (!done()) {
    assert.ok(Date.now() < end, 'timed out')
    await new Promise((resolve) => setTimeout(resolve, 5))
  }
}

const waits: { name: string; before: FocusPipeline; after: FocusPipeline; from: string; to: string }[] = [
  { name: "a leader's question", before: question('new'), after: question('decided'), from: 'questions', to: 'planning' },
  { name: 'the blueprint', before: planGate(true), after: planGate(false), from: 'approve', to: 'building' },
  { name: 'a change to a finished project', before: finished('s1'), after: question('new'), from: 'finished', to: 'questions' },
]

for (const c of waits) {
  test(`${c.name} answered on another screen shows without a reload`, async () => {
    let pipeline = c.before
    const store = new EasyProjectStore({
      api: { get: async () => project, pipeline: async () => pipeline } as unknown as EasyAPI,
      projectId: 'p1',
      pollMs: 5,
      idlePollMs: 5,
    })
    store.start()
    try {
      await until(() => store.view?.phase === c.from)
      pipeline = c.after
      await until(() => store.view?.phase === c.to)
    } finally {
      store.stop()
    }
  })
}

test('a read that started before the one shown does not bring the old state back', async () => {
  const answers: ((pipeline: FocusPipeline) => void)[] = []
  const store = new EasyProjectStore({
    api: { get: async () => project, pipeline: () => new Promise<FocusPipeline>((resolve) => answers.push(resolve)) } as unknown as EasyAPI,
    projectId: 'p1',
  })
  const older = store.read()
  const newer = store.read()
  await until(() => answers.length === 2)
  answers[1](planGate(false))
  await newer
  answers[0](planGate(true))
  await older
  assert.equal(store.view?.phase, 'building')
})

test('a stopped store reads no more, even when its last read ends later', async () => {
  let reads = 0
  let answer: (pipeline: FocusPipeline) => void = () => {}
  const store = new EasyProjectStore({
    api: {
      get: async () => project,
      pipeline: () => {
        reads += 1
        return new Promise<FocusPipeline>((resolve) => (answer = resolve))
      },
    } as unknown as EasyAPI,
    projectId: 'p1',
    pollMs: 1,
    idlePollMs: 1,
  })
  store.start()
  await until(() => reads === 1)
  store.stop()
  answer(question('new'))
  await new Promise((resolve) => setTimeout(resolve, 30))
  assert.equal(reads, 1)
})

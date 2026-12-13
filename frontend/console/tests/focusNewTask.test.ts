import test from 'node:test'
import assert from 'node:assert/strict'

import { createFocusPipeline } from '../src/lib/api/focus.ts'

// FocusNewTask.svelte sends extra_dirs (more folders the session can
// reach) alongside the primary cwd, which stays the only active/isolated
// one. This checks the request shape createFocusPipeline actually sends,
// without a folder the component only sends what it was given.
test('createFocusPipeline sends extra_dirs alongside cwd when the task has more folders', async () => {
  const originalFetch = globalThis.fetch
  const requests: Array<{ url: string; body: unknown }> = []
  globalThis.fetch = async (input, init) => {
    requests.push({ url: String(input), body: init?.body ? JSON.parse(String(init.body)) : undefined })
    return new Response(JSON.stringify({ session_id: 's1', pipeline: {} }), {
      status: 201,
      headers: { 'Content-Type': 'application/json' },
    })
  }
  try {
    await createFocusPipeline({
      goal: 'g',
      cwd: '/repo',
      isolate: true,
      extra_dirs: ['/repo', '/other', '/other', '/third'],
    })
  } finally {
    globalThis.fetch = originalFetch
  }

  assert.equal(requests.length, 1)
  assert.match(requests[0].url, /\/v1\/focus\/pipelines$/)
  // The client sends exactly what it was given; de-duplication against the
  // primary and the cap are the server's job (chat_new_session.go).
  assert.deepEqual(requests[0].body, {
    goal: 'g',
    cwd: '/repo',
    isolate: true,
    extra_dirs: ['/repo', '/other', '/other', '/third'],
  })
})

test('createFocusPipeline omits extra_dirs when the task has no extra folders', async () => {
  const originalFetch = globalThis.fetch
  const requests: Array<{ body: unknown }> = []
  globalThis.fetch = async (_input, init) => {
    requests.push({ body: init?.body ? JSON.parse(String(init.body)) : undefined })
    return new Response(JSON.stringify({ session_id: 's1', pipeline: {} }), {
      status: 201,
      headers: { 'Content-Type': 'application/json' },
    })
  }
  try {
    await createFocusPipeline({ goal: 'g', cwd: '/repo' })
  } finally {
    globalThis.fetch = originalFetch
  }

  assert.deepEqual(requests[0].body, { goal: 'g', cwd: '/repo' })
})

// The second opinion review is sent only when the task opts in, as {tier}.
test('createFocusPipeline sends second_opinion when the task opts in', async () => {
  const originalFetch = globalThis.fetch
  const bodies: unknown[] = []
  globalThis.fetch = async (_input, init) => {
    bodies.push(init?.body ? JSON.parse(String(init.body)) : undefined)
    return new Response(JSON.stringify({ session_id: 's1', pipeline: {}, second_opinion_warning: 'same_model_as_chat' }), {
      status: 201,
      headers: { 'Content-Type': 'application/json' },
    })
  }
  let created: Awaited<ReturnType<typeof createFocusPipeline>>
  try {
    created = await createFocusPipeline({ goal: 'g', cwd: '/repo', second_opinion: { tier: 'heavy' } })
  } finally {
    globalThis.fetch = originalFetch
  }
  assert.deepEqual(bodies[0], { goal: 'g', cwd: '/repo', second_opinion: { tier: 'heavy' } })
  assert.equal(created.second_opinion_warning, 'same_model_as_chat')
})

import { changedOptions, optionsMustOpen, readOptionsOpen, writeOptionsOpen, NEW_TASK_OPTIONS_KEY, type NewTaskOptionsState } from '../src/lib/focusNewTaskOptions.ts'

const untouched: NewTaskOptionsState = {
  defaultTemplateId: 'dev',
  templateId: 'dev',
  autonomy: 'auto',
  extraDirs: 0,
  isolateChanged: false,
  visualPlan: false,
  screenChecks: true,
  regularWindow: false,
  e2e: false,
  secondOpinion: false,
  execTier: false,
  harnessProposal: false,
  verifyPromotion: false,
}

test('the options section stays folded while every option holds its default', () => {
  assert.equal(changedOptions(untouched), 0)
  assert.equal(optionsMustOpen(untouched, false), false)
  // The server's default template is the default, not a change.
  assert.equal(optionsMustOpen({ ...untouched, defaultTemplateId: 'dev-custom', templateId: 'dev-custom' }, false), false)
})

test('any option off its default, or a problem inside, opens the section', () => {
  const changes: Array<Partial<NewTaskOptionsState>> = [
    { templateId: 'writing' },
    { autonomy: 'ask' },
    { autonomy: 'plan' },
    { extraDirs: 1 },
    { isolateChanged: true },
    { visualPlan: true },
    { screenChecks: false },
    { regularWindow: true },
    { e2e: true },
    { secondOpinion: true },
    { execTier: true },
    { harnessProposal: true },
    { verifyPromotion: true },
  ]
  for (const change of changes) {
    assert.equal(changedOptions({ ...untouched, ...change }), 1, JSON.stringify(change))
    assert.equal(optionsMustOpen({ ...untouched, ...change }, false), true, JSON.stringify(change))
  }
  assert.equal(changedOptions({ ...untouched, autonomy: 'ask', e2e: true }), 2)
  // A ticked regular window counts only while it would be sent.
  assert.equal(changedOptions({ ...untouched, regularWindow: true, screenChecks: false }), 1)
  assert.equal(changedOptions({ ...untouched, regularWindow: true, e2e: true }), 1)
  assert.equal(optionsMustOpen(untouched, true), true)
})

test('the open/closed choice is remembered per browser and survives a broken storage', () => {
  const store = new Map<string, string>()
  const storage = { getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => { store.set(k, v) } }
  assert.equal(readOptionsOpen(storage), false)
  writeOptionsOpen(storage, true)
  assert.equal(store.get(NEW_TASK_OPTIONS_KEY), 'open')
  assert.equal(readOptionsOpen(storage), true)
  writeOptionsOpen(storage, false)
  assert.equal(readOptionsOpen(storage), false)
  const broken = { getItem: () => { throw new Error('denied') }, setItem: () => { throw new Error('denied') } }
  assert.equal(readOptionsOpen(broken), false)
  writeOptionsOpen(broken, true)
  assert.equal(readOptionsOpen(null), false)
})

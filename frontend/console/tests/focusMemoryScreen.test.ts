import test from 'node:test'
import assert from 'node:assert/strict'

import {
  dropItem,
  askMemory,
  evidencePath,
  forgetMemory,
  memoryDay,
  memoryEmpty,
  memoryRowMeta,
  pickRepo,
  pinMemory,
  promoteMemory,
  promoteState,
  repoChoices,
  runLine,
  saveMemorySettings,
  sourceLine,
  taskRemovedLine,
  splitMemoryItems,
} from '../src/lib/focusMemoryScreen.ts'
import { DEVELOPER_REPO, type FocusMemoryAPI, type MemoryItem, type MemoryOverview } from '../src/lib/api/focusMemory.ts'
import { memoryScreenEn, memoryScreenKo } from '../src/i18n/sections/memoryScreen.ts'
import { resolveRoute } from '../src/lib/router.ts'
import { setupRedirect } from '../src/lib/focus.ts'

function item(over: Partial<MemoryItem> = {}): MemoryItem {
  return {
    id: 'm_a',
    kind: 'pitfall',
    text: 'Run make test before pushing.',
    state: 'confirmed',
    pinned: false,
    stale: false,
    sessions: 2,
    first_seen: '2026-11-20T09:00:00Z',
    last_seen: '2026-12-01T09:00:00Z',
    sources: [{ tool: 'claude_code', session_id: 's1', session_end: '2026-12-01T08:00:00Z', quote: 'we always run make test' }],
    ...over,
  }
}

function overview(over: Partial<MemoryOverview> = {}): MemoryOverview {
  return {
    enabled: true,
    sources: { claude_code: true, codex: true },
    configured: { enabled: true, sources: { claude_code: true, codex: true }, repos: [] },
    pending_restart_keys: [],
    repos: [{ root: '/r/app', name: 'app', confirmed: 1, candidates: 1, stale: 0 }],
    developer: { confirmed: 0, candidates: 0 },
    ...over,
  }
}

// fakeAPI records every call and answers like the server.
function fakeAPI() {
  const calls: string[] = []
  const api: FocusMemoryAPI = {
    async overview() {
      calls.push('overview')
      return overview()
    },
    async items(repo, all) {
      calls.push(`items ${repo} ${all}`)
      return [item()]
    },
    async pin(id, repo, pinned) {
      calls.push(`pin ${id} ${repo} ${pinned}`)
      return item({ id, pinned, state: 'confirmed' })
    },
    async forget(id, repo) {
      calls.push(`forget ${id} ${repo}`)
    },
    async promote(id, repo) {
      calls.push(`promote ${id} ${repo}`)
      return { pipeline_session_id: 'p1', item: item({ id, promoted: { pipeline_session_id: 'p1', at: '2026-12-12T00:00:00Z', open: true } }) }
    },
    async recall(repo, q) {
      calls.push(`recall ${repo} ${q}`)
      return {
        answer: { kind: 'reason', hits: [] },
        text: { en: 'You wrote "keep the API" in the approval note.', ko: '승인 메모에 “API 유지”라고 남겼어요.' },
      }
    },
    async settings(patch) {
      calls.push(`settings ${JSON.stringify(patch)}`)
      return { configured: { enabled: patch.enabled ?? false, sources: { claude_code: true, codex: true }, repos: [] }, pending_restart_keys: patch.enabled ? ['dev_memory_enabled'] : [] }
    },
  }
  return { api, calls }
}

test('the list splits confirmed from candidates in the server order', () => {
  const view = splitMemoryItems([item({ id: 'a' }), item({ id: 'b', state: 'candidate' }), item({ id: 'c' })])
  assert.deepEqual(view.confirmed.map((m) => m.id), ['a', 'c'])
  assert.deepEqual(view.candidates.map((m) => m.id), ['b'])
})

test('a row reads N sessions · last MM-DD, and N repositories for developer memory', () => {
  assert.equal(memoryRowMeta(item(), memoryScreenEn, false), '2 sessions · last 12-01')
  assert.equal(memoryRowMeta(item({ sessions: 1, last_seen: '0001-01-01T00:00:00Z' }), memoryScreenEn, false), '1 session')
  assert.equal(memoryRowMeta(item({ sessions: 3 }), memoryScreenEn, true), '3 repositories')
  assert.equal(memoryRowMeta(item(), memoryScreenKo, false), '세션 2개 · 마지막 12-01')
  assert.equal(memoryDay(''), '')
  assert.equal(memoryDay('not a date'), '')
})

test('promote is offered only on a confirmed repository memory with no open promotion', () => {
  assert.equal(promoteState(item(), '/r/app'), 'can')
  assert.equal(promoteState(item({ state: 'candidate' }), '/r/app'), 'none')
  assert.equal(promoteState(item(), DEVELOPER_REPO), 'none')
  assert.equal(promoteState(item({ promoted: { pipeline_session_id: 'p', at: '', open: true } }), '/r/app'), 'open')
  assert.equal(promoteState(item({ promoted: { pipeline_session_id: 'p', at: '', open: false } }), '/r/app'), 'can')
  assert.equal(promoteState(item({ in_repo: true }), '/r/app'), 'in_repo')
})

test('the picker lists the target repositories then Developer, and keeps a valid choice', () => {
  const ov = overview({ repos: [{ root: '/r/a', name: 'a', confirmed: 0, candidates: 0, stale: 0 }, { root: '/r/b', name: '', confirmed: 0, candidates: 0, stale: 0 }] })
  assert.deepEqual(repoChoices(ov, 'Developer'), [
    { value: '/r/a', label: 'a' },
    { value: '/r/b', label: '/r/b' },
    { value: DEVELOPER_REPO, label: 'Developer' },
  ])
  assert.equal(pickRepo(ov, ''), '/r/a')
  assert.equal(pickRepo(ov, '/r/b'), '/r/b')
  assert.equal(pickRepo(ov, '/gone'), '/r/a')
  assert.equal(pickRepo(ov, DEVELOPER_REPO), DEVELOPER_REPO)
  assert.equal(pickRepo(overview({ repos: [] }), ''), DEVELOPER_REPO)
  assert.deepEqual(repoChoices(null, 'Developer'), [{ value: DEVELOPER_REPO, label: 'Developer' }])
})

test('no memory anywhere is said once', () => {
  assert.equal(memoryEmpty(null), true)
  assert.equal(memoryEmpty(overview()), false)
  assert.equal(memoryEmpty(overview({ repos: [{ root: '/r', name: 'r', confirmed: 0, candidates: 0, stale: 0 }] })), true)
  assert.equal(memoryEmpty(overview({ repos: [], developer: { confirmed: 1, candidates: 0 } })), false)
})

test('the last run is counts only', () => {
  assert.equal(runLine(null, memoryScreenEn), 'Not run yet.')
  const line = runLine({ at: '2026-12-12T02:30:00Z', trigger: 'nightly', sessions_read: 4, calls: 4, failed_calls: 0, notes_kept: 1, notes_pruned: 0, confirmed_now: 2 }, memoryScreenEn)
  assert.match(line, /^Last run 2026-12-1\d \d\d:\d\d: 4 sessions read, 1 note kept, 2 confirmed$/)
  assert.match(runLine({ at: 'x', trigger: 't', sessions_read: 1, calls: 0, failed_calls: 0, notes_kept: 0, notes_pruned: 0 }, memoryScreenKo), /세션 1개 읽음/)
})

test('pin, forget and promote call the routes and update the list', async () => {
  const { api, calls } = fakeAPI()
  let items = [item({ id: 'm_a' }), item({ id: 'm_b', state: 'candidate' })]
  items = await pinMemory(api, '/r/app', items, 'm_b', true)
  assert.equal(items.find((m) => m.id === 'm_b')?.pinned, true)
  assert.equal(items.find((m) => m.id === 'm_b')?.state, 'confirmed')
  items = await forgetMemory(api, '/r/app', items, 'm_a')
  assert.deepEqual(items.map((m) => m.id), ['m_b'])
  const res = await promoteMemory(api, '/r/app', items, 'm_b')
  assert.equal(res.sessionId, 'p1')
  assert.equal(promoteState(res.items[0], '/r/app'), 'open')
  assert.deepEqual(calls, ['pin m_b /r/app true', 'forget m_a /r/app', 'promote m_b /r/app'])
  assert.deepEqual(dropItem(items, 'none').map((m) => m.id), ['m_b'])
})

test('a failed action leaves the list as it was', async () => {
  const { api } = fakeAPI()
  api.forget = async () => {
    throw new Error('no memory with that id in this repository')
  }
  const items = [item()]
  await assert.rejects(forgetMemory(api, '/r/app', items, 'm_a'), /no memory/)
  assert.equal(items.length, 1)
})

test('a saved switch says when TARS must restart', async () => {
  const { api, calls } = fakeAPI()
  assert.deepEqual(await saveMemorySettings(api, { enabled: true }), {
    configured: { enabled: true, sources: { claude_code: true, codex: true }, repos: [] },
    restart: true,
  })
  assert.equal((await saveMemorySettings(api, { sources: { codex: false } })).restart, false)
  assert.equal((await saveMemorySettings(api, { sources: { gemini: true } })).restart, false)
  assert.deepEqual(calls, ['settings {"enabled":true}', 'settings {"sources":{"codex":false}}', 'settings {"sources":{"gemini":true}}'])
})

test('/console/focus/memory is the memory screen, not the board', () => {
  assert.deepEqual(resolveRoute('/console/focus/memory'), { view: 'focus', memory: true })
  assert.equal(setupRedirect('focus', { view: 'focus', memory: true }), '/console/focus')
})

test('the Korean strings match the English keys', () => {
  assert.deepEqual(Object.keys(memoryScreenKo).sort(), Object.keys(memoryScreenEn).sort())
  assert.equal(memoryScreenKo.open, '기억')
  assert.equal(memoryScreenEn.open, 'Memory')
  assert.equal(memoryScreenEn.gemini, 'Gemini CLI')
  assert.match(memoryScreenEn.explain, /Claude Code and Codex.*same vendor.*nightly/)
  // Forgetting developer memory also forgets its linked repository memories.
  assert.match(memoryScreenEn.forgetDeveloperConfirm, /linked/)
  assert.match(memoryScreenKo.forgetDeveloperConfirm, /연결된 저장소 기억/)
})

// A task fact TARS recorded: a person's approval note on a focus task.
const personSource = {
  tool: 'tars',
  session_id: 'pipe-1',
  session_end: '2026-12-10T09:00:00Z',
  quote: 'keep the API so the mobile app stays compatible',
  origin: 'person',
  fact: 'approval_note',
  task: 'TARS server refactor',
  context: 'Plan 1',
  by: 'desk',
}

test("a person's source reads person, what it was, the task and where", () => {
  assert.equal(sourceLine(personSource, memoryScreenEn), 'person · approval note · TARS server refactor · Plan 1')
  assert.equal(sourceLine(personSource, memoryScreenKo), '사람 · 승인 메모 · TARS server refactor · Plan 1')
  assert.equal(
    sourceLine({ ...personSource, origin: 'model', fact: 'plan', context: '' }, memoryScreenKo),
    '계획(모델) · 승인된 계획 · TARS server refactor',
  )
  // A log source keeps the old line: tool · day · session.
  assert.equal(sourceLine(item().sources[0], memoryScreenEn), 'claude_code · 12-01 · s1')
})

test("only a TARS task's source opens its task", () => {
  assert.equal(evidencePath(personSource), '/console/focus/pipe-1')
  assert.equal(evidencePath(item().sources[0]), '')
  assert.equal(evidencePath({ ...personSource, session_id: '' }), '')
})

test('a question is asked of the chosen repository and answered in the screen language', async () => {
  const { api, calls } = fakeAPI()
  assert.equal(await askMemory(api, '/r/app', '  why did we keep the API? ', 'ko'), '승인 메모에 “API 유지”라고 남겼어요.')
  assert.equal(await askMemory(api, '/r/app', 'why?', 'en'), 'You wrote "keep the API" in the approval note.')
  assert.equal(await askMemory(api, '/r/app', '   ', 'en'), '')
  assert.deepEqual(calls, ['recall /r/app why did we keep the API?', 'recall /r/app why?'])
})

test('the memory strings name a person and a re-check', () => {
  assert.equal(memoryScreenKo.origins.person, '사람')
  assert.equal(memoryScreenKo.revalidate, '재검증 필요')
  assert.equal(memoryScreenEn.revalidate, 'needs a re-check')
  assert.deepEqual(Object.keys(memoryScreenKo.facts).sort(), Object.keys(memoryScreenEn.facts).sort())
})

test('a task retention removed keeps its quote, says so with the date and opens nothing', () => {
  const removed = { ...personSource, task_removed_at: '2027-01-20T03:00:00Z' }
  assert.equal(evidencePath(removed), '')
  assert.equal(taskRemovedLine(removed, memoryScreenEn), 'task removed · 01-20')
  assert.equal(taskRemovedLine(removed, memoryScreenKo), '작업 삭제됨 · 01-20')
  assert.equal(taskRemovedLine(personSource, memoryScreenEn), '')
  // The source line itself is unchanged: whose words, what, which task.
  assert.equal(sourceLine(removed, memoryScreenEn), 'person · approval note · TARS server refactor · Plan 1')
})

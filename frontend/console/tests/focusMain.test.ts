import test from 'node:test'
import assert from 'node:assert/strict'

import { BOARD_LAST_KEY, readBoardLast, writeBoardLast, boardFolder, boardStatus, controlTargets, controlWord, namedTasks, newBoardRequestID, routeBoardInput } from '../src/lib/focusMain.ts'
import type { FocusListItem } from '../src/lib/types.ts'

const now = new Date('2026-12-13T10:00:00Z')

function item(id: string, title: string, over: Partial<FocusListItem> = {}): FocusListItem {
  return {
    session_id: id, title, goal: title, current: 'build', open_gate: '', needs_input: 0,
    updated_at: '2026-12-13T09:00:00Z', phase: 'active', ...over,
  } as FocusListItem
}

const tasks = [
  item('refactor', 'TARS 서버 리팩터링'),
  item('docs', 'Write the release notes', { current: 'plan', waiting: { gate: 'plan', cards: 0 } }),
]

test('a bare yes or stop controls nothing', () => {
  for (const line of ['응', '응.', '네!', 'ㅇㅇ', '그거 멈춰 줘.', '멈춰', '중단해줘', 'stop', 'Stop it!', 'yes', 'go ahead', '승인', '계속해 주세요']) {
    assert.equal(controlWord(line), true, line)
    assert.equal(routeBoardInput(line, tasks).intent, 'control', line)
  }
  for (const line of ['멈춘 작업이 뭐야?', 'stop words in a search index', '응답 시간 줄이자']) {
    assert.equal(controlWord(line), false, line)
  }
})

test('status questions are answered from the board, naming a task by its title', () => {
  const r = routeBoardInput('아까 리팩터링 어디까지 됐어?', tasks)
  assert.equal(r.intent, 'status')
  assert.deepEqual(r.tasks, ['refactor'])
  assert.deepEqual(routeBoardInput("what's running?", tasks), { intent: 'status', tasks: [] })
  assert.equal(routeBoardInput('진행 상황 알려줘', tasks).intent, 'status')
})

test('a request for work drafts a task; a question asks; the rest is the person to say', () => {
  assert.equal(routeBoardInput('타스 서버 리팩터링 하자.', tasks).intent, 'task')
  assert.equal(routeBoardInput('Add a dark mode toggle to settings', tasks).intent, 'task')
  assert.equal(routeBoardInput('오늘 서울 날씨 어때?', tasks).intent, 'question')
  assert.equal(routeBoardInput('이거 어떻게 고쳐?', tasks).intent, 'question')
  assert.equal(routeBoardInput('why does goal mode end?', tasks).intent, 'question')
  assert.equal(routeBoardInput('로그인 화면', tasks).intent, 'ambiguous')
  assert.equal(routeBoardInput('   ', tasks).intent, 'ambiguous')
})

test('named tasks: a shared word of two letters or more', () => {
  assert.deepEqual(namedTasks('release notes', tasks), ['docs'])
  assert.deepEqual(namedTasks('a', tasks), [])
  // "the" and "task" are in many titles and name none of them.
  assert.deepEqual(namedTasks('how far is the release notes task?', tasks), ['docs'])
  assert.deepEqual(namedTasks('the task', tasks), [])
  assert.deepEqual(namedTasks('리팩터링이 끝났어?', tasks), ['refactor'])
})

test('status: one named task, else the active ones with counts', () => {
  const one = boardStatus({ intent: 'status', tasks: ['docs'] }, tasks, null, now)
  assert.equal(one.named, true)
  assert.deepEqual(one.rows.map((r) => r.item.session_id), ['docs'])
  const all = boardStatus({ intent: 'status', tasks: [] }, tasks, { running: [{ session_id: 'refactor' }] }, now)
  assert.equal(all.named, false)
  assert.equal(all.running, 1)
  assert.equal(all.waiting, 1)
  assert.deepEqual(all.rows.map((r) => r.item.session_id), ['docs', 'refactor'])
  const two = boardStatus({ intent: 'status', tasks: ['docs', 'refactor'] }, tasks, null, now)
  assert.equal(two.named, false)
})

test('control targets: what waits or runs, never what is finished', () => {
  const list = [...tasks, item('old', 'Old one', { phase: 'finished' })]
  assert.deepEqual(controlTargets(list, null, now).map((r) => r.item.session_id).sort(), ['docs', 'refactor'])
})

test('folder: only a registered name that leaves no doubt', () => {
  const folders = [
    { path: '/w/myworks/tars', name: 'tars' },
    { path: '/w/archive/tars', name: 'tars' },
    { path: '/w/site', name: 'site' },
  ]
  assert.deepEqual(boardFolder('site 문구 고쳐', folders), { cwd: '/w/site', candidates: [] })
  const two = boardFolder('tars 서버 리팩터링 하자', folders)
  assert.equal(two.cwd, '')
  assert.deepEqual(two.candidates.map((f) => f.path), ['/w/myworks/tars', '/w/archive/tars'])
  assert.deepEqual(boardFolder('anything', [{ path: '/w/only', name: 'only' }]), { cwd: '/w/only', candidates: [] })
  assert.equal(boardFolder('anything', folders).cwd, '')
  assert.equal(boardFolder('site', [{ path: '/w/site', name: 'site', exists: false }]).cwd, '')
})

test('request ids are distinct and of the server shape', () => {
  const a = newBoardRequestID(() => 0.1, () => 1)
  const b = newBoardRequestID(() => 0.2, () => 1)
  assert.notEqual(a, b)
  assert.match(a, /^[A-Za-z0-9_-]{1,64}$/)
})

test('the last exchange survives a reload, and nothing unreadable comes back', () => {
  const data = new Map<string, string>()
  const store = { getItem: (k: string) => data.get(k) ?? null, setItem: (k: string, v: string) => { data.set(k, v) }, removeItem: (k: string) => { data.delete(k) } }
  const last = { line: 'fix it', intent: 'task' as const, draft: { goal: 'fix it', cwd: '', candidates: [], requestId: 'b-1' } }
  writeBoardLast(store, last)
  assert.deepEqual(readBoardLast(store), last)
  data.set(BOARD_LAST_KEY, '{"line":1}')
  assert.equal(readBoardLast(store), null)
  data.set(BOARD_LAST_KEY, 'not json')
  assert.equal(readBoardLast(store), null)
  writeBoardLast(store, null)
  assert.equal(data.has(BOARD_LAST_KEY), false)
  assert.equal(readBoardLast(null), null)
})

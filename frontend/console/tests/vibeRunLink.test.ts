import assert from 'node:assert/strict'
import test from 'node:test'
import type { EasyListed } from '../src/lib/easyBoard.ts'
import { resolveRoute } from '../src/lib/router.ts'
import { runLinkAddress, runLinkSession, type RunLinkReads } from '../src/lib/vibeRunLink.ts'

const project = (id: string, extra: Partial<EasyListed> = {}): EasyListed => ({
  id, name: id, idea: id, folder: `/p/${id}`, status: 'ready', session_id: `${id}-first`, created_at: '', updated_at: '',
  board: { state: 'working', changed_at: '' }, ...extra,
})
const changed = project('b', {
  session_id: 'b-second',
  changes: [{ request: 'x', session_id: 'b-change', at: '' }, { request: 'y', session_id: 'b-second', at: '' }],
})

// Reads that answer from memory and record what was asked.
function reads(opts: { active?: EasyListed[]; archived?: EasyListed[]; folders?: Record<string, string[]>; archiveFails?: boolean } = {}) {
  const asked: string[] = []
  const r: RunLinkReads = {
    async board(query) {
      asked.push(query.archived ? 'archived' : 'active')
      if (query.archived && opts.archiveFails) throw new Error('unreadable')
      return { projects: (query.archived ? opts.archived : opts.active) ?? [], archived: opts.archived?.length ?? 0 }
    },
    async folders(session) {
      asked.push(`folders ${session}`)
      const found = opts.folders?.[session]
      if (!found) throw new Error('not found')
      return found
    },
  }
  return { r, asked }
}

test('only a run link in vibe mode, on a server that is set up, waits for its project', () => {
  const run = resolveRoute('/console/focus/sess%201')
  assert.equal(runLinkSession(false, false, run), 'sess 1')
  assert.equal(runLinkSession(true, false, run), '', 'expert mode opens the run itself')
  assert.equal(runLinkSession(false, true, run), '', 'setup comes first')
  for (const path of ['/console/focus', '/console/focus/release', '/console/focus/templates', '/console/chat/s1', '/console/easy/p1', '/console/easy/projects?session=s1']) {
    assert.equal(runLinkSession(false, false, resolveRoute(path)), '', path)
  }
})

test('a first run and a change run open their project', async () => {
  const { r, asked } = reads({ active: [project('a'), changed], archived: [project('c')] })
  assert.equal(await runLinkAddress('a-first', r), '/console/easy/a?session=a-first')
  assert.equal(await runLinkAddress('b-change', r), '/console/easy/b?session=b-change')
  assert.equal(await runLinkAddress('b-second', r), '/console/easy/b?session=b-second')
  assert.deepEqual(asked, ['active', 'active', 'active'], 'nothing else is read once the record names the run')
})

test('an archived project is found, and a failed archive read does not lose one on the board', async () => {
  const { r } = reads({ active: [project('a')], archived: [changed] })
  assert.equal(await runLinkAddress('b-change', r), '/console/easy/b?session=b-change')
  const broken = reads({ active: [project('a')], archived: [changed], archiveFails: true })
  assert.equal(await runLinkAddress('a-first', broken.r), '/console/easy/a?session=a-first')
  assert.equal(await runLinkAddress('b-change', broken.r), '/console/easy/projects?session=b-change')
})

test('a first run a change replaced is placed by its folder, and handed over as the current run', async () => {
  const { r } = reads({ active: [project('a'), changed], folders: { 'b-first': ['/elsewhere', '/p/b'] } })
  assert.equal(await runLinkAddress('b-first', r), '/console/easy/b?session=b-second')
})

test('a replaced first run whose session is gone leads to My projects, and not back to a run link', async () => {
  // Until a change, the record itself names the first run.
  assert.equal(await runLinkAddress('b-first', reads({ active: [project('b')] }).r), '/console/easy/b?session=b-first')
  // After one, with its session deleted (folders fails), nothing places it.
  const { r, asked } = reads({ active: [project('a'), changed] })
  const address = await runLinkAddress('b-first', r)
  assert.equal(address, '/console/easy/projects?session=b-first')
  assert.deepEqual(asked, ['active', 'folders b-first'])
  assert.equal(runLinkSession(false, false, resolveRoute(address)), '', 'the page it opens is not looked up again')
})

test('a run with no project leads to My projects, with the run kept for the app', async () => {
  const { r } = reads({ active: [project('a')], folders: { dev: ['/p/a-other'] } })
  assert.equal(await runLinkAddress('dev', r), '/console/easy/projects?session=dev')
  assert.equal(await runLinkAddress('a b&c', r), '/console/easy/projects?session=a%20b%26c')
  const none = reads()
  assert.equal(await runLinkAddress('dev', none.r), '/console/easy/projects?session=dev')
  assert.deepEqual(none.asked, ['active'])
})

test('a project list that fails or never answers still leads somewhere', async () => {
  const folders = async () => []
  const failing: RunLinkReads = { board: () => Promise.reject(new Error('500')), folders }
  assert.equal(await runLinkAddress('s', failing), '/console/easy/projects?session=s')
  const silent: RunLinkReads = { board: () => new Promise(() => {}), folders }
  assert.equal(await runLinkAddress('s', silent, 5), '/console/easy/projects?session=s')
})

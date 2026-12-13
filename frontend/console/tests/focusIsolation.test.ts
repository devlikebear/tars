import test from 'node:test'
import assert from 'node:assert/strict'

import { inFolderNotice, isolateDefault, isolateOffHint, isolateRequest } from '../src/lib/focus.ts'
import { focusKo } from '../src/i18n/sections/focus.ts'

// The New task screen shows the server's own isolation choice
// (focuspipeline.IsolationFor) and sends isolate only when the person
// changes it, so a request that leaves it out is decided by the server.

const devStages = { stages: [{ id: 'plan' }, { id: 'build' }, { id: 'review' }, { id: 'pr' }, { id: 'pr_review' }, { id: 'merge' }] }
const writingStages = { stages: [{ id: 'plan' }, { id: 'draft' }, { id: 'revise' }] }

test('isolation defaults to a worktree for a git folder and a template with a pr stage', () => {
  const repo = { path: '/r', repo_root: '/r' }
  const plain = { path: '/p' }
  assert.equal(isolateDefault(repo, devStages), true)
  assert.equal(isolateDefault(repo, writingStages), false)
  assert.equal(isolateDefault(plain, devStages), false)
  assert.equal(isolateDefault(plain, writingStages), false)
  assert.equal(isolateDefault(null, devStages), false)
  assert.equal(isolateDefault(repo, null), false)
  // A fresh `git init` with no commit: the server keeps the task in the folder.
  assert.equal(isolateDefault({ ...repo, no_commit: true }, devStages), false)
})

test('isolate is sent only when the person changed the checkbox, and never for a plain folder', () => {
  const repo = { repo_root: '/r' }
  assert.deepEqual(isolateRequest(false, true, repo), {})
  assert.deepEqual(isolateRequest(false, false, repo), {})
  assert.deepEqual(isolateRequest(true, false, repo), { isolate: false })
  assert.deepEqual(isolateRequest(true, true, repo), { isolate: true })
  assert.deepEqual(isolateRequest(true, true, {}), {})
  assert.deepEqual(isolateRequest(true, false, null), {})
})

test('the unchecked hint names a pull request only for a template with a pr stage', () => {
  assert.match(isolateOffHint(devStages), /pull request/)
  assert.doesNotMatch(isolateOffHint(writingStages), /pull request/)
  assert.doesNotMatch(isolateOffHint(null), /pull request/)
  assert.match(isolateOffHint(devStages, focusKo.newTask), /PR/)
  assert.doesNotMatch(isolateOffHint(writingStages, focusKo.newTask), /PR/)
})

test('the in-folder notice is told from its facts in both languages', () => {
  const card = { kind: 'notice' as const, title: 'working in the folder directly', payload: { branch: 'main', default_branch: 'main', on_default: true, dirty_files: 3 } }
  const en = inFolderNotice(card)
  assert.equal(en?.title, 'Working in the folder directly')
  assert.match(en?.body ?? '', /on main, the repository's default branch, with 3 uncommitted files/)
  const ko = inFolderNotice(card, focusKo.notice)
  assert.equal(ko?.title, '폴더에서 직접 작업 중')
  assert.match(ko?.body ?? '', /저장소 기본 브랜치\(main\)에 있고, 커밋하지 않은 파일이 3개 있습니다/)
  const clean = inFolderNotice({ ...card, payload: { branch: 'feat/x', on_default: false, dirty_files: 0 } })
  assert.match(clean?.body ?? '', /in a folder on feat\/x\. /)
  assert.equal(inFolderNotice({ kind: 'notice', title: 'engine switched', payload: {} }), null)
  assert.equal(inFolderNotice({ kind: 'gate', title: 'working in the folder directly', payload: {} }), null)
})

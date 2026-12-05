import test from 'node:test'
import assert from 'node:assert/strict'

import { canRestoreVersion, versionLabel, versionOrigin, versionStatsText } from '../src/lib/focusTemplateVersions.ts'
import { focusEn, focusKo } from '../src/i18n/sections/focus.ts'
import type { FocusTemplateVersion } from '../src/lib/types.ts'

const en = focusEn.templateEditor.versions
const ko = focusKo.templateEditor.versions

test('versionLabel names a recorded version, a build, or the tasks from before versions', () => {
  assert.equal(versionLabel({ n: 3 }, false, en), 'v3')
  assert.equal(versionLabel({ n: 0, current: true }, true, en), 'this build of TARS')
  assert.equal(versionLabel({ n: 0 }, true, en), 'an earlier build of TARS')
  assert.equal(versionLabel({ n: 0 }, false, en), 'tasks from before versions were kept')
  assert.equal(versionLabel({ n: 0 }, false, ko), '버전을 기록하기 전의 작업')
})

test('versionOrigin says when and why a version was made', () => {
  assert.equal(versionOrigin({ n: 1, at: '2026-12-05T10:00:00Z', reason: 'saved' }, en), '2026-12-05 · saved')
  assert.equal(versionOrigin({ n: 3, at: '2026-12-05T10:00:00Z', reason: 'restored', restored_from: 1 }, en), '2026-12-05 · went back to v1')
  assert.equal(versionOrigin({ n: 2, reason: 'found' }, en), 'changed outside TARS')
  assert.equal(versionOrigin({ n: 0, reason: 'builtin' }, en), '')
})

test('versionStatsText puts the task count and mean retries in one line', () => {
  assert.equal(versionStatsText(undefined, en), 'no task has ended on it yet')
  const stats = { version: 2, tasks: 3, merged: 2, finished: 0, stopped: 1, goal_ended: 0, mean_retries: 1.3333, criticals: 1 }
  assert.equal(versionStatsText(stats, en), '3 tasks · mean retries 1.3 · 1 critical stop · 2 merged, 1 stopped')
  assert.equal(versionStatsText({ ...stats, tasks: 1, merged: 1, stopped: 0, criticals: 0, mean_retries: 0 }, en), '1 task · mean retries 0.0 · 1 merged')
  assert.equal(versionStatsText(stats, ko), '작업 3개 · 평균 재시도 1.3 · 크리티컬 정지 1번 · 머지 2, 중지 1')
})

test('canRestoreVersion: only a recorded, not-current version of a user template', () => {
  const v = (extra: Partial<FocusTemplateVersion>): FocusTemplateVersion => ({ n: 1, ...extra })
  assert.equal(canRestoreVersion(v({}), false), true)
  assert.equal(canRestoreVersion(v({ current: true }), false), false)
  assert.equal(canRestoreVersion(v({ n: 0 }), false), false)
  assert.equal(canRestoreVersion(v({}), true), false)
})

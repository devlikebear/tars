import test from 'node:test'
import assert from 'node:assert/strict'

import { canConfirm, failedCount, initialSelection, leaveOut, planFromConflict, selectable } from '../src/lib/focusTaskCleanup.ts'
import type { FocusCleanupPlan } from '../src/lib/types.ts'

const plan: FocusCleanupPlan = {
  action: 'delete',
  token: 'tok',
  items: [
    { id: 'worktree', kind: 'worktree', target: '/wt' },
    { id: 'local:feat/a', kind: 'local_branch', target: 'feat/a' },
    { id: 'remote:feat/a', kind: 'remote_branch', target: 'origin/feat/a', skip: 'pull request #3 is open' },
    { id: 'artifacts:/a', kind: 'artifacts', target: '/a' },
  ],
}

test('only items the server would remove are selectable and start ticked', () => {
  assert.equal(selectable(plan.items[2]), false)
  assert.deepEqual([...initialSelection(plan)], ['worktree', 'local:feat/a', 'artifacts:/a'])
})

test('leaveOut names the removable items left unticked, never kept ones', () => {
  const selected = initialSelection(plan)
  selected.delete('artifacts:/a')
  assert.deepEqual(leaveOut(plan, selected), ['artifacts:/a'])
  assert.deepEqual(leaveOut(plan, initialSelection(plan)), [])
})

test('a task still working needs the forced-stop tick', () => {
  assert.equal(canConfirm(null, true), false)
  assert.equal(canConfirm(plan, false), true)
  const working = { ...plan, needs_force: true }
  assert.equal(canConfirm(working, false), false)
  assert.equal(canConfirm(working, true), true)
})

test('planFromConflict reads the plan a 409 carries', () => {
  assert.equal(planFromConflict({ error: 'x', plan }), plan)
  assert.equal(planFromConflict({ error: 'x' }), null)
  assert.equal(planFromConflict({ plan: { items: [] } }), null)
  assert.equal(planFromConflict(undefined), null)
})

test('failedCount counts items not removed', () => {
  assert.equal(failedCount(undefined), 0)
  assert.equal(failedCount([
    { id: 'a', kind: 'worktree', target: '/a', status: 'done' },
    { id: 'b', kind: 'remote_branch', target: 'o/b', status: 'failed', error: 'denied' },
  ]), 1)
})

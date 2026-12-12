// The phone's + New sheet (focus-first D10): the body it sends and what it
// does when a desk from before D10 refuses goal mode.
import test from 'node:test'
import assert from 'node:assert/strict'

import { APIRequestError } from '../src/lib/api/client.ts'
import { createTask, newTaskRequest, refusesGoalMode, visualPlanGoalMode, type NewTaskRequest } from '../src/lib/mobile/taskApi.ts'

const target = { baseURL: 'https://mac.example', token: 't' }

test('the body carries the folders, the template and goal mode only when asked', () => {
  assert.deepEqual(newTaskRequest('  Add CSV export \n', ['/code/app'], '', false), { goal: 'Add CSV export', cwd: '/code/app' })
  assert.deepEqual(newTaskRequest('Add CSV export', ['/code/app', '/code/lib'], 'writing', true), {
    goal: 'Add CSV export', cwd: '/code/app', extra_dirs: ['/code/lib'], template: 'writing', goal_mode: true,
  })
})

test('a visual plan is sent only when asked for', () => {
  assert.deepEqual(newTaskRequest('g', ['/a'], '', false, 'diagram'), { goal: 'g', cwd: '/a', visual_plan: 'diagram' })
  assert.equal('visual_plan' in newTaskRequest('g', ['/a'], '', true, ''), false)
})

test('a visual plan turns goal mode off, and back on only when it was what turned it off', () => {
  assert.deepEqual(visualPlanGoalMode(true, true, false), { goalMode: false, moved: true })
  assert.deepEqual(visualPlanGoalMode(false, false, true), { goalMode: true, moved: false })
  // Goal mode the person had already turned off stays off both ways.
  assert.deepEqual(visualPlanGoalMode(true, false, false), { goalMode: false, moved: false })
  assert.deepEqual(visualPlanGoalMode(false, false, false), { goalMode: false, moved: false })
  // Turned back on by the person while the picture is on: it stays on.
  assert.deepEqual(visualPlanGoalMode(false, true, false), { goalMode: true, moved: false })
})

function recorder(answers: Array<Error | { session_id: string }>) {
  const sent: NewTaskRequest[] = []
  return {
    sent,
    api: {
      async create(_: unknown, request: NewTaskRequest) {
        sent.push(request)
        const next = answers.shift()
        if (!next) throw new Error('no answer left')
        if (next instanceof Error) throw next
        return next
      },
    },
  }
}

test('goal mode taken: one request, nothing waits for approval', async () => {
  const r = recorder([{ session_id: 's1' }])
  const created = await createTask(r.api, target, newTaskRequest('g', ['/a'], '', true))
  assert.deepEqual(created, { session_id: 's1', waitsForApproval: false })
  assert.equal(r.sent.length, 1)
})

test('an older desk refusing goal mode gets the same task again without it', async () => {
  const r = recorder([new APIRequestError('goal mode needs the admin token', 403), { session_id: 's2' }])
  const created = await createTask(r.api, target, newTaskRequest('g', ['/a', '/b'], 'dev', true))
  assert.deepEqual(created, { session_id: 's2', waitsForApproval: true })
  assert.deepEqual(r.sent, [
    { goal: 'g', cwd: '/a', extra_dirs: ['/b'], template: 'dev', goal_mode: true },
    { goal: 'g', cwd: '/a', extra_dirs: ['/b'], template: 'dev' },
  ])
})

test('any other refusal is not retried', async () => {
  const folder = new APIRequestError('folder is not registered for phones', 403)
  const r = recorder([folder])
  await assert.rejects(createTask(r.api, target, newTaskRequest('g', ['/a'], '', true)), folder)
  assert.equal(r.sent.length, 1)

  // Without goal mode a goal-mode refusal is not ours to work around.
  const r2 = recorder([new APIRequestError('goal mode needs the admin token', 403)])
  await assert.rejects(createTask(r2.api, target, newTaskRequest('g', ['/a'], '', false)))
  assert.equal(r2.sent.length, 1)

  assert.equal(refusesGoalMode(new APIRequestError('goal mode needs the admin token', 401)), false)
  assert.equal(refusesGoalMode(new TypeError('fetch failed')), false)
})

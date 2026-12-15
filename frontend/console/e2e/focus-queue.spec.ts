// The focus task queue on the board (focus-first phase 6, W1 ④): the
// running-slot count in the summary, the queued tasks in their order with
// up/down, start now and remove, a task that could not start, the "waiting
// for a slot" badge, and the New task form's hint when every slot is busy.
// What starts and when is the server's (focus_queue_test.go); the queue is
// stubbed here so the screen and the requests it sends are what is checked.

import { expect, test, type Page, type Request } from '@playwright/test'

const now = new Date().toISOString()

const queueState = {
  max_running: 2,
  running: 2,
  waiting_slot: 1,
  resting_limit: false,
  entries: [
    { id: 'q1', state: 'queued', position: 1, goal: 'First goal', title: 'First queued', cwd: '/work/alpha', queued_at: now },
    { id: 'q2', state: 'queued', position: 2, goal: 'Second goal', title: 'Second queued', cwd: '/work/beta', queued_at: now },
    { id: 'q3', state: 'failed', goal: 'Broken goal', title: 'Could not start', cwd: '/work/gone', queued_at: now, error: 'the folder is gone' },
  ],
}

async function stubQueue(page: Page, sent: Request[]) {
  await page.route('**/v1/focus/pipelines', (route) =>
    route.request().method() === 'GET'
      ? route.fulfill({
          json: [
            {
              session_id: 'slotless',
              title: 'Waits for a slot',
              goal: 'Waits for a slot',
              current: 'build',
              current_label: 'Build',
              template: 'dev',
              needs_input: 0,
              updated_at: now,
              phase: 'active',
              slot: 'waiting_slot',
            },
            {
              session_id: 'fin',
              title: 'Finished task',
              goal: 'Finished task',
              current: 'merge',
              current_label: 'Merge',
              template: 'dev',
              needs_input: 0,
              updated_at: now,
              phase: 'finished',
            },
          ],
        })
      : route.fallback(),
  )
  await page.route('**/v1/chat/activity', (route) => route.fulfill({ json: { running: [], pending_approvals: [], queued_approvals: [] } }))
  await page.route('**/v1/focus/queue', (route) => {
    if (route.request().method() === 'GET') return route.fulfill({ json: queueState })
    sent.push(route.request())
    return route.fulfill({ status: 202, json: { queued: true, queue_id: 'q4' } })
  })
  await page.route('**/v1/focus/queue/**', (route) => {
    sent.push(route.request())
    return route.fulfill({ json: { ok: true } })
  })
}

test('the board shows the queue in order and sends its actions', async ({ page }) => {
  const sent: Request[] = []
  await stubQueue(page, sent)
  // The grouped board: what every desk shows with the board input off.
  await page.route('**/v1/focus/board', (route) => route.fulfill({ json: { enabled: false } }))
  await page.goto('/console/focus')

  await expect(page.getByTestId('focus-queue-slots')).toHaveText('Running 2/2')
  const queue = page.getByTestId('focus-queue')
  await expect(queue).toBeVisible()
  const rows = queue.getByTestId('focus-queue-entry')
  await expect(rows).toHaveCount(2)
  await expect(rows.nth(0)).toContainText('First queued')
  await expect(rows.nth(0)).toContainText('alpha')
  await expect(rows.nth(1)).toContainText('Second queued')
  // The first cannot go up, the last cannot go down.
  await expect(rows.nth(0).getByTestId('focus-queue-up')).toBeDisabled()
  await expect(rows.nth(1).getByTestId('focus-queue-down')).toBeDisabled()
  await expect(queue.getByTestId('focus-queue-failed')).toContainText('the folder is gone')

  // The queue sits before the finished tasks.
  const order = await page.locator('[data-testid="focus-queue"], section.group').evaluateAll((els) => els.map((el) => el.getAttribute('data-testid')))
  expect(order.indexOf('focus-queue')).toBeLessThan(order.indexOf('focus-group-done'))

  // A task the queue started that waits for a slot says so on its row.
  await expect(page.locator('[data-session="slotless"]').getByTestId('focus-task-waiting-slot')).toHaveText('waiting for a slot')

  await rows.nth(1).getByTestId('focus-queue-up').click()
  await expect.poll(() => sent.length).toBe(1)
  expect(sent[0].method()).toBe('PATCH')
  expect(sent[0].url()).toContain('/v1/focus/queue/q2')
  expect(sent[0].postDataJSON()).toEqual({ position: 1 })

  await rows.nth(0).getByTestId('focus-queue-remove').click()
  await expect.poll(() => sent.length).toBe(2)
  expect(sent[1].method()).toBe('DELETE')
  expect(sent[1].url()).toContain('/v1/focus/queue/q1')

  await queue.getByTestId('focus-queue-retry').click()
  await expect.poll(() => sent.length).toBe(3)
  expect(sent[2].method()).toBe('POST')
  expect(sent[2].url()).toContain('/v1/focus/queue/q3/start')
})

test('with every slot busy, a new task goes into the queue', async ({ page }) => {
  const sent: Request[] = []
  await stubQueue(page, sent)
  await page.goto('/console/focus')
  await page.getByTestId('focus-new-task-open').click()
  await expect(page.getByTestId('focus-new-slots')).toHaveText('All 2 running slots are busy: the task waits in the queue.')
  await expect(page.getByTestId('focus-new-start')).toHaveText('Add to queue')
})

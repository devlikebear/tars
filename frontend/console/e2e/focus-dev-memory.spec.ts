// Development memory on the first turn (focus-first §8 phase 4): with
// dev_memory on and confirmed memory for the repository, a task's first
// turn is given it, the pipeline records which, and the plan stage shows
// "Memory: N notes used", opening to the notes. The console e2e server
// leaves dev_memory off; this spec turns it on through the e2e-only route
// (internal/tarsserver/e2e_dev_memory.go) and off again when it ends. The
// memory is keyed by this spec's own repository, so a task elsewhere on
// the shared server is never given it.

import { execFileSync } from 'node:child_process'
import { mkdtempSync, realpathSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { expect, test, type Page } from '@playwright/test'
import { openNewTaskOptions } from './focusNewTask'

function newRepo(prefix: string): string {
  const repo = realpathSync(mkdtempSync(join(tmpdir(), prefix)))
  const git = (...args: string[]) =>
    execFileSync('git', ['-c', 'user.name=E2E', '-c', 'user.email=e2e@example.com', '-c', 'commit.gpgSign=false', ...args], { cwd: repo }) // NOSONAR: the machine's own git from PATH
  git('init', '-q', '-b', 'main')
  writeFileSync(join(repo, 'base.txt'), 'base\n')
  git('add', '-A')
  git('commit', '-q', '-m', 'init')
  return repo
}

const sessionId = (page: Page) => decodeURIComponent(page.url().split('/').pop() ?? '')

test.afterAll(async ({ request }) => {
  await request.post('/v1/e2e/dev-memory', { data: { enabled: false } })
})

test('a task in a repository with confirmed memory shows the memory its first turn used', async ({ page }) => {
  const repo = newRepo('tars-e2e-focus-dev-memory-')
  const seeded = await page.request.post('/v1/e2e/dev-memory', {
    data: {
      enabled: true,
      folder: repo,
      memories: [
        { kind: 'pitfall', text: 'Run make test before pushing.' },
        { kind: 'convention', text: 'Keep commits small and conventional.' },
      ],
    },
  })
  expect(seeded.ok()).toBe(true)

  await page.goto('/console/focus')
  await page.getByTestId('focus-new-task-open').click()
  await page.getByTestId('focus-new-folder').fill(repo)
  await expect(page.getByTestId('focus-new-folder-status')).toHaveText('Git repository')
  await page.getByTestId('focus-new-goal').fill('[e2e:focus-plan] Add a greeting')
  await openNewTaskOptions(page)
  await page.getByTestId('focus-new-autonomy-ask').check()
  await page.getByTestId('focus-new-start').click()
  await expect(page).toHaveURL(/\/console\/focus\/[^/]+$/)
  const id = sessionId(page)

  await expect(page.getByTestId('focus-plan-gate')).toBeVisible()
  const pipeline = await (await page.request.get(`/v1/focus/pipelines/${encodeURIComponent(id)}`)).json()
  expect(pipeline.memory_used).toHaveLength(2)

  const toggle = page.getByTestId('focus-memory-toggle')
  await expect(toggle).toHaveText(/Memory: 2 notes used/)
  await toggle.click()
  const items = page.getByTestId('focus-memory-item')
  await expect(items).toHaveCount(2)
  await expect(items.nth(0)).toContainText('pitfall')
  await expect(items.nth(0)).toContainText('Run make test before pushing.')
  await expect(items.nth(0)).toContainText('2 sessions')
  await expect(items.nth(1)).toContainText('Keep commits small and conventional.')

  // The route lists exactly what the pipeline recorded.
  const memory = await (await page.request.get(`/v1/focus/pipelines/${encodeURIComponent(id)}/memory`)).json()
  expect(memory.items.map((item: { id: string }) => item.id)).toEqual(pipeline.memory_used)
})

test('a task in a repository without memory shows no memory line', async ({ page }) => {
  const repo = newRepo('tars-e2e-focus-no-memory-')
  await page.goto('/console/focus')
  await page.getByTestId('focus-new-task-open').click()
  await page.getByTestId('focus-new-folder').fill(repo)
  await expect(page.getByTestId('focus-new-folder-status')).toHaveText('Git repository')
  await page.getByTestId('focus-new-goal').fill('[e2e:focus-plan] Add a greeting')
  await openNewTaskOptions(page)
  await page.getByTestId('focus-new-autonomy-ask').check()
  await page.getByTestId('focus-new-start').click()
  await expect(page.getByTestId('focus-plan-gate')).toBeVisible()
  const pipeline = await (await page.request.get(`/v1/focus/pipelines/${encodeURIComponent(sessionId(page))}`)).json()
  expect(pipeline.memory_used).toBeUndefined()
  await expect(page.getByTestId('focus-memory-used')).toHaveCount(0)
})

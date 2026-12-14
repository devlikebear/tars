// The focus board (focus-first phase 2, W1): tasks grouped by what they
// wait on, a summary line, the critical stops answered in place, and the
// way into focus mode's own settings. The groups come from lib/focusBoard
// over the list and /v1/chat/activity, so the list is stubbed here to put
// one task in each group; a real pipeline checks the row it gets.

import { execFileSync } from 'node:child_process'
import { mkdtempSync, realpathSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { expect, test, type Page } from '@playwright/test'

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

const now = new Date().toISOString()
const item = (id: string, extra: Record<string, unknown>) => ({
  session_id: id,
  title: `Task ${id}`,
  goal: `Goal ${id}`,
  current: 'build',
  current_label: 'Build',
  template: 'dev',
  needs_input: 0,
  updated_at: now,
  phase: 'active',
  ...extra,
})

async function stubBoard(page: Page) {
  // The grouped board: what every desk shows with the board input off.
  await page.route('**/v1/focus/board', (route) => route.fulfill({ json: { enabled: false } }))
  await page.route('**/v1/focus/pipelines', (route) =>
    route.request().method() === 'GET'
      ? route.fulfill({
          json: [
            item('ask', { current: 'plan', current_label: 'Plan', open_gate: 'plan', waiting: { gate: 'plan', cards: 0 } }),
            item('run', {}),
            item('gh', { current: 'pr_review', current_label: 'PR review', pr: { number: 42, checks: { passed: 3, failed: 1, pending: 0 } } }),
            item('idle', {}),
            item('halt', { phase: 'stopped' }),
            item('fin', { phase: 'finished', current: 'merge', current_label: 'Merge' }),
            item('old', { phase: 'finished', current: 'merge', current_label: 'Merge', updated_at: '2020-01-01T00:00:00Z' }),
          ],
        })
      : route.fallback(),
  )
  await page.route('**/v1/chat/activity', (route) => route.fulfill({ json: { running: [{ session_id: 'run' }], pending_approvals: [], queued_approvals: [] } }))
}

test('the board groups tasks by what they wait on and says so in one line', async ({ page }) => {
  await stubBoard(page)
  await page.goto('/console/focus')
  await expect(page.getByTestId('focus-board-summary')).toHaveText('1 running · 1 waiting on you · 1 finished today')
  const groupOf = (id: string) => page.locator(`[data-testid="focus-task"][data-session="${id}"]`)
  await expect(groupOf('ask')).toHaveAttribute('data-group', 'waiting')
  await expect(groupOf('run')).toHaveAttribute('data-group', 'running')
  const titleX = (id: string) => groupOf(id).locator('.task-title').evaluate(el => el.getBoundingClientRect().left)
  expect(await titleX('ask')).toBe(await titleX('run'))
  await expect(groupOf('gh')).toHaveAttribute('data-group', 'facts')
  await expect(groupOf('gh').getByTestId('focus-task-pr')).toHaveText('PR #42 ✓3 ✗1')
  await expect(groupOf('idle')).toHaveAttribute('data-group', 'working')
  await expect(groupOf('halt')).toHaveAttribute('data-group', 'stopped')
  await expect(groupOf('fin')).toHaveAttribute('data-group', 'done')
  // Finished on another day: folded away until asked for.
  await expect(groupOf('old')).toHaveCount(0)
  await page.getByTestId('focus-show-earlier').click()
  await expect(groupOf('old')).toHaveAttribute('data-group', 'earlier')
  // Only critical stops get the answer-in-place cards.
  await expect(page.getByTestId('focus-waiting')).toHaveCount(0)
  // The groups keep the desk's order: the person first.
  const order = await page.locator('section.group').evaluateAll((els) => els.map((el) => el.getAttribute('data-testid')))
  expect(order).toEqual(['focus-group-waiting', 'focus-group-running', 'focus-group-facts', 'focus-group-working', 'focus-group-stopped', 'focus-group-done', 'focus-group-earlier'])
})

test('a new task shows on the board as in progress', async ({ page }) => {
  const repo = newRepo('tars-e2e-focus-board-')
  const created = await (await page.request.post('/v1/focus/pipelines', { data: { goal: 'Board row check', cwd: repo, isolate: false } })).json()
  const id = created.session_id ?? created.pipeline?.session_id
  expect(id).toBeTruthy()
  await page.goto('/console/focus')
  const row = page.locator(`[data-testid="focus-task"][data-session="${id}"]`)
  await expect(row).toBeVisible()
  await expect(row).toHaveAttribute('data-group', /working|running|waiting/)
  // A card selects its task; the detail on the right opens it.
  await row.click()
  await expect(page.getByTestId('focus-board-detail')).toHaveAttribute('data-session', id)
  await page.getByTestId('focus-board-detail-open').click()
  await expect(page).toHaveURL(new RegExp(`/console/focus/${id}$`))
})

test('settings open from the board with phones, the AI and Show all screens', async ({ page }) => {
  await page.goto('/console/focus')
  await page.getByTestId('focus-settings-open').click()
  await expect(page).toHaveURL(/\/console\/focus\/settings$/)
  const settings = page.getByTestId('focus-settings')
  await expect(settings).toHaveAttribute('data-state', 'ready')
  await expect(settings.getByRole('heading', { name: 'Show all screens' })).toBeVisible()
  await expect(settings.getByTestId('easy-settings-phone')).toBeVisible()
  await expect(settings.getByTestId('easy-settings-ai')).toBeVisible()
  await page.getByTestId('focus-settings-back').click()
  await expect(page).toHaveURL(/\/console\/focus$/)
})

test('with focus mode only, a workspace with vibe projects says where they went, once', async ({ page }) => {
  await page.route('**/v1/healthz', async (route) => {
    const real = await route.fetch()
    return route.fulfill({ response: real, json: { ...(await real.json()), console_expert_mode: false } })
  })
  await page.route('**/v1/easy/projects?**', (route) => route.fulfill({ json: { projects: [{ id: 'p1', name: 'Old app' }], counts: {}, archived: 0 } }))
  await page.goto('/console/focus')
  const notice = page.getByTestId('focus-vibe-hidden')
  await expect(notice).toBeVisible()
  await notice.getByRole('button').click()
  await expect(notice).toHaveCount(0)
  await page.reload()
  await expect(page.getByTestId('focus-home')).toBeVisible()
  await expect(page.getByTestId('focus-vibe-hidden')).toHaveCount(0)
})

test('task search includes earlier work and keeps the live totals', async ({ page }) => {
  await stubBoard(page)
  await page.goto('/console/focus')
  const search = page.getByRole('searchbox', { name: 'Search tasks' })
  await expect(search).toBeVisible({ timeout: 5000 })
  await search.fill(' GOAL Old ')
  await expect(page.getByTestId('focus-task')).toHaveCount(1)
  await expect(page.getByTestId('focus-task')).toHaveAttribute('data-group', 'earlier')
  await expect(page.getByTestId('focus-board-summary')).toHaveText('1 running · 1 waiting on you · 1 finished today')
  await search.fill('#42')
  await expect(page.getByTestId('focus-task')).toHaveAttribute('data-session', 'gh')
  await search.fill('no such task')
  await expect(page.getByTestId('focus-no-results')).toBeVisible()
  await search.press('Escape')
  await expect(search).toHaveValue('')
  await expect(page.getByTestId('focus-group-earlier')).toHaveCount(0)
  await expect(page.getByTestId('focus-group-running')).toBeVisible()
})

test('settings shortcuts move keyboard focus to the requested section', async ({ page }) => {
  await page.goto('/console/focus/settings')
  const jump = page.getByTestId('settings-jump-ai')
  await expect(jump).toBeVisible({ timeout: 5000 })
  await jump.click()
  await expect(page.getByTestId('easy-settings-ai')).toBeFocused()
})

test('Focus navigation connects the tools on narrow screens', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 })
  await page.goto('/console/focus/templates')
  for (const tool of ['templates', 'memory', 'release', 'settings']) {
    const current = page.getByTestId('focus-' + tool + '-open')
    if (tool !== 'templates') await current.click()
    await expect(current).toHaveAttribute('aria-current', 'page', { timeout: 5000 })
    await expect(page.getByTestId('focus-' + tool + '-back')).toBeVisible()
    expect(await page.locator('main').evaluate(el => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1)
  }
  await page.getByTestId('focus-settings-back').click()
  await expect(page.getByTestId('focus-home')).toBeVisible()
})

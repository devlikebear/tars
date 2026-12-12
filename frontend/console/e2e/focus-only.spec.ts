// Focus mode only (docs/decisions/focus-first-autonomy.md §2): with
// console_expert_mode ("Show all screens") off — the default — a person sees
// the focus board and its screens, and never reaches the workbench or the
// system screens. The e2e server runs with it on (e2e/webServers.ts) so
// every other spec drives the workbench; here /v1/healthz answers without
// it, which is all the console reads to decide.

import { expect, test, type Page } from '@playwright/test'

async function focusOnly(page: Page, extra: Record<string, unknown> = {}) {
  await page.route('**/v1/healthz', async (route) => {
    const real = await route.fetch()
    const body = await real.json()
    return route.fulfill({ response: real, json: { ...body, console_expert_mode: false, ...extra } })
  })
}

// Nothing in the window that leads into the workbench: no sidebar, no board
// link, no status pill or notification list in the header, no CASE.
async function expectNoWayOut(page: Page) {
  await expect(page.getByRole('navigation', { name: 'Main navigation' })).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Open the board' })).toHaveCount(0)
  await expect(page.getByTestId('focus-view-advanced')).toHaveCount(0)
  await expect(page.getByTestId('focus-open-board')).toHaveCount(0)
  await expect(page.locator('.status-pill')).toHaveCount(0)
  await expect(page.locator('.header-notif-wrapper')).toHaveCount(0)
  await expect(page.locator('.hamburger-btn')).toHaveCount(0)
  await expect(page.locator('.companion-pet')).toHaveCount(0)
}

test('every workbench and system address opens the focus board', async ({ page }) => {
  await focusOnly(page)
  for (const path of ['/console', '/console/system', '/console/chat', '/console/config', '/console/memory', '/console/ops', '/console/cron']) {
    await page.goto(path)
    await expect(page, path).toHaveURL(/\/console\/focus$/)
    await expect(page.getByTestId('focus-home')).toBeVisible()
    await expectNoWayOut(page)
  }
  // What a person still needs stays: the language and the header itself.
  await expect(page.getByRole('group', { name: /language/i })).toBeVisible()
  // The templates screen stays, without its link into the extensions page.
  await page.goto('/console/focus/templates')
  await expect(page).toHaveURL(/\/console\/focus\/templates$/)
  await expect(page.getByTestId('focus-templates-find-on-hub')).toHaveCount(0)
})

test('the keyboard opens nothing from the workbench', async ({ page }) => {
  await focusOnly(page)
  await page.goto('/console/focus')
  await expect(page.getByTestId('focus-home')).toBeVisible()
  // The board's title: a click on the body could land on another spec's task.
  await page.getByTestId('focus-home').locator('h2').first().click()
  await page.keyboard.press('ControlOrMeta+k')
  await page.keyboard.press('Shift+?')
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(page).toHaveURL(/\/console\/focus$/)
})

test('going back to a workbench address in the history stays on the focus board', async ({ page }) => {
  await focusOnly(page)
  await page.goto('/console/focus')
  await expect(page.getByTestId('focus-home')).toBeVisible()
  await page.evaluate(() => {
    window.history.pushState(null, '', '/console/memory')
    window.history.pushState(null, '', '/console/focus')
  })
  await page.goBack()
  await expect(page).toHaveURL(/\/console\/focus$/)
  await expectNoWayOut(page)
})

const pipeline = (session: string) => ({
  version: 1, session_id: session, goal: 'Fix the cron time zone', current: 'build', cards: [], updated_at: '', template: 'dev',
  stages: [
    { id: 'plan', status: 'done', iteration: 1 },
    { id: 'build', kind: 'build', status: 'active', iteration: 1 },
    { id: 'review', kind: 'review', status: 'pending', iteration: 0 },
  ],
})

test("a chat address opens its session's pipeline, or the board when it has none", async ({ page }) => {
  await focusOnly(page)
  await page.route(/\/v1\/focus\/pipelines\/chat-pipe$/, (route) => route.fulfill({ json: pipeline('chat-pipe') }))
  await page.route(/\/v1\/focus\/pipelines\/chat-none$/, (route) => route.fulfill({ status: 404, json: { error: 'not found' } }))
  await page.goto('/console/chat/chat-pipe')
  await expect(page).toHaveURL(/\/console\/focus\/chat-pipe$/)
  await expect(page.getByTestId('focus-pipeline')).toBeVisible()
  await expectNoWayOut(page)

  await page.goto('/console/chat/chat-none')
  await expect(page).toHaveURL(/\/console\/focus$/)
  await expect(page.getByTestId('focus-home')).toBeVisible()
})

test('an alert opens its pipeline directly, without reading vibe projects', async ({ page }) => {
  await focusOnly(page)
  await page.route(/\/v1\/focus\/pipelines\/run-alert$/, (route) => route.fulfill({ json: pipeline('run-alert') }))
  let listRead = false
  page.on('request', (r) => (listRead ||= /\/v1\/easy\/projects/.test(r.url())))
  await page.goto('/console/focus/run-alert')
  await expect(page.getByTestId('focus-pipeline')).toBeVisible()
  await expect(page).toHaveURL(/\/console\/focus\/run-alert$/)
  expect(listRead).toBe(false)
})

// Vibe mode is frozen, not removed: its address still opens it, and nothing
// in it leads into the workbench.
test('vibe mode still opens by its own address', async ({ page }) => {
  await focusOnly(page)
  await page.goto('/console/easy')
  await expect(page).toHaveURL(/\/console\/easy$/)
  await expect(page.getByRole('heading', { name: 'What do you want to make?' })).toBeVisible()
  await expect(page.getByTestId('easy-expert')).toHaveCount(0)
  await expect(page.getByTestId('vibe-expert')).toHaveCount(0)
  await expectNoWayOut(page)
})

// A stuck project: the expert link is gone, and the sentence does not send
// the person to a mode that is not there.
test('a stuck project offers no expert mode', async ({ page }) => {
  await focusOnly(page)
  const id = 'feedfacefeedface'
  const project = {
    id, name: 'Book club', idea: 'Book club', folder: '/p', status: 'ready', session_id: 'vibe-only-s1',
    created_at: '2026-11-24T00:00:00Z', updated_at: '2026-11-24T00:00:00Z',
  }
  await page.route(new RegExp(`/v1/easy/projects/${id}$`), (route) => route.fulfill({ json: { project } }))
  await page.route(/\/v1\/focus\/pipelines\/vibe-only-s1$/, (route) =>
    route.fulfill({
      json: {
        version: 1, session_id: 'vibe-only-s1', goal: 'g', current: 'make', cards: [], updated_at: '', template: 'webapp',
        open_gate: 'blocked',
        stages: [
          { id: 'plan', status: 'done', iteration: 1 },
          { id: 'make', kind: 'build', status: 'blocked', iteration: 1 },
          { id: 'review', kind: 'review', status: 'pending', iteration: 0 },
        ],
      },
    }),
  )
  await page.goto(`/console/easy/${id}`)
  await expect(page.getByTestId('easy-phase')).toHaveAttribute('data-phase', 'stuck')
  await expect(page.getByTestId('easy-message')).toHaveText('It could not go on by itself. Your idea and what is made so far are kept.')
  await expectNoWayOut(page)
  await expect(page.getByTestId('easy-root')).not.toContainText(/expert/i)
})

// A new install (console_default_mode focus, from the skeleton config) sets
// itself up on the focus board: one button sets Claude Code up through the
// easy setup route, and the wizard stays one click away.
test('a new install sets itself up on the focus board', async ({ page }) => {
  let setUp = false
  await page.route('**/v1/healthz', async (route) => {
    const real = await route.fetch()
    const body = await real.json()
    return route.fulfill({ response: real, json: { ...body, console_expert_mode: false, needs_setup: !setUp, console_default_mode: 'focus' } })
  })
  await page.route('**/v1/admin/setup/easy', (route) => {
    setUp = true
    return route.fulfill({ json: { ok: true } })
  })
  // The rest of the first run (e2e/focus-setup.spec.ts) has nothing to ask
  // on a computer that already has the AI and gh.
  await page.route('**/v1/easy/readiness', (route) => route.fulfill({ json: { readiness: { ready: true, engine: 'ok', tools: 'ok' } } }))
  await page.route('**/v1/focus/readiness*', (route) => route.fulfill({ json: { checks: [{ id: 'gh', state: 'ok' }] } }))
  await page.goto('/console')
  await expect(page).toHaveURL(/\/console\/focus$/)
  const setup = page.getByTestId('focus-setup')
  await expect(setup).toBeVisible()
  await expectNoWayOut(page)
  await setup.getByTestId('focus-setup-claude').click()
  // The page loads again, set up: the board.
  await expect(page.getByTestId('focus-home')).toBeVisible({ timeout: 15_000 })
  expect(setUp).toBe(true)
})

test('the focus board setup offers the wizard for another AI', async ({ page }) => {
  await focusOnly(page, { needs_setup: true, console_default_mode: 'focus' })
  await page.goto('/console/focus/templates')
  await expect(page).toHaveURL(/\/console\/focus$/)
  await page.getByTestId('focus-setup-wizard').click()
  await expect(page).toHaveURL(/\/console\/onboarding$/)
})

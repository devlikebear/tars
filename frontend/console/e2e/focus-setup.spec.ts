// The focus board's first run (FocusSetup.svelte, lib/focusSetup.ts): a new
// install is taken one step at a time — choose an AI, install its program,
// sign in to it, GitHub (optional) — and lands on a board that says what to
// do first. Every fact the screen follows is the server's, so each one is
// answered here: /v1/healthz (needs_setup, setup_only), the two readiness
// routes, and the routes a step calls. The real e2e server is already set
// up, so nothing of it is changed.

import { expect, test, type Page } from '@playwright/test'

import { startPollMs } from '../src/lib/easy.ts'

type Desk = {
  // Nothing chosen yet.
  chosen: boolean
  // The AI's program is on this computer.
  installed: boolean
  // The server started after it was installed.
  restarted: boolean
  signedIn: boolean
  gh: 'ok' | 'missing' | 'signed_out'
  calls: string[]
  // The server's operating system, as the readiness answer says it.
  os?: 'darwin' | 'windows'
}

async function newInstall(page: Page, desk: Desk) {
  await page.route('**/v1/healthz', async (route) => {
    const real = await route.fetch()
    const body = await real.json()
    return route.fulfill({
      response: real,
      json: {
        ...body,
        console_expert_mode: false,
        console_default_mode: 'focus',
        needs_setup: !desk.chosen,
        // Without its program the engine cannot start: the server runs
        // with the setup routes only until it starts again.
        setup_only: !desk.chosen || !desk.restarted ? true : undefined,
      },
    })
  })
  await page.route('**/v1/admin/setup/easy', (route) => {
    desk.calls.push('setup')
    desk.chosen = true
    return route.fulfill({ json: { ok: true } })
  })
  await page.route('**/v1/admin/restart', (route) => {
    desk.calls.push('restart')
    desk.restarted = desk.installed
    return route.fulfill({ json: { ok: 'restarting' } })
  })
  await page.route('**/v1/easy/readiness', (route) => {
    const engine = !desk.installed ? 'missing' : desk.signedIn ? 'ok' : 'signed_out'
    const next = engine === 'missing' ? 'install_engine' : engine === 'signed_out' ? 'sign_in' : undefined
    return route.fulfill({
      // The server opens a sign-in window only on macOS.
      json: { readiness: { ready: engine === 'ok', next, engine, engine_kind: 'claude-code-cli', tools: 'ok', os: desk.os ?? 'darwin', sign_in_window: engine === 'signed_out' && desk.os !== 'windows' } },
    })
  })
  await page.route('**/v1/easy/sign-in-window', (route) => {
    desk.calls.push('sign-in-window')
    return route.fulfill({ json: { retry_after: 1 } })
  })
  await page.route('**/v1/focus/readiness*', (route) =>
    route.fulfill({ json: { checks: [{ id: 'model', state: 'ok' }, { id: 'gh', state: desk.gh }, { id: 'tailscale', state: 'missing' }], checked_at: new Date().toISOString() } }),
  )
  // A new install has no tasks and no chats, whatever other specs left on
  // the shared server.
  await page.route('**/v1/focus/pipelines', (route) => (route.request().method() === 'GET' ? route.fulfill({ json: [] }) : route.fallback()))
  await page.route('**/v1/focus/chats*', (route) => (route.request().method() === 'GET' ? route.fulfill({ json: { chats: [] } }) : route.fallback()))
  await page.route('**/v1/focus/queue', (route) => (route.request().method() === 'GET' ? route.fulfill({ json: { entries: [], running: 0, waiting_slot: 0, max_running: 2 } }) : route.fallback()))
}

const stepStates = (page: Page) =>
  page.getByTestId('focus-setup-step').evaluateAll((els) => els.map((el) => `${el.getAttribute('data-step')}:${el.getAttribute('data-step-state')}`).join(' '))

test('a new install goes from choosing an AI to its first task, one step at a time', async ({ page }) => {
  test.setTimeout(120_000)
  const desk: Desk = { chosen: false, installed: false, restarted: false, signedIn: false, gh: 'signed_out', calls: [] }
  // Advance the readiness interval after each simulated external change.
  await page.clock.install()
  await newInstall(page, desk)

  await page.goto('/console')
  await expect(page).toHaveURL(/\/console\/focus$/)
  const setup = page.getByTestId('focus-setup')
  await expect(setup).toHaveAttribute('data-view', 'choose')
  expect(await stepStates(page)).toBe('choose:now install:next signIn:next github:next')

  // Choosing writes the setup and the server starts again; Claude Code is
  // not on this computer, so the next step says how to install it.
  await setup.getByTestId('focus-setup-claude').click()
  await expect(setup).toHaveAttribute('data-view', 'install', { timeout: 20_000 })
  await expect(setup.getByTestId('focus-setup-command')).toHaveText('curl -fsSL https://claude.ai/install.sh | bash')
  await expect(setup.getByTestId('focus-setup-shell')).toHaveText('Terminal')
  expect(await stepStates(page)).toBe('choose:done install:now signIn:next github:next')
  expect(desk.calls).toEqual(['setup'])

  // Installed outside TARS: the screen notices, starts the server again by
  // itself, and asks for the sign-in.
  desk.installed = true
  await page.clock.fastForward(startPollMs)
  await expect(setup).toHaveAttribute('data-view', 'signIn', { timeout: 30_000 })
  expect(desk.calls).toEqual(['setup', 'restart'])
  expect(await stepStates(page)).toBe('choose:done install:done signIn:now github:next')

  await setup.getByTestId('focus-setup-sign-in').click()
  await expect(setup.getByTestId('focus-setup-sign-in-opened')).toBeVisible()
  expect(desk.calls).toEqual(['setup', 'restart', 'sign-in-window'])

  // Signed in outside TARS: GitHub is the last step, and it can wait.
  desk.signedIn = true
  await page.clock.fastForward(startPollMs)
  await expect(setup).toHaveAttribute('data-view', 'github', { timeout: 30_000 })
  await expect(setup.getByTestId('focus-setup-gh')).toHaveAttribute('data-gh', 'signed_out')
  await expect(setup.getByTestId('focus-setup-command')).toHaveText('gh auth login')
  await setup.getByTestId('focus-setup-gh-later').click()

  // The board of someone with nothing on it yet says what to do first.
  const first = page.getByTestId('focus-first-run')
  await expect(first).toBeVisible()
  await expect(page.getByTestId('focus-setup')).toHaveCount(0)

  // Putting GitHub off is not forgotten: the card offers it again.
  await page.getByTestId('focus-first-gh').getByRole('button').click()
  await expect(page.getByTestId('focus-setup')).toHaveAttribute('data-view', 'github')
  desk.gh = 'ok'
  await page.getByTestId('focus-setup-gh-check').click()
  await expect(first).toBeVisible()
  await expect(page.getByTestId('focus-first-gh')).toHaveCount(0)

  // The card's first button opens the new task form.
  await page.getByTestId('focus-first-task').click()
  await expect(page.getByTestId('focus-first-run')).toHaveCount(0)
  await expect(page.getByTestId('focus-new-task-open')).toHaveCount(0)
})

test('a setup that still cannot start the AI after a restart points at the wizard', async ({ page }) => {
  test.setTimeout(60_000)
  // Installed, but the server keeps coming up without an engine.
  const desk: Desk = { chosen: true, installed: true, restarted: false, signedIn: true, gh: 'ok', calls: [] }
  await newInstall(page, desk)
  await page.unroute('**/v1/admin/restart')
  await page.route('**/v1/admin/restart', (route) => {
    desk.calls.push('restart')
    return route.fulfill({ json: { ok: 'restarting' } })
  })

  await page.goto('/console/focus')
  const setup = page.getByTestId('focus-setup')
  await expect(setup).toHaveAttribute('data-view', 'stuck', { timeout: 40_000 })
  // One restart, never a loop.
  expect(desk.calls).toEqual(['restart'])
  await setup.getByTestId('focus-setup-wizard').click()
  await expect(page).toHaveURL(/\/console\/onboarding\?reentry=1$/)
})

test('a computer that already has everything goes straight to the board', async ({ page }) => {
  const desk: Desk = { chosen: false, installed: true, restarted: true, signedIn: true, gh: 'ok', calls: [] }
  await newInstall(page, desk)
  // Choosing is all that is missing; the server comes back with its engine.
  await page.unroute('**/v1/admin/setup/easy')
  await page.route('**/v1/admin/setup/easy', (route) => {
    desk.chosen = true
    return route.fulfill({ json: { ok: true } })
  })
  await page.unroute('**/v1/healthz')
  await page.route('**/v1/healthz', async (route) => {
    const real = await route.fetch()
    const body = await real.json()
    return route.fulfill({ response: real, json: { ...body, console_expert_mode: false, console_default_mode: 'focus', needs_setup: !desk.chosen, setup_only: desk.chosen ? undefined : true } })
  })

  await page.goto('/console/focus')
  await page.getByTestId('focus-setup-claude').click()
  await expect(page.getByTestId('focus-first-run')).toBeVisible({ timeout: 20_000 })
  await expect(page.getByTestId('focus-setup')).toHaveCount(0)
})

// A Windows server: every command is for PowerShell on that computer, and
// the sign-in is a command to run by hand, since no window opens there.
async function windowsSetup(page: Page, words: { shell: string; newWindow: RegExp }) {
  test.setTimeout(120_000)
  const desk: Desk = { chosen: true, installed: false, restarted: false, signedIn: false, gh: 'missing', calls: [], os: 'windows' }
  // Advance the readiness interval after each simulated external change.
  await page.clock.install()
  await newInstall(page, desk)

  await page.goto('/console/focus')
  const setup = page.getByTestId('focus-setup')
  await expect(setup).toHaveAttribute('data-view', 'install', { timeout: 20_000 })
  await expect(setup.getByTestId('focus-setup-command')).toHaveText('irm https://claude.ai/install.ps1 | iex')
  await expect(setup.getByTestId('focus-setup-shell')).toHaveText(words.shell)
  await expect(setup).toContainText('PowerShell')

  desk.installed = true
  await page.clock.fastForward(startPollMs)
  await expect(setup).toHaveAttribute('data-view', 'signIn', { timeout: 30_000 })
  await expect(setup.getByTestId('focus-setup-sign-in')).toHaveCount(0)
  await expect(setup.getByTestId('focus-setup-command')).toHaveText('claude')
  await expect(setup.getByTestId('focus-setup-shell')).toHaveText(words.shell)

  desk.signedIn = true
  await page.clock.fastForward(startPollMs)
  await expect(setup).toHaveAttribute('data-view', 'github', { timeout: 30_000 })
  await expect(setup.getByTestId('focus-setup-command')).toHaveText(['winget install --id GitHub.cli --source winget', 'gh auth login'])
  await expect(setup).toContainText(words.newWindow)
  expect(desk.calls).toEqual(['restart'])
}

test('a Windows server gets PowerShell commands and signs in by hand', async ({ page }) => {
  await windowsSetup(page, { shell: 'PowerShell', newWindow: /open a new PowerShell window/ })
})

test.describe('in Korean', () => {
  test.use({ locale: 'ko-KR' })
  test('a Windows server gets PowerShell commands and signs in by hand', async ({ page }) => {
    await windowsSetup(page, { shell: 'PowerShell', newWindow: /새 PowerShell 창/ })
  })
})

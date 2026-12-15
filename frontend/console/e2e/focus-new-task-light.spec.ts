// New task's first view (FocusNewTask.svelte): only the folder, the goal and
// Start show; the template, how much it decides by itself, more folders and
// every opt-in fold under "More options", whose header names the defaults.
// Starting without opening it sends exactly what the form sent before the
// section existed. The create request is answered here with an error, so no
// task runs in goal mode on the shared e2e server.

import { execFileSync } from 'node:child_process'
import { mkdtempSync, realpathSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { expect, test, type Page } from '@playwright/test'
import { openNewTaskOptions } from './focusNewTask'

function newRepo(): string {
  const repo = realpathSync(mkdtempSync(join(tmpdir(), 'tars-e2e-focus-light-')))
  const git = (...args: string[]) =>
    execFileSync('git', ['-c', 'user.name=E2E', '-c', 'user.email=e2e@example.com', '-c', 'commit.gpgSign=false', ...args], { cwd: repo }) // NOSONAR: the machine's own git from PATH
  git('init', '-q', '-b', 'main')
  writeFileSync(join(repo, 'base.txt'), 'base\n')
  git('add', '-A')
  git('commit', '-q', '-m', 'init')
  return repo
}

// Records the body of the create (or queue) request and refuses it.
async function captureCreate(page: Page): Promise<() => Record<string, unknown> | null> {
  let body: Record<string, unknown> | null = null
  const handler = async (route: import('@playwright/test').Route) => {
    if (route.request().method() !== 'POST') return route.fallback()
    body = route.request().postDataJSON() as Record<string, unknown>
    await route.fulfill({ status: 400, contentType: 'application/json', body: JSON.stringify({ error: 'stopped by the e2e spec' }) })
  }
  await page.route('**/v1/focus/pipelines', handler)
  await page.route('**/v1/focus/queue', handler)
  return () => body
}

test('the light form starts with the defaults and sends the same request as before', async ({ page }) => {
  const repo = newRepo()
  const sent = await captureCreate(page)
  await page.goto('/console/focus')
  await page.getByTestId('focus-new-task-open').click()

  // Folder, goal and Start are shown; the options are folded, and the header
  // says what Start does with them.
  const toggle = page.getByTestId('focus-new-options-toggle')
  await expect(toggle).toHaveAttribute('aria-expanded', 'false')
  await expect(page.getByTestId('focus-new-options')).toHaveCount(0)
  await expect(page.getByTestId('focus-new-autonomy-auto')).toHaveCount(0)
  await expect(page.getByTestId('focus-new-options-summary')).toContainText('Run to the end')
  await expect(page.getByTestId('focus-new-options-summary')).not.toContainText('changed')

  await page.getByTestId('focus-new-folder').fill(repo)
  await expect(page.getByTestId('focus-new-folder-status')).toHaveText('Git repository')
  await page.getByTestId('focus-new-goal').fill('Light form')
  // ⌘/Ctrl+Enter in the goal starts, as the button does.
  await page.getByTestId('focus-new-goal').press('ControlOrMeta+Enter')
  await expect.poll(sent).not.toBeNull()

  const body = sent()!
  expect(typeof body.template).toBe('string')
  const { template, ...rest } = body
  expect(template).not.toBe('')
  expect(rest).toEqual({
    goal: 'Light form',
    // No isolate: the person did not change it, so the server decides.
    cwd: repo,
    goal_mode: true,
    critical_stops: true,
    e2e: 'auto',
  })
  // Nothing opened the section by itself.
  await expect(toggle).toHaveAttribute('aria-expanded', 'false')
})

test('isolation shows the server default for the folder and template and is sent only once changed', async ({ page }) => {
  const repo = newRepo()
  const sent = await captureCreate(page)
  await page.goto('/console/focus')
  await page.getByTestId('focus-new-task-open').click()
  await page.getByTestId('focus-new-folder').fill(repo)
  await expect(page.getByTestId('focus-new-folder-status')).toHaveText('Git repository')
  await openNewTaskOptions(page)
  const box = page.getByTestId('focus-new-isolate')
  // A template that opens a pull request: a worktree by default.
  await page.getByTestId('focus-new-template').selectOption('dev')
  await expect(box).toBeChecked()
  // One without a pr stage: the folder itself, said in plain words.
  await page.getByTestId('focus-new-template').selectOption('writing')
  await expect(box).not.toBeChecked()
  await expect(page.getByTestId('focus-new-isolate-off')).toBeVisible()
  // Back on development, the person opts out: that is what is sent.
  await page.getByTestId('focus-new-template').selectOption('dev')
  await expect(box).toBeChecked()
  await box.uncheck()
  await expect(page.getByTestId('focus-new-isolate-off')).toBeVisible()
  await page.getByTestId('focus-new-goal').fill('In the folder')
  await page.getByTestId('focus-new-start').click()
  await expect.poll(sent).not.toBeNull()
  expect(sent()!.isolate).toBe(false)
})

test('opening More options shows every option and is remembered', async ({ page }) => {
  await page.goto('/console/focus')
  await page.getByTestId('focus-new-task-open').click()
  await openNewTaskOptions(page)
  for (const id of ['focus-new-extra-add', 'focus-new-autonomy-auto', 'focus-new-autonomy-plan', 'focus-new-autonomy-ask', 'focus-new-visual-plan', 'focus-new-screen-checks', 'focus-new-e2e', 'focus-new-second-opinion', 'focus-new-exec-tier', 'focus-new-harness', 'focus-new-promotion']) {
    await expect(page.getByTestId(id)).toBeVisible()
  }
  await expect(page.getByTestId('focus-new-autonomy-auto')).toBeChecked()

  // A changed option is counted in the header.
  await page.getByTestId('focus-new-autonomy-ask').check()
  await expect(page.getByTestId('focus-new-options-summary')).toContainText('Ask at every step · 1 changed')

  // The open section is this browser's choice: the next form opens with it,
  // and closing it is remembered too.
  await page.reload()
  await page.getByTestId('focus-new-task-open').click()
  const toggle = page.getByTestId('focus-new-options-toggle')
  await expect(toggle).toHaveAttribute('aria-expanded', 'true')
  await toggle.click()
  await expect(page.getByTestId('focus-new-options')).toHaveCount(0)
  await page.reload()
  await page.getByTestId('focus-new-task-open').click()
  await expect(page.getByTestId('focus-new-options-toggle')).toHaveAttribute('aria-expanded', 'false')
})

test('a changed option opens the section by itself', async ({ page }) => {
  const repo = newRepo()
  await page.goto('/console/focus')
  await page.getByTestId('focus-new-task-open').click()
  await page.getByTestId('focus-new-folder').fill(repo)
  await expect(page.getByTestId('focus-new-folder-status')).toHaveText('Git repository')
  // Adding a recent folder as another folder is a change inside the section.
  const add = page.getByTestId('focus-new-recent-add-extra').first()
  if ((await add.count()) === 0) test.skip(true, 'no recent folder on this server yet')
  await add.click()
  await expect(page.getByTestId('focus-new-options-toggle')).toHaveAttribute('aria-expanded', 'true')
  await expect(page.getByTestId('focus-new-extra-folder')).toHaveCount(1)
})

test('N opens the task editor on the board without submitting a task', async ({ page }) => {
  await page.goto('/console/focus')
  await expect(page.getByTestId('focus-new-task-open')).toBeVisible()
  await page.keyboard.press('n')
  await expect(page.getByTestId('focus-new-options-toggle')).toBeVisible()
  await expect(page.getByTestId('focus-new-task-open')).toHaveCount(0)
})

test('switching editors keeps both drafts until explicitly closed', async ({ page }) => {
  await page.goto('/console/focus')
  await page.getByTestId('focus-new-task-open').click()
  const goal = page.getByTestId('focus-new-goal')
  await goal.fill('Refactor the console')
  await page.getByTestId('focus-new-chat-open').click()
  const message = page.getByTestId('focus-new-chat-message')
  await message.fill('Where should I start?')
  await page.getByTestId('focus-new-task-open').click()
  await expect(goal).toHaveValue('Refactor the console', { timeout: 3000 })
  await page.getByTestId('focus-new-cancel').click()
  await expect(message).toHaveValue('Where should I start?')
  await expect(message).toBeFocused()
  await page.getByTestId('focus-new-chat-close').click()
  await page.getByTestId('focus-new-task-open').click()
  await expect(goal).toHaveValue('')
})

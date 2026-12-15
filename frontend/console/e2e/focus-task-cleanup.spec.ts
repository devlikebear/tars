// Archiving and deleting a focus task with what it left behind
// (focus_task_cleanup.go): the board's row actions, the plan dialog with
// its warning and forced stop, the archived list with Restore, and Delete
// from the pipeline screen's menu. A real isolated task, so the worktree
// is really removed.

import { execFileSync } from 'node:child_process'
import { existsSync, mkdtempSync, realpathSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { expect, test } from '@playwright/test'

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

test('a task is archived from the board, restored, then deleted from its screen', async ({ page }) => {
  const repo = newRepo('tars-e2e-focus-cleanup-')
  const created = await (await page.request.post('/v1/focus/pipelines', { data: { goal: 'Cleanup check', cwd: repo, isolate: true } })).json()
  const id: string = created.session_id
  expect(id).toBeTruthy()
  const session = await (await page.request.get(`/v1/admin/sessions/${id}`)).json()
  const worktree: string = session.worktree?.path
  expect(worktree).toBeTruthy()
  expect(existsSync(worktree)).toBe(true)

  // On the board, a card selects the task; archive is in the detail's menu.
  await page.goto('/console/focus')
  await page.locator(`[data-testid="focus-task"][data-session="${id}"]`).click()
  const detail = page.getByTestId('focus-board-detail')
  await expect(detail).toHaveAttribute('data-session', id)
  await detail.getByTestId('focus-board-detail-more').click()
  await detail.getByTestId('focus-task-archive').click()

  const dialog = page.getByTestId('focus-task-cleanup')
  await expect(dialog).toHaveAttribute('data-action', 'archive')
  await expect(dialog.locator('[data-testid="focus-task-cleanup-item"][data-kind="worktree"]')).toBeVisible()
  // At its plan stage the task is still working: a warning, and nothing
  // happens without the forced-stop tick.
  await expect(dialog.getByTestId('focus-task-cleanup-warnings')).toBeVisible()
  await expect(dialog.getByTestId('focus-task-cleanup-confirm')).toBeDisabled()
  await dialog.getByTestId('focus-task-cleanup-force').check()
  await dialog.getByTestId('focus-task-cleanup-confirm').click()
  await expect(dialog).toHaveCount(0)

  await expect(page.locator(`[data-testid="focus-task"][data-session="${id}"]`)).toHaveCount(0)
  expect(existsSync(worktree)).toBe(false)
  // Archived tasks fold with finished work.
  const fold = page.getByTestId('focus-fold')
  if ((await fold.getAttribute('aria-expanded')) !== 'true') await fold.click()
  await page.getByTestId('focus-show-archived-tasks').click()
  const archived = page.locator('li.task-item').filter({ has: page.locator(`[data-testid="focus-archived-task"][data-session="${id}"]`) })
  await expect(archived).toBeVisible()
  await archived.hover()
  await archived.getByTestId('focus-task-restore').click()
  await expect(page.locator(`[data-testid="focus-task"][data-session="${id}"]`)).toBeVisible()

  await page.goto(`/console/focus/${id}`)
  await page.getByRole('button', { name: 'More actions' }).click()
  await page.getByTestId('focus-task-delete').click()
  const del = page.getByTestId('focus-task-cleanup')
  await expect(del).toHaveAttribute('data-action', 'delete')
  await expect(del.getByTestId('focus-task-cleanup-confirm')).toBeEnabled()
  await del.getByTestId('focus-task-cleanup-confirm').click()
  await expect(page).toHaveURL(/\/console\/focus$/)
  expect((await page.request.get(`/v1/focus/pipelines/${id}`)).status()).toBe(404)
})

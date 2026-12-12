// The visual plan (focuspipeline/visual_plan.go): a new task may ask for
// its plan as a picture. Turning it on keeps the plan gate for the
// developer, and the plan card shows the screen sketches and the diagram
// the plan carried. A task that did not ask shows neither.

import { execFileSync } from 'node:child_process'
import { mkdtempSync, realpathSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { expect, test, type Page } from '@playwright/test'
import { openNewTaskOptions } from './focusNewTask'

const goal = '[e2e:focus-plan] Add a greeting'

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

async function openNewTask(page: Page, repo: string) {
  await page.goto('/console/focus')
  await page.getByTestId('focus-new-task-open').click()
  await page.getByTestId('focus-new-folder').fill(repo)
  await expect(page.getByTestId('focus-new-folder-status')).toHaveText('Git repository')
  await page.getByTestId('focus-new-goal').fill(goal)
}

test('a task that asks for a visual plan shows the picture at the plan gate', async ({ page }) => {
  const repo = newRepo('tars-e2e-focus-visual-')
  await openNewTask(page, repo)

  // Off by default; on, development work gets a wireframe and the plan
  // gate is kept for the developer.
  await openNewTaskOptions(page)
  await expect(page.getByTestId('focus-new-visual-plan')).not.toBeChecked()
  await expect(page.getByTestId('focus-new-autonomy-auto')).toBeChecked()
  await page.getByTestId('focus-new-visual-plan').check()
  await expect(page.getByTestId('focus-new-visual-plan-wireframe')).toBeChecked()
  await expect(page.getByTestId('focus-new-autonomy-plan')).toBeChecked()
  await expect(page.getByTestId('focus-new-visual-plan-moved')).toBeVisible()

  // Off again gives the level back; a level the developer picks stays.
  await page.getByTestId('focus-new-visual-plan').uncheck()
  await expect(page.getByTestId('focus-new-autonomy-auto')).toBeChecked()
  await page.getByTestId('focus-new-visual-plan').check()
  await page.getByTestId('focus-new-autonomy-auto').check()
  await expect(page.getByTestId('focus-new-visual-plan-auto')).toBeVisible()
  await page.getByTestId('focus-new-autonomy-ask').check()

  await page.getByTestId('focus-new-start').click()
  await expect(page).toHaveURL(/\/console\/focus\/[^/]+$/)
  const id = sessionId(page)

  const gate = page.getByTestId('focus-plan-gate')
  await expect(gate).toBeVisible()
  const pipeline = await (await page.request.get(`/v1/focus/pipelines/${encodeURIComponent(id)}`)).json()
  expect(pipeline.visual_plan).toBe('wireframe')
  expect(pipeline.plan.screens).toHaveLength(1)
  expect(pipeline.plan.diagram).toContain('flowchart TD')

  const sketch = gate.getByTestId('focus-plan-wireframe').getByTestId('easy-sketch')
  await expect(sketch).toHaveCount(1)
  await expect(sketch).toContainText('Sign-up')
  await expect(sketch).toContainText('Join the book club')
  await expect(gate.getByTestId('focus-plan-diagram').locator('svg')).toBeVisible()
  await expect(gate.getByTestId('focus-plan-diagram')).toContainText('Test greet')
})

test('a diagram plan carries no screens, and a task that did not ask carries no picture', async ({ page }) => {
  const repo = newRepo('tars-e2e-focus-visual-diagram-')
  await openNewTask(page, repo)
  await openNewTaskOptions(page)
  await page.getByTestId('focus-new-visual-plan').check()
  await page.getByTestId('focus-new-visual-plan-diagram').check()
  await page.getByTestId('focus-new-autonomy-ask').check()
  await page.getByTestId('focus-new-start').click()
  await expect(page).toHaveURL(/\/console\/focus\/[^/]+$/)
  const gate = page.getByTestId('focus-plan-gate')
  await expect(gate.getByTestId('focus-plan-diagram').locator('svg')).toBeVisible()
  await expect(gate.getByTestId('focus-plan-wireframe')).toHaveCount(0)
  const withDiagram = await (await page.request.get(`/v1/focus/pipelines/${encodeURIComponent(sessionId(page))}`)).json()
  expect(withDiagram.visual_plan).toBe('diagram')
  expect(withDiagram.plan.screens).toBeUndefined()

  await openNewTask(page, newRepo('tars-e2e-focus-visual-none-'))
  await openNewTaskOptions(page)
  await page.getByTestId('focus-new-autonomy-ask').check()
  await page.getByTestId('focus-new-start').click()
  await expect(page).toHaveURL(/\/console\/focus\/[^/]+$/)
  await expect(page.getByTestId('focus-plan-gate')).toBeVisible()
  await expect(page.getByTestId('focus-plan-diagram')).toHaveCount(0)
  await expect(page.getByTestId('focus-plan-wireframe')).toHaveCount(0)
  const plain = await (await page.request.get(`/v1/focus/pipelines/${encodeURIComponent(sessionId(page))}`)).json()
  expect(plain.visual_plan).toBeUndefined()
  expect(plain.plan.diagram).toBeUndefined()
})

// A focus task with bots (docs/decisions/vibe-coder-identity.md, "Amendment":
// bots), end to end with the mock LLM: a template names the plan stage's bot
// and leaves the rest to the built-ins; the task starts from the console's
// own New task screen; every stage's turns run in that stage's bot's own
// conversation, never in the task's visible session; and the task finishes.

import { execFileSync } from 'node:child_process'
import { mkdtempSync, realpathSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { expect, test, type Page } from '@playwright/test'
import { openNewTaskOptions } from './focusNewTask'

function git(dir: string, ...args: string[]) {
  execFileSync('git', ['-c', 'user.name=E2E', '-c', 'user.email=e2e@example.com', '-c', 'commit.gpgSign=false', ...args], { cwd: dir }) // NOSONAR: the machine's own git from PATH
}

function newRepo(prefix: string): string {
  const repo = realpathSync(mkdtempSync(join(tmpdir(), prefix)))
  git(repo, 'init', '-q', '-b', 'main')
  writeFileSync(join(repo, 'base.txt'), 'base\n')
  git(repo, 'add', '-A')
  git(repo, 'commit', '-q', '-m', 'init')
  return repo
}

type Message = { role: string; content: string }
type Pipeline = {
  current: string
  open_gate?: string
  stages: { id: string; status: string; bot?: string; bot_default?: boolean }[]
  bots?: { id: string }[]
  turn_log?: { turn_id: string; bot: string; stage: string }[]
  cards: { kind: string; bot?: string }[]
  pending_turn?: string
  pr_unavailable?: string
  finished_at?: string
}

const sessionId = (page: Page) => decodeURIComponent(page.url().split('/').pop() ?? '')

async function pipelineOf(page: Page, id: string): Promise<Pipeline> {
  return (await page.request.get(`/v1/focus/pipelines/${encodeURIComponent(id)}`)).json()
}

async function historyOf(page: Page, id: string, query = ''): Promise<Message[]> {
  return (await page.request.get(`/v1/focus/pipelines/${encodeURIComponent(id)}/history${query}`)).json()
}

test('a task with bots: started at the desk with its team, every stage in its bot\'s own conversation, and finished', async ({ page }) => {
  const id = 'e2e-bot-dev'
  const template = {
    id,
    name: 'Bot dev',
    stages: [{ id: 'plan', bot: 'leader' }, { id: 'build' }, { id: 'review' }, { id: 'pr' }, { id: 'pr_review' }, { id: 'merge' }],
  }
  // Sent by the console's own page, as the server requires for bots.
  const send = (method: string, path: string, body?: unknown) =>
    page.evaluate(async ([method, path, body]) => {
      const res = await fetch(path as string, {
        method: method as string,
        headers: { 'Content-Type': 'application/json' },
        body: body ? JSON.stringify(body) : undefined,
      })
      return { status: res.status, body: await res.json() }
    }, [method, path, body] as const)

  await page.goto('/console/focus/templates')
  const asked = await send('PUT', `/v1/focus/templates/${id}`, { template })
  expect(asked).toMatchObject({ status: 409, body: { code: 'bot_changes_unconfirmed' } })
  expect(await send('PUT', `/v1/focus/templates/${id}`, { template, bot_changes: asked.body.bot_changes, base_version: asked.body.base_version }))
    .toMatchObject({ status: 200 })
  try {
    // The New task screen shows the team it will start with.
    const repo = newRepo('tars-e2e-focus-bots-')
    await page.goto('/console/focus')
    await page.getByTestId('focus-new-task-open').click()
    await page.getByTestId('focus-new-folder').fill(repo)
    await expect(page.getByTestId('focus-new-folder-status')).toHaveText('Git repository')
    await page.getByTestId('focus-new-goal').fill('[e2e:focus-plan] [e2e:focus-loop] [e2e:focus-pr] Add a greeting')
    await openNewTaskOptions(page)
    await page.getByTestId('focus-new-template').selectOption(id)
    const team = page.getByTestId('focus-new-team')
    await expect(team).toContainText('leader')
    await expect(team).toContainText('Same team as usual (maker)')
    await expect(team).toContainText('Same team as usual (reviewer)')
    await page.getByTestId('focus-new-autonomy-ask').check()
    await page.getByTestId('focus-new-start').click()
    await expect(page).toHaveURL(/\/console\/focus\/[^/]+$/)
    const task = sessionId(page)
    expect((await page.request.put(`/v1/admin/sessions/${encodeURIComponent(task)}/permission-mode`, { data: { mode: 'auto' } })).ok()).toBe(true)

    // The stepper names each stage's bot; the leader plans.
    await expect(page.getByTestId('focus-step-bot-plan')).toBeVisible()
    await expect(page.getByTestId('focus-step-bot-build')).toContainText('Same team as usual')
    await expect(page.locator('[data-testid="focus-card"][data-kind="gate"]')).toBeVisible({ timeout: 20_000 })
    await expect(page.getByTestId('focus-recipient')).toContainText('Your message goes to')
    await page.getByTestId('focus-plan-stage-pr_review').uncheck()
    await page.getByTestId('focus-plan-verify').fill('true')
    await page.getByTestId('focus-gate-approve').click()

    // Build and review pass; the pr stage's draft opens G3.
    await expect(page.getByTestId('focus-pr-gate')).toBeVisible({ timeout: 30_000 })
    await page.getByTestId('focus-pr-approve').click()
    const unavailableNow = async () => {
      const q = await pipelineOf(page, task)
      return !q.pending_turn && (q.pr_unavailable ?? '').includes('e2e gh stub')
    }
    const passByHand = async () => {
      await expect(page.getByTestId('focus-gh-unavailable')).toBeVisible()
      const advanced = page.waitForResponse((r) => r.url().endsWith(`/v1/focus/pipelines/${task}/advance`) && r.request().method() === 'POST')
      await page.getByTestId('focus-gh-pass').click()
      expect((await advanced).status()).toBe(200)
    }
    await expect.poll(unavailableNow, { timeout: 20_000 }).toBe(true)
    await passByHand()
    await expect(page.getByTestId('focus-merge-summary')).toBeVisible()
    await page.getByTestId('focus-gate-approve-generic').click()
    await expect.poll(unavailableNow, { timeout: 20_000 }).toBe(true)
    await passByHand()
    await expect(page.getByTestId('focus-finished')).toBeVisible()

    // Every stage's turns ran in its own bot's conversation.
    const p = await pipelineOf(page, task)
    expect(p.finished_at).toBeTruthy()
    expect(p.bots?.map((b) => b.id)).toEqual(['leader', 'maker', 'reviewer'])
    const ran = new Set((p.turn_log ?? []).map((e) => `${e.stage}:${e.bot}`))
    for (const want of ['plan:leader', 'build:maker', 'review:reviewer', 'pr:maker', 'merge:maker']) {
      expect(ran.has(want), `${want} in ${[...ran].join(', ')}`).toBe(true)
    }
    expect(p.cards.some((c) => c.bot === 'leader')).toBe(true)
    for (const bot of ['leader', 'maker', 'reviewer']) {
      const own = await historyOf(page, task, `?bot=${bot}`)
      expect(own.some((m) => m.role === 'assistant'), `${bot} answered in its own conversation`).toBe(true)
      expect(own.some((m) => m.content.includes('<pipeline-handoff>')), `${bot}'s transcript keeps no handoff`).toBe(false)
    }
    // The task's own session holds none of its bots' replies.
    const visible = await historyOf(page, task)
    expect(visible.filter((m) => m.role === 'assistant')).toEqual([])
  } finally {
    await send('DELETE', `/v1/focus/templates/${id}`).catch(() => undefined)
  }
})

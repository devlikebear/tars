// The engine of one focus task (focus v3 phase 1, wireframe screens 04 and
// 09): the pipeline screen reserves the next engine, asks before the task
// goes to another company, waits for the stage to end, and the server hands
// the task over at the next turn. The e2e server registers a second engine
// (playwright.config.ts: mock:e2e-model-2, "Second"); every engine answers
// from e2e/mock-llm.mjs. The server's side is covered in Go
// (internal/tarsserver/focus_engine_handoff_test.go).

import { execFileSync } from 'node:child_process'
import { mkdtempSync, realpathSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { expect, test } from '@playwright/test'

function git(dir: string, ...args: string[]) {
  execFileSync('git', ['-c', 'user.name=E2E', '-c', 'user.email=e2e@example.com', '-c', 'commit.gpgSign=false', ...args], { cwd: dir }) // NOSONAR: the machine's own git from PATH
}

type Pipeline = {
  open_gate?: string
  plan: Record<string, unknown>
  engine?: { ref: string; gen?: number }
  engine_log?: { kind?: string; to_ref?: string; gen?: number }[]
  engine_reservation?: { state: string; to: string }
}

test('a task is handed to another engine at its next stage', async ({ page }) => {
  const repo = realpathSync(mkdtempSync(join(tmpdir(), 'tars-e2e-focus-engine-')))
  git(repo, 'init', '-q', '-b', 'main')
  writeFileSync(join(repo, 'base.txt'), 'base\n')
  git(repo, 'add', '-A')
  git(repo, 'commit', '-q', '-m', 'init')
  const created = await (await page.request.post('/v1/focus/pipelines', { data: { goal: '[e2e:focus-plan] Add a greeting', cwd: repo, start: true } })).json()
  const id: string = created.session_id
  const path = `/v1/focus/pipelines/${encodeURIComponent(id)}`
  const read = async () => (await (await page.request.get(path)).json()) as Pipeline
  await expect.poll(async () => (await read()).open_gate, { timeout: 30_000 }).toBe('plan')

  // The first reservation is answered as if the next engine belonged to
  // another company: the screen says who gets what before anything goes.
  let askedConsent = false
  const sent: unknown[] = []
  await page.route((u) => u.pathname === `${path}/engine`, async (route) => {
    const body = route.request().postDataJSON() as { consent?: boolean }
    sent.push(body)
    if (!askedConsent && !body.consent) {
      askedConsent = true
      await route.fulfill({
        status: 409,
        json: { error: 'consent', code: 'consent_required', from_vendor: 'anthropic', to_vendor: 'openai', sends: ['goal', 'approved_plan', 'remaining_checks'] },
      })
      return
    }
    await route.continue()
  })

  await page.goto(`/console/focus/${encodeURIComponent(id)}`)
  await page.getByTestId('focus-engine-button').click()
  const panel = page.getByTestId('focus-engine-panel')
  await expect(panel.getByTestId('focus-engine-now')).toHaveText('Now: Auto (tiers)')
  await panel.getByTestId('focus-engine-select').selectOption('mock:e2e-model-2')
  await panel.getByTestId('focus-engine-reserve').click()

  const consent = panel.getByTestId('focus-engine-consent')
  await expect(consent).toContainText('Send this task to OpenAI?')
  await expect(consent).toContainText('the approved plan')
  await expect(consent).toContainText('the checks still to pass')
  await consent.getByTestId('focus-engine-consent-confirm').click()
  await expect(panel.getByTestId('focus-engine-status')).toHaveText('Auto (tiers) → Second · reserved, waiting for this stage to end')
  const [first, second] = sent as { request_id: string; consent?: boolean; to: string; expect_gen: number }[]
  expect(second).toEqual({ ...first, consent: true })
  expect(first.to).toBe('mock:e2e-model-2')

  // Cancelled, then reserved again: the plan gate is still open, so
  // nothing switched.
  await panel.getByTestId('focus-engine-cancel').click()
  await expect(panel.getByTestId('focus-engine-status')).toHaveText('The switch was cancelled.')
  await panel.getByTestId('focus-engine-reserve').click()
  await expect(panel.getByTestId('focus-engine-status')).toHaveText('Auto (tiers) → Second · reserved, waiting for this stage to end')
  expect((await read()).engine).toBeUndefined()

  // The plan is approved: the build turn is the next engine's first.
  const plan = (await read()).plan
  expect((await page.request.post(`${path}/gates/plan`, { data: { action: 'approve', edits: { ...plan, verify: ['true'] } } })).ok()).toBe(true)
  await expect.poll(async () => (await read()).engine_reservation?.state, { timeout: 30_000 }).toBe('applied')
  const after = await read()
  expect(after.engine).toMatchObject({ ref: 'mock:e2e-model-2', gen: 1 })
  expect(after.engine_log?.at(-1)).toMatchObject({ kind: 'manual', to_ref: 'mock:e2e-model-2', gen: 1 })
  await expect(panel.getByTestId('focus-engine-status')).toHaveText('Handed to Second', { timeout: 10_000 })
  await expect(panel.getByTestId('focus-engine-now')).toHaveText('Now: Second')
  // A message the person types now goes to the engine working on the task.
  await expect(page.getByTestId('focus-message-engine')).toContainText('Your messages go to mock:e2e-model-2')
})

test('the default engines are chosen in focus settings', async ({ page }) => {
  const schema = async () => ((await (await page.request.get('/v1/admin/config/schema')).json()) as { values: Record<string, unknown> }).values
  await page.goto('/console/focus/settings')
  const block = page.getByTestId('focus-settings-engine-defaults')
  await expect(block).toBeVisible()
  await block.getByTestId('focus-engine-default-dev').selectOption('mock:e2e-model-2')
  await block.getByTestId('focus-engine-defaults-save').click()
  await expect(block).toContainText('Saved. It takes effect after TARS restarts.')
  expect((await schema()).focus_engine_dev).toBe('mock:e2e-model-2')
  // Back to Auto, so no later spec's task starts on it.
  await block.getByTestId('focus-engine-default-dev').selectOption('auto')
  await block.getByTestId('focus-engine-defaults-save').click()
  await expect.poll(async () => (await schema()).focus_engine_dev ?? '').toBe('')

  // The limit handoff is off unless turned on here, and saved the same way.
  const limit = block.getByTestId('focus-engine-limit-handoff')
  await expect(limit).not.toBeChecked()
  await limit.check()
  await block.getByTestId('focus-engine-defaults-save').click()
  await expect.poll(async () => (await schema()).focus_limit_handoff_enabled).toBe(true)
  await limit.uncheck()
  await block.getByTestId('focus-engine-defaults-save').click()
  await expect.poll(async () => (await schema()).focus_limit_handoff_enabled ?? false).toBe(false)
})

test('a usage limit waited out says why it was not handed over', async ({ page }) => {
  const repo = realpathSync(mkdtempSync(join(tmpdir(), 'tars-e2e-focus-limit-')))
  git(repo, 'init', '-q', '-b', 'main')
  writeFileSync(join(repo, 'base.txt'), 'base\n')
  git(repo, 'add', '-A')
  git(repo, 'commit', '-q', '-m', 'init')
  const created = await (await page.request.post('/v1/focus/pipelines', { data: { goal: '[e2e:focus-plan] Add a greeting', cwd: repo, start: true } })).json()
  const id: string = created.session_id
  const path = `/v1/focus/pipelines/${encodeURIComponent(id)}`
  await expect.poll(async () => ((await (await page.request.get(path)).json()) as Pipeline).open_gate, { timeout: 30_000 }).toBe('plan')
  // Lay a usage-limit wait over the real pipeline: the server's side is
  // covered in Go (focus_limit_handoff_test.go).
  await page.route((u) => u.pathname === path, async (route) => {
    if (route.request().method() !== 'GET') return route.continue()
    const p = await (await route.fetch()).json()
    await route.fulfill({ json: { ...p, goal_mode: { enabled: true, pushes: 0, max_pushes: 20, resume_at: '2099-01-01T05:41:00Z', limit_note: 'auto_handoff_used' } } })
  })
  await page.goto(`/console/focus/${encodeURIComponent(id)}`)
  await expect(page.getByTestId('focus-limit-wait')).toBeVisible()
  await expect(page.getByTestId('focus-limit-note')).toHaveText('Not handed over: this task already used its automatic switch.')
})

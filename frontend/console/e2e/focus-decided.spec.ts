// "What TARS decided" (focus-first-autonomy.md phase 1b, W3): a task in goal
// mode lists the decisions goal mode made, with the rule it applied. Here
// goal mode approves a real pipeline's plan gate; the list shows it, as the
// gate's card shows who decided it.

import { execFileSync } from 'node:child_process'
import { mkdtempSync, realpathSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { expect, test } from '@playwright/test'

function git(dir: string, ...args: string[]) {
  execFileSync('git', ['-c', 'user.name=E2E', '-c', 'user.email=e2e@example.com', '-c', 'commit.gpgSign=false', ...args], { cwd: dir }) // NOSONAR: the machine's own git from PATH
}

test('goal mode\'s decisions are listed with the rule it applied', async ({ page }) => {
  const repo = realpathSync(mkdtempSync(join(tmpdir(), 'tars-e2e-focus-decided-')))
  git(repo, 'init', '-q', '-b', 'main')
  writeFileSync(join(repo, 'base.txt'), 'base\n')
  git(repo, 'add', '-A')
  git(repo, 'commit', '-q', '-m', 'init')
  const res = await page.request.post('/v1/focus/pipelines', { data: { goal: '[e2e:focus-plan] Add a greeting', cwd: repo, isolate: false, start: true, goal_mode: true } })
  expect(res.ok()).toBeTruthy()
  const id: string = (await res.json()).session_id
  const path = `/v1/focus/pipelines/${encodeURIComponent(id)}`

  // Goal mode approves the plan gate by itself.
  await expect.poll(async () => {
    const p = await (await page.request.get(path)).json()
    return (p.cards as { kind: string; decided_by?: string }[]).some((c) => c.kind === 'gate' && c.decided_by === 'goal')
  }, { timeout: 60_000 }).toBe(true)

  await page.goto(`/console/focus/${id}`)
  const list = page.getByTestId('focus-decided')
  await expect(list).toBeVisible()
  const row = list.locator('[data-testid="focus-decided-row"][data-rule="gate"]').first()
  await expect(row).toBeVisible()
  await expect(row).toContainText('Rule: goal mode approves the gate')
  await expect(row.getByTestId('focus-decided-note')).toBeVisible()
})

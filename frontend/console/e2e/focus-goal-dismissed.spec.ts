// Findings goal mode dismissed are never silent: goal mode dismisses a low
// finding only in a review's last allowed fix round, and the pipeline
// screen lists every one it dismissed, labels its card, and lets a person
// take it back. Reaching a last review round in goal mode takes a whole
// run, so this spec lays a goal-dismissed finding over a real pipeline's
// answers and checks what the screen shows and sends; the rule itself and
// the reopen route are covered in Go (internal/focuspipeline/goal_test.go,
// internal/tarsserver/focus_goal_dismissed_test.go).

import { execFileSync } from 'node:child_process'
import { mkdtempSync, realpathSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { expect, test } from '@playwright/test'

function git(dir: string, ...args: string[]) {
  execFileSync('git', ['-c', 'user.name=E2E', '-c', 'user.email=e2e@example.com', '-c', 'commit.gpgSign=false', ...args], { cwd: dir }) // NOSONAR: the machine's own git from PATH
}

const dismissed = {
  id: 'e2e-goal-dismissed',
  kind: 'finding',
  stage: 'plan',
  turn: 1,
  title: 'pid reuse can signal the user\'s process',
  payload: { id: 'f1', severity: 'low', file: 'scope.go', line: 40, title: 'pid reuse can signal the user\'s process', scenario: 'a long turn outlives the pid' },
  state: 'decided',
  decision: 'dismiss',
  decided_by: 'goal',
  decided_at: '2026-12-06T05:00:00Z',
  created_at: '2026-12-06T04:59:00Z',
}

test('a finding goal mode dismissed is listed, labelled and can be taken back', async ({ page }) => {
  const repo = realpathSync(mkdtempSync(join(tmpdir(), 'tars-e2e-focus-goal-dismissed-')))
  git(repo, 'init', '-q', '-b', 'main')
  writeFileSync(join(repo, 'base.txt'), 'base\n')
  git(repo, 'add', '-A')
  git(repo, 'commit', '-q', '-m', 'init')
  const created = await (await page.request.post('/v1/focus/pipelines', { data: { goal: '[e2e:focus-plan] Add a greeting', cwd: repo, isolate: false, start: true } })).json()
  const id: string = created.session_id
  const path = `/v1/focus/pipelines/${encodeURIComponent(id)}`
  // Wait for the first turn to end at the plan gate before laying anything
  // over it: the turn's stream sends the real pipeline when it ends.
  await expect
    .poll(async () => ((await (await page.request.get(path)).json()) as { open_gate?: string }).open_gate, { timeout: 30_000 })
    .toBe('plan')

  let reversed = false
  const reopened: string[] = []
  const overlay = (p: { cards?: unknown[]; reopen?: Record<string, string> }) => {
    if (reversed) return p
    return { ...p, cards: [...(p.cards ?? []), dismissed], reopen: { ...(p.reopen ?? {}), [dismissed.id]: '' } }
  }
  await page.route((u) => u.pathname === path, async (route) => {
    if (route.request().method() !== 'GET') return route.continue()
    await route.fulfill({ json: overlay(await (await route.fetch()).json()) })
  })
  await page.route((u) => u.pathname.startsWith(`${path}/cards/`) && u.pathname.endsWith('/reopen'), async (route) => {
    reopened.push(new URL(route.request().url()).pathname)
    reversed = true
    const pipeline = await (await page.request.get(path)).json()
    await route.fulfill({ json: { pipeline, next_prompt: '' } })
  })

  await page.goto(`/console/focus/${id}`)
  const section = page.getByTestId('focus-goal-dismissed')
  await expect(section).toBeVisible()
  await expect(section).toContainText('Dismissed by goal mode 1')
  const row = section.getByTestId('focus-goal-dismissed-row')
  await expect(row).toContainText('low')
  await expect(row).toContainText('scope.go:40')
  await expect(row).toContainText('pid reuse can signal the user\'s process')
  // The decided list names the rule goal mode applied.
  await expect(page.locator(`[data-testid="focus-decided-row"][data-card-id="${dismissed.id}"]`)).toContainText('Rule: low severity, last fix round — dismissed')
  // Its card carries the label: step the deck to it.
  const card = page.locator(`article[data-card-id="${dismissed.id}"]`)
  for (let i = 0; i < 10 && !(await card.isVisible()); i++) {
    await page.getByTestId('focus-deck-next').click()
  }
  await expect(page.locator(`article[data-card-id="${dismissed.id}"] [data-testid="focus-finding-goal-dismissed"]`)).toHaveText('Dismissed by goal mode')

  await row.getByTestId('focus-goal-dismissed-reopen').click()
  await expect.poll(() => reopened).toEqual([`${path}/cards/${dismissed.id}/reopen`])
  await expect(section).toBeHidden()
})

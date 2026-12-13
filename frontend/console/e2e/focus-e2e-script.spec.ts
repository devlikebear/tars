// The notices a passed delegated end-to-end check leaves behind
// (focus-first-autonomy.md phase 5b): the script that was added and why a
// script was not left. A real script turn needs a checker, an engine that
// writes files and a work tree; the server's side of that runs in Go with
// fake checkers (internal/tarsserver/focus_e2e_script_test.go). This spec
// lays the two notices over a real pipeline's answers and checks what the
// screen shows, in both languages.

import { execFileSync } from 'node:child_process'
import { mkdtempSync, realpathSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { expect, test } from '@playwright/test'

function git(dir: string, ...args: string[]) {
  execFileSync('git', ['-c', 'user.name=E2E', '-c', 'user.email=e2e@example.com', '-c', 'commit.gpgSign=false', ...args], { cwd: dir }) // NOSONAR: the machine's own git from PATH
}

const goal = '@Browser http://127.0.0.1:5199/ the list shows three items'

test('the script a passed check left, and the reason none was left, show on the pipeline', async ({ page }) => {
  const repo = realpathSync(mkdtempSync(join(tmpdir(), 'tars-e2e-focus-script-')))
  git(repo, 'init', '-q', '-b', 'main')
  writeFileSync(join(repo, 'base.txt'), 'base\n')
  git(repo, 'add', '-A')
  git(repo, 'commit', '-q', '-m', 'init')
  const created = await (await page.request.post('/v1/focus/pipelines', { data: { goal: '[e2e:focus-plan] Add a greeting', cwd: repo, isolate: false, start: true } })).json()
  const id: string = created.session_id
  const path = `/v1/focus/pipelines/${encodeURIComponent(id)}`
  // The first turn (start: true) runs on the server; a turn's stream sends
  // the real pipeline when it ends, without what this spec lays over it.
  // Wait for that turn to end at the plan gate before laying anything over.
  await expect
    .poll(async () => ((await (await page.request.get(path)).json()) as { open_gate?: string }).open_gate, { timeout: 30_000 })
    .toBe('plan')

  const notice = (cardID: string, seq: number, stage: string, title: string, payload: Record<string, unknown>) => ({
    id: cardID, kind: 'notice', stage, turn: 1, seq, iteration: 1, title, payload, state: 'unseen', created_at: '2026-12-06T01:00:00Z',
  })
  await page.route((u) => u.pathname === path, async (route) => {
    if (route.request().method() !== 'GET') return route.continue()
    const p = (await (await route.fetch()).json()) as { current: string; cards: unknown[] }
    const cards = [
      ...p.cards,
      notice('script-added', 90, p.current, 'end-to-end script added', { goal, script: 'e2e/list.spec.ts', command: 'npx playwright test e2e/list.spec.ts' }),
      notice('script-none', 91, p.current, 'end-to-end script not left', { goal, reason: 'no_tool' }),
    ]
    await route.fulfill({ json: { ...p, cards } })
  })

  await page.goto(`/console/focus/${id}`)
  // The deck shows one card at a time: step to a card by its heading.
  const show = async (name: string) => {
    const heading = page.getByRole('heading', { name })
    for (let i = 0; i < 6 && !(await heading.isVisible()); i++) {
      const next = page.getByRole('button', { name: 'Next card' })
      await ((await next.isEnabled()) ? next : page.getByRole('button', { name: 'Previous card' })).click()
    }
    await expect(heading).toBeVisible()
  }
  await show('End-to-end script added')
  await expect(page.getByTestId('focus-e2e-script-file')).toHaveText('e2e/list.spec.ts')
  await expect(page.getByTestId('focus-e2e-script')).toContainText('npx playwright test e2e/list.spec.ts')
  await show('End-to-end script not left')
  await expect(page.getByTestId('focus-e2e-script-reason')).toContainText('neither Playwright nor agent-browser')

  // In Korean the same cards read in Korean.
  await page.getByRole('button', { name: 'KO', exact: true }).click()
  await expect(page.getByRole('heading', { name: '종단 검증 스크립트를 남기지 못함' })).toBeVisible()
  await expect(page.getByTestId('focus-e2e-script-reason')).toContainText('Playwright도 agent-browser도 없어서')
})

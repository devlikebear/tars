// Development memory's screen (focus-first §8 phase 5): the board's Memory
// button opens /console/focus/memory, which lists a repository's confirmed
// memories, opens their sources as plain text, pins one and forgets one
// after asking. The console e2e server leaves dev_memory off; this spec
// writes a fixture memory store for its own repository and turns memory on
// through the e2e-only route (internal/tarsserver/e2e_dev_memory.go), and
// off again when it ends.

import { execFileSync } from 'node:child_process'
import { mkdtempSync, realpathSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { expect, test, type Page } from '@playwright/test'
import { openNewTaskOptions } from './focusNewTask'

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

test.afterAll(async ({ request }) => {
  await request.post('/v1/e2e/dev-memory', { data: { enabled: false } })
})

test('the memory screen lists, opens sources, pins and forgets with a confirm', async ({ page }) => {
  const repo = newRepo('tars-e2e-focus-memory-')
  const seeded = await page.request.post('/v1/e2e/dev-memory', {
    data: {
      enabled: true,
      folder: repo,
      memories: [
        { kind: 'pitfall', text: 'Run make test before pushing.', quote: 'we always run <b>make test</b> before a push' },
        { kind: 'convention', text: 'Keep commits small and conventional.', quote: 'small conventional commits please' },
        { kind: 'fact', text: 'The API lives in internal/apihandlers.', state: 'candidate', quote: 'handlers are in internal/apihandlers' },
      ],
    },
  })
  expect(seeded.ok()).toBe(true)
  const { root } = (await seeded.json()) as { root: string }

  await page.goto('/console/focus')
  // With the board input on, the tools other than Settings are in More.
  await page.getByTestId('focus-nav-more').click()
  await page.getByTestId('focus-memory-open').click()
  await expect(page).toHaveURL(/\/console\/focus\/memory$/)
  await expect(page.getByTestId('focus-memory')).toBeVisible()
  await expect(page.getByTestId('focus-memory-switches')).toContainText('same vendor')
  // The Gemini CLI source is off unless the config file turns it on.
  await expect(page.getByTestId('focus-memory-source-gemini')).toHaveAttribute('aria-checked', 'false')
  await expect(page.getByTestId('focus-memory-source-gemini')).toContainText('Gemini CLI')

  await page.getByTestId('focus-memory-repo').selectOption(root)
  const confirmed = page.getByTestId('focus-memory-confirmed').getByTestId('focus-memory-row')
  await expect(confirmed).toHaveCount(2)
  const pitfall = confirmed.filter({ hasText: 'Run make test before pushing.' })
  await expect(pitfall).toContainText('pitfall')
  await expect(pitfall.getByTestId('focus-memory-meta')).toHaveText(/^2 sessions · last \d\d-\d\d$/)
  await expect(pitfall.getByTestId('focus-memory-promote')).toBeVisible()

  // Sources open as plain text: the quote's markup is shown, never parsed.
  await pitfall.getByTestId('focus-memory-sources-toggle').click()
  const sources = pitfall.getByTestId('focus-memory-sources')
  await expect(sources.locator('li')).toHaveCount(2)
  await expect(sources.locator('li').first()).toContainText('we always run <b>make test</b> before a push')
  await expect(sources.locator('b')).toHaveCount(0)
  await expect(sources.locator('li').first()).toContainText('claude_code')
  await expect(sources.locator('li').first()).toContainText('e2e-1')

  // Candidates are folded; each has a Pin, which confirms it.
  await expect(page.getByTestId('focus-memory-candidates')).toHaveCount(0)
  await page.getByTestId('focus-memory-candidates-toggle').click()
  const candidate = page.getByTestId('focus-memory-candidates').getByTestId('focus-memory-row')
  await expect(candidate).toHaveCount(1)
  await expect(candidate.getByTestId('focus-memory-forget')).toHaveCount(0)

  // Pin.
  await pitfall.getByTestId('focus-memory-pin').click()
  await expect(pitfall.getByTestId('focus-memory-pinned')).toBeVisible()
  await expect(pitfall.getByTestId('focus-memory-pin')).toHaveText('Unpin')

  // Forget asks first; Cancel keeps it, Forget it removes it for good.
  const convention = confirmed.filter({ hasText: 'Keep commits small and conventional.' })
  await convention.getByTestId('focus-memory-forget').click()
  await expect(convention.getByTestId('focus-memory-forget-confirm')).toContainText('cannot be undone')
  await convention.getByRole('button', { name: 'Cancel' }).click()
  await expect(convention.getByTestId('focus-memory-forget-confirm')).toHaveCount(0)
  await convention.getByTestId('focus-memory-forget').click()
  await convention.getByTestId('focus-memory-forget-yes').click()
  await expect(confirmed).toHaveCount(1)
  await expect(page.getByTestId('focus-memory-confirmed')).not.toContainText('Keep commits small and conventional.')

  // The server agrees: one confirmed memory left, pinned.
  const items = await (await page.request.get(`/v1/focus/memory/items?repo=${encodeURIComponent(root)}`)).json()
  expect(items.items.map((m: { text: string; pinned: boolean }) => [m.text, m.pinned])).toEqual([['Run make test before pushing.', true]])

  // Back to the board.
  await page.getByTestId('focus-memory-back').click()
  await expect(page).toHaveURL(/\/console\/focus$/)
})

const sessionId = (page: Page) => decodeURIComponent(page.url().split('/').pop() ?? '')

// Focus v3 phase 3: what a person wrote to a focus task is memory. The
// note given with the plan's approval is kept, confirmed at once as the
// person's words, shown with its source and its task, and answers "why".
test("a person's approval note becomes memory that answers why", async ({ page }) => {
  const repo = newRepo('tars-e2e-focus-memory-note-')
  const seeded = await page.request.post('/v1/e2e/dev-memory', { data: { enabled: true, folder: repo, memories: [] } })
  expect(seeded.ok()).toBe(true)
  const { root } = (await seeded.json()) as { root: string }

  await page.goto('/console/focus')
  await page.getByTestId('focus-new-task-open').click()
  await page.getByTestId('focus-new-folder').fill(repo)
  await expect(page.getByTestId('focus-new-folder-status')).toHaveText('Git repository')
  await page.getByTestId('focus-new-goal').fill('[e2e:focus-plan] Refactor the server')
  await openNewTaskOptions(page)
  await page.getByTestId('focus-new-autonomy-ask').check()
  await page.getByTestId('focus-new-start').click()
  await expect(page).toHaveURL(/\/console\/focus\/[^/]+$/)
  const id = sessionId(page)

  // Approve with the developer's own reason.
  await expect(page.getByTestId('focus-plan-gate')).toBeVisible()
  await page.getByTestId('focus-plan-approve-note').fill('Keep the API so the mobile app stays compatible.')
  await page.getByTestId('focus-gate-approve').click()
  await expect(page.getByTestId('focus-gate-approve')).toHaveCount(0)

  // The note is on record as said with the approval.
  await expect
    .poll(async () => {
      const p = await (await page.request.get(`/v1/focus/pipelines/${encodeURIComponent(id)}`)).json()
      return (p.said ?? []).map((s: { action?: string; note: string }) => `${s.action}:${s.note}`)
    })
    .toContain('approve:Keep the API so the mobile app stays compatible.')

  // A stopped task gives its facts to the repository's memory.
  expect((await page.request.post(`/v1/focus/pipelines/${encodeURIComponent(id)}/stop`)).ok()).toBe(true)
  await expect
    .poll(async () => {
      const items = await (await page.request.get(`/v1/focus/memory/items?repo=${encodeURIComponent(root)}&all=1`)).json()
      return (items.items ?? []).filter((m: { text_origin?: string; state: string }) => m.text_origin === 'person' && m.state === 'confirmed').length
    })
    .toBe(1)

  await page.goto('/console/focus/memory')
  await page.getByTestId('focus-memory-repo').selectOption(root)
  const note = page.getByTestId('focus-memory-confirmed').getByTestId('focus-memory-row').filter({ hasText: 'Keep the API so the mobile app stays compatible.' })
  await expect(note).toHaveCount(1)
  await expect(note.getByTestId('focus-memory-person')).toHaveText('person')
  await note.getByTestId('focus-memory-sources-toggle').click()
  await expect(note.getByTestId('focus-memory-source-line')).toContainText('person · approval note')

  // Ask why: the answer quotes the note and names where it was written.
  await page.getByTestId('focus-memory-question').fill('Why did we keep the API?')
  await page.getByTestId('focus-memory-ask-button').click()
  await expect(page.getByTestId('focus-memory-answer')).toContainText('Keep the API so the mobile app stays compatible.')
  await expect(page.getByTestId('focus-memory-answer')).toContainText('approval note')

  // The source opens its task.
  await note.getByTestId('focus-memory-evidence').click()
  await expect(page).toHaveURL(new RegExp(`/console/focus/${encodeURIComponent(id)}$`))
})

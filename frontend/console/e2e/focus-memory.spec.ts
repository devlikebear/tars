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

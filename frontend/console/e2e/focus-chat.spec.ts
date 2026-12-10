// Focus chats on the desk (docs/plans/focus-chat W1–W3): a new chat from
// the board, the server's first turn answered (the mock LLM echoes), edits
// turned on, a permission card from [e2e:write3] answered for the chat (no
// "always allow" in a chat), the board's unread dot, and archiving.

import { mkdtempSync, realpathSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { expect, test } from '@playwright/test'

function seedFolder(): string {
  const dir = realpathSync(mkdtempSync(join(tmpdir(), 'tars-e2e-focus-chat-')))
  writeFileSync(join(dir, 'base.txt'), Array.from({ length: 20 }, (_, i) => `line ${i + 1}`).join('\n') + '\n')
  return dir
}

test('a focus chat: new chat, reply, edits with a permission card, unread on the board, archive', async ({ page }) => {
  const dir = seedFolder()
  await page.goto('/console/focus')
  await expect(page.getByTestId('focus-home')).toBeVisible()

  // C opens the sheet; the folder and the first message start it.
  await page.keyboard.press('c')
  await expect(page.getByTestId('focus-new-chat')).toBeVisible()
  await expect(page.getByTestId('focus-new-chat-send')).toBeDisabled()
  await page.getByTestId('focus-new-chat-folder').fill(dir)
  await page.getByTestId('focus-new-chat-message').fill('Why does pulse warn twice?')
  await expect(page.getByTestId('focus-new-chat-send')).toBeEnabled()
  await page.getByTestId('focus-new-chat-send').click()

  // The chat screen follows the server's first turn to its answer.
  await expect(page).toHaveURL(/\/console\/focus\/chat\/[^/]+$/)
  const sessionId = decodeURIComponent(page.url().split('/').pop() ?? '')
  await expect(page.getByTestId('focus-chat-title')).toContainText('Why does pulse warn twice?')
  await expect(page.getByTestId('focus-chat-user').first()).toHaveText('Why does pulse warn twice?')
  await expect(page.getByTestId('focus-chat-assistant').last()).toContainText('Echo: Why does pulse warn twice?')
  await expect(page.getByTestId('focus-chat-permission-menu')).toHaveValue('read')
  await expect(page.getByTestId('focus-chat-make-task')).toBeDisabled()

  // Edits on: a write asks, once / this chat / deny — never always.
  await page.getByTestId('focus-chat-permission-menu').selectOption('edit')
  await expect(page.getByTestId('focus-chat-permission-menu')).toHaveValue('edit')
  await page.getByTestId('focus-chat-input').fill('Edit the files [e2e:write3]')
  await page.getByTestId('focus-chat-input').press('Enter')
  const card = page.locator('[data-testid="focus-chat-log"] .approval:not(.settled)')
  await expect(card).toHaveCount(1)
  await expect(card.getByRole('button', { name: /always/i })).toHaveCount(0)
  await card.getByRole('button', { name: /for this chat/ }).click()
  await expect(page.getByTestId('focus-chat-assistant').last()).toContainText('Wrote 3 files.')
  await expect(page.getByTestId('focus-chat-running')).toHaveCount(0)

  // A reply that came while the screen was not open shows as unread on the
  // board; opening the chat reads it.
  await page.getByTestId('focus-chat-back').click()
  const row = page.locator(`[data-testid="focus-chat"][data-session="${sessionId}"]`)
  await expect(row).toBeVisible()
  await expect(row).toHaveAttribute('data-unread', 'false')
  await expect(row.getByTestId('focus-chat-permission')).toHaveText('Asks before edits')
  const sent = await page.request.post('/v1/chat', { data: { session_id: sessionId, message: 'one more from elsewhere' } })
  expect(sent.ok()).toBe(true)
  await sent.body()
  await expect(row).toHaveAttribute('data-unread', 'true')
  await expect(row).toContainText('Echo: one more from elsewhere')
  await row.click()
  await expect(page.getByTestId('focus-chat-assistant').last()).toContainText('Echo: one more from elsewhere')
  await page.getByTestId('focus-chat-back').click()
  await expect(row).toHaveAttribute('data-unread', 'false')

  // Archived chats fold under "earlier chats".
  await row.click()
  await page.getByTestId('focus-chat-archive').click()
  await expect(page.getByTestId('focus-chat-archived')).toBeVisible()
  await page.getByTestId('focus-chat-back').click()
  await expect(row).toHaveCount(0)
  await page.getByTestId('focus-chats-show-archived').click()
  await expect(row).toBeVisible()
})

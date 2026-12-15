// Focus chats on the desk (docs/plans/focus-chat W1–W3): a new chat from
// the board, the server's first turn answered (the mock LLM echoes), edits
// turned on, a permission card from [e2e:write3] answered for the chat (no
// "always allow" in a chat), the board's unread dot, and archiving. Then
// "Make a task" (step 4): the chat drafts the task ([e2e:focus-chat-draft]
// makes the mock answer with a <focus-task-draft> block), the New task sheet
// opens filled in, the task starts and carries a "Started from a chat" badge,
// and the chat shows the task's card; a chat with no draft falls back to the
// person's last message.

import { mkdtempSync, realpathSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { expect, test, type Page } from '@playwright/test'
import { openNewTaskOptions } from './focusNewTask'

function seedFolder(): string {
  const dir = realpathSync(mkdtempSync(join(tmpdir(), 'tars-e2e-focus-chat-')))
  writeFileSync(join(dir, 'base.txt'), Array.from({ length: 20 }, (_, i) => `line ${i + 1}`).join('\n') + '\n')
  return dir
}

test('a focus chat: new chat, reply, edits with a permission card, unread on the board, archive', async ({ page }) => {
  const dir = seedFolder()
  await page.goto('/console/focus')
  await expect(page.getByTestId('focus-home')).toBeVisible()

  // C opens the sheet with the message box focused; the folder sits
  // under the folded options line.
  await page.keyboard.press('c')
  await expect(page.getByTestId('focus-new-chat')).toBeVisible()
  await expect(page.getByTestId('focus-new-chat-message')).toBeFocused()
  await expect(page.getByTestId('focus-new-chat-send')).toBeDisabled()
  await page.getByTestId('focus-new-chat-options').click()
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
  await expect(page.getByTestId('focus-chat-make-task')).toBeEnabled()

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
  await openFold(page)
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

async function newChat(page: import('@playwright/test').Page, dir: string, message: string): Promise<string> {
  await page.goto('/console/focus')
  await expect(page.getByTestId('focus-home')).toBeVisible()
  await page.keyboard.press('c')
  await page.getByTestId('focus-new-chat-options').click()
  await page.getByTestId('focus-new-chat-folder').fill(dir)
  await page.getByTestId('focus-new-chat-message').fill(message)
  await expect(page.getByTestId('focus-new-chat-send')).toBeEnabled()
  await page.getByTestId('focus-new-chat-send').click()
  await expect(page).toHaveURL(/\/console\/focus\/chat\/[^/]+$/)
  await expect(page.getByTestId('focus-chat-assistant').last()).toContainText('Echo:')
  await expect(page.getByTestId('focus-chat-running')).toHaveCount(0)
  return decodeURIComponent(page.url().split('/').pop() ?? '')
}

test('make a task from a focus chat: the draft fills the sheet, the task links back, the chat shows its card', async ({ page }) => {
  const dir = seedFolder()
  const chatId = await newChat(page, dir, 'Pulse warns twice every night [e2e:focus-chat-draft]')

  await page.getByTestId('focus-chat-make-task').click()
  const sheet = page.getByTestId('focus-new-task')
  await expect(sheet).toBeVisible()
  await expect(page.getByTestId('focus-new-goal')).toHaveValue('Drop the counter from the pulse fingerprint')
  await expect(page.getByTestId('focus-new-background')).toHaveValue(/every tick looks new/)
  await expect(page.getByTestId('focus-new-from-chat')).toContainText('From the chat:')
  await expect(page.getByTestId('focus-new-from-chat-fallback')).toHaveCount(0)
  await expect(page.getByTestId('focus-new-folder')).toHaveValue(dir)
  // The draft turn reads as one line, its reply as the drafted goal.
  await expect(page.getByTestId('focus-chat-user').last()).toHaveText('Make a task')
  await expect(page.getByTestId('focus-chat-assistant').last()).toContainText('Task drafted: Drop the counter from the pulse fingerprint')
  await expect(page.getByTestId('focus-chat-log')).not.toContainText('focus-task-draft')

  await openNewTaskOptions(page)
  await page.getByTestId('focus-new-autonomy-ask').check()
  await expect(page.getByTestId('focus-new-start')).toBeEnabled()
  await page.getByTestId('focus-new-start').click()

  // The task opens; its head links back to the chat, and its first message
  // shows the goal without the <from-chat> block.
  await expect(page.getByTestId('focus-pipeline')).toBeVisible()
  const taskId = decodeURIComponent(page.url().split('/').pop() ?? '')
  expect(taskId).not.toBe(chatId)
  await expect(page.getByTestId('focus-from-chat')).toBeVisible()
  const pipeline = await (await page.request.get(`/v1/focus/pipelines/${encodeURIComponent(taskId)}`)).json()
  expect(pipeline.pipeline?.from_chat ?? pipeline.from_chat).toBe(chatId)
  await expect(page.getByTestId('focus-pipeline')).not.toContainText('<from-chat>')

  await page.getByTestId('focus-from-chat').click()
  await expect(page).toHaveURL(new RegExp(`/console/focus/chat/${encodeURIComponent(chatId)}$`))
  const card = page.locator(`[data-testid="focus-chat-task"][data-session="${taskId}"]`)
  await expect(card).toBeVisible()
  await expect(card).toContainText('Drop the counter from the pulse fingerprint')
  await card.getByTestId('focus-chat-task-open').click()
  await expect(page.getByTestId('focus-pipeline')).toBeVisible()
})

test('make a task from a chat with no usable draft: the last message is the goal', async ({ page }) => {
  const dir = seedFolder()
  await newChat(page, dir, 'Rename the nightly job')
  await page.getByTestId('focus-chat-make-task').click()
  await expect(page.getByTestId('focus-new-task')).toBeVisible()
  await expect(page.getByTestId('focus-new-from-chat-fallback')).toBeVisible()
  await expect(page.getByTestId('focus-new-goal')).toHaveValue('Rename the nightly job')
  await expect(page.getByTestId('focus-new-background')).toHaveValue('')
  await page.getByTestId('focus-new-cancel').click()
  await expect(page.getByTestId('focus-new-task')).toHaveCount(0)
})

test('with every screen shown, a chat address of a focus chat opens the chat screen', async ({ page }) => {
  const dir = seedFolder()
  await newChat(page, dir, 'Where is the nightly log?')
  const sessionId = decodeURIComponent(page.url().split('/').pop() ?? '')
  await page.goto(`/console/chat/${encodeURIComponent(sessionId)}`)
  await expect(page).toHaveURL(new RegExp(`/console/focus/chat/${encodeURIComponent(sessionId)}$`))
  await expect(page.getByTestId('focus-chat-title')).toContainText('Where is the nightly log?')
})

test('a quick question needs no folder: type, press Enter, read the answer', async ({ page }) => {
  await page.goto('/console/focus')
  await expect(page.getByTestId('focus-home')).toBeVisible()
  await page.keyboard.press('c')
  const box = page.getByTestId('focus-new-chat-message')
  await expect(box).toBeFocused()
  await box.fill('What is the weather like today?')
  await expect(page.getByTestId('focus-new-chat-send')).toBeEnabled()
  await box.press('Enter')
  await expect(page).toHaveURL(/\/console\/focus\/chat\/[^/]+$/)
  await expect(page.getByTestId('focus-chat-assistant').last()).toContainText('Echo:')
  // No folder: it only reads, and editing cannot be turned on.
  await expect(page.getByTestId('focus-chat-permission-menu')).toHaveValue('read')
  await expect(page.getByTestId('focus-chat-permission-menu').locator('option[value="edit"]')).toHaveJSProperty('disabled', true)
})

// "Send now": a reply that is still being written is stopped and the typed
// message goes at once; Enter keeps its meaning (wait for the reply to end).
// [e2e:slow] makes the mock stream for about 30 seconds.
async function startSlowChat(page: import('@playwright/test').Page, message: string) {
  await page.goto('/console/focus')
  await expect(page.getByTestId('focus-home')).toBeVisible()
  await page.keyboard.press('c')
  const box = page.getByTestId('focus-new-chat-message')
  await expect(box).toBeFocused()
  await box.fill(message)
  await box.press('Enter')
  await expect(page).toHaveURL(/\/console\/focus\/chat\/[^/]+$/)
  await expect(page.getByTestId('focus-chat-stop')).toBeVisible()
  await expect(page.getByTestId('focus-chat-assistant').last()).toContainText('slow-')
}

test('send now stops the reply being written and sends the typed message at once', async ({ page }) => {
  await startSlowChat(page, 'Write a long answer [e2e:slow]')
  const input = page.getByTestId('focus-chat-input')
  await input.fill('Change of plan')
  await expect(page.getByTestId('focus-chat-send-now')).toBeEnabled()
  await page.getByTestId('focus-chat-send-now').click()

  await expect(page.getByTestId('focus-chat-user').last()).toHaveText('Change of plan')
  await expect(page.getByTestId('focus-chat-assistant').last()).toContainText('Echo: Change of plan')
  await expect(page.getByTestId('focus-chat-queued')).toHaveCount(0)
  await expect(page.getByTestId('focus-chat-send-now-kept')).toHaveCount(0)
  await expect(page.getByTestId('focus-chat-stop')).toHaveCount(0)
})

test('Ctrl+Enter sends now; Enter queues behind the reply', async ({ page }) => {
  await startSlowChat(page, 'Write a long answer [e2e:slow]')
  const input = page.getByTestId('focus-chat-input')
  await input.fill('wait for the end')
  await input.press('Enter')
  await expect(page.getByTestId('focus-chat-queued')).toBeVisible()
  // Enter only queued it: nothing was sent yet.
  await expect(page.getByTestId('focus-chat-user').filter({ hasText: 'wait for the end' })).toHaveCount(0)

  await input.fill('now please')
  await input.press('Control+Enter')
  // Both go, in the order typed, as one message once the reply is stopped.
  await expect(page.getByTestId('focus-chat-user').last()).toContainText('wait for the end')
  await expect(page.getByTestId('focus-chat-user').last()).toContainText('now please')
  await expect(page.getByTestId('focus-chat-assistant').last()).toContainText('Echo:')
  await expect(page.getByTestId('focus-chat-queued')).toHaveCount(0)
})

// The first turn is the server's, so a tool call its mode asks about waits in
// the approval queue. The queue is answered here: this test supplies the
// waiting call (the mock engine asks for none) and reads what the screen sends.
test('a tool call the first turn waits on is answered on the chat screen', async ({ page }) => {
  await page.goto('/console/focus')
  await expect(page.getByTestId('focus-home')).toBeVisible()
  await page.keyboard.press('c')
  const box = page.getByTestId('focus-new-chat-message')
  await expect(box).toBeFocused()
  await box.fill('Does anything wait here?')
  await box.press('Enter')
  await expect(page).toHaveURL(/\/console\/focus\/chat\/[^/]+$/)
  const session = page.url().split('/').pop() ?? ''

  let answered = ''
  await page.route('**/v1/ops/approvals/apr_e2e/*', async (route) => {
    answered = `${route.request().method()} ${new URL(route.request().url()).pathname}`
    await route.fulfill({ json: { ok: true } })
  })
  await page.route('**/v1/ops/approvals', async (route) => {
    const waiting = {
      id: 'apr_e2e',
      type: 'tool_permission',
      status: 'pending',
      requested_at: new Date().toISOString(),
      updated_at: new Date().toISOString(),
      tool_permission: { session_id: session, source: 'focus_chat', tool_name: 'mcp__tars__memory', preview: '{"action":"search"}' },
    }
    await route.fulfill({ json: answered ? [] : [waiting] })
  })

  const bar = page.getByTestId('needs-input')
  await expect(bar).toContainText('This chat waits for your OK to use a tool')
  await expect(bar).toContainText('mcp__tars__memory')
  await bar.getByRole('button', { name: 'Approve' }).click()
  await expect.poll(() => answered).toBe('POST /v1/ops/approvals/apr_e2e/approve')
  await expect(bar).toHaveCount(0)
})

// openFold opens the two-column board's folded line (finished work, chats,
// the queue and search) if this tab has not already.
async function openFold(page: Page) {
  const fold = page.getByTestId('focus-fold')
  await expect(fold).toBeVisible()
  if ((await fold.getAttribute('aria-expanded')) !== 'true') await fold.click()
}

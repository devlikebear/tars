// The focus board's input line (Focus v3 phase 4, focus.main_enabled — the
// e2e server turns it on). Fixed rules decide what a line asks for; no
// model reads it:
//
//   - a question goes to the server's one folderless board chat — the same
//     for every browser, never into a task, and never cancelling a task's
//     turn, even while two tasks hold theirs;
//   - a status question is answered from the board's facts;
//   - a bare "stop" controls nothing: it lists the tasks' own pages;
//   - a request for work opens a draft in the New task sheet, and Start
//     makes a task the server holds in plan mode until its plan is
//     approved; the same request id sent twice makes one task;
//   - with the flag off the board has no input.

import { execFileSync } from 'node:child_process'
import { mkdtempSync, realpathSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { expect, test, type Page } from '@playwright/test'

function git(dir: string, ...args: string[]) {
  execFileSync('git', ['-c', 'user.name=E2E', '-c', 'user.email=e2e@example.com', '-c', 'commit.gpgSign=false', ...args], { cwd: dir }) // NOSONAR: the machine's own git from PATH
}

function newRepo(prefix: string): string {
  const repo = realpathSync(mkdtempSync(join(tmpdir(), prefix)))
  git(repo, 'init', '-q', '-b', 'main')
  writeFileSync(join(repo, 'base.txt'), Array.from({ length: 20 }, (_, i) => `line ${i + 1}`).join('\n') + '\n')
  git(repo, 'add', '-A')
  git(repo, 'commit', '-q', '-m', 'init')
  return repo
}

type Activity = { running?: { session_id: string }[]; pending_approvals?: { session_id: string }[] }

async function activity(page: Page): Promise<Activity> {
  return (await (await page.request.get('/v1/chat/activity')).json()) as Activity
}

// holdTurn starts a turn in a task's session that waits on a write
// approval ([e2e:write3]), so the task is running for as long as the spec
// needs. The request is left open in the page; the turn runs on the server
// whether or not it stays.
async function holdTurn(page: Page, sessionId: string): Promise<void> {
  await page.evaluate((id) => {
    void fetch('/v1/chat', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ session_id: id, message: 'Edit the files [e2e:write3]', interactive_permissions: true }),
    }).then((res) => res.body?.cancel()).catch(() => {})
  }, sessionId)
  await expect.poll(async () => (await activity(page)).pending_approvals?.some((a) => a.session_id === sessionId) ?? false, { timeout: 15_000 }).toBe(true)
}

// release ends a held turn and stops its task, so no approval is left
// waiting for the specs after this one (CASE would open over their screens).
async function release(page: Page, sessionId: string): Promise<void> {
  await page.request.post(`/v1/chat/cancel?session_id=${encodeURIComponent(sessionId)}`)
  await page.request.post(`/v1/focus/pipelines/${encodeURIComponent(sessionId)}/stop`)
  await expect.poll(async () => {
    const now = await activity(page)
    return [...(now.running ?? []), ...(now.pending_approvals ?? [])].some((a) => a.session_id === sessionId)
  }, { timeout: 30_000 }).toBe(false)
}

async function boardChatId(page: Page): Promise<string> {
  return ((await (await page.request.get('/v1/focus/board')).json()) as { chat_id?: string }).chat_id ?? ''
}

const input = (page: Page) => page.getByTestId('focus-main-input')
const reply = (page: Page) => page.getByTestId('focus-main-reply')

async function say(page: Page, line: string): Promise<void> {
  await input(page).fill(line)
  await input(page).press('Enter')
}

test('a question while two tasks run goes to the board chat and leaves both turns alone', async ({ page }) => {
  const repo = newRepo('tars-e2e-focus-main-')
  // A word of its own per run: earlier runs and specs leave tasks on this
  // server with the same titles.
  const tag = `zq${Date.now().toString(36)}`
  const ids: string[] = []
  for (const goal of [`Rename the pulse warning ${tag}a`, `Tidy the release notes ${tag}b`]) {
    const created = (await (await page.request.post('/v1/focus/pipelines', { data: { goal, cwd: repo } })).json()) as { session_id: string }
    ids.push(created.session_id)
  }
  await page.goto('/console/focus')
  for (const id of ids) await holdTurn(page, id)

  try {
    await page.goto('/console/focus')
    await expect(page.getByTestId('focus-main')).toBeVisible()

    // A question: answered in the board chat (the mock LLM echoes).
    await say(page, 'What does pulse watch?')
    await expect(reply(page)).toHaveAttribute('data-intent', 'question')
    await expect(page.getByTestId('focus-main-answer')).toContainText('Echo: What does pulse watch?', { timeout: 15_000 })
    const chatId = await boardChatId(page)
    expect(chatId).not.toBe('')
    expect(ids).not.toContain(chatId)

    // Both task turns still hold their approvals, and neither transcript
    // holds the question.
    const now = await activity(page)
    for (const id of ids) {
      expect(now.pending_approvals?.some((a) => a.session_id === id)).toBe(true)
      const history = await (await page.request.get(`/v1/focus/pipelines/${encodeURIComponent(id)}/history`)).text()
      expect(history).not.toContain('What does pulse watch?')
    }

    // A second question goes to the same chat; one typed while it answers
    // waits for it and follows.
    await say(page, 'And what does reflection do?')
    await say(page, 'Which runs first?')
    await expect(page.getByTestId('focus-main-answer')).toContainText('Echo: Which runs first?', { timeout: 15_000 })
    await expect(page.getByTestId('focus-main-queued')).toHaveCount(0)
    await expect(page.getByTestId('focus-main-cancel')).toHaveCount(0)
    expect(await boardChatId(page)).toBe(chatId)
    const chatHistory = await (await page.request.get(`/v1/focus/chats/${encodeURIComponent(chatId)}/history`)).text()
    const order = ['What does pulse watch?', 'And what does reflection do?', 'Which runs first?'].map((q) => chatHistory.indexOf(q))
    expect(order.every((i) => i >= 0)).toBe(true)
    expect([...order].sort((a, b) => a - b)).toEqual(order)

    // A reload keeps the last exchange in this tab.
    await page.reload()
    await expect(reply(page)).toHaveAttribute('data-intent', 'question')
    await expect(page.getByTestId('focus-main-answer')).toContainText('Echo: Which runs first?')

    // A status question reads the board, no model: without a name, the
    // counts and the tasks that run or wait; with one, that task alone.
    await say(page, "what's running?")
    await expect(reply(page)).toHaveAttribute('data-intent', 'status')
    await expect(page.getByTestId('focus-main-status-counts')).toBeVisible()
    await say(page, `how far is ${tag}b?`)
    await expect(reply(page)).toHaveAttribute('data-intent', 'status')
    await expect(page.getByTestId('focus-main-status-row')).toHaveCount(1)
    await expect(page.locator(`[data-testid="focus-main-status-row"][data-session="${ids[1]}"]`)).toBeVisible()

    // A bare "stop" stops nothing: it points at the tasks' own pages, and
    // both turns still wait on their approvals.
    await say(page, 'stop')
    await expect(reply(page)).toHaveAttribute('data-intent', 'control')
    const target = page.getByTestId('focus-main-control-target').first()
    await expect(target).toBeVisible()
    const after = await activity(page)
    for (const id of ids) expect(after.pending_approvals?.some((a) => a.session_id === id)).toBe(true)
    const targetId = (await target.getAttribute('data-session')) ?? ''
    await target.click()
    await expect(page).toHaveURL(new RegExp(`/console/focus/${targetId}$`))
  } finally {
    for (const id of ids) await release(page, id)
  }
})

test('a request for work opens a draft; Start makes one task, held in plan mode until its plan is approved', async ({ page }) => {
  const repo = newRepo('tars-e2e-focus-main-draft-')
  const folderName = repo.split('/').pop() ?? ''
  const before = (await (await page.request.get('/v1/admin/devices/folders')).json()) as { folders?: { path: string }[] }
  const kept = (before.folders ?? []).map((f) => f.path)
  expect((await page.request.put('/v1/admin/devices/folders', { data: { folders: [...kept, repo] } })).ok()).toBe(true)
  let sessionId = ''
  try {
    await page.goto('/console/focus')
    await say(page, `add a greeting to base.txt in ${folderName} [e2e:focus-plan]`)
    await expect(reply(page)).toHaveAttribute('data-intent', 'task')
    // Nothing is made until the person starts the draft.
    await page.getByTestId('focus-main-open-draft').click()
    await expect(page.getByTestId('focus-new-from-board')).toBeVisible()
    await expect(page.getByTestId('focus-new-goal')).toHaveValue(`add a greeting to base.txt in ${folderName} [e2e:focus-plan]`)
    await expect(page.getByTestId('focus-new-folder')).toHaveValue(repo)
    await expect(page.getByTestId('focus-new-autonomy-hint')).toContainText(/plan/i)

    const sent = page.waitForRequest((r) => r.url().endsWith('/v1/focus/board/tasks') && r.method() === 'POST')
    const answered = page.waitForResponse((r) => r.url().endsWith('/v1/focus/board/tasks'))
    await expect(page.getByTestId('focus-new-start')).toBeEnabled({ timeout: 10_000 })
    await page.getByTestId('focus-new-start').click()
    const body = (await sent).postDataJSON() as Record<string, unknown>
    expect(body.request_id).toBeTruthy()
    const first = (await (await answered).json()) as { session_id?: string; queued?: boolean; queue_id?: string }

    // The same request id again (a second click, a retry) is the same task.
    const again = await page.request.post('/v1/focus/board/tasks', { data: body })
    expect(again.status()).toBe(200)
    const repeated = (await again.json()) as { repeated?: boolean; session_id?: string; queue_id?: string }
    expect(repeated.repeated).toBe(true)
    expect(repeated.session_id ?? repeated.queue_id).toBe(first.session_id ?? first.queue_id)

    test.skip(!first.session_id, 'the task queue was full; the hold is covered by the Go tests')
    sessionId = first.session_id ?? ''
    await expect(page).toHaveURL(new RegExp(`/console/focus/${sessionId}$`))
    const mode = async () => ((await (await page.request.get(`/v1/admin/sessions/${encodeURIComponent(sessionId)}/permission-mode`)).json()) as { mode: string }).mode
    expect(await mode()).toBe('plan')

    // The plan comes back to G1; approving it releases the hold and goal
    // mode takes the task on from there.
    const gate = page.locator('[data-testid="focus-card"][data-kind="gate"]')
    await expect(gate).toBeVisible({ timeout: 15_000 })
    await gate.getByRole('button', { name: /approve/i }).first().click()
    await expect.poll(mode, { timeout: 15_000 }).not.toBe('plan')
  } finally {
    await page.request.put('/v1/admin/devices/folders', { data: { folders: kept } })
    if (sessionId) await release(page, sessionId)
  }
})

test('another browser asks in the same board chat, whatever it kept before', async ({ browser, page }) => {
  await page.goto('/console/focus')
  await say(page, 'Where does the board keep its chat?')
  await expect(page.getByTestId('focus-main-answer')).toContainText('Echo: Where does the board keep its chat?', { timeout: 15_000 })
  const chatId = await boardChatId(page)
  expect(chatId).not.toBe('')

  // A second browser that still holds an id of its own from before.
  const other = await browser.newContext()
  try {
    await other.addInitScript(() => localStorage.setItem('tars.focus.main.chat', 'stale-board-chat'))
    const second = await other.newPage()
    await second.goto('/console/focus')
    await say(second, 'Is this the same chat?')
    await expect(second.getByTestId('focus-main-answer')).toContainText('Echo: Is this the same chat?', { timeout: 15_000 })
    expect(await second.evaluate(() => localStorage.getItem('tars.focus.main.chat'))).toBeNull()
    expect(await boardChatId(second)).toBe(chatId)
    const history = await (await page.request.get(`/v1/focus/chats/${encodeURIComponent(chatId)}/history`)).text()
    expect(history).toContain('Where does the board keep its chat?')
    expect(history).toContain('Is this the same chat?')
  } finally {
    await other.close()
  }

  // Archived, it is replaced by a new board chat on the next question.
  expect((await page.request.patch(`/v1/focus/chats/${encodeURIComponent(chatId)}`, { data: { archived: true } })).ok()).toBe(true)
  await say(page, 'And after archiving?')
  await expect(page.getByTestId('focus-main-answer')).toContainText('Echo: And after archiving?', { timeout: 15_000 })
  const next = await boardChatId(page)
  expect(next).not.toBe('')
  expect(next).not.toBe(chatId)
})

test('with focus.main_enabled off the board has no input', async ({ page }) => {
  await page.route('**/v1/focus/board', (route) => route.fulfill({ json: { enabled: false } }))
  await page.goto('/console/focus')
  await expect(page.getByTestId('focus-home')).toBeVisible()
  await expect(page.getByTestId('focus-new-task-open')).toBeVisible()
  await expect(page.getByTestId('focus-main')).toHaveCount(0)
})

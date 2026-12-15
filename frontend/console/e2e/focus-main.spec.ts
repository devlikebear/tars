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

// The two-column board (phase 4b): with the input on, the board is the
// input, one card per unfinished task and one folded line on the left, and
// the critical stops and the selected task on the right.

async function makeTasks(page: Page, prefix: string, goals: string[]): Promise<string[]> {
  const repo = newRepo(prefix)
  const ids: string[] = []
  for (const goal of goals) {
    const created = (await (await page.request.post('/v1/focus/pipelines', { data: { goal, cwd: repo, isolate: false } })).json()) as { session_id: string }
    ids.push(created.session_id)
  }
  return ids
}

const card = (page: Page, id: string) => page.locator(`[data-testid="focus-task"][data-session="${id}"]`)

test('the board has two columns: cards and the thread on the left, the selected task on the right', async ({ page }) => {
  const tag = `zt${Date.now().toString(36)}`
  const ids = await makeTasks(page, 'tars-e2e-board2-', [`# Columns one ${tag}\n## Problem`, `Columns two ${tag}`])
  await page.goto('/console/focus')
  await expect(page.getByTestId('focus-board2')).toBeVisible()
  const left = page.getByTestId('focus-board-left')
  await expect(left.getByTestId('focus-main-input')).toBeVisible()
  for (const id of ids) await expect(left.locator(`[data-testid="focus-task"][data-session="${id}"]`)).toBeVisible()
  // The goal's markdown is not on the card.
  await expect(card(page, ids[0])).toContainText(`Columns one ${tag}`)
  await expect(card(page, ids[0])).not.toContainText('#')
  // The first card is selected and shown on the right.
  const first = (await left.getByTestId('focus-task').first().getAttribute('data-session')) ?? ''
  await expect(page.getByTestId('focus-board-right').getByTestId('focus-board-detail')).toHaveAttribute('data-session', first)
  await expect(left.getByTestId('focus-task').first()).toHaveAttribute('aria-pressed', 'true')
  // Finished work, chats and search wait behind the one folded line.
  await expect(page.locator('[data-testid^="focus-group-"]')).toHaveCount(0)
  await expect(page.getByRole('searchbox')).toHaveCount(0)
  await page.getByTestId('focus-fold').click()
  await expect(page.getByTestId('focus-fold')).toHaveAttribute('aria-expanded', 'true')
  await expect(page.getByTestId('focus-fold-body')).toBeVisible()
  await expect(page.getByRole('searchbox')).toBeVisible()
  // Kept in the tab.
  await page.reload()
  await expect(page.getByTestId('focus-fold')).toHaveAttribute('aria-expanded', 'true')
  await page.getByTestId('focus-fold').click()
  await expect(page.getByTestId('focus-fold-body')).toHaveCount(0)
})

test('clicking a card selects it; Open task opens it', async ({ page }) => {
  const tag = `zs${Date.now().toString(36)}`
  const ids = await makeTasks(page, 'tars-e2e-board2-select-', [`Select one ${tag}`, `Select two ${tag}`])
  await page.goto('/console/focus')
  await card(page, ids[1]).click()
  await expect(page.getByTestId('focus-board-detail')).toHaveAttribute('data-session', ids[1])
  await expect(card(page, ids[1])).toHaveAttribute('aria-pressed', 'true')
  await expect(page).toHaveURL(/\/console\/focus$/)
  await card(page, ids[0]).click()
  await expect(page.getByTestId('focus-board-detail')).toHaveAttribute('data-session', ids[0])
  // The selection outlives a reload.
  await page.reload()
  await expect(page.getByTestId('focus-board-detail')).toHaveAttribute('data-session', ids[0])
  await page.getByTestId('focus-board-detail-open').click()
  await expect(page).toHaveURL(new RegExp(`/console/focus/${ids[0]}$`))
})

test('a critical stop shows in the right column while another task is selected', async ({ page }) => {
  const tag = `zc${Date.now().toString(36)}`
  const [a, b] = await makeTasks(page, 'tars-e2e-board2-critical-', [`Critical A ${tag}`, `Critical B ${tag}`])
  const critical = {
    kind: 'repetition', reason: 'exhausted', actions: ['retry', 'stop'], at: '2026-12-05T05:00:00Z',
    text: {
      en: { what: `Stopped: Critical B ${tag}`, why: 'The same check keeps failing', labels: ['Try again', 'Stop'] },
      ko: { what: `멈춤: Critical B ${tag}`, why: '같은 검사가 계속 실패함', labels: ['한 번 더', '중지'] },
    },
  }
  let held = false
  await page.route((u) => u.pathname === '/v1/focus/pipelines', async (route) => {
    if (route.request().method() !== 'GET' || new URL(route.request().url()).searchParams.get('archived')) return route.continue()
    const list = (await (await route.fetch()).json()) as { session_id: string }[]
    await route.fulfill({ json: list.map((item) => (item.session_id === b && held ? { ...item, critical, goal_mode: true } : item)) })
  })
  const answered: string[] = []
  await page.route((u) => u.pathname.endsWith('/critical'), async (route) => {
    answered.push(new URL(route.request().url()).pathname)
    held = false
    await route.fulfill({ json: { pipeline: await (await page.request.get(`/v1/focus/pipelines/${encodeURIComponent(b)}`)).json(), next_prompt: '' } })
  })
  await page.goto('/console/focus')
  await card(page, a).click()
  await expect(page.getByTestId('focus-board-detail')).toHaveAttribute('data-session', a)
  held = true
  await page.reload()
  const waiting = page.getByTestId('focus-board-right').getByTestId('focus-waiting')
  await expect(waiting.getByTestId('focus-critical-what')).toHaveText(`Stopped: Critical B ${tag}`)
  // A new stop does not take the selection.
  await expect(page.getByTestId('focus-board-detail')).toHaveAttribute('data-session', a)
  await expect(card(page, b).getByTestId('focus-task-critical')).toBeVisible()
  await waiting.getByTestId('focus-critical-retry').click()
  await expect.poll(() => answered).toEqual([`/v1/focus/pipelines/${b}/critical`])
  await expect(page.getByTestId('focus-waiting')).toHaveCount(0)
})

test('a status answer and a chat answer stack in one thread', async ({ page }) => {
  // A task on the board, so it is the two-column board, not the first run.
  await makeTasks(page, 'tars-e2e-board2-thread-', [`Thread ${Date.now().toString(36)}`])
  await page.goto('/console/focus')
  await say(page, '지금 진행 상황 알려줘')
  await expect(reply(page)).toHaveAttribute('data-intent', 'status')
  await say(page, 'What does the thread keep?')
  await expect(page.getByTestId('focus-main-answer')).toContainText('Echo: What does the thread keep?', { timeout: 15_000 })
  const thread = page.getByTestId('focus-main-thread')
  const intents = async () => thread.locator('[data-intent]').evaluateAll((els) => els.map((e) => e.getAttribute('data-intent')))
  await expect.poll(async () => (await intents()).slice(-2)).toEqual(['status', 'question'])
  // Only the newest exchange carries the answer's controls.
  await expect(page.getByTestId('focus-main-status-counts')).toHaveCount(0)
  // Both survive a reload, in the same order.
  await page.reload()
  await expect.poll(async () => (await intents()).slice(-2)).toEqual(['status', 'question'])
})

test('the draft form opens in the left column and closes back', async ({ page }) => {
  // A task on the board, so it is the two-column board, not the first run.
  await makeTasks(page, 'tars-e2e-board2-form-', [`Form ${Date.now().toString(36)}`])
  await page.goto('/console/focus')
  await say(page, 'fix the typo in the readme')
  await expect(reply(page)).toHaveAttribute('data-intent', 'task')
  await page.getByTestId('focus-main-open-draft').click()
  const left = page.getByTestId('focus-board-left')
  await expect(left.getByTestId('focus-new-from-board')).toBeVisible()
  // The input stays on top; the cards and the thread make room for the form.
  await expect(input(page)).toBeVisible()
  await expect(page.getByTestId('focus-main-thread')).toBeHidden()
  await expect(page.getByTestId('focus-fold')).toBeHidden()
  await left.getByTestId('focus-new-cancel').click()
  await expect(page.getByTestId('focus-main-thread')).toBeVisible()
  await expect(reply(page)).toHaveAttribute('data-intent', 'task')
})

test('the fold line counts finished work and chats', async ({ page }) => {
  const at = new Date().toISOString()
  const done = (id: string) => ({ session_id: id, title: id, goal: id, current: 'merge', open_gate: '', needs_input: 0, updated_at: at, phase: 'finished' })
  await page.route((u) => u.pathname === '/v1/focus/pipelines', async (route) => {
    if (new URL(route.request().url()).searchParams.get('archived')) return route.fulfill({ json: [] })
    await route.fulfill({ json: [done('fold-done-1'), done('fold-done-2')] })
  })
  await page.route((u) => u.pathname === '/v1/focus/chats', (route) => route.fulfill({ json: { chats: [] } }))
  await page.goto('/console/focus')
  await expect(page.getByTestId('focus-fold')).toContainText('Finished today 2')
  await expect(page.getByTestId('focus-fold')).toContainText('Chats 0')
  // No unfinished task: no cards and no right column.
  await expect(page.getByTestId('focus-task')).toHaveCount(0)
  await expect(page.getByTestId('focus-board-right')).toHaveCount(0)
  await page.getByTestId('focus-fold').click()
  await expect(page.getByTestId('focus-group-done').getByTestId('focus-task')).toHaveCount(2)
})

test('the first card is kept as the selection: a new stop elsewhere does not take it', async ({ page }) => {
  const tag = `zk${Date.now().toString(36)}`
  const mine = await makeTasks(page, 'tars-e2e-board2-keep-', [`Keep one ${tag}`, `Keep two ${tag}`])
  let held = ''
  await page.route((u) => u.pathname === '/v1/focus/pipelines', async (route) => {
    if (route.request().method() !== 'GET' || new URL(route.request().url()).searchParams.get('archived')) return route.continue()
    const list = (await (await route.fetch()).json()) as { session_id: string }[]
    const critical = { kind: 'repetition', reason: 'exhausted', actions: ['retry'], at: '2026-12-05T05:00:00Z' }
    await route.fulfill({ json: list.map((item) => (item.session_id === held ? { ...item, critical, goal_mode: true } : item)) })
  })
  await page.goto('/console/focus')
  // Nobody clicks: the first card is shown.
  const shown = (await page.getByTestId('focus-board-detail').getAttribute('data-session')) ?? ''
  expect(shown).not.toBe('')
  held = mine.find((id) => id !== shown) ?? ''
  await page.reload()
  await expect(card(page, held).getByTestId('focus-task-critical')).toBeVisible()
  await expect(page.getByTestId('focus-board-detail')).toHaveAttribute('data-session', shown)
})

test('a card and the detail name the task\'s state in words, and status answers use clean titles', async ({ page }) => {
  const tag = `zw${Date.now().toString(36)}`
  const [id] = await makeTasks(page, 'tars-e2e-board2-words-', [`# Words ${tag}\n## Problem`])
  await page.goto('/console/focus')
  await expect(card(page, id).getByTestId('focus-task-state')).toHaveText('In progress')
  await card(page, id).click()
  await expect(page.getByTestId('focus-board-detail').getByTestId('focus-board-detail-state')).toHaveText('In progress')
  await say(page, `how far is ${tag}?`)
  const row = page.locator(`[data-testid="focus-main-status-row"][data-session="${id}"]`)
  await expect(row).toContainText(`Words ${tag}`)
  await expect(row).not.toContainText('#')
})

test('opening the board does not scroll to the thread', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 420 })
  // A task on the board, so it is the two-column board, not the first run.
  await makeTasks(page, 'tars-e2e-board2-scroll-', [`Scroll ${Date.now().toString(36)}`])
  const log = Array.from({ length: 10 }, (_, i) => ({ at: `2026-12-14T0${i % 10}:00:00Z`, line: `status ${i}`, intent: 'status', tasks: [] }))
  await page.addInitScript((value) => sessionStorage.setItem('tars.focus.main.log', value), JSON.stringify(log))
  await page.goto('/console/focus')
  await expect(page.getByTestId('focus-main-thread')).toBeVisible()
  await page.waitForTimeout(500)
  expect(await page.evaluate(() => window.scrollY)).toBe(0)
})

test('the detail menu stays open while the board refreshes', async ({ page }) => {
  const tag = `zm${Date.now().toString(36)}`
  const [id] = await makeTasks(page, 'tars-e2e-board2-menu-', [`Menu ${tag}`])
  await page.goto('/console/focus')
  await card(page, id).click()
  const detail = page.getByTestId('focus-board-detail')
  await detail.getByTestId('focus-board-detail-more').click()
  await expect(detail.getByTestId('focus-task-archive')).toBeVisible()
  // Another task changes: the board reads its list again.
  const refreshed = page.waitForResponse((r) => new URL(r.url()).pathname === '/v1/focus/pipelines')
  await makeTasks(page, 'tars-e2e-board2-menu-other-', [`Menu other ${tag}`])
  await refreshed
  await page.waitForTimeout(300)
  await expect(detail.getByTestId('focus-task-archive')).toBeVisible()
})

// Items left after the two-column board's review (phase 4b follow-up).

test('a reload while a question is answered follows it, even after a status line', async ({ page }) => {
  await makeTasks(page, 'tars-e2e-board2-follow-', [`Follow ${Date.now().toString(36)}`])
  await page.goto('/console/focus')
  const tag = `slow ${Date.now().toString(36)}`
  await say(page, `Tell me something ${tag} [e2e:slow]`)
  await expect(page.getByTestId('focus-main-thinking').or(page.getByTestId('focus-main-answer'))).toBeVisible({ timeout: 15_000 })
  await say(page, '지금 진행 상황 알려줘')
  await page.reload()
  // The running answer is followed under its own line.
  const live = page.locator('[data-testid="focus-main-reply"][data-intent="question"]')
  await expect(live).toContainText(tag, { timeout: 15_000 })
  await expect(page.getByTestId('focus-main-cancel')).toBeVisible()
  await page.getByTestId('focus-main-cancel').click()
  await expect(page.getByTestId('focus-main-cancel')).toHaveCount(0, { timeout: 30_000 })
})

test('a question asked in another tab shows in this one', async ({ browser, page }) => {
  await makeTasks(page, 'tars-e2e-board2-tabs-', [`Tabs ${Date.now().toString(36)}`])
  await page.goto('/console/focus')
  await expect(page.getByTestId('focus-main-input')).toBeVisible()
  const other = await browser.newContext()
  try {
    const second = await other.newPage()
    await second.goto('/console/focus')
    const line = `Asked elsewhere ${Date.now().toString(36)}`
    await say(second, line)
    await expect(second.getByTestId('focus-main-answer')).toContainText(`Echo: ${line}`, { timeout: 15_000 })
    await expect(page.getByTestId('focus-main-thread')).toContainText(`Echo: ${line}`, { timeout: 30_000 })
  } finally {
    await other.close()
  }
})

test('a question that could not be sent stays in the thread with why', async ({ page }) => {
  await makeTasks(page, 'tars-e2e-board2-fail-', [`Fail ${Date.now().toString(36)}`])
  await page.route((u) => u.pathname === '/v1/focus/board/chat', (route) => route.fulfill({ status: 500, json: { error: 'board chat is down' } }))
  await page.goto('/console/focus')
  const line = `Why was this never sent ${Date.now().toString(36)}?`
  await say(page, line)
  const failed = page.getByTestId('focus-main-send-failed')
  await expect(failed).toBeVisible()
  await expect(page.getByTestId('focus-main-thread')).toContainText(line)
  await page.reload()
  await expect(page.getByTestId('focus-main-thread')).toContainText(line)
})

test('the thread can be folded back to the latest exchanges', async ({ page }) => {
  await makeTasks(page, 'tars-e2e-board2-earlier-', [`Earlier ${Date.now().toString(36)}`])
  const log = Array.from({ length: 10 }, (_, i) => ({ at: `2099-01-01T0${i}:00:00Z`, line: `status ${i}`, intent: 'status', tasks: [] }))
  await page.addInitScript((value) => sessionStorage.setItem('tars.focus.main.log', value), JSON.stringify(log))
  await page.goto('/console/focus')
  const thread = page.getByRole('log', { name: 'Board conversation' })
  await expect(thread).toBeVisible()
  await page.getByTestId('focus-main-show-earlier').click()
  await expect(thread).toContainText('status 0')
  await page.getByTestId('focus-main-hide-earlier').click()
  await expect(thread).not.toContainText('status 0')
  await expect(page.getByTestId('focus-main-show-earlier')).toBeVisible()
})

test('the board menus close on Escape and outside, and arrow keys move through them', async ({ page }) => {
  const [id] = await makeTasks(page, 'tars-e2e-board2-keys-', [`Keys ${Date.now().toString(36)}`])
  await page.goto('/console/focus')
  await card(page, id).click()
  const detail = page.getByTestId('focus-board-detail')
  await detail.getByTestId('focus-board-detail-more').click()
  await expect(detail.getByTestId('focus-task-archive')).toBeVisible()
  await page.keyboard.press('ArrowDown')
  await expect(detail.getByTestId('focus-task-archive')).toBeFocused()
  await page.keyboard.press('ArrowDown')
  await expect(detail.getByTestId('focus-task-delete')).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(detail.getByTestId('focus-task-archive')).toHaveCount(0)
  await expect(detail.getByTestId('focus-board-detail-more')).toBeFocused()
  // The head's More menu closes on a click elsewhere.
  await page.getByTestId('focus-nav-more').click()
  await expect(page.getByTestId('focus-memory-open')).toBeVisible()
  await page.getByTestId('focus-board-summary').click()
  await expect(page.getByTestId('focus-memory-open')).toHaveCount(0)
})

test('the More menu keeps one line per item on a narrow window', async ({ page }) => {
  await makeTasks(page, 'tars-e2e-board2-narrow-', [`Narrow ${Date.now().toString(36)}`])
  await page.setViewportSize({ width: 600, height: 800 })
  await page.goto('/console/focus')
  await page.getByTestId('focus-nav-more').click()
  const item = page.getByTestId('focus-memory-open')
  await expect(item).toBeVisible()
  expect(await item.evaluate((el) => getComputedStyle(el).flexDirection)).toBe('row')
})

test('the detail says when it cannot read the task, and tries again', async ({ page }) => {
  const [id] = await makeTasks(page, 'tars-e2e-board2-detailfail-', [`Detail fail ${Date.now().toString(36)}`])
  let down = true
  await page.route((u) => u.pathname === `/v1/focus/pipelines/${id}`, (route) => (down ? route.fulfill({ status: 500, json: { error: 'no' } }) : route.continue()))
  await page.goto('/console/focus')
  await card(page, id).click()
  const detail = page.getByTestId('focus-board-detail')
  await expect(detail.getByTestId('focus-board-detail-failed')).toBeVisible()
  down = false
  await detail.getByTestId('focus-board-detail-retry').click()
  await expect(detail.getByTestId('focus-board-detail-failed')).toHaveCount(0)
  await expect(detail.locator('.steps')).toBeVisible()
})

test('the detail reads its task again only when that task changes', async ({ page }) => {
  const [id] = await makeTasks(page, 'tars-e2e-board2-reads-', [`Reads ${Date.now().toString(36)}`])
  let reads = 0
  await page.route((u) => u.pathname === `/v1/focus/pipelines/${id}`, (route) => { reads += 1; return route.continue() })
  await page.goto('/console/focus')
  await card(page, id).click()
  await expect(page.getByTestId('focus-board-detail').locator('.steps')).toBeVisible()
  const before = reads
  // Another task changes: the board reads its list again, this one did not change.
  const refreshed = page.waitForResponse((r) => new URL(r.url()).pathname === '/v1/focus/pipelines')
  await makeTasks(page, 'tars-e2e-board2-reads-other-', [`Reads other ${Date.now().toString(36)}`])
  await refreshed
  await page.waitForTimeout(500)
  expect(reads).toBe(before)
})

test('the fold says when search matches only work in progress, and counts failed queue entries', async ({ page }) => {
  const tag = `zf${Date.now().toString(36)}`
  await makeTasks(page, 'tars-e2e-board2-search-', [`Search ${tag}`])
  await page.route((u) => u.pathname === '/v1/focus/queue', (route) => route.fulfill({ json: {
    max_running: 2, running: 0, waiting_slot: 0, resting_limit: false,
    entries: [{ id: 'qf', state: 'failed', goal: 'Gone', title: 'Gone', cwd: '/nowhere', queued_at: '2026-12-15T00:00:00Z', error: 'the folder is gone' }],
  } }))
  await page.goto('/console/focus')
  await expect(page.getByTestId('focus-fold')).toContainText('Queue 1')
  await openFold(page)
  await page.getByRole('searchbox').fill(tag)
  await expect(page.getByTestId('focus-fold-search-cards')).toBeVisible()
})

test('the right column never runs past the window', async ({ page }) => {
  const [id] = await makeTasks(page, 'tars-e2e-board2-sticky-', [`Sticky ${Date.now().toString(36)}`])
  await page.goto('/console/focus')
  await card(page, id).click()
  const right = page.getByTestId('focus-board-right')
  expect(await right.evaluate((el) => getComputedStyle(el).overflowY)).toBe('auto')
  expect(await right.evaluate((el) => getComputedStyle(el).maxHeight)).not.toBe('none')
})

async function openFold(page: Page) {
  const fold = page.getByTestId('focus-fold')
  await expect(fold).toBeVisible()
  if ((await fold.getAttribute('aria-expanded')) !== 'true') await fold.click()
}

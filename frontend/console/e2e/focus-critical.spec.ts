// Critical stops on the focus screens (focus-first-autonomy.md phase 1a).
// A pipeline held at a critical stop shows the server's three lines and one
// button per answer, on the board and on its own screen. Holding a real
// pipeline takes a spent retry budget or three failed PR probes, so this
// spec lays the held state over a real pipeline's answers and checks what
// the screens show and send; the server's side is covered in Go
// (internal/tarsserver/focus_critical_test.go).

import { execFileSync } from 'node:child_process'
import { mkdtempSync, realpathSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { expect, test } from '@playwright/test'

function git(dir: string, ...args: string[]) {
  execFileSync('git', ['-c', 'user.name=E2E', '-c', 'user.email=e2e@example.com', '-c', 'commit.gpgSign=false', ...args], { cwd: dir }) // NOSONAR: the machine's own git from PATH
}

const critical = {
  kind: 'repetition',
  reason: 'exhausted',
  actions: ['instruct', 'retry', 'stop'],
  command: 'make test',
  exit_code: 1,
  count: 20,
  at: '2026-12-05T05:00:00Z',
  text: {
    en: { what: 'Stopped: Add a greeting', why: 'The same check keeps failing: make test (exit 1), 20 retries', labels: ['Send instructions', 'Try again', 'Stop'] },
    ko: { what: '멈춤: Add a greeting', why: '같은 검사가 계속 실패함: make test (exit 1), 재시도 20번', labels: ['지시 보내기', '한 번 더', '중지'] },
  },
}

test('a task held at a critical stop is answered from the board or its own screen', async ({ page }) => {
  const repo = realpathSync(mkdtempSync(join(tmpdir(), 'tars-e2e-focus-critical-')))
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

  let held = true
  const answers: unknown[] = []
  const hold = (p: Record<string, unknown>) => (held ? { ...p, critical_stops: true, critical, goal_mode: { enabled: true, pushes: 20, max_pushes: 20, held: true } } : p)
  await page.route((u) => u.pathname === '/v1/focus/pipelines', async (route) => {
    if (route.request().method() !== 'GET') return route.continue()
    const list = (await (await route.fetch()).json()) as { session_id: string }[]
    await route.fulfill({ json: list.map((item) => (item.session_id === id && held ? { ...item, critical, goal_mode: true } : item)) })
  })
  await page.route((u) => u.pathname === path, async (route) => {
    if (route.request().method() !== 'GET') return route.continue()
    await route.fulfill({ json: hold(await (await route.fetch()).json()) })
  })
  await page.route((u) => u.pathname === `${path}/critical`, async (route) => {
    answers.push(route.request().postDataJSON())
    held = false
    const pipeline = await (await page.request.get(path)).json()
    await route.fulfill({ json: { pipeline, next_prompt: '' } })
  })

  // The board lists it first, with the three lines and the answers.
  await page.goto('/console/focus')
  const waiting = page.getByTestId('focus-waiting')
  await expect(waiting.getByTestId('focus-critical-what')).toHaveText('Stopped: Add a greeting')
  await expect(waiting.getByTestId('focus-critical-why')).toHaveText('The same check keeps failing: make test (exit 1), 20 retries')
  await expect(waiting.getByTestId('focus-critical-instruct')).toHaveText('Send instructions')
  await expect(waiting.getByTestId('focus-critical-retry')).toHaveText('Try again')
  await expect(waiting.getByTestId('focus-critical-stop')).toHaveText('Stop')
  await expect(page.getByTestId('focus-task-critical').first()).toBeVisible()

  // Its own screen shows the same card; "Send instructions" asks for the
  // words first and sends them with the answer.
  await waiting.getByTestId('focus-critical-open').click()
  await expect(page).toHaveURL(new RegExp(`/console/focus/${id}$`))
  const stop = page.getByTestId('focus-critical')
  await expect(stop.getByTestId('focus-critical-what')).toHaveText('Stopped: Add a greeting')
  await stop.getByTestId('focus-critical-instruct').click()
  await expect(stop.getByTestId('focus-critical-send')).toBeDisabled()
  await stop.getByTestId('focus-critical-note').fill('Skip the flaky test and go on')
  await stop.getByTestId('focus-critical-send').click()
  await expect(page.getByTestId('focus-critical')).toHaveCount(0)
  expect(answers).toEqual([{ action: 'instruct', note: 'Skip the flaky test and go on' }])

  // Answered from the board, with no words.
  held = true
  await page.goto('/console/focus')
  await page.getByTestId('focus-waiting').getByTestId('focus-critical-retry').click()
  await expect(page.getByTestId('focus-waiting')).toHaveCount(0)
  expect(answers[1]).toEqual({ action: 'retry' })
})

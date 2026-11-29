// The Start screen's "open the sign-in window" button, on a real server
// whose AI is Claude Code and where nobody is signed in. The shared e2e
// server runs on the mock LLM, so this spec starts its own. Two stand-ins
// take the place of the real programs, so no Terminal window opens and this
// computer's own sign-in is never read or changed:
//
// - claude answers `auth status` from a file in CLAUDE_CONFIG_DIR and writes
//   down anything else it is asked to do;
// - the window (TARS_EASY_SIGN_IN_PATH) runs the script it is given, or
//   fails while the file "broken" exists.

import { spawn, type ChildProcess } from 'node:child_process'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { createServer, type AddressInfo } from 'node:net'
import { tmpdir } from 'node:os'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

import { expect, test, type Page } from '@playwright/test'

import { hiddenWordsIn } from '../src/lib/easy.ts'
import { easyEn, easyKo } from '../src/i18n/sections/easy.ts'
import { tarsServeWebServer } from './webServers.ts'

test.skip(process.platform === 'win32', 'the stand-ins are shell scripts')

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..', '..', '..')

let home: string
let setup: string
let base: string
let server: ChildProcess

const calls = () => (existsSync(join(setup, 'calls')) ? readFileSync(join(setup, 'calls'), 'utf8').trim().split('\n') : [])

async function freePort(): Promise<number> {
  const probe = createServer()
  await new Promise<void>((done) => probe.listen(0, '127.0.0.1', done))
  const { port } = probe.address() as AddressInfo
  await new Promise((done) => probe.close(done))
  return port
}

test.beforeEach(async () => {
  test.setTimeout(300_000)
  home = mkdtempSync(join(tmpdir(), 'tars-e2e-sign-in-'))
  const workspace = join(home, 'workspace')
  mkdirSync(join(workspace, 'config'), { recursive: true })
  writeFileSync(
    join(workspace, 'config', 'tars.config.yaml'),
    [
      'llm:',
      '  providers:',
      '    claude: { kind: claude-code-cli }',
      '  tiers:',
      '    heavy: { provider: claude, model: opus }',
      '    standard: { provider: claude, model: sonnet }',
      '    light: { provider: claude, model: haiku }',
      '  default_tier: standard',
      'pulse:',
      '  enabled: false',
      'reflection:',
      '  enabled: false',
      '',
    ].join('\n'),
  )
  // Not the default setup, and a path the script has to quote.
  setup = join(home, `claude's $HOME`)
  mkdirSync(setup)
  const claude = join(home, 'claude')
  writeFileSync(
    claude,
    `#!/bin/sh
case "$*" in
"auth status --json") if [ -f "$CLAUDE_CONFIG_DIR/signed-in" ]; then echo '{"loggedIn": true}'; else echo '{"loggedIn": false}'; exit 1; fi ;;
"--version") echo "2.0.0 (Claude Code)" ;;
*) echo "$*" >> "$CLAUDE_CONFIG_DIR/calls" ;;
esac
`,
    { mode: 0o755 },
  )
  const terminal = join(home, 'terminal')
  writeFileSync(terminal, `#!/bin/sh\n[ ! -e '${join(home, 'broken')}' ] || { echo 'raw failure text' >&2; exit 1; }\nexec /bin/sh "$1"\n`, { mode: 0o755 })

  const port = await freePort()
  base = `http://127.0.0.1:${port}`
  const serve = tarsServeWebServer({ repoRoot, workspace, tarsPort: port })
  server = spawn(serve.command, {
    cwd: serve.cwd,
    shell: true,
    // Its own group, so stopping it also stops what `go run` started.
    detached: true,
    stdio: 'ignore',
    env: {
      ...process.env,
      ...serve.env,
      CLAUDE_CODE_CLI_PATH: claude,
      CLAUDE_CONFIG_DIR: setup,
      TARS_EASY_SIGN_IN_PATH: terminal,
    },
  })
  await expect
    .poll(() => fetch(`${base}/v1/healthz`).then((res) => res.ok, () => false), { timeout: 240_000, intervals: [500] })
    .toBe(true)
})

test.afterEach(async () => {
  if (server?.pid) {
    const gone = new Promise((done) => server.once('exit', done))
    try {
      process.kill(-server.pid, 'SIGTERM')
      await Promise.race([gone, new Promise((done) => setTimeout(done, 10_000))])
      process.kill(-server.pid, 'SIGKILL')
    } catch { /* already gone */ }
  }
  rmSync(home, { recursive: true, force: true, maxRetries: 3 })
})

async function expectNoHiddenWords(page: Page) {
  const text = await page.getByTestId('easy-root').innerText()
  expect(hiddenWordsIn(text), text).toEqual([])
}

test('the button opens Claude Code’s own sign-in and the screen moves on after it', async ({ page, baseURL }) => {
  const words = easyEn.start.sign_in.window
  const open = page.getByTestId('easy-sign-in-open')
  await page.goto(`${base}/console/easy`)
  await expect(open).toHaveText(words.open)
  await expect(page.getByTestId('easy-start-next')).toContainText('your own Claude account')
  await expectNoHiddenWords(page)
  // The written steps and the line to copy are still there.
  const command = page.getByTestId('easy-start-command')
  await expect(command).toBeHidden()
  await page.getByText(words.byHand).click()
  await expect(command).toHaveText('claude')
  await page.getByText(words.byHand).click()

  await test.step('it could not open', async () => {
    writeFileSync(join(home, 'broken'), '')
    await open.click()
    await expect(page.getByTestId('easy-sign-in-failed')).toHaveText(words.failed)
    await expect(command).toBeVisible()
    await expect(page.getByTestId('easy-root')).not.toContainText('raw failure text')
    await expectNoHiddenWords(page)
    expect(calls()).toEqual([])
    rmSync(join(home, 'broken'))
  })

  await test.step('it opened, once', async () => {
    await open.click()
    await expect(page.getByTestId('easy-sign-in-opened')).toHaveText(words.opened)
    await expect(page.getByTestId('easy-sign-in-failed')).toHaveCount(0)
    await expect(open).toBeDisabled()
    expect(calls()).toEqual(['auth login'])
    await expectNoHiddenWords(page)
  })

  await test.step('a closed window can be opened again after a short wait', async () => {
    await expect(open).toBeEnabled({ timeout: 25_000 })
    await expect(open).toHaveText(words.again)
    await open.click()
    await expect.poll(calls).toEqual(['auth login', 'auth login'])
  })

  await test.step('another page in this browser cannot open it', async () => {
    const other = await page.context().newPage()
    await other.goto(`${baseURL}/console/easy`)
    const sent = await other.evaluate(
      (url) => fetch(url, { method: 'POST', mode: 'no-cors', credentials: 'include' }).then((res) => res.type),
      `${base}/v1/easy/sign-in-window`,
    )
    expect(sent).toBe('opaque')
    // Nor by putting the console in a frame and steering the click.
    await other.setContent(`<iframe src="${base}/console/easy" width="1200" height="800"></iframe>`)
    const frame = other.frameLocator('iframe')
    await expect(frame.getByTestId('easy-start-next')).toHaveAttribute('data-next', 'sign_in')
    await expect(frame.getByTestId('easy-sign-in-open')).toHaveCount(0)
    await other.close()
    expect(calls()).toHaveLength(2)
  })

  // The person finishes in Claude's own window; nothing is clicked here.
  writeFileSync(join(setup, 'signed-in'), '')
  await expect(page.getByTestId('easy-idea')).toBeVisible({ timeout: 20_000 })
  const late = await page.request.post(`${base}/v1/easy/sign-in-window`, { headers: { Origin: base } })
  expect(late.status()).toBe(409)
  expect(calls()).toHaveLength(2)
})

test('in Korean, and only for someone at this computer', async ({ page }) => {
  const words = easyKo.start.sign_in.window
  const open = page.getByTestId('easy-sign-in-open')
  await page.addInitScript(() => localStorage.setItem('tars_console_locale', 'ko'))
  await page.goto(`${base}/console/easy`)
  await expect(open).toHaveText(words.open)
  await expect(page.getByTestId('easy-start-next')).toContainText('내 Claude 계정')
  writeFileSync(join(home, 'broken'), '')
  await open.click()
  await expect(page.getByTestId('easy-sign-in-failed')).toHaveText(words.failed)
  await expectNoHiddenWords(page)
  rmSync(join(home, 'broken'))
  await open.click()
  await expect(page.getByTestId('easy-sign-in-opened')).toHaveText(words.opened)
  await expectNoHiddenWords(page)
  expect(calls()).toEqual(['auth login'])

  // What Tailscale serve adds to a request from another computer.
  const forwarded = { 'X-Forwarded-For': '100.64.0.7', 'X-Forwarded-Proto': 'https' }
  const refused = await page.request.post(`${base}/v1/easy/sign-in-window`, { headers: { ...forwarded, Origin: base } })
  expect(refused.status()).toBe(403)
  expect((await refused.json()).code).toBe('desk_only')

  // So its screen keeps the written steps, with no button.
  await page.route('**/v1/easy/readiness', (route) => route.continue({ headers: { ...route.request().headers(), ...forwarded } }))
  await page.reload()
  await expect(page.getByTestId('easy-start-next')).toContainText(easyKo.start.sign_in.steps[1])
  await expect(open).toHaveCount(0)
  await page.getByText(easyKo.start.help, { exact: true }).click()
  await expect(page.getByTestId('easy-start-command')).toHaveText('claude')
})

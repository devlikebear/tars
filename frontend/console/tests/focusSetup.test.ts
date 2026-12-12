import assert from 'node:assert/strict'
import test from 'node:test'

import type { EasyReadiness } from '../src/lib/easy.ts'
import {
  CLAUDE_INSTALL,
  SETUP_KEYS,
  claudeInstallCommand,
  ghInstallCommand,
  ghStateOf,
  restartForEngine,
  serverOS,
  setSetupFlag,
  setupShell,
  setupFlag,
  setupSteps,
  setupView,
  type SetupFacts,
} from '../src/lib/focusSetup.ts'
import { focusEn, focusKo } from '../src/i18n/sections/focus.ts'

const ready: EasyReadiness = { ready: true, engine: 'ok', engine_kind: 'claude-code-cli', tools: 'ok' }
const facts = (over: Partial<SetupFacts> = {}): SetupFacts => ({
  needsSetup: false,
  setupOnly: false,
  readiness: ready,
  gh: 'ok',
  ghLater: false,
  restarted: false,
  ...over,
})

test('the view follows the order things have to be fixed in', () => {
  // Nothing set up: choose, whatever else is known.
  assert.equal(setupView(facts({ needsSetup: true, setupOnly: true, readiness: null, gh: null })), 'choose')
  // Set up, nothing read yet.
  assert.equal(setupView(facts({ readiness: null })), 'checking')
  // The AI's program is not on this computer: the server runs without it.
  assert.equal(setupView(facts({ setupOnly: true, readiness: { ...ready, ready: false, engine: 'missing', next: 'install_engine' } })), 'install')
  // Installed since the server started: start again, once.
  assert.equal(setupView(facts({ setupOnly: true })), 'restart')
  assert.equal(setupView(facts({ setupOnly: true, readiness: { ...ready, engine: 'signed_out' } })), 'restart')
  assert.equal(setupView(facts({ setupOnly: true, restarted: true })), 'stuck')
  // No AI resolves from the settings though something is set up.
  assert.equal(setupView(facts({ readiness: { ...ready, engine: 'not_set' } })), 'stuck')
  assert.equal(setupView(facts({ readiness: { ...ready, engine: 'signed_out', next: 'sign_in' } })), 'signIn')
  // Missing tools are vibe mode's concern, not a focus task's.
  assert.equal(setupView(facts({ readiness: { ...ready, ready: false, tools: 'missing', next: 'install_tools' } })), 'done')
})

test('GitHub is asked once and never stops the person', () => {
  assert.equal(setupView(facts({ gh: null })), 'checking')
  assert.equal(setupView(facts({ gh: 'missing' })), 'github')
  assert.equal(setupView(facts({ gh: 'signed_out' })), 'github')
  assert.equal(setupView(facts({ gh: 'signed_out', ghLater: true })), 'done')
  assert.equal(setupView(facts({ gh: 'unknown' })), 'done')
  assert.equal(setupView(facts()), 'done')
})

test('the steps are done, now or still to come', () => {
  assert.deepEqual(setupSteps('choose'), { choose: 'now', install: 'next', signIn: 'next', github: 'next' })
  assert.deepEqual(setupSteps('install'), { choose: 'done', install: 'now', signIn: 'next', github: 'next' })
  assert.deepEqual(setupSteps('restart'), { choose: 'done', install: 'now', signIn: 'next', github: 'next' })
  assert.deepEqual(setupSteps('stuck'), { choose: 'done', install: 'now', signIn: 'next', github: 'next' })
  assert.deepEqual(setupSteps('signIn'), { choose: 'done', install: 'done', signIn: 'now', github: 'next' })
  assert.deepEqual(setupSteps('github'), { choose: 'done', install: 'done', signIn: 'done', github: 'now' })
  assert.deepEqual(setupSteps('done'), { choose: 'done', install: 'done', signIn: 'done', github: 'done' })
  // While a fact is read, no step claims to be the one to do.
  assert.deepEqual(setupSteps('checking'), { choose: 'next', install: 'next', signIn: 'next', github: 'next' })
})

test('gh is read from the readiness checks', () => {
  assert.equal(ghStateOf([{ id: 'model', state: 'ok' }, { id: 'gh', state: 'signed_out' }]), 'signed_out')
  assert.equal(ghStateOf([{ id: 'gh', state: 'missing' }]), 'missing')
  assert.equal(ghStateOf([{ id: 'gh', state: 'ok' }]), 'ok')
  assert.equal(ghStateOf([{ id: 'gh', state: 'not_serving' }]), 'unknown')
  assert.equal(ghStateOf([]), 'unknown')
  assert.equal(ghStateOf(undefined), 'unknown')
})

const macUA = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)'
const winUA = 'Mozilla/5.0 (Windows NT 10.0; Win64; x64)'

test("the server's OS decides, not the browser's", () => {
  // A Windows server shown in a browser on a Mac still gets Windows commands.
  assert.equal(serverOS({ os: 'windows' }, macUA), 'windows')
  assert.equal(serverOS({ os: 'darwin' }, winUA), 'darwin')
  assert.equal(serverOS({ os: ' Linux ' }, winUA), 'linux')
  // An OS this screen has no commands for: none, never a guess.
  assert.equal(serverOS({ os: 'freebsd' }, winUA), '')
  // A server too old to say: the browser is the fallback.
  assert.equal(serverOS({}, winUA), 'windows')
  assert.equal(serverOS(null, macUA), 'darwin')
  assert.equal(serverOS(undefined, 'Mozilla/5.0 (X11; Linux x86_64)'), 'linux')
  assert.equal(serverOS(null, ''), '')
})

test('commands and their shell fit the server', () => {
  assert.equal(setupShell('windows'), 'powershell')
  for (const os of ['darwin', 'linux', ''] as const) assert.equal(setupShell(os), 'terminal')
  assert.equal(claudeInstallCommand('windows'), 'irm https://claude.ai/install.ps1 | iex')
  assert.equal(claudeInstallCommand('darwin'), 'curl -fsSL https://claude.ai/install.sh | bash')
  assert.equal(claudeInstallCommand('linux'), CLAUDE_INSTALL.terminal)
  assert.equal(claudeInstallCommand(''), CLAUDE_INSTALL.terminal)
  assert.equal(ghInstallCommand('darwin'), 'brew install gh')
  assert.equal(ghInstallCommand('windows'), 'winget install --id GitHub.cli --source winget')
  assert.equal(ghInstallCommand('linux'), '')
  assert.equal(ghInstallCommand(''), '')
})

test('the setup strings name the shell', () => {
  for (const strings of [focusEn, focusKo]) {
    const s = strings.setup
    assert.ok(s.install.body(s.shells.powershell).includes('PowerShell'))
    assert.ok(s.install.body(s.shells.terminal).includes(s.shells.terminal))
    assert.ok(s.signIn.bodyByHand(s.shells.powershell).includes('PowerShell'))
    assert.ok(s.signIn.failed(s.shells.terminal).includes(s.shells.terminal))
  }
})

test('restarting waits for a server that has its engine', async () => {
  const run = (answers: Array<{ setup_only?: boolean } | Error>, restart: () => Promise<unknown> = async () => ({})) => {
    let i = 0
    return restartForEngine(
      {
        restart,
        health: async () => {
          const a = answers[Math.min(i++, answers.length - 1)]
          if (a instanceof Error) throw a
          return a
        },
        sleep: async () => {},
      },
      20,
    )
  }
  const down = new Error('down')
  assert.equal(await run([{ setup_only: true }, down, down, {}]), 'ready')
  // It went down and came back without an engine: that is the new server.
  assert.equal(await run([down, { setup_only: true }]), 'still')
  // It never went down as far as this screen saw: the old answers are
  // waited out before one counts.
  assert.equal(await run([{ setup_only: true }]), 'still')
  assert.equal(await run([down]), 'timeout')
  assert.equal(await run([{}], async () => { throw new Error('403') }), 'failed')
})

test('flags survive a store that refuses', () => {
  const kept = new Map<string, string>()
  const store = {
    getItem: (k: string) => kept.get(k) ?? null,
    setItem: (k: string, v: string) => void kept.set(k, v),
    removeItem: (k: string) => void kept.delete(k),
  }
  assert.equal(setupFlag(store, SETUP_KEYS.running), false)
  setSetupFlag(store, SETUP_KEYS.running, true)
  assert.equal(setupFlag(store, SETUP_KEYS.running), true)
  setSetupFlag(store, SETUP_KEYS.running, false)
  assert.equal(setupFlag(store, SETUP_KEYS.running), false)

  const refusing = {
    getItem: () => { throw new Error('denied') },
    setItem: () => { throw new Error('denied') },
    removeItem: () => { throw new Error('denied') },
  }
  assert.equal(setupFlag(refusing, SETUP_KEYS.running), false)
  setSetupFlag(refusing, SETUP_KEYS.running, true)
  assert.equal(setupFlag(null, SETUP_KEYS.running), false)
})

test('every setup string exists in both languages', () => {
  const shape = (v: unknown): unknown =>
    typeof v === 'function' ? 'fn' : v && typeof v === 'object' ? Object.fromEntries(Object.entries(v).map(([k, x]) => [k, shape(x)])) : typeof v
  assert.deepEqual(shape(focusKo.setup), shape(focusEn.setup))
  assert.deepEqual(shape(focusKo.home.first), shape(focusEn.home.first))
})

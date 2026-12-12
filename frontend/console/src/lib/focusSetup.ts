// The focus board's first run (FocusSetup.svelte): what a new install still
// needs before a task can run, and the one thing to do now. The screen
// decides nothing itself: every fact is the server's — /v1/healthz
// (needs_setup, setup_only), GET /v1/easy/readiness (is the AI's program
// installed, is it signed in) and GET /v1/focus/readiness (gh).
//
// The order is the order a person has to fix things in: choose an AI,
// install its program, sign in to it, then GitHub, which is optional.

import type { EasyReadiness } from './easy.ts'

export const SETUP_STEPS = ['choose', 'install', 'signIn', 'github'] as const
export type SetupStep = (typeof SETUP_STEPS)[number]
export type SetupStepState = 'done' | 'now' | 'next'

// What the screen shows. Besides the four steps:
//   - checking: a fact has not been read yet.
//   - restart: the AI's program is there now, but the server started
//     without it and has to start again.
//   - stuck: the server still cannot start the AI after that restart, or
//     no AI resolves from the settings; the wizard is the way on.
//   - done: nothing left; the board takes over.
export type SetupView = SetupStep | 'checking' | 'restart' | 'stuck' | 'done'

export type GhState = 'ok' | 'missing' | 'signed_out' | 'unknown'

export type SetupFacts = {
  // /v1/healthz: nothing is set up yet.
  needsSetup: boolean
  // /v1/healthz: the server runs without an engine.
  setupOnly: boolean
  // null until read; a server that cannot answer stays null.
  readiness: EasyReadiness | null
  gh: GhState | null
  // The person chose "Later" on the GitHub step.
  ghLater: boolean
  // This screen already restarted the server once to pick the engine up.
  restarted: boolean
}

export function setupView(f: SetupFacts): SetupView {
  if (f.needsSetup) return 'choose'
  if (!f.readiness) return 'checking'
  if (f.readiness.engine === 'not_set') return 'stuck'
  if (f.readiness.engine === 'missing') return 'install'
  if (f.setupOnly) return f.restarted ? 'stuck' : 'restart'
  if (f.readiness.engine === 'signed_out') return 'signIn'
  if (f.gh === null) return 'checking'
  if ((f.gh === 'missing' || f.gh === 'signed_out') && !f.ghLater) return 'github'
  return 'done'
}

// Where a view sits among the four steps; restarting and being stuck
// belong to getting the AI's program to start.
function stepOf(view: SetupView): SetupStep | null {
  switch (view) {
    case 'choose':
    case 'install':
    case 'signIn':
    case 'github':
      return view
    case 'restart':
    case 'stuck':
      return 'install'
    default:
      return null
  }
}

// The four steps as done, now or still to come. While a fact is being
// read nothing is marked "now": the steps keep their last known places.
export function setupSteps(view: SetupView): Record<SetupStep, SetupStepState> {
  const at = view === 'done' ? SETUP_STEPS.length : SETUP_STEPS.indexOf(stepOf(view) ?? 'choose')
  const known = stepOf(view) !== null || view === 'done'
  const steps = {} as Record<SetupStep, SetupStepState>
  SETUP_STEPS.forEach((step, i) => {
    steps[step] = i < at ? 'done' : i === at && known ? 'now' : 'next'
  })
  return steps
}

// The gh check of GET /v1/focus/readiness; anything unreadable is unknown,
// which never stops the person.
export function ghStateOf(checks: { id: string; state: string }[] | undefined): GhState {
  const state = (checks ?? []).find((c) => c.id === 'gh')?.state
  return state === 'ok' || state === 'missing' || state === 'signed_out' ? state : 'unknown'
}

// The operating system of the computer TARS runs on, from the readiness
// answer (GET /v1/easy/readiness `os`). The commands are run there, which
// is not always the computer showing this page, so the browser's own user
// agent is only a fallback for a server too old to say.
export type ServerOS = 'darwin' | 'windows' | 'linux' | ''

export function serverOS(readiness: { os?: string } | null | undefined, userAgent = ''): ServerOS {
  const os = (readiness?.os ?? '').trim().toLowerCase()
  if (os === 'darwin' || os === 'windows' || os === 'linux') return os
  if (os) return ''
  // An older server: the browser is usually the same computer.
  if (/Win/i.test(userAgent)) return 'windows'
  if (/Mac/i.test(userAgent)) return 'darwin'
  if (/Linux/i.test(userAgent)) return 'linux'
  return ''
}

// Which shell a command is pasted into: PowerShell on Windows, Terminal
// elsewhere.
export type SetupShell = 'powershell' | 'terminal'
export function setupShell(os: ServerOS): SetupShell {
  return os === 'windows' ? 'powershell' : 'terminal'
}

// Claude Code's native installer, as https://code.claude.com/docs/en/setup
// gives it: PowerShell on Windows, curl and bash on macOS and Linux.
export const CLAUDE_INSTALL = {
  powershell: 'irm https://claude.ai/install.ps1 | iex',
  terminal: 'curl -fsSL https://claude.ai/install.sh | bash',
} as const

export function claudeInstallCommand(os: ServerOS): string {
  return CLAUDE_INSTALL[setupShell(os)]
}

// The command that installs gh on the server's kind of computer, '' where
// there is no one command (the page links to GitHub's own instructions
// instead). From github.com/cli/cli docs/install_windows.md and
// install_macos.md.
export function ghInstallCommand(os: ServerOS): string {
  if (os === 'darwin') return 'brew install gh'
  if (os === 'windows') return 'winget install --id GitHub.cli --source winget'
  return ''
}

export const GH_SIGN_IN_COMMAND = 'gh auth login'
export const GH_INSTALL_URL = 'https://cli.github.com/'

// Restarting the server so it picks up an engine installed since it
// started (POST /v1/admin/restart), then waiting for it to answer again.
// 'ready': it answers with an engine. 'still': it answers, still without
// one. 'failed': the restart was refused. 'timeout': no answer in time.
export type RestartAPI = {
  restart: () => Promise<unknown>
  health: () => Promise<{ setup_only?: boolean }>
  sleep: (ms: number) => Promise<void>
}
export type RestartResult = 'ready' | 'still' | 'failed' | 'timeout'

export const restartPollMs = 1000
export const restartAttempts = 90
// How many answers "still without an engine" are taken as the old server
// before one counts as the new server's answer.
const stillAfter = 8

export async function restartForEngine(api: RestartAPI, attempts = restartAttempts): Promise<RestartResult> {
  try {
    await api.restart()
  } catch {
    return 'failed'
  }
  let sawDown = false
  let still = 0
  for (let i = 0; i < attempts; i++) {
    await api.sleep(restartPollMs)
    try {
      const health = await api.health()
      if (!health.setup_only) return 'ready'
      still++
      if (sawDown || still >= stillAfter) return 'still'
    } catch {
      sawDown = true
    }
  }
  return 'timeout'
}

// What the browser keeps between the reloads a setup goes through.
export const SETUP_KEYS = {
  // The person is in the first run: the board shows the setup until done.
  running: 'tars.focus.setup',
  ghLater: 'tars.focus.setup.ghLater',
  restarted: 'tars.focus.setup.restarted',
} as const

type Store = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>

export function setupFlag(store: Store | null, key: string): boolean {
  try {
    return store?.getItem(key) === '1'
  } catch {
    return false
  }
}

export function setSetupFlag(store: Store | null, key: string, on: boolean): void {
  try {
    if (on) store?.setItem(key, '1')
    else store?.removeItem(key)
  } catch {
    // Not kept: the step is asked again after a reload, nothing worse.
  }
}

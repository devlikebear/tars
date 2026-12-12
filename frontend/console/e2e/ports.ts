// Ports of the console e2e's two servers: `tars serve` (TARS_E2E_PORT) and
// the mock LLM (TARS_E2E_MOCK_LLM_PORT).
//
// A value set in the environment is used exactly as given. An unset one is a
// free loopback port chosen here, so several runs on one machine (other
// tasks, other worktrees) do not fight over a fixed default. The choice is
// written back to the environment: playwright.config.ts is evaluated again in
// every worker, and the workers must use the runner's ports.

import { execFileSync } from 'node:child_process'
import { fileURLToPath } from 'node:url'

export type E2EPorts = { tarsPort: number; mockPort: number }

const helper = fileURLToPath(new URL('./free-ports.mjs', import.meta.url))

// freePorts asks free-ports.mjs (a separate node process, because the config
// is synchronous) for n free 127.0.0.1 ports.
export function freePorts(n: number): number[] {
  const out = execFileSync(process.execPath, [helper, String(n)], { encoding: 'utf8' })
  const ports = out.trim().split(/\s+/).map(Number)
  if (ports.length !== n || ports.some((p) => !Number.isInteger(p) || p <= 0 || p > 65535)) {
    throw new Error(`free-ports.mjs answered ${JSON.stringify(out)}`)
  }
  return ports
}

function given(value: string | undefined): number | undefined {
  if (value === undefined || value.trim() === '') return undefined
  return Number(value)
}

// resolveE2EPorts keeps explicit values and fills in the rest, then writes
// both back to env.
export function resolveE2EPorts(env: Record<string, string | undefined> = process.env, pick: (n: number) => number[] = freePorts): E2EPorts {
  let tarsPort = given(env.TARS_E2E_PORT)
  let mockPort = given(env.TARS_E2E_MOCK_LLM_PORT)
  const missing = (tarsPort === undefined ? 1 : 0) + (mockPort === undefined ? 1 : 0)
  if (missing > 0) {
    const taken = new Set([tarsPort, mockPort].filter((p): p is number => p !== undefined))
    // One more than needed, so a free port that equals an explicit one can
    // be skipped.
    const free = pick(missing + 1).filter((p) => !taken.has(p))
    if (tarsPort === undefined) tarsPort = free.shift()
    if (mockPort === undefined) mockPort = free.shift()
  }
  if (tarsPort === undefined || mockPort === undefined) throw new Error('no free port for the console e2e')
  env.TARS_E2E_PORT = String(tarsPort)
  env.TARS_E2E_MOCK_LLM_PORT = String(mockPort)
  return { tarsPort, mockPort }
}

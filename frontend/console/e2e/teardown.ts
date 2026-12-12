// Best-effort removal of the throwaway workspace created in
// playwright.config.ts. The server may still hold files open (Windows), so
// failures are ignored; the directory lives under the OS temp dir anyway.
//
// Before that it stops any preview stand-in (fake-preview.mjs) the server
// left running: each one leaves its pid in previewPidDir. The stand-in also
// exits by itself when the server dies; this is the backstop.

import { execFileSync } from 'node:child_process'
import { readdirSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

// previewPidDir is where the stand-ins of the server on workspace write
// their pids (TARS_E2E_PREVIEW_PIDS, set in webServers.ts).
export function previewPidDir(workspace: string): string {
  return join(workspace, 'e2e-preview-pids')
}

// isStandIn reports whether pid is still a fake-preview.mjs process, so a
// reused pid is never signalled.
function isStandIn(pid: number): boolean {
  if (process.platform === 'win32') return false
  try {
    const command = execFileSync('ps', ['-o', 'command=', '-p', String(pid)], { encoding: 'utf8' })
    return command.includes('fake-preview.mjs')
  } catch {
    return false
  }
}

function signal(pid: number, sig: NodeJS.Signals) {
  try { process.kill(pid, sig) } catch { /* already gone */ }
}

function alive(pid: number): boolean {
  try {
    process.kill(pid, 0)
    return true
  } catch {
    return false
  }
}

export async function stopPreviewStandIns(dir: string) {
  let names: string[]
  try {
    names = readdirSync(dir)
  } catch {
    return
  }
  const pids = names.map(Number).filter((pid) => Number.isInteger(pid) && pid > 1 && isStandIn(pid))
  for (const pid of pids) signal(pid, 'SIGTERM')
  const deadline = Date.now() + 2_000
  while (pids.some(alive) && Date.now() < deadline) {
    await new Promise((resolve) => setTimeout(resolve, 100))
  }
  for (const pid of pids) {
    if (alive(pid) && isStandIn(pid)) signal(pid, 'SIGKILL')
  }
}

export default async function teardown() {
  const workspace = process.env.TARS_E2E_WORKSPACE
  if (!workspace?.startsWith(tmpdir())) return
  await stopPreviewStandIns(previewPidDir(workspace))
  try {
    rmSync(workspace, { recursive: true, force: true, maxRetries: 3 })
  } catch { /* leave it for the OS temp cleaner */ }
}

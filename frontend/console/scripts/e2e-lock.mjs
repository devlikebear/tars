#!/usr/bin/env node
// Runs a command under the machine-wide console-e2e lock, so heavy console
// end-to-end runs on one computer go one at a time (make console-e2e and
// npm run test:e2e both come through here).
//
//   node scripts/e2e-lock.mjs -- <command> [args...]
//
// The lock is the one internal/machinelock (Go) takes: a folder made with
// mkdir (atomic) holding owner.json {pid, token, started}, at
// $TARS_E2E_LOCK_DIR or <temp dir>/tars-console-e2e.lock. A lock whose pid
// no longer runs is stale and is taken over. The command gets the lock's
// token in TARS_E2E_LOCK_HOLDER; a nested run with the same token (npm run
// test:e2e inside make console-e2e, or make console-e2e inside a TARS focus
// verification, which holds the lock for its whole run) passes straight
// through instead of waiting on its own lock.
//
// A bare `npx playwright test` does not come through here and takes no lock.

import { spawn } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { mkdirSync, readFileSync, realpathSync, renameSync, rmSync, statSync, writeFileSync } from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

export const DIR_NAME = 'tars-console-e2e.lock'
export const ENV_DIR = 'TARS_E2E_LOCK_DIR'
// No "TOKEN" in the name: TARS's verifier strips variables named like
// secrets from the commands it runs, and this is an identifier.
export const ENV_TOKEN = 'TARS_E2E_LOCK_HOLDER'
export const OWNER_FILE = 'owner.json'
const UNNAMED_GRACE_MS = 10_000

// lockDir is $TARS_E2E_LOCK_DIR, else DIR_NAME in the temp directory.
export function lockDir(env = process.env) {
  const dir = (env[ENV_DIR] ?? '').trim()
  return dir !== '' ? dir : path.join(os.tmpdir(), DIR_NAME)
}

export function newToken() {
  return randomBytes(16).toString('hex')
}

// readOwner returns the lock's holder, or null without a readable one.
export function readOwner(dir) {
  try {
    const owner = JSON.parse(readFileSync(path.join(dir, OWNER_FILE), 'utf8'))
    return Number.isInteger(owner?.pid) && owner.pid > 0 ? owner : null
  } catch {
    return null
  }
}

// processAlive: signal 0 checks a pid without sending anything; EPERM means
// it runs as another user.
export function processAlive(pid) {
  if (!Number.isInteger(pid) || pid <= 0) return false
  try {
    process.kill(pid, 0)
    return true
  } catch (err) {
    return err?.code === 'EPERM'
  }
}

function tryMkdir(dir) {
  try {
    mkdirSync(dir, { mode: 0o700 })
    return true
  } catch (err) {
    if (err?.code === 'EEXIST') return false
    throw err
  }
}

function writeOwner(dir, owner) {
  const tmp = path.join(dir, `${OWNER_FILE}.tmp`)
  writeFileSync(tmp, JSON.stringify(owner), { mode: 0o600 })
  renameSync(tmp, path.join(dir, OWNER_FILE))
}

function unnamedTooLong(dir, now) {
  try {
    return now - statSync(dir).mtimeMs > UNNAMED_GRACE_MS
  } catch {
    return false
  }
}

// takeOverStale moves a stale lock aside with one rename (only one taker
// wins), puts it back if it turns out to be a new holder's, else removes it.
function takeOverStale(dir, seen) {
  const aside = `${dir}.stale-${process.pid}-${newToken().slice(0, 8)}`
  try {
    renameSync(dir, aside)
  } catch {
    return
  }
  const got = readOwner(aside)
  if (got && (got.pid !== seen?.pid || got.token !== seen?.token)) {
    try {
      renameSync(aside, dir)
      return
    } catch {
      // the name was taken meanwhile: the folder aside is ours to remove
    }
  }
  rmSync(aside, { recursive: true, force: true })
}

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms))

// acquire takes the lock at dir for token, waiting while another live holder
// has it, and resolves to {token, reentrant}. A lock held with the same
// token passes straight through (reentrant: true, nothing to release).
export async function acquire(dir, token, opts = {}) {
  const poll = opts.pollMs ?? 1000
  const alive = opts.alive ?? processAlive
  const pid = opts.pid ?? process.pid
  const now = opts.now ?? Date.now
  mkdirSync(path.dirname(dir), { recursive: true })
  let waitedFor = null
  for (;;) {
    if (opts.signal?.aborted) throw new Error('aborted')
    if (tryMkdir(dir)) {
      try {
        writeOwner(dir, { pid, token, started: new Date(now()).toISOString() })
      } catch (err) {
        rmSync(dir, { recursive: true, force: true })
        throw err
      }
      return { token, reentrant: false }
    }
    const owner = readOwner(dir)
    if (owner && owner.token === token) return { token, reentrant: true }
    if (owner && !alive(owner.pid)) {
      takeOverStale(dir, owner)
      continue
    }
    if (!owner && unnamedTooLong(dir, now())) {
      takeOverStale(dir, null)
      continue
    }
    if (owner && opts.onWait && (owner.pid !== waitedFor?.pid || owner.token !== waitedFor?.token)) {
      waitedFor = owner
      opts.onWait(owner)
    }
    await sleep(poll)
  }
}

// release removes the lock only while it is still this token's; a
// pass-through lock is left to its holder.
export function release(dir, lock) {
  if (!lock || lock.reentrant) return
  const owner = readOwner(dir)
  if (owner && owner.token === lock.token) rmSync(dir, { recursive: true, force: true })
}

// main runs argv (after an optional "--") under the lock and resolves to the
// command's exit code.
export async function main(argv, env = process.env) {
  const args = argv[0] === '--' ? argv.slice(1) : argv
  if (args.length === 0) {
    console.error('usage: e2e-lock.mjs -- <command> [args...]')
    return 2
  }
  const dir = lockDir(env)
  const token = (env[ENV_TOKEN] ?? '').trim() || newToken()
  let lock = null
  let child = null
  const done = () => release(dir, lock)
  process.on('exit', done)
  // Signals are handled from the start: one that comes while waiting or
  // before the command starts must still release the lock.
  const forward = (signal, code) => () => {
    if (child) {
      child.kill(signal)
      return
    }
    done()
    process.exit(code)
  }
  const onInt = forward('SIGINT', 130)
  const onTerm = forward('SIGTERM', 143)
  process.on('SIGINT', onInt)
  process.on('SIGTERM', onTerm)
  lock = await acquire(dir, token, {
    onWait: (owner) => console.error(`e2e-lock: waiting for another console-e2e run (pid ${owner.pid}, since ${owner.started ?? '?'}) — lock ${dir}`),
  })
  child = spawn(args[0], args.slice(1), {
    stdio: 'inherit',
    env: { ...env, [ENV_TOKEN]: token },
    shell: process.platform === 'win32',
  })
  return new Promise((resolve) => {
    child.on('error', (err) => {
      console.error(`e2e-lock: ${err.message}`)
      resolve(127)
    })
    child.on('exit', (code, signal) => {
      process.off('SIGINT', onInt)
      process.off('SIGTERM', onTerm)
      done()
      resolve(code ?? (signal === 'SIGINT' ? 130 : signal === 'SIGTERM' ? 143 : 1))
    })
  })
}

// Run only when started as a script (not when a test imports this module).
if (process.argv[1] && realpathSync(process.argv[1]) === realpathSync(fileURLToPath(import.meta.url))) {
  main(process.argv.slice(2)).then((code) => process.exit(code))
}

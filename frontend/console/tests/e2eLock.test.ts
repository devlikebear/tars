import test from 'node:test'
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { existsSync, mkdtempSync, readdirSync, rmSync } from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

import { acquire, DIR_NAME, ENV_DIR, ENV_TOKEN, lockDir, processAlive, readOwner, release } from '../scripts/e2e-lock.mjs'

const script = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', 'scripts', 'e2e-lock.mjs')

function tempLock(t: { after: (fn: () => void) => void }) {
  const root = mkdtempSync(path.join(os.tmpdir(), 'e2e-lock-test-'))
  t.after(() => rmSync(root, { recursive: true, force: true }))
  return { root, dir: path.join(root, DIR_NAME) }
}

// deadPid is the pid of a process that has already exited.
function deadPid() {
  const r = spawnSync(process.execPath, ['-e', ''])
  assert.equal(r.status, 0)
  return r.pid as number
}

test('lockDir follows TARS_E2E_LOCK_DIR, else the temp directory', () => {
  assert.equal(lockDir({ [ENV_DIR]: '/x/y' }), '/x/y')
  assert.equal(path.basename(lockDir({})), DIR_NAME)
})

test('acquire writes the owner and release removes the lock', async (t) => {
  const { dir } = tempLock(t)
  const lock = await acquire(dir, 'tok-a', { pollMs: 5, pid: 101 })
  assert.equal(lock.reentrant, false)
  const owner = readOwner(dir)
  assert.equal(owner?.pid, 101)
  assert.equal(owner?.token, 'tok-a')
  assert.ok(owner?.started)
  release(dir, lock)
  assert.equal(existsSync(dir), false)
})

test('acquire waits for a live holder, reports it once, then gets the lock', async (t) => {
  const { dir } = tempLock(t)
  const first = await acquire(dir, 'tok-a', { pollMs: 5, pid: process.pid })
  const waits: number[] = []
  let got = false
  const second = acquire(dir, 'tok-b', { pollMs: 5, onWait: (o: { pid: number }) => waits.push(o.pid) }).then((l) => {
    got = true
    return l
  })
  await new Promise((r) => setTimeout(r, 40))
  assert.equal(got, false)
  assert.deepEqual(waits, [process.pid])
  release(dir, first)
  const lock = await second
  assert.equal(readOwner(dir)?.token, 'tok-b')
  release(dir, lock)
})

test('acquire takes over a lock whose pid is gone', async (t) => {
  const { root, dir } = tempLock(t)
  await acquire(dir, 'dead', { pid: deadPid() })
  assert.equal(processAlive(readOwner(dir)?.pid), false)
  const lock = await acquire(dir, 'tok-b', { pollMs: 5 })
  assert.equal(readOwner(dir)?.token, 'tok-b')
  assert.deepEqual(readdirSync(root).filter((n: string) => n.includes('.stale-')), [])
  release(dir, lock)
})

test('the same token passes through and leaves the holder its lock', async (t) => {
  const { dir } = tempLock(t)
  const parent = await acquire(dir, 'tok-a', { pid: process.pid })
  const child = await acquire(dir, 'tok-a', { pid: 4242 })
  assert.equal(child.reentrant, true)
  release(dir, child)
  assert.equal(readOwner(dir)?.pid, process.pid)
  release(dir, parent)
})

test('the script runs the command under the lock, passes the token and releases on exit', (t) => {
  const { dir } = tempLock(t)
  const child = [
    '-e',
    `const fs=require('fs');const o=JSON.parse(fs.readFileSync(${JSON.stringify(path.join(dir, 'owner.json'))},'utf8'));` +
      `process.exit(o.token===process.env.${ENV_TOKEN}&&o.pid!==process.pid?7:1)`,
  ]
  const env = { ...process.env, [ENV_DIR]: dir, [ENV_TOKEN]: '' }
  const r = spawnSync(process.execPath, [script, '--', process.execPath, ...child], { env, encoding: 'utf8' })
  assert.equal(r.status, 7, r.stderr)
  assert.equal(existsSync(dir), false)
})

test('the script waits for a live holder with a clear message', async (t) => {
  const { dir } = tempLock(t)
  const held = await acquire(dir, 'tok-held', { pid: process.pid })
  setTimeout(() => release(dir, held), 1500)
  const env = { ...process.env, [ENV_DIR]: dir, [ENV_TOKEN]: '' }
  const { spawn } = await import('node:child_process')
  const p = spawn(process.execPath, [script, '--', process.execPath, '-e', 'process.exit(0)'], { env })
  let stderr = ''
  p.stderr.on('data', (d: Buffer) => (stderr += d.toString()))
  const code = await new Promise((resolve) => p.on('exit', resolve))
  assert.equal(code, 0)
  assert.match(stderr, new RegExp(`waiting for another console-e2e run \\(pid ${process.pid}`))
  assert.equal(existsSync(dir), false)
})

test('a nested run with the holder token does not wait', (t) => {
  const { dir } = tempLock(t)
  const env = { ...process.env, [ENV_DIR]: dir, [ENV_TOKEN]: '' }
  const inner = `${JSON.stringify(process.execPath)} ${JSON.stringify(script)} -- ${JSON.stringify(process.execPath)} -e "process.exit(5)"`
  const r = spawnSync(process.execPath, [script, '--', 'sh', '-c', inner], { env, encoding: 'utf8', timeout: 20_000 })
  if (process.platform === 'win32') return
  assert.equal(r.status, 5, r.stderr)
  assert.doesNotMatch(r.stderr, /waiting/)
  assert.equal(existsSync(dir), false)
})

test('SIGTERM to the script stops the command and releases the lock', { skip: process.platform === 'win32' }, async (t) => {
  const { dir } = tempLock(t)
  const env = { ...process.env, [ENV_DIR]: dir, [ENV_TOKEN]: '' }
  const { spawn } = await import('node:child_process')
  const p = spawn(process.execPath, [script, '--', process.execPath, '-e', 'setTimeout(()=>{},60000)'], { env })
  for (let i = 0; i < 100 && !existsSync(path.join(dir, 'owner.json')); i++) await new Promise((r) => setTimeout(r, 20))
  assert.ok(existsSync(dir), 'lock never taken')
  p.kill('SIGTERM')
  const code = await new Promise((resolve) => p.on('exit', resolve))
  assert.equal(code, 143)
  assert.equal(existsSync(dir), false)
})

test('a usage error exits 2', () => {
  const r = spawnSync(process.execPath, [script, '--'], { encoding: 'utf8' })
  assert.equal(r.status, 2)
})

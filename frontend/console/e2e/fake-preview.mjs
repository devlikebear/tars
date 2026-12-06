// The page fake-preview.sh serves: what the result screen shows in place of
// the person's app.
//
// The preview runs in its own process group (internal/easyproject
// stopGroupOnCancel), so when the e2e server dies without stopping it — a
// SIGKILL, or a shutdown Playwright cut short — nothing else reaches this
// process. It watches its parent instead and exits once it is gone (the
// parent id changes when the process is reparented). When
// TARS_E2E_PREVIEW_PIDS names a folder, it also leaves its pid there so the
// Playwright teardown can stop any that are left (e2e/teardown.ts).
import { mkdirSync, rmSync, writeFileSync } from 'node:fs'
import { createServer } from 'node:http'
import { join } from 'node:path'

const port = Number(process.argv[2])
const parent = process.ppid
const pidDir = process.env.TARS_E2E_PREVIEW_PIDS
const pidFile = pidDir ? join(pidDir, String(process.pid)) : ''

if (pidFile) {
  try {
    mkdirSync(pidDir, { recursive: true })
    writeFileSync(pidFile, `${port}\n`)
  } catch { /* the teardown is only a backstop */ }
}

const server = createServer((_req, res) => {
  res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' })
  res.end('<!doctype html><title>Book club</title><h1>Book club sign-up</h1>')
}).listen(port, '127.0.0.1')

let ending = false
function end() {
  if (ending) return
  ending = true
  if (pidFile) {
    try { rmSync(pidFile, { force: true }) } catch { /* ignore */ }
  }
  server.close()
  server.closeAllConnections?.()
  process.exit(0)
}

process.on('SIGTERM', end)
process.on('SIGINT', end)
process.on('SIGHUP', end)
setInterval(() => {
  if (process.ppid !== parent) end()
}, 500)

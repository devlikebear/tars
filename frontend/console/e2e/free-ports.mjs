// Prints N free loopback TCP ports, space-separated (N = argv[2], default 2).
// All N listeners are open at once, so the ports are distinct; they are
// closed before the process exits, and the caller binds them right after.
// Run by e2e/ports.ts, which needs the answer synchronously.

import { createServer } from 'node:net'

const count = Math.max(1, Math.min(16, Number(process.argv[2] || 2) || 2))

function listen() {
  return new Promise((resolve, reject) => {
    const server = createServer()
    server.once('error', reject)
    server.listen(0, '127.0.0.1', () => resolve(server))
  })
}

const servers = []
for (let i = 0; i < count; i++) servers.push(await listen())
const ports = servers.map((s) => s.address().port)
await Promise.all(servers.map((s) => new Promise((resolve) => s.close(resolve))))
process.stdout.write(ports.join(' ') + '\n')

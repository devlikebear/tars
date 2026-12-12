import assert from 'node:assert/strict'
import { createServer } from 'node:net'
import { test } from 'node:test'

import { freePorts, resolveE2EPorts } from '../e2e/ports.ts'

function bindable(port: number): Promise<boolean> {
  return new Promise((resolve) => {
    const server = createServer()
    server.once('error', () => resolve(false))
    server.listen(port, '127.0.0.1', () => server.close(() => resolve(true)))
  })
}

test('explicit ports are used exactly as given and nothing is picked', () => {
  const env: Record<string, string | undefined> = { TARS_E2E_PORT: '44302', TARS_E2E_MOCK_LLM_PORT: '44303' }
  const ports = resolveE2EPorts(env, () => assert.fail('must not pick a port'))
  assert.deepEqual(ports, { tarsPort: 44302, mockPort: 44303 })
  assert.equal(env.TARS_E2E_PORT, '44302')
  assert.equal(env.TARS_E2E_MOCK_LLM_PORT, '44303')
})

test('unset ports become two distinct free loopback ports', async () => {
  const env: Record<string, string | undefined> = {}
  const { tarsPort, mockPort } = resolveE2EPorts(env)
  assert.notEqual(tarsPort, mockPort)
  for (const port of [tarsPort, mockPort]) {
    assert.ok(Number.isInteger(port) && port > 0 && port <= 65535, `port ${port}`)
    assert.ok(await bindable(port), `port ${port} is not free`)
  }
  assert.equal(env.TARS_E2E_PORT, String(tarsPort))
  assert.equal(env.TARS_E2E_MOCK_LLM_PORT, String(mockPort))
})

test('a chosen port survives the next evaluation (a worker reuses the runner\'s ports)', () => {
  const env: Record<string, string | undefined> = {}
  const first = resolveE2EPorts(env)
  const second = resolveE2EPorts(env, () => assert.fail('a worker must not pick again'))
  assert.deepEqual(second, first)
})

test('one explicit port is kept and the other never collides with it', () => {
  const env: Record<string, string | undefined> = { TARS_E2E_PORT: '50000' }
  // The picker offers the explicit port first; it must be skipped.
  const ports = resolveE2EPorts(env, (n) => {
    assert.equal(n, 2)
    return [50000, 50001]
  })
  assert.deepEqual(ports, { tarsPort: 50000, mockPort: 50001 })
  const mockOnly = resolveE2EPorts({ TARS_E2E_MOCK_LLM_PORT: '50002' }, () => [50003, 50004])
  assert.deepEqual(mockOnly, { tarsPort: 50003, mockPort: 50002 })
})

test('an empty value counts as unset', () => {
  const ports = resolveE2EPorts({ TARS_E2E_PORT: '', TARS_E2E_MOCK_LLM_PORT: ' ' }, () => [41000, 41001, 41002])
  assert.deepEqual(ports, { tarsPort: 41000, mockPort: 41001 })
})

test('freePorts returns the number asked for', () => {
  const ports = freePorts(3)
  assert.equal(ports.length, 3)
  assert.equal(new Set(ports).size, 3)
})

// Console E2E (#968): the real `tars serve` with the embedded console build,
// a throwaway workspace, and a deterministic mock LLM. Run via
// `make console-e2e`, which builds the console assets first.

import { mkdtempSync, mkdirSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { defineConfig, devices } from '@playwright/test'
import { resolveE2EPorts } from './e2e/ports.ts'
import { isolateGitConfig, mockLLMWebServer, tarsServeWebServer } from './e2e/webServers.ts'

isolateGitConfig()

// Explicit TARS_E2E_PORT / TARS_E2E_MOCK_LLM_PORT are used as given; unset
// ones are free loopback ports, chosen once here and inherited by workers.
const { tarsPort, mockPort } = resolveE2EPorts()
const repoRoot = fileURLToPath(new URL('../..', import.meta.url))

// The config is evaluated in the runner and again in each worker. Create the
// workspace once; workers inherit the path through the environment.
if (!process.env.TARS_E2E_WORKSPACE) {
  const workspace = mkdtempSync(join(tmpdir(), 'tars-e2e-'))
  mkdirSync(join(workspace, 'config'), { recursive: true })
  writeFileSync(join(workspace, 'config', 'tars.config.yaml'), [
    '# Generated for console E2E. The provider is e2e/mock-llm.mjs.',
    'llm:',
    '  providers:',
    '    mock:',
    '      kind: openai',
    '      auth_mode: api-key',
    `      base_url: http://127.0.0.1:${mockPort}/v1`,
    '      api_key: sk-e2e-mock',
    '  tiers:',
    '    heavy: { provider: mock, model: e2e-model }',
    '    standard: { provider: mock, model: e2e-model }',
    '    light: { provider: mock, model: e2e-model }',
    // A second registered engine (focus v3), for focus-engine.spec.ts: a
    // task can be handed to it by ref.
    '  engines:',
    '    - { provider: mock, model: e2e-model-2, label: Second }',
    '  default_tier: standard',
    // Pulse reads the host's real disk (a nearly full disk raised a
    // critical alert that outranked companion-events' server cue) and
    // reflection runs on the host's clock, so both stay off here.
    // e2e/automation-off.spec.ts and
    // internal/tarsserver/helpers_pulse_e2e_config_test.go check that this
    // stanza really turns them off — the loader once dropped the false.
    'pulse:',
    '  enabled: false',
    'reflection:',
    '  enabled: false',
    // Live mode (tars#1220), but the real ticker is set to a day so it
    // never fires on its own during a run of specs lasting minutes —
    // initiative only ever advances through the e2e-only tick route
    // (internal/tarsserver/e2e_initiative.go, `-tags e2e` only). Letting
    // the real ticker fire on this shared server risked a CASE bubble
    // from initiative interrupting an unrelated spec mid-run, the #1194
    // class of bug noted in CLAUDE.md's verification-scope section.
    'initiative:',
    '  enabled: true',
    '  mode: live',
    '  tick: 24h',
    // Fixed to UTC so a spec's explicit tick timestamp (the e2e tick
    // route's "at") behaves the same regardless of the CI runner's own
    // system timezone. A degenerate start==end window is never quiet
    // (initiative.inQuietWindow) — unlike an empty string, which the
    // config merge (config_input_fields.go's stringField) discards as
    // "unset" and falls back to the real default ("23:00-07:00"), this is
    // how a spec's tick timestamp, relative to whenever it actually runs,
    // dodges quiet hours with no reasoning about real wall-clock time.
    '  timezone: UTC',
    '  quiet_hours: "00:00-00:00"',
    '  daily_cap: 10',
    // Long enough that a spec's "+1 minute, must not speak again" tick
    // stays inside the window, short enough that a "+25 hours" tick is
    // comfortably past it.
    '  cooldown: 5m',
    '',
  ].join('\n'))
  process.env.TARS_E2E_WORKSPACE = workspace
}
const workspace = process.env.TARS_E2E_WORKSPACE

export default defineConfig({
  testDir: './e2e',
  // e2e/capture/ holds the README/tars-site screenshot + demo-video capture
  // spec (`make console-screenshots`, playwright.capture.config.ts). It is
  // not a correctness check, so it never runs as part of this suite or CI.
  testIgnore: '**/capture/**',
  globalTeardown: './e2e/teardown.ts',
  // One server and one workspace are shared, and the sidebar counts sessions.
  fullyParallel: false,
  workers: 1,
  forbidOnly: !!process.env.CI,
  retries: 0,
  timeout: 45_000,
  expect: { timeout: 10_000 },
  reporter: process.env.CI ? [['list'], ['html', { open: 'never' }]] : 'list',
  use: {
    baseURL: `http://127.0.0.1:${tarsPort}`,
    trace: 'retain-on-failure',
    // Specs assert on English UI strings.
    locale: 'en-US',
    viewport: { width: 1400, height: 900 },
    launchOptions: {
      // Precautionary: settings-llm-ui.spec.ts types into a type="password"
      // field (ConfigLLMEditor's provider API key row). A deterministic
      // CI-only value mismatch there (tars#1286 PR review) turned out to be
      // GET /schema's own api_key masking, not this — but Chrome's
      // password-generation heuristics silently overriding a filled
      // password field's value is a real, separately-documented class of
      // Playwright flakiness this suite has no interest in exercising on
      // any spec, so the feature stays off regardless.
      args: ['--disable-features=PasswordGeneration,AutofillServerCommunication'],
    },
  },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'], viewport: { width: 1400, height: 900 }, locale: 'en-US' } }],
  webServer: [
    mockLLMWebServer(mockPort),
    tarsServeWebServer({ repoRoot, workspace, tarsPort }),
  ],
})

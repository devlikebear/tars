// The console e2e server must not react to the computer it runs on. Its
// config (playwright.config.ts) turns pulse and reflection off: pulse reads
// the host's real disk and, on a nearly full disk, raised a critical alert
// whose warning outranked the cue e2e/companion-events.spec.ts expects;
// reflection runs on the host's clock. Until the config loader honored an
// explicit `enabled: false` for these two, the stanza was silently ignored —
// this spec fails if that ever happens again.

import { expect, test } from '@playwright/test'

test('the e2e server runs with pulse and reflection off', async ({ request }) => {
  for (const path of ['/v1/pulse/config', '/v1/reflection/config']) {
    const response = await request.get(path)
    expect(response.ok(), `${path} answered ${response.status()}`).toBe(true)
    const body = (await response.json()) as { enabled?: boolean }
    expect(body.enabled, `${path} enabled`).toBe(false)
  }
})

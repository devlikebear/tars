// A focus card at phone width (390 px): nothing on it runs past the card.
// Found on an iPhone (TestFlight 1.2.0): a decision card's option buttons
// stayed one line (`.btn` is nowrap) and ran off the card and the screen,
// so the end of an option could not be read before choosing it. The mock
// LLM's decision options are short, so this spec lays a long one over the
// real pipeline response. It also checks the plan gate card and that the
// stage strip shows the current stage.

import { execFileSync } from 'node:child_process'
import { mkdtempSync, realpathSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { expect, test, type Locator, type Page } from '@playwright/test'

function git(dir: string, ...args: string[]) {
  execFileSync('git', ['-c', 'user.name=E2E', '-c', 'user.email=e2e@example.com', '-c', 'commit.gpgSign=false', ...args], { cwd: dir }) // NOSONAR: the machine's own git from PATH
}

const phone = { width: 390, height: 844 }
const pipelineScreen = '[data-testid="focus-pipeline"]'

const longOption =
  'Return a long greeting that spells out every word of the sentence so the option is far wider than a phone screen and has to wrap onto several lines'
const unbrokenOption = `Use_${'x'.repeat(120)}_as_the_identifier`

type Card = { id: string; kind: string; state: string; payload?: { options?: string[] } }

// Every control and text block on the card stays inside the card's box.
async function expectInsideCard(card: Locator) {
  const outside = await card.evaluate((el) => {
    const box = el.getBoundingClientRect()
    const out: string[] = []
    for (const child of Array.from(el.querySelectorAll<HTMLElement>('button, input, textarea, h3, p, ul, ol, kbd, [data-content]'))) {
      const r = child.getBoundingClientRect()
      if (r.width === 0 && r.height === 0) continue
      if (r.right > box.right + 1 || r.left < box.left - 1) out.push(`${child.tagName}.${child.className} ${Math.round(r.left)}..${Math.round(r.right)} not in ${Math.round(box.left)}..${Math.round(box.right)}`)
    }
    return out
  })
  expect(outside).toEqual([])
}

// The pipeline screen (or, with no root, the whole document) is no wider
// than the viewport.
async function expectNoPageOverflow(page: Page, root?: string) {
  // Name the outermost elements that reach past the viewport, so a failure
  // says what to fix.
  const wide = await page.evaluate(({ vw, root }) => {
    if (!root && document.documentElement.scrollWidth <= vw) return []
    const scope = root ? document.querySelector(root) : document.body
    if (!scope) return [`${root} not found`]
    const out: string[] = []
    for (const el of Array.from(scope.querySelectorAll<HTMLElement>('*'))) {
      const r = el.getBoundingClientRect()
      if (r.right <= vw + 1 || r.width === 0) continue
      const parent = el.parentElement?.getBoundingClientRect()
      if (parent && parent.right > vw + 1) continue
      // Inside a box that scrolls or clips, it does not widen the page.
      let clipped = false
      for (let a = el.parentElement; a && a !== document.body; a = a.parentElement) {
        if (getComputedStyle(a).overflowX !== 'visible') { clipped = true; break }
      }
      if (clipped) continue
      out.push(`${el.tagName.toLowerCase()}.${String(el.className).trim().replace(/\s+/g, '.')} right=${Math.round(r.right)}`)
    }
    return out.length || root ? out : [`scrollWidth ${document.documentElement.scrollWidth}`]
  }, { vw: phone.width, root })
  expect(wide).toEqual([])
}

async function expectCurrentStageVisible(page: Page) {
  const step = page.locator('.focus-stepper [aria-current="step"]')
  await expect(step).toHaveCount(1)
  await expect
    .poll(async () =>
      step.evaluate((el) => {
        const strip = el.closest('.focus-stepper')!.getBoundingClientRect()
        const r = el.getBoundingClientRect()
        return r.left >= strip.left - 1 && r.right <= strip.right + 1
      }),
    )
    .toBe(true)
  // A strip wider than the screen shows that it scrolls: the side with
  // hidden stages fades out.
  const strip = page.getByTestId('focus-stepper')
  const { scrolls, faded } = await strip.evaluate((el) => ({
    scrolls: el.scrollWidth > el.clientWidth + 1,
    faded: el.classList.contains('hidden-start') || el.classList.contains('hidden-end'),
  }))
  expect(scrolls).toBe(true)
  expect(faded).toBe(true)
}

test('a focus card at phone width: long decision options wrap inside the card, and the stage strip shows the current stage', async ({ page }) => {
  const repo = realpathSync(mkdtempSync(join(tmpdir(), 'tars-e2e-focus-wrap-')))
  git(repo, 'init', '-q', '-b', 'main')
  writeFileSync(join(repo, 'base.txt'), 'base\n')
  git(repo, 'add', '-A')
  git(repo, 'commit', '-q', '-m', 'init')
  const created = await (await page.request.post('/v1/focus/pipelines', { data: { goal: '[e2e:focus-plan] [e2e:focus-report] Add a greeting', cwd: repo, isolate: false, start: true } })).json()
  const id: string = created.session_id
  const path = `/v1/focus/pipelines/${encodeURIComponent(id)}`
  expect((await page.request.put(`/v1/admin/sessions/${encodeURIComponent(id)}/permission-mode`, { data: { mode: 'auto' } })).ok()).toBe(true)
  await expect
    .poll(async () => ((await (await page.request.get(path)).json()) as { open_gate?: string }).open_gate, { timeout: 30_000 })
    .toBe('plan')

  // The plan gate card at phone width.
  await page.setViewportSize(phone)
  await page.goto(`/console/focus/${encodeURIComponent(id)}`)
  const gate = page.locator('[data-testid="focus-card"][data-kind="gate"]')
  await expect(gate).toBeVisible()
  await expectInsideCard(gate)
  await expectNoPageOverflow(page, pipelineScreen)
  await expectCurrentStageVisible(page)

  // Approve the plan; the build turn asks a decision.
  const plan = ((await (await page.request.get(path)).json()) as { plan: Record<string, unknown> }).plan
  expect((await page.request.post(`${path}/gates/plan`, { data: { action: 'approve', edits: { ...plan, verify: ['true'] } } })).ok()).toBe(true)
  await expect
    .poll(async () => ((await (await page.request.get(path)).json()) as { cards: Card[] }).cards.some((c) => c.kind === 'decision' && c.state !== 'decided'), { timeout: 30_000 })
    .toBe(true)

  // Lay a long option and an unbroken one over the decision's own.
  // `changing` makes every read look like a newer pipeline (a turn running,
  // CI counts arriving) without moving its current stage.
  let changing = false
  await page.route((u) => u.pathname === path, async (route) => {
    if (route.request().method() !== 'GET') return route.continue()
    const p = (await (await route.fetch()).json()) as { cards: Card[]; updated_at?: string }
    for (const c of p.cards) {
      if (c.kind === 'decision' && c.payload?.options) c.payload.options = [c.payload.options[0], longOption, unbrokenOption]
    }
    if (changing) p.updated_at = new Date().toISOString()
    await route.fulfill({ json: p })
  })
  const decision = page.locator('[data-testid="focus-card"][data-kind="decision"]')
  const options = decision.getByTestId('focus-decision-option')

  async function expectDecisionWraps() {
    await expect(decision).toBeVisible()
    await expect(options).toHaveCount(3)
    await expect(options.nth(1)).toContainText(longOption)

    const cardBox = (await decision.boundingBox())!
    for (let i = 0; i < 3; i++) {
      const box = (await options.nth(i).boundingBox())!
      expect(box.x + box.width).toBeLessThanOrEqual(cardBox.x + cardBox.width + 1)
      expect(box.x).toBeGreaterThanOrEqual(cardBox.x - 1)
    }
    // The long options wrap onto several lines, the short one stays one line.
    const short = (await options.nth(0).boundingBox())!
    for (const i of [1, 2]) {
      const box = (await options.nth(i).boundingBox())!
      expect(box.height).toBeGreaterThan(short.height * 1.5)
    }
    // The number badge sits at the top left of the text.
    const badge = (await options.nth(1).locator('kbd').boundingBox())!
    const text = (await options.nth(1).locator('[data-content]').boundingBox())!
    expect(badge.x).toBeLessThan(text.x)
    expect(Math.abs(badge.y - text.y)).toBeLessThan(badge.height)

    await expectInsideCard(decision)
    await expectCurrentStageVisible(page)
  }

  // With every screen shown (the e2e server's mode): the pipeline screen,
  // its header buttons included, stays inside the viewport.
  await page.goto(`/console/focus/${encodeURIComponent(id)}`)
  await expectDecisionWraps()
  await expectNoPageOverflow(page, pipelineScreen)

  // Focus mode only, the default and what the phone shows: the whole
  // document is no wider than the viewport. (The workbench header's
  // notification count is not shown here.)
  await page.route('**/v1/healthz', async (route) => {
    const real = await route.fetch()
    return route.fulfill({ response: real, json: { ...(await real.json()), console_expert_mode: false } })
  })
  await page.goto(`/console/focus/${encodeURIComponent(id)}`)
  await expect(page.getByTestId('focus-view-advanced')).toHaveCount(0)
  await expectDecisionWraps()
  await expectNoPageOverflow(page)

  // A strip scrolled by hand stays where it was left: the screen reads the
  // pipeline every 3 seconds and takes each newer one, and only a new
  // current stage scrolls the strip.
  changing = true
  const strip = page.getByTestId('focus-stepper')
  const left = await strip.evaluate((el) => {
    el.scrollLeft = el.scrollWidth
    return el.scrollLeft
  })
  expect(left).toBeGreaterThan(0)
  for (let i = 0; i < 2; i++) {
    await page.waitForResponse((r) => new URL(r.url()).pathname === path && r.request().method() === 'GET', { timeout: 10_000 })
  }
  await page.evaluate(() => new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve))))
  expect(await strip.evaluate((el) => el.scrollLeft)).toBe(left)
  await expect(strip).toHaveClass(/hidden-start/)
})

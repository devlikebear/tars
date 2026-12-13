// Where a Telegram alert's link leads (docs/decisions/mobile-remote.md §7).
// An alert links to /console/focus/<session>, and that page is the pipeline
// whether every screen is shown or focus mode only
// (docs/decisions/focus-first-autonomy.md §2; until 2026-12, vibe mode only
// sent it to the run's vibe project). On an iPhone the page also offers the
// TARS app, signed in or not. The app pairs only over https, so those tests
// open the console at an https address that is answered by the e2e server.

import { expect, test, type Page } from '@playwright/test'

const desk = 'https://desk.tailnet.test'
const id = 'feedfacefeedface'
const iPhone = 'Mozilla/5.0 (iPhone; CPU iPhone OS 26_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.1 Mobile/15E148 Safari/604.1'

const project = {
  id, name: 'Book club', idea: 'Book club', folder: '/p/book-club', status: 'ready', session_id: 'run-change',
  created_at: '2026-11-24T00:00:00Z', updated_at: '2026-11-25T00:00:00Z',
}

// The server's answers these tests need: the mode, one pipeline and the
// vibe project whose run it is.
async function answers(page: Page, opts: { expert?: boolean } = {}) {
  await page.route('**/v1/healthz', async (route) => {
    const real = await route.fetch({ url: local(route.request().url()) })
    return route.fulfill({ response: real, json: { ...(await real.json()), console_expert_mode: opts.expert ?? false } })
  })
  await page.route(new RegExp(`/v1/easy/projects/${id}$`), (route) => route.fulfill({ json: { project } }))
  await page.route(/\/v1\/focus\/pipelines\/run-[a-z]+$/, (route) =>
    route.fulfill({
      json: {
        version: 1, session_id: 'run-change', goal: 'g', current: 'make', cards: [], updated_at: '', template: 'webapp',
        stages: [
          { id: 'plan', status: 'done', iteration: 1 },
          { id: 'make', kind: 'build', status: 'active', iteration: 1 },
          { id: 'review', kind: 'review', status: 'pending', iteration: 0 },
        ],
      },
    }),
  )
}

let serverURL = ''
test.beforeEach(({ baseURL }) => {
  serverURL = baseURL!
})

function local(url: string): string {
  const at = new URL(url)
  return `${serverURL}${at.pathname}${at.search}`
}

for (const expert of [false, true]) {
  test(`${expert ? 'with every screen shown' : 'with focus mode only'} an alert opens its run`, async ({ page }) => {
    await answers(page, { expert })
    let listRead = false
    page.on('request', (r) => (listRead ||= /\/v1\/easy\/projects/.test(r.url())))
    await page.goto('/console/focus/run-change')
    await expect(page.getByTestId('focus-pipeline')).toBeVisible()
    await expect(page).toHaveURL(/\/console\/focus\/run-change$/)
    expect(listRead).toBe(false)
    // A desktop browser is never offered the app.
    await expect(page.getByTestId('app-handoff')).toHaveCount(0)
  })
}

test.describe('on an iPhone', () => {
  test.use({ userAgent: iPhone, viewport: { width: 390, height: 844 } })

  // The offer can render while the desk proxy is still fetching background
  // requests. Remove the routes without waiting for those handlers, and
  // ignore what they throw once the context closes. Do not wait for them:
  // a handler that drops its request (the catch in atDesk) never reports the
  // route handled, so Playwright's 'wait' never ends. It hung this test's
  // afterEach in CI until the 45 s timeout: a fulfill still in flight when
  // the hook started failed with "Route is already handled".
  test.afterEach(async ({ page }) => {
    await page.unrouteAll({ behavior: 'ignoreErrors' })
  })

  const appLink = (session: string) => `tars-mobile://focus?url=${encodeURIComponent(desk)}&session=${session}`

  // The console at the desk's https address, answered by the e2e server.
  async function atDesk(page: Page) {
    await page.route(`${desk}/**`, async (route) => {
      if (route.request().url().includes('/v1/events/stream')) return route.abort()
      try {
        return await route.fulfill({ response: await route.fetch({ url: local(route.request().url()) }) })
      } catch (err) {
        // A reload while a request is still being answered disposes its
        // response, or has Playwright settle the route itself (both seen
        // under CI load): the page that asked is gone, so the request is
        // dropped, not the test.
        if (/disposed|already handled/.test(String(err))) return
        throw err
      }
    })
  }

  async function signedOut(page: Page) {
    const who = { auth_mode: 'required', auth_role: 'user' }
    await page.route('**/v1/auth/whoami', (route) => route.fulfill({ json: { ...who, authenticated: false } }))
    await page.route('**/v1/auth/login', (route) => route.fulfill({ json: { ...who, authenticated: true } }))
  }

  test('a signed-in alert offers the app on the pipeline page, also after a reload', async ({ page }) => {
    await atDesk(page)
    await answers(page)
    await page.goto(`${desk}/console/focus/run-change`)
    await expect(page).toHaveURL(/\/console\/focus\/run-change$/)
    const offer = page.getByTestId('app-handoff')
    await expect(offer).toContainText('Open this task in the TARS app?')
    await expect(offer.getByRole('link', { name: 'Open in app' })).toHaveAttribute('href', appLink('run-change'))
    await page.reload()
    await expect(offer.getByRole('link', { name: 'Open in app' })).toHaveAttribute('href', appLink('run-change'))
  })

  test('the app is offered before signing in and after, and signing in opens the pipeline', async ({ page }) => {
    await atDesk(page)
    await answers(page)
    await signedOut(page)
    await page.goto(`${desk}/console/focus/run-change`)
    const open = page.getByTestId('app-handoff').getByRole('link', { name: 'Open in app' })
    await expect(open).toHaveAttribute('href', appLink('run-change'))
    await expect(page).toHaveURL(/\/console\/focus\/run-change$/)

    await page.locator('input[type="password"]').fill('e2e')
    await page.locator('form button[type="submit"]').click()
    await expect(page.getByTestId('focus-pipeline')).toBeVisible()
    await expect(page).toHaveURL(/\/console\/focus\/run-change$/)
    await expect(open).toHaveAttribute('href', appLink('run-change'))

    // Signed out again on the pipeline's page (an expired sign-in).
    await page.reload()
    await expect(page.getByRole('region', { name: 'TARS login' })).toBeVisible()
    await expect(open).toHaveAttribute('href', appLink('run-change'))
  })

  // Vibe mode is frozen: a project page opened by its address (with the run
  // an older alert left on it) still offers that run in the app.
  test('a vibe project page still offers its run in the app', async ({ page }) => {
    await atDesk(page)
    await answers(page)
    await page.goto(`${desk}/console/easy/${id}?session=run-change`)
    await expect(page.getByTestId('easy-phase')).toBeVisible()
    const offer = page.getByTestId('app-handoff')
    await expect(offer).toContainText('Open this project in the TARS app?')
    await expect(offer.getByRole('link', { name: 'Open in app' })).toHaveAttribute('href', appLink('run-change'))
  })

  test('with every screen shown the offer is the same, and a project page offers nothing', async ({ page }) => {
    await atDesk(page)
    await answers(page, { expert: true })
    await page.goto(`${desk}/console/focus/run-change`)
    const offer = page.getByTestId('app-handoff')
    await expect(offer).toContainText('Open this task in the TARS app?')
    await expect(offer.getByRole('link', { name: 'Open in app' })).toHaveAttribute('href', appLink('run-change'))
    await page.goto(`${desk}/console/easy/${id}?session=run-change`)
    await expect(page.getByTestId('easy-phase')).toBeVisible()
    await expect(offer).toHaveCount(0)
  })
})

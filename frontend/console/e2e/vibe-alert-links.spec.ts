// Where a Telegram alert's link leads (docs/decisions/mobile-remote.md §7).
// An alert links to /console/focus/<session>. Without expert mode that page
// is the vibe project the run belongs to; with it, the pipeline as always.
// On an iPhone the page also offers the TARS app, signed in or not. The app
// pairs only over https, so those tests open the console at an https
// address that is answered by the e2e server.

import { expect, test, type Page } from '@playwright/test'

const desk = 'https://desk.tailnet.test'
const id = 'feedfacefeedface'
const iPhone = 'Mozilla/5.0 (iPhone; CPU iPhone OS 26_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.1 Mobile/15E148 Safari/604.1'

// A project after one change: its first run is no longer in the record.
const project = {
  id, name: 'Book club', idea: 'Book club', folder: '/p/book-club', status: 'ready', session_id: 'run-change',
  changes: [{ request: 'Make it green', session_id: 'run-change', at: '2026-11-25T00:00:00Z' }],
  created_at: '2026-11-24T00:00:00Z', updated_at: '2026-11-25T00:00:00Z',
}
const firstRunOnly = { ...project, session_id: 'run-first', changes: undefined }
const board = { state: 'your_turn', waiting: 'plan', changed_at: '2026-11-25T00:00:00Z' }

type Listed = { active?: unknown[]; archived?: unknown[] }

// The server's answers these tests need: the mode, and one project.
async function answers(page: Page, opts: { expert?: boolean; listed?: Listed | 'fails' } = {}) {
  const listed = opts.listed ?? { active: [project] }
  await page.route('**/v1/healthz', async (route) => {
    const real = await route.fetch({ url: local(route.request().url()) })
    return route.fulfill({ response: real, json: { ...(await real.json()), console_expert_mode: opts.expert ?? false } })
  })
  await page.route(/\/v1\/easy\/projects(\?.*)?$/, (route) => {
    if (listed === 'fails') return route.fulfill({ status: 500, json: { error: 'unreadable' } })
    const archived = new URL(route.request().url()).searchParams.get('archived') === '1'
    const projects = (archived ? listed.archived : listed.active) ?? []
    return route.fulfill({ json: { projects: projects.map((p) => ({ ...(p as object), board })), counts: {}, archived: listed.archived?.length ?? 0 } })
  })
  const all = listed === 'fails' ? [] : [...(listed.active ?? []), ...(listed.archived ?? [])]
  await page.route(new RegExp(`/v1/easy/projects/${id}$`), (route) => route.fulfill({ json: { project: all[0] ?? project } }))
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
  // The first run's session still names the project's folder.
  await page.route(/\/v1\/focus\/pipelines\/run-first\/session$/, (route) =>
    route.fulfill({ json: { id: 'run-first', title: 'Book club', current_dir: '/p/book-club' } }),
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

const projectPage = (session: string) => new RegExp(`/console/easy/${id}\\?session=${session}$`)

test.describe('without expert mode', () => {
  const placed: [string, string, Listed][] = [
    ['the first run', 'run-first', { active: [firstRunOnly] }],
    ['a change run', 'run-change', { active: [project] }],
    ['an archived project', 'run-change', { archived: [project] }],
  ]
  for (const [name, session, listed] of placed) {
    test(`an alert about ${name} opens its project`, async ({ page }) => {
      await answers(page, { listed })
      await page.goto(`/console/focus/${session}`)
      await expect(page).toHaveURL(projectPage(session))
      await expect(page.getByTestId('easy-phase')).toBeVisible()
      // A desktop browser is never offered the app.
      await expect(page.getByTestId('app-handoff')).toHaveCount(0)
    })
  }

  test('the first run still opens its project after a change replaced it in the record', async ({ page }) => {
    await answers(page)
    await page.goto('/console/focus/run-first')
    // The app finds a project by the runs its record names.
    await expect(page).toHaveURL(projectPage('run-change'))
    await expect(page.getByTestId('easy-phase')).toBeVisible()
  })

  test('a run with no project opens My projects and stays there', async ({ page }) => {
    await answers(page)
    await page.goto('/console/easy')
    await page.goto('/console/focus/no-such-run')
    await expect(page).toHaveURL(/\/console\/easy\/projects\?session=no-such-run$/)
    await expect(page.getByTestId('vibe-nav-projects')).toHaveAttribute('aria-current', 'page')
    // Back leaves: the link's address was replaced, not added to.
    await page.goBack()
    await expect(page).toHaveURL(/\/console\/easy$/)
  })

  test('an unreadable project list still loads a page', async ({ page }) => {
    await answers(page, { listed: 'fails' })
    await page.goto('/console/focus/run-change')
    await expect(page).toHaveURL(/\/console\/easy\/projects\?session=run-change$/)
    await expect(page.getByTestId('vibe-nav-projects')).toBeVisible()
  })

  test('a link reached with back or forward opens its project too', async ({ page }) => {
    await answers(page)
    await page.goto('/console/easy')
    await expect(page.getByRole('heading', { name: 'What do you want to make?' })).toBeVisible()
    await page.evaluate(() => {
      window.history.pushState(null, '', '/console/focus/run-change')
      window.history.pushState(null, '', '/console/easy')
    })
    await page.goBack()
    await expect(page).toHaveURL(projectPage('run-change'))
  })
})

// The real server, not stubbed projects: a project's first run and the run
// of a change to it. The change replaces the first run in the project's
// record, so only the folder still says whose that run was.
test("a real project's first run and change run both open it", async ({ page }) => {
  test.setTimeout(240_000)
  await page.route('**/v1/healthz', async (route) => {
    const real = await route.fetch()
    return route.fulfill({ response: real, json: { ...(await real.json()), console_expert_mode: false } })
  })
  const api = page.request
  const words = '[e2e:focus-template] [e2e:easy-write]'
  const created = await api.post('/v1/easy/projects', { data: { idea: `${words} Alert links book club` } })
  expect(created.status()).toBe(202)
  const { id: realID } = (await created.json()).project as { id: string }

  type Row = { id: string; session_id?: string; changes?: { session_id: string }[]; board: { state: string; waiting?: string } }
  const row = async () => ((await (await api.get('/v1/easy/projects')).json()).projects as Row[]).find((p) => p.id === realID)!
  const waitsWithPlan = () => expect.poll(async () => (await row()).board.waiting, { timeout: 60_000 }).toBe('plan')

  await waitsWithPlan()
  const first = (await row()).session_id!
  await page.goto(`/console/focus/${first}`)
  await expect(page).toHaveURL(new RegExp(`/console/easy/${realID}\\?session=${first}$`))
  await expect(page.getByTestId('easy-phase')).toHaveAttribute('data-phase', 'approve')

  expect((await api.post(`/v1/focus/pipelines/${first}/gates/plan`, { data: { action: 'approve' } })).ok()).toBe(true)
  await expect.poll(async () => (await row()).board.state, { timeout: 120_000 }).toBe('done')
  expect((await api.post(`/v1/easy/projects/${realID}/changes`, { data: { request: `${words} Make it green` } })).status()).toBe(202)
  await waitsWithPlan()
  const after = await row()
  const change = after.session_id!
  expect(change).not.toBe(first)
  expect(after.changes?.map((c) => c.session_id)).toEqual([change])

  for (const run of [change, first]) {
    await page.goto(`/console/focus/${run}`)
    await expect(page, run === first ? 'first run' : 'change run').toHaveURL(new RegExp(`/console/easy/${realID}\\?session=${change}$`))
    await expect(page.getByTestId('easy-phase')).toHaveAttribute('data-phase', 'approve')
  }
  // Leave nothing waiting on the shared server for later specs.
  expect((await api.post(`/v1/focus/pipelines/${change}/stop`, { data: {} })).ok()).toBe(true)
  expect((await api.delete(`/v1/easy/projects/${realID}`)).ok()).toBe(true)
})

test('with expert mode an alert opens its run, as before', async ({ page }) => {
  await answers(page, { expert: true })
  let listRead = false
  page.on('request', (r) => (listRead ||= /\/v1\/easy\/projects/.test(r.url())))
  await page.goto('/console/focus/run-change')
  await expect(page.locator('.focus-companion-space')).toBeVisible()
  await expect(page).toHaveURL(/\/console\/focus\/run-change$/)
  expect(listRead).toBe(false)
})

test.describe('on an iPhone', () => {
  test.use({ userAgent: iPhone, viewport: { width: 390, height: 844 } })

  const appLink = (session: string) => `tars-mobile://focus?url=${encodeURIComponent(desk)}&session=${session}`

  // The console at the desk's https address, answered by the e2e server.
  async function atDesk(page: Page) {
    await page.route(`${desk}/**`, async (route) => {
      if (route.request().url().includes('/v1/events/stream')) return route.abort()
      return route.fulfill({ response: await route.fetch({ url: local(route.request().url()) }) })
    })
  }

  async function signedOut(page: Page) {
    const who = { auth_mode: 'required', auth_role: 'user' }
    await page.route('**/v1/auth/whoami', (route) => route.fulfill({ json: { ...who, authenticated: false } }))
    await page.route('**/v1/auth/login', (route) => route.fulfill({ json: { ...who, authenticated: true } }))
  }

  test('a signed-in alert offers the app on the project page, also after a reload', async ({ page }) => {
    await atDesk(page)
    await answers(page)
    await page.goto(`${desk}/console/focus/run-change`)
    await expect(page).toHaveURL(projectPage('run-change'))
    const offer = page.getByTestId('app-handoff')
    await expect(offer).toContainText('Open this project in the TARS app?')
    await expect(offer.getByRole('link', { name: 'Open in app' })).toHaveAttribute('href', appLink('run-change'))
    await page.reload()
    await expect(offer.getByRole('link', { name: 'Open in app' })).toHaveAttribute('href', appLink('run-change'))
  })

  test('the app is offered before signing in and after, and signing in opens the project', async ({ page }) => {
    await atDesk(page)
    await answers(page)
    await signedOut(page)
    let listRead = false
    page.on('request', (r) => (listRead ||= /\/v1\/easy\/projects/.test(r.url())))
    await page.goto(`${desk}/console/focus/run-change`)
    const open = page.getByTestId('app-handoff').getByRole('link', { name: 'Open in app' })
    await expect(open).toHaveAttribute('href', appLink('run-change'))
    // The link waits for the sign-in: nothing is read before it.
    await expect(page).toHaveURL(/\/console\/focus\/run-change$/)
    expect(listRead).toBe(false)

    await page.locator('input[type="password"]').fill('e2e')
    await page.locator('form button[type="submit"]').click()
    await expect(page).toHaveURL(projectPage('run-change'))
    await expect(page.getByTestId('easy-phase')).toBeVisible()
    await expect(open).toHaveAttribute('href', appLink('run-change'))

    // Signed out again on the project's page (an expired sign-in).
    await page.reload()
    await expect(page.getByRole('region', { name: 'TARS login' })).toBeVisible()
    await expect(open).toHaveAttribute('href', appLink('run-change'))
  })

  test('with expert mode the offer is the same as before', async ({ page }) => {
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

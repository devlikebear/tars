// Template proposals (focus-first 3b, W7): after a task ends, the server may
// propose a change to a stage's instructions, citing the evidence it
// collected. The e2e-only hook writes one ended task's evidence and runs the
// proposer at once; the mock LLM proposes a review-stage rule for templates
// named e2e-proposal-*. The person edits and applies it (a new version),
// rolls it back, sees the same lesson is not proposed twice, dismisses
// another, and hand-edits a stage's instructions.

import { expect, test, type Page } from '@playwright/test'

const review = 'Report findings only. Do not edit files in this turn.'

async function makeTemplate(page: Page, id: string) {
  const template = {
    id,
    name: `Proposal ${id}`,
    builtin: false,
    stages: [{ id: 'plan' }, { id: 'build' }, { id: 'review', instructions: review }],
  }
  expect((await page.request.put(`/v1/focus/templates/${id}`, { data: { template } })).ok()).toBe(true)
}

async function propose(page: Page, template: string, session: string): Promise<boolean> {
  const res = await page.request.post('/v1/e2e/focus/template-proposal', { data: { template, session, goal: 'Fix the Windows test' } })
  expect(res.ok()).toBe(true)
  return (await res.json()).pending as boolean
}

async function reviewInstructions(page: Page, id: string): Promise<string> {
  const listed = await (await page.request.get('/v1/focus/templates')).json()
  const tpl = listed.templates.find((t: { id: string }) => t.id === id)
  return tpl.stages.find((s: { id: string }) => s.id === 'review').instructions ?? ''
}

test('a proposal is edited, applied, rolled back, and never proposed again', async ({ page }) => {
  const suffix = Date.now().toString(36)
  const a = `e2e-proposal-a${suffix}`
  const b = `e2e-proposal-b${suffix}`
  await makeTemplate(page, a)
  await makeTemplate(page, b)
  try {
    expect(await propose(page, a, `s-a-${suffix}`)).toBe(true)

    await page.goto('/console/focus/templates')
    const row = page.locator(`[data-testid="focus-templates-row"][data-template-id="${a}"]`)
    await expect(row.getByTestId('focus-templates-proposal-badge')).toHaveText('1 proposal')

    const card = page.locator('[data-testid="focus-proposal"]').filter({ hasText: `Proposal ${a}` })
    await expect(card).toBeVisible()
    await expect(card.getByTestId('focus-proposal-summary')).toHaveText('Add a line-ending rule to the review stage.')
    await expect(card.locator('[data-op="add"]')).toContainText('core.autocrlf=false')
    await expect(card.locator('[data-op="same"]')).toContainText(review)
    await expect(card.getByTestId('focus-proposal-evidence')).toHaveText(['E1 CI failed: review · windows-test'])
    await expect(card.getByTestId('focus-proposal-auto-apply')).not.toBeChecked()

    // Edit and apply: the person's text goes in, as a new version.
    await card.getByTestId('focus-proposal-edit-open').click()
    await card.getByTestId('focus-proposal-edit-text').fill(`${review}\nNever write ^ in a revision on Windows: use ~1.`)
    await card.getByTestId('focus-proposal-apply-edited').click()
    await expect(page.getByTestId('focus-proposals-status')).toContainText('is now v2')
    expect(await reviewInstructions(page, a)).toContain('use ~1')
    await expect(row.getByTestId('focus-templates-proposal-badge')).toHaveCount(0)
    await expect(row.getByTestId('focus-templates-version-badge')).toHaveText('v2')

    // Roll back: the old text comes back as v3.
    await page.getByTestId('focus-proposals-recent-toggle').click()
    const applied = page.locator('[data-testid="focus-proposal-recent"][data-state="applied"]').first()
    await applied.getByTestId('focus-proposal-rollback').click()
    await expect(page.getByTestId('focus-proposals-status')).toContainText('is now v3')
    expect(await reviewInstructions(page, a)).toBe(review)

    // The same lesson is not proposed again, even after a rollback.
    expect(await propose(page, a, `s-a2-${suffix}`)).toBe(false)

    // Another template: turn on auto-apply… then off again, and dismiss.
    expect(await propose(page, b, `s-b-${suffix}`)).toBe(true)
    await page.reload()
    const other = page.locator('[data-testid="focus-proposal"]').filter({ hasText: `Proposal ${b}` })
    await other.getByTestId('focus-proposal-auto-apply').check()
    await expect(other.getByTestId('focus-proposal-auto-apply')).toBeChecked()
    await other.getByTestId('focus-proposal-auto-apply').uncheck()
    await expect(other.getByTestId('focus-proposal-auto-apply')).not.toBeChecked()
    await other.getByTestId('focus-proposal-dismiss').click()
    await expect(page.getByTestId('focus-proposals-status')).toHaveText('Dismissed. The same change will not be proposed again.')
    await expect(page.locator('[data-testid="focus-proposal"]')).toHaveCount(0)
    expect(await reviewInstructions(page, b)).toBe(review)

    // Hand-editing a stage's instructions saves a new version.
    await row.getByTestId('focus-templates-hand-edit-toggle').click()
    const stage = row.locator('[data-testid="focus-templates-hand-edit-stage"][data-stage="review"]')
    await stage.getByTestId('focus-templates-hand-edit-instructions').fill(`${review}\nName the file and line of every finding.`)
    await row.getByTestId('focus-templates-hand-edit-save').click()
    await expect(page.getByTestId('focus-templates-status')).toContainText('Saved')
    await expect(row.getByTestId('focus-templates-version-badge')).toHaveText('v4')
    expect(await reviewInstructions(page, a)).toContain('file and line')
  } finally {
    await page.request.delete(`/v1/focus/templates/${a}`)
    await page.request.delete(`/v1/focus/templates/${b}`)
  }
})

test('the Korean template screen words a proposal in Korean', async ({ page }) => {
  const id = `e2e-proposal-k${Date.now().toString(36)}`
  await makeTemplate(page, id)
  try {
    expect(await propose(page, id, `s-k-${Date.now().toString(36)}`)).toBe(true)
    await page.addInitScript(() => localStorage.setItem('tars_console_locale', 'ko'))
    await page.goto('/console/focus/templates')
    const card = page.locator('[data-testid="focus-proposal"]').filter({ hasText: `Proposal ${id}` })
    await expect(card.getByTestId('focus-proposal-edit-open')).toHaveText('고쳐서 적용')
    await expect(card.getByTestId('focus-proposal-evidence')).toHaveText(['E1 CI 실패: review · windows-test'])
    await card.getByTestId('focus-proposal-dismiss').click()
    await expect(page.getByTestId('focus-proposals-status')).toContainText('버렸습니다')
  } finally {
    await page.request.delete(`/v1/focus/templates/${id}`)
  }
})

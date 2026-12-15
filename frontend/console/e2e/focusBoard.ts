import { expect, type Page } from '@playwright/test'

// openFocusTool opens one of the board head's tools (release train,
// templates, memory). The two-column board (focus.main_enabled, on in e2e)
// keeps them under More; an empty board shows the first run, whose head
// lists them as before. Which one a spec gets depends on what earlier specs
// left on the server, so wait for the board to settle, then use the way in
// that is there.
export async function openFocusTool(page: Page, tool: 'release' | 'templates' | 'memory'): Promise<void> {
  const board2 = page.getByTestId('focus-board2')
  await expect(board2.or(page.getByTestId('focus-first-run'))).toBeVisible()
  if (await board2.isVisible()) await page.getByTestId('focus-nav-more').click()
  await page.getByTestId(`focus-${tool}-open`).click()
}

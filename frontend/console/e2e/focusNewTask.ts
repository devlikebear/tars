import { expect, type Page } from '@playwright/test'

// New task folds everything but the folder and the goal under "More
// options" (FocusNewTask.svelte). A spec that sets an option opens it
// first; it is a no-op when the section is already open.
export async function openNewTaskOptions(page: Page): Promise<void> {
  const toggle = page.getByTestId('focus-new-options-toggle')
  if ((await toggle.getAttribute('aria-expanded')) !== 'true') await toggle.click()
  await expect(toggle).toHaveAttribute('aria-expanded', 'true')
  await expect(page.getByTestId('focus-new-options')).toBeVisible()
}

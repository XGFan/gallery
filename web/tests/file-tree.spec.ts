import { expect, test } from '@playwright/test'

test.skip(({ isMobile }) => isMobile, 'desktop sidebar')

const TREE = { photos: { 2023: {}, 2024: { jan: {}, feb: {} } }, videos: { clips: { short: {} } } }

test('clicking through folders leaves only the current one open', async ({ page }) => {
  await page.route('**/api/**', route => route.fulfill({
    contentType: 'application/json',
    body: JSON.stringify(route.request().url().includes('/api/tree') ? TREE : []),
  }))
  await page.goto('/photos/2024?mode=album')
  await page.getByRole('button', { name: 'Open Sidebar' }).click()

  const tree = page.getByRole('tree', { name: 'Library folders' })
  const item = (name: string) => tree.getByRole('treeitem', { name, exact: true })
  await expect(item('jan')).toBeVisible()

  await tree.getByText('videos', { exact: true }).click()
  await expect(item('clips')).toBeVisible()
  await expect(item('photos')).toHaveAttribute('aria-expanded', 'false')

  // The row clicked is where the keyboard goes on from.
  await page.keyboard.press('ArrowDown')
  await expect(item('clips')).toBeFocused()
  await page.keyboard.press('ArrowUp')
  await page.keyboard.press('ArrowLeft')
  await expect(item('videos')).toHaveAttribute('aria-expanded', 'false')
})

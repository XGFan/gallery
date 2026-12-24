import { expect, test } from '@playwright/test'

test('a failed page can be retried and scrolling goes on', async ({ page }) => {
  let failNext = true
  await page.route(/\/(file|thumbnail)\//, route => route.fulfill({ contentType: 'image/svg+xml', body: '<svg xmlns="http://www.w3.org/2000/svg"/>' }))
  await page.route(/\/api\/media\//, async route => {
    const offset = Number(new URL(route.request().url()).searchParams.get('offset') ?? 0)
    if (offset > 0 && failNext) {
      failNext = false
      await route.abort()
      return
    }
    const items = Array.from({ length: 300 }, (_, i) => ({
      type: 'image', name: `${offset + i}.jpg`, path: `dir/${offset + i}.jpg`, width: 400, height: 300
    }))
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify({ items, total: 900, offset, limit: 300 }) })
  })
  const counter = page.getByLabel(/open settings/)
  const toBottom = () => page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight))

  await page.goto('/dir?mode=image')
  await expect(counter).toHaveText('300 / 900')
  await toBottom()
  await page.getByRole('button', { name: 'Failed to load. Retry' }).click()
  await expect(counter).toHaveText('600 / 900')

  await toBottom()
  await expect(counter).toHaveText('900 / 900')
})

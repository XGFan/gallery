import { expect, test } from '@playwright/test'

const SAMPLE_PATH = 'Nature/Mountains/Alps'

test.beforeEach(async ({ page }) => {
  await page.route('**/api/**', async (route) => {
    const url = route.request().url()
    if (url.includes('/api/tree')) {
      await route.fulfill({
        contentType: 'application/json',
        body: JSON.stringify({
          name: 'root',
          path: '',
          children: [
            {
              name: 'Nature',
              path: 'Nature',
              children: [
                {
                  name: 'Mountains',
                  path: 'Nature/Mountains',
                  children: [{ name: 'Alps', path: SAMPLE_PATH, children: [] }],
                },
              ],
            },
          ],
        }),
      })
    } else if (url.includes('/api/album')) {
      await route.fulfill({
        contentType: 'application/json',
        body: JSON.stringify([
          {
            name: 'Nature',
            path: 'Nature',
            cover: { name: 'cover', path: 'Nature/cover.jpg', width: 800, height: 600 },
          },
        ]),
      })
    } else if (url.includes('/api/media')) {
      const images = Array.from({ length: 12 }, (_, i) => ({
        name: `photo${i + 1}`,
        path: `${SAMPLE_PATH}/photo${i + 1}.jpg`,
        width: 800,
        height: 600,
      }))
      await route.fulfill({
        contentType: 'application/json',
        body: JSON.stringify({ images, videos: [] }),
      })
    } else {
      await route.fulfill({ contentType: 'application/json', body: JSON.stringify({}) })
    }
  })

  await page.route(/\/(thumbnail|file|poster|video)\//, (route) => route.abort())
})

test('viewport meta tag allows pinch-to-zoom', async ({ page }) => {
  await page.goto('/?mode=album')

  const viewportContent = await page.locator('meta[name="viewport"]').getAttribute('content')
  expect(viewportContent).toBeTruthy()
  expect(viewportContent).not.toMatch(/maximum-scale\s*=\s*1(\.0)?/i)
  expect(viewportContent).not.toMatch(/user-scalable\s*=\s*(no|0)/i)
})

test('first Tab press lands on a visible in-viewport control on album and image pages', async ({ page }) => {
  for (const url of ['/?mode=album', `/${SAMPLE_PATH}?mode=image`]) {
    await page.goto(url)
    await expect(page.locator('header')).toBeVisible()

    await page.keyboard.press('Tab')

    const activeInfo = await page.evaluate(() => {
      const el = document.activeElement as HTMLElement | null
      if (!el) return null
      const rect = el.getBoundingClientRect()
      return {
        tag: el.tagName,
        ariaLabel: el.getAttribute('aria-label'),
        left: rect.left,
        right: rect.right,
        top: rect.top,
        width: rect.width,
        height: rect.height,
        inSidebar: Boolean(el.closest('aside')),
        viewportWidth: window.innerWidth,
      }
    })

    expect(activeInfo).not.toBeNull()
    expect(activeInfo!.inSidebar).toBe(false)
    expect(activeInfo!.left).toBeGreaterThanOrEqual(0)
    expect(activeInfo!.right).toBeLessThanOrEqual(activeInfo!.viewportWidth)
    expect(activeInfo!.width).toBeGreaterThan(0)
    expect(activeInfo!.height).toBeGreaterThan(0)
  }
})

test.describe('desktop keyboard navigation and modals', () => {
  test.skip(({ isMobile }) => isMobile, 'desktop layout; runs in desktop projects')

  test('sidebar and Shuffle Mode modal trap focus, close on Escape, and restore focus to sidebar toggle', async ({ page }) => {
    await page.goto('/?mode=album')
    const toggleBtn = page.getByRole('button', { name: 'Open Sidebar' })
    await expect(toggleBtn).toBeVisible()

    await toggleBtn.focus()
    await page.keyboard.press('Enter')

    // Focus should move inside the sidebar and <main> should be inert.
    await expect.poll(() =>
      page.evaluate(() => Boolean(document.activeElement?.closest('aside')))
    ).toBe(true)
    await expect(page.locator('main')).toHaveAttribute('inert', '')

    // Escape closes sidebar and restores focus to sidebar toggle.
    await page.keyboard.press('Escape')
    await expect(page.locator('main')).not.toHaveAttribute('inert')
    await expect(toggleBtn).toBeFocused()

    // Re-open sidebar and open Shuffle Mode modal from inside sidebar.
    await page.keyboard.press('Enter')
    const shuffleSettingsBtn = page.getByRole('button', { name: 'Shuffle Settings' })
    await expect(shuffleSettingsBtn).toBeVisible()
    await shuffleSettingsBtn.click()

    const dialog = page.getByRole('dialog', { name: 'Shuffle Mode' })
    await expect(dialog).toBeVisible()
    await expect(page.locator('main')).toHaveAttribute('inert', '')

    // Tabbing through all modal controls stays trapped inside the dialog.
    for (let i = 0; i < 8; i++) {
      await page.keyboard.press('Tab')
      const insideDialog = await page.evaluate(() =>
        Boolean(document.activeElement?.closest('[role="dialog"]'))
      )
      expect(insideDialog).toBe(true)
    }

    // Escape closes Shuffle Mode modal and restores focus to sidebar toggle.
    await page.keyboard.press('Escape')
    await expect(dialog).toHaveCount(0)
    await expect(page.locator('main')).not.toHaveAttribute('inert')
    await expect(toggleBtn).toBeFocused()
  })

  test('floating counter reveals on keyboard focus and Settings slider has visible ring and Columns label', async ({ page }) => {
    await page.goto(`/${SAMPLE_PATH}?mode=image`)

    const counterBtn = page.getByRole('button', { name: 'Open settings' })
    await expect(counterBtn).toBeAttached()

    // Wait for the 3s auto-hide fade to complete.
    await expect.poll(
      () => counterBtn.evaluate((el) => getComputedStyle(el).opacity),
      { timeout: 6000 }
    ).toBe('0')

    // Keyboard focus via Tab makes the faded counter visible and operable.
    await counterBtn.focus()
    // Simulate keyboard modality so :focus-visible matches (Shift+Tab then Tab back).
    await page.keyboard.press('Shift+Tab')
    await page.keyboard.press('Tab')
    await expect(counterBtn).toBeFocused()
    await expect.poll(() =>
      counterBtn.evaluate((el) => getComputedStyle(el).opacity)
    ).toBe('1')

    // Open Settings modal via keyboard.
    await page.keyboard.press('Enter')
    const dialog = page.getByRole('dialog', { name: 'Settings' })
    await expect(dialog).toBeVisible()

    // Slider is programmatically labeled "Columns" and shows a visible focus ring on its thumb.
    const slider = dialog.getByRole('slider', { name: 'Columns' })
    await expect(slider).toBeVisible()
    const initialValue = Number(await slider.inputValue())

    // Tab from Close button onto the Slider.
    await page.keyboard.press('Tab')
    await expect(slider).toBeFocused()

    const thumbRing = await slider.evaluate((input) => {
      const thumb = input.parentElement?.querySelector<HTMLElement>('div[style*="left:"]')
      if (!thumb) return null
      return getComputedStyle(thumb).boxShadow
    })
    expect(thumbRing).toBeTruthy()
    expect(thumbRing).not.toBe('none')

    // ArrowRight adjusts the column count while keeping focus on the slider.
    await page.keyboard.press('ArrowRight')
    await expect(slider).toBeFocused()
    const updatedValue = Number(await slider.inputValue())
    expect(updatedValue).toBe(initialValue + 1)

    // Escape closes Settings modal and restores focus to the counter button.
    await page.keyboard.press('Escape')
    await expect(dialog).toHaveCount(0)
    await expect(counterBtn).toBeFocused()
  })
})

test.describe('mobile PathSheet keyboard focus', () => {
  test.skip(({ isMobile }) => !isMobile, 'phone layout; runs in mobile projects')

  test('opening PathSheet moves focus into breadcrumb list, traps Tab, and restores focus on Escape', async ({ page }) => {
    await page.goto(`/${SAMPLE_PATH}?mode=image`)

    const showPathBtn = page.getByRole('button', { name: 'Show path' })
    await expect(showPathBtn).toBeVisible()
    await showPathBtn.focus()
    await page.keyboard.press('Enter')

    const sheet = page.getByRole('dialog', { name: 'Path navigation' })
    await expect(sheet).toBeVisible()
    await expect(sheet.getByRole('button', { name: 'Home' })).toBeFocused()
    await expect(page.locator('main')).toHaveAttribute('inert', '')

    // Tab cycles through all breadcrumbs and wraps back to Home without escaping.
    for (let i = 0; i < 6; i++) {
      await page.keyboard.press('Tab')
      const insideSheet = await page.evaluate(() =>
        Boolean(document.activeElement?.closest('[role="dialog"]'))
      )
      expect(insideSheet).toBe(true)
    }

    await page.keyboard.press('Escape')
    await expect(sheet).toHaveCount(0)
    await expect(page.locator('main')).not.toHaveAttribute('inert')
    await expect(showPathBtn).toBeFocused()
  })
})

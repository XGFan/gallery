import { expect, test } from '@playwright/test'
import type { Page } from '@playwright/test'

const SAMPLE_PATH = 'Nature/Mountains/Alps'

async function scrollDown(page: Page, browserName: string, distance = 1500) {
  if (browserName === 'webkit') {
    // Playwright's WebKit ignores synthetic mouse.wheel when overscroll-behavior: none
    // is set on html/body; stepped window.scrollTo drives the same scroll listeners.
    await page.evaluate(async (target) => {
      for (const y of [Math.round(target / 3), Math.round((target * 2) / 3), target]) {
        window.scrollTo(0, y)
        await new Promise((r) => requestAnimationFrame(r))
      }
    }, distance)
  } else {
    const viewport = page.viewportSize()!
    await page.mouse.move(viewport.width / 2, viewport.height / 2)
    await page.mouse.wheel(0, distance)
  }
}

test.beforeEach(async ({ page }) => {
  await page.route('**/api/**', async (route) => {
    const url = route.request().url()
    if (url.includes('/api/tree')) {
      await route.fulfill({
        contentType: 'application/json',
        body: JSON.stringify({
          Nature: {
            Mountains: {
              Alps: {},
            },
          },
          Portraits: {},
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
          {
            name: 'Portraits',
            path: 'Portraits',
            cover: { name: 'cover', path: 'Portraits/cover.jpg', width: 800, height: 600 },
          },
        ]),
      })
    } else if (url.includes('/api/media')) {
      const images = [
        ...Array.from({ length: 40 }, (_, i) => ({
          name: `photo${i + 1}`,
          path: `${SAMPLE_PATH}/photo${i + 1}.jpg`,
          width: 800,
          height: 600,
        })),
        // A grandchild keeps isLeaf=false so Albums / Photos / All modes are all offered.
        {
          name: 'deep',
          path: `${SAMPLE_PATH}/extra/deep.jpg`,
          width: 800,
          height: 600,
        },
      ]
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

test('closed sidebar is skipped by Tab on album and image pages', async ({ page }) => {
  for (const url of ['/?mode=album', `/${SAMPLE_PATH}?mode=image`]) {
    await page.goto(url)
    await expect(page.locator('header')).toBeVisible()

    // Press Tab several times and ensure focus never enters the closed sidebar.
    for (let i = 0; i < 4; i++) {
      await page.keyboard.press('Tab')
      const inSidebar = await page.evaluate(() => Boolean(document.activeElement?.closest('aside')))
      expect(inSidebar).toBe(false)
    }
  }
})

test('sidebar opens as native modal dialog, Tab reaches FileTree in 1 press, and Shuffle Mode handoff restores focus', async ({ page, browserName }) => {
  await page.goto('/?mode=album')
  const toggleBtn = page.getByRole('button', { name: 'Open Sidebar' })
  await expect(toggleBtn).toBeVisible()
  await expect(toggleBtn).toHaveAttribute('aria-expanded', 'false')

  // Open sidebar with a real click (no prior focus() call).
  await toggleBtn.click()
  const sidebarDialog = page.getByRole('dialog', { name: 'Library' })
  await expect(sidebarDialog).toBeVisible()
  await expect(sidebarDialog).toHaveAttribute('open', '')

  const shuffleSettingsBtn = sidebarDialog.getByRole('button', { name: 'Shuffle Settings' })
  await expect(shuffleSettingsBtn).toBeVisible()

  // Wait for FileTree to finish loading.
  const firstTreeItem = sidebarDialog.getByRole('treeitem').first()
  await expect(firstTreeItem).toBeVisible()

  if (browserName !== 'webkit') {
    // Journey 3: First Tab press moves directly into FileTree without tabbing through <main>.
    await page.keyboard.press('Tab')
    await expect(firstTreeItem).toBeFocused()

    // Second Tab moves to Shuffle Settings inside the drawer.
    await page.keyboard.press('Tab')
    await expect(shuffleSettingsBtn).toBeFocused()
  }

  // Pressing Tab repeatedly while the sidebar dialog is open must never reach <main>.
  for (let i = 0; i < 6; i++) {
    await page.keyboard.press('Tab')
    const inMain = await page.evaluate(() => Boolean(document.activeElement?.closest('main')))
    expect(inMain).toBe(false)
  }

  // Wait for open transition to settle so the drawer is at translateX(0), then press Escape.
  const drawer = page.locator('.sidebar-drawer')
  await expect.poll(async () => (await drawer.boundingBox())?.x ?? -1).toBeCloseTo(0, 0)

  // Escape closes sidebar with a 300ms slide-out animation (where allow-discrete + overlay are supported)
  // and restores focus to the sidebar toggle button.
  await page.keyboard.press('Escape')
  const supportsDialogExitTransition = await page.evaluate(
    () => CSS.supports('transition-behavior', 'allow-discrete') && CSS.supports('overlay', 'auto')
  )
  if (supportsDialogExitTransition) {
    // While closing, the dialog remains rendered (display != none) and the drawer runs its transform transition.
    await expect.poll(() => page.evaluate(() => {
      const dialog = document.querySelector<HTMLDialogElement>('dialog.sidebar-dialog')
      const panel = document.querySelector<HTMLElement>('.sidebar-drawer')
      if (!dialog || !panel) return false
      const hasSlideTransition = panel.getAnimations().some(
        (anim) => anim.playState === 'running' && (anim as CSSTransition).transitionProperty === 'transform'
      )
      return !dialog.open && getComputedStyle(dialog).display !== 'none' && hasSlideTransition
    }), { timeout: 500, intervals: [10] }).toBe(true)
  }
  await expect(sidebarDialog).not.toBeVisible()
  await expect(toggleBtn).toBeFocused()
  await expect(toggleBtn).toHaveAttribute('aria-expanded', 'false')

  // Re-open sidebar via real click, then close via backdrop click.
  await toggleBtn.click()
  await expect(sidebarDialog).toBeVisible()
  await page.mouse.click(400, 300)
  await expect(sidebarDialog).not.toBeVisible()
  await expect(toggleBtn).toBeFocused()

  // Re-open sidebar via real click, then open Shuffle Mode dialog from inside sidebar.
  await toggleBtn.click()
  await expect(shuffleSettingsBtn).toBeVisible()
  await shuffleSettingsBtn.click()

  const dialog = page.getByRole('dialog', { name: 'Shuffle Mode' })
  await expect(dialog).toBeVisible()
  await expect(dialog.getByRole('button', { name: 'Web' })).toHaveAttribute('aria-pressed', 'true')
  await expect(dialog.getByRole('button', { name: 'App' })).toHaveAttribute('aria-pressed', 'false')

  // Escape closes Shuffle Mode dialog and restores focus to the sidebar toggle button.
  await page.keyboard.press('Escape')
  await expect(dialog).toHaveCount(0)
  await expect(toggleBtn).toBeFocused()
})

test('opening sidebar with real click, closing with Escape, and scrolling down hides top bar', async ({ page, browserName }) => {
  await page.goto(`/${SAMPLE_PATH}?mode=image`)

  const header = page.locator('header')
  const toggleBtn = page.getByRole('button', { name: 'Open Sidebar' })
  await expect(header).toBeVisible()
  await expect(header).not.toHaveClass(/topbar-hidden/)

  // Open sidebar with a real click (no prior focus() call), then close with Escape.
  await toggleBtn.click()
  const sidebarDialog = page.getByRole('dialog', { name: 'Library' })
  await expect(sidebarDialog).toBeVisible()

  await page.keyboard.press('Escape')
  await expect(sidebarDialog).not.toBeVisible()
  await expect(toggleBtn).toBeFocused()

  // Scrolling down 1500px must hide the top bar even though focus returned to Open Sidebar.
  await scrollDown(page, browserName, 1500)
  await expect(header).toHaveClass(/topbar-hidden/)
})

test('switching mode with real click and scrolling down hides navigation chrome', async ({ page, browserName, isMobile }) => {
  await page.goto(`/${SAMPLE_PATH}?mode=album`)

  const header = page.locator('header')
  await expect(header).toBeVisible()
  await expect(header).not.toHaveClass(/topbar-hidden/)

  if (isMobile) {
    const tabbar = page.getByRole('navigation', { name: 'View mode' })
    await expect(tabbar).toBeVisible()
    // Switch mode via real click on the bottom tab bar (no prior focus() call).
    await tabbar.getByRole('button', { name: 'Photos' }).click()
    await expect(page).toHaveURL(/mode=image/)

    // Wait for scrollable image grid to render, then scroll down.
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollHeight)).toBeGreaterThan(1500)
    await scrollDown(page, browserName, 1500)

    await expect(header).toHaveClass(/topbar-hidden/)
    await expect(tabbar).toHaveClass(/bottombar-hidden/)
  } else {
    // Switch mode via real hover + click on the desktop top bar view switcher (no prior focus() call).
    const switcherBtn = page.getByRole('button', { name: /View mode:/ })
    await switcherBtn.hover()
    const photosBtn = page.getByRole('button', { name: 'Photos' })
    if (!(await photosBtn.isVisible())) {
      await switcherBtn.click()
    }
    await photosBtn.click()
    await expect(page).toHaveURL(/mode=image/)

    // Wait for scrollable image grid to render, then scroll down.
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollHeight)).toBeGreaterThan(1500)
    await scrollDown(page, browserName, 1500)

    await expect(header).toHaveClass(/topbar-hidden/)
  }
})

test.describe('desktop Settings modal and floating counter', () => {
  test.skip(({ isMobile }) => isMobile, 'desktop layout; runs in desktop projects')

  test('Settings modal closes on Escape, restores focus, and slider has label and keyboard ring', async ({ page }) => {
    await page.goto(`/${SAMPLE_PATH}?mode=image`)

    const counterBtn = page.getByRole('button', { name: /open settings/ })
    await expect(counterBtn).toBeVisible()

    // Open Settings modal with a real click (no prior focus() call).
    await counterBtn.click()
    const dialog = page.getByRole('dialog', { name: 'Settings' })
    await expect(dialog).toBeVisible()

    // Dragging the slider past the panel must not count as a backdrop click.
    const box = (await dialog.getByRole('slider', { name: 'Columns' }).boundingBox())!
    await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2)
    await page.mouse.down()
    await page.mouse.move(box.x + 10, box.y + 200, { steps: 5 })
    await page.mouse.up()
    await expect(dialog).toBeVisible()

    // Nor must the reverse: pressed on the backdrop, released inside the panel.
    await page.mouse.move(10, 10)
    await page.mouse.down()
    await page.mouse.move(box.x + 10, box.y + box.height / 2, { steps: 5 })
    await page.mouse.up()
    await expect(dialog).toBeVisible()

    // Slider is programmatically labeled "Columns" and operable via keyboard.
    const slider = dialog.getByRole('slider', { name: 'Columns' })
    await expect(slider).toBeVisible()
    const initialValue = Number(await slider.inputValue())

    // Tab to the Slider (native dialog focuses the first focusable control, Close button).
    let sliderFocused = false
    for (let i = 0; i < 4; i++) {
      if (await slider.evaluate((el) => el === document.activeElement)) {
        sliderFocused = true
        break
      }
      await page.keyboard.press('Tab')
    }
    expect(sliderFocused).toBe(true)

    const thumbRing = await slider.evaluate((input) => {
      const thumb = input.parentElement?.querySelector<HTMLElement>('div[style*="left:"]')
      if (!thumb) return null
      return getComputedStyle(thumb).boxShadow
    })
    expect(thumbRing).toBeTruthy()
    expect(thumbRing).not.toBe('none')

    await page.keyboard.press('ArrowRight')
    expect(Number(await slider.inputValue())).toBe(initialValue + 1)

    // Escape closes Settings modal and restores focus to the counter button.
    await page.keyboard.press('Escape')
    await expect(dialog).toHaveCount(0)
    await expect(counterBtn).toBeFocused()
  })

  test('floating counter reveals when reached via keyboard after 3s fade', async ({ page, browserName }) => {
    test.skip(browserName === 'webkit', 'WebKit does not tab to buttons by default without Full Keyboard Access')
    await page.goto(`/${SAMPLE_PATH}?mode=image`)

    const counterBtn = page.getByRole('button', { name: /open settings/ })
    await expect(counterBtn).toBeAttached()

    // Wait for the 3s auto-hide fade to complete.
    await expect.poll(
      () => counterBtn.evaluate((el) => getComputedStyle(el).opacity),
      { timeout: 6000 }
    ).toBe('0')

    // Reach the counter button via real Shift+Tab (reverse tab from document end) without calling focus().
    let reached = false
    for (let i = 0; i < 10; i++) {
      await page.keyboard.press('Shift+Tab')
      if (await counterBtn.evaluate((el) => el === document.activeElement)) {
        reached = true
        break
      }
    }
    expect(reached).toBe(true)
    await expect.poll(() =>
      counterBtn.evaluate((el) => getComputedStyle(el).opacity)
    ).toBe('1')

    await page.keyboard.press('Enter')
    const dialog = page.getByRole('dialog', { name: 'Settings' })
    await expect(dialog).toBeVisible()

    await page.keyboard.press('Escape')
    await expect(dialog).toHaveCount(0)
    await expect(counterBtn).toBeFocused()
  })

  test('scroll-hidden TopBar reveals on focus and marks collapsed sibling islands inert', async ({ page, browserName }) => {
    test.skip(browserName === 'webkit', 'synthetic wheel / keyboard focus differences in Playwright WebKit')
    await page.goto(`/${SAMPLE_PATH}?mode=image`)

    const header = page.locator('header')
    await expect(header).toBeVisible()
    await expect(header).not.toHaveClass(/topbar-hidden/)

    // Scroll down so TopBar hides off-screen.
    await page.mouse.move(720, 450)
    await page.mouse.wheel(0, 600)
    await expect(header).toHaveClass(/topbar-hidden/)

    // Focusing a button inside the hidden TopBar immediately reveals it.
    const sidebarBtn = page.getByRole('button', { name: 'Open Sidebar' })
    await sidebarBtn.focus()
    await expect(header).not.toHaveClass(/topbar-hidden/)
    await expect(sidebarBtn).toBeInViewport()

    // Expanding breadcrumbs via keyboard sets inert on the collapsed view-switcher island.
    const switcherIsland = page.getByRole('button', { name: /View mode:/ }).locator('..')
    const expandPathBtn = page.getByRole('button', { name: 'Expand full path' })
    await expandPathBtn.focus()
    await page.keyboard.press('Enter')
    await expect(switcherIsland).toHaveAttribute('inert', '')
    await page.keyboard.press('Escape')
    await expect(switcherIsland).not.toHaveAttribute('inert', '')

    // Expanding the view switcher via keyboard sets inert on the collapsed breadcrumb island.
    const breadcrumbIsland = page.getByRole('navigation', { name: 'Breadcrumb' }).locator('..')
    const switcherBtn = page.getByRole('button', { name: /View mode:/ })
    await switcherBtn.focus()
    await page.keyboard.press('Enter')
    await expect(breadcrumbIsland).toHaveAttribute('inert', '')
    await page.keyboard.press('Escape')
    await expect(breadcrumbIsland).not.toHaveAttribute('inert', '')
  })
})

test.describe('mobile PathSheet keyboard focus', () => {
  test.skip(({ isMobile }) => !isMobile, 'phone layout; runs in mobile projects')

  test('opening PathSheet with real click closes on Escape and restores focus to Show path', async ({ page }) => {
    await page.goto(`/${SAMPLE_PATH}?mode=image`)

    const showPathBtn = page.getByRole('button', { name: /show path/ })
    await expect(showPathBtn).toBeVisible()

    // Open PathSheet with a real click (no prior focus() call).
    await showPathBtn.click()

    const sheet = page.getByRole('dialog', { name: 'Path navigation' })
    await expect(sheet).toBeVisible()

    await page.keyboard.press('Escape')
    await expect(sheet).toHaveCount(0)
    await expect(showPathBtn).toBeFocused()
  })

  test('scroll-hidden MobileTopBar and BottomTabBar reveal immediately on focus', async ({ page, browserName }) => {
    test.skip(browserName === 'webkit', 'synthetic wheel does not scroll under overscroll-behavior: none in Playwright WebKit')
    await page.goto(`/${SAMPLE_PATH}?mode=image`)

    const header = page.locator('header')
    const tabbar = page.getByRole('navigation', { name: 'View mode' })
    await expect(header).toBeVisible()
    await expect(tabbar).toBeVisible()

    // Scroll down to hide mobile chrome.
    await page.mouse.move(215, 450)
    await page.mouse.wheel(0, 600)
    await expect(header).toHaveClass(/topbar-hidden/)
    await expect(tabbar).toHaveClass(/bottombar-hidden/)

    // Focusing a button inside MobileTopBar reveals it on-screen.
    const sidebarBtn = page.getByRole('button', { name: 'Open Sidebar' })
    await sidebarBtn.focus()
    await expect(header).not.toHaveClass(/topbar-hidden/)
    await expect(sidebarBtn).toBeInViewport()

    // Focusing a tab inside BottomTabBar reveals it on-screen.
    const photosTab = tabbar.getByRole('button', { name: 'Photos' })
    await photosTab.focus()
    await expect(tabbar).not.toHaveClass(/bottombar-hidden/)
    await expect(photosTab).toBeInViewport()
  })
})

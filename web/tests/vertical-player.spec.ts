import { expect, test, type Locator, type Page } from '@playwright/test'

// Helper to check for video or fallback
async function expectVideoOrFallback(locator: Locator) {
  const video = locator.locator('video');
  const fallback = locator.getByTestId('video-fallback');
  await expect(video.or(fallback)).toBeVisible();
}

// Wait for the slide's enter animation to settle; a swipe dispatched mid-animation
// can be swallowed under load (seen intermittently in webkit-mobile).
async function settledBox(slide: Locator) {
  let prev = await slide.boundingBox();
  for (let i = 0; i < 20; i += 1) {
    await slide.page().waitForTimeout(50);
    const box = await slide.boundingBox();
    if (box && prev && box.x === prev.x && box.y === prev.y && box.width === prev.width && box.height === prev.height) {
      return box;
    }
    prev = box;
  }
  return prev;
}

async function swipeUp(page: Page, slide: Locator) {
  const box = await settledBox(slide);
  if (!box) throw new Error('Player not found');

  const startX = box.x + box.width / 2;
  const startY = box.y + box.height * 0.9;
  const endY = box.y + box.height * 0.1;

  await slide.dispatchEvent('pointerdown', {
    pointerType: 'touch',
    pointerId: 1,
    isPrimary: true,
    button: 0,
    buttons: 1,
    clientX: startX,
    clientY: startY
  });

  const steps = 18;
  for (let i = 1; i <= steps; i += 1) {
    const y = startY + ((endY - startY) * i) / steps;
    await slide.dispatchEvent('pointermove', {
      pointerType: 'touch',
      pointerId: 1,
      isPrimary: true,
      buttons: 1,
      clientX: startX,
      clientY: y
    });
  }

  await slide.dispatchEvent('pointerup', {
    pointerType: 'touch',
    pointerId: 1,
    isPrimary: true,
    button: 0,
    clientX: startX,
    clientY: endY
  });

  await page.mouse.move(startX, startY);
  await page.mouse.down();
  await page.mouse.move(startX, endY, { steps: 24 });
  await page.mouse.up();
}

const BACKEND_IMAGES = [
  {
    path: "image1.jpg",
    name: "Image 1",
    width: 1080,
    height: 1920
  }
];

const BACKEND_VIDEOS = [
  {
    path: "video1.mp4",
    name: "Video 1",
    width: 1080,
    height: 1920,
    duration_sec: 10
  },
  {
    path: "video2.mp4",
    name: "Video 2",
    width: 1080,
    height: 1920,
    duration_sec: 15
  }
];

test.describe('VerticalPlayer Integration', () => {
  test.beforeEach(async ({ page }) => {
    // Mock API response for mode=image
    await page.route('**/api/media/**', async route => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          images: BACKEND_IMAGES,
          videos: BACKEND_VIDEOS
        })
      });
    });

    // Mock API tree response to prevent proxy errors
    await page.route('**/api/tree', async route => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: '{}'
      });
    });

    // Mock static files to avoid 404s
    await page.route('**/poster/**', async route => {
      await route.fulfill({ status: 200, contentType: 'image/jpeg', body: Buffer.from([0]) });
    });
    await page.route('**/thumbnail/**', async route => {
      await route.fulfill({ status: 200, contentType: 'image/jpeg', body: Buffer.from([0]) });
    });
    await page.route('**/file/**', async route => {
      await route.fulfill({ status: 200, contentType: 'image/jpeg', body: Buffer.from([0]) });
    });
    await page.route('**/video/**', async route => {
        // Return a minimal valid MP4 or just 200 OK empty
        await route.fulfill({ status: 200, contentType: 'video/mp4', body: Buffer.from([0]) });
    });

    // Mock video playback
    await page.addInitScript(() => {
      Object.defineProperty(HTMLMediaElement.prototype, 'play', {
        configurable: true,
        value: async function() { return Promise.resolve(); }
      });
      Object.defineProperty(HTMLMediaElement.prototype, 'pause', {
        configurable: true,
        value: function() { }
      });
      // Mock muted property
      let _muted = false;
      Object.defineProperty(HTMLMediaElement.prototype, 'muted', {
        get: () => _muted,
        set: (v) => { _muted = v; }
      });
    });
  });

  test('opens lightbox from image mode when clicking image', async ({ page }) => {
    // Go to image mode
    await page.goto('/?mode=image');
    
    // Wait for gallery to load
    await expect(page.getByAltText('Image 1')).toBeVisible();

    // Click the image item
    await page.getByAltText('Image 1').click();

    // Lightbox should open
    await expect(page.locator('.yarl__container')).toBeVisible();
    await expect(page.getByTestId('vertical-player')).toHaveCount(0);

    // The wall shows the thumbnail, the opened photo is the original
    await expect(page.locator('.yarl__slide_current img')).toHaveAttribute('src', '/file/image1.jpg');
    await expect(page.locator('img[src="/thumbnail/image1.jpg"]')).toHaveCount(1);
  });

  test('enters vertical player from image mode when clicking video', async ({ page }) => {
    // Go to image mode
    await page.goto('/?mode=image');
    
    // Wait for gallery to load
    await expect(page.getByAltText('Video 1')).toBeVisible();

    // Click the video item
    await page.getByAltText('Video 1').click();

    // Vertical Player should open
    const player = page.getByTestId('vertical-player');
    await expect(player).toBeVisible();

    // Verify video is shown (or fallback)
    await expectVideoOrFallback(player);
    
    // Close player
    await page.locator('button:has-text("Close"), button:has(.lucide-x)').click(); // Assuming X icon is inside a button
    await expect(player).not.toBeVisible();
  });

  test('swipes between items', async ({ page }) => {
    await page.goto('/?mode=image');
    // Click Video 1
    await page.getByAltText('Video 1').click();
    
    const player = page.getByTestId('vertical-player');
    await expect(player).toBeVisible();

    // Swipe Up (Next) -> Should go to Video 2
    await swipeUp(page, page.getByTestId('slide-1'));

    // Check if next item is visible
    await expect(page.getByTestId('slide-2')).toBeVisible();
    await expectVideoOrFallback(page.getByTestId('slide-2'));
  });

  test('scrolls/wheels between items', async ({ page, isMobile }) => {
    test.skip(isMobile, 'wheel is desktop input; Playwright mobile WebKit has no mouse.wheel');
    await page.goto('/?mode=image');
    // Click Video 1
    await page.getByAltText('Video 1').click();
    
    const player = page.getByTestId('vertical-player');
    await expect(player).toBeVisible();

    // Wheel Scroll Down (deltaY > 0) -> Next Item -> Video 2
    await page.mouse.wheel(0, 100);

    // Wait for transition/debounce
    await expect(page.getByTestId('slide-2')).toBeVisible();
    await expectVideoOrFallback(page.getByTestId('slide-2'));

    // Wheel Scroll Up (deltaY < 0) -> Previous Item -> Video 1
    await page.mouse.wheel(0, -100);
    
    await expect(page.getByTestId('slide-1')).toBeVisible();
    await expectVideoOrFallback(page.getByTestId('slide-1'));

    // Once more -> Image 1, shown as the original rather than the wall thumbnail
    await expect(async () => {
      await page.mouse.wheel(0, -100);
      await expect(page.getByTestId('slide-0').locator('img')).toHaveAttribute('src', '/file/image1.jpg', { timeout: 500 });
    }).toPass();
  });

  test('mixed mode behavior (default on)', async ({ page }) => {
      // Default is mixed mode ON. Sequence: Image1, Video1, Video2
      await page.goto('/?mode=image');
      await page.getByAltText('Video 1').click();
      
      // Initial: Video 1
      await expectVideoOrFallback(page.getByTestId('slide-1'));

      // Next: Video 2
      await swipeUp(page, page.getByTestId('slide-1'));
      
      await expectVideoOrFallback(page.getByTestId('slide-2'));
  });

  test('locks body scroll when open and restores when closed', async ({ page }) => {
    await page.goto('/?mode=image');
    // Ensure body is scrollable initially (or at least overflow is not hidden)
    await page.evaluate(() => document.body.style.overflow = 'auto');
    
    // Open player
    await page.getByAltText('Video 1').click();
    const player = page.getByTestId('vertical-player');
    await expect(player).toBeVisible();

    // Check overflow is hidden
    const overflow = await page.evaluate(() => document.body.style.overflow);
    expect(overflow).toBe('hidden');

    // Close player
    await page.locator('button:has-text("Close"), button:has(.lucide-x)').click();
    await expect(player).not.toBeVisible();

    // Check overflow is restored (empty string or whatever it was)
    const restoredOverflow = await page.evaluate(() => document.body.style.overflow);
    expect(restoredOverflow).not.toBe('hidden');
  });

  test('shows fallback when video fails to load', async ({ page }) => {
    // Override the video route for Video 1 to fail
    await page.route('**/video1.mp4', route => route.abort());

    await page.goto('/?mode=image');
    await page.getByAltText('Video 1').click();

    const player = page.getByTestId('vertical-player');
    await expect(player).toBeVisible();

    // Expect fallback to be visible
    const fallback = page.getByTestId('video-fallback');
    await expect(fallback).toBeVisible();
    await expect(fallback).toContainText('视频加载失败');
  });

  test('exposes modal dialog semantics, dismisses on Escape, and restores focus', async ({ page }) => {
    await page.goto('/?mode=image');

    const trigger = page.getByRole('button', { name: 'Play video Video 1' });
    await expect(trigger).toBeVisible();
    await trigger.focus();
    await page.keyboard.press('Enter');

    const dialog = page.getByRole('dialog', { name: 'Media player' });
    await expect(dialog).toBeVisible();
    await expect(dialog).toHaveAttribute('aria-modal', 'true');
    await expect(dialog).toHaveAttribute('data-testid', 'vertical-player');

    // Focus should be inside the dialog on mount
    const focusInsideDialog = await dialog.evaluate((el) => el.contains(document.activeElement));
    expect(focusInsideDialog).toBe(true);

    // Dismiss with Escape
    await page.keyboard.press('Escape');
    await expect(dialog).not.toBeVisible();

    // Focus should return to the trigger element
    await expect(trigger).toBeFocused();
  });

  test('switches items with ArrowDown and ArrowUp keys', async ({ page }) => {
    await page.goto('/?mode=image');
    await page.getByAltText('Video 1').click();

    await expect(page.getByTestId('slide-1')).toBeVisible();

    await page.keyboard.press('ArrowDown');
    await expect(page.getByTestId('slide-2')).toBeVisible();

    await page.keyboard.press('ArrowUp');
    await expect(page.getByTestId('slide-1')).toBeVisible();
  });

  test('switches items with Previous and Next buttons and hides them for single item', async ({ page }) => {
    await page.goto('/?mode=image');
    await page.getByAltText('Video 1').click();

    await expect(page.getByTestId('slide-1')).toBeVisible();

    const nextBtn = page.getByRole('button', { name: 'Next item' });
    const prevBtn = page.getByRole('button', { name: 'Previous item' });
    if (test.info().project.use.isMobile) {
      // Touch: hidden until a tap brings up the controls.
      await expect(nextBtn).toBeHidden();
      await page.getByTestId('vertical-player').click({ position: { x: 100, y: 300 } });
    }
    await expect(nextBtn).toBeVisible();
    await expect(prevBtn).toBeVisible();

    await nextBtn.click();
    await expect(page.getByTestId('slide-2')).toBeVisible();

    await prevBtn.click();
    await expect(page.getByTestId('slide-1')).toBeVisible();

    // Single-item gallery should hide Previous/Next buttons and ignore ArrowUp/ArrowDown
    await page.route('**/api/media/**', async route => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          images: [],
          videos: [BACKEND_VIDEOS[0]]
        })
      });
    });

    await page.goto('/?mode=image');
    await page.getByAltText('Video 1').click();
    await expect(page.getByTestId('slide-0')).toBeVisible();
    await expect(page.getByRole('button', { name: 'Next item' })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Previous item' })).toHaveCount(0);

    await page.keyboard.press('ArrowDown');
    await expect(page.getByTestId('slide-0')).toBeVisible();
  });

  test('exposes accessible controls, toggle states, and seek slider keyboard shortcuts', async ({ page }) => {
    // Provide a mock video duration so VideoProgressBar renders
    await page.addInitScript(() => {
      Object.defineProperty(HTMLMediaElement.prototype, 'readyState', {
        configurable: true,
        get: () => 4
      });
      Object.defineProperty(HTMLMediaElement.prototype, 'duration', {
        configurable: true,
        get: () => 100
      });
      let _currentTime = 10;
      Object.defineProperty(HTMLMediaElement.prototype, 'currentTime', {
        configurable: true,
        get: () => _currentTime,
        set: (v: number) => { _currentTime = v; }
      });
    });

    await page.goto('/?mode=image');
    await page.getByAltText('Video 1').click();

    const dialog = page.getByRole('dialog', { name: 'Media player' });
    await expect(dialog.getByRole('button', { name: 'Close player' })).toBeVisible();

    // Reveal playback controls using keyboard-accessible toggle button
    const controlsToggle = dialog.getByRole('button', { name: 'Show playback controls' });
    await controlsToggle.focus();
    await page.keyboard.press('Enter');
    await expect(dialog.getByRole('button', { name: 'Hide playback controls' })).toHaveAttribute('aria-expanded', 'true');

    // Verify Mute and Play buttons have dynamic aria-label and aria-pressed
    const muteBtn = dialog.getByRole('button', { name: 'Mute video', exact: true });
    await expect(muteBtn).toHaveAttribute('aria-pressed', 'false');
    await muteBtn.click();
    const unmuteBtn = dialog.getByRole('button', { name: 'Unmute video', exact: true });
    await expect(unmuteBtn).toHaveAttribute('aria-pressed', 'true');

    const pauseBtn = dialog.getByRole('button', { name: 'Pause video', exact: true });
    await expect(pauseBtn).toHaveAttribute('aria-pressed', 'true');
    await pauseBtn.click();
    const playBtn = dialog.getByRole('button', { name: 'Play video', exact: true });
    await expect(playBtn).toHaveAttribute('aria-pressed', 'false');

    // Verify VideoProgressBar slider semantics and keyboard seeking
    const slider = dialog.getByRole('slider', { name: 'Seek video' });
    await expect(slider).toBeVisible();
    await expect(slider).toHaveAttribute('aria-valuenow', '0');
    await expect(slider).toHaveAttribute('aria-valuetext', '0:00 of 1:40');

    await slider.focus();
    await page.keyboard.press('ArrowRight');
    await expect(slider).toHaveAttribute('aria-valuenow', '5');
    await expect(slider).toHaveAttribute('aria-valuetext', '0:05 of 1:40');

    await page.keyboard.press('End');
    await expect(slider).toHaveAttribute('aria-valuenow', '100');
    await expect(slider).toHaveAttribute('aria-valuetext', '1:40 of 1:40');

    await page.keyboard.press('ArrowLeft');
    await expect(slider).toHaveAttribute('aria-valuenow', '95');
    await expect(slider).toHaveAttribute('aria-valuetext', '1:35 of 1:40');

    await page.keyboard.press('Home');
    await expect(slider).toHaveAttribute('aria-valuenow', '0');
    await expect(slider).toHaveAttribute('aria-valuetext', '0:00 of 1:40');
  });

  test('activates mute hint button with Space and Enter keys', async ({ page }) => {
    // Reject the first unmuted play() attempt so the muted autoplay fallback shows the mute hint
    await page.addInitScript(() => {
      let _muted = false;
      Object.defineProperty(HTMLMediaElement.prototype, 'muted', {
        configurable: true,
        get: () => _muted,
        set: (v: boolean) => { _muted = v; }
      });
      Object.defineProperty(HTMLMediaElement.prototype, 'play', {
        configurable: true,
        value: async function (this: HTMLMediaElement) {
          if (!this.muted) {
            return Promise.reject(new Error('Autoplay blocked'));
          }
          return Promise.resolve();
        }
      });
    });

    await page.goto('/?mode=image');
    await page.getByAltText('Video 1').click();

    const muteHint = page.getByRole('button', { name: '点击开声' });
    await expect(muteHint).toBeVisible();
    await muteHint.focus();
    await page.keyboard.press('Space');
    await expect(muteHint).not.toBeVisible();

    // Close and reopen to verify Enter key activation as well
    await page.keyboard.press('Escape');
    await page.getByAltText('Video 1').click();
    await expect(muteHint).toBeVisible();
    await muteHint.focus();
    await page.keyboard.press('Enter');
    await expect(muteHint).not.toBeVisible();
  });

  test('keeps Tab inside the player', async ({ page }) => {
    await page.goto('/?mode=image');
    await page.getByAltText('Video 1').click();
    const dialog = page.getByRole('dialog', { name: 'Media player' });
    await expect(dialog).toBeVisible();

    for (const key of [...Array<string>(6).fill('Tab'), ...Array<string>(6).fill('Shift+Tab')]) {
      await page.keyboard.press(key);
      expect(await dialog.evaluate((el) => el.contains(document.activeElement))).toBe(true);
    }
  });
});

import { expect } from '@playwright/test';
import { test } from './setup';
import { createAndLoginTestUser, loginAsAdmin, verifyAdminEmail } from './fixtures/testUser';
import * as routes from './routes';
import { TIMEOUTS } from './constants';

async function touchDrag(
  page: import('@playwright/test').Page,
  fromX: number,
  toX: number,
  y: number,
  whileDragging?: () => Promise<void>
) {
  const client = await page.context().newCDPSession(page);
  const steps = 6;

  await client.send('Input.dispatchTouchEvent', {
    type: 'touchStart',
    touchPoints: [{ x: fromX, y }]
  });

  for (let i = 1; i <= steps; i += 1) {
    const x = fromX + ((toX - fromX) * i) / steps;
    await client.send('Input.dispatchTouchEvent', {
      type: 'touchMove',
      touchPoints: [{ x, y }]
    });
    if (i === steps / 2) await whileDragging?.();
  }

  await client.send('Input.dispatchTouchEvent', {
    type: 'touchEnd',
    touchPoints: []
  });
}

test.describe('Mobile Navigation', () => {
  // A narrow mouse window has compact chrome. These cases exercise touch chrome.
  test.use({ hasTouch: true });
  test('hamburger menu toggles sidebar on mobile', async ({ page, chatPage }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();
    const roomPage = await chatPage.enterRoom('general');

    // Verify we're in the room (use locator from RoomPage)
    await expect(roomPage.messageInput).toBeVisible();

    // Resize to mobile viewport (below md breakpoint of 768px)
    await page.setViewportSize({ width: 375, height: 667 });

    // Browser/PWA content reaches the viewport bottom even when the device
    // reports a home-indicator safe area. Only the native host reserves it.
    const client = await page.context().newCDPSession(page);
    await client.send('Emulation.setSafeAreaInsetsOverride', {
      insets: { top: 0, left: 0, right: 0, bottom: 34 }
    });
    expect(
      await page.evaluate(() => {
        const probe = document.createElement('div');
        probe.style.paddingBottom = 'env(safe-area-inset-bottom, 0px)';
        document.body.appendChild(probe);
        const inset = getComputedStyle(probe).paddingBottom;
        probe.remove();
        return inset;
      })
    ).toBe('34px');

    // Hamburger menu should be visible in the app header (also proves layout settled)
    const hamburger = page.locator('button[title="Toggle sidebar"]');
    await expect(hamburger).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });

    // Sidebar should be closed after resizing to mobile
    const roomList = page.locator('.room-list');
    await expect(roomList).not.toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });

    // Click hamburger to open sidebar
    await hamburger.click();

    // Sidebar should now be visible
    await expect(roomList).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });

    for (const testId of ['mobile-sidebar-panel', 'server-sidebar', 'mobile-sidebar-backdrop']) {
      await expect
        .poll(() =>
          page.getByTestId(testId).evaluate((element) => ({
            top: element.getBoundingClientRect().top,
            bottom: element.getBoundingClientRect().bottom
          }))
        )
        .toEqual({ top: 56, bottom: 667 });
    }

    // Click hamburger again to close sidebar
    await hamburger.click();

    // Sidebar should be hidden again
    await expect(roomList).not.toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });
  });

  test('sidebar closes when navigating to a room on mobile', async ({ page, chatPage }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();

    // Create a second room so we can navigate between rooms
    const roomPage = await chatPage.enterRoom('general');
    await expect(roomPage.messageInput).toBeVisible();
    await chatPage.createRoom('second-room');

    // Resize to mobile viewport (below md breakpoint of 768px)
    await page.setViewportSize({ width: 375, height: 667 });

    // Open sidebar using hamburger menu
    const hamburger = page.locator('button[title="Toggle sidebar"]');
    await expect(hamburger).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });
    await hamburger.click();

    // Sidebar should now be visible
    const roomList = page.locator('.room-list');
    await expect(roomList).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });

    // Click on the second room to navigate
    await page.locator('.room-list').getByRole('link', { name: 'second-room' }).click();

    // After navigation, sidebar should automatically close on mobile
    await expect(roomList).not.toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });

    // The new room should be active (verify we navigated)
    await expect(roomPage.messageInput).toBeVisible();
  });

  test('sidebar closes on a leftward mobile swipe', async ({ page, chatPage }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();
    const roomPage = await chatPage.enterRoom('general');
    await expect(roomPage.messageInput).toBeVisible();

    await page.setViewportSize({ width: 375, height: 667 });

    const hamburger = page.locator('button[title="Toggle sidebar"]');
    const roomList = page.locator('.room-list');
    await expect(hamburger).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });
    await expect(roomList).not.toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });

    await hamburger.click();
    await expect(roomList).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });

    await touchDrag(page, 320, 20, 160);

    await expect(roomList).not.toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });
  });

  test('sidebar opens on a rightward mobile swipe from app content', async ({ page, chatPage }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();
    const roomPage = await chatPage.enterRoom('general');
    await expect(roomPage.messageInput).toBeVisible();

    await page.setViewportSize({ width: 375, height: 667 });

    const hamburger = page.locator('button[title="Toggle sidebar"]');
    const roomList = page.locator('.room-list');
    await expect(hamburger).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });
    await expect(roomList).not.toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });

    await touchDrag(page, 100, 320, 160);

    await expect(roomList).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });
  });

  test('a mobile thread takes the first swipe before the sidebar opens', async ({
    page,
    chatPage
  }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();
    const room = await chatPage.enterRoom('general');
    const message = await room.sendMessage('Thread swipe test');
    await message.openThread();
    await room.expectThreadPaneVisible();
    await page.setViewportSize({ width: 375, height: 667 });

    const roomList = page.locator('.room-list');
    // The app header sits outside the thread. Both surfaces must drag the same overlay.
    const pane = page.getByTestId('thread-pane');
    const assertThreadDragging = async () => {
      await expect.poll(async () => (await pane.boundingBox())?.x ?? 0).toBeGreaterThan(50);
      await expect(page.locator('[data-sidebar-dragging="true"]')).toHaveCount(0);
      await expect(page.getByTestId('mobile-sidebar-backdrop')).toHaveCSS('opacity', '0');
    };
    // Hold the real Svelte outro open so neither check depends on machine speed.
    async function dismissAndPauseExit(y: number) {
      await pane.evaluate((node) => {
        node.addEventListener(
          'outrostart',
          () => {
            requestAnimationFrame(() => {
              for (const animation of node.getAnimations()) {
                if (!(animation instanceof CSSTransition)) animation.pause();
              }
            });
          },
          { once: true }
        );
      });
      await touchDrag(page, 80, 320, y, assertThreadDragging);
      await room.expectThreadRouteClosed();
      await expect(pane).toHaveAttribute('inert');
      await expect
        .poll(() =>
          pane.evaluate((node) =>
            node.getAnimations().some((animation) => animation.playState === 'paused')
          )
        )
        .toBe(true);
      await expect(roomList).not.toBeVisible();
    }
    await dismissAndPauseExit(28);

    await page.goBack();
    await room.expectThreadPaneVisible();
    await expect(pane).not.toHaveAttribute('inert');
    await expect.poll(async () => (await pane.boundingBox())?.x).toBe(0);
    await dismissAndPauseExit(200);

    await touchDrag(page, 80, 320, 200);
    await expect(roomList).toBeVisible();
    await pane.evaluate((node) => node.getAnimations().forEach((animation) => animation.finish()));
    await expect(pane).toHaveCount(0);
  });

  test('the drawer owns presses, focus and Escape above an open thread', async ({
    page,
    chatPage
  }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();
    const room = await chatPage.enterRoom('general');
    const link = chatPage.getRoomLink('general');
    await expect.poll(() => link.evaluate((node) => node.clientHeight)).toBeGreaterThanOrEqual(48);
    const message = await room.sendMessage('Drawer over thread');
    await message.openThread();
    await room.expectThreadPaneVisible();
    const threadURL = page.url();
    await page.setViewportSize({ width: 390, height: 650 });
    const toggle = page.getByTitle('Toggle sidebar', { exact: true });
    await toggle.tap();
    await expect(toggle).toHaveAttribute('aria-expanded', 'true');
    const pane = page.getByTestId('thread-pane');
    const back = pane.locator('button').first();
    await back.focus();
    await expect(back).not.toBeFocused();
    await link.scrollIntoViewIfNeeded();
    await expect.poll(() => link.evaluate((node) => node.clientHeight)).toBeGreaterThanOrEqual(48);
    await expect
      .poll(() =>
        page.getByTestId('server-sidebar').evaluate((node) => node.getBoundingClientRect().x)
      )
      .toBe(68);
    const box = (await link.boundingBox())!;
    const client = await page.context().newCDPSession(page);
    await client.send('Input.dispatchTouchEvent', {
      type: 'touchStart',
      touchPoints: [{ x: box.x + 60, y: box.y + 24 }]
    });
    await client.send('Input.dispatchTouchEvent', { type: 'touchCancel', touchPoints: [] });
    await page.keyboard.press('Escape');
    await expect(toggle).toHaveAttribute('aria-expanded', 'false');
    await expect(toggle).toBeFocused();
    await expect(page).toHaveURL(threadURL);
    await expect(pane).toBeInViewport();
    await page.keyboard.press('Escape');
    await room.expectThreadRouteClosed();
    await toggle.tap();
    await expect(pane).toHaveCount(0);
    const input = room.messageInput;
    await input.focus();
    await expect(input).not.toBeFocused();
  });

  test('choosing the current room from the drawer dismisses Members', async ({
    page,
    chatPage
  }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();
    const room = await chatPage.enterRoom('general');
    await page.setViewportSize({ width: 390, height: 650 });
    await room.openMembersPanel();
    const extras = page.getByTestId('room-sidebar-mobile-pane');
    await expect(extras).toBeVisible();
    await touchDrag(page, 80, 320, 200);
    await chatPage.getRoomLink('general').tap();
    await expect(page.getByTestId('server-sidebar')).not.toBeInViewport();
    await expect(extras).not.toBeVisible();
  });

  test('sidebar ignores mouse drags in the narrow layout', async ({ page, chatPage }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();
    const roomPage = await chatPage.enterRoom('general');
    await expect(roomPage.messageInput).toBeVisible();

    await page.setViewportSize({ width: 375, height: 667 });

    const hamburger = page.locator('button[title="Toggle sidebar"]');
    const roomList = page.locator('.room-list');
    await expect(hamburger).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });
    await hamburger.click();
    await expect(roomList).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });

    await page.mouse.move(320, 160);
    await page.mouse.down();
    await page.mouse.move(20, 160, { steps: 6 });
    await page.mouse.up();

    await expect(roomList).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });
    await hamburger.click();
    await expect(roomList).not.toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });

    await page.mouse.move(100, 160);
    await page.mouse.down();
    await page.mouse.move(320, 160, { steps: 6 });
    await page.mouse.up();

    await expect(roomList).not.toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });
  });

  test('sidebar is visible by default on desktop', async ({ page, chatPage }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();
    const roomPage = await chatPage.enterRoom('general');

    // Verify we're in the room first
    await expect(roomPage.messageInput).toBeVisible();

    // Ensure desktop viewport (above md breakpoint)
    await page.setViewportSize({ width: 1280, height: 720 });

    // Both sidebar and content should be visible on desktop (also proves layout settled)
    const roomList = page.locator('.room-list');
    await expect(roomList).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });
    await expect(roomPage.messageInput).toBeVisible();
  });

  test('sidebar reappears when resizing back to desktop', async ({ page, chatPage }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();
    const roomPage = await chatPage.enterRoom('general');
    await expect(roomPage.messageInput).toBeVisible();

    const roomList = page.locator('.room-list');

    // Start at desktop — sidebar visible
    await page.setViewportSize({ width: 1280, height: 720 });
    await expect(roomList).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });

    // Shrink to mobile — sidebar hidden
    await page.setViewportSize({ width: 375, height: 667 });
    await expect(roomList).not.toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });

    // Grow back to desktop — sidebar should reappear
    await page.setViewportSize({ width: 1280, height: 720 });
    await expect(roomList).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });
  });

  test('manually closed sidebar stays closed after resize round-trip', async ({
    page,
    chatPage
  }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();
    const roomPage = await chatPage.enterRoom('general');
    await expect(roomPage.messageInput).toBeVisible();

    const roomList = page.locator('.room-list');
    const hamburger = page.locator('button[title="Toggle sidebar"]');

    // Start at desktop — sidebar visible
    await page.setViewportSize({ width: 1280, height: 720 });
    await expect(roomList).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });

    // Manually close sidebar on desktop
    await hamburger.click();
    await expect(roomList).not.toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });

    // Shrink to mobile and back to desktop
    await page.setViewportSize({ width: 375, height: 667 });
    await page.setViewportSize({ width: 1280, height: 720 });

    // Sidebar should still be closed — user preference sticks
    await expect(roomList).not.toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });

    // Manually reopen on desktop
    await hamburger.click();
    await expect(roomList).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });
  });

  test('subtitle is hidden on mobile, visible on desktop', async ({ page, chatPage }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();

    // Threads retains a subtitle; the compact notification header does not.
    await page.goto(routes.threads);
    await page.waitForURL(routes.threads);

    // Ensure desktop viewport first
    await page.setViewportSize({ width: 1280, height: 720 });

    // Subtitle should be visible on desktop
    const subtitle = page.getByText('New activity in your threads', { exact: true });
    await expect(subtitle).toBeVisible();

    // Resize to mobile
    await page.setViewportSize({ width: 375, height: 667 });

    // Subtitle should be hidden on mobile
    await expect(subtitle).not.toBeVisible();

    // Title should still be visible
    await expect(page.getByRole('heading', { name: 'Threads', exact: true })).toBeVisible();
  });

  test('room header omits redundant server name on mobile', async ({ page, chatPage }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();
    await chatPage.enterRoom('general');

    const serverName = await chatPage.getServerName();

    await page.setViewportSize({ width: 375, height: 667 });

    const roomHeading = chatPage.getRoomHeader('general');
    await expect(roomHeading).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });

    const roomHeader = roomHeading.locator(
      'xpath=ancestor::div[contains(concat(" ", normalize-space(@class), " "), " border-b ")][1]'
    );
    await expect(roomHeader).not.toContainText(serverName);
  });

  test('hamburger menu works on admin pages', async ({ page }) => {
    // Login as admin (the bootstrap admin user)
    const adminUser = await loginAsAdmin(page);
    // Verify admin email to get config-based admin access
    await verifyAdminEmail(page, adminUser.id!);

    // Navigate to admin page and wait for it to load
    await page.goto(routes.serverAdminGeneral);
    await page.waitForURL(routes.serverAdminGeneral);

    // Wait for the page content to load (General heading visible)
    await expect(page.getByRole('heading', { name: 'General', level: 1 })).toBeVisible({
      timeout: TIMEOUTS.COMPLEX_OPERATION
    });

    // Resize to mobile viewport
    await page.setViewportSize({ width: 375, height: 667 });

    // Hamburger should be visible (also proves layout settled after resize)
    const hamburger = page.locator('button[title="Toggle sidebar"]');
    await expect(hamburger).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });

    // Sidebar should be closed after resizing to mobile
    const generalLink = page.locator('nav').getByRole('link', { name: 'General', exact: true });
    await expect(generalLink).not.toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });

    // Click hamburger to open sidebar
    await hamburger.click();

    // Dedicated admin sidebar should now be visible.
    await expect(page.getByRole('link', { name: 'Back to server' })).toBeVisible({
      timeout: TIMEOUTS.UI_STANDARD
    });
    await expect(generalLink).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });

    // Click hamburger to close sidebar again
    await hamburger.click();

    // Sidebar should be hidden
    await expect(generalLink).not.toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });
  });
});

test('a narrow mouse window focuses the composer after drawer navigation', async ({
  page,
  chatPage
}) => {
  await createAndLoginTestUser(page);
  await chatPage.goto();
  const room = await chatPage.enterRoom('general');
  await chatPage.createRoom('mouse-navigation');
  await page.setViewportSize({ width: 390, height: 650 });
  const toggle = page.getByTitle('Toggle sidebar', { exact: true });
  await toggle.click();
  await chatPage.getRoomLink('general').click();
  await expect(toggle).toHaveAttribute('aria-expanded', 'false');
  await expect(room.messageInput).toBeFocused();
});

import { test, expect } from './setup';
import type { Locator } from '@playwright/test';
import { Code, ConnectError } from '@connectrpc/connect';
import { createAndLoginTestUser } from './fixtures/testUser';
import {
  startSecondServer,
  stopSecondServer,
  createUserOnRemote,
  connectRemoteInstance,
  getViewerOnRemote,
  getRoomOnRemote,
  postMessageOnRemote
} from './fixtures/multiServer';
import type { ServerInfo } from './fixtures/server';
import { TIMEOUTS } from './constants';
import * as routes from './routes';

test.describe('Server Directory (sidebar entry point)', () => {
  test('server order syncs live between tabs without changing navigation', async ({
    page,
    context
  }) => {
    await context.route('http://order-*.localhost/**', (route) => route.abort());
    await createAndLoginTestUser(page);
    // Unload the app before seeding storage so catalogue writes cannot race it.
    await page.goto('/readyz');
    await page.evaluate(() => {
      const servers = JSON.parse(localStorage.getItem('chatto:instances') ?? '[]');
      for (const id of ['order-a', 'order-b']) {
        servers.push({
          id,
          url: `http://${id}.localhost`,
          name: id,
          iconUrl: null,
          addedAt: Date.now()
        });
      }
      localStorage.setItem('chatto:instances', JSON.stringify(servers));
      localStorage.removeItem('chatto:serverGutterOrder');
    });
    await page.goto('/chat/servers');
    const other = await context.newPage();
    await other.goto('/chat/servers');
    const icons = (tab: typeof page) => tab.getByTestId('server-list').getByTestId('server-icon');
    const hrefs = (tab: typeof page) =>
      icons(tab).evaluateAll((links) => links.map((link) => link.getAttribute('href')));
    const initial = ['/chat/-', '/chat/order-a.localhost', '/chat/order-b.localhost'];
    await expect.poll(() => hrefs(page)).toEqual(initial);
    await expect.poll(() => hrefs(other)).toEqual(initial);
    await expect(page.getByTestId('server-home')).toHaveCount(0);
    const firstURL = page.url();
    const otherURL = other.url();

    await icons(page).first().focus();
    await icons(page).first().press('Shift+F10');
    await page.getByTestId('move-server-down').click();
    const moved = ['/chat/order-a.localhost', '/chat/-', '/chat/order-b.localhost'];
    await expect.poll(() => hrefs(page)).toEqual(moved);
    await expect.poll(() => hrefs(other)).toEqual(moved);
    await page.reload();
    await expect.poll(() => hrefs(page)).toEqual(moved);

    await icons(other).nth(1).focus();
    await icons(other).nth(1).press('Shift+F10');
    await other.getByTestId('move-server-up').click();
    await expect.poll(() => hrefs(page)).toEqual(initial);
    await expect.poll(() => hrefs(other)).toEqual(initial);
    expect(page.url()).toBe(firstURL);
    expect(other.url()).toBe(otherURL);
    await other.close();

    // Removing a registration clears its position even if it is added again later.
    await icons(page).nth(1).focus();
    await icons(page).nth(1).press('Shift+F10');
    await page.getByRole('menuitem', { name: 'Remove server' }).click();
    await page.getByRole('button', { name: 'Remove Server' }).click();
    await expect.poll(() => hrefs(page)).toEqual(['/chat/-', '/chat/order-b.localhost']);
    await page.goto('/readyz');
    await page.evaluate(() => {
      const servers = JSON.parse(localStorage.getItem('chatto:instances') ?? '[]');
      servers.push({
        id: 'order-a',
        url: 'http://order-a.localhost',
        name: 'order-a',
        iconUrl: null,
        addedAt: Date.now()
      });
      localStorage.setItem('chatto:instances', JSON.stringify(servers));
    });
    await page.goto('/chat/servers');
    await expect
      .poll(() => hrefs(page))
      .toEqual(['/chat/-', '/chat/order-b.localhost', '/chat/order-a.localhost']);
  });

  test('sidebar "+" opens the shared directory page and Back returns to chat', async ({
    page,
    chatPage
  }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();
    const chatURL = page.url();

    await page.getByTitle('Add Server').click();
    await expect(page).toHaveURL(/\/chat\/servers$/);
    await expect(page.getByRole('heading', { name: 'Server Directory' })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Connect by address' })).toBeVisible();
    await expect(page.getByRole('dialog')).toHaveCount(0);

    await page.goBack();
    await expect(page).toHaveURL(chatURL);
  });

  test('the Server Directory route shows the directory as a page', async ({ page }) => {
    await createAndLoginTestUser(page);
    await page.goto('/chat/servers');

    await expect(page.getByRole('heading', { name: 'Server Directory' })).toBeVisible({
      timeout: TIMEOUTS.UI_FAST
    });
    await expect(page.getByRole('button', { name: 'Connect by address' })).toBeVisible();
    await expect(page.getByRole('dialog')).toHaveCount(0);
  });
});

/** Index of the drag shadow among the gutter entries, or -1 outside a drag. */
const shadowIndex = (zone: Locator) =>
  zone.evaluate((node) =>
    [...node.children].findIndex((child) => child.hasAttribute('data-is-dnd-shadow-item-hint'))
  );

/**
 * Gutter entries slide into place. Measure positions only after they stop.
 * Check the entries alone: icons inside them can run endless animations.
 */
const animationsSettled = async (zone: Locator) =>
  expect
    .poll(() =>
      zone.evaluate((node) => [...node.children].some((entry) => entry.getAnimations().length))
    )
    .toBe(false);

test.describe('Server gutter on hybrid-input devices', () => {
  test.use({ hasTouch: true, viewport: { width: 1280, height: 720 } });

  test.beforeEach(async ({ page, context }) => {
    // Chromium touch emulation reports a touch-only device. Model an attached
    // mouse while retaining real browser touch input for taps and scrolling.
    await context.addInitScript(() => {
      const matchMedia = window.matchMedia.bind(window);
      window.matchMedia = (query) => {
        const result = matchMedia(query);
        if (query === '(any-pointer: coarse) and (any-hover: none)') {
          Object.defineProperty(result, 'matches', { value: false });
        }
        return result;
      };
    });
    await context.route('http://order-*.localhost/**', (route) => route.abort());
    await createAndLoginTestUser(page);
    // Unload the app before seeding storage so catalogue writes cannot race it.
    await page.goto('/readyz');
    await page.evaluate(() => {
      const servers = JSON.parse(localStorage.getItem('chatto:instances') ?? '[]');
      for (let i = 0; i < 20; i += 1) {
        const id = `order-${i}.localhost`;
        servers.push({
          id,
          url: `http://${id}`,
          name: id,
          iconUrl: null,
          addedAt: Date.now()
        });
      }
      localStorage.setItem('chatto:instances', JSON.stringify(servers));
      localStorage.removeItem('chatto:serverGutterOrder');
    });
    await page.goto('/chat/servers');
    await expect(page.getByTestId('server-list')).toHaveAttribute('data-server-drag-ready', 'true');
  });

  test('touch taps navigate with mouse dragging enabled', async ({ page }) => {
    await page.getByTestId('server-list').getByTestId('server-icon').nth(1).tap();
    await expect(page).toHaveURL(/\/chat\/order-0\.localhost/);
  });

  test('touch swipes from an icon scroll without reordering', async ({ page }) => {
    const zone = page.getByTestId('server-list');
    const icon = zone.getByTestId('server-icon').nth(4);
    const box = await icon.boundingBox();
    expect(box).not.toBeNull();
    const x = box!.x + box!.width / 2;
    const y = box!.y + box!.height / 2;
    const client = await page.context().newCDPSession(page);
    await client.send('Input.dispatchTouchEvent', {
      type: 'touchStart',
      touchPoints: [{ x, y }]
    });
    for (let step = 1; step <= 6; step += 1) {
      await client.send('Input.dispatchTouchEvent', {
        type: 'touchMove',
        touchPoints: [{ x, y: y - step * 24 }]
      });
    }
    await client.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
    await expect
      .poll(() =>
        zone.evaluate((element) => {
          for (let parent = element.parentElement; parent; parent = parent.parentElement) {
            if (parent.scrollHeight > parent.clientHeight && parent.scrollTop > 0) {
              return parent.scrollTop;
            }
          }
          return 0;
        })
      )
      .toBeGreaterThan(0);
    expect(await page.evaluate(() => localStorage.getItem('chatto:serverGutterOrder'))).toBeNull();
    await expect(zone.getByTestId('server-icon').first()).toHaveAttribute('href', '/chat/-');
  });

  test('touch long presses use the menu and mouse drags still reorder', async ({ page }) => {
    const pageErrors: string[] = [];
    page.on('pageerror', (error) => pageErrors.push(error.message));
    const zone = page.getByTestId('server-list');
    const icons = zone.getByTestId('server-icon');
    const initialURL = page.url();
    const originId = await page.evaluate(() => {
      const servers: { id: string; url: string }[] = JSON.parse(
        localStorage.getItem('chatto:instances') ?? '[]'
      );
      return servers.find((server) => new URL(server.url).origin === location.origin)?.id;
    });
    expect(originId).toBeTruthy();
    const box = await icons.first().boundingBox();
    expect(box).not.toBeNull();
    const client = await page.context().newCDPSession(page);
    await client.send('Input.dispatchTouchEvent', {
      type: 'touchStart',
      touchPoints: [{ x: box!.x + box!.width / 2, y: box!.y + box!.height / 2 }]
    });
    await expect(page.getByTestId('move-server-down')).toBeVisible();
    await client.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
    await page.getByTestId('move-server-down').tap();
    const savedOrder = () =>
      page.evaluate(() => JSON.parse(localStorage.getItem('chatto:serverGutterOrder') ?? '[]'));
    await expect
      .poll(async () => (await savedOrder()).slice(0, 2))
      .toEqual(['order-0.localhost', originId]);

    // A completed mouse drag moves the origin back above the first remote.
    await animationsSettled(zone);
    const origin = await icons.nth(1).boundingBox();
    const remote = await icons.first().boundingBox();
    expect(origin).not.toBeNull();
    expect(remote).not.toBeNull();
    const x = origin!.x + origin!.width / 2;
    await page.mouse.move(x, origin!.y + origin!.height / 2);
    await page.mouse.down();
    await page.mouse.move(x, remote!.y + remote!.height / 2, { steps: 6 });
    await expect(page.locator('#dnd-action-dragged-el')).toBeVisible();
    await expect(zone.locator('[data-is-dnd-shadow-item-hint]')).toHaveCount(1);
    await expect.poll(() => shadowIndex(zone)).toBe(0);
    await page.mouse.up();
    await expect
      .poll(async () => (await savedOrder()).slice(0, 2))
      .toEqual([originId, 'order-0.localhost']);
    expect(page.url()).toBe(initialURL);
    expect(pageErrors).toEqual([]);
  });

  test('repeated mouse drags keep every icon and save the displayed order', async ({ page }) => {
    const pageErrors: string[] = [];
    page.on('pageerror', (error) => pageErrors.push(error.message));
    const zone = page.getByTestId('server-list');
    const icons = zone.getByTestId('server-icon');
    const hrefs = () =>
      icons.evaluateAll((links) => links.map((link) => link.getAttribute('href')));
    const initialOrder = await hrefs();
    const initialURL = page.url();
    expect(initialOrder).toHaveLength(21);
    const movedOrder = [...initialOrder];
    [movedOrder[0], movedOrder[1]] = [movedOrder[1], movedOrder[0]];

    // Reuse the rendered positions after each drop, as a user does. A stale
    // item-to-DOM index map can select a different server on the next drag.
    for (let move = 0; move < 5; move += 1) {
      const sourceIndex = move % 2 === 0 ? 0 : 1;
      const targetIndex = sourceIndex === 0 ? 1 : 0;
      await animationsSettled(zone);
      const source = await icons.nth(sourceIndex).boundingBox();
      expect(source).not.toBeNull();
      const x = source!.x + source!.width / 2;
      const y = source!.y + source!.height / 2;
      await page.mouse.move(x, y);
      await page.mouse.down();
      await page.mouse.move(x + 8, y, { steps: 2 });
      await expect(page.locator('#dnd-action-dragged-el')).toBeVisible();
      await expect(zone.locator('[data-is-dnd-shadow-item-hint]')).toHaveCount(1);

      // Also exercise leaving and re-entering the gutter during a drag.
      if (move === 2) {
        await page.mouse.move(x + 160, y, { steps: 6 });
        await expect(icons).toHaveCount(initialOrder.length);
        await expect(zone.locator('[data-is-dnd-shadow-item-hint]')).toHaveCount(1);
        await page.mouse.move(x, y, { steps: 6 });
      }
      const target = await icons.nth(targetIndex).boundingBox();
      expect(target).not.toBeNull();
      await page.mouse.move(x, target!.y + target!.height / 2, { steps: 6 });
      // Icons animate into place. Drop after the gap reaches the target, as a user does.
      await expect.poll(() => shadowIndex(zone)).toBe(targetIndex);
      await page.mouse.up();
      await expect(page.locator('#dnd-action-dragged-el')).toHaveCount(0);
      await expect(zone.locator('[data-is-dnd-shadow-item-hint]')).toHaveCount(0);
      await expect.poll(hrefs).toEqual(move % 2 === 0 ? movedOrder : initialOrder);
      expect(page.url()).toBe(initialURL);
      expect(pageErrors).toEqual([]);
    }

    const savedHrefs = await page.evaluate(() => {
      const saved: string[] = JSON.parse(localStorage.getItem('chatto:serverGutterOrder') ?? '[]');
      const servers: { id: string; url: string }[] = JSON.parse(
        localStorage.getItem('chatto:instances') ?? '[]'
      );
      const originId = servers.find((server) => new URL(server.url).origin === location.origin)?.id;
      return saved.map((id) => (id === originId ? '/chat/-' : `/chat/${id}`));
    });
    expect(savedHrefs).toEqual(movedOrder);
    await page.reload();
    await expect.poll(hrefs).toEqual(movedOrder);
    expect(page.url()).toBe(initialURL);
    expect(pageErrors).toEqual([]);
  });
});

test.describe('Leave Server', () => {
  let remoteServer: ServerInfo | undefined;

  test.beforeEach(async ({}, testInfo) => {
    remoteServer = await startSecondServer(testInfo);
  });

  test.afterEach(async ({}, testInfo) => {
    if (remoteServer) {
      await stopSecondServer(remoteServer, testInfo);
    }
  });

  function remoteBaseURL(server: ServerInfo): string {
    return server.baseURL.replace('localhost', '127.0.0.1');
  }

  test('Leave Server icon is hidden on remote instances', async ({ page, chatPage }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();

    const baseURL = remoteBaseURL(remoteServer!);
    const remoteHostname = new URL(baseURL).hostname;
    const remoteUser = await createUserOnRemote(baseURL, 'remoteuser-hidden', 'password123');
    await connectRemoteInstance(page, { ...remoteServer, baseURL }, remoteUser.userId);

    // The remote should have been added to the sidebar.
    const remoteSidebarIcon = page
      .locator(`[data-testid="server-icon"][href*="${remoteHostname}"]`)
      .first();
    await expect(remoteSidebarIcon).toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });

    // Navigate into the remote server.
    await remoteSidebarIcon.click();
    await page.waitForURL(new RegExp(`/chat/${remoteHostname.replace(/\./g, '\\.')}`));

    // The leave-server affordance was removed from the server header.
    await expect(page.getByTitle('Leave server')).not.toBeVisible();
  });

  test('can sign out of only the selected remote server', async ({ page, chatPage }) => {
    const pageErrors: string[] = [];
    page.on('pageerror', (error) => pageErrors.push(error.message));
    await createAndLoginTestUser(page);
    await chatPage.goto();

    const baseURL = remoteBaseURL(remoteServer!);
    const remoteHostname = new URL(baseURL).hostname;
    const remoteUser = await createUserOnRemote(baseURL, 'remoteuser-signout', 'password123');
    await connectRemoteInstance(page, { ...remoteServer!, baseURL }, remoteUser.userId);

    await page.waitForURL(new RegExp(`/chat/${remoteHostname.replace(/\./g, '\\.')}`));
    const previousToken = await page.evaluate((url) => {
      const servers = JSON.parse(localStorage.getItem('chatto:instances') ?? '[]') as Array<{
        id: string;
        url: string;
      }>;
      const server = servers.find((entry) => entry.url === url);
      if (!server) return null;
      const authentication = JSON.parse(
        localStorage.getItem(`chatto:i:${server.id}:authentication`) ?? 'null'
      ) as { token?: string } | null;
      return authentication?.token ?? null;
    }, baseURL);
    expect(previousToken).toBeTruthy();
    const remoteSidebarIcon = page
      .locator(`[data-testid="server-icon"][href*="${remoteHostname}"]`)
      .first();
    await remoteSidebarIcon.click({ button: 'right' });
    await page.getByRole('menuitem', { name: 'Sign out of server' }).click();
    await page
      .getByRole('dialog')
      .getByRole('button', { name: 'Sign out of server', exact: true })
      .click();

    await expect(page).toHaveURL(new RegExp(`/chat/${remoteHostname.replace(/\./g, '\\.')}(/|$)`));
    await expect(page.getByTestId('server-signed-out')).toBeVisible();
    await expect(remoteSidebarIcon).toHaveAttribute('title', /needs sign-in/, {
      timeout: TIMEOUTS.UI_STANDARD
    });
    try {
      await getViewerOnRemote(baseURL, previousToken!);
      throw new Error('signed-out remote bearer token remained valid');
    } catch (error) {
      expect(ConnectError.from(error).code).toBe(Code.Unauthenticated);
    }

    // A completed sign-out must replace its confirmation history entry.
    await page.goBack();
    await expect(page.getByTestId('server-signed-out')).toBeVisible();
    await expect(page.getByRole('dialog')).toHaveCount(0);
    await page.goForward();
    await expect(page.getByTestId('server-signed-out')).toBeVisible();
    await expect(page.getByRole('dialog')).toHaveCount(0);

    let openedPopups = 0;
    page.on('popup', () => openedPopups++);
    // Selecting the signed-out icon opens the server without starting sign-in.
    await remoteSidebarIcon.click();
    await page.waitForURL(new RegExp(`/chat/${remoteHostname.replace(/\./g, '\\.')}`));
    const signedOutView = page.getByTestId('server-signed-out');
    await expect(signedOutView).toBeVisible();
    await expect(page.getByRole('menuitem', { name: 'Log in to server' })).toHaveCount(0);
    expect(openedPopups).toBe(0);
    const popupPromise = page.waitForEvent('popup');
    await signedOutView.getByRole('button', { name: 'Continue on server' }).click();
    const popup = await popupPromise;
    expect(openedPopups).toBe(1);
    await popup.close();
    await expect(page.locator('a[href$="/settings"]')).toBeVisible();
    expect(pageErrors).toEqual([]);
  });

  test('keeps a remote server live after signing out of the origin', async ({ page, chatPage }) => {
    const pageErrors: string[] = [];
    page.on('pageerror', (error) => pageErrors.push(error.message));

    await createAndLoginTestUser(page);
    await chatPage.goto();

    const baseURL = remoteBaseURL(remoteServer!);
    const remoteHostname = new URL(baseURL).hostname;
    const remoteViewer = await createUserOnRemote(
      baseURL,
      'remote-after-origin-signout',
      'password123'
    );
    const remoteSender = await createUserOnRemote(
      baseURL,
      'remote-after-origin-sender',
      'password123'
    );
    const generalRoomId = await getRoomOnRemote(baseURL, remoteViewer.token, 'general');
    await connectRemoteInstance(page, { ...remoteServer!, baseURL }, remoteViewer.userId);

    await page.goto(routes.serverOverview);
    await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible();
    await page.locator('[data-testid="server-icon"][href$="/chat/-"]').click({ button: 'right' });
    await page.getByRole('menuitem', { name: 'Sign out of server' }).click();
    await page
      .getByRole('dialog')
      .getByRole('button', { name: 'Sign out of server', exact: true })
      .click();

    const remoteHostnameEsc = remoteHostname.replace(/\./g, '\\.');
    await page.waitForURL(routes.login);
    await expect(page.getByRole('heading', { name: 'Sign In' })).toBeVisible();
    await page.locator(`[data-testid="server-icon"][href*="${remoteHostname}"]`).first().click();
    await page.waitForURL(new RegExp(`/chat/${remoteHostnameEsc}(/|$)`), {
      timeout: TIMEOUTS.COMPLEX_OPERATION
    });
    await chatPage.enterRoom('general');

    const liveMessage = 'remote delivery after origin sign-out';
    await postMessageOnRemote(baseURL, remoteSender.token, generalRoomId, liveMessage);
    await expect(page.getByText(liveMessage, { exact: true })).toBeVisible({
      timeout: TIMEOUTS.REALTIME_EVENT
    });
    expect(pageErrors).toEqual([]);
  });

  test('can remove the selected remote server when it is unreachable', async ({
    page,
    chatPage
  }, testInfo) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();

    const baseURL = remoteBaseURL(remoteServer!);
    const remoteHostname = new URL(baseURL).hostname;
    const remoteUser = await createUserOnRemote(baseURL, 'remoteuser-dead', 'password123');
    await connectRemoteInstance(page, { ...remoteServer!, baseURL }, remoteUser.userId);

    await page.waitForURL(new RegExp(`/chat/${remoteHostname.replace(/\./g, '\\.')}`));
    await stopSecondServer(remoteServer!, testInfo);
    remoteServer = undefined;

    const remoteSidebarIcon = page
      .locator(`[data-testid="server-icon"][href*="${remoteHostname}"]`)
      .first();
    await remoteSidebarIcon.click({ button: 'right' });
    await page.getByRole('menuitem', { name: 'Remove server' }).click();
    await expect(page.getByRole('dialog')).toBeVisible({ timeout: TIMEOUTS.UI_FAST });
    await page.getByRole('button', { name: 'Remove Server' }).click();

    await expect(page).toHaveURL(/\/chat\/-/);
    await expect(
      page.locator(`[data-testid="server-icon"][href*="${remoteHostname}"]`)
    ).not.toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });
    await expect(page.locator('a[href$="/settings"]')).toBeVisible();
  });
});

test.describe('Origin Server', () => {
  test('Leave Server icon is hidden on the origin instance', async ({ page, chatPage }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();

    // On origin: the leave-server affordance should not be present.
    await expect(page.getByTitle('Leave server')).not.toBeVisible();
    await page.locator('[data-testid="server-icon"][href$="/chat/-"]').click({ button: 'right' });
    await expect(page.getByRole('menuitem', { name: 'Sign out of server' })).toBeVisible();
    await expect(page.getByRole('menuitem', { name: 'Remove server' })).toHaveCount(0);
  });
});

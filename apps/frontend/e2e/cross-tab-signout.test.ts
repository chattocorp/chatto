import { test, expect } from './setup';
import type { Page } from '@playwright/test';
import * as routes from './routes';
import { TIMEOUTS } from './constants';
import { browserAuthenticationHeaders } from './fixtures/csrf';

/**
 * Navigate to a route and wait for the client-side app to be fully hydrated.
 * The WebSocket connection console log proves the full client-side app is initialized.
 */
async function gotoAndWaitForHydration(page: Page, url: string): Promise<void> {
  const wsConnected = page.waitForEvent('console', {
    predicate: (msg) => /\[ws:.*] Connected/.test(msg.text()),
    timeout: TIMEOUTS.COMPLEX_OPERATION
  });

  await page.goto(url);

  // Wait for the WebSocket to connect, which proves the client-side app is running
  await wsConnected;

  await page.locator('body').waitFor({ state: 'visible' });
}

async function expectLoggedOutRedirect(page: Page): Promise<void> {
  await expect(page).toHaveURL(
    (url) => url.pathname === routes.root || url.pathname === routes.login,
    { timeout: TIMEOUTS.REALTIME_EVENT }
  );
}

async function logoutViaFetch(page: Page, options: { allSessions?: boolean } = {}): Promise<void> {
  const response = await page.context().request.post('/auth/browser/logout', {
    headers: await browserAuthenticationHeaders(page),
    data: options
  });

  expect(response.ok()).toBe(true);
}

test.describe('Cross-Tab Sign-Out', () => {
  test('server-side: global logout disconnects another browser via a close frame', async ({
    browser,
    serverURL,
    authPage
  }) => {
    const timestamp = Date.now();
    const testLogin = `crosstab${timestamp}`;
    const testPassword = 'testpassword123';

    // Create user and login in tab 1
    await authPage.createUserViaApi(testLogin, testPassword);
    await authPage.login(testLogin, testPassword);
    await authPage.expectLoggedIn();

    // Get the session cookie from tab 1
    const cookies = await authPage.page.context().cookies();
    const sessionCookie = cookies.find((c) => c.name.startsWith('chatto_auth_'));
    expect(sessionCookie).toBeDefined();

    // Create a second browser context with the same session cookie
    const context2 = await browser!.newContext({
      baseURL: serverURL,
      viewport: { width: 1280, height: 720 }
    });
    await context2.addCookies([sessionCookie!]);
    const page2 = await context2.newPage();

    try {
      // Navigate page2 to the home server and wait for full hydration.
      await gotoAndWaitForHydration(page2, routes.chat);

      // Verify page2 is authenticated and on the chat page
      await expect(page2).toHaveURL(routes.patterns.chatRedirect);

      // Set up a listener for the session terminated console log before triggering logout
      const sessionTerminatedLog = page2.waitForEvent('console', {
        predicate: (msg) => msg.text().includes('Session terminated by server'),
        timeout: TIMEOUTS.REALTIME_EVENT
      });

      // Global logout sends a user-wide close frame. Plain logout uses local tab notification.
      await logoutViaFetch(authPage.page, { allSessions: true });

      // Wait for the session terminated event to be received
      await sessionTerminatedLog;

      // Tab 2 should leave the authenticated chat surface.
      await expectLoggedOutRedirect(page2);
    } finally {
      await context2.close();
    }
  });

  test('BroadcastChannel: logout in one tab notifies another tab in same browser', async ({
    page,
    authPage
  }) => {
    const timestamp = Date.now();
    const testLogin = `bcasttab${timestamp}`;
    const testPassword = 'testpassword123';

    // Create user and login in tab 1
    await authPage.createUserViaApi(testLogin, testPassword);
    await authPage.login(testLogin, testPassword);
    await authPage.expectLoggedIn();

    // Open a second page in the SAME browser context (shared cookies + BroadcastChannel)
    const page2 = await page.context().newPage();

    try {
      // Navigate page2 to chat and wait for full hydration
      await gotoAndWaitForHydration(page2, routes.chat);
      await expect(page2).toHaveURL(routes.patterns.chatRedirect);

      // Notify other tabs before the logout request invalidates this page's
      // session and the app may redirect it away.
      await page.evaluate(() => {
        const ch = new BroadcastChannel('chatto-session');
        ch.postMessage({ type: 'logout' });
        ch.close();
      });
      await logoutViaFetch(page);

      // Tab 2 should receive the BroadcastChannel message and leave the
      // authenticated chat surface.
      await expectLoggedOutRedirect(page2);
    } finally {
      await page2.close();
    }
  });
});

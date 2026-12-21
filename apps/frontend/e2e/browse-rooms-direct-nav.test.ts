import { expect } from '@playwright/test';
import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
import { test } from './setup';
import { withBootstrapAdminRequest } from './fixtures/adminRequest';
import { connectPost, getDefaultRoomGroupIdViaConnect } from './fixtures/connectHelpers';
import { createAndLoginTestUser } from './fixtures/testUser';
import * as routes from './routes';

/**
 * Test for direct navigation to the Browse Rooms page.
 *
 * When navigating directly to the room directory URL (e.g., by typing the URL
 * or refreshing the page), the page should load correctly and NOT show
 * "Access Denied". Previously there was a race condition where the page
 * would read permissions before the parent layout had finished loading.
 */
test.describe('Browse Rooms direct navigation', () => {
  test('direct navigation to Browse Rooms shows room directory, not Access Denied', async ({
    page,
    chatPage
  }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();

    // Create account (user gets default admin role with browse permission)

    // Navigate directly to the Browse Rooms page by URL
    // This is the key test - direct navigation should work
    await page.goto(routes.serverRooms);

    // Should show the Browse Rooms heading, NOT "Access Denied"
    await expect(page.getByRole('heading', { name: 'Rooms', exact: true })).toBeVisible();
    await expect(page.getByText('Access Denied')).not.toBeVisible();
  });

  test('clicking Browse Rooms link also works (baseline)', async ({ page, chatPage }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();

    // Create account

    await page
      .getByTestId('server-sidebar')
      .getByRole('link', { name: 'Rooms', exact: true })
      .click();
    await page.waitForURL(/\/chat\/-\/rooms$/);

    // Should show the Browse Rooms heading
    await expect(page.getByRole('heading', { name: 'Rooms', exact: true })).toBeVisible();
    await expect(page.getByText('Access Denied')).not.toBeVisible();
  });

  test('refresh on Browse Rooms page does not show Access Denied', async ({ page, chatPage }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();

    // Create account and navigate to Browse Rooms via link
    await page
      .getByTestId('server-sidebar')
      .getByRole('link', { name: 'Rooms', exact: true })
      .click();
    await expect(page.getByRole('heading', { name: 'Rooms', exact: true })).toBeVisible();

    // Refresh the page - should still work
    await page.reload();

    // Should still show the Browse Rooms heading after refresh
    await expect(page.getByRole('heading', { name: 'Rooms', exact: true })).toBeVisible();
    await expect(page.getByText('Access Denied')).not.toBeVisible();
  });
});

for (const [path, name, format, touch] of [
  [routes.serverRooms, 'design', RoomFormat.CHAT, false],
  [routes.serverOverview, 'voice-lounge', RoomFormat.CALL, true]
] as const) {
  test.describe(`Browse ${name}`, () => {
    test.use({ hasTouch: touch, viewport: { width: touch ? 390 : 1280, height: 844 } });

    test('opening a row previews the room and only Join changes membership', async ({
      page,
      serverURL
    }) => {
      await createAndLoginTestUser(page);
      const { room } = await withBootstrapAdminRequest(serverURL, async (admin) =>
        connectPost<{ room: { id: string } }>(admin, 'chatto.api.v1.RoomService/CreateRoom', {
          name,
          format,
          groupId: await getDefaultRoomGroupIdViaConnect(admin)
        })
      );
      const requests: string[] = [];
      page.on('request', (request) => {
        const method = new URL(request.url()).pathname.split('/').at(-1);
        if (method === 'JoinRoom' || method === 'JoinCall' || method === 'CreateCallToken')
          requests.push(method);
      });

      await page.goto(path);
      const row = page
        .locator('[data-panel] li')
        .filter({ has: page.getByRole('link', { name, exact: true }) });
      // The stretched link must still cover the icon during touch press feedback.
      if (touch) await row.tap({ position: { x: 16, y: 16 } });
      else await row.click();
      await expect(page).toHaveURL(routes.room(room.id));
      await expect(page.getByTestId('room-join-preview')).toBeVisible();
      expect(requests).toEqual([]);

      await page.goBack();
      const join = row.getByRole('button', { name: `Join ${name}`, exact: true });
      if (touch) await join.tap();
      else await join.click();
      await expect(row.getByRole('button', { name: `Joined: leave ${name}` })).toBeVisible();
      await expect(page).toHaveURL(path);
      expect(requests).toEqual(['JoinRoom']);
    });
  });
}

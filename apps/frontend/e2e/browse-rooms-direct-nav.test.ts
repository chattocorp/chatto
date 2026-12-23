import { expect } from '@playwright/test';
import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
import { test } from './setup';
import { withBootstrapAdminRequest } from './fixtures/adminRequest';
import {
  connectPost,
  createRoomViaConnect,
  getDefaultRoomGroupIdViaConnect
} from './fixtures/connectHelpers';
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

test('search, filter, focus and scroll return with Back and reset on a new visit', async ({
  page,
  serverURL
}) => {
  await createAndLoginTestUser(page);
  await page.setViewportSize({ width: 390, height: 440 });
  await withBootstrapAdminRequest(serverURL, async (admin) => {
    const groupId = await getDefaultRoomGroupIdViaConnect(admin);
    for (let i = 0; i < 10; i++)
      await connectPost(admin, 'chatto.api.v1.RoomService/CreateRoom', {
        name: 'Café-project-' + i,
        groupId
      });
  });
  await page.goto(routes.serverRooms);
  const search = page.getByPlaceholder('Search rooms...');
  const filter = page.getByRole('radio', { name: 'Not joined' });
  await filter.click();
  const query = 'project cafe';
  await search.fill(query);
  const results = page.getByRole('list', { name: 'Results' });
  await expect(results.getByRole('link')).toHaveCount(10);
  const row = results.getByRole('link', { name: 'Café-project-9' });
  await row.focus();
  await expect(row).toBeInViewport();
  const top = () => row.evaluate((node) => node.closest('[role=region]')!.scrollTop);
  const previous = await top();
  expect(previous).toBeGreaterThan(0);
  await row.press('Enter');
  await expect(page.getByTestId('room-join-preview')).toBeVisible();
  for (let i = 0; i < 2; i++) {
    // Sample the first frame with directory rows. Polling only the final
    // position misses a flash of the unfiltered list at the top.
    const firstFrame = await page.evaluateHandle(() => {
      const sample = { top: -1 };
      function record() {
        const row = document.querySelector('[data-directory-room]');
        if (row) sample.top = row.closest('[role=region]')!.scrollTop;
        else requestAnimationFrame(record);
      }
      requestAnimationFrame(record);
      return sample;
    });
    await page.goBack();
    await expect(search).toHaveValue(query);
    await expect(filter).toBeChecked();
    await expect(row).toBeFocused();
    await expect.poll(top).toBe(previous);
    await expect.poll(() => firstFrame.evaluate((sample) => sample.top)).toBe(previous);
    if (!i) {
      await page.goForward();
      await expect(page.getByTestId('room-join-preview')).toBeVisible();
    }
  }
  expect(page.url()).not.toContain('cafe');
  expect(await page.evaluate(() => JSON.stringify(history.state))).not.toContain(query);
  expect(await page.evaluate(() => JSON.stringify(sessionStorage))).not.toContain(query);
  await page.reload();
  await expect(search).toHaveValue('');
  await expect(page.getByRole('radio', { name: 'All', exact: true })).toBeChecked();
});

test('Join all confirms the visible count and excludes unlisted rooms', async ({
  page,
  serverURL
}) => {
  await createAndLoginTestUser(page);
  await withBootstrapAdminRequest(serverURL, async (admin) => {
    const { group } = await connectPost<{ group: { id: string } }>(
      admin,
      'chatto.admin.v1.AdminRoomLayoutService/CreateRoomGroup',
      { name: 'Operations' }
    );
    for (const name of ['emergency', 'pager', 'duty', 'incident', 'ops', 'monitor', 'report']) {
      const { room } = await connectPost<{ room: { id: string } }>(
        admin,
        'chatto.api.v1.RoomService/CreateRoom',
        { name, groupId: group.id }
      );
      if (name === 'emergency')
        await connectPost(admin, 'chatto.admin.v1.AdminPermissionService/SetRolePermission', {
          roleName: 'everyone',
          permission: 'room.list',
          decision: 'PERMISSION_DECISION_DENY',
          scope: { kind: 'PERMISSION_SCOPE_KIND_ROOM', id: room.id }
        });
    }
  });
  await page.goto(routes.serverRooms);
  const list = page.getByRole('list', { name: 'Operations' });
  await expect(list.getByRole('button', { name: /^Join / })).toHaveCount(6);
  const join = page.getByRole('button', { name: 'Join all 6 rooms in Operations' });
  await join.click();
  const dialog = page.getByRole('dialog', { name: 'Join 6 rooms?' });
  await dialog.getByRole('button', { name: 'Cancel' }).click();
  await expect(join).toBeFocused();
  await join.click();
  await dialog.getByRole('button', { name: 'Join 6 rooms' }).click();
  await expect(list.getByRole('button', { name: /^Joined:/ })).toHaveCount(6);
  await expect(list.getByRole('link').first()).toBeFocused();
  await page.reload();
  await expect(list.getByRole('button', { name: /^Joined:/ })).toHaveCount(6);
  await expect(page.getByText('emergency', { exact: true })).not.toBeAttached();
});

test.describe('Room directory visits on a phone', () => {
  test.use({ hasTouch: true, viewport: { width: 390, height: 844 } });

  for (const search of ['support', '']) {
    test(`Back keeps a joined row in ${search ? 'results' : 'its group'} and Rooms resets without focusing search`, async ({
      page,
      serverURL
    }) => {
      await createAndLoginTestUser(page);
      const id = await withBootstrapAdminRequest(serverURL, async (admin) =>
        createRoomViaConnect(admin, 'support-team', await getDefaultRoomGroupIdViaConnect(admin))
      );
      await page.goto(routes.serverRooms);
      const input = page.getByPlaceholder('Search rooms...');
      await page.getByRole('radio', { name: 'Not joined' }).tap();
      if (search) await input.fill(search);
      const row = page.locator('[data-directory-room="' + id + '"]');
      await row.getByRole('button', { name: 'Join support-team' }).tap();
      await expect(row.getByRole('button', { name: /^Joined:/ })).toBeVisible();
      const link = row.getByRole('link');
      await link.tap();
      await expect(page).toHaveURL(routes.room(id));
      await page.goBack();
      await expect(link).toBeFocused();
      await expect(input).toHaveValue(search);
      await expect(page.getByRole('radio', { name: 'Not joined' })).toBeChecked();
      await page.getByRole('button', { name: 'Toggle sidebar', exact: true }).tap();
      await page
        .getByTestId('server-sidebar')
        .getByRole('link', { name: 'Rooms', exact: true })
        .tap();
      await expect(page.getByRole('radio', { name: 'All', exact: true })).toBeChecked();
      await expect(input).toHaveValue('');
      await expect(input).not.toBeFocused();
    });
  }
});

test('Back focuses search if the opened room was archived', async ({ page, serverURL }) => {
  await createAndLoginTestUser(page);
  const roomId = await withBootstrapAdminRequest(serverURL, async (admin) => {
    const group = await getDefaultRoomGroupIdViaConnect(admin);
    await createRoomViaConnect(admin, 'plan-a', group);
    return createRoomViaConnect(admin, 'plan-b', group);
  });
  await page.goto(routes.serverRooms);
  await page.getByPlaceholder('Search rooms...').fill('plan-');
  const results = page.getByRole('list', { name: 'Results' });
  await results.getByRole('link', { name: 'plan-b' }).click();
  await expect(page.getByTestId('room-join-preview')).toBeVisible();
  await withBootstrapAdminRequest(serverURL, async (admin) => {
    await connectPost(admin, 'chatto.api.v1.RoomService/ArchiveRoom', { roomId });
  });
  await page.goBack();
  await expect(results).toBeVisible();
  await expect(results.getByRole('link', { name: 'plan-b' })).not.toBeAttached();
  await expect(page.getByPlaceholder('Search rooms...')).toBeFocused();
});

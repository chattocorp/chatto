import { expect } from '@playwright/test';
import { test } from './setup';
import { createAndLoginTestUser } from './fixtures/testUser';
import { withServerUser } from './fixtures/serverUser';
import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
import { withBootstrapAdminRequest } from './fixtures/adminRequest';
import * as routes from './routes';
import {
  connectPost,
  postMessageViaConnect,
  createRoomViaConnect,
  getDefaultRoomGroupIdViaConnect,
  joinRoomViaConnect
} from './fixtures/connectHelpers';
import { TIMEOUTS } from './constants';

/**
 * Opens the quick switcher palette via Cmd/Ctrl+K.
 * Returns the dialog locator.
 *
 * Retries the keypress: if the chat layout's <svelte:window onkeydown> handler
 * isn't fully wired up yet (race after navigation), the first Meta+k can be
 * dropped and the dialog never opens. quickSwitcher.open() is idempotent, so
 * re-pressing while open is a safe no-op.
 */
async function openSwitcher(page: import('@playwright/test').Page) {
  const isMac = process.platform === 'darwin';
  const key = isMac ? 'Meta+k' : 'Control+k';
  const dialog = page.locator('dialog.quick-switcher');

  await expect(async () => {
    await page.keyboard.press(key);
    await expect(dialog).toBeVisible({ timeout: 500 });
  }).toPass({ timeout: TIMEOUTS.UI_STANDARD, intervals: [200, 500, 1000] });

  return dialog;
}

/** Returns the search input inside the quick switcher. */
function switcherInput(dialog: import('@playwright/test').Locator) {
  return dialog.getByPlaceholder('Go somewhere, or type ? to search messages...');
}

/** Returns all options inside the quick switcher. */
function switcherResults(dialog: import('@playwright/test').Locator) {
  return dialog.getByRole('listbox').getByRole('option');
}

test.describe('Quick Switcher (Cmd-K)', () => {
  test('opens with Cmd-K and closes with Escape', async ({ page, chatPage }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();

    const dialog = await openSwitcher(page);
    await expect(switcherInput(dialog)).toBeFocused();

    await page.keyboard.press('Escape');
    await expect(dialog).not.toBeVisible({ timeout: TIMEOUTS.UI_FAST });
  });

  test('opens via the header button', async ({ page, chatPage }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();

    await page.getByRole('button', { name: 'Open quick switcher' }).click();

    const dialog = page.locator('dialog.quick-switcher');
    await expect(dialog).toBeVisible({ timeout: TIMEOUTS.UI_FAST });
    await expect(switcherInput(dialog)).toBeFocused();
  });

  test('closes when clicking outside the dialog', async ({ page, chatPage }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();

    const dialog = await openSwitcher(page);

    await page.mouse.click(5, 5);
    await expect(dialog).not.toBeVisible({ timeout: TIMEOUTS.UI_FAST });
  });

  test('clicking a result navigates to it', async ({ page, chatPage }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();

    const dialog = await openSwitcher(page);

    await expect(switcherResults(dialog).first()).toBeVisible({
      timeout: TIMEOUTS.UI_STANDARD
    });

    await switcherResults(dialog).filter({ hasText: 'general' }).click();

    await expect(dialog).not.toBeVisible({ timeout: TIMEOUTS.UI_FAST });
    await expect(page.getByRole('heading', { name: '# general' })).toBeVisible({
      timeout: TIMEOUTS.UI_STANDARD
    });
  });

  test('finds a user who shares no conversation with the viewer', async ({
    page,
    chatPage,
    browser,
    serverURL
  }) => {
    // The other account exists before the viewer connects, so only the
    // directory load after connect can supply it. The palette sends no search
    // text to the server.
    await withServerUser(browser, serverURL, async ({ user: userB }) => {
      const directoryLoaded = page.waitForResponse((response) =>
        response.url().endsWith('/chatto.api.v1.UserService/SyncUsers')
      );
      await createAndLoginTestUser(page);
      await chatPage.goto();
      await directoryLoaded;

      const memberSearches: string[] = [];
      page.on('request', (request) => {
        if (request.url().endsWith('/chatto.api.v1.UserService/ListUsers'))
          memberSearches.push(request.url());
      });
      const dialog = await openSwitcher(page);
      await switcherInput(dialog).fill(userB.login);
      const found = switcherResults(dialog).filter({ hasText: `@${userB.login}` });
      await expect(found).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });
      await found.click();
      await expect(page).toHaveURL(new RegExp(`/chat/-/user/${userB.id}$`));

      expect(memberSearches).toEqual([]);
    });
  });

  test('restores the user directory from the device after a reload', async ({
    page,
    chatPage,
    browser,
    serverURL
  }) => {
    await withServerUser(browser, serverURL, async ({ user: userB }) => {
      const syncRequests: number[] = [];
      page.on('request', (request) => {
        if (request.url().endsWith('/chatto.api.v1.UserService/SyncUsers'))
          syncRequests.push(request.postDataBuffer()?.length ?? 0);
      });
      const synced = () =>
        page.waitForResponse((response) =>
          response.url().endsWith('/chatto.api.v1.UserService/SyncUsers')
        );

      const firstSync = synced();
      await createAndLoginTestUser(page);
      await chatPage.goto();
      await firstSync;
      const firstRequestSize = syncRequests.at(-1) ?? 0;

      // The reload starts with no users in memory. The sync request now has
      // the stored cursor, so it is larger than the request for every user.
      const secondSync = synced();
      await page.reload();
      await secondSync;
      await expect.poll(() => syncRequests.at(-1) ?? 0).toBeGreaterThan(firstRequestSize + 16);

      // The other account did not change, so only the device copy supplies it.
      const dialog = await openSwitcher(page);
      await switcherInput(dialog).fill(userB.login);
      await expect(switcherResults(dialog).filter({ hasText: `@${userB.login}` })).toBeVisible({
        timeout: TIMEOUTS.UI_STANDARD
      });
    });
  });

  test('uses a known user until their DM has message history', async ({
    page,
    chatPage,
    browser,
    serverURL
  }) => {
    // Wait for the directory load, so the request count below has only the
    // requests that the palette causes.
    const directoryLoaded = page.waitForResponse((response) =>
      response.url().endsWith('/chatto.api.v1.UserService/SyncUsers')
    );
    await createAndLoginTestUser(page);
    await chatPage.goto();
    await directoryLoaded;

    await withServerUser(browser, serverURL, async ({ user: userB }) => {
      const dialog = await openSwitcher(page);
      const input = switcherInput(dialog);

      // Wait for the initial load to settle.
      await expect(switcherResults(dialog).first()).toBeVisible({
        timeout: TIMEOUTS.UI_STANDARD
      });

      const memberSearches: string[] = [];
      page.on('request', (request) => {
        if (request.url().endsWith('/chatto.api.v1.UserService/ListUsers'))
          memberSearches.push(request.url());
      });
      const dm = await connectPost<{ room?: { id?: string } }>(
        page,
        'chatto.api.v1.RoomService/StartDM',
        { participantIds: [userB.id] }
      );
      const roomId = dm.room?.id;
      if (!roomId) throw new Error('DM fixture did not return a room');
      await input.fill(userB.login);
      const knownUser = switcherResults(dialog).filter({ hasText: `@${userB.login}` });
      await expect(knownUser).toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });
      await expect(switcherResults(dialog)).toHaveCount(1);
      await knownUser.click();
      await expect(page).toHaveURL(new RegExp(`/chat/-/user/${userB.id}$`));
      const reopened = await openSwitcher(page);
      await switcherInput(reopened).fill(userB.login);

      const body = 'First message in quick finder conversation';
      await postMessageViaConnect(page, roomId, body);
      const result = switcherResults(dialog).filter({ hasText: userB.displayName });
      await expect(result).toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });
      await expect(result).not.toContainText(`@${userB.login}`);
      await expect(switcherResults(dialog)).toHaveCount(1);

      const startedDMs: string[] = [];
      page.on('request', (request) => {
        if (request.url().endsWith('/chatto.api.v1.RoomService/StartDM'))
          startedDMs.push(request.url());
      });
      await result.click();
      await expect(page).toHaveURL(new RegExp(`/chat/-/user/${userB.id}$`));
      await expect(page.getByText(body, { exact: true })).toBeVisible();

      expect(memberSearches).toEqual([]);
      expect(startedDMs).toEqual([]);
    });
  });
});

test.describe('Quick switcher room discovery', () => {
  test('Enter previews a room and it becomes an own match only after joining', async ({
    page,
    serverURL
  }) => {
    await createAndLoginTestUser(page);
    const id = await withBootstrapAdminRequest(serverURL, async (admin) =>
      createRoomViaConnect(admin, 'project-nova', await getDefaultRoomGroupIdViaConnect(admin))
    );
    await page.goto(routes.serverOverview);
    const dialog = await openSwitcher(page);
    const search = dialog.getByRole('combobox');
    const group = dialog.getByRole('group', { name: 'Rooms to join' });
    await search.fill('project-nova');
    await expect(group.getByRole('option')).toContainText('project-nova');
    await expect(group.getByRole('option')).toContainText(/\d+ members?/);
    await expect(switcherResults(dialog)).toHaveCount(1);
    await group.getByText('Rooms to join', { exact: true }).click();
    await expect(search).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(routes.room(id));
    const preview = page.getByTestId('room-join-preview');
    await preview.getByRole('button', { name: 'Join room' }).click();
    await expect(preview).not.toBeVisible();
    await openSwitcher(page);
    await expect(dialog.getByRole('group', { name: 'Recent' })).toContainText('project-nova');
    await search.fill('project-nova');
    await expect(switcherResults(dialog)).toContainText('project-nova');
    await expect(group).not.toBeAttached();
  });

  test('Tab skips the results even when the palette scrolls', async ({ page, chatPage }) => {
    await page.setViewportSize({ width: 1024, height: 320 });
    await createAndLoginTestUser(page);
    await chatPage.goto();
    const dialog = await openSwitcher(page);
    const results = dialog.getByRole('listbox');
    await expect.poll(() => results.evaluate((el) => el.scrollHeight > el.clientHeight)).toBe(true);
    await dialog.getByRole('combobox').press('Tab');
    await expect(
      dialog.locator('.menu-section:focus, [role=listbox]:focus, [role=option]:focus')
    ).toHaveCount(0);
  });

  test('excludes restricted, hidden and archived rooms and opens pending invitations', async ({
    page,
    serverURL
  }) => {
    const recipient = await createAndLoginTestUser(page);
    const id = await withBootstrapAdminRequest(serverURL, async (admin) => {
      const group = await getDefaultRoomGroupIdViaConnect(admin);
      for (const [name, permission] of [
        ['payroll', 'room.join'],
        ['emergency', 'room.list']
      ]) {
        const roomId = await createRoomViaConnect(admin, name, group);
        await connectPost(admin, 'chatto.admin.v1.AdminPermissionService/SetUserPermission', {
          userId: recipient.id,
          permission,
          decision: 'PERMISSION_DECISION_DENY',
          scope: { kind: 'PERMISSION_SCOPE_KIND_ROOM', id: roomId }
        });
      }
      const archived = await createRoomViaConnect(admin, 'retired', group);
      await connectPost(admin, 'chatto.api.v1.RoomService/ArchiveRoom', { roomId: archived });
      const roomId = await createRoomViaConnect(admin, 'gdpr', group);
      await joinRoomViaConnect(admin, roomId);
      await connectPost(admin, 'chatto.api.v1.RoomInvitationService/CreateRoomInvitation', {
        roomId,
        recipientId: recipient.id
      });
      return roomId;
    });
    await page.goto(routes.serverOverview);
    const dialog = await openSwitcher(page);
    const search = switcherInput(dialog);
    await search.fill('#gdpr');
    await expect(switcherResults(dialog)).toContainText('Invited');
    for (const name of ['payroll', 'emergency', 'retired']) {
      await search.fill('#' + name);
      await expect(switcherResults(dialog).filter({ hasText: name })).toHaveCount(0);
    }
    await search.fill('#gdpr');
    await dialog.getByRole('option', { name: /gdpr/ }).click();
    await expect(page).toHaveURL(routes.room(id));
    await expect(page.getByTestId('room-invitation-preview')).toBeVisible();
  });

  test('opening a Voice room starts neither membership nor a call', async ({ page, serverURL }) => {
    await createAndLoginTestUser(page);
    const { room } = await withBootstrapAdminRequest(serverURL, async (admin) =>
      connectPost<{ room: { id: string } }>(admin, 'chatto.api.v1.RoomService/CreateRoom', {
        groupId: await getDefaultRoomGroupIdViaConnect(admin),
        name: 'voice-lounge',
        format: RoomFormat.CALL
      })
    );
    const requests: string[] = [];
    page.on('request', (req) => {
      const method = new URL(req.url()).pathname.split('/').at(-1);
      if (method && ['JoinRoom', 'JoinCall', 'CreateCallToken'].includes(method))
        requests.push(method);
    });
    await page.goto(routes.serverOverview);
    const dialog = await openSwitcher(page);
    await switcherInput(dialog).fill('#voice-lounge');
    await dialog.getByRole('option', { name: /voice-lounge/ }).click();
    await expect(page).toHaveURL(routes.room(room.id));
    await expect(page.getByTestId('room-join-preview')).toBeVisible();
    expect(requests).toEqual([]);
  });

  test('description matches open fresh Rooms visits without putting the query in the URL', async ({
    page,
    serverURL
  }) => {
    await createAndLoginTestUser(page);
    await withBootstrapAdminRequest(serverURL, async (admin) =>
      createRoomViaConnect(
        admin,
        'recipes',
        await getDefaultRoomGroupIdViaConnect(admin),
        'Crème brûlée and other desserts'
      )
    );
    await page.goto(routes.serverOverview);
    const field = page.getByPlaceholder('Search rooms...');
    for (const query of ['creme brulee', 'desserts']) {
      const dialog = await openSwitcher(page);
      await switcherInput(dialog).fill('#' + query);
      await expect(switcherResults(dialog)).toHaveCount(1);
      const showAll = dialog.getByRole('option', { name: 'Show all results in Rooms' });
      await expect(showAll).toBeVisible();
      if (query === 'creme brulee') await page.keyboard.press('Enter');
      else await showAll.click();
      await expect(page).toHaveURL(routes.serverRooms);
      await expect(field).toHaveValue(query);
      await expect(field).toBeFocused();
      // Fading the persistent wrapper that was behind the modal can make
      // Chromium ignore focus. Always target the fresh Rooms pane.
      expect(
        await field.evaluate((el) =>
          el.closest('.pane-page')?.hasAttribute('data-navigation-content')
        )
      ).toBe(true);
      await expect(
        page.getByRole('list', { name: 'Results' }).getByRole('link', { name: 'recipes' })
      ).toBeVisible();
    }
    await page.goBack();
    await expect(field).toHaveValue('creme brulee');
    await page.goForward();
    await expect(field).toHaveValue('desserts');
    await page.reload();
    await expect(field).toHaveValue('');
  });
});

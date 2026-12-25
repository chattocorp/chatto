import { expect } from '@playwright/test';
import { createRoomViaConnect, getDefaultRoomGroupIdViaConnect } from './fixtures/connectHelpers';
import { createAndLoginTestUser, loginAsAdminAndUsePrimaryServer } from './fixtures/testUser';
import { withServerUser } from './fixtures/serverUser';
import { test } from './setup';
import * as routes from './routes';
import { TIMEOUTS } from './constants';

test.describe('Room auto-join', () => {
  test('a new member joins a channel marked as default in room settings', async ({
    page,
    browser,
    serverURL
  }) => {
    await loginAsAdminAndUsePrimaryServer(page);
    const group = await getDefaultRoomGroupIdViaConnect(page);
    const id = await createRoomViaConnect(page, 'welcome', group);
    await page.goto(routes.serverAdminRooms + '/' + id);
    const setting = page.locator('#room-settings-default');
    await expect(setting).toBeEnabled();
    await page.getByText('Default room', { exact: true }).click();
    await expect(setting).toBeChecked();
    const save = page
      .locator('form')
      .filter({ has: setting })
      .getByRole('button', { name: 'Save changes' });
    await save.click();
    await expect(page.getByText('Room updated', { exact: true })).toBeVisible();
    await page.reload();
    await expect(setting).toBeChecked();
    await withServerUser(browser, serverURL, async ({ chatPage }) => {
      await expect(chatPage.getRoomLink('welcome')).toBeVisible();
    });
  });

  test('new members see the seeded default and Universal rooms', async ({
    page,
    chatPage,
    browser,
    serverURL
  }) => {
    // User A: Create account
    await createAndLoginTestUser(page);
    await chatPage.goto();

    // User B: Create account and open the server
    await withServerUser(browser!, serverURL, async ({ page: page2, chatPage: chatPage2 }) => {
      // Verify User B sees both seeded rooms in the sidebar
      // "general" should be visible (auto-joined)
      const generalRoom = chatPage2.getRoomLink('general');
      await expect(generalRoom).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });

      // "announcements" should be visible through Universal membership
      const announcementsRoom = chatPage2.getRoomLink('announcements');
      await expect(announcementsRoom).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });

      // User B can click on a room and see its content (confirming they're a member)
      await generalRoom.click();
      await page2.waitForURL(routes.patterns.anyRoom);

      // Room header should be visible
      await expect(page2.getByRole('heading', { name: '# general' })).toBeVisible();

      // Message input should be available (confirming room access)
      await expect(page2.getByTestId('message-input')).toBeVisible();
    });
  });

  test('user can see messages posted before they joined', async ({
    page,
    chatPage,
    roomPage,
    browser,
    serverURL
  }) => {
    // User A: Create account and post a message
    await createAndLoginTestUser(page);
    await chatPage.goto();

    // User A enters general room and posts a message
    await chatPage.enterRoom('general');

    const testMessage = `Message before join ${Date.now()}`;
    await roomPage.sendMessage(testMessage);

    // User B: Create account and open the server
    await withServerUser(browser!, serverURL, async ({ page: page2 }) => {
      // User B clicks on general room (auto-joined)
      const generalRoom = page2.locator('.room-list').getByRole('link', { name: '# general' });
      await expect(generalRoom).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });
      await generalRoom.click();
      await page2.waitForURL(routes.patterns.anyRoom);

      // User B should see the message posted by User A before they joined
      await expect(page2.getByText(testMessage)).toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });
    });
  });
});

import { expect } from '@playwright/test';
import { createAndLoginTestUser } from './fixtures/testUser';
import { withServerUser } from './fixtures/serverUser';
import { waitForRoomReady } from './fixtures/realtimeSync';
import { test } from './setup';
import { TIMEOUTS } from './constants';
import * as routes from './routes';

test.describe('User context menu', () => {
  for (const width of [1440, 390]) {
    test(`View profile stays in the current room and returns to Members at ${width}px`, async ({
      page,
      chatPage,
      roomPage,
      browser,
      serverURL
    }) => {
      await page.setViewportSize({ width: 1440, height: 900 });
      await createAndLoginTestUser(page);
      await chatPage.goto();
      await chatPage.enterRoom('general');
      await page.setViewportSize({ width, height: 900 });

      await withServerUser(
        browser!,
        serverURL,
        async ({ user, chatPage: peerChat, roomPage: peerRoom }) => {
          await peerChat.enterRoom('general');
          const message = `Profile without a DM at ${width}px`;
          await peerRoom.sendMessage(message);
          await roomPage.expectMessageVisible(message, { timeout: TIMEOUTS.REALTIME_EVENT });
          const originalURL = page.url();
          const dmRequests: string[] = [];
          const pageErrors: string[] = [];
          page.on('request', (request) => {
            if (request.url().includes('/StartDM')) dmRequests.push(request.url());
          });
          page.on('pageerror', (error) => pageErrors.push(error.message));

          const article = page.locator('[role="article"]', { hasText: message });
          await article.locator('button').first().click({ button: 'right' });
          await page
            .getByRole('dialog', { name: 'User profile' })
            .getByRole('button', { name: 'View profile', exact: true })
            .click();
          const profile = page.getByTestId('room-sidebar-profile');
          await expect(profile).toBeVisible();
          await expect(profile.getByText(`@${user.login}`, { exact: true })).toBeVisible();
          await expect(page).toHaveURL(originalURL);
          const sidebar = page.getByTestId(
            width >= 1024 ? 'room-sidebar-desktop-pane' : 'room-sidebar-mobile-pane'
          );
          await sidebar.getByRole('button', { name: 'Members', exact: true }).click();
          await expect(profile).not.toBeVisible();
          await expect(sidebar.getByTestId('room-member-list')).toBeVisible();
          await expect(page).toHaveURL(originalURL);
          expect(dmRequests).toEqual([]);
          expect(pageErrors).toEqual([]);
        }
      );
    });
  }

  test.describe('from message avatar', () => {
    test('right-clicking a message avatar shows user profile dialog', async ({
      page,
      chatPage,
      roomPage,
      browser,
      serverURL
    }) => {
      // User A: Create account and send a message
      await createAndLoginTestUser(page);
      await chatPage.goto();
      await chatPage.enterRoom('general');
      await roomPage.sendMessage('Hello from User A');

      // User B: Join and send a message
      await withServerUser(
        browser!,
        serverURL,
        async ({ page: page2, user: userB, chatPage: chatPage2, roomPage: roomPage2 }) => {
          await chatPage2.enterRoom('general');
          await waitForRoomReady(page2, 'general');

          await roomPage2.sendMessage('Hello from User B');

          // Wait for User A to see User B's message
          await roomPage.expectMessageVisible('Hello from User B', {
            timeout: TIMEOUTS.REALTIME_EVENT
          });

          // Right-click on User B's avatar in User A's view
          const messageArticle = page.locator('[role="article"]', {
            hasText: 'Hello from User B'
          });
          const avatarButton = messageArticle.locator('button').first();
          await avatarButton.click({ button: 'right' });

          // Verify user profile dialog appears with correct content
          const profileDialog = page.getByRole('dialog', { name: 'User profile' });
          await expect(profileDialog).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });
          await expect(profileDialog.getByText(userB.displayName)).toBeVisible();
          await expect(profileDialog.getByText(`@${userB.login}`)).toBeVisible();
        }
      );
    });

    test('timezone sharing is private by default and updates receivers in real time', async ({
      page,
      chatPage,
      roomPage,
      browser,
      serverURL
    }) => {
      await createAndLoginTestUser(page);
      await chatPage.goto();
      await chatPage.enterRoom('general');

      await withServerUser(
        browser!,
        serverURL,
        async ({ page: page2, chatPage: chatPage2, roomPage: roomPage2 }) => {
          await chatPage2.enterRoom('general');
          await waitForRoomReady(page2, 'general');
          await roomPage2.sendMessage('Private timezone profile test');
          await roomPage.expectMessageVisible('Private timezone profile test', {
            timeout: TIMEOUTS.REALTIME_EVENT
          });

          await page2.goto(routes.settingsTime);
          const timezoneInput = page2.getByTestId('timezone-input');
          await timezoneInput.fill('America/New_York');
          const save = page2.getByRole('button', { name: 'Save time settings' });
          await save.click();
          await expect(page2.getByText('Time settings saved')).toBeVisible({
            timeout: TIMEOUTS.UI_STANDARD
          });

          const messageArticle = page.locator('[role="article"]', {
            hasText: 'Private timezone profile test'
          });
          // The popup does not show time zones; the sidebar profile does.
          await messageArticle.locator('button').first().click({ button: 'right' });
          await page
            .getByRole('dialog', { name: 'User profile' })
            .getByRole('button', { name: 'View profile', exact: true })
            .click();
          const profile = page.getByTestId('room-sidebar-profile');
          await expect(profile).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });
          await expect(profile.getByText('America/New_York', { exact: false })).toHaveCount(0);

          const shareTimezone = page2.getByRole('checkbox', {
            name: 'Show my time zone on my profile'
          });
          const shareTimezoneLabel = page2.locator('label[for="share-timezone"]');
          await shareTimezoneLabel.click();
          await expect(shareTimezone).toBeChecked();
          await save.click();
          await expect(profile.getByText('America/New_York', { exact: false })).toBeVisible({
            timeout: TIMEOUTS.REALTIME_EVENT
          });

          await shareTimezoneLabel.click();
          await expect(shareTimezone).not.toBeChecked();
          await save.click();
          await expect(profile.getByText('America/New_York', { exact: false })).toHaveCount(0, {
            timeout: TIMEOUTS.REALTIME_EVENT
          });
          await expect(timezoneInput).toHaveValue('America/New_York');
        }
      );
    });

    test('right-clicking avatar does not open message context menu', async ({
      page,
      chatPage,
      roomPage
    }) => {
      // Create account and send a message
      await createAndLoginTestUser(page);
      await chatPage.goto();
      await chatPage.enterRoom('general');
      await roomPage.sendMessage('Test message');

      // Right-click on own avatar
      const messageArticle = page.locator('[role="article"]', {
        hasText: 'Test message'
      });
      const avatarButton = messageArticle.locator('button').first();
      await avatarButton.click({ button: 'right' });

      // Should see user profile dialog, NOT the message context menu
      const profileDialog = page.getByRole('dialog', { name: 'User profile' });
      await expect(profileDialog).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });

      // The message context menu (role="menu") should NOT be visible
      await expect(page.locator('[role="menu"]')).not.toBeVisible();
    });

    test('clicking display name shows user profile dialog', async ({
      page,
      chatPage,
      roomPage
    }) => {
      const user = await createAndLoginTestUser(page);
      await chatPage.goto();
      await chatPage.enterRoom('general');
      await roomPage.sendMessage('Test message');

      // Click on the display name button in the message header
      const messageArticle = page.locator('[role="article"]', {
        hasText: 'Test message'
      });
      const nameButton = messageArticle.getByRole('button', { name: user.displayName });
      await nameButton.click();

      // Verify user profile dialog appears
      const profileDialog = page.getByRole('dialog', { name: 'User profile' });
      await expect(profileDialog).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });
      await expect(profileDialog.getByText(user.displayName)).toBeVisible();
      await expect(profileDialog.getByText(`@${user.login}`)).toBeVisible();
    });
  });

  test.describe('from member list', () => {
    test('right-clicking a member shows user profile dialog', async ({
      page,
      chatPage,
      roomPage
    }) => {
      const user = await createAndLoginTestUser(page);
      await chatPage.goto();
      await chatPage.enterRoom('general');

      // Wait for the member to be visible in the member list
      await roomPage.expectMemberVisible(user.login, { timeout: TIMEOUTS.UI_STANDARD });

      // Right-click on the member in the member list
      await roomPage.getMember(user.login).click({ button: 'right' });

      // Verify user profile dialog appears
      const profileDialog = page.getByRole('dialog', { name: 'User profile' });
      await expect(profileDialog).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });
      await expect(profileDialog.getByText(user.displayName)).toBeVisible();
      await expect(profileDialog.getByText(`@${user.login}`)).toBeVisible();
    });

    test('the member identity and menu button both open the profile', async ({
      page,
      chatPage,
      roomPage
    }) => {
      const user = await createAndLoginTestUser(page);
      await chatPage.goto();
      await chatPage.enterRoom('general');

      await roomPage.expectMemberVisible(user.login, { timeout: TIMEOUTS.UI_STANDARD });

      await roomPage.getMemberDisplayName(user.login).click();
      await expect(page.getByRole('dialog', { name: 'User profile' })).toBeVisible();
      await page.keyboard.press('Escape');

      // Move focus out of the card before checking pointer-only hover visibility.
      await page.getByRole('textbox', { name: 'Type a message...' }).focus();
      const memberButton = roomPage.memberList.getByRole('button', {
        name: `View profile of ${user.displayName}`,
        exact: true
      });
      const menuSurface = memberButton.locator('..');
      await page.mouse.move(0, 0);
      await expect(menuSurface).toHaveCSS('opacity', '0');
      await roomPage.getMember(user.login).hover();
      await expect(menuSurface).toHaveCSS('opacity', '1');
      await memberButton.click();

      // Verify user profile dialog appears
      const profileDialog = page.getByRole('dialog', { name: 'User profile' });
      await expect(profileDialog).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });
      await expect(profileDialog.getByText(user.displayName)).toBeVisible();
    });
  });

  test.describe('dismiss behavior', () => {
    test('pressing Escape closes the user profile dialog', async ({ page, chatPage, roomPage }) => {
      const user = await createAndLoginTestUser(page);
      await chatPage.goto();
      await chatPage.enterRoom('general');
      await roomPage.sendMessage('Test message');

      // Open user profile by clicking display name
      const messageArticle = page.locator('[role="article"]', {
        hasText: 'Test message'
      });
      const nameButton = messageArticle.getByRole('button', { name: user.displayName });
      await nameButton.click();

      const profileDialog = page.getByRole('dialog', { name: 'User profile' });
      await expect(profileDialog).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });

      // Press Escape to dismiss
      await page.keyboard.press('Escape');
      await expect(profileDialog).not.toBeVisible({ timeout: TIMEOUTS.UI_FAST });
    });

    test('clicking outside closes the user profile dialog', async ({
      page,
      chatPage,
      roomPage
    }) => {
      const user = await createAndLoginTestUser(page);
      await chatPage.goto();
      await chatPage.enterRoom('general');
      await roomPage.sendMessage('Test message');

      // Open user profile by clicking display name
      const messageArticle = page.locator('[role="article"]', {
        hasText: 'Test message'
      });
      const nameButton = messageArticle.getByRole('button', { name: user.displayName });
      await nameButton.click();

      const profileDialog = page.getByRole('dialog', { name: 'User profile' });
      await expect(profileDialog).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });

      // Click outside the dialog (on the message area)
      await page.locator('body').click({ position: { x: 10, y: 10 } });
      await expect(profileDialog).not.toBeVisible({ timeout: TIMEOUTS.UI_FAST });
    });
  });

  test.describe('Open conversation button', () => {
    test('user profile dialog shows Open conversation button', async ({
      page,
      chatPage,
      roomPage
    }) => {
      const user = await createAndLoginTestUser(page);
      await chatPage.goto();
      await chatPage.enterRoom('general');

      // Send a message so we have an avatar to click
      await roomPage.sendMessage('Test message');

      // Open user profile from member list
      await roomPage.expectMemberVisible(user.login, { timeout: TIMEOUTS.UI_STANDARD });
      const memberButton = roomPage.memberList.getByRole('button', {
        name: `View profile of ${user.displayName}`,
        exact: true
      });
      await memberButton.click();

      const profileDialog = page.getByRole('dialog', { name: 'User profile' });
      await expect(profileDialog).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });

      // Verify "Open conversation" button is visible
      await expect(profileDialog.getByRole('button', { name: 'Open conversation' })).toBeVisible();
    });
  });
});

import { copyFileSync } from 'node:fs';
import { expect } from '@playwright/test';
import { createAndLoginTestUser } from './fixtures/testUser';
import { withBootstrapAdminRequest, withServerUser } from './fixtures/serverUser';
import { waitForRoomReady } from './fixtures/realtimeSync';
import {
  connectPost,
  getRoomIdByNameViaConnect,
  waitForUserDeletedViaConnect
} from './fixtures/connectHelpers';
import { roomHeaderAction } from './pages/RoomPage';
import { test } from './setup';
import { AccountPage } from './pages';
import { DMPage } from './pages/DMPage';
import { TIMEOUTS } from './constants';
import * as routes from './routes';

test.describe('Account Deletion', () => {
  test.describe('Account Settings Page', () => {
    test('can navigate to account settings page', async ({ page, accountPage }) => {
      await createAndLoginTestUser(page);
      await accountPage.goto();
      await accountPage.expectOnAccountPage();
    });

    test('displays username on account page', async ({ page, accountPage }) => {
      const user = await createAndLoginTestUser(page);
      await accountPage.goto();
      await accountPage.expectUsername(user.login);
    });

    test('can open and close delete confirmation modal', async ({ page, accountPage }) => {
      await createAndLoginTestUser(page);
      await accountPage.goto();

      // Open modal
      await accountPage.openDeleteModal();
      await expect(accountPage.deleteDialog).toBeVisible();

      // Cancel modal
      await accountPage.cancelDelete();
      await expect(accountPage.deleteDialog).not.toBeVisible();
    });

    test('delete button is disabled until DELETE is typed', async ({ page, accountPage }) => {
      await createAndLoginTestUser(page);
      await accountPage.goto();
      await accountPage.openDeleteModal();

      // Button should be disabled initially
      await accountPage.expectDeleteButtonDisabled();

      // Type partial text
      await accountPage.typeConfirmation('DEL');
      await accountPage.expectDeleteButtonDisabled();

      // Type wrong text
      await accountPage.typeConfirmation('delete');
      await accountPage.expectDeleteButtonDisabled();

      // Type correct text
      await accountPage.typeConfirmation('DELETE');
      await accountPage.expectDeleteButtonEnabled();
    });

    test('can delete own account', async ({ page, accountPage, authPage }) => {
      const user = await createAndLoginTestUser(page);
      await accountPage.goto();

      // Delete account
      await accountPage.deleteAccount();

      // Should be redirected to home page (logged out)
      await authPage.expectLoggedOut();

      // Trying to login with the old credentials should fail
      await authPage.gotoLogin();
      await authPage.fillLoginForm(user.login, user.password);
      await authPage.signInButton.click();

      // Should show error (user doesn't exist)
      await authPage.expectError(/invalid/i);
    });
  });

  test.describe('Deleted User Effects', () => {
    test('context-free messages from deleted users disappear with their unavailable content', async ({
      page,
      chatPage,
      roomPage,
      browser,
      serverURL
    }) => {
      // User A loads the server and posts a message
      const userA = await createAndLoginTestUser(page);
      await chatPage.goto();
      await chatPage.enterRoom('general');

      const messageText = `Hello from ${userA.login} at ${Date.now()}`;
      const message = await roomPage.sendMessage(messageText);
      const messageEventId = await message.getEventId();
      expect(messageEventId).not.toBeNull();

      // User B opens the server
      await withServerUser(
        browser!,
        serverURL,
        async ({ page: page2, chatPage: chatPage2, roomPage: roomPage2 }) => {
          // User B enters the room and sees User A's message
          await chatPage2.enterRoom('general');
          await waitForRoomReady(page2, 'general');
          await roomPage2.expectMessageVisible(messageText);

          // Verify User A's display name is shown (active users have a <button> for clickable name)
          await expect(
            page2.locator('[role="article"]').getByRole('button', { name: userA.displayName })
          ).toBeVisible();

          // User A deletes their account
          const accountPage = new AccountPage(page);
          await accountPage.goto();
          await accountPage.deleteAccount();

          // Wait for server to confirm user deletion (replaces arbitrary timeout)
          await waitForUserDeletedViaConnect(page2, userA.id!);

          // User B refreshes the room to see updated state
          await page2.reload();
          // Wait for the page to load the chat (not redirect to login)
          await page2.waitForURL(routes.patterns.chatRedirect, { timeout: TIMEOUTS.UI_STANDARD });
          await waitForRoomReady(page2, 'general');

          // The body was crypto-shredded and no visible context remains, so the
          // timeline omits the row.
          await expect(page2.getByText(messageText)).not.toBeVisible({
            timeout: TIMEOUTS.REALTIME_EVENT
          });
          await expect(roomPage2.getMessageByEventId(messageEventId!).locator).toHaveCount(0);

          // User A's clickable display-name button is gone (the actor is gone).
          await expect(
            page2.locator('[role="article"]').getByRole('button', { name: userA.displayName })
          ).not.toBeVisible();
        }
      );
    });

    test('messages update in real-time when user deletes account (no refresh needed)', async ({
      page,
      chatPage,
      roomPage,
      browser,
      serverURL
    }) => {
      // User A loads the server and posts a message
      const userA = await createAndLoginTestUser(page);
      await chatPage.goto();
      await chatPage.enterRoom('general');

      const messageText = `Real-time test from ${userA.login} at ${Date.now()}`;
      const message = await roomPage.sendMessage(messageText);
      const messageEventId = await message.getEventId();
      expect(messageEventId).not.toBeNull();

      // User B opens the server
      await withServerUser(
        browser!,
        serverURL,
        async ({ page: page2, chatPage: chatPage2, roomPage: roomPage2 }) => {
          // User B enters the room and sees User A's message
          await chatPage2.enterRoom('general');
          await waitForRoomReady(page2, 'general');
          await roomPage2.expectMessageVisible(messageText);

          // Verify User A's display name is shown (active users have a <button> for clickable name)
          await expect(
            page2.locator('[role="article"]').getByRole('button', { name: userA.displayName })
          ).toBeVisible();

          // The server must not close User B's realtime connection for the
          // deletion. Count the realtime sockets that User B opens from now on.
          let realtimeReconnects = 0;
          page2.on('websocket', (socket) => {
            if (socket.url().includes('/api/realtime')) realtimeReconnects++;
          });

          // User A deletes their account
          const accountPage = new AccountPage(page);
          await accountPage.goto();
          await accountPage.deleteAccount();

          // WITHOUT REFRESHING: User B should see the context-free row disappear
          // in real time. The user-account-deleted event makes the client discard
          // the content, and the body has been crypto-shredded.
          await expect(page2.getByText(messageText)).not.toBeVisible({
            timeout: TIMEOUTS.REALTIME_EVENT
          });
          await expect(roomPage2.getMessageByEventId(messageEventId!).locator).toHaveCount(0);
          expect(realtimeReconnects).toBe(0);

          // User A's clickable display-name button is gone (the actor is gone).
          await expect(
            page2.locator('[role="article"]').getByRole('button', { name: userA.displayName })
          ).not.toBeVisible();
        }
      );
    });

    test('a DM with a deleted partner keeps tombstones and shows a notice', async ({
      page,
      browser,
      serverURL
    }) => {
      const userA = await createAndLoginTestUser(page);

      await withServerUser(browser!, serverURL, async ({ page: pageB, user: userB }) => {
        const roomB = await new DMPage(pageB).startConversation(userA.login);
        const body = `Goodbye at ${Date.now()}`;
        const sent = await roomB.sendMessage(body);
        const eventId = await sent.getEventId();
        expect(eventId).not.toBeNull();

        const dmA = new DMPage(page);
        await dmA.goto();
        await dmA.expectConversationVisible(userB.displayName);
        const roomA = await dmA.openConversation(userB.displayName);
        await expect(page).toHaveURL(new RegExp(`/user/${userB.id}$`));
        await roomA.expectMessageVisible(body);
        const notice = page.getByText('The other user has been deleted.', { exact: true });
        await expect(notice).toHaveCount(0);

        const accountPage = new AccountPage(pageB);
        await accountPage.goto();
        await accountPage.deleteAccount();

        // Without a reload, the viewer sees the deleted partner, not their own self-DM.
        const deletedRow = dmA.getConversation('[deleted user]');
        await expect(deletedRow).toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });
        await expect(deletedRow.getByTestId('you-badge')).toHaveCount(0);
        await expect(dmA.getConversation(userB.displayName)).not.toBeVisible();

        const tombstone = roomA.getMessageByEventId(eventId!).locator;
        await expect(tombstone).toContainText('This message has been deleted.');
        await expect(tombstone).not.toContainText(body);
        await expect(notice).toBeVisible();
        await expect(deletedRow).toHaveAttribute('href', `/chat/-/user/${userB.id}`);

        // A fresh snapshot keeps the same presentation.
        await page.reload();
        await expect(page).toHaveURL(new RegExp(`/user/${userB.id}$`));
        await expect(dmA.getConversation('[deleted user]')).toBeVisible({
          timeout: TIMEOUTS.UI_STANDARD
        });
        await expect(page.locator('nav a.sidebar-item [data-testid="you-badge"]')).toHaveCount(0);
        await expect(tombstone).toContainText('This message has been deleted.');
        await expect(notice).toBeVisible();
      });
    });

    test('join events from deleted users are hidden', async ({
      page,
      chatPage,
      browser,
      serverURL
    }) => {
      // User A loads the server
      await createAndLoginTestUser(page);
      await chatPage.goto();
      await chatPage.enterRoom('general');

      // User B opens the server (this creates a join event)
      await withServerUser(
        browser!,
        serverURL,
        async ({ page: page2, user: userB, chatPage: chatPage2 }) => {
          await chatPage2.enterRoom('general');
          await waitForRoomReady(page2, 'general');

          // User A should see User B's join event
          await expect(
            page.getByText(new RegExp(`${userB.displayName} joined the room`))
          ).toBeVisible();

          // User B deletes their account
          const accountPage2 = new AccountPage(page2);
          await accountPage2.goto();
          await accountPage2.deleteAccount();

          // Wait for server to confirm user deletion (replaces arbitrary timeout)
          await waitForUserDeletedViaConnect(page, userB.id!);

          // User A refreshes to see updated state
          await page.reload();
          await waitForRoomReady(page, 'general');

          // The historical membership fact remains stored, but its deleted actor
          // provides no useful timeline context and should not be rendered.
          await expect(page.getByText(/\[deleted user\] joined the room/)).not.toBeVisible();
          await expect(page.getByText(new RegExp(`${userB.displayName} joined`))).not.toBeVisible();
        }
      );
    });

    test('room member list shows correct members after user deletion', async ({
      page,
      chatPage,
      roomPage,
      browser,
      serverURL
    }) => {
      // Three user sessions and repeated room reloads can exceed the default CI deadline.
      test.setTimeout(60_000);

      // User A loads the server
      const userA = await createAndLoginTestUser(page);
      await chatPage.goto();
      await chatPage.enterRoom('general');

      // User B opens the server and enters the room
      await withServerUser(
        browser!,
        serverURL,
        async ({ page: page2, user: userB, chatPage: chatPage2, roomPage: roomPage2 }) => {
          await chatPage2.enterRoom('general');
          await waitForRoomReady(page2, 'general');

          // Both users should see member list with 3 members initially: e2eadmin
          // (bootstrap server owner) + userA + userB. Issue #330 / ADR-027:
          // bootstrap creates the primary server owned by e2eadmin, so they
          // count among general's members.
          await page.reload();
          await waitForRoomReady(page, 'general');
          await roomPage.openMembersPanel();
          await roomPage2.openMembersPanel();
          await expect(roomPage.memberCount).toHaveText('Members (3)');
          await expect(roomPage2.memberCount).toHaveText('Members (3)');

          // User A deletes their account
          const accountPage = new AccountPage(page);
          await accountPage.goto();
          await accountPage.deleteAccount();

          // Wait for server to confirm user deletion (replaces arbitrary timeout)
          await waitForUserDeletedViaConnect(page2, userA.id!);

          // User B refreshes to see updated state
          await page2.reload();
          await waitForRoomReady(page2, 'general');
          await roomPage2.openMembersPanel();

          // User B should see e2eadmin + themselves (not 0, not 3)
          await expect(roomPage2.memberCount).toHaveText('Members (2)', {
            timeout: TIMEOUTS.REALTIME_EVENT
          });

          // User B's name should still be visible in the member list
          await expect(page2.getByLabel('Members').getByText(userB.login)).toBeVisible();

          // User C joins to verify new members can still join and be listed
          await withServerUser(
            browser!,
            serverURL,
            async ({ page: page3, user: userC, chatPage: chatPage3, roomPage: roomPage3 }) => {
              await chatPage3.enterRoom('general');
              await waitForRoomReady(page3, 'general');
              await roomPage3.openMembersPanel();

              // User C should see 3 members (e2eadmin + User B + themselves)
              await expect(roomPage3.memberCount).toHaveText('Members (3)');

              // User B refreshes and should also see 3 members
              await page2.reload();
              await waitForRoomReady(page2, 'general');
              await roomPage2.openMembersPanel();
              await expect(roomPage2.memberCount).toHaveText('Members (3)');

              // Both User B and User C should be visible in the member list
              await expect(page2.getByLabel('Members').getByText(userB.login)).toBeVisible();
              await expect(page2.getByLabel('Members').getByText(userC.login)).toBeVisible();
            }
          );
        }
      );
    });

    test('an open Files panel drops the files of a deleted user without a reload', async ({
      page,
      chatPage,
      roomPage,
      browser,
      serverURL
    }, testInfo) => {
      // User A posts a file with a name that no other test uses in this room.
      await createAndLoginTestUser(page);
      await chatPage.goto();
      await chatPage.enterRoom('general');
      const fileName = `deleted-user-file-${Date.now()}.jpg`;
      const filePath = testInfo.outputPath(fileName);
      copyFileSync('e2e/fixtures/brighton.jpg', filePath);
      await roomPage.sendAttachment(filePath, `File of a deleted user ${Date.now()}`);

      await withServerUser(browser!, serverURL, async ({ page: page2, chatPage: chatPage2 }) => {
        await page2.setViewportSize({ width: 1280, height: 820 });
        await chatPage2.enterRoom('general');
        await waitForRoomReady(page2, 'general');

        // User B opens the Files panel and sees the file.
        await (await roomHeaderAction(page2, 'Files')).click();
        const filesPanel = page2.locator('aside[aria-label="Room extras"] nav[aria-label="Files"]');
        const fileRow = filesPanel.getByTestId('room-file-row').filter({ hasText: fileName });
        await expect(fileRow).toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });

        // User A deletes their account.
        const accountPage = new AccountPage(page);
        await accountPage.goto();
        await accountPage.deleteAccount();

        // WITHOUT REFRESHING: the open panel loads again and the file is gone.
        await expect(fileRow).toHaveCount(0, { timeout: TIMEOUTS.REALTIME_EVENT });
        await expect(filesPanel).toBeVisible();
      });
    });

    test('an open pin list drops the pinned message of a deleted user without a reload', async ({
      page,
      chatPage,
      roomPage,
      browser,
      serverURL
    }) => {
      // User A posts a message. Members cannot pin, so the bootstrap owner pins it.
      await createAndLoginTestUser(page);
      await chatPage.goto();
      await chatPage.enterRoom('general');
      const messageText = `Pinned message of a deleted user ${Date.now()}`;
      const message = await roomPage.sendMessage(messageText);
      const messageEventId = await message.getEventId();
      expect(messageEventId).not.toBeNull();
      const roomId = await getRoomIdByNameViaConnect(page, 'general');
      await withBootstrapAdminRequest(serverURL, (adminRequest) =>
        connectPost(adminRequest, 'chatto.api.v1.RoomService/CreatePinnedMessage', {
          roomId,
          messageEventId: messageEventId!
        })
      );

      await withServerUser(browser!, serverURL, async ({ page: page2, chatPage: chatPage2 }) => {
        await page2.setViewportSize({ width: 1280, height: 820 });
        await chatPage2.enterRoom('general');
        await waitForRoomReady(page2, 'general');

        // User B opens Room information and sees the pinned message.
        // The new pin adds an unseen-pin note to the button's name, so match its start.
        const header = page2.getByTestId('room-main-pane').locator('[data-page-reveal]').first();
        const information = header.getByRole('button', { name: /^Room information/ });
        const disclosure = header.getByRole('button', { name: /^Actions for #/ });
        await expect(information.or(disclosure).first()).toBeVisible();
        if (!(await information.isVisible())) await disclosure.click();
        await information.click();
        const pin = page2
          .locator('aside[aria-label="Room extras"]')
          .locator(`[data-room-pin-id="${messageEventId}"]`);
        await expect(pin).toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });
        await expect(pin).toContainText(messageText);

        // User A deletes their account.
        const accountPage = new AccountPage(page);
        await accountPage.goto();
        await accountPage.deleteAccount();

        // WITHOUT REFRESHING: the pin list loads again without the message text.
        const extras = page2.locator('aside[aria-label="Room extras"]');
        await expect(extras.getByText(messageText)).toHaveCount(0, {
          timeout: TIMEOUTS.REALTIME_EVENT
        });
        await expect(extras).toBeVisible();
      });
    });
  });
});

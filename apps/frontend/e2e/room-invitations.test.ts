import { DMPage } from './pages/DMPage';
import { roomHeaderAction } from './pages/RoomPage';
import { withServerUser } from './fixtures/serverUser';
import { test, expect } from './setup';
import { createAndLoginTestUser } from './fixtures/testUser';
import { withBootstrapAdminRequest } from './fixtures/adminRequest';
import { connectPost, createRoomViaConnect, joinRoomViaConnect } from './fixtures/connectHelpers';
import { RoomPage } from './pages';
import { TIMEOUTS } from './constants';
import * as routes from './routes';

/** Exercise invitation UI against independent browser sessions and durable server state. */
for (const answer of ['accept', 'decline'] as const) {
  test(`invites a member to a hidden room, survives reload, and ${answer}s on mobile`, async ({
    page: senderPage,
    browser,
    serverURL
  }) => {
    test.setTimeout(60_000);
    const errors: string[] = [];
    const sender = await createAndLoginTestUser(senderPage);
    const recipientContext = await browser.newContext({ baseURL: serverURL });
    try {
      const recipientPage = await recipientContext.newPage();
      for (const page of [senderPage, recipientPage]) {
        page.on('pageerror', (error) => errors.push(error.stack ?? error.message));
        page.on('console', (message) => {
          if (message.type() === 'error') errors.push(message.text());
        });
      }
      const recipient = await createAndLoginTestUser(recipientPage);
      const additionalContext = await browser.newContext({ baseURL: serverURL });
      const additional = await createAndLoginTestUser(await additionalContext.newPage(), {
        loginPrefix: 'additional'
      });
      await additionalContext.close();
      const roomId = await withBootstrapAdminRequest(serverURL, async (admin) => {
        const { group } = await connectPost<{ group: { id: string } }>(
          admin,
          'chatto.admin.v1.AdminRoomLayoutService/CreateRoomGroup',
          { name: 'Invitation project' }
        );
        const id = await createRoomViaConnect(admin, 'Private invitation project', group.id);
        for (const [userId, permission, decision] of [
          [sender.id, 'room.invite', 'PERMISSION_DECISION_ALLOW'],
          [sender.id, 'room.remove-member', 'PERMISSION_DECISION_ALLOW'],
          [recipient.id, 'room.list', 'PERMISSION_DECISION_DENY'],
          [recipient.id, 'room.join', 'PERMISSION_DECISION_DENY']
        ]) {
          await connectPost(admin, 'chatto.admin.v1.AdminPermissionService/SetUserPermission', {
            userId,
            permission,
            decision,
            scope: { kind: 'PERMISSION_SCOPE_KIND_ROOM', id }
          });
        }
        return id;
      });
      await joinRoomViaConnect(senderPage, roomId);
      await senderPage.goto(routes.room(roomId));
      await recipientPage.goto(routes.serverOverview);
      await expect(
        recipientPage.getByRole('heading', { name: 'Overview', exact: true })
      ).toBeVisible();
      const recipientRoom = recipientPage
        .getByTestId('server-sidebar')
        .locator(`a[href="${routes.room(roomId)}"]`);
      await expect(recipientRoom).not.toBeAttached();
      await expect(
        recipientPage.getByRole('button', { name: 'Invitation project', exact: true })
      ).not.toBeVisible();

      const senderRoom = senderPage.locator(`a[href="${routes.room(roomId)}"]`);
      await senderRoom.click({ button: 'right' });
      await senderPage.getByRole('menuitem', { name: 'Invite member', exact: true }).click();
      const dialog = senderPage.getByRole('dialog', {
        name: 'Invite members to #Private invitation project'
      });
      await dialog.getByRole('combobox', { name: 'Members' }).fill(recipient.login);
      await dialog.getByRole('option').click();
      await expect(
        dialog.getByRole('button', { name: `Remove ${recipient.displayName}`, exact: true })
      ).toBeVisible();
      await dialog.getByRole('combobox', { name: 'Members' }).fill(additional.login);
      await dialog.getByRole('option').click();
      await expect(dialog.getByTestId('combobox-selection')).toHaveCount(2);
      if (answer === 'accept') {
        await senderPage.screenshot({
          animations: 'disabled',
          path: test.info().outputPath('invite-members-desktop.png')
        });
        await senderPage.emulateMedia({ colorScheme: 'dark' });
        await expect(senderPage.locator('html')).toHaveAttribute('data-theme', 'dark');
        await senderPage.screenshot({
          animations: 'disabled',
          path: test.info().outputPath('invite-members-dark.png')
        });
        await senderPage.setViewportSize({ width: 390, height: 844 });
        await expect(
          dialog.getByRole('button', { name: 'Send invitations', exact: true })
        ).toBeInViewport();
        await expect(dialog.getByRole('combobox', { name: 'Members' })).toBeInViewport();
        await senderPage.screenshot({
          animations: 'disabled',
          path: test.info().outputPath('invite-members-mobile.png')
        });
        await senderPage.setViewportSize({ width: 1280, height: 900 });
      }
      await dialog.getByRole('button', { name: 'Send invitations', exact: true }).click();
      await expect(dialog).not.toBeVisible();
      const sent = await connectPost<{ invitations: { recipientId: string }[] }>(
        senderPage,
        'chatto.api.v1.RoomInvitationService/ListRoomInvitations',
        { sent: true, pendingOnly: true }
      );
      expect(sent.invitations.map((invitation) => invitation.recipientId)).toEqual(
        expect.arrayContaining([recipient.id, additional.id])
      );

      await expect(recipientRoom).toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });
      await expect(recipientRoom.getByRole('img', { name: 'You have been invited' })).toBeVisible();
      await expect(
        recipientPage.getByRole('button', { name: 'Invitation project', exact: true })
      ).toBeVisible();
      const overviewInvitation = recipientPage
        .getByRole('listitem')
        .filter({ hasText: 'Private invitation project' });
      await expect(overviewInvitation.getByText('Invited', { exact: true })).toBeVisible();
      await recipientPage.screenshot({
        animations: 'disabled',
        path: test.info().outputPath('overview-room-invitation.png')
      });
      await overviewInvitation.getByRole('link').click();
      const welcome = recipientPage.getByTestId('room-invitation-preview');
      await expect(welcome).toBeVisible();
      await expect(welcome).toContainText(sender.displayName);
      const invitationNotifications = async () => {
        const response = await connectPost<{
          occurrences: {
            id: string;
            unread: boolean;
            signal?: { roomInvitationReceived?: { room?: { id: string } } };
          }[];
        }>(recipientPage, 'chatto.api.v1.NotificationService/ListNotificationOccurrences', {});
        return (response.occurrences ?? []).filter(
          (item) => item.signal?.roomInvitationReceived?.room?.id === roomId
        );
      };
      // A plain room URL (including a push destination) does not answer or read the invite.
      await expect
        .poll(async () => (await invitationNotifications()).filter((item) => item.unread).length)
        .toBe(1);
      await expect(recipientRoom.getByTestId('room-notification-badge')).toBeVisible();
      if (answer === 'accept') {
        await recipientPage.goto(routes.settingsNotifications);
        const invitationPolicy = recipientPage.locator(
          'td[data-notification-field="roomInvitations"][data-notification-scope="server"] button'
        );
        await expect(invitationPolicy).toHaveAttribute('aria-label', /Push notification/);
        await expect(
          recipientPage.locator(
            `td[data-notification-field="roomInvitations"][data-notification-scope="room:${roomId}"] button`
          )
        ).toBeEnabled();
        await recipientPage.screenshot({
          animations: 'disabled',
          path: test.info().outputPath('room-invitation-preferences.png')
        });
      }
      await recipientPage.goto(routes.notifications);
      const notification = recipientPage
        .getByTestId('notification-group')
        .filter({ hasText: 'invited you to a room' });
      await expect(notification).toContainText(sender.displayName);
      await recipientPage.screenshot({
        animations: 'disabled',
        path: test.info().outputPath('room-invitation-notification.png')
      });
      await notification.locator(':scope > button').click();
      await expect(recipientPage).toHaveURL(new RegExp(`${routes.room(roomId)}$`));
      await expect(welcome).toBeVisible();
      await expect
        .poll(async () => {
          const items = await invitationNotifications();
          return items.length === 1 && !items[0]?.unread;
        })
        .toBe(true);
      await expect(recipientRoom.getByTestId('room-notification-badge')).not.toBeVisible();
      await welcome.getByTestId('user-identity').click();
      await expect(recipientPage.getByRole('dialog')).toContainText(sender.displayName);
      await recipientPage.getByRole('button', { name: 'View profile', exact: true }).click();
      const profile = recipientPage.getByRole('dialog', { name: 'View profile', exact: true });
      await expect(profile.getByTestId('profile-user-card')).toContainText(sender.displayName);
      await recipientPage.screenshot({
        animations: 'disabled',
        path: test.info().outputPath('inviter-profile.png')
      });
      await recipientPage.keyboard.press('Escape');
      await expect(profile).not.toBeVisible();
      await welcome.getByTestId('user-identity').click();
      await recipientPage.getByRole('button', { name: 'Open conversation', exact: true }).click();
      await expect(recipientPage).toHaveURL(new RegExp(`/user/${sender.id}$`));
      await expect(new RoomPage(recipientPage).messageInput).toBeVisible();
      await recipientPage.goto(routes.room(roomId));
      await expect(welcome).toBeVisible();
      await expect(welcome).toContainText('Expires on');
      await recipientPage.reload();
      await expect(welcome).toBeVisible();
      await recipientPage.setViewportSize({ width: 390, height: 844 });
      await expect(welcome.getByRole('button', { name: 'Accept invitation' })).toBeInViewport();
      await expect(welcome.getByRole('button', { name: 'Decline', exact: true })).toBeInViewport();
      await recipientPage.screenshot({
        animations: 'disabled',
        path: test.info().outputPath('invitation-welcome.png')
      });
      await welcome
        .getByRole('button', {
          name: answer === 'accept' ? 'Accept invitation' : 'Decline',
          exact: true
        })
        .click();
      if (answer === 'decline') {
        const confirmation = recipientPage.getByRole('dialog');
        await expect(confirmation).toContainText(
          'You will need a new invitation to join this room.'
        );
        await recipientPage.screenshot({
          animations: 'disabled',
          path: test.info().outputPath('decline-invitation-confirmation.png')
        });
        await confirmation.getByRole('button', { name: 'Decline invitation', exact: true }).click();
      }
      await expect(welcome).not.toBeVisible();
      await expect.poll(async () => (await invitationNotifications()).length).toBe(0);
      if (answer === 'accept') {
        await expect
          .poll(async () => {
            const result = await connectPost<{ room: { viewerState: { isMember: boolean } } }>(
              recipientPage,
              'chatto.api.v1.RoomDirectoryService/GetRoom',
              { roomId }
            );
            return result.room.viewerState.isMember;
          })
          .toBe(true);
        await recipientPage.reload();
        await expect(new RoomPage(recipientPage).messageInput).toBeVisible();
        await expect(recipientPage.getByTestId('room-invitation-preview')).not.toBeVisible();

        await recipientPage.setViewportSize({ width: 1280, height: 900 });
        await recipientPage.goto(routes.serverOverview);
        await expect(
          recipientPage.getByRole('heading', { name: 'Overview', exact: true })
        ).toBeVisible();

        await recipientRoom.click({ button: 'right' });
        await recipientPage.getByRole('menuitem', { name: 'Leave room', exact: true }).click();
        const leaveConfirmation = recipientPage.getByRole('dialog');
        await expect(leaveConfirmation).toContainText(
          'You will need a new invitation to join this room.'
        );
        await leaveConfirmation.getByRole('button', { name: 'Cancel', exact: true }).click();

        // Cache the disabled result while the recipient is still a room member.
        await senderRoom.click({ button: 'right' });
        await senderPage.getByRole('menuitem', { name: 'Invite member', exact: true }).click();
        await dialog.getByRole('combobox', { name: 'Members' }).fill(recipient.login);
        await expect(dialog.getByRole('option')).toBeDisabled();
        await expect(dialog.getByRole('option')).toContainText('Already in this room');
        await senderPage.screenshot({
          animations: 'disabled',
          path: test.info().outputPath('invite-existing-member.png')
        });
        await dialog.getByRole('combobox', { name: 'Members' }).press('Escape');
        await dialog.getByRole('button', { name: 'Cancel', exact: true }).click();
        await expect(dialog).not.toBeVisible();

        // The sender's direct room grant applies without privileged mode.
        await expect(senderPage.getByTestId('privileged-mode-toggle')).not.toBeVisible();
        await connectPost(senderPage, 'chatto.api.v1.RoomService/RemoveUser', {
          roomId,
          userId: recipient.id,
          reason: 'Invitation regression test'
        });

        // The same query must find the removed member without reloading the sender.
        await senderRoom.click({ button: 'right' });
        await senderPage.getByRole('menuitem', { name: 'Invite member', exact: true }).click();
        await dialog.getByRole('combobox', { name: 'Members' }).fill(recipient.login);
        await expect(dialog.getByRole('option')).toBeVisible();
        await dialog.getByRole('option').click();
        await dialog.getByRole('button', { name: 'Send invitations', exact: true }).click();
        await expect(dialog).not.toBeVisible();
      } else {
        await expect(recipientRoom).not.toBeAttached();
        await recipientPage.setViewportSize({ width: 1280, height: 900 });
        await expect(
          recipientPage.getByRole('button', { name: 'Invitation project', exact: true })
        ).not.toBeVisible();
        // Verify durable removal independently of the server's last-room redirect.
        await recipientPage.goto(routes.serverOverview);
        await recipientPage.reload();
        await expect(
          recipientPage.getByRole('heading', { name: 'Overview', exact: true })
        ).toBeVisible();
        await expect(recipientRoom).not.toBeAttached();
        await expect(
          recipientPage.getByRole('button', { name: 'Invitation project', exact: true })
        ).not.toBeVisible();
        await expect(welcome).not.toBeVisible();
        await expect.poll(async () => (await invitationNotifications()).length).toBe(0);
      }
      expect(errors).toEqual([]);
    } finally {
      await recipientContext.close();
    }
  });
}

test('a conversation participant can remove the creator without a suspension and then leave', async ({
  page,
  browser,
  serverURL
}) => {
  const other = await browser.newContext({ baseURL: serverURL });
  try {
    const peer = await other.newPage();
    const errors: string[] = [];
    for (const client of [page, peer]) {
      client.on('pageerror', (error) => errors.push(error.message));
      client.on('console', (message) => {
        if (message.type() === 'error') errors.push(message.text());
      });
    }
    const creator = await createAndLoginTestUser(page);
    const participant = await createAndLoginTestUser(peer, { loginPrefix: 'peer' });
    await Promise.all([page.goto(routes.serverOverview), peer.goto(routes.serverOverview)]);
    await page.getByTestId('new-conversation-button').click();
    const create = page.getByRole('dialog', { name: 'New group conversation' });
    await expect(create.getByRole('radio')).toHaveCount(0);
    await expect(create.getByRole('combobox')).toHaveCount(1);
    await expect(create.getByRole('textbox', { name: 'Room name' })).not.toBeAttached();
    await create.getByRole('combobox', { name: 'Add people' }).fill(participant.login);
    await create.getByRole('option').click();
    await create.getByRole('button', { name: 'Start conversation' }).click();
    await expect(new RoomPage(page).messageInput).toBeVisible();
    const href = new URL(page.url()).pathname;
    const link = `a[href="${href}"]`;
    const creatorLink = page.getByTestId('server-sidebar').locator(link);
    const peerLink = peer.getByTestId('server-sidebar').locator(link);
    await peerLink.click();
    await expect(peer.getByTestId('room-invitation-preview')).not.toBeAttached();
    const addition = page
      .locator('[data-event-id]')
      .filter({ hasText: `${creator.displayName} added ${participant.displayName}` });
    await expect(addition).toHaveCount(1);
    await page.reload();
    await expect(addition).toHaveCount(1);
    await expect(peerLink).toContainText(creator.displayName);
    await expect(creatorLink).toContainText(participant.displayName);

    const room = new RoomPage(peer);
    // The author menu also works before the viewer opens the member list.
    const message = 'Welcome to the conversation';
    await new RoomPage(page).sendMessage(message);
    const remove = peer.getByRole('button', { name: 'Remove from conversation', exact: true });
    const moderate = peer.getByRole('button', { name: 'Moderate…' });
    await room
      .getMessage(message)
      .locator.locator('button')
      .filter({ hasText: creator.displayName })
      .click();
    await expect(remove).toBeVisible();
    await expect(moderate).not.toBeAttached();
    await peer.keyboard.press('Escape');
    await expect(remove).not.toBeAttached();

    await room.expectMemberVisible(creator.login);
    await room.memberList
      .getByRole('button', { name: `View profile of ${creator.displayName}` })
      .click();
    await expect(remove).toBeVisible();
    await expect(moderate).not.toBeAttached();
    await remove.click();
    const confirm = peer.getByRole('dialog', { name: 'Remove from conversation' });
    await expect(confirm).toContainText('They can be added again.');
    await confirm.getByRole('button', { name: 'Remove from conversation' }).click();
    await expect(room.getMember(creator.login)).not.toBeAttached();
    await expect(creatorLink).not.toBeAttached();
    await expect(peerLink).not.toContainText(creator.displayName);
    await expect(room.messageInput).toBeVisible();
    const removal = peer.locator('[data-event-id]').filter({
      hasText: `${participant.displayName} removed ${creator.displayName}`
    });
    await expect(removal).toBeVisible();
    await peer.reload();
    await expect(removal).toBeVisible();

    // The last member can leave from the sidebar using the participant-based title.
    await expect(peerLink).toContainText(participant.displayName);
    await peerLink.click({ button: 'right' });
    await peer.getByRole('menuitem', { name: 'Leave conversation', exact: true }).click();
    expect(errors).toEqual([]);
    const leave = peer.getByRole('dialog');
    await expect(leave).toContainText(
      `Are you sure you want to leave the conversation with ${participant.displayName} (You)?`
    );
    await leave.getByRole('button', { name: 'Leave conversation', exact: true }).click();
    await peer.waitForURL((url) => url.pathname !== href, { timeout: TIMEOUTS.REALTIME_EVENT });
    await expect(peerLink).not.toBeAttached();
    expect(errors).toEqual([]);
  } finally {
    await other.close();
  }
});

test('adding people from a DM adds both people and leaves the original DM intact', async ({
  page,
  browser,
  serverURL
}) => {
  test.setTimeout(60_000);
  await createAndLoginTestUser(page);
  await page.goto(routes.serverOverview);
  await withServerUser(browser, serverURL, async ({ user: partner, page: partnerPage }) => {
    await withServerUser(browser, serverURL, async ({ user: third, page: thirdPage }) => {
      const dm = await new DMPage(page).startConversation(partner.login);
      const original = page.url();
      const privateText = 'Only the original two can read this';
      await dm.sendMessage(privateText);
      const dialog = page.getByRole('dialog', { name: 'New group conversation' });
      await (await roomHeaderAction(page, 'Add people')).click();
      await expect(dialog).toContainText(partner.displayName);
      await dialog.getByRole('button', { name: 'Cancel' }).click();
      await expect(dialog).not.toBeVisible();
      await expect(page).toHaveURL(original);
      await (await roomHeaderAction(page, 'Add people')).click();
      await dialog.getByRole('combobox', { name: 'Add people' }).fill(third.login);
      await dialog.getByRole('option').click();
      await dialog.getByRole('button', { name: 'Start conversation' }).click();
      await expect(page).not.toHaveURL(original);
      await expect(new RoomPage(page).messageInput).toBeVisible();
      const path = new URL(page.url()).pathname;
      for (const recipient of [partnerPage, thirdPage]) {
        await recipient.getByTestId('server-sidebar').locator(`a[href="${path}"]`).click();
        await expect(recipient.getByTestId('room-invitation-preview')).not.toBeAttached();
        await expect(new RoomPage(recipient).messageInput).toBeVisible();
        await expect(recipient.getByText(privateText)).not.toBeAttached();
      }
      await page.goto(original);
      await expect(dm.getMessage(privateText).locator).toBeVisible();
    });
  });
});

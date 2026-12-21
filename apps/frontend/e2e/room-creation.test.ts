import { roomHeaderAction } from './pages/RoomPage';
import { expect, type Page } from '@playwright/test';
import { test } from './setup';
import { createAndLoginTestUser } from './fixtures/testUser';
import { TIMEOUTS } from './constants';
import { connectPost } from './fixtures/connectHelpers';
import { withBootstrapAdminRequest } from './fixtures/adminRequest';
import * as routes from './routes';

async function createMemberWithGroups(page: Page, serverURL: string, names: string[]) {
  const member = await createAndLoginTestUser(page);
  await withBootstrapAdminRequest(serverURL, async (admin) => {
    for (const name of names) {
      const { group } = await connectPost<{ group: { id: string } }>(
        admin,
        'chatto.admin.v1.AdminRoomLayoutService/CreateRoomGroup',
        { name }
      );
      await connectPost(admin, 'chatto.admin.v1.AdminPermissionService/SetUserPermission', {
        userId: member.id,
        permission: 'room.create',
        decision: 'PERMISSION_DECISION_ALLOW',
        scope: { kind: 'PERMISSION_SCOPE_KIND_GROUP', id: group.id }
      });
    }
  });
}

test('a member can choose a group and create a room from the directory toolbar', async ({
  page,
  serverURL,
  chatPage
}) => {
  await createMemberWithGroups(page, serverURL, ['Projects', 'Games']);
  await page.goto(routes.serverOverview);
  await expect(page.getByPlaceholder('Search rooms...')).not.toBeAttached();
  await page.getByRole('link', { name: 'Show all rooms' }).click();
  await expect(page).toHaveURL(routes.serverRooms);
  const search = page.getByPlaceholder('Search rooms...');
  await search.fill('  board-games  ');
  await page.getByRole('button', { name: 'New room', exact: true }).click();
  await page.getByRole('menuitem', { name: 'Games', exact: true }).click();
  await expect(page.getByRole('dialog', { name: 'New room in Games' })).toBeVisible();
  await expect(chatPage.roomNameInput).toHaveValue('board-games');
  await chatPage.roomFormSubmitButton.click();
  await page.getByRole('button', { name: 'Open room', exact: true }).click();
  await chatPage.expectRoomHeaderVisible('board-games');
  await expect(
    page.getByTestId('server-sidebar').getByRole('button', { name: 'New room in Games' })
  ).toBeVisible();
});

test('a member can discover an empty group and create its first room', async ({
  page,
  serverURL,
  chatPage
}) => {
  await createMemberWithGroups(page, serverURL, ['Projects']);
  await page.goto(routes.serverOverview);
  const sidebar = page.getByTestId('server-sidebar');
  await sidebar.getByRole('link', { name: 'Rooms', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Rooms', exact: true, level: 1 })).toBeVisible();
  await expect(sidebar.getByText('Projects', { exact: true })).not.toBeAttached();
  await page.getByPlaceholder('Search rooms...').fill('  board-night  ');
  const create = page.getByRole('button', { name: 'New room in Projects' });
  await expect(create).toHaveAccessibleDescription(
    'No rooms match. New room uses “board-night” as the name.'
  );
  await create.press('Enter');
  await expect(chatPage.roomNameInput).toHaveValue('board-night');
  await expect(chatPage.roomNameInput).toBeFocused();
  await chatPage.roomFormSubmitButton.click();
  const ready = page.getByRole('dialog', { name: '#board-night is ready' });
  await expect(ready.getByRole('combobox')).toBeFocused();
  await page.keyboard.press('Escape');
  await chatPage.expectRoomHeaderVisible('board-night');
  await expect(page.getByText('This is the beginning of this room.')).toBeVisible();
  await expect(sidebar.getByRole('button', { name: 'New room in Projects' })).toBeVisible();
});

test('creates a private room with a lock and shows it to a new member only after admission', async ({
  page,
  chatPage,
  browser,
  serverURL,
  serverAdminRoomsPage
}) => {
  const visitorContext = await browser.newContext({ baseURL: serverURL });
  try {
    const visitorPage = await visitorContext.newPage();
    const visitor = await createAndLoginTestUser(visitorPage, { loginPrefix: 'privatevisitor' });
    await visitorPage.goto(routes.serverOverview);
    await expect(visitorPage.getByRole('heading', { name: 'Overview', exact: true })).toBeVisible();
    await createAndLoginTestUser(page);
    await chatPage.goto();

    const roomName = 'Private project';
    await chatPage.openCreateRoomModal();
    const dialog = page.getByRole('dialog', { name: 'New room' });
    const chat = dialog.getByRole('radio', { name: 'Chat room' });
    const voice = dialog.getByRole('radio', { name: 'Voice room' });
    await expect(chat).toBeChecked();
    await expect(dialog.getByRole('radio')).toHaveCount(4);
    await expect(dialog.getByRole('combobox', { name: 'Invite people' })).not.toBeAttached();
    await chat.press('ArrowRight');
    await expect(voice).toBeChecked();
    await voice.press('ArrowLeft');
    await expect(chat).toBeChecked();
    await chatPage.roomNameInput.fill(roomName);
    await dialog.getByRole('radio', { name: /^Private/ }).click();
    await chatPage.roomFormSubmitButton.click();
    await page.getByRole('dialog').getByRole('button', { name: 'Open room settings' }).click();
    await expect(serverAdminRoomsPage.roomSettingsNameInput).toHaveValue(roomName);
    const response = await connectPost<{ rooms: { room: { id: string; name: string } }[] }>(
      page,
      'chatto.api.v1.RoomDirectoryService/ListRooms',
      {}
    );
    const roomId = response.rooms.find((entry) => entry.room.name === roomName)?.room.id;
    if (!roomId) throw new Error('The creator cannot find the private room in the directory.');
    const roomLink = `a[href="${routes.room(roomId)}"]`;
    await page.getByRole('link', { name: 'Back to Server' }).click();
    const creatorRoom = page.getByTestId('server-sidebar').locator(roomLink);
    await expect(creatorRoom.getByRole('img', { name: 'Private room' })).toBeVisible();
    await creatorRoom.click();
    await expect(
      page
        .getByRole('heading', { name: /Private project/ })
        .getByRole('img', { name: 'Private room' })
    ).toBeVisible();

    const visitorRoom = visitorPage.getByTestId('server-sidebar').locator(roomLink);
    await expect(visitorRoom).not.toBeAttached();
    await expect(visitorPage.getByText(roomName, { exact: true })).not.toBeAttached();
    await withBootstrapAdminRequest(serverURL, (admin) =>
      connectPost(admin, 'chatto.api.v1.RoomService/AddMember', {
        roomId,
        userId: visitor.id
      })
    );
    await expect(visitorRoom.getByRole('img', { name: 'Private room' })).toBeVisible({
      timeout: TIMEOUTS.REALTIME_EVENT
    });
  } finally {
    await visitorContext.close();
  }
});

test('creates and renames a flexible Unicode room name', async ({
  page,
  chatPage,
  serverAdminRoomsPage
}) => {
  await createAndLoginTestUser(page);
  await chatPage.goto();

  const roomName = 'Team chat 💬';
  await chatPage.openCreateRoomModal();
  await chatPage.roomNameInput.fill(roomName);
  await chatPage.roomFormSubmitButton.click();
  await page.getByRole('dialog').getByRole('button', { name: 'Open room settings' }).click();
  await expect(page.getByRole('dialog')).not.toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });
  await expect(serverAdminRoomsPage.roomSettingsNameInput).toHaveValue(roomName, {
    timeout: TIMEOUTS.REALTIME_EVENT
  });

  const renamedRoom = 'Team chat 💬 / updates!';
  await serverAdminRoomsPage.updateCurrentRoom(renamedRoom);
  await serverAdminRoomsPage.returnToOverview();
  await serverAdminRoomsPage.expectRoomVisible(renamedRoom, TIMEOUTS.REALTIME_EVENT);
});

test('room header shows channel description on desktop', async ({ page, chatPage }) => {
  await page.setViewportSize({ width: 1280, height: 720 });
  await createAndLoginTestUser(page);
  await chatPage.goto();

  const description = `Header description ${Date.now()}`;
  const describedRoom = await chatPage.createRoom(undefined, description);

  await chatPage.expectRoomHeaderVisible(describedRoom);
  await expect(page.getByText(description, { exact: true })).toBeVisible();

  const plainRoom = await chatPage.createRoom();

  await chatPage.expectRoomHeaderVisible(plainRoom);
  await expect(page.getByText(description, { exact: true })).not.toBeVisible();
});

test('create room with empty name has disabled submit button', async ({ page, chatPage }) => {
  await createAndLoginTestUser(page);
  await chatPage.goto();

  // Open the room creation modal
  await chatPage.openCreateRoomModal();

  // Submit button should be disabled when name is empty
  await chatPage.expectRoomSubmitDisabled();
});

test('create room with name exceeding max length shows error', async ({ page, chatPage }) => {
  await createAndLoginTestUser(page);
  await chatPage.goto();

  // Open the room creation modal
  await chatPage.openCreateRoomModal();

  // Fill in room name that exceeds 30 characters
  const longName = 'a'.repeat(31);
  await chatPage.roomNameInput.fill(longName);

  // The client mirrors the server's limit and keeps the invalid form local.
  await chatPage.expectValidationError('Room name cannot exceed 30 characters');
  await chatPage.expectRoomSubmitDisabled();
});

test('room settings reject a description exceeding the maximum length', async ({
  page,
  chatPage,
  serverAdminRoomsPage
}) => {
  await createAndLoginTestUser(page);
  await chatPage.goto();

  await chatPage.openCreateRoomModal();
  await chatPage.roomNameInput.fill('valid-room-name');
  await chatPage.roomFormSubmitButton.click();
  await page.getByRole('dialog').getByRole('button', { name: 'Open room settings' }).click();
  await expect(serverAdminRoomsPage.roomSettingsNameInput).toHaveValue('valid-room-name', {
    timeout: TIMEOUTS.REALTIME_EVENT
  });

  const longDescription = 'a'.repeat(501);
  await serverAdminRoomsPage.roomSettingsDescriptionInput.fill(longDescription);
  await serverAdminRoomsPage.roomDetailsSaveButton.click();

  await chatPage.expectValidationError('room description must be 500 characters or less');
});

test('can leave room immediately after creating it', async ({ page, chatPage }) => {
  await createAndLoginTestUser(page);
  await chatPage.goto();

  // Create a new room
  const roomName = await chatPage.createRoom();

  // Verify we're in the room
  await chatPage.expectRoomHeaderVisible(roomName);

  // Get the current URL to verify we leave
  const roomUrl = page.url();

  // Click the leave room button - should show confirmation modal
  await (await roomHeaderAction(page, 'Leave room')).click();
  await expect(page.getByRole('dialog')).toBeVisible();
  await expect(page.getByText(`Are you sure you want to leave`)).toBeVisible();

  // Confirm leave
  await page.getByRole('dialog').getByRole('button', { name: 'Leave room' }).click();

  // Should navigate away from the room to a different URL
  // Use a function predicate to wait for URL to change from the current room
  await page.waitForURL((url) => url.href !== roomUrl, { timeout: TIMEOUTS.REALTIME_EVENT });

  // The room should no longer appear in the sidebar (may need time to update)
  await expect(chatPage.roomList.getByRole('link', { name: `# ${roomName}` })).not.toBeVisible({
    timeout: TIMEOUTS.UI_STANDARD
  });
});

test('can cancel leaving a room', async ({ page, chatPage }) => {
  await createAndLoginTestUser(page);
  await chatPage.goto();

  // Create a new room
  const roomName = await chatPage.createRoom();

  // Verify we're in the room
  await chatPage.expectRoomHeaderVisible(roomName);

  // Get the current URL
  const roomUrl = page.url();

  // Click the leave room button - should show confirmation modal
  await (await roomHeaderAction(page, 'Leave room')).click();
  await expect(page.getByRole('dialog')).toBeVisible();

  // Cancel leave
  await page.getByRole('dialog').getByRole('button', { name: 'Cancel' }).click();

  // Modal should close
  await expect(page.getByRole('dialog')).not.toBeVisible();

  // Should still be in the same room
  expect(page.url()).toBe(roomUrl);
  await chatPage.expectRoomHeaderVisible(roomName);
});

test('create room form resets after creating a room', async ({
  page,
  chatPage,
  serverAdminRoomsPage
}) => {
  await createAndLoginTestUser(page);
  await chatPage.goto();

  // Open the room creation modal and create a room via UI
  await chatPage.openCreateRoomModal();
  await chatPage.roomNameInput.fill('first-room');
  await chatPage.roomFormSubmitButton.click();
  await page.getByRole('dialog').getByRole('button', { name: 'Open room settings' }).click();

  // Opening settings from the success step closes the dialog.
  await expect(page.getByRole('dialog')).not.toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });
  await expect(serverAdminRoomsPage.roomSettingsNameInput).toHaveValue('first-room', {
    timeout: TIMEOUTS.REALTIME_EVENT
  });

  // Open a fresh dialog from the directory.
  await page.goto(routes.serverRooms);
  await page.locator('[data-panel]').getByRole('button', { name: 'New room in Lobby' }).click();
  await expect(chatPage.roomNameInput).toHaveValue('');
});

test('freshly created room shows join event and Today header', async ({
  page,
  chatPage,
  roomPage
}) => {
  const testUser = await createAndLoginTestUser(page);
  await chatPage.goto();

  // Create a new room (automatically navigates to it)
  await chatPage.createRoom();

  // Should see the "Today" day separator
  await roomPage.expectDaySeparator('Today');

  // Should see the join event with the user's display name
  await expect(page.getByText(`${testUser.displayName} joined the room`)).toBeVisible();
});

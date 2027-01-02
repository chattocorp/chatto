/**
 * E2E tests for voice/video call integration.
 *
 * These tests configure the test server with LiveKit credentials via the
 * serverOptions fixture. Token generation is pure JWT signing (no real
 * LiveKit server needed). Actual WebRTC connections cannot be tested in
 * CI — these tests verify the signaling layer, UI visibility, and
 * ConnectRPC calls.
 *
 * Camera/video tests require an actual LiveKit connection (participant mode)
 * which is not available in CI. Camera toggle, video thumbnails, and device
 * menu camera section can only be tested manually with `mise dev-full`.
 */

import { roomHeaderAction } from './pages/RoomPage';
import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
import type { Page } from '@playwright/test';
import { test, expect } from './setup';
import { createAndLoginTestUser } from './fixtures/testUser';
import { withBootstrapAdminRequest } from './fixtures/adminRequest';
import { withServerUser } from './fixtures/serverUser';
import { waitForRoomReady } from './fixtures/realtimeSync';
import {
  connectPost,
  connectPostResponse,
  getDefaultRoomGroupIdViaConnect,
  getIdsFromUrlViaConnect,
  getRoomIdByNameViaConnect,
  joinRoomViaConnect
} from './fixtures/connectHelpers';
import { DMPage } from './pages/DMPage';
import { TIMEOUTS } from './constants';
import * as routes from './routes';

// Configure the test server with LiveKit credentials via the server fixture.
// This scopes the env vars to the spawned server process without polluting
// the worker's process.env (which would leak to other test files).
test.use({
  serverOptions: {
    env: {
      CHATTO_LIVEKIT_ENABLED: 'true',
      CHATTO_LIVEKIT_URL: 'ws://localhost:7880',
      CHATTO_LIVEKIT_API_KEY: 'devkey',
      CHATTO_LIVEKIT_API_SECRET: 'secret'
    }
  }
});

interface JoinCallResponse {
  joined?: boolean;
}

interface LeaveCallResponse {
  left?: boolean;
}

interface CreateCallTokenResponse {
  token?: string;
  e2eeKey?: string;
  callId?: string;
}

interface ListActiveCallsResponse {
  calls?: Array<{
    room?: { id?: string };
  }>;
}

interface ListCallParticipantsResponse {
  participants?: Array<{
    user?: { user?: { id?: string; displayName?: string; login?: string } };
  }>;
}

interface RuntimeConfigResponse {
  runtime?: {
    livekitUrl?: string;
  };
}

async function joinCallViaConnect(page: Page, roomId: string): Promise<boolean> {
  const data = await connectPost<JoinCallResponse>(
    page,
    'chatto.api.v1.VoiceCallService/JoinCall',
    { roomId }
  );
  return data.joined ?? false;
}

async function leaveCallViaConnect(page: Page, roomId: string): Promise<boolean> {
  const data = await connectPost<LeaveCallResponse>(
    page,
    'chatto.api.v1.VoiceCallService/LeaveCall',
    { roomId }
  );
  return data.left ?? false;
}

async function createCallTokenViaConnect(
  page: Page,
  roomId: string
): Promise<CreateCallTokenResponse> {
  return connectPost<CreateCallTokenResponse>(
    page,
    'chatto.api.v1.VoiceCallService/CreateCallToken',
    {
      roomId
    }
  );
}

async function listActiveCallRoomIdsViaConnect(page: Page): Promise<string[]> {
  const data = await connectPost<ListActiveCallsResponse>(
    page,
    'chatto.api.v1.VoiceCallService/ListActiveCalls'
  );
  return (data.calls ?? []).flatMap((call) => (call.room?.id ? [call.room.id] : []));
}

async function listCallParticipantsViaConnect(
  page: Page,
  roomId: string
): Promise<ListCallParticipantsResponse['participants']> {
  const data = await connectPost<ListCallParticipantsResponse>(
    page,
    'chatto.api.v1.VoiceCallService/ListCallParticipants',
    { roomId }
  );
  return data.participants ?? [];
}

/**
 * Wait for the join request that a click on a call indicator sends. The test
 * server has no LiveKit, so the join then fails and the viewer stays an
 * observer of the call.
 */
function waitForJoinRequest(page: Page) {
  return page.waitForRequest((request) => request.url().endsWith('VoiceCallService/JoinCall'));
}

async function openCallTab(page: Page) {
  await (await roomHeaderAction(page, 'Call')).click();
}

test.describe('Voice calls', () => {
  test('call tab appears in room sidebar toggle', async ({ page, chatPage }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();
    await chatPage.enterRoom('general');

    const callTab = await roomHeaderAction(page, 'Call');
    await expect(callTab).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });
  });

  test('a Call room opens wide and its chat view uses the call sidebar', async ({
    page,
    serverURL
  }) => {
    await createAndLoginTestUser(page);
    const { room } = await withBootstrapAdminRequest(serverURL, async (admin) =>
      connectPost<{ room: { id: string } }>(admin, 'chatto.api.v1.RoomService/CreateRoom', {
        name: 'voice-lounge',
        groupId: await getDefaultRoomGroupIdViaConnect(admin),
        format: RoomFormat.CALL
      })
    );
    await joinRoomViaConnect(page, room.id);
    const roomPath = routes.room(room.id);
    const widePane = page.locator('[data-room-call-wide]');
    const roomPane = page.getByTestId('room-main-pane');
    const header = roomPane.locator('[data-page-reveal]').first();

    for (const [width, sidebar] of [
      [1440, 'room-sidebar-desktop-pane'],
      [390, 'room-sidebar-mobile-pane']
    ] as const) {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(roomPath);
      await expect(widePane.getByRole('heading', { name: 'Call', exact: true })).toBeVisible();
      await expect(widePane.getByTestId('call-join-button')).toHaveText('Start call');
      await widePane.getByRole('button', { name: 'Hide room extras', exact: true }).click();
      await expect(page.getByTestId(sidebar)).toHaveCount(0);

      const callTab = await roomHeaderAction(page, 'Call');
      await expect(header.locator('button:visible:has([class~="icon-[uil--phone]"])')).toHaveCount(
        1
      );
      await expect(callTab).toHaveAttribute('aria-pressed', 'false');
      await callTab.click();
      await expect(page.getByTestId(sidebar).getByTestId('call-join-button')).toHaveText(
        'Start call'
      );
      await expect(roomPane).toBeVisible();
      await expect(page).toHaveURL(roomPath + '?view=chat');
      await expect(widePane).toHaveCount(0);
    }
  });

  test('call tab appears in DM rooms', async ({ page, browser, serverURL }) => {
    // Create two users
    await createAndLoginTestUser(page);

    await withServerUser(browser!, serverURL, async ({ user: userB }) => {
      // User A starts a DM with User B
      const dmPage = new DMPage(page);
      await dmPage.startConversation(userB.login);

      // The default DM profile narrows the header and can move Call behind Actions.
      await expect(page.getByTestId('room-sidebar-profile')).toBeVisible();
      const callTab = await roomHeaderAction(page, 'Call');
      await expect(callTab).toBeVisible({ timeout: TIMEOUTS.UI_STANDARD });
    });
  });

  test('an incoming DM call alert opens the room without joining', async ({
    page,
    chatPage,
    browser,
    serverURL
  }) => {
    const recipient = await createAndLoginTestUser(page);
    await chatPage.goto();
    await chatPage.enterRoom('general');
    await waitForRoomReady(page);

    const admissions: string[] = [];
    page.on('request', (request) => {
      if (/VoiceCallService\/(JoinCall|CreateCallToken)$/.test(request.url())) {
        admissions.push(request.url());
      }
    });

    await withServerUser(browser!, serverURL, async ({ page: caller, user: callerUser }) => {
      await new DMPage(caller).startConversation(recipient.login);
      const { roomId } = await getIdsFromUrlViaConnect(caller);
      await joinCallViaConnect(caller, roomId);

      const banner = page
        .getByRole('status')
        .filter({ has: page.getByRole('button', { name: 'Open room', exact: true }) });
      await expect(banner).toBeVisible();
      await banner.getByRole('button', { name: 'Open room' }).click();
      await expect(page).toHaveURL(new RegExp(`/chat/-/user/${callerUser.id}$`));
      await expect(banner).toBeHidden();
      const callHeader = page.getByTestId('room-call-header');
      await expect(
        callHeader.getByRole('button', { name: 'Join call', exact: true })
      ).toBeVisible();
      expect(await listCallParticipantsViaConnect(caller, roomId)).toHaveLength(1);
      expect(admissions).toEqual([]);
      await leaveCallViaConnect(caller, roomId);
      await expect(callHeader).toBeHidden();
    });
  });

  test('call token RPC returns a valid JWT', async ({ page, chatPage }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();
    await chatPage.enterRoom('general');
    const roomId = await getRoomIdByNameViaConnect(page, 'general');

    await expect(joinCallViaConnect(page, roomId)).resolves.toBe(true);

    const token = await createCallTokenViaConnect(page, roomId);
    expect(token.token).toBeTruthy();
    expect(token.e2eeKey).toBeTruthy();
    expect(token.callId).toBeTruthy();
    // JWT tokens have 3 base64url parts separated by dots
    expect(token.token!.split('.')).toHaveLength(3);
  });

  test('call token RPC requires room membership', async ({
    page,
    chatPage,
    browser,
    serverURL
  }) => {
    // User A loads the server and room
    await createAndLoginTestUser(page);
    await chatPage.goto();
    await chatPage.createRoom(`voice-private-${Date.now()}`);
    const { roomId } = await getIdsFromUrlViaConnect(page);
    await expect(joinCallViaConnect(page, roomId)).resolves.toBe(true);

    // User B is on the server but not a member of the newly created room.
    await withServerUser(browser!, serverURL, async ({ page: page2 }) => {
      const response = await connectPostResponse(
        page2,
        'chatto.api.v1.VoiceCallService/CreateCallToken',
        { roomId }
      );
      expect(response.ok()).toBe(false);
      expect(response.status()).toBe(403);
    });
  });

  test('active call room IDs return empty when no calls active', async ({ page, chatPage }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();

    await expect(listActiveCallRoomIdsViaConnect(page)).resolves.toEqual([]);
  });

  test('call icon appears and disappears via real-time events', async ({
    page,
    chatPage,
    browser,
    serverURL
  }) => {
    // User A loads the server and enters a room
    await createAndLoginTestUser(page);
    await chatPage.goto();
    const spaceId = await chatPage.getServerScopeId();
    await chatPage.enterRoom('general');
    const roomId = await getRoomIdByNameViaConnect(page, 'general');

    // The call icon should NOT be visible initially
    const callIcon = chatPage.roomList.getByTestId('room-call-icon');
    await expect(callIcon).not.toBeVisible();

    // User B joins the same server and room
    await withServerUser(browser!, serverURL, async ({ page: page2, user: userB }) => {
      await joinRoomViaConnect(page2, roomId);

      // Simulate User B joining a voice call via test webhook endpoint
      // (bypasses LiveKit HMAC — calls core.HandleCallParticipantJoined directly)
      await page.request.post('/webhooks/test/call-join', {
        data: {
          spaceId,
          roomId,
          userId: userB.id,
          displayName: userB.displayName,
          login: userB.login
        }
      });

      // User A should see the active-call icon appear
      await expect(callIcon).toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });

      // Simulate User B leaving the voice call
      await page.request.post('/webhooks/test/call-leave', {
        data: {
          spaceId,
          roomId,
          userId: userB.id
        }
      });

      // User A should see the active-call icon disappear
      // (handleLeave re-queries active call rooms, which returns [] since KV is now empty)
      await expect(callIcon).not.toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });
    });
  });

  test('call start and end appear in the room timeline without reload', async ({
    page,
    chatPage,
    browser,
    serverURL
  }) => {
    const alice = await createAndLoginTestUser(page);
    await chatPage.goto();
    await chatPage.enterRoom('general');
    const roomId = await getRoomIdByNameViaConnect(page, 'general');

    await withServerUser(browser!, serverURL, async ({ page: page2, chatPage: chatPage2 }) => {
      await chatPage2.enterRoom('general');

      await expect(joinCallViaConnect(page, roomId)).resolves.toBe(true);

      const startedRow = page2
        .locator('[data-event-id]')
        .filter({ hasText: `${alice.displayName} started a call in this room` });
      await expect(startedRow).toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });
      const joinRequest = waitForJoinRequest(page2);
      await startedRow.getByRole('button', { name: 'Join call' }).click();
      await joinRequest;
      await expect(page2.getByTestId('call-observer-panel')).toBeVisible({
        timeout: TIMEOUTS.REALTIME_EVENT
      });

      await expect(leaveCallViaConnect(page, roomId)).resolves.toBe(true);
      await expect(page2.getByText('The active call has ended', { exact: true })).toBeVisible({
        timeout: TIMEOUTS.REALTIME_EVENT
      });
      await expect(startedRow.getByRole('button', { name: 'Join call' })).not.toBeVisible();
    });
  });

  test('call participants RPC returns participants after webhook join', async ({
    page,
    chatPage,
    browser,
    serverURL
  }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();
    const spaceId = await chatPage.getServerScopeId();
    await chatPage.enterRoom('general');
    const roomId = await getRoomIdByNameViaConnect(page, 'general');

    // Initially empty
    await expect(listCallParticipantsViaConnect(page, roomId)).resolves.toEqual([]);

    // Create User B and have them join
    await withServerUser(browser!, serverURL, async ({ page: page2, user: userB }) => {
      await joinRoomViaConnect(page2, roomId);

      // Simulate join via webhook test endpoint
      await page.request.post('/webhooks/test/call-join', {
        data: {
          spaceId,
          roomId,
          userId: userB.id,
          displayName: userB.displayName,
          login: userB.login
        }
      });

      // Query participants — should now include User B
      const afterParticipants = await listCallParticipantsViaConnect(page, roomId);
      expect(afterParticipants).toHaveLength(1);
      expect(afterParticipants[0].user?.id).toBe(userB.id);
      expect(afterParticipants[0].user?.login).toBe(userB.login);

      // Simulate leave
      await page.request.post('/webhooks/test/call-leave', {
        data: { spaceId, roomId, userId: userB.id }
      });

      // Query again — should be empty
      await expect(listCallParticipantsViaConnect(page, roomId)).resolves.toEqual([]);
    });
  });

  test('observer panel appears when another user joins a call', async ({
    page,
    chatPage,
    browser,
    serverURL
  }) => {
    // User A loads the server and enters a room
    await createAndLoginTestUser(page);
    await chatPage.goto();
    const spaceId = await chatPage.getServerScopeId();
    await chatPage.enterRoom('general');
    const roomId = await getRoomIdByNameViaConnect(page, 'general');

    // Observer panel should NOT be visible initially
    await expect(page.getByTestId('call-observer-panel')).not.toBeVisible();

    // User B joins the same server and room
    await withServerUser(browser!, serverURL, async ({ page: page2, user: userB }) => {
      await joinRoomViaConnect(page2, roomId);

      // Simulate User B joining a voice call via test webhook endpoint
      await page.request.post('/webhooks/test/call-join', {
        data: {
          spaceId,
          roomId,
          userId: userB.id,
          displayName: userB.displayName,
          login: userB.login
        }
      });

      await openCallTab(page);

      // User A should see the call sidebar observer state with a Join button
      const observerPanel = page.getByTestId('call-observer-panel');
      await expect(observerPanel).toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });
      await expect(page.getByTestId('call-join-button')).toBeVisible();

      // User A should see User B's display name in the participant list
      await expect(observerPanel.getByTitle(userB.displayName, { exact: true })).toBeVisible();

      // Simulate User B leaving — the open call tab falls back to its idle start-call state
      await page.request.post('/webhooks/test/call-leave', {
        data: { spaceId, roomId, userId: userB.id }
      });

      await expect(observerPanel.getByTitle(userB.displayName, { exact: true })).not.toBeVisible({
        timeout: TIMEOUTS.REALTIME_EVENT
      });
      await expect(page.getByTestId('call-join-button')).toHaveText('Start call');
    });
  });

  test('observer panel updates when participants join and leave', async ({
    page,
    chatPage,
    browser,
    serverURL
  }) => {
    // User A loads the server and enters a room
    await createAndLoginTestUser(page);
    await chatPage.goto();
    const spaceId = await chatPage.getServerScopeId();
    await chatPage.enterRoom('general');
    const roomId = await getRoomIdByNameViaConnect(page, 'general');

    await withServerUser(browser!, serverURL, async ({ page: page2, user: userB }) => {
      await joinRoomViaConnect(page2, roomId);

      await withServerUser(browser!, serverURL, async ({ page: page3, user: userC }) => {
        await joinRoomViaConnect(page3, roomId);

        // User B joins the call
        await page.request.post('/webhooks/test/call-join', {
          data: {
            spaceId,
            roomId,
            userId: userB.id,
            displayName: userB.displayName,
            login: userB.login
          }
        });

        await openCallTab(page);
        const observerPanel = page.getByTestId('call-observer-panel');

        await expect(observerPanel).toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });
        await expect(observerPanel.getByTitle(userB.displayName, { exact: true })).toBeVisible();

        // User C joins the call
        await page.request.post('/webhooks/test/call-join', {
          data: {
            spaceId,
            roomId,
            userId: userC.id,
            displayName: userC.displayName,
            login: userC.login
          }
        });

        // Both participants should be visible
        await expect(observerPanel.getByTitle(userC.displayName, { exact: true })).toBeVisible({
          timeout: TIMEOUTS.REALTIME_EVENT
        });
        await expect(observerPanel.getByTitle(userB.displayName, { exact: true })).toBeVisible();

        // User B leaves — User C should still be visible, panel still showing
        await page.request.post('/webhooks/test/call-leave', {
          data: { spaceId, roomId, userId: userB.id }
        });

        await expect(observerPanel.getByTitle(userB.displayName, { exact: true })).not.toBeVisible({
          timeout: TIMEOUTS.REALTIME_EVENT
        });
        await expect(observerPanel.getByTitle(userC.displayName, { exact: true })).toBeVisible();
        await expect(observerPanel).toBeVisible();

        // User C leaves — the open call tab falls back to its idle start-call state
        await page.request.post('/webhooks/test/call-leave', {
          data: { spaceId, roomId, userId: userC.id }
        });

        await expect(observerPanel.getByTitle(userC.displayName, { exact: true })).not.toBeVisible({
          timeout: TIMEOUTS.REALTIME_EVENT
        });
        await expect(page.getByTestId('call-join-button')).toHaveText('Start call');
      });
    });
  });

  test('active-call icon appears in room list sidebar during active call', async ({
    page,
    chatPage,
    browser,
    serverURL
  }) => {
    // User A loads the server and enters a room
    await createAndLoginTestUser(page);
    await chatPage.goto();
    const spaceId = await chatPage.getServerScopeId();
    await chatPage.enterRoom('general');
    const roomId = await getRoomIdByNameViaConnect(page, 'general');

    // No active-call icon in sidebar initially
    const roomList = chatPage.roomList;
    const callIcon = roomList.getByTestId('room-call-icon');
    await expect(callIcon).not.toBeVisible();

    await withServerUser(browser!, serverURL, async ({ page: page2, user: userB }) => {
      await joinRoomViaConnect(page2, roomId);

      // Simulate User B joining a voice call
      await page.request.post('/webhooks/test/call-join', {
        data: {
          spaceId,
          roomId,
          userId: userB.id,
          displayName: userB.displayName,
          login: userB.login
        }
      });

      // Active-call icon with phone pulse twin should appear in sidebar
      await expect(callIcon).toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });
      await expect(callIcon.locator('[class~="icon-[uil--phone]"]').first()).toBeVisible();
      await expect(callIcon.getByTestId('active-call-pulse-icon')).toBeVisible();

      const joinRequest = waitForJoinRequest(page);
      await callIcon.click();
      await joinRequest;
      await expect(page.getByTestId('call-observer-panel')).toBeVisible({
        timeout: TIMEOUTS.REALTIME_EVENT
      });

      // Simulate User B leaving — active-call icon should disappear
      await page.request.post('/webhooks/test/call-leave', {
        data: { spaceId, roomId, userId: userB.id }
      });

      await expect(callIcon).not.toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });
    });
  });

  test('a newly registered user sees an existing call after joining its room', async ({
    page,
    chatPage,
    browser,
    serverURL
  }) => {
    const alice = await createAndLoginTestUser(page);
    await chatPage.goto();
    const roomName = `call-visibility-${Date.now()}`;
    await chatPage.createRoom(roomName);
    const { roomId } = await getIdsFromUrlViaConnect(page);

    // Start the call before the second account exists, so it cannot receive
    // the call-start event as a live update after joining the room.
    await expect(joinCallViaConnect(page, roomId)).resolves.toBe(true);

    await withServerUser(browser!, serverURL, async ({ page: page2, chatPage: chatPage2 }) => {
      // Complete the initial snapshot while still outside the call's room.
      // Otherwise a late snapshot can include the call and mask a missing
      // membership-triggered refresh.
      await chatPage2.enterRoom('general');
      await waitForRoomReady(page2);
      let reconnects = 0;
      let reloads = 0;
      const errors: string[] = [];
      page2.on('websocket', () => reconnects++);
      page2.on('load', () => reloads++);
      page2.on('pageerror', (error) => errors.push(error.message));

      const room = chatPage2.roomList.getByRole('link', { name: `# ${roomName}` });
      const callIcon = room.getByTestId('room-call-icon');
      await expect(callIcon).not.toBeVisible();

      await expect(listActiveCallRoomIdsViaConnect(page2)).resolves.toEqual([]);

      await joinRoomViaConnect(page2, roomId);

      await expect(room).toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });
      await expect(callIcon).toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });
      await expect(callIcon.getByTestId('active-call-pulse-icon')).toBeVisible();

      await chatPage2.enterRoom(roomName);
      const callTab = await roomHeaderAction(page2, 'Call');
      await expect(callTab.getByTestId('active-call-pulse-icon')).toBeVisible({
        timeout: TIMEOUTS.REALTIME_EVENT
      });
      // The click below joins the call, which opens a LiveKit socket.
      expect(reconnects).toBe(0);
      expect(reloads).toBe(0);
      expect(errors).toEqual([]);

      const joinRequest = waitForJoinRequest(page2);
      await callTab.click();
      await joinRequest;

      const observerPanel = page2.getByTestId('call-observer-panel');
      await expect(observerPanel).toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });
      await expect(observerPanel.getByTitle(alice.displayName, { exact: true })).toBeVisible();
      await expect(page2.getByTestId('call-join-button')).toHaveText('Join call');
    });
  });

  test('active-call icon and participant avatar appear for a DM participant', async ({
    page,
    chatPage,
    browser,
    serverURL
  }) => {
    const userA = await createAndLoginTestUser(page);
    await chatPage.goto();

    await withServerUser(browser!, serverURL, async ({ page: page2, user: userB }) => {
      const roomB = await new DMPage(page2).startConversation(userA.login);
      await roomB.sendMessage(`seed DM call sidebar ${Date.now()}`);
      const { roomId } = await getIdsFromUrlViaConnect(page2);

      const dmRow = new DMPage(page).getConversation(userB.displayName);
      await expect(dmRow).toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });
      const callIcon = dmRow.getByTestId('room-call-icon');
      const callParticipants = dmRow.getByTestId('room-call-participants');
      await expect(callIcon).not.toBeVisible();
      await expect(callParticipants).not.toBeVisible();

      const joinResponse = await page.request.post('/webhooks/test/call-join', {
        data: {
          spaceId: 'DM',
          roomId,
          userId: userB.id,
          displayName: userB.displayName,
          login: userB.login
        }
      });
      expect(joinResponse.ok()).toBe(true);

      await expect(callIcon).toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });
      await expect(callIcon.getByTestId('active-call-pulse-icon')).toBeVisible();
      await expect(callParticipants).toBeVisible();
      await expect(callParticipants.getByTestId('room-call-participant-avatar')).toBeVisible();

      const leaveResponse = await page.request.post('/webhooks/test/call-leave', {
        data: { spaceId: 'DM', roomId, userId: userB.id }
      });
      expect(leaveResponse.ok()).toBe(true);

      await expect(callIcon).not.toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });
      await expect(callParticipants).not.toBeVisible();
    });
  });

  test('active-call icon appears when the DM participant opens Chatto after the call starts', async ({
    page,
    chatPage,
    browser,
    serverURL
  }) => {
    const userB = await createAndLoginTestUser(page);
    await chatPage.goto();

    await withServerUser(browser!, serverURL, async ({ page: page2, user: userA }) => {
      const roomA = await new DMPage(page2).startConversation(userB.login);
      await roomA.sendMessage(`seed offline DM call indicator ${Date.now()}`);
      const { roomId } = await getIdsFromUrlViaConnect(page2);

      await expect(new DMPage(page).getConversation(userA.displayName)).toBeVisible({
        timeout: TIMEOUTS.REALTIME_EVENT
      });
      await page.close();

      const joinResponse = await page2.request.post('/webhooks/test/call-join', {
        data: {
          spaceId: 'DM',
          roomId,
          userId: userA.id,
          displayName: userA.displayName,
          login: userA.login
        }
      });
      expect(joinResponse.ok()).toBe(true);

      const reopenedPage = await page.context().newPage();
      await reopenedPage.goto('/chat');

      const dmRow = new DMPage(reopenedPage).getConversation(userA.displayName);
      await expect(dmRow).toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });
      await expect(dmRow.getByTestId('room-call-icon')).toBeVisible({
        timeout: TIMEOUTS.REALTIME_EVENT
      });
      await expect(dmRow.getByTestId('room-call-participants')).toBeVisible();
    });
  });

  test('livekitUrl is exposed in instance info', async ({ page, chatPage }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();

    const data = await connectPost<RuntimeConfigResponse>(
      page,
      'chatto.api.v1.ServerService/GetRuntimeConfig'
    );
    expect(data.runtime?.livekitUrl).toBe('ws://localhost:7880');
  });
});

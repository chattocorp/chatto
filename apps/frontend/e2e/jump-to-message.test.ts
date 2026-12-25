import { expect, type Page } from '@playwright/test';
import { seedData, loginSeededUser } from './fixtures/seed';
import { test } from './setup';
import { createAndLoginTestUser } from './fixtures/testUser';
import {
  getIdsFromUrlViaConnect,
  postMessageViaConnect,
  postMessagesViaConnect,
  postReplyViaConnect,
  postThreadReplyViaConnect
} from './fixtures/connectHelpers';
import { TIMEOUTS } from './constants';
import * as routes from './routes';

const GET_ROOM_EVENTS_AROUND_ROUTE = '**/api/connect/chatto.api.v1.RoomService/GetRoomEventsAround';
const GET_THREAD_EVENTS_ROUTE = '**/api/connect/chatto.api.v1.ThreadService/GetThreadEvents';
const ASSET_FILE_ROUTE = '**/assets/files/**';

type DeferredRequest = {
  waitUntilBlocked: () => Promise<void>;
  waitUntilDelivered: () => Promise<void>;
  release: () => void;
};

async function deferNextResponse(page: Page, url: string): Promise<DeferredRequest> {
  let releaseRequest: (() => void) | undefined;
  let markBlocked: (() => void) | undefined;
  let markDelivered: (() => void) | undefined;
  const releaseGate = new Promise<void>((resolve) => {
    releaseRequest = resolve;
  });
  const blocked = new Promise<void>((resolve) => {
    markBlocked = resolve;
  });
  const delivered = new Promise<void>((resolve) => {
    markDelivered = resolve;
  });
  let deferred = false;

  await page.route(url, async (route) => {
    if (deferred) {
      await route.continue();
      return;
    }

    deferred = true;
    const response = await route.fetch();
    markBlocked?.();
    await releaseGate;
    await route.fulfill({ response });
    markDelivered?.();
  });

  return {
    waitUntilBlocked: () => blocked,
    waitUntilDelivered: () => delivered,
    release: () => releaseRequest?.()
  };
}

async function deferNextAroundRequest(page: Page): Promise<DeferredRequest> {
  return deferNextResponse(page, GET_ROOM_EVENTS_AROUND_ROUTE);
}

async function navigateClientSide(page: Page, href: string): Promise<void> {
  const link = page.getByTestId('e2e-client-navigation');
  await page.evaluate((target) => {
    document.querySelector('[data-testid="e2e-client-navigation"]')?.remove();
    const anchor = document.createElement('a');
    anchor.dataset.testid = 'e2e-client-navigation';
    anchor.href = target;
    anchor.textContent = 'Navigate';
    anchor.style.position = 'fixed';
    anchor.style.inset = '0 auto auto 0';
    anchor.style.zIndex = '2147483647';
    document.body.append(anchor);
  }, href);
  await link.click();
}

async function expectMessageCentered(page: Page, eventId: string): Promise<void> {
  const message = page.locator(`[data-event-id="${eventId}"]`);
  const container = page.getByTestId('messages-container').first();
  await expect(message).toBeVisible({ timeout: TIMEOUTS.COMPLEX_OPERATION });

  await expect(async () => {
    const messageBox = await message.boundingBox();
    const containerBox = await container.boundingBox();
    expect(messageBox).not.toBeNull();
    expect(containerBox).not.toBeNull();
    const messageCenter = messageBox!.y + messageBox!.height / 2;
    const containerCenter = containerBox!.y + containerBox!.height / 2;
    expect(Math.abs(messageCenter - containerCenter)).toBeLessThan(containerBox!.height / 6);
  }).toPass({ timeout: TIMEOUTS.UI_STANDARD, intervals: [100, 250, 500] });
}

async function clickReplyAttributionJump(page: Page, replyBody: string): Promise<void> {
  const replyAttribution = page
    .locator('[role="article"]', { hasText: replyBody })
    .getByTestId('reply-attribution');

  // The nested author button opens the user popover and stops propagation.
  // Click the left edge of the attribution container so the container's jump
  // handler receives the event.
  await replyAttribution.click({ position: { x: 8, y: 8 } });
}

async function gotoMessageAndWaitForTarget(
  page: Page,
  roomId: string,
  eventId: string,
  targetBody: string
): Promise<void> {
  await expect(async () => {
    await page.goto(routes.messageLink(roomId, eventId));
    await expect(page.locator('p', { hasText: targetBody })).toBeVisible({
      timeout: TIMEOUTS.UI_FAST
    });
  }).toPass({ timeout: TIMEOUTS.REALTIME_EVENT, intervals: [100, 250, 500, 1000] });
}

test.describe('jump to message', () => {
  // These tests post 60+ messages via API — needs more time than the default
  test.describe.configure({ timeout: 60_000 });

  test('clicking reply link on a message jumps to the referenced message', async ({
    page,
    chatPage,
    roomPage: _roomPage
  }) => {
    const scene = await seedData(page.request, { seed: 42, users: 1, rooms: 1, messages: 61 });
    await loginSeededUser(page.request, scene.users[0]);
    const roomId = scene.rooms[0].id;
    const targetBody = scene.messages[0].body;
    const targetEventId = scene.messages[0].id;
    const timestamp = Date.now();
    await chatPage.goto();
    await chatPage.enterRoom(scene.rooms[0].name);

    // Post a reply that references the target (the old message)
    const replyBody = `Reply pointing to target - ${timestamp}`;
    await postReplyViaConnect(page, roomId, replyBody, targetEventId);

    // Reload so we get a clean state with only the latest ~50 messages
    await page.reload();
    await page.waitForURL(/\/chat\/-\/[a-zA-Z0-9_-]+$/);

    // Wait for the reply message to be visible (it's in the latest batch)
    await expect(page.getByText(replyBody)).toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });

    // The target message should NOT be visible (it's too old, not in the loaded window).
    // Scope to <p> tags to avoid matching the reply attribution preview text.
    await expect(page.locator('p', { hasText: targetBody })).not.toBeVisible();

    // Click the reply link ("In reply to ...")
    await clickReplyAttributionJump(page, replyBody);

    // The target message should now be visible after the jump
    await expect(page.locator('p', { hasText: targetBody })).toBeVisible({
      timeout: TIMEOUTS.REALTIME_EVENT
    });

    // The "Jump to present" button should appear
    await expect(page.getByTestId('jump-to-present')).toBeVisible({
      timeout: TIMEOUTS.UI_STANDARD
    });

    // The latest filler messages should no longer be visible (cache was replaced)
    await expect(page.getByText(scene.messages[60].body)).not.toBeVisible();
  });

  test('posting from an older window shows the posted message', async ({
    page,
    chatPage,
    roomPage
  }) => {
    const scene = await seedData(page.request, { seed: 42, users: 1, rooms: 1, messages: 121 });
    await loginSeededUser(page.request, scene.users[0]);
    await chatPage.goto();
    await chatPage.enterRoom(scene.rooms[0].name);
    await gotoMessageAndWaitForTarget(
      page,
      scene.rooms[0].id,
      scene.messages[0].id,
      scene.messages[0].body
    );
    await expect(page.getByTestId('jump-to-present')).toBeVisible();

    const posted = `Posted from history - ${Date.now()}`;
    await roomPage.sendMessage(posted);

    await expect(page.locator('p', { hasText: posted })).toBeInViewport({
      timeout: TIMEOUTS.COMPLEX_OPERATION
    });
    await expect(page.locator('p', { hasText: scene.messages[120].body })).toBeVisible();
    await expect(page.getByTestId('jump-to-present')).not.toBeVisible();
  });

  test('a failed reply jump keeps the reading position', async ({
    page,
    chatPage,
    roomPage: _roomPage
  }) => {
    const scene = await seedData(page.request, { seed: 42, users: 1, rooms: 1, messages: 80 });
    await loginSeededUser(page.request, scene.users[0]);
    const roomId = scene.rooms[0].id;
    await chatPage.goto();
    await chatPage.enterRoom(scene.rooms[0].name);
    const replyBody = `Reply to an unavailable target - ${Date.now()}`;
    await postReplyViaConnect(page, roomId, replyBody, scene.messages[0].id);
    // Later messages keep the reply away from the bottom that the timeline follows.
    await postMessagesViaConnect(
      page,
      roomId,
      Array.from({ length: 25 }, (_, index) => `Later message ${index}`)
    );
    await page.reload();
    await expect(page.getByText('Later message 24')).toBeVisible({
      timeout: TIMEOUTS.REALTIME_EVENT
    });

    await page.route(GET_ROOM_EVENTS_AROUND_ROUTE, (route) =>
      route.fulfill({
        status: 404,
        contentType: 'application/json',
        body: JSON.stringify({ code: 'not_found', message: 'not found' })
      })
    );
    const reply = page.locator('[role="article"]', { hasText: replyBody });
    await page.getByTestId('messages-container').first().hover();
    await expect(async () => {
      await page.mouse.wheel(0, -200);
      await expect(reply).toBeInViewport({ timeout: 200 });
    }).toPass({ timeout: TIMEOUTS.COMPLEX_OPERATION });

    await clickReplyAttributionJump(page, replyBody);

    await expect(page.getByText('Could not jump to that message.')).toBeVisible();
    await expect(reply).toBeInViewport();
  });

  test('Jump to Present returns to latest messages', async ({
    page,
    chatPage,
    roomPage: _roomPage
  }) => {
    const scene = await seedData(page.request, { seed: 42, users: 1, rooms: 1, messages: 61 });
    await loginSeededUser(page.request, scene.users[0]);
    const roomId = scene.rooms[0].id;
    const targetBody = scene.messages[0].body;
    const targetEventId = scene.messages[0].id;
    const timestamp = Date.now();
    await chatPage.goto();
    await chatPage.enterRoom(scene.rooms[0].name);

    // Post a reply referencing the target
    const replyBody = `JTP reply - ${timestamp}`;
    await postReplyViaConnect(page, roomId, replyBody, targetEventId);

    // Reload for clean state
    await page.reload();
    await page.waitForURL(/\/chat\/-\/[a-zA-Z0-9_-]+$/);
    await expect(page.getByText(replyBody)).toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });

    // Jump to the old message via the direct message route. The reply-link
    // interaction is covered above; this test focuses on returning to present.
    await gotoMessageAndWaitForTarget(page, roomId, targetEventId, targetBody);

    // The floating button can sit over a moving scroll layer, so avoid pointer
    // interception from timeline content while still exercising the click handler.
    await page.getByTestId('jump-to-present').evaluate((button: HTMLElement) => button.click());

    // Should return to the latest messages
    await expect(page.getByText(replyBody)).toBeVisible({
      timeout: TIMEOUTS.COMPLEX_OPERATION
    });
    const messagesContainer = page.getByTestId('messages-container').first();
    await expect
      .poll(
        () =>
          messagesContainer.evaluate(
            (element) => element.scrollHeight - element.scrollTop - element.clientHeight
          ),
        { timeout: TIMEOUTS.UI_STANDARD }
      )
      .toBeLessThan(10);

    // The "Jump to present" button should disappear
    await expect(page.getByTestId('jump-to-present')).not.toBeVisible({
      timeout: TIMEOUTS.UI_STANDARD
    });

    // The old target message should no longer be visible (scope to <p> to exclude reply preview)
    await expect(page.locator('p', { hasText: targetBody })).not.toBeVisible();
  });

  test('a reply link in a long thread jumps to an older reply and back to present', async ({
    page,
    roomPage
  }) => {
    // The thread loads its older page within three viewport heights of the start.
    // Keep the end of the latest page farther away, so the target stays unloaded.
    await page.setViewportSize({ width: 1280, height: 500 });
    const scene = await seedData(page.request, { seed: 42, users: 1, rooms: 1, messages: 1 });
    await loginSeededUser(page.request, scene.users[0]);
    const roomId = scene.rooms[0].id;
    const rootId = scene.messages[0].id;
    const stamp = Date.now();
    const replyIds: string[] = [];
    for (let i = 0; i < 61; i++) {
      replyIds.push(
        await postThreadReplyViaConnect(page, roomId, `Thread filler ${i} - ${stamp}`, rootId)
      );
    }
    const targetBody = `Thread filler 0 - ${stamp}`;
    const replyBody = `Thread reply pointing back - ${stamp}`;
    await postThreadReplyViaConnect(page, roomId, replyBody, rootId, replyIds[0]);

    await roomPage.gotoThread(roomId, rootId);
    const thread = roomPage.threadPane;
    await expect(thread.getByText(replyBody)).toBeInViewport({ timeout: TIMEOUTS.REALTIME_EVENT });
    // The virtualizer can retain offscreen rows in its buffer.
    await expect(thread.locator('p', { hasText: targetBody })).not.toBeInViewport();

    await thread
      .locator('[role="article"]', { hasText: replyBody })
      .getByTestId('reply-attribution')
      .click({ position: { x: 8, y: 8 } });

    await expect(thread.locator('p', { hasText: targetBody })).toBeInViewport({
      timeout: TIMEOUTS.REALTIME_EVENT
    });
    await expect(thread.getByTestId('jump-to-present')).toBeVisible({
      timeout: TIMEOUTS.UI_STANDARD
    });

    await thread.getByTestId('jump-to-present').evaluate((button: HTMLElement) => button.click());

    await expect(thread.getByText(replyBody)).toBeInViewport({
      timeout: TIMEOUTS.COMPLEX_OPERATION
    });
    await expect(thread.getByTestId('jump-to-present')).not.toBeVisible({
      timeout: TIMEOUTS.UI_STANDARD
    });
    await expect(thread.locator('p', { hasText: targetBody })).not.toBeInViewport();

    // Reply from the older window. The composer must stay mounted and focused
    // while the thread reads its latest window.
    await thread
      .locator('[role="article"]', { hasText: replyBody })
      .getByTestId('reply-attribution')
      .click({ position: { x: 8, y: 8 } });
    await expect(thread.locator('p', { hasText: targetBody })).toBeInViewport({
      timeout: TIMEOUTS.REALTIME_EVENT
    });
    const latestWindow = await deferNextResponse(page, GET_THREAD_EVENTS_ROUTE);
    const input = thread.locator('[contenteditable="true"]');
    const posted = `Reply from history - ${stamp}`;
    await input.fill(posted);
    const editor = await input.elementHandle();
    await input.press('Control+Enter');
    await latestWindow.waitUntilBlocked();
    expect(await editor!.evaluate((element) => element.isConnected)).toBe(true);
    await expect(input).toBeFocused();
    latestWindow.release();
    await expect(thread.locator('p', { hasText: posted })).toBeInViewport({
      timeout: TIMEOUTS.COMPLEX_OPERATION
    });
  });

  test('jump to message works for nearby messages already in DOM', async ({
    page,
    chatPage,
    roomPage: _roomPage
  }) => {
    // Use smaller viewport to make scrolling meaningful
    await page.setViewportSize({ width: 1280, height: 500 });

    const scene = await seedData(page.request, { seed: 42, users: 1, rooms: 1, messages: 31 });
    await loginSeededUser(page.request, scene.users[0]);
    const roomId = scene.rooms[0].id;
    const targetBody = scene.messages[0].body;
    const targetEventId = scene.messages[0].id;
    const timestamp = Date.now();
    await chatPage.goto();
    await chatPage.enterRoom(scene.rooms[0].name);

    // Post a reply to the target
    const replyBody = `Nearby reply - ${timestamp}`;
    await postReplyViaConnect(page, roomId, replyBody, targetEventId);

    // Reload for clean state
    await page.reload();
    await page.waitForURL(/\/chat\/-\/[a-zA-Z0-9_-]+$/);
    await expect(page.getByText(replyBody)).toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });

    // Click the reply link — this should use the in-DOM scroll path
    // (no API fetch needed since the message is in the loaded cache)
    await clickReplyAttributionJump(page, replyBody);

    // The target should be scrolled into view and highlighted
    await expect(page.getByText(targetBody)).toBeVisible({
      timeout: TIMEOUTS.UI_STANDARD
    });
  });

  test('switching rooms resets jump state', async ({ page, chatPage, roomPage: _roomPage }) => {
    const scene = await seedData(page.request, { seed: 42, users: 1, rooms: 1, messages: 61 });
    await loginSeededUser(page.request, scene.users[0]);
    const roomId = scene.rooms[0].id;
    const targetEventId = scene.messages[0].id;
    const timestamp = Date.now();
    await chatPage.goto();
    await chatPage.enterRoom(scene.rooms[0].name);

    const replyBody = `Reset reply - ${timestamp}`;
    await postReplyViaConnect(page, roomId, replyBody, targetEventId);

    // Reload and jump
    await page.reload();
    await page.waitForURL(/\/chat\/-\/[a-zA-Z0-9_-]+$/);
    await expect(page.getByText(replyBody)).toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });

    await clickReplyAttributionJump(page, replyBody);
    await expect(page.getByTestId('jump-to-present')).toBeVisible({
      timeout: TIMEOUTS.UI_STANDARD
    });

    // Create and switch to a new room
    const newRoomName = await chatPage.createRoom(`other-room-${timestamp}`);
    await expect(page.getByRole('heading', { name: `# ${newRoomName}` })).toBeVisible({
      timeout: TIMEOUTS.UI_STANDARD
    });

    // "Jump to present" should be gone
    await expect(page.getByTestId('jump-to-present')).not.toBeVisible();

    // Return to the seeded room.
    await chatPage.enterRoom(scene.rooms[0].name);

    // Should show the latest messages, not the jumped state
    await expect(page.getByText(scene.messages[60].body)).toBeVisible({
      timeout: TIMEOUTS.REALTIME_EVENT
    });

    // "Jump to present" should still not be visible
    await expect(page.getByTestId('jump-to-present')).not.toBeVisible();
  });

  test('direct permalink centers a target across a 200-message timeline', async ({
    page,
    chatPage
  }) => {
    test.setTimeout(120_000);
    await page.setViewportSize({ width: 1280, height: 600 });
    const scene = await seedData(page.request, { seed: 42, users: 1, rooms: 1, messages: 201 });
    await loginSeededUser(page.request, scene.users[0]);
    await chatPage.goto();
    await chatPage.enterRoom(scene.rooms[0].name);
    const roomId = scene.rooms[0].id;
    const targetEventId = scene.messages[0].id;

    await page.goto(routes.messageLink(roomId, targetEventId));

    await expectMessageCentered(page, targetEventId);
    await expect(page.getByTestId('jump-to-present')).toBeVisible({
      timeout: TIMEOUTS.UI_STANDARD
    });
    await expect(page.getByText(scene.messages[200].body)).not.toBeVisible();
  });

  test('a newer permalink wins when an older jump response arrives last', async ({
    page,
    chatPage
  }) => {
    const scene = await seedData(page.request, { seed: 42, users: 1, rooms: 1, messages: 122 });
    await loginSeededUser(page.request, scene.users[0]);
    await chatPage.goto();
    await chatPage.enterRoom(scene.rooms[0].name);
    const roomId = scene.rooms[0].id;
    const firstEventId = scene.messages[0].id;
    const secondEventId = scene.messages[61].id;
    const latestBody = scene.messages.at(-1)!.body;

    // An event append can complete before the room timeline projection has
    // exposed every seeded row. Establish a fully projected latest window so
    // this test only exercises response ordering, not projection convergence.
    await page.reload();
    await expect(page.getByText(latestBody)).toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });

    const deferred = await deferNextAroundRequest(page);
    await navigateClientSide(page, routes.messageLink(roomId, firstEventId));
    await deferred.waitUntilBlocked();

    await navigateClientSide(page, routes.messageLink(roomId, secondEventId));
    await expectMessageCentered(page, secondEventId);
    deferred.release();
    await deferred.waitUntilDelivered();

    await expectMessageCentered(page, secondEventId);
    await expect(page.locator(`[data-event-id="${firstEventId}"]`)).not.toBeVisible();
    await expect(page.getByText('Could not jump to that message.')).toHaveCount(0);
  });

  test('switching rooms wins over an unresolved historical jump', async ({ page, chatPage }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();
    await chatPage.enterRoom('general');

    const { roomId } = await getIdsFromUrlViaConnect(page);
    const timestamp = Date.now();
    const targetBody = `Interrupted room target - ${timestamp}`;
    const targetEventId = await postMessageViaConnect(page, roomId, targetBody);
    const latestBody = `Interrupted room filler 60 - ${timestamp}`;
    await postMessagesViaConnect(
      page,
      roomId,
      Array.from(
        { length: 60 },
        (_, index) => `Interrupted room filler ${index + 1} - ${timestamp}`
      )
    );

    // Establish a fully projected latest window before testing room-switch
    // cancellation. Otherwise the return navigation can fetch between the EVT
    // append and projection update, leaving this test waiting on unrelated
    // projection convergence rather than the delayed jump response.
    await page.reload();
    await expect(page.getByText(latestBody)).toBeVisible({ timeout: TIMEOUTS.REALTIME_EVENT });

    const deferred = await deferNextAroundRequest(page);
    await page.goto(routes.messageLink(roomId, targetEventId));
    await deferred.waitUntilBlocked();
    await chatPage.enterRoom('announcements');
    deferred.release();
    await deferred.waitUntilDelivered();

    await chatPage.enterRoom('general');
    await expect(page.getByText(latestBody)).toBeVisible({
      timeout: TIMEOUTS.COMPLEX_OPERATION
    });
    await expect(page.locator(`[data-event-id="${targetEventId}"]`)).not.toBeVisible();
    await expect(page.getByTestId('jump-to-present')).not.toBeVisible();
    await expect(page.getByText('Could not jump to that message.')).toHaveCount(0);
  });

  test('permalink remains centered while variable-height rows are measured', async ({
    page,
    chatPage,
    roomPage
  }) => {
    test.setTimeout(90_000);
    await page.setViewportSize({ width: 1280, height: 600 });
    await createAndLoginTestUser(page);
    await chatPage.goto();
    await chatPage.enterRoom('general');

    const { roomId } = await getIdsFromUrlViaConnect(page);
    const timestamp = Date.now();
    const imageBody = `Image near variable target - ${timestamp}`;
    await roomPage.sendAttachment('e2e/fixtures/brighton.jpg', imageBody);
    const targetBody = `Variable height target ${timestamp}\n${'A long wrapped line. '.repeat(30)}`;
    const targetEventId = await postMessageViaConnect(page, roomId, targetBody);
    await postReplyViaConnect(
      page,
      roomId,
      `Reply attribution near variable target - ${timestamp}`,
      targetEventId
    );
    await postMessagesViaConnect(
      page,
      roomId,
      Array.from({ length: 80 }, (_, index) => `Variable filler ${index + 1} - ${timestamp}`)
    );

    const deferredImage = await deferNextResponse(page, ASSET_FILE_ROUTE);
    await page.goto(routes.messageLink(roomId, targetEventId), {
      waitUntil: 'domcontentloaded'
    });

    await expectMessageCentered(page, targetEventId);
    await expect(page.locator(`[data-event-id="${targetEventId}"]`)).toContainText(
      'A long wrapped line.'
    );
    await deferredImage.waitUntilBlocked();
    deferredImage.release();
    await deferredImage.waitUntilDelivered();
    const nearbyImage = page
      .locator('[role="article"]', { hasText: imageBody })
      .locator('img')
      .first();
    await expect(nearbyImage).toBeVisible({ timeout: TIMEOUTS.COMPLEX_OPERATION });
    await expect(async () => {
      expect(
        await nearbyImage.evaluate(
          (image: HTMLImageElement) => image.complete && image.naturalHeight > 0
        )
      ).toBe(true);
    }).toPass({ timeout: TIMEOUTS.COMPLEX_OPERATION, intervals: [100, 250, 500] });
    await expectMessageCentered(page, targetEventId);
    await expect(page.getByTestId('jump-to-present')).toBeVisible();
  });
});

import { expect, type Page } from '@playwright/test';
import {
  connectPost,
  getDefaultRoomGroupIdViaConnect,
  joinRoomViaConnect,
  postMessageViaConnect
} from './fixtures/connectHelpers';
import { loginAsAdminAndUsePrimaryServer } from './fixtures/testUser';
import { withServerUser } from './fixtures/serverUser';
import { test } from './setup';
import * as routes from './routes';

/** Optional screenshots for review: set CHATTO_E2E_FORUM_SCREENSHOTS to a directory. */
const screenshotDir = process.env.CHATTO_E2E_FORUM_SCREENSHOTS;

async function screenshot(page: Page, name: string): Promise<void> {
  if (screenshotDir)
    await page.screenshot({ path: `${screenshotDir}/${name}.png`, animations: 'disabled' });
}

async function createRoom(
  page: Page,
  name: string,
  format: 'ROOM_FORMAT_FORUM' | 'ROOM_FORMAT_CHAT'
): Promise<string> {
  const groupId = await getDefaultRoomGroupIdViaConnect(page);
  const data = await connectPost<{ room?: { id?: string } }>(
    page,
    'chatto.api.v1.RoomService/CreateRoom',
    {
      name,
      groupId,
      format,
      ...(format === 'ROOM_FORMAT_FORUM' ? { threadingMode: 'ROOM_THREADING_MODE_REQUIRED' } : {})
    }
  );
  const roomId = data.room?.id;
  if (!roomId) throw new Error('CreateRoom did not return a room id');
  await joinRoomViaConnect(page, roomId);
  return roomId;
}

async function createTopic(
  page: Page,
  roomId: string,
  threadTitle: string,
  body: string
): Promise<string> {
  const data = await connectPost<{ message?: { id?: string } }>(
    page,
    'chatto.api.v1.MessageService/CreateMessage',
    { roomId, body, createThread: true, threadTitle }
  );
  const topicId = data.message?.id;
  if (!topicId) throw new Error('CreateMessage did not return a topic id');
  return topicId;
}

/** Show threads beside the room when the room is wide enough (FDR-002). */
async function useSplitThreads(page: Page): Promise<void> {
  await page.evaluate(() => {
    const stored = JSON.parse(localStorage.getItem('chatto:preferences') ?? '{}');
    stored.threadPanePresentation = 'split';
    localStorage.setItem('chatto:preferences', JSON.stringify(stored));
  });
}

/** True when an element sits inside an inert subtree. */
async function isInert(page: Page, testId: string): Promise<boolean> {
  return page.getByTestId(testId).evaluate((element) => element.closest('[inert]') !== null);
}

test.describe('Forum rooms', () => {
  test('topics open in the thread pane beside the topic list', async ({
    page,
    browser,
    serverURL
  }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await loginAsAdminAndUsePrimaryServer(page);
    const roomName = `forum-${Date.now()}`;
    const roomId = await createRoom(page, roomName, 'ROOM_FORMAT_FORUM');

    await page.goto(routes.room(roomId));
    await useSplitThreads(page);
    await page.reload();
    const list = page.getByTestId('forum-topic-list');
    await expect(list.getByText('No topics yet')).toBeVisible();
    // The topic list is the top of the room: its header has no back action.
    await expect(page.getByRole('link', { name: 'Back to topics' })).toHaveCount(0);
    await list.getByRole('button', { name: 'New topic' }).first().click();
    await expect(page).toHaveURL(new RegExp(`/${roomId}/new$`));
    await expect(page.getByRole('link', { name: 'Back to topics' })).toHaveCount(1);

    // The composer does not send a topic without a title.
    const body = `Opening post ${Date.now()}`;
    const composer = page.getByTestId('message-input');
    await expect(composer).toHaveAttribute('contenteditable', 'true');
    await composer.fill(body);
    await composer.press('Control+Enter');
    await expect(page.getByText('Enter a title.')).toBeVisible();

    // "New topic" is the header title, and the room is its subtitle.
    const newTopicPage = page.getByTestId('forum-new-topic');
    await expect(newTopicPage.getByRole('heading', { level: 1 })).toHaveText('New topic');
    await expect(newTopicPage.getByText(roomName, { exact: true })).toBeVisible();
    await expect(page).toHaveTitle(new RegExp(`^New topic · ${roomName}`));

    // Cancel goes back to the list and keeps the draft.
    await newTopicPage.getByRole('button', { name: 'Cancel' }).click();
    await expect(list).toBeVisible();
    await list.getByRole('button', { name: 'New topic' }).first().click();
    await expect(composer).toContainText(body);

    const title = `Topic ${Date.now()}`;
    await page.getByTestId('forum-new-topic-title').fill(title);
    await screenshot(page, 'panel-new-topic');
    await page.getByRole('button', { name: 'Create topic' }).click();

    // The new topic opens in the thread pane, with the list beside it.
    const pane = page.getByTestId('thread-pane');
    await expect(pane.getByTestId('forum-topic-title')).toHaveText(title);
    await expect(pane.getByText(body)).toBeVisible();
    await expect(page).not.toHaveURL(/\/new$/);
    const topicURL = page.url();
    const authorRow = list.getByTestId('forum-topic-row').filter({ hasText: title });
    await expect(authorRow).toHaveAttribute('aria-current', 'page');
    await expect(page.getByTestId('room-view-region')).toHaveAttribute(
      'data-thread-presentation',
      'split'
    );
    expect(await isInert(page, 'forum-topic-list')).toBe(false);
    const listBox = await list.boundingBox();
    const paneBox = await pane.boundingBox();
    expect((listBox?.x ?? 0) + (listBox?.width ?? 0)).toBeLessThanOrEqual((paneBox?.x ?? 0) + 1);
    // The main pane keeps the normal room header.
    await expect(page.getByRole('link', { name: 'Back to topics' })).toHaveCount(0);
    await screenshot(page, 'panel-topic-open');

    const reply = `Reply ${Date.now()}`;
    const renamed = `${title} (renamed)`;
    await withServerUser(browser, serverURL, async ({ page: member }) => {
      await member.setViewportSize({ width: 1440, height: 900 });
      await joinRoomViaConnect(member, roomId);
      await member.goto(routes.room(roomId));
      const memberList = member.getByTestId('forum-topic-list');
      const row = memberList.getByTestId('forum-topic-row').filter({ hasText: title });
      await row.click();
      await expect(member).toHaveURL(topicURL);
      const memberPane = member.getByTestId('thread-pane');
      await expect(memberPane.getByText(body)).toBeVisible();
      await expect(row).toHaveAttribute('aria-current', 'page');
      // Only the author or a message manager can change the title.
      await expect(memberPane.getByTestId('forum-topic-title')).toHaveText(title);
      await expect(memberPane.getByTestId('forum-topic-title-edit')).toHaveCount(0);

      // The thread composer sends as in a chat thread.
      const replyInput = member.getByTestId('thread-reply-input');
      await expect(replyInput).toHaveAttribute('contenteditable', 'true');
      await replyInput.fill(reply);
      await replyInput.press('Control+Enter');
      await expect(memberPane.getByRole('article').filter({ hasText: reply })).toBeVisible();

      // The author sees the reply in the open pane and in the list.
      await expect(pane.getByRole('article').filter({ hasText: reply })).toBeVisible();
      await expect(authorRow.getByTestId('forum-topic-replies')).toContainText('1');

      // The author renames the topic from the pane header.
      await pane.getByTestId('forum-topic-title-edit').click();
      const titleInput = page.getByTestId('forum-topic-title-input');
      await titleInput.fill(renamed);
      await titleInput.press('Enter');
      await expect(titleInput).toHaveCount(0);
      await expect(pane.getByTestId('forum-topic-title')).toHaveText(renamed);
      await expect(list.getByTestId('forum-topic-row').filter({ hasText: renamed })).toBeVisible();
      await expect(memberPane.getByTestId('forum-topic-title')).toHaveText(renamed);
      await expect(
        memberList.getByTestId('forum-topic-row').filter({ hasText: renamed })
      ).toBeVisible();
      await screenshot(page, 'panel-renamed');

      // In a narrow window, the topic covers the list as an overlay.
      await member.setViewportSize({ width: 390, height: 844 });
      await expect(member.getByTestId('room-view-region')).toHaveAttribute(
        'data-thread-presentation',
        'overlay'
      );
      await expect(memberPane).toBeVisible();
      await expect.poll(() => isInert(member, 'forum-topic-list')).toBe(true);
      await screenshot(member, 'panel-narrow-overlay');
      await memberPane.getByRole('button', { name: 'Back to room' }).click();
      await expect(memberPane).toHaveCount(0);
      await expect(member).toHaveURL(new RegExp(`/${roomId}$`));
      await expect.poll(() => isInert(member, 'forum-topic-list')).toBe(false);
      await expect(row).not.toHaveAttribute('aria-current', 'page');

      // History brings the topic back, and Back closes it again.
      await member.goBack();
      await expect(memberPane.getByTestId('forum-topic-title')).toHaveText(renamed);
      await member.goBack();
      await expect(memberPane).toHaveCount(0);
      await expect(memberList).toBeVisible();
    });

    // Close returns the author to the list URL.
    await pane.getByRole('button', { name: 'Close thread' }).click();
    await expect(pane).toHaveCount(0);
    await expect(page).toHaveURL(new RegExp(`/${roomId}$`));
    await expect(list.getByTestId('forum-topic-row').filter({ hasText: renamed })).toHaveAttribute(
      'data-topic-state',
      'read'
    );

    // Direct entry and reload show the list with the open topic.
    await page.goto(topicURL);
    await expect(pane.getByTestId('forum-topic-title')).toHaveText(renamed);
    await expect(list.getByTestId('forum-topic-row').filter({ hasText: renamed })).toHaveAttribute(
      'aria-current',
      'page'
    );
  });

  test('links to earlier flat messages open the chat timeline', async ({ page }) => {
    await loginAsAdminAndUsePrimaryServer(page);
    const roomId = await createRoom(page, `forum-old-${Date.now()}`, 'ROOM_FORMAT_CHAT');
    const body = `Flat message ${Date.now()}`;
    const messageId = await postMessageViaConnect(page, roomId, body);
    await connectPost(page, 'chatto.api.v1.RoomService/UpdateRoom', {
      roomId,
      format: 'ROOM_FORMAT_FORUM'
    });

    await page.goto(routes.messageLink(roomId, messageId));
    await expect(page).toHaveURL(/view=chat/);
    await expect(page.getByTestId('forum-chat-notice')).toBeVisible();
    await expect(page.getByText(body)).toBeVisible();
    await screenshot(page, 'panel-chat-notice');

    await page.getByRole('link', { name: 'Back to topics' }).click();
    await expect(page.getByTestId('forum-topic-list')).toBeVisible();
    await expect(page).toHaveURL(new RegExp(`/${roomId}$`));
  });

  test('a long topic title truncates in the pane header and keeps its full text', async ({
    page
  }) => {
    await loginAsAdminAndUsePrimaryServer(page);
    const roomId = await createRoom(page, `forum-title-${Date.now()}`, 'ROOM_FORMAT_FORUM');
    const title = `A long topic title about the release plans ${'and more details '.repeat(8)}${Date.now()}`;
    const topicId = await createTopic(page, roomId, title, 'Opening post');
    await page.goto(routes.thread(roomId, topicId));

    const header = page.getByTestId('thread-pane').getByTestId('forum-topic-title');
    for (const width of [1920, 1280, 390]) {
      await page.setViewportSize({ width, height: 800 });
      await expect(header).toHaveText(title);
      await expect(header).toHaveAttribute('title', title);
      expect(await header.evaluate((node) => node.scrollWidth > node.clientWidth)).toBe(true);
      await screenshot(page, `panel-long-title-${width}`);
    }
  });

  test('a title edit ends when the pane switches topics', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await loginAsAdminAndUsePrimaryServer(page);
    const roomId = await createRoom(page, `forum-edit-${Date.now()}`, 'ROOM_FORMAT_FORUM');
    const first = `First topic ${Date.now()}`;
    const second = `Second topic ${Date.now()}`;
    const firstId = await createTopic(page, roomId, first, 'First post');
    await createTopic(page, roomId, second, 'Second post');

    // The list stays interactive beside the open topic.
    await page.goto(routes.thread(roomId, firstId));
    await useSplitThreads(page);
    await page.reload();
    const pane = page.getByTestId('thread-pane');
    await expect(pane.getByTestId('forum-topic-title')).toHaveText(first);
    await page.getByTestId('forum-topic-row').filter({ hasText: second }).click();
    await expect(pane.getByTestId('forum-topic-title')).toHaveText(second);

    // Start to rename the second topic, then go back to the first one.
    await pane.getByTestId('forum-topic-title-edit').click();
    const titleInput = page.getByTestId('forum-topic-title-input');
    await titleInput.fill('Draft for the second topic');
    await page.goBack();
    await expect(pane.getByTestId('forum-topic-title')).toHaveText(first);
    await expect(titleInput).toHaveCount(0);
  });

  test('a manager creates a forum in the New room dialog', async ({ page }) => {
    await loginAsAdminAndUsePrimaryServer(page);
    await page.goto(routes.serverAdminRooms);
    await page.getByRole('link', { name: 'Lobby', exact: true }).click();
    await page.getByRole('button', { name: 'New room', exact: true }).click();
    const dialog = page.getByRole('dialog', { name: 'New room' });
    await dialog.getByLabel('Room name').fill(`forum-new-${Date.now()}`);
    await dialog.getByRole('radio', { name: 'Forum' }).check();
    await expect(dialog.getByText('Titled topics, each with its own replies.')).toBeVisible();
    await screenshot(page, 'create-room-forum');
    await dialog.getByRole('button', { name: 'Create room' }).click();
    await page.getByRole('button', { name: 'Open room', exact: true }).click();
    await expect(page.getByRole('button', { name: 'New topic' }).first()).toBeVisible();
  });

  test('a change to Forum in the room settings needs a confirmation', async ({ page }) => {
    await loginAsAdminAndUsePrimaryServer(page);
    const roomId = await createRoom(page, `forum-convert-${Date.now()}`, 'ROOM_FORMAT_CHAT');
    await page.goto(`${routes.serverAdminRooms}/${roomId}`);
    const format = page.locator('#room-format');
    const save = page.locator('form').filter({ has: format }).getByRole('button', { name: 'Save' });
    await format.selectOption('forum');
    await save.click();

    // Cancel keeps the draft and does not change the room.
    const dialog = page.getByRole('dialog', { name: 'Change this room to a forum?' });
    await screenshot(page, 'convert-to-forum');
    await dialog.getByRole('button', { name: 'Cancel' }).click();
    await expect(dialog).toBeHidden();
    await expect(format).toHaveValue('forum');
    await expect(save).toBeEnabled();

    await save.click();
    await dialog.getByRole('button', { name: 'Change to forum' }).click();
    await expect(dialog).toBeHidden();
    await expect(save).toBeDisabled();
    await expect(
      page.getByText('A forum room always uses Required threading.', { exact: false })
    ).toBeVisible();
    await page.reload();
    await expect(format).toHaveValue('forum');
  });
});

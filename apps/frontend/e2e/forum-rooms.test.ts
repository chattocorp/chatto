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

test.describe('Forum rooms', () => {
  test('members start, read, answer, and rename topics', async ({ page, browser, serverURL }) => {
    await loginAsAdminAndUsePrimaryServer(page);
    const roomId = await createRoom(page, `forum-${Date.now()}`, 'ROOM_FORMAT_FORUM');

    await page.goto(routes.room(roomId));
    const list = page.getByTestId('forum-topic-list');
    await expect(list.getByText('No topics yet')).toBeVisible();
    await list.getByRole('button', { name: 'New topic' }).first().click();
    await expect(page).toHaveURL(new RegExp(`/${roomId}/new$`));

    // The composer does not send a topic without a title.
    const body = `Opening post ${Date.now()}`;
    const composer = page.getByTestId('message-input');
    await expect(composer).toHaveAttribute('contenteditable', 'true');
    await composer.fill(body);
    await composer.press('Control+Enter');
    await expect(page.getByText('Enter a title.')).toBeVisible();

    const title = `Topic ${Date.now()}`;
    await page.getByTestId('forum-new-topic-title').fill(title);
    await screenshot(page, 'new-topic');
    await composer.press('Control+Enter');

    const topicPage = page.getByTestId('forum-topic-page');
    await expect(topicPage).toBeVisible();
    await expect(page).not.toHaveURL(/\/new$/);
    await expect(topicPage.getByTestId('forum-topic-title')).toHaveText(title);
    await expect(topicPage.getByText(body)).toBeVisible();
    const topicURL = page.url();

    // The author goes back to the list and waits there for replies.
    await topicPage.getByRole('button', { name: 'Back to topics' }).click();
    const authorRow = list.getByTestId('forum-topic-row').filter({ hasText: title });
    await expect(authorRow).toHaveAttribute('data-topic-state', 'read');

    const reply = `Reply ${Date.now()}`;
    const renamed = `${title} (renamed)`;
    await withServerUser(browser, serverURL, async ({ page: member }) => {
      await joinRoomViaConnect(member, roomId);
      await member.goto(routes.room(roomId));
      const row = member.getByTestId('forum-topic-row').filter({ hasText: title });
      await expect(row).toBeVisible();
      await screenshot(member, 'topic-list-before-reply');

      await row.click();
      await expect(member).toHaveURL(topicURL);
      const memberTopic = member.getByTestId('forum-topic-page');
      await expect(memberTopic.getByText(body)).toBeVisible();
      // Only the author or a message manager can change the title.
      await expect(memberTopic.getByTestId('forum-topic-title-edit')).toHaveCount(0);

      const replyInput = member.getByTestId('thread-reply-input');
      await expect(replyInput).toHaveAttribute('contenteditable', 'true');
      await replyInput.fill(reply);
      await replyInput.press('Control+Enter');
      await expect(memberTopic.getByText(reply)).toBeVisible();
      await screenshot(member, 'topic-page');

      // The author's list shows the reply as unread activity.
      await expect(authorRow).toHaveAttribute('data-topic-state', 'unread');
      await expect(authorRow.getByTestId('forum-topic-replies')).toContainText('1');
      await screenshot(page, 'topic-list');

      // The author opens the topic, reads the reply, and renames the topic.
      await authorRow.click();
      await expect(topicPage.getByText(reply)).toBeVisible();
      await topicPage.getByTestId('forum-topic-title-edit').click();
      const titleInput = topicPage.getByTestId('forum-topic-title-input');
      await titleInput.fill(renamed);
      await titleInput.press('Enter');
      await expect(topicPage.getByTestId('forum-topic-title')).toHaveText(renamed);
      await expect(memberTopic.getByTestId('forum-topic-title')).toHaveText(renamed);

      await memberTopic.getByRole('button', { name: 'Back to topics' }).click();
      const renamedRow = member.getByTestId('forum-topic-row').filter({ hasText: renamed });
      await expect(renamedRow.getByTestId('forum-topic-replies')).toContainText('1');

      await member.setViewportSize({ width: 390, height: 844 });
      await screenshot(member, 'topic-list-narrow');
      await renamedRow.click();
      await expect(memberTopic.getByText(reply)).toBeVisible();
      await screenshot(member, 'topic-page-narrow');
    });

    // Back in the list, the topic the author read is no longer unread.
    await topicPage.getByRole('button', { name: 'Back to topics' }).click();
    await expect(list.getByTestId('forum-topic-row').filter({ hasText: renamed })).toHaveAttribute(
      'data-topic-state',
      'read'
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
    await expect(page.getByTestId('forum-chat-notice')).toBeVisible();
    await expect(page.getByText(body)).toBeVisible();
    await screenshot(page, 'chat-notice');

    await page
      .getByTestId('forum-chat-notice')
      .getByRole('button', { name: 'Back to topics' })
      .click();
    await expect(page.getByTestId('forum-topic-list')).toBeVisible();
    await expect(page).toHaveURL(new RegExp(`/${roomId}$`));
  });
});

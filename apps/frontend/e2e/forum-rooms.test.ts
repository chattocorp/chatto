import { expect, type Page } from '@playwright/test';
import {
  connectPost,
  getDefaultRoomGroupIdViaConnect,
  joinRoomViaConnect,
  postMessageViaConnect,
  postThreadReplyViaConnect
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

/** Scroll the topic page with the mouse wheel until the reply composer shows. */
async function scrollToComposer(page: Page): Promise<void> {
  const box = await page
    .getByTestId('forum-topic-page')
    .getByTestId('messages-container')
    .boundingBox();
  if (!box) throw new Error('The topic page has no timeline');
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
  await expect(async () => {
    await page.mouse.wheel(0, 2000);
    await expect(page.getByTestId('thread-reply-input')).toBeInViewport({ timeout: 500 });
  }).toPass({ timeout: 15_000 });
}

test.describe('Forum rooms', () => {
  test('members start, read, answer, and rename topics', async ({ page, browser, serverURL }) => {
    await loginAsAdminAndUsePrimaryServer(page);
    const roomName = `forum-${Date.now()}`;
    const roomId = await createRoom(page, roomName, 'ROOM_FORMAT_FORUM');

    await page.goto(routes.room(roomId));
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

    // "New topic" is the header title. The room is its subtitle, as on a topic page.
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
    await screenshot(page, 'page-new-topic');
    await page.getByRole('button', { name: 'Create topic' }).click();

    const topicPage = page.getByTestId('forum-topic-page');
    await expect(topicPage).toBeVisible();
    await expect(page).not.toHaveURL(/\/new$/);
    // The topic title is the header title. The room is its subtitle, and the
    // page has no second title.
    await expect(topicPage.getByRole('heading', { level: 1 })).toHaveText(title);
    await expect(topicPage.getByTestId('forum-topic-title')).toHaveText(title);
    await expect(topicPage.getByText(roomName, { exact: true })).toBeVisible();
    await expect(page).toHaveTitle(new RegExp(`^${title} · ${roomName}`));
    await expect(topicPage.getByText(body)).toBeVisible();
    const topicURL = page.url();
    // The room actions, with the topic's follow action, fold into a menu in a narrow pane.
    const followTopic = topicPage.getByRole('button', { name: /^(Follow|Unfollow) thread$/ });
    if (!(await followTopic.isVisible())) {
      await topicPage.getByRole('button', { name: /^Actions for #/ }).click();
    }
    await expect(followTopic).toBeVisible();
    await screenshot(page, 'page-topic-header');
    await page.keyboard.press('Escape');

    // The author goes back to the list and waits there for replies.
    await topicPage.getByRole('link', { name: 'Back to topics' }).click();
    const authorRow = list.getByTestId('forum-topic-row').filter({ hasText: title });
    await expect(authorRow).toHaveAttribute('data-topic-state', 'read');

    const reply = `Reply ${Date.now()}`;
    const renamed = `${title} (renamed)`;
    await withServerUser(browser, serverURL, async ({ page: member }) => {
      await joinRoomViaConnect(member, roomId);
      await member.goto(routes.room(roomId));
      const row = member.getByTestId('forum-topic-row').filter({ hasText: title });
      await expect(row).toBeVisible();
      await screenshot(member, 'page-topic-list-before-reply');

      await row.click();
      await expect(member).toHaveURL(topicURL);
      const memberTopic = member.getByTestId('forum-topic-page');
      await expect(memberTopic.getByText(body)).toBeVisible();
      // Only the author or a message manager can change the title.
      await expect(memberTopic.getByTestId('forum-topic-title-edit')).toHaveCount(0);

      const replyInput = member.getByTestId('thread-reply-input');
      await expect(replyInput).toHaveAttribute('contenteditable', 'true');
      await replyInput.fill(reply);
      // Enter adds a line in a post. The button sends.
      await replyInput.press('Enter');
      await expect(memberTopic.getByText(reply)).toHaveCount(1);
      await memberTopic.getByRole('button', { name: 'Post reply' }).click();
      await expect(
        memberTopic.locator('[data-presentation="post"]').getByText(reply)
      ).toBeVisible();
      // The summary under the opening post counts the reply.
      await expect(memberTopic.getByTestId('forum-topic-summary-replies')).toHaveText('1');
      await screenshot(member, 'page-short-topic');

      // The author's list shows the reply as unread activity.
      await expect(authorRow).toHaveAttribute('data-topic-state', 'unread');
      await expect(authorRow.getByTestId('forum-topic-replies')).toContainText('1');
      await screenshot(page, 'page-topic-list');

      // The author opens the topic and answers the reply from its action row.
      await authorRow.click();
      await expect(topicPage.getByText(reply)).toBeVisible();
      const replyPost = topicPage.locator('[data-presentation="post"]').filter({ hasText: reply });
      await replyPost.getByTestId('forum-post-reply').click();
      const authorInput = page.getByTestId('thread-reply-input');
      await expect(page.getByTestId('reply-indicator')).toBeVisible();
      await expect(authorInput).toBeInViewport();
      await expect(authorInput).toBeFocused();
      const answer = `Answer ${Date.now()}`;
      await authorInput.pressSequentially(answer);
      await topicPage.getByRole('button', { name: 'Post reply' }).click();
      const answerPost = topicPage
        .locator('[data-presentation="post"]')
        .filter({ hasText: answer });
      await expect(answerPost.getByTestId('reply-attribution')).toBeVisible();
      await screenshot(page, 'page-post-reply-attribution');

      // The author renames the topic.
      await topicPage.getByTestId('forum-topic-title-edit').click();
      const titleInput = page.getByTestId('forum-topic-title-input');
      await titleInput.fill(renamed);
      await titleInput.press('Enter');
      await expect(titleInput).toHaveCount(0);
      await expect(topicPage.getByTestId('forum-topic-title')).toHaveText(renamed);
      await expect(memberTopic.getByTestId('forum-topic-title')).toHaveText(renamed);

      await memberTopic.getByRole('link', { name: 'Back to topics' }).click();
      const renamedRow = member.getByTestId('forum-topic-row').filter({ hasText: renamed });
      await expect(renamedRow.getByTestId('forum-topic-replies')).toContainText('2');

      await member.setViewportSize({ width: 390, height: 844 });
      await screenshot(member, 'page-topic-list-narrow');
      await renamedRow.click();
      await expect(memberTopic.getByText(answer)).toBeVisible();
      await screenshot(member, 'page-short-topic-narrow');
    });

    // Back in the list, the topic the author read is no longer unread.
    await topicPage.getByRole('link', { name: 'Back to topics' }).click();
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
    await screenshot(page, 'page-chat-notice');

    await page.getByRole('link', { name: 'Back to topics' }).click();
    await expect(page.getByTestId('forum-topic-list')).toBeVisible();
    await expect(page).toHaveURL(new RegExp(`/${roomId}$`));
  });

  test('a long topic title truncates in the header and keeps its full text', async ({ page }) => {
    await loginAsAdminAndUsePrimaryServer(page);
    const roomId = await createRoom(page, `forum-title-${Date.now()}`, 'ROOM_FORMAT_FORUM');
    const title = `A long topic title about the release plans ${'and more details '.repeat(8)}${Date.now()}`;
    const topicId = await createTopic(page, roomId, title, 'Opening post');
    await page.goto(routes.thread(roomId, topicId));

    const header = page.getByTestId('forum-topic-page').getByTestId('forum-topic-title');
    for (const width of [1920, 1280, 390]) {
      await page.setViewportSize({ width, height: 800 });
      await expect(header).toHaveText(title);
      await expect(header).toHaveAttribute('title', title);
      expect(await header.evaluate((node) => node.scrollWidth > node.clientWidth)).toBe(true);
      await expect(page.getByRole('link', { name: 'Back to topics' })).toBeVisible();
      await screenshot(page, `page-long-title-${width}`);
    }
  });

  test('Reply during a slow entry read keeps the composer in view', async ({
    page,
    browser,
    serverURL
  }) => {
    await loginAsAdminAndUsePrimaryServer(page);
    const roomId = await createRoom(page, `forum-slow-${Date.now()}`, 'ROOM_FORMAT_FORUM');
    const title = `Slow topic ${Date.now()}`;
    const topicId = await createTopic(page, roomId, title, 'Opening post of a slow topic');
    for (let i = 1; i <= 20; i++) {
      await postThreadReplyViaConnect(page, roomId, `Slow reply ${i}`, topicId);
    }

    await withServerUser(browser, serverURL, async ({ page: member }) => {
      await joinRoomViaConnect(member, roomId);
      await member.goto(routes.thread(roomId, topicId));
      const topicPage = member.getByTestId('forum-topic-page');
      await expect(topicPage.getByText('Opening post of a slow topic')).toBeInViewport();
      await topicPage.getByRole('link', { name: 'Back to topics' }).click();
      await expect(topicPage).toHaveCount(0);
      // Unread replies make the next visit jump to the first of them.
      for (let i = 1; i <= 3; i++) {
        await postThreadReplyViaConnect(page, roomId, `Slow new reply ${i}`, topicId);
      }

      // Hold the entry read until the viewer has chosen Reply.
      let release!: () => void;
      const held = new Promise<void>((resolve) => (release = resolve));
      await member.route('**/MarkThreadAsRead', async (route) => {
        await held;
        await route.continue();
      });
      await member.getByTestId('forum-topic-row').filter({ hasText: title }).click();
      const firstReply = topicPage.getByTestId('forum-post-reply').first();
      await firstReply.click();
      const replyInput = member.getByTestId('thread-reply-input');
      await expect(replyInput).toBeInViewport();

      const read = member.waitForResponse('**/MarkThreadAsRead');
      release();
      await read;
      // The late read does not move the page away from the composer.
      for (let frame = 0; frame < 30; frame++) {
        await member.evaluate(() => new Promise((resolve) => requestAnimationFrame(resolve)));
        await expect(replyInput).toBeInViewport({ timeout: 100 });
      }
      await member.unroute('**/MarkThreadAsRead');
    });
  });

  test('topic pages read from the top and keep the reader in place', async ({
    page,
    browser,
    serverURL
  }) => {
    await loginAsAdminAndUsePrimaryServer(page);
    const roomId = await createRoom(page, `forum-long-${Date.now()}`, 'ROOM_FORMAT_FORUM');
    const title = `Long topic ${Date.now()}`;
    const topicId = await createTopic(page, roomId, title, 'Opening post of a long topic');
    for (let i = 1; i <= 30; i++) {
      await postThreadReplyViaConnect(page, roomId, `Earlier reply ${i}`, topicId);
    }

    await withServerUser(browser, serverURL, async ({ page: member }) => {
      await joinRoomViaConnect(member, roomId);
      await member.goto(routes.room(roomId));
      const list = member.getByTestId('forum-topic-list');
      const row = list.getByTestId('forum-topic-row').filter({ hasText: title });
      await row.click();

      // The first visit opens at the opening post, like a document.
      const topicPage = member.getByTestId('forum-topic-page');
      await expect(topicPage.getByText('Opening post of a long topic')).toBeInViewport();
      await expect(member.getByTestId('thread-reply-input')).not.toBeInViewport();
      await expect(topicPage.getByRole('heading', { name: 'Today', exact: true })).toHaveCount(0);
      // Posts have an action row instead of a hover bar, so nothing sits above the title.
      const opening = topicPage.locator('[data-presentation="post"]').first();
      await opening.hover();
      await expect(opening.getByRole('toolbar')).toHaveCount(1);
      await expect(opening.getByTestId('forum-post-actions').getByRole('toolbar')).toBeVisible();
      await expect(topicPage.getByTestId('forum-topic-summary')).toContainText('30');
      await screenshot(member, 'page-long-first-visit');

      // Leaving without scrolling keeps the unseen replies unread.
      await topicPage.getByRole('link', { name: 'Back to topics' }).click();
      await expect(topicPage).toHaveCount(0);
      await row.click();
      await expect(topicPage.getByText('Earlier reply 30', { exact: true })).not.toBeInViewport();
      // The page opens at the first unseen reply, just below the separator.
      await expect(topicPage.getByTestId('unread-separator')).toBeAttached();
      await expect(topicPage.getByText('Opening post of a long topic')).not.toBeInViewport();

      // The reader reads to the end, where the composer follows the last post.
      await scrollToComposer(member);
      await expect(topicPage.getByText('Earlier reply 30', { exact: true })).toBeVisible();
      await screenshot(member, 'page-long-end');
      await topicPage.getByRole('link', { name: 'Back to topics' }).click();
      await expect(row).toHaveAttribute('data-topic-state', 'read');
      await expect(topicPage).toHaveCount(0);

      // A later visit opens at the first unread reply.
      for (let i = 1; i <= 3; i++) {
        await postThreadReplyViaConnect(page, roomId, `New reply ${i}`, topicId);
      }
      // The member does not follow the topic, so the row stays quiet.
      await expect(row.getByTestId('forum-topic-replies')).toContainText('33');
      await row.click();
      await expect(topicPage.getByText('New reply 1', { exact: true })).toBeInViewport();
      await expect(topicPage.getByText('Opening post of a long topic')).not.toBeInViewport();
      await screenshot(member, 'page-long-unread');

      // A live reply appears below the last post. The viewport does not move.
      await scrollToComposer(member);
      const anchor = topicPage.getByText('New reply 3', { exact: true });
      // Wait until the virtualizer has measured the rows after the scroll.
      let before = await anchor.boundingBox();
      await expect(async () => {
        const settled = before;
        await member.evaluate(
          () => new Promise((resolve) => requestAnimationFrame(() => setTimeout(resolve, 100)))
        );
        before = await anchor.boundingBox();
        expect(before?.y).toBe(settled?.y);
      }).toPass();
      await postThreadReplyViaConnect(page, roomId, 'Live reply', topicId);
      await expect(topicPage.getByText('Live reply', { exact: true })).toBeAttached();
      expect((await anchor.boundingBox())?.y).toBeCloseTo(before?.y ?? Number.NaN, 0);
      await screenshot(member, 'page-live-reply');

      // History and reload keep the page.
      await member.goBack();
      await expect(list).toBeVisible();
      await expect(topicPage).toHaveCount(0);
      await member.goForward();
      await expect(topicPage.getByTestId('forum-topic-title')).toHaveText(title);
      await member.reload();
      await expect(topicPage.getByTestId('forum-topic-title')).toHaveText(title);
      await expect(topicPage.getByText('Opening post of a long topic')).toBeInViewport();

      await member.setViewportSize({ width: 390, height: 844 });
      await expect(topicPage.getByText('Opening post of a long topic')).toBeInViewport();
      await screenshot(member, 'page-long-narrow');
      // The header keeps the back action and the topic title at every width.
      await expect(topicPage.getByRole('link', { name: 'Back to topics' })).toBeVisible();
      await expect(topicPage.getByRole('heading', { level: 1 })).toHaveText(title);

      // Reply on the opening post brings the composer into view each time,
      // also again for the same post.
      const replyInput = member.getByTestId('thread-reply-input');
      const openingReply = topicPage
        .locator('[data-presentation="post"]')
        .filter({ hasText: 'Opening post of a long topic' })
        .getByTestId('forum-post-reply');
      for (let attempt = 0; attempt < 2; attempt++) {
        await openingReply.click();
        await expect(replyInput).toBeInViewport();
        await expect(replyInput).toBeFocused();
        await expect(async () => {
          await member.mouse.wheel(0, -2000);
          await expect(openingReply).toBeInViewport({ timeout: 500 });
        }).toPass({ timeout: 15_000 });
        await expect(replyInput).not.toBeInViewport();
      }
    });
  });
});

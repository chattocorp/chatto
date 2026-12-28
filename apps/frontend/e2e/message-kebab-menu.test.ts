import { test, expect } from './setup';
import { createAndLoginTestUser } from './fixtures/testUser';
import { getRoomIdByNameViaConnect, postMessagesViaConnect } from './fixtures/connectHelpers';
import { loginAndEnterRoom, withServerUser } from './fixtures/serverUser';
import { TIMEOUTS } from './constants';

test.describe('Message hover toolbar', () => {
  for (const path of ['reaction details', 'menu picker', 'toolbar picker'] as const) {
    test(`Escape from the ${path} returns focus to the toolbar`, async ({ page }) => {
      const { roomPage } = await loginAndEnterRoom(page);
      const message = await roomPage.sendMessage('Keyboard reaction actions');
      const details = path === 'reaction details';
      if (details) {
        await message.react('❤️');
        await message.expectReaction('❤️', 1);
      }
      await message.revealHoverToolbar();
      const direct = path === 'toolbar picker';
      const trigger = message.hoverToolbar.getByLabel(direct ? 'More reactions' : 'More actions');
      await trigger.press('Enter');
      await page.mouse.move(0, 0);
      if (!direct) {
        await message.contextMenu
          .getByRole('menuitem', {
            name: details ? 'View reactions' : 'More reactions',
            exact: true
          })
          .press('Enter');
      }
      const surface = details
        ? page.getByRole('dialog', { name: 'Reactions' })
        : page.getByPlaceholder('Search emojis...');
      await expect(surface).toBeVisible();
      await page.keyboard.press('Escape');
      await expect(surface).toBeHidden();
      await expect(trigger).toBeFocused();
    });
  }

  test('toolbar appears on hover with reaction and action buttons', async ({
    page,
    chatPage,
    roomPage
  }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();
    await chatPage.enterRoom('general');

    const testMessage = `Toolbar test ${Date.now()}`;
    const message = await roomPage.sendMessage(testMessage);

    await page.mouse.move(0, 0);
    await expect(message.hoverToolbar).not.toBeVisible();

    await message.locator.hover();
    await expect(message.hoverToolbar).toBeVisible({ timeout: TIMEOUTS.UI_FAST });
    await expect(message.hoverToolbar.locator('[aria-label^="React with "]')).toHaveCount(4);
    for (const emoji of ['👍', '👋', '🤣', '🙏']) {
      await expect(message.hoverToolbar.getByLabel(`React with ${emoji}`)).toBeVisible();
    }
    await expect(message.hoverToolbar.getByLabel('More actions')).toBeVisible();
  });

  test('toolbar appears on hover in a narrow desktop window', async ({
    page,
    chatPage,
    roomPage
  }) => {
    await page.setViewportSize({ width: 1280, height: 720 });
    await createAndLoginTestUser(page);
    await chatPage.goto();
    await chatPage.enterRoom('general');

    const testMessage = `Narrow toolbar test ${Date.now()}`;
    const message = await roomPage.sendMessage(testMessage);

    await page.setViewportSize({ width: 640, height: 720 });
    await page.mouse.move(0, 0);
    await expect(message.hoverToolbar).not.toBeVisible();

    await message.locator.hover();
    await expect(message.hoverToolbar).toBeVisible({ timeout: TIMEOUTS.UI_FAST });
    await expect(message.hoverToolbar.getByLabel('More actions')).toBeVisible();
  });

  test('the message menu keeps its target when a new post scrolls the timeline', async ({
    page,
    browser,
    serverURL
  }) => {
    const { roomPage } = await loginAndEnterRoom(page);
    const roomId = await getRoomIdByNameViaConnect(page, 'general');
    await postMessagesViaConnect(
      page,
      roomId,
      Array.from({ length: 30 }, (_, i) => `Earlier post ${i}`)
    );

    await withServerUser(browser, serverURL, async ({ chatPage, roomPage: sender }) => {
      await chatPage.goto();
      await chatPage.enterRoom('general');
      const original = 'Original message';
      const target = await roomPage.sendMessage(original);
      await sender.expectMessageVisible(original);
      const timeline = page.getByTestId('messages-container');
      const scrollTop = () => timeline.evaluate((el) => el.scrollTop);
      await expect.poll(scrollTop).toBeGreaterThan(0);

      await target.locator.locator('.message-content-stack').click({ button: 'right' });
      const edit = target.contextMenu.getByRole('menuitem', { name: 'Edit', exact: true });
      await expect(edit).toBeVisible();
      const before = await scrollTop();
      await sender.sendMessage('Incoming post');
      await roomPage.expectMessageVisible('Incoming post');
      await expect.poll(scrollTop).toBeGreaterThan(before);

      await expect(edit).toBeVisible();
      await edit.click();
      await expect(roomPage.composer).toHaveText(original);
    });
  });

  for (const surface of ['timestamp', 'emoji', 'presence', 'author']) {
    test(`the ${surface} popover stays open when a new post scrolls the timeline`, async ({
      page,
      browser,
      serverURL
    }) => {
      const { roomPage } = await loginAndEnterRoom(page);
      const roomId = await getRoomIdByNameViaConnect(page, 'general');
      await postMessagesViaConnect(
        page,
        roomId,
        Array.from({ length: 30 }, (_, i) => `Earlier post ${i}`)
      );

      await withServerUser(browser, serverURL, async ({ user, chatPage, roomPage: sender }) => {
        await chatPage.goto();
        await chatPage.enterRoom('general');
        await sender.sendMessage('First post');
        await roomPage.expectMessageVisible('First post');
        const timeline = page.getByTestId('messages-container');
        const scrollTop = () => timeline.evaluate((el) => el.scrollTop);
        await expect.poll(scrollTop).toBeGreaterThan(0);

        const dialog = page.locator('[popover][role="dialog"]');
        const date = dialog.locator('input[type=date]');
        if (surface === 'timestamp') {
          await page.getByRole('button', { name: 'Formatting options' }).click();
          await page.getByRole('button', { name: 'Insert timestamp' }).click();
          await date.fill('2031-07-14');
          await dialog.locator('[name=timestamp-hour]').selectOption('13');
          await dialog.locator('[name=timestamp-minute]').selectOption('46');
          await dialog.locator('[name=timestamp-timezone]').fill('Europe/Berlin');
        } else if (surface === 'emoji') {
          await page.getByRole('button', { name: 'Insert emoji' }).click();
          await expect(dialog.getByPlaceholder('Search emojis...')).toBeVisible();
        } else if (surface === 'presence') {
          await page.getByTestId('current-user-presence-menu').click();
        } else {
          await timeline
            .getByRole('article')
            .filter({ hasText: 'First post' })
            .getByRole('button', { name: user.displayName })
            .first()
            .click();
          await expect(dialog.getByTestId('user-menu-profile')).toBeVisible();
        }
        await expect(dialog).toBeVisible();
        const before = await scrollTop();
        await sender.sendMessage('Second post');
        await roomPage.expectMessageVisible('Second post');
        await expect.poll(scrollTop).toBeGreaterThan(before);

        await expect(dialog).toBeVisible();
        if (surface === 'timestamp') {
          await expect(date).toHaveValue('2031-07-14');
          await expect(dialog.locator('[name=timestamp-hour]')).toHaveValue('13');
          await expect(dialog.locator('[name=timestamp-minute]')).toHaveValue('46');
          await expect(dialog.locator('[name=timestamp-timezone]')).toHaveValue('Europe/Berlin');
        }
        await page.keyboard.press('Escape');
        await expect(dialog).toHaveCount(0);
      });
    });
  }

  test('history navigation between room and thread dismisses message menus and reaction pickers', async ({
    page
  }) => {
    const { roomPage } = await loginAndEnterRoom(page);
    const root = await roomPage.sendMessage('History target');
    await root.openThread();
    await roomPage.expectThreadPaneVisible();
    await roomPage.postThreadReply('Thread reply');
    await page.goBack();
    await roomPage.expectThreadRouteClosed();
    await expect(roomPage.threadPane).toHaveCount(0);

    // An inert pane can still paint its popover even though role queries omit it.
    const menu = page.locator('[popover][role="menu"]');
    await root.locator.locator('.message-content-stack').click({ button: 'right' });
    await expect(menu.getByText('Copy message link')).toBeVisible();
    await page.goForward();
    await roomPage.expectTextInThreadPane('Thread reply');
    await expect(menu).toHaveCount(0);

    await page.goBack();
    await expect(roomPage.threadPane).toHaveCount(0);
    await root.locator.locator('.message-content-stack').click({ button: 'right' });
    await menu.getByLabel('More reactions').first().click();
    const picker = page.locator('[popover][role="dialog"]');
    await expect(picker.getByPlaceholder('Search emojis...')).toBeVisible();
    await page.goForward();
    await roomPage.expectTextInThreadPane('Thread reply');
    await expect(picker).toHaveCount(0);

    const reply = roomPage.getThreadMessage('Thread reply');
    await reply.locator.locator('.message-content-stack').click({ button: 'right' });
    await expect(menu.getByText('Copy message link')).toBeVisible();
    await page.goBack();
    await roomPage.expectThreadRouteClosed();
    await expect(roomPage.threadPane).toHaveCount(0);
    await expect(menu).toHaveCount(0);
  });

  test('can edit message directly through toolbar', async ({ page, chatPage, roomPage }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();
    await chatPage.enterRoom('general');

    const testMessage = `Toolbar edit test ${Date.now()}`;
    const message = await roomPage.sendMessage(testMessage);

    await message.editViaToolbar();

    await roomPage.expectEditModeActive();
    await expect(roomPage.composer).toHaveText(testMessage);

    await page.keyboard.press('Escape');
  });

  test('can reply in thread directly through toolbar', async ({ page, chatPage, roomPage }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();
    await chatPage.enterRoom('general');

    const testMessage = `Toolbar reply test ${Date.now()}`;
    const message = await roomPage.sendMessage(testMessage);

    await message.replyViaToolbar();

    await roomPage.expectThreadPaneVisible();
  });

  test('context menu thread reply focuses the composer without root attribution', async ({
    page,
    chatPage,
    roomPage
  }) => {
    await createAndLoginTestUser(page);
    await chatPage.goto();
    await chatPage.enterRoom('general');

    const target = await roomPage.sendMessage(`Thread reply target ${Date.now()}`);
    await target.replyInThread();

    await roomPage.expectThreadPaneVisible();
    await expect(roomPage.threadPane.getByTestId('reply-indicator')).not.toBeVisible();
    await expect(roomPage.threadReplyInput).toBeFocused({ timeout: TIMEOUTS.UI_STANDARD });

    const replyBody = `Plain thread reply ${Date.now()}`;
    await roomPage.postThreadReply(replyBody);
    await expect(
      roomPage.getThreadMessage(replyBody).locator.getByTestId('reply-attribution')
    ).toHaveCount(0);
  });
});

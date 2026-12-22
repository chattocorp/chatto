import { test, expect } from './setup';
import { withServerUser } from './fixtures/serverUser';
import { loginAsAdminAndUsePrimaryServer } from './fixtures/testUser';
import * as routes from './routes';

test('a member reports a message and a moderator dismisses the entry', async ({
  page,
  browser,
  serverURL
}) => {
  const text = 'Message for review';
  await withServerUser(browser, serverURL, async ({ chatPage, roomPage }) => {
    await chatPage.enterRoom('general');
    await roomPage.sendAttachment('e2e/fixtures/brighton.jpg', text);
  });
  await withServerUser(browser, serverURL, async ({ page: reader, chatPage }) => {
    await chatPage.enterRoom('general');
    await reader.getByText(text, { exact: true }).click({ button: 'right' });
    await reader.getByText('Report Message', { exact: true }).click();
    const dialog = reader.getByRole('dialog', { name: 'Report Message' });
    await dialog.locator('select').selectOption({ label: 'Spam' });
    await dialog.locator('textarea').fill('Review this please');
    await dialog.getByRole('button', { name: 'Report Message' }).click();
    await expect(dialog).toBeHidden();
  });
  await page.goto(routes.root);
  await loginAsAdminAndUsePrimaryServer(page);
  await page.goto(routes.serverAdmin('moderation'));
  await expect(page.getByRole('article').getByText(text, { exact: true })).toBeVisible();
  await expect(page.getByText('Review this please')).toBeVisible();
  const downloaded = page.waitForEvent('download');
  await page.getByRole('button', { name: 'brighton.jpg' }).click();
  const file = await downloaded;
  expect(await file.failure()).toBeNull();
  expect(file.suggestedFilename()).toBe('brighton.jpg');
  const takeAction = page.getByRole('button', { name: 'Take action' });
  await expect(page.getByText('Delete Message', { exact: true })).toBeHidden();
  await takeAction.click();
  await page.getByRole('menuitem', { name: 'Delete Message' }).click();
  const confirmation = page.getByRole('dialog', { name: 'Delete Message' });
  await expect(confirmation).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(confirmation).toBeHidden();
  await page.getByRole('link', { name: 'Go to message' }).click();
  await expect(page.getByText(text, { exact: true })).toBeVisible();
  await page.goto(routes.serverAdmin('moderation'));
  await page.getByRole('button', { name: 'Dismiss', exact: true }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Dismiss' }).click();
  await expect(page.getByText('No open reports')).toBeVisible();
});

test('a stale report cannot target an edit made while the dialog is open', async ({
  browser,
  serverURL
}) => {
  const text = 'Message before edit';
  await withServerUser(browser, serverURL, async ({ chatPage, roomPage }) => {
    await chatPage.enterRoom('general');
    const posted = await roomPage.sendMessage(text);
    await withServerUser(browser, serverURL, async ({ page: reader, chatPage: readerChat }) => {
      await readerChat.enterRoom('general');
      await reader.getByText(text, { exact: true }).click({ button: 'right' });
      await reader.getByText('Report Message', { exact: true }).click();
      const dialog = reader.getByRole('dialog', { name: 'Report Message' });
      await dialog.locator('select').selectOption({ label: 'Spam' });

      await posted.startEdit();
      await roomPage.expectEditModeActive();
      await roomPage.completeEdit('Message after edit');
      await roomPage.expectMessageVisible('Message after edit');

      await dialog.getByRole('button', { name: 'Report Message' }).click();
      await expect(dialog.getByText('This version is no longer available.')).toBeVisible();
    });
  });
});

test('an unavailable version still identifies the author and posting time', async ({
  page,
  browser,
  serverURL
}) => {
  const text = 'Removed after reporting';
  const author = await withServerUser(browser, serverURL, async ({ user, chatPage, roomPage }) => {
    await chatPage.enterRoom('general');
    const posted = await roomPage.sendMessage(text);
    await withServerUser(browser, serverURL, async ({ page: reader, chatPage: readerChat }) => {
      await readerChat.enterRoom('general');
      await reader.getByText(text, { exact: true }).click({ button: 'right' });
      await reader.getByText('Report Message', { exact: true }).click();
      const dialog = reader.getByRole('dialog', { name: 'Report Message' });
      await dialog.locator('select').selectOption({ label: 'Spam' });
      await dialog.getByRole('button', { name: 'Report Message' }).click();
      await expect(dialog).toBeHidden();
    });
    await posted.delete();
    return user.displayName;
  });
  await page.goto(routes.root);
  await loginAsAdminAndUsePrimaryServer(page);
  await page.goto(routes.serverAdmin('moderation'));
  const message = page.getByRole('article');
  await expect(message.getByText('This version is no longer available.')).toBeVisible();
  await expect(message.getByText(author, { exact: true })).toBeVisible();
  await expect(message.locator('time').first()).toBeVisible();
  await expect(page.getByText(text, { exact: true })).toHaveCount(0);
});

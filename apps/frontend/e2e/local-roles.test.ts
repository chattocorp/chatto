import { expect, type Page } from '@playwright/test';
import { test } from './setup';
import {
  createRoomViaConnect,
  getDefaultRoomGroupIdViaConnect,
  getRoomIdByNameViaConnect
} from './fixtures/connectHelpers';
import { waitForRoomReady } from './fixtures/realtimeSync';
import { withServerUser } from './fixtures/serverUser';
import { loginAsAdmin } from './fixtures/testUser';
import * as routes from './routes';

function monitorBrowser(page: Page) {
  let errors = 0;
  page.on('pageerror', () => errors++);
  page.on('console', (message) => {
    if (message.type() === 'error') errors++;
  });
  return () => expect(errors, 'browser console and page errors').toBe(0);
}

async function chooseMember(page: Page, login: string) {
  await page.getByRole('combobox', { name: /Search by username/ }).fill(login);
  await page.getByRole('option').filter({ hasText: login }).click();
}

async function changeOwner(page: Page, tier: 'Group' | 'Room' | 'Thread', assign: boolean) {
  const name = new RegExp(tier + ' owner');
  const box = page.getByRole('checkbox', { name });
  await expect(box).toBeEnabled();
  await expect(box).toBeChecked({ checked: !assign });
  await page.locator('label').filter({ has: box }).click();
  await expect(box).toBeChecked({ checked: assign });
  await expect(box).toBeEnabled();
}

test('group and room editors change only explicit assignments and explain inherited access', async ({
  page,
  browser,
  serverURL
}) => {
  await page.goto(routes.root);
  await loginAsAdmin(page);
  const checkBrowser = monitorBrowser(page);
  const group = await getDefaultRoomGroupIdViaConnect(page);
  const room = await createRoomViaConnect(page, 'editor', group);
  await withServerUser(browser!, serverURL, async ({ user }) => {
    await page.goto(`${routes.chat}/manage/room-groups/${group}/roles`);
    await chooseMember(page, user.login);
    await changeOwner(page, 'Group', true);
    await expect(page.getByRole('listitem').filter({ hasText: 'Group owner' })).toContainText(
      user.login
    );

    await page.goto(`${routes.serverAdminRooms}/${room}/roles`);
    await chooseMember(page, user.login);
    await expect(page.getByText('Inherited roles')).toBeVisible();
    await expect(page.getByRole('listitem').filter({ hasText: 'Group owner' })).toBeVisible();
    await changeOwner(page, 'Room', true);
    await page.getByRole('button', { name: 'Explain permissions' }).click();
    await page.getByText('message.post', { exact: true }).click();
    await expect(page.locator('details[open]').getByText(/Decides access/)).toBeVisible();

    await page.goto(`${routes.serverAdminMember(user.id!)}/roles`);
    await expect(page.getByRole('listitem').filter({ hasText: 'Room owner' })).toContainText(
      '#editor'
    );
    await expect(page.getByRole('listitem').filter({ hasText: 'Group owner' })).toBeVisible();
    await page.goto(`${routes.serverAdminRole('owner')}/members`);
    await expect(page.getByRole('listitem').filter({ hasText: 'Room owner' })).toContainText(
      user.login
    );

    await page.goto(`${routes.serverAdminRooms}/${room}/roles`);
    await page.getByRole('button', { name: 'Edit', exact: true }).click();
    await changeOwner(page, 'Room', false);
    await expect(page.getByRole('listitem').filter({ hasText: 'Room owner' })).toHaveCount(0);
    await expect(page.getByRole('listitem').filter({ hasText: 'Group owner' })).toBeVisible();
  });
  checkBrowser();
});

test('thread ownership unlocks assignment controls only in the selected thread', async ({
  page,
  browser,
  serverURL,
  chatPage,
  roomPage
}) => {
  await page.goto(routes.root);
  await loginAsAdmin(page);
  const checkBrowser = monitorBrowser(page);
  await withServerUser(browser!, serverURL, async ({ user, page: member, roomPage: other }) => {
    const checkMember = monitorBrowser(member);
    await chatPage.goto();
    await chatPage.enterRoom('general');
    const room = await getRoomIdByNameViaConnect(page, 'general');
    for (const root of ['Sibling topic', 'Delegated topic']) {
      await roomPage.waitForInputEditable();
      await page.getByRole('button', { name: 'Post as thread' }).click();
      await roomPage.messageInput.fill(root);
      await roomPage.messageInput.press('Control+Enter');
      await expect(
        roomPage.getMessage(root).locator.getByRole('link', { name: 'Thread' })
      ).toBeVisible();
    }
    await roomPage.getMessage('Delegated topic').openThread();
    const reply = 'A reply visible only in this thread';
    await roomPage.postThreadReply(reply);
    await roomPage.threadPane.getByRole('button', { name: 'Roles' }).click();
    await member.goto(routes.room(room));
    await waitForRoomReady(member, 'general');
    await chooseMember(page, user.login);
    await changeOwner(page, 'Thread', true);
    await page.getByRole('button', { name: 'Explain permissions' }).click();
    await expect(page.locator('summary').filter({ hasText: 'role.assign' })).toContainText(
      'Denied'
    );
    const enable = member.getByRole('button', { name: 'Enable privileged mode' });
    await expect(enable).toBeVisible();
    await enable.click();
    const dialog = member.getByRole('dialog', { name: 'Enable privileged mode' });
    await expect(dialog.getByRole('checkbox', { name: /Thread owner/ })).toBeVisible();
    await dialog.getByText('Thread owner').click();
    await dialog.getByRole('button', { name: 'Enable privileged mode' }).click();
    await expect(member.getByRole('button', { name: 'Disable privileged mode' })).toBeVisible();

    const roles = other.threadPane.getByRole('button', { name: 'Roles' });
    await other.getMessage('Sibling topic').openThread();
    await other.expectTextInThreadPane('Sibling topic');
    await expect(roles).not.toBeVisible();
    await other.closeThreadWithCloseButton();
    await expect(other.threadPane).not.toBeVisible();
    await other.getMessage('Delegated topic').openThread();
    await expect(roles).toBeVisible();
    await other.getThreadMessage(reply).delete();
    await expect(roomPage.getThreadMessage(reply).locator).not.toBeVisible();
    await changeOwner(page, 'Thread', false);
    await expect(roles).not.toBeVisible();
    checkMember();
  });
  checkBrowser();
});

test('a server without the feature hides local roles and never receives a fallback assignment', async ({
  page
}) => {
  const endpoint = '**/chatto.discovery.v1.ServerDiscoveryService/ListFeatures**';
  await page.route(endpoint, (route) => route.fulfill({ json: { features: [] } }));
  await page.goto(routes.root);
  await loginAsAdmin(page);
  const checkBrowser = monitorBrowser(page);
  const room = await getRoomIdByNameViaConnect(page, 'general');
  const calls: string[] = [];
  page.on('request', (request) => {
    const method = new URL(request.url()).pathname.split('/').pop();
    if (method && /RoleAssignments|^(Assign|Revoke)Role$/.test(method)) calls.push(method);
  });
  const catalog = page.waitForResponse(endpoint);
  await page.goto(`${routes.serverAdminRooms}/${room}/roles`);
  await catalog;
  await expect(page.getByText('You do not have permission to access this page.')).toBeVisible();
  await expect(page.getByRole('combobox', { name: /Search by username/ })).not.toBeVisible();
  expect(calls).toEqual([]);
  checkBrowser();
});

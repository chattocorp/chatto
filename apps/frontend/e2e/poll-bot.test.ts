import { DatabaseSync } from 'node:sqlite';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { readFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import type { Page, WebSocketRoute } from '@playwright/test';
import {
  connectPost,
  getRoomIdByNameViaConnect,
  postMessageViaConnect,
  postThreadReplyViaConnect,
  waitForUserDeletedViaConnect
} from './fixtures/connectHelpers';
import { withServerUser } from './fixtures/serverUser';
import { grantPermission, loginAsAdminAndUsePrimaryServer } from './fixtures/testUser';
import { AccountPage } from './pages';
import { room, thread } from './routes';
import { expect, test } from './setup';

test.use({ serverOptions: { bootstrapTestBot: true } });

test('Poll Bot keeps results personal across votes, reconnect and restart', async ({
  page,
  browser,
  server,
  serverURL
}, info) => {
  test.setTimeout(90_000);
  const apiKey = (await readFile(server.bootstrapBotCredentialFile!, 'utf8')).trim();
  async function start() {
    const bot = spawn(process.execPath, ['--import', 'tsx', 'src/index.ts'], {
      cwd: fileURLToPath(new URL('../../../examples/poll-bot/', import.meta.url)),
      env: {
        ...process.env,
        POLL_BOT_URL: serverURL,
        POLL_BOT_API_KEY: apiKey,
        POLL_BOT_DB: info.outputPath('polls.sqlite')
      },
      stdio: ['ignore', 'pipe', 'inherit']
    });
    const exited = once(bot, 'exit');
    let ready = false;
    bot.stdout.on('data', (chunk) => {
      if (String(chunk).includes('Poll Bot ready')) ready = true;
    });
    try {
      await expect.poll(() => ready, { timeout: 15000 }).toBe(true);
    } catch (error) {
      bot.kill();
      await exited;
      throw error;
    }
    return async () => {
      bot.kill();
      await exited;
    };
  }
  await loginAsAdminAndUsePrimaryServer(page);
  await grantPermission(page, 'everyone', 'genui.publish');
  const roomId = await getRoomIdByNameViaConnect(page, 'general');
  let stop = await start();
  try {
    await withServerUser(browser!, serverURL, async ({ page: bob, chatPage }) => {
      await chatPage.enterRoom('general');
      const root = await postMessageViaConnect(page, roomId, '@test_bot');
      const events = async () =>
        (
          await connectPost<{ page: { events?: { id: string }[] } }>(
            page,
            'chatto.api.v1.ThreadService/GetThreadEvents',
            { roomId, threadRootEventId: root, limit: 20 }
          )
        ).page.events
          ?.map((e) => e.id)
          .filter((id) => id !== root) ?? [];
      const viewers = [page, bob];
      const sockets = new Map<Page, WebSocketRoute>();
      const button = (p: Page, name: string) => p.getByRole('button', { name, exact: true });
      const total = (p: Page, name: string, count: number) =>
        expect(p.getByRole('meter', { name })).toHaveAttribute('aria-valuenow', String(count));
      for (const viewer of viewers) {
        await viewer.routeWebSocket('**/api/realtime', (socket) => {
          sockets.set(viewer, socket);
          socket.connectToServer();
        });
        await viewer.goto(thread(roomId, root));
      }
      const question = page.getByLabel('Question', { exact: true });
      await expect(question).toBeVisible();
      await expect(bob.getByText('A poll is being prepared.')).toBeVisible();
      await expect(bob.getByLabel('Question', { exact: true })).toHaveCount(0);
      await button(page, 'Create poll').click();
      await expect(question).toBeFocused();
      await question.fill('Lunch?');
      const [eventId] = await events();
      expect(eventId).toBeTruthy();
      await postThreadReplyViaConnect(page, roomId, '@test_bot', root);
      await expect(question).toHaveCount(2);
      await question.last().fill('Private second poll');
      const previousSocket = sockets.get(page)!;
      const reload = page.waitForResponse(
        (r) =>
          r.url().endsWith('/BatchGetMessageUIs') && r.ok() && sockets.get(page) !== previousSocket
      );
      await previousSocket.close();
      await reload;
      await expect(question.first()).toHaveValue('Lunch?');
      await expect(question.last()).toHaveValue('Private second poll');
      const otherView = await connectPost<{ ui: { view: { document: { json: string } } } }>(
        bob,
        'chatto.api.v1.MessageService/GetMessageUI',
        { roomId, eventId }
      );
      expect(JSON.parse(otherView.ui.view.document.json).root.type).toBe('text');
      await button(page, 'Cancel').last().click();
      await expect(question).toHaveCount(1);
      await expect(question).toHaveValue('Lunch?');

      await page.getByLabel('Option 1', { exact: true }).fill('Pizza');
      await page.getByLabel('Option 2', { exact: true }).fill('Sushi');
      await button(page, 'Add option').click();
      const third = page.getByLabel('Option 3', { exact: true });
      await expect(third).toBeFocused();
      await third.fill('Pizza');
      await expect(question).toHaveValue('Lunch?');
      await button(page, 'Create poll').click();
      await expect(page.getByText(/Use distinct options/)).toBeVisible();
      await third.fill('Burgers');
      await button(page, 'Create poll').click();
      for (const viewer of viewers) await expect(button(viewer, 'Pizza')).toBeVisible();

      const replies = await events();
      expect(replies).toContain(eventId);
      const { message } = await connectPost<{ message: { body?: string; hasUi?: boolean } }>(
        page,
        'chatto.api.v1.MessageService/GetMessage',
        { roomId, eventId }
      );
      expect(message.hasUi).toBe(true);
      expect(message.body ?? '').toBe('');
      const document = async () =>
        (
          await connectPost<{ ui: { view: { document: { json: string } } } }>(
            bob,
            'chatto.api.v1.MessageService/GetMessageUI',
            { roomId, eventId }
          )
        ).ui.view.document.json;
      const shared = await document();
      expect(shared).not.toContain('meter');
      // Reproduce a lost Create response: the accepted poll is stored and
      // visible, but SQLite still marks setup as unfinished and dirty.
      const db = new DatabaseSync(info.outputPath('polls.sqlite'));
      try {
        db.prepare(
          'INSERT INTO setups (message,room,request,creator) SELECT message,room,request,? FROM polls WHERE message=?'
        ).run('another-account', eventId!);
        db.prepare('UPDATE polls SET dirty=1 WHERE message=?').run(eventId!);
      } finally {
        db.close();
      }
      await button(page, 'Pizza').click();
      await expect(page.getByText('You voted for Pizza')).toBeVisible();
      await total(page, 'Sushi', 0);
      expect(await document()).toBe(shared);
      await button(bob, 'Sushi').click();
      for (const viewer of viewers) {
        await total(viewer, 'Pizza', 1);
        await total(viewer, 'Sushi', 1);
        await viewer.reload();
        await expect(
          viewer.getByText(viewer === page ? 'You voted for Pizza' : 'You voted for Sushi')
        ).toBeVisible();
        const previous = sockets.get(viewer)!;
        const refreshed = viewer.waitForResponse(
          (r) =>
            r.url().endsWith('/BatchGetMessageUIs') && r.ok() && sockets.get(viewer) !== previous
        );
        await previous.close();
        await refreshed;
        await total(viewer, 'Sushi', 1);
      }
      await button(page, 'Change vote').click();
      await button(page, 'Cancel').click();
      await total(page, 'Pizza', 1);
      await button(page, 'Change vote').click();
      await button(page, 'Burgers').click();
      await total(bob, 'Pizza', 0);
      await total(bob, 'Burgers', 1);
      await stop();
      await button(bob, 'Change vote').click();
      await expect(bob.getByText(/No confirmation/)).toBeVisible({ timeout: 10000 });
      stop = await start();
      await button(bob, 'Change vote').click();
      await button(bob, 'Pizza').click();
      await total(page, 'Sushi', 0);
      await total(page, 'Burgers', 1);
      await total(page, 'Pizza', 1);
      // Deletion can invalidate a batch even if the bot was offline.
      for (const offline of [false, true]) {
        await withServerUser(
          browser!,
          serverURL,
          async ({ page: guest, user, chatPage: guestChat }) => {
            await guestChat.enterRoom('general');
            await guest.goto(thread(roomId, root));
            await button(guest, 'Sushi').click();
            await total(page, 'Sushi', offline ? 2 : 1);
            await total(guest, 'Sushi', offline ? 2 : 1);
            if (offline) await stop();
            const account = new AccountPage(guest);
            await account.goto();
            await account.deleteAccount();
            await waitForUserDeletedViaConnect(page, user.id!);
            if (offline) stop = await start();
          }
        );
      }
      await button(page, 'Change vote').click();
      await button(page, 'Pizza').click();
      await total(bob, 'Pizza', 2);
      await total(bob, 'Sushi', 2);
      expect(await events()).toEqual(replies);
      await connectPost(page, 'chatto.api.v1.MessageService/DeleteMessage', { roomId, eventId });
      for (const viewer of viewers) await expect(viewer.getByRole('meter')).toHaveCount(0);
    });
  } finally {
    await stop();
  }
});

test('resumed timelines discover late UI, removal and reattachment without replay events', async ({
  page
}) => {
  let socket: WebSocketRoute | undefined;
  let hold = false;
  await page.routeWebSocket('**/api/realtime', (client) => {
    socket = client;
    const upstream = client.connectToServer();
    upstream.onMessage((data) => {
      if (!hold) client.send(data);
    });
  });
  await loginAsAdminAndUsePrimaryServer(page);
  await grantPermission(page, 'everyone', 'genui.publish');
  const roomId = await getRoomIdByNameViaConnect(page, 'general');
  await page.goto(room(roomId));
  const eventId = await postMessageViaConnect(page, roomId, 'Late attachment test');
  await expect(page.getByText('Late attachment test', { exact: true })).toBeVisible();
  const attach = () =>
    connectPost(page, 'chatto.api.v1.MessageService/SetMessageUI', {
      roomId,
      eventId,
      changes: [
        {
          shared: {},
          replace: {
            json: JSON.stringify({
              version: 1,
              root: { type: 'text', text: 'Attached after posting' }
            })
          }
        }
      ]
    });
  const remove = () =>
    connectPost(page, 'chatto.api.v1.MessageService/DeleteMessageUI', { roomId, eventId });
  const label = page.getByText('Attached after posting', { exact: true });
  for (const change of [attach, remove]) {
    const previous = socket!;
    hold = true;
    await change();
    await previous.close();
    hold = false;
    await expect.poll(() => socket !== previous).toBe(true);
    await expect(label).toHaveCount(change === attach ? 1 : 0);
  }
  await attach();
  await expect(label).toBeVisible();
  await remove();
  await expect(label).toHaveCount(0);
});

import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { cp, mkdir, readFile, readdir, symlink, writeFile } from 'node:fs/promises';
import { createServer } from 'node:net';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import {
  connectPost,
  getRoomIdByNameViaConnect,
  postMessageViaConnect
} from './fixtures/connectHelpers';
import { loginAsAdminAndUsePrimaryServer } from './fixtures/testUser';
import { expect, test } from './setup';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../..');
const replyBody = 'Hello from Runling! I received your webhook and replied through the Chatto API.';

/**
 * Run the CLI as installed. Workspace links select the Vite dev server and
 * make the config loader transform the Chatto client and generated API sources.
 * Use the builds from mise build-runling-bot and reuse installed dependencies.
 */
async function stageBot(cwd: string) {
  const example = path.join(root, 'examples/runling-bot');
  const source = path.join(root, 'packages/runling');
  const modules = path.join(cwd, 'node_modules');
  const runling = path.join(modules, 'runling');
  await mkdir(path.join(modules, '@chatto'), { recursive: true });
  await symlink(
    path.join(root, 'packages/chatto-client/dist'),
    path.join(modules, '@chatto/client'),
    'junction'
  );
  await symlink(
    path.join(example, 'node_modules/undici'),
    path.join(modules, 'undici'),
    'junction'
  );
  for (const file of await readdir(example)) {
    if (file.endsWith('.ts') && !file.endsWith('.test.ts')) {
      await cp(path.join(example, file), path.join(cwd, file));
    }
  }

  // The CLI selects the compiled runtime when src/ is absent. Its console
  // and the bot must resolve the same runtime through the published exports.
  const manifest = JSON.parse(await readFile(path.join(source, 'package.json'), 'utf8'));
  for (const dir of ['bin', 'dist']) {
    await cp(path.join(source, dir), path.join(runling, dir), { recursive: true });
  }
  await writeFile(
    path.join(runling, 'package.json'),
    JSON.stringify({ ...manifest, ...manifest.publishConfig })
  );
  await symlink(path.join(source, 'node_modules'), path.join(runling, 'node_modules'), 'junction');
  return path.join(runling, 'bin/runling.js');
}

test.describe('Runling webhook bot', () => {
  test.use({ serverOptions: { bootstrapTestBot: true } });

  // Keep only the cross-product wiring here; reply scenarios live in the bot tests.
  test('delivers a mention webhook to Runling and posts its reply', async ({
    page,
    server,
    serverURL
  }, testInfo) => {
    test.setTimeout(90_000);
    const keyFile = server.bootstrapBotCredentialFile;
    if (!keyFile) throw new Error('Missing bootstrap bot credential file');
    const cwd = testInfo.outputPath('runling');
    const cli = await stageBot(cwd);
    const testConfig = path.join(cwd, 'runling.config.ts');
    await writeFile(
      testConfig,
      `
      import { defineWebConfig, startWorkflow } from 'runling/web';
      import { createReplyWorkflow } from './reply.ts';
      export default defineWebConfig({ webhooks: { chatto: startWorkflow(
        createReplyWorkflow(undefined, undefined, async (_r, context) => {
          if (!context.thread?.some(message => message.body === context.message)) {
            throw new Error('Mention context did not include the current message');
          }
          await context.sender.sendFinal(${JSON.stringify(replyBody)});
        })
      ) } });
    `
    );
    // Reserve an available port; the Runling CLI does not accept port zero.
    const socket = createServer();
    socket.listen(0, '127.0.0.1');
    await once(socket, 'listening');
    const address = socket.address();
    if (!address || typeof address === 'string') throw new Error('Missing listener port');
    await new Promise<void>((resolve, reject) =>
      socket.close((error) => (error ? reject(error) : resolve()))
    );
    const bot = spawn(
      process.execPath,
      [cli, 'serve', '--config', testConfig, '--host', '127.0.0.1', '--port', String(address.port)],
      {
        cwd,
        env: {
          ...process.env,
          CHATTO_RUNLING_SERVER_URL: serverURL,
          CHATTO_RUNLING_API_KEY_FILE: keyFile
        },
        // Keep startup and HTTP errors in the CI log when readiness fails.
        stdio: ['ignore', 'inherit', 'inherit']
      }
    );
    // Register before startup polling so early process failures are also handled.
    const exited = once(bot, 'exit');
    try {
      await expect
        .poll(
          async () => {
            if (bot.exitCode !== null) throw new Error('Runling exited before it was ready');
            try {
              return (await fetch(`http://127.0.0.1:${address.port}`, { method: 'HEAD' })).ok;
            } catch {
              return false;
            }
          },
          // Match the Chatto fixture startup budget: a cold Runling config loads
          // the TypeScript bot and its dependencies before opening the listener.
          { timeout: 45_000 }
        )
        .toBe(true);
      await loginAsAdminAndUsePrimaryServer(page);
      const listed = await connectPost<{
        bots?: Array<{ user?: { id?: string; login?: string } }>;
      }>(page, 'chatto.api.v1.BotService/ListBots', {});
      const botId = listed.bots?.find((bot) => bot.user?.login === 'test_bot')?.user?.id;
      if (!botId) throw new Error('Bootstrap bot is missing');
      await connectPost(page, 'chatto.api.v1.BotService/CreateBotOutboundWebhook', {
        name: 'Runling',
        botUserId: botId,
        url: `http://localhost:${address.port}/api/runs/start/chatto`,
        enabled: true
      });
      const roomId = await getRoomIdByNameViaConnect(page, 'general');
      const rootId = await postMessageViaConnect(page, roomId, '@test_bot Hello Runling');
      await expect
        .poll(
          async () => {
            const timeline = await connectPost<{ page?: { events?: Array<{ id?: string }> } }>(
              page,
              'chatto.api.v1.ThreadService/GetThreadEvents',
              { roomId, threadRootEventId: rootId, limit: 20 }
            );
            const replies: Array<{ body?: string; root?: string }> = [];
            for (const event of timeline.page?.events ?? []) {
              const result = await connectPost<{
                message?: {
                  actorId?: string;
                  body?: string;
                  inReplyTo?: string;
                  threadRootEventId?: string;
                };
              }>(page, 'chatto.api.v1.MessageService/GetMessage', { roomId, eventId: event.id });
              if (result.message?.actorId === botId && result.message.inReplyTo === rootId) {
                replies.push({
                  body: result.message.body,
                  root: result.message.threadRootEventId
                });
              }
            }
            return replies;
          },
          { timeout: 15_000 }
        )
        .toEqual([{ body: replyBody, root: rootId }]);
    } finally {
      if (bot.exitCode === null && bot.signalCode === null) bot.kill('SIGTERM');
      const timer = setTimeout(() => bot.kill('SIGKILL'), 5_000);
      try {
        await exited;
      } finally {
        clearTimeout(timer);
      }
    }
  });
});

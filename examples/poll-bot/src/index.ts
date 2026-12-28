import { createClient, type GenUIInteraction, type MessageUIViewChange } from '@chatto/client';
import { Code, isConnectCode } from '@chatto/client/api/connect';
import { allViews, parsePoll, shared, finishInitialPublication } from './poll.ts';
import { DatabaseMismatch, Store } from './store.ts';

const serverUrl = process.env.POLL_BOT_URL;
const apiKey = process.env.POLL_BOT_API_KEY;
if (!serverUrl || !apiKey) throw new Error('Set POLL_BOT_URL and POLL_BOT_API_KEY.');
process.umask(0o077);
const client = createClient();
const server = client.connect({ serverUrl, apiKey });
process.once('SIGTERM', () => client.close());
process.once('SIGINT', () => client.close());

function warn() {
  console.error('Poll Bot could not complete an operation. Check access and connectivity.');
}

async function run(store: Store) {
  // Avoid paying for the same denied batch on every vote. A new click
  // proves that the voter can see the poll again.
  const denied = new Map<string, Set<string>>();
  function forget(messageId: string) {
    denied.delete(messageId);
    store.remove(messageId);
  }
  server.onEvent(({ event }) => {
    if (
      event.case === 'messageRetracted' ||
      (event.case === 'messageUiChanged' && event.value.attached === false)
    )
      forget(event.value.messageEventId);
  });

  async function sync(target: { roomId: string; messageId: string } | GenUIInteraction) {
    const { messageId, roomId } = target;
    const handle = server.messageUI({ roomId, messageId });
    const publication = await handle.getPublication();
    if (!publication) return forget(messageId);
    if (publication?.status !== 'available' && publication?.status !== 'unavailable') return;
    const saved = store.read(messageId, roomId);
    if (!saved) return;
    const skipped = denied.get(messageId) ?? new Set<string>();
    if ('action' in target) skipped.delete(target.actorId);
    const changes =
      'action' in target
        ? store.record(messageId, saved.poll, target.id, target.actorId, target.action.id)
        : [];
    // Rebuild every audience if the previous publish was interrupted.
    const rebuild = saved.dirty || publication.status === 'unavailable';
    if (rebuild) store.setDirty(messageId, true);
    const batch = (rebuild ? allViews(saved.poll) : changes).filter(
      (view) => !view.userId || !skipped.has(view.userId)
    );
    if (!batch.length) return;
    let revision = publication.revision ?? null;
    // A deleted account can invalidate a whole batch, even if the bot missed
    // the deletion. Split only a definite denial. Preserve CAS across writes.
    async function publish(views: MessageUIViewChange[]): Promise<void> {
      try {
        const result = await handle.update(views, { expectedRevision: revision });
        if (result.status !== 'available') throw new Error('Poll unavailable');
        revision = result.revision;
      } catch (error) {
        if (!isConnectCode(error, Code.PermissionDenied)) throw error;
        if (views.length === 1) {
          const userId = views[0]!.userId;
          if (!userId) throw error;
          skipped.add(userId);
          denied.set(messageId, skipped);
          return;
        }
        const middle = Math.floor(views.length / 2);
        await publish(views.slice(0, middle));
        await publish(views.slice(middle));
      }
    }
    await publish(batch);
    if (revision !== (publication.revision ?? null)) store.setDirty(messageId, false);
    else warn();
  }

  for (const target of store.targets()) await sync(target).catch(warn);
  await server.run(
    {
      async onMessage(ctx) {
        const { id, roomId, body } = ctx.message;
        const login = server.viewerUser?.login;
        if (!login || store.hasRequest(id)) return;
        const poll = parsePoll(body ?? '', login);
        if (!poll) {
          await ctx.reply(
            'Try @' + login + ' Lunch? | Pizza | Sushi. Use 2–10 distinct, short choices.'
          );
          return;
        }
        const result = await ctx.reply('', { ui: shared(poll) });
        const messageId = result.ids[0]!;
        const dirty = result.publication?.status !== 'available';
        store.add(roomId, messageId, id, poll, dirty);
        if (
          dirty &&
          (await finishInitialPublication(
            result.publication,
            server.messageUI({ roomId, messageId }),
            poll
          ))
        )
          store.setDirty(messageId, false);
      },
      async onInteraction({ interaction }) {
        await sync(interaction);
      }
    },
    {
      reasons: ['mention'],
      onError: warn,
      onStatus(status) {
        if (status.state === 'ready') console.log('Poll Bot ready');
      }
    }
  );
}

try {
  const { viewerId } = await server.ready();
  const url = new URL(serverUrl);
  const store = new Store(
    process.env.POLL_BOT_DB ?? 'polls.sqlite',
    JSON.stringify([url.origin + url.pathname.replace(/\/+$/, ''), viewerId])
  );
  try {
    await run(store);
  } finally {
    store.close();
  }
} catch (error) {
  if (error instanceof DatabaseMismatch) console.error(error.message);
  else warn();
  process.exitCode = 1;
} finally {
  client.close();
}

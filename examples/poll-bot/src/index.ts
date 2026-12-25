import { createClient, type GenUIInteraction } from '@chatto/client';
import { allViews, parsePoll, shared } from './poll.ts';
import { Store } from './store.ts';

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
  server.onEvent(({ event }) => {
    if (
      event.case === 'messageRetracted' ||
      (event.case === 'messageUiAttachmentChanged' && event.value.removed)
    )
      store.remove(event.value.messageEventId);
  });

  async function sync(target: { roomId: string; messageId: string } | GenUIInteraction) {
    const { messageId, roomId } = target;
    const handle = server.messageUI({ roomId, messageId });
    const publication = await handle.getPublication();
    if (publication?.status === 'removed') return store.remove(messageId);
    if (publication?.status !== 'available' && publication?.status !== 'unavailable') return;
    const saved = store.read(messageId, roomId);
    if (!saved) return;
    const changes =
      'action' in target
        ? store.record(messageId, saved.poll, target.id, target.actorId, target.action.id)
        : [];
    // Rebuild every audience if the previous publish was interrupted.
    const batch =
      saved.dirty || publication.status === 'unavailable' ? allViews(saved.poll) : changes;
    if (!batch.length) return;
    const result = await handle.update(batch, { expectedRevision: publication.revision ?? null });
    if (result.status === 'available') store.published(messageId);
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
        if (dirty) await sync({ roomId, messageId });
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
  const store = new Store(
    process.env.POLL_BOT_DB ?? 'polls.sqlite',
    JSON.stringify([serverUrl, viewerId])
  );
  try {
    await run(store);
  } finally {
    store.close();
  }
} catch {
  warn();
  process.exitCode = 1;
} finally {
  client.close();
}

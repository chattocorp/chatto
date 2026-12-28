import { MessageService, ServerDiscoveryService } from '@chatto/client/types';
import { createClient, type GenUIInteraction, type MessageUIViewChange } from '@chatto/client';
import { Code, isConnectCode } from '@chatto/client/api/connect';
import {
  allViews,
  parsePoll,
  shared,
  makePoll,
  preparing,
  setupForm,
  finishInitialPublication
} from './poll.ts';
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
  const { features } = await server.service(ServerDiscoveryService).listFeatures({});
  if (!features.some((f) => f.id === 'messageUI')) {
    console.error('Poll Bot requires a Chatto server with messageUI support.');
    process.exitCode = 1;
    return;
  }
  // Avoid paying for the same denied batch on every vote. A new click
  // proves that the voter can see the poll again.
  const denied = new Map<string, Set<string>>();
  function forget(messageId: string) {
    denied.delete(messageId);
    store.remove(messageId);
  }
  server.onEvent(({ event }) => {
    if (event.case === 'messageRetracted') return forget(event.value.messageEventId);
    if (event.case !== 'messageUiChanged' || !event.value.presenceChanged) return;
    const { roomId, messageEventId: messageId } = event.value;
    if (!store.setup(messageId, roomId) && !store.read(messageId, roomId)) return;
    // A delayed removal notice can arrive after reattachment.
    void server
      .messageUI({ roomId, messageId })
      .getPublication()
      .then((current) => {
        if (!current) forget(messageId);
      })
      .catch(warn);
  });

  async function sync(target: { roomId: string; messageId: string } | GenUIInteraction) {
    const { messageId, roomId } = target;
    const handle = server.messageUI({ roomId, messageId });
    const publication = await handle.getPublication();
    if (!publication) return forget(messageId);
    if (publication?.status !== 'available' && publication?.status !== 'unavailable') return;
    const setup = store.setup(messageId, roomId);
    let saved = store.read(messageId, roomId);
    // A real voting button proves that creation committed, even if its response
    // was lost. Finish setup and process this same vote through the normal path.
    if (setup && saved && 'action' in target && target.action.id.startsWith('vote-')) {
      store.finish(messageId);
    } else if (setup) {
      const click = 'action' in target ? target : undefined;
      if (click && click.actorId !== setup.creator) return;
      const action = click?.action.id;
      // Record the terminal decision before publication. A restart can finish it.
      if (setup.cancelled || (!saved && action === 'cancel-setup')) {
        store.cancel(messageId);
        await server.service(MessageService).deleteMessage({ roomId, eventId: messageId });
        return forget(messageId);
      }
      let count = setup.count;
      let error: { index: number; message: string } | undefined;
      if (!saved && action === 'create' && click?.submission?.formId === 'poll') {
        const { values } = click.submission;
        const options = Array.from({ length: count }, (_, i) => values['option' + i]?.trim() ?? '');
        const poll = makePoll(values.question?.trim() ?? '', options);
        if (poll) {
          store.add(roomId, messageId, setup.request, poll, true);
          saved = { poll, dirty: true };
        } else {
          const names = options.map((value) => value.toLowerCase());
          const index = names.findIndex((value, i) => names.indexOf(value) !== i);
          error =
            index < 0
              ? { index, message: 'Shorten the question or options to fit the poll.' }
              : { index, message: 'Use distinct options.' };
        }
      } else if (!saved && action === 'add-' + count && count < 10) {
        // The action ID includes the old count so duplicate clicks cannot add twice.
        store.addOption(messageId);
        count++;
      }
      const changes: MessageUIViewChange[] = saved
        ? [{ document: shared(saved.poll) }, { userId: setup.creator, document: null }]
        : [
            ...(publication.status === 'unavailable' ? [{ document: preparing }] : []),
            { userId: setup.creator, document: setupForm(count, error) }
          ];
      const result = await handle.update(changes, {
        expectedRevision: publication.revision ?? null
      });
      if (result.status !== 'available') throw new Error('Poll unavailable');
      if (saved) {
        store.finish(messageId);
        store.setDirty(messageId, false);
      }
      return;
    }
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
        if (body?.trim().toLowerCase() === '@' + login.toLowerCase()) {
          const result = await ctx.reply('', { ui: preparing });
          const messageId = result.ids[0]!;
          store.start(roomId, messageId, id, ctx.message.authorId);
          await finishInitialPublication(
            result.publication,
            server.messageUI({ roomId, messageId }),
            [{ document: preparing }]
          );
          await sync({ roomId, messageId });
          return;
        }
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
            allViews(poll)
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

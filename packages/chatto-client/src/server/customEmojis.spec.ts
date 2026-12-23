import { describe, it, expect, vi } from 'vitest';
import { Code, ConnectError } from '@connectrpc/connect';
import { CustomEmojiService } from '@chatto/api-types/api/v1/custom_emojis_connect';
import {
  CustomEmoji,
  CustomEmojiSelectionAvailability,
  ListCustomEmojisResponse,
  BatchGetCustomEmojisResponse
} from '@chatto/api-types/api/v1/custom_emojis_pb';
import { fakeServer, mockService, receivedContext } from '../testing/fakeServer.js';
import { createRealtimeResourceAPI } from '../api/realtimeResources.js';
import { CustomEmojiStore } from './customEmojis.js';

function row(id: string, name = id) {
  return new CustomEmoji({
    selectionAvailability: CustomEmojiSelectionAvailability.ALLOWED,
    id,
    display: { name, imageUrl: '/a' },
    creatorId: 'user'
  });
}
function setup() {
  const deleted = new Set<string>();
  const regroup = vi.fn();
  const readEmojiPage = vi.fn(
    async () => new ListCustomEmojisResponse({ emojis: [row('a', 'MyCat')] })
  );
  const readEmojis = vi.fn(
    async (ids: string[]) => new BatchGetCustomEmojisResponse({ emojis: ids.map((id) => row(id)) })
  );
  const store = new CustomEmojiStore(
    { readEmojiPage, readEmojis },
    (id) => deleted.has(id),
    regroup
  );
  return { store, readEmojiPage, readEmojis, deleted, regroup };
}
describe('CustomEmojiStore', () => {
  it('uses the same minimum cursor across keyset pages and reconciles mutations before publication', async () => {
    const service = mockService(CustomEmojiService);
    const api = createRealtimeResourceAPI(
      fakeServer((router) => router.service(CustomEmojiService, service))
    );
    const regroup = vi.fn();
    const store = new CustomEmojiStore(api, () => false, regroup);
    const cursors: string[] = [];
    service.listCustomEmojis.mockImplementation((req, ctx) => {
      cursors.push(ctx.requestHeader.get('Chatto-Realtime-Minimum-Cursor') ?? '');
      if (!req.afterId) return { emojis: [row('a', 'CatMeow')], nextAfterId: 'a' };
      expect(store.byId.size).toBe(0);
      store.change('a', 'delete', 'CatMeow');
      store.change('c', 'create');
      return { emojis: [row('b', 'HeART'), row('d', 'Shadow')] };
    });
    service.batchGetCustomEmojis.mockReturnValue({ emojis: [row('c', 'NewCat')] });
    store.catchUp('boundary');
    await vi.waitFor(() => expect(store.status).toBe('complete'));
    expect(cursors).toEqual(['boundary', 'boundary']);
    expect(regroup).toHaveBeenCalledWith(new Set(['catmeow', 'newcat', 'shadow']), 'create');
    expect(
      receivedContext(service.batchGetCustomEmojis)?.requestHeader.get(
        'Chatto-Realtime-Minimum-Cursor'
      )
    ).toBe('create');
    expect(store.byId.has('a')).toBe(false);
    expect(store.resolve('heart')).toBeUndefined();
    expect(store.resolve('NEWcat')?.id).toBe('c');
    expect(store.resolve('nEwcat')?.display?.name).toBe('NewCat');
  });
  it('bounds live batches, handles omissions and does not relist on resume', async () => {
    const { store, readEmojiPage, readEmojis, regroup } = setup();
    store.catchUp('initial');
    await vi.waitFor(() => expect(store.status).toBe('complete'));
    store.catchUp('resume');
    expect(readEmojiPage).toHaveBeenCalledTimes(1);
    const reads = Array.from({ length: 105 }, (_, i) => store.change('id' + i, 'c' + i));
    await Promise.all(reads);
    expect(readEmojis.mock.calls.map(([ids]) => ids.length)).toEqual([100, 5]);
    expect(store.byId.size).toBe(106);
    regroup.mockClear();
    readEmojis.mockResolvedValueOnce(
      new BatchGetCustomEmojisResponse({ emojis: [row('a', 'MyCat')] })
    );
    await store.change('a', 'replace');
    expect(regroup).not.toHaveBeenCalled();
    readEmojis.mockResolvedValueOnce(new BatchGetCustomEmojisResponse());
    await store.change('a', 'missing');
    expect(store.resolve('MyCat')).toBeUndefined();
    expect(regroup).toHaveBeenCalledWith(new Set(['mycat']), 'missing');
    await store.change('unknown', 'deleted', '');
    expect(regroup).toHaveBeenCalledWith(null, 'deleted');
  });
  it('regroups when a page entry disappears before the first publication', async () => {
    const { store, readEmojiPage, readEmojis, regroup } = setup();
    readEmojiPage.mockImplementationOnce(async () => {
      store.change('a', 'created');
      return new ListCustomEmojisResponse({ emojis: [row('a', 'MyCat')] });
    });
    readEmojis.mockResolvedValueOnce(new BatchGetCustomEmojisResponse());
    store.catchUp('initial');
    await vi.waitFor(() => expect(store.status).toBe('complete'));
    expect(store.byId.size).toBe(0);
    expect(regroup).toHaveBeenCalledWith(null, 'created');
  });
  it('applies deletes received during the first chunk after all chunks finish', async () => {
    const { store, readEmojis } = setup();
    store.catchUp('initial');
    await vi.waitFor(() => expect(store.status).toBe('complete'));
    readEmojis.mockImplementationOnce(async (ids) => {
      store.change('id100', 'deleted', 'LastCat');
      return new BatchGetCustomEmojisResponse({ emojis: ids.map((id) => row(id)) });
    });
    await Promise.all(Array.from({ length: 101 }, (_, i) => store.change('id' + i, 'c' + i)));
    expect(store.byId.has('id100')).toBe(false);
    expect(store.byId.has('id99')).toBe(true);
  });
  it('retains rows across a warm snapshot and clears them on account reset', async () => {
    const { store } = setup();
    store.catchUp('start');
    await vi.waitFor(() => expect(store.status).toBe('complete'));
    store.reset(true);
    expect(store.status).toBe('idle');
    expect(store.resolve('MyCat')?.id).toBe('a');
    store.reset();
    expect(store.byId.size).toBe(0);
    expect(store.byName.size).toBe(0);
  });
  it('regroups at the latest message cursor when a page arrives late', async () => {
    const { store, regroup } = setup();
    store.catchUp('start');
    store.observeCursor('edit');
    await vi.waitFor(() => expect(store.status).toBe('complete'));
    expect(regroup).toHaveBeenCalledWith(new Set(['mycat']), 'edit');
  });
  it('keeps an unknown deletion through a scan restart', async () => {
    const { store, regroup } = setup();
    store.catchUp('start');
    store.change('unknown', 'deleted', '');
    store.permissionsChanged('rights');
    await vi.waitFor(() => expect(store.status).toBe('complete'));
    expect(regroup).toHaveBeenCalledWith(null, 'rights');
  });
  it('fences late pages and batch results across reset and deletion', async () => {
    const { store, readEmojis } = setup();
    store.catchUp('before');
    store.reset();
    await Promise.resolve();
    expect(store.status).toBe('idle');
    expect(store.byId.size).toBe(0);
    store.catchUp('after');
    await vi.waitFor(() => expect(store.status).toBe('complete'));
    readEmojis.mockImplementationOnce(async () => {
      store.change('a', 'deleted', 'MyCat');
      return new BatchGetCustomEmojisResponse({ emojis: [row('a', 'MyCat')] });
    });
    await store.change('a', 'replace');
    expect(store.byId.size).toBe(0);
    const pending = store.change('b', 'new');
    store.reset();
    await pending;
    expect(store.byId.size).toBe(0);
  });
  it('removes deleted creators and hides conflicts during a permission refresh', async () => {
    const { store, deleted, readEmojiPage } = setup();
    store.catchUp('first');
    await vi.waitFor(() => expect(store.status).toBe('complete'));
    const conflict = row('x', 'FutureCat');
    conflict.selectionAvailability = CustomEmojiSelectionAvailability.BUILTIN_CONFLICT;
    const unknown = row('y', 'UnknownCat');
    unknown.selectionAvailability = CustomEmojiSelectionAvailability.UNSPECIFIED;
    readEmojiPage.mockResolvedValueOnce(
      new ListCustomEmojisResponse({ emojis: [conflict, unknown] })
    );
    store.permissionsChanged('rights');
    expect(store.resolve('mycat')?.creatorId).toBe('user');
    deleted.add('user');
    expect(store.hasCreator('user')).toBe(true);
    store.removeCreator('user');
    expect(store.hasCreator('user')).toBe(false);
    expect(store.resolve('mycat')?.creatorId).toBeUndefined();
    await vi.waitFor(() => expect(store.status).toBe('complete'));
    expect(store.byId.get('x')?.creatorId).toBeUndefined();
    expect(store.resolve('FutureCat')).toBeUndefined();
    expect(store.resolve('UnknownCat')).toBeUndefined();
    expect(store.byId.has('y')).toBe(true);
  });
  it('recovers after a failed batch and retries unsupported servers only after upgrade', async () => {
    const { store, readEmojiPage, readEmojis } = setup();
    readEmojiPage.mockRejectedValueOnce(new ConnectError('old', Code.Unimplemented));
    store.catchUp('a', 'old');
    await vi.waitFor(() => expect(store.status).toBe('unsupported'));
    store.catchUp('b', 'old');
    expect(readEmojiPage).toHaveBeenCalledTimes(1);
    store.catchUp('c', 'new');
    await vi.waitFor(() => expect(store.status).toBe('complete'));
    const error = new Error('offline');
    readEmojis.mockRejectedValueOnce(error);
    await expect(store.change('a', 'd')).rejects.toBe(error);
    expect(store.error).toBe(error);
    readEmojiPage.mockRejectedValueOnce(error);
    store.catchUp('e', 'new', true);
    await vi.waitFor(() => expect(store.status).toBe('failed'));
    store.retry();
    await vi.waitFor(() => expect(store.status).toBe('complete'));
    expect(store.error).toBeNull();
  });
});

// SPDX-License-Identifier: Apache-2.0

import { afterEach, describe, expect, it } from 'vitest';
import type { UserDirectoryStorage } from '@chatto/client/storage/userDirectoryStorage';
import { createIndexedDbUserDirectoryStorage } from './userDirectoryStorage';

const bytes = (text: string) => new TextEncoder().encode(text);
const text = (value: Uint8Array) => new TextDecoder().decode(value);

let serial = 0;
const usedServers: string[] = [];
/** A server ID that no other test uses, because the tests share one database. */
function serverId(): string {
  const id = `spec-server-${Date.now()}-${serial++}`;
  usedServers.push(id);
  return id;
}

function storage(): UserDirectoryStorage {
  const created = createIndexedDbUserDirectoryStorage();
  if (!created) throw new Error('this browser has no IndexedDB');
  return created;
}

async function stored(store: UserDirectoryStorage, server: string, viewer: string) {
  const session = await store.open({ serverId: server, viewerId: viewer });
  try {
    const copy = await session.load();
    return copy ? { cursor: copy.cursor, users: copy.users.map(text).sort() } : null;
  } finally {
    session.close();
  }
}

afterEach(async () => {
  const store = storage();
  for (const id of usedServers.splice(0)) await store.deleteServer(id);
});

describe('IndexedDB user directory storage', () => {
  it('has no copy for a scope that was never written', async () => {
    expect(await stored(storage(), serverId(), 'viewer')).toBeNull();
  });

  it('stores users with their cursor and applies later changes', async () => {
    const store = storage();
    const server = serverId();
    const session = await store.open({ serverId: server, viewerId: 'viewer' });
    await session.write({
      clear: false,
      upserts: [
        ['U1', bytes('alice')],
        ['U2', bytes('bob')],
        ['U3', bytes('carol')]
      ],
      deletes: [],
      cursor: 'c1'
    });
    await session.write({
      clear: false,
      upserts: [['U2', bytes('bob renamed')]],
      deletes: ['U3'],
      cursor: 'c2'
    });
    session.close();

    expect(await stored(store, server, 'viewer')).toEqual({
      cursor: 'c2',
      users: ['alice', 'bob renamed']
    });
  });

  it('removes every stored user of the scope before a change that clears', async () => {
    const store = storage();
    const server = serverId();
    const session = await store.open({ serverId: server, viewerId: 'viewer' });
    await session.write({
      clear: false,
      upserts: [
        ['U1', bytes('alice')],
        ['U2', bytes('bob')]
      ],
      deletes: [],
      cursor: 'c1'
    });
    await session.write({
      clear: true,
      upserts: [['U9', bytes('zoe')]],
      deletes: [],
      cursor: 'c2'
    });
    session.close();

    expect(await stored(store, server, 'viewer')).toEqual({ cursor: 'c2', users: ['zoe'] });
  });

  it('keeps the copies of different servers apart', async () => {
    const store = storage();
    const first = serverId();
    const second = serverId();
    for (const [server, name] of [
      [first, 'alice'],
      [second, 'bob']
    ] as const) {
      const session = await store.open({ serverId: server, viewerId: 'viewer' });
      await session.write({
        clear: false,
        upserts: [['U1', bytes(name)]],
        deletes: [],
        cursor: name
      });
      session.close();
    }

    expect(await stored(store, first, 'viewer')).toEqual({ cursor: 'alice', users: ['alice'] });
    expect(await stored(store, second, 'viewer')).toEqual({ cursor: 'bob', users: ['bob'] });

    await store.deleteServer(first);
    expect(await stored(store, first, 'viewer')).toBeNull();
    expect(await stored(store, second, 'viewer')).toEqual({ cursor: 'bob', users: ['bob'] });
  });

  it('deletes the copy of a different account of the same server', async () => {
    const store = storage();
    const server = serverId();
    const first = await store.open({ serverId: server, viewerId: 'first-account' });
    await first.write({
      clear: false,
      upserts: [['U1', bytes('alice')]],
      deletes: [],
      cursor: 'c1'
    });
    first.close();

    // A different account signs in on this device.
    expect(await stored(store, server, 'second-account')).toBeNull();
    // The copy of the first account is gone, also for that account.
    expect(await stored(store, server, 'first-account')).toBeNull();
  });

  it('gives one session at a time access to a scope', async () => {
    const store = storage();
    const server = serverId();
    const scope = { serverId: server, viewerId: 'viewer' };
    const first = await store.open(scope);
    let secondOpened = false;
    const second = store.open(scope).then((session) => {
      secondOpened = true;
      return session;
    });

    await first.write({
      clear: false,
      upserts: [['U1', bytes('alice')]],
      deletes: [],
      cursor: 'c1'
    });
    expect(secondOpened).toBe(false);

    first.close();
    first.close();
    const session = await second;
    expect((await session.load())?.cursor).toBe('c1');
    session.close();
  });

  it('makes a session of a different account wait for an open session', async () => {
    const store = storage();
    const server = serverId();
    const first = await store.open({ serverId: server, viewerId: 'first-account' });
    let secondOpened = false;
    const second = store.open({ serverId: server, viewerId: 'second-account' }).then((session) => {
      secondOpened = true;
      return session;
    });

    // The first session is between its read and its write. The second
    // session must not delete the copy of the first account now.
    await first.write({
      clear: false,
      upserts: [['U1', bytes('alice')]],
      deletes: [],
      cursor: 'c1'
    });
    expect(secondOpened).toBe(false);

    first.close();
    (await second).close();
    expect(await stored(store, server, 'first-account')).toBeNull();
  });

  it('deletes a server after the writes of an open session', async () => {
    const store = storage();
    const server = serverId();
    const scope = { serverId: server, viewerId: 'viewer' };
    const session = await store.open(scope);
    let deleted = false;
    const deletion = store.deleteServer(server).then(() => {
      deleted = true;
    });

    await session.write({
      clear: false,
      upserts: [['U1', bytes('alice')]],
      deletes: [],
      cursor: 'c1'
    });
    expect(deleted).toBe(false);

    session.close();
    await deletion;
    expect(await stored(store, server, 'viewer')).toBeNull();
  });

  it('stops waiting for a scope when the signal aborts', async () => {
    const store = storage();
    const scope = { serverId: serverId(), viewerId: 'viewer' };
    const first = await store.open(scope);
    const abort = new AbortController();
    const waiting = store.open(scope, abort.signal);
    abort.abort();

    await expect(waiting).rejects.toThrow();
    first.close();
    // The scope is free again.
    (await store.open(scope)).close();
  });
});

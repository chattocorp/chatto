// SPDX-License-Identifier: Apache-2.0

/**
 * The device copy of the user directory in IndexedDB. The client reads the
 * copy after a page load and asks the server only for the users that changed.
 * The copy holds public user profiles and a sync cursor. See ADR-130, which
 * amends ADR-107 for this data.
 */

import type {
  UserDirectoryScope,
  UserDirectoryStorage
} from '@chatto/client/storage/userDirectoryStorage';

const DATABASE_NAME = 'chatto-user-directory';
const DATABASE_VERSION = 1;
/** Object store of sync cursors. Key: scope key. */
const CURSORS = 'cursors';
/** Object store of users. Key: [scope key, user ID]. */
const USERS = 'users';
/** Separates the parts of a scope key. Server and user IDs do not contain it. */
const SEPARATOR = '\u0000';

function scopeKey(scope: UserDirectoryScope): string {
  return `${scope.serverId}${SEPARATOR}${scope.viewerId}`;
}

/** The key range of every scope of one server, or of the users of one scope. */
function prefixRange(prefix: string[]): IDBKeyRange {
  return IDBKeyRange.bound(prefix, [...prefix, []]);
}

function request<T>(source: IDBRequest<T>): Promise<T> {
  return new Promise((resolve, reject) => {
    source.onsuccess = () => resolve(source.result);
    source.onerror = () => reject(source.error ?? new Error('IndexedDB request failed'));
  });
}

function completed(transaction: IDBTransaction): Promise<void> {
  return new Promise((resolve, reject) => {
    transaction.oncomplete = () => resolve();
    transaction.onerror = () => reject(transaction.error ?? new Error('IndexedDB write failed'));
    transaction.onabort = () => reject(transaction.error ?? new Error('IndexedDB write aborted'));
  });
}

function openDatabase(factory: IDBFactory): Promise<IDBDatabase> {
  const opening = factory.open(DATABASE_NAME, DATABASE_VERSION);
  opening.onupgradeneeded = () => {
    const database = opening.result;
    // Both stores use explicit keys. The cursor key has the server ID first,
    // so one key range deletes every copy of a server.
    if (!database.objectStoreNames.contains(CURSORS)) database.createObjectStore(CURSORS);
    if (!database.objectStoreNames.contains(USERS)) database.createObjectStore(USERS);
  };
  return request(opening);
}

/**
 * A {@link UserDirectoryStorage} in the IndexedDB of the browser, or null when
 * the browser has no IndexedDB or denies it.
 *
 * A Web Lock for each server gives a session, or a deletion, its exclusive
 * access across the tabs of the device. A host without Web Locks gets sessions without that
 * protection.
 */
export function createIndexedDbUserDirectoryStorage(): UserDirectoryStorage | null {
  let factory: IDBFactory | undefined;
  try {
    factory = typeof indexedDB === 'undefined' ? undefined : indexedDB;
  } catch {
    // Some browser hosts throw when a page reads `indexedDB`.
  }
  if (!factory) return null;
  const idb = factory;

  /** Delete each copy of `serverId`, except the copy with the scope key `keep`. */
  async function deleteScopes(
    database: IDBDatabase,
    serverId: string,
    keep: string | null
  ): Promise<void> {
    const transaction = database.transaction([CURSORS, USERS], 'readwrite');
    const done = completed(transaction);
    const cursors = transaction.objectStore(CURSORS);
    const users = transaction.objectStore(USERS);
    const prefix = `${serverId}${SEPARATOR}`;
    // Scope keys of one server sort between the prefix and the prefix with
    // the highest code unit.
    const keys = await request(cursors.getAllKeys(IDBKeyRange.bound(prefix, `${prefix}￿`)));
    for (const key of keys) {
      if (typeof key !== 'string' || key === keep) continue;
      cursors.delete(key);
      users.delete(prefixRange([key]));
    }
    await done;
  }

  /**
   * Wait for exclusive access to the copies of one server and return the
   * function that releases it. The lock covers every account of the server,
   * because a session of one account deletes the copies of the others.
   */
  async function lockServer(serverId: string, signal?: AbortSignal): Promise<() => void> {
    const locks = typeof navigator === 'undefined' ? undefined : navigator.locks;
    if (!locks) return () => {};
    let release: () => void = () => {};
    await new Promise<void>((acquired, rejected) => {
      void locks
        .request(`chatto-user-directory:${serverId}`, { signal }, () => {
          acquired();
          return new Promise<void>((resolve) => {
            release = resolve;
          });
        })
        .catch(rejected);
    });
    return () => release();
  }

  return {
    async open(scope, signal) {
      const key = scopeKey(scope);
      const release = await lockServer(scope.serverId, signal);
      let database: IDBDatabase;
      try {
        database = await openDatabase(idb);
        await deleteScopes(database, scope.serverId, key);
      } catch (error) {
        release();
        throw error;
      }
      let closed = false;
      return {
        async load() {
          const transaction = database.transaction([CURSORS, USERS], 'readonly');
          const cursor = await request(transaction.objectStore(CURSORS).get(key));
          if (typeof cursor !== 'string' || !cursor) return null;
          const users = await request(transaction.objectStore(USERS).getAll(prefixRange([key])));
          return {
            cursor,
            users: users.filter((value): value is Uint8Array => value instanceof Uint8Array)
          };
        },
        async write(change) {
          const transaction = database.transaction([CURSORS, USERS], 'readwrite');
          const done = completed(transaction);
          const users = transaction.objectStore(USERS);
          if (change.clear) users.delete(prefixRange([key]));
          for (const userId of change.deletes) users.delete([key, userId]);
          for (const [userId, bytes] of change.upserts) users.put(bytes, [key, userId]);
          transaction.objectStore(CURSORS).put(change.cursor, key);
          await done;
        },
        close() {
          if (closed) return;
          closed = true;
          database.close();
          release();
        }
      };
    },

    async deleteServer(serverId) {
      // The deletion waits for an open session. Its last writes are then in
      // the copy before the deletion, not after it.
      const release = await lockServer(serverId);
      try {
        const database = await openDatabase(idb);
        try {
          await deleteScopes(database, serverId, null);
        } finally {
          database.close();
        }
      } finally {
        release();
      }
    }
  };
}

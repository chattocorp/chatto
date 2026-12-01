/**
 * Device storage for the user directory copy of a client.
 *
 * A host gives a {@link UserDirectoryStorage} to the client to keep the public
 * user profiles of each server on the device, together with the sync cursor
 * of the server. The host owns the implementation, because device storage
 * differs between hosts. The bundled frontend uses IndexedDB. After a page load, the client then reads the stored users
 * and asks the server only for the users that changed. Without a storage, the
 * client keeps the users in memory only.
 *
 * The storage holds public profile data only: the rows that every signed-in
 * user of the server can read. It holds no presence, no messages, and no
 * account data. See ADR-130.
 */

/** Identifies one copy: the directory of one server as one account reads it. */
export type UserDirectoryScope = {
  /** Stable ID of the server. */
  serverId: string;
  /** ID of the signed-in account. A copy of a different account is deleted. */
  viewerId: string;
};

/** The stored copy of one scope. */
export type StoredUserDirectory = {
  /** Sync cursor that belongs to the stored users. */
  cursor: string;
  /** Each stored user as a serialized `DirectoryMember`. */
  users: Uint8Array[];
};

/** One change to the stored copy. A storage applies it completely or not at all. */
export type UserDirectoryWrite = {
  /** Remove every stored user of the scope first. */
  clear: boolean;
  /** Users to add or replace: user ID and serialized `DirectoryMember`. */
  upserts: Array<readonly [string, Uint8Array]>;
  /** IDs of users to remove. */
  deletes: string[];
  /** Sync cursor that belongs to the stored users after this change. */
  cursor: string;
};

/**
 * Exclusive access to the copy of one scope. The client opens a session for
 * one sync, from the read of the stored copy to the last write, so that two
 * tabs do not mix the steps of two syncs. Always {@link close} it.
 */
export interface UserDirectorySession {
  /** The stored copy, or null when the scope has none. */
  load(): Promise<StoredUserDirectory | null>;
  /** Apply one change. */
  write(change: UserDirectoryWrite): Promise<void>;
  /** End the session and let the next one start. Safe to call again. */
  close(): void;
}

/** Device storage for user directory copies. Each method can reject. */
export interface UserDirectoryStorage {
  /**
   * Wait for exclusive access to the copies of the server of `scope`, for
   * each account. Copies of the same server for other accounts are deleted.
   * The promise rejects when `signal` aborts before access is available.
   */
  open(scope: UserDirectoryScope, signal?: AbortSignal): Promise<UserDirectorySession>;
  /**
   * Delete every copy of a server, for each account. The deletion waits for
   * an open session of that server, so no session writes after it.
   */
  deleteServer(serverId: string): Promise<void>;
}

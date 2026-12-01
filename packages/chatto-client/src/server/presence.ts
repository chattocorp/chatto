import { ReactiveMap, signal } from '../reactivity/index.js';
import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';

/**
 * Observed presence of the users of one server.
 *
 * The server store writes it from the realtime stream of that server. While a
 * client polls the server (see `liveServers`), presence is not kept current.
 * It becomes current at the full catch-up when the server becomes live. A user
 * without an entry has no known presence; readers then use the presence of the
 * profile they already have. After {@link applyComplete}, the map knows every
 * user who is not offline, so a user without an entry is offline.
 */
export class ServerPresence {
  #statuses = new ReactiveMap<string, PresenceStatus>();
  /** The version of the latest change for each user, for the read fence. */
  #changedAt = new ReactiveMap<string, number>();

  readonly #versionSignal = signal(0);
  get #version() {
    return this.#versionSignal.get();
  }
  set #version(value) {
    this.#versionSignal.set(value);
  }

  /** Increases with every change. Read it to react to any presence change. */
  get version(): number {
    return this.#version;
  }

  /**
   * Whether the map has the presence of every user who is not offline. A
   * complete read sets it; a reset or a complete replacement clears it.
   */
  readonly #completeSignal = signal(false);
  /** The version after the last complete read, or 0. See {@link applyRead}. */
  #completeAt = 0;
  get complete(): boolean {
    return this.#completeSignal.get();
  }

  /**
   * The known presence of a user, or undefined when it is not known. When the
   * map is {@link complete}, a user without an entry is offline.
   */
  get(userId: string): PresenceStatus | undefined {
    return (
      this.#statuses.get(userId) ??
      (this.#completeSignal.get() ? PresenceStatus.OFFLINE : undefined)
    );
  }

  /**
   * Apply a read of every user who is not offline. The read started at
   * `readVersion`: a change that arrived while the read was in flight takes
   * precedence, for a listed user and for a user that the read did not list.
   */
  applyComplete(statuses: Iterable<readonly [string, PresenceStatus]>, readVersion: number): void {
    const listed = new Map(statuses);
    for (const userId of [...this.#statuses.keys()]) {
      if (listed.has(userId) || (this.#changedAt.get(userId) ?? 0) > readVersion) continue;
      this.#statuses.delete(userId);
      this.#changedAt.delete(userId);
    }
    for (const [userId, status] of listed) {
      if ((this.#changedAt.get(userId) ?? 0) <= readVersion) this.set(userId, status);
    }
    this.#completeSignal.set(true);
    this.#version++;
    this.#completeAt = this.#version;
  }

  /** Apply a presence change or a fresh profile value. An unspecified status changes nothing. */
  set(userId: string, status: PresenceStatus): void {
    if (status === PresenceStatus.UNSPECIFIED) return;
    this.#version++;
    this.#statuses.set(userId, status);
    this.#changedAt.set(userId, this.#version);
  }

  /**
   * Apply the presence of a user resource. A complete replacement first
   * forgets every user; a partial one only updates the listed users. Give
   * `readVersion` for a partial resource that this client read itself: a change
   * that arrived while that read was in flight then takes precedence. A
   * complete replacement forgets those changes first, so the fence has no effect.
   */
  applySnapshot(
    statuses: Iterable<readonly [string, PresenceStatus]>,
    replace: boolean,
    readVersion?: number
  ): void {
    if (replace) this.clear();
    for (const [userId, status] of statuses) {
      if (readVersion === undefined) this.set(userId, status);
      else this.applyRead(userId, status, readVersion);
    }
  }

  /**
   * Apply a status from a read that started at `readVersion`. A change that
   * arrived while the read was in flight takes precedence. A read that started
   * before the last complete read is also older than that read, which has the
   * status of every user: it changes nothing.
   */
  applyRead(userId: string, status: PresenceStatus, readVersion: number): void {
    if (readVersion < this.#completeAt) return;
    if ((this.#changedAt.get(userId) ?? 0) > readVersion) return;
    this.set(userId, status);
  }

  /** Forget all presence, for example at a projection reset. */
  clear(): void {
    this.#statuses.clear();
    this.#changedAt.clear();
    this.#completeSignal.set(false);
    this.#completeAt = 0;
    this.#version++;
  }
}

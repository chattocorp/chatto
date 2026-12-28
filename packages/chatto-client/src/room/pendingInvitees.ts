import { Code, ConnectError } from '@connectrpc/connect';
import { createRoomInvitationAPI } from '../api/roomInvitations.js';
import { createUserAPI } from '../api/users.js';
import { batch, signal } from '../reactivity/index.js';
import type { ServerConnection } from '../server/serverConnection.js';
import { getUserStore } from '../server/users.js';
import { memberMatchesSearch } from './members.js';

/** Member-visible recipients only. Profiles stay in the shared user directory. */
export class PendingInviteesStore {
  readonly #api;
  readonly #profiles;
  readonly #users;
  readonly #deadlines = signal(new Map<string, number>());
  readonly #error = signal<unknown>(null);
  #retained = 0;
  #blocked = false;
  #request?: AbortController;
  #timer?: ReturnType<typeof setTimeout>;
  #cursor?: string;

  constructor(
    connection: ServerConnection,
    serverId: string,
    readonly roomId: string
  ) {
    this.#api = connection.getAPI(createRoomInvitationAPI);
    this.#profiles = connection.getAPI(createUserAPI);
    this.#users = getUserStore(serverId, connection.queryScope);
  }

  get error() {
    return this.#error.get();
  }

  /** The current directory views, separate from membership and mention results. */
  filtered(search = '') {
    return Array.from(this.#deadlines.get().keys()).flatMap((id) => {
      const user = this.#users.view(id);
      return user && memberMatchesSearch(user, search) ? [user] : [];
    });
  }

  /** Load on first use and forget the list on last release. */
  retain(): () => void {
    if (++this.#retained === 1) {
      if (typeof document !== 'undefined')
        document.addEventListener('visibilitychange', this.#wake);
      this.invalidate();
    }
    let released = false;
    return () => {
      if (released) return;
      released = true;
      if (--this.#retained === 0) this.#stop();
    };
  }

  #wake = () => {
    if (document.visibilityState === 'hidden') return;
    this.#expire();
    this.invalidate();
  };

  #stop() {
    if (typeof document !== 'undefined')
      document.removeEventListener('visibilitychange', this.#wake);
    this.reset();
  }

  /** Reconcile every page at the latest event boundary. Aborted reads cannot publish. */
  invalidate(minimumCursor?: string) {
    if (!this.#retained || this.#blocked) return;
    this.#cursor = minimumCursor || this.#cursor;
    this.#request?.abort();
    const request = new AbortController();
    this.#request = request;
    void this.#load(request.signal, this.#cursor);
  }

  async #load(signal: AbortSignal, minimumCursor?: string) {
    try {
      const deadlines = new Map<string, number>();
      let offset = 0;
      while (!signal.aborted) {
        const { invitees, page } = await this.#api.listPendingInvitees(this.roomId, {
          offset,
          limit: 100,
          signal,
          minimumCursor
        });
        if (signal.aborted) return;
        for (const { recipientId, expiresAt } of invitees) {
          if (expiresAt) deadlines.set(recipientId, expiresAt.toDate().getTime());
        }
        await this.#profiles.batchGetUsers(
          invitees.map((row) => row.recipientId),
          minimumCursor
        );
        if (!page?.hasMore || !invitees.length) break;
        offset += invitees.length;
      }
      if (signal.aborted) return;
      this.#cursor = undefined;
      batch(() => {
        this.#publish(deadlines);
        this.#error.set(null);
      });
    } catch (error) {
      if (signal.aborted) return;
      if (
        error instanceof ConnectError &&
        [Code.Unimplemented, Code.PermissionDenied, Code.NotFound, Code.Unauthenticated].includes(
          error.code
        )
      ) {
        this.reset();
        return;
      }
      this.#error.set(error);
    }
  }

  #expire = () => this.#publish(new Map(this.#deadlines.get()));

  #publish(deadlines: Map<string, number>) {
    clearTimeout(this.#timer);
    const now = Date.now();
    let next = Infinity;
    for (const [id, at] of deadlines) {
      if (at <= now) deadlines.delete(id);
      else next = Math.min(next, at);
    }
    if (next !== Infinity) this.#timer = setTimeout(this.#expire, next - now);
    this.#deadlines.set(deadlines);
  }

  /** A direct join or account deletion can leave the invitation fact pending. */
  remove(id: string, minimumCursor?: string) {
    if (!this.#retained) return;
    const deadlines = new Map(this.#deadlines.get());
    deadlines.delete(id);
    this.#publish(deadlines);
    this.invalidate(minimumCursor);
  }

  /** Fence old pages during recovery. Membership loss also blocks future reads. */
  reset(revoked = false) {
    this.#blocked ||= revoked;
    this.#request?.abort();
    this.#cursor = undefined;
    clearTimeout(this.#timer);
    batch(() => {
      this.#deadlines.set(new Map());
      this.#error.set(null);
    });
  }

  restoreAccess(cursor?: string) {
    if (!this.#blocked) return;
    this.#blocked = false;
    this.invalidate(cursor);
  }

  dispose() {
    this.#blocked = true;
    this.#stop();
  }
}

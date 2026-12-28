import { Demand } from './demand.js';
import {
  CustomEmoji,
  CustomEmojiSelectionAvailability
} from '@chatto/api-types/api/v1/custom_emojis_pb';
import { Code, isConnectCode } from '../api/connect.js';
import type { RealtimeResourceAPI } from '../api/realtimeResources.js';
import { hasCustomEmojiSyntax, isReservedEmojiName } from '../messaging/emojiShortcodes.js';
import { batch, signal } from '../reactivity/index.js';

type Status = 'idle' | 'loading' | 'complete' | 'failed' | 'unsupported';
type Reads = Pick<RealtimeResourceAPI, 'readEmojiPage' | 'readEmojis'>;
type Regroup = (names: ReadonlySet<string> | null, cursor: string) => void;

/** One authenticated server catalogue. Images stay at their versioned URLs.
 * Only a complete catalogue can establish that a status ID has been deleted. */
export class CustomEmojiStore {
  readonly #status = signal<Status>('idle');
  readonly #error = signal<unknown>(null);
  readonly #rows = signal<ReadonlyMap<string, CustomEmoji>>(new Map());
  readonly #names = signal<ReadonlyMap<string, CustomEmoji>>(new Map());
  readonly #api: Reads;
  readonly #deletedUser: (id: string) => boolean;
  readonly #regroup: Regroup;
  // Events arrive in cursor order. Keep only the last operation per ID.
  readonly #pending = new Map<string, boolean>();
  #cursor = '';
  #version?: string;
  #controller = new AbortController();
  #running?: Promise<void>;
  readonly #deletedNames = new Set<string>();
  #unknownDeletion = false;

  constructor(
    api: Reads,
    deletedUser: (id: string) => boolean,
    regroup: Regroup,
    private readonly demand = new Demand()
  ) {
    this.#api = api;
    this.#deletedUser = deletedUser;
    this.#regroup = regroup;
  }
  /** Keep the catalogue current until release. A no-op with createClient(). */
  retain() {
    return this.demand.retain();
  }
  get status() {
    return this.#status.get();
  }
  get error() {
    return this.#error.get();
  }
  /** Includes entries hidden from name lookup by a built-in conflict. */
  get byId() {
    return this.#rows.get();
  }
  get byName() {
    return this.#names.get();
  }
  /** Ownership outlives the grant to upload new emoji. */
  hasCreator(id: string | null) {
    if (!id) return false;
    for (const row of this.byId.values()) if (row.creatorId === id) return true;
    return false;
  }
  resolve(name: string) {
    return hasCustomEmojiSyntax(name) ? this.byName.get(name.toLowerCase()) : undefined;
  }

  reset(retainView = false) {
    this.#cancel();
    this.#cursor = '';
    this.#version = undefined;
    batch(() => {
      if (!retainView) {
        this.#deletedNames.clear();
        this.#unknownDeletion = false;
        this.#rows.set(new Map());
        this.#names.set(new Map());
      }
      this.#error.set(null);
      this.#status.set('idle');
    });
  }
  #cancel() {
    this.#controller.abort();
    this.#controller = new AbortController();
    this.#running = undefined;
    this.#pending.clear();
  }
  /** A delayed regroup must not replace a newer queued message cursor. */
  observeCursor(cursor: string) {
    this.#cursor = cursor;
  }
  /** Start after subscription. Replay before the first list is covered by its minimum cursor. */
  catchUp(cursor: string, version?: string, permissionsChanged = false, inactivePoll = false) {
    if (inactivePoll) {
      if (permissionsChanged) this.reset(true);
      this.observeCursor(cursor);
      return;
    }
    this.observeCursor(cursor);
    const upgraded = this.#version !== version;
    this.#version = version;
    if (this.status === 'unsupported' && !upgraded) return;
    if (permissionsChanged || upgraded || this.status === 'idle' || this.status === 'failed')
      this.#start(cursor);
  }
  permissionsChanged(cursor?: string) {
    if (cursor && this.status !== 'idle' && this.status !== 'unsupported') this.#start(cursor);
  }
  retry() {
    if (this.status === 'failed') this.#start(this.#cursor);
  }
  #start(cursor: string) {
    this.#cancel();
    this.#cursor = cursor;
    const { signal } = this.#controller;
    batch(() => {
      this.#status.set('loading');
      this.#error.set(null);
    });
    void this.#sync(signal, cursor);
  }
  /** A deletion supplies its registered name. Initial paging never holds up chat. */
  change(id: string, cursor?: string, deletedName?: string): Promise<void> | undefined {
    if (!cursor || this.status === 'unsupported') return;
    this.#cursor = cursor;
    const deleted = deletedName !== undefined;
    if (deleted && !this.byId.has(id)) {
      if (deletedName) this.#deletedNames.add(deletedName.toLowerCase());
      else this.#unknownDeletion = true;
    }
    if (this.status === 'idle' || this.status === 'failed') return;
    this.#pending.set(id, deleted);
    if (this.status === 'loading' || this.#running) return;
    const { signal } = this.#controller;
    this.#running = Promise.resolve().then(() => this.#sync(signal));
    return this.#running;
  }
  removeCreator(id: string) {
    if (this.hasCreator(id)) this.#publish(new Map(this.byId));
  }
  async #sync(signal: AbortSignal, boundary?: string) {
    if (signal.aborted) return;
    try {
      const rows = new Map(boundary === undefined ? this.byId : undefined);
      if (boundary !== undefined) {
        let afterId = '';
        do {
          const page = await this.#api.readEmojiPage(afterId, { minimumCursor: boundary, signal });
          if (signal.aborted) return;
          for (const row of page.emojis) rows.set(row.id, row);
          if (page.nextAfterId && page.nextAfterId <= afterId)
            throw new Error('Emoji page did not advance');
          afterId = page.nextAfterId;
        } while (afterId);
      }
      // A later cursor covers every earlier ID in this batch. Drain changes
      // received during each await before exposing the new generation.
      while (this.#pending.size) {
        const minimumCursor = this.#cursor;
        const live: string[] = [];
        for (const [id, deleted] of this.#pending) {
          if (deleted) rows.delete(id);
          else live.push(id);
        }
        this.#pending.clear();
        for (let i = 0; i < live.length; i += 100) {
          const chunk = live.slice(i, i + 100);
          const response = await this.#api.readEmojis(chunk, { minimumCursor, signal });
          if (signal.aborted) return;
          const found = new Map(response.emojis.map((row) => [row.id, row]));
          for (const id of chunk) {
            const row = found.get(id);
            if (row) rows.set(id, row);
            else {
              rows.delete(id);
              if (!this.byId.has(id) && !this.#pending.get(id)) this.#unknownDeletion = true;
            }
          }
        }
      }
      this.#running = undefined;
      batch(() => {
        this.#status.set('complete');
        this.#publish(rows);
      });
    } catch (error) {
      if (signal.aborted) return;
      this.#running = undefined;
      const unsupported = isConnectCode(error, Code.Unimplemented);
      batch(() => {
        this.#error.set(unsupported ? null : error);
        this.#status.set(unsupported ? 'unsupported' : 'failed');
      });
      // A live read belongs to the event cursor. A full scan is optional
      // background work and recovers on retry or the next catch-up.
      if (boundary === undefined && !unsupported) throw error;
    }
  }
  #publish(rows: Map<string, CustomEmoji>) {
    const previous = this.byName;
    const names = new Map<string, CustomEmoji>();
    for (const [id, entry] of rows) {
      let row = entry;
      if (entry.creatorId && this.#deletedUser(entry.creatorId)) {
        row = new CustomEmoji(entry);
        delete row.creatorId;
        rows.set(id, row);
      }
      const name = row.display?.name.toLowerCase();
      if (
        name &&
        !isReservedEmojiName(name) &&
        row.selectionAvailability === CustomEmojiSelectionAvailability.ALLOWED
      )
        names.set(name, row);
    }
    const changed = new Set(this.#deletedNames);
    this.#deletedNames.clear();
    for (const [name, row] of previous) if (names.get(name)?.id !== row.id) changed.add(name);
    for (const name of names.keys()) if (!previous.has(name)) changed.add(name);
    const unknown = this.#unknownDeletion;
    this.#unknownDeletion = false;
    batch(() => {
      this.#rows.set(rows);
      this.#names.set(names);
    });
    if (unknown || changed.size) this.#regroup(unknown ? null : changed, this.#cursor);
  }
}

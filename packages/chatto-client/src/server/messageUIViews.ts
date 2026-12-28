/** Only mounted views live here. Each invalidation fences all earlier reads of that message. */
import { MessageService } from '@chatto/api-types/api/v1/messages_connect';
import type { Server } from './server.js';
import {
  MessageUIHandle,
  effectiveView,
  readFailure,
  type MessageUIState,
  type MessageUITarget
} from '../messaging/messageUI.js';
import { signal, subscribe } from '../reactivity/index.js';
import { StaleResponseError } from '../api/connect.js';

function entry(target: MessageUITarget) {
  return {
    ...target,
    state: signal<MessageUIState>({ status: 'loading' }),
    users: 0,
    version: 0,
    suspended: false
  };
}
type Entry = ReturnType<typeof entry>;
function key({ roomId, messageId }: MessageUITarget) {
  return JSON.stringify([roomId, messageId]);
}

export interface LiveMessageUIHandle extends MessageUIHandle {
  /** Request a fresh read for current subscribers, including after a failure. */
  refresh(): void;
  /** Emits current state immediately. The last unsubscribe releases the private view. */
  subscribe(listener: (state: MessageUIState) => void): () => void;
}

export class MessageUIViews {
  readonly #mounted = new Map<string, Entry>();
  readonly #queue = new Set<Entry>();
  readonly #server: Server;
  #epoch = 0;
  constructor(server: Server, fixedToken: boolean) {
    this.#server = server;
    server.onReset(({ privacy }) =>
      privacy && !fixedToken ? this.clear() : this.refresh(privacy)
    );
    server.onSessionEnded(() => this.clear());
    server.onAuthorityChanged(() => this.refresh(true));
    server.onPermissionsChanged(() => this.refresh(true));
    server.onUserDeleted(() => this.refresh(true));
    server.onRoomAccessLost(({ roomId }) => this.clear(roomId));
    server.onRoomAccessRestored((roomId) => {
      for (const item of this.#mounted.values()) {
        if (item.roomId === roomId && item.suspended) {
          item.suspended = false;
          this.#load(item);
        }
      }
    });
    server.onEvent(({ event }) => {
      if (event.case !== 'messageUiChanged' && event.case !== 'messageRetracted') return;
      const item = this.#mounted.get(
        key({ roomId: event.value.roomId, messageId: event.value.messageEventId })
      );
      if (!item) return;
      if (event.case === 'messageRetracted') {
        this.#mounted.delete(key(item));
        this.#discard(item);
      } else if (event.value.attached === false) {
        // Invalidate pending reads, but keep the subscription for reattachment.
        item.version++;
        this.#queue.delete(item);
        item.state.set({ status: 'removed' });
      } else this.#load(item);
    });
  }
  handle({ roomId, messageId }: MessageUITarget): LiveMessageUIHandle {
    const server = this.#server;
    const target = { roomId, messageId };
    const id = key(target);
    const epoch = this.#epoch;
    const current = () => this.#epoch;
    const refresh = () => {
      const item = this.#mounted.get(id);
      if (item && epoch === current()) this.#load(item);
    };
    const handle = new MessageUIHandle(server.service(MessageService), target, current, refresh);
    return Object.assign(handle, {
      refresh,
      subscribe: (listener: (state: MessageUIState) => void) => {
        if (epoch !== current() || server.closed || server.sessionEnded)
          throw new StaleResponseError(false);
        let item = this.#mounted.get(id);
        if (!item) {
          item = entry(target);
          this.#mounted.set(id, item);
          this.#load(item);
        }
        const active = item;
        active.users++;
        const stop = subscribe(active.state, () => listener(active.state.peek()));
        let stopped = false;
        const release = () => {
          if (stopped) return;
          stopped = true;
          stop();
          if (--active.users === 0) {
            this.#discard(active);
            if (this.#mounted.get(id) === active) this.#mounted.delete(id);
          }
        };
        try {
          listener(active.state.peek());
        } catch (error) {
          release();
          throw error;
        }
        return release;
      }
    });
  }
  clear(roomId?: string) {
    if (roomId === undefined) this.#epoch++;
    for (const item of this.#mounted.values()) {
      if (roomId === undefined || item.roomId === roomId) this.#discard(item);
    }
    if (roomId === undefined) this.#mounted.clear();
  }
  #discard(item: Entry) {
    item.suspended = true;
    item.version++;
    this.#queue.delete(item);
    item.state.set({ status: 'removed' });
  }
  refresh(discard = false) {
    for (const item of this.#mounted.values()) {
      this.#load(item, discard);
    }
  }
  #load(item: Entry, discard = false) {
    if (item.suspended) return;
    item.version++;
    if (!this.#queue.size) queueMicrotask(() => this.#flush());
    this.#queue.add(item);
    const previous = item.state.peek();
    if (!discard && previous.status === 'available') {
      if (!previous.refreshing) item.state.set({ ...previous, refreshing: true });
    } else item.state.set({ status: 'loading' });
  }
  #flush() {
    const rooms = new Map<string, Entry[]>();
    for (const item of this.#queue) {
      const items = rooms.get(item.roomId) ?? [];
      items.push(item);
      rooms.set(item.roomId, items);
    }
    this.#queue.clear();
    for (const [roomId, items] of rooms) {
      for (let i = 0; i < items.length; i += 20) void this.#batch(roomId, items.slice(i, i + 20));
    }
  }
  async #batch(roomId: string, items: Entry[]) {
    const versions = items.map((item) => item.version);
    try {
      const { views } = await this.#server
        .service(MessageService)
        .batchGetMessageUIs(
          { roomId, eventIds: items.map((item) => item.messageId) },
          { timeoutMs: 10000 }
        );
      const byId = new Map(views.map((v) => [v.eventId, v]));
      items.forEach((item, i) => {
        if (item.version === versions[i]) item.state.set(effectiveView(byId.get(item.messageId)));
      });
    } catch (error) {
      items.forEach((item, i) => {
        if (item.version === versions[i]) item.state.set(readFailure(error));
      });
    }
  }
}

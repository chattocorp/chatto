/** Only mounted views live here. Each invalidation fences all earlier reads of that message. */
import { MessageService } from '@chatto/api-types/api/v1/messages_connect';
import {
  genUIFieldKey,
  genUIFieldError,
  isGenUIField,
  visitGenUI,
  type GenUIField,
  type GenUIForm,
  type GenUIDocument
} from '../genui.js';
import type { Server } from './server.js';
import {
  MessageUIHandle,
  effectiveView,
  readFailure,
  type MessageUIState,
  type MessageUITarget
} from '../messaging/messageUI.js';
import { ReactiveMap, signal, subscribe } from '../reactivity/index.js';
import { StaleResponseError } from '../api/connect.js';

// Carry only surviving fields into a replacement. A saved or superseded view
// must never be able to observe edits made to a newer document.
function reconcile(document: GenUIDocument, old?: ReadonlyMap<string, string>) {
  const edits = new ReactiveMap<string, string>();
  if (!old?.size) return edits;
  visitGenUI(document.root, (field, form) => {
    if (!form || !isGenUIField(field)) return;
    const name = genUIFieldKey(form, field);
    const value = old.get(name);
    if (value === undefined) return;
    if (field.type === 'choice' && genUIFieldError(field, value)) return;
    edits.set(name, value);
  });
  return edits;
}

type MountedState =
  | Exclude<MessageUIState, { status: 'available' }>
  | (Extract<MessageUIState, { status: 'available' }> & { edits: ReactiveMap<string, string> });

function entry(target: MessageUITarget) {
  return {
    ...target,
    state: signal<MountedState>({ status: 'loading' }),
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
  /** Change a mounted field in memory across the original and its echoes. */
  edit(form: GenUIForm, field: GenUIField, value: string): void;
  /** Lock other copies until replacement, failure or timeout. */
  setPending(actionId?: string): void;
  /** Request a fresh read for current subscribers, including after a failure. */
  refresh(): void;
  /** Emits current state immediately. The last unsubscribe releases the private view. */
  subscribe(listener: (state: MessageUIState) => void): () => void;
}

export class MessageUIViews {
  // Session-local edits survive virtual list unmounts. Retain at most 32 inactive messages.
  readonly #drafts = new Map<string, { roomId: string; edits: ReadonlyMap<string, string> }>();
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
      const id = key({ roomId: event.value.roomId, messageId: event.value.messageEventId });
      if (event.case === 'messageRetracted' || event.value.attached === false)
        this.#drafts.delete(id);
      const item = this.#mounted.get(id);
      if (!item) return;
      if (event.case === 'messageRetracted') {
        this.#mounted.delete(id);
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
      edit: (form: GenUIForm, field: GenUIField, value: string) => {
        const item = this.#mounted.get(id);
        const state = item?.state.peek();
        if (
          epoch !== current() ||
          !item ||
          state?.status !== 'available' ||
          state.pendingAction ||
          field.disabled
        )
          return;
        const name = genUIFieldKey(form, field);
        if (state.edits.get(name) === value) return;
        state.edits.set(name, value);
        // Field readers track their key. Plain subscribers still receive edits.
        item.state.notify();
      },
      setPending: (pendingAction?: string) => {
        const item = this.#mounted.get(id);
        const state = item?.state.peek();
        if (epoch === current() && item && state?.status === 'available')
          item.state.set({ ...state, pendingAction });
      },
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
            this.#save(active);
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
  #save(item: Entry) {
    const state = item.state.peek();
    if (state.status !== 'available' || !state.edits.size) return;
    this.#drafts.delete(key(item));
    this.#drafts.set(key(item), { roomId: item.roomId, edits: state.edits });
    if (this.#drafts.size > 32) this.#drafts.delete(this.#drafts.keys().next().value!);
  }
  #receive(item: Entry, next: MessageUIState) {
    const id = key(item);
    const previous = item.state.peek();
    if (next.status !== 'available') {
      if (next.status === 'removed') this.#drafts.delete(id);
      else this.#save(item);
      item.state.set(next);
      return;
    }
    const old = previous.status === 'available' ? previous.edits : this.#drafts.get(id)?.edits;
    this.#drafts.delete(id);
    if (
      previous.status === 'available' &&
      previous.view.id === next.view.id &&
      previous.pendingAction
    )
      next.pendingAction = previous.pendingAction;
    item.state.set({ ...next, edits: reconcile(next.view.document, old) });
  }
  clear(roomId?: string) {
    for (const [id, draft] of this.#drafts)
      if (roomId === undefined || roomId === draft.roomId) this.#drafts.delete(id);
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
    } else {
      this.#save(item);
      item.state.set({ status: 'loading' });
    }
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
        if (item.version === versions[i])
          this.#receive(item, effectiveView(byId.get(item.messageId)));
      });
    } catch (error) {
      items.forEach((item, i) => {
        if (item.version === versions[i]) this.#receive(item, readFailure(error));
      });
    }
  }
}

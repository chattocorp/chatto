/** The pane owns the scroll target. Its message store owns the loaded window. */
import { signal } from '@chatto/client/reactivity';
import type { MessagesStore } from '@chatto/client/room/messages/MessagesStore';

export class JumpToMessageState {
  readonly #scrollToEventIdSignal = signal<string | null>(null);
  get scrollToEventId(): string | null {
    return this.#scrollToEventIdSignal.get();
  }
  set scrollToEventId(value: string | null) {
    this.#scrollToEventIdSignal.set(value);
  }

  private _jumpFn: ((eventId: string) => Promise<boolean>) | null = null;

  setJumpHandler(fn: (eventId: string) => Promise<boolean>) {
    this._jumpFn = fn;
  }

  async jumpToMessage(eventId: string): Promise<boolean> {
    if (this._jumpFn) {
      return this._jumpFn(eventId);
    }
    return false;
  }

  /** Scroll to a message once the store has a window that contains it. */
  async show(store: MessagesStore, eventId: string): Promise<boolean> {
    const result = await store.jumpToMessage(eventId);
    if (result.status === 'superseded') return false;
    this.scrollToEventId = result.status === 'missing' ? null : eventId;
    return result.status !== 'missing';
  }

  /** Cancel any outstanding scroll to a message in this pane. */
  reset(): void {
    this.scrollToEventId = null;
  }
}

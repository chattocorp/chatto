import { RealtimeRecovery } from '@chatto/api-types/realtime/v1/realtime_pb';
import { StoreEvent } from './storeEvents.js';
import { signal } from '../reactivity/index.js';

/** How current one server's client-side resource view is. */
export type RealtimeProjectionPhase = 'empty' | 'hydrating' | 'ready' | 'stale';

const PROJECTION_REFRESH_TIMEOUT_MS = 30_000;

type CatchUpWaiter = {
  afterGeneration: number;
  authorizationRefreshGeneration: number;
  resolve: (caughtUp: boolean) => void;
  timeout: ReturnType<typeof setTimeout>;
};

/**
 * Session-local resume state for one server projection.
 *
 * The opaque cursor belongs to the projection rather than a WebSocket. It
 * exists only in memory, so a page load always starts without one.
 */
export class RealtimeProjectionSyncState {
  readonly #phaseSignal = signal<RealtimeProjectionPhase>('empty');
  get phase(): RealtimeProjectionPhase {
    return this.#phaseSignal.get();
  }
  set phase(value: RealtimeProjectionPhase) {
    this.#phaseSignal.set(value);
  }
  readonly #lastCaughtUpAtSignal = signal<number | null>(null);
  get lastCaughtUpAt(): number | null {
    return this.#lastCaughtUpAtSignal.get();
  }
  set lastCaughtUpAt(value: number | null) {
    this.#lastCaughtUpAtSignal.set(value);
  }
  /** Keep mounted UI during a warm snapshot, without authorizing private data. */
  readonly #isRecoveringSnapshotSignal = signal(false);
  get isRecoveringSnapshot() {
    return this.#isRecoveringSnapshotSignal.get();
  }
  set isRecoveringSnapshot(value) {
    this.#isRecoveringSnapshotSignal.set(value);
  }
  readonly #resumeCursorSignal = signal<string | null>(null);
  get #resumeCursor(): string | null {
    return this.#resumeCursorSignal.get();
  }
  set #resumeCursor(value: string | null) {
    this.#resumeCursorSignal.set(value);
  }
  #authorizationRefreshGeneration = 0;
  #completedAuthorizationRefreshGeneration = 0;
  #caughtUpGeneration = 0;
  // A resync discards the cursor, but consumers still need to hear about
  // a gap, even if the previous socket delivered events before caught_up.
  #deliveredEvents = false;
  readonly recovered = new StoreEvent<
    [
      {
        recovery: RealtimeRecovery;
        cursor: string;
        gap: boolean;
      }
    ]
  >();

  /** Record delivery independently of whether reconciliation has committed a cursor. */
  recordDelivery(): void {
    this.#deliveredEvents = true;
  }

  #transportGeneration = 0;
  /** Identifies the current transport attempt, including while it catches up. */
  get transportGeneration(): number {
    return this.#transportGeneration;
  }
  /** Changes when the retained data is discarded, including during event delivery. */
  resetGeneration = 0;
  #catchUpWaiters = new Set<CatchUpWaiter>();

  get resumeCursor(): string | null {
    return this.#resumeCursor;
  }

  /** Whether the next resumed transport must replace effective permission state. */
  get authorizationRefreshRequired(): boolean {
    return this.#completedAuthorizationRefreshGeneration < this.#authorizationRefreshGeneration;
  }

  /** Generation that a reconnect must reconcile, or zero when none is pending. */
  get pendingAuthorizationRefreshGeneration(): number {
    return this.authorizationRefreshRequired ? this.#authorizationRefreshGeneration : 0;
  }

  get hasUsableProjection(): boolean {
    return this.phase === 'ready' || this.phase === 'stale';
  }

  /** Whether retained data can stay mounted while a fresh snapshot hydrates. */
  get hasDisplayableView(): boolean {
    return this.hasUsableProjection || this.isRecoveringSnapshot;
  }

  beginCatchUp(): void {
    // A replacement transport owns failures from shared reads. Waiters of the
    // previous transport must not consume them, even when the view is retained.
    this.#transportGeneration++;
    if (this.phase === 'empty') this.phase = 'hydrating';
  }

  /** Preserve shared read failures while no transport owns cursor advancement. */
  endTransport(): void {
    this.#transportGeneration++;
  }

  /** Advance only after every resource and event reducer accepted the frame. */
  acceptProjectionEvent(cursor: string | undefined, reset: boolean): void {
    if (reset) {
      this.isRecoveringSnapshot = this.hasDisplayableView;
      this.phase = 'hydrating';
      this.#resumeCursor = null;
    }
    if (cursor) this.#resumeCursor = cursor;
  }

  markCaughtUp(
    cursor: string | undefined,
    authorizationRefreshGeneration = 0,
    recovery?: RealtimeRecovery,
    live = true
  ): void {
    const gap =
      (this.#caughtUpGeneration > 0 || this.#deliveredEvents) &&
      recovery !== RealtimeRecovery.RESUMED;
    if (cursor) this.#resumeCursor = cursor;
    this.#completedAuthorizationRefreshGeneration = Math.max(
      this.#completedAuthorizationRefreshGeneration,
      authorizationRefreshGeneration
    );
    const authorizationCurrent = !this.authorizationRefreshRequired;
    // A completed poll retains a usable view without authorizing absence.
    this.phase = live && authorizationCurrent ? 'ready' : 'stale';
    this.isRecoveringSnapshot = false;
    this.lastCaughtUpAt = authorizationCurrent ? Date.now() : null;
    this.#caughtUpGeneration++;
    if (cursor && recovery !== undefined) this.recovered.emit({ recovery, cursor, gap });
    for (const waiter of this.#catchUpWaiters) {
      if (waiter.afterGeneration >= this.#caughtUpGeneration) continue;
      if (waiter.authorizationRefreshGeneration > this.#completedAuthorizationRefreshGeneration)
        continue;
      clearTimeout(waiter.timeout);
      this.#catchUpWaiters.delete(waiter);
      waiter.resolve(true);
    }
  }

  /** Wait for a later transport to finish applying its projection prefix. */
  waitForNextCaughtUp(timeoutMs = PROJECTION_REFRESH_TIMEOUT_MS): Promise<boolean> {
    return this.#waitForCaughtUp(0, timeoutMs);
  }

  /** Wait until a transport reconciles at least the requested authority generation. */
  waitForAuthorizationRefresh(
    authorizationRefreshGeneration: number,
    timeoutMs = PROJECTION_REFRESH_TIMEOUT_MS
  ): Promise<boolean> {
    return this.#waitForCaughtUp(authorizationRefreshGeneration, timeoutMs);
  }

  #waitForCaughtUp(authorizationRefreshGeneration: number, timeoutMs: number): Promise<boolean> {
    const afterGeneration = this.#caughtUpGeneration;
    return new Promise<boolean>((resolve) => {
      const waiter: CatchUpWaiter = {
        afterGeneration,
        authorizationRefreshGeneration,
        resolve,
        timeout: setTimeout(() => {
          this.#catchUpWaiters.delete(waiter);
          resolve(false);
        }, timeoutMs)
      };
      this.#catchUpWaiters.add(waiter);
    });
  }

  markStale(): void {
    if (this.phase === 'ready') this.phase = 'stale';
  }

  /** Keep mounted state while the next transport refreshes effective permissions. */
  invalidateAuthorization(): number {
    this.markStale();
    this.lastCaughtUpAt = null;
    this.#authorizationRefreshGeneration++;
    return this.#authorizationRefreshGeneration;
  }

  /** Discard data readiness and the resume cursor at a projection/session reset. */
  reset(): void {
    this.resetGeneration++;
    this.phase = 'empty';
    this.isRecoveringSnapshot = false;
    this.lastCaughtUpAt = null;
    this.#resumeCursor = null;
    this.#authorizationRefreshGeneration = 0;
    this.#completedAuthorizationRefreshGeneration = 0;
    for (const waiter of this.#catchUpWaiters) {
      clearTimeout(waiter.timeout);
      waiter.resolve(false);
    }
    this.#catchUpWaiters.clear();
  }
}

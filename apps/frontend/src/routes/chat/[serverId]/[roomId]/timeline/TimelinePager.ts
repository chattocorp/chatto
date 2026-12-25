import { tick } from 'svelte';
import type { VirtualizerHandle } from 'virtua/svelte';
import { signal } from '@chatto/client/reactivity';
import type { MessagesStore } from '$lib/state/room';
import { isLoadingOlder, loadOlder, nextFrame } from '$lib/state/room/timelineViewport';

/** Load the next page when the viewport is this many viewport heights from an edge. */
const EDGE_VIEWPORTS = 3;
/** Rows must exceed the viewport by this much before the reader can scroll them. */
const SCROLLABLE_PX = 50;

/** What the pager reads from its timeline view. Each check reads the current values. */
export interface TimelinePagerView {
  readonly store: MessagesStore;
  /** The virtualized list, or undefined while the timeline renders no rows. */
  readonly list: VirtualizerHandle | undefined;
  /** False while a read or a recovery replaces the rows on screen. */
  readonly ready: boolean;
  /** True when the window has events, but none of them renders a row. */
  readonly allRowsHidden: boolean;
  /** A newer page is on screen and measured. */
  onNewerPage(): void;
}

/**
 * Loads the pages around the loaded window of one timeline view.
 *
 * {@link fill} covers rows that do not fill the viewport, because the reader
 * cannot scroll them. {@link handleScroll} covers a viewport near an edge. A
 * page can add only hidden rows and cause no scroll event, so each page that
 * moved the window checks again. A failed page waits for the next scroll event
 * or a retry, so it cannot repeat without end.
 */
export class TimelinePager {
  #disposed = false;
  /** Counts fills. Only the latest one measures the list. */
  #fill = 0;
  readonly #newerPage = signal<ReturnType<MessagesStore['loadNewer']> | null>(null);

  constructor(private readonly view: TimelinePagerView) {}

  /** Whether a newer page is loading. Reactive. */
  get isLoadingNewer(): boolean {
    return this.#newerPage.get() !== null;
  }

  /** Stop paging. A disposed pager does not read its view again. */
  dispose(): void {
    this.#disposed = true;
  }

  /**
   * Forget a pending newer page. A replaced window can then page immediately,
   * also when the superseded request has not settled yet.
   */
  reset(): void {
    this.#newerPage.set(null);
  }

  /**
   * Load pages until the rows fill the viewport. Call this when the rows
   * change. In an effect, this also tracks when the window becomes ready. It
   * does not track the loading state: the end of a failed page would retry it.
   */
  fill(): void {
    if (!this.#disposed && this.#canFill()) void this.#checkAfterLayout(++this.#fill);
  }

  /** Load the pages at the edges that the viewport is near. */
  handleScroll(): void {
    this.#check(true);
  }

  /** Load the older page again after it failed, wherever the viewport is. */
  retryOlder(): void {
    if (this.#disposed || !this.view.ready) return;
    const { store } = this.view;
    if (!isLoadingOlder(store)) void this.#loadOlder(store, true);
  }

  /** Load the newer page again after it failed, wherever the viewport is. */
  retryNewer(): void {
    if (this.#disposed || !this.view.ready) return;
    const { store } = this.view;
    if (store.needsLatestWindow && !this.#newerPage.peek()) void this.#loadNewer(store);
  }

  /** Only a window that no other read is about to replace can fill the viewport. */
  #canFill(): boolean {
    const { store, ready } = this.view;
    if (!ready) return false;
    if (store.needsLatestWindow) return !store.loadError;
    return store.isCurrent && !store.hasReachedStart;
  }

  /** A later fill can belong to a new list, so it restarts the wait. */
  async #checkAfterLayout(fill: number): Promise<void> {
    await tick();
    // Virtua measures a new list after the callbacks of its first frame.
    await nextFrame();
    await nextFrame();
    if (!this.#disposed && fill === this.#fill && this.#canFill()) this.#check(false);
  }

  /**
   * Load a page at each edge that needs one. Only a reader who scrolls can be
   * near an edge: a new list is at its start until its first scroll. A failed
   * page adds its notice to the rows, so a row change does not repeat it.
   */
  #check(nearEdges: boolean): void {
    if (this.#disposed || !this.view.ready) return;
    const { store, list, allRowsHidden } = this.view;
    let older = allRowsHidden;
    let newer = allRowsHidden;
    if (list) {
      const viewportSize = list.getViewportSize();
      // Virtua has not measured this list yet.
      if (viewportSize === 0) return;
      const above = list.getScrollOffset();
      const below = list.getScrollSize() - above - viewportSize;
      const isShort = list.getScrollSize() <= viewportSize + SCROLLABLE_PX;
      older = isShort || (nearEdges && above < viewportSize * EDGE_VIEWPORTS);
      newer = isShort || (nearEdges && below < viewportSize * EDGE_VIEWPORTS);
    }
    if (
      older &&
      (nearEdges || !store.olderPageError) &&
      !store.hasReachedStart &&
      !isLoadingOlder(store)
    ) {
      void this.#loadOlder(store, nearEdges);
    }
    if (
      newer &&
      (nearEdges || !store.newerPageError) &&
      store.needsLatestWindow &&
      !store.loadError &&
      store.canLoadNewer &&
      !this.#newerPage.peek()
    ) {
      void this.#loadNewer(store);
    }
  }

  async #loadOlder(store: MessagesStore, nearEdges: boolean): Promise<void> {
    const moved = await loadOlder(store);
    if (!moved || this.#disposed || this.view.store !== store) return;
    if (nearEdges) {
      // Virtua restores the scroll position after it measured the new rows.
      await nextFrame();
      this.#check(true);
    } else {
      this.fill();
    }
  }

  async #loadNewer(store: MessagesStore): Promise<void> {
    const page = store.loadNewer(
      () => !this.#disposed && this.view.store === store && store.needsLatestWindow
    );
    this.#newerPage.set(page);
    const isActive = () => !this.#disposed && this.#newerPage.peek() === page;
    const result = await page;
    if (result.status === 'loaded' && isActive()) {
      await tick();
      await nextFrame();
    }
    if (!isActive()) return;
    this.#newerPage.set(null);
    if (result.status !== 'loaded') return;
    this.view.onNewerPage();
    if (result.hasNewer) this.#check(true);
  }
}

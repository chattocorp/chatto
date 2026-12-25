import { describe, expect, it, vi } from 'vitest';
import { signal } from '@chatto/client/reactivity';
import type { MessagesStore } from '$lib/state/room';
import { TimelinePager } from './TimelinePager';

type NewerPage = Awaited<ReturnType<MessagesStore['loadNewer']>>;

/** Wait long enough for a page, its layout frames, and the check after it. */
async function settle() {
  for (let i = 0; i < 12; i++) {
    await new Promise<void>((resolve) =>
      typeof requestAnimationFrame === 'function'
        ? requestAnimationFrame(() => resolve())
        : setTimeout(resolve, 0)
    );
  }
}

function setup(options: { historical?: boolean; size?: number; offset?: number } = {}) {
  const loadingMore = signal(false);
  const layout = { size: options.size ?? 100, offset: options.offset ?? 0, viewport: 200 };
  const store = {
    needsLatestWindow: options.historical ?? false,
    isCurrent: !options.historical,
    hasReachedStart: false,
    canLoadNewer: true,
    loadError: null as unknown,
    olderPageError: null as unknown,
    newerPageError: null as unknown,
    get isLoadingMore() {
      return loadingMore.get();
    },
    loadMore: vi.fn(async () => false),
    loadNewer: vi.fn(async (): Promise<NewerPage> => ({ status: 'failed' }))
  };
  const list = {
    getScrollSize: () => layout.size,
    getScrollOffset: () => layout.offset,
    getViewportSize: () => layout.viewport
  };
  const view = {
    store: store as unknown as MessagesStore,
    list: list as never,
    ready: true,
    allRowsHidden: false,
    onNewerPage: vi.fn()
  };
  return { layout, store, view, pager: new TimelinePager(view) };
}

describe('TimelinePager', () => {
  it('loads older pages until the rows fill the viewport', async () => {
    const { layout, store, pager } = setup();
    store.loadMore.mockImplementation(async () => {
      layout.size += 100;
      return true;
    });
    pager.fill();
    await settle();
    await settle();
    expect(layout.size).toBe(300);
    expect(store.loadMore).toHaveBeenCalledTimes(2);
  });

  it('does not load an older page because a filled list has not scrolled yet', async () => {
    const { store, pager } = setup({ size: 5_000 });
    pager.fill();
    await settle();
    expect(store.loadMore).not.toHaveBeenCalled();

    pager.handleScroll();
    expect(store.loadMore).toHaveBeenCalledOnce();
  });

  it('loads only at the edges that the viewport is near', async () => {
    const { layout, store, pager } = setup({ historical: true, size: 5_000, offset: 2_400 });
    pager.handleScroll();
    expect(store.loadMore).not.toHaveBeenCalled();
    expect(store.loadNewer).not.toHaveBeenCalled();

    layout.offset = 4_800;
    pager.handleScroll();
    expect(store.loadMore).not.toHaveBeenCalled();
    expect(store.loadNewer).toHaveBeenCalledOnce();
  });

  it('continues after hidden pages at an edge and stops after a visible page', async () => {
    const { layout, store, pager } = setup({ size: 5_000 });
    store.loadMore.mockResolvedValueOnce(true).mockImplementationOnce(async () => {
      layout.offset = 3_000;
      return true;
    });
    pager.handleScroll();
    await settle();
    expect(store.loadMore).toHaveBeenCalledTimes(2);
  });

  it('does not repeat a failed page in either direction', async () => {
    const { store, pager } = setup({ historical: true });
    pager.fill();
    await settle();
    expect(store.loadMore).toHaveBeenCalledOnce();
    expect(store.loadNewer).toHaveBeenCalledOnce();
  });

  it('repeats a failed page for a scroll or a retry, but not for a row change', async () => {
    const { layout, store, pager } = setup({ historical: true });
    Object.assign(store, { olderPageError: new Error(), newerPageError: new Error() });
    pager.fill();
    await settle();
    expect(store.loadMore).not.toHaveBeenCalled();
    expect(store.loadNewer).not.toHaveBeenCalled();

    pager.handleScroll();
    await settle();
    expect(store.loadMore).toHaveBeenCalledTimes(1);
    expect(store.loadNewer).toHaveBeenCalledTimes(1);

    // A retry does not depend on the viewport.
    Object.assign(layout, { size: 5_000, offset: 2_400 });
    pager.retryOlder();
    pager.retryNewer();
    expect(pager.isLoadingNewer).toBe(true);
    pager.retryOlder();
    pager.retryNewer();
    await settle();
    expect(pager.isLoadingNewer).toBe(false);
    expect(store.loadMore).toHaveBeenCalledTimes(2);
    expect(store.loadNewer).toHaveBeenCalledTimes(2);

    pager.dispose();
    pager.retryOlder();
    pager.retryNewer();
    expect(store.loadMore).toHaveBeenCalledTimes(2);
    expect(store.loadNewer).toHaveBeenCalledTimes(2);
  });

  it('pages back through a window without visible rows', async () => {
    const { store, view, pager } = setup();
    Object.assign(view, { list: undefined, allRowsHidden: true });
    store.loadMore.mockImplementationOnce(async () => {
      store.hasReachedStart = true;
      return true;
    });
    pager.fill();
    await settle();
    expect(store.loadMore).toHaveBeenCalledOnce();
  });

  it('waits while another read replaces the window', async () => {
    const { store, view, pager } = setup();
    // A reconnect read keeps the rows, but the window is not current.
    store.isCurrent = false;
    pager.fill();
    await settle();
    // A failed latest read is not a historical window.
    Object.assign(store, { needsLatestWindow: true, loadError: new Error('offline') });
    pager.fill();
    await settle();
    Object.assign(store, { needsLatestWindow: false, loadError: null, isCurrent: true });
    view.ready = false;
    pager.fill();
    pager.handleScroll();
    await settle();
    expect(store.loadMore).not.toHaveBeenCalled();
    expect(store.loadNewer).not.toHaveBeenCalled();
  });

  it('measures a list that mounts during a pending fill', async () => {
    const { layout, store, pager } = setup({ historical: true, size: 5_000 });
    const frame = () =>
      new Promise<void>((resolve) =>
        typeof requestAnimationFrame === 'function'
          ? requestAnimationFrame(() => resolve())
          : setTimeout(resolve, 0)
      );
    pager.fill();
    await frame();
    // A jump replaces the list. Virtua estimates its rows until it measures them.
    Object.assign(layout, { size: 180, viewport: 0 });
    pager.fill();
    await frame();
    await frame();
    Object.assign(layout, { size: 100, viewport: 200 });
    await settle();
    expect(store.loadMore).toHaveBeenCalledOnce();
    expect(store.loadNewer).toHaveBeenCalledOnce();
  });

  it('does not check another timeline after an older page of the previous one', async () => {
    const { store, view, pager } = setup({ size: 5_000 });
    const other = setup({ size: 5_000 });
    store.loadMore.mockResolvedValue(true);
    pager.handleScroll();
    view.store = other.view.store;
    await settle();
    expect(other.store.loadMore).not.toHaveBeenCalled();
  });

  it('reports a newer page, and ignores one that a reset superseded', async () => {
    const { store, view, pager } = setup({ historical: true, size: 5_000, offset: 4_800 });
    const superseded = Promise.withResolvers<NewerPage>();
    store.loadNewer
      .mockReturnValueOnce(superseded.promise)
      .mockResolvedValueOnce({ status: 'loaded', hasNewer: false });
    pager.handleScroll();
    pager.handleScroll();
    expect(store.loadNewer).toHaveBeenCalledOnce();

    pager.reset();
    pager.handleScroll();
    superseded.resolve({ status: 'loaded', hasNewer: true });
    await settle();
    expect(store.loadNewer).toHaveBeenCalledTimes(2);
    expect(view.onNewerPage).toHaveBeenCalledOnce();
  });

  it('stops after it is disposed', async () => {
    const { store, view, pager } = setup({ historical: true });
    store.loadMore.mockResolvedValue(true);
    store.loadNewer.mockResolvedValue({ status: 'loaded', hasNewer: true });
    pager.handleScroll();
    pager.dispose();
    await settle();
    pager.fill();
    pager.handleScroll();
    expect(store.loadMore).toHaveBeenCalledOnce();
    expect(store.loadNewer).toHaveBeenCalledOnce();
    expect(view.onNewerPage).not.toHaveBeenCalled();
  });
});

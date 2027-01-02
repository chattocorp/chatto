import { tick } from 'svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { ReactiveMap } from '@chatto/client/reactivity';
import { Room } from '@chatto/api-types/api/v1/rooms_pb';
import { RoomWithViewerState } from '@chatto/api-types/api/v1/room_directory_pb';
import { createTestServerScope } from '$lib/test-utils/serverScope.svelte';
import EventListTestHarness from './EventListTestHarness.svelte';
import '../../../../../app.css';

// Keep the real Virtualizer: these tests depend on its scroll events and measurements.
vi.mock('./RoomEvent.svelte', async () => {
  const { default: RoomEvent } = await import('./EventListMediaRoomEventMock.svelte');
  return { default: RoomEvent };
});
vi.mock('$lib/state/activeServer.svelte', () => ({ getActiveServer: () => 'server-1' }));
vi.mock(
  '$lib/state/servers/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);

const nextFrame = () => new Promise<void>((resolve) => requestAnimationFrame(() => resolve()));
const ids = (prefix: string, count: number) =>
  Array.from({ length: count }, (_, index) => `${prefix}-${index}`);

async function settle() {
  for (let frame = 0; frame < 12; frame++) await nextFrame();
}

describe('EventList paging', () => {
  beforeEach(() => {
    const room = new Room({ id: 'room-1', showMembershipEvents: false });
    createTestServerScope({
      store: {
        projection: { rooms: new ReactiveMap([['room-1', new RoomWithViewerState({ room })]]) },
        realtimeSync: { isRecoveringSnapshot: false }
      },
      serverInfo: { messageEditWindowSeconds: 300 },
      ui: { activeCallRooms: { getCallId: () => null } }
    });
  });

  async function renderTimeline(props: Record<string, unknown> & { eventIds: string[] }) {
    const view = await render(EventListTestHarness, { props: { scrollToEventId: null, ...props } });
    view.container.style.cssText = 'display: flex; flex-direction: column; height: 200px;';
    const scroller = view.container.querySelector<HTMLElement>(
      '[data-testid="messages-container"]'
    )!;
    return { view, scroller };
  }

  async function scrollTo(scroller: HTMLElement, top: number) {
    scroller.dispatchEvent(new WheelEvent('wheel', { deltaY: -100, bubbles: true }));
    scroller.scrollTop = top;
    await nextFrame();
  }

  it.each([false, true])(
    'keeps the visible row in place under older rows (thread: %s)',
    async (thread) => {
      const head = thread ? ['root'] : [];
      const recent = ids('recent', 60);
      const page = Promise.withResolvers<void>();
      const onLoadMore = vi.fn(async () => {
        await page.promise;
        await view.rerender({
          eventIds: [...head, ...ids('older', 60), ...recent],
          hasReachedStart: true
        });
      });
      const { view, scroller } = await renderTimeline({
        eventIds: [...head, ...recent],
        permalinkThreadRootEventId: thread ? 'root' : null,
        rowsInThread: thread,
        onLoadMore
      });
      const rowTop = (id: string) =>
        view.container.querySelector(`[data-event-id="${id}"]`)?.getBoundingClientRect().top ??
        Number.POSITIVE_INFINITY;
      await settle();
      await vi.waitFor(async () => {
        await scrollTo(scroller, 300);
        expect(onLoadMore).toHaveBeenCalled();
      });
      await settle();
      const top = scroller.getBoundingClientRect().top;
      const visible = recent.find((id) => rowTop(id) >= top && rowTop(id) < top + 200)!;
      expect(visible).toBeDefined();
      const before = rowTop(visible);

      page.resolve();
      await tick();
      await settle();

      expect(Math.abs(rowTop(visible) - before)).toBeLessThan(2);
    }
  );

  it.each([false, true])(
    'keeps the visible row in place when a page fails and then loads (thread: %s)',
    async (thread) => {
      const head = thread ? ['root'] : [];
      const recent = ids('recent', 60);
      let attempt = Promise.withResolvers<boolean>();
      const onLoadMore = vi.fn(async () => {
        const loaded = await attempt.promise;
        await view.rerender(
          loaded
            ? {
                eventIds: [...head, ...ids('older', 60), ...recent],
                olderPageError: null,
                hasReachedStart: true
              }
            : { olderPageError: new Error('') }
        );
      });
      const { view, scroller } = await renderTimeline({
        eventIds: [...head, ...recent],
        permalinkThreadRootEventId: thread ? 'root' : null,
        rowsInThread: thread,
        onLoadMore
      });
      const row = (id: string) =>
        view.container.querySelector(`[data-event-id="${id}"]`)?.getBoundingClientRect();
      const rowTop = (id: string) => row(id)?.top ?? Number.POSITIVE_INFINITY;
      const firstVisible = () => {
        const top = scroller.getBoundingClientRect().top;
        return recent.find((id) => (row(id)?.bottom ?? 0) > top && rowTop(id) < top + 200)!;
      };
      await settle();
      await vi.waitFor(async () => {
        // Measured rows move the viewport, so repeat until the first paged row shows.
        await scrollTo(scroller, thread ? 200 : 100);
        await settle();
        expect(onLoadMore).toHaveBeenCalled();
        expect(firstVisible()).toBe('recent-0');
      });
      let visible = firstVisible();
      let before = rowTop(visible);
      expect(visible).toBeDefined();
      attempt.resolve(false);
      await settle();
      expect(view.container.querySelector('[role="alert"]')).not.toBeNull();
      expect(Math.abs(rowTop(visible) - before)).toBeLessThan(2);

      attempt = Promise.withResolvers<boolean>();
      const calls = onLoadMore.mock.calls.length;
      view.container.querySelector<HTMLElement>('[role="alert"] button')!.click();
      await settle();
      expect(onLoadMore).toHaveBeenCalledTimes(calls + 1);
      // The notice stays in place during the attempt.
      expect(view.container.querySelector('[role="alert"]')).not.toBeNull();
      visible = firstVisible();
      before = rowTop(visible);
      attempt.resolve(true);
      await settle();
      expect(view.container.querySelector('[role="alert"]')).toBeNull();
      expect(Math.abs(rowTop(visible) - before)).toBeLessThan(2);
    }
  );

  it('continues at the start after a page of hidden rows, and stops after a visible page', async () => {
    const recent = ids('recent', 60);
    const hidden = ids('hidden', 20);
    let pages = 0;
    const onLoadMore = vi.fn(async () => {
      pages += 1;
      await nextFrame();
      await view.rerender({
        eventIds: [...(pages > 1 ? ids(`older${pages}`, 60) : []), ...hidden, ...recent],
        eventKinds: Object.fromEntries(hidden.map((id) => [id, 'join' as const]))
      });
    });
    const { view, scroller } = await renderTimeline({ eventIds: recent, onLoadMore });
    await settle();
    await vi.waitFor(async () => {
      await scrollTo(scroller, 0);
      expect(onLoadMore).toHaveBeenCalled();
    });
    await settle();
    await settle();

    expect(onLoadMore).toHaveBeenCalledTimes(2);
  });

  it('does not repeat a failed page at the start without another scroll', async () => {
    const onLoadMore = vi.fn(async () => {});
    const { scroller } = await renderTimeline({ eventIds: ids('recent', 60), onLoadMore });
    await settle();
    await vi.waitFor(async () => {
      await scrollTo(scroller, 0);
      expect(onLoadMore).toHaveBeenCalled();
    });
    await settle();
    const calls = onLoadMore.mock.calls.length;
    await settle();
    expect(onLoadMore).toHaveBeenCalledTimes(calls);
  });

  it('keeps a jump target visible when both pages of a short window arrive', async () => {
    const older = Promise.withResolvers<void>();
    const newer = Promise.withResolvers<void>();
    const onComplete = vi.fn();
    const onLoadMore = vi.fn(async () => {
      await older.promise;
      await view.rerender({ eventIds: [...ids('older', 40), 'target'], hasReachedStart: true });
    });
    const onLoadNewer = vi.fn(async () => {
      await newer.promise;
      await view.rerender({
        eventIds: [...ids('older', 40), 'target', ...ids('newer', 40)],
        needsLatestWindow: false
      });
      return { status: 'loaded' as const, hasNewer: false };
    });
    const { view, scroller } = await renderTimeline({
      eventIds: ['target'],
      scrollToEventId: 'target',
      needsLatestWindow: true,
      onLoadMore,
      onLoadNewer,
      onComplete
    });
    view.container.style.height = '1200px';
    await vi.waitFor(() => {
      expect(onLoadMore).toHaveBeenCalledOnce();
      expect(onLoadNewer).toHaveBeenCalledOnce();
    });
    older.resolve();
    await nextFrame();
    newer.resolve();
    await vi.waitFor(() => expect(onComplete).toHaveBeenCalledWith(true, 'target', null));
    await settle();

    const target = view.container.querySelector('[data-event-id="target"]')!;
    const row = target.getBoundingClientRect();
    const visible = scroller.getBoundingClientRect();
    expect(row.bottom).toBeGreaterThan(visible.top);
    expect(row.top).toBeLessThan(visible.bottom);
  });

  it('fills a historical window that is too short to scroll', async () => {
    let pages = 0;
    const onLoadNewer = vi.fn(async () => {
      pages += 1;
      await view.rerender(
        pages === 1
          ? { eventIds: ['target', 'next'] }
          : { eventIds: ['target', 'next', ...ids('latest', 60)], needsLatestWindow: false }
      );
      return { status: 'loaded' as const, hasNewer: pages === 1 };
    });
    const { view } = await renderTimeline({
      eventIds: ['target'],
      needsLatestWindow: true,
      hasReachedStart: true,
      onLoadNewer
    });
    // Taller than two rows of the message mock.
    view.container.style.height = '1200px';
    await vi.waitFor(() => expect(onLoadNewer).toHaveBeenCalledTimes(2));
    await settle();
    expect(onLoadNewer).toHaveBeenCalledTimes(2);
  });
});

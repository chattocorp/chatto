import { beforeEach, describe, expect, it, vi, onTestFinished } from 'vitest';
import { page } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';
import { tick } from 'svelte';
import { Code, ConnectError } from '@connectrpc/connect';
import EventListTestHarness from './EventListTestHarness.svelte';
import {
  setVirtualizerForcedRenderedIndex,
  setVirtualizerFoundItemIndex,
  setVirtualizerScrollOffset
} from './EventListVirtualizerMock.svelte';
import { loadLocaleMessages, m } from '$lib/i18n/messages';
import { setReactiveLocale } from '$lib/i18n/state.svelte';
import type { ComposerContext, JumpToMessageState } from '$lib/state/room';
import { createTestServerScope } from '$lib/test-utils/serverScope.svelte';
import { ReactiveMap, signal } from '@chatto/client/reactivity';
import { Room } from '@chatto/api-types/api/v1/rooms_pb';
import { RoomWithViewerState } from '@chatto/api-types/api/v1/room_directory_pb';

const highlightFor = (eventId: string) => ({
  roomId: 'room-1',
  threadRootEventId: null,
  eventId,
  notificationIds: []
});

describe('EventList hidden-page backfill', () => {
  it.each([false, true])('continues through deleted pages (empty history: %s)', async (empty) => {
    let pages = 0;
    const onLoadMore = vi.fn(async () => {
      await Promise.resolve();
      pages += 1;
      await view.rerender({
        eventIds: pages === 1 ? ['deleted-older', 'deleted'] : empty ? ['deleted'] : ['visible'],
        eventKinds: { deleted: 'deleted', 'deleted-older': 'deleted' },
        hasReachedStart: pages === 2
      });
    });
    const view = await render(EventListTestHarness, {
      props: {
        eventIds: ['deleted'],
        eventKinds: { deleted: 'deleted' },
        scrollToEventId: null,
        onLoadMore
      }
    });
    await vi.waitFor(() => expect(onLoadMore).toHaveBeenCalledTimes(2));
    await expect
      .element(view.getByText(empty ? 'No messages yet' : 'visible', { exact: true }))
      .toBeVisible();
    await new Promise<void>((resolve) => requestAnimationFrame(() => resolve()));
    expect(onLoadMore).toHaveBeenCalledTimes(2);
  });

  it('does not repeat a load that makes no progress', async () => {
    // The store catches page failures and leaves its window unchanged.
    const onLoadMore = vi.fn(async () => {});
    await render(EventListTestHarness, {
      props: {
        eventIds: ['deleted'],
        eventKinds: { deleted: 'deleted' },
        scrollToEventId: null,
        onLoadMore
      }
    });
    await vi.waitFor(() => expect(onLoadMore).toHaveBeenCalledOnce());
    for (let i = 0; i < 3; i++) {
      await new Promise<void>((resolve) => requestAnimationFrame(() => resolve()));
    }
    expect(onLoadMore).toHaveBeenCalledOnce();
  });

  it('stops backfill when the component unmounts during a load', async () => {
    const pending = Promise.withResolvers<void>();
    const onStoreRead = vi.fn();
    const onLoadMore = vi.fn(async () => {
      await Promise.resolve();
      await view.rerender({ eventIds: ['deleted-older', 'deleted'] });
      await pending.promise;
    });
    const view = await render(EventListTestHarness, {
      props: {
        eventIds: ['deleted'],
        eventKinds: { deleted: 'deleted', 'deleted-older': 'deleted' },
        scrollToEventId: null,
        onLoadMore,
        onStoreRead
      }
    });
    await vi.waitFor(() => expect(onLoadMore).toHaveBeenCalledOnce());
    await view.unmount();
    onStoreRead.mockClear();
    pending.resolve();
    for (let i = 0; i < 3; i++) {
      await new Promise<void>((resolve) => requestAnimationFrame(() => resolve()));
    }
    expect(onLoadMore).toHaveBeenCalledOnce();
    expect(onStoreRead).not.toHaveBeenCalled();
  });
});

describe('membership activity display', () => {
  it.each(['join', 'leave'] as const)(
    'does not announce a hidden live %s while reading history',
    async (kind) => {
      const rooms = new ReactiveMap([
        [
          'room-1',
          new RoomWithViewerState({
            room: new Room({ id: 'room-1', showMembershipEvents: false })
          })
        ]
      ]);
      createTestServerScope({
        store: { projection: { rooms }, realtimeSync: { isRecoveringSnapshot: false } },
        ui: { activeCallRooms: { getCallId: () => null } }
      });
      setVirtualizerScrollOffset(400);
      try {
        const view = await render(EventListTestHarness, {
          props: {
            eventIds: ['old', 'latest'],
            scrollToEventId: null,
            recoveryViewport: { eventId: 'old', offset: 0 },
            hasReachedStart: true
          }
        });
        const button = view.getByTestId('jump-to-present');
        await expect.element(button).toMatchTextContent(m('room.jump_to_present'));
        await view.rerender({
          eventIds: ['old', 'latest', 'activity'],
          eventKinds: { activity: kind }
        });
        await expect.element(button).toMatchTextContent(m('room.jump_to_present'));
        // Deleted placeholders still advance the newest-message boundary.
        await view.rerender({
          eventIds: ['old', 'latest', 'activity', 'deleted'],
          eventKinds: { activity: kind, deleted: 'deleted' }
        });
        await expect.element(button).toMatchTextContent(m('room.unread_separator'));
      } finally {
        setVirtualizerScrollOffset(700);
      }
    }
  );

  it.each(['join', 'leave'] as const)(
    'hides and restores %s activity when the room setting changes',
    async (eventKind) => {
      const rooms = new ReactiveMap([
        ['room-1', new RoomWithViewerState({ room: new Room({ id: 'room-1' }) })]
      ]);
      createTestServerScope({
        store: { projection: { rooms }, realtimeSync: { isRecoveringSnapshot: false } },
        ui: { activeCallRooms: { getCallId: () => null } }
      });
      const view = await render(EventListTestHarness, {
        props: { eventIds: ['activity'], eventKind, scrollToEventId: null, hasReachedStart: true }
      });
      await expect.element(view.getByText('User activity', { exact: true })).toBeVisible();
      rooms.set(
        'room-1',
        new RoomWithViewerState({ room: new Room({ id: 'room-1', showMembershipEvents: false }) })
      );
      await expect
        .element(view.getByText('User activity', { exact: true }))
        .not.toBeInTheDocument();
      rooms.set(
        'room-1',
        new RoomWithViewerState({ room: new Room({ id: 'room-1', showMembershipEvents: true }) })
      );
      await expect.element(view.getByText('User activity', { exact: true })).toBeVisible();
    }
  );

  it('loads past a page containing only hidden activity', async () => {
    const rooms = new ReactiveMap([
      [
        'room-1',
        new RoomWithViewerState({ room: new Room({ id: 'room-1', showMembershipEvents: false }) })
      ]
    ]);
    createTestServerScope({
      store: { projection: { rooms }, realtimeSync: { isRecoveringSnapshot: false } },
      ui: { activeCallRooms: { getCallId: () => null } }
    });
    const onLoadMore = vi.fn(async () => {
      // Backfill can start during render. Wait until the harness exists.
      await Promise.resolve();
      await view.rerender({
        eventIds: ['older-message'],
        eventKind: 'message',
        hasReachedStart: true
      });
    });
    const view = await render(EventListTestHarness, {
      props: { eventIds: ['activity'], eventKind: 'join', scrollToEventId: null, onLoadMore }
    });
    await vi.waitFor(() => expect(onLoadMore).toHaveBeenCalled());
    await expect.element(view.getByText('older-message', { exact: true })).toBeVisible();
  });
});

beforeEach(() => {
  createTestServerScope({
    viewer: { id: 'test-user' },
    serverInfo: { messageEditWindowSeconds: 300 },
    store: { realtimeSync: { isRecoveringSnapshot: false } },
    ui: { activeCallRooms: { getCallId: () => null } }
  });
});

const resumeCallbacks = vi.hoisted(() => [] as Array<() => void>);

vi.mock('$lib/client', async () => ({
  ...(await import('$lib/test-utils/clientMock')).clientMockDefaults,
  serverRegistry: {
    getStore: () => ({
      currentUser: { user: { id: 'test-user' } },
      realtimeSync: { isRecoveringSnapshot: false },
      serverInfo: { messageEditWindowSeconds: 300 }
    })
  }
}));

vi.mock('virtua/svelte', async () => {
  const { default: Virtualizer } = await import('./EventListVirtualizerMock.svelte');
  return { Virtualizer };
});

vi.mock('./RoomEvent.svelte', async () => {
  const { default: RoomEvent } = await import('./EventListRoomEventMock.svelte');
  return { default: RoomEvent };
});

vi.mock('$lib/state/activeServer.svelte', () => ({
  getActiveServer: () => 'server-1'
}));

vi.mock(
  '$lib/state/servers/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);

vi.mock('$lib/state/userProfiles.svelte', () => ({
  getLiveBotOwnerUserId: (_userId: string, fallback: string | null) => fallback,
  getLiveBio: () => null,
  getLiveTimezone: () => null,
  getLiveDisplayName: (_userId: string, fallback: string) => fallback,
  getLiveAvatarUrl: (_userId: string, fallback: string | null) => fallback,
  getLiveAvatarUrlLarge: (_userId: string, fallback: string | null) => fallback,
  isCustomStatusActive: (status: unknown) => !!status,
  getLiveCustomStatus: (_userId: string, fallback: unknown) => fallback
}));

vi.mock('$lib/hooks/useTabResumeCallback.svelte', () => ({
  useTabResumeCallback: (callback: () => void) => resumeCallbacks.push(callback)
}));

describe('EventList read position', () => {
  it('shifts only for head changes, not live appends during an older-page read', async () => {
    const view = await render(EventListTestHarness, {
      eventIds: ['msg-b', 'msg-c'],
      scrollToEventId: null,
      isLoadingMore: true
    });
    const shift = () =>
      view.container.querySelector('[data-testid="virtualizer-shift"]')?.textContent;
    expect(shift()).toBe('false');
    await view.rerender({ eventIds: ['msg-b', 'msg-c', 'msg-d'] });
    expect(shift()).toBe('false');
    await view.rerender({ eventIds: ['msg-a', 'msg-b', 'msg-c', 'msg-d'] });
    expect(shift()).toBe('true');
    await view.rerender({ eventIds: ['msg-a', 'msg-b', 'msg-c', 'msg-d', 'msg-e'] });
    expect(shift()).toBe('false');
    await view.rerender({ eventIds: ['msg-b', 'msg-c', 'msg-d', 'msg-e'] });
    expect(shift()).toBe('true');
    await view.rerender({ isLoadingMore: false });
    expect(shift()).toBe('false');
    await view.rerender({ isLoadingMore: true });
    await view.rerender({ eventIds: ['msg-c', 'msg-b', 'msg-d', 'msg-e'] });
    expect(shift()).toBe('false');
    await view.rerender({ eventIds: ['other-a', 'other-b'] });
    expect(shift()).toBe('false');
  });

  it('reports the newest message while the timeline follows the bottom', async () => {
    const onReadPosition = vi.fn();
    await render(EventListTestHarness, {
      props: { eventIds: ['msg-a', 'msg-b'], scrollToEventId: null, onReadPosition }
    });

    await vi.waitFor(() =>
      expect(onReadPosition).toHaveBeenLastCalledWith(
        expect.objectContaining({ eventId: 'msg-b', latest: true })
      )
    );
  });

  it('reports the newest visible message while the timeline shows history', async () => {
    // Beyond the last item, so the lookup clamps to the newest message.
    setVirtualizerFoundItemIndex(99);
    try {
      const onReadPosition = vi.fn();
      await render(EventListTestHarness, {
        props: {
          eventIds: ['msg-a', 'msg-b'],
          scrollToEventId: null,
          needsLatestWindow: true,
          onReadPosition
        }
      });

      await vi.waitFor(() =>
        expect(onReadPosition).toHaveBeenCalledWith(
          expect.objectContaining({ eventId: 'msg-b', latest: false })
        )
      );
      expect(onReadPosition).not.toHaveBeenCalledWith(expect.objectContaining({ latest: true }));
    } finally {
      setVirtualizerFoundItemIndex(0);
    }
  });

  it('reports no position while the first page loads', async () => {
    const onReadPosition = vi.fn();
    const rendered = await render(EventListTestHarness, {
      props: { eventIds: ['msg-a'], scrollToEventId: null, isLoading: true, onReadPosition }
    });
    await tick();
    expect(onReadPosition).not.toHaveBeenCalled();

    await rendered.rerender({ isLoading: false });
    await vi.waitFor(() =>
      expect(onReadPosition).toHaveBeenCalledWith(
        expect.objectContaining({ eventId: 'msg-a', latest: true })
      )
    );
  });

  it('does not use system rows as a read position', async () => {
    const onReadPosition = vi.fn();
    await render(EventListTestHarness, {
      props: { eventIds: ['join-a'], scrollToEventId: null, eventKind: 'join', onReadPosition }
    });
    await tick();
    await tick();

    expect(onReadPosition).not.toHaveBeenCalled();
  });
});

describe('EventList jump completion', () => {
  it('stops pending bottom scrolling before reading an unmounted room', async () => {
    const frames: FrameRequestCallback[] = [];
    const requestFrame = vi
      .spyOn(window, 'requestAnimationFrame')
      .mockImplementation((callback) => {
        frames.push(callback);
        return frames.length;
      });
    const onStoreRead = vi.fn();
    const view = await render(EventListTestHarness, {
      props: { eventIds: ['message'], scrollToEventId: null, onStoreRead }
    });
    try {
      await tick();
      expect(frames.length).toBeGreaterThan(0);
      await view.unmount();
      onStoreRead.mockClear();
      for (const frame of frames.splice(0)) frame(performance.now());
      await tick();
      expect(onStoreRead).not.toHaveBeenCalled();
    } finally {
      requestFrame.mockRestore();
    }
  });
  it('can page again after recovery supersedes a forward read', async () => {
    const pending = Promise.withResolvers<{ status: 'superseded' }>();
    const onLoadNewer = vi.fn(() => pending.promise);
    const rendered = await render(EventListTestHarness, {
      props: {
        eventIds: ['old'],
        scrollToEventId: null,
        needsLatestWindow: true,
        onLoadNewer
      }
    });
    const scroll = () =>
      page.getByTestId('virtualizer-scroll-index').element().dispatchEvent(new Event('scroll'));
    scroll();
    scroll();
    expect(onLoadNewer).toHaveBeenCalledOnce();
    await rendered.rerender({
      eventIds: [],
      isLoading: true,
      recoveryViewport: { eventId: 'msg-anchor', offset: 17 }
    });
    await rendered.rerender({ eventIds: ['msg-anchor'], isLoading: false });
    await vi.waitFor(() =>
      expect(page.getByTestId('recovery-anchor').element().textContent).toBe('')
    );
    scroll();
    expect(onLoadNewer).toHaveBeenCalledTimes(2);
    pending.resolve({ status: 'superseded' });
  });
  it('shows the loading indicator until the first page arrives', async () => {
    const rendered = await render(EventListTestHarness, {
      props: { eventIds: [], scrollToEventId: null, isLoading: true }
    });
    const indicator = page.getByRole('status', { name: 'Loading messages...' });
    await expect.element(indicator).toBeInTheDocument();

    await rendered.rerender({ eventIds: [], scrollToEventId: null, isLoading: false });
    await expect.element(indicator).not.toBeInTheDocument();
    await expect.element(page.getByText('No messages yet')).toBeVisible();
  });
  it('shows a failed read with a retry that loads the latest window', async () => {
    const onJumpToPresent = vi.fn(async () => true);
    const onPresentRequested = vi.fn();
    const onReachedBottom = vi.fn();
    const rendered = await render(EventListTestHarness, {
      props: {
        eventIds: [],
        scrollToEventId: null,
        loadError: new ConnectError('offline', Code.Unavailable),
        onJumpToPresent,
        onPresentRequested,
        onReachedBottom
      }
    });
    await expect.element(page.getByRole('alert')).toMatchTextContent(m('common.error.network'));
    await expect.element(page.getByText('No messages yet')).not.toBeInTheDocument();

    await page.getByRole('button', { name: m('common.retry') }).click();
    expect(onJumpToPresent).toHaveBeenCalledOnce();
    // A retry is not a jump to the present: it keeps the unread separator
    // and the highlight for the normal first landing.
    expect(onPresentRequested).not.toHaveBeenCalled();
    expect(onReachedBottom).not.toHaveBeenCalled();

    await rendered.rerender({ eventIds: [], scrollToEventId: null, loadError: new Error('') });
    await expect.element(page.getByRole('alert')).toMatchTextContent('Could not load messages.');
  });
  it('shows a failed older page with a retry above the rows', async () => {
    // The virtualizer mock renders one row.
    setVirtualizerForcedRenderedIndex(0);
    onTestFinished(() => setVirtualizerForcedRenderedIndex(null));
    const onLoadMore = vi.fn(async () => {});
    const props = { eventIds: ['msg-a'], scrollToEventId: null, onLoadMore };
    const rendered = await render(EventListTestHarness, {
      props: { ...props, olderPageError: new Error('') }
    });
    await expect.element(page.getByRole('alert')).toMatchTextContent('Could not load messages.');
    expect(onLoadMore).not.toHaveBeenCalled();
    await page.getByRole('button', { name: m('common.retry') }).click();
    expect(onLoadMore).toHaveBeenCalledOnce();

    await rendered.rerender({ ...props, olderPageError: null });
    await expect.element(page.getByRole('alert')).not.toBeInTheDocument();
  });
  it('shows a failed newer page with a retry only in a historical window', async () => {
    const onLoadNewer = vi.fn(async () => ({ status: 'failed' as const }));
    const props = {
      eventIds: ['msg-a'],
      scrollToEventId: null,
      hasReachedStart: true,
      newerPageError: new ConnectError('offline', Code.Unavailable),
      onLoadNewer
    };
    const rendered = await render(EventListTestHarness, {
      props: { ...props, needsLatestWindow: true }
    });
    await expect.element(page.getByRole('alert')).toMatchTextContent(m('common.error.network'));
    expect(onLoadNewer).not.toHaveBeenCalled();
    await page.getByRole('button', { name: m('common.retry') }).click();
    expect(onLoadNewer).toHaveBeenCalledOnce();

    await rendered.rerender({ ...props, needsLatestWindow: false });
    await expect.element(page.getByRole('alert')).not.toBeInTheDocument();
  });
  it('clears the anchor of its store when it unmounts', async () => {
    // A closed thread pane relies on this to show the latest replies next time.
    const onClearAnchor = vi.fn();
    const rendered = await render(EventListTestHarness, {
      props: { eventIds: ['msg-a'], scrollToEventId: null, onClearAnchor }
    });
    await expect.element(page.getByText('msg-a', { exact: true })).toBeVisible();
    expect(onClearAnchor).not.toHaveBeenCalled();

    await rendered.unmount();
    expect(onClearAnchor).toHaveBeenCalledOnce();
  });
  it('keeps retained rows visible after a failed read', async () => {
    await render(EventListTestHarness, {
      props: {
        eventIds: ['msg-retained'],
        scrollToEventId: null,
        loadError: new ConnectError('offline', Code.Unavailable)
      }
    });
    await expect.element(page.getByText('msg-retained', { exact: true })).toBeVisible();
    await expect.element(page.getByRole('alert')).not.toBeInTheDocument();
  });
  it('shows the retry below a retained thread root after a failed read', async () => {
    await render(EventListTestHarness, {
      props: {
        eventIds: ['msg-root'],
        permalinkThreadRootEventId: 'msg-root',
        scrollToEventId: null,
        loadError: new ConnectError('offline', Code.Unavailable)
      }
    });
    await expect.element(page.getByText('msg-root', { exact: true })).toBeVisible();
    await expect.element(page.getByRole('button', { name: m('common.retry') })).toBeVisible();
  });
  it.each([Code.NotFound, Code.PermissionDenied])(
    'shows the empty message without a retry for code %s',
    async (code) => {
      await render(EventListTestHarness, {
        props: { eventIds: [], scrollToEventId: null, loadError: new ConnectError('', code) }
      });
      await expect.element(page.getByText('No messages yet')).toBeVisible();
      await expect
        .element(page.getByRole('button', { name: m('common.retry') }))
        .not.toBeInTheDocument();
    }
  );
  it('releases the saved position when recovery produces an empty timeline', async () => {
    await render(EventListTestHarness, {
      props: {
        eventIds: [],
        scrollToEventId: null,
        recoveryViewport: { eventId: 'removed', offset: 17 }
      }
    });
    await vi.waitFor(() =>
      expect(page.getByTestId('recovery-anchor').element().textContent).toBe('')
    );
  });
  it('restores the saved event and pixel offset after a cleared timeline loads', async () => {
    const rendered = await render(EventListTestHarness, {
      props: {
        eventIds: [],
        scrollToEventId: null,
        isLoading: true,
        recoveryViewport: { eventId: 'msg-anchor', offset: 17 }
      }
    });
    await rendered.rerender({
      eventIds: ['msg-before', 'msg-anchor', 'msg-after'],
      scrollToEventId: null,
      isLoading: false,
      recoveryViewport: { eventId: 'msg-anchor', offset: 17 }
    });
    await expect.element(page.getByText('msg-anchor', { exact: true })).toBeVisible();
    await expect
      .element(page.getByTestId('virtualizer-scroll-alignment'))
      .toMatchTextContent('start');
    await expect.element(page.getByTestId('virtualizer-scroll-offset')).toMatchTextContent('17');
  });
  it('signals completion after highlighting a rendered target', async () => {
    const onComplete = vi.fn();
    await render(EventListTestHarness, {
      props: {
        eventIds: ['msg-target'],
        scrollToEventId: 'msg-target',
        onComplete
      }
    });

    await expect.element(page.getByText('msg-target', { exact: true })).toBeInTheDocument();
    await expect.element(page.getByTestId('virtualizer-scroll-index')).not.toHaveTextContent('');
    await vi.waitFor(() =>
      expect(onComplete).toHaveBeenCalledExactlyOnceWith(true, 'msg-target', null)
    );
  });

  it('signals completion after bounded retries when the target is not rendered', async () => {
    const onComplete = vi.fn();
    await render(EventListTestHarness, {
      props: {
        eventIds: ['msg-other'],
        scrollToEventId: 'msg-target',
        onComplete
      }
    });

    await vi.waitFor(() =>
      expect(onComplete).toHaveBeenCalledExactlyOnceWith(false, 'msg-target', null)
    );
  });

  it('completes an ordinary jump after cancelling its pending notification target', async () => {
    const onComplete = vi.fn();
    const rendered = await render(EventListTestHarness, {
      props: {
        eventIds: ['msg-new'],
        scrollToEventId: 'msg-old',
        highlightRequest: {
          roomId: 'room-1',
          threadRootEventId: null,
          eventId: 'msg-old',
          notificationIds: ['notification-old']
        },
        onComplete
      }
    });

    await rendered.rerender({
      eventIds: ['msg-new'],
      scrollToEventId: 'msg-new',
      highlightRequest: null,
      onComplete
    });

    await expect.element(page.getByText('msg-new', { exact: true })).toBeInTheDocument();
    await vi.waitFor(() =>
      expect(onComplete).toHaveBeenCalledExactlyOnceWith(true, 'msg-new', null)
    );
  });

  it('acknowledges only the latest request after another click on the same message', async () => {
    const onComplete = vi.fn();
    const first = {
      roomId: 'room-1',
      threadRootEventId: null,
      eventId: 'msg-target',
      notificationIds: ['notification-1']
    };
    const second = { ...first, notificationIds: ['notification-2'] };
    const rendered = await render(EventListTestHarness, {
      props: {
        eventIds: ['msg-target'],
        scrollToEventId: 'msg-target',
        highlightRequest: first,
        onComplete
      }
    });
    await vi.waitFor(() =>
      expect(page.getByText('msg-target', { exact: true }).element().classList).toContain(
        'highlight-flash'
      )
    );

    await rendered.rerender({ highlightRequest: second });
    await vi.waitFor(() =>
      expect(onComplete).toHaveBeenCalledExactlyOnceWith(true, 'msg-target', second)
    );
  });

  it('does not acknowledge a mounted target outside the timeline viewport', async () => {
    const onComplete = vi.fn();
    const rendered = await render(EventListTestHarness, {
      props: {
        eventIds: ['msg-target'],
        scrollToEventId: null,
        onComplete
      }
    });
    // The virtualizer mock mounts the row but does not move it into the viewport.
    // Place the whole list outside its clipping viewport before starting the jump.
    const container = rendered.container.querySelector(
      '[data-testid="messages-container"]'
    ) as HTMLElement;
    expect(container).not.toBeNull();
    container.style.height = '1px';
    container.style.overflow = 'hidden';
    await rendered.rerender({ scrollToEventId: 'msg-target' });

    await vi.waitFor(() =>
      expect(onComplete).toHaveBeenCalledExactlyOnceWith(false, 'msg-target', null)
    );
  });

  it('cancels a pending scroll attempt when unmounted', async () => {
    const animationFrames: FrameRequestCallback[] = [];
    vi.stubGlobal(
      'requestAnimationFrame',
      vi.fn((callback: FrameRequestCallback) => {
        animationFrames.push(callback);
        return animationFrames.length;
      })
    );
    const onComplete = vi.fn();
    try {
      const rendered = await render(EventListTestHarness, {
        props: {
          eventIds: ['msg-other'],
          scrollToEventId: 'msg-never-mounted',
          onComplete
        }
      });

      await vi.waitFor(() => expect(animationFrames.length).toBeGreaterThan(0));
      await rendered.unmount();
      for (let index = 0; index < 100 && animationFrames[index]; index++) {
        animationFrames[index](index * 16);
      }

      expect(onComplete).not.toHaveBeenCalled();
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it('cancels a pending in-window jump when the reader returns to present', async () => {
    let jumpState!: JumpToMessageState;
    const onPresentRequested = vi.fn();
    const loadLatest = vi.fn(async () => true);
    await render(EventListTestHarness, {
      props: {
        eventIds: ['msg-visible'],
        scrollToEventId: 'msg-awaiting-mount',
        onPresentRequested,
        onJumpToPresent: loadLatest,
        onComposerReady: (context) => {
          jumpState = context.jumpState;
        }
      }
    });

    const button = page.getByTestId('jump-to-present');
    await expect.element(button).toBeVisible();
    (button.element() as HTMLButtonElement).click();

    expect(jumpState.scrollToEventId).toBeNull();
    expect(onPresentRequested).toHaveBeenCalledOnce();
    expect(loadLatest).not.toHaveBeenCalled();
  });

  it('reloads history after a second jump misses its target', async () => {
    let jumpState!: JumpToMessageState;
    const loadLatest = vi.fn(async () => true);
    await render(EventListTestHarness, {
      props: {
        eventIds: ['old'],
        scrollToEventId: 'old',
        needsLatestWindow: true,
        onJumpToPresent: loadLatest,
        onComposerReady: (context) => {
          jumpState = context.jumpState;
        }
      }
    });
    const button = page.getByTestId('jump-to-present');
    await expect.element(button).toBeVisible();
    await expect(jumpState.jumpToMessage('missing')).resolves.toBe(false);
    await tick();
    (button.element() as HTMLButtonElement).click();
    expect(loadLatest).toHaveBeenCalledOnce();
  });

  it('cancels a pending jump without another read when the reader returns to present', async () => {
    const loadLatest = vi.fn(async () => true);
    const onCancelJump = vi.fn();
    const view = await render(EventListTestHarness, {
      props: {
        eventIds: ['latest'],
        scrollToEventId: 'latest',
        onJumpToPresent: loadLatest,
        onCancelJump
      }
    });
    const button = page.getByTestId('jump-to-present');
    await expect.element(button).toBeVisible();
    // A second jump has started but its page has not arrived yet.
    await view.rerender({ isLoading: true, scrollToEventId: null });
    (button.element() as HTMLButtonElement).click();
    expect(onCancelJump).toHaveBeenCalledOnce();
    // The latest rows are still loaded.
    expect(loadLatest).not.toHaveBeenCalled();
  });

  it('keeps the button at the bottom of a historical window', async () => {
    const completed = vi.fn();
    await render(EventListTestHarness, {
      props: {
        eventIds: ['old'],
        scrollToEventId: 'old',
        needsLatestWindow: true,
        onComplete: completed
      }
    });
    const button = page.getByTestId('jump-to-present');
    await expect.element(button).toBeVisible();
    const element = button.element();
    await vi.waitFor(() => expect(completed).toHaveBeenCalledWith(true, 'old', null));
    // A button that is fading out is still visible but no longer clickable.
    expect(element).not.toHaveAttribute('inert');
    await expect.element(button).toBeVisible();
  });

  it('keeps the reader in place when the last newer page extends past the viewport', async () => {
    const onReachedBottom = vi.fn();
    const pending = Promise.withResolvers<{ status: 'loaded'; hasNewer: boolean }>();
    const onLoadNewer = vi.fn(() => pending.promise);
    setVirtualizerScrollOffset(400);
    try {
      const view = await render(EventListTestHarness, {
        props: {
          eventIds: ['old'],
          scrollToEventId: null,
          recoveryViewport: { eventId: 'old', offset: 0 },
          needsLatestWindow: true,
          onReachedBottom,
          onLoadNewer
        }
      });
      await vi.waitFor(() =>
        expect(page.getByTestId('recovery-anchor').element().textContent).toBe('')
      );
      page.getByTestId('virtualizer-scroll-index').element().dispatchEvent(new Event('scroll'));
      expect(onLoadNewer).toHaveBeenCalledOnce();
      await view.rerender({ eventIds: ['old', 'latest'], needsLatestWindow: false });
      pending.resolve({ status: 'loaded', hasNewer: false });
      await tick();
      await new Promise((resolve) => requestAnimationFrame(resolve));
      expect(onReachedBottom).not.toHaveBeenCalled();
      await expect
        .element(page.getByTestId('jump-to-present'))
        .toMatchTextContent(m('room.jump_to_present'));
    } finally {
      setVirtualizerScrollOffset(700);
    }
  });

  it.each([
    ['reconnect', { readPending: true }],
    ['projection reset', { isLoading: true, eventIds: [] as string[] }],
    ['pending jump', { isLoading: true }]
  ] as const)('announces new messages after a %s', async (_reason, pending) => {
    const view = await render(EventListTestHarness, {
      props: {
        eventIds: ['old'],
        scrollToEventId: null,
        recoveryViewport: { eventId: 'old', offset: 0 }
      }
    });
    const button = page.getByTestId('jump-to-present');
    await expect.element(button).toMatchTextContent(m('room.jump_to_present'));
    await view.rerender({ ...pending, recoveryViewport: null });
    await view.rerender({ eventIds: ['old', 'new'], isLoading: false, readPending: false });
    expect(button.element()).toMatchTextContent(m('room.unread_separator'));
  });

  it('keeps the button hidden at the bottom during a pending read with retained rows', async () => {
    const view = await render(EventListTestHarness, {
      props: { eventIds: ['old'], scrollToEventId: null }
    });
    await view.rerender({ readPending: true });
    expect(page.getByTestId('jump-to-present').query()).toBeNull();
  });

  it('does not page forward or save a history anchor while refreshing the latest window', async () => {
    const onSetAnchor = vi.fn();
    const onLoadNewer = vi.fn(async () => ({ status: 'declined' as const }));
    await render(EventListTestHarness, {
      props: {
        eventIds: ['old'],
        scrollToEventId: null,
        readPending: true,
        hasReachedStart: true,
        onSetAnchor,
        onLoadNewer
      }
    });
    page.getByTestId('virtualizer-scroll-index').element().dispatchEvent(new Event('scroll'));
    expect(onSetAnchor).toHaveBeenCalledWith(null);
    expect(onLoadNewer).not.toHaveBeenCalled();
  });

  it('waits for the pending read instead of replacing its retained window on click', async () => {
    const reload = vi.fn(async () => true);
    const view = await render(EventListTestHarness, {
      props: {
        eventIds: ['old'],
        scrollToEventId: null,
        recoveryViewport: { eventId: 'old', offset: 0 },
        onJumpToPresent: reload
      }
    });
    const button = page.getByTestId('jump-to-present');
    await expect.element(button).toBeVisible();
    await view.rerender({ readPending: true, recoveryViewport: null });
    (button.element() as HTMLButtonElement).click();
    expect(reload).not.toHaveBeenCalled();
    await view.rerender({ eventIds: ['old', 'new'], readPending: false, recoveryViewport: null });
    await expect.element(button).not.toBeInTheDocument();
  });

  it('retries the bottom scroll when a snapshot finishes with the same rows', async () => {
    const recovering = signal(false);
    createTestServerScope({
      store: {
        realtimeSync: {
          get isRecoveringSnapshot() {
            return recovering.get();
          }
        }
      },
      ui: { activeCallRooms: { getCallId: () => null } }
    });
    const view = await render(EventListTestHarness, {
      props: { eventIds: ['msg'], scrollToEventId: 'msg' }
    });
    const button = page.getByTestId('jump-to-present');
    await expect.element(button).toBeVisible();
    recovering.set(true);
    await tick();
    const scroller = view.container.querySelector<HTMLElement>(
      '[data-testid="messages-container"]'
    )!;
    const bottom = vi.spyOn(scroller, 'scrollTop', 'set');
    try {
      (button.element() as HTMLButtonElement).click();
      await tick();
      expect(bottom).not.toHaveBeenCalled();
      recovering.set(false);
      await vi.waitFor(() => expect(bottom).toHaveBeenCalledWith(scroller.scrollHeight));
    } finally {
      bottom.mockRestore();
    }
  });

  it('scrolls to present after the latest window finishes loading', async () => {
    let finishLoading: ((loaded: boolean) => void) | undefined;
    const latestLoaded = new Promise<boolean>((resolve) => {
      finishLoading = resolve;
    });
    const onJumpToPresent = vi.fn(() => latestLoaded);
    const onPresentRequested = vi.fn();
    const rendered = await render(EventListTestHarness, {
      props: {
        eventIds: ['msg-target'],
        scrollToEventId: 'msg-target',
        needsLatestWindow: true,
        onJumpToPresent,
        onPresentRequested,
        highlightRequest: highlightFor('msg-target')
      }
    });

    await expect.element(page.getByTestId('jump-to-present')).toBeVisible();
    expect(page.getByTestId('jump-to-present').element().classList).toContain('z-40');
    await expect
      .element(page.getByTestId('virtualizer-scroll-alignment'))
      .toMatchTextContent('center');
    const scroller = rendered.container.querySelector<HTMLElement>(
      '[data-testid="messages-container"]'
    )!;
    const scrollToBottom = vi.spyOn(scroller, 'scrollTop', 'set');
    (page.getByTestId('jump-to-present').element() as HTMLButtonElement).click();
    expect(onPresentRequested).toHaveBeenCalledOnce();
    expect(onJumpToPresent).toHaveBeenCalledOnce();
    await expect
      .element(page.getByTestId('virtualizer-scroll-alignment'))
      .toMatchTextContent('center');

    // The pane releases the highlight and the store clears its rows for the read.
    await rendered.rerender({
      eventIds: [],
      isLoading: true,
      scrollToEventId: null,
      highlightRequest: null
    });
    scroller.dispatchEvent(new WheelEvent('wheel'));
    expect(scrollToBottom).not.toHaveBeenCalled();
    finishLoading?.(true);
    await rendered.rerender({ eventIds: ['latest'], isLoading: false, needsLatestWindow: false });
    await vi.waitFor(() => expect(scrollToBottom).toHaveBeenCalledWith(scroller.scrollHeight));
    scrollToBottom.mockRestore();
  });

  it('leaves a historical window when the viewer posts a message', async () => {
    let composer: ComposerContext | undefined;
    const onCancelJump = vi.fn();
    const onJumpToPresent = vi.fn(async () => true);
    const onPresentRequested = vi.fn();
    const rendered = await render(EventListTestHarness, {
      props: {
        eventIds: ['old'],
        scrollToEventId: null,
        needsLatestWindow: true,
        onJumpToPresent,
        onPresentRequested,
        onCancelJump,
        onComposerReady: (context: ComposerContext) => (composer = context)
      }
    });
    await vi.waitFor(() => expect(composer).toBeDefined());

    composer!.scrollState.requestScrollToBottom();
    expect(onJumpToPresent).toHaveBeenCalledOnce();
    expect(onPresentRequested).toHaveBeenCalledOnce();

    // At the present, posting scrolls without another read.
    await rendered.rerender({ eventIds: ['old', 'posted'], needsLatestWindow: false });
    const scroller = rendered.container.querySelector<HTMLElement>(
      '[data-testid="messages-container"]'
    )!;
    const scrollToBottom = vi.spyOn(scroller, 'scrollTop', 'set');
    composer!.scrollState.requestScrollToBottom();
    await vi.waitFor(() => expect(scrollToBottom).toHaveBeenCalledWith(scroller.scrollHeight));
    expect(onJumpToPresent).toHaveBeenCalledOnce();
    // A jump that is still loading must not replace the window with the post.
    expect(onCancelJump).toHaveBeenCalledOnce();
    scrollToBottom.mockRestore();
  });

  it('completes initialization when a bottom scroll supersedes the initial request', async () => {
    const animationFrames: FrameRequestCallback[] = [];
    vi.stubGlobal(
      'requestAnimationFrame',
      vi.fn((callback: FrameRequestCallback) => {
        animationFrames.push(callback);
        return animationFrames.length;
      })
    );
    try {
      const rendered = await render(EventListTestHarness, {
        props: {
          eventIds: ['msg-target'],
          scrollToEventId: null
        }
      });

      const scroller = rendered.container.querySelector<HTMLElement>(
        '[data-testid="messages-container"]'
      )!;
      const scrollToBottom = vi.spyOn(scroller, 'scrollTop', 'set');

      await vi.waitFor(() => expect(animationFrames.length).toBeGreaterThan(0));
      // A newly arrived message starts a second bottom scroll.
      await rendered.rerender({
        eventIds: ['msg-target', 'msg-next'],
        scrollToEventId: null
      });

      for (let frame = 0; frame < 50; frame++) {
        await vi.waitFor(() => expect(animationFrames.length).toBeGreaterThan(0));
        animationFrames.shift()?.(frame * 16);
        if (scrollToBottom.mock.calls.length >= 7) {
          break;
        }
      }
      expect(scrollToBottom.mock.calls.length).toBeGreaterThanOrEqual(7);
      scrollToBottom.mockRestore();
      await Promise.resolve();

      const resume = resumeCallbacks.at(-1);
      expect(resume).toBeDefined();
      setVirtualizerScrollOffset(400);
      resume?.();
      await expect.element(page.getByTestId('jump-to-present')).toBeVisible();
    } finally {
      setVirtualizerScrollOffset(700);
      vi.unstubAllGlobals();
    }
  });

  it('preserves an expanded system group across virtual row remounts and resets it by room', async () => {
    const initialEventIds = ['join-1', 'join-2', 'join-3', 'join-4', 'join-5'];
    const rendered = await render(EventListTestHarness, {
      props: {
        eventIds: initialEventIds,
        eventKind: 'join',
        scrollToEventId: null
      }
    });

    await page.getByRole('button', { name: '2 others' }).click();
    await expect.element(page.getByRole('button', { name: 'show less' })).toBeVisible();

    // Replace the anchor, as a new window can, while keeping overlapping events.
    const extendedEventIds = [...initialEventIds.slice(0, -1), 'join-0', 'join-6'];
    await rendered.rerender({
      eventIds: extendedEventIds,
      eventKind: 'join',
      scrollToEventId: null
    });
    await expect
      .element(page.getByTestId('virtualizer-rendered-key'))
      .toHaveAttribute('data-rendered-key', 'system-group-join-6');
    await expect.element(page.getByRole('button', { name: 'show less' })).toBeVisible();

    await page.getByRole('button', { name: 'show less' }).click();
    await expect.element(page.getByRole('button', { name: '3 others' })).toBeVisible();

    await page.getByRole('button', { name: '3 others' }).click();
    await rendered.rerender({
      eventIds: extendedEventIds,
      roomId: 'room-2',
      eventKind: 'join',
      scrollToEventId: null
    });
    await expect.element(page.getByRole('button', { name: '3 others' })).toBeVisible();
  });
});

describe('EventList localisation', () => {
  it.each([
    ['', 'Dies ist der Anfang dieser Unterhaltung.'],
    ['group-1', 'Hier beginnt dieser Raum.']
  ])('localises the timeline start for group ID "%s"', async (groupId, expected) => {
    const rooms = new Map([
      ['room-1', new RoomWithViewerState({ room: new Room({ id: 'room-1', groupId }) })]
    ]);
    createTestServerScope({
      store: { projection: { rooms }, realtimeSync: { isRecoveringSnapshot: false } },
      ui: { activeCallRooms: { getCallId: () => null } }
    });
    await loadLocaleMessages('de-DE');
    setReactiveLocale('de-DE');
    setVirtualizerForcedRenderedIndex(0);

    try {
      await render(EventListTestHarness, {
        props: {
          eventIds: ['msg-first'],
          scrollToEventId: null,
          hasReachedStart: true
        }
      });

      await expect.element(page.getByText(expected)).toBeVisible();
    } finally {
      setVirtualizerForcedRenderedIndex(null);
      await loadLocaleMessages('en-GB');
      setReactiveLocale('en-GB');
    }
  });
});

describe('EventList unread entry landing', () => {
  const eventIds = ['msg-1', 'msg-2', 'msg-3'];

  /** Observe native bottom scrolling separately from virtualized message jumps. */
  function observeBottomScroll(container: HTMLElement) {
    const scroller = container.querySelector<HTMLElement>('[data-testid="messages-container"]')!;
    return vi.spyOn(scroller, 'scrollTop', 'set');
  }

  async function nextFrames(count = 3) {
    for (let frame = 0; frame < count; frame++) {
      await new Promise<void>((resolve) => requestAnimationFrame(() => resolve()));
    }
  }

  it('lands on the unread separator when the marker resolves after entry', async () => {
    setVirtualizerScrollOffset(400);
    try {
      const rendered = await render(EventListTestHarness, {
        props: { eventIds, scrollToEventId: null }
      });
      const bottomScroll = observeBottomScroll(rendered.container);
      await vi.waitFor(() => expect(bottomScroll).toHaveBeenCalled());

      await rendered.rerender({
        eventIds,
        scrollToEventId: null,
        unreadAfterEventId: 'msg-2'
      });

      await expect
        .element(page.getByTestId('virtualizer-rendered-key'))
        .toHaveAttribute('data-rendered-key', 'unread-separator-msg-2');
      await expect
        .element(page.getByTestId('virtualizer-scroll-alignment'))
        .toMatchTextContent('start');
      await expect.element(page.getByTestId('jump-to-present')).toBeVisible();
    } finally {
      setVirtualizerScrollOffset(700);
    }
  });

  it('waits for the viewer to return before landing on a separator placed while away', async () => {
    setVirtualizerScrollOffset(400);
    try {
      const rendered = await render(EventListTestHarness, {
        props: { eventIds, scrollToEventId: null }
      });
      const bottomScroll = observeBottomScroll(rendered.container);
      await vi.waitFor(() => expect(bottomScroll).toHaveBeenCalled());

      window.dispatchEvent(new Event('blur'));
      await rendered.rerender({
        eventIds,
        scrollToEventId: null,
        unreadAfterEventId: 'msg-2'
      });
      await nextFrames();

      // While away, the timeline keeps following the latest message.
      expect(page.getByTestId('virtualizer-scroll-alignment').element().textContent).toBe('');

      window.dispatchEvent(new Event('focus'));

      await expect
        .element(page.getByTestId('virtualizer-rendered-key'))
        .toHaveAttribute('data-rendered-key', 'unread-separator-msg-2');
      await expect
        .element(page.getByTestId('virtualizer-scroll-alignment'))
        .toMatchTextContent('start');
    } finally {
      window.dispatchEvent(new Event('focus'));
      setVirtualizerScrollOffset(700);
    }
  });

  it('lets the jump button cancel a running landing', async () => {
    const frames: FrameRequestCallback[] = [];
    const requestFrame = vi
      .spyOn(window, 'requestAnimationFrame')
      .mockImplementation((callback) => {
        frames.push(callback);
        return frames.length;
      });
    setVirtualizerScrollOffset(400);
    try {
      const rendered = await render(EventListTestHarness, {
        props: {
          eventIds,
          scrollToEventId: null,
          unreadAfterEventId: 'msg-2'
        }
      });
      const bottomScroll = observeBottomScroll(rendered.container);
      await expect.element(page.getByTestId('jump-to-present')).toBeVisible();

      (page.getByTestId('jump-to-present').element() as HTMLButtonElement).click();
      for (let frame = 0; frame < 60 && frames.length > 0; frame++) {
        frames.shift()?.(frame * 16);
        await tick();
        await Promise.resolve();
      }
      // Real frames let the button's fade-out transition finish.
      requestFrame.mockRestore();

      await expect.element(page.getByTestId('jump-to-present')).not.toBeInTheDocument();
      expect(bottomScroll).toHaveBeenCalled();
    } finally {
      requestFrame.mockRestore();
      setVirtualizerScrollOffset(700);
    }
  });

  it('skips the landing when the entry targets a specific message', async () => {
    const rendered = await render(EventListTestHarness, {
      props: {
        eventIds,
        scrollToEventId: null,
        unreadAfterEventId: 'msg-2',
        highlightRequest: highlightFor('msg-3')
      }
    });
    const bottomScroll = observeBottomScroll(rendered.container);
    await nextFrames();

    // The highlight can clear without a jump, for example when the target
    // is missing. The entry still does not move to the separator.
    await rendered.rerender({
      eventIds,
      scrollToEventId: null,
      unreadAfterEventId: 'msg-2',
      highlightRequest: null
    });
    await vi.waitFor(() => expect(bottomScroll).toHaveBeenCalled());
    await nextFrames();

    expect(page.getByTestId('virtualizer-scroll-alignment').element().textContent).toBe('');
  });

  it('lands again when a thread timeline switches to another thread', async () => {
    const threadProps = (threadId: string, marker: string | null) => ({
      eventIds,
      permalinkThreadRootEventId: threadId,
      scrollToEventId: null,
      unreadAfterEventId: marker
    });
    const rendered = await render(EventListTestHarness, {
      props: threadProps('thread-1', 'msg-2')
    });
    const bottomScroll = observeBottomScroll(rendered.container);
    await expect
      .element(page.getByTestId('virtualizer-rendered-key'))
      .toHaveAttribute('data-rendered-key', 'unread-separator-msg-2');

    await rendered.rerender(threadProps('thread-2', null));
    await rendered.rerender({ ...threadProps('thread-2', null), eventIds: [...eventIds, 'msg-4'] });
    await vi.waitFor(() => expect(bottomScroll).toHaveBeenCalled());

    await rendered.rerender({
      ...threadProps('thread-2', 'msg-3'),
      eventIds: [...eventIds, 'msg-4']
    });
    await expect
      .element(page.getByTestId('virtualizer-scroll-alignment'))
      .toMatchTextContent('start');
    await expect
      .element(page.getByTestId('virtualizer-rendered-key'))
      .toHaveAttribute('data-rendered-key', 'unread-separator-msg-3');
  });

  it('keeps the viewport when the user scrolls before the marker resolves', async () => {
    const rendered = await render(EventListTestHarness, {
      props: { eventIds, scrollToEventId: null }
    });
    const bottomScroll = observeBottomScroll(rendered.container);
    await vi.waitFor(() => expect(bottomScroll).toHaveBeenCalled());

    page
      .getByTestId('messages-container')
      .element()
      .dispatchEvent(new WheelEvent('wheel', { deltaY: -100, bubbles: true }));
    await rendered.rerender({
      eventIds,
      scrollToEventId: null,
      unreadAfterEventId: 'msg-2'
    });
    await nextFrames();

    expect(page.getByTestId('virtualizer-scroll-alignment').element().textContent).toBe('');
  });
});

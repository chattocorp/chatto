import { afterEach, describe, expect, it, vi } from 'vitest';
import { TimelineEventKind, type TimelineEventView } from '@chatto/client/timeline/timelineEvents';
import { MessagesStore } from '@chatto/client/room/messages/MessagesStore';
import { timelineShiftsFromEnd } from './timelineShift';

type StoreArgs = ConstructorParameters<typeof MessagesStore>;
type TimelineAPI = NonNullable<StoreArgs[3]>;
type Page = Awaited<ReturnType<TimelineAPI['getRoomEvents']>>;

function message(id: string, second: number, threadRootEventId: string | null): TimelineEventView {
  return {
    id,
    createdAt: new Date(Date.UTC(2026, 0, 1, 0, 0, second)).toISOString(),
    actorId: 'user',
    actor: null,
    event: {
      kind: TimelineEventKind.MessagePosted,
      roomId: 'room',
      body: id,
      attachments: [],
      reactions: [],
      threadRootEventId,
      threadParticipants: []
    }
  } as unknown as TimelineEventView;
}

describe('timelineShiftsFromEnd', () => {
  afterEach(() => vi.restoreAllMocks());

  it.each([false, true])(
    'shifts for a failed older page and for the page that replaces it (thread: %s)',
    async (thread) => {
      vi.spyOn(console, 'error').mockImplementation(() => {});
      const root = thread ? 'root' : null;
      const head = thread ? [message('root', 0, null)] : [];
      const recent = Array.from({ length: 60 }, (_, i) => message(`recent-${i}`, 100 + i, root));
      const older = [message('older-0', 10, root), message('older-1', 11, root)];
      const page = (events: TimelineEventView[], hasOlder: boolean): Page => ({
        events,
        startCursor: hasOlder ? 'start' : null,
        endCursor: null,
        hasOlder,
        hasNewer: false
      });
      const read = vi
        .fn<() => Promise<Page>>()
        .mockResolvedValueOnce(page([...head, ...recent], true))
        .mockRejectedValueOnce(new Error('failed'))
        .mockResolvedValueOnce(page(older, false));
      const store = new MessagesStore(
        {} as StoreArgs[0],
        () => null,
        { roomId: 'room', ...(root && { threadRootEventId: root }) },
        { getRoomEvents: read, getThreadEvents: read } as unknown as TimelineAPI
      );
      await vi.waitFor(() => expect(store.isInitialLoading).toBe(false));
      expect(timelineShiftsFromEnd(store)).toBe(false);

      await store.loadMore();
      expect(store.olderPageError).toBeTruthy();
      expect(timelineShiftsFromEnd(store)).toBe(true);

      store.ingestEvent(message('live', 200, root));
      expect(timelineShiftsFromEnd(store)).toBe(false);

      await store.loadMore();
      expect(store.events.map((event) => event.id).slice(0, 4)).toEqual(
        [...head, ...older, ...recent].slice(0, 4).map((event) => event.id)
      );
      expect(timelineShiftsFromEnd(store)).toBe(true);
      store.dispose();
    }
  );
});

import type { ReadStateChange } from '@chatto/client';
import type { InfiniteData } from '@tanstack/svelte-query';
import { flattenUniquePages } from './pagination';
import type { QueryKey } from '@tanstack/svelte-query';
import type {
  FollowedThread,
  FollowedThreadsPage,
  ThreadRootAuthorFilter
} from '@chatto/client/api/threads';
import { serverSessionQueryRoot, type QueryKeyScope } from './keys';
import { queryClient } from './queryClient';
import { queryCaches } from './cacheRegistry';

export type FollowedThreadsQueryPage = FollowedThreadsPage & {
  /** Next list offset, preserved across reconciliation; search uses nextCursor. */
  nextOffset: number;
};

export type FollowedThreadsData = InfiniteData<FollowedThreadsQueryPage, unknown>;

function threadRoot(scope: QueryKeyScope) {
  return [...serverSessionQueryRoot(scope), 'threads'] as const;
}

export const threadQueryKeys = {
  /**
   * Key for the followed-thread feed. Pass no filter for the complete feed; any
   * segment after the base key marks a filtered feed whose totals do not
   * describe the complete follow projection.
   */
  followed(
    scope: QueryKeyScope,
    filter: {
      query?: string;
      unreadOnly?: boolean;
      rootAuthorFilter?: ThreadRootAuthorFilter;
      order?: 'activity' | 'created';
    } = {}
  ) {
    const root = [...threadRoot(scope), 'followed'] as const;
    const authorBase = filter.rootAuthorFilter
      ? ([...root, 'root-author', filter.rootAuthorFilter] as const)
      : root;
    const base =
      filter.order === 'created' ? ([...authorBase, 'order', 'created'] as const) : authorBase;
    if (filter.query) return [...base, 'search', filter.query] as const;
    if (filter.unreadOnly) return [...base, 'unread'] as const;
    return base;
  }
};

export function followedThreadKey(roomId: string, threadRootEventId: string): string {
  return `${roomId}\u0000${threadRootEventId}`;
}

/** Flatten live pages without rendering a duplicate returned across page boundaries. */
export function flattenFollowedThreads(data: FollowedThreadsData | undefined): FollowedThread[] {
  return flattenUniquePages(
    data,
    (page) => page.threads,
    (thread) => followedThreadKey(thread.roomId, thread.threadRootEventId)
  );
}

/**
 * Return the next offset for a server-filtered unread feed. The server removes
 * a thread from that feed when the viewer reads it, so a loaded thread that is
 * no longer unread must not advance the offset.
 */
export function nextUnreadFollowedThreadOffset(pages: readonly FollowedThreadsQueryPage[]): number {
  return flattenFollowedThreads({ pages: [...pages], pageParams: [] }).filter(
    (thread) => thread.hasUnreadReplies
  ).length;
}

/** A newer reply can arrive while a bounded read is in flight. */
function clearReadReply(
  data: FollowedThreadsData | undefined,
  change: Extract<ReadStateChange, { scope: 'thread' }>
) {
  if (!data) return data;
  return {
    ...data,
    pages: data.pages.map((page) => ({
      ...page,
      threads: page.threads.map((thread) =>
        thread.roomId === change.roomId &&
        thread.threadRootEventId === change.threadRootEventId &&
        thread.latestReply?.id === change.upToEventId
          ? { ...thread, hasUnreadReplies: false }
          : thread
      )
    }))
  };
}

function isFollowedThreadQuery(key: QueryKey, serverId: string): boolean {
  return (
    key[0] === 'server' &&
    key[1] === serverId &&
    key[2] === 'session' &&
    key[4] === 'threads' &&
    key[5] === 'followed'
  );
}

function followedThreadQueries(serverId: string) {
  return queryClient.getQueryCache().findAll({
    predicate: (query) => isFollowedThreadQuery(query.queryKey, serverId)
  });
}

function resetFollowedThreadQueries(serverId: string): void {
  const queries = followedThreadQueries(serverId);
  for (const query of queries) {
    queryClient.setQueryData<FollowedThreadsData>(query.queryKey, {
      pages: [],
      pageParams: []
    });
  }

  void queryClient
    .cancelQueries(
      { predicate: (query) => isFollowedThreadQuery(query.queryKey, serverId) },
      { revert: false }
    )
    .then(() =>
      queryClient.resetQueries({
        predicate: (query) => isFollowedThreadQuery(query.queryKey, serverId)
      })
    );
}

// One server action can report many rooms and matching realtime hints.
const pendingReadRefreshes = new WeakMap<object, ReturnType<typeof setTimeout>>();

function refreshFollowedThreadQueries(serverId: string, change?: ReadStateChange): void {
  for (const query of followedThreadQueries(serverId)) {
    if (change?.scope === 'thread' && change.upToEventId) {
      queryClient.setQueryData<FollowedThreadsData>(query.queryKey, (current) =>
        clearReadReply(current, change)
      );
    }
    if (!change) {
      void queryClient.invalidateQueries({ queryKey: query.queryKey, exact: true });
      continue;
    }
    clearTimeout(pendingReadRefreshes.get(query));
    // Wait for a quiet interval and for any page load that started before the read.
    const timer = setTimeout(async () => {
      await query.promise?.catch(() => undefined);
      if (pendingReadRefreshes.get(query) !== timer) return;
      pendingReadRefreshes.delete(query);
      if (queryClient.getQueryCache().get(query.queryHash) === query) {
        void queryClient.invalidateQueries(
          { queryKey: query.queryKey, exact: true },
          { cancelRefetch: false }
        );
      }
    }, 200);
    pendingReadRefreshes.set(query, timer);
  }
}

/**
 * Handle a retracted message. When a cached page shows it, or a pending read can
 * return it, drop the feed so the text disappears at once. Otherwise refetch in
 * place, which keeps the loaded pages.
 */
function retractFollowedThreadMessage(serverId: string, roomId: string, eventId: string): void {
  const shown = followedThreadQueries(serverId).some(
    (query) =>
      query.state.fetchStatus === 'fetching' ||
      flattenFollowedThreads(query.state.data as FollowedThreadsData | undefined).some(
        (thread) =>
          thread.roomId === roomId &&
          (thread.threadRootEventId === eventId ||
            thread.rootMessage?.id === eventId ||
            thread.latestReply?.id === eventId)
      )
  );
  if (shown) resetFollowedThreadQueries(serverId);
  else refreshFollowedThreadQueries(serverId);
}

function resumeFollowedThreadQuery(queryKey: QueryKey): void {
  void queryClient
    .cancelQueries({ queryKey, exact: true }, { revert: false })
    .then(() => queryClient.invalidateQueries({ queryKey, exact: true }));
}

function scrubFollowedThreadRoom(serverId: string, roomId: string): void {
  for (const query of followedThreadQueries(serverId)) {
    queryClient.setQueryData<FollowedThreadsData>(query.queryKey, (current) => {
      if (!current) return current;
      const removed = new Set<string>();
      const pages = current.pages.map((page) => ({
        ...page,
        threads: page.threads.filter((thread) => {
          if (thread.roomId !== roomId) return true;
          removed.add(followedThreadKey(thread.roomId, thread.threadRootEventId));
          return false;
        })
      }));
      if (removed.size === 0) return current;
      return {
        ...current,
        pages: pages.map((page) => ({
          ...page,
          totalCount: Math.max(0, page.totalCount - removed.size)
        }))
      };
    });
    // Access loss is a privacy boundary even while a page is being hydrated.
    resumeFollowedThreadQuery(query.queryKey);
  }
}

queryCaches.followedThreads = {
  reset: resetFollowedThreadQueries,
  refresh: refreshFollowedThreadQueries,
  retractMessage: retractFollowedThreadMessage,
  scrubRoom: scrubFollowedThreadRoom
};

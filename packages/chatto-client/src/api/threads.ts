import { createChattoClient, type ConnectAPIConfig } from './connect.js';
import { updateMask } from './updateMask.js';
import { ThreadService } from '@chatto/api-types/api/v1/threads_connect';
import { ThreadOrder, ThreadRootAuthorFilter } from '@chatto/api-types/api/v1/threads_pb';
export { ThreadOrder, ThreadRootAuthorFilter } from '@chatto/api-types/api/v1/threads_pb';
import { MessageSearchService } from '@chatto/api-types/api/v1/message_search_connect';
import {
  MessageSearchScope,
  MessageSearchGroupBy,
  MessageSearchOrder
} from '@chatto/api-types/api/v1/message_search_pb';
import type { User } from '@chatto/api-types/api/v1/users_pb';
import type { TimelineEventView } from '../timeline/timelineEvents.js';
import { messageToTimelineEvent } from './roomTimeline.js';
import type { UserAvatarUserView } from '../timeline/users.js';
import { RoomKind } from '@chatto/api-types/api/v1/rooms_pb';
import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';

export type FollowedThread = {
  roomId: string;
  roomName: string;
  isDirectMessage: boolean;
  directMessageParticipants: UserAvatarUserView[];
  threadRootEventId: string;
  /** Thread title. Null when the thread has no title. */
  title: string | null;
  rootMessage: TimelineEventView | null;
  latestReply: TimelineEventView | null;
  replyCount: number;
  lastReplyAt: string | null;
  participants: UserAvatarUserView[];
  participantCount: number;
  hasUnreadReplies: boolean;
};

export type FollowedThreadsPage = {
  threads: FollowedThread[];
  totalCount: number;
  hasMore: boolean;
  /** Search pages use opaque cursors; ordinary thread lists use offsets. */
  nextCursor?: string | null;
};

/** One page of the established threads of a room. */
export type RoomThreadsPage = {
  /** Root messages. Each carries its thread summary, including the title. */
  roots: TimelineEventView[];
  totalCount: number;
  hasMore: boolean;
};

export type ThreadFollowState = {
  roomId: string;
  threadRootEventId: string;
  following: boolean;
};

export type ThreadFollowResult = {
  state: ThreadFollowState | null;
};

export function createThreadAPI(config: ConnectAPIConfig) {
  const client = createChattoClient(ThreadService, config);
  const search = createChattoClient(MessageSearchService, config);
  return {
    async listFollowedThreads(
      input: {
        limit: number;
        offset: number;
        /** Select root authors independently of matching reply authors. Defaults to all. */
        rootAuthorFilter?: ThreadRootAuthorFilter;
        /** Sort before pagination. Defaults to latest activity; older servers may ignore it. */
        order?: ThreadOrder;
        /** Search roots and replies across all accessible followed threads. */
        query?: string;
        /** Continuation for a non-empty search query. Offset is ignored in this mode. */
        cursor?: string;
        /**
         * Ask the server for unread threads only. Ignored in search mode. Servers
         * without `followedThreadUnreadFilter` support ignore it and return all threads.
         */
        unreadOnly?: boolean;
      },
      options: { signal?: AbortSignal } = {}
    ): Promise<FollowedThreadsPage> {
      const query = input.query?.trim();
      const request = {
        includeDirectMessageThreads: true,
        unreadOnly: input.unreadOnly ?? false,
        rootAuthorFilter: input.rootAuthorFilter ?? ThreadRootAuthorFilter.UNSPECIFIED,
        order: input.order ?? ThreadOrder.UNSPECIFIED,
        page: { limit: input.limit, offset: input.offset }
      };
      const requestOptions = { signal: options.signal };
      const response = query
        ? await search
            .searchMessages(
              {
                query,
                scope: MessageSearchScope.FOLLOWED_THREADS,
                rootAuthorFilter: request.rootAuthorFilter,
                groupBy: MessageSearchGroupBy.THREAD,
                order:
                  input.order === ThreadOrder.CREATED
                    ? MessageSearchOrder.THREAD_CREATED
                    : MessageSearchOrder.THREAD_ACTIVITY,
                pageSize: input.limit,
                cursor: input.cursor ?? ''
              },
              requestOptions
            )
            .then((result) => ({
              threads: result.results.flatMap((match) =>
                match.threadContext ? [match.threadContext] : []
              ),
              includes: result.includes,
              page: { totalCount: result.threadTotalCount ?? 0n, hasMore: !!result.nextCursor },
              nextCursor: result.nextCursor || null
            }))
        : await client.listFollowedThreads(request, requestOptions);
      const users = response.includes?.users ?? {};
      return {
        threads: response.threads.map((thread) => {
          const rootMessage = thread.rootMessage
            ? messageToTimelineEvent(thread.rootMessage, users as Record<string, User>)
            : null;
          return {
            roomId: thread.room?.id ?? '',
            roomName: thread.room?.name ?? '',
            isDirectMessage: thread.room?.kind === RoomKind.DM,
            directMessageParticipants: (thread.directMessageParticipantUserIds ?? [])
              .map((id) => users[id])
              .filter((user): user is User => user !== undefined)
              .map((user) => ({
                id: user.id,
                login: user.login,
                displayName: user.displayName,
                deleted: user.deleted,
                isBot: !!user.bot,
                avatarUrl: user.avatarUrl || null,
                presenceStatus: PresenceStatus.OFFLINE
              })),
            threadRootEventId: thread.thread?.threadRootEventId ?? '',
            title: thread.thread?.title ?? null,
            rootMessage,
            latestReply: thread.latestReply
              ? messageToTimelineEvent(thread.latestReply, users as Record<string, User>)
              : null,
            replyCount: thread.thread?.replyCount ?? 0,
            lastReplyAt: timestampToISOOrNull(thread.thread?.lastReplyAt),
            participants:
              rootMessage?.event.kind === 'messagePosted'
                ? rootMessage.event.threadParticipants
                : [],
            participantCount: thread.thread?.participantCount ?? 0,
            hasUnreadReplies: thread.thread?.viewerState?.hasUnreadReplies ?? false
          };
        }),
        totalCount: Number(response.page?.totalCount ?? 0),
        hasMore: response.page?.hasMore ?? false,
        ...('nextCursor' in response ? { nextCursor: response.nextCursor } : {})
      };
    },

    /**
     * List the established threads of one room, for example the topics of a
     * Forum room. Requires a server that advertises `forumRooms`. Activity
     * can reorder the threads between pages; restart at offset zero after a
     * thread activity update.
     */
    async listRoomThreads(
      input: { roomId: string; limit: number; offset: number; order?: ThreadOrder },
      options: { signal?: AbortSignal } = {}
    ): Promise<RoomThreadsPage> {
      const response = await client.listRoomThreads(
        {
          roomId: input.roomId,
          order: input.order ?? ThreadOrder.UNSPECIFIED,
          page: { limit: input.limit, offset: input.offset }
        },
        { signal: options.signal }
      );
      const users = (response.includes?.users ?? {}) as Record<string, User>;
      return {
        roots: response.rootMessages.flatMap((message) => {
          const root = messageToTimelineEvent(message, users);
          return root ? [root] : [];
        }),
        totalCount: Number(response.page?.totalCount ?? 0),
        hasMore: response.page?.hasMore ?? false
      };
    },

    /**
     * Set or remove the title of a thread. An empty title removes it; Forum
     * rooms reject that. Requires a server that advertises `forumRooms`.
     * Returns the new title, or null when the thread has none.
     */
    async updateThreadTitle(input: {
      roomId: string;
      threadRootEventId: string;
      title: string;
    }): Promise<{ title: string | null }> {
      const request = {
        roomId: input.roomId,
        threadRootEventId: input.threadRootEventId,
        title: input.title
      };
      const response = await client.updateThread({
        ...request,
        updateMask: updateMask(request, ['title'])
      });
      return { title: response.thread?.title ?? null };
    },

    async followThread(input: {
      roomId: string;
      threadRootEventId: string;
    }): Promise<ThreadFollowResult> {
      const response = await client.followThread(input);
      return {
        state: response.state ? mapThreadFollowState(response.state) : null
      };
    },

    async unfollowThread(input: {
      roomId: string;
      threadRootEventId: string;
    }): Promise<ThreadFollowResult> {
      const response = await client.unfollowThread(input);
      return {
        state: response.state ? mapThreadFollowState(response.state) : null
      };
    }
  };
}

function mapThreadFollowState(state: {
  roomId: string;
  threadRootEventId: string;
  following: boolean;
}): ThreadFollowState {
  return {
    roomId: state.roomId,
    threadRootEventId: state.threadRootEventId,
    following: state.following
  };
}

function timestampToISOOrNull(timestamp: { toDate(): Date } | undefined): string | null {
  return timestamp ? timestamp.toDate().toISOString() : null;
}

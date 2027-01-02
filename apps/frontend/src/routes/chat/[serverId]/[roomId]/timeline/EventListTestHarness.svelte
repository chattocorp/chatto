<script lang="ts">
  import { untrack } from 'svelte';
  import { signal } from '@chatto/client/reactivity';
  import { setTimelineViewport } from '$lib/state/room/timelineViewport';
  import type { MessagesStore } from '@chatto/client/room/messages/MessagesStore';
  import { onMount } from 'svelte';
  import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
  import {
    TimelineEventKind,
    type TimelineEventView
  } from '@chatto/client/timeline/timelineEvents';
  import {
    createComposerContext,
    createRoomMembers,
    createRoomPermissions,
    DEFAULT_ROOM_PERMISSIONS,
    type ComposerContext
  } from '$lib/state/room';
  import EventList from './EventList.svelte';
  import type { TimelineReadPosition } from './readThroughTracker';
  import type { PendingHighlight } from '$lib/state/servers/pendingHighlight';

  let {
    eventIds,
    roomId = 'room-1',
    permalinkThreadRootEventId = null,
    eventKind = 'message',
    eventKinds = {},
    eventDates = {},
    scrollToEventId,
    onComplete,
    isLoading = false,
    isLoadingMore = false,
    loadError = null,
    olderPageError = null,
    newerPageError = null,
    needsLatestWindow = false,
    readPending = false,
    onJumpToPresent,
    onPresentRequested,
    onCancelJump,
    highlightRequest = null,
    hasReachedStart = false,
    recoveryViewport = null,
    unreadAfterEventId = null,
    onComposerReady,
    onStoreRead,
    onReadPosition,
    onReachedBottom,
    onSetAnchor,
    onClearAnchor,
    onLoadNewer,
    onLoadMore,
    rowsInThread = false
  }: {
    eventIds: string[];
    roomId?: string;
    permalinkThreadRootEventId?: string | null;
    eventKind?: 'message' | 'join' | 'leave';
    /** Override individual rows for mixed activity and message windows. */
    eventKinds?: Record<
      string,
      | 'message'
      | 'join'
      | 'leave'
      | 'deleted'
      | 'update'
      | 'create'
      | 'room-delete'
      | 'deleted-join'
      | 'missing-join'
      | 'missing-leave'
    >;
    /** Override timestamps for calendar-day boundary tests. */
    eventDates?: Record<string, string>;
    scrollToEventId: string | null;
    onComplete?: () => void;
    isLoading?: boolean;
    isLoadingMore?: boolean;
    loadError?: unknown;
    olderPageError?: unknown;
    newerPageError?: unknown;
    needsLatestWindow?: boolean;
    /** A window read that keeps the existing rows visible. */
    readPending?: boolean;
    onJumpToPresent?: () => Promise<boolean>;
    onPresentRequested?: () => void;
    onCancelJump?: () => void;
    highlightRequest?: PendingHighlight | null;
    hasReachedStart?: boolean;
    recoveryViewport?: { eventId: string; offset: number } | null;
    unreadAfterEventId?: string | null;
    onComposerReady?: (context: ComposerContext) => void;
    onStoreRead?: () => void;
    onReadPosition?: (position: TimelineReadPosition) => void;
    onReachedBottom?: () => void;
    onSetAnchor?: (eventId: string | null) => void;
    /** Called when the timeline clears the store's anchor. */
    onClearAnchor?: () => void;
    /** Supplies a newer page for pagination tests. */
    onLoadNewer?: MessagesStore['loadNewer'];
    /** Supplies an older page for pagination tests. */
    onLoadMore?: () => Promise<void>;
    /** Give each row after the first the first row as its thread root. */
    rowsInThread?: boolean;
  } = $props();

  const composerContext = createComposerContext();
  onMount(() => onComposerReady?.(composerContext));
  // Production panes drive the target through the shared jump state.
  $effect.pre(() => {
    composerContext.jumpState.scrollToEventId = scrollToEventId;
  });
  createRoomPermissions(() => DEFAULT_ROOM_PERMISSIONS);
  createRoomMembers();

  const events = $derived(
    eventIds.map((id, index): TimelineEventView => {
      const kind = eventKinds[id] ?? eventKind;
      const base = {
        id,
        createdAt: eventDates[id] ?? new Date(Date.UTC(2026, 5, 17, 10, 47, index)).toISOString(),
        actorId: `user-${id}`,
        actor: {
          id: `user-${id}`,
          login: id,
          displayName: `User ${id}`,
          deleted: kind === 'deleted-join',
          avatarUrl: null,
          presenceStatus: PresenceStatus.OFFLINE
        }
      };
      if (kind === 'update' || kind === 'create' || kind === 'room-delete') {
        const eventKind =
          kind === 'update'
            ? TimelineEventKind.RoomUpdated
            : kind === 'create'
              ? TimelineEventKind.RoomCreated
              : TimelineEventKind.RoomDeleted;
        return { ...base, event: { kind: eventKind, roomId } };
      }
      if (
        kind === 'join' ||
        kind === 'leave' ||
        kind === 'deleted-join' ||
        kind === 'missing-join' ||
        kind === 'missing-leave'
      ) {
        return {
          ...base,
          actor: kind === 'missing-join' || kind === 'missing-leave' ? null : base.actor,
          event: {
            kind:
              kind === 'leave' || kind === 'missing-leave'
                ? TimelineEventKind.UserLeftRoom
                : TimelineEventKind.UserJoinedRoom,
            roomId
          }
        } as unknown as TimelineEventView;
      }
      return {
        ...base,
        event: {
          kind: TimelineEventKind.MessagePosted,
          roomId,
          body: kind === 'deleted' ? null : id,
          deletedAt: kind === 'deleted' ? base.createdAt : null,
          attachments: [],
          linkPreview: null,
          reactions: [],
          updatedAt: null,
          inReplyTo: null,
          threadRootEventId: rowsInThread && index > 0 ? eventIds[0] : null,
          echoOfEventId: null,
          echoFromThreadRootEventId: null,
          channelEchoEventId: null,
          replyCount: 0,
          lastReplyAt: null,
          threadParticipants: [],
          viewerIsFollowingThread: true
        }
      } as TimelineEventView;
    })
  );

  // Match Room's derived store selection so delayed work sees real owner disposal.
  const timelineRows = signal<TimelineEventView[]>([]);
  const olderError = signal<unknown>(null);
  $effect.pre(() => {
    timelineRows.set(events);
    olderError.set(olderPageError);
  });
  const messageStore = $derived({
    get events() {
      return timelineRows.get();
    },
    isDisposed: false,
    get isCurrent() {
      return !needsLatestWindow && !readPending && !isLoading && !loadError;
    },
    get needsLatestWindow() {
      return needsLatestWindow || !!loadError;
    },
    jumpToMessage: async () => ({ status: 'missing' }),
    get isInitialLoading() {
      return isLoading;
    },
    get loadError() {
      return loadError;
    },
    get olderPageError() {
      return olderError.get();
    },
    get newerPageError() {
      return newerPageError;
    },
    get isLoadingMore() {
      return isLoadingMore;
    },
    get hasReachedStart() {
      return hasReachedStart;
    },
    loadMore: async () => {
      const before = timelineRows.peek();
      await onLoadMore?.();
      return timelineRows.peek() !== before;
    },
    get canLoadNewer() {
      return !!onLoadNewer;
    },
    loadNewer: (accept: () => boolean) => onLoadNewer?.(accept),
    showLatest: () => {
      if (needsLatestWindow || loadError) void onJumpToPresent?.();
      else onCancelJump?.();
    },
    jumpToLatest: async () => (await onJumpToPresent?.()) ?? false,
    get recoveryAnchor() {
      onStoreRead?.();
      return recoveryViewport ? { eventId: recoveryViewport.eventId } : null;
    },
    completeRecovery: () => {
      recoveryViewport = null;
    },
    clearAnchor: () => {
      recoveryViewport = null;
      onClearAnchor?.();
    },
    setAnchor: (eventId: string | null) => {
      onSetAnchor?.(eventId);
      return true;
    },
    refreshCurrentWindow: async () => ({
      hasOlder: false,
      hasNewer: false,
      refreshed: false,
      changed: false
    })
  });
  composerContext.jumpState.setJumpHandler(
    async (id) =>
      (await composerContext.jumpState.show(messageStore as unknown as MessagesStore, id)) !==
      'missing'
  );
  // Keep the recovery offset where the room view keeps it.
  untrack(() => {
    if (recoveryViewport) {
      setTimelineViewport(messageStore as unknown as MessagesStore, recoveryViewport);
    }
  });
</script>

<output data-testid="recovery-anchor">{recoveryViewport?.eventId ?? ''}</output>

<EventList
  {roomId}
  {permalinkThreadRootEventId}
  messageStore={messageStore as never}
  {events}
  {highlightRequest}
  {unreadAfterEventId}
  onScrollToEventComplete={onComplete}
  onJumpToPresent={onPresentRequested}
  {onReadPosition}
  {onReachedBottom}
/>

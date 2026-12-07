<!--
@component

One conversation timeline with its composer: the room timeline, or one thread.
The room view and the thread pane both render it.

The pane owns the per-conversation state: the composer context, the typing
indicator, unread handling, realtime read updates, jump-to-message, pending
highlights and composer input, and file drops. The owner supplies the header
and the posting policy.

`threadRootEventId` selects the timeline kind when the pane mounts, so an
owner must keep it null or non-null for the pane's lifetime. The room and
thread IDs can change while the pane stays mounted.
-->
<script lang="ts" module>
  import type { MessageComposerProps } from '$lib/components/composer/messageComposerState.svelte';
  import { queryCaches } from '$lib/query/cacheRegistry';
  import { serverUi } from '$lib/state/server/serverUi';
  import { draftKey } from '$lib/components/composer/draft.svelte';

  /** Composer options that the owner decides. The pane supplies the rest. */
  export type ConversationComposerOptions = Omit<
    MessageComposerProps,
    | 'roomId'
    | 'inThread'
    | 'canPost'
    | 'canAttach'
    | 'onReady'
    | 'onTyping'
    | 'onMessageSent'
    | 'mentionPriorityUserIds'
  >;
</script>

<script lang="ts">
  import { onDestroy, tick, untrack, type Snippet } from 'svelte';
  import { SvelteSet } from 'svelte/reactivity';
  import type { ClassValue, HTMLAttributes } from 'svelte/elements';
  import { createReadStateAPI, type MarkThreadAsReadResult } from '@chatto/client/api/readState';
  import { NotificationSignalKind } from '@chatto/client/api/notifications';
  import { dropZone } from '$lib/dom/dropZone.svelte';
  import DropZoneOverlay from '$lib/dom/DropZoneOverlay.svelte';
  import MessageComposer, {
    type MessageComposerApi
  } from '$lib/components/composer/MessageComposer.svelte';
  import {
    createTypingIndicator,
    useProjectionEvent,
    useRoomUnread,
    useRoomData,
    useUnreadMarker
  } from '$lib/hooks';
  import { m } from '$lib/i18n/messages';
  import { RoomThreadingMode } from '@chatto/client/util/roomThreading';
  import { appState } from '$lib/state/globals.svelte';
  import { createComposerContext, getRoomMembers, type MessagesStore } from '$lib/state/room';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { EmptyState, Hint } from '$lib/ui';
  import { toast } from '$lib/ui/toast';
  import EventList from './EventList.svelte';
  import TypingIndicator from './TypingIndicator.svelte';
  import HighlightJump from './HighlightJump.svelte';
  import type { PendingComposerInput, PendingHighlight } from '../roomNavigationState.svelte';
  import type { OpenThreadHandler } from '../thread/threadOpenOptions';
  import { threadParticipantIds } from '../thread/threadParticipants';
  import { isMessagePostedEvent } from '@chatto/client/timeline/timelineEvents';
  import { ReadThroughTracker, type TimelineReadPosition } from './readThroughTracker';
  import { clearTimelineViewport } from '$lib/state/room/timelineViewport';

  let {
    roomId,
    threadRootEventId = null,
    messageStore,
    threadingMode = RoomThreadingMode.ENABLED,
    canReadMessages = true,
    hasLimitedMessageAccess = false,
    canPost,
    canAttach,
    composer = {},
    highlight = null,
    onHighlightComplete,
    composerInput = null,
    onComposerInputConsumed,
    onOpenThread,
    onOpenCall,
    onOpenProfile,
    header,
    openPosition = 'latest',
    layout = 'chat',
    class: className,
    ...rest
  }: Omit<HTMLAttributes<HTMLDivElement>, 'class'> & {
    roomId: string;
    /** The thread timeline to show, or null for the room timeline. */
    threadRootEventId?: string | null;
    messageStore: MessagesStore;
    threadingMode?: RoomThreadingMode;
    /** False shows the read-denied state instead of the timeline. */
    canReadMessages?: boolean;
    /** Display the server's interaction-only read scope without changing timeline loading. */
    hasLimitedMessageAccess?: boolean;
    canPost: boolean;
    canAttach: boolean;
    composer?: ConversationComposerOptions;
    /** A message to jump to and highlight once. The owner clears it on completion. */
    highlight?: PendingHighlight | null;
    onHighlightComplete?: (highlight: PendingHighlight) => void;
    /** A quote or reply to put into the composer once it is ready. */
    composerInput?: PendingComposerInput | null;
    onComposerInputConsumed?: (input: PendingComposerInput) => void;
    onOpenThread?: OpenThreadHandler;
    onOpenCall?: () => void;
    onOpenProfile?: (userId: string) => void;
    /** Rendered above the timeline, inside the file drop area. */
    header?: Snippet;
    /**
     * Thread only: where the thread opens. `latest` shows the newest replies.
     * `firstUnread` shows the root on the viewer's first visit and the first
     * unread reply on later visits, as Forum topic pages do (FDR-070). A
     * highlight takes precedence. Fixed for the pane's lifetime.
     */
    openPosition?: 'latest' | 'firstUnread';
    /**
     * `chat` pins the composer below a bottom-anchored timeline. `page` reads
     * from the top and puts the composer after the newest message, as Forum
     * topic pages do (FDR-070). Fixed for the pane's lifetime.
     */
    layout?: 'chat' | 'page';
    class?: ClassValue;
  } = $props();

  const serverScope = useServerScope();
  const stores = serverScope.store;
  const members = $derived(getRoomMembers());
  const room = useRoomData(() => ({ roomId }));
  // Missing profiles are unresolved, not evidence of account deletion.
  const hasDeletedPartner = $derived(
    room.dmData?.participants.some(
      (participant) => participant.id !== room.dmData?.currentUserId && participant.deleted
    ) ?? false
  );
  const isThread = untrack(() => threadRootEventId !== null);
  const pageLayout = $derived(layout === 'page');
  /** A page with an open position other than the latest has shown it. */
  let openPositionShown = $state(false);
  /**
   * The timeline shows its open position. Until then, a page reads only
   * through the root, so rows it shows before the jump stay unread.
   */
  const openPositionSettled = $derived(
    openPositionShown || !pageLayout || openPosition === 'latest'
  );
  const hasDeactivatedPartner = $derived(
    room.dmData?.participants.length === 2 &&
      room.dmData.participants.some(
        (participant) =>
          participant.id !== room.dmData?.currentUserId &&
          stores.projection.users.isDeactivated(participant.id)
      )
  );

  // The composer and the timeline below share this pane's context. A thread
  // pane shadows the room's context, so its jumps, replies, and scroll
  // requests stay in the thread.
  const composerContext = createComposerContext(() =>
    serverUi(stores).draftReplies.select(draftKey(roomId, threadRootEventId ?? undefined), roomId)
  );
  const { editState, jumpState, quoteInsertionState } = composerContext;
  const replyState = $derived(composerContext.replyState);

  // On a page, the composer is after the last post. Each reply request, for
  // example from the Reply action of a post, brings it into view. A reply
  // target that a restored draft brings along does not scroll the page.
  let pageComposerElement = $state<HTMLElement>();
  composerContext.onReplyStart = () => {
    // Act after the update that shows the reply target. A caller can run in
    // an effect, and the reads below belong to the pane, not to that effect.
    void tick().then(() => {
      if (!pageLayout) return;
      // The viewer now chooses the position. An open position that is not
      // applied yet, or a jump that still loads or waits for its target,
      // would scroll back and keep the page unsettled.
      if (!openPositionSettled) {
        openPositionApplied = true;
        messageStore.cancelPendingHistoricalJump();
        jumpState.scrollToEventId = null;
        settleOpenPosition();
      }
      pageComposerElement?.scrollIntoView({ block: 'nearest' });
    });
  };

  const events = $derived(isThread ? messageStore.threadEvents : messageStore.rootEvents);
  // The unread separator marks the first message from another user after the
  // read cursor. System rows, such as the viewer's own join, never start it.
  const markerEvents = $derived(events.filter((event) => isMessagePostedEvent(event.event)));
  /** Other users in this thread, ranked first in @mention autocomplete. */
  const mentionPriorityUserIds = $derived(
    isThread && threadRootEventId
      ? threadParticipantIds(events, threadRootEventId, stores.viewerId)
      : undefined
  );
  const targetKey = $derived(threadRootEventId ? `${roomId}:${threadRootEventId}` : roomId);

  const typingIndicator = createTypingIndicator(() => ({
    roomId,
    threadRootEventId,
    currentUserId: stores.viewerId
  }));

  // The conversation is read up to the newest message that the viewer has
  // seen, not up to its latest message. After a jump to an older message,
  // newer activity and its notifications stay unread until the viewer
  // scrolls to them.
  let readPosition = $state.raw<{ key: string; position: TimelineReadPosition } | null>(null);
  const currentReadPosition = $derived(
    readPosition?.key === targetKey ? readPosition.position : null
  );
  // A jump to a message is about to start or is running. The entry read waits
  // for it, so that it does not read past the target.
  const highlightPending = $derived(
    highlight !== null || serverUi(stores).pendingHighlights.has(roomId, threadRootEventId)
  );
  // A page is at its latest message only once it shows its open position and
  // the viewer can see that message.
  const atLatest = $derived(
    !highlightPending &&
      (pageLayout
        ? openPositionSettled && (currentReadPosition?.latest ?? false)
        : (currentReadPosition?.latest ?? true))
  );

  // Reactions can arrive after the last message read, without a new message
  // to advance the cursor. Read those occurrences in the open thread,
  // including its root, which belongs to the room's read scope.
  // The store marks an occurrence read at once, so the unread filter keeps an
  // in-flight read from starting again. This set stops repeated attempts when
  // a failed read restores unread state. Entry, refocus, or a return from
  // history clears it.
  const attemptedThreadReactions = new SvelteSet<string>();

  /** Handle canonical notification arrivals and existing conversation read events. */
  function readThreadReactions() {
    if (
      !threadRootEventId ||
      !stores.isAuthenticated ||
      !canReadMessages ||
      !appState.isPresent ||
      !atLatest
    )
      return;
    for (const occurrence of stores.notifications.occurrences) {
      if (
        occurrence.unread &&
        occurrence.signalKind === NotificationSignalKind.REACTION &&
        occurrence.room?.id === roomId &&
        (occurrence.threadRootId === threadRootEventId ||
          (!occurrence.threadRootId && occurrence.eventId === threadRootEventId)) &&
        !attemptedThreadReactions.has(occurrence.id)
      ) {
        attemptedThreadReactions.add(occurrence.id);
        stores.notifications
          .markOccurrenceRead(occurrence.id)
          .catch(() => console.error('Failed to mark viewed thread reaction read'));
      }
    }
  }

  const readThrough = new ReadThroughTracker((upToEventId) => {
    // A read scheduled for a previous conversation names an event of that
    // conversation. Drop it.
    if (readThroughKey !== targetKey) return;
    void unread.markAsRead(threadRootEventId ?? roomId, upToEventId);
  });
  let readThroughKey = untrack(() => targetKey);
  onDestroy(() => readThrough.dispose());

  /** The tracker for the current conversation, reset when the conversation changes. */
  function currentReadThrough(): ReadThroughTracker {
    if (readThroughKey !== targetKey) {
      readThroughKey = targetKey;
      readThrough.reset();
    }
    return readThrough;
  }

  function lifecycleUpToEventId(): string | undefined | null {
    if (highlightPending) return null;
    const position = currentReadPosition;
    // A page reads only what the viewer saw. Until it shows its open
    // position, it reads through the root: that returns the earlier read
    // without moving it past unseen replies.
    if (pageLayout && threadRootEventId && (!openPositionSettled || !position)) {
      return threadRootEventId;
    }
    return position && !position.latest ? position.eventId : undefined;
  }

  function handleLifecycleRead(upToEventId: string | undefined) {
    const position = currentReadPosition;
    currentReadThrough().noteRead(
      upToEventId !== undefined && position?.eventId === upToEventId ? position.createdAtMs : null
    );
    attemptedThreadReactions.clear();
    readThreadReactions();
  }

  function handleReadPosition(position: TimelineReadPosition) {
    readPosition = { key: targetKey, position };
    if (!position.latest) attemptedThreadReactions.clear();
    readThreadReactions();
    // Before a page shows its open position, it shows rows the viewer did not choose.
    if (appState.isPresent && !highlightPending && openPositionSettled) {
      currentReadThrough().observe(position);
    }
    // The timeline reports a position once it shows the loaded thread.
    applyOpenPosition();
  }

  async function markThreadAsRead(
    targetThreadRootEventId: string,
    upToEventId: string | undefined,
    signal: AbortSignal
  ): Promise<MarkThreadAsReadResult> {
    const readStores = stores;
    const readRoomId = roomId;
    const connection = serverScope.connection;
    const dataGeneration = connection.dataGeneration;
    const result = await connection
      .getAPI(createReadStateAPI)
      .markThreadAsRead(
        { roomId: readRoomId, threadRootEventId: targetThreadRootEventId, upToEventId },
        { signal }
      );
    if (!signal.aborted && dataGeneration === connection.dataGeneration) {
      if (entryRead === null && targetThreadRootEventId === threadRootEventId) {
        entryRead = { previousLastReadAt: result.previousLastReadAt };
        applyOpenPosition();
      }
      readStores.reconcileThreadRead(readRoomId, targetThreadRootEventId);
      queryCaches.followedThreads?.refresh(readStores.serverId);
    }
    return result;
  }

  // The first read of this thread tells whether the viewer visited it before.
  // A first visit has no earlier read.
  let entryRead: { previousLastReadAt: string | null } | null = null;
  /** The open position was applied, or the viewer chose a position first. */
  let openPositionApplied = false;

  /**
   * Show the open position once, when the first read and the thread are
   * ready. The first read and each read position that the timeline reports
   * call it, so the later of the two applies it.
   */
  function applyOpenPosition(): void {
    if (openPositionApplied || openPosition === 'latest' || !isThread) return;
    if (!entryRead || messageStore.isInitialLoading) return;
    // A highlight takes precedence, also one that the page already shows.
    if (highlight || highlightPending || openPositionSettled) {
      openPositionApplied = true;
      settleOpenPosition();
      return;
    }
    const previous = entryRead.previousLastReadAt;
    const firstVisit = previous === null;
    // The loaded latest window holds any replies from others after the earlier
    // read. A page reads only what it shows, so the read result cannot tell.
    // The first of them is also where the unread separator shows.
    const unreadTarget = firstVisit
      ? null
      : (markerEvents.find(
          (event) =>
            event.actorId !== stores.viewerId && Date.parse(event.createdAt) > Date.parse(previous)
        )?.id ?? null);
    // Without unread replies, a chat stays at the latest and a page opens at the top.
    const target = firstVisit || (!unreadTarget && pageLayout) ? threadRootEventId : unreadTarget;
    openPositionApplied = true;
    if (!target) {
      settleOpenPosition();
      return;
    }
    // The scroll completion settles a jump that starts.
    jumpState.jumpToMessage(target, { quiet: true }).then(
      (started) => {
        if (!started) settleOpenPosition();
      },
      () => settleOpenPosition()
    );
  }

  /** The page shows its open position: read what it shows from now on. */
  function settleOpenPosition(): void {
    if (openPositionSettled) return;
    openPositionShown = true;
    const position = currentReadPosition;
    if (pageLayout && position && appState.isPresent && !highlightPending) {
      currentReadThrough().observe(position);
    }
  }

  const unread = isThread
    ? useUnreadMarker(() => threadRootEventId!, {
        markAsRead: markThreadAsRead,
        // The read starts when the viewer is verified, as in the room timeline.
        canMarkAsRead: () => stores.isAuthenticated,
        markerWindowFromReadResult: (result, markedAtMs) =>
          result.previousLastReadAt
            ? { afterTime: result.previousLastReadAt, beforeTime: markedAtMs }
            : null,
        getMarkerEvents: () => markerEvents,
        getMarkerSkipActorId: () => stores.viewerId,
        onMarkAsReadError: (error) => console.error('Failed to mark thread as read:', error),
        getLifecycleUpToEventId: lifecycleUpToEventId,
        onLifecycleRead: handleLifecycleRead
      })
    : useRoomUnread(() => ({
        roomId,
        events: markerEvents,
        canReadMessages,
        getLifecycleUpToEventId: lifecycleUpToEventId,
        onLifecycleRead: handleLifecycleRead
      }));

  // A jump belongs to the conversation that started it. Reply state follows
  // the pane's current draft key. The server store loads each timeline when
  // it creates it, so a target change needs no explicit load here.
  let previousTargetKey = untrack(() => targetKey);
  $effect(() => {
    const key = targetKey;
    if (key === previousTargetKey) return;
    previousTargetKey = key;
    jumpState.reset();
  });

  // Register before any child can request a jump. The store loads the window
  // around a target that the loaded window does not contain.
  jumpState.setJumpHandler(async (eventId: string) => {
    if (!canReadMessages) return false;
    // A quote jump replaces an unfinished notification jump without reading it.
    // Release its pending target so EventList can scroll to the new message.
    const pending = highlight;
    if (pending && pending.eventId !== eventId) onHighlightComplete?.(pending);
    // An explicit target takes precedence over the position saved for recovery.
    clearTimelineViewport(messageStore);
    return jumpState.show(messageStore, eventId);
  });

  // Projection v2 folds retractions and crypto-erasure into the authoritative
  // message row, so an edit of a deleted message ends here.
  $effect(() => {
    const editingEventId = editState.eventId;
    if (!editingEventId) return;
    const payload = events.find((event) => event.id === editingEventId)?.event;
    if (payload && 'deletedAt' in payload && payload.deletedAt) editState.cancelEdit();
  });

  let composerApi = $state<MessageComposerApi | null>(null);

  // Apply a quote or reply that another pane requested before this composer existed.
  $effect(() => {
    const input = composerInput;
    const api = composerApi;
    if (!input || !api) return;

    if (input.quote) quoteInsertionState.requestInsertQuote(input.quote);
    if (input.reply) {
      const reply = input.reply;
      composerContext.startReply(
        reply.eventId,
        reply.actorDisplayName,
        reply.excerpt,
        reply.actorIdentity
      );
    }
    if (input.focusComposer || input.reply) api.focus();
    onComposerInputConsumed?.(input);
  });

  // Mark arrivals from any author read while the viewer is present at the
  // latest message. Own messages use this same path, not the send response.
  // Only other users' arrivals place an away separator. Newer activity stays
  // unread while the viewer reads older history.
  useProjectionEvent((projectionEvent) => {
    if (projectionEvent.resource?.case === 'notifications') readThreadReactions();
    const semantic = projectionEvent.event?.event;
    if (semantic?.case !== 'messagePosted' || semantic.value.roomId !== roomId) return;
    if ((semantic.value.threadRootEventId || null) !== threadRootEventId) return;

    const actorId = projectionEvent.event?.actorId;
    if (actorId) typingIndicator.removeTypingUser(actorId);
    const accountId = stores.accountId;
    if (!accountId) return;
    const eventId = projectionEvent.event?.id ?? '';
    if (appState.isPresent && atLatest) {
      void unread.markAsRead(threadRootEventId ?? roomId, eventId);
      return;
    }
    const createdAt = projectionEvent.event?.createdAt;
    if (createdAt) currentReadThrough().noteUnreadArrival(createdAt.toDate().getTime());
    if (!appState.isPresent && eventId && actorId !== accountId)
      unread.markArrivalWhileAway(eventId);
  });

  let isDraggingFiles = $state(false);
  const conversationDropZone = $derived(
    canPost && canAttach && !hasDeactivatedPartner
      ? dropZone({
          onDrop: (files) => composerApi?.addFiles(files),
          onDragStateChange: (dragging) => (isDraggingFiles = dragging)
        })
      : undefined
  );
</script>

{#if highlight && !stores.realtimeSync.isRecoveringSnapshot}
  {#key highlight}
    <HighlightJump
      request={highlight}
      jump={(eventId) => jumpState.jumpToMessage(eventId)}
      onFailed={(request) => {
        if (highlight !== request || !serverScope.isCurrent()) return;
        toast.error(m('room.jump_failed'));
        onHighlightComplete?.(request);
      }}
    />
  {/key}
{/if}

<div
  class={['relative flex min-h-0 min-w-0 flex-1 flex-col', className]}
  {...rest}
  {@attach conversationDropZone}
>
  <DropZoneOverlay visible={isDraggingFiles} />
  {@render header?.()}

  {#if hasDeactivatedPartner}
    <div class="px-4 pt-4" role="status">
      <Hint tone="warning">{m('room.dm.deactivated_user_notice')}</Hint>
    </div>
  {/if}

  {#if hasDeletedPartner && !isThread}
    <div class="px-4 pt-4" role="status">
      <Hint>{m('room.dm.deleted_user_notice')}</Hint>
    </div>
  {/if}

  {#if canReadMessages}
    <EventList
      showTombstones={hasDeletedPartner}
      {roomId}
      permalinkThreadRootEventId={threadRootEventId}
      {messageStore}
      {events}
      showStartMarker={!isThread && !hasLimitedMessageAccess}
      filterThreadReplies={!isThread}
      emptyMessage={m(
        isThread
          ? 'room.thread.not_found'
          : hasLimitedMessageAccess
            ? 'room.timeline.limited_empty'
            : 'room.message.empty'
      )}
      {onOpenThread}
      {onOpenCall}
      {onOpenProfile}
      unreadAfterEventId={unread.unreadMarkerEventId}
      onReachedBottom={() => unread.clearUnreadMarker()}
      onJumpToPresent={() => {
        if (highlight) onHighlightComplete?.(highlight);
      }}
      onReadPosition={handleReadPosition}
      pendingHighlightId={highlight?.eventId ?? null}
      highlightRequest={highlight}
      onScrollToEventComplete={(landed, eventId, request) => {
        // Completion names the request that started the scroll. A later click
        // on the same message must not be cleared by this callback.
        if (jumpState.scrollToEventId !== eventId || highlight !== request) return;
        jumpState.scrollToEventId = null;
        settleOpenPosition();
        if (request) {
          if (landed && request.notificationId) {
            void stores.notifications.markOccurrenceRead(request.notificationId).catch((error) => {
              console.error('Failed to mark displayed notification read:', error);
            });
          }
          onHighlightComplete?.(request);
        }
        if (!landed) toast.error(m('room.jump_failed'));
      }}
      {threadingMode}
      {layout}
      footer={pageLayout ? pageComposer : undefined}
    />
  {:else}
    <EmptyState icon="icon-[uil--eye-slash]">
      {m('room.timeline.read_denied')}
    </EmptyState>
  {/if}

  {#if !pageLayout || !canReadMessages}
    {@render composerView()}
  {/if}
</div>

<!-- On a page, the composer lines up with the posts in the reading column. -->
{#snippet pageComposer()}
  <div class="pt-4 pb-2" bind:this={pageComposerElement}>{@render composerView()}</div>
{/snippet}

{#snippet composerView()}
  <MessageComposer
    {...composer}
    {roomId}
    inThread={threadRootEventId ?? undefined}
    {mentionPriorityUserIds}
    canPost={canPost && !hasDeactivatedPartner}
    canAttach={canAttach && !hasDeactivatedPartner}
    onReady={(api) => (composerApi = api)}
    inputStatus={canReadMessages ? typingStatus : undefined}
    onTyping={canPost && !hasDeactivatedPartner
      ? () => typingIndicator.sendTypingIndicator()
      : undefined}
    onMessageSent={(event) => {
      typingIndicator.resetDebounce();
      if (!event) {
        void messageStore.refreshCurrentWindow(null);
        return;
      }
      messageStore.ingestEvent(event);
    }}
    onThreadMessageSent={composer.onThreadMessageSent
      ? (rootEventId, event) => {
          typingIndicator.resetDebounce();
          composer.onThreadMessageSent?.(rootEventId, event);
        }
      : undefined}
  />
{/snippet}

{#snippet typingStatus()}
  <TypingIndicator
    typingUserIds={typingIndicator.userIds}
    {members}
    profiles={stores.projection.users}
  />
{/snippet}

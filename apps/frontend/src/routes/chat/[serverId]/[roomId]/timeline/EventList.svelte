<script lang="ts">
  import { useForumPosts } from '../messages/forumPosts';
  import { userPreferences } from '$lib/state/userPreferences.svelte';
  import { timelineShiftsFromEnd } from '$lib/state/room/timelineShift';
  import { onDestroy, tick, untrack, type Snippet } from 'svelte';
  import type { Attachment } from 'svelte/attachments';
  import {
    clearTimelineViewport,
    isLoadingOlder,
    loadOlder,
    recoveryViewport,
    setTimelineViewport
  } from '$lib/state/room/timelineViewport';
  import { serverUi } from '$lib/state/server/serverUi';
  import { SvelteSet } from 'svelte/reactivity';
  import { fade } from 'svelte/transition';
  import { Virtualizer, type VirtualizerHandle } from 'virtua/svelte';
  import { m } from '$lib/i18n/messages';
  import { getLocale } from '$lib/i18n/runtime';
  import {
    isMessagePostedEvent,
    TimelineEventKind,
    type TimelineEventView
  } from '@chatto/client/timeline/timelineEvents';
  import type { MessagesStore, RoomMember } from '$lib/state/room';
  import { getComposerContext, getRoomMentionMembers, getRoomPermissions } from '$lib/state/room';
  import type { UserAvatarUserView } from '@chatto/client/timeline/users';
  import RoomEvent from './RoomEvent.svelte';
  import MessageUserOverlays from '../messages/MessageUserOverlays.svelte';
  import { MessageUserInteractionState } from '../messages/messageUserInteractions.svelte';
  import MessageActionOverlays from '../messages/MessageActionOverlays.svelte';
  import { MessageActionOverlayState } from '../messages/messageActionOverlayState.svelte';
  import { isDeletedMessage } from '../messages/messageEventModel';
  import SystemEventGroup from './SystemEventGroup.svelte';
  import DaySeparator from '$lib/components/DaySeparator.svelte';
  import UnreadSeparator from './UnreadSeparator.svelte';
  import { computeEventMetadata } from '../messages/messageGrouping';
  import { buildVirtualItems, type VirtualItem } from './virtualItems';
  import {
    keptIndexes,
    selectionEndpointKeys,
    TIMELINE_ITEM_KEY_ATTRIBUTE,
    type TimelineSelectionKeys
  } from './timelineSelection';
  import { findLastEditableMessage } from '../messages/lastEditableMessage';
  import { LoadingDots, LoadRetry, ScrollFader } from '$lib/ui';
  import { loadErrorMessage } from '$lib/utils/errorMessage';
  import { Code, isConnectCode, isNetworkError } from '@chatto/client/api/connect';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { INITIAL_ROOM_MESSAGE_BACKFILL_TARGET } from '@chatto/client/room/messages/MessagesStore';
  import { formatDayLabel, timeFormatSettingsFor } from '$lib/utils/formatTime';
  import { useTabResumeCallback } from '$lib/hooks/useTabResumeCallback.svelte';
  import type { OpenThreadHandler, ThreadOpenOptions } from '../thread/threadOpenOptions';
  import { convergeAtBottom } from './bottomScrollConvergence';
  import { anchorBottomOnResize } from '$lib/dom/anchorBottomOnResize';
  import { visibleTombstoneEvents, visibleUnreadMarkerEventId } from './tombstoneVisibility';
  import { TimelineViewportController } from './TimelineViewportController.svelte';
  import { RoomThreadingMode } from '@chatto/client/util/roomThreading';
  import { appState } from '$lib/state/globals.svelte';
  import type { TimelineReadPosition } from './readThroughTracker';
  import type { PendingHighlight } from '$lib/state/server/pendingHighlight';

  let {
    roomId,
    permalinkThreadRootEventId = null,
    messageStore,
    events,
    showStartMarker = true,
    showTombstones = false,
    // Threading - only root messages can open threads
    onOpenThread,
    onOpenCall,
    onOpenProfile,
    // Filtering - whether to filter out thread replies (false for thread pane)
    filterThreadReplies = true,
    emptyMessage = m('room.message.empty'),
    // Event ID of the first unread message (for showing the unread separator)
    unreadAfterEventId = null,
    onScrollToEventComplete,
    onReachedBottom,
    onJumpToPresent,
    onReadPosition,
    pendingHighlightId = null,
    highlightRequest = null,
    threadingMode = RoomThreadingMode.ENABLED,
    layout = 'chat',
    footer
  }: {
    roomId: string;
    permalinkThreadRootEventId?: string | null;
    /** Owns loading, pagination, and jump requests for this timeline. */
    messageStore: MessagesStore;
    events: TimelineEventView[];
    showStartMarker?: boolean;
    /** Keep empty deleted-message rows when the DM partner was deleted. */
    showTombstones?: boolean;
    // Threading
    onOpenThread?: OpenThreadHandler;
    onOpenCall?: () => void;
    onOpenProfile?: (userId: string) => void;
    // Filtering
    filterThreadReplies?: boolean;
    emptyMessage?: string;
    // Event ID of the first unread message (for showing the unread separator).
    // The timeline lands on it once per entry unless the user moves first.
    unreadAfterEventId?: string | null;
    /** Reports whether a jump-to-message request found and highlighted its target. */
    onScrollToEventComplete?: (
      landed: boolean,
      eventId: string,
      request: PendingHighlight | null
    ) => void;
    onReachedBottom?: () => void;
    /** Clear the pending highlight when the reader asks to return to the latest messages. */
    onJumpToPresent?: () => void;
    /**
     * Reports the newest position that the viewer can see when it changes.
     * The conversation reads up to this position, so a jump to an older
     * message leaves newer activity unread until the viewer scrolls to it.
     */
    onReadPosition?: (position: TimelineReadPosition) => void;
    // Suppress auto-scroll while a highlight is pending
    pendingHighlightId?: string | null;
    /** Stable identity, including repeated notification clicks on the same message. */
    highlightRequest?: PendingHighlight | null;
    threadingMode?: RoomThreadingMode;
    /**
     * `chat` keeps the newest message at the bottom and follows new messages.
     * `page` reads like a document from the top, as a Forum topic does: no
     * bottom anchoring or following, no jump-to-present button, and no day
     * separators. New messages appear below the last one without moving the
     * viewport.
     */
    layout?: 'chat' | 'page';
    /**
     * Page layout: content after the loaded messages, such as the reply
     * composer. It stays mounted: when the window does not reach the newest
     * message, newer pages load above it as the reader scrolls down.
     */
    footer?: Snippet;
  } = $props();
  // The layout belongs to the mounted timeline.
  const pageLayout = $derived(layout === 'page');

  const viewport = new TimelineViewportController();
  let destroyed = false;
  onDestroy(() => {
    destroyed = true;
    viewport.cancelBottomScroll();
  });
  const expandedSystemEventIds = new SvelteSet<string>();

  function isSystemGroupExpanded(groupEvents: TimelineEventView[]): boolean {
    return groupEvents.some((event) => expandedSystemEventIds.has(event.id));
  }

  function setSystemGroupExpanded(groupEvents: TimelineEventView[], expanded: boolean): void {
    for (const event of groupEvents) {
      if (expanded) {
        expandedSystemEventIds.add(event.id);
      } else {
        expandedSystemEventIds.delete(event.id);
      }
    }
  }

  // The room and thread panes each provide their own composer context. Its jump
  // state and the message store together drive loading and jump-to-message.
  const composerContext = getComposerContext();
  const scrollState = composerContext.scrollState;
  const jumpState = composerContext.jumpState;
  const isLoading = $derived(messageStore.isInitialLoading);
  const loadError = $derived(messageStore.loadError);
  // Includes the settling frame so pagination cannot start another page too early.
  const isLoadingMore = $derived(isLoadingOlder(messageStore));
  const hasReachedStart = $derived(messageStore.hasReachedStart);
  const isJumpedMode = $derived(jumpState.isJumpedMode);
  const isLoadingNewer = $derived(jumpState.isLoadingNewer);
  const hasReachedEnd = $derived(jumpState.hasReachedEnd);
  const scrollToEventId = $derived(jumpState.scrollToEventId);
  // Post cards (Forum topic pages) do not group messages.
  const forumPosts = useForumPosts();
  const serverScope = useServerScope();
  const stores = serverScope.store;
  const currentUser = $derived(stores.currentUser);
  const serverInfo = $derived(stores.serverInfo);
  const roomMembers = $derived(getRoomMentionMembers());
  const userInteractions = new MessageUserInteractionState(() => roomMembers);
  const isUniversal = $derived(stores.projection?.rooms?.get(roomId)?.room?.universal ?? false);
  const showMembershipEvents = $derived(
    stores.projection?.rooms?.get(roomId)?.room?.showMembershipEvents ?? true
  );
  const canStartDMs = $derived(stores.permissions?.canStartDMs ?? false);
  // Message action overlays live outside the virtualized rows, so they stay open when
  // the row of their message unmounts.
  const actionOverlays = new MessageActionOverlayState();
  let overlayScope = untrack(() => `${serverScope.serverId}:${roomId}`);
  $effect(() => {
    const nextScope = `${serverScope.serverId}:${roomId}`;
    if (nextScope !== overlayScope) {
      userInteractions.close();
      actionOverlays.close();
      overlayScope = nextScope;
    }
  });

  function openUserMenu(user: UserAvatarUserView | RoomMember, anchorRect: DOMRect | null) {
    userInteractions.showUser(user, anchorRect);
  }
  const userSettings = $derived(timeFormatSettingsFor(currentUser.user?.settings));
  const activeLocale = $derived(getLocale());
  const firstVisibleDate = $derived(
    viewport.firstVisibleAt
      ? formatDayLabel(viewport.firstVisibleAt, userSettings, activeLocale)
      : null
  );

  // First apply structural timeline filtering. Context-free tombstones are a
  // separate stage so row removal cannot be mistaken for a newly arrived message.
  let timelineEvents = $derived(
    events.filter((e) => {
      if (!isMessagePostedEvent(e.event)) return true;

      const msg = e.event;

      // Filter out thread replies when enabled (main room view)
      // In thread pane, filterThreadReplies=false to show all messages
      if (filterThreadReplies && msg?.threadRootEventId != null) return false;

      return true;
    })
  );
  // Apply display settings after structural filtering, retaining the original
  // window for unread boundaries and pagination through entirely hidden pages.
  const activityFilteredEvents = $derived(
    timelineEvents.filter((event) => {
      switch (event.event?.kind) {
        case TimelineEventKind.UserJoinedRoom:
        case TimelineEventKind.UserLeftRoom:
          // SystemEventGroup omits membership activity without a visible actor.
          return showMembershipEvents && !!event.actor && !event.actor.deleted;
        case TimelineEventKind.RoomCreated:
        case TimelineEventKind.RoomUpdated:
        case TimelineEventKind.RoomDeleted:
          // SystemEvent renders no row for these events. They must not own
          // date headers or break message groups when a message is deleted.
          return false;
        default:
          return true;
      }
    })
  );
  let filteredEvents = $derived(
    showTombstones ? activityFilteredEvents : visibleTombstoneEvents(activityFilteredEvents)
  );
  // The message that owns the open action overlay, while the timeline shows it as a message.
  const actionOverlayEvent = $derived.by(() => {
    const eventId = actionOverlays.current?.eventId;
    if (!eventId) return null;
    const event = filteredEvents.find((candidate) => candidate.id === eventId);
    return event && isMessagePostedEvent(event.event) && !isDeletedMessage(event.event)
      ? event
      : null;
  });
  // Close the overlay when its message leaves the timeline or becomes a tombstone.
  $effect(() => {
    if (actionOverlays.current && !actionOverlayEvent) untrack(() => actionOverlays.close());
  });
  let messageEventCount = $derived(
    filteredEvents.filter((event) => isMessagePostedEvent(event.event)).length
  );

  // Apply message grouping and day separators
  // A page shows the date on each post instead of day separators.
  let eventsWithMeta = $derived.by(() => {
    const meta = computeEventMetadata(filteredEvents, userSettings, activeLocale);
    return pageLayout ? meta.map((entry) => ({ ...entry, showDaySeparator: false })) : meta;
  });

  // If the marker points at a hidden tombstone, move it to the next visible
  // event instead of silently dropping the unread boundary.
  let effectiveUnreadAfterEventId = $derived.by(() => {
    return visibleUnreadMarkerEventId(timelineEvents, filteredEvents, unreadAfterEventId ?? null);
  });

  // Build flat array for the virtualizer (events + interleaved separators)
  let virtualItems = $derived(
    buildVirtualItems(eventsWithMeta, effectiveUnreadAfterEventId, hasReachedStart, showStartMarker)
  );

  // `shift` describes a data change, not an in-flight request. A live append
  // during an older-page read must still be measured from the start.
  const shiftsFromEnd = $derived(timelineShiftsFromEnd(messageStore));
  const shift = $derived(shiftsFromEnd && isLoadingMore);

  // A failed reconnect reload keeps its retained rows visible. A missing thread
  // root or lost read access shows the empty message: a retry cannot fix them.
  const showLoadRetry = $derived(
    !!loadError &&
      virtualItems.length === 0 &&
      !isConnectCode(loadError, Code.NotFound) &&
      !isConnectCode(loadError, Code.PermissionDenied)
  );

  // Register finder for up-arrow-to-edit (computed on-demand, not reactively)
  const lastEditableMessageCtx = composerContext.lastEditableMessage;
  const roomPermissions = $derived(getRoomPermissions());

  $effect(() => {
    lastEditableMessageCtx.setFinder(() => {
      return findLastEditableMessage({
        events: filteredEvents,
        currentUserId: stores.viewerId,
        roomPermissions,
        messageEditWindowSeconds: serverInfo.messageEditWindowSeconds,
        nowMs: Date.now()
      });
    });
  });

  // Feed projection/component inputs into the controller in one ordered
  // transition. DOM and virtualizer state are deliberately excluded.
  // A thread pane keeps this component when the user opens another thread.
  const timelineKey = $derived(
    permalinkThreadRootEventId ? `${roomId}:${permalinkThreadRootEventId}` : roomId
  );

  $effect(() => {
    const currentTimelineKey = timelineKey;
    const jumped = isJumpedMode;
    // Hidden membership activity does not announce new messages. Keep deleted
    // placeholders in this boundary, even when their rows have no visible context.
    const newestId = activityFilteredEvents.at(-1)?.id ?? null;
    untrack(() => {
      if (viewport.enterRoom(currentTimelineKey)) {
        expandedSystemEventIds.clear();
        lastReadPosition = null;
      }
      viewport.observeJumpedMode(jumped);
      // Comparing the newest ID rather than the count keeps prepended
      // pagination rows from looking like newly arrived messages.
      viewport.observeNewestEvent(newestId);
    });
  });

  let lastReadPosition: TimelineReadPosition | null = null;

  /**
   * The newest position that the viewer can see. While the timeline follows
   * the present bottom, this is the newest loaded message. Otherwise it is the
   * newest message that reaches into the viewport. Only messages of this
   * timeline that are not echoes qualify, because the server anchors a read
   * only on them.
   */
  function currentReadPosition(): TimelineReadPosition | null {
    if (virtualItems.length === 0) return null;
    // A page does not follow new messages. It is at the latest message only
    // while the viewer can see it.
    let latest = !pageLayout && !isJumpedMode && viewport.shouldScrollToBottom;
    let index = virtualItems.length - 1;
    if (!latest) {
      if (!virtualizerHandle) return null;
      const bottomEdge =
        virtualizerHandle.getScrollOffset() + virtualizerHandle.getViewportSize() - 1;
      index = Math.min(virtualizerHandle.findItemIndex(bottomEdge), index);
      if (pageLayout) latest = !isJumpedMode && index === virtualItems.length - 1;
    }
    for (let i = index; i >= 0; i--) {
      const item = virtualItems[i];
      if (item.type !== 'event') continue;
      const payload = item.event.event;
      if (!isMessagePostedEvent(payload) || payload.echoOfEventId != null) continue;
      if (filterThreadReplies && payload.threadRootEventId !== null) continue;
      return { eventId: item.event.id, createdAtMs: Date.parse(item.event.createdAt), latest };
    }
    return null;
  }

  function reportReadPosition() {
    if (!onReadPosition) return;
    // A loading or recovering window is not what the viewer sees yet.
    if (isLoading || stores.realtimeSync.isRecoveringSnapshot || recoveryViewport(messageStore)) {
      return;
    }
    const position = currentReadPosition();
    if (!position) return;
    if (
      lastReadPosition?.eventId === position.eventId &&
      lastReadPosition.latest === position.latest
    ) {
      return;
    }
    lastReadPosition = position;
    onReadPosition(position);
  }

  // New events and changes between the present and history move the read
  // position without a scroll event, for example in a short timeline.
  $effect(() => {
    void virtualItems;
    void isJumpedMode;
    void viewport.shouldScrollToBottom;
    void isLoading;
    void stores.realtimeSync.isRecoveringSnapshot;
    void recoveryViewport(messageStore);
    untrack(reportReadPosition);
  });

  // Watch for scroll-to-bottom requests from MessageComposer (after posting a message).
  // Posting is explicit user intent to see the bottom, so it releases the
  // controller's short virtualizer-correction lock.
  // Uses scrollContainer.scrollTop instead of scrollToIndex because the user may have
  // been scrolled up — unmeasured items at the bottom have only estimated heights,
  // causing scrollToIndex to undershoot.
  $effect(() => {
    const counter = scrollState.scrollRequestCounter;
    if (counter > 0) {
      viewport.requestBottom();
      tick().then(() => {
        if (scrollContainer && viewport.shouldScrollToBottom) {
          void requestBottomScroll();
        }
      });
    }
  });

  // The DOM command exists only while the requested timeline is ready.
  const scrollTarget = $derived.by(() => {
    const targetId = scrollToEventId;
    const request = highlightRequest;
    if (
      !targetId ||
      (request !== null && request.eventId !== targetId) ||
      !virtualizerHandle ||
      virtualItems.length === 0 ||
      stores.realtimeSync.isRecoveringSnapshot
    ) {
      return null;
    }
    // A reading position, such as the open position of a topic, does not flash.
    return { eventId: targetId, request, quiet: request === null && jumpState.scrollQuiet };
  });

  /** Scroll and highlight within this list; detachment cancels an unfinished command. */
  function scrollToMessage(
    command: { eventId: string; request: PendingHighlight | null; quiet: boolean } | null
  ): Attachment<HTMLDivElement> {
    return (element) => {
      if (!command) return;
      const { eventId: targetId, request, quiet } = command;
      let cancelled = false;

      void tick().then(async () => {
        if (cancelled) return;
        // Disable auto-scroll so it doesn't race with the jump scroll.
        viewport.beginJump();
        // A replaced virtual window can take several frames to index, measure,
        // and mount its target. The initial attempt plus 60 retries preserves the
        // existing bounded wait without a separate callback state machine.
        for (let attempt = 0; attempt <= 60 && !cancelled; attempt++) {
          await new Promise<void>((resolve) => requestAnimationFrame(() => resolve()));
          if (cancelled) return;

          const targetIndex = virtualItems.findIndex(
            (item) => item.type === 'event' && item.event.id === targetId
          );
          if (targetIndex !== -1)
            safeScrollToIndex(targetIndex, { align: quiet ? 'start' : 'center' });

          // Scope lookup to this EventList so the thread pane cannot highlight
          // the matching event in the main room timeline.
          const target = element.querySelector(eventSelector(targetId));
          if (!(target instanceof HTMLElement)) continue;

          // A mounted virtual row can still be outside the viewport while its
          // measured offset settles. Do not acknowledge it until it is visible.
          if (!eventIsVisible(target)) continue;

          if (!quiet) {
            target.classList.remove('highlight-flash');
            // Restart the animation when another click selects the same mounted row.
            void target.offsetWidth;
            target.classList.add('highlight-flash');
            target.addEventListener(
              'animationend',
              () => target.classList.remove('highlight-flash'),
              {
                once: true
              }
            );
          }

          await new Promise((resolve) => setTimeout(resolve, 200));
          if (cancelled) return;
          if (!eventIsVisible(target)) continue;
          const distance = distanceFromBottom();
          if (distance === null) return;
          viewport.settleJump(distance);
          reportReadPosition();
          onScrollToEventComplete?.(true, targetId, request);
          return;
        }

        if (cancelled) return;
        reportReadPosition();
        onScrollToEventComplete?.(false, targetId, request);
      });

      return () => {
        cancelled = true;
      };
    };
  }

  async function landOnUnreadSeparator(requestedTimelineKey: string) {
    const current = () =>
      !destroyed && timelineKey === requestedTimelineKey && viewport.isUnreadEntryLandingRunning;

    await tick();
    // Virtua measures estimated rows after each scroll. Repeat until the
    // offset is stable so the separator ends up at the top of the viewport.
    let previousOffset: number | null = null;
    for (let attempt = 0; attempt < 10; attempt++) {
      if (!current()) return;
      const index = virtualItems.findIndex((item) => item.type === 'unread-separator');
      if (index === -1) break;
      safeScrollToIndex(index, { align: 'start' });
      await new Promise<void>((resolve) => requestAnimationFrame(() => resolve()));
      const offset = virtualizerHandle?.getScrollOffset() ?? null;
      if (offset === null || offset === previousOffset) break;
      previousOffset = offset;
    }
    if (!current()) return;

    // If all unread messages fit on screen, the scroll clamps to the bottom
    // and the timeline keeps following new messages.
    viewport.finishUnreadEntryLanding(distanceFromBottom());
  }

  // Scroll container and virtualizer handle
  let scrollContainer = $state<HTMLDivElement>();
  let virtualizerHandle = $state<VirtualizerHandle>();

  // The items at the ends of the document selection. The virtualizer keeps every item
  // between them mounted, because a copy contains only mounted DOM.
  let selectionKeys = $state<TimelineSelectionKeys | null>(null);
  const playingMediaKeys = new SvelteSet<string>();

  function messagePlaybackHandler(key: string) {
    return (active: boolean) => {
      if (active) playingMediaKeys.add(key);
      else playingMediaKeys.delete(key);
    };
  }
  // Resolve stable row keys after pagination and merge both reasons for retention.
  const keepMounted = $derived.by(() => {
    const selectionIndexes = selectionKeys ? keptIndexes(virtualItems, selectionKeys) : [];
    const mediaIndexes = playingMediaKeys.size
      ? virtualItems.flatMap((item, index) => (playingMediaKeys.has(item.key) ? [index] : []))
      : [];
    const indexes = [...new Set([...selectionIndexes, ...mediaIndexes])];
    return indexes.length > 0 ? indexes.sort((a, b) => a - b) : undefined;
  });

  // Record the ends while the anchor item is still mounted. After this, a scroll during
  // the selection cannot unmount the anchor and break the selection.
  function trackSelection() {
    const next = scrollContainer
      ? selectionEndpointKeys(document.getSelection(), scrollContainer)
      : null;
    if (next?.anchor === selectionKeys?.anchor && next?.focus === selectionKeys?.focus) return;
    selectionKeys = next;
  }

  // Build a DOM command only after fresh authority and the virtualizer are ready.
  const recoveryTarget = $derived.by(() => {
    if (scrollToEventId || pendingHighlightId) return null;
    const position = recoveryViewport(messageStore);
    if (!position || isLoading || stores.realtimeSync.isRecoveringSnapshot) return null;
    const items = virtualItems;
    if (items.length > 0 && !virtualizerHandle) return null;
    const index = items.findIndex((item) =>
      item.type === 'event'
        ? item.event.id === position.eventId
        : item.type === 'system-group' && item.events.some((event) => event.id === position.eventId)
    );
    return { position, index, store: messageStore };
  });

  // Land on the unread separator once per room or thread entry. The marker resolves
  // after the entry read request, so the initial bottom scroll may already
  // have run; any explicit viewport action before then wins (see
  // TimelineViewportController.beginUnreadEntryLanding). An entry that
  // targets a specific message skips the landing. A separator that appears
  // while the viewer is away waits for the viewer to return, so the landing
  // shows the first message that arrived while away.
  const unreadEntryLanding = $derived.by(() => {
    if (scrollToEventId || pendingHighlightId) return { timelineKey, skip: true };
    if (!effectiveUnreadAfterEventId || isJumpedMode) return null;
    if (!appState.isPresent) return null;
    if (!virtualizerHandle || virtualItems.length === 0) return null;
    if (recoveryViewport(messageStore) || stores.realtimeSync.isRecoveringSnapshot) return null;
    return { timelineKey, skip: false };
  });

  /** Apply the derived landing request; the controller makes it one-shot. */
  function landOnUnreadEntry(request: typeof unreadEntryLanding) {
    return () =>
      untrack(() => {
        if (!request) return;
        if (request.skip) viewport.skipUnreadEntryLanding(request.timelineKey);
        else if (viewport.beginUnreadEntryLanding(request.timelineKey)) {
          void landOnUnreadSeparator(request.timelineKey);
        }
      });
  }

  /** Coordinates belong to this mounted timeline, not to its cached store. */
  function ownViewport(store: MessagesStore) {
    return () => () => clearTimelineViewport(store);
  }

  /** Apply the derived scroll command after layout; detach cancels pending work. */
  function restoreViewport(target: typeof recoveryTarget) {
    return () => {
      if (!target) return;
      const frame = requestAnimationFrame(() => {
        const { position, index, store } = target;
        if (index >= 0) {
          viewport.beginJump();
          // Requests for the discarded window cannot release this flag.
          jumpState.isLoadingNewer = false;
          jumpState.isJumpedMode = position.hasNewer ?? false;
          jumpState.hasReachedEnd = !position.hasNewer;
          safeScrollToIndex(index, { align: 'start', offset: position.offset });
          store.completeRecovery();
        } else {
          clearTimelineViewport(store);
          jumpState.reset();
          viewport.followBottom();
          void requestBottomScroll();
        }
      });
      return () => cancelAnimationFrame(frame);
    };
  }
  let scrollFader = $state<{ refresh: () => void }>();

  // Safely call scrollToIndex on the virtualizer. After a {#key roomId} transition,
  // the new Virtualizer's bind:this fires immediately but its onMount → tick() →
  // assignRef hasn't run yet, so the scroller has no DOM reference. Calling
  // scrollToIndex in that window causes "Cannot read properties of null
  // (reading 'ownerDocument')". This wrapper catches that transient error.
  function safeScrollToIndex(...args: Parameters<VirtualizerHandle['scrollToIndex']>) {
    try {
      virtualizerHandle?.scrollToIndex(...args);
    } catch {
      // Virtualizer not yet initialized — scroll will self-correct on next render
    }
  }

  let footerElement = $state<HTMLElement>();

  /**
   * Page layout: bring the footer, such as the reply composer, into view. A
   * jump's scrollToIndex keeps its target while rows measure, so a plain DOM
   * scroll can lose to it. This scroll replaces it in the virtualizer and
   * follows the measured rows.
   */
  export function revealFooter(): void {
    if (!footerElement) return;
    if (!virtualizerHandle || virtualItems.length === 0) {
      footerElement.scrollIntoView({ block: 'nearest' });
      return;
    }
    safeScrollToIndex(virtualItems.length - 1, {
      align: 'end',
      offset: footerElement.offsetHeight
    });
  }

  function requestBottomScroll(): Promise<boolean> | undefined {
    // A page never scrolls to the bottom by itself.
    if (pageLayout) return undefined;
    if (stores.realtimeSync.isRecoveringSnapshot || recoveryViewport(messageStore))
      return undefined;
    if (!scrollContainer || !virtualizerHandle || virtualItems.length === 0) return undefined;

    const token = viewport.beginBottomScroll(roomId);
    return convergeAtBottom({
      continueWhile: () =>
        // Check lifetime before reading derived props from the old room.
        !destroyed &&
        !stores.realtimeSync.isRecoveringSnapshot &&
        !recoveryViewport(messageStore) &&
        viewport.canContinueBottomScroll(token, roomId, isJumpedMode) &&
        Boolean(scrollContainer && virtualizerHandle),
      waitForFrame: async () => {
        await tick();
        await new Promise((resolve) => requestAnimationFrame(resolve));
      },
      scroll: () => {
        if (!scrollContainer) return;
        // This loop owns measurement retries and stops on user input. A virtua
        // scrollToIndex request can keep retrying after that input and move the
        // reader back to the bottom.
        scrollContainer.scrollTop = scrollContainer.scrollHeight;
        scrollFader?.refresh();
      },
      measure: () => {
        if (!virtualizerHandle) return null;
        return {
          distanceFromBottom:
            virtualizerHandle.getScrollSize() -
            virtualizerHandle.getScrollOffset() -
            virtualizerHandle.getViewportSize(),
          scrollSize: virtualizerHandle.getScrollSize(),
          viewportSize: virtualizerHandle.getViewportSize()
        };
      }
    }).then((converged) => {
      viewport.completeBottomScroll(token);
      return converged;
    });
  }

  // The virtual keyboard and a growing composer shrink the timeline. Keep the
  // newest visible messages in view. Restores, jumps, and unread landings own
  // the position while they run.
  const anchorTimelineBottom = anchorBottomOnResize({
    followsBottom: () => viewport.shouldScrollToBottom,
    isPaused: () =>
      Boolean(scrollToEventId) ||
      viewport.isUnreadEntryLandingRunning ||
      Boolean(recoveryViewport(messageStore))
  });

  function handleVirtualizerResize(): void {
    // Font changes and late media measurements can grow rows without resizing
    // the scroll container. Reuse the cancellable convergence loop for them.
    if (
      viewport.shouldScrollToBottom &&
      !isJumpedMode &&
      !isLoadingMore &&
      !scrollToEventId &&
      !pendingHighlightId &&
      !viewport.isUnreadEntryLandingRunning
    ) {
      void requestBottomScroll();
    }
  }

  // Auto-scroll to bottom when new events arrive or existing events update.
  // shouldScrollToBottom is read via untrack() so toggling it doesn't re-trigger
  // this effect — it only gates whether we scroll when new data arrives.
  // Suppressed in jumped mode — we don't want to auto-scroll when viewing history.
  // Suppressed when pendingHighlightId is set — a highlight scroll is pending and
  // auto-scroll would race with it, scrolling to bottom before the highlight can fire.
  $effect(() => {
    void events.length;

    if (isJumpedMode) return;
    if (pendingHighlightId) return;

    if (virtualItems.length > 0 && virtualizerHandle) {
      const shouldScroll = untrack(() => viewport.shouldScrollToBottom);
      if (shouldScroll) {
        void requestBottomScroll();
      }
    }
  });

  /** Read the latest window again after a failed read left the timeline empty. */
  function retryLoad() {
    viewport.retryEntry();
    void jumpState.returnToLatest(messageStore);
  }

  async function handleJumpToPresentClick() {
    onJumpToPresent?.();
    if (!isJumpedMode) {
      // The target can already be in the latest window. Cancel its pending
      // scroll retries before scrolling to the bottom of that same window.
      jumpState.scrollToEventId = null;
      viewport.requestBottom();
      onReachedBottom?.();
      void requestBottomScroll();
      return;
    }
    // The replacement latest window must perform a fresh initial-style bottom
    // scroll. Virtua otherwise preserves the historical window's offset when
    // the keyed data is replaced and can leave the user stranded mid-window.
    viewport.prepareJumpToPresent();
    onReachedBottom?.();
    const requestedRoomId = roomId;
    const intentRevision = viewport.captureIntentRevision();
    if (!(await jumpState.returnToLatest(messageStore))) return;
    await tick();
    if (roomId !== requestedRoomId || !viewport.hasIntentRevision(intentRevision)) return;
    void requestBottomScroll();
  }

  // Timestamp of the most recent user-driven scroll signal (wheel or touchmove).
  // The scroll-up branch in handleVirtuaScroll only fires when this is recent,
  // so virtua's internal scroll adjustments (re-measurement, $fixScrollJump),
  // composer-resize-driven scrollTop writes, and browser scroll clamping during
  // layout shifts never get misread as the user scrolling up.
  function markUserScrollIntent() {
    viewport.markUserScrollIntent();
  }

  function markKeyboardScrollIntent(event: KeyboardEvent) {
    const target = event.target;
    if (
      target instanceof HTMLInputElement ||
      target instanceof HTMLTextAreaElement ||
      (target instanceof HTMLElement && target.isContentEditable)
    ) {
      return;
    }

    if (['ArrowUp', 'ArrowDown', 'PageUp', 'PageDown', 'Home', 'End', ' '].includes(event.key)) {
      markUserScrollIntent();
    }
  }

  function distanceFromBottom(): number | null {
    if (!virtualizerHandle) return null;
    return (
      virtualizerHandle.getScrollSize() -
      virtualizerHandle.getScrollOffset() -
      virtualizerHandle.getViewportSize()
    );
  }

  function eventSelector(eventId: string): string {
    return `[data-event-id="${CSS.escape(eventId)}"]`;
  }

  /** A jump succeeds only while its mounted row intersects this timeline's viewport. */
  function eventIsVisible(target: HTMLElement): boolean {
    if (!target.isConnected || !scrollContainer) return false;
    const bounds = target.getBoundingClientRect();
    const visible = scrollContainer.getBoundingClientRect();
    return bounds.height > 0 && bounds.bottom > visible.top && bounds.top < visible.bottom;
  }

  // Re-evaluate "are we at the bottom?" when the tab regains visibility — the
  // browser may have throttled virtua's measurements or our auto-scroll effect
  // while hidden, leaving shouldScrollToBottom=true even though the scroll has
  // drifted off the bottom (which would suppress the Jump to Present button).
  useTabResumeCallback(() => {
    if (!virtualizerHandle) return;
    const dist =
      virtualizerHandle.getScrollSize() -
      virtualizerHandle.getScrollOffset() -
      virtualizerHandle.getViewportSize();
    viewport.reconcileAfterTabResume(dist);
  });

  let forwardLoadInFlight = false;
  let underfilledBackfillInFlight = false;

  function exitJumpedModeAtPresent(bottomDistance: number): boolean {
    if (scrollToEventId || pendingHighlightId) return false;
    if (!isJumpedMode || !hasReachedEnd || bottomDistance >= 50) return false;

    viewport.followBottom();
    onReachedBottom?.();
    console.debug('[room-refresh] reached present after forward pagination', {
      roomId,
      bottomDistance,
      itemCount: virtualItems.length
    });
    jumpState.reset();
    return true;
  }

  async function loadNewerAndMaybeExitAtPresent(): Promise<void> {
    if (forwardLoadInFlight) return;

    forwardLoadInFlight = true;
    try {
      await jumpState.loadNewer(messageStore);
      await tick();
      await new Promise((resolve) => requestAnimationFrame(resolve));

      const nextBottomDistance = distanceFromBottom();
      if (nextBottomDistance !== null) {
        exitJumpedModeAtPresent(nextBottomDistance);
      }
    } finally {
      forwardLoadInFlight = false;
    }
  }

  async function loadOlderIfTimelineNeedsBackfill(): Promise<void> {
    if (destroyed) return;
    if (stores.realtimeSync.isRecoveringSnapshot || recoveryViewport(messageStore)) return;
    if (
      isLoading ||
      isLoadingMore ||
      hasReachedStart ||
      isJumpedMode ||
      underfilledBackfillInFlight
    ) {
      return;
    }

    underfilledBackfillInFlight = true;
    const previousEvents = events;
    let loaded = false;
    try {
      // A fetched page can consist entirely of hidden activity or tombstones. There is no
      // Virtualizer in that state, but pagination still needs to walk backward
      // until it finds visible history or reaches the beginning.
      if (timelineEvents.length > 0 && filteredEvents.length === 0) {
        await loadOlder(messageStore);
        loaded = true;
        return;
      }

      await tick();
      await new Promise((resolve) => requestAnimationFrame(resolve));
      if (
        destroyed ||
        !virtualizerHandle ||
        isLoading ||
        isLoadingMore ||
        hasReachedStart ||
        isJumpedMode ||
        virtualItems.length === 0
      ) {
        return;
      }

      const scrollSize = virtualizerHandle.getScrollSize();
      const viewportSize = virtualizerHandle.getViewportSize();
      const lacksInitialRoomMessages =
        filterThreadReplies &&
        timelineEvents.length > 0 &&
        messageEventCount < INITIAL_ROOM_MESSAGE_BACKFILL_TARGET;
      if (scrollSize <= viewportSize + 50 || lacksInitialRoomMessages) {
        await loadOlder(messageStore);
        loaded = true;
      }
    } finally {
      underfilledBackfillInFlight = false;
      // The reactive check can run before this guard clears. Continue after a
      // changed window, but do not retry failed or declined loads without progress.
      if (loaded && !destroyed && events !== previousEvents) {
        void loadOlderIfTimelineNeedsBackfill();
      }
    }
  }

  $effect(() => {
    void virtualItems.length;
    void timelineEvents.length;
    void filteredEvents.length;
    void messageEventCount;
    void isLoading;
    void isLoadingMore;
    void hasReachedStart;
    void isJumpedMode;
    void virtualizerHandle;

    void loadOlderIfTimelineNeedsBackfill();
  });

  // Handle scroll events from virtua to detect user intent and trigger pagination.
  // virtua's shift=true handles scroll restoration during pagination automatically,
  // eliminating the need for manual scrollHeight capture/restore and overflow-anchor toggling.
  function handleVirtuaScroll(offset: number) {
    if (
      !virtualizerHandle ||
      isLoading ||
      stores.realtimeSync.isRecoveringSnapshot ||
      recoveryViewport(messageStore)
    )
      return;

    const scrollSize = virtualizerHandle.getScrollSize();
    const viewportSize = virtualizerHandle.getViewportSize();
    let firstVisibleAt: string | null = null;
    const idx = virtualizerHandle.findItemIndex(offset);
    for (let i = idx; i < virtualItems.length; i++) {
      const item = virtualItems[i];
      if (item.type === 'event') {
        firstVisibleAt = item.event.createdAt;
        break;
      }
    }
    const scrollResult = viewport.observeScroll({
      offset,
      scrollSize,
      viewportSize,
      firstVisibleAt,
      now: Date.now()
    });
    const { distanceFromBottom } = scrollResult;
    // A separator can be the first visible item. Anchor to the next event so
    // dates and unread markers do not discard the reading position.
    let anchorIndex = idx;
    while (
      anchorIndex < virtualItems.length &&
      virtualItems[anchorIndex].type !== 'event' &&
      virtualItems[anchorIndex].type !== 'system-group'
    )
      anchorIndex++;
    const anchor = virtualItems[anchorIndex];
    const anchorEvent =
      anchor?.type === 'event'
        ? anchor.event
        : anchor?.type === 'system-group'
          ? anchor.events[0]
          : undefined;
    setTimelineViewport(
      messageStore,
      !viewport.shouldScrollToBottom && anchorEvent
        ? { eventId: anchorEvent.id, offset: offset - virtualizerHandle.getItemOffset(anchorIndex) }
        : null
    );
    if (scrollResult.reachedBottom) onReachedBottom?.();

    // Trigger pagination when scrolled near the top.
    // Guard: only when content actually overflows the viewport (avoids firing in short rooms).
    if (
      offset < viewportSize * 3 &&
      scrollSize > viewportSize + 50 &&
      !isLoadingMore &&
      !hasReachedStart
    ) {
      // No manual scroll restoration needed — virtua's shift=true handles it
      void loadOlder(messageStore);
    }

    // Forward pagination when near bottom in jumped mode
    if (
      isJumpedMode &&
      distanceFromBottom < viewportSize * 3 &&
      !isLoadingNewer &&
      !forwardLoadInFlight &&
      !hasReachedEnd
    ) {
      void loadNewerAndMaybeExitAtPresent();
    }

    // Exit jumped mode when user has scrolled to bottom and all content is loaded
    if (hasReachedEnd) exitJumpedModeAtPresent(distanceFromBottom);

    reportReadPosition();
  }

  // Determine if a message can open a thread
  // Root messages open their own thread; echoes open the original thread
  function getOpenThreadHandler(event: TimelineEventView) {
    if (!onOpenThread) return undefined;

    const eventData = event.event;
    if (!eventData) return undefined;
    if (isMessagePostedEvent(eventData)) {
      // Echoes open the original thread
      if (eventData.echoOfEventId != null) {
        return (_threadRootEventId: string, options: ThreadOpenOptions = {}) =>
          onOpenThread(eventData.echoFromThreadRootEventId!, options);
      }
      // Thread replies don't open threads from the main channel
      if (eventData.threadRootEventId !== null) return undefined;
      // Root messages open their own thread
      return (_threadRootEventId?: string, options: ThreadOpenOptions = {}) =>
        onOpenThread(event.id, options);
    }

    return undefined;
  }
</script>

<svelte:window onkeydown={markKeyboardScrollIntent} />
<svelte:document onselectionchange={trackSelection} />

<div class="relative flex min-h-0 min-w-0 flex-1 flex-col pb-2" {@attach ownViewport(messageStore)}>
  <ScrollFader
    top
    bottom
    bind:this={scrollFader}
    bind:scrollEl={scrollContainer}
    scrollClass="overscroll-y-contain [overflow-anchor:none]"
    data-testid="messages-container"
    onwheel={markUserScrollIntent}
    ontouchmove={markUserScrollIntent}
    onpointerdown={markUserScrollIntent}
    {@attach !pageLayout && anchorTimelineBottom}
  >
    <div
      class={pageLayout
        ? // A page reads in a column of about 720 px at the start of the pane.
          'ms-0 w-full max-w-180 px-4 pt-4'
        : 'mt-auto mobile-presentation:px-1'}
      {@attach restoreViewport(recoveryTarget)}
      {@attach landOnUnreadEntry(unreadEntryLanding)}
      {@attach scrollToMessage(scrollTarget)}
    >
      {#if isLoading}
        <!-- In a chat, this sits at the bottom, where the newest messages will appear. -->
        <LoadingDots class="py-4" label={m('room.timeline.loading')} />
      {:else if showLoadRetry}
        <!-- A failed read left no window; see retryLoad. -->
        <LoadRetry
          onretry={retryLoad}
          message={loadErrorMessage(loadError, m('room.timeline.load_failed'))}
          autoRetry={isNetworkError(loadError)}
        />
      {:else if virtualItems.length === 0}
        <div class="flex flex-1 items-center justify-center">
          <div class="py-4 text-sm text-muted">{emptyMessage}</div>
        </div>
      {:else}
        <Virtualizer
          bind:this={virtualizerHandle}
          data={virtualItems}
          getKey={(item, index) => item?.key ?? `__ix_${index}`}
          scrollRef={scrollContainer}
          {shift}
          itemSize={60}
          {keepMounted}
          itemProps={({ item }) => ({ [TIMELINE_ITEM_KEY_ATTRIBUTE]: item?.key })}
          onscroll={handleVirtuaScroll}
          onresize={handleVirtualizerResize}
        >
          {#snippet children(item: VirtualItem)}
            {#if !item}
              <!-- Stale virtualizer index during data transition, skip -->
            {:else if item.type === 'start-marker'}
              <div class="pt-10 pb-2 text-center text-sm text-muted">
                {m('room.timeline.beginning')}
              </div>
            {:else if item.type === 'day-separator'}
              <DaySeparator label={item.label} />
            {:else if item.type === 'unread-separator'}
              <UnreadSeparator />
            {:else if item.type === 'system-group'}
              <!-- Same guard pattern as the event branch below — virtua may re-invoke
                   the snippet with a stale item reference during data transitions
                   (e.g. switching rooms or servers). -->
              {@const groupEvents = item?.events}
              {@const groupKind = item?.kind}
              {#if groupEvents && groupKind && groupEvents.length > 0}
                <SystemEventGroup
                  events={groupEvents}
                  kind={groupKind}
                  expanded={isSystemGroupExpanded(groupEvents)}
                  onExpandedChange={(expanded) => setSystemGroupExpanded(groupEvents, expanded)}
                  onOpenUser={openUserMenu}
                />
              {/if}
            {:else}
              <!--
                Use {@const} with optional chaining to snapshot the event and guard
                against the virtualizer's item getter returning undefined during data
                transitions. Svelte 5's reactive prop getters can re-evaluate before
                the outer {#if !item} branch switches, so we need this inner guard.
              -->
              {@const eventData = item?.event}
              {#if eventData}
                <RoomEvent
                  event={eventData}
                  compact={!item.isFirstInGroup && !forumPosts()}
                  {roomId}
                  {permalinkThreadRootEventId}
                  {messageStore}
                  {actionOverlays}
                  onOpenThread={getOpenThreadHandler(eventData)}
                  activeCallId={serverUi(stores).activeCallRooms.getCallId(roomId)}
                  {onOpenCall}
                  onOpenUser={openUserMenu}
                  onPlaybackChange={messagePlaybackHandler(eventData.id)}
                  {threadingMode}
                />
              {/if}
            {/if}
          {/snippet}
        </Virtualizer>
      {/if}
      {#if footer}
        <div bind:this={footerElement}>{@render footer()}</div>
      {/if}
    </div>
  </ScrollFader>

  {#if !pageLayout && !viewport.shouldScrollToBottom}
    <button
      transition:fade={{ duration: userPreferences.reducedMotion ? 0 : 150 }}
      onclick={handleJumpToPresentClick}
      data-testid="jump-to-present"
      class="absolute bottom-4 left-1/2 z-40 -translate-x-1/2 cursor-pointer menu whitespace-nowrap"
    >
      <div class="flex items-center gap-2 menu-section px-3 py-1">
        {#if firstVisibleDate}
          <span class="text-muted">{firstVisibleDate}</span>
          <span class="text-muted/40">|</span>
        {/if}
        <span>
          {!isJumpedMode && viewport.hasNewMessages
            ? m('room.unread_separator')
            : m('room.jump_to_present')}
        </span>
        <span aria-hidden="true" class="iconify icon-[uil--arrow-down]"></span>
      </div>
    </button>
  {/if}

  {#if actionOverlayEvent}
    {#key actionOverlayEvent.id}
      <MessageActionOverlays
        overlays={actionOverlays}
        event={actionOverlayEvent}
        {roomId}
        {permalinkThreadRootEventId}
        {messageStore}
        onOpenThread={getOpenThreadHandler(actionOverlayEvent)}
        {threadingMode}
      />
    {/key}
  {/if}

  {#key `${serverScope.serverId}:${roomId}`}
    <MessageUserOverlays
      interactions={userInteractions}
      serverId={serverScope.serverId}
      {roomId}
      currentUserId={stores.viewerId ?? undefined}
      {canStartDMs}
      canBanRoomMembers={roomPermissions.canBanRoomMembers}
      {isUniversal}
      {onOpenProfile}
    />
  {/key}
</div>

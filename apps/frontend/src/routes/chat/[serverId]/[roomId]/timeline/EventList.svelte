<script lang="ts">
  import { timelineShiftsFromEnd } from '$lib/state/room/timelineShift';
  import { onDestroy, tick, untrack } from 'svelte';
  import type { Attachment } from 'svelte/attachments';
  import {
    clearTimelineViewport,
    isLoadingOlder,
    loadOlder,
    nextFrame,
    recoveryViewport,
    setTimelineViewport
  } from '$lib/state/room/timelineViewport';
  import { serverUi } from '$lib/state/server/serverUi';
  import { SvelteSet } from 'svelte/reactivity';
  import { Virtualizer, type VirtualizerHandle } from 'virtua/svelte';
  import { m } from '$lib/i18n/messages';
  import { getLocale } from '$lib/i18n/runtime';
  import {
    isMessagePostedEvent,
    type TimelineEventView
  } from '@chatto/client/timeline/timelineEvents';
  import type { MessagesStore, RoomMember } from '$lib/state/room';
  import { getComposerContext, getRoomMentionMembers, getRoomPermissions } from '$lib/state/room';
  import type { UserAvatarUserView } from '@chatto/client/timeline/users';
  import MessageUserOverlays from '../messages/MessageUserOverlays.svelte';
  import { MessageUserInteractionState } from '../messages/messageUserInteractions.svelte';
  import MessageActionOverlays from '../messages/MessageActionOverlays.svelte';
  import { MessageActionOverlayState } from '../messages/messageActionOverlayState.svelte';
  import { isDeletedMessage } from '../messages/messageEventModel';
  import { computeEventMetadata } from '../messages/messageGrouping';
  import { buildVirtualItems, type VirtualItem } from './virtualItems';
  import JumpToPresentButton from './JumpToPresentButton.svelte';
  import TimelineRow from './TimelineRow.svelte';
  import { filterTimelineActivity } from './timelineEventFilters';
  import {
    findFirstVisibleDate,
    findReadPosition,
    findViewportAnchor
  } from './virtualItemPositions';
  import { TIMELINE_ITEM_KEY_ATTRIBUTE } from './timelineSelection';
  import { TimelineRowRetention } from './TimelineRowRetention.svelte';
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
    emptyMessage = m('room.message.empty'),
    // Event ID of the first unread message (for showing the unread separator)
    unreadAfterEventId = null,
    onScrollToEventComplete,
    onReachedBottom,
    onJumpToPresent,
    onReadPosition,
    highlightRequest = null,
    threadingMode = RoomThreadingMode.ENABLED
  }: {
    roomId: string;
    /** The thread that the timeline shows, or null for the room timeline. */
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
    /**
     * The message that this entry targets. It suppresses automatic scrolling while it
     * is pending. Its identity separates repeated clicks on the same message.
     */
    highlightRequest?: PendingHighlight | null;
    threadingMode?: RoomThreadingMode;
  } = $props();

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
  // A reconnect can keep the latest rows visible while isCurrent is false.
  const needsLatestWindow = $derived(messageStore.needsLatestWindow);
  const isCurrent = $derived(messageStore.isCurrent);
  const scrollToEventId = $derived(jumpState.scrollToEventId);
  const serverScope = useServerScope();
  const stores = serverScope.store;
  // The rows do not show what the viewer should see yet: a snapshot is pending,
  // or the view did not return to its saved position.
  const isRecovering = $derived(
    stores.realtimeSync.isRecoveringSnapshot || !!recoveryViewport(messageStore)
  );
  const canScrollToBottom = $derived(isCurrent && !isRecovering);
  const currentUser = $derived(stores.currentUser);
  const serverInfo = $derived(stores.serverInfo);
  const roomMembers = $derived(getRoomMentionMembers());
  const userInteractions = new MessageUserInteractionState(() => roomMembers);
  const grouped = $derived(!!stores.projection?.rooms?.get(roomId)?.room?.groupId);
  const isUniversal = $derived(stores.projection?.rooms?.get(roomId)?.room?.universal ?? false);
  const showMembershipEvents = $derived(
    stores.projection?.rooms?.get(roomId)?.room?.showMembershipEvents ?? true
  );
  const canStartDMs = $derived(stores.permissions?.canStartDMs ?? false);
  // Message action overlays live outside the virtualized rows, so they stay open when
  // the row of their message unmounts.
  const actionOverlays = new MessageActionOverlayState();
  function openUserMenu(user: UserAvatarUserView | RoomMember, anchorRect: DOMRect | null) {
    // On small screens the member list may never have opened. Check the
    // author's current membership before offering a participant removal.
    if (
      roomPermissions.isConversationMember &&
      !user.deleted &&
      user.id !== stores.viewerId &&
      !userInteractions.hasCurrentMember(user.id)
    ) {
      stores.loadRoomMembers(roomId);
    }
    userInteractions.showUser(user, anchorRect);
  }
  const userSettings = $derived(timeFormatSettingsFor(currentUser.user?.settings));
  const activeLocale = $derived(getLocale());
  const firstVisibleDate = $derived(
    viewport.firstVisibleAt
      ? formatDayLabel(viewport.firstVisibleAt, userSettings, activeLocale)
      : null
  );

  // `events` keeps hidden rows for unread boundaries and pagination through hidden pages.
  // Filter tombstones in a separate stage so row removal cannot look like a new arrival.
  const activityFilteredEvents = $derived(filterTimelineActivity(events, showMembershipEvents));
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
  let eventsWithMeta = $derived(computeEventMetadata(filteredEvents, userSettings, activeLocale));

  // If the marker points at a hidden tombstone, move it to the next visible
  // event instead of silently dropping the unread boundary.
  let effectiveUnreadAfterEventId = $derived.by(() => {
    return visibleUnreadMarkerEventId(events, filteredEvents, unreadAfterEventId ?? null);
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
  // A thread can keep only its root row, which then shows above the retry.
  const hasLoadedRows = $derived(
    virtualItems.length > 0 && events.some((event) => event.id !== permalinkThreadRootEventId)
  );
  const showLoadRetry = $derived(
    !!loadError &&
      !hasLoadedRows &&
      !isConnectCode(loadError, Code.NotFound) &&
      !isConnectCode(loadError, Code.PermissionDenied)
  );

  // Register finder for up-arrow-to-edit (computed on-demand, not reactively)
  const lastEditableMessageCtx = composerContext.lastEditableMessage;
  const roomPermissions = $derived(getRoomPermissions());

  lastEditableMessageCtx.setFinder(() =>
    findLastEditableMessage({
      events: filteredEvents,
      currentUserId: stores.viewerId,
      roomPermissions,
      messageEditWindowSeconds: serverInfo.messageEditWindowSeconds,
      nowMs: Date.now()
    })
  );

  // A new conversation or a replacement window can page immediately, even
  // if the superseded request has not settled yet.
  let forwardLoad: ReturnType<MessagesStore['loadNewer']> | undefined;

  // Feed projection/component inputs into the controller in one ordered
  // transition. DOM and virtualizer state are deliberately excluded.
  // A thread pane keeps this component when the user opens another thread.
  const timelineKey = $derived(
    permalinkThreadRootEventId ? `${roomId}:${permalinkThreadRootEventId}` : roomId
  );

  $effect(() => {
    const currentTimelineKey = timelineKey;
    const loading = isLoading;
    // Hidden membership activity does not announce new messages. Keep deleted
    // placeholders in this boundary, even when their rows have no visible context.
    // A newer page of history is not a new arrival.
    const newestId = needsLatestWindow ? null : (activityFilteredEvents.at(-1)?.id ?? null);
    untrack(() => {
      const entered = viewport.enterRoom(currentTimelineKey);
      if (entered || loading) forwardLoad = undefined;
      if (entered) {
        expandedSystemEventIds.clear();
        userInteractions.close();
        actionOverlays.close();
        lastReadPosition = null;
      }
      // Comparing the newest ID rather than the count keeps prepended
      // pagination rows from looking like newly arrived messages.
      // A reset can briefly clear the rows before it reloads the same window.
      if (!loading || newestId) viewport.observeNewestEvent(newestId);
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
    const latest = isCurrent && viewport.shouldScrollToBottom;
    let index = virtualItems.length - 1;
    if (!latest) {
      if (!virtualizerHandle) return null;
      const bottomEdge =
        virtualizerHandle.getScrollOffset() + virtualizerHandle.getViewportSize() - 1;
      index = Math.min(virtualizerHandle.findItemIndex(bottomEdge), index);
    }
    return findReadPosition(virtualItems, index, latest);
  }

  function reportReadPosition() {
    if (!onReadPosition) return;
    // A loading or recovering window is not what the viewer sees yet.
    if (isLoading || isRecovering) return;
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
    void isCurrent;
    void viewport.shouldScrollToBottom;
    void isLoading;
    void isRecovering;
    untrack(reportReadPosition);
  });

  // The composer requests this after posting a message. Posting is explicit user
  // intent to see the bottom, so it also leaves a historical window: the posted
  // message is far below its rows, behind a gap.
  scrollState.setScrollHandler(() => {
    if (destroyed) return;
    onJumpToPresent?.();
    if (needsLatestWindow) {
      loadPresent();
      return;
    }
    // A pending jump must not replace the window that shows the post.
    jumpState.reset();
    messageStore.cancelPendingHistoricalJump();
    viewport.requestBottom();
    void tick().then(() => {
      if (!destroyed) void requestBottomScroll();
    });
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
    return { eventId: targetId, request };
  });

  /** Scroll and highlight within this list; detachment cancels an unfinished command. */
  function scrollToMessage(
    command: { eventId: string; request: PendingHighlight | null } | null
  ): Attachment<HTMLDivElement> {
    return (element) => {
      if (!command) return;
      const { eventId: targetId, request } = command;
      let cancelled = false;

      void tick().then(async () => {
        if (cancelled) return;
        // Disable auto-scroll so it doesn't race with the jump scroll.
        viewport.beginJump();
        // A replaced virtual window can take several frames to index, measure,
        // and mount its target. The initial attempt plus 60 retries preserves the
        // existing bounded wait without a separate callback state machine.
        for (let attempt = 0; attempt <= 60 && !cancelled; attempt++) {
          await nextFrame();
          if (cancelled) return;

          const targetIndex = virtualItems.findIndex(
            (item) => item.type === 'event' && item.event.id === targetId
          );
          if (targetIndex !== -1) safeScrollToIndex(targetIndex, { align: 'center' });

          // Scope lookup to this EventList so the thread pane cannot highlight
          // the matching event in the main room timeline.
          const target = element.querySelector(eventSelector(targetId));
          if (!(target instanceof HTMLElement)) continue;

          // A mounted virtual row can still be outside the viewport while its
          // measured offset settles. Do not acknowledge it until it is visible.
          if (!eventIsVisible(target)) continue;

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

          await new Promise((resolve) => setTimeout(resolve, 200));
          if (cancelled) return;
          if (!eventIsVisible(target)) continue;
          const distance = distanceFromBottom();
          if (distance === null) return;
          if (isCurrent) viewport.settleJump(distance);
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
      await nextFrame();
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

  const rowRetention = new TimelineRowRetention();
  const keepMounted = $derived(rowRetention.keepMounted(virtualItems));

  // Build a DOM command only after fresh authority and the virtualizer are ready.
  const recoveryTarget = $derived.by(() => {
    if (scrollToEventId || highlightRequest) return null;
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
    if (scrollToEventId || highlightRequest) return { timelineKey, skip: true };
    if (!effectiveUnreadAfterEventId || !isCurrent) return null;
    if (!appState.isPresent) return null;
    if (!virtualizerHandle || virtualItems.length === 0) return null;
    if (isRecovering) return null;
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

  // Safely call scrollToIndex on the virtualizer. When a loaded window replaces the
  // loading or empty state, the new Virtualizer's bind:this fires immediately but its onMount → tick() →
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

  async function requestBottomScroll(): Promise<void> {
    if (!canScrollToBottom) return;
    if (!scrollContainer || !virtualizerHandle || virtualItems.length === 0) return;

    const operation = viewport.beginBottomScroll();
    await convergeAtBottom({
      // Check the operation first. Unmounting cancels it, and an unmounted list
      // must not read the props of its old room.
      continueWhile: () => viewport.canContinueBottomScroll(operation) && canScrollToBottom,
      waitForFrame: async () => {
        await tick();
        await nextFrame();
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
        const distance = distanceFromBottom();
        if (distance === null || !virtualizerHandle) return null;
        return {
          distanceFromBottom: distance,
          scrollSize: virtualizerHandle.getScrollSize(),
          viewportSize: virtualizerHandle.getViewportSize()
        };
      }
    });
    viewport.completeBottomScroll(operation);
  }

  // The virtual keyboard and a growing composer shrink the timeline. Keep the
  // newest visible messages in view. Restores, jumps, and unread landings own
  // the position while they run.
  const anchorTimelineBottom = anchorBottomOnResize({
    followsBottom: () => isCurrent && viewport.shouldScrollToBottom,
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
      isCurrent &&
      !isLoadingMore &&
      !scrollToEventId &&
      !highlightRequest &&
      !viewport.isUnreadEntryLandingRunning
    ) {
      void requestBottomScroll();
    }
  }

  // Auto-scroll to bottom when new events arrive or existing events update.
  // shouldScrollToBottom is read via untrack() so toggling it doesn't re-trigger
  // this effect — it only gates whether we scroll when new data arrives.
  // Suppressed in jumped mode — we don't want to auto-scroll when viewing history.
  // Suppressed when highlightRequest is set — a highlight scroll is pending and
  // auto-scroll would race with it, scrolling to bottom before the highlight can fire.
  $effect(() => {
    void events.length;

    // Track recovery even while scrolled up. A click during recovery needs
    // another attempt when the snapshot settles with unchanged rows.
    if (!canScrollToBottom || highlightRequest) return;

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
    jumpState.reset();
    void messageStore.jumpToLatest();
  }

  /**
   * Replace the window with the latest one and scroll to its bottom. This also
   * supersedes an unfinished historical read. The auto-scroll effect above
   * waits for a current window and a mounted virtualizer.
   */
  function loadPresent() {
    jumpState.reset();
    viewport.prepareJumpToPresent();
    void messageStore.jumpToLatest();
  }

  function handleJumpToPresentClick() {
    onJumpToPresent?.();
    onReachedBottom?.();
    if (!needsLatestWindow && !isLoading) {
      jumpState.reset();
      clearTimelineViewport(messageStore);
      // A reconnect can overlap a jump. Cancel the jump without replacing
      // the retained rows or interrupting the reconnect read.
      if (!isCurrent) messageStore.cancelPendingHistoricalJump();
      viewport.requestBottom();
      void requestBottomScroll();
      return;
    }

    loadPresent();
  }

  // Report user-driven scroll signals (wheel, touch, pointer, and keys). The
  // controller detects a scroll up only shortly after one, so virtua's internal
  // adjustments (re-measurement, $fixScrollJump), composer-resize-driven scrollTop
  // writes, and browser clamping during layout shifts never look like one.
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
    const distance = distanceFromBottom();
    if (distance !== null) viewport.reconcileAfterTabResume(distance);
  });

  /** Whether the rows overflow the viewport enough to scroll. */
  function overflows(list: VirtualizerHandle): boolean {
    return list.getScrollSize() > list.getViewportSize() + 50;
  }

  /**
   * Load the next page at each edge of the window that the viewport is near.
   * Scroll events start this. A page can add only hidden rows, or leave the
   * viewport at the edge, and then no scroll event follows. So each page that
   * moved the window checks again. A failed page waits for the next scroll.
   */
  function loadPagesNearEdges(): void {
    if (destroyed || !virtualizerHandle || isLoading || isRecovering) return;
    const distance = distanceFromBottom();
    if (distance === null) return;
    const viewportSize = virtualizerHandle.getViewportSize();
    const threshold = viewportSize * 3;

    // An underfilled window loads older pages in loadOlderIfTimelineNeedsBackfill.
    if (
      virtualizerHandle.getScrollOffset() < threshold &&
      overflows(virtualizerHandle) &&
      !isLoadingMore &&
      !hasReachedStart
    ) {
      void loadOlderPage();
    }
    if (needsLatestWindow && !loadError && distance < threshold) void loadNewerAndMaybeFollow();
  }

  async function loadOlderPage(): Promise<void> {
    if (!(await loadOlder(messageStore))) return;
    // Virtua restores the scroll position after it measured the new rows.
    await nextFrame();
    loadPagesNearEdges();
  }

  /** Only resume following if the last page left the reader at the bottom. */
  async function loadNewerAndMaybeFollow(): Promise<void> {
    if (forwardLoad || !messageStore.canLoadNewer) return;
    const store = messageStore;
    const page = store.loadNewer(() => !destroyed && messageStore === store && needsLatestWindow);
    forwardLoad = page;
    const isActive = () => !destroyed && forwardLoad === page;
    let hasNewer = false;
    try {
      const result = await page;
      if (result.status !== 'loaded' || !isActive()) return;
      await tick();
      await nextFrame();
      if (!isActive()) return;
      hasNewer = result.hasNewer;

      const distance = distanceFromBottom();
      if (
        isCurrent &&
        !scrollToEventId &&
        !highlightRequest &&
        distance !== null &&
        distance < 50 &&
        !viewport.shouldScrollToBottom
      ) {
        viewport.followBottom();
        onReachedBottom?.();
      }
    } finally {
      if (forwardLoad === page) forwardLoad = undefined;
      if (hasNewer) loadPagesNearEdges();
    }
  }

  /** A short historical window cannot scroll, so it loads its next page itself. */
  async function fillShortHistoricalWindow(): Promise<void> {
    await tick();
    // Virtua measures a new list after the callbacks of its first frame.
    await nextFrame();
    await nextFrame();
    if (destroyed || !needsLatestWindow || !virtualizerHandle) return;
    if (!overflows(virtualizerHandle)) loadPagesNearEdges();
  }

  const canBackfill = () =>
    !destroyed && isCurrent && !isRecovering && !isLoadingMore && !hasReachedStart;

  let underfilledBackfillInFlight = false;

  async function loadOlderIfTimelineNeedsBackfill(): Promise<void> {
    if (!canBackfill() || underfilledBackfillInFlight) return;

    underfilledBackfillInFlight = true;
    let progressed = false;
    try {
      // A fetched page can consist entirely of hidden activity or tombstones. There is no
      // Virtualizer in that state, but pagination still needs to walk backward
      // until it finds visible history or reaches the beginning.
      if (events.length > 0 && filteredEvents.length === 0) {
        progressed = await loadOlder(messageStore);
        return;
      }

      await tick();
      await nextFrame();
      if (!canBackfill() || !virtualizerHandle || virtualItems.length === 0) return;

      const lacksInitialRoomMessages =
        permalinkThreadRootEventId === null &&
        messageEventCount < INITIAL_ROOM_MESSAGE_BACKFILL_TARGET;
      if (!overflows(virtualizerHandle) || lacksInitialRoomMessages) {
        progressed = await loadOlder(messageStore);
      }
    } finally {
      underfilledBackfillInFlight = false;
      // The reactive check can run before this guard clears. Continue after a
      // moved window, but do not retry failed or declined loads without progress.
      if (progressed) void loadOlderIfTimelineNeedsBackfill();
    }
  }

  $effect(() => {
    void virtualItems.length;
    void events.length;
    void filteredEvents.length;
    void messageEventCount;
    void isLoading;
    void isLoadingMore;
    void hasReachedStart;
    void isCurrent;
    void virtualizerHandle;

    void loadOlderIfTimelineNeedsBackfill();
    if (needsLatestWindow && !isLoading) void fillShortHistoricalWindow();
  });

  // Handle scroll events from virtua to detect user intent and trigger pagination.
  // virtua's shift=true handles scroll restoration during pagination automatically,
  // eliminating the need for manual scrollHeight capture/restore and overflow-anchor toggling.
  function handleVirtuaScroll(offset: number) {
    if (!virtualizerHandle || isLoading || isRecovering) return;

    const scrollSize = virtualizerHandle.getScrollSize();
    const viewportSize = virtualizerHandle.getViewportSize();
    const index = virtualizerHandle.findItemIndex(offset);
    const scrollResult = viewport.observeScroll(
      {
        offset,
        scrollSize,
        viewportSize,
        firstVisibleAt: findFirstVisibleDate(virtualItems, index),
        now: Date.now()
      },
      isCurrent
    );
    const anchor = findViewportAnchor(virtualItems, index);
    setTimelineViewport(
      messageStore,
      (needsLatestWindow || !viewport.shouldScrollToBottom) && anchor
        ? {
            eventId: anchor.event.id,
            offset: offset - virtualizerHandle.getItemOffset(anchor.index)
          }
        : null
    );
    if (scrollResult.reachedBottom) onReachedBottom?.();

    loadPagesNearEdges();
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
<svelte:document onselectionchange={() => rowRetention.trackSelection(scrollContainer)} />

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
    {@attach anchorTimelineBottom}
  >
    <div
      class="mt-auto mobile-presentation:px-1"
      {@attach restoreViewport(recoveryTarget)}
      {@attach landOnUnreadEntry(unreadEntryLanding)}
      {@attach scrollToMessage(scrollTarget)}
    >
      {#if isLoading}
        <!-- Sits at the bottom, where the newest messages will appear. -->
        <LoadingDots class="py-4" label={m('room.timeline.loading')} />
      {:else if virtualItems.length === 0 && !showLoadRetry}
        <div class="flex flex-1 items-center justify-center">
          <div class="py-4 text-sm text-muted">{emptyMessage}</div>
        </div>
      {:else if virtualItems.length > 0}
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
            <TimelineRow
              {grouped}
              {item}
              {roomId}
              {permalinkThreadRootEventId}
              {messageStore}
              {actionOverlays}
              {getOpenThreadHandler}
              activeCallId={serverUi(stores).activeCallRooms.getCallId(roomId)}
              {onOpenCall}
              {openUserMenu}
              messagePlaybackHandler={rowRetention.playbackHandler}
              {threadingMode}
              {isSystemGroupExpanded}
              {setSystemGroupExpanded}
            />
          {/snippet}
        </Virtualizer>
      {/if}
      {#if showLoadRetry && !isLoading}
        <!-- A failed read left no window, or only the thread root; see retryLoad. -->
        <LoadRetry
          onretry={retryLoad}
          message={loadErrorMessage(loadError, m('room.timeline.load_failed'))}
          autoRetry={isNetworkError(loadError)}
        />
      {/if}
    </div>
  </ScrollFader>

  <JumpToPresentButton
    visible={!viewport.shouldScrollToBottom ||
      (needsLatestWindow && !isLoading && events.length > 0)}
    {firstVisibleDate}
    hasNewMessages={!needsLatestWindow && viewport.hasNewMessages}
    onclick={handleJumpToPresentClick}
  />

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

  {#key roomId}
    <MessageUserOverlays
      interactions={userInteractions}
      serverId={serverScope.serverId}
      {roomId}
      currentUserId={stores.viewerId ?? undefined}
      {canStartDMs}
      canBanRoomMembers={roomPermissions.canBanRoomMembers}
      isConversation={roomPermissions.isConversation}
      isConversationMember={roomPermissions.isConversationMember}
      {isUniversal}
      {onOpenProfile}
    />
  {/key}
</div>

<!-- @component Renders one virtualized timeline item without adding a DOM wrapper. -->
<script lang="ts">
  import { isNetworkError } from '@chatto/client/api/connect';
  import { m } from '$lib/i18n/messages';
  import { isLoadingOlder } from '$lib/state/room/timelineViewport';
  import { LoadRetry } from '$lib/ui';
  import { loadErrorMessage } from '$lib/utils/errorMessage';
  import DaySeparator from '$lib/components/DaySeparator.svelte';
  import type { MessagesStore, RoomMember } from '$lib/state/room';
  import type { TimelineEventView } from '@chatto/client/timeline/timelineEvents';
  import type { UserAvatarUserView } from '@chatto/client/timeline/users';
  import type { RoomThreadingMode } from '@chatto/client/util/roomThreading';
  import type { MessageActionOverlayState } from '../messages/messageActionOverlayState.svelte';
  import type { OpenThreadHandler } from '../thread/threadOpenOptions';
  import RoomEvent from './RoomEvent.svelte';
  import SystemEventGroup from './SystemEventGroup.svelte';
  import UnreadSeparator from './UnreadSeparator.svelte';
  import type { VirtualItem } from './virtualItems';

  let {
    item,
    grouped,
    roomId,
    permalinkThreadRootEventId,
    messageStore,
    actionOverlays,
    getOpenThreadHandler,
    activeCallId,
    onOpenCall,
    openUserMenu,
    messagePlaybackHandler,
    threadingMode,
    isSystemGroupExpanded,
    setSystemGroupExpanded,
    onRetryOlderPage
  }: {
    grouped: boolean;
    item: VirtualItem | undefined;
    roomId: string;
    permalinkThreadRootEventId: string | null;
    messageStore: MessagesStore;
    actionOverlays: MessageActionOverlayState;
    getOpenThreadHandler: (event: TimelineEventView) => OpenThreadHandler | undefined;
    activeCallId: string | null;
    onOpenCall: (() => void) | undefined;
    openUserMenu: (user: UserAvatarUserView | RoomMember, anchorRect: DOMRect | null) => void;
    messagePlaybackHandler: (key: string) => (active: boolean) => void;
    threadingMode: RoomThreadingMode;
    isSystemGroupExpanded: (events: TimelineEventView[]) => boolean;
    setSystemGroupExpanded: (events: TimelineEventView[], expanded: boolean) => void;
    onRetryOlderPage: () => void;
  } = $props();
</script>

{#if !item}
  <!-- Stale virtualizer index during data transition, skip -->
{:else if item.type === 'start-marker'}
  <div class="pt-10 pb-2 text-center text-sm text-muted">
    {m(grouped ? 'room.timeline.beginning_room' : 'room.timeline.beginning')}
  </div>
{:else if item.type === 'older-page-error'}
  <LoadRetry
    onretry={onRetryOlderPage}
    message={loadErrorMessage(messageStore.olderPageError, m('room.timeline.load_failed'))}
    autoRetry={isNetworkError(messageStore.olderPageError)}
    retrying={isLoadingOlder(messageStore)}
  />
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
      compact={!item.isFirstInGroup}
      {roomId}
      {permalinkThreadRootEventId}
      {messageStore}
      {actionOverlays}
      onOpenThread={getOpenThreadHandler(eventData)}
      {activeCallId}
      {onOpenCall}
      onOpenUser={openUserMenu}
      onPlaybackChange={messagePlaybackHandler(eventData.id)}
      {threadingMode}
    />
  {/if}
{/if}

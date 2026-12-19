<script lang="ts">
  import type { TimelineEventView } from '@chatto/client/timeline/timelineEvents';
  import type { MessagesStore, RoomMember } from '$lib/state/room';
  import type { UserAvatarUserView } from '@chatto/client/timeline/users';
  import { isMessagePostedEvent } from '@chatto/client/timeline/timelineEvents';
  import MessageEvent from '../messages/MessageEvent.svelte';
  import SystemEvent from './SystemEvent.svelte';
  import type { OpenThreadHandler } from '../thread/threadOpenOptions';
  import type { MessageActionOverlayState } from '../messages/messageActionOverlayState.svelte';
  import { RoomThreadingMode } from '@chatto/client/util/roomThreading';

  let {
    isConversation = false,
    event,
    compact = false,
    roomId,
    permalinkThreadRootEventId = null,
    messageStore = null,
    actionOverlays,
    onOpenThread,
    activeCallId = null,
    onOpenCall,
    onOpenUser,
    onPlaybackChange,
    threadingMode = RoomThreadingMode.ENABLED
  }: {
    isConversation?: boolean;
    event: TimelineEventView;
    compact?: boolean;
    roomId: string;
    permalinkThreadRootEventId?: string | null;
    messageStore?: MessagesStore | null;
    actionOverlays: MessageActionOverlayState;
    onOpenThread?: OpenThreadHandler;
    activeCallId?: string | null;
    onOpenCall?: () => void;
    onOpenUser?: (user: UserAvatarUserView | RoomMember, anchorRect: DOMRect | null) => void;
    /** Report whether any message attachment needs playback retention. */
    onPlaybackChange?: (active: boolean) => void;
    threadingMode?: RoomThreadingMode;
  } = $props();
</script>

{#if !event?.event}
  <!-- Skip unknown event types and stale virtualizer items -->
{:else if isMessagePostedEvent(event.event)}
  <MessageEvent
    {event}
    {compact}
    {roomId}
    {permalinkThreadRootEventId}
    {messageStore}
    {actionOverlays}
    {onOpenThread}
    {onOpenUser}
    {onPlaybackChange}
    {threadingMode}
  />
{:else}
  <SystemEvent {isConversation} {event} {activeCallId} {onOpenCall} {onOpenUser} />
{/if}

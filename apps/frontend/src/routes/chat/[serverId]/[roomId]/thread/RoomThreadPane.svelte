<!--
  @component
  The open thread of a room as an overlay or a side-by-side pane, with the
  posting rules and slow mode of the room. Chat and Forum room views share it,
  so an open Forum topic behaves as a chat thread (FDR-002, FDR-070).
-->
<script lang="ts">
  import type { ComponentProps } from 'svelte';
  import type { RoomData } from '$lib/hooks/useRoomData.svelte';
  import type { ThreadPanePresentation } from '$lib/state/userPreferences.svelte';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { RoomThreadingMode } from '@chatto/client/util/roomThreading';
  import type { RoomNavigationState } from '../roomNavigationState.svelte';
  import ThreadPane from './ThreadPane.svelte';

  let {
    roomId,
    threadId,
    roomData,
    roomTitle,
    isDirectMessage = false,
    canReadMessages,
    threadingMode,
    navigation,
    presentation,
    headerTitle,
    channelEcho = true,
    onClose,
    onOpenProfile
  }: {
    roomId: string;
    /** The open thread. Without it, the pane does not show. */
    threadId: string | undefined;
    /** Room metadata. `undefined` while the server projection is cold. */
    roomData: RoomData | undefined;
    /** Room name or DM label for the pane header. */
    roomTitle: string;
    isDirectMessage?: boolean;
    canReadMessages: boolean;
    threadingMode: RoomThreadingMode;
    navigation: RoomNavigationState;
    presentation: ThreadPanePresentation;
    headerTitle?: ComponentProps<typeof ThreadPane>['headerTitle'];
    /** Offer "also send to channel". A Forum room has no room timeline for echoes. */
    channelEcho?: boolean;
    onClose: () => void;
    onOpenProfile: (userId: string) => void;
  } = $props();

  const realtimeSync = $derived(useServerScope().store.realtimeSync);
  const threadingDisabled = $derived(threadingMode === RoomThreadingMode.DISABLED);
</script>

{#if threadId && (roomData || realtimeSync.isRecoveringSnapshot) && canReadMessages}
  <ThreadPane
    {roomId}
    roomName={roomTitle}
    roomFormat={roomData?.room.format}
    {isDirectMessage}
    threadRootEventId={threadId}
    {onClose}
    canPostInThread={!!roomData?.canPostInThread && !threadingDisabled}
    canAttach={!!roomData?.canAttach && !threadingDisabled}
    canEchoMessage={channelEcho &&
      !!roomData?.canEchoMessage &&
      !!roomData?.canPostMessage &&
      !threadingDisabled}
    slowModeSeconds={roomData?.room.threadSlowModeSeconds ?? roomData?.room.slowModeSeconds ?? 0}
    independentSlowMode={roomData?.room.threadSlowModeSeconds !== undefined}
    slowModeNextPostAt={roomData?.slowModeNextPostAt ?? null}
    slowModeBypassed={!!roomData?.canManageRoom || !!roomData?.canManageOthersMessage}
    highlight={roomData?.room.id === roomId ? navigation.highlightFor(roomId, threadId) : null}
    composerInput={navigation.composerInputFor(roomId, threadId)}
    {presentation}
    {threadingMode}
    {headerTitle}
    {onOpenProfile}
    onHighlightComplete={(highlight) => navigation.clearHighlight(highlight)}
    onComposerInputConsumed={(input) => navigation.clearComposerInput(input)}
  />
{/if}

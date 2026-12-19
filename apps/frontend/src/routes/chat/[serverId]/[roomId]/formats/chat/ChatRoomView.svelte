<!--
  @component
  Chat room view: the room timeline with its composer, and the open thread as
  an overlay or a side-by-side pane. Chat rooms, Call rooms, and DMs use this
  view. The room shell owns the header, the room sidebar, and navigation.
-->
<script lang="ts">
  import type { ComponentProps, Snippet } from 'svelte';
  import type { RoomPermissions } from '$lib/state/room';
  import type { RoomData } from '$lib/hooks/useRoomData.svelte';
  import type { ThreadPanePresentation } from '$lib/state/userPreferences.svelte';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { RoomThreadingMode } from '@chatto/client/util/roomThreading';
  import ConversationPane from '../../timeline/ConversationPane.svelte';
  import ThreadPane from '../../thread/ThreadPane.svelte';
  import { latestThreadRootCandidate } from '../../thread/latestThreadRoot';
  import type { ThreadOpenOptions } from '../../thread/threadOpenOptions';
  import type { RoomNavigationState } from '../../roomNavigationState.svelte';

  let {
    roomId,
    threadId,
    roomData,
    isDirectMessage,
    roomTitle,
    permissions,
    canReadMessages,
    composerCanAttach,
    navigation,
    splitThreadLayout,
    threadPanePresentation,
    hasMobileRoomSidebar,
    autoFocusComposer,
    header,
    onOpenThread,
    onCloseThread,
    onOpenCall,
    onOpenProfile
  }: {
    roomId: string;
    threadId: string | undefined;
    /** Room metadata. `undefined` while the server projection is cold. */
    roomData: RoomData | undefined;
    isDirectMessage: boolean;
    /** Room name or DM label for the thread pane header. */
    roomTitle: string;
    permissions: RoomPermissions;
    canReadMessages: boolean;
    composerCanAttach: boolean;
    navigation: RoomNavigationState;
    /** The thread pane sits beside the timeline instead of over it. */
    splitThreadLayout: boolean;
    threadPanePresentation: ThreadPanePresentation;
    /** The mobile room sidebar covers the timeline. */
    hasMobileRoomSidebar: boolean;
    /** Focus the room composer on mount when nothing else takes focus. */
    autoFocusComposer: boolean;
    /** Room header that the shell renders above the timeline. */
    header: Snippet;
    onOpenThread: (threadRootEventId: string, options?: ThreadOpenOptions) => void;
    onCloseThread: () => void;
    onOpenCall: ComponentProps<typeof ConversationPane>['onOpenCall'];
    onOpenProfile: (userId: string) => void;
  } = $props();

  const stores = useServerScope().store;
  const roomMessageStore = $derived(stores.rooms.messages(roomId));
  const realtimeSync = $derived(stores.realtimeSync);

  const threadingMode = $derived(roomData?.room.threadingMode ?? RoomThreadingMode.ENABLED);
  const threadingDisabled = $derived(threadingMode === RoomThreadingMode.DISABLED);
  const composerCanCreateThread = $derived(
    permissions.canPostMessage &&
      (threadingMode === RoomThreadingMode.REQUIRED ||
        (permissions.canPostInThread &&
          (threadingMode === RoomThreadingMode.ENABLED ||
            threadingMode === RoomThreadingMode.ENCOURAGED)))
  );
  const composerRequiresThread = $derived(
    permissions.canPostMessage && threadingMode === RoomThreadingMode.REQUIRED
  );
  /** The open thread dims the timeline and makes it inert in overlay layout. */
  const threadCoversTimeline = $derived(!!threadId && canReadMessages && !splitThreadLayout);

  function getLatestThreadRootCandidate() {
    if (!roomMessageStore.isCurrent || !permissions.canPostInThread || threadingDisabled) {
      return null;
    }
    const candidate = latestThreadRootCandidate(roomMessageStore.rootEvents, roomId);
    // The open thread already has its own composer.
    return candidate?.threadRootEventId === threadId ? null : candidate;
  }
</script>

<ConversationPane
  class={[
    'transition-opacity duration-200',
    threadCoversTimeline ? 'opacity-30' : '',
    hasMobileRoomSidebar ? 'max-lg:opacity-30' : ''
  ]}
  data-testid="room-main-pane"
  data-navigation-content
  inert={threadCoversTimeline || hasMobileRoomSidebar ? true : undefined}
  {roomId}
  messageStore={roomMessageStore}
  {threadingMode}
  {canReadMessages}
  hasLimitedMessageAccess={roomData?.hasLimitedMessageAccess ?? false}
  canPost={permissions.canPostMessage}
  canAttach={composerCanAttach}
  composer={{
    echoToConversation: isDirectMessage,
    slowModeSeconds: roomData?.room.slowModeSeconds ?? 0,
    slowModeNextPostAt: roomData?.slowModeNextPostAt ?? null,
    slowModeBypassed: permissions.canManageRoom || permissions.canManageOthersMessage,
    showCreateThread: composerCanCreateThread,
    createThreadRequired: composerRequiresThread,
    createThreadDefault: threadingMode === RoomThreadingMode.ENCOURAGED,
    threadsEncouraged: threadingMode === RoomThreadingMode.ENCOURAGED,
    getLatestThreadRootCandidate,
    onOpenLatestThread: onOpenThread,
    autoFocus: !threadId && autoFocusComposer,
    onThreadMessageSent: (threadRootEventId, event) =>
      onOpenThread(threadRootEventId, { highlightEventId: event?.id })
  }}
  highlight={roomData?.room.id === roomId ? navigation.highlightFor(roomId, null) : null}
  onHighlightComplete={(highlight) => navigation.clearHighlight(highlight)}
  {onOpenThread}
  {onOpenCall}
  {onOpenProfile}
  {header}
/>

{#if threadId && (roomData || realtimeSync.isRecoveringSnapshot) && canReadMessages}
  <ThreadPane
    isConversation={roomData?.room.isConversation}
    {roomId}
    roomName={roomTitle}
    roomFormat={roomData?.room.format}
    {isDirectMessage}
    threadRootEventId={threadId}
    onClose={onCloseThread}
    canPostInThread={!!roomData?.canPostInThread && !threadingDisabled}
    canAttach={!!roomData?.canAttach && !threadingDisabled}
    canEchoMessage={!!roomData?.canEchoMessage && !!roomData?.canPostMessage && !threadingDisabled}
    slowModeSeconds={roomData?.room.threadSlowModeSeconds ?? roomData?.room.slowModeSeconds ?? 0}
    independentSlowMode={roomData?.room.threadSlowModeSeconds !== undefined}
    slowModeNextPostAt={roomData?.slowModeNextPostAt ?? null}
    slowModeBypassed={!!roomData?.canManageRoom || !!roomData?.canManageOthersMessage}
    highlight={roomData?.room.id === roomId ? navigation.highlightFor(roomId, threadId) : null}
    composerInput={navigation.composerInputFor(roomId, threadId)}
    presentation={threadPanePresentation}
    {threadingMode}
    {onOpenProfile}
    onHighlightComplete={(highlight) => navigation.clearHighlight(highlight)}
    onComposerInputConsumed={(input) => navigation.clearComposerInput(input)}
  />
{/if}

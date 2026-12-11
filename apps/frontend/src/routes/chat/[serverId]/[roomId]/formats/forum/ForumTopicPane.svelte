<!--
@component
The open topic of a Forum room: the standard thread pane, with the topic
title as its header title and the edit action when the viewer may change the
title (FDR-070).
-->
<script lang="ts">
  import { createThreadAPI } from '@chatto/client/api/threads';
  import { isMessagePostedEvent } from '@chatto/client/timeline/timelineEvents';
  import { RoomThreadingMode } from '@chatto/client/util/roomThreading';
  import type { RoomData } from '$lib/hooks/useRoomData.svelte';
  import type { RoomPermissions } from '$lib/state/room';
  import type { ThreadPanePresentation } from '$lib/state/userPreferences.svelte';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { canEditMessage } from '../../messages/messageEventModel';
  import type { RoomNavigationState } from '../../roomNavigationState.svelte';
  import RoomThreadPane from '../../thread/RoomThreadPane.svelte';
  import ForumTopicTitleEdit from './ForumTopicTitleEdit.svelte';
  import { topicFallbackTitle } from './topicTitle';

  let {
    roomId,
    topicId,
    roomData,
    permissions,
    canReadMessages,
    navigation,
    presentation,
    onClose,
    onOpenProfile
  }: {
    roomId: string;
    /** Root event ID of the topic's thread. */
    topicId: string;
    roomData: RoomData;
    permissions: RoomPermissions;
    canReadMessages: boolean;
    navigation: RoomNavigationState;
    presentation: ThreadPanePresentation;
    onClose: () => void;
    onOpenProfile: (userId: string) => void;
  } = $props();

  const scope = useServerScope();
  const stores = scope.store;
  const root = $derived(
    stores.rooms.thread(roomId, topicId).threadEvents.find((entry) => entry.id === topicId)
  );
  const rootMessage = $derived(isMessagePostedEvent(root?.event) ? root.event : null);

  // Show a saved title until the realtime read of the root changes the title.
  // Any later read is authoritative, also when another member set it.
  let savedTitle = $state<{ topicId: string; title: string; before: string | null } | null>(null);
  const readTitle = $derived(rootMessage?.threadTitle ?? null);
  const title = $derived(
    savedTitle?.topicId === topicId && savedTitle.before === readTitle
      ? savedTitle.title
      : readTitle
  );
  // The title follows the edit rights of the opening post.
  const canEditTitle = $derived(
    title !== null &&
      !!root &&
      !!rootMessage &&
      !rootMessage.deletedAt &&
      canEditMessage({
        isAuthor: !!stores.viewerId && root.actorId === stores.viewerId,
        createdAt: root.createdAt,
        now: Date.now(),
        editWindowSeconds: stores.serverInfo.messageEditWindowSeconds,
        canManageOthersMessage: permissions.canManageOthersMessage
      })
  );

  async function saveTitle(next: string): Promise<void> {
    const savedTopicId = topicId;
    const before = readTitle;
    const result = await scope.connection
      .getAPI(createThreadAPI)
      .updateThreadTitle({ roomId, threadRootEventId: savedTopicId, title: next });
    // The realtime read can arrive first. Then the read title is current.
    if (result.title && savedTopicId === topicId && readTitle === before) {
      savedTitle = { topicId: savedTopicId, title: result.title, before };
    }
  }

  // The header shows the room name while the opening post loads, and a short
  // preview of its body for a thread without a title.
  const headerText = $derived(
    title ?? (rootMessage ? topicFallbackTitle(rootMessage.body ?? '') : roomData.room.name)
  );
</script>

<!-- A long title truncates in the header. Its full text stays in the tooltip. -->
{#snippet topicTitle()}
  <bdi dir="auto" class="block truncate" title={headerText} data-testid="forum-topic-title"
    >{headerText}</bdi
  >
{/snippet}

<!-- One editor for each topic: an open dialog and its draft end when the pane switches topics. -->
{#snippet topicTitleEdit()}
  {#if title !== null}
    {#key topicId}
      <ForumTopicTitleEdit {title} onSave={saveTitle} />
    {/key}
  {/if}
{/snippet}

<RoomThreadPane
  {roomId}
  threadId={topicId}
  {roomData}
  roomTitle={roomData.room.name}
  {canReadMessages}
  threadingMode={RoomThreadingMode.REQUIRED}
  {navigation}
  {presentation}
  headerTitle={{
    text: headerText,
    content: topicTitle,
    afterTitle: canEditTitle ? topicTitleEdit : undefined
  }}
  channelEcho={false}
  {onClose}
  {onOpenProfile}
/>

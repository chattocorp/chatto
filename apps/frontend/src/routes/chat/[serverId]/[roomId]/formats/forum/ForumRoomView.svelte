<!--
@component
The main view of a Forum room (FDR-070). It shows the topic list, one topic
at the thread URL, or the new-topic page at `[roomId]/new`.
-->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import type { RoomData } from '$lib/hooks/useRoomData.svelte';
  import { serverIdToSegment } from '$lib/navigation';
  import type { RoomPermissions } from '$lib/state/room';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import type { RoomNavigationState } from '../../roomNavigationState.svelte';
  import ForumNewTopic from './ForumNewTopic.svelte';
  import ForumTopicList from './ForumTopicList.svelte';
  import ForumTopicView from './ForumTopicView.svelte';

  let {
    roomId,
    threadId,
    newTopic,
    roomData,
    permissions,
    canReadMessages,
    composerCanAttach,
    navigation,
    hasMobileRoomSidebar,
    header,
    onOpenTopic,
    onShowTopics,
    onOpenProfile
  }: {
    roomId: string;
    /** The open topic: the root event ID of its thread. */
    threadId?: string;
    /** The route shows the new-topic page. */
    newTopic: boolean;
    roomData: RoomData;
    permissions: RoomPermissions;
    canReadMessages: boolean;
    composerCanAttach: boolean;
    navigation: RoomNavigationState;
    /** The mobile room sidebar covers the view. */
    hasMobileRoomSidebar: boolean;
    /** Room header from the shell. */
    header: Snippet;
    onOpenTopic: (topicId: string) => void;
    onShowTopics: () => void;
    onOpenProfile: (userId: string) => void;
  } = $props();

  const scope = useServerScope();
  // A topic is a root message, so starting one needs root posting rights.
  const canPost = $derived(permissions.canPostMessage);

  function openNewTopic(): void {
    void goto(
      resolve('/chat/[serverId]/[roomId]/new', {
        serverId: serverIdToSegment(scope.serverId),
        roomId
      })
    );
  }
</script>

{#if newTopic}
  <ForumNewTopic
    {roomId}
    {roomData}
    {canPost}
    canAttach={composerCanAttach && roomData.canAttach}
    {header}
    onPosted={onOpenTopic}
    {onShowTopics}
  />
{:else if threadId}
  <!-- Each topic and each room's list mounts its own view, so a view owns one topic or list. -->
  {#key threadId}
    <ForumTopicView
      {roomId}
      topicId={threadId}
      {roomData}
      {permissions}
      {canReadMessages}
      {composerCanAttach}
      {navigation}
      {hasMobileRoomSidebar}
      {header}
      {onShowTopics}
      {onOpenProfile}
    />
  {/key}
{:else}
  {#key roomId}
    <ForumTopicList {roomId} {canPost} {header} onNewTopic={openNewTopic} />
  {/key}
{/if}

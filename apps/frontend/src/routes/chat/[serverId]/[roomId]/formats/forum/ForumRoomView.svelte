<!--
@component
The main view of a Forum room (FDR-070). The main pane shows the topic list,
or the new-topic page at `[roomId]/new`. An open topic at the thread URL shows
in the thread pane beside or over the list, as a chat thread does.
-->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import type { RoomData } from '$lib/hooks/useRoomData.svelte';
  import { serverIdToSegment } from '$lib/navigation';
  import type { RoomPermissions } from '$lib/state/room';
  import type { ThreadPanePresentation } from '$lib/state/userPreferences.svelte';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import type { RoomNavigationState } from '../../roomNavigationState.svelte';
  import ForumNewTopic from './ForumNewTopic.svelte';
  import ForumTopicList from './ForumTopicList.svelte';
  import ForumTopicPane from './ForumTopicPane.svelte';

  let {
    roomId,
    threadId,
    newTopic,
    roomData,
    permissions,
    canReadMessages,
    composerCanAttach,
    navigation,
    splitThreadLayout,
    threadPanePresentation,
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
    /** The topic pane sits beside the list instead of over it. */
    splitThreadLayout: boolean;
    threadPanePresentation: ThreadPanePresentation;
    /** The mobile room sidebar covers the view. */
    hasMobileRoomSidebar: boolean;
    /** Room header from the shell. */
    header: Snippet;
    onOpenTopic: (topicId: string) => void;
    /** Show the topic list. It also closes an open topic. */
    onShowTopics: () => void;
    onOpenProfile: (userId: string) => void;
  } = $props();

  const scope = useServerScope();
  // A topic is a root message, so starting one needs root posting rights.
  const canPost = $derived(permissions.canPostMessage);
  /** The open topic dims the list and makes it inert in overlay layout. */
  const topicCoversList = $derived(!!threadId && canReadMessages && !splitThreadLayout);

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
{:else}
  <!-- Each room mounts its own list. It stays mounted while topics open and close. -->
  {#key roomId}
    <ForumTopicList
      class={[
        'transition-opacity duration-200',
        topicCoversList ? 'opacity-30' : '',
        hasMobileRoomSidebar ? 'max-lg:opacity-30' : ''
      ]}
      inert={topicCoversList || hasMobileRoomSidebar}
      {roomId}
      {canPost}
      selectedTopicId={threadId}
      {header}
      onNewTopic={openNewTopic}
    />
  {/key}
{/if}

{#if threadId}
  <ForumTopicPane
    {roomId}
    topicId={threadId}
    {roomData}
    {permissions}
    {canReadMessages}
    {navigation}
    presentation={threadPanePresentation}
    onClose={onShowTopics}
    {onOpenProfile}
  />
{/if}

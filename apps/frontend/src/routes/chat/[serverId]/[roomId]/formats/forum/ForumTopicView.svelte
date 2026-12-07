<!--
@component
The topic page of a Forum room at the thread URL: the topic's posts as
classic post cards, oldest first, read from the top like a document. The
reply composer follows the last post.
The opening post shows the large title, which the viewer can change when
allowed. The page opens at the opening post on the first visit and at the
first unread reply later (FDR-070).
-->
<script lang="ts">
  import { HeaderIconButton } from '$lib/ui';
  import { Button } from '$lib/ui/form';
  import type { Snippet } from 'svelte';
  import { untrack } from 'svelte';
  import { createThreadAPI } from '@chatto/client/api/threads';
  import { isMessagePostedEvent } from '@chatto/client/timeline/timelineEvents';
  import { RoomThreadingMode } from '@chatto/client/util/roomThreading';
  import type { RoomData } from '$lib/hooks/useRoomData.svelte';
  import { m } from '$lib/i18n/messages';
  import type { RoomPermissions } from '$lib/state/room';
  import { serverUi } from '$lib/state/server/serverUi';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import ConversationPane from '../../timeline/ConversationPane.svelte';
  import { ThreadFollowState } from '../../thread/threadFollowState.svelte';
  import { canEditMessage } from '../../messages/messageEventModel';
  import { providePostCards } from '../../messages/postCards';
  import type { RoomNavigationState } from '../../roomNavigationState.svelte';
  import ForumTopicTitle from './ForumTopicTitle.svelte';

  let {
    roomId,
    topicId,
    roomData,
    permissions,
    canReadMessages,
    composerCanAttach,
    navigation,
    hasMobileRoomSidebar,
    header: roomHeader,
    onShowTopics,
    onOpenProfile
  }: {
    roomId: string;
    /** Root event ID of the topic's thread. */
    topicId: string;
    roomData: RoomData;
    permissions: RoomPermissions;
    canReadMessages: boolean;
    composerCanAttach: boolean;
    navigation: RoomNavigationState;
    /** The mobile room sidebar covers the page. */
    hasMobileRoomSidebar: boolean;
    /** Room header from the shell. */
    header: Snippet;
    onShowTopics: () => void;
    onOpenProfile: (userId: string) => void;
  } = $props();

  const scope = useServerScope();
  const stores = scope.store;
  const store = $derived(stores.rooms.thread(roomId, topicId));

  $effect(() => {
    if (!stores.currentUser.user) return;
    return serverUi(stores).readViews.register({ roomId, threadRootId: topicId });
  });

  // Restore on entry. Departure cancels late jumps for a hidden topic.
  $effect(() => {
    const mountedStore = store;
    untrack(() => void mountedStore.restoreLatestWindow());
    return () => mountedStore.cancelPendingHistoricalJump();
  });

  const root = $derived(store.threadEvents.find((entry) => entry.id === topicId));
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
    const target = topicId;
    const before = readTitle;
    const result = await scope.connection
      .getAPI(createThreadAPI)
      .updateThreadTitle({ roomId, threadRootEventId: target, title: next });
    // The realtime read can arrive first. Then the read title is current.
    if (target === topicId && result.title && readTitle === before) {
      savedTitle = { topicId: target, title: result.title, before };
    }
  }

  providePostCards(() => ({ rootEventId: topicId, heading: topicHeading }));

  const canPost = $derived(
    rootMessage?.canReplyInThread ?? (roomData.canPostInThread && permissions.canPostInThread)
  );

  const threadFollow = new ThreadFollowState({
    getConnection: () => scope.connection,
    getSnapshot: () => ({
      roomId,
      threadRootEventId: topicId,
      following:
        !store.isInitialLoading && rootMessage
          ? (rootMessage.viewerIsFollowingThread ?? false)
          : null
    })
  });
</script>

{#snippet topicHeading()}
  <ForumTopicTitle {title} canEdit={canEditTitle} onSave={saveTitle} />
{/snippet}

{#key topicId}
  <ConversationPane
    class={['transition-opacity duration-200', hasMobileRoomSidebar ? 'max-lg:opacity-30' : '']}
    inert={hasMobileRoomSidebar ? true : undefined}
    data-testid="forum-topic-page"
    data-navigation-content
    {roomId}
    threadRootEventId={topicId}
    messageStore={store}
    threadingMode={RoomThreadingMode.REQUIRED}
    {canReadMessages}
    {canPost}
    canAttach={composerCanAttach && roomData.canAttach}
    openPosition="firstUnread"
    layout="page"
    composer={{
      echoToConversation: false,
      variant: 'post',
      submitLabel: m('room.forum.post_reply'),
      placeholder: m('room.forum.reply_placeholder'),
      slowModeSeconds: roomData.room.threadSlowModeSeconds ?? roomData.room.slowModeSeconds,
      slowModeNextPostAt:
        roomData.room.threadSlowModeSeconds !== undefined
          ? (store.threadSlowModeNextPostAt ?? null)
          : roomData.slowModeNextPostAt,
      slowModeBypassed: roomData.canManageRoom || roomData.canManageOthersMessage,
      showAlsoSendToChannel: false,
      onEscape: onShowTopics
    }}
    highlight={navigation.highlightFor(roomId, topicId)}
    onHighlightComplete={(highlight) => navigation.clearHighlight(highlight)}
    composerInput={navigation.composerInputFor(roomId, topicId)}
    onComposerInputConsumed={(input) => navigation.clearComposerInput(input)}
    {onOpenProfile}
  >
    {#snippet header()}
      {@render roomHeader()}
      <div class="flex items-center justify-between gap-2 px-4 py-2">
        <Button size="sm" variant="ghost" onclick={onShowTopics}>
          <span class="iconify icon-[uil--arrow-left] rtl:-scale-x-100" aria-hidden="true"></span>
          {m('room.forum.back_to_topics')}
        </Button>
        <HeaderIconButton
          icon={threadFollow.following ? 'icon-[uil--bell]' : 'icon-[uil--bell-slash]'}
          label={threadFollow.following ? m('room.thread.unfollow') : m('room.thread.follow')}
          onclick={() => void threadFollow.toggle()}
          disabled={threadFollow.pending}
        />
      </div>
    {/snippet}
  </ConversationPane>
{/key}

<!--
@component
The topic page of a Forum room at the thread URL: the topic's posts as flat
forum posts in a reading column at the start of the pane, oldest first, read from the top like
a document. The reply composer follows the last post.
The topic title is the title of the room header, with its edit action when
the viewer may change it. The topic summary follows the opening post. The page opens at the opening post
on the first visit and at the first unread reply later (FDR-070).
-->
<script lang="ts">
  import { HeaderIconButton } from '$lib/ui';
  import type { Snippet } from 'svelte';
  import { untrack } from 'svelte';
  import type { Attachment } from 'svelte/attachments';
  import { createThreadAPI } from '@chatto/client/api/threads';
  import { isMessagePostedEvent } from '@chatto/client/timeline/timelineEvents';
  import { RoomThreadingMode } from '@chatto/client/util/roomThreading';
  import type { RoomData } from '$lib/hooks/useRoomData.svelte';
  import { m } from '$lib/i18n/messages';
  import { getLocale } from '$lib/i18n/runtime';
  import { timeFormatSettingsFor } from '$lib/utils/formatTime';
  import type { RoomPermissions } from '$lib/state/room';
  import { serverUi } from '$lib/state/server/serverUi';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import ConversationPane from '../../timeline/ConversationPane.svelte';
  import { ThreadFollowState } from '../../thread/threadFollowState.svelte';
  import { canEditMessage } from '../../messages/messageEventModel';
  import { provideForumPosts } from '../../messages/forumPosts';
  import type { RoomNavigationState } from '../../roomNavigationState.svelte';
  import ForumTopicSummary from './ForumTopicSummary.svelte';
  import ForumTopicTitleEdit from './ForumTopicTitleEdit.svelte';
  import { useRoomHeaderView } from '../../roomHeaderView.svelte';
  import { topicFallbackTitle } from './topicTitle';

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

  // The topic page is a visible reading surface while it shows and the
  // viewer is signed in.
  const registerReadView: Attachment = () => {
    if (!stores.currentUser.user) return;
    return serverUi(stores).readViews.register({ roomId, threadRootId: topicId });
  };

  // The topic page element is the lifetime of the topic's window: entry
  // restores the latest window of a retained store that a jump left on older
  // events, and departure cancels late jumps for a hidden topic. URL entry,
  // links, and history all show the page, so no single handler owns entry.
  // The room window has the same lifetime (RoomWindowLifecycle).
  const restoreTopicWindow: Attachment = () => {
    const mountedStore = store;
    // The restore is a command. The store state that it reads must not run
    // the attachment again: that would cancel the jump to the open position.
    untrack(() => void mountedStore.restoreLatestWindow());
    return () => mountedStore.cancelPendingHistoricalJump();
  };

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

  const timeSettings = $derived(timeFormatSettingsFor(stores.currentUser.user?.settings));
  const locale = $derived(getLocale());

  provideForumPosts(() => ({ rootEventId: topicId, summary: topicSummary }));

  // The header shows the room name while the opening post loads, and a short
  // preview of its body for a thread without a title.
  const headerTitle = $derived(
    title ?? (rootMessage ? topicFallbackTitle(rootMessage.body ?? '') : roomData.room.name)
  );
  useRoomHeaderView(() => ({
    threadId: topicId,
    title: headerTitle,
    titleContent: topicHeaderTitle,
    afterTitle: canEditTitle && title !== null ? topicTitleEdit : undefined,
    actions: topicActions
  }));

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

<!-- The topic's actions sit in the room header, before the room actions. -->
{#snippet topicActions()}
  <HeaderIconButton
    icon={threadFollow.following ? 'icon-[uil--bell]' : 'icon-[uil--bell-slash]'}
    label={threadFollow.following ? m('room.thread.unfollow') : m('room.thread.follow')}
    onclick={() => void threadFollow.toggle()}
    disabled={threadFollow.pending}
  />
{/snippet}

<!-- A long title truncates in the header. Its full text stays in the tooltip and the heading. -->
{#snippet topicHeaderTitle()}
  <bdi dir="auto" class="block truncate" title={headerTitle} data-testid="forum-topic-title"
    >{headerTitle}</bdi
  >
{/snippet}

{#snippet topicTitleEdit()}
  {#if title !== null}
    <ForumTopicTitleEdit {title} onSave={saveTitle} />
  {/if}
{/snippet}

{#snippet topicSummary()}
  {#if root && rootMessage}
    <ForumTopicSummary
      createdAt={root.createdAt}
      lastReplyAt={rootMessage.lastReplyAt ?? null}
      replyCount={rootMessage.replyCount}
      author={root.actor && !root.actor.deleted ? root.actor : null}
      threadParticipants={rootMessage.threadParticipants}
      {timeSettings}
      {locale}
    />
  {/if}
{/snippet}

{#key topicId}
  <ConversationPane
    class={['transition-opacity duration-200', hasMobileRoomSidebar ? 'max-lg:opacity-30' : '']}
    inert={hasMobileRoomSidebar ? true : undefined}
    data-testid="forum-topic-page"
    data-navigation-content
    {@attach registerReadView}
    {@attach restoreTopicWindow}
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
    {/snippet}
  </ConversationPane>
{/key}

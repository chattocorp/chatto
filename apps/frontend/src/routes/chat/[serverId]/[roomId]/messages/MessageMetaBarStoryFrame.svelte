<script lang="ts">
  import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
  import MessageMetaBar from './MessageMetaBar.svelte';
  import { ServerConnection } from '@chatto/client/server/serverConnection';
  import { provideServerScope } from '$lib/state/servers/scope.svelte';
  import type { ServerStateStore } from '@chatto/client/server/store';
  import { provideUserProfiles } from '$lib/state/userProfiles.svelte';
  import type { ReactionSummaryView } from '@chatto/client/timeline/reactions';
  import type { UserAvatarUserView } from '@chatto/client/timeline/users';
  import type { MessageActionModel } from './messageActionModel';
  type Variant =
    | 'reactions'
    | 'replies-and-reactions'
    | 'unread-followed-thread'
    | 'thread-echo'
    | 'edited-thread-echo'
    | 'edited-only'
    | 'echoed-to-channel'
    | 'edited-and-echoed-to-channel'
    | 'read-only-reactions'
    | 'short-reaction-popover'
    | 'high-count-reaction-popover';

  let {
    variant,
    highlighted = false,
    animateHighlight = false
  }: {
    variant: Variant;
    highlighted?: boolean;
    /** Plays the app's highlight animation when the story mounts. */
    animateHighlight?: boolean;
  } = $props();

  const storyConnection = new ServerConnection({
    serverUrl: 'http://localhost:5173',
    token: null,
    serverId: 'storybook'
  });
  storyConnection.setRealtimeConnectionStatus('connected');
  provideServerScope({
    serverId: 'storybook',
    connection: storyConnection,
    store: {} as ServerStateStore,
    isCurrent: () => true
  });
  provideUserProfiles();

  const roomId = 'room-design';
  const serverId = 'storybook';
  const threadRootEventId = 'evt-root';

  const alice: UserAvatarUserView = {
    id: 'user-alice',
    login: 'alice',
    displayName: 'Alice',
    deleted: false,
    avatarUrl: null,
    presenceStatus: PresenceStatus.ONLINE
  };
  const jordan: UserAvatarUserView = {
    id: 'user-jordan',
    login: 'jordan',
    displayName: 'Jordan',
    deleted: false,
    avatarUrl: null,
    presenceStatus: PresenceStatus.AWAY
  };
  const mika: UserAvatarUserView = {
    id: 'user-mika',
    login: 'mika',
    displayName: 'Mika',
    deleted: false,
    avatarUrl: null,
    presenceStatus: PresenceStatus.OFFLINE
  };

  const reactions: ReactionSummaryView[] = [
    {
      emoji: 'joy',
      count: 1,
      hasReacted: true,
      users: [{ id: 'user-current', displayName: 'You' }]
    },
    {
      emoji: 'thumbsup',
      count: 4,
      hasReacted: false,
      users: [
        { id: 'user-alice', displayName: 'Alice' },
        { id: 'user-jordan', displayName: 'Jordan' },
        { id: 'user-mika', displayName: 'Mika' },
        { id: 'user-lee', displayName: 'Lee' }
      ]
    }
  ];
  const shortReaction: ReactionSummaryView = {
    emoji: 'thumbsup',
    count: 2,
    hasReacted: false,
    users: [
      { id: 'alice', displayName: 'Alice' },
      { id: 'bot', displayName: 'ChattoBot', isBot: true }
    ]
  };
  const highCountReaction: ReactionSummaryView = {
    emoji: 'heart',
    count: 72,
    hasReacted: false,
    users: [
      { id: 'azerbaijan', displayName: 'Azerbaijan' },
      { id: 'german-noob', displayName: 'German_Noob_With_An_Absurdly_Long_Name' },
      { id: '2tap2b', displayName: '2tap2b' },
      { id: 'muchtin', displayName: 'muchtin' },
      { id: 'patry', displayName: 'patry' }
    ]
  };

  function noop() {}
  async function noopAsync() {}
  const action: MessageActionModel = {
    serverId: 'storybook',
    messageBody: '',
    canReact: true,
    canEdit: false,
    canDelete: false,
    canPin: false,
    isPinned: false,
    replyInRoomLabel: 'Reply',
    replyThreadLabel: 'Reply in thread',
    hasReacted: () => false,
    toggleReaction: noopAsync,
    edit: noop,
    copyText: noopAsync,
    copyLink: noopAsync,
    delete: noop,
    togglePin: noopAsync
  };
  const readOnlyAction: MessageActionModel = { ...action, canReact: false };
</script>

<div
  class={[
    'group/badges inline-flex rounded-md bg-background p-4 text-text',
    (highlighted || animateHighlight) && 'highlight-flash'
  ]}
  style:animation-play-state={highlighted ? 'paused' : undefined}
>
  {#if variant === 'reactions'}
    <MessageMetaBar
      {roomId}
      {serverId}
      {threadRootEventId}
      {reactions}
      {action}
      onOpenEmojiPicker={noop}
    />
  {:else if variant === 'replies-and-reactions'}
    <MessageMetaBar
      {roomId}
      {serverId}
      {threadRootEventId}
      {reactions}
      {action}
      replyCount={2}
      threadParticipants={[alice, jordan, mika]}
      isFollowingThread
      onToggleThreadFollow={noop}
      onOpenThread={noop}
      onOpenEmojiPicker={noop}
    />
  {:else if variant === 'unread-followed-thread'}
    <MessageMetaBar
      {roomId}
      {serverId}
      {threadRootEventId}
      reactions={[]}
      {action}
      replyCount={5}
      threadParticipants={[alice, jordan, mika]}
      hasThreadNotification
      isFollowingThread
      onToggleThreadFollow={noop}
      onOpenThread={noop}
      onOpenEmojiPicker={noop}
    />
  {:else if variant === 'edited-only'}
    <MessageMetaBar {roomId} {serverId} reactions={[]} edited />
  {:else if variant === 'echoed-to-channel' || variant === 'edited-and-echoed-to-channel'}
    <MessageMetaBar
      {roomId}
      {serverId}
      reactions={variant === 'echoed-to-channel' ? [] : reactions}
      {action}
      edited={variant === 'edited-and-echoed-to-channel'}
      channelEchoEventId="evt-channel-echo"
    />
  {:else if variant === 'thread-echo' || variant === 'edited-thread-echo'}
    <MessageMetaBar
      {roomId}
      {serverId}
      {threadRootEventId}
      reactions={reactions.slice(0, 1)}
      {action}
      isEchoEvent
      edited={variant === 'edited-thread-echo'}
      onOpenThread={noop}
      onOpenEmojiPicker={noop}
    />
  {:else if variant === 'read-only-reactions'}
    <MessageMetaBar {roomId} {serverId} {threadRootEventId} {reactions} action={readOnlyAction} />
  {:else if variant === 'short-reaction-popover'}
    <MessageMetaBar
      {roomId}
      {serverId}
      {threadRootEventId}
      reactions={[shortReaction]}
      action={readOnlyAction}
    />
  {:else}
    <MessageMetaBar
      {roomId}
      {serverId}
      {threadRootEventId}
      reactions={[highCountReaction]}
      action={readOnlyAction}
    />
  {/if}
</div>

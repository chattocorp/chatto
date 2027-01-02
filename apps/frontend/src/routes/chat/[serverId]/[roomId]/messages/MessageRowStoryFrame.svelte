<script lang="ts">
  import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
  import MessageMetaBar from './MessageMetaBar.svelte';
  import MessageAttachments from './MessageAttachments.svelte';
  import videoFixture from '../../../../../../e2e/fixtures/test-video.mp4?inline';
  import { VideoProcessingStatus } from '@chatto/client/timeline/messageAttachments';
  import MessageView from '$lib/components/messages/MessageView.svelte';
  import { ServerConnection } from '@chatto/client/server/serverConnection';
  import { provideServerScope } from '$lib/state/servers/scope.svelte';
  import type { ServerStateStore } from '@chatto/client/server/store';
  import { provideUserProfiles } from '$lib/state/userProfiles.svelte';
  import type { ReactionSummaryView } from '@chatto/client/timeline/reactions';
  import type { UserAvatarUserView } from '@chatto/client/timeline/users';
  import type { MessageActionModel } from './messageActionModel';
  import MessageReplyAttribution from './MessageReplyAttribution.svelte';
  import type { MessageReplyPreview } from './messageEventModel';
  type Variant =
    | 'plain'
    | 'mobile-video'
    | 'with-meta-bar'
    | 'footer-comparison'
    | 'compact-grouped'
    | 'search-result'
    | 'deleted'
    | 'thread-echo';

  let { variant }: { variant: Variant } = $props();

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

  const threadParticipants: UserAvatarUserView[] = [
    {
      id: 'user-alice',
      login: 'alice',
      displayName: 'Alice',
      deleted: false,
      avatarUrl: null,
      presenceStatus: PresenceStatus.ONLINE
    },
    {
      id: 'user-jordan',
      login: 'jordan',
      displayName: 'Jordan',
      deleted: false,
      avatarUrl: null,
      presenceStatus: PresenceStatus.AWAY
    }
  ];
  const alice = threadParticipants[0];
  const bea: UserAvatarUserView = {
    id: 'user-bea',
    login: 'bea',
    displayName: 'Bea',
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
      emoji: 'wave',
      count: 2,
      hasReacted: false,
      users: [
        { id: 'user-alice', displayName: 'Alice' },
        { id: 'user-jordan', displayName: 'Jordan' }
      ]
    }
  ];

  /** The thread root that the echo and the reply below point to. */
  const threadRootPreview: MessageReplyPreview = {
    name: 'Bea',
    body: 'Should we only report highlight features in this channel?',
    attachmentSummary: null,
    actor: bea,
    deleted: false
  };

  function noop() {}
  async function noopAsync() {}
  const action: MessageActionModel = {
    serverId: 'storybook',
    messageBody: 'Hello!',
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
</script>

{#snippet metaBar(replyCount = 2)}
  <MessageMetaBar
    {roomId}
    {serverId}
    {threadRootEventId}
    {reactions}
    {action}
    {replyCount}
    {threadParticipants}
    isFollowingThread
    onToggleThreadFollow={noop}
    onOpenThread={noop}
    onOpenEmojiPicker={noop}
  />
{/snippet}

<div class="min-h-screen bg-background p-10 text-text">
  <div
    class="max-w-2xl {variant === 'footer-comparison' ? 'space-y-3' : ''} {variant ===
    'compact-grouped'
      ? 'space-y-0.5'
      : ''}"
  >
    {#if variant === 'mobile-video'}
      <div class="w-80 max-w-full">
        <MessageView
          eventId="evt-video"
          actor={alice}
          displayName="Alice"
          body="A video attachment"
        >
          {#snippet afterBody()}
            <MessageAttachments
              serverId="storybook"
              {roomId}
              eventId="evt-video"
              attachments={[
                {
                  id: 'video',
                  filename: 'A long video filename that must stay inside the mobile message.mp4',
                  contentType: 'video/mp4',
                  width: 1280,
                  height: 720,
                  videoProcessing: {
                    status: VideoProcessingStatus.Completed,
                    sourceAvailable: true,
                    width: 1280,
                    height: 720,
                    variants: [
                      {
                        quality: '720p',
                        width: 1280,
                        height: 720,
                        size: 1024,
                        assetUrl: {
                          url: new URL(videoFixture, window.location.href).href,
                          expiresAt: '2099-01-01T00:00:00Z'
                        }
                      }
                    ]
                  }
                }
              ]}
            />
          {/snippet}
        </MessageView>
      </div>
    {:else if variant === 'plain'}
      <MessageView
        eventId="evt-plain"
        actor={alice}
        displayName="Alice"
        body="Hello!"
        rowClass="bg-surface"
      >
        {#snippet headerMeta()}<span class="text-xs text-muted">10:23</span>{/snippet}
      </MessageView>
    {:else if variant === 'thread-echo'}
      <div class="space-y-4">
        <MessageView
          eventId="evt-thread-echo"
          actor={alice}
          displayName="Alice"
          body="I've made this change. Now only specific highlight features will be reported here."
          avatarOffset
        >
          {#snippet prelude()}
            <MessageReplyAttribution preview={threadRootPreview} kind="thread" onJump={noop} />
          {/snippet}
          {#snippet headerMeta()}<span class="text-xs text-muted">07:06</span>{/snippet}
        </MessageView>
        <MessageView
          eventId="evt-thread-echo-reply"
          actor={alice}
          displayName="Alice"
          body="Yes, this echoed reply answers the root directly."
          avatarOffset
        >
          {#snippet prelude()}
            <MessageReplyAttribution preview={threadRootPreview} onJump={noop} />
          {/snippet}
          {#snippet headerMeta()}<span class="text-xs text-muted">07:07</span>{/snippet}
        </MessageView>
      </div>
    {:else if variant === 'with-meta-bar'}
      <MessageView
        eventId="evt-with-meta"
        actor={alice}
        displayName="Alice"
        body="Hello!"
        rowClass="bg-surface"
        hasFooter
      >
        {#snippet headerMeta()}<span class="text-xs text-muted">10:23</span>{/snippet}
        {#snippet afterBody()}{@render metaBar(2)}{/snippet}
      </MessageView>
    {:else if variant === 'footer-comparison'}
      <MessageView
        eventId="evt-no-footer"
        actor={alice}
        displayName="Alice"
        body="No footer: the hover shell keeps the default row padding."
        rowClass="bg-surface"
      >
        {#snippet headerMeta()}<span class="text-xs text-muted">10:23</span>{/snippet}
      </MessageView>

      <MessageView
        eventId="evt-footer"
        actor={bea}
        displayName="Bea"
        body="With footer: the hover shell uses the footer row padding primitive."
        rowClass="bg-surface"
        hasFooter
      >
        {#snippet headerMeta()}<span class="text-xs text-muted">10:24</span>{/snippet}
        {#snippet afterBody()}{@render metaBar(1)}{/snippet}
      </MessageView>
    {:else if variant === 'compact-grouped'}
      <MessageView
        eventId="evt-group-root"
        actor={alice}
        displayName="Alice"
        body="First message in a short burst."
      >
        {#snippet headerMeta()}<span class="text-xs text-muted">10:23</span>{/snippet}
      </MessageView>

      <MessageView
        eventId="evt-grouped"
        actor={alice}
        displayName="Alice"
        body="Grouped follow-up with reactions."
        rowClass="bg-surface"
        compact
        hasFooter
      >
        {#snippet compactLeading()}<span class="text-xs text-muted">10:24</span>{/snippet}
        {#snippet afterBody()}{@render metaBar(0)}{/snippet}
      </MessageView>
    {:else if variant === 'search-result'}
      <MessageView
        eventId="evt-search"
        actor={alice}
        displayName="Alice"
        body="I found the deployment notes in **Operations** — the checklist is still current."
      >
        {#snippet headerMeta()}
          <span class="inline-flex items-center gap-1 text-xs text-muted">
            <span aria-hidden="true">#</span>
            <span>operations</span>
          </span>
          <span class="text-xs text-muted" aria-hidden="true">·</span>
          <span class="text-xs text-muted">22 July 2026 at 11:42</span>
        {/snippet}
        {#snippet afterBody()}
          <span class="inline-flex items-center gap-1 text-sm text-muted">
            <span class="iconify icon-[uil--paperclip]" aria-hidden="true"></span>
            2 attachments
          </span>
        {/snippet}
      </MessageView>
    {:else}
      <MessageView
        eventId="evt-deleted"
        actor={null}
        displayName="Deleted User"
        deleted
        rowClass="bg-surface"
      >
        {#snippet headerMeta()}<span class="text-xs text-muted">10:25</span>{/snippet}
      </MessageView>
    {/if}
  </div>
</div>

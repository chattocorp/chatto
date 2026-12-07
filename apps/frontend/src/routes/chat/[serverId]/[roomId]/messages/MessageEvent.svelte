<script lang="ts">
  import { CompactActionButton, Pill } from '$lib/ui';
  import { provideLinkPreview } from '$lib/components/messages/linkPreviewContext';
  import { conversationPath } from '$lib/navigation/conversationPath';
  import { untrack } from 'svelte';
  import { serverUi } from '$lib/state/server/serverUi';
  import MessageView from '$lib/components/messages/MessageView.svelte';
  import LinkPreviewCard from '$lib/components/LinkPreviewCard.svelte';
  import type { TimelineEventView } from '@chatto/client/timeline/timelineEvents';
  import {
    getRoomMentionMembers,
    getRoomMembersStore,
    getMentionRoles,
    getComposerContext,
    type MessagesStore,
    type RoomMember,
    type QuoteInsertionContent
  } from '$lib/state/room';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import type { UserAvatarUserView } from '@chatto/client/timeline/users';

  const serverScope = useServerScope();
  const stores = serverScope.store;
  const activeCallRooms = $derived(serverUi(stores).activeCallRooms);
  import { getLiveDisplayName } from '$lib/state/userProfiles.svelte';
  import MessageHoverBar from './MessageHoverBar.svelte';
  import MessageAttachments from './MessageAttachments.svelte';
  import MessageMetaBar from './MessageMetaBar.svelte';
  import { prefersTouchActions, supportsHoverActions } from '$lib/utils/inputCapabilities';
  import {
    formatMessageTime,
    formatPostDateTime,
    timeFormatSettingsFor
  } from '$lib/utils/formatTime';
  import { getLocale } from '$lib/i18n/runtime';
  import { copyMessageLinkToClipboard } from '$lib/copyChatLink';
  import LazyMessagePreviewCard from '$lib/components/LazyMessagePreviewCard.svelte';
  import { shouldHighlightCurrentUserMention } from './messageMentionHighlight';
  import { selectedQuoteTextForMessageBody } from './selectedReplyQuote';
  import type { OpenThreadHandler } from '../thread/threadOpenOptions';
  import { m } from '$lib/i18n/messages';
  import MessageReplyAttribution from './MessageReplyAttribution.svelte';
  import { forumPostRole, useForumPosts } from './forumPosts';
  import type {
    MessageActionOverlay,
    MessageActionOverlayState
  } from './messageActionOverlayState.svelte';
  import { MessageActionTarget } from './messageActionTarget.svelte';
  import { messageArtifactOwner } from '$lib/state/messageArtifacts';
  import { MessageLongPressGesture } from './messageLongPress.svelte';
  import {
    buildMessageReplyPreview,
    embeddedMessageLinks,
    isDeletedMessage
  } from './messageEventModel';
  import { ThreadFollowState } from '../thread/threadFollowState.svelte';
  import { RoomThreadingMode } from '@chatto/client/util/roomThreading';

  let {
    event,
    compact = false,
    roomId,
    permalinkThreadRootEventId = null,
    messageStore = null,
    actionOverlays,
    onOpenThread,
    onOpenUser,
    onPlaybackChange,
    threadingMode = RoomThreadingMode.ENABLED
  }: {
    event: TimelineEventView;
    compact?: boolean;
    roomId: string;
    permalinkThreadRootEventId?: string | null;
    messageStore?: MessagesStore | null;
    /** The timeline's message action overlays. The row requests overlays from it. */
    actionOverlays: MessageActionOverlayState;
    onOpenThread?: OpenThreadHandler;
    onOpenUser?: (user: UserAvatarUserView | RoomMember, anchorRect: DOMRect | null) => void;
    /** Report whether any message attachment needs playback retention. */
    onPlaybackChange?: (active: boolean) => void;
    threadingMode?: RoomThreadingMode;
  } = $props();

  const connection = () => serverScope.connection;
  const activeServerId = serverScope.serverId;
  const currentUser = $derived({ user: stores.viewerUser });
  const composerContext = getComposerContext();
  const jumpState = composerContext.jumpState;
  const userSettings = $derived(timeFormatSettingsFor(currentUser.user?.settings));
  const activeLocale = $derived(getLocale());
  const prefersTouch = prefersTouchActions();
  const canUseHoverActions = supportsHoverActions();
  // Wrap in $derived to ensure reactivity when the member list changes
  const members = $derived(getRoomMentionMembers());
  const mentionStore = $derived(getRoomMembersStore());
  const mentionRoleHandles = $derived(
    getMentionRoles()
      .filter((role) => role.pingable && role.name !== 'everyone')
      .map((role) => role.name)
  );

  // Topic pages of Forum rooms show messages as flat forum posts.
  const forumPosts = useForumPosts();
  const forumPost = $derived(forumPosts());
  const authorRole = $derived(
    forumPost && event.actorId
      ? forumPostRole(stores.projection.users.get(event.actorId)?.roles, getMentionRoles())
      : null
  );

  const target = new MessageActionTarget(() => ({
    event,
    roomId,
    permalinkThreadRootEventId,
    messageStore,
    onOpenThread,
    threadingMode,
    takeReplyQuote: takeSelectedReplyQuote
  }));
  const authorLoading = $derived(!target.actor && event?.actorResolution === 'loading');
  const actorCallPresence = $derived(
    target.actor ? activeCallRooms.getParticipantCallPresence(roomId, target.actor.id) : null
  );

  let messageBodySelectionRoot = $state<HTMLElement>();
  let selectedReplyQuoteSnapshot = $state<QuoteInsertionContent | null>(null);
  // Keep the exact selection before a pointer press or menu focus collapses it.
  let selectedTextSnapshot: string | null = null;

  // The timeline renders this message's overlays outside the row; see MessageActionOverlays.
  const actionOverlayKind = $derived(actionOverlays.kindFor(event.id));
  const actionMenuOpen = $derived(actionOverlayKind === 'menu' || actionOverlayKind === 'sheet');
  const longPress = new MessageLongPressGesture(() => openActionOverlay({ kind: 'sheet' }));
  $effect(() => () => longPress.dispose());

  // Clear the reply quote and its selection when this message's overlay closes.
  let hadOpenActionOverlay = false;
  $effect(() => {
    const open = actionOverlayKind !== null;
    if (hadOpenActionOverlay && !open) untrack(discardSelectedReplyQuote);
    hadOpenActionOverlay = open;
  });

  function openActionOverlay(
    overlay: MessageActionOverlay,
    pointer: { linkUrl?: string | null; imageUrl?: string | null } = {}
  ) {
    actionOverlays.open(event.id, overlay, {
      ...pointer,
      replyQuote: selectedReplyQuoteSnapshot ?? getSelectedReplyQuote(),
      // A live selection takes priority, including one outside this message. The snapshot
      // is needed only after a pointer press collapses the selection.
      selectedText: window.getSelection()?.isCollapsed
        ? selectedTextSnapshot
        : getSelectedMessageText()
    });
    selectedReplyQuoteSnapshot = null;
    selectedTextSnapshot = null;
  }

  // Touch handlers for mobile
  function handleTouchStart(event: TouchEvent | MouseEvent) {
    // Link previews and top-layer surfaces own their gestures even though
    // their DOM remains inside this message row. Compatibility mouse events
    // after a touch release can target the newly opened sheet.
    if (
      event.target instanceof Element &&
      event.target.closest('[data-link-preview-trigger], dialog, [popover]')
    )
      return;
    if (actionOverlayKind === 'sheet') return;
    longPress.start();
  }

  function handleTouchEnd() {
    longPress.finish();
  }

  function handleTouchMove() {
    // Cancel long-press if user moves finger (scrolling)
    longPress.cancel();
  }

  // Mouse fallback for pure touch-primary devices. Hybrid devices with a hover-capable
  // pointer use the normal hover toolbar instead.
  function handleMouseDown(e: MouseEvent) {
    // Capture selected quote text before a right-click can collapse the browser selection.
    if (e.button === 2) {
      selectedReplyQuoteSnapshot ??= getSelectedReplyQuote();
      selectedTextSnapshot = getSelectedMessageText();
      return;
    }
    if (!prefersTouch || canUseHoverActions) return;
    // Only handle left mouse button
    if (e.button !== 0) return;
    handleTouchStart(e);
  }

  function handleMouseUp(event: MouseEvent) {
    if (event.button !== 0) return;
    if (prefersTouch && !canUseHoverActions) {
      longPress.finish();
    }
    if (!(event.target instanceof Element && event.target.closest('[role="toolbar"]'))) {
      selectedReplyQuoteSnapshot = getSelectedReplyQuote();
      selectedTextSnapshot = getSelectedMessageText();
    }
  }

  function handleMouseLeave() {
    if (prefersTouch && !canUseHoverActions) {
      longPress.cancel();
    }
    if (!actionMenuOpen) {
      selectedReplyQuoteSnapshot = null;
      selectedTextSnapshot = null;
    }
  }

  // Open context menu from the toolbar's "more actions" button,
  // positioned to cover the toolbar exactly.
  function openMenuFromToolbar(e: MouseEvent) {
    const button = e.currentTarget as HTMLElement;
    const toolbar = button.closest('[role="toolbar"]') as HTMLElement | null;
    const rect = toolbar?.getBoundingClientRect() ?? button.getBoundingClientRect();
    openActionOverlay({
      kind: 'menu',
      position: { x: rect.right, y: rect.top, alignRight: true }
    });
  }

  function openEmojiPickerAt(position: { x: number; y: number }) {
    openActionOverlay({ kind: 'emoji', position, presentation: 'auto' });
  }

  function openMenuFromMessage(e: MouseEvent) {
    if (e.shiftKey) return;
    e.preventDefault();
    // A long-press contextmenu can land inside the preview that just opened.
    // Its DOM is still in this row, but the overlay owns this interaction.
    if (e.target instanceof Element && e.target.closest('dialog, [popover]')) return;
    // Browsers may synthesize this event during a touch long press, including
    // on hybrid devices; that gesture already owns the action sheet.
    if (longPress.pending || actionOverlayKind === 'sheet') return;
    const mention =
      e.target instanceof Element ? e.target.closest<HTMLElement>('.mention[data-user-id]') : null;
    const mentionedUserId = mention?.dataset.userId;
    if (
      mention &&
      messageBodySelectionRoot?.contains(mention) &&
      mentionedUserId &&
      members.some((member) => member.id === mentionedUserId)
    ) {
      actionOverlays.close({ kind: 'menu', eventId: event.id });
      showPopoverForMember(mentionedUserId, mention.getBoundingClientRect());
      return;
    }
    const anchor = e.target instanceof Element ? e.target.closest('a[href]') : null;
    const imageButton =
      e.target instanceof Element ? e.target.closest('[data-message-image-attachment]') : null;
    const image = imageButton?.querySelector('img');
    openActionOverlay(
      { kind: 'menu', position: { x: e.clientX, y: e.clientY } },
      {
        linkUrl:
          anchor instanceof HTMLAnchorElement && messageBodySelectionRoot?.contains(anchor)
            ? anchor.href
            : null,
        imageUrl: image?.src ? image.currentSrc || image.src : null
      }
    );
  }

  // The posted message: body, attachments, reactions, threading, and reply attribution.
  const msg = $derived(target.messageEvent);
  provideLinkPreview((href) => (msg?.linkPreview?.url === href ? msg.linkPreview : undefined));

  // A forum post has no day separator above it, so it shows its date too.
  const timestamp = $derived(
    event
      ? (forumPost ? formatPostDateTime : formatMessageTime)(
          event.createdAt,
          userSettings,
          activeLocale
        )
      : ''
  );

  // Message links referenced in this message's body — rendered inline as previews.
  const messageBody = $derived(msg?.body);
  const messageId = $derived(event.id);
  // Standalone rows also keep their owner through metadata-only updates.
  const localArtifactOwner = $derived({ messageId, messageBody });
  const artifactOwner = $derived(
    messageArtifactOwner(messageStore, messageId, messageBody) ?? localArtifactOwner
  );
  const messageLinks = $derived(embeddedMessageLinks(messageBody));

  async function copyMessageLink(e: MouseEvent) {
    if (!event) return;
    e.preventDefault();
    e.stopPropagation();
    await copyMessageLinkToClipboard(activeServerId, roomId, event.id, permalinkThreadRootEventId);
  }

  const isEdited = $derived(msg?.updatedAt != null);

  const threadFollow = new ThreadFollowState({
    getConnection: connection,
    getSnapshot: () => ({
      roomId,
      threadRootEventId: event.id,
      following: msg ? (msg.viewerIsFollowingThread ?? false) : null
    }),
    beginOptimistic: ({ threadRootEventId }, following) =>
      messageStore?.beginOptimisticThreadFollow(threadRootEventId, following),
    commit: ({ threadRootEventId }, following) =>
      messageStore?.setThreadRootFollowState(threadRootEventId, following)
  });

  function toggleThreadFollow(e: MouseEvent) {
    e.stopPropagation();
    void threadFollow.toggle();
  }

  const hasAttachments = $derived((msg?.attachments?.length ?? 0) > 0);
  const hasVisualEmbed = $derived(hasAttachments || !!msg?.linkPreview || messageLinks.length > 0);

  // Message is "deleted" if it has no body AND no attachments.
  // Deleted rows render as tombstones. EventList usually omits context-free
  // tombstones, but keeps them
  // in a DM whose other participant was deleted.
  const isDeleted = $derived(msg ? isDeletedMessage(msg) : true);

  /**
   * The attribution row above the message: the replied-to message, or the
   * thread root for a channel echo that is not a reply.
   */
  const attribution = $derived.by((): { kind: 'reply' | 'thread'; eventId: string } | null => {
    if (msg?.inReplyTo) return { kind: 'reply', eventId: msg.inReplyTo };
    if (target.isEcho && msg?.echoFromThreadRootEventId) {
      return { kind: 'thread', eventId: msg.echoFromThreadRootEventId };
    }
    return null;
  });
  const attributionEventId = $derived(attribution?.eventId ?? null);

  // Fetch the attribution target only when it is outside the already-loaded event window.
  $effect(() => {
    const eventId = attributionEventId;
    if (!eventId || !messageStore) return;
    untrack(() => messageStore.ensureEvent(eventId));
  });

  const attributionPreview = $derived.by(() => {
    if (!attributionEventId) return null;
    return buildMessageReplyPreview({
      target: messageStore?.getEventById(attributionEventId),
      missingName: m('room.message.meta.reply_preview_fallback'),
      deletedName: m('common.deleted_user'),
      getDisplayName: (member) => getLiveDisplayName(member.id, member.displayName || member.login)
    });
  });

  // Check if this thread has pending reply notifications
  const hasThreadNotification = $derived(
    target.hasReplies && event && serverUi(stores).attention.hasThreadNotification(event.id)
  );
  const hasThreadUnread = $derived(
    target.hasReplies &&
      event &&
      msg?.viewerHasUnreadThread === true &&
      !serverUi(stores).readViews.covers(roomId, event.id)
  );
  const hasMessageFooter = $derived(
    (target.isEcho && !!onOpenThread) ||
      (target.hasThread && !!onOpenThread) ||
      (msg?.reactions?.length ?? 0) > 0 ||
      target.isPinned ||
      ((isEdited || target.isEchoedToChannel) && !isDeleted)
  );

  // Check if current user is mentioned (but not by themselves)
  const isCurrentUserMentioned = $derived(
    shouldHighlightCurrentUserMention({
      actorId: event?.actorId,
      body: msg?.body,
      currentUserId: stores.viewerId,
      currentUserLogin: currentUser.user?.login,
      members
    })
  );

  function showPopoverForActor(e: MouseEvent) {
    showPopoverForUser(target.actor, e);
  }

  function showPopoverForMember(userId: string, anchorRect: DOMRect) {
    const member = members.find((candidate) => candidate.id === userId);
    if (member) onOpenUser?.(member, anchorRect);
  }

  function showPopoverForAttributionAuthor(e: MouseEvent) {
    showPopoverForUser(attributionPreview?.actor ?? null, e);
  }

  function showPopoverForUser(user: UserAvatarUserView | RoomMember | null, event: MouseEvent) {
    if (!user) return;
    const button = (event.target as HTMLElement).closest('button');
    onOpenUser?.(user, button?.getBoundingClientRect() ?? null);
  }

  function jumpToAttributionTarget() {
    if (!attribution) return;

    // An echo opens its thread and highlights the replied-to message or the echoed reply there.
    if (target.isEcho && msg?.echoFromThreadRootEventId && onOpenThread) {
      onOpenThread(msg.echoFromThreadRootEventId, {
        highlightEventId: msg.inReplyTo || msg.echoOfEventId || undefined
      });
      return;
    }

    // Use jump-to-message state which works with the virtualizer.
    // Every ConversationPane provides this context.
    if (attribution.kind === 'reply') jumpState.jumpToMessage(attribution.eventId);
  }

  /** Read only a selection wholly inside this message body, without quote normalization. */
  function getSelectedMessageText(): string | null {
    const selection = window.getSelection();
    if (!selection || selection.isCollapsed || !selection.rangeCount || !messageBodySelectionRoot) {
      return null;
    }
    for (let index = 0; index < selection.rangeCount; index++) {
      const range = selection.getRangeAt(index);
      if (
        !messageBodySelectionRoot.contains(range.startContainer) ||
        !messageBodySelectionRoot.contains(range.endContainer)
      ) {
        return null;
      }
    }
    return selection.toString() || null;
  }

  function getSelectedReplyQuote(): QuoteInsertionContent | null {
    return selectedQuoteTextForMessageBody(
      typeof window === 'undefined' ? null : window.getSelection(),
      messageBodySelectionRoot
    );
  }

  function takeSelectedReplyQuote(): QuoteInsertionContent | null {
    const quote = selectedReplyQuoteSnapshot ?? getSelectedReplyQuote();
    selectedReplyQuoteSnapshot = null;
    return quote;
  }

  function discardSelectedReplyQuote(): void {
    selectedReplyQuoteSnapshot = null;
    selectedTextSnapshot = null;
    if (getSelectedReplyQuote()) {
      window.getSelection()?.removeAllRanges();
    }
  }
</script>

{#snippet callPresenceIcon(kind: 'voice' | 'video' | null)}
  {#if kind}
    <span
      class={[
        'iconify shrink-0 text-xs leading-none text-action',
        kind === 'video' ? 'icon-[uil--video]' : 'icon-[uil--phone]'
      ]}
      role="img"
      title={kind === 'video' ? m('room.sidebar.in_video_call') : m('room.sidebar.in_voice_call')}
      aria-label={kind === 'video'
        ? m('room.sidebar.in_video_call')
        : m('room.sidebar.in_voice_call')}
      data-testid={`user-call-presence-${kind}`}
    ></span>
  {/if}
{/snippet}

{#snippet metaBar()}
  <MessageMetaBar
    {roomId}
    serverId={activeServerId}
    threadRootEventId={target.threadRootEventId}
    reactions={msg?.reactions ?? []}
    edited={isEdited && !isDeleted}
    channelEchoEventId={target.isEchoedToChannel && !isDeleted ? msg?.channelEchoEventId : null}
    action={target.action}
    replyCount={msg?.replyCount}
    threadExists={msg?.threadExists}
    threadParticipants={msg?.threadParticipants}
    {hasThreadNotification}
    {hasThreadUnread}
    isFollowingThread={threadFollow.following}
    isThreadFollowPending={threadFollow.pending}
    onToggleThreadFollow={target.hasThread ? toggleThreadFollow : undefined}
    onOpenThread={onOpenThread ? () => target.openThread() : undefined}
    onOpenEmojiPicker={target.permissions.canReact
      ? (event) => openEmojiPickerAt({ x: event.clientX, y: event.clientY })
      : undefined}
    isEchoEvent={target.isEcho}
  />
{/snippet}

<!-- A forum post shows its reactions and actions in a row that is always visible. -->
{#snippet postFooter()}
  <div
    class="flex min-w-0 flex-wrap items-center justify-between gap-2 pt-1"
    data-testid="forum-post-actions"
  >
    <div class="min-w-0">
      {#if hasMessageFooter}
        {@render metaBar()}
      {/if}
    </div>
    {#if !isDeleted}
      <div
        class="ms-auto flex shrink-0 items-center gap-0.5"
        role="toolbar"
        aria-label={m('room.message.actions.toolbar')}
      >
        {#if target.permissions.canReact}
          <CompactActionButton
            label={m('room.message.actions.more_reactions')}
            onclick={(e) => {
              const rect = e.currentTarget.getBoundingClientRect();
              openEmojiPickerAt({ x: rect.left, y: rect.bottom + 4 });
            }}
          >
            <span aria-hidden="true" class="iconify icon-[uil--smile] text-base"></span>
          </CompactActionButton>
        {/if}
        <CompactActionButton label={m('room.message.actions.copy_link')} onclick={copyMessageLink}>
          <span aria-hidden="true" class="iconify icon-[uil--link] text-base"></span>
        </CompactActionButton>
        <CompactActionButton label={m('room.message.actions.more')} onclick={openMenuFromToolbar}>
          <span aria-hidden="true" class="iconify icon-[uil--ellipsis-h] text-base"></span>
        </CompactActionButton>
        {#if target.action.replyInRoom}
          <CompactActionButton
            label={m('room.message.actions.reply')}
            class="gap-1"
            onclick={target.action.replyInRoom}
            data-testid="forum-post-reply"
          >
            <span
              aria-hidden="true"
              class="iconify icon-[uil--corner-up-left] text-base rtl:-scale-x-100"
            ></span>
            <span>{m('room.message.actions.reply')}</span>
          </CompactActionButton>
        {/if}
      </div>
    {/if}
  </div>
  {#if forumPost?.rootEventId === event.id}
    {@render forumPost.summary?.()}
  {/if}
{/snippet}

{#snippet roleBadge()}
  {#if authorRole}
    <Pill tone="neutral" compact class="max-w-40 truncate font-normal" title={authorRole}
      ><bdi>{authorRole}</bdi></Pill
    >
  {/if}
{/snippet}

{#if msg}
  <MessageView
    timelineClock
    {artifactOwner}
    {mentionStore}
    eventId={event.id}
    actor={target.actor}
    displayName={target.displayName}
    {authorLoading}
    missingActorIsDeleted={target.deletedActor}
    body={messageBody}
    deleted={isDeleted}
    viewerLogin={currentUser.user?.login}
    compact={compact && !forumPost}
    post={!!forumPost}
    heading={forumPost?.rootEventId === event.id ? forumPost.heading : undefined}
    authorBadge={forumPost ? roleBadge : undefined}
    postFooter={forumPost ? postFooter : undefined}
    avatarOffset={!!attributionPreview}
    hasFooter={hasMessageFooter}
    class={forumPost
      ? ''
      : [
          compact ? (hasVisualEmbed ? 'mt-1.5' : '') : 'mt-4',
          isCurrentUserMentioned ? 'bg-warning/10' : ''
        ]}
    rowClass={forumPost
      ? isCurrentUserMentioned
        ? 'bg-warning/10'
        : longPress.active || actionMenuOpen
          ? 'bg-surface'
          : ''
      : longPress.active || actionMenuOpen
        ? 'bg-surface'
        : ''}
    {members}
    roleHandles={mentionRoleHandles}
    timestampSettings={userSettings}
    timestampLocale={activeLocale}
    onMentionClick={showPopoverForMember}
    onActorClick={showPopoverForActor}
    onActorTouchStart={(e) => e.stopPropagation()}
    onActorContextMenu={(e) => {
      e.preventDefault();
      e.stopPropagation();
      showPopoverForActor(e);
    }}
    ontouchstart={handleTouchStart}
    ontouchend={handleTouchEnd}
    ontouchmove={handleTouchMove}
    ontouchcancel={handleTouchEnd}
    oncontextmenu={isDeleted ? undefined : openMenuFromMessage}
    onmousedown={handleMouseDown}
    onmouseup={handleMouseUp}
    onmouseleave={handleMouseLeave}
    bind:bodyElement={messageBodySelectionRoot}
  >
    {#snippet compactLeading()}
      <a
        href={conversationPath(activeServerId, roomId, { messageId: event.id })}
        onclick={copyMessageLink}
        oncontextmenu={(e) => e.stopPropagation()}
        title={m('room.message.meta.copy_link_title')}
        class="text-xs whitespace-nowrap text-muted opacity-0 group-hover:opacity-100 hover:underline"
      >
        {timestamp}
      </a>
    {/snippet}

    {#snippet prelude()}
      {#if attribution && attributionPreview}
        <MessageReplyAttribution
          preview={attributionPreview}
          kind={attribution.kind}
          {compact}
          callPresence={attributionPreview.actor
            ? activeCallRooms.getParticipantCallPresence(roomId, attributionPreview.actor.id)
            : null}
          onJump={jumpToAttributionTarget}
          onAuthorClick={showPopoverForAttributionAuthor}
        />
      {/if}
    {/snippet}

    {#snippet authorSuffix()}
      {@render callPresenceIcon(actorCallPresence)}
    {/snippet}

    {#snippet headerMeta()}
      <a
        href={conversationPath(activeServerId, roomId, { messageId: event.id })}
        onclick={copyMessageLink}
        oncontextmenu={(e) => e.stopPropagation()}
        title={m('room.message.meta.copy_link_title')}
        class="shrink-0 text-xs leading-none text-muted hover:underline"
      >
        {timestamp}
      </a>
    {/snippet}

    {#snippet afterBody()}
      <MessageAttachments
        attachments={msg.attachments ?? []}
        serverId={activeServerId}
        {roomId}
        eventId={target.isEcho ? msg!.echoOfEventId! : event.id}
        canDeleteAttachment={target.isAuthor}
        canEditAttachmentDescription={target.canEdit}
        {onPlaybackChange}
      />

      {#if msg?.linkPreview}
        <div class="mt-2">
          <LinkPreviewCard
            preview={msg.linkPreview}
            showDismiss={false}
            canDelete={target.isAuthor}
            serverId={activeServerId}
            {roomId}
            eventId={event.id}
          />
        </div>
      {/if}

      {#each messageLinks as link, i (link.messageId + ':' + i)}
        <div class="mt-2">
          <LazyMessagePreviewCard {link} />
        </div>
      {/each}

      {#if hasMessageFooter && !forumPost}
        {@render metaBar()}
      {/if}
    {/snippet}

    {#snippet actions()}
      <!-- A forum post has its action row instead. -->
      {#if !isDeleted && canUseHoverActions && !forumPost}
        <MessageHoverBar
          action={target.action}
          forceVisible={actionOverlayKind === 'menu' || actionOverlayKind === 'emoji'}
          onOpenEmojiPicker={target.permissions.canReact
            ? (event) => {
                const rect = (event.currentTarget as HTMLElement).getBoundingClientRect();
                openEmojiPickerAt({ x: rect.left, y: rect.bottom + 4 });
              }
            : undefined}
          onOpenMenu={openMenuFromToolbar}
        />
      {/if}
    {/snippet}
  </MessageView>
{/if}

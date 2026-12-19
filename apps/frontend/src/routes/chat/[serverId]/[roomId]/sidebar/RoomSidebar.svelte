<!--
@component

The **Room Sidebar** — right-hand pane scoped to the current room. Currently
hosts room-scoped extras. The members panel is the first full surface; files,
calls, and similar room-specific panels can plug into the same shell. See the
"UI" section of `docs/GLOSSARY.md`.
-->
<script module lang="ts">
  import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
  import { serverUi } from '$lib/state/server/serverUi';

  export const PRESENCE_GROUPING_DEBOUNCE_MS = 1_000;
  export type RoomSidebarPanel = 'members' | 'search' | 'files' | 'pins' | 'call';
</script>

<script lang="ts">
  import type { PendingInviteesStore } from '@chatto/client/room/pendingInvitees';
  import { formatAccountName } from '@chatto/client/timeline/accountName';
  import { untrack } from 'svelte';
  import type { Attachment } from 'svelte/attachments';
  import { m } from '$lib/i18n/messages';
  import { Button } from '$lib/ui/form';
  import { startDMWith } from '$lib/dm/startDM';
  import UserAvatar from '$lib/components/UserAvatar.svelte';
  import {
    UserCard,
    EmptyState,
    LoadingDots,
    ScrollFader,
    PaneHeader,
    HeaderIconButton
  } from '$lib/ui';
  import DeletedUserLabel from '$lib/components/DeletedUserLabel.svelte';
  import UserCustomStatusBadge from '$lib/components/UserCustomStatusBadge.svelte';
  import UserMenu from '$lib/components/users/UserMenu.svelte';
  import { UserMenuState } from '$lib/components/users/UserMenuState.svelte';

  import type {
    RoomFilesStore,
    RoomMember,
    RoomMembersStore,
    RoomPinsStore
  } from '$lib/state/room';
  import type { MessageSearchStore } from '$lib/state/server/messageSearch';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import VirtualGroupedList from '$lib/components/chat/VirtualGroupedList.svelte';
  import type { VirtualListGroup } from '$lib/components/chat/groupedListItems';
  import ChatSearchInput from '$lib/components/chat/ChatSearchInput.svelte';
  import ResizeHandle from '$lib/components/ResizeHandle.svelte';
  import { roomSidebarWidth } from '$lib/state/roomSidebarWidth.svelte';
  import { ROOM_SIDEBAR_MAX_WIDTH, ROOM_SIDEBAR_MIN_WIDTH } from '$lib/storage/roomSidebarWidth';
  import { serverStorageKey } from '@chatto/client/storage/serverStorage';
  import RoomMemberRemoval, {
    type MemberRemoval
  } from '$lib/components/moderation/RoomMemberRemoval.svelte';
  import { useDebounce } from '$lib/hooks/useDebounce.svelte';
  import VoiceCallPanel from '$lib/components/voice/VoiceCallPanel.svelte';
  import RoomSidebarProfile from './RoomSidebarProfile.svelte';
  import RoomFilesPanel from './RoomFilesPanel.svelte';
  import RoomSearchPanel from './RoomSearchPanel.svelte';
  import RoomInformationPanel, { type RoomPostingRules } from './RoomInformationPanel.svelte';
  import type { RoomNoticeStore } from '@chatto/client/room/notice';
  import type { RoomIconInput } from '$lib/render/roomIcon';
  import type { MarkdownMentionOptions } from '$lib/components/composer/mentionOptions';

  const paneId = $props.id();

  let {
    loading = false,
    roomId,
    roomName = '',
    roomDescription = '',
    roomCreatedAt = null,
    postingRules = null,
    activePanel = 'members',
    activeProfileUserId = null,
    presentation = 'desktop',
    maximized = false,
    hasActiveCall = false,
    canBanRoomMembers = false,
    isConversationMember = false,
    isUniversal = false,
    isPrivate = false,
    isConversation = false,
    roomFormat,
    currentUserId = null,
    membersStore,
    searchStore,
    focusSearchOnMount = false,
    onSearchFocused,
    filesStore,
    pinsStore,
    noticeStore,
    canManageNotice = false,
    noticeMentions,
    livekitUrl,
    fileGroupingNow,
    onOpenFileMessage,
    onOpenSearchResult,
    pendingInviteesStore,
    onInviteMember,
    onOpenPin,
    onToggleMaximized,
    onOpenProfile,
    onBackToMembers,
    onClose
  }: {
    loading?: boolean;
    roomId: string;
    roomName?: string;
    roomDescription?: string;
    roomCreatedAt?: string | null;
    postingRules?: RoomPostingRules | null;
    activePanel?: RoomSidebarPanel;
    activeProfileUserId?: string | null;
    presentation?: 'desktop' | 'overlay';
    maximized?: boolean;
    hasActiveCall?: boolean;
    canBanRoomMembers?: boolean;
    isConversationMember?: boolean;
    isUniversal?: boolean;
    isPrivate?: boolean;
    isConversation?: boolean;
    roomFormat?: RoomIconInput['format'];
    currentUserId?: string | null;
    membersStore: RoomMembersStore;
    searchStore?: MessageSearchStore;
    /** Focus Search after an explicit open, once its input mounts. */
    focusSearchOnMount?: boolean;
    onSearchFocused?: () => void;
    filesStore?: RoomFilesStore;
    pinsStore?: RoomPinsStore;
    noticeStore?: RoomNoticeStore;
    canManageNotice?: boolean;
    noticeMentions?: MarkdownMentionOptions;
    livekitUrl?: string;
    fileGroupingNow?: Date;
    onOpenFileMessage?: (messageEventId: string, threadRootEventId: string | null) => void;
    onOpenSearchResult?: (messageEventId: string, threadRootEventId: string | null) => void;
    pendingInviteesStore?: PendingInviteesStore;
    /** Opens the invitation dialog when the viewer can invite to this private room. */
    onInviteMember?: () => void;
    onOpenPin?: (messageEventId: string, threadRootEventId: string | null) => void;
    onToggleMaximized?: () => void;
    onOpenProfile?: (userId: string) => void;
    /** Return from a context-menu profile to this room's member list. */
    onBackToMembers?: () => void;
    onClose?: () => void;
  } = $props();

  const serverScope = useServerScope();
  const activeServerId = serverScope.serverId;
  const activeCallRooms = $derived(serverUi(serverScope.store).activeCallRooms);
  const isInThisCall = $derived(serverUi(serverScope.store).voiceCall.isInCall(roomId));

  const members = $derived(membersStore.filteredMembers);
  // The pane spreads new props on room updates. Retain again only if the store changes.
  const inviteesStore = $derived(isConversation ? undefined : pendingInviteesStore);
  const allMembers = $derived(membersStore.members);
  const memberCount = $derived(membersStore.totalCount);
  const membersPending = $derived(
    !membersStore.hasFirstPage &&
      (loading || membersStore.isInitialLoading || membersStore.loadError === null)
  );
  const title = $derived.by(() => {
    if (activeProfileUserId) return m('chat.profile.title');
    if (activePanel === 'members') {
      return membersPending
        ? m('room.sidebar.members')
        : m('room.sidebar.members_title', { count: memberCount });
    }
    if (activePanel === 'search')
      return m(isConversation ? 'room.conversation.search' : 'search.in_room');
    if (activePanel === 'files') return m('room.sidebar.files');
    if (activePanel === 'pins')
      return m(isConversation ? 'room.conversation.info' : 'room.information.title');
    return m('room.sidebar.call');
  });
  const showMaximizeButton = $derived(
    !activeProfileUserId &&
      presentation === 'desktop' &&
      activePanel === 'call' &&
      hasActiveCall &&
      isInThisCall &&
      !!onToggleMaximized
  );
  const showCallFullscreenButton = $derived(
    !activeProfileUserId && activePanel === 'call' && hasActiveCall && isInThisCall
  );

  const canStartDMs = $derived(serverScope.store.permissions.canStartDMs);
  let sidebarElement = $state<HTMLElement | null>(null);
  /**
   * The call pane uses the stage layout and keeps its header in fullscreen.
   */
  let isCallFullscreen = $state(false);

  const userMenu = new UserMenuState<string>();
  let removal = $state.raw<MemberRemoval | null>(null);
  const memberSearchDebounce = useDebounce();
  const presenceGroupingDebounce = useDebounce();
  let groupedOnlineState = $state.raw(new Map<string, boolean>());
  let observedLiveOnlineState = new Map<string, boolean>();
  let groupedMembersSnapshot: RoomMember[] | null = null;
  let observedPresenceVersion = -1;

  // The server's observed presence, or the member's own snapshot value.
  function getPresence(member: RoomMember): PresenceStatus {
    return serverScope.store.presence.get(member.id) ?? member.presenceStatus;
  }

  // Check if a presence status counts as "online" (connected to the system)
  function isOnlineStatus(status: PresenceStatus): boolean {
    return status !== PresenceStatus.OFFLINE && status !== PresenceStatus.UNSPECIFIED;
  }

  // Sort names once when membership/search/profile data changes. Presence updates only repartition
  // this stable ordering below, avoiding two full O(n log n) sorts per update.
  function sortByName(list: RoomMember[]): RoomMember[] {
    return [...list].sort((a, b) => a.displayName.localeCompare(b.displayName));
  }

  const sortedMembers = $derived(sortByName(members));

  function readOnlineState(list: RoomMember[]): Map<string, boolean> {
    return new Map(
      list
        .filter((member) => !member.isBot)
        .map((member) => [member.id, isOnlineStatus(getPresence(member))])
    );
  }

  function onlineStatesEqual(
    left: ReadonlyMap<string, boolean>,
    right: ReadonlyMap<string, boolean>
  ): boolean {
    if (left.size !== right.size) return false;
    for (const [userId, status] of left) {
      if (right.get(userId) !== status) return false;
    }
    return true;
  }

  // Membership and search changes stay immediate. Presence-only changes settle after a short quiet
  // period so busy rooms do not continuously move rows between the Online and Offline groups.
  const syncPresenceGrouping: Attachment = () => {
    const currentMembers = members;
    const presenceVersion = serverScope.store.presence.version;
    const viewerId = currentUserId;
    untrack(() => {
      if (currentMembers !== groupedMembersSnapshot) {
        groupedMembersSnapshot = currentMembers;
        observedPresenceVersion = presenceVersion;
        presenceGroupingDebounce.cancel();
        observedLiveOnlineState = readOnlineState(currentMembers);
        groupedOnlineState = observedLiveOnlineState;
        return;
      }
      if (presenceVersion === observedPresenceVersion) return;
      observedPresenceVersion = presenceVersion;
      const nextOnlineState = readOnlineState(currentMembers);
      if (onlineStatesEqual(nextOnlineState, observedLiveOnlineState)) return;
      observedLiveOnlineState = nextOnlineState;

      const currentMember = viewerId
        ? currentMembers.find((member) => member.id === viewerId)
        : undefined;
      if (
        currentMember &&
        groupedOnlineState.get(currentMember.id) !== nextOnlineState.get(currentMember.id)
      ) {
        groupedOnlineState = new Map([
          ...groupedOnlineState,
          [currentMember.id, nextOnlineState.get(currentMember.id) ?? false]
        ]);
      }

      if (onlineStatesEqual(groupedOnlineState, nextOnlineState)) {
        presenceGroupingDebounce.cancel();
        return;
      }
      presenceGroupingDebounce.run(() => {
        groupedOnlineState = nextOnlineState;
      }, PRESENCE_GROUPING_DEBOUNCE_MS);
    });
  };

  const groupedMembers = $derived.by(() => {
    const online: RoomMember[] = [];
    const bots: RoomMember[] = [];
    const offline: RoomMember[] = [];
    for (const member of sortedMembers) {
      if (member.isBot) {
        bots.push(member);
        continue;
      }
      const groupedOnline =
        groupedOnlineState.get(member.id) ?? isOnlineStatus(member.presenceStatus);
      (groupedOnline ? online : offline).push(member);
    }
    return { online, bots, offline };
  });
  const onlineMembers = $derived(groupedMembers.online);
  const botMembers = $derived(groupedMembers.bots);
  const offlineMembers = $derived(groupedMembers.offline);
  type SidebarRow = RoomMember & { invited?: true };
  const invited = $derived.by(() => {
    const currentIds = new Set(allMembers.map((member) => member.id));
    const matches = inviteesStore?.filtered(membersStore.activeSearch) ?? [];
    return sortByName(matches.filter((user) => !currentIds.has(user.id))).map((user) => ({
      ...user,
      invited: true as const
    }));
  });

  const memberGroups = $derived.by(() => {
    const groups: VirtualListGroup<SidebarRow>[] = [];
    const addGroup = (id: string, label: string, items: SidebarRow[], defaultCollapsed = false) => {
      if (items.length === 0) return;
      groups.push({
        id,
        label,
        items,
        persistKey: serverStorageKey(activeServerId, `collapsible:room-members:${id}`),
        defaultCollapsed,
        testid: 'room-member-group-heading'
      });
    };

    addGroup('online', m('room.sidebar.online', { count: onlineMembers.length }), onlineMembers);
    addGroup('bots', m('room.sidebar.bots', { count: botMembers.length }), botMembers);
    addGroup('invited', m('room.sidebar.invited', { count: invited.length }), invited);
    addGroup(
      'offline',
      m('room.sidebar.offline', { count: offlineMembers.length }),
      offlineMembers,
      true
    );
    return groups;
  });

  let memberScrollEl = $state<HTMLDivElement>();

  // Look up the selected member for the popover (rendered outside the virtualized list
  // to avoid Svelte reactivity cycles between the popover's $effect and onlineMembers' $derived)
  const popoverMember = $derived(
    userMenu.target ? (allMembers.find((m) => m.id === userMenu.target) ?? null) : null
  );
  // Only a current member can be the target of removal or room moderation.
  const popoverUser = $derived(
    popoverMember ?? (userMenu.target ? invited.find((user) => user.id === userMenu.target) : null)
  );

  const isOtherMember = $derived(
    !!popoverMember &&
      !popoverMember.deleted &&
      !!currentUserId &&
      popoverMember.id !== currentUserId
  );

  function openRemovalDialog(action: MemberRemoval['action']) {
    if (!popoverMember || !isOtherMember) return;

    removal = { roomId, member: popoverMember, action };
    userMenu.close();
  }

  function scheduleMemberSearch(event: Event) {
    const value = event.currentTarget instanceof HTMLInputElement ? event.currentTarget.value : '';
    membersStore.searchInput = value;
    memberSearchDebounce.run(() => {
      void membersStore.setSearch(value);
    }, 250);
  }

  function clearMemberSearch() {
    memberSearchDebounce.cancel();
    void membersStore.setSearch('');
  }

  // Leave fullscreen when the viewer leaves the call or opens a profile
  // from the call user menu.
  $effect(() => {
    if (isCallFullscreen && !showCallFullscreenButton)
      document.exitFullscreen().catch(() => undefined);
  });

  async function toggleCallFullscreen(): Promise<void> {
    if (!sidebarElement || typeof document === 'undefined') return;

    try {
      if (isCallFullscreen) {
        await document.exitFullscreen();
      } else {
        await sidebarElement.requestFullscreen();
      }
    } catch {
      // Fullscreen can be denied by browser or OS policy; the regular pane still works.
    }
  }

  /** Exit the current overlay level before closing the room extras pane. */
  function backFromOverlay(): void {
    if (isCallFullscreen) {
      void toggleCallFullscreen();
    } else if (activeProfileUserId && onBackToMembers) {
      onBackToMembers();
    } else {
      onClose?.();
    }
  }
</script>

<svelte:document
  onfullscreenchange={() => (isCallFullscreen = !!sidebarElement?.matches(':fullscreen'))}
/>

<aside
  id={paneId}
  bind:this={sidebarElement}
  {@attach syncPresenceGrouping}
  class={[
    'relative flex min-h-0 flex-col bg-background',
    presentation === 'desktop'
      ? [!isCallFullscreen && 'border-s border-border', maximized && 'min-w-0 flex-1']
      : 'w-full min-w-0 flex-1 overflow-hidden'
  ]}
  style:width={presentation === 'desktop' && !maximized ? `${roomSidebarWidth.value}px` : undefined}
  aria-label={m(isConversation ? 'room.conversation.extras' : 'room.sidebar.extras')}
>
  {#if presentation === 'desktop' && !maximized && !isCallFullscreen}
    <ResizeHandle
      controls={paneId}
      width={roomSidebarWidth.value}
      min={ROOM_SIDEBAR_MIN_WIDTH}
      max={ROOM_SIDEBAR_MAX_WIDTH}
      onResize={(w) => roomSidebarWidth.set(w)}
      onReset={() => roomSidebarWidth.reset()}
      edge="start"
      label={m(isConversation ? 'room.conversation.resize' : 'room.sidebar.resize')}
    />
  {/if}
  <PaneHeader
    {title}
    onBack={presentation === 'overlay'
      ? backFromOverlay
      : activeProfileUserId
        ? onBackToMembers
        : undefined}
    backLabel={isCallFullscreen
      ? m('voice.exit_fullscreen_call')
      : activeProfileUserId && onBackToMembers
        ? m('room.sidebar.members')
        : m(isConversation ? 'common.close_sidebar' : 'room.sidebar.hide')}
  >
    {#snippet actions()}
      {#if showMaximizeButton && !isCallFullscreen}
        <HeaderIconButton
          icon={maximized ? 'icon-[mdi--arrow-collapse-right]' : 'icon-[mdi--arrow-expand-left]'}
          mirrorInRtl
          label={maximized ? m('room.sidebar.minimize_call') : m('room.sidebar.maximize_call')}
          onclick={() => onToggleMaximized?.()}
        />
      {/if}
      {#if showCallFullscreenButton && !isCallFullscreen}
        <HeaderIconButton
          icon="icon-[mdi--monitor-share]"
          label={m('voice.fullscreen_call')}
          onclick={() => void toggleCallFullscreen()}
        />
      {/if}
      {#if presentation === 'desktop'}
        <HeaderIconButton
          icon="icon-[uil--times]"
          label={isCallFullscreen
            ? m('voice.exit_fullscreen_call')
            : m(isConversation ? 'common.close_sidebar' : 'room.sidebar.hide')}
          iconSize="lg"
          onclick={() => (isCallFullscreen ? void toggleCallFullscreen() : onClose?.())}
        />
      {/if}
    {/snippet}
  </PaneHeader>

  {#if activeProfileUserId}
    <!-- A new profile gets a fresh view, so no open menu carries over to it. -->
    {#key activeProfileUserId}
      <RoomSidebarProfile
        userId={activeProfileUserId}
        onSendMessage={canStartDMs ? (userId) => startDMWith(activeServerId, userId) : undefined}
        {onOpenProfile}
      />
    {/key}
  {:else if activePanel === 'members'}
    <div class="flex min-h-0 flex-1 flex-col" {@attach () => inviteesStore?.retain()}>
      {#if onInviteMember}
        <div class="shrink-0 p-2">
          <Button size="sm" variant="secondary" fullWidth onclick={onInviteMember}>
            <span class="iconify icon-[uil--user-plus]" aria-hidden="true"></span>
            {isConversation ? m('room.create.add_people') : m('room.invitation.invite')}
          </Button>
        </div>
      {/if}
      <ScrollFader
        top
        bottom
        bind:scrollEl={memberScrollEl}
        class="min-h-0 flex-1"
        data-testid="room-member-list"
        aria-label={m('room.sidebar.members')}
      >
        <nav
          class="flex min-h-full flex-col"
          aria-label={m('room.sidebar.members')}
          aria-busy={membersPending}
        >
          {#if membersPending}
            <LoadingDots class="m-3 min-h-32 flex-1" label={m('room.sidebar.loading_members')} />
          {:else if memberGroups.length === 0}
            <EmptyState icon="icon-[uil--users-alt]" title={m('room.sidebar.no_members')} />
          {:else}
            <VirtualGroupedList
              groups={memberGroups}
              item={memberRow}
              scrollRef={memberScrollEl}
              separateFirst
              itemSize={50}
            />
          {/if}
        </nav>
      </ScrollFader>

      <div class="shrink-0 bg-background p-2" data-testid="room-member-search-block">
        <ChatSearchInput
          id="room-member-search"
          label={m(
            isConversation
              ? 'room.sidebar.search_members_placeholder'
              : 'room.sidebar.search_members'
          )}
          placeholder={m('room.sidebar.search_members_placeholder')}
          clearLabel={m('room.sidebar.clear_member_search')}
          bind:value={membersStore.searchInput}
          oninput={scheduleMemberSearch}
          onclear={clearMemberSearch}
        />
      </div>

      {#if popoverUser}
        <UserMenu
          state={userMenu}
          user={popoverUser}
          canSendMessage={canStartDMs}
          canBanFromRoom={isOtherMember && canBanRoomMembers}
          {isConversation}
          onSendMessage={() => startDMWith(activeServerId, popoverUser!.id)}
          onRemoveFromConversation={isOtherMember && isConversationMember
            ? () => openRemovalDialog('remove')
            : undefined}
          onBanFromRoom={() => openRemovalDialog('moderate')}
          {onOpenProfile}
        />
      {/if}
    </div>
  {:else if activePanel === 'search'}
    {#if searchStore}
      <RoomSearchPanel
        store={searchStore}
        {roomId}
        {focusSearchOnMount}
        {onSearchFocused}
        onOpenResult={onOpenSearchResult}
      />
    {/if}
  {:else if activePanel === 'files'}
    {#if filesStore}
      <RoomFilesPanel
        {isConversation}
        store={filesStore}
        serverId={activeServerId}
        {roomId}
        {fileGroupingNow}
        {onOpenFileMessage}
      />
    {:else}
      <EmptyState
        icon="icon-[mdi--file-outline]"
        title={m(isConversation ? 'room.conversation.no_files' : 'room.sidebar.no_files')}
      />
    {/if}
  {:else if activePanel === 'pins'}
    <RoomInformationPanel
      serverId={activeServerId}
      {roomName}
      {roomDescription}
      {roomCreatedAt}
      {postingRules}
      memberCount={membersStore.hasFirstPage ? memberCount : null}
      {isUniversal}
      {isPrivate}
      {isConversation}
      format={roomFormat}
      {pinsStore}
      {noticeStore}
      {canManageNotice}
      {noticeMentions}
      {onOpenPin}
    />
  {:else if activePanel === 'call'}
    {#if livekitUrl}
      <VoiceCallPanel
        {roomId}
        {livekitUrl}
        layout={maximized || isCallFullscreen ? 'stage' : 'sidebar'}
        {onOpenProfile}
      />
    {:else}
      <div class="flex min-h-0 flex-1 items-center justify-center p-4 text-sm text-muted">
        {m('room.sidebar.calls_unavailable')}
      </div>
    {/if}
  {/if}

  {#if removal && removal.roomId === roomId}
    <RoomMemberRemoval
      {removal}
      {isConversation}
      {isConversationMember}
      {canBanRoomMembers}
      {isUniversal}
      onclose={() => (removal = null)}
    />
  {/if}
</aside>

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
      data-testid={`member-call-presence-${kind}`}
    ></span>
  {/if}
{/snippet}

{#snippet deletedName()}
  <DeletedUserLabel />
{/snippet}

{#snippet memberRow(member: SidebarRow)}
  {@const isOnline = isOnlineStatus(getPresence(member))}
  {@const callPresence =
    member.deleted || member.invited
      ? null
      : activeCallRooms.getParticipantCallPresenceInAnyRoom(member.id)}
  <div {@attach member.deleted ? undefined : userMenu.trigger(() => member.id)}>
    <UserCard
      variant="row"
      name={member.deleted ? deletedName : member.displayName}
      identity={member}
      username={member.login}
      dimmed={member.invited || (!member.isBot && !isOnline)}
      secondaryTestId="room-member-login"
      testId={member.invited ? 'room-invitee-card' : 'room-member-card'}
      menu={member.deleted
        ? undefined
        : {
            label: m('room.sidebar.view_profile', {
              name: formatAccountName(member.displayName, member)
            }),
            onclick: (event) => userMenu.toggle(member.id, event),
            revealOnHover: true,
            expanded: userMenu.target === member.id
          }}
    >
      {#snippet avatar()}
        <UserAvatar user={member} presence={getPresence(member)} size="sm" showPresence />
      {/snippet}
      {#snippet badges()}
        <UserCustomStatusBadge status={member.customStatus} class="shrink-0 text-xs" />
        {@render callPresenceIcon(callPresence)}
      {/snippet}
    </UserCard>
  </div>
{/snippet}

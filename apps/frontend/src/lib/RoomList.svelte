<!--
@component

Renders the room list in the server sidebar. When a room layout is configured,
rooms are organized into collapsible sections. Otherwise, rooms display alphabetically.
-->
<script lang="ts">
  import { roomActionsLabel, archiveRoomLabel, archiveRoomPrompt } from '$lib/render/roomWording';
  import { isPlainClick } from '$lib/navigation/isPlainClick';
  import {
    formatCompactElapsedTime,
    formatDateTime,
    timeFormatSettingsFor
  } from '$lib/utils/formatTime';
  import Interval from '$lib/lifecycle/Interval.svelte';
  import { conversationPath, userConversationRoomId } from '$lib/navigation/conversationPath';
  import { serverUi } from '$lib/state/server/serverUi';
  import DirectMessageName from '$lib/components/users/DirectMessageName.svelte';
  import { RoomKind } from '@chatto/api-types/api/v1/rooms_pb';
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import { serverIdToSegment } from '$lib/navigation';
  import { copyRoomLinkToClipboard } from '$lib/copyChatLink';
  import { copyToClipboard } from '$lib/utils/copyToClipboard';
  import { handleRenderedLinkClick } from '$lib/navigation/renderedLink';
  import { m } from '$lib/i18n/messages';
  import { roomIcon } from '$lib/render/roomIcon';
  import {
    sidebarLinkAnchorAttributes,
    sidebarLinkTarget
  } from '$lib/navigation/sidebarLinkTarget';
  import { serverRegistry } from '$lib/client';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import PaneSection from '$lib/components/chat/PaneSection.svelte';
  import {
    EmptyState,
    NotificationBadge,
    UnreadDot,
    ContextMenu,
    MenuItem,
    MenuSection,
    contextMenuTrigger,
    menuKeyboard,
    type ContextMenuTriggerDetails,
    PulseIcon
  } from '$lib/ui';
  import { serverStorageKey } from '@chatto/client/storage/serverStorage';
  import {
    buildDirectMessagePresentation,
    type UserAvatarUserView
  } from '@chatto/client/timeline/users';
  import { directMessageLabels } from '$lib/render/directMessageLabels';
  import { roomDisplayNameParts } from '@chatto/client/server/rooms';
  import { roomLabels } from '$lib/render/roomName';
  import UserAvatar from '$lib/components/UserAvatar.svelte';
  import UserMenu from '$lib/components/users/UserMenu.svelte';
  import { UserMenuState } from '$lib/components/users/UserMenuState.svelte';
  import { NotificationAttentionLevel } from '@chatto/client/api/notifications';
  import { openRoomNotification } from '$lib/notifications/openRoomNotification';
  import { getAppUiState, getRoomSidebarPresentation } from '$lib/state/appUi.svelte';
  import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
  import { openAndJoinRoomCall, openCallRoom } from '$lib/navigation/joinRoomCall';
  import { sidebarNav } from '$lib/state/globals.svelte';
  import { getLiveDisplayName } from '$lib/state/userProfiles.svelte';
  import {
    isNavigationVisibleRoom,
    type RoomsListItem,
    type RoomsListGroup,
    type RoomsListGroupItem
  } from '$lib/state/server/navigation';
  import CallParticipantAvatars from '$lib/components/voice/CallParticipantAvatars.svelte';
  import RoomMenuActions from '$lib/components/menus/RoomMenuActions.svelte';
  import RoomContextMenu from '$lib/components/menus/RoomContextMenu.svelte';
  import { markNavigationRoomAsRead } from '$lib/navigation/readActions';
  import {
    archiveRoomFromMenu,
    joinRoomFromMenu,
    openLeaveRoomDialog,
    openRoomSettings
  } from '$lib/navigation/roomActions';
  import type { Attachment } from 'svelte/attachments';
  import { SvelteMap } from 'svelte/reactivity';
  const serverScope = useServerScope();
  const activeServerId = serverScope.serverId;
  const serverSegment = $derived(serverIdToSegment(activeServerId));
  const activeServer = $derived(serverRegistry.getServer(activeServerId));
  const activeServerBaseURL = $derived(activeServer?.url ?? null);
  const stores = serverScope.store;
  const activeCallRooms = $derived(serverUi(stores).activeCallRooms);
  const appUi = getAppUiState();
  const navigation = $derived(serverUi(stores).navigation);
  const roomUnreadStore = $derived(serverUi(stores).roomUnread);

  let activeRoomId = $derived(
    page.params.roomId ?? userConversationRoomId(stores, page.params.userId)
  );
  type RoomMenuTarget = { roomId: string; trigger: HTMLElement };
  let roomContextMenu = $state<(ContextMenuTriggerDetails & RoomMenuTarget) | null>(null);
  let groupContextMenu = $state<(ContextMenuTriggerDetails & { group: RoomsListGroup }) | null>(
    null
  );
  const dmUserMenu = new UserMenuState<RoomMenuTarget>(closeSidebarMenus, () => {
    dmUserMenu.target?.trigger.focus({ preventScroll: true });
  });

  function dismissRoomMenu() {
    const trigger = roomContextMenu?.trigger;
    roomContextMenu = null;
    trigger?.focus({ preventScroll: true });
  }

  /** Keep the sidebar's action surfaces mutually exclusive. */
  function closeSidebarMenus(): void {
    dmUserMenu.close();
    roomContextMenu = null;
    groupContextMenu = null;
  }

  let inviteRoom = $state<RoomsListItem | null>(null);

  let creation = $state<{ id: string; name: string } | 'conversation' | null>(null);
  let archiveRoomDialogVisible = $state(false);
  let archiveRoomTarget = $state<RoomsListItem | null>(null);
  // Expansion belongs to this sidebar instance and is scoped to each server and section.
  const expandedRoomSections = new SvelteMap<string, boolean>();

  function roomMenuTrigger(room: RoomsListItem): Attachment<HTMLElement> {
    return (node) => {
      if (dmContextUser(room)) {
        return dmUserMenu.trigger(() => ({ roomId: room.id, trigger: node }))(node);
      }
      return contextMenuTrigger((details) => {
        closeSidebarMenus();
        roomContextMenu = { ...details, roomId: room.id, trigger: node };
      })(node);
    };
  }

  function groupMenuTrigger(group: RoomsListGroup) {
    if (
      !group.viewerCanManageGroup &&
      !(stores.serverInfo?.supportsScopedRoleAssignments && group.viewerCanAssignRoles)
    )
      return undefined;
    return contextMenuTrigger((details) => {
      closeSidebarMenus();
      groupContextMenu = { ...details, group };
    });
  }

  function openGroupRoles(groupId: string): void {
    groupContextMenu = null;
    void goto(
      resolve('/chat/[serverId]/manage/room-groups/[groupId]/roles', {
        serverId: serverSegment,
        groupId
      })
    );
  }

  function handleConfigureGroup(group: RoomsListGroup): void {
    groupContextMenu = null;
    void goto(
      resolve('/chat/[serverId]/manage/room-groups/[groupId]', {
        serverId: serverSegment,
        groupId: group.id
      })
    );
  }

  function openCreateRoom(group: RoomsListGroup): void {
    closeSidebarMenus();
    creation = { id: group.id, name: group.name };
  }

  /** A member who can start DMs can start a conversation (ADR-134). */
  const canCreateConversation = $derived(
    stores.permissions.canStartDMs && (stores.serverInfo?.supportsPrivateRooms ?? false)
  );

  function openCreateConversation(): void {
    creation = 'conversation';
  }

  function openRoom(roomId: string): void {
    creation = null;
    void goto(resolve('/chat/[serverId]/[roomId]', { serverId: serverSegment, roomId }));
  }

  function confirmArchiveRoom(room: RoomsListItem): void {
    roomContextMenu = null;
    archiveRoomTarget = room;
    archiveRoomDialogVisible = true;
  }

  async function archiveRoom(): Promise<void> {
    if (!archiveRoomTarget) return;
    if (await archiveRoomFromMenu(serverScope, archiveRoomTarget)) {
      archiveRoomDialogVisible = false;
      archiveRoomTarget = null;
    }
  }

  function handleMarkRoomRead(room: RoomsListItem): void {
    roomContextMenu = null;
    void markNavigationRoomAsRead(activeServerId, room.id);
  }

  function handleCopyRoomId(roomId: string): void {
    roomContextMenu = null;
    void copyToClipboard(roomId);
  }

  function handleCopyRoomLink(roomId: string): void {
    roomContextMenu = null;
    void copyRoomLinkToClipboard(activeServerId, roomId);
  }

  function handleLeaveRoom(roomId: string, name: string): void {
    roomContextMenu = null;
    openLeaveRoomDialog(activeServerId, roomId, name);
  }

  function openRoomRoles(roomId: string): void {
    roomContextMenu = null;
    void goto(
      resolve('/chat/[serverId]/manage/rooms/[roomId]/roles', {
        serverId: serverSegment,
        roomId
      })
    );
  }

  function handleConfigureRoom(room: RoomsListItem): void {
    roomContextMenu = null;
    openRoomSettings(activeServerId, room.id);
  }

  async function handleJoinRoom(room: RoomsListItem): Promise<void> {
    roomContextMenu = null;
    await joinRoomFromMenu(serverScope, room);
  }

  // --- Derived layout helpers ---

  // Channels and DMs are stored together. Operator-managed room groups only
  // contain channels, while every visible collection is normalized into the
  // same collapsible navigation-section presentation below.
  let channels = $derived(
    navigation.rooms.filter((r) => r.type === RoomKind.CHANNEL && !r.isConversation)
  );
  // Sort by the same posting time as the age label; unknown times stay at the end.
  let dmRooms = $derived(
    navigation.rooms
      // Conversations are private rooms without a group; they belong with
      // the DMs (ADR-134).
      .filter((r) => (r.type === RoomKind.DM || r.isConversation) && isNavigationVisibleRoom(r))
      .sort(
        (a, b) =>
          (Date.parse(b.lastMessageAt ?? '') || 0) - (Date.parse(a.lastMessageAt ?? '') || 0)
      )
  );

  // This display preference belongs to the mounted sidebar, not the room directory.
  let showOlderDMs = $state(false);
  let activityNow = $state(Date.now());
  const defaultDMs = $derived.by(() => {
    const visible = dmRooms.filter((room) => {
      if (isHighlighted(room) || !room.lastMessageAt) return true;
      const lastMessageAt = Date.parse(room.lastMessageAt);
      // Unknown metadata must not hide a conversation on an older server.
      return !Number.isFinite(lastMessageAt) || lastMessageAt >= activityNow - 7 * 86400000;
    });
    if (visible.length >= 3) return visible;

    // Fill the minimum from the already sorted older conversations.
    const older = dmRooms.filter((room) => !visible.includes(room));
    visible.push(...older.slice(0, 3 - visible.length));
    return dmRooms.filter((room) => visible.includes(room));
  });
  const olderDMCount = $derived(dmRooms.length - defaultDMs.length);
  const timeSettings = $derived(timeFormatSettingsFor(stores.currentUser.user?.settings));

  let roomMap = $derived(new Map(navigation.rooms.map((r) => [r.id, r])));
  let channelMap = $derived(new Map(channels.map((r) => [r.id, r])));
  const contextRoom = $derived(roomMap.get(roomContextMenu?.roomId ?? ''));
  const dmMenuRoom = $derived(roomMap.get(dmUserMenu.target?.roomId ?? ''));
  const dmMenuUser = $derived(dmMenuRoom ? dmContextUser(dmMenuRoom) : null);

  type NavigationSection = {
    id: string;
    label: string;
    items: RoomsListGroupItem[];
    persistKey: string;
    keepVisibleWhenCollapsed: typeof isGroupItemHighlighted;
    contextMenuTrigger?: ReturnType<typeof groupMenuTrigger>;
    group?: RoomsListGroup;
  };

  type ManagedNavigationSection = NavigationSection & { group: RoomsListGroup };

  function isHiddenUnjoinedRoom(item: RoomsListGroupItem): boolean {
    if (item.type !== 'room') return false;
    const room = roomMap.get(item.roomId);
    return (
      !!room &&
      room.type !== RoomKind.DM &&
      room.viewerIsMember === false &&
      !room.viewerInvitation &&
      room.id !== activeRoomId
    );
  }

  function visibleSectionItems(section: NavigationSection): RoomsListGroupItem[] {
    return expandedRoomSections.get(section.persistKey)
      ? section.items
      : section.items.filter((item) => !isHiddenUnjoinedRoom(item));
  }

  function roomItems(rooms: RoomsListItem[]): RoomsListGroupItem[] {
    return rooms.map((room) => ({
      id: `room:${room.id}`,
      type: 'room',
      roomId: room.id
    }));
  }

  function getSetItems(set: RoomsListGroup): RoomsListGroupItem[] {
    const items =
      set.items ??
      set.roomIds.map((roomId) => ({
        id: `room:${roomId}`,
        type: 'room' as const,
        roomId
      }));
    return items.filter((item) => item.type === 'link' || channelMap.has(item.roomId));
  }

  // Sections reflect membership, invitations, the current room and links for every viewer.
  let visibleSets = $derived(
    navigation.roomGroups.filter((s) =>
      getSetItems(s).some((item) => item.type === 'link' || !isHiddenUnjoinedRoom(item))
    )
  );

  const contextGroup = $derived(visibleSets.find((g) => g.id === groupContextMenu?.group.id));
  // When no layout exists, display channels alphabetically
  let sortedRooms = $derived([...channels].sort((a, b) => roomName(a).localeCompare(roomName(b))));

  // DMs remain outside the operator-managed room-group domain. Treating every
  // visible collection as a navigation section gives configured groups, the
  // unconfigured fallback, and DMs identical disclosure and spacing behavior.
  let navigationSections = $derived.by((): NavigationSection[] => {
    const sections: NavigationSection[] = [];

    if (navigation.roomGroups.length > 0) {
      sections.push(
        ...visibleSets.map((group) => ({
          id: `group:${group.id}`,
          label: group.name,
          items: getSetItems(group),
          persistKey: serverStorageKey(activeServerId, `collapsible:set:${group.id}`),
          keepVisibleWhenCollapsed: isGroupItemHighlighted,
          contextMenuTrigger: groupMenuTrigger(group),
          group
        }))
      );
    } else if (sortedRooms.length > 0) {
      sections.push({
        id: 'rooms',
        label: m('common.rooms'),
        items: roomItems(sortedRooms),
        persistKey: serverStorageKey(activeServerId, 'collapsible:rooms'),
        keepVisibleWhenCollapsed: isGroupItemHighlighted
      });
    }

    if (dmRooms.length > 0 || canCreateConversation) {
      sections.push({
        id: 'direct-messages',
        label: m('room_list.direct_messages'),
        items: roomItems(showOlderDMs ? dmRooms : defaultDMs),
        persistKey: serverStorageKey(activeServerId, 'collapsible:dms'),
        keepVisibleWhenCollapsed: isGroupItemHighlighted
      });
    }

    return sections;
  });

  /** Reveal the selected row when it renders or the desktop sidebar opens. */
  const revealCurrentRoom: Attachment<HTMLAnchorElement> = (row) => {
    if (!sidebarNav.isMobile && !sidebarNav.isOpen) return;
    row.scrollIntoView({ block: 'nearest', inline: 'nearest' });
  };

  let managedSections = $derived.by(() => {
    const sections = navigationSections.filter(
      (section): section is ManagedNavigationSection => !!section.group
    );
    return sections.map((section) => ({
      ...section,
      items: visibleSectionItems(section)
    }));
  });

  let unmanagedSections = $derived(
    navigationSections
      .filter((section) => !section.group)
      .map((section) => ({
        ...section,
        items: visibleSectionItems(section)
      }))
  );

  // The viewer ID and DM members must come from the same server projection.
  // Reading the viewer ID from a global auth context here is unsafe — the
  // [serverId] layout intentionally renders children while the per-instance
  // CurrentUserState is still loading.
  function roomTitle(room: RoomsListItem) {
    return roomDisplayNameParts(room, stores.projectionViewerId, roomLabels, getLiveDisplayName);
  }

  function roomName(room: RoomsListItem): string {
    return roomTitle(room).label;
  }

  function dmPresentation(room: RoomsListItem) {
    return buildDirectMessagePresentation(
      room.members,
      stores.projectionViewerId,
      directMessageLabels(),
      getLiveDisplayName
    );
  }

  /**
   * Resolve a one-to-one or self-DM from complete participant IDs. A missing
   * profile must not turn a group DM or a two-person DM into a self-DM.
   */
  function dmContextUser(room: RoomsListItem): UserAvatarUserView | null {
    if (room.type !== RoomKind.DM) return null;
    const viewerId = stores.projectionViewerId;
    const participantIds = stores.projection.rooms.get(room.id)?.memberUserIds;
    if (!viewerId || !participantIds?.includes(viewerId)) return null;
    const otherIds = participantIds.filter((id) => id !== viewerId);
    if (otherIds.length > 1) return null;
    const targetId = otherIds[0] ?? viewerId;
    const user = room.members.find((member) => member.id === targetId);
    if (!user) return null;
    return user.deleted ? { ...user, displayName: directMessageLabels().deletedUser } : user;
  }

  function openSelectedDM(): void {
    if (!dmMenuRoom) return;
    void goto(conversationPath(activeServerId, dmMenuRoom.id, { store: stores }));
  }

  // Keep active rooms and rooms needing attention visible when their group is collapsed.
  function isHighlighted(room: RoomsListItem): boolean {
    return (
      room.id === activeRoomId ||
      !!room.viewerInvitation ||
      activeCallRooms.has(room.id) ||
      roomUnreadStore.roomIsUnread(room.id) ||
      room.viewerNotificationCount > 0
    );
  }

  function isGroupItemHighlighted(item: RoomsListGroupItem): boolean {
    if (item.type === 'link') return false;
    const room = roomMap.get(item.roomId);
    return room ? isHighlighted(room) : false;
  }

  function wasCallIconClick(event: MouseEvent): boolean {
    const target = event.target;
    return target instanceof Element && target.closest('[data-testid="room-call-icon"]') !== null;
  }

  function handleRoomLinkClick(event: MouseEvent, room: RoomsListItem): void {
    if (room.viewerIsMember && room.format === RoomFormat.CALL) {
      if (!isPlainClick(event)) return;
      event.preventDefault();
      void openCallRoom(serverScope, room.id);
    } else if (room.viewerIsMember && activeCallRooms.has(room.id) && wasCallIconClick(event)) {
      event.preventDefault();
      void openAndJoinRoomCall(serverScope, appUi, room.id);
    } else if (sidebarNav.drawerOpen && room.id === activeRoomId && isPlainClick(event)) {
      // A completed selection returns to this room. A press can still become a scroll.
      appUi.closeMobileRoomSidebarPanel();
      if (appUi.activeRoomSidebarProfileUserId) appUi.closeRoomSidebarProfile('mobile');
    }
  }

  function handleRoomLinkKeydown(event: KeyboardEvent, room: RoomsListItem): void {
    if (event.target !== event.currentTarget) return;
    if (!room.viewerIsMember) return;
    if (event.key !== 'Enter' && event.key !== ' ') return;
    if (room.format === RoomFormat.CALL) {
      if (event.key === ' ') {
        event.preventDefault();
        void openCallRoom(serverScope, room.id);
      }
      return;
    }
    if (!activeCallRooms.has(room.id)) return;

    // The keyboard cannot select the icon alone, so a key press on the row does not join.
    event.preventDefault();
    appUi.requestRoomSidebarPanel(activeServerId, room.id, 'call', getRoomSidebarPresentation());
    void goto(conversationPath(activeServerId, room.id, { store: stores }));
  }

  /**
   * Open the newest unread notification that a room badge counts. Each badge
   * opens its own attention level, so the viewer sees the activity that the
   * clicked badge announced.
   */
  async function handleNotificationBadgeClick(
    event: MouseEvent,
    roomId: string,
    isDM: boolean,
    attentionLevel: NotificationAttentionLevel
  ) {
    event.preventDefault();
    event.stopPropagation();

    await openRoomNotification(serverScope, appUi, roomId, { isDM, attentionLevel });
  }
</script>

<!--
  One room notification badge. Important attention uses notification orange.
  All other unread notifications use the neutral badge before it.
-->
{#snippet notificationBadge(
  roomId: string,
  isDM: boolean,
  attentionLevel: NotificationAttentionLevel,
  count: number
)}
  {@const important = attentionLevel === NotificationAttentionLevel.IMPORTANT}
  <button
    type="button"
    onclick={(e) => handleNotificationBadgeClick(e, roomId, isDM, attentionLevel)}
    class="notification-dot"
    aria-label={!important
      ? m('room_list.go_to_other_notifications', { count })
      : isDM
        ? m('room_list.go_to_dm_notifications', { count })
        : m('room_list.go_to_notifications', { count })}
  >
    <NotificationBadge
      {count}
      color={important ? 'warning' : 'ambient'}
      testid={`${isDM ? 'dm' : 'room'}-${important ? '' : 'ambient-'}notification-badge`}
    />
  </button>
  <span class="sr-only">
    {!important
      ? m('room_list.other_notifications', { count })
      : isDM
        ? m('room_list.new_direct_messages', { count })
        : m('room_list.notifications', { count })}
  </span>
{/snippet}

{#snippet activeCallIcon()}
  <span
    class="relative sidebar-icon text-action"
    aria-label={m('room_list.active_call')}
    data-testid="room-call-icon"
  >
    <PulseIcon icon="icon-[uil--phone]" />
  </span>
{/snippet}

{#snippet roomAccessIcon(room: RoomsListItem)}
  {#if room.viewerInvitation}
    <span
      class="iconify sidebar-icon icon-[uil--envelope-alt] text-action"
      role="img"
      aria-label={m('room.invitation.invited')}
      title={m('room.invitation.invited')}
    ></span>
  {:else if room.viewerCanJoinRoom}
    {@const label = room.format === RoomFormat.CALL ? m('room.join.action') : undefined}
    <span
      class="sidebar-icon text-muted"
      role={label ? 'img' : undefined}
      aria-label={label}
      title={label}>+</span
    >
  {:else}
    <span
      class="iconify sidebar-icon icon-[uil--lock] text-muted"
      role="img"
      aria-label={m('room.directory.restricted')}
      title={m('room.directory.restricted_title')}
    ></span>
  {/if}
{/snippet}

{#snippet navigationRoomLink(room: RoomsListItem)}
  {@const isDM = room.type === RoomKind.DM}
  {@const isCallRoom = !isDM && room.format === RoomFormat.CALL}
  {@const isCurrentRoom = room.id === activeRoomId}
  {@const hasActiveCall = activeCallRooms.has(room.id)}
  {@const hasUnread = roomUnreadStore.roomIsUnread(room.id)}
  {@const isJoined = room.viewerIsMember}
  {@const showUnread = hasUnread && (isDM || isJoined || !!room.viewerInvitation)}
  {@const showActiveCall = hasActiveCall && (isDM || isJoined)}
  {@const presentation = isDM ? dmPresentation(room) : null}
  <a
    href={conversationPath(activeServerId, room.id, { store: stores })}
    class={[
      'group/room group/badges @container sidebar-item',
      showUnread && !isCurrentRoom ? 'sidebar-item-attention' : '',
      !isDM && isJoined === false && !room.viewerInvitation ? 'opacity-60 hover:opacity-85' : ''
    ]}
    aria-current={isCurrentRoom ? 'page' : undefined}
    onclick={(e) => handleRoomLinkClick(e, room)}
    onkeydown={(e) => handleRoomLinkKeydown(e, room)}
    {@attach roomMenuTrigger(room)}
    {@attach isCurrentRoom && revealCurrentRoom}
  >
    {#if presentation}
      <div class="flex shrink-0 -space-x-1">
        {#each presentation.visibleParticipants.slice(0, 3) as participant (participant.id)}
          <UserAvatar user={participant} size="xs" />
        {/each}
      </div>
      <span class="min-w-0 flex-1"
        ><DirectMessageName
          participants={room.members}
          currentUserId={stores.projectionViewerId}
          getDisplayName={getLiveDisplayName}
        /></span
      >
    {:else}
      {#if isJoined || isCallRoom}
        {@const icon = roomIcon(room)}
        {@const iconLabel = icon.labelKey ? m(icon.labelKey) : undefined}
        <span
          class={['sidebar-icon', icon.className, showUnread ? 'text-text-top' : 'text-muted']}
          role={iconLabel ? 'img' : undefined}
          aria-label={iconLabel}
          title={room.isUniversal && !isCallRoom ? m('room.directory.universal_title') : iconLabel}
          >{icon.text}</span
        >
      {:else}
        {@render roomAccessIcon(room)}
      {/if}
      {@const { label, memberNames, suffix } = roomTitle(room)}
      {#if memberNames}
        <span class="flex min-w-0 flex-1 overflow-hidden" title={label}>
          {#each memberNames as member, index (member.id)}
            {#if index > 0}<span class="shrink-0">,&nbsp;</span>{/if}
            <bdi class="truncate">{member.name}</bdi>
          {/each}
          <span class="shrink-0 whitespace-pre">{suffix}</span>
        </span>
      {:else}
        <span class="flex-1 truncate">{label}</span>
      {/if}
    {/if}
    <div class="relative ms-auto flex shrink-0 items-center">
      <div class="flex shrink-0 items-center gap-2">
        {#if isCallRoom && !isJoined}
          {@render roomAccessIcon(room)}
        {/if}
        {#if showActiveCall}
          <CallParticipantAvatars
            participants={activeCallRooms.getParticipants(room.id)}
            layout="roomList"
          />
          {@render activeCallIcon()}
        {/if}

        {#if (isDM || isJoined || room.viewerInvitation) && room.viewerNotificationCount > 0}
          {@const importantCount = room.viewerImportantNotificationCount}
          {@const otherCount = Math.max(0, room.viewerNotificationCount - importantCount)}
          <!-- The Important count stays at the row edge, where a single badge sits. -->
          <div class="flex items-center gap-1">
            {#if otherCount > 0}
              {@render notificationBadge(
                room.id,
                isDM,
                NotificationAttentionLevel.AMBIENT,
                otherCount
              )}
            {/if}
            {#if importantCount > 0}
              {@render notificationBadge(
                room.id,
                isDM,
                NotificationAttentionLevel.IMPORTANT,
                importantCount
              )}
            {/if}
          </div>
        {:else}
          {#if showUnread}
            <span class="flex size-6 shrink-0 items-center justify-center">
              <UnreadDot color="neutral" testid={isDM ? 'dm-unread-dot' : 'room-unread-dot'} />
            </span>
            <span class="sr-only">{m('room_list.unread_messages')}</span>
          {/if}
          {@const activityAge =
            isDM || room.isConversation
              ? formatCompactElapsedTime(room.lastMessageAt, activityNow)
              : null}
          {#if activityAge && room.lastMessageAt}
            <time
              datetime={room.lastMessageAt}
              title={formatDateTime(room.lastMessageAt, timeSettings)}
              dir="auto"
              class={[
                'relative top-px me-0.5 hidden shrink-0 text-xs tabular-nums group-focus-within/room:text-muted group-hover/room:text-muted @min-[240px]:inline',
                isCurrentRoom ? 'text-muted' : 'text-muted/70'
              ]}
              data-testid="dm-activity-age">{activityAge}</time
            >
          {/if}
        {/if}
      </div>
    </div>
  </a>
{/snippet}

{#snippet sidebarLink(item: RoomsListGroupItem)}
  {#if item.type === 'room'}
    {@const room = roomMap.get(item.roomId)}
    {#if room}
      {@render navigationRoomLink(room)}
    {/if}
  {:else}
    {@const target = sidebarLinkTarget(item.link.url, activeServerBaseURL)}
    <a
      {...sidebarLinkAnchorAttributes(target)}
      aria-disabled={!target.valid}
      class={['sidebar-item w-full text-start', !target.valid && 'cursor-not-allowed opacity-60']}
      onclick={(event) => {
        if (!target.valid) event.preventDefault();
        else handleRenderedLinkClick(event, target.href);
      }}
      onauxclick={(event) => {
        if (!target.valid) event.preventDefault();
      }}
    >
      <span aria-hidden="true" class="iconify sidebar-icon icon-[uil--external-link-alt] text-muted"
      ></span>
      <span class="flex-1 truncate">{item.link.label}</span>
    </a>
  {/if}
{/snippet}

{#snippet moreRooms(section: NavigationSection)}
  {@const unjoinedCount =
    navigationSections.find((entry) => entry.id === section.id)?.items.filter(isHiddenUnjoinedRoom)
      .length ?? 0}
  {#if unjoinedCount > 0}
    {@const expanded = expandedRoomSections.get(section.persistKey) ?? false}
    <button
      type="button"
      class="mini-icon-action w-full items-center gap-2 px-1 py-1 text-start text-xs"
      aria-expanded={expanded}
      title={expanded
        ? m('room_list.hide_rooms_in_group', { group: section.label })
        : m('room_list.show_rooms_in_group', { count: unjoinedCount, group: section.label })}
      data-testid="room-group-more"
      onclick={() => {
        expandedRoomSections.set(section.persistKey, !expanded);
      }}
    >
      <span class="sidebar-icon" aria-hidden="true">{expanded ? '−' : '+'}</span>
      <span
        >{expanded
          ? m('room_list.show_less')
          : m('room_list.more_rooms', { count: unjoinedCount })}</span
      >
    </button>
  {/if}
{/snippet}

{#snippet olderConversations()}
  {#if olderDMCount > 0 || showOlderDMs}
    {@const label = showOlderDMs
      ? m('room_list.show_fewer_conversations')
      : m('room_list.show_older_conversations', { count: olderDMCount })}
    <button
      type="button"
      class="sidebar-item w-full cursor-pointer text-start"
      aria-expanded={showOlderDMs}
      data-testid="older-conversations"
      title={label}
      onclick={() => (showOlderDMs = !showOlderDMs)}
    >
      <span class="sidebar-icon" aria-hidden="true">{showOlderDMs ? '−' : '+'}</span>
      <span class="min-w-0 flex-1 truncate">{label}</span>
    </button>
  {/if}
{/snippet}

{#snippet groupHeaderActions(group: RoomsListGroup)}
  {#if group.viewerCanCreateRoom}
    <button
      type="button"
      class="mini-icon-action h-6 w-6 items-center justify-center"
      aria-label={m('room.directory.new_room_in_group', { group: group.name })}
      onclick={() => openCreateRoom(group)}
      onpointerdown={(event) => event.stopPropagation()}
      data-sidebar-swipe-ignore
      data-testid="room-group-create-button"
    >
      <span class="iconify icon-[uil--plus]" aria-hidden="true"></span>
    </button>
  {/if}
{/snippet}

<Interval milliseconds={60000} ontick={() => (activityNow = Date.now())} />

<!-- Listable rooms in hidden groups do not count: the viewer finds them in the Rooms directory. -->
{#if navigationSections.length === 0 && !navigation.isInitialLoading}
  <EmptyState icon="icon-[uil--comments]" title={m('room_list.empty_title')}>
    {m('room_list.empty_prefix')}
    <a href={resolve('/chat/[serverId]/rooms', { serverId: serverSegment })} class="link"
      >{m('common.rooms')}</a
    >
    {m('room_list.empty_suffix')}
  </EmptyState>
{:else}
  <nav class="room-list md:w-full">
    <div data-room-group-sections>
      {#each managedSections as section, i (section.id)}
        {#snippet footer()}
          {@render moreRooms(section)}
        {/snippet}
        {#snippet headerActions()}
          {@render groupHeaderActions(section.group)}
        {/snippet}
        <PaneSection
          label={section.label}
          items={section.items}
          item={sidebarLink}
          persistKey={section.persistKey}
          keepVisibleWhenCollapsed={section.keepVisibleWhenCollapsed}
          contextMenuTrigger={section.contextMenuTrigger}
          {headerActions}
          {footer}
          separated={i > 0}
        />
      {/each}
    </div>
    {#each unmanagedSections as section, i (section.id)}
      {#snippet conversationAction()}
        <button
          type="button"
          class="mini-icon-action h-6 w-6 items-center justify-center"
          aria-label={m('room.create.new_conversation')}
          onclick={openCreateConversation}
          onpointerdown={(event) => event.stopPropagation()}
          data-sidebar-swipe-ignore
          data-testid="new-conversation-button"
        >
          <span class="iconify icon-[uil--plus]" aria-hidden="true"></span>
        </button>
      {/snippet}
      {#snippet footer()}
        {#if section.id === 'direct-messages'}
          {@render olderConversations()}
        {:else}
          {@render moreRooms(section)}
        {/if}
      {/snippet}
      <PaneSection
        label={section.label}
        items={section.items}
        item={sidebarLink}
        persistKey={section.persistKey}
        keepVisibleWhenCollapsed={section.keepVisibleWhenCollapsed}
        headerActions={section.id === 'direct-messages' && canCreateConversation
          ? conversationAction
          : undefined}
        {footer}
        separated={managedSections.length > 0 || i > 0}
      />
    {/each}
  </nav>
{/if}

<UserMenu
  state={dmUserMenu}
  user={dmMenuUser}
  notificationRoom={dmMenuRoom}
  canSendMessage={stores.permissions.canStartDMs && !!dmMenuUser && !dmMenuUser.deleted}
  onSendMessage={openSelectedDM}
/>

{#if groupContextMenu && contextGroup && (contextGroup.viewerCanManageGroup || (stores.serverInfo?.supportsScopedRoleAssignments && contextGroup.viewerCanAssignRoles))}
  <ContextMenu
    position={groupContextMenu.position}
    presentation={groupContextMenu.presentation}
    ariaLabel={m('room_list.group_settings', { group: contextGroup.name })}
    onclose={() => (groupContextMenu = null)}
  >
    <div {@attach menuKeyboard}>
      <MenuSection>
        {#if contextGroup.viewerCanManageGroup}
          <MenuItem icon="icon-[uil--setting]" onclick={() => handleConfigureGroup(contextGroup)}>
            {m('room_list.open_group_settings')}
          </MenuItem>
        {:else}
          <MenuItem icon="icon-[uil--shield-check]" onclick={() => openGroupRoles(contextGroup.id)}
            >{m('chat.management_nav.roles')}</MenuItem
          >
        {/if}
      </MenuSection>
    </div>
  </ContextMenu>
{/if}

{#if roomContextMenu && contextRoom}
  {@const contextRoomName = roomName(contextRoom)}
  <ContextMenu
    position={roomContextMenu.position}
    presentation={roomContextMenu.presentation}
    ariaLabel={roomActionsLabel(contextRoomName, contextRoom.isConversation)}
    onclose={dismissRoomMenu}
  >
    <RoomContextMenu
      isRoomMember={contextRoom.viewerIsMember === true}
      canJoin={contextRoom.viewerCanJoinRoom || !!contextRoom.viewerInvitation}
      joinLabel={contextRoom.viewerInvitation
        ? m('room.invitation.invited')
        : m('room.join.action')}
      canInvite={contextRoom.viewerCanInvite}
      isConversation={contextRoom.isConversation}
      onInvite={() => {
        inviteRoom = contextRoom;
        roomContextMenu = null;
      }}
      canMarkRead={roomUnreadStore.roomIsUnread(contextRoom.id) ||
        contextRoom.viewerNotificationCount > 0}
      canConfigure={contextRoom.viewerCanManageRoom && contextRoom.type !== RoomKind.DM}
      canLeave={!contextRoom.isUniversal && contextRoom.type !== RoomKind.DM}
      onJoin={() => void handleJoinRoom(contextRoom)}
      onMarkRead={() => handleMarkRoomRead(contextRoom)}
      onConfigure={() => handleConfigureRoom(contextRoom)}
      onLeave={() => handleLeaveRoom(contextRoom.id, contextRoomName)}
      onCopyLink={() => handleCopyRoomLink(contextRoom.id)}
      onCopyId={() => void handleCopyRoomId(contextRoom.id)}
      onArchive={() => confirmArchiveRoom(contextRoom)}
    >
      {#snippet notifications()}
        <RoomMenuActions room={contextRoom} onClose={dismissRoomMenu} submenu />
      {/snippet}
    </RoomContextMenu>
    {#if stores.serverInfo?.supportsScopedRoleAssignments && contextRoom.viewerCanAssignRoles && !contextRoom.viewerCanManageRoom && contextRoom.type !== RoomKind.DM && !contextRoom.isConversation}
      <MenuSection
        ><MenuItem icon="icon-[uil--shield-check]" onclick={() => openRoomRoles(contextRoom.id)}
          >{m('chat.management_nav.roles')}</MenuItem
        ></MenuSection
      >
    {/if}
  </ContextMenu>
{/if}

{#if creation === 'conversation'}
  {#await import('$lib/CreateConversation.svelte') then { default: CreateConversation }}
    <CreateConversation onclose={() => (creation = null)} onroomcreated={openRoom} />
  {/await}
{:else if creation}
  {@const group = creation}
  {#await import('$lib/CreateRoom.svelte') then CreateRoomModule}
    <CreateRoomModule.default
      {group}
      canCreate={navigation.roomGroups.some((g) => g.id === group.id && g.viewerCanCreateRoom)}
      onclose={() => (creation = null)}
      onopenroom={openRoom}
      onopensettings={(id) => {
        creation = null;
        openRoomSettings(activeServerId, id);
      }}
    />
  {/await}
{/if}

{#if archiveRoomDialogVisible && archiveRoomTarget}
  {@const archiveLabel = archiveRoomLabel(archiveRoomTarget.isConversation)}
  {#await import('$lib/ui').then( ({ ConfirmDialog }) => ({ default: ConfirmDialog }) ) then ConfirmDialogModule}
    <ConfirmDialogModule.default
      title={archiveLabel}
      actionLabel={archiveLabel}
      actionIcon="iconify icon-[uil--archive]"
      tone="warning"
      onconfirm={archiveRoom}
      onclose={() => {
        archiveRoomDialogVisible = false;
        archiveRoomTarget = null;
      }}
    >
      {archiveRoomPrompt(archiveRoomTarget, roomName(archiveRoomTarget))}
    </ConfirmDialogModule.default>
  {/await}
{/if}

{#if inviteRoom}
  {#await import('$lib/components/chat/InviteRoomMemberDialog.svelte') then module}
    <module.default
      room={{ ...inviteRoom, name: roomName(inviteRoom) }}
      onclose={() => (inviteRoom = null)}
    />
  {/await}
{/if}

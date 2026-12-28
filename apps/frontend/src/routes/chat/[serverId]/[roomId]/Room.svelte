<script lang="ts">
  import { hasFormatIcon } from '$lib/render/roomIcon';
  import { sidebarNav } from '$lib/state/globals.svelte';
  import { provideRoomWording } from '$lib/render/roomWording';
  import { eventChord, shortcutPreferences } from '$lib/state/shortcutPreferences.svelte';
  import RoomCallHeader from '$lib/components/voice/RoomCallHeader.svelte';
  import RoomNoticeBanner from './RoomNoticeBanner.svelte';
  import type { MarkdownMentionOptions } from '$lib/components/composer/mentionOptions';
  import { timeFormatSettingsFor } from '$lib/utils/formatTime';
  import { conversationPath, userConversationRoomId } from '$lib/navigation/conversationPath';
  import DirectMessageName from '$lib/components/users/DirectMessageName.svelte';
  import RoomName from '$lib/components/chat/RoomName.svelte';
  import { serverUi } from '$lib/state/server/serverUi';
  import { untrack } from 'svelte';
  import type { Attachment } from 'svelte/attachments';
  import { MediaQuery } from 'svelte/reactivity';
  import { beforeNavigate, goto, pushState, replaceState } from '$app/navigation';
  import { page } from '$app/state';
  import { useRoomData } from '$lib/hooks';
  import { m } from '$lib/i18n/messages';
  import { directMessageLabels } from '$lib/render/directMessageLabels';
  import {
    createMentionRoles,
    setRoomMembersStore,
    createRoomPermissions,
    DEFAULT_ROOM_PERMISSIONS
  } from '$lib/state/room';
  import {
    getAppUiState,
    getRoomSidebarPresentation,
    type RoomSidebarPresentation
  } from '$lib/state/appUi.svelte';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { userPreferences, type ThreadPanePresentation } from '$lib/state/userPreferences.svelte';
  import { getLiveDisplayName } from '$lib/state/userProfiles.svelte';
  import { resolve } from '$app/paths';
  import { serverIdToSegment } from '$lib/navigation';
  import { clearLastRoom, setLastRoom } from '$lib/storage/lastRoom';
  import type { RoomSidebarPanel } from '$lib/storage/roomSidebarPanel';
  import { PageTitle, PaneHeader, IconButton } from '$lib/ui';
  import { tick } from 'svelte';
  import ChatRoomView from './formats/chat/ChatRoomView.svelte';
  import ForumRoomView from './formats/forum/ForumRoomView.svelte';
  import ForumChatNotice from './formats/forum/ForumChatNotice.svelte';
  import { isForumRoom, roomFormatView } from './formats/roomFormatView';
  import { callRoomConversationView, callRoomRoute } from './formats/call/callRoomRoute';
  import RoomWindowLifecycle from './RoomWindowLifecycle.svelte';
  import RoomRouteHighlight from './RoomRouteHighlight.svelte';
  import RoomSidebarPane from './sidebar/RoomSidebarPane.svelte';
  import RoomSidebarToggle from './sidebar/RoomSidebarToggle.svelte';
  import { joinActiveRoomCall } from '$lib/navigation/joinRoomCall';
  import {
    canBanMembersFromRoomSidebar,
    roomSidebarPanelForRoom,
    roomSidebarPanelsForRoom,
    visibleRoomSidebarPanel
  } from './sidebar/roomSidebarBehavior';
  import { RoomNavigationState } from './roomNavigationState.svelte';
  import { buildRoomPresentation } from './roomPresentation';
  import RoomNotificationButton from '$lib/components/menus/RoomNotificationButton.svelte';
  import { roomNameById, listedRoom } from '$lib/render/roomName';
  import type { ThreadOpenOptions } from './thread/threadOpenOptions';

  let {
    roomId,
    threadId,
    routeMessageId,
    newTopic = false
  }: {
    roomId: string;
    threadId?: string;
    routeMessageId?: string;
    /** The route shows the new-topic page of a Forum room. */
    newTopic?: boolean;
  } = $props();

  const serverScope = useServerScope();
  const roomMembersStore = $derived(serverScope.store.rooms.members(roomId));
  setRoomMembersStore(() => roomMembersStore);
  const activeServerId = serverScope.serverId;
  const serverSegment = $derived(serverIdToSegment(activeServerId));
  const stores = serverScope.store;
  const roomFilesStore = $derived(stores.rooms.files(roomId));
  const roomMessageSearchStore = $derived(serverUi(stores).roomSearch(roomId));
  const serverInfo = $derived(stores.serverInfo);
  const appUi = getAppUiState();
  const desktopRoomLayout = new MediaQuery('(min-width: 1024px)', false);
  const THREAD_PANE_SPLIT_MIN_WIDTH = 768;
  let roomViewWidth = $state(0);
  let splitThreadLayout = $derived(
    userPreferences.threadPanePresentation === 'split' &&
      roomViewWidth >= THREAD_PANE_SPLIT_MIN_WIDTH
  );
  let threadPanePresentation: ThreadPanePresentation = $derived(
    splitThreadLayout ? 'split' : 'overlay'
  );

  const observeThreadLayout: Attachment<HTMLElement> = (element) => {
    // Overlay presentation does not depend on the room width. The preference
    // page remounts the room, so an opted-in split layout starts a fresh
    // observer when the user returns.
    if (userPreferences.threadPanePresentation !== 'split') {
      roomViewWidth = 0;
      return;
    }

    const update = (width: number) => {
      roomViewWidth = width;
    };
    update(element.getBoundingClientRect().width);

    let frame = 0;
    const observer = new ResizeObserver(([entry]) => {
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(() => update(entry.contentRect.width));
    });
    observer.observe(element);
    return () => {
      cancelAnimationFrame(frame);
      observer.disconnect();
    };
  };

  const navigation = new RoomNavigationState(serverUi(stores).pendingHighlights);

  function openThread(threadRootEventId: string, options: ThreadOpenOptions = {}) {
    navigation.prepareThreadOpen(roomId, threadRootEventId, options);
    goto(
      conversationPath(activeServerId, roomId, {
        threadId: threadRootEventId,
        store: stores,
        view: callRoom.chatView
      })
    );
  }

  function closeThread() {
    return goto(
      conversationPath(activeServerId, roomId, { store: stores, view: callRoom.chatView })
    );
  }

  // Create context-based state (must be synchronous, before children render)
  createMentionRoles(() => stores.mentionRoles.roles);

  const room = useRoomData(() => ({ roomId }));
  let inviteMembersOpen = $state(false);
  const invitationRoom = $derived.by(() => {
    const data = room.roomData;
    if (!data?.room.isPrivate || !data.canInvite || data.room.id !== roomId) return null;
    return {
      id: data.room.id,
      name: roomName,
      isPrivate: true,
      isConversation: data.room.isConversation,
      viewerCanShareHistory: data.canShareHistory
    };
  });
  const canReadMessages = $derived(room.roomData?.canReadMessages !== false);
  const shouldHydrateRoom = $derived(
    stores.realtimeSync.isRecoveringSnapshot || (Boolean(room.roomData) && canReadMessages)
  );

  // --- Extracted hooks ---
  const roomPinsStore = $derived(
    room.roomData && canReadMessages && !room.isDM ? stores.rooms.pins(roomId) : null
  );
  const isChannelMember = $derived(
    room.roomData && !room.isDM && stores.projection.rooms.get(roomId)?.viewerState?.isMember
  );
  const roomNoticeStore = $derived(isChannelMember ? stores.rooms.notice(roomId) : null);
  const retainNotice: Attachment = () => {
    const notice = roomNoticeStore;
    // The subscription owns its reads; the attachment tracks only its room/store.
    return untrack(() => notice?.retain());
  };
  const noticeMentions: MarkdownMentionOptions = $derived({
    members: roomMembersStore.mentionMembers,
    memberStore: roomMembersStore,
    roles: stores.mentionRoles.roles,
    viewerLogin: stores.currentUser.user?.login,
    searchMembers: (query: string) => roomMembersStore.searchMembers(query),
    onMentionClick: (userId: string) => appUi.openMemberProfile(userId)
  });

  // Room permissions — derived reactively, no $effect needed
  let permissions = $derived({
    ...(room.roomData ?? DEFAULT_ROOM_PERMISSIONS),
    isConversation: room.roomData?.room.isConversation,
    canViewPinnedMessages: Boolean(roomPinsStore),
    canPinMessages:
      Boolean(room.roomData) &&
      !room.isDM &&
      !room.roomData?.room.archived &&
      Boolean(roomPinsStore) &&
      Boolean(room.roomData?.canPinMessages)
  });
  let composerCanAttach = $derived(room.roomData === undefined ? true : permissions.canAttach);

  createRoomPermissions(() => permissions);
  const wording = provideRoomWording(() => permissions.isConversation);

  // roomData === null means the ready projection contains no visible room
  // (deleted, archived, or no access), so reaching this branch is genuine — clear
  // lastRoom so [spaceId]/+page.svelte's onMount doesn't redirect us right
  // back here in an infinite loop.
  $effect.pre(() => {
    if (room.roomData === null) {
      clearLastRoom(activeServerId);
      goto(resolve('/chat/[serverId]', { serverId: serverSegment }), { replaceState: true });
    }
  });

  /** The label of the room for the viewer: its name, or its members when a private room has no name. */
  const roomName = $derived(
    roomNameById(serverUi(stores).navigation, roomId, room.roomData?.room.name, getLiveDisplayName)
  );
  const presentation = $derived(
    buildRoomPresentation({
      roomData: room.roomData,
      roomName,
      isDM: room.isDM,
      dmData: room.dmData,
      directMessageLabel: m('room.title.direct_message'),
      participantLabels: directMessageLabels(),
      getDisplayName: getLiveDisplayName
    })
  );

  // Remember this room as the last visited (for the chat-root → last-room
  // auto-redirect). Room.svelte is reused across roomId changes, so wait for
  // the loaded room data to catch up to the current route before writing.
  $effect(() => {
    if (room.roomData?.room.id === roomId) {
      setLastRoom(activeServerId, roomId);
    }
  });

  const highlightParam = $derived(page.url.searchParams.get('highlight'));
  const forumRoom = $derived(
    isForumRoom(room.roomData?.room.format, serverInfo.supportsForumRooms)
  );
  // A room-level message target in a Forum room is an older chat message.
  // The chat timeline shows it (FDR-070).
  const hasRoomMessageTarget = $derived(
    !threadId && (!!routeMessageId || !!highlightParam || !!navigation.highlightFor(roomId, null))
  );
  const formatView = $derived(
    roomFormatView(room.roomData?.room.format, {
      forumAvailable: serverInfo.supportsForumRooms,
      viewParam: hasRoomMessageTarget ? 'chat' : page.url.searchParams.get('view')
    })
  );
  /** The new-topic page of a Forum room titles the header; the room is the subtitle. */
  const newTopicTitle = $derived(
    newTopic && formatView === 'forum' ? m('room.forum.new_topic_title') : null
  );
  // In a Forum room, the new-topic page and the chat timeline lead back to
  // the topic list from the header. An open topic closes like a thread.
  const topicsBackHref = $derived(
    forumRoom && (formatView === 'chat' || newTopicTitle !== null)
      ? conversationPath(activeServerId, roomId, { store: stores })
      : undefined
  );
  const callRoom = $derived(
    callRoomRoute({
      format: room.roomData?.room.format,
      callsAvailable: !!serverInfo.livekitUrl,
      isMember: stores.projection.rooms.get(roomId)?.viewerState?.isMember === true,
      viewParam: page.url.searchParams.get('view'),
      hasRouteTarget:
        !!threadId ||
        !!routeMessageId ||
        !!highlightParam ||
        !!navigation.highlightFor(roomId, null),
      hasOpenProfile: !!appUi.activeRoomSidebarProfileUserId
    })
  );
  const defaultToWideCall = $derived(callRoom.defaultToWideCall);
  const routeHighlightKey = $derived(
    JSON.stringify([roomId, threadId ?? null, routeMessageId ?? null, highlightParam])
  );

  /**
   * Remove a consumed `?highlight=` parameter so a refresh does not repeat the
   * jump. On a cold load this runs before SvelteKit's router starts, and the
   * router rejects history updates until then, so wait one tick first. The
   * highlight itself does not depend on this update.
   */
  async function removeHighlightParam(
    targetRoomId: string,
    targetThreadId: string | undefined,
    eventId: string
  ): Promise<void> {
    await tick();
    if (
      roomId !== targetRoomId ||
      threadId !== targetThreadId ||
      page.url.searchParams.get('highlight') !== eventId
    ) {
      return;
    }

    const path = conversationPath(activeServerId, targetRoomId, {
      threadId: targetThreadId,
      store: stores,
      view:
        forumRoom && !targetThreadId ? 'chat' : callRoomConversationView(callRoom, targetThreadId)
    });
    try {
      replaceState(path, page.state);
    } catch (error) {
      console.warn('Failed to remove the highlight parameter:', error);
    }
  }

  // Header action visibility — flat derivations keep the template clean
  let showVoiceCall = $derived(!!room.roomData && !!serverInfo.livekitUrl);
  const messageSearchAvailable = $derived(
    serverUi(stores).messageSearch.availability.showSearchControls
  );
  // Channel rooms can be left unless membership is granted by Universal policy.
  let showLeaveRoom = $derived(!!room.roomData && !room.isDM && !room.roomData.room.isUniversal);
  const defaultDesktopRoomSidebarPanel = $derived(room.roomData && !room.isDM ? 'members' : null);
  const activeRoomSidebarPanel = $derived(
    roomSidebarPanelForRoom(
      room.isDM,
      defaultToWideCall ? 'call' : appUi.desktopRoomSidebarPanel(defaultDesktopRoomSidebarPanel),
      showVoiceCall,
      messageSearchAvailable
    )
  );
  const mobileRoomSidebarPanel = $derived(
    roomSidebarPanelForRoom(
      room.isDM,
      appUi.mobileRoomSidebarPanel,
      showVoiceCall,
      messageSearchAvailable
    )
  );
  const directMessageProfileUserId = $derived.by(() => {
    const participantIds = room.dmData?.participantIds ?? [];
    const otherParticipantIds = participantIds.filter(
      (participantId) => participantId !== room.dmData?.currentUserId
    );
    if (otherParticipantIds.length === 1) {
      const [otherId] = otherParticipantIds;
      // A deleted partner has no profile to open.
      const other = room.dmData?.participants.find((participant) => participant.id === otherId);
      return other?.deleted ? null : otherId;
    }
    return participantIds.length === 1 && participantIds[0] === room.dmData?.currentUserId
      ? participantIds[0]
      : null;
  });
  // Opening the picker must never change the DM or carry its history across.
  let inviteFromDM = $state<string | null>(null);
  const dmPartner = $derived.by(() => {
    if (
      !room.isDM ||
      !directMessageProfileUserId ||
      directMessageProfileUserId === room.dmData?.currentUserId ||
      !serverInfo.supportsPrivateRooms ||
      !serverInfo.supportsPrivateRoomHistory ||
      !stores.permissions.canStartDMs
    )
      return;
    const person = room.dmData?.participants.find((user) => user.id === directMessageProfileUserId);
    if (
      person &&
      !person.deleted &&
      !person.isBot &&
      !stores.projection.users.get(person.id)?.user?.deactivated
    )
      return person;
  });

  function openNewConversation(id: string) {
    inviteFromDM = null;
    void goto(resolve('/chat/[serverId]/[roomId]', { serverId: serverSegment, roomId: id }));
  }

  const activeRoomSidebarProfileUserId = $derived(
    desktopRoomLayout.current
      ? appUi.desktopRoomSidebarProfileUserId(room.isDM ? directMessageProfileUserId : null)
      : appUi.activeRoomSidebarProfileUserId
  );
  const activeDesktopRoomSidebarProfileUserId = $derived(
    desktopRoomLayout.current ? activeRoomSidebarProfileUserId : null
  );
  const activeMobileRoomSidebarProfileUserId = $derived(
    desktopRoomLayout.current ? null : activeRoomSidebarProfileUserId
  );
  const hasActiveRoomCall = $derived(
    serverUi(stores).activeCallRooms.has(roomId) || serverUi(stores).voiceCall.isInCall(roomId)
  );
  const isCallMaximized = $derived(
    activeRoomSidebarPanel === 'call' &&
      (defaultToWideCall || (hasActiveRoomCall && appUi.isRoomCallWideFor(activeServerId, roomId)))
  );
  // Keep one call pane mounted in wide mode. Other mobile panels stay selected
  // in app UI state, so they can reopen after wide mode ends.
  const hasMobileRoomSidebar = $derived(
    !isCallMaximized &&
      !desktopRoomLayout.current &&
      (mobileRoomSidebarPanel !== null || activeMobileRoomSidebarProfileUserId !== null)
  );
  const roomFilesPanelActive = $derived(
    visibleRoomSidebarPanel(
      desktopRoomLayout.current,
      activeRoomSidebarPanel,
      mobileRoomSidebarPanel
    ) === 'files'
  );
  const roomPinsPanelActive = $derived(
    visibleRoomSidebarPanel(
      desktopRoomLayout.current,
      activeRoomSidebarPanel,
      mobileRoomSidebarPanel
    ) === 'pins'
  );
  const roomSidebarTogglePanels = $derived(
    roomSidebarPanelsForRoom(room.isDM, showVoiceCall, messageSearchAvailable)
  );
  const sharedRoomSidebarProps = $derived({
    roomId,
    roomName,
    roomDescription: room.roomData?.room.description ?? '',
    roomCreatedAt: room.roomData?.room.createdAt ?? null,
    postingRules: room.roomData?.room ?? null,
    hasActiveCall: hasActiveRoomCall,
    loading: room.isRoomLoading,
    searchStore: roomMessageSearchStore,
    filesStore: roomFilesStore,
    pinsStore: roomPinsStore ?? undefined,
    noticeStore: roomNoticeStore ?? undefined,
    pendingInviteesStore:
      isChannelMember &&
      !room.roomData?.room.isConversation &&
      !room.roomData?.room.isUniversal &&
      !room.roomData?.room.archived
        ? stores.rooms.pendingInvitees(roomId)
        : undefined,
    canManageNotice: room.roomData?.canManageNotice ?? false,
    noticeMentions,
    livekitUrl: serverInfo.livekitUrl ?? undefined,
    isConversationMember: room.roomData?.isConversationMember,
    canBanRoomMembers: canBanMembersFromRoomSidebar(room.isDM, room.roomData?.canBanRoomMembers),
    isUniversal: room.roomData?.room.isUniversal ?? false,
    isPrivate: room.roomData?.room.isPrivate ?? false,
    roomFormat: room.roomData?.room.format,
    currentUserId: stores.viewerId,
    onInviteMember: invitationRoom ? () => (inviteMembersOpen = true) : undefined,
    membersStore: roomMembersStore,
    onOpenProfile: (userId: string) => appUi.openMemberProfile(userId),
    onBackToMembers: appUi.isMemberProfileOpen ? () => appUi.backToRoomMembers() : undefined
  });

  const syncRoomFiles: Attachment = () => {
    const store = roomFilesStore;
    const active = roomFilesPanelActive;
    if (active) return untrack(() => store.retain());
  };

  const syncRoomPins: Attachment = () => {
    const store = roomPinsStore;
    if (!store) return;
    return untrack(() => store.retain());
  };

  $effect(() => {
    if (roomPinsPanelActive) roomPinsStore?.markSeen();
  });

  const syncRoomCallWide: Attachment = () => {
    const active = hasActiveRoomCall;
    const serverId = activeServerId;
    const selectedRoomId = roomId;
    if (!active) {
      untrack(() => appUi.disableRoomCallWideFor(serverId, selectedRoomId));
    }
  };

  let leavingRoom = $state(false);
  // Only an explicit open requests focus. Saved panels have no pending request.
  let focusSearchOnOpen = $state<RoomSidebarPresentation | null>(null);

  beforeNavigate(({ to }) => {
    inviteMembersOpen = false;
    inviteFromDM = null;
    focusSearchOnOpen = null;
    const highlight = navigation.highlight;
    // A click can queue the next room's request before navigation starts.
    // Cancel only a request for the room that this view currently owns.
    // The main timeline stays mounted when a same-room thread opens or changes.
    if (
      highlight?.roomId === roomId &&
      (to?.params?.serverId !== serverSegment ||
        (to?.params?.roomId ?? userConversationRoomId(stores, to?.params?.userId)) !==
          highlight.roomId ||
        (highlight.threadRootEventId !== null &&
          (to?.params?.threadId ?? null) !== highlight.threadRootEventId))
    ) {
      navigation.clearHighlight(highlight);
    }
  });

  function searchFocused(presentation: RoomSidebarPresentation): void {
    if (focusSearchOnOpen === presentation) focusSearchOnOpen = null;
  }

  function toggleDesktopRoomSidebarPanel(panel: RoomSidebarPanel): void {
    const wasSearchOpen =
      activeRoomSidebarPanel === 'search' && !activeDesktopRoomSidebarProfileUserId;
    focusSearchOnOpen = panel === 'search' && !wasSearchOpen ? 'desktop' : null;
    joinCallFromToggle(panel, activeRoomSidebarPanel);
    appUi.toggleDesktopRoomSidebarPanel(panel, defaultDesktopRoomSidebarPanel);
  }

  /**
   * Join the active room call when the viewer selects the call toggle while it
   * pulses, that is, while a different panel or no panel shows.
   */
  function joinCallFromToggle(
    panel: RoomSidebarPanel,
    activePanel: RoomSidebarPanel | null | undefined
  ): void {
    if (panel === 'call' && activePanel !== 'call') void joinActiveRoomCall(serverScope, roomId);
  }

  function toggleMobileRoomSidebarPanel(panel: RoomSidebarPanel): void {
    const wasSearchOpen =
      mobileRoomSidebarPanel === 'search' && !activeMobileRoomSidebarProfileUserId;
    focusSearchOnOpen = panel === 'search' && !wasSearchOpen ? 'mobile' : null;
    joinCallFromToggle(panel, activeMobileRoomSidebarProfileUserId ? null : mobileRoomSidebarPanel);
    appUi.toggleMobileRoomSidebarPanel(panel);
  }

  function openDirectMessageProfile(userId: string): void {
    appUi.openRoomSidebarProfile(userId);
  }

  /** Show the call panel and join the active room call. */
  function openRoomCall(): void {
    appUi.requestRoomSidebarPanel(activeServerId, roomId, 'call', getRoomSidebarPresentation());
    void joinActiveRoomCall(serverScope, roomId);
  }

  function closeDesktopRoomSidebar(): void {
    const wasMemberProfile = appUi.isMemberProfileOpen;
    if (activeRoomSidebarProfileUserId) {
      appUi.closeRoomSidebarProfile('desktop');
      if (!wasMemberProfile) return;
    }
    focusSearchOnOpen = null;
    appUi.closeDesktopRoomSidebarPanel();
    if (defaultToWideCall) showRoomTimeline();
  }

  function closeMobileRoomSidebar(): void {
    focusSearchOnOpen = null;
    const wasMemberProfile = appUi.isMemberProfileOpen;
    if (activeRoomSidebarProfileUserId) {
      appUi.closeRoomSidebarProfile('mobile');
      if (!wasMemberProfile) return;
    }
    appUi.closeMobileRoomSidebarPanel();
  }

  function handleWindowKeydown(event: KeyboardEvent): void {
    if (
      event.defaultPrevented ||
      shortcutPreferences.recording ||
      eventChord(event) !== shortcutPreferences.bindings.search ||
      !messageSearchAvailable
    ) {
      return;
    }

    event.preventDefault();
    if (desktopRoomLayout.current) {
      if (activeRoomSidebarPanel !== 'search' || activeDesktopRoomSidebarProfileUserId) {
        focusSearchOnOpen = 'desktop';
      }
      appUi.openDesktopRoomSidebarPanel('search');
    } else {
      if (mobileRoomSidebarPanel !== 'search' || activeMobileRoomSidebarProfileUserId) {
        focusSearchOnOpen = 'mobile';
      }
      appUi.openMobileRoomSidebarPanel('search');
    }
  }

  /** Show the topic list of a Forum room. */
  function showTopics(): void {
    void goto(conversationPath(activeServerId, roomId, { store: stores }));
  }

  /** Record that the viewer dismissed the default wide view on this room visit. */
  function showRoomTimeline(): void {
    void goto(conversationPath(activeServerId, roomId, { store: stores, view: 'chat' }));
  }

  function toggleDesktopCallWide(): void {
    if (activeRoomSidebarPanel !== 'call' || !hasActiveRoomCall) return;
    if (defaultToWideCall) {
      appUi.openDesktopRoomSidebarPanel('call');
      appUi.disableRoomCallWideFor(activeServerId, roomId);
      showRoomTimeline();
      return;
    }
    appUi.toggleRoomCallWide(activeServerId, roomId);
  }

  /** Show a message from a sidebar panel in its thread or in the room timeline. */
  function openMessage(
    messageEventId: string,
    threadRootEventId: string | null,
    closeMobile = false
  ): void {
    if (threadRootEventId) {
      openThread(threadRootEventId, { highlightEventId: messageEventId });
    } else {
      navigation.beginHighlight(roomId, null, messageEventId);
      // Messages outside topics are in the chat timeline of a Forum room.
      if (forumRoom && formatView === 'forum') {
        void goto(conversationPath(activeServerId, roomId, { store: stores, view: 'chat' }));
      }
    }
    if (closeMobile) {
      appUi.closeMobileRoomSidebarPanel();
    }
  }
</script>

<svelte:window
  onkeydown={(e) => {
    // The topmost surface owns keyboard actions.
    if (page.state.modal || sidebarNav.drawerOpen) return;
    // An open menu or sheet consumes Escape before the underlying room panels.
    if (e.key === 'Escape' && document.querySelector(':popover-open, dialog[open]')) return;
    handleWindowKeydown(e);
    if (e.defaultPrevented) return;

    if (e.key === 'Escape' && hasMobileRoomSidebar && !e.defaultPrevented) {
      e.preventDefault();
      closeMobileRoomSidebar();
      return;
    }

    if (e.key === 'Escape' && threadId && !splitThreadLayout && !e.defaultPrevented) {
      e.preventDefault();
      closeThread();
    }
  }}
  onpointerdowncapture={(e) => {
    // A drawer press may become a scroll. Only a completed link activation navigates.
    if (
      sidebarNav.isMobile &&
      e.target instanceof Element &&
      e.target.closest('[data-app-sidebar]')
    )
      return;
    // Check before the menu's outside-pointer handler removes it. One press
    // dismisses only the menu, not the room overlay underneath it.
    if (document.querySelector(':popover-open')) return;

    if (hasMobileRoomSidebar && e.button === 0) {
      const target = e.target as HTMLElement;
      if (
        target.closest(
          '[data-testid="room-sidebar-mobile-pane"], [data-testid="room-sidebar-toggle"], dialog'
        )
      ) {
        return;
      }
      closeMobileRoomSidebar();
      return;
    }

    if (!threadId || splitThreadLayout || e.button !== 0) return;
    const target = e.target as HTMLElement;
    if (target.closest('[data-testid="thread-pane"], dialog')) return;
    // The dimmed room, left sidebar, and server gutter dismiss the overlay.
    // The room extras sidebar keeps its independent controls.
    if (!target.closest('[data-thread-dismiss-surface], [data-app-sidebar]')) return;
    closeThread();
  }}
/>

<!--
  Render the layout shell whether or not roomData has loaded. EventList stays
  mounted across roomId changes, so scroll and virtualization state can settle
  without remounting the whole room body.

  roomData === null triggers a redirect via $effect.pre above, so we skip
  rendering in that case to avoid a flash of the previous room's UI under
  the new (empty) data.
-->
<PageTitle
  title={newTopicTitle ? `${newTopicTitle} · ${presentation.pageTitle}` : presentation.pageTitle}
/>

{#if room.roomData?.room.id === roomId}
  {#key routeHighlightKey}
    <RoomRouteHighlight
      {roomId}
      {threadId}
      messageId={routeMessageId}
      {highlightParam}
      {navigation}
      onQueryConsumed={(targetRoomId, targetThreadId, eventId) =>
        void removeHighlightParam(targetRoomId, targetThreadId, eventId)}
    />
  {/key}
{/if}

{#key roomId}
  {#if shouldHydrateRoom}
    <RoomWindowLifecycle
      {roomId}
      store={stores}
      {navigation}
      isActive={(selectedRoomId) => selectedRoomId === roomId}
    />
  {/if}
{/key}

<!-- Room header that the format view renders above its content. On the
new-topic page of a Forum room, "New topic" is the title and the room moves to
the subtitle. -->
{#snippet roomHeader()}
  {#snippet roomPanelActions(panels: RoomSidebarPanel[])}
    <RoomSidebarToggle
      mode="mobile"
      activePanel={activeMobileRoomSidebarProfileUserId ? null : mobileRoomSidebarPanel}
      {panels}
      hasActiveCall={hasActiveRoomCall}
      hasUnseenPins={roomPinsStore?.hasUnseen ?? false}
      onToggle={toggleMobileRoomSidebarPanel}
    />
    <RoomSidebarToggle
      mode="desktop"
      activePanel={activeRoomSidebarPanel}
      {panels}
      hasActiveCall={hasActiveRoomCall}
      hasUnseenPins={roomPinsStore?.hasUnseen ?? false}
      onToggle={toggleDesktopRoomSidebarPanel}
    />
  {/snippet}

  {#snippet directMessageTitle()}
    {#if room.dmData}<DirectMessageName
        participants={room.dmData.participants}
        currentUserId={room.dmData.currentUserId}
        getDisplayName={getLiveDisplayName}
      />{/if}
  {/snippet}
  {#snippet channelRoomTitle()}
    {#if room.roomData}
      <RoomName {...room.roomData.room} name={roomName} truncate />
    {/if}
  {/snippet}
  <PaneHeader
    title={newTopicTitle ?? presentation.title}
    titleContent={newTopicTitle
      ? undefined
      : room.isDM
        ? room.dmData?.participants.length
          ? directMessageTitle
          : undefined
        : room.roomData?.room.isPrivate || hasFormatIcon(room.roomData?.room.format)
          ? channelRoomTitle
          : undefined}
    subtitle={newTopicTitle ? presentation.title : presentation.description}
    subtitleContent={newTopicTitle ? channelRoomTitle : undefined}
    collapseActions="wide"
    hideOnKeyboard
    backHref={topicsBackHref}
    backLabel={topicsBackHref ? m('room.forum.back_to_topics') : undefined}
    actionsLabel={wording.actions(roomName)}
  >
    {#snippet actions()}
      {@render roomPanelActions(roomSidebarTogglePanels)}
      {#if dmPartner}
        <IconButton
          size="header"
          icon="icon-[uil--user-plus]"
          label={m('room.create.add_people')}
          onclick={() => (inviteFromDM = roomId)}
        />
      {/if}
      {#if room.isDM && directMessageProfileUserId}
        <IconButton
          size="header"
          icon="icon-[uil--info-circle]"
          label={m('chat.profile.title')}
          tone={activeRoomSidebarProfileUserId ? 'active' : 'default'}
          onclick={() => openDirectMessageProfile(directMessageProfileUserId)}
        />
      {/if}
      {@const notificationRoom = listedRoom(serverUi(stores).navigation, roomId)}
      {#if notificationRoom?.viewerIsMember}
        {#key roomId}
          <RoomNotificationButton room={notificationRoom} />
        {/key}
      {/if}
      {#if showLeaveRoom}
        <IconButton
          size="header"
          icon="icon-[uil--sign-out-alt] rtl:-scale-x-100"
          label={wording.leave}
          disabled={leavingRoom}
          onclick={() =>
            pushState('', {
              modal: {
                type: 'leaveRoom',
                serverId: activeServerId,
                roomId,
                roomName
              }
            })}
        />
      {/if}
    {/snippet}
    {#snippet collapsedActions()}
      {#if hasActiveRoomCall && roomSidebarTogglePanels.includes('call')}
        {@render roomPanelActions(['call'])}
      {/if}
    {/snippet}
  </PaneHeader>
  {#if hasActiveRoomCall && serverInfo.livekitUrl}
    {#key roomId}
      <RoomCallHeader {roomId} livekitUrl={serverInfo.livekitUrl} onOpen={openRoomCall} />
    {/key}
  {/if}
  {#if roomNoticeStore && stores.viewerId}
    <div class="flex min-h-0 flex-col" {@attach retainNotice}>
      <RoomNoticeBanner
        store={roomNoticeStore}
        serverId={activeServerId}
        viewerId={stores.viewerId}
        canManage={room.roomData?.canManageNotice ?? false}
        mentions={noticeMentions}
        timeSettings={timeFormatSettingsFor(stores.currentUser.user?.settings)}
      />
    </div>
  {/if}
{/snippet}

<!-- The chat timeline of a Forum room: its messages from before the Forum format. -->
{#snippet forumChatHeader()}
  {@render roomHeader()}
  <ForumChatNotice />
{/snippet}

{#if room.roomData !== null}
  <div
    class="flex min-h-0 min-w-0 flex-1"
    {@attach syncRoomFiles}
    {@attach syncRoomPins}
    {@attach syncRoomCallWide}
  >
    <div
      class={[
        '@container relative flex min-h-0 min-w-0 flex-1 overflow-hidden',
        isCallMaximized ? 'hidden' : ''
      ]}
      data-testid="room-view-region"
      data-thread-presentation={splitThreadLayout ? 'split' : 'overlay'}
      data-thread-dismiss-surface
      {@attach observeThreadLayout}
    >
      {#if formatView === 'forum' && room.roomData}
        <ForumRoomView
          {roomId}
          {threadId}
          {newTopic}
          roomData={room.roomData}
          {permissions}
          {canReadMessages}
          {composerCanAttach}
          {navigation}
          {splitThreadLayout}
          {threadPanePresentation}
          {hasMobileRoomSidebar}
          header={roomHeader}
          onOpenTopic={openThread}
          onShowTopics={showTopics}
          onOpenProfile={(userId) => appUi.openMemberProfile(userId)}
        />
      {:else if formatView === 'chat'}
        <ChatRoomView
          {roomId}
          {threadId}
          roomData={room.roomData}
          isDirectMessage={room.isDM}
          roomTitle={room.isDM ? presentation.title : roomName}
          permissions={forumRoom ? { ...permissions, canPostMessage: false } : permissions}
          {canReadMessages}
          {composerCanAttach}
          {navigation}
          {splitThreadLayout}
          {threadPanePresentation}
          {hasMobileRoomSidebar}
          autoFocusComposer={!hasMobileRoomSidebar && !isCallMaximized}
          header={forumRoom ? forumChatHeader : roomHeader}
          onOpenThread={openThread}
          onCloseThread={closeThread}
          onOpenCall={openRoomCall}
          onOpenProfile={(userId) => appUi.openMemberProfile(userId)}
        />
      {/if}

      <RoomSidebarPane
        presentation="mobile"
        sidebarProps={hasMobileRoomSidebar
          ? {
              ...sharedRoomSidebarProps,
              activePanel: mobileRoomSidebarPanel ?? 'members',
              focusSearchOnMount: focusSearchOnOpen === 'mobile',
              onSearchFocused: () => searchFocused('mobile'),
              activeProfileUserId: activeMobileRoomSidebarProfileUserId,
              onOpenFileMessage: (messageEventId, threadRootEventId) =>
                openMessage(messageEventId, threadRootEventId, true),
              onOpenSearchResult: (messageEventId, threadRootEventId) =>
                openMessage(messageEventId, threadRootEventId, true),
              onOpenPin: (messageEventId, threadRootEventId) =>
                openMessage(messageEventId, threadRootEventId, true),
              onClose: closeMobileRoomSidebar
            }
          : null}
      />
    </div>

    {#if activeRoomSidebarPanel || activeDesktopRoomSidebarProfileUserId}
      <RoomSidebarPane
        presentation="desktop"
        sidebarProps={{
          ...sharedRoomSidebarProps,
          activePanel: activeRoomSidebarPanel ?? 'members',
          focusSearchOnMount: focusSearchOnOpen === 'desktop',
          onSearchFocused: () => searchFocused('desktop'),
          activeProfileUserId: activeDesktopRoomSidebarProfileUserId,
          maximized: isCallMaximized,
          onOpenFileMessage: openMessage,
          onOpenSearchResult: openMessage,
          onOpenPin: openMessage,
          onToggleMaximized: toggleDesktopCallWide,
          onClose: closeDesktopRoomSidebar
        }}
      />
    {/if}
  </div>
{/if}

{#if inviteMembersOpen && invitationRoom}
  {#await import('$lib/components/chat/InviteRoomMemberDialog.svelte') then { default: InviteRoomMemberDialog }}
    <InviteRoomMemberDialog room={invitationRoom} onclose={() => (inviteMembersOpen = false)} />
  {/await}
{/if}

{#if inviteFromDM === roomId && dmPartner}
  {#await import('$lib/CreateConversation.svelte') then { default: CreateConversation }}
    <CreateConversation
      {dmPartner}
      onclose={() => (inviteFromDM = null)}
      onroomcreated={openNewConversation}
    />
  {/await}
{/if}

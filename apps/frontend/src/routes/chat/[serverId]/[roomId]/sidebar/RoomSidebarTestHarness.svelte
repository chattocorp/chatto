<!--
@component

Test-only wrapper for `RoomSidebar`. Creates the room-member context and uses
the same attachment-driven store lifecycle as the room shell so browser specs
can exercise pagination wiring without mounting the full chat room.
-->
<script lang="ts">
  import { provideRoomWording } from '$lib/render/roomWording';
  import type { PendingInviteesStore } from '@chatto/client/room/pendingInvitees';
  import { untrack } from 'svelte';
  import type { Attachment } from 'svelte/attachments';
  import type { RoomData } from '$lib/hooks/useRoomData.svelte';
  import { useServerScope } from '$lib/state/servers/scope.svelte';
  import { RoomFilesStore, RoomMembersStore, setRoomMembersStore } from '$lib/state/room';
  import { MessageSearchState, MessageSearchStore } from '$lib/state/servers/messageSearch';
  import RoomSidebar, { type RoomSidebarPanel } from './RoomSidebar.svelte';

  let {
    roomId = 'room-1',
    roomData,
    activePanel = 'members',
    activeProfileUserId = null,
    onBackToMembers,
    presentation = 'desktop',
    maximized = false,
    hasActiveCall = false,
    currentUserId = 'viewer',
    canBanRoomMembers = false,
    searchStore = new MessageSearchStore({
      getStatus: async () => ({ state: MessageSearchState.READY, retryAfterMs: null }),
      searchMessages: async () => ({ results: [], nextCursor: null })
    }),
    livekitUrl,
    fileGroupingNow,
    onOpenFileMessage,
    onOpenSearchResult,
    pendingInviteesStore,
    onOpenProfile,
    onInviteMember,
    onToggleMaximized,
    onClose
  }: {
    roomId?: string;
    roomData: RoomData;
    activePanel?: RoomSidebarPanel;
    activeProfileUserId?: string | null;
    onBackToMembers?: () => void;
    presentation?: 'desktop' | 'overlay';
    maximized?: boolean;
    hasActiveCall?: boolean;
    currentUserId?: string | null;
    canBanRoomMembers?: boolean;
    searchStore?: MessageSearchStore;
    livekitUrl?: string;
    fileGroupingNow?: Date;
    onOpenFileMessage?: (messageEventId: string, threadRootEventId: string | null) => void;
    onOpenSearchResult?: (messageEventId: string, threadRootEventId: string | null) => void;
    pendingInviteesStore?: PendingInviteesStore;
    onOpenProfile?: (userId: string) => void;
    onInviteMember?: () => void;
    onToggleMaximized?: () => void;
    onClose?: () => void;
  } = $props();

  provideRoomWording(() => roomData.room.isConversation);

  const serverScope = useServerScope();
  const roomFilesStore = $derived(new RoomFilesStore(serverScope.connection, roomId));
  const roomMembersStore = $derived(
    new RoomMembersStore(roomId, serverScope.connection, {
      presence: serverScope.store.presence
    })
  );
  setRoomMembersStore(() => roomMembersStore);

  const syncMembersStore: Attachment = () => {
    const store = roomMembersStore;
    if (activePanel === 'members') untrack(() => store.ensureLoaded());
  };

  const syncFilesStore: Attachment = () => {
    const active = activePanel === 'files';
    if (active) return untrack(() => roomFilesStore.retain());
  };
</script>

<div class="contents" {@attach syncMembersStore} {@attach syncFilesStore}>
  <RoomSidebar
    {roomId}
    {activePanel}
    {activeProfileUserId}
    {onBackToMembers}
    {presentation}
    {maximized}
    {hasActiveCall}
    loading={false}
    {canBanRoomMembers}
    isConversationMember={roomData.isConversationMember}
    {currentUserId}
    membersStore={roomMembersStore}
    {searchStore}
    filesStore={roomFilesStore}
    {livekitUrl}
    {fileGroupingNow}
    {onOpenFileMessage}
    {onOpenSearchResult}
    {pendingInviteesStore}
    {onOpenProfile}
    {onInviteMember}
    {onToggleMaximized}
    {onClose}
  />
</div>

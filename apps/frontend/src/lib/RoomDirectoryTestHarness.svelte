<!--
@component

Fixture for the directory and its Overview preview. Constructs a real command store over
a fixture navigation view so component tests do not need a realtime transport.
-->
<script lang="ts">
  import { RoomKind } from '@chatto/client/api/roomDirectory';
  import type { RoomsListItem, RoomsListGroup } from '$lib/state/server/navigation';
  import { RoomDirectoryStore, type DirectoryRoom } from '$lib/state/server/roomDirectory';
  import ServerOverviewRooms from './components/overview/ServerOverviewRooms.svelte';
  import RoomDirectory from './RoomDirectory.svelte';

  let {
    initialRooms,
    overview = false,
    loading = false,
    activeCallId,
    joinedRooms = [],
    roomGroups = null
  }: {
    initialRooms: DirectoryRoom[];
    overview?: boolean;
    loading?: boolean;
    activeCallId?: string;
    joinedRooms?: RoomsListItem[];
    roomGroups?: RoomsListGroup[] | null;
  } = $props();

  const stubRoomAPI = {
    joinRoom: async () => null,
    leaveRoom: async () => true,
    joinGroup: async () => []
  };
  const stubMemberDirectoryAPI = {
    listRoomMembers: async () => ({ members: [], totalCount: 0, hasMore: false })
  };

  const navigation = {
    get rooms() {
      const joinedById = new Map(joinedRooms.map((room) => [room.id, room]));
      return initialRooms
        .filter((room) => !room.archived)
        .map((room): RoomsListItem => {
          const listed = joinedById.get(room.id);
          return {
            ...room,
            type: RoomKind.CHANNEL,
            viewerIsMember: listed?.viewerIsMember ?? false,
            viewerCanManageRoom: listed?.viewerCanManageRoom ?? false,
            viewerNotificationCount: 0,
            viewerImportantNotificationCount: 0,
            hasMessageHistory: null,
            members: []
          };
        });
    },
    get roomGroups() {
      return roomGroups ?? [];
    },
    get isInitialLoading() {
      return loading;
    },
    isRoomMember(roomId: string) {
      return this.rooms.some((room) => room.id === roomId && room.viewerIsMember);
    }
  };
  const activeCallRooms = { has: (id: string) => activeCallId === id };
  const directory = new RoomDirectoryStore(navigation, stubMemberDirectoryAPI, stubRoomAPI);
</script>

{#if overview}
  <ServerOverviewRooms {directory} {activeCallRooms} serverSegment="-" />
{:else}
  <RoomDirectory {directory} {activeCallRooms} serverSegment="-" />
{/if}

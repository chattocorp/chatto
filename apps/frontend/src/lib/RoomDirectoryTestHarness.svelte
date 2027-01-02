<!--
@component

Fixture for the room directory. Constructs a real command store over
a fixture navigation view so component tests do not need a realtime transport.
-->
<script lang="ts">
  import { RoomKind } from '@chatto/client/api/roomDirectory';
  import type { RoomsListItem, RoomsListGroup } from '$lib/state/servers/navigation';
  import type { DirectoryRoom } from '$lib/state/servers/roomDirectory';
  import { createTestRoomDirectory } from '$lib/test-utils/roomDirectory';
  import RoomDirectory from './RoomDirectory.svelte';

  let {
    initialRooms,
    loading = false,
    activeCallId,
    joinedRooms = [],
    roomGroups = null
  }: {
    initialRooms: DirectoryRoom[];
    loading?: boolean;
    activeCallId?: string;
    joinedRooms?: RoomsListItem[];
    roomGroups?: RoomsListGroup[] | null;
  } = $props();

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
  const directory = createTestRoomDirectory(navigation);
</script>

<RoomDirectory {directory} {activeCallRooms} serverSegment="-" />

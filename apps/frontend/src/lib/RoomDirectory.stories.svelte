<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import { userEvent, within } from 'storybook/test';
  import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
  import Harness from './RoomDirectoryTestHarness.svelte';
  import type { DirectoryRoom } from './state/server/roomDirectory';
  import { RoomKind } from '@chatto/client/api/roomDirectory';

  const { Story } = defineMeta({ title: 'Features/Rooms/RoomDirectory', tags: ['autodocs'] });
  const base = { archived: false, isUniversal: false, viewerCanJoinRoom: true };
  const rooms: DirectoryRoom[] = [
    {
      ...base,
      id: 'a',
      name: 'announcements',
      isUniversal: true,
      description: 'Announcements and news'
    },
    { ...base, id: 'b', name: 'voice-lounge', format: RoomFormat.CALL, memberCount: 4 },
    {
      ...base,
      id: 'c',
      name: 'general',
      memberCount: 1204,
      description: 'General discussion and questions about our community',
      createdAt: new Date().toISOString()
    },
    { ...base, id: 'd', name: 'staff', viewerCanJoinRoom: false },
    {
      ...base,
      id: 'e',
      name: 'planning',
      isPrivate: true,
      memberCount: 1,
      viewerCanJoinRoom: false,
      viewerInvitation: {
        id: 'invite',
        senderId: 'sender',
        viewerCanAccept: true,
        expiresAt: new Date('2099-01-01')
      }
    }
  ];
  const props = {
    initialRooms: rooms,
    activeCallId: 'b',
    joinedRooms: rooms.slice(0, 2).map((room) => ({
      ...room,
      type: RoomKind.CHANNEL,
      viewerIsMember: true,
      viewerCanManageRoom: false,
      viewerNotificationCount: 0,
      viewerImportantNotificationCount: 0,
      members: []
    })),
    roomGroups: [
      {
        id: 'group',
        name: 'Community Rooms',
        roomIds: rooms.map((room) => room.id),
        viewerCanCreateRoom: true,
        viewerCanManageGroup: false
      }
    ]
  };
</script>

<Story name="Room rows" asChild><Harness {...props} /></Story>
<Story name="Narrow rows" asChild><div class="max-w-sm"><Harness {...props} /></div></Story>
<Story name="Loading" asChild><Harness initialRooms={[]} loading /></Story>

<Story
  name="Search results"
  asChild
  play={async ({ canvasElement }) => {
    await userEvent.type(within(canvasElement).getByRole('textbox'), 'general');
  }}><Harness {...props} /></Story
>
<Story
  name="No match"
  asChild
  play={async ({ canvasElement }) => {
    await userEvent.type(within(canvasElement).getByRole('textbox'), 'orchard');
  }}><Harness {...props} /></Story
>

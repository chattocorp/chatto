<!-- @component Story-only screen around the real server overview page. -->
<script lang="ts">
  import { ServerPublicProfile } from '@chatto/api-types/api/v1/server_pb';
  import { ActiveCall } from '@chatto/api-types/api/v1/voice_calls_pb';
  import { RoomKind } from '@chatto/client/api/roomDirectory';
  import { UserStore } from '@chatto/client/server/users';
  import { queryClient } from '$lib/query/client';
  import { ActiveCallRoomsState } from '$lib/state/servers/activeCallRooms';
  import { RoomUnreadStore } from '$lib/state/servers/roomUnread';
  import { createTestRoomDirectory } from '$lib/test-utils/roomDirectory';
  import OverviewPage from '../../routes/chat/[serverId]/overview/+page.svelte';
  import { navigation, people, room, rooms } from './fixtures';
  import ServerScreen from './ServerScreen.svelte';

  const directMessage = (id: keyof typeof people, lastMessageAt: string) =>
    room(`dm-${id}`, '', 2, {
      type: RoomKind.DM,
      members: [people.alice, people[id]],
      lastMessageAt
    });

  const listedRooms = [
    ...rooms.map((item) => ({
      ...item,
      viewerIsMember: true,
      ...(item.id === 'support' && {
        viewerNotificationCount: 2,
        viewerImportantNotificationCount: 2
      })
    })),
    room('book-club', 'One book each month, chosen by vote.', 9, { viewerIsMember: false }),
    room('running', 'Routes, races, and lunch runs.', 6, { viewerIsMember: false }),
    directMessage('bob', '2026-12-21T09:30:00Z'),
    directMessage('haruka', '2026-12-18T16:05:00Z')
  ];
  const overviewNavigation = {
    ...navigation,
    rooms: listedRooms,
    isRoomMember: (id: string) => listedRooms.some((item) => item.id === id && item.viewerIsMember)
  };
  const activeCalls = [
    new ActiveCall({
      callId: 'call-1',
      room: { id: 'voice-lounge', name: 'voice-lounge' },
      participants: [people.bob, people.amara].map(({ id, login, displayName }) => ({
        user: { id, login, displayName }
      }))
    })
  ];
  const roomUnread = new RoomUnreadStore();
  roomUnread.setRoomUnread('engineering', true);

  // The Neighbors come from a public endpoint. A fresh cache entry prevents the request.
  queryClient.setQueryData(['public', 'neighborhood', 'https://storybook.example.test'], []);
</script>

<ServerScreen
  name="overview"
  page="overview"
  scope={{
    store: {
      projection: {
        rooms: new Map(),
        users: new UserStore(),
        activeCalls,
        server: new ServerPublicProfile({
          name: 'Local Development',
          version: '0.6.0',
          description: 'The place where we build Chatto.',
          welcomeMessage:
            'Welcome! Read the news in **#announcements**, and say hello in **#general**.'
        }),
        serverState: { motd: 'The **0.6 release** ships on Friday. Please test the beta.' }
      }
    },
    ui: {
      navigation: overviewNavigation,
      roomUnread,
      activeCallRooms: new ActiveCallRoomsState(
        () => ({ connected: false, roomId: null, participants: [] }),
        () => activeCalls
      ),
      roomDirectory: createTestRoomDirectory(overviewNavigation)
    }
  }}
>
  <OverviewPage />
</ServerScreen>

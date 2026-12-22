<!--
@component

Story-only screen around a real settings or administration page. The owner's
example data comes from `settingsServer.ts`.
-->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import { TimeFormat } from '@chatto/api-types/api/v1/viewer_pb';
  import { RoomThreadingMode } from '@chatto/client/util/roomThreading';
  import type { AdminRoomGroup, AdminRoomLayoutAPI } from '$lib/api/adminRoomLayout';
  import { AdminRoomLayoutStore } from '$lib/state/server/adminRoomLayout';
  import { provideShieldMode } from '$lib/state/server/shieldMode';
  import { CallPreferencesState } from '$lib/state/server/callPreferences.svelte';
  import { navigation, ownerPermissions, people, roomGroups, rooms } from './fixtures';
  import ServerScreen from './ServerScreen.svelte';
  import { createUserStore, settingsRoutes } from './settingsServer';

  let { name, children }: { /** Unique screen name. */ name: string; children: Snippet } = $props();

  const users = createUserStore();
  provideShieldMode({ loading: false, open() {}, deactivate: async () => {} });

  const groups = roomGroups.map((group): AdminRoomGroup => {
    const groupRooms = rooms
      .filter(({ id }) => group.roomIds.includes(id))
      .map((room) => ({
        ...room,
        slowModeSeconds: 0,
        threadingMode: RoomThreadingMode.ENABLED
      }));
    return {
      id: group.id,
      name: group.name,
      canCreateRoom: true,
      rooms: groupRooms,
      items: groupRooms.map((room) => ({ id: `room:${room.id}`, kind: 'room', room }))
    };
  });
  const layoutAPI: Pick<AdminRoomLayoutAPI, 'listRoomGroups'> = {
    listRoomGroups: async () => groups
  };
  const adminRoomLayout = new AdminRoomLayoutStore(layoutAPI as AdminRoomLayoutAPI);
</script>

<ServerScreen
  {name}
  scope={{
    routes: settingsRoutes,
    permissions: ownerPermissions,
    viewer: {
      ...people.alice,
      bio: 'Product engineer. Ask me about threads.',
      settings: {
        timezone: 'Europe/Berlin',
        timeFormat: TimeFormat.TIME_FORMAT_24_HOUR,
        shareTimezone: true
      }
    },
    store: { projection: { rooms: new Map(), users, activeCalls: [] } },
    serverInfo: {
      name: 'Local Development',
      pushNotificationsEnabled: true,
      directRegistrationEnabled: true,
      authProviders: [{ id: 'github', type: 'github', label: 'GitHub', autoProvision: true }]
    },
    ui: {
      navigation,
      adminRoomLayout,
      activateAdminRoomLayout() {
        void adminRoomLayout.refresh();
        return () => {};
      },
      voiceCall: {
        isInAnyCall: false,
        preferences: new CallPreferencesState('storybook-settings'),
        microphoneLevel: 0,
        microphoneGateUnavailable: false
      }
    }
  }}
>
  {@render children()}
</ServerScreen>

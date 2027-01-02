<!--
@component

Story-only screen around a real settings or administration page. The owner's
example data comes from `settingsServer.ts`.
-->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import { TimeFormat } from '@chatto/api-types/api/v1/viewer_pb';
  import { provideShieldMode } from '$lib/state/servers/shieldMode';
  import { CallPreferencesState } from '$lib/state/servers/callPreferences.svelte';
  import { navigation, ownerPermissions, people } from './fixtures';
  import ServerScreen from './ServerScreen.svelte';
  import { createUserStore, settingsRoutes } from './settingsServer';

  let { name, children }: { /** Unique screen name. */ name: string; children: Snippet } = $props();

  const users = createUserStore();
  provideShieldMode({ loading: false, open() {}, deactivate: async () => {} });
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
      adminRoomLayout: { pendingMoves: new Map() },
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

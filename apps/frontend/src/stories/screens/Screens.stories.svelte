<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import LoginScreen from './LoginScreen.svelte';
  import NotificationsScreen from './NotificationsScreen.svelte';
  import OverviewScreen from './OverviewScreen.svelte';
  import RoomDirectoryScreen from './RoomDirectoryScreen.svelte';
  import RoomScreen from './RoomScreen.svelte';
  import SearchScreen from './SearchScreen.svelte';
  import ThreadsScreen from './ThreadsScreen.svelte';
  import { routeParameters } from './fixtures';

  const { Story } = defineMeta({
    title: 'Screens/App',
    parameters: { layout: 'fullscreen' }
  });

  const providers = ['GitHub', 'GitLab'].map((label) => ({
    id: label.toLowerCase(),
    type: label.toLowerCase(),
    label,
    loginUrl: '#sign-in',
    issuerUrl: null,
    autoProvision: true
  }));
</script>

<Story name="Sign in" parameters={routeParameters('/login')} asChild><LoginScreen /></Story>
<Story name="Sign in with providers" parameters={routeParameters('/login')} asChild>
  <LoginScreen {providers} />
</Story>
<Story name="Server overview" parameters={routeParameters('/chat/[serverId]/overview')} asChild>
  <OverviewScreen />
</Story>
<Story
  name="Room"
  parameters={routeParameters('/chat/[serverId]/[roomId]', { roomId: 'general' })}
  asChild><RoomScreen /></Story
>
<Story name="Room directory" asChild><RoomDirectoryScreen /></Story>
<Story name="Search" parameters={routeParameters('/chat/[serverId]/search')} asChild>
  <SearchScreen />
</Story>
<Story name="Threads" parameters={routeParameters('/chat/[serverId]/threads')} asChild>
  <ThreadsScreen />
</Story>
<Story name="Notifications" parameters={routeParameters('/chat/[serverId]/notifications')} asChild>
  <NotificationsScreen />
</Story>

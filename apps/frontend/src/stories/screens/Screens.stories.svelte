<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import AccountScreen from './AccountScreen.svelte';
  import AppearanceScreen from './AppearanceScreen.svelte';
  import LoginScreen from './LoginScreen.svelte';
  import MembersScreen from './MembersScreen.svelte';
  import NotificationsScreen from './NotificationsScreen.svelte';
  import OverviewScreen from './OverviewScreen.svelte';
  import RolesScreen from './RolesScreen.svelte';
  import RoomDirectoryScreen from './RoomDirectoryScreen.svelte';
  import RoomScreen from './RoomScreen.svelte';
  import SearchScreen from './SearchScreen.svelte';
  import SystemScreen from './SystemScreen.svelte';
  import ThreadsScreen from './ThreadsScreen.svelte';
  import { routeParameters } from './fixtures';

  const { Story } = defineMeta({
    title: 'Screens',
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
<Story
  name="Appearance settings"
  parameters={routeParameters('/chat/[serverId]/settings/appearance')}
  asChild
>
  <AppearanceScreen />
</Story>
<Story
  name="Account settings"
  parameters={routeParameters('/chat/[serverId]/settings/account')}
  asChild
>
  <AccountScreen />
</Story>
<Story
  name="Admin members"
  parameters={routeParameters('/chat/[serverId]/manage/server/members')}
  asChild
>
  <MembersScreen />
</Story>
<Story
  name="Admin roles"
  parameters={routeParameters('/chat/[serverId]/manage/server/roles')}
  asChild
>
  <RolesScreen />
</Story>
<Story
  name="Admin system"
  parameters={routeParameters('/chat/[serverId]/manage/server/system')}
  asChild
>
  <SystemScreen />
</Story>

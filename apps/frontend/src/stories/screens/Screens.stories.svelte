<script module lang="ts">
  import { defineMeta } from '@storybook/sveltekit';
  import LoginScreen from './LoginScreen.svelte';
  import NotificationsScreen from './NotificationsScreen.svelte';
  import OverviewScreen from './OverviewScreen.svelte';
  import RoomDirectoryScreen from './RoomDirectoryScreen.svelte';
  import RoomScreen from './RoomScreen.svelte';
  import SearchScreen from './SearchScreen.svelte';
  import ThreadsScreen from './ThreadsScreen.svelte';
  import { mockRoute } from './fixtures';

  const { Story } = defineMeta({
    title: 'Screens/App',
    parameters: { layout: 'fullscreen', docs: { story: { inline: false } } }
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

<Story name="Sign in" beforeEach={mockRoute('/login')} asChild><LoginScreen /></Story>
<Story name="Sign in with providers" beforeEach={mockRoute('/login')} asChild>
  <LoginScreen {providers} />
</Story>
<Story name="Server overview" beforeEach={mockRoute('/chat/[serverId]/overview')} asChild>
  <OverviewScreen />
</Story>
<Story
  name="Room"
  beforeEach={mockRoute('/chat/[serverId]/[roomId]', { roomId: 'general' })}
  asChild><RoomScreen /></Story
>
<Story name="Room directory" asChild><RoomDirectoryScreen /></Story>
<Story name="Search" beforeEach={mockRoute('/chat/[serverId]/search')} asChild>
  <SearchScreen />
</Story>
<Story name="Threads" beforeEach={mockRoute('/chat/[serverId]/threads')} asChild>
  <ThreadsScreen />
</Story>
<Story name="Notifications" beforeEach={mockRoute('/chat/[serverId]/notifications')} asChild>
  <NotificationsScreen />
</Story>

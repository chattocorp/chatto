<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import RoomScreen from './RoomScreen.svelte';
  import RoomDirectoryScreen from './RoomDirectoryScreen.svelte';
  import AppearanceScreen from './AppearanceScreen.svelte';
  import MembersScreen from './MembersScreen.svelte';

  const { Story } = defineMeta({
    title: 'Screens/Overview',
    parameters: { layout: 'fullscreen' }
  });
</script>

<Story name="Room" asChild><RoomScreen /></Story>
<Story name="Room directory" asChild><RoomDirectoryScreen /></Story>
<Story name="Appearance settings" asChild><AppearanceScreen /></Story>
<Story name="Admin members" asChild><MembersScreen /></Story>

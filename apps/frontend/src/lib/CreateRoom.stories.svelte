<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import CreateRoom from './CreateRoom.svelte';
  import CreateConversation from './CreateConversation.svelte';

  const { Story } = defineMeta({
    title: 'Components/CreateRoom',
    component: CreateRoom,
    tags: ['autodocs']
  });
</script>

<script lang="ts">
  import type { RoomCommandAPI } from '@chatto/client/api/rooms';
  import { RoomThreadingMode } from '@chatto/client/util/roomThreading';
  import { provideServerScope } from '$lib/state/server/scope.svelte';
  import type { ServerConnection } from '@chatto/client/server/serverConnection';
  import type { ServerStateStore } from '@chatto/client/server/store';
  import { Button } from '$lib/ui/form';

  let visible = $state(false);

  const roomAPI: Pick<RoomCommandAPI, 'createRoom' | 'joinRoom'> = {
    createRoom: async (input) => ({
      id: 'design-systems',
      name: input.name,
      description: input.description ?? '',
      archived: false,
      groupId: input.groupId ?? '',
      universal: input.universal ?? false,
      isPrivate: input.private ?? false,
      slowModeSeconds: 0,
      threadingMode: input.threadingMode ?? RoomThreadingMode.ENABLED
    }),
    joinRoom: async () => null
  };

  provideServerScope({
    serverId: 'storybook',
    connection: {
      getAPI: () => ({ ...roomAPI, listUsers: async () => ({ members: [], hasMore: false }) })
    } as unknown as ServerConnection,
    store: {
      serverInfo: {
        supportsPrivateRooms: true,
        supportsPrivateRoomHistory: true,
        supportsRoomFormats: true
      },
      permissions: { canStartDMs: true },
      ensureRoomAvailable: async () => {}
    } as unknown as ServerStateStore,
    isCurrent: () => true
  });
</script>

<Story name="Default" asChild>
  <Button onclick={() => (visible = true)}>Create room...</Button>
  {#if visible}
    <CreateRoom
      groups={[
        { id: 'product', name: 'Product' },
        { id: 'lobby', name: 'Lobby' }
      ]}
      bind:visible
      groupId="product"
      onclose={() => (visible = false)}
      onroomcreated={() => (visible = false)}
    />
  {/if}
</Story>

<Story name="Direct Messages" asChild>
  <Button onclick={() => (visible = true)}>New conversation...</Button>
  {#if visible}
    <CreateConversation bind:visible onroomcreated={() => (visible = false)} />
  {/if}
</Story>

<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import CreateRoom from './CreateRoom.svelte';
  import CreateConversation from './CreateConversation.svelte';

  const { Story } = defineMeta({
    title: 'Features/Rooms/CreateRoom',
    component: CreateRoom,
    tags: ['autodocs']
  });
</script>

<script lang="ts">
  import type { RoomCommandAPI } from '@chatto/client/api/rooms';
  import { RoomThreadingMode } from '@chatto/client/util/roomThreading';
  import { provideServerScope } from '$lib/state/servers/scope.svelte';
  import type { ServerConnection } from '@chatto/client/server/serverConnection';
  import type { ServerStateStore } from '@chatto/client/server/store';
  import { Button } from '$lib/ui/form';

  let visible = $state(false);
  let formats = $state(true);
  let failJoin = false;
  function close() {
    visible = false;
  }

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
    joinRoom: async () => {
      if (failJoin) {
        failJoin = false;
        throw new Error('Try again');
      }
      return null;
    }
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
        get supportsRoomFormats() {
          return formats;
        }
      },
      onRoomAccessLost: () => () => {},
      roomList: { rooms: [], roomGroups: [] },
      projection: { users: new Map() },
      permissions: { canStartDMs: true },
      ensureRoomAvailable: async () => {}
    } as unknown as ServerStateStore,
    isCurrent: () => true
  });
</script>

{#snippet example(voice = true, retry = false)}
  <Button
    onclick={() => {
      formats = voice;
      failJoin = retry;
      visible = true;
    }}>New room</Button
  >
  {#if visible}
    <CreateRoom
      group={{ id: 'product', name: 'Product' }}
      initialName="design-systems"
      bind:visible
      onclose={close}
      onopenroom={close}
      onopensettings={close}
    />
  {/if}
{/snippet}
<Story name="Fixed group" asChild>{@render example()}</Story>
<Story name="Voice unsupported" asChild>{@render example(false)}</Story>
<Story
  name="Private"
  asChild
  play={async ({ canvas, userEvent }) => {
    await userEvent.click(canvas.getByRole('button', { name: 'New room' }));
    await userEvent.click(await canvas.findByRole('radio', { name: /Private/ }));
  }}>{@render example()}</Story
>
<Story
  name="Retry"
  asChild
  play={async ({ canvas, userEvent }) => {
    await userEvent.click(canvas.getByRole('button', { name: 'New room' }));
    await userEvent.click(await canvas.findByRole('button', { name: 'Create room' }));
    await canvas.findByRole('alert');
  }}>{@render example(true, true)}</Story
>
<Story
  name="Success"
  asChild
  play={async ({ canvas, userEvent }) => {
    await userEvent.click(canvas.getByRole('button', { name: 'New room' }));
    await userEvent.click(await canvas.findByRole('button', { name: 'Create room' }));
    await canvas.findByRole('combobox');
  }}>{@render example()}</Story
>
<Story name="Direct messages" asChild>
  <Button onclick={() => (visible = true)}>New conversation...</Button>
  {#if visible}
    <CreateConversation bind:visible onroomcreated={() => (visible = false)} />
  {/if}
</Story>

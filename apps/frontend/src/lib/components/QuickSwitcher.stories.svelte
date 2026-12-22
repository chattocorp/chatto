<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import { spyOn, expect } from 'storybook/test';
  import { RoomKind } from '@chatto/api-types/api/v1/rooms_pb';
  import { serverRegistry } from '$lib/client';
  import { TestServerScope } from '$lib/test-utils/serverScope.svelte';
  import QuickSwitcher from './QuickSwitcher.svelte';

  const { Story } = defineMeta({
    title: 'Features/Navigation/QuickSwitcher',
    component: QuickSwitcher
  });
</script>

<script lang="ts">
  import { onMount } from 'svelte';
  import { quickSwitcher } from '$lib/state/globals.svelte';
  import { toast } from '$lib/ui/toast';

  onMount(() => {
    quickSwitcher.open();
    return () => quickSwitcher.close();
  });
</script>

<Story name="Search palette" asChild>
  <button type="button" class="btn-secondary" onclick={() => quickSwitcher.open()}
    >Open quick finder</button
  >
  <QuickSwitcher
    onNextUnread={async () => {
      toast.info('No unread notifications');
    }}
  />
</Story>

<Story
  name="Rooms to join"
  beforeEach={() => {
    const rooms = [
      'design',
      'design-critique',
      'design-system',
      'brand-design',
      'design-ops',
      'design-tokens',
      'design-archive'
    ].map((name, i) => ({
      id: name,
      name,
      type: RoomKind.CHANNEL,
      members: [],
      viewerIsMember: !i,
      viewerCanJoinRoom: !!i,
      viewerInvitation: i === 2 ? {} : undefined,
      memberCount: 34 - i
    }));
    const { scope } = new TestServerScope({
      store: { realtimeSync: { hasUsableProjection: true } },
      ui: {
        navigation: { rooms, roomGroups: [{ name: 'Product', roomIds: rooms.map((r) => r.id) }] },
        messageSearch: { subscribePrivacyInvalidation: () => () => {} }
      }
    });
    const servers = spyOn(serverRegistry, 'servers', 'get').mockReturnValue([
      {
        id: scope.serverId,
        url: 'https://chat.example.test',
        name: 'Lobby',
        iconUrl: null,
        addedAt: 1,
        token: null,
        userId: null,
        userLogin: null,
        userDisplayName: null,
        userAvatarUrl: null,
        reauthRequiredAt: null
      }
    ]);
    const store = spyOn(serverRegistry, 'tryGetStore').mockReturnValue(
      scope.store as ReturnType<typeof serverRegistry.tryGetStore>
    );
    return () => {
      store.mockRestore();
      servers.mockRestore();
    };
  }}
  play={async ({ canvas, userEvent }) => {
    await userEvent.type(await canvas.findByRole('combobox'), 'design');
    await expect(canvas.getByRole('group', { name: 'Rooms to join' })).toBeVisible();
  }}
  asChild
>
  <QuickSwitcher />
</Story>

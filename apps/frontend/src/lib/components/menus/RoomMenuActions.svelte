<!--
@component
Keep the policy query bundle off the initial chat route. Only a joined room
opens the picker. On a group move discard a choice made against the old scope.
-->
<script lang="ts">
  import { m } from '$lib/i18n/messages';
  import { serverUi } from '$lib/state/servers/serverUi';
  import { useServerScope } from '$lib/state/servers/scope.svelte';
  import type { RoomsListItem } from '$lib/state/servers/navigation';
  import { LoadingDots, LoadRetry, MenuSubmenu } from '$lib/ui';
  import type RoomNotificationMenu from './RoomNotificationMenu.svelte';

  let {
    room,
    onClose,
    submenu = false
  }: {
    room?: RoomsListItem;
    onClose: () => void;
    /** The header opens the picker directly. Sidebar menus show it as a child. */
    submenu?: boolean;
  } = $props();

  const scope = useServerScope();
  const group = $derived.by(() => {
    if (!room?.viewerIsMember || room.isConversation) return;
    const id = room.id;
    return serverUi(scope.store).navigation.roomGroups.find((group) => group.roomIds.includes(id));
  });
  let menu = $state.raw<ReturnType<typeof RoomNotificationMenu>>();
  let attempt = $state(0);
  function load(_attempt: number) {
    return import('./RoomNotificationMenu.svelte');
  }
</script>

{#snippet picker(target: RoomsListItem)}
  {#await load(attempt)}
    <LoadingDots class="h-20 w-64 max-w-full" />
  {:then { default: Menu }}
    {#key JSON.stringify([target.id, group?.id, target.isConversation])}
      <Menu bind:this={menu} room={target} {group} {onClose} />
    {/key}
  {:catch}
    <LoadRetry
      onretry={() => attempt++}
      secondaryAction={{ label: m('ui.close'), onclick: onClose }}
    />
  {/await}
{/snippet}

{#if room?.viewerIsMember}
  {#if submenu}
    <MenuSubmenu
      icon="icon-[uil--bell]"
      label={m('settings.notifications.quick.change')}
      backLabel={menu?.roomName()}
      backDisabled={menu?.isSaving()}
    >
      {@render picker(room)}
    </MenuSubmenu>
  {:else}
    {@render picker(room)}
  {/if}
{/if}

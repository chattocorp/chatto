<!--
@component
Open the same picker directly from the room header, including the compact toolbar.
-->
<script lang="ts">
  import { m } from '$lib/i18n/messages';
  import { ContextMenu, IconButton } from '$lib/ui';
  import type { RoomsListItem } from '$lib/state/servers/navigation';
  import RoomMenuActions from './RoomMenuActions.svelte';

  let { room }: { room: RoomsListItem } = $props();
  let opener = $state.raw<HTMLElement | null>(null);
  function open(event: MouseEvent) {
    if (!(event.currentTarget instanceof HTMLElement)) return;
    opener = event.currentTarget;
  }
  function close() {
    opener?.focus({ preventScroll: true });
    opener = null;
  }
</script>

<IconButton
  size="header"
  icon="icon-[uil--bell]"
  label={m('settings.notifications.quick.change')}
  menuExpanded={!!opener}
  onclick={open}
/>
{#if opener}
  <ContextMenu anchor={opener} onclose={close} ariaLabel={m('settings.notifications.quick.change')}>
    <RoomMenuActions {room} onClose={close} />
  </ContextMenu>
{/if}

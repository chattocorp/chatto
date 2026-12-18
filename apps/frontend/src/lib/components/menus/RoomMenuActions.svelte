<!--
@component
Keep the policy query bundle off the initial chat route. Only a joined room
opens the picker. On a group move discard a choice made against the old scope.
-->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import { m } from '$lib/i18n/messages';
  import { serverUi } from '$lib/state/server/serverUi';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import type { RoomsListItem } from '$lib/state/server/navigation';
  import { LoadingDots, LoadRetry, MenuSubmenu } from '$lib/ui';

  let {
    room,
    onClose,
    children
  }: {
    room?: RoomsListItem;
    onClose: () => void;
    children?: Snippet<[Snippet?]>;
  } = $props();

  const scope = useServerScope();
  const group = $derived.by(() => {
    if (!room?.viewerIsMember || room.isConversation) return;
    const id = room.id;
    return serverUi(scope.store).navigation.roomGroups.find((group) => group.roomIds.includes(id));
  });
  let expanded = $state(false);
  let restoreEntry = $state(false);
  function back() {
    restoreEntry = true;
    expanded = false;
  }

  let attempt = $state(0);
  function load(_attempt: number) {
    return import('./RoomNotificationMenu.svelte');
  }
</script>

{#snippet picker(onBack?: () => void)}
  {#if room}
    {#await load(attempt)}
      <LoadingDots class="h-20 w-64 max-w-full" />
    {:then { default: Menu }}
      {#key JSON.stringify([room.id, group?.id, room.isConversation])}
        <Menu {room} {group} {onClose} {onBack} />
      {/key}
    {:catch}
      <LoadRetry
        onretry={() => attempt++}
        secondaryAction={onBack
          ? { label: m('common.back'), onclick: onBack }
          : { label: m('ui.close'), onclick: onClose }}
      />
    {/await}
  {/if}
{/snippet}

{#snippet entry()}
  <MenuSubmenu
    icon="icon-[uil--bell]"
    label={m('settings.notifications.quick.change')}
    openInline={() => (expanded = true)}
    restoreFocus={restoreEntry}
  >
    {@render picker()}
  </MenuSubmenu>
{/snippet}

{#if !room?.viewerIsMember}
  {@render children?.()}
{:else if children && !expanded}
  {@render children(entry)}
{:else}
  {@render picker(children ? back : undefined)}
{/if}

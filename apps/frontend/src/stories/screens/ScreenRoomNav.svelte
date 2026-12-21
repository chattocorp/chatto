<!-- @component Story-only room navigation. It uses the same primitives as Chrome and RoomList. -->
<script lang="ts">
  import PaneSection from '$lib/components/chat/PaneSection.svelte';
  import { roomIcon } from '$lib/render/roomIcon';
  import { IconButton, NotificationBadge, PaneHeader, ScrollFader, UnreadDot } from '$lib/ui';
  import { roomGroups, rooms } from './fixtures';

  let { current }: { current: string } = $props();

  const pages = [
    { id: 'overview', label: 'Overview', icon: 'icon-[uil--estate]' },
    { id: 'rooms', label: 'Rooms', icon: 'icon-[uil--comments]' },
    { id: 'search', label: 'Search', icon: 'icon-[uil--search]' },
    { id: 'threads', label: 'Threads', icon: 'icon-[uil--comment-alt-lines]' }
  ];
  const unread = ['engineering', 'community-chat'];
</script>

<PaneHeader title="Local Development">
  {#snippet actions()}
    <IconButton size="header" icon="icon-[uil--angle-down]" iconSize="lg" label="Server actions" />
  {/snippet}
</PaneHeader>
<ScrollFader top bottom aria-label="Rooms and pages">
  <nav aria-label="Server" class="sidebar-nav p-2">
    {#each pages as page (page.id)}
      <a
        href="#{page.id}"
        class="sidebar-item"
        aria-current={current === page.id ? 'page' : undefined}
      >
        <span class={['iconify sidebar-icon', page.icon]} aria-hidden="true"></span>
        {page.label}
      </a>
    {/each}
  </nav>
  {#each roomGroups as group (group.id)}
    <PaneSection
      label={group.name}
      items={rooms.filter((room) => group.roomIds.includes(room.id))}
      separated
    >
      {#snippet item(room)}
        {@const icon = roomIcon(room)}
        <a
          href="#{room.id}"
          aria-current={current === room.id ? 'page' : undefined}
          class={['sidebar-item', unread.includes(room.id) && 'sidebar-item-attention']}
        >
          <span class="flex size-5 shrink-0 items-center justify-center">
            <span class={['sidebar-icon text-muted', icon.className]} aria-hidden="true"
              >{icon.text}</span
            >
          </span>
          <span class="flex-1 truncate">{room.name}</span>
          {#if room.id === 'support'}
            <NotificationBadge count={2} color="warning" />
          {:else if unread.includes(room.id)}
            <span class="flex size-6 items-center justify-center"
              ><UnreadDot color="neutral" /></span
            >
          {/if}
        </a>
      {/snippet}
    </PaneSection>
  {/each}
</ScrollFader>

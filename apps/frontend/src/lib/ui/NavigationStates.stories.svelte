<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import UnreadDot from './UnreadDot.svelte';
  import NotificationBadge from './NotificationBadge.svelte';

  const { Story } = defineMeta({
    title: 'Foundations/Navigation states',
    tags: ['autodocs'],
    parameters: {
      docs: {
        description: {
          component:
            'Shared sidebar navigation states. Blue marks the current route; neutral text and dots mark unread content. Rows keep compact spacing for both mouse and touch input, at every viewport width.'
        }
      }
    }
  });
</script>

<Story name="Route and attention" asChild>
  <nav class="w-64 rounded-lg bg-background p-2 ring-1 ring-border" aria-label="Example rooms">
    <a href="#current" class="sidebar-item" aria-current="page">
      <span class="sidebar-icon text-muted">#</span>
      <span class="flex-1 truncate">General</span>
    </a>
    <a href="#unread" class="sidebar-item sidebar-item-attention">
      <span class="sidebar-icon text-text-top">#</span>
      <span class="flex-1 truncate">Design review</span>
      <UnreadDot color="neutral" />
    </a>
    <a href="#notification" class="sidebar-item">
      <span class="sidebar-icon text-muted">#</span>
      <span class="flex-1 truncate">Release planning</span>
      <NotificationBadge count={3} color="warning" />
    </a>
    <a href="#mixed" class="sidebar-item">
      <span class="sidebar-icon text-muted">#</span>
      <span class="flex-1 truncate">Launch checklist</span>
      <span class="flex items-center gap-1">
        <NotificationBadge count={5} color="ambient" />
        <NotificationBadge count={2} color="warning" />
      </span>
    </a>
  </nav>
</Story>

<Story name="Scrollable navigation" asChild>
  <nav
    class="sidebar-nav h-64 w-64 overflow-y-auto rounded-lg bg-background p-2 ring-1 ring-border"
    aria-label="Scrollable rooms"
  >
    {#each Array.from({ length: 12 }, (_, index) => index + 1) as room (room)}
      <a href="#room-{room}" class="sidebar-item">
        <span aria-hidden="true" class="sidebar-icon">#</span>
        <span class="flex-1 truncate">Room {room}</span>
      </a>
    {/each}
  </nav>
</Story>

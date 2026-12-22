<!-- @component Returns the reader to present messages and shows the date of the current view. -->
<script lang="ts">
  import { fade } from 'svelte/transition';
  import { m } from '$lib/i18n/messages';
  import { userPreferences } from '$lib/state/userPreferences.svelte';

  let {
    visible,
    firstVisibleDate,
    hasNewMessages,
    onclick
  }: {
    visible: boolean;
    firstVisibleDate: string | null;
    hasNewMessages: boolean;
    onclick: () => void;
  } = $props();
</script>

{#if visible}
  <button
    transition:fade={{ duration: userPreferences.reducedMotion ? 0 : 150 }}
    {onclick}
    data-testid="jump-to-present"
    class="absolute bottom-4 left-1/2 z-40 -translate-x-1/2 cursor-pointer menu whitespace-nowrap"
  >
    <div class="flex items-center gap-2 menu-section px-3 py-1">
      {#if firstVisibleDate}
        <span class="text-muted">{firstVisibleDate}</span>
        <span class="text-muted/40">|</span>
      {/if}
      <span>{hasNewMessages ? m('room.unread_separator') : m('room.jump_to_present')}</span>
      <span aria-hidden="true" class="iconify icon-[uil--arrow-down]"></span>
    </div>
  </button>
{/if}

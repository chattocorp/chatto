<!-- @component
Layout of one room system event: an icon or avatars in the leading column,
followed by muted text. The leading column is as wide as a message avatar, so
the text lines up with message bodies.
-->
<script lang="ts">
  import type { Snippet } from 'svelte';

  let {
    eventId,
    icon,
    leading,
    testid,
    children
  }: {
    eventId: string;
    /** Iconify class of a leading icon. Use `leading` for other content. */
    icon?: string;
    /** Leading content, such as avatars. Replaces `icon`. */
    leading?: Snippet;
    testid?: string;
    /** Event text. */
    children: Snippet;
  } = $props();
</script>

<div
  class="mt-4 flex items-center gap-4 px-2 desktop-presentation:px-4"
  data-event-id={eventId}
  data-testid={testid}
>
  <div class="flex w-11 shrink-0 items-center justify-center">
    {#if leading}
      {@render leading()}
    {:else}
      <span class={['iconify text-base text-muted', icon]} aria-hidden="true"></span>
    {/if}
  </div>
  <span class="text-sm text-muted">{@render children()}</span>
</div>

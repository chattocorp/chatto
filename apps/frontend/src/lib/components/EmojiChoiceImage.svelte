<!-- @component A custom picker thumbnail plays only on interaction. -->
<script lang="ts">
  import { emojiImageUrl } from '@chatto/client/util/assetUrls';
  import type { EmojiResult } from '$lib/emoji';
  import { userPreferences } from '$lib/state/userPreferences.svelte';

  let {
    custom,
    name,
    management = false,
    selected = false
  }: {
    custom: NonNullable<EmojiResult['custom']>;
    name: string;
    management?: boolean;
    selected?: boolean;
  } = $props();
  let active = $state(false);
  const src = $derived(
    emojiImageUrl(custom, userPreferences.reducedMotion || !(active || selected))
  );
  let failed = $state<string>();
  function trackButton(image: HTMLImageElement) {
    const button = image.closest(management ? 'li' : 'button');
    if (!button || !custom.stillUrl) return;
    const update = () => {
      active = button.matches(':hover, :focus-within');
    };
    const events = ['pointerenter', 'pointerleave', 'focusin', 'focusout'];
    for (const event of events) button.addEventListener(event, update);
    update();
    return () => {
      for (const event of events) button.removeEventListener(event, update);
    };
  }
</script>

{#if failed === src}
  <span class="max-w-full truncate text-xs">:{name}:</span>
{:else}
  <img
    {@attach trackButton}
    {src}
    alt={`:${name}:`}
    loading="lazy"
    referrerpolicy="no-referrer"
    class="size-[1.25em] object-contain outline-none"
    onerror={() => (failed = src)}
  />
{/if}

<!-- @component A public description is plain text. Only discovery can supply images. -->
<script lang="ts">
  import type { PublicEmojiDisplay } from '@chatto/client/api/server';
  import { emojiShortcodes } from '@chatto/client/messaging/emojiShortcodes';
  import { publicEmojiImages, updateCustomEmojis } from '$lib/markdownCustomEmojis';
  import { userPreferences } from '$lib/state/userPreferences.svelte';

  let {
    description,
    customEmojis
  }: { description: string; customEmojis?: readonly PublicEmojiDisplay[] } = $props();
  const parts = $derived.by(() => {
    const result: { text: string; name?: string }[] = [];
    let start = 0;
    for (const { start: from, end, resolution } of emojiShortcodes(description)) {
      if (resolution.kind !== 'unknown') continue;
      if (from > start) result.push({ text: description.slice(start, from) });
      result.push({ text: description.slice(from, end), name: resolution.name });
      start = end;
    }
    if (start < description.length) result.push({ text: description.slice(start) });
    return result;
  });
  const images = $derived(publicEmojiImages(customEmojis, userPreferences.reducedMotion));
</script>

{#if images}
  {#key description}
    <span {@attach (root) => updateCustomEmojis(root, images, true)}
      >{#each parts as part (part)}{#if part.name}<span data-custom-emoji={part.name}
            >{part.text}</span
          >{:else}{part.text}{/if}{/each}</span
    >
  {/key}
{:else}
  {description}
{/if}

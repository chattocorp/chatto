<!-- @component Status uses a permanent ID. Reactions resolve against the current name. -->
<script lang="ts">
  import { emojiImageUrl } from '@chatto/client/util/assetUrls';
  import { hasServerScope, useServerScope } from '$lib/state/servers/scope.svelte';
  import { userPreferences } from '$lib/state/userPreferences.svelte';
  import { choice } from '$lib/emojiChoices';
  import { getReactionDisplay } from '$lib/emoji';
  const scope = hasServerScope() ? useServerScope() : undefined;
  let { id, name, fallback = '' }: { id?: string; name?: string; fallback?: string } = $props();
  const catalogue = $derived(scope?.store.customEmojis);
  const row = $derived(id ? catalogue?.byId.get(id) : name ? catalogue?.resolve(name) : undefined);
  const entry = $derived(row && scope && choice(row, scope.connection.connectBaseUrl));
  const src = $derived(entry?.custom && emojiImageUrl(entry.custom, userPreferences.reducedMotion));
  let failed = $state<string>();
</script>

{#if src && src !== failed}
  <img
    {src}
    alt={entry?.emoji ?? ''}
    class="inline-block size-[1.25em] object-contain align-middle outline-none"
    referrerpolicy="no-referrer"
    onerror={() => (failed = src)}
  />
{:else}
  {name ? getReactionDisplay(name) : id ? (entry?.emoji ?? '') : fallback}
{/if}

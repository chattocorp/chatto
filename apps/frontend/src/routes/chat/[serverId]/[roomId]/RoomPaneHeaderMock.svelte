<script lang="ts">
  import type { Snippet } from 'svelte';

  let { actions, titleContent }: { actions?: Snippet; titleContent?: Snippet } = $props();
</script>

{#if titleContent}
  {@render titleContent()}
{/if}

{#if actions}
  {@render actions()}
{/if}
